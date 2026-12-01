package conformance

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"slices"
	"strings"
	"testing"
)

func TestExecutionResultDistinguishesValueTypeAndPresence(t *testing.T) {
	for _, tc := range []struct {
		name, actual, want string
		present, pass      bool
	}{
		{"value", "42", "42", true, true},
		{"wrong value", "41", "42", true, false},
		{"wrong type", `"42"`, "42", true, false},
		{"null", "null", "null", true, true},
		{"absent", "", "", false, true},
		{"absent is not null", "", "null", false, false},
		{"null is not absent", "null", "", true, false},
		{"trailing output", "42\n43", "42", true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			terminal := executionTerminal{Outcome: "completed", ResultText: tc.actual, ResultPresent: tc.present, Raw: "native output"}
			got, err := checkExecutionResult(terminal, "completed", tc.want)
			if tc.pass && (err != nil || string(got) != tc.want) {
				t.Fatalf("result %q, error %v", got, err)
			}
			if !tc.pass && (err == nil || !strings.Contains(err.Error(), terminal.Raw)) {
				t.Fatalf("lost output in result mismatch: %v", err)
			}
		})
	}
}

func TestExecutionWireWorkingDirectoryPreservesLiteral(t *testing.T) {
	normalized := "app/override"
	original := "app/override/."
	for _, dir := range []string{normalized, original} {
		err := checkWireDirectory(&dir, original)
		if (err == nil) != (dir == original) {
			t.Fatalf("received %q: %v", dir, err)
		}
	}
	if err := checkWireDirectory(nil, " \t"); err != nil {
		t.Fatal(err)
	}
	if err := checkWireDirectory(&normalized, ""); err == nil {
		t.Fatal("accepted an unexpected Wire working directory")
	}
}

func TestExecutionCancelledCannotReportResult(t *testing.T) {
	terminal := executionTerminal{Outcome: "cancelled", ResultText: "null", ResultPresent: true}
	if _, err := checkExecutionResult(terminal, "cancelled", ""); err == nil {
		t.Fatal("cancelled Run accepted a successful result")
	}
}

func TestExecutionTerminalRequiresMatchingRun(t *testing.T) {
	b, driver := testBridge(t)
	go func() {
		defer driver.Close()
		enc := json.NewEncoder(driver)
		_ = enc.Encode(message{Event: "execution.terminal", Session: "sibling",
			Data: json.RawMessage(`{"outcome":"completed","resultPresent":true,"resultText":"73"}`)})
	}()
	var phase string
	s := executionSession{ctx: t.Context(), bridge: b, phase: &phase}
	record := &executionEvidence{ID: "target"}
	s.terminal(record, 0, "completed", "73")
	if !errors.Is(s.err, io.EOF) || record.Terminal == nil || record.Terminal.Outcome != "incomplete" {
		t.Fatalf("sibling result satisfied a missing terminal: %+v, %v", record, s.err)
	}
}

func TestExecutionCancellationRequiresItsOwnBindingRelease(t *testing.T) {
	events := newHistory[wireEvent]()
	for _, event := range []wireEvent{
		{Event: "connectionClosed", ID: 1},
		{Event: "released", ID: 1},
		{Event: "connectionClosed", ID: 2},
	} {
		if err := events.add(event); err != nil {
			t.Fatal(err)
		}
	}
	events.end(context.DeadlineExceeded)
	host := &fixture{events: events}
	if err := checkRelease(t.Context(), host, 1, 0); err != nil {
		t.Fatal(err)
	}
	if err := checkRelease(t.Context(), host, 2, 0); !errors.Is(err, context.DeadlineExceeded) ||
		!strings.Contains(err.Error(), "released") {
		t.Fatalf("cancellation passed without its own release: %v", err)
	}
}

func TestExecutionCatalogCoversAllContracts(t *testing.T) {
	covered := map[string]int{}
	for _, c := range Select("execution") {
		if c.execution == nil || len(c.files) == 0 || !slices.Contains(c.operations, "execution.start") ||
			len(Select(c.ID)) != 1 {
			t.Fatalf("incomplete case %s", c.ID)
		}
		for _, id := range c.contracts {
			covered[id]++
		}
	}
	for contract, count := range map[string]int{"local": 1, "wire": 1, "bindings": 1, "working-directory": 1,
		"result": 1, "compile-failure": 1, "runtime-failure": 1, "cancel": 2, "isolation": 2} {
		if got := covered["execution."+contract]; got != count {
			t.Errorf("execution.%s covered by %d cases, want %d", contract, got, count)
		}
	}
}
