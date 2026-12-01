package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
)

type executionAdmission struct {
	Path, URI, Revision string
}

type executionTerminal struct {
	Outcome, Raw, ResultText string
	Runtime, Provider        string
	ResultPresent            bool
	ExitCode                 *int
}

type executionEvidence struct {
	ID          string
	Source      executionAdmission
	Runtime     string
	Admitted    bool
	Terminal    *executionTerminal
	Result      json.RawMessage `json:",omitempty"`
	WireBinding uint64          `json:",omitempty"`
	BlockToken  string          `json:",omitempty"`
	Cleanup     []string        `json:",omitempty"`
	WireEvents  []wireEvent     `json:",omitempty"`
}

func checkWireDirectory(received *string, want string) error {
	if strings.TrimSpace(want) == "" {
		if received == nil {
			return nil
		}
		return fmt.Errorf("Wire working directory %q, want omitted", *received)
	}
	if received == nil {
		return fmt.Errorf("Wire working directory omitted, want %q", want)
	}
	if *received != want {
		return fmt.Errorf("Wire working directory %q, want %q", *received, want)
	}
	return nil
}

func checkExecutionResult(terminal executionTerminal, outcome, want string) (json.RawMessage, error) {
	if terminal.Outcome != outcome {
		return nil, fmt.Errorf("outcome %q, want %q; output %q", terminal.Outcome, outcome, terminal.Raw)
	}
	if strings.Contains(terminal.Raw, "Ferret execution cleanup failed") || strings.Contains(terminal.Raw, "Ferret session cleanup failed") {
		return nil, fmt.Errorf("editor reported cleanup failure: %q", terminal.Raw)
	}
	if want == "" {
		if terminal.ResultPresent || terminal.ResultText != "" {
			return nil, fmt.Errorf("unexpected successful result %q; output %q", terminal.ResultText, terminal.Raw)
		}
		return nil, nil
	}
	if !terminal.ResultPresent {
		return nil, fmt.Errorf("missing successful result %s; output %q", want, terminal.Raw)
	}
	var actual, expected any
	raw := []byte(terminal.ResultText)
	if err := json.Unmarshal(raw, &actual); err != nil {
		return nil, fmt.Errorf("result %s, want %s; output %q", raw, want, terminal.Raw)
	}
	result := json.RawMessage(bytes.TrimSpace(raw))
	if json.Unmarshal([]byte(want), &expected) != nil || !reflect.DeepEqual(actual, expected) {
		return result, fmt.Errorf("result %s, want %s; output %q", raw, want, terminal.Raw)
	}
	return result, nil
}
