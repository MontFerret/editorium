package conformance

import "path/filepath"

const (
	localRuntime = "local"
	wireRuntime  = "App"
	localSource  = "local.fql"
	wireSource   = "wire.fql"
	blockSource  = "block.fql"
)

func executionCases() []Case {
	makeCase := func(id, contract string, wire bool, files []string, run func(*executionSession) error, extra ...string) Case {
		ops := []string{"document.open", "execution.start", "shutdown"}
		if wire {
			ops = append(ops, "configure")
		}
		for i, f := range files {
			if f != "breakpoint-inspection.fql" {
				files[i] = "execution/" + f
			}
		}
		return Case{ID: "execution." + id, contracts: []string{"execution." + contract}, files: files,
			operations: append(ops, extra...), execution: run, wire: wire}
	}
	cases := []Case{
		makeCase("local", "local", false, []string{localSource}, executionLocal, "document.edit"),
		makeCase("wire", "wire", true, []string{wireSource}, executionWire),
		makeCase("bindings", "bindings", true, []string{"bindings.fql", "wire-bindings.fql"}, executionBindings),
		makeCase("working-directory", "working-directory", true, []string{"nested/directory.fql"}, executionDirectory),
		makeCase("result", "result", false, []string{localSource, "results.fql", "no-return.fql"}, executionResults),
		makeCase("compile-failure", "compile-failure", true, []string{"invalid.fql"}, executionCompileFailure, "document.edit"),
		makeCase("runtime-failure", "runtime-failure", true, []string{"missing.fql", "division.fql", "wire-error.fql", wireSource, localSource}, executionRuntimeFailure),
		makeCase("cancel.startup", "cancel", true, []string{blockSource, wireSource}, executionCancelStartup, "execution.stop").observing("execution.cancel", 0),
		makeCase("cancel.active", "cancel", true, []string{blockSource, wireSource}, executionCancelActive, "execution.stop").observing("execution.cancel", 1),
		makeCase("isolation.run-debug", "isolation", true, []string{"breakpoint-inspection.fql", blockSource}, executionIsolationDebug,
			"open", "discover", "select", "breakpoint", "launch", "locals", "stop", "execution.stop").observing("execution.isolation", 0),
		makeCase("isolation.run-run", "isolation", true, []string{blockSource, "sibling.fql"}, executionIsolationRuns, "execution.stop").observing("execution.isolation", 1),
	}
	for i := range cases {
		if cases[i].ID == "execution.isolation.run-debug" {
			cases[i].runCoverage = runAndDebugCoverage
		}
	}
	return cases
}

func executionLocal(s *executionSession) error {
	d := s.open(localSource)
	s.run(d, localRuntime, "", nil, "42")
	edited := s.edit(d, "RETURN \"live edit\"\n")
	s.run(edited, localRuntime, "", nil, `"live edit"`)
	s.saved(edited)
	s.run(edited, localRuntime, "", nil, `"live edit"`)
	return s.err
}

func executionWire(s *executionSession) error {
	s.configure()
	wireSuccess(s, s.open(wireSource), "", nil, "73")
	s.probe()
	return s.err
}

func executionBindings(s *executionSession) error {
	const want = `{"text":"Ferret 😀","number":1.25,"flag":false,"nothing":null,"array":[1,true,null,"42"],"object":{"inner":{"flag":false}},"emptyArray":[],"emptyObject":{},"numericString":"42"}`
	bindings := map[string]any{
		"text": "Ferret 😀", "number": 1.25, "flag": false, "nothing": nil,
		"array": []any{1, true, nil, "42"}, "object": map[string]any{"inner": map[string]any{"flag": false}},
		"emptyArray": []any{}, "emptyObject": map[string]any{}, "numericString": "42",
	}
	s.configure()
	cursor := s.wireCursor()
	s.run(s.open("bindings.fql"), localRuntime, "", bindings, want)
	s.noWireEvent(cursor, 0, "connected", "")
	wireSuccess(s, s.open("wire-bindings.fql"), "", bindings, want)
	return s.err
}

func executionDirectory(s *executionSession) error {
	s.configure()
	absolute := filepath.Join(filepath.Dir(s.workspace), "absolute")
	relative := filepath.Join(s.workspace, "relative")
	override := filepath.Join(filepath.Dir(s.workspace), "wire-override")
	for dir, value := range map[string]string{
		s.workspace: "workspace", filepath.Join(s.workspace, "execution", "nested"): "source parent",
		absolute: "native absolute", relative: "native relative", s.application: "application", override: "wire override",
	} {
		s.writeMarker(dir, value)
	}
	d := s.open("nested/directory.fql")
	cursor := s.wireCursor()
	s.run(d, localRuntime, "", nil, `"workspace"`)
	s.run(d, localRuntime, absolute, nil, `"native absolute"`)
	s.run(d, localRuntime, "relative", nil, `"native relative"`)
	s.noWireEvent(cursor, 0, "connected", "")
	wireSuccess(s, d, " \t", nil, `"application"`)
	// The valid dot segment survives the editor and daemon boundary literally.
	wireSuccess(s, d, override+string(filepath.Separator)+".", nil, `"wire override"`)
	return s.err
}

func executionResults(s *executionSession) error {
	s.run(s.open(localSource), localRuntime, "", nil, "42")
	d := s.open("results.fql")
	for _, v := range []struct {
		input any
		want  string
	}{
		{false, "false"}, {"text", `"text"`}, {[]any{4.5, "4.5", nil}, `[4.5,"4.5",null]`},
		{map[string]any{"outer": []any{map[string]any{"flag": true}}}, `{"outer":[{"flag":true}]}`},
		{[]any{}, "[]"}, {map[string]any{}, "{}"}, {nil, "null"},
	} {
		s.run(d, localRuntime, "", map[string]any{"value": v.input}, v.want)
	}
	s.run(s.open("no-return.fql"), localRuntime, "", nil, "null")
	return s.err
}

func executionCompileFailure(s *executionSession) error {
	s.configure()
	d := s.open("invalid.fql")
	local, localCursor := s.start(d, localRuntime, "", nil)
	s.terminal(local, localCursor, "failed", "")
	checkExecutionDiagnostic(s, local, "compil", 2)
	wire := s.wireCursor()
	r, cursor := s.start(d, wireRuntime, "", nil)
	id := s.binding(r, wire)
	s.terminal(r, cursor, "failed", "")
	s.release(r, wire)
	s.noWireEvent(wire, id, "runInvoked", "")
	checkExecutionDiagnostic(s, r, "compil", 0)
	fixed := s.edit(d, "RETURN DEMO::IDENTITY(14)\n")
	wireSuccess(s, fixed, "", nil, "14")
	s.saved(fixed)
	return s.err
}

func executionRuntimeFailure(s *executionSession) error {
	s.configure()
	for _, failure := range []struct {
		file, diagnostic string
		bindings         map[string]any
	}{
		{"missing.fql", "missing parameter", nil},
		{"division.fql", "division by zero", map[string]any{"divisor": 0}},
	} {
		r, cursor := s.start(s.open(failure.file), localRuntime, "", failure.bindings)
		s.terminal(r, cursor, "failed", "")
		checkExecutionDiagnostic(s, r, failure.diagnostic, 1)
		s.run(s.open(localSource), localRuntime, "", nil, "42")
	}
	wire := s.wireCursor()
	r, cursor := s.start(s.open("wire-error.fql"), wireRuntime, "", nil)
	id := s.binding(r, wire)
	s.wireEvent(wire, "runInvoked", id, "")
	s.wireEvent(wire, "operationFailed", 0, "DEMO::INSPECTED")
	s.terminal(r, cursor, "failed", "")
	checkExecutionDiagnostic(s, r, "runtime operation failed", 0)
	s.release(r, wire)
	wireSuccess(s, s.open(wireSource), "", nil, "73")
	return s.err
}

func executionCancelStartup(s *executionSession) error {
	s.configure()
	wire := s.arm("compile")
	r, cursor := s.start(s.open(blockSource), wireRuntime, "", map[string]any{"token": "startup"})
	id := s.binding(r, wire)
	s.wireEvent(wire, "held", id, "compile")
	beforeStop := s.wireCursor()
	s.stop(r)
	s.barrier("release", "compile")
	s.terminal(r, cursor, "cancelled", "")
	s.release(r, beforeStop)
	s.noWireEvent(wire, id, "runInvoked", "")
	s.noWireEvent(wire, 0, "entered", "startup")
	wireSuccess(s, s.open(wireSource), "", nil, "73")
	s.probe()
	return s.err
}

func executionCancelActive(s *executionSession) error {
	s.configure()
	cancelBlockedExecution(s, "active", 0)
	wireSuccess(s, s.open(wireSource), "", nil, "73")
	s.probe()
	return s.err
}

func executionIsolationDebug(s *executionSession) error {
	return breakpointInspection(s.ctx, s.bridge, s.host, s.workspace, s.config, s.phase, func(debugBinding uint64) error {
		cancelBlockedExecution(s, "alongside-debug", debugBinding)
		return s.err
	})
}

func executionIsolationRuns(s *executionSession) error {
	s.configure()
	sibling, siblingCursor := blockedExecution(s, "sibling.fql", "sibling")
	cancelBlockedExecution(s, "target", sibling.WireBinding)
	s.barrier("release", "block:sibling")
	s.terminal(sibling, siblingCursor, "completed", `"sibling"`)
	s.release(sibling, 0)
	s.probe()
	return s.err
}

func blockedExecution(s *executionSession, file, token string) (*executionEvidence, int) {
	barrier := "block:" + token
	wire := s.arm(barrier)
	r, cursor := s.start(s.open(file), wireRuntime, "", map[string]any{"token": token})
	r.BlockToken = token
	id := s.binding(r, wire)
	s.wireEvent(wire, "runSession", id, token)
	s.wireEvent(wire, "runInvoked", id, "")
	s.wireEvent(wire, "entered", 0, token)
	s.wireEvent(wire, "held", 0, barrier)
	return r, cursor
}

func cancelBlockedExecution(s *executionSession, token string, sibling uint64) {
	r, cursor := blockedExecution(s, blockSource, token)
	s.require(sibling == 0 || r.WireBinding != sibling, "Run %s reused live sibling binding %d", r.ID, sibling)
	beforeStop := s.wireCursor()
	s.stop(r)
	s.wireEvent(beforeStop, "interrupted", 0, "block:"+token)
	s.wireEvent(beforeStop, "cancelled", 0, token)
	s.terminal(r, cursor, "cancelled", "")
	s.release(r, beforeStop)
	if sibling != 0 {
		s.noWireEvent(0, sibling, "released", "")
	}
}

func wireSuccess(s *executionSession, d observation, dir string, bindings map[string]any, want string) {
	wire := s.wireCursor()
	r, cursor := s.start(d, wireRuntime, dir, bindings)
	id := s.binding(r, wire)
	created := s.wireEvent(wire, "runSession", id, "")
	err := checkWireDirectory(created.Root, dir)
	s.require(err == nil, "binding %d: %v", id, err)
	s.wireEvent(wire, "runInvoked", id, "")
	s.terminal(r, cursor, "completed", want)
	s.release(r, wire)
}
