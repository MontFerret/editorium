package conformance

import "fmt"

const (
	canaryRuntime   = "App-Canary"
	offlineRuntime  = "Offline"
	workspaceMarker = "editor-workspace"
)

func runtimeCases() []Case {
	makeCase := func(id string, run func(*runtimeSession) error, applications, files, operations []string, contracts ...string) Case {
		if len(contracts) == 0 {
			contracts = []string{id}
		}
		return Case{ID: id, contracts: contracts, applications: applications, files: files, runtime: run,
			operations: append([]string{"configure", "discover", "runtime.processes", "shutdown"}, operations...)}
	}
	const identity = "runtime/identity.fql"
	const inspect = "runtime/inspect.fql"
	const held = "runtime/held.fql"
	const recovered = "runtime/recovered.fql"
	run := []string{"select", "document.open", "execution.start"}
	debug := append(append([]string{}, run...), "open", "breakpoint", "launch", "locals", "stop", "runtime.reload")
	one, pair := []string{"A"}, []string{"A", "B"}
	transitions := []string{identity, inspect, held, recovered}
	transition := func(id string, change runtimeChange, active bool) Case {
		aspect := 2
		if active {
			aspect = 1
			if change == changePath {
				aspect = 0
			}
		}
		return makeCase(id, func(s *runtimeSession) error { return runtimeTransition(s, change, active) },
			pair, transitions, debug, "runtime.config-change", "runtime.reload").
			observing("runtime.config-change", aspect).
			observing("runtime.reload", 0)
	}
	return []Case{
		makeCase("runtime.configure", runtimeConfigure, pair, []string{identity}, run),
		makeCase("runtime.discover", runtimeDiscover, pair, nil, []string{"select", "runtime.reload"}),
		makeCase("runtime.select-default", runtimeDefault, one, []string{identity, inspect}, debug),
		makeCase("runtime.select-named", runtimeNamed, pair, []string{identity, inspect}, debug),
		transition("runtime.config-change", changePath, true),
		transition("runtime.config-change.contents", debugFirst, true),
		transition("runtime.config-change.contents.run-first", runFirst, true),
		transition("runtime.config-change.contents.idle.run-first", runFirst, false),
		transition("runtime.config-change.contents.idle.debug-first", debugFirst, false),
		makeCase("runtime.reload", runtimeFailedReload, pair, []string{identity}, append(run, "runtime.reload")).observing("runtime.reload", 1),
		makeCase("runtime.unavailable", runtimeUnavailable, one, []string{identity, inspect}, debug),
		makeCase("runtime.reconnect", runtimeReconnect, pair, []string{held, recovered}, append(run, "runtime.reload")),
	}
}

func runtimeConfigure(s *runtimeSession) error {
	a := s.application("A")
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	initial, pending := s.configPath("initial"), s.configPath("pending")
	s.writeConfig(initial, wireRuntime, map[string]string{wireRuntime: a.endpoint})
	s.writeConfig(pending, canaryRuntime, map[string]string{canaryRuntime: b.endpoint})
	s.apply(initial)
	s.noLiveChildren("serve")
	s.catalog(wireRuntime, wireRuntime)
	daemon := s.liveProcess("serve", initial)
	s.runOn("identity", wireRuntime, `"A"`, nil, a)
	s.apply(pending)
	observation := s.discover()
	s.require(observation.Default == "" && diagnosticMatches(observation.Diagnostic, "reload runtimes"), "expected pending catalog, got %+v", observation)
	s.rejectedRun("identity", "reload runtimes")
	s.preserved(daemon)
	return s.err
}

func runtimeDiscover(s *runtimeSession) error {
	a := s.application("A")
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	initial, pending := s.configPath("initial"), s.configPath("pending")
	s.writeConfig(initial, canaryRuntime, map[string]string{wireRuntime: a.endpoint, canaryRuntime: b.endpoint})
	s.writeConfig(pending, wireRuntime, map[string]string{wireRuntime: a.endpoint})
	s.apply(initial)
	s.noLiveChildren("serve")
	s.catalog(canaryRuntime, wireRuntime, canaryRuntime)
	s.liveProcess("serve", initial)
	s.selectRuntime(canaryRuntime)
	s.apply(pending)
	observeSaved := func(catalog runtimeCatalog, indicators ...string) {
		s.require(len(catalog.Saved) == 1 && catalog.Saved[0].Name == canaryRuntime &&
			diagnosticMatches(catalog.Saved[0].Description, indicators...), "expected distinct saved %s, got %+v", canaryRuntime, catalog)
	}
	observeSaved(s.discover(), "saved selection", "unresolved")
	s.reload("ready")
	s.catalog(wireRuntime, wireRuntime)
	observeSaved(s.discover(), "unavailable")
	return s.err
}

func runtimeDefault(s *runtimeSession) error {
	a := s.application("A")
	if s.err != nil {
		return s.err
	}
	s.writeMarker(s.workspace, workspaceMarker)
	local, wire := s.configPath("local-default"), s.configPath("wire-default")
	endpoints := map[string]string{wireRuntime: a.endpoint}
	s.writeConfig(local, localRuntime, endpoints)
	s.writeConfig(wire, wireRuntime, endpoints)
	s.apply(local)
	s.catalog(localRuntime, wireRuntime)
	s.selectRuntime("")
	s.runAndDebug(localRuntime, workspaceMarker, nil)
	s.apply(wire)
	s.reload("ready")
	s.catalog(wireRuntime, wireRuntime)
	s.selectRuntime("")
	s.runAndDebug(wireRuntime, "A", a)
	return s.err
}

func runtimeNamed(s *runtimeSession) error {
	a := s.application("A")
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	s.writeMarker(s.workspace, workspaceMarker)
	local, wire := s.configPath("local-default"), s.configPath("wire-default")
	endpoints := map[string]string{wireRuntime: a.endpoint, canaryRuntime: b.endpoint}
	s.writeConfig(local, localRuntime, endpoints)
	s.writeConfig(wire, wireRuntime, endpoints)
	s.apply(local)
	s.catalog(localRuntime, wireRuntime, canaryRuntime)
	s.selectRuntime(canaryRuntime)
	s.runAndDebug(canaryRuntime, "B", b)
	s.catalog(localRuntime, wireRuntime, canaryRuntime)
	s.selectRuntime(wireRuntime)
	s.runAndDebug(wireRuntime, "A", a)
	s.apply(wire)
	s.reload("ready")
	s.catalog(wireRuntime, wireRuntime, canaryRuntime)
	s.selectRuntime(localRuntime)
	s.runAndDebug(localRuntime, workspaceMarker, nil)
	return s.err
}

type runtimeChange int

const (
	changePath runtimeChange = iota
	debugFirst
	runFirst
)

func runtimeTransition(s *runtimeSession, change runtimeChange, active bool) error {
	a := s.application("A")
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	initial, pending := s.configPath("initial"), s.configPath("pending")
	s.writeConfig(initial, wireRuntime, map[string]string{wireRuntime: a.endpoint})
	s.apply(initial)
	s.catalog(wireRuntime, wireRuntime)
	s.selectRuntime("")
	daemon := s.liveProcess("serve", initial)
	const token = "surviving-run"
	var record *executionEvidence
	var runCursor, wireCursor int
	debug := -1
	if active {
		record, runCursor, wireCursor = s.heldRun(a, token)
		debug = s.pause(wireRuntime, a)
		s.locals(debug, "A")
		if change == changePath {
			blocked := s.reload("blocked")
			s.require(blocked.Catalog.Default == wireRuntime, "busy Reload changed the ready catalog: %+v", blocked)
		}
	} else {
		s.runOn("identity", wireRuntime, `"A"`, nil, a)
		s.noLiveChildren("dap")
	}
	s.preserved(daemon)
	if change != changePath {
		pending = initial
	}
	s.writeConfig(pending, canaryRuntime, map[string]string{canaryRuntime: b.endpoint})
	switch change {
	case changePath:
		s.apply(pending)
	case debugFirst:
		s.rejectedDebug("Detect changed runtime file", debug, "reload runtimes")
	case runFirst:
		s.rejectedRun("identity", "reload runtimes")
	}
	pendingView := s.discover()
	s.require(pendingView.Default == "" && diagnosticMatches(pendingView.Diagnostic, "reload runtimes"), "expected pending configuration, got %+v", pendingView)
	if change == runFirst {
		s.rejectedDebug("Reject pending runtime file", debug, "reload runtimes")
	} else {
		s.rejectedRun("identity", "reload runtimes")
	}
	if active {
		s.reload("blocked")
		s.preserved(daemon)
		if s.err == nil {
			child := s.liveProcess("dap", initial)
			s.require(child.PID == s.runtime.Debug[debug].Launch.PID, "active adapter replaced: %+v", child)
		}
		s.locals(debug, "A")
		if s.err == nil {
			s.err = a.control("release", "block:"+token)
		}
		s.successfulRun(record, runCursor, wireRuntime, fmt.Sprintf("%q", token), a)
		s.release(a, wireCursor, record.WireBinding)
		s.stopDebug(debug, a)
	}
	s.preserved(daemon)
	s.reload("ready")
	s.catalog(canaryRuntime, canaryRuntime)
	newDaemon := s.replacement(daemon, pending)
	s.runOn("recovered", canaryRuntime, `{"marker":"B","token":"replacement"}`, map[string]any{"token": "replacement"}, b)
	s.preserved(newDaemon)
	return s.err
}

func runtimeFailedReload(s *runtimeSession) error {
	a := s.application("A")
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	initial, pending := s.configPath("initial"), s.configPath("pending")
	s.writeConfig(initial, wireRuntime, map[string]string{wireRuntime: a.endpoint})
	s.apply(initial)
	s.catalog(wireRuntime, wireRuntime)
	daemon := s.liveProcess("serve", initial)
	s.writeRevision(pending, []byte("{invalid JSON"))
	s.apply(pending)
	action := s.reload("failed")
	s.require(action.Catalog.Default == "" && diagnosticMatches(action.Diagnostic, "runtime config", "expected json"),
		"malformed replacement lacked startup diagnostic: %+v", action)
	s.processes(daemon.PID)
	s.noLiveChildren("serve")
	s.writeConfig(pending, canaryRuntime, map[string]string{canaryRuntime: b.endpoint})
	s.reload("ready")
	s.catalog(canaryRuntime, canaryRuntime)
	s.replacement(daemon, pending)
	s.runOn("identity", canaryRuntime, `"B"`, nil, b)
	return s.err
}

func runtimeUnavailable(s *runtimeSession) error {
	a := s.application("A")
	if s.err != nil {
		return s.err
	}
	unreachable, err := s.fixtures.unreachable()
	if err != nil {
		return err
	}
	s.writeMarker(s.workspace, workspaceMarker)
	config := s.configPath("offline-default")
	s.writeConfig(config, offlineRuntime, map[string]string{wireRuntime: a.endpoint, offlineRuntime: unreachable})
	s.apply(config)
	s.catalog(offlineRuntime, wireRuntime, offlineRuntime)
	daemon := s.liveProcess("serve", config)
	s.selectRuntime(offlineRuntime)
	s.checkOfflineLaunches("Explicit offline runtime")
	s.catalog(offlineRuntime, wireRuntime, offlineRuntime)
	s.selectRuntime("")
	s.checkOfflineLaunches("Offline daemon default")
	s.catalog(offlineRuntime, wireRuntime, offlineRuntime)
	s.selectRuntime(wireRuntime)
	s.runAndDebug(wireRuntime, "A", a)
	s.preserved(daemon)
	return s.err
}

func runtimeReconnect(s *runtimeSession) error {
	const lostToken, recoveredToken = "lost-operation", "new-operation"
	a := s.application("A")
	if s.err != nil {
		return s.err
	}
	initial, recovered := s.configPath("initial"), s.configPath("replacement")
	s.writeConfig(initial, wireRuntime, map[string]string{wireRuntime: a.endpoint})
	s.apply(initial)
	s.catalog(wireRuntime, wireRuntime)
	s.selectRuntime(wireRuntime)
	daemon := s.liveProcess("serve", initial)
	record, cursor, _ := s.heldRun(a, lostToken)
	s.loseApplication(a)
	outcome := s.observeTerminal(record, cursor)
	s.require(outcome.Outcome == "failed" && !outcome.ResultPresent && outcome.ResultText == "" &&
		diagnosticMatches(outcome.Raw, "unavailable", "connection", "transport", "eof", "closed"),
		"lost application outcome: %+v", outcome)
	if s.err == nil {
		s.runtime.LostRun = record.ID
	}
	s.preserved(daemon)
	b := s.application("B")
	if s.err != nil {
		return s.err
	}
	s.writeConfig(recovered, wireRuntime, map[string]string{wireRuntime: b.endpoint})
	s.apply(recovered)
	s.reload("ready")
	s.catalog(wireRuntime, wireRuntime)
	newDaemon := s.replacement(daemon, recovered)
	s.runOn("recovered", wireRuntime, `{"marker":"B","token":"new-operation"}`, map[string]any{"token": recoveredToken}, b)
	s.preserved(newDaemon)
	return s.err
}
