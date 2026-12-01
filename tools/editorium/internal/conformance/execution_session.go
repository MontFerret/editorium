package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

type executionSession struct {
	ctx                            context.Context
	bridge                         *bridge
	host                           *fixture
	workspace, application, config string
	phase                          *string
	err                            error
	evidence                       []*executionEvidence
}

func (s *executionSession) require(ok bool, format string, args ...any) {
	if !ok && s.err == nil {
		s.err = fmt.Errorf(format, args...)
	}
}

func (s *executionSession) call(method string, params any, result any) {
	if s.err == nil {
		*s.phase = method
		s.err = s.bridge.call(s.ctx, method, params, result)
	}
}

func (s *executionSession) open(file string) (d observation) {
	return s.openAt(filepath.Join(s.workspace, "execution", file))
}

func (s *executionSession) openAt(path string) (d observation) {
	s.call("document.open", map[string]string{"path": path}, &d)
	s.require(d.Path == path && d.URI != "" && d.Handle != "" && d.Revision != "" && !d.Dirty, "invalid open observation for %s: %+v", path, d)
	return d
}

func (s *executionSession) edit(d observation, text string) (edited observation) {
	s.call("document.edit", map[string]string{"handle": d.Handle, "revision": d.Revision, "text": text}, &edited)
	s.require(edited.Path == d.Path && edited.URI == d.URI && edited.Handle == d.Handle && edited.Revision != d.Revision && edited.Dirty && edited.Text == text,
		"editor did not retain live edit for %s: %+v", d.Path, edited)
	return edited
}

func (s *executionSession) saved(d observation) {
	if s.err == nil {
		data, err := os.ReadFile(d.Path)
		s.require(err == nil && string(data) == d.Text, "saved source %s = %q (%v), want %q", d.Path, data, err, d.Text)
	}
}

func (s *executionSession) configure() {
	s.call("configure", map[string]string{"path": s.config}, nil)
}

func (s *executionSession) start(d observation, runtime, dir string, bindings map[string]any) (record *executionEvidence, cursor int) {
	record, cursor = s.startRun(d, &runtime, dir, bindings)
	s.admission(record, cursor)
	return
}

func (s *executionSession) startRun(d observation, selector *string, dir string, bindings map[string]any) (record *executionEvidence, cursor int) {
	id := fmt.Sprintf("run-%d", len(s.evidence)+1)
	record = &executionEvidence{ID: id, Source: executionAdmission{d.Path, d.URI, d.Revision}}
	if s.err != nil {
		return
	}
	s.evidence = append(s.evidence, record)
	cursor = s.bridge.received.cursor()
	var returned struct{ ID string }
	if bindings == nil {
		bindings = map[string]any{}
	}
	params := map[string]any{"id": id, "handle": d.Handle, "revision": d.Revision,
		"workingDirectory": dir, "bindings": bindings}
	if selector != nil {
		params["runtime"] = *selector
		record.Runtime = *selector
	}
	s.call("execution.start", params, &returned)
	s.require(returned.ID == id, "start returned ID %q, want %q", returned.ID, id)
	return
}

func (s *executionSession) admission(record *executionEvidence, cursor int) {
	if s.err == nil {
		*s.phase = "execution admission"
		var admitted executionAdmission
		s.err = s.bridge.event(s.ctx, cursor, "execution.admitted", record.ID, &admitted)
		record.Admitted = s.err == nil
		s.require(admitted == record.Source, "Run %s admitted a different source: %+v, want %+v", record.ID, admitted, record.Source)
	}
}

func (s *executionSession) terminal(record *executionEvidence, cursor int, outcome, want string) {
	if s.err != nil {
		return
	}
	terminal := s.observeTerminal(record, cursor)
	if s.err != nil {
		return
	}
	record.Result, s.err = checkExecutionResult(terminal, outcome, want)
	provider := "native"
	if record.Runtime == wireRuntime {
		provider = "wire"
	}
	s.require(terminal.Runtime == record.Runtime && terminal.Provider == provider,
		"Run %s used %q (%q), want %q (%q); output %q", record.ID, terminal.Runtime, terminal.Provider, record.Runtime, provider, terminal.Raw)
}

func (s *executionSession) observeTerminal(record *executionEvidence, cursor int) executionTerminal {
	var terminal executionTerminal
	if s.err != nil {
		return terminal
	}
	*s.phase = "execution terminal"
	if err := s.bridge.event(s.ctx, cursor, "execution.terminal", record.ID, &terminal); err != nil {
		terminal = executionTerminal{Outcome: "incomplete", Raw: err.Error()}
		s.err = err
	}
	record.Terminal = &terminal
	return terminal
}

func (s *executionSession) observeOptionalAdmission(record *executionEvidence, cursor int) {
	for _, event := range s.bridge.received.snapshot()[cursor:] {
		if event.Event != "execution.admitted" || event.Session != record.ID {
			continue
		}
		var admitted executionAdmission
		if err := json.Unmarshal(event.Data, &admitted); err != nil {
			s.err = err
			return
		}
		s.require(!record.Admitted && admitted == record.Source, "Run %s had unexpected admission %+v", record.ID, admitted)
		record.Admitted = true
	}
}

func (s *executionSession) run(d observation, runtime, dir string, bindings map[string]any, want string) {
	record, cursor := s.start(d, runtime, dir, bindings)
	s.terminal(record, cursor, "completed", want)
}

func (s *executionSession) wireCursor() int { return s.host.events.cursor() }

func (s *executionSession) wireEvent(cursor int, name string, id uint64, token string) (event wireEvent) {
	if s.err == nil {
		*s.phase = "Wire " + name
		event, s.err = s.host.eventAfter(s.ctx, cursor, name, id, token)
	}
	return
}

func (s *executionSession) binding(record *executionEvidence, cursor int) uint64 {
	id := s.wireEvent(cursor, "compile", 0, record.Source.Path).ID
	s.require(id != 0, "compile for %s lacks a binding ID", record.Source.Path)
	s.wireEvent(cursor, "connected", id, "")
	record.WireBinding = id
	return id
}

func (s *executionSession) release(record *executionEvidence, cursor int) {
	if s.err == nil {
		*s.phase = "Wire release"
		s.err = checkRelease(s.ctx, s.host, record.WireBinding, cursor)
	}
	for _, e := range s.host.events.snapshot() {
		if e.ID != 0 && e.ID == record.WireBinding || record.BlockToken != "" &&
			(e.Token == record.BlockToken || e.Token == "block:"+record.BlockToken) {
			record.WireEvents = append(record.WireEvents, e)
		}
	}
}

func (s *executionSession) barrier(action, name string) {
	if s.err == nil {
		*s.phase = "Wire " + action + " " + name
		s.bridge.trace("Wire control: %s %s\n", action, name)
		s.err = s.host.control(action, name)
	}
}

func (s *executionSession) arm(name string) int {
	cursor := s.wireCursor()
	s.barrier("arm", name)
	s.wireEvent(cursor, "armed", 0, name)
	return cursor
}

func (s *executionSession) stop(record *executionEvidence) {
	var stopped struct{ ID string }
	s.call("execution.stop", map[string]string{"id": record.ID}, &stopped)
	s.require(stopped.ID == record.ID, "Stop returned ID %q, want %q", stopped.ID, record.ID)
}

func (s *executionSession) noWireEvent(cursor int, id uint64, event, token string) {
	for _, e := range s.host.events.snapshot()[cursor:] {
		s.require(e.Event != event || id != 0 && e.ID != id || token != "" && e.Token != token,
			"unexpected Wire %s for binding %d / %q: %+v", event, id, token, e)
	}
}

func (s *executionSession) probe() {
	if s.err != nil {
		return
	}
	*s.phase = "Wire survival probe"
	cursor := s.wireCursor()
	cmd := exec.CommandContext(s.ctx, s.host.binary, "-probe", s.host.endpoint)
	out, err := cmd.CombinedOutput()
	s.require(err == nil && strings.TrimSpace(string(out)) == "73", "fresh Wire query returned %q: %v", out, err)
	s.bridge.trace("Wire survival query returned %s\n", out)
	id := s.wireEvent(cursor, "run", 0, "survival.fql").ID
	s.wireEvent(cursor, "connected", id, "")
	s.wireEvent(cursor, "connectionClosed", id, "")
	s.wireEvent(cursor, "released", id, "")
	s.noWireEvent(0, 0, "engineClosed", "")
}

func (s *executionSession) writeMarker(dir, value string) {
	if s.err == nil {
		if s.err = os.MkdirAll(dir, 0700); s.err == nil {
			s.err = os.WriteFile(filepath.Join(dir, "marker.txt"), []byte(value), 0600)
		}
	}
}
