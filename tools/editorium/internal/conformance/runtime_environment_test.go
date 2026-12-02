package conformance

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestRuntimeTeardownDrainsLateBindings(t *testing.T) {
	source := filepath.Join("workspace", "new.fql")
	if mode := os.Getenv("EDITORIUM_TEST_WIRE_TEARDOWN"); mode != "" {
		write := json.NewEncoder(os.Stdout)
		for _, e := range []wireEvent{
			{Event: "ready"},
			{Event: "connected", ID: 1},
			{Event: "compile", ID: 1, Token: source},
			{Event: "runSession", ID: 1, Token: "new"},
			{Event: "runInvoked", ID: 1},
		} {
			if err := write.Encode(e); err != nil {
				t.Fatal(err)
			}
		}
		if _, err := io.Copy(io.Discard, os.Stdin); err != nil {
			t.Fatal(err)
		}
		if mode == "late" {
			if err := write.Encode(wireEvent{Event: "connected", ID: 2}); err != nil {
				t.Fatal(err)
			}
		}
		if err := write.Encode(wireEvent{Event: "engineClosed"}); err != nil {
			t.Fatal(err)
		}
		os.Exit(0) // The fixture protocol reserves stdout for JSON events.
	}

	for _, mode := range []string{"clean", "late"} {
		t.Run(mode, func(t *testing.T) {
			log, err := os.Create(filepath.Join(t.TempDir(), "wire.log"))
			if err != nil {
				t.Fatal(err)
			}
			defer log.Close()
			cmd := exec.Command(os.Args[0], "-test.run=^TestRuntimeTeardownDrainsLateBindings$")
			cmd.Env = append(os.Environ(), "EDITORIUM_TEST_WIRE_TEARDOWN="+mode)
			f, err := startFixtureCommand(cmd, log)
			if err != nil {
				t.Fatal(err)
			}
			app := &runtimeApplication{
				fixture: f, log: log,
				evidence: &runtimeApplicationEvidence{Name: "replacement", PID: f.child.cmd.Process.Pid},
				bindings: []runtimeBinding{{id: 1, operation: "run-1", source: source, runToken: "new"}},
			}
			environment := &runtimeEnvironment{apps: []*runtimeApplication{app}}
			closed := false
			defer func() {
				if !closed {
					environment.close(func(_ string, err error) { t.Error(err) })
				}
			}()
			if _, err := f.wait(t.Context(), "runInvoked", 1, ""); err != nil {
				t.Fatal(err)
			}
			before := f.events.snapshot()
			if err := checkApplicationHistory(app.evidence.Name, before, app.bindings); err != nil {
				t.Fatalf("history before shutdown: %v", err)
			}

			environment.close(func(resource string, problem error) {
				closed = true
				if !strings.Contains(resource, "Wire application replacement") {
					t.Errorf("unexpected teardown resource %q", resource)
				}
				if mode == "late" {
					if problem == nil || !strings.Contains(problem.Error(), "unexpected binding on application replacement") {
						t.Errorf("late connection did not fail teardown: %v", problem)
					}
				} else if problem != nil {
					t.Errorf("legitimate operation failed teardown: %v", problem)
				}
			})
			if !closed || f.events.terminalError() != io.EOF {
				t.Fatalf("teardown did not drain the fixture to EOF: %v", f.events.terminalError())
			}
			if len(app.evidence.Events) <= len(before) || app.evidence.Events[len(app.evidence.Events)-1].Event != "engineClosed" {
				t.Errorf("teardown evidence did not include fixture shutdown: %+v", app.evidence.Events)
			}
		})
	}
}
