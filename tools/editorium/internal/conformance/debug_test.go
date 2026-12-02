package conformance

import (
	"encoding/json"
	"slices"
	"testing"
)

func TestDebuggerCaseSelection(t *testing.T) {
	all := Select("debugger")
	seen := make(map[string]bool)
	for _, c := range all {
		if len(Select(c.ID)) != 1 {
			t.Errorf("%s cannot be selected independently", c.ID)
		}
		for _, contract := range c.contracts {
			seen[contract] = true
		}
	}
	for _, id := range []string{
		"lifecycle", "breakpoint", "frames", "locals", "parameters", "evaluate", "watch", "control",
		"nested", "collection-kinds", "lazy-pages", "unknown-size", "stale-inspection", "suspended-host-loss",
	} {
		if !seen["debugger."+id] {
			t.Errorf("missing contract %s", id)
		}
	}
	if len(Select("debugger.lazy-pages")) != 2 || len(Select("debugger.lazy")) != 0 {
		t.Fatal("paged subdomain selection should use complete dot-delimited segments")
	}
}

func TestDebuggerPageEvidence(t *testing.T) {
	value := func(name, display string) debugRow {
		return debugRow{Name: name, Display: &display, Kind: "value"}
	}
	rows := []debugRow{value("100", "100"), value("101", "101"), value("102", "102")}
	for _, scenario := range []struct {
		name string
		rows []debugRow
		ok   bool
	}{
		{"good", rows, true},
		{"missing", []debugRow{rows[0], rows[2]}, false},
		{"duplicate", []debugRow{rows[0], rows[1], rows[1]}, false},
		{"wrong value", []debugRow{rows[0], rows[1], value("102", "103")}, false},
	} {
		t.Run(scenario.name, func(t *testing.T) {
			if got := debugPageValid(scenario.rows, 100, true); got != scenario.ok {
				t.Fatalf("page check = %v, want %v", got, scenario.ok)
			}
		})
	}
	page := []debugPageRequest{{Filter: "indexed", Start: 100, Count: 3}}
	if !checkReadBudget(page, 10, 13, 100, 3) || checkReadBudget(page, 10, 14, 100, 3) ||
		checkReadBudget(append(slices.Clone(page), page...), 10, 13, 100, 3) ||
		checkReadBudget(page, 10, 13, 200, 3) {
		t.Fatal("accepted incomplete or excessive provider evidence")
	}
}

func TestDebuggerStaleInspectionEvidence(t *testing.T) {
	held := debugInspection{ID: "inspection", Frame: "same", Node: "row", Generation: 1, Sequence: 10, Rows: 100}
	other := held
	other.Generation++
	if !matchesInspection(held, held) || matchesInspection(other, held) {
		t.Fatal("accepted a request from a different stop generation")
	}
	other = held
	other.Frame = "caller"
	if matchesInspection(other, held) {
		t.Fatal("accepted a request from a different frame")
	}
	fresh, old := "777", "Array(1)"
	current := debugRow{Name: "0", Display: &fresh, Kind: "value"}
	obsolete := debugRow{Name: "0", Display: &old, Kind: "value"}
	if !checkStaleTree([]debugRow{current}) || checkStaleTree([]debugRow{obsolete}) ||
		checkStaleTree([]debugRow{current, obsolete}) {
		t.Fatal("accepted a replaced or appended obsolete variable")
	}
}

func TestDebuggerReleaseHistory(t *testing.T) {
	observed := []wireEvent{
		{Event: "connected", ID: 1}, {Event: "compile", ID: 1, Token: "fixture.fql"},
		{Event: "debugSession", ID: 1}, {Event: "debugStart", ID: 1},
		{Event: "connectionClosed", ID: 1}, {Event: "released", ID: 1},
	}
	bindings := []runtimeBinding{{id: 1, source: "fixture.fql", operation: "debug", debug: true, release: true}}
	if err := checkApplicationHistory("A", observed, bindings); err != nil {
		t.Fatal(err)
	}
	for name, events := range map[string][]wireEvent{
		"no release":     observed[:len(observed)-1],
		"wrong binding":  append(slices.Clone(observed[:len(observed)-1]), wireEvent{Event: "released", ID: 2}),
		"replayed Debug": append(slices.Clone(observed), wireEvent{Event: "debugStart", ID: 1}),
	} {
		t.Run(name, func(t *testing.T) {
			if err := checkApplicationHistory("A", events, bindings); err == nil {
				t.Fatal("invalid application history passed")
			}
		})
	}
}

func TestDebuggerTerminationEvidence(t *testing.T) {
	zero, failed, stop := 0, 1, 130
	exit := debugExit{PID: 10, Code: &zero}
	for _, tc := range []struct {
		end  debugEnd
		want string
	}{
		{debugEnd{ExitCode: &zero}, "completed"},
		{debugEnd{}, "failed"},
		{debugEnd{StopRequested: true, ShutdownRequested: true, ExitCode: &stop}, "cancelled"},
		{debugEnd{StopRequested: true, ShutdownRequested: true}, "cancelled"},
		{debugEnd{StopRequested: true, ShutdownRequested: true, ExitCode: &failed}, "failed"},
		{debugEnd{StopRequested: true}, "failed"},
		{debugEnd{StopRequested: true, ShutdownRequested: true, Diagnostic: "transport failed"}, "failed"},
		{debugEnd{StopRequested: true, ShutdownRequested: true, TransportFailure: "adapter rejected disconnect"}, "failed"},
		{debugEnd{ExitCode: &zero, TransportFailure: "transport failed"}, "failed"},
	} {
		if got := debugOutcome(tc.end, exit); got != tc.want {
			t.Fatalf("%+v: got %s, want %s", tc.end, got, tc.want)
		}
	}
	for _, bad := range []debugExit{{}, {Code: &failed}, {Code: &zero, Forced: true}, {Signal: "SIGKILL"}} {
		if debugOutcome(debugEnd{StopRequested: true, ShutdownRequested: true}, bad) != "failed" {
			t.Fatalf("accepted adapter exit %+v", bad)
		}
	}
	if !validAdapterExit(10, exit) || !validAdapterExit(10, debugExit{PID: 10, Code: &failed}) {
		t.Fatal("rejected independently observed adapter exit")
	}
	for _, bad := range []debugExit{{Code: &zero}, {PID: 11, Code: &zero}, {PID: 10}, {PID: 10, Signal: "SIGKILL"}, {PID: 10, Code: &failed, Forced: true}} {
		if validAdapterExit(10, bad) {
			t.Fatalf("accepted unconfirmed or forced adapter exit %+v", bad)
		}
	}
}

func TestDebuggerEventRequiresMatchingSession(t *testing.T) {
	h := newHistory[message]()
	for _, m := range []message{
		{Event: "adapterExit", Session: "previous", Data: json.RawMessage(`{"pid":11,"code":0}`)},
		{Event: "adapterExit", Session: "current", Data: json.RawMessage(`{"pid":12,"code":0}`)},
	} {
		if err := h.add(m); err != nil {
			t.Fatal(err)
		}
	}
	phase := ""
	s := debugSession{ctx: t.Context(), bridge: &bridge{received: h}, phase: &phase,
		current: &debugRecord{Launch: launch{Session: "current", PID: 12}}}
	var exit debugExit
	s.event(0, "adapterExit", &exit)
	if s.err != nil || !validAdapterExit(s.current.Launch.PID, exit) {
		t.Fatalf("expected the current session's adapter exit, got %+v (%v)", exit, s.err)
	}
}

func TestDebuggerReadHistoryIncludesIdleIntervals(t *testing.T) {
	first := debugPageRequest{Filter: "indexed", Count: 2}
	next := debugPageRequest{Filter: "indexed", Start: 2, Count: 2}
	phases := []debugRead{{Phase: "collapsed"}, {Phase: "first", After: 2, Pages: []debugPageRequest{first}}, {Phase: "next", Before: 2, After: 4, Pages: []debugPageRequest{next}}}
	events := []wireEvent{{Event: "page", ID: 1, Page: &first}, {Event: "page", ID: 1, Page: &next}, {Event: "released", ID: 1}}
	if !checkDebugReadHistory(events, 1, phases, 4) {
		t.Fatal("rejected the two measured pages")
	}
	leak := slices.Clone(phases)
	leak[2].Before++
	leak[2].After++
	if checkDebugReadHistory(events, 1, leak, 5) {
		t.Fatal("accepted a read between gestures")
	}
	if checkDebugReadHistory(events, 1, phases, 5) {
		t.Fatal("accepted a read after last expansion")
	}
	if checkDebugReadHistory(append(slices.Clone(events), events[0]), 1, phases, 4) {
		t.Fatal("accepted an extra page in drained history")
	}
}

func TestDebuggerUnknownTraversalRequiresEvidence(t *testing.T) {
	zero := 0
	for _, name := range []string{"named", "indexed"} {
		view := debugView{Name: name}
		if !validUnknownTraversal(&view, name, 2) || validUnknownTraversal(&view, name, 1) || validUnknownTraversal(nil, name, 2) {
			t.Fatal("incorrect unknown-size traversal for", name)
		}
		view.Count = &zero
		if validUnknownTraversal(&view, name, 2) {
			t.Fatal("accepted known zero for", name)
		}
	}
}

func TestDebuggerTreeAcrossDelivery(t *testing.T) {
	fresh, obsolete := "777", "Array(1)"
	row := debugRow{Kind: "value", Name: "0", Display: &fresh}
	old := debugRow{Kind: "value", Name: "0", Display: &obsolete}
	current := debugTreeSnapshot{"Array(1)", []debugRow{row}}
	pending := debugTreeSnapshot{"Rows", []debugRow{old}}
	if err := checkStaleSnapshots([]debugTreeSnapshot{pending, current, current}); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]debugTreeSnapshot{
		{pending}, {current, pending, current}, {current, {"Array(1)", []debugRow{old}}, current},
		{current, {"Array(1)", []debugRow{row, old}}, current}, {current, {"Array(1)", nil}},
	} {
		if checkStaleSnapshots(bad) == nil {
			t.Fatal("accepted contaminated or incomplete native history", bad)
		}
	}
}
