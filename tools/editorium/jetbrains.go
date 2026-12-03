package main

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

const (
	jetbrainsArchiveRoot        = "ferret-jetbrains"
	jetbrainsFerretdVersionFile = "version"
	maximumJetBrainsEntrySize   = 128 * 1024 * 1024
)

func runJetBrainsOperation(ctx context.Context, root, operation string) error {
	switch operation {
	case "prepare":
		return prepareJetBrainsFerretd(ctx, root, nil)
	case "build":
		return runJetBrainsGradle(ctx, root, "buildPlugin", "verifyPluginProjectConfiguration", "verifyPluginStructure")
	case "test":
		return testJetBrains(ctx, root, nil)
	case "lint":
		fixture := filepath.Join(root, "fixtures", "wire-host")
		files, err := commandOutput(ctx, fixture, nil, "gofmt", "-l", ".")
		if err != nil {
			return err
		}
		if strings.TrimSpace(files) != "" {
			return fmt.Errorf("unformatted Wire fixture files: %s", files)
		}
		if err := runCommand(ctx, fixture, []string{"GOWORK=off"}, "go", "vet", "-mod=readonly", "./..."); err != nil {
			return err
		}
		if _, err := syncFerretdProto(ctx, root, false, nil); err != nil {
			return err
		}

		if err := generateJetBrainsProto(ctx, root, true); err != nil {
			return err
		}

		return runJetBrainsGradle(ctx, root, "compileKotlin", "compileTestKotlin", "verifyPluginProjectConfiguration", "verifyPluginStructure", "verifyPlugin")
	case "clean":
		return cleanJetBrains(root)
	default:
		return fmt.Errorf("unknown JetBrains operation %q", operation)
	}
}

func testJetBrains(ctx context.Context, root string, environment []string) error {
	return testJetBrainsCandidate(ctx, root, environment, nil)
}

func testJetBrainsCandidate(ctx context.Context, root string, environment []string, verify func(acquiredFerretd) error) error {
	if _, err := syncFerretdProto(ctx, root, false, nil); err != nil {
		return err
	}

	if err := generateJetBrainsProto(ctx, root, true); err != nil {
		return err
	}

	prepared, err := prepareJetBrainsTestFerretd(ctx, root, nil)
	if err != nil {
		return err
	}

	if verify != nil {
		if err := verify(prepared); err != nil {
			return err
		}
	}

	if err := runJetBrainsGradleEnvironment(ctx, root, environment, "test"); err != nil {
		return err
	}

	environment = append(environment, "FERRETD_TEST_PATH="+prepared.BinaryPath)
	return runJetBrainsGradleEnvironment(
		ctx,
		root,
		environment,
		"ferretdIntegrationTest",
	)
}

func prepareJetBrainsTestFerretd(ctx context.Context, root string, client httpDoer) (acquiredFerretd, error) {
	target, err := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return acquiredFerretd{}, err
	}

	result, err := acquireFerretd(ctx, root, target, client)
	if err != nil {
		return acquiredFerretd{}, fmt.Errorf("prepare JetBrains integration-test daemon %s: %w", target.ID, err)
	}

	return result, nil
}

func packageJetBrains(ctx context.Context, root string) error {
	if err := runJetBrainsGradle(ctx, root, "buildPlugin", "verifyPluginProjectConfiguration", "verifyPluginStructure", "verifyPlugin"); err != nil {
		return err
	}
	return checkJetBrainsPackage(ctx, root)
}

func prepareJetBrainsFerretd(ctx context.Context, root string, client httpDoer) error {
	version, err := readFerretdVersion(root)
	if err != nil {
		return err
	}

	generatedRoot := jetbrainsGeneratedRoot(root)
	if err := os.MkdirAll(filepath.Dir(generatedRoot), 0o755); err != nil {
		return err
	}

	stagingRoot, err := os.MkdirTemp(filepath.Dir(generatedRoot), ".ferretd-stage-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(stagingRoot)

	for _, target := range ferretdTargets {
		binary, acquireErr := acquireFerretd(ctx, root, target, client)

		if acquireErr != nil {
			return fmt.Errorf("prepare JetBrains ferretd target %s: %w", target.ID, acquireErr)
		}

		mode := os.FileMode(0o644)
		if target.Unix {
			mode = 0o755
		}

		destination := filepath.Join(stagingRoot, target.Platform, target.Architecture, target.BinaryName)
		if err := copyFileAtomic(binary.BinaryPath, destination, mode); err != nil {
			return fmt.Errorf("stage JetBrains ferretd target %s: %w", target.ID, err)
		}
	}

	if err := writeFileAtomic(filepath.Join(stagingRoot, jetbrainsFerretdVersionFile), []byte(version+"\n"), 0o644); err != nil {
		return err
	}

	if err := replaceDirectoryAtomic(stagingRoot, generatedRoot); err != nil {
		return err
	}

	fmt.Printf("Prepared ferretd %s for JetBrains (%d targets): %s\n", version, len(ferretdTargets), generatedRoot)

	return nil
}

func checkJetBrainsPackage(ctx context.Context, root string) error {
	version, err := jetbrainsPluginVersion(root)
	if err != nil {
		return err
	}
	dir := filepath.Join(jetbrainsPackageRoot(root), "build", "distributions")
	name := jetbrainsArchiveRoot + "-" + version + ".zip"
	archives, err := filepath.Glob(filepath.Join(dir, "*.zip"))
	if err != nil {
		return err
	}
	path := filepath.Join(dir, name)
	if len(archives) != 1 || archives[0] != path {
		return fmt.Errorf("expected only %s in %s, found %v", name, dir, archives)
	}
	return checkJetBrainsArtifact(ctx, root, path, version, os.Getenv("JETBRAINS_RELEASE_COMMIT"))
}

func checkJetBrainsArtifact(ctx context.Context, root, path, version, commit string) error {
	if !regularFile(path) {
		return fmt.Errorf("missing regular plugin ZIP: %s", path)
	}
	since, err := jetbrainsProperty(root, "pluginSinceBuild")
	if err != nil {
		return err
	}
	resources := filepath.Join(jetbrainsPackageRoot(root), "src", "main", "resources")
	libraries, err := jetbrainsLibraryInventory(ctx, root)
	if err != nil {
		return err
	}
	if err := checkPluginDescriptor(path, resources, version, since, commit, libraries); err != nil {
		return err
	}
	// Reacquire verified bytes even when checking a downloaded or previously staged ZIP.
	daemonVersion, err := readFerretdVersion(root)
	if err != nil {
		return err
	}
	if err := validateJetBrainsArchiveWithSmoke(ctx, path, root, daemonVersion, nil, smokePackagedJetBrainsFerretd); err != nil {
		return err
	}
	fmt.Printf("Verified %s\n", path)
	return nil
}

func jetbrainsLibraryInventory(ctx context.Context, root string) (map[string]string, error) {
	dir, err := os.MkdirTemp("", "ferret-plugin-libraries-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "libraries.json")
	if err := runJetBrainsGradle(ctx, root, "pluginLibraryInventory", "-PlibraryInventoryFile="+path, "--no-configuration-cache", "--quiet"); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	var libraries map[string]string
	if err := json.Unmarshal(data, &libraries); err != nil {
		return nil, err
	}
	return libraries, nil
}

func validateJetBrainsArchiveWithSmoke(ctx context.Context, path, root, version string, client httpDoer, smoke func(context.Context, []byte, ferretdTarget, string) error) error {
	archive, err := zip.OpenReader(path)
	if err != nil {
		return err
	}
	defer archive.Close()

	prefix := jetbrainsArchiveRoot + "/ferretd/"
	entries := make(map[string]*zip.File)

	for _, file := range archive.File {
		if _, duplicate := entries[file.Name]; duplicate {
			return fmt.Errorf("duplicate JetBrains plugin entry: %s", file.Name)
		}

		entries[file.Name] = file
	}

	expected := make(map[string]ferretdTarget, len(ferretdTargets))
	for _, target := range ferretdTargets {
		name := prefix + filepath.ToSlash(filepath.Join(target.Platform, target.Architecture, target.BinaryName))
		expected[name] = target
	}

	versionEntry := prefix + jetbrainsFerretdVersionFile

	var actual []string
	for name, file := range entries {
		if !strings.HasPrefix(name, prefix) || file.FileInfo().IsDir() {
			continue
		}

		actual = append(actual, name)
	}

	var wanted []string
	for name := range expected {
		wanted = append(wanted, name)
	}

	wanted = append(wanted, versionEntry)
	sort.Strings(actual)
	sort.Strings(wanted)

	if strings.Join(actual, "\n") != strings.Join(wanted, "\n") {
		return fmt.Errorf("unexpected JetBrains ferretd contents: got %v, want %v", actual, wanted)
	}

	marker, err := readJetBrainsZipEntry(entries[versionEntry])
	if err != nil {
		return err
	}

	if string(marker) != version+"\n" {
		return fmt.Errorf("packaged JetBrains ferretd version is %q; expected %q", strings.TrimSpace(string(marker)), version)
	}

	for name, target := range expected {
		file := entries[name]
		contents, err := readJetBrainsZipEntry(file)
		if err != nil {
			return err
		}

		binary, err := acquireFerretd(ctx, root, target, client)
		if err != nil {
			return fmt.Errorf("verify JetBrains ferretd target %s: %w", target.ID, err)
		}
		original, err := os.ReadFile(binary.BinaryPath)
		if err != nil {
			return err
		}
		if !bytes.Equal(contents, original) {
			return fmt.Errorf("packaged JetBrains ferretd bytes differ for %s", target.ID)
		}

		if target.Unix && file.Mode().Perm() != 0o755 {
			return fmt.Errorf("packaged JetBrains ferretd mode for %s is %04o; expected 0755", target.ID, file.Mode().Perm())
		}

		if target.GoOS == runtime.GOOS && target.GoArch == runtime.GOARCH {
			if err := smoke(ctx, contents, target, version); err != nil {
				return err
			}
		}
	}

	return nil
}

func readJetBrainsZipEntry(file *zip.File) ([]byte, error) {
	if file == nil {
		return nil, fmt.Errorf("missing JetBrains plugin entry")
	}

	if file.UncompressedSize64 > maximumJetBrainsEntrySize || !file.Mode().IsRegular() {
		return nil, fmt.Errorf("JetBrains plugin entry is not a bounded regular file: %s", file.Name)
	}

	reader, err := file.Open()
	if err != nil {
		return nil, err
	}

	defer reader.Close()

	var buffer bytes.Buffer
	if err := copyLimited(&buffer, reader, maximumJetBrainsEntrySize, "JetBrains plugin entry"); err != nil {
		return nil, err
	}

	return buffer.Bytes(), nil
}

func smokePackagedJetBrainsFerretd(ctx context.Context, contents []byte, target ferretdTarget, version string) error {
	temporary, err := os.MkdirTemp("", "ferret-jetbrains-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(temporary)

	path := filepath.Join(temporary, target.BinaryName)
	mode := os.FileMode(0o644)
	if target.Unix {
		mode = 0o755
	}

	if err := os.WriteFile(path, contents, mode); err != nil {
		return err
	}

	return smokeFerretd(ctx, path, version)
}

func runJetBrainsGradle(ctx context.Context, root string, args ...string) error {
	return runJetBrainsGradleEnvironment(ctx, root, nil, args...)
}

func runJetBrainsGradleEnvironment(ctx context.Context, root string, environment []string, args ...string) error {
	packageRoot := jetbrainsPackageRoot(root)
	wrapper := "gradlew"

	if runtime.GOOS == "windows" {
		wrapper += ".bat"
	}

	args = jetBrainsGradleMode(args)
	return runCommand(ctx, packageRoot, environment, filepath.Join(packageRoot, wrapper), args...)
}

func jetBrainsGradleMode(args []string) []string {
	if os.Getenv("EDITORIUM_GRADLE_OFFLINE") == "1" {
		return append([]string{"--offline"}, args...)
	}
	return args
}

func jetbrainsPackageRoot(root string) string {
	return filepath.Join(root, "extensions", "jetbrains")
}

func jetbrainsGeneratedRoot(root string) string {
	return filepath.Join(jetbrainsPackageRoot(root), "build", "generated", "ferretd")
}

func cleanJetBrains(root string) error {
	return os.RemoveAll(filepath.Join(jetbrainsPackageRoot(root), "build"))
}
