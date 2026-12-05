package main

import (
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

const vimMinimumVersion = 9000000

func vimRoot(root string) string { return filepath.Join(root, "extensions", "vim") }
func vimDist(root string) string { return filepath.Join(root, ".dist", "vim") }

func vimCommand(ctx context.Context, root, directory, script string, environment ...string) (*exec.Cmd, error) {
	executable := os.Getenv("EDITORIUM_VIM")
	if executable == "" {
		executable = "vim"
	}
	path, err := exec.LookPath(executable)
	if err != nil {
		return nil, fmt.Errorf("Vim 9 console executable (EDITORIUM_VIM): %w", err)
	}
	path, err = filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	tests := filepath.Join(vimRoot(root), "test")
	cmd := exec.CommandContext(ctx, path, "-N", "-u", filepath.Join(tests, "startup.vim"), "-U", "NONE", "-i", "NONE", "-n", "-es", "-V1", "-S", filepath.Join(tests, script+".vim"))
	cmd.Dir = directory
	cmd.Env = append(cmd.Environ(),
		"HOME="+directory, "USERPROFILE="+directory, "XDG_CONFIG_HOME="+directory,
		"XDG_DATA_HOME="+directory, "XDG_STATE_HOME="+directory, "XDG_CACHE_HOME="+directory,
		"VIM=", "VIMRUNTIME=", "VIMINIT=", "EXINIT=", "GVIMINIT=", "MYVIMRC=", "MYGVIMRC=",
		"EDITORIUM_VIM_RUNTIME=", "EDITORIUM_VIM_PACKPATH=", "EDITORIUM_VIM_OUTPUT=")
	cmd.Env = append(cmd.Env, environment...)
	return cmd, nil
}

func runVimScript(ctx context.Context, root, directory, script string, environment ...string) ([]byte, error) {
	timeout := 30 * time.Second
	if script == "native" {
		// The watchdog regressions exercise three real eight-second deadlines.
		timeout = 60 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd, err := vimCommand(ctx, root, directory, script, environment...)
	if err != nil {
		return nil, err
	}
	output, err := cmd.CombinedOutput()
	if err != nil {
		err = fmt.Errorf("Vim %s: %w\n%s", script, errors.Join(err, ctx.Err()), output)
	}
	return output, err
}

func probeVim(ctx context.Context, root, directory string, requireChannel bool) (int, error) {
	output := filepath.Join(directory, "vim-probe.json")
	if _, err := runVimScript(ctx, root, directory, "probe", "EDITORIUM_VIM_OUTPUT="+output); err != nil {
		return 0, err
	}
	var probe struct {
		Version                  int
		Classic, Syntax, Channel int
	}
	if err := readVimJSON(output, &probe); err != nil {
		return 0, err
	}
	if probe.Classic != 1 || probe.Syntax != 1 || !validVimVersion(probe.Version) || requireChannel && probe.Channel != 1 {
		return 0, fmt.Errorf("expected classic Vim 9.x with syntax support (conformance requires +channel), observed %+v", probe)
	}
	return probe.Version, nil
}

func validVimVersion(version int) bool {
	return version >= vimMinimumVersion && version < 10000000
}

func readVimJSON(path string, result any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(data, result); err != nil {
		return fmt.Errorf("read Vim result %s: %w", filepath.Base(path), err)
	}
	return nil
}

func runVimOperation(ctx context.Context, root, operation string) error {
	switch operation {
	case "prepare":
		daemon, err := prepareVimRuntime(ctx, root)
		if err == nil {
			fmt.Println("Vim bridge:", vimDevelopmentBridge(root))
			fmt.Println("Vim ferretd:", daemon.BinaryPath)
		}
		return err
	case "test":
		return testVim(ctx, root, nil, nil)
	case "lint":
		return errors.Join(testVimBridge(ctx, root, true), runVimNative(ctx, root, nil, nil))
	case "clean":
		return os.RemoveAll(vimDist(root))
	default:
		return fmt.Errorf("extension vim does not implement %s", operation)
	}
}

type vimNativeResult struct {
	Version int
	Tests   []struct {
		Name   string
		Errors []string
	}
}

type vimTestCase struct {
	Name    string   `xml:"name,attr"`
	Class   string   `xml:"classname,attr"`
	Failure []string `xml:"failure,omitempty"`
}

func testVim(ctx context.Context, root string, environment []string, record func(acquiredFerretd) error) error {
	daemon, err := prepareVimRuntime(ctx, root)
	if err != nil {
		return err
	}
	if record != nil {
		if err := record(daemon); err != nil {
			return err
		}
	}
	if err := buildVimCatalogProxy(ctx, root); err != nil {
		return err
	}
	runtimeEnv := []string{
		"EDITORIUM_VIM_BUILT=" + vimDevelopmentBridge(root), "EDITORIUM_VIM_DAEMON=" + daemon.BinaryPath,
		"EDITORIUM_VIM_CATALOG_PROXY=" + vimCatalogProxy(root), "EDITORIUM_VIM_PROXY_DAEMON=" + daemon.BinaryPath,
	}
	return errors.Join(testVimBridge(ctx, root, false, append(runtimeEnv, "EDITORIUM_VIM_RUNTIME="+vimRoot(root))...),
		runVimNative(ctx, root, environment, runtimeEnv))
}

func prepareVimRuntime(ctx context.Context, root string) (acquiredFerretd, error) {
	target, err := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return acquiredFerretd{}, err
	}
	daemon, err := acquireFerretd(ctx, root, target, nil)
	if err != nil {
		return acquiredFerretd{}, err
	}
	return daemon, buildVimBridge(ctx, root, target, vimDevelopmentBridge(root))
}

func runVimNative(ctx context.Context, root string, environment, runtimeEnv []string) (err error) {
	directory, err := os.MkdirTemp("", "editorium-vim-native-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(directory)) }()
	version, err := probeVim(ctx, root, directory, false)
	if err != nil {
		return err
	}
	output := filepath.Join(directory, "native-result.json")
	log, runErr := runVimScript(ctx, root, directory, "native", append([]string{
		"EDITORIUM_VIM_RUNTIME=" + vimRoot(root), "EDITORIUM_VIM_OUTPUT=" + output,
		"EDITORIUM_VIM_DAEMON=", "EDITORIUM_VIM_BUILT=",
	}, runtimeEnv...)...)
	var reports, expected string
	for _, entry := range environment {
		key, value, _ := strings.Cut(entry, "=")
		switch key {
		case "EDITORIUM_NATIVE_REPORTS":
			reports = value
		case "EDITORIUM_NATIVE_EDITOR_VERSION":
			expected = value
		}
	}
	if reports != "" {
		err = os.WriteFile(filepath.Join(reports, "vim-native.log"), log, 0o600)
	}
	var result vimNativeResult
	if readErr := readVimJSON(output, &result); readErr != nil {
		return errors.Join(err, runErr, readErr)
	}
	if result.Version != version {
		return errors.Join(err, runErr, fmt.Errorf("Vim test version %d differs from probe %d", result.Version, version))
	}
	if expected != "" && expected != strconv.Itoa(version) {
		err = errors.Join(err, fmt.Errorf("native Vim version %d differs from planned %s", version, expected))
	}
	err = errors.Join(err, runErr, reportVimNative(reports, result, len(runtimeEnv) > 0))
	if err == nil {
		fmt.Printf("Vim %d: %d native tests passed\n", version, len(result.Tests))
	}
	return err
}

func reportVimNative(reports string, result vimNativeResult, runtimeTests bool) error {
	suite := struct {
		XMLName  xml.Name      `xml:"testsuite"`
		Name     string        `xml:"name,attr"`
		Version  int           `xml:"version,attr"`
		Tests    int           `xml:"tests,attr"`
		Failures int           `xml:"failures,attr"`
		Cases    []vimTestCase `xml:"testcase"`
	}{Name: "Vim", Version: result.Version, Tests: len(result.Tests)}
	expected := map[string]bool{"Recognition": true, "FiletypeOverride": true, "BufferOptions": true, "Syntax": true, "Latin1Syntax": true}
	if runtimeTests {
		for _, name := range []string{"Commands", "SaveAndRun", "WriteModifiedAgain", "FailuresAndRecovery",
			"CancellationAndReload", "Configuration", "BufferDeletion", "OutputCancellation",
			"IntegerBindings", "SavedRevision", "ReloadAfterDaemonExit", "Shutdown", "LanguageDiagnostics", "LanguageInteractions",
			"LanguagePositions", "LanguageInputOutline", "LanguageWatchdog", "LanguageStaleness", "LanguageDependencies", "LanguageExecution", "DebugAdmission", "DebugInspection", "DebugSiblings", "DebugPauseAndPresentation"} {
			expected[name] = true
		}
	}
	var err error
	for _, test := range result.Tests {
		if !expected[test.Name] {
			err = errors.Join(err, fmt.Errorf("unexpected or duplicate Vim test %s", test.Name))
		}
		delete(expected, test.Name)
		if len(test.Errors) != 0 {
			suite.Failures++
			for _, failure := range test.Errors {
				err = errors.Join(err, fmt.Errorf("%s: %s", test.Name, failure))
			}
		}
		suite.Cases = append(suite.Cases, vimTestCase{Name: test.Name, Class: suite.Name, Failure: test.Errors})
	}
	if len(expected) != 0 {
		err = errors.Join(err, fmt.Errorf("incomplete Vim test inventory: missing %v", expected))
	}
	if reports != "" {
		data, encodeErr := xml.MarshalIndent(suite, "", "  ")
		if encodeErr != nil {
			return errors.Join(err, encodeErr)
		}
		err = errors.Join(err, os.WriteFile(filepath.Join(reports, "vim.xml"), data, 0o600))
	}
	return err
}
