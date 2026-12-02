package main

import (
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

func jetbrainsConformanceHost(root, tmp string, host ferretdTarget, daemon acquiredFerretd) (conformance.Host, error) {
	payload := filepath.Join(tmp, "ferretd")
	if err := copyFileAtomic(daemon.BinaryPath, filepath.Join(payload, host.Platform, host.Architecture, host.BinaryName), 0755); err != nil {
		return conformance.Host{}, err
	}
	if err := os.WriteFile(filepath.Join(payload, "version"), []byte(daemon.Version+"\n"), 0600); err != nil {
		return conformance.Host{}, err
	}
	dir := jetbrainsPackageRoot(root)
	args := []string{"--no-daemon", "--no-configuration-cache", "--console=plain", "-Pkotlin.compiler.execution.strategy=in-process", "conformanceTest"}
	native := conformance.Host{Daemon: daemon.BinaryPath, LogDirectory: filepath.Join(tmp, "ide", jetbrainsArchiveRoot, "*", "log_conformanceTest")}
	var cmd *exec.Cmd
	if runtime.GOOS == "windows" {
		cmd = exec.Command("cmd.exe", append([]string{"/d", "/c", "gradlew.bat"}, args...)...)
	} else {
		// Gradle writes daemon-<pid>.out.log in this private registry before
		// detaching its single-use daemon into a group with that same ID.
		registry := filepath.Join(tmp, "gradle-daemons")
		if err := os.Mkdir(registry, 0700); err != nil {
			return conformance.Host{}, err
		}
		args = append([]string{"-Dorg.gradle.daemon.registry.base=" + registry}, args...)
		native.DetachedGroups = func() ([]int, error) { return gradleDaemonGroups(os.DirFS(registry)) }
		cmd = exec.Command(filepath.Join(dir, "gradlew"), args...)
	}
	cmd.Dir = dir
	cmd.Env = append(cmd.Environ(), "ORG_GRADLE_PROJECT_conformancePayload="+payload, "ORG_GRADLE_PROJECT_conformanceSandbox="+filepath.Join(tmp, "ide"))
	native.Command = cmd
	return native, nil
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
