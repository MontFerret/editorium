package conformance

import (
	"context"
	"io"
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
	wantTransitions := []string{
		"runtime.config-change", "runtime.config-change.contents", "runtime.config-change.contents.run-first",
		"runtime.config-change.contents.idle.run-first", "runtime.config-change.contents.idle.debug-first",
	}
	var transitions []string
	for _, c := range Select("runtime.config-change") {
		transitions = append(transitions, c.ID)
		if !slices.Equal(c.contracts, []string{"runtime.config-change", "runtime.reload"}) {
			t.Errorf("transition %q reports contracts %v", c.ID, c.contracts)
		}
	}
	if len(ids) != len(want)+len(wantTransitions)-1 || !slices.Equal(transitions, wantTransitions) || Matches("runtime.retry") {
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

func TestRuntimeCompleteWireHistory(t *testing.T) {
	source := filepath.Join("workspace", "new.fql")
	binding := runtimeBinding{id: 2, operation: "run-2", source: source, runToken: "new"}
	operation := []wireEvent{{Event: "connected", ID: 2}, {Event: "compile", ID: 2, Token: source},
		{Event: "runSession", ID: 2, Token: "new"}, {Event: "runInvoked", ID: 2}}
	t.Run("late event after a rejected launch", func(t *testing.T) {
		history := newHistory[wireEvent]()
		if err := checkApplicationHistory("replacement", history.snapshot(), nil); err != nil {
			t.Fatalf("empty snapshot: %v", err)
		}
		if err := history.add(wireEvent{Event: "connected", ID: 1}); err != nil {
			t.Fatal(err)
		}
		history.end(io.EOF)
		if err := checkApplicationHistory("replacement", history.snapshot(), nil); err == nil ||
			!strings.Contains(err.Error(), "unexpected binding") {
			t.Fatalf("accepted the delayed rejected-launch binding: %v", err)
		}
	})
	t.Run("wrong application", func(t *testing.T) {
		if err := checkApplicationHistory("wrong", operation, nil); err == nil || !strings.Contains(err.Error(), "wrong") {
			t.Fatalf("accepted an operation on the wrong application: %v", err)
		}
	})
	t.Run("replacement replay", func(t *testing.T) {
		for _, extra := range []wireEvent{{Event: "runInvoked", ID: 2}, {Event: "connected", ID: 3}} {
			if err := checkApplicationHistory("replacement", append(slices.Clone(operation), extra), []runtimeBinding{binding}); err == nil {
				t.Fatalf("accepted replay alongside the recovered operation: %+v", extra)
			}
		}
	})
	t.Run("operation before its action cursor", func(t *testing.T) {
		later := binding
		later.cursor = 1
		if err := checkApplicationHistory("replacement", operation, []runtimeBinding{later}); err == nil {
			t.Fatal("accepted a binding from before the action")
		}
	})
	t.Run("legitimate later operation", func(t *testing.T) {
		history := newHistory[wireEvent]()
		if err := history.add(wireEvent{Event: "ready"}); err != nil {
			t.Fatal(err)
		}
		later := binding
		later.cursor = history.cursor()
		for _, event := range operation {
			if err := history.add(event); err != nil {
				t.Fatal(err)
			}
		}
		history.end(io.EOF)
		if err := checkApplicationHistory("replacement", history.snapshot(), []runtimeBinding{later}); err != nil {
			t.Fatal(err)
		}
	})
}
