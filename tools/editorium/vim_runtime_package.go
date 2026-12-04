package main

import (
	"context"
	"crypto/sha256"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/mod/module"
)

type vimPackageMetadata struct {
	Version, Revision, Target                   string
	BridgeSHA256, DaemonSHA256                  string
	DaemonVersion, DaemonArtifact, DaemonDigest string
}

func addVimMetadata(ctx context.Context, root string, files map[string][]byte, metadata *vimPackageMetadata) error {
	version, err := readVimVersion(root)
	if err != nil {
		return err
	}
	revision, err := gitOutput(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	metadata.Version, metadata.Revision = version, revision
	encoded, err := json.MarshalIndent(metadata, "", "  ")
	if err != nil {
		return err
	}
	files["version.json"] = append(encoded, '\n')
	return nil
}

func vimRuntimePackageFiles(ctx context.Context, root, directory string, files map[string][]byte, target ferretdTarget) (vimPackageMetadata, error) {
	daemon, err := acquireFerretd(ctx, root, target, nil)
	if err != nil {
		return vimPackageMetadata{}, err
	}
	bridge := filepath.Join(directory, vimBridgeName(target))
	if err := buildVimBridge(ctx, root, target, bridge); err != nil {
		return vimPackageMetadata{}, err
	}
	bridgeBytes, err := os.ReadFile(bridge)
	if err != nil {
		return vimPackageMetadata{}, err
	}
	daemonBytes, err := os.ReadFile(daemon.BinaryPath)
	if err != nil {
		return vimPackageMetadata{}, err
	}
	files["bin/"+vimBridgeName(target)] = bridgeBytes
	files["bin/"+target.BinaryName] = daemonBytes
	licenseTarget := target
	licenseTarget.BinaryName = "LICENSE"
	license, err := extractBinary(daemon.ArchivePath, licenseTarget)
	if err != nil {
		return vimPackageMetadata{}, fmt.Errorf("read pinned ferretd license: %w", err)
	}
	files["licenses/ferretd-LICENSE"] = vimLF(license)
	if err := addVimGoNotices(ctx, root, files, bridge, daemon.BinaryPath); err != nil {
		return vimPackageMetadata{}, err
	}
	return vimPackageMetadata{
		Target: target.ID, BridgeSHA256: fmt.Sprintf("%x", sha256.Sum256(bridgeBytes)),
		DaemonSHA256: fmt.Sprintf("%x", sha256.Sum256(daemonBytes)), DaemonVersion: daemon.Version,
		DaemonArtifact: target.Artifact, DaemonDigest: daemon.Digest,
	}, nil
}

func addVimGoNotices(ctx context.Context, root string, files map[string][]byte, binaries ...string) error {
	modules := make(map[string]bool)
	for _, path := range binaries {
		info, err := buildinfo.ReadFile(path)
		if err != nil {
			return err
		}
		for _, dep := range info.Deps {
			if dep.Replace != nil || module.Check(dep.Path, dep.Version) != nil {
				return fmt.Errorf("cannot identify shipped dependency %s@%s", dep.Path, dep.Version)
			}
			modules[dep.Path+"@"+dep.Version] = true
		}
	}
	paths := make([]string, 0, len(modules))
	for path := range modules {
		paths = append(paths, path)
	}
	slices.Sort(paths)
	cmd := vimGo(ctx, root, append([]string{"mod", "download", "-json"}, paths...)...)
	data, err := cmd.Output()
	if err != nil {
		return fmt.Errorf("resolve Go licenses for Vim package: %w\n%s", err, data)
	}
	decoder := json.NewDecoder(strings.NewReader(string(data)))
	count := 0
	for decoder.More() {
		var dep struct{ Path, Version, Dir string }
		if err := decoder.Decode(&dep); err != nil {
			return err
		}
		key := dep.Path + "@" + dep.Version
		if !modules[key] || dep.Dir == "" {
			return fmt.Errorf("missing source directory for shipped Go dependency %s", key)
		}
		delete(modules, key)
		count++
		if err := copyVimNotices(files, "licenses/"+key, dep.Dir); err != nil {
			return err
		}
	}
	if len(modules) != 0 || count != len(paths) {
		return errors.New("incomplete Go dependency license inventory")
	}
	goRoot, err := vimGo(ctx, root, "env", "GOROOT").Output()
	if err != nil {
		return err
	}
	directory := strings.TrimSpace(string(goRoot))
	if !regularFile(filepath.Join(directory, "LICENSE")) && regularFile(filepath.Join(filepath.Dir(directory), "LICENSE")) {
		directory = filepath.Dir(directory)
	}
	return copyVimNotices(files, "licenses/Go", directory)
}

func copyVimNotices(files map[string][]byte, prefix, directory string) error {
	entries, err := os.ReadDir(directory)
	if err != nil {
		return err
	}
	hasLicense := false
	for _, entry := range entries {
		name := strings.ToUpper(entry.Name())
		license := name == "LICENSE" || strings.HasPrefix(name, "LICENSE.") || name == "COPYING"
		if !entry.Type().IsRegular() || !(license || name == "NOTICE" || strings.HasPrefix(name, "NOTICE.")) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(directory, entry.Name()))
		if err != nil {
			return err
		}
		files[prefix+"/"+entry.Name()] = vimLF(data)
		hasLicense = hasLicense || license
	}
	if !hasLicense {
		return fmt.Errorf("%s has no packaged license file", prefix)
	}
	return nil
}
