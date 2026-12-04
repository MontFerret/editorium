package main

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func jetbrainsConformanceHost(_ context.Context, root, tmp string, host ferretdTarget, daemon acquiredFerretd) (conformance.Host, error) {
	payload := filepath.Join(tmp, "ferretd")
	if err := copyFileAtomic(daemon.BinaryPath, filepath.Join(payload, host.Platform, host.Architecture, host.BinaryName), 0755); err != nil {
		return conformance.Host{}, err
	}
	if err := os.WriteFile(filepath.Join(payload, "version"), []byte(daemon.Version+"\n"), 0600); err != nil {
		return conformance.Host{}, err
	}
	cmd, groups, err := jetbrainsConformanceGradle(root, tmp, "conformanceTest")
	if err != nil {
		return conformance.Host{}, err
	}
	cmd.Env = append(cmd.Environ(), "ORG_GRADLE_PROJECT_conformancePayload="+payload, "ORG_GRADLE_PROJECT_conformanceSandbox="+filepath.Join(tmp, "ide"))
	return conformance.Host{
		Command: cmd, Daemon: daemon.BinaryPath, DetachedGroups: groups,
		LogDirectory: filepath.Join(tmp, "ide", jetbrainsArchiveRoot, "*", "log_conformanceTest"),
	}, nil
}

func prepareJetBrainsConformance(ctx context.Context, root string) (err error) {
	tmp, err := os.MkdirTemp("", "editorium-gradle-prepare-")
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, os.RemoveAll(tmp)) }()
	cmd, groups, err := jetbrainsConformanceGradle(root, tmp, "testClasses")
	if err != nil {
		return err
	}
	cmd.Stdout, cmd.Stderr = os.Stdout, os.Stderr
	return conformance.PrepareCommand(ctx, cmd, groups)
}

func jetbrainsConformanceGradle(root, tmp, task string) (*exec.Cmd, func() ([]int, error), error) {
	dir := jetbrainsPackageRoot(root)
	// Match the traced compiler budget used by CodeQL. The default Gradle
	// heap can exhaust itself before the first freshly compiled case.
	args := []string{"--no-daemon", "--no-configuration-cache", "--console=plain", "--max-workers=2",
		"-Dorg.gradle.jvmargs=-Xmx3g -XX:MaxMetaspaceSize=1g",
		"-Pkotlin.compiler.execution.strategy=in-process", task}
	args = jetBrainsGradleMode(args)
	if runtime.GOOS == "windows" {
		cmd := exec.Command("cmd.exe", append([]string{"/d", "/c", "gradlew.bat"}, args...)...)
		cmd.Dir = dir
		return cmd, nil, nil
	}
	// Gradle writes each detached single-use daemon's PID to this private registry.
	registry := filepath.Join(tmp, "gradle-daemons")
	if err := os.Mkdir(registry, 0700); err != nil {
		return nil, nil, err
	}
	args = append([]string{"-Dorg.gradle.daemon.registry.base=" + registry}, args...)
	cmd := exec.Command(filepath.Join(dir, "gradlew"), args...)
	cmd.Dir = dir
	return cmd, func() ([]int, error) { return gradleDaemonGroups(os.DirFS(registry)) }, nil
}

func gradleDaemonGroups(registry fs.FS) ([]int, error) {
	var groups []int
	var invalid error
	err := fs.WalkDir(registry, ".", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		base := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasPrefix(base, "daemon-") || !strings.HasSuffix(base, ".out.log") {
			return nil
		}
		identifier := strings.TrimSuffix(strings.TrimPrefix(base, "daemon-"), ".out.log")
		pid, err := strconv.ParseInt(identifier, 10, 32)
		if err != nil || pid <= 1 || identifier != strconv.FormatInt(pid, 10) {
			invalid = errors.Join(invalid, fmt.Errorf("cannot identify detached Gradle group from %q", name))
			return nil
		}
		groups = append(groups, int(pid))
		return nil
	})
	return groups, errors.Join(err, invalid)
}
