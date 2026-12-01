//go:build conformance

package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestEditorConformance(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	version, err := readFerretdVersion(root)
	if err != nil {
		t.Fatal(err)
	}
	revision, err := commandOutput(t.Context(), root, nil, "git", "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	lifetime, stop := signal.NotifyContext(t.Context(), os.Interrupt)
	defer stop()
	for _, editor := range strings.Split(os.Getenv("EDITORIUM_TEST_EDITORS"), ",") {
		for _, scenario := range conformance.Select(os.Getenv("CASE")) {
			t.Run(scenario.ID+"/"+editor, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(lifetime, 8*time.Minute)
				defer cancel()
				target := conformance.Target{Root: root, Editor: editor, DaemonVersion: version, Revision: strings.TrimSpace(revision)}
				target.Prepare = func(ctx context.Context, tmp string) (conformance.Host, error) {
					return prepareConformanceEditor(ctx, root, editor, tmp)
				}
				evidence, err := conformance.Run(ctx, target, scenario)
				t.Log("evidence:", evidence)
				if err != nil {
					t.Fatal(err)
				}
			})
		}
	}
}

func prepareConformanceEditor(ctx context.Context, root, editor, tmp string) (conformance.Host, error) {
	host, err := detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return conformance.Host{}, err
	}
	daemon, err := acquireFerretd(ctx, root, host, nil)
	if err != nil {
		return conformance.Host{}, err
	}
	switch editor {
	case "vscode":
		cmd, err := vscodeConformanceCommand(ctx, root)
		return conformance.Host{Command: cmd, Daemon: daemon.BinaryPath, LogDirectory: filepath.Join(tmp, "vscode-profile", "user-data", "logs")}, err
	case "jetbrains":
		return jetbrainsConformanceHost(root, tmp, host, daemon)
	default:
		return conformance.Host{}, fmt.Errorf("unknown conformance editor %q", editor)
	}
}
