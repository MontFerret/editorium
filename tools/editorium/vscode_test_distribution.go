package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
)

const stableVSCodeLinuxMetadata = "https://update.code.visualstudio.com/api/update/linux-x64/stable/latest"

var vscodeArchiveDigestPattern = regexp.MustCompile("^[a-f0-9]{64}$")

type vscodeTestArchive struct {
	URL    string `json:"url"`
	SHA256 string `json:"sha256hash"`
}

func runVSCodeDistribution(ctx context.Context, root, operation, directory string) error {
	host, err := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return err
	}
	executable, ok := map[string]string{
		"linux-x64":    "VSCode-linux-x64/code",
		"darwin-arm64": "Visual Studio Code.app/Contents/MacOS/Electron",
		"win32-x64":    "Code.exe",
	}[host.ID]
	if !ok {
		return fmt.Errorf("VS Code test distribution is unavailable for %s", host.ID)
	}

	selectionPath := filepath.Join(directory, "selection.json")
	switch operation {
	case "pinned", "stable":
		archive, err := selectVSCodeTestArchive(ctx, root, operation, host.ID, nil)
		if err != nil {
			return err
		}
		data, err := json.Marshal(archive)
		if err != nil {
			return err
		}
		if err := writeFileAtomic(selectionPath, data, 0o644); err != nil {
			return err
		}
		fmt.Printf("key=%s-%s\narchive=%s\n", host.ID, archive.SHA256, vscodeTestArchivePath(directory, archive))
		return nil
	case "stage":
		var archive vscodeTestArchive
		data, err := os.ReadFile(selectionPath)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &archive); err != nil {
			return err
		}
		if err := validateVSCodeTestArchive(archive); err != nil {
			return err
		}
		path, err := acquireVSCodeTestArchive(ctx, directory, archive, vscodeDownloadClient())
		if err != nil {
			return err
		}
		staged, err := stageVSCodeTestArchive(ctx, directory, path, executable)
		if err != nil {
			return err
		}
		fmt.Println("executable=" + staged)
		return nil
	default:
		return fmt.Errorf("unknown VS Code test distribution operation %q", operation)
	}
}

func selectVSCodeTestArchive(ctx context.Context, root, operation, target string, client httpDoer) (vscodeTestArchive, error) {
	var archive vscodeTestArchive
	if operation == "stable" {
		if target != "linux-x64" {
			return archive, fmt.Errorf("installed VS Code smoke requires linux-x64, got %s", target)
		}
		var data bytes.Buffer
		if client == nil {
			client = vscodeDownloadClient()
		}
		if err := downloadDependency(ctx, client, stableVSCodeLinuxMetadata, func(body io.Reader) error {
			data.Reset()
			return copyLimited(&data, body, 1024*1024, "VS Code distribution metadata")
		}); err != nil {
			return archive, err
		}
		if err := json.Unmarshal(data.Bytes(), &archive); err != nil {
			return archive, err
		}
	} else {
		var manifest struct {
			Version   string                       `json:"version"`
			Commit    string                       `json:"commit"`
			Platforms map[string]vscodeTestArchive `json:"platforms"`
		}
		data, err := os.ReadFile(filepath.Join(vscodePackageRoot(root), "test", "vscode-distributions.json"))
		if err != nil {
			return archive, err
		}
		if err := json.Unmarshal(data, &manifest); err != nil {
			return archive, err
		}
		if !validVersion(manifest.Version) || manifest.Commit == "" {
			return archive, fmt.Errorf("invalid pinned VS Code version or commit")
		}
		archive = manifest.Platforms[target]
		if !strings.Contains(archive.URL, "/stable/"+manifest.Commit+"/") {
			return archive, fmt.Errorf("pinned VS Code archive for %s must match commit %s", target, manifest.Commit)
		}
	}

	return archive, validateVSCodeTestArchive(archive)
}

func validateVSCodeTestArchive(archive vscodeTestArchive) error {
	location, err := url.Parse(archive.URL)
	if err != nil || location.Scheme != "https" || location.Host == "" || location.User != nil {
		return fmt.Errorf("VS Code test archive requires an HTTPS download URL")
	}
	if !vscodeArchiveDigestPattern.MatchString(archive.SHA256) {
		return fmt.Errorf("VS Code test archive requires a SHA-256 digest")
	}
	return nil
}

func vscodeTestArchivePath(directory string, archive vscodeTestArchive) string {
	return filepath.Join(directory, archive.SHA256+".archive")
}

func acquireVSCodeTestArchive(ctx context.Context, directory string, archive vscodeTestArchive, client httpDoer) (string, error) {
	path := vscodeTestArchivePath(directory, archive)
	if !regularFile(path) {
		if err := downloadFile(ctx, client, archive.URL, path); err != nil {
			return "", err
		}
	}
	digest, err := sha256File(path)
	if err != nil {
		return "", err
	}
	if digest != archive.SHA256 {
		_ = os.Remove(path)
		return "", fmt.Errorf("VS Code archive checksum mismatch: expected %s, got %s", archive.SHA256, digest)
	}
	return path, nil
}

func stageVSCodeTestArchive(ctx context.Context, directory, archive, executable string) (string, error) {
	staged, err := os.MkdirTemp(directory, "installation-")
	if err != nil {
		return "", err
	}
	extractor := "tar"
	if runtime.GOOS == "windows" {
		extractor = filepath.Join(os.Getenv("SystemRoot"), "System32", "tar.exe")
	}
	if err := runCommand(ctx, staged, nil, extractor, "-xf", archive); err != nil {
		_ = os.RemoveAll(staged)
		return "", err
	}
	path := filepath.Join(staged, filepath.FromSlash(executable))
	if runtime.GOOS == "darwin" && !regularFile(path) {
		// Recent macOS distributions renamed the Electron executable.
		path = filepath.Join(filepath.Dir(path), "Code")
	}
	if !regularFile(path) {
		_ = os.RemoveAll(staged)
		_ = os.Remove(archive)
		return "", fmt.Errorf("VS Code archive has no executable at %s", executable)
	}
	return path, nil
}

func vscodeDownloadClient() *http.Client {
	return &http.Client{CheckRedirect: func(request *http.Request, prior []*http.Request) error {
		if len(prior) >= 10 || request.URL.Scheme != "https" {
			return fmt.Errorf("invalid VS Code download redirect to %s", request.URL)
		}
		return nil
	}}
}
