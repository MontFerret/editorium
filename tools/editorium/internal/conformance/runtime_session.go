package conformance

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

type runtimeSession struct {
	executionSession
	fixtures *runtimeEnvironment
	runtime  *runtimeEvidence
}

func (s *runtimeSession) application(name string) *runtimeApplication {
	if s.err != nil {
		return nil
	}
	*s.phase = "start Wire application " + name
	app, err := s.fixtures.start(s.ctx, name)
	s.err = err
	return app
}

func (s *runtimeSession) source(name string) string {
	return filepath.Join(s.workspace, "runtime", name+".fql")
}

func (s *runtimeSession) configPath(name string) string {
	return filepath.Join(s.workspace, name+".json")
}

func (s *runtimeSession) writeConfig(path, defaultName string, endpoints map[string]string) {
	if s.err != nil {
		return
	}
	type definition struct {
		Name           string `json:"name"`
		Provider       string `json:"provider"`
		Endpoint       string `json:"endpoint"`
		ConnectTimeout string `json:"connectTimeout"`
		Insecure       bool   `json:"insecure"`
	}
	definitions := make([]definition, 0, len(endpoints))
	for _, name := range slices.Sorted(maps.Keys(endpoints)) {
		definitions = append(definitions, definition{name, "wire", endpoints[name], "2s", true})
	}
	data, err := json.Marshal(map[string]any{"defaultRuntime": defaultName, "runtimes": definitions})
	s.err = err
	s.writeRevision(path, data)
}

func (s *runtimeSession) writeRevision(path string, data []byte) {
	if s.err == nil {
		*s.phase = "write runtime configuration"
		s.err = os.WriteFile(path, data, 0600)
		s.runtime.Revisions = append(s.runtime.Revisions, runtimeRevision{path, fmt.Sprintf("%x", sha256.Sum256(data))})
	}
}

func (s *runtimeSession) apply(path string) {
	s.call("configure", map[string]string{"path": path}, nil)
}

func (s *runtimeSession) discover() (catalog runtimeCatalog) {
	if s.err == nil {
		s.call("discover", nil, &catalog)
		s.runtime.Catalogs = append(s.runtime.Catalogs, catalog)
	}
	return
}

func (s *runtimeSession) catalog(defaultName string, wire ...string) {
	catalog := s.discover()
	if s.err == nil {
		expected := map[string]string{"local": "native"}
		for _, name := range wire {
			expected[name] = "wire"
		}
		s.err = checkCatalog(catalog, defaultName, expected)
	}
}

func (s *runtimeSession) selectRuntime(name string) {
	if s.err != nil {
		return
	}
	var selected entry
	s.call("select", map[string]string{"name": name}, &selected)
	s.runtime.Selections = append(s.runtime.Selections, selected.Name)
	s.require(selected.Name == name, "selected runtime %q, want %q", selected.Name, name)
}

func (s *runtimeSession) reload(outcome string) (observed runtimeAction) {
	if s.err == nil {
		s.call("runtime.reload", nil, &observed)
		s.runtime.Actions = append(s.runtime.Actions, observed)
		s.require(observed.Outcome == outcome, "Reload outcome %+v, want %q", observed, outcome)
	}
	return
}

func (s *runtimeSession) processes(waitPID int) (observed []runtimeProcess) {
	if s.err == nil {
		params := map[string]int{}
		if waitPID != 0 {
			params["waitForExit"] = waitPID
		}
		s.call("runtime.processes", params, &observed)
		s.runtime.Processes = append(s.runtime.Processes, observed)
	}
	return
}

func (s *runtimeSession) noLiveChildren(mode string) {
	for _, p := range s.processes(0) {
		s.require(p.Mode != mode || !p.Alive, "unexpected live %s: %+v", mode, p)
	}
}

func (s *runtimeSession) liveProcess(mode, config string) (observed runtimeProcess) {
	processes := s.processes(0)
	if s.err == nil {
		observed, s.err = checkLiveProcess(processes, mode, config)
	}
	return
}

func (s *runtimeSession) replacement(before runtimeProcess, config string) runtimeProcess {
	processes := s.processes(before.PID)
	var after runtimeProcess
	if s.err == nil {
		after, s.err = checkLiveProcess(processes, "serve", config)
	}
	if s.err == nil {
		s.err = checkReplacement(before, after, processes)
	}
	return after
}

func (s *runtimeSession) preserved(before runtimeProcess) {
	current := s.liveProcess("serve", before.Config)
	s.require(current == before, "admitted work lost daemon %+v, now %+v", before, current)
}

func (s *runtimeSession) cursors() map[*runtimeApplication]int {
	cursors := make(map[*runtimeApplication]int, len(s.fixtures.apps))
	for _, app := range s.fixtures.apps {
		cursors[app] = app.events.cursor()
	}
	return cursors
}

func (s *runtimeSession) otherApplications(cursors map[*runtimeApplication]int, expected *runtimeApplication) {
	for _, app := range s.fixtures.apps {
		if app == expected {
			continue
		}
		if s.err == nil {
			s.err = checkApplicationBinding(app.events.snapshot(), cursors[app], app.evidence.Name)
		}
	}
}

func (s *runtimeSession) appEvent(app *runtimeApplication, cursor int, kind string, id uint64, token string) (observed wireEvent) {
	if s.err == nil {
		*s.phase = "Wire " + app.evidence.Name + " " + kind
		observed, s.err = app.eventAfter(s.ctx, cursor, kind, id, token)
	}
	return
}

func (s *runtimeSession) connection(app *runtimeApplication, cursor int, path, kind string) uint64 {
	compiled := s.appEvent(app, cursor, "compile", 0, path)
	s.require(compiled.ID != 0, "compilation of %s missing Wire connection", path)
	s.appEvent(app, cursor, "connected", compiled.ID, "")
	s.appEvent(app, cursor, kind, compiled.ID, "")
	return compiled.ID
}

func (s *runtimeSession) release(app *runtimeApplication, cursor int, id uint64) {
	if s.err == nil {
		*s.phase = "Wire binding release"
		s.err = checkRelease(s.ctx, app.fixture, id, cursor)
	}
}

func (s *runtimeSession) invoke(file string, bindings map[string]any) (*executionEvidence, int) {
	return s.startRun(s.openAt(s.source(file)), nil, "", bindings)
}

func (s *runtimeSession) successfulRun(record *executionEvidence, cursor int, runtimeName, result string, app *runtimeApplication) {
	terminal := s.observeTerminal(record, cursor)
	if s.err != nil {
		return
	}
	provider := "native"
	if app != nil {
		provider = "wire"
	}
	record.Result, s.err = checkRuntimeResult(terminal, runtimeName, provider, result)
}

func (s *runtimeSession) runOn(file, name, result string, bindings map[string]any, app *runtimeApplication) uint64 {
	cursors := s.cursors()
	record, cursor := s.invoke(file, bindings)
	s.admission(record, cursor)
	s.successfulRun(record, cursor, name, result, app)
	if app != nil {
		record.WireBinding = s.connection(app, cursors[app], record.Source.Path, "runInvoked")
		s.release(app, cursors[app], record.WireBinding)
	}
	s.otherApplications(cursors, app)
	return record.WireBinding
}

func (s *runtimeSession) rejectedRun(file string, diagnostics ...string) executionTerminal {
	cursors := s.cursors()
	record, cursor := s.invoke(file, nil)
	terminal := s.observeTerminal(record, cursor)
	if s.err == nil {
		s.observeOptionalAdmission(record, cursor)
	}
	s.require((terminal.Outcome == "failed" || terminal.Outcome == "rejected") &&
		!terminal.ResultPresent && terminal.ResultText == "" && diagnosticMatches(terminal.Raw, diagnostics...),
		"Run %s did not surface expected runtime failure %v: %+v", record.ID, diagnostics, terminal)
	s.otherApplications(cursors, nil)
	return terminal
}

func (s *runtimeSession) heldRun(app *runtimeApplication, token string) (*executionEvidence, int, int) {
	if s.err != nil {
		return &executionEvidence{}, 0, 0
	}
	cursor := app.events.cursor()
	s.err = app.control("arm", "block:"+token)
	s.appEvent(app, cursor, "armed", 0, "block:"+token)
	record, runCursor := s.invoke("held", map[string]any{"token": token})
	record.BlockToken = token
	s.admission(record, runCursor)
	record.WireBinding = s.connection(app, cursor, record.Source.Path, "runInvoked")
	s.appEvent(app, cursor, "runSession", record.WireBinding, token)
	s.appEvent(app, cursor, "held", 0, "block:"+token)
	return record, runCursor, cursor
}

func (s *runtimeSession) pause(name string, app *runtimeApplication) int {
	if s.err != nil {
		return -1
	}
	cursors := s.cursors()
	path := s.source("inspect")
	s.call("open", map[string]string{"path": path}, nil)
	s.call("breakpoint", map[string]int{"line": 1, "column": 0}, nil)
	cursor := s.bridge.received.cursor()
	var record runtimeDebugEvidence
	s.call("launch", nil, &record.Launch)
	s.require(record.Launch.PID > 0 && record.Launch.Session != "" &&
		(record.Launch.Runtime == "" || record.Launch.Runtime == name), "unexpected Debug launch: %+v", record.Launch)
	if s.err == nil {
		*s.phase = "breakpoint stop"
		s.err = s.bridge.event(s.ctx, cursor, "stopped", record.Launch.Session, &record.Stop)
		s.require(record.Stop.Verified && record.Stop.Reason == "breakpoint" && record.Stop.Generation > 0 &&
			record.Stop.Frame != "" && record.Stop.Position.Line != nil && *record.Stop.Position.Line == 1 &&
			filepath.Clean(record.Stop.Position.Path) == path, "unexpected Debug stop: %+v", record.Stop)
	}
	if app != nil {
		record.Binding = s.connection(app, cursors[app], path, "debugSession")
	}
	s.otherApplications(cursors, app)
	s.runtime.Debug = append(s.runtime.Debug, record)
	return len(s.runtime.Debug) - 1
}

func (s *runtimeSession) locals(index int, marker string) {
	if s.err != nil {
		return
	}
	record := &s.runtime.Debug[index]
	var values []variable
	s.call("locals", map[string]any{"session": record.Launch.Session, "frame": record.Stop.Frame,
		"generation": record.Stop.Generation}, &values)
	record.Locals = append(record.Locals, values...)
	for _, value := range values {
		if value.Name == "answer" && strings.EqualFold(value.Type, "string") &&
			(value.Display == marker || value.Display == fmt.Sprintf("%q", marker)) {
			return
		}
	}
	s.require(false, "Debug Locals %+v lack answer with marker %q", values, marker)
}

func (s *runtimeSession) stopDebug(index int, app *runtimeApplication) {
	if s.err != nil {
		return
	}
	record := &s.runtime.Debug[index]
	cursor := s.bridge.received.cursor()
	wireCursor := 0
	if app != nil {
		wireCursor = app.events.cursor()
	}
	s.call("stop", map[string]string{"session": record.Launch.Session}, nil)
	if s.err == nil {
		s.err = s.bridge.event(s.ctx, cursor, "terminated", record.Launch.Session, nil)
	}
	if s.err == nil {
		var exit struct{ PID int }
		s.err = s.bridge.event(s.ctx, cursor, "adapterExit", record.Launch.Session, &exit)
		record.Exited = exit.PID
		s.require(exit.PID == record.Launch.PID, "stopped PID %d, want %d", exit.PID, record.Launch.PID)
	}
	if app != nil {
		s.release(app, wireCursor, record.Binding)
	}
}

func (s *runtimeSession) rejectedDebug(id string, active int, diagnostics ...string) runtimeAction {
	cursors := s.cursors()
	var action runtimeAction
	s.call("launch", map[string]any{"probe": true, "id": id, "path": s.source("inspect")}, &action)
	s.runtime.Actions = append(s.runtime.Actions, action)
	s.require((action.Outcome == "rejected" || action.Outcome == "failed") &&
		diagnosticMatches(action.Diagnostic, diagnostics...), "Debug probe %s did not surface %v: %+v", id, diagnostics, action)
	s.otherApplications(cursors, nil)
	if active < 0 {
		s.noLiveChildren("dap")
	}
	return action
}

func (s *runtimeSession) runAndDebug(name, marker string, app *runtimeApplication) {
	s.runOn("identity", name, fmt.Sprintf("%q", marker), nil, app)
	debug := s.pause(name, app)
	s.locals(debug, marker)
	s.stopDebug(debug, app)
}

func (s *runtimeSession) checkOfflineLaunches(description string) {
	run := s.rejectedRun("identity", "unavailable")
	s.require(run.Runtime == offlineRuntime && run.Provider == "wire", "Run failure had wrong runtime binding: %+v", run)
	debug := s.rejectedDebug(description, -1, "unavailable")
	s.require(diagnosticMatches(debug.Diagnostic, "offline"), "Debug failure lacked offline runtime name: %+v", debug)
}

func (s *runtimeSession) loseApplication(app *runtimeApplication) {
	if s.err == nil {
		*s.phase = "terminate active Wire application"
		ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
		defer cancel()
		s.err = app.lose(ctx)
	}
}
