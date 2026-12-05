package conformance

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strconv"
)

func debuggerCases() []Case {
	const dir = "debugger/"
	add := func(id string, contracts []string, wire bool, file string, run func(*debugSession) error, extra ...string) Case {
		return Case{
			ID: "debugger." + id, contracts: contracts, wire: wire, files: []string{file}, debugger: run,
			operations: append([]string{"open", "debug.breakpoints", "debug.launch", "debug.bindings", "debug.scope", "debug.control", "shutdown"}, extra...),
		}
	}
	wire := func(id string, contracts []string, file string, run func(*debugSession) error, extra ...string) Case {
		c := add(id, contracts, true, file, run, append([]string{"configure", "discover", "select"}, extra...)...)
		c.applications = []string{"A"}
		return c
	}
	loss := wire("suspended-host-loss", []string{"debugger.suspended-host-loss", "debugger.lifecycle"}, "breakpoint-inspection.fql", debugHostLoss, "runtime.reload")
	loss.applications = []string{"A", "B"}
	loss.files = append(loss.files, dir+"recovered.fql")
	loss = loss.observing("debugger.lifecycle", 1)
	return []Case{
		wire("cancel-inspection", []string{"debugger.cancel-inspection"}, dir+"stale.fql", debugCancelPage, "debug.inspection.expand", "debug.inspection.dismiss", "debug.evaluate"),
		add("exception", []string{"debugger.evaluate", "debugger.control"}, false, dir+"exception.fql", debugException, "debug.evaluate"),
		add("live-breakpoints", []string{"debugger.breakpoint", "debugger.control"}, false, dir+"control.fql", debugLiveBreakpoints).observing("debugger.breakpoint", 0),
		wire("wire.completion", []string{"debugger.lifecycle", "debugger.breakpoint"}, "breakpoint-inspection.fql", debugWireCompletion).
			observing("debugger.lifecycle", 0, 1).observing("debugger.breakpoint", 0),
		add("frames-and-inspection", []string{"debugger.frames", "debugger.locals", "debugger.parameters", "debugger.evaluate", "debugger.nested"},
			false, dir+"frames.fql", debugFrames, "debug.frames", "debug.selectFrame", "debug.evaluate", "debug.expand").
			observing("debugger.frames", 0, 1).observing("debugger.locals", 0, 1),
		add("control", []string{"debugger.lifecycle", "debugger.breakpoint", "debugger.control"}, false, dir+"control.fql", debugControl, "debug.frames").
			observing("debugger.lifecycle", 0, 1).observing("debugger.breakpoint", 0, 1),
		add("watch", []string{"debugger.watch"}, false, dir+"watch.fql", debugWatch, "debug.watch.add", "debug.watch.read", "debug.watch.remove", "debug.expand"),
		wire("collection-kinds", []string{"debugger.collection-kinds"}, dir+"collections.fql", debugCollectionKinds, "debug.expand"),
		wire("unknown-size", []string{"debugger.unknown-size"}, dir+"unknown.fql", debugUnknownSizes, "debug.expand"),
		wire("lazy-pages.wire", []string{"debugger.lazy-pages"}, dir+"large.fql", debugWirePages, "debug.expand", "debug.capabilities").observing("debugger.lazy-pages", 0),
		add("lazy-pages.local", []string{"debugger.lazy-pages"}, false, dir+"local-pages.fql", debugLocalPages, "debug.expand").observing("debugger.lazy-pages", 1),
		wire("stale-inspection", []string{"debugger.stale-inspection"}, dir+"stale.fql", debugStale, "debug.expand", "debug.evaluate", "debug.inspection.start", "debug.inspection.release", "debug.watch.add", "debug.watch.read", "debug.watch.remove"),
		loss,
	}
}

func debugWireCompletion(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("breakpoint-inspection.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, true)
	s.display(s.row(s.scope("Locals"), "answer"), "41.5")
	s.finish("continue", "completed")
	s.launch(nil, 1, 1, true)
	s.display(s.row(s.scope("Locals"), "answer"), "41.5")
	s.finish("stop", "cancelled")
	return s.err
}

func debugFrames(s *debugSession) error {
	s.open("debugger/frames.fql")
	s.breakpoint(8)
	s.launch(map[string]any{"input": 2, "label": "binding", "enabled": false, "empty": nil}, 8, 8, false)
	frames := s.frames()
	names := []string{}
	for _, frame := range frames {
		names = append(names, frame.Name)
	}
	s.require(slices.Equal(names, []string{"inner", "outer", "<main>"}), "stack order: %v", names)
	if s.err != nil {
		return s.err
	}
	for i, line := range []int{8, 10, 13} {
		s.require(frames[i].Handle != "" && locationMatches(frames[i].Position, s.source, line), "frame %d: %+v", i, frames[i])
		for _, other := range frames[:i] {
			s.require(other.Handle != frames[i].Handle, "duplicate native frame %s", other.Handle)
		}
	}
	s.require(frames[0].Handle == s.stopped.Frame, "initial selected frame %q, want %q", s.stopped.Frame, frames[0].Handle)
	locals := s.scope("Locals")
	for name, expected := range map[string]string{"same": "23", "text": `"ferret"`, "ready": "true", "missing": "NONE"} {
		row := s.row(locals, name)
		s.display(row, expected)
		s.require(row.Native, "local %s lacks a native model observation", name)
		s.require(!row.Expandable, "scalar %s is expandable", name)
		if row.Type != nil {
			typeName := map[string]string{"same": "Float", "text": "String", "ready": "Boolean", "missing": "None"}[name]
			s.require(*row.Type == typeName, "local %s type %q, want %q", name, *row.Type, typeName)
		}
	}
	params := s.scope("Parameters")
	for name, expected := range map[string]string{"@input": "2", "@label": `"binding"`, "@enabled": "false", "@empty": "NONE"} {
		row := s.row(params, name)
		s.display(row, expected)
		s.require(row.Native, "parameter %s lacks a native model observation", name)
	}
	box := s.row(locals, "box")
	s.display(box, "Object(2)")
	children := s.nativeChildren(box, "named").Rows
	empty := s.row(children, "empty")
	s.display(empty, "Array(0)")
	s.require(!empty.Expandable, "empty array is expandable")
	items := s.row(children, "items")
	rows := s.nativeChildren(items, "indexed").Rows
	emptyObject := s.row(rows, "1")
	s.display(emptyObject, "Object(0)")
	s.require(!emptyObject.Expandable, "empty object is expandable")
	item := s.row(rows, "0")
	values := s.row(s.nativeChildren(item, "named").Rows, "values")
	leaf := s.row(s.nativeChildren(values, "indexed").Rows, "1")
	s.display(leaf, "29")
	s.require(!leaf.Expandable, "scalar leaf is expandable")
	s.evaluate("same", "23")
	s.evaluate("same + 1", "24")
	s.evaluate("box.items[0].values[1]", "29")
	s.selectFrame(frames[1], 10)
	s.display(s.row(s.scope("Locals"), "same"), "12")
	s.evaluate("same", "12")
	s.selectFrame(frames[0], 8)
	s.evaluate("same +", "")
	s.display(s.row(s.scope("Locals"), "same"), "23")
	s.evaluate("same", "23")
	s.finish("continue", "completed")
	return s.err
}

func debugControl(s *debugSession) error {
	s.open("debugger/control.fql")
	s.breakpoint(4, 8)
	s.launch(nil, 4, 5, false)
	s.finish("stop", "cancelled")
	s.launch(nil, 4, 5, false)
	s.step("over", "step", 5)
	if column := s.stopped.Position.Column; column != nil {
		s.require(*column == 16, "UTF-16 step position: got %d, want 16", *column)
	}
	s.display(s.row(s.scope("Locals"), "text"), `"😀"`)
	s.step("over", "step", 6)
	s.display(s.row(s.scope("Locals"), "first"), "2")
	s.step("into", "step", 1)
	top := s.frames()
	s.require(len(top) == 2 && top[0].Name == "add" && top[0].Handle == s.stopped.Frame, "Step Into frames: %+v", top)
	s.display(s.row(s.scope("Locals"), "value"), "2")
	s.step("out", "step", 7)
	top = s.frames()
	s.require(len(top) == 1 && top[0].Name == "<main>" && top[0].Handle == s.stopped.Frame, "Step Out frames: %+v", top)
	s.display(s.row(s.scope("Locals"), "second"), "3")
	s.step("continue", "breakpoint", 8)
	s.display(s.row(s.scope("Locals"), "third"), "13")
	s.finish("continue", "completed")
	return s.err
}

func debugWatch(s *debugSession) error {
	s.open("debugger/watch.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, false)
	watch := s.addWatch("rows")
	s.readWatch(watch, "Array(1)")
	s.step("over", "step", 2)
	updated := s.readWatch(watch, "Array(2)")
	items := s.nativeChildren(updated, "indexed").Rows
	s.require(len(items) == 2, "refreshed watch children: %+v", items)
	if s.err != nil {
		return s.err
	}
	for i, want := range []string{"22", "33"} {
		member := s.row(s.nativeChildren(s.row(items, strconv.Itoa(i)), "named").Rows, "value")
		s.require(member.Native && member.Display != nil && *member.Display == want, "Watch.rows[%d].value: native=%t display=%s, want %q", i, member.Native, debugDisplay(member), want)
	}
	s.removeWatch(watch)
	s.finish("continue", "completed")
	return s.err
}

func debugCollectionKinds(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("debugger/collections.fql")
	s.breakpoint(5)
	s.launch(nil, 5, 5, true)
	locals := s.scope("Locals")
	for _, test := range []struct {
		name, view string
		names      []string
	}{
		{"named", "named", []string{"0", "e\u0301😀", "2"}},
		{"indexed", "indexed", []string{"0", "1", "2"}},
		{"mixed", "named", []string{"0", "e\u0301😀", "2"}},
		{"mixed", "indexed", []string{"0", "1", "2"}},
	} {
		page := s.nativeChildren(s.row(locals, test.name), test.view)
		s.require(page.Error == "" && page.Next == "" && slices.Equal(debugValueNames(page.Rows), test.names), "%s %s children: %+v", test.name, test.view, page)
		s.display(s.row(page.Rows, "0"), "Array(1)")
		s.display(s.row(page.Rows, "2"), "2")
	}
	bad := s.row(locals, "unreadable")
	s.require(s.nativeChildren(bad, "named").Error != "", "unreadable child view reported success")
	good := s.nativeChildren(bad, "indexed")
	s.require(good.Error == "" && slices.Equal(debugValueNames(good.Rows), []string{"0", "1"}), "unreadable view hid its indexed siblings: %+v", good)
	empty := s.row(locals, "empty")
	s.require(!empty.Expandable && (empty.Named == nil || *empty.Named == 0) && (empty.Indexed == nil || *empty.Indexed == 0), "empty provider collection: %+v", empty)
	s.finish("stop", "cancelled")
	return s.err
}

func debugUnknownSizes(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("debugger/unknown.fql")
	s.breakpoint(2)
	s.launch(nil, 2, 2, true)
	locals := s.scope("Locals")
	for _, view := range []string{"named", "indexed"} {
		node := s.row(locals, view)
		var rows []debugRow
		pages := 0
		var firstView *debugView
		next := ""
		for i := 0; s.err == nil; i++ {
			s.require(i < 5, "%s traversal did not exhaust after %d children", view, len(rows))
			page := s.expand(node, next, view, len(rows))
			s.require(page.Error == "", "%s page failed: %s", view, page.Error)
			if i == 0 {
				firstView = page.View
			}
			values := debugValues(page.Rows)
			if len(values) != 0 {
				pages++
			}
			rows = append(rows, values...)
			next = page.Next
			if next == "" {
				break
			}
			s.require(len(rows) < 103, "%s continued after final child", view)
		}
		s.require(len(rows) == 103, "%s traversal returned %d rows, want 103", view, len(rows))
		for i, row := range rows {
			name, value := strconv.Itoa(i), strconv.Itoa(i)
			if view == "named" && i == 1 {
				name = "e\u0301😀"
			}
			if i == 0 {
				value = "Array(1)"
			}
			s.require(row.Name == name, "%s child %d is %q, want %q", view, i, row.Name, name)
			s.display(row, value)
		}
		s.require(validUnknownTraversal(firstView, view, pages), "%s traversal with view %+v delivered %d nonempty pages", view, firstView, pages)
	}
	s.finish("stop", "cancelled")
	return s.err
}

func validUnknownTraversal(observed *debugView, view string, pages int) bool {
	return observed != nil && observed.Name == view && observed.Count == nil && pages >= 2
}

func debugValues(rows []debugRow) []debugRow {
	return slices.DeleteFunc(slices.Clone(rows), func(row debugRow) bool { return row.Kind != "value" })
}

func debugValueNames(rows []debugRow) []string {
	var names []string
	for _, row := range rows {
		if row.Kind == "value" {
			names = append(names, row.Name)
		}
	}
	return names
}

func debugWirePages(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("debugger/large.fql")
	s.breakpoint(1)
	before := s.reads("before-launch")
	s.launch(nil, 1, 1, true)
	results := s.row(s.scope("Locals"), "results")
	s.display(results, "Rows")
	s.require(results.Native, "collapsed collection summary lacks a native model observation")
	s.require(results.Indexed != nil && *results.Indexed == 1000000, "million-element collection summary: %+v", results)
	after := s.reads("collapsed")
	s.evidence.Reads = append(s.evidence.Reads, debugRead{Phase: "collapsed", Before: before, After: after})
	s.require(after == before, "collapsed collection read %d children", after-before)
	var caps struct{ DistantRange bool }
	s.call("debug.capabilities", nil, &caps)
	first := debugMeasuredPage(s, results, "", 0, "first")
	debugMeasuredPage(s, results, first.Next, len(debugValues(first.Rows)), "next")
	if caps.DistantRange {
		debugMeasuredPage(s, results, "", 999900, "distant")
	}
	s.finish("stop", "cancelled")
	if s.err == nil {
		final := s.reads("after-release")
		s.evidence.ReleasedReads = &final
	}
	return s.err
}

func debugMeasuredPage(s *debugSession, node debugRow, next string, offset int, label string) debugPage {
	if s.err != nil {
		return debugPage{}
	}
	before := s.reads(label + "-before")
	cursor := s.app.events.cursor()
	page := s.expand(node, next, "indexed", offset)
	after := s.reads(label + "-after")
	var requests []debugPageRequest
	for _, e := range s.app.events.snapshot()[cursor:] {
		if e.Event == "page" && e.ID == s.current.WireBinding && e.Page != nil {
			requests = append(requests, *e.Page)
		}
	}
	s.evidence.Reads = append(s.evidence.Reads, debugRead{Phase: label, Before: before, After: after, Pages: requests})
	rows := debugValues(page.Rows)
	s.require(debugPageValid(rows, offset, true), "incorrect %s page at %d: %+v", label, offset, page)
	s.require(page.Error == "" && len(page.Requests) > 0, "%s page lacks editor request evidence: %+v", label, page)
	s.require(checkReadBudget(requests, before, after, offset, len(rows)), "%s page read %d children for %d rows through %+v", label, after-before, len(rows), requests)
	return page
}

// The Wire host is isolated to this attempt. Every provider read and page must
// belong to a measured gesture, including the intervals before and after it.
func checkDebugReadHistory(events []wireEvent, binding uint64, phases []debugRead, final int64) bool {
	if len(phases) == 0 {
		return false
	}
	last := phases[0].Before
	var expected []debugPageRequest
	for _, phase := range phases {
		if phase.Before != last {
			return false
		}
		last = phase.After
		expected = append(expected, phase.Pages...)
	}
	var actual []debugPageRequest
	for _, e := range events {
		if e.Event == "page" {
			if e.ID != binding || e.Page == nil {
				return false
			}
			actual = append(actual, *e.Page)
		}
	}
	return last == final && slices.Equal(actual, expected)
}

func debugLocalPages(s *debugSession) error {
	s.open("debugger/local-pages.fql")
	s.breakpoint(2)
	s.launch(nil, 2, 2, false)
	locals := s.scope("Locals")
	for _, name := range []string{"array", "dataset"} {
		node := s.row(locals, name)
		s.require(node.Expandable, "%s is not expandable", name)
		first := s.expand(node, "", "indexed", 0)
		firstRows := debugValues(first.Rows)
		s.require(first.Error == "" && debugPageValid(firstRows, 0, false),
			"%s first page: %+v", name, first)
		second := s.expand(node, first.Next, "indexed", len(firstRows))
		s.require(second.Error == "" && debugPageValid(debugValues(second.Rows), len(firstRows), false),
			"%s second page: %+v", name, second)
	}
	s.finish("stop", "cancelled")
	return s.err
}

func debugPageValid(rows []debugRow, offset int, wire bool) bool {
	if len(rows) == 0 || len(rows) > 1000 {
		return false
	}
	for i, row := range rows {
		name := strconv.Itoa(i + offset)
		value := name
		if wire && name == "0" {
			value = "Array(1)"
		}
		if row.Name != name || row.Display == nil || *row.Display != value {
			return false
		}
	}
	return true
}

func checkReadBudget(requests []debugPageRequest, before, after int64, offset, count int) bool {
	if after-before != int64(count) || count <= 0 || count > 1000 {
		return false
	}
	for _, req := range requests {
		if req.Filter != "indexed" || req.Start != offset || req.Count <= 0 || req.Count > count {
			return false
		}
		offset += req.Count
		count -= req.Count
	}
	return count == 0
}

func debugStale(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("debugger/stale.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, true)
	watch := s.addWatch("rows")
	initial := s.readWatch(watch, "Rows")
	first := s.expand(initial, "", "indexed", 0)
	s.display(s.row(first.Rows, "0"), "Array(1)")
	row := s.row(s.scope("Locals"), "rows")
	s.display(row, "Rows")
	cursor := s.bridge.received.cursor()
	args := s.args()
	args["node"] = row.Handle
	var started debugInspection
	s.call("debug.inspection.start", args, &started)
	s.require(started.ID != "" && started.Frame == s.stopped.Frame && started.Generation == s.stopped.Generation && started.Node == row.Handle,
		"unattributed inspection start: %+v", started)
	held := s.traceInspection(cursor, "inspectionHeld", started)
	s.require(held.Rows == 100 && held.FirstName == "0" && held.FirstDisplay == "Array(1)",
		"held page does not contain the old stop's children: %+v", held)
	s.step("over", "step", 2)
	s.rejectStaleNode(row)
	updated := s.readWatch(watch, "Array(1)")
	current := s.expand(updated, "", "indexed", 0)
	s.require(checkStaleTree(current.Rows) && current.Rows[0].Native, "Watch before releasing old Variables: %+v", current)
	cursor = s.bridge.received.cursor()
	var observation struct{ Snapshots []debugTreeSnapshot }
	args = s.args()
	args["id"] = held.ID
	s.call("debug.inspection.release", args, &observation)
	released := s.traceInspection(cursor, "inspectionReleased", held)
	s.require(released == held, "released a different inspection: held %+v released %+v", held, released)
	if s.err == nil {
		s.err = checkStaleSnapshots(observation.Snapshots)
	}
	s.evaluate("rows[0]", "777")
	row = s.row(s.scope("Locals"), "rows")
	s.display(row, "Array(1)")
	page := s.expand(row, "", "indexed", 0)
	s.require(checkStaleTree(page.Rows), "subsequent expansion contains stale children: %+v", page)
	s.removeWatch(watch)
	s.finish("stop", "cancelled")
	return s.err
}

type debugTreeSnapshot struct {
	Parent string
	Rows   []debugRow
}

func checkStaleSnapshots(snapshots []debugTreeSnapshot) error {
	current := false
	for i, tree := range snapshots {
		switch tree.Parent {
		case "Rows":
			// VS Code finishes its pending expansion on the old tree before rebuilding it.
			if !current {
				continue
			}
		case "Array(1)":
			current = true
			if (len(tree.Rows) == 0 && i < len(snapshots)-1) || checkStaleTree(tree.Rows) {
				continue
			}
		}
		data, _ := json.Marshal(tree)
		return fmt.Errorf("obsolete or unidentified Variables presentation at sample %d: %s", i, data)
	}
	if !current {
		return fmt.Errorf("missing replacement Variables tree after obsolete delivery")
	}
	return nil
}

func checkStaleTree(rows []debugRow) bool {
	return len(rows) == 1 && rows[0].Kind == "value" && rows[0].Name == "0" && rows[0].Display != nil && *rows[0].Display == "777"
}

func debugHostLoss(s *debugSession) error {
	s.startApp("A")
	s.selectApp(true)
	s.open("breakpoint-inspection.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, false)
	s.display(s.row(s.scope("Locals"), "answer"), "41.5")
	if s.err != nil {
		return s.err
	}
	lost := s.app
	cursor := s.bridge.received.cursor()
	*s.phase = "abrupt Wire application loss"
	s.err = lost.lose(s.ctx)
	s.end(cursor, "failed")
	if s.err != nil {
		return s.err
	}
	end := s.current.End
	s.require(end.ExitCode != nil && *end.ExitCode == 1 && diagnosticMatches(end.Diagnostic, "unavailable", "connection", "transport", "eof", "closed"),
		"host loss lacked a failed exit and transport diagnostic: %+v", end)
	s.startApp("B")
	if s.err != nil {
		return s.err
	}
	if s.app.endpoint == lost.endpoint {
		// Keep the first replacement bound while acquiring a distinct endpoint.
		s.startApp("replacement")
		if s.err != nil {
			return s.err
		}
	}
	s.require(s.app.endpoint != lost.endpoint, "replacement reused failed endpoint %s", lost.endpoint)
	s.selectApp(true)
	s.open("debugger/recovered.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, true)
	s.display(s.row(s.scope("Locals"), "answer"), "73")
	s.finish("continue", "completed")
	if s.err != nil {
		return fmt.Errorf("recover after loss: %w", s.err)
	}
	return nil
}

func debugLiveBreakpoints(s *debugSession) error {
	s.open("debugger/control.fql")
	s.breakpoint(4)
	s.launch(nil, 4, 5, false)
	s.call("debug.breakpoints", map[string]any{"lines": []int{8}, "live": true}, nil)
	s.step("continue", "breakpoint", 8)
	s.finish("continue", "completed")
	return s.err
}

func debugException(s *debugSession) error {
	s.open("debugger/exception.fql")
	s.breakpoint(1)
	s.launch(map[string]any{"value": 5, "divisor": 0}, 1, 1, false)
	s.step("continue", "exception", 1)
	s.evaluate("numerator", "5")
	s.finish("continue", "failed")
	if s.err == nil {
		s.require(s.current.End.ExitCode != nil && *s.current.End.ExitCode == 1 && s.current.End.Diagnostic != "", "missing exception exit or diagnostic: %+v", s.current.End)
	}
	return s.err
}

func debugCancelPage(s *debugSession) error {
	s.startApp("A")
	s.selectApp(false)
	s.open("debugger/stale.fql")
	s.breakpoint(1)
	s.launch(nil, 1, 1, true)
	if s.err != nil {
		return s.err
	}
	op := runtimeSession{executionSession: executionSession{ctx: s.ctx, bridge: s.bridge, phase: s.phase, host: s.app.fixture}}
	for _, action := range []string{"dismiss", "step", "stop"} {
		if action != "dismiss" {
			s.launch(nil, 1, 1, true)
		}
		row := s.row(s.scope("Locals"), "rows")
		before := s.reads("before-" + action)
		if s.err != nil {
			return s.err
		}
		cursor := op.arm("variables")
		args := s.args()
		args["node"] = row.Handle
		s.call("debug.inspection.expand", args, nil)
		op.appEvent(s.app, cursor, "held", s.current.WireBinding, "variables")
		if err := errors.Join(s.err, op.err); err != nil {
			return err
		}
		switch action {
		case "dismiss":
			s.call("debug.inspection.dismiss", s.args(), nil)
		case "step":
			s.step("over", "step", 2)
		case "stop":
			s.finish("stop", "cancelled")
		}
		op.appEvent(s.app, cursor, "interrupted", s.current.WireBinding, "variables")
		if err := errors.Join(s.err, op.err); err != nil {
			return err
		}
		op.barrier("release", "variables")
		s.require(s.reads("after-"+action) == before, "%s performed cancelled provider reads", action)
		if action == "dismiss" {
			fresh := s.row(s.scope("Locals"), "rows")
			s.display(s.row(s.nativeChildren(fresh, "indexed").Rows, "0"), "Array(1)")
		}
		if action == "step" {
			s.evaluate("rows[0]", "777")
		}
		if action != "stop" {
			s.finish("stop", "cancelled")
		}
	}
	return errors.Join(s.err, op.err)
}
