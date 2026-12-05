package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

const vimPackageName = "ferret-vim"

var vimRuntimeFiles = []string{
	"autoload/ferret/breakpoint.vim", "autoload/ferret/debug.vim", "autoload/ferret/tree.vim",
	"autoload/ferret/language.vim", "autoload/ferret/lsp.vim", "autoload/ferret/position.vim", "autoload/ferret/presentation.vim",
	"autoload/ferret/rpc.vim", "autoload/ferret/runtime.vim", "autoload/ferret/text.vim", "doc/ferret.txt", "ftdetect/ferret.vim",
	"ftplugin/ferret.vim", "plugin/ferret.vim", "syntax/ferret.vim",
}

func runVimDistribution(ctx context.Context, root, operation string) error {
	var target ferretdTarget
	name := vimPackageName
	if id := os.Getenv("TARGET"); id != "" {
		if !slices.Contains(vimRuntimeTargets, id) {
			return fmt.Errorf("unsupported Vim runtime package target %q (use %s)", id, strings.Join(vimRuntimeTargets, ", "))
		}
		target, _ = resolveFerretdTarget(id)
		name += "-" + id
	}
	archive := filepath.Join(vimDist(root), name+".zip")
	switch operation {
	case "package", "package-check", "test-installed":
	default:
		return fmt.Errorf("extension vim does not implement %s", operation)
	}
	return verifyVimDistribution(ctx, root, archive, operation, target)
}

func verifyVimDistribution(ctx context.Context, root, archive, operation string, target ferretdTarget) (err error) {
	directory, err := os.MkdirTemp("", "editorium-vim-package-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	version, err := probeVim(ctx, root, directory, false)
	if err != nil {
		return err
	}
	files, err := vimPackageFiles(ctx, root, directory)
	if err != nil {
		return err
	}
	var metadata vimPackageMetadata
	if target.ID != "" {
		metadata, err = vimRuntimePackageFiles(ctx, root, directory, files, target)
		if err != nil {
			return err
		}
	}
	if err := addVimMetadata(ctx, root, files, &metadata); err != nil {
		return err
	}
	if operation == "package" {
		data, err := zipVimFiles(files)
		if err != nil {
			return err
		}
		if err := writeFileAtomic(archive, data, 0o644); err != nil {
			return err
		}
		fmt.Println("Vim archive:", archive)
		return nil
	}
	data, err := os.ReadFile(archive)
	if err != nil {
		return err
	}
	zipped, err := readVimArchive(data, files)
	if err != nil {
		return err
	}
	digest := fmt.Sprintf("%x", sha256.Sum256(data))
	if operation == "package-check" {
		fmt.Printf("Vim archive checked: %s (SHA-256 %s)\n", archive, digest)
		return nil
	}
	if target.ID != "" && (runtime.GOOS != target.GoOS || runtime.GOARCH != target.GoArch) {
		return fmt.Errorf("installed Vim runtime test requires %s/%s", target.GoOS, target.GoArch)
	}
	return testInstalledVim(ctx, root, directory, zipped, version, digest, metadata)
}

func vimPackageFiles(ctx context.Context, root, directory string) (map[string][]byte, error) {
	files := make(map[string][]byte, len(vimRuntimeFiles)+2)
	for _, name := range vimRuntimeFiles {
		data, err := os.ReadFile(filepath.Join(vimRoot(root), filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		files[name] = vimLF(data)
	}
	license, err := os.ReadFile(filepath.Join(root, "LICENSE"))
	if err != nil {
		return nil, err
	}
	files["LICENSE"] = vimLF(license)
	doc := filepath.Join(directory, "doc")
	if err := os.Mkdir(doc, 0o700); err != nil {
		return nil, err
	}
	if err := os.WriteFile(filepath.Join(doc, "ferret.txt"), files["doc/ferret.txt"], 0o600); err != nil {
		return nil, err
	}
	if _, err := runVimScript(ctx, root, directory, "helptags", "EDITORIUM_VIM_DOC="+doc); err != nil {
		return nil, err
	}
	tags, err := os.ReadFile(filepath.Join(doc, "tags"))
	if err != nil {
		return nil, err
	}
	files["doc/tags"] = vimLF(tags)
	return files, nil
}

func vimLF(data []byte) []byte { return bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n")) }

func zipVimFiles(files map[string][]byte) ([]byte, error) {
	names := make([]string, 0, len(files))
	for name := range files {
		names = append(names, name)
	}
	slices.Sort(names)
	var data bytes.Buffer
	archive := zip.NewWriter(&data)
	for _, name := range names {
		method := uint16(zip.Store)
		if strings.HasPrefix(name, "bin/") {
			method = zip.Deflate
		}
		header := &zip.FileHeader{Name: vimPackageName + "/" + name, Method: method}
		header.SetMode(vimPackageMode(name))
		header.Modified = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)
		entry, err := archive.CreateHeader(header)
		if err != nil {
			return nil, err
		}
		if _, err := entry.Write(files[name]); err != nil {
			return nil, err
		}
	}
	if err := archive.Close(); err != nil {
		return nil, err
	}
	return data.Bytes(), nil
}

func vimPackageMode(name string) fs.FileMode {
	if strings.HasPrefix(name, "bin/") && !strings.HasSuffix(name, ".exe") {
		return 0o755
	}
	return 0o644
}

func readVimArchive(data []byte, expected map[string][]byte) (map[string][]byte, error) {
	archive, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return nil, err
	}
	if len(archive.File) != len(expected) {
		return nil, fmt.Errorf("Vim archive contains %d entries, expected %d", len(archive.File), len(expected))
	}
	entries := make(map[string]*zip.File, len(archive.File))
	for _, entry := range archive.File {
		if entries[entry.Name] != nil {
			return nil, fmt.Errorf("duplicate Vim archive entry %q", entry.Name)
		}
		entries[entry.Name] = entry
	}
	files := make(map[string][]byte, len(expected))
	for short, want := range expected {
		name := vimPackageName + "/" + short
		entry := entries[name]
		if entry == nil || entry.Mode() != vimPackageMode(short) || entry.UncompressedSize64 != uint64(len(want)) {
			return nil, fmt.Errorf("missing or invalid Vim archive entry %q", name)
		}
		content, err := fs.ReadFile(archive, name)
		if err != nil || !bytes.Equal(content, want) {
			return nil, fmt.Errorf("Vim archive entry %q differs from the runtime: %v", name, err)
		}
		files[name] = content
	}
	return files, nil
}

func testInstalledVim(ctx context.Context, root, directory string, files map[string][]byte, version int, digest string, metadata vimPackageMetadata) error {
	pack := filepath.Join(directory, "installed packages")
	for name, data := range files {
		path := filepath.Join(pack, "pack", "ferret", "start", filepath.FromSlash(name))
		if err := writeFileAtomic(path, data, vimPackageMode(strings.TrimPrefix(name, vimPackageName+"/"))); err != nil {
			return err
		}
	}
	output := filepath.Join(directory, "installed.json")
	var log []byte
	run := func(endpoint, marker string) error {
		var runErr error
		log, runErr = runVimScript(ctx, root, directory, "installed", "EDITORIUM_VIM_PACKPATH="+pack,
			"EDITORIUM_VIM_OUTPUT="+output, "EDITORIUM_VIM_INSTALLED_TARGET="+metadata.Target,
			"EDITORIUM_VIM_WIRE_ENDPOINT="+endpoint, "EDITORIUM_VIM_WIRE_MARKER="+marker)
		return runErr
	}
	var err error
	if metadata.Target == "" {
		err = run("", "")
	} else {
		target, resolveErr := resolveFerretdTarget(metadata.Target)
		if resolveErr != nil {
			return resolveErr
		}
		daemon := filepath.Join(pack, "pack", "ferret", "start", vimPackageName, "bin", target.BinaryName)
		binary, buildErr := conformance.BuildWireFixture(ctx, root, directory, daemon)
		if buildErr != nil {
			return buildErr
		}
		smoke, cancel := context.WithTimeout(ctx, 40*time.Second)
		err = conformance.InstalledWireSmoke(smoke, binary, directory, "installed", run)
		cancel()
	}
	result := struct {
		Version int
		Errors  []string
		Checks  []string
		SHA256  string
		Package vimPackageMetadata
	}{SHA256: digest, Package: metadata}
	if readErr := readVimJSON(output, &result); readErr != nil {
		err = errors.Join(err, readErr)
	}
	if result.Version != version || len(result.Errors) != 0 {
		err = errors.Join(err, fmt.Errorf("Vim installed smoke: version %d, expected %d, assertions %v", result.Version, version, result.Errors))
	}
	expectedChecks := []string{"static"}
	if metadata.Target != "" {
		expectedChecks = []string{"cleanup", "debug-startup-cancel", "failed-debug", "language", "language-cleanup", "local-debug", "local-run", "static", "wire-cancel", "wire-debug"}
	}
	if !slices.Equal(slices.Sorted(slices.Values(result.Checks)), expectedChecks) {
		err = errors.Join(err, fmt.Errorf("installed Vim checks incomplete: %v", result.Checks))
	}
	if reports := os.Getenv("EDITORIUM_VIM_REPORTS"); reports != "" {
		err = errors.Join(err, writeFileAtomic(filepath.Join(reports, "installed.log"), log, 0o600))
		err = errors.Join(err, writeQualificationJSON(filepath.Join(reports, "installed.json"), result))
		if metadata.Target != "" {
			wireLog, readErr := os.ReadFile(filepath.Join(directory, "wire-installed.log"))
			err = errors.Join(err, readErr)
			if readErr == nil {
				err = errors.Join(err, writeFileAtomic(filepath.Join(reports, "wire-installed.log"), wireLog, 0o600))
			}
		}
	}
	if err == nil {
		fmt.Printf("Vim %d: installed archive smoke passed (SHA-256 %s)\n", version, digest)
	}
	return err
}
