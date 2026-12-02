package conformance

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

type debugSession struct {
	ctx       context.Context
	bridge    *bridge
	workspace string
	phase     *string
	fixtures  *runtimeEnvironment
	evidence  *debugEvidence
	app       *runtimeApplication
	current   *debugRecord
	stopped   stop
	source    string
	err       error
}

func (s *debugSession) require(ok bool, format string, args ...any) {
	if s.err == nil && !ok {
		s.err = fmt.Errorf(format, args...)
	}
}

func (s *debugSession) call(method string, args map[string]any, result any) {
	if s.err == nil {
		*s.phase = method
		s.err = s.bridge.call(s.ctx, method, args, result)
	}
}

func (s *debugSession) event(cursor int, name string, dest any) {
	if s.err != nil {
		return
	}
	*s.phase = name
	ctx, cancel := context.WithTimeout(s.ctx, 25*time.Second)
	defer cancel()
	var observed message
	observed, s.err = s.bridge.received.after(ctx, cursor, name, func(m message) bool {
		return m.Session == s.current.Launch.Session && (m.Event == name ||
			m.Event == "debugObservationError" || (name == "stopped" && m.Event == "terminated"))
	})
	if s.err == nil && observed.Event != name {
		s.err = fmt.Errorf("%s while waiting for %s: %s", observed.Event, name, observed.Data)
	}
	if s.err == nil {
		s.err = json.Unmarshal(observed.Data, dest)
	}
}

func (s *debugSession) open(file string) {
	s.source = filepath.Join(s.workspace, file)
	var opened struct{ Path, Workspace string }
	s.call("open", map[string]any{"path": s.source}, &opened)
	s.require(filepath.Clean(opened.Path) == s.source && filepath.Clean(opened.Workspace) == s.workspace,
		"opened %+v, want %s in %s", opened, s.source, s.workspace)
}

func (s *debugSession) startApp(name string) {
	if s.err == nil {
		*s.phase = "start Wire application " + name
		s.app, s.err = s.fixtures.start(s.ctx, name)
	}
}

func (s *debugSession) selectApp(reload bool) {
	if s.err != nil {
		return
	}
	path := filepath.Join(s.workspace, "runtime-"+s.app.evidence.Name+".json")
	r := runtimeSession{executionSession: executionSession{ctx: s.ctx, bridge: s.bridge, workspace: s.workspace, phase: s.phase}, runtime: &s.evidence.Fixtures}
	r.writeConfig(path, "local", map[string]string{"App": s.app.endpoint})
	r.apply(path)
	if reload {
		r.reload("ready")
	}
	r.catalog("local", "App")
	r.selectRuntime("App")
	s.err = r.err
}

func (s *debugSession) breakpoint(lines ...int) {
	s.call("debug.breakpoints", map[string]any{"lines": lines}, nil)
}

func (s *debugSession) launch(parameters map[string]any, requested, resolved int, release bool) {
	if s.err != nil {
		return
	}
	var wireCursor int
	if s.app != nil {
		wireCursor = s.app.events.cursor()
	}
	cursor := s.bridge.received.cursor()
	record := &debugRecord{}
	s.call("debug.launch", map[string]any{"parameters": parameters}, &record.Launch)
	s.current = record
	s.evidence.Sessions = append(s.evidence.Sessions, record)
	s.require(record.Launch.Session != "" && record.Launch.PID > 0, "missing native session or adapter: %+v", record.Launch)
	for _, earlier := range s.evidence.Sessions[:len(s.evidence.Sessions)-1] {
		s.require(earlier.Launch.Session != record.Launch.Session && earlier.Launch.PID != record.Launch.PID,
			"launch reused session or adapter identity: %+v", record.Launch)
	}
	s.stopped = stop{}
	s.waitStop(cursor, "breakpoint", resolved)
	s.call("debug.bindings", s.args(), &record.Bindings)
	found := false
	for _, binding := range record.Bindings {
		if locationMatches(binding.Requested, s.source, requested) && locationMatches(binding.Resolved, s.source, resolved) && binding.Verified {
			found = true
		}
	}
	s.require(found, "missing verified binding from line %d to %d: %+v", requested, resolved, record.Bindings)
	if s.app == nil || s.err != nil {
		return
	}
	var compiled wireEvent
	compiled, s.err = s.app.eventAfter(s.ctx, wireCursor, "compile", 0, s.source)
	if s.err == nil {
		record.WireBinding = compiled.ID
		binding := runtimeBinding{id: compiled.ID, cursor: wireCursor, operation: record.Launch.Session, source: s.source, debug: true, release: release}
		s.app.bindings = append(s.app.bindings, binding)
		_, s.err = s.app.eventAfter(s.ctx, wireCursor, "debugStart", compiled.ID, "")
	}
	s.require(record.Launch.Runtime == "App" && record.WireBinding > 0, "missing Wire/runtime identity: %+v", record)
}

func (s *debugSession) waitStop(cursor int, reason string, line int) {
	var observed stop
	s.event(cursor, "stopped", &observed)
	s.require(observed.Generation > s.stopped.Generation && observed.Frame != "" &&
		observed.Reason == reason && locationMatches(observed.Position, s.source, line),
		"want fresh %s stop at %s:%d after generation %d, observed %+v", reason, s.source, line, s.stopped.Generation, observed)
	if s.err == nil {
		s.stopped = observed
		s.current.Stops = append(s.current.Stops, observed)
	}
}

func (s *debugSession) args() map[string]any {
	if s.current == nil {
		return map[string]any{}
	}
	return map[string]any{"session": s.current.Launch.Session, "generation": s.stopped.Generation, "frame": s.stopped.Frame}
}

func (s *debugSession) frames() []debugFrame {
	var frames []debugFrame
	s.call("debug.frames", s.args(), &frames)
	return frames
}

func (s *debugSession) selectFrame(frame debugFrame, line int) {
	var actual debugSelection
	args := s.args()
	args["target"] = frame.Handle
	s.call("debug.selectFrame", args, &actual)
	s.require(actual.Frame == frame.Handle && locationMatches(actual.Position, s.source, line),
		"selected frame/navigation %+v, want %s at %s:%d", actual, frame.Handle, s.source, line)
	s.stopped.Frame = actual.Frame
}

func (s *debugSession) scope(name string) []debugRow {
	var rows []debugRow
	args := s.args()
	args["scope"] = name
	s.call("debug.scope", args, &rows)
	return rows
}

func (s *debugSession) row(rows []debugRow, name string) debugRow {
	for _, row := range rows {
		if row.Name == name && row.Kind == "value" {
			return row
		}
	}
	s.require(false, "native value %q absent in %+v", name, rows)
	return debugRow{}
}

func (s *debugSession) display(row debugRow, want string) {
	s.require(row.Display != nil && *row.Display == want, "%s display: observed %s, want %q", row.Name, debugDisplay(row), want)
}

func (s *debugSession) evaluate(expression, want string) {
	var observation struct {
		Value debugRow
		Error string
	}
	args := s.args()
	args["expression"] = expression
	s.call("debug.evaluate", args, &observation)
	if want == "" {
		s.require(observation.Error != "" && observation.Value.Display == nil, "invalid evaluation gave %+v", observation)
		return
	}
	s.require(observation.Error == "", "evaluation %s: %s", expression, observation.Error)
	s.display(observation.Value, want)
}

func (s *debugSession) expand(node debugRow, continuation, view string, offset int) debugPage {
	return s.expandView(node, continuation, view, offset, false)
}

func (s *debugSession) nativeChildren(node debugRow, view string) debugPage {
	return s.expandView(node, "", view, 0, true)
}

func (s *debugSession) expandView(node debugRow, continuation, view string, offset int, rendered bool) debugPage {
	var page debugPage
	s.require(node.Handle != "" && node.Expandable, "cannot expand %s: %+v", node.Name, node)
	args := s.args()
	args["node"], args["continuation"], args["view"], args["offset"] = node.Handle, continuation, view, offset
	args["rendered"] = rendered
	s.call("debug.expand", args, &page)
	if rendered {
		for _, row := range page.Rows {
			s.require(row.Native, "missing rendered child %s.%s", node.Name, row.Name)
		}
	}
	return page
}

func (s *debugSession) control(action string, expectStop bool) {
	args := s.args()
	args["action"], args["expectStop"] = action, expectStop
	s.call("debug.control", args, nil)
}

func (s *debugSession) step(action, reason string, line int) {
	cursor := s.bridge.received.cursor()
	s.control(action, true)
	s.waitStop(cursor, reason, line)
}

func (s *debugSession) end(cursor int, outcome string) {
	var terminal debugEnd
	s.event(cursor, "terminated", &terminal)
	if s.err != nil {
		return
	}
	s.current.End = &terminal
	var exit debugExit
	s.event(cursor, "adapterExit", &exit)
	s.current.AdapterExit = exit
	terminal.Outcome = debugOutcome(terminal, exit)
	s.require(terminal.Outcome == outcome, "session ended %+v, adapter %+v, want %s", terminal, exit, outcome)
	s.require(validAdapterExit(s.current.Launch.PID, exit), "adapter exit %+v, want independent exit of PID %d", exit, s.current.Launch.PID)
}

func (s *debugSession) rejectStaleNode(row debugRow) {
	if s.err != nil {
		return
	}
	*s.phase = "expired variable handle"
	args := s.args()
	args["node"], args["continuation"], args["view"], args["offset"] = row.Handle, "", "indexed", 0
	err := s.bridge.call(s.ctx, "debug.expand", args, nil)
	s.require(err != nil && strings.Contains(err.Error(), "Expired debugger node"), "expired handle %s was not rejected: %v", row.Handle, err)
}

func (s *debugSession) finish(action, outcome string) {
	if s.err != nil {
		return
	}
	cursor := s.bridge.received.cursor()
	var wireCursor int
	if s.app != nil {
		wireCursor = s.app.events.cursor()
	}
	s.control(action, false)
	s.end(cursor, outcome)
	if s.err == nil && s.app != nil {
		*s.phase = "Wire release"
		s.err = checkRelease(s.ctx, s.app.fixture, s.current.WireBinding, wireCursor)
	}
}

func (s *debugSession) reads(phase string) int64 {
	if s.err != nil {
		return 0
	}
	cursor := s.app.events.cursor()
	if s.err = s.app.control("reads", phase); s.err != nil {
		return 0
	}
	var observed wireEvent
	observed, s.err = s.app.eventAfter(s.ctx, cursor, "reads", 0, phase)
	s.require(observed.Reads != nil, "missing provider counter for %s", phase)
	if s.err != nil {
		return 0
	}
	return *observed.Reads
}

func (s *debugSession) traceInspection(cursor int, event string, start debugInspection) debugInspection {
	var observed debugInspection
	s.event(cursor, event, &observed)
	s.require(matchesInspection(observed, start),
		"unattributed inspection %s: %+v for %+v", event, observed, start)
	return observed
}

func (s *debugSession) addWatch(expression string) string {
	args := s.args()
	args["expression"] = expression
	var added struct{ Watch string }
	s.call("debug.watch.add", args, &added)
	s.require(added.Watch != "", "missing native watch registration")
	return added.Watch
}

func (s *debugSession) readWatch(watch, want string) debugRow {
	args := s.args()
	args["watch"] = watch
	var observed struct {
		Watch string
		Value debugRow
	}
	s.call("debug.watch.read", args, &observed)
	s.require(observed.Watch == watch && observed.Value.Native, "missing native watch %s: %+v", watch, observed)
	s.display(observed.Value, want)
	return observed.Value
}

func (s *debugSession) removeWatch(watch string) {
	args := s.args()
	args["watch"] = watch
	var removed struct{ Absent bool }
	s.call("debug.watch.remove", args, &removed)
	s.require(removed.Absent, "watch still visible after native removal")
}
