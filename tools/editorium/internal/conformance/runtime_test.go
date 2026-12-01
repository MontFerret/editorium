package conformance

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRuntimeCaseSelection(t *testing.T) {
	want := []string{"runtime.configure", "runtime.discover", "runtime.select-default", "runtime.select-named",
		"runtime.config-change", "runtime.reload", "runtime.unavailable", "runtime.reconnect"}
	var ids, covered []string
	for _, c := range Select("runtime") {
		ids = append(ids, c.ID)
		covered = append(covered, c.contracts...)
		if c.runtime == nil {
			t.Fatalf("runtime case %q has no shared scenario", c.ID)
		}
	}
	for _, id := range want {
		if !slices.Contains(ids, id) || !slices.Contains(covered, id) {
			t.Errorf("missing case or contract %q", id)
		}
	}
	if len(ids) != len(want)+1 || len(Select("runtime.config-change")) != 2 || Matches("runtime.retry") {
		t.Fatalf("unexpected selection %v; retry requires a real discovery fault", ids)
	}
}

func TestRuntimeExpectations(t *testing.T) {
	t.Run("default and early adoption", func(t *testing.T) {
		replacement := runtimeCatalog{Default: "App-Canary", Entries: []entry{{"local", "native"}, {"App-Canary", "wire"}}}
		if err := checkCatalog(replacement, "local", map[string]string{"local": "native", "App-Canary": "wire"}); err == nil {
			t.Fatal("accepted a wrong default with the expected catalog entries")
		}
		if err := checkCatalog(replacement, "App-Canary", map[string]string{"local": "native", "App": "wire"}); err == nil {
			t.Fatal("accepted entries from a premature replacement")
		}
	})
	t.Run("provider and survival", func(t *testing.T) {
		actual := executionTerminal{Outcome: "completed", Runtime: "App", Provider: "wire", ResultPresent: true, ResultText: `"A"`}
		if _, err := checkRuntimeResult(actual, "App", "native", `"A"`); err == nil {
			t.Fatal("accepted the wrong provider")
		}
		actual.Outcome = "cancelled"
		if _, err := checkRuntimeResult(actual, "App", "wire", `"A"`); err == nil {
			t.Fatal("accepted cancellation of admitted work")
		}
		for _, event := range []wireEvent{{Event: "connected", ID: 1}, {Event: "connected", ID: 2}} {
			if err := checkApplicationBinding([]wireEvent{event}, 0, "B"); err == nil {
				t.Fatal("accepted a binding on the wrong application")
			}
		}
	})
	t.Run("ownership", func(t *testing.T) {
		a := runtimeProcess{PID: 10, Mode: "serve", Config: "a", Alive: true}
		b := runtimeProcess{PID: 11, Mode: "serve", Config: "b", Alive: true}
		processes := []runtimeProcess{a, b}
		if _, err := checkLiveProcess(processes, "serve", "b"); err == nil {
			t.Fatal("accepted ambiguous daemon ownership")
		}
		if err := checkReplacement(a, b, processes); err == nil {
			t.Fatal("accepted replacement before retiring the original")
		}
		processes[0].Alive = false
		if err := checkReplacement(a, b, processes); err != nil {
			t.Fatal(err)
		}
	})
	t.Run("release", func(t *testing.T) {
		f := &fixture{events: newHistory[wireEvent]()}
		if err := f.events.add(wireEvent{Event: "connectionClosed", ID: 2}); err != nil {
			t.Fatal(err)
		}
		f.events.end(context.Canceled)
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if err := checkRelease(ctx, f, 2, 0); err == nil || !strings.Contains(err.Error(), "released") {
			t.Fatalf("missing release was accepted: %v", err)
		}
	})
	t.Run("replay", func(t *testing.T) {
		source := filepath.Join("workspace", "new.fql")
		events := []wireEvent{{Event: "connected", ID: 1}, {Event: "compile", ID: 1, Token: source},
			{Event: "runSession", ID: 1, Token: "new"}, {Event: "runInvoked", ID: 1}}
		if err := checkReplay(events, source, "new", 1); err != nil {
			t.Fatal(err)
		}
		if err := checkReplay(append(events, wireEvent{Event: "runSession", ID: 2, Token: "old"}), source, "new", 1); err == nil {
			t.Fatal("accepted replay alongside the recovered operation")
		}
	})
	t.Run("cleanup diagnostics are scoped to direct host loss", func(t *testing.T) {
		events := []message{{Event: "execution.cleanup", Session: "run-1", Data: []byte(`{"raw":"Cleanup failed for held.fql"}`)}}
		lost := &executionEvidence{ID: "run-1"}
		if err := collectRuntimeCleanup(events, []*executionEvidence{lost}, lost.ID); err != nil || len(lost.Cleanup) != 1 {
			t.Fatalf("lost Run cleanup observation was discarded: %+v, %v", lost, err)
		}
		replacement := &executionEvidence{ID: "run-2"}
		events[0].Session = replacement.ID
		if err := collectRuntimeCleanup(events, []*executionEvidence{replacement}, lost.ID); err == nil {
			t.Fatal("accepted cleanup failure on the replacement Run")
		}
	})
}
