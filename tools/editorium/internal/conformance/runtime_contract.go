package conformance

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"strings"
)

type runtimeCatalog struct {
	Default, Diagnostic string
	Entries             []entry
	Saved               []struct{ Name, Description string }
}

type runtimeProcess struct {
	Mode, Config string
	PID          int
	Alive        bool
}

type runtimeAction struct {
	Outcome, Diagnostic string
	Catalog             runtimeCatalog
}

type runtimeEvidence struct {
	Revisions    []runtimeRevision
	Catalogs     []runtimeCatalog
	Selections   []string
	Actions      []runtimeAction
	Processes    [][]runtimeProcess
	Debug        []runtimeDebugEvidence
	Applications []*runtimeApplicationEvidence
	LostRun      string `json:",omitempty"`
}

type runtimeRevision struct{ Path, SHA256 string }

type runtimeDebugEvidence struct {
	Launch  launch
	Stop    stop
	Locals  []variable
	Binding uint64
	Exited  int
}

type runtimeApplicationEvidence struct {
	Name, Endpoint string
	PID            int
	Lost           bool
	Events         []wireEvent
}

func checkCatalog(observed runtimeCatalog, wantDefault string, want map[string]string) error {
	actual := make(map[string]string, len(observed.Entries))
	for _, item := range observed.Entries {
		if _, exists := actual[item.Name]; exists {
			return fmt.Errorf("duplicate catalog entry %q", item.Name)
		}
		actual[item.Name] = item.Provider
	}
	if observed.Default != wantDefault || !maps.Equal(actual, want) {
		return fmt.Errorf("catalog default %q and entries %v, want %q and %v", observed.Default, actual, wantDefault, want)
	}
	return nil
}

func checkLiveProcess(processes []runtimeProcess, mode, config string) (runtimeProcess, error) {
	var result runtimeProcess
	for _, process := range processes {
		if process.Mode != mode || !process.Alive {
			continue
		}
		if result.PID != 0 || process.PID <= 0 || filepath.Clean(process.Config) != filepath.Clean(config) {
			return runtimeProcess{}, fmt.Errorf("ambiguous or mismatched %s children for %q: %+v", mode, config, processes)
		}
		result = process
	}
	if result.PID == 0 {
		return result, fmt.Errorf("no live %s child for %q: %+v", mode, config, processes)
	}
	return result, nil
}

func checkReplacement(before, after runtimeProcess, processes []runtimeProcess) error {
	for _, process := range processes {
		if process.PID == before.PID && !process.Alive && before.PID != after.PID && after.Alive {
			return nil
		}
	}
	return fmt.Errorf("replacement did not retire daemon %d and adopt a different live daemon: %+v", before.PID, processes)
}

type runtimeBinding struct {
	id                          uint64
	cursor                      int
	operation, source, runToken string
	debug                       bool
	release                     bool
}

func checkApplicationHistory(app string, events []wireEvent, bindings []runtimeBinding) error {
	type observation struct {
		binding  runtimeBinding
		want     []string
		seen     int
		closed   int
		released int
	}
	expected := make(map[uint64]*observation, len(bindings))
	for _, binding := range bindings {
		if binding.id == 0 || expected[binding.id] != nil {
			return fmt.Errorf("application %s reused binding %d for %s", app, binding.id, binding.operation)
		}
		want := []string{"connected", "compile", "runSession", "runInvoked"}
		if binding.debug {
			want = []string{"connected", "compile", "debugSession", "debugStart"}
		}
		expected[binding.id] = &observation{binding: binding, want: want}
	}
	for index, event := range events {
		switch event.Event {
		case "connected", "compile", "runSession", "runInvoked", "debugSession", "debugStart", "run":
		case "connectionClosed", "released":
			if binding := expected[event.ID]; binding != nil && binding.binding.release {
				if index < binding.binding.cursor || binding.seen != len(binding.want) {
					return fmt.Errorf("premature release for %s on application %s: %+v", binding.binding.operation, app, event)
				}
				if event.Event == "connectionClosed" {
					binding.closed++
				} else {
					binding.released++
				}
			}
			continue
		default:
			continue
		}
		seen := expected[event.ID]
		if seen == nil {
			return fmt.Errorf("unexpected binding on application %s: %+v", app, event)
		}
		binding := seen.binding
		if index < binding.cursor || seen.seen == len(seen.want) || event.Event != seen.want[seen.seen] ||
			(event.Event == "compile" && filepath.Clean(event.Token) != binding.source) ||
			(event.Event == "runSession" && event.Token != binding.runToken) {
			return fmt.Errorf("unexpected event for %s on application %s, binding %d: %+v", binding.operation, app, binding.id, event)
		}
		seen.seen++
	}
	for _, binding := range bindings {
		seen := expected[binding.id]
		if seen.seen != len(seen.want) {
			return fmt.Errorf("application %s is missing %v for %s, binding %d", app, seen.want[seen.seen:], binding.operation, binding.id)
		}
		if binding.release && (seen.closed != 1 || seen.released != 1) {
			return fmt.Errorf("application %s binding %d: got %d closes and %d releases, want one each", app, binding.id, seen.closed, seen.released)
		}
	}
	return nil
}

func diagnosticMatches(raw string, indicators ...string) bool {
	lower := strings.ToLower(raw)
	for _, text := range indicators {
		if strings.Contains(lower, text) {
			return true
		}
	}
	return false
}

func checkRuntimeResult(terminal executionTerminal, runtimeName, provider, want string) (json.RawMessage, error) {
	result, err := checkExecutionResult(terminal, "completed", want)
	if err != nil {
		return result, err
	}
	if terminal.Runtime != runtimeName || terminal.Provider != provider {
		return result, fmt.Errorf("Run used %q (%q), want %q (%q)", terminal.Runtime, terminal.Provider, runtimeName, provider)
	}
	return result, nil
}

func collectRuntimeCleanup(messages []message, records []*executionEvidence, lostRun string) error {
	runs := make(map[string]*executionEvidence, len(records))
	for _, record := range records {
		runs[record.ID] = record
		if record.Terminal != nil {
			for _, line := range strings.Split(record.Terminal.Raw, "\n") {
				if diagnosticMatches(line, "warning: ferret execution cleanup failed", "warning: ferret session cleanup failed") {
					record.Cleanup = append(record.Cleanup, line)
				}
			}
		}
	}
	var result error
	for _, event := range messages {
		if event.Event != "execution.cleanup" {
			continue
		}
		var value struct{ Raw string }
		err := json.Unmarshal(event.Data, &value)
		if record := runs[event.Session]; err == nil && record != nil && value.Raw != "" {
			record.Cleanup = append(record.Cleanup, value.Raw)
		} else {
			result = errors.Join(result, fmt.Errorf("unattributed Run cleanup %q: %s", event.Session, event.Data), err)
		}
	}
	for _, record := range records {
		// The forced host exit cannot acknowledge release. Reconnect checks the Run
		// lease through Reload, the old daemon's exit and the replacement binding.
		if record.ID != lostRun && len(record.Cleanup) != 0 {
			result = errors.Join(result, fmt.Errorf("Run %s reported unexpected cleanup errors: %v", record.ID, record.Cleanup))
		}
	}
	return result
}
