package main

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

const (
	maximumVSIXEntrySize       = 128 * 1024 * 1024
	vscodeMarketplaceName      = "ferret-lang"
	vscodeMarketplacePublisher = "ferretlang"
)

type (
	vscodeTarget struct {
		ID              string `json:"target,omitempty"`
		Platform        string `json:"-"`
		Architecture    string `json:"-"`
		FerretdTargetID string `json:"-"`
		Runner          string `json:"runner,omitempty"`
	}

	vscodeManifest struct {
		Name      string `json:"name"`
		Version   string `json:"version"`
		Publisher string `json:"publisher"`
	}

	preparedTarget struct {
		Acquired     acquiredFerretd
		StagedBinary string
	}

	packagedTarget struct {
		Prepared preparedTarget
		VSIXPath string
	}
)

var vscodeTargets = []vscodeTarget{
	{ID: "darwin-arm64", Platform: "darwin", Architecture: "arm64", FerretdTargetID: "darwin-arm64", Runner: "macos-26"},
	{ID: "darwin-x64", Platform: "darwin", Architecture: "amd64", FerretdTargetID: "darwin-x64", Runner: "macos-26-intel"},
	{ID: "linux-x64", Platform: "linux", Architecture: "amd64", FerretdTargetID: "linux-x64", Runner: "ubuntu-24.04"},
	{ID: "linux-arm64", Platform: "linux", Architecture: "arm64", FerretdTargetID: "linux-arm64", Runner: "ubuntu-24.04-arm"},
	{ID: "win32-x64", Platform: "windows", Architecture: "amd64", FerretdTargetID: "win32-x64", Runner: "windows-2025"},
	{ID: "win32-arm64", Platform: "windows", Architecture: "arm64", FerretdTargetID: "win32-arm64", Runner: "windows-11-arm"},
}

func runVSCodeOperation(ctx context.Context, root, operation string) error {
	switch operation {
	case "prepare":
		force, err := envBool("FORCE")
		if err != nil {
			return err
		}

		if _, err := syncFerretdProto(ctx, root, force, nil); err != nil {
			return err
		}

		target, err := selectedTarget()
		if err != nil {
			return err
		}

		_, err = prepareVSCodeTarget(ctx, root, target)

		return err
	case "build":
		return runVSCodeScript(ctx, vscodePackageRoot(root), nil, "build")
	case "test":
		return testVSCode(ctx, root, nil)
	case "lint":
		if _, err := syncFerretdProto(ctx, root, false, nil); err != nil {
			return err
		}

		if err := generateVSCodeProto(ctx, root, true); err != nil {
			return err
		}

		return runVSCodeScript(ctx, vscodePackageRoot(root), nil, "lint")
	case "clean":
		return cleanVSCode(root)
	default:
		return fmt.Errorf("unknown VS Code operation %q", operation)
	}
}

func runVSCodeScript(ctx context.Context, packageRoot string, environment []string, script string) error {
	if runtime.GOOS == "windows" {
		return runCommand(ctx, packageRoot, environment, "cmd.exe", "/d", "/c", "npm.cmd", "run", script)
	}
	return runCommand(ctx, packageRoot, environment, "npm", "run", script)
}

func selectedTarget() (vscodeTarget, error) {
	requested := strings.TrimSpace(os.Getenv("TARGET"))
	if requested == "" {
		return detectHostTarget(runtime.GOOS, runtime.GOARCH)
	}

	return resolveTarget(requested)
}

func detectHostTarget(goos, goarch string) (vscodeTarget, error) {
	for _, target := range vscodeTargets {
		if target.Platform == goos && target.Architecture == goarch {
			return target, nil
		}
	}

	return vscodeTarget{}, fmt.Errorf("unsupported host platform %s-%s; supported targets: %s", goos, goarch, strings.Join(targetIDs(), ", "))
}

func resolveTarget(id string) (vscodeTarget, error) {
	for _, target := range vscodeTargets {
		if target.ID == id {
			return target, nil
		}
	}

	return vscodeTarget{}, fmt.Errorf("unsupported VS Code target %s; supported targets: %s", id, strings.Join(targetIDs(), ", "))
}

func targetIDs() []string {
	ids := make([]string, 0, len(vscodeTargets))

	for _, target := range vscodeTargets {
		ids = append(ids, target.ID)
	}

	return ids
}

func ferretdTargetForVSCode(target vscodeTarget) (ferretdTarget, error) {
	releaseTarget, err := resolveFerretdTarget(target.FerretdTargetID)

	if err != nil {
		return ferretdTarget{}, fmt.Errorf("invalid ferretd mapping for VS Code target %s: %w", target.ID, err)
	}

	return releaseTarget, nil
}

func prepareVSCodeTarget(ctx context.Context, root string, target vscodeTarget) (preparedTarget, error) {
	releaseTarget, err := ferretdTargetForVSCode(target)
	if err != nil {
		return preparedTarget{}, err
	}

	if runtime.GOOS == "windows" && releaseTarget.Unix {
		return preparedTarget{}, fmt.Errorf("cannot package Unix target %s on Windows because vsce does not preserve POSIX executable permissions", target.ID)
	}

	acquired, err := acquireFerretd(ctx, root, releaseTarget, nil)
	if err != nil {
		return preparedTarget{}, err
	}

	stageRoot, err := os.MkdirTemp(filepath.Join(root, ".dist"), "staging-")
	if err != nil {
		return preparedTarget{}, err
	}

	defer os.RemoveAll(stageRoot)

	temporaryBin := filepath.Join(stageRoot, "bin")
	mode := os.FileMode(0o644)
	if releaseTarget.Unix {
		mode = 0o755
	}

	staged := filepath.Join(temporaryBin, releaseTarget.BinaryName)
	if err := copyFileAtomic(acquired.BinaryPath, staged, mode); err != nil {
		return preparedTarget{}, err
	}

	finalBin := filepath.Join(vscodePackageRoot(root), "bin")
	if err := os.RemoveAll(finalBin); err != nil {
		return preparedTarget{}, err
	}

	if err := os.Rename(temporaryBin, finalBin); err != nil {
		return preparedTarget{}, err
	}

	finalBinary := filepath.Join(finalBin, releaseTarget.BinaryName)
	if isNativeTarget(target) {
		if err := smokeFerretd(ctx, finalBinary, acquired.Version); err != nil {
			return preparedTarget{}, err
		}
	} else {
		fmt.Printf("Skipped execution smoke test for foreign target %s.\n", target.ID)
	}

	fmt.Printf("Prepared ferretd %s for %s: %s\n", acquired.Version, target.ID, finalBinary)

	return preparedTarget{Acquired: acquired, StagedBinary: finalBinary}, nil
}

func packageVSCodeTarget(ctx context.Context, root string, target vscodeTarget) (packagedTarget, error) {
	prepared, err := prepareVSCodeTarget(ctx, root, target)
	if err != nil {
		return packagedTarget{}, err
	}

	manifest, err := readVSCodeManifest(root)
	if err != nil {
		return packagedTarget{}, err
	}

	packageRoot := vscodePackageRoot(root)
	distributionRoot := vscodeDistributionRoot(root)
	if err := os.MkdirAll(distributionRoot, 0o755); err != nil {
		return packagedTarget{}, err
	}

	vsixPath := vscodeVSIXPath(root, manifest.Version, target)
	vsce := filepath.Join(packageRoot, "node_modules", "@vscode", "vsce", "vsce")

	if err := runCommand(ctx, packageRoot, nil, "node", vsce, "package", "--target", target.ID, "--no-dependencies", "--out", vsixPath); err != nil {
		return packagedTarget{}, err
	}

	if _, err := validateVSIX(ctx, vsixPath, target, prepared.StagedBinary, prepared.Acquired.Version, manifest); err != nil {
		return packagedTarget{}, err
	}

	fmt.Printf("Packaged and verified %s: %s\n", target.ID, vsixPath)

	return packagedTarget{Prepared: prepared, VSIXPath: vsixPath}, nil
}

func checkVSCodeTarget(ctx context.Context, root string, target vscodeTarget) error {
	version, err := readFerretdVersion(root)
	if err != nil {
		return err
	}

	manifest, err := readVSCodeManifest(root)
	if err != nil {
		return err
	}

	packageRoot := vscodePackageRoot(root)
	path := vscodeVSIXPath(root, manifest.Version, target)
	releaseTarget, err := ferretdTargetForVSCode(target)
	if err != nil {
		return err
	}

	staged := filepath.Join(packageRoot, "bin", releaseTarget.BinaryName)
	if _, err := validateVSIX(ctx, path, target, staged, version, manifest); err != nil {
		return err
	}

	fmt.Printf("Verified %s\n", path)

	return nil
}

func validateVSIX(ctx context.Context, path string, target vscodeTarget, stagedBinary, version string, manifest vscodeManifest) (string, error) {
	releaseTarget, err := ferretdTargetForVSCode(target)
	if err != nil {
		return "", err
	}

	archive, err := zip.OpenReader(path)
	if err != nil {
		return "", err
	}

	defer archive.Close()

	binary, err := inspectVSIX(&archive.Reader, target, releaseTarget, manifest, false)
	if err != nil {
		return "", fmt.Errorf("inspect %s: %w", path, err)
	}

	binaryBytes, err := readZipEntry(binary)
	if err != nil {
		return "", err
	}

	stagedBytes, err := os.ReadFile(stagedBinary)
	if err != nil {
		return "", err
	}

	if !bytes.Equal(binaryBytes, stagedBytes) {
		return "", fmt.Errorf("packaged daemon bytes differ from verified staged daemon")
	}

	if isNativeTarget(target) {
		temporary, err := os.MkdirTemp("", "ferret-vsix-")
		if err != nil {
			return "", err
		}

		defer os.RemoveAll(temporary)

		extracted := filepath.Join(temporary, releaseTarget.BinaryName)
		mode := os.FileMode(0o644)
		if releaseTarget.Unix {
			mode = 0o755
		}

		if err := os.WriteFile(extracted, binaryBytes, mode); err != nil {
			return "", err
		}

		if err := smokeFerretd(ctx, extracted, version); err != nil {
			return "", err
		}
	}

	digest := sha256.Sum256(binaryBytes)

	return hex.EncodeToString(digest[:]), nil
}

func smokeFerretd(ctx context.Context, path, version string) error {
	command := exec.CommandContext(ctx, path, "--version")
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	command.Stdout = &stdout
	command.Stderr = &stderr

	if err := command.Run(); err != nil {
		return fmt.Errorf("%s --version failed: %w", filepath.Base(path), err)
	}

	expected := "ferretd " + version
	if strings.TrimSpace(stdout.String()) != expected || strings.TrimSpace(stderr.String()) != "" {
		return fmt.Errorf("%s --version returned stdout %q and stderr %q; expected %q", filepath.Base(path), stdout.String(), stderr.String(), expected)
	}

	return nil
}

func installVSCodeTarget(ctx context.Context, root string, packaged packagedTarget) error {
	command := strings.TrimSpace(os.Getenv("CODE"))

	if command == "" {
		command = "code"
	}

	if err := runCommand(ctx, vscodePackageRoot(root), nil, command, "--install-extension", packaged.VSIXPath, "--force"); err != nil {
		if _, lookErr := exec.LookPath(command); lookErr != nil {
			return fmt.Errorf("VS Code CLI %q was not found; install %s manually with: %s --install-extension %q --force", command, packaged.VSIXPath, command, packaged.VSIXPath)
		}

		return err
	}

	fmt.Printf("Installed %s\n", packaged.VSIXPath)

	return nil
}

func testInstalledVSIX(ctx context.Context, root string, target vscodeTarget) error {
	manifest, err := readVSCodeManifest(root)

	if err != nil {
		return err
	}

	packageRoot := vscodePackageRoot(root)
	path := vscodeVSIXPath(root, manifest.Version, target)

	test := func() error {
		return runVSCodeScript(ctx, packageRoot, []string{"FERRET_VSIX_PATH=" + path}, "test:installed")
	}
	if evidence := os.Getenv("EDITORIUM_INSTALLED_EVIDENCE"); evidence != "" {
		return recordInstalledVSIX(ctx, root, target.ID, path, evidence, test)
	}
	return test()
}

func readVSCodeManifest(root string) (vscodeManifest, error) {
	path := filepath.Join(vscodePackageRoot(root), "package.json")
	contents, err := os.ReadFile(path)
	if err != nil {
		return vscodeManifest{}, err
	}
	return parseVSCodeManifest(contents, path)
}

func parseVSCodeManifest(contents []byte, source string) (vscodeManifest, error) {
	var manifest vscodeManifest
	if err := json.Unmarshal(contents, &manifest); err != nil {
		return vscodeManifest{}, err
	}

	if manifest.Name != vscodeMarketplaceName || !validVersion(manifest.Version) {
		return vscodeManifest{}, fmt.Errorf("invalid VS Code package manifest: %s", source)
	}

	if manifest.Publisher != vscodeMarketplacePublisher {
		return vscodeManifest{}, fmt.Errorf("VS Code package publisher %q does not match Marketplace publisher %q", manifest.Publisher, vscodeMarketplacePublisher)
	}

	return manifest, nil
}

func vscodePackageRoot(root string) string {
	return filepath.Join(root, "extensions", "vscode")
}

func vscodeDistributionRoot(root string) string {
	return filepath.Join(vscodePackageRoot(root), "dist")
}

func vscodeVSIXPath(root, version string, target vscodeTarget) string {
	return filepath.Join(vscodeDistributionRoot(root), vsixFilename(version, target))
}

func vsixFilename(version string, target vscodeTarget) string {
	return fmt.Sprintf("ferret-vscode-%s-%s.vsix", version, target.ID)
}

func isNativeTarget(target vscodeTarget) bool {
	return target.Platform == runtime.GOOS && target.Architecture == runtime.GOARCH
}

func cleanVSCode(root string) error {
	packageRoot := vscodePackageRoot(root)
	for _, directory := range []string{"out", "bin", ".vscode-test", "dist"} {
		if err := os.RemoveAll(filepath.Join(packageRoot, directory)); err != nil {
			return err
		}
	}

	return nil
}

func testVSCode(ctx context.Context, root string, environment []string) error {
	return testVSCodeCandidate(ctx, root, environment, nil)
}

func testVSCodeCandidate(ctx context.Context, root string, environment []string, verify func(acquiredFerretd) error) error {
	if _, err := syncFerretdProto(ctx, root, false, nil); err != nil {
		return err
	}

	if err := generateVSCodeProto(ctx, root, true); err != nil {
		return err
	}

	target, err := selectedTarget()
	if err != nil {
		return err
	}

	prepared, err := prepareVSCodeTarget(ctx, root, target)
	if err != nil {
		return err
	}

	if verify != nil {
		if err := verify(prepared.Acquired); err != nil {
			return err
		}
	}

	packageRoot := vscodePackageRoot(root)
	if err := runVSCodeScript(ctx, packageRoot, environment, "test"); err != nil {
		return err
	}

	fixtureDir, err := os.MkdirTemp("", "editorium-wire-host-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(fixtureDir)
	name := "wire-host"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	host := filepath.Join(fixtureDir, name)
	if err := runCommand(ctx, filepath.Join(root, "fixtures", "wire-host"), []string{"GOWORK=off"}, "go", "build", "-mod=readonly", "-o", host, "."); err != nil {
		return err
	}

	return runVSCodeScript(ctx, packageRoot, append(environment, "FERRETD_TEST_PATH="+prepared.StagedBinary, "FERRET_WIRE_HOST_PATH="+host), "test:integration")
}
