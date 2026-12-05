package conformance

// Case owns the fixtures, operations and assertions shared by every editor.
type Case struct {
	ID                           string
	contracts, files, operations []string
	applications                 []string // mandatory named Wire fixtures
	language                     func(*languageSession) error
	execution                    func(*executionSession) error
	runtime                      func(*runtimeSession) error
	debugger                     func(*debugSession) error
	wire                         bool
	withoutDaemon                bool
	runCoverage                  runCoverage
	observations                 map[string][]int
}

type runCoverage uint8

const (
	anyRunCoverage runCoverage = iota
	runAndDebugCoverage
	runOnlyCoverage
)

func Select(filter string) []Case {
	const query = "language/query.fql"
	const sibling = "language/nested/query.fql"
	language := func(id string, extraContracts, files, ops []string, run func(*languageSession) error) Case {
		return Case{ID: id, contracts: append([]string{id}, extraContracts...), files: files, operations: append([]string{"document.open", "shutdown"}, ops...), language: run}
	}
	fileRecognition := language("language.file-recognition", nil, []string{query, "language/control.txt"}, []string{"document.create", "document.close", "server.status"}, recognition)
	fileRecognition.withoutDaemon = true
	cases := []Case{
		Case{ID: CaseID, contracts: []string{"runtime.discover", "runtime.select-named", "debugger.breakpoint", "debugger.frames", "debugger.locals", "debugger.lifecycle"}, files: []string{"breakpoint-inspection.fql"}, operations: operations, wire: true}.
			observing("runtime.discover").
			observing("runtime.select-named").
			observing("debugger.breakpoint", 0).
			observing("debugger.frames", 0).
			observing("debugger.locals", 0).
			observing("debugger.lifecycle", 0),
		fileRecognition,
		language("language.diagnostics", []string{"language.document-sync"}, []string{query, sibling, "language/invalid.fql"}, []string{"document.edit", "document.read", "document.save", "document.close", "diagnostics"}, diagnosticChanges),
		language("language.completion", nil, []string{query}, []string{"document.edit", "completion", "completion.accept", "diagnostics"}, completions),
		language("language.hover", []string{"language.definition"}, []string{query}, []string{"hover", "definition", "diagnostics", "document.edit"}, symbolInformation),
		language("language.signature", nil, []string{"language/signature #1.fql"}, []string{"signature", "document.edit", "diagnostics"}, signatures),
		language("language.document-symbols", nil, []string{query}, []string{"symbols", "document.edit", "diagnostics"}, documentSymbols),
		language("language.format", nil, []string{"language/unformatted.fql", sibling}, []string{"document.edit", "document.read", "document.save", "format", "diagnostics"}, formatting),
		language("language.highlighting", nil, []string{"language/highlighting.fql"}, []string{"highlighting", "diagnostics"}, highlighting),
		language("language.lifecycle", nil, []string{query}, []string{"document.edit", "diagnostics", "server.status", "server.restart", "server.disrupt", "hover"}, lifecycle),
	}
	cases = append(cases, debuggerCases()...)
	cases = append(cases, executionCases()...)
	cases = append(cases, runtimeCases()...)
	var selected []Case
	for _, c := range cases {
		if selectedCase(filter, c.ID) {
			selected = append(selected, c)
		}
	}
	return selected
}

func Matches(filter string) bool { return len(Select(filter)) > 0 }

// observing selects the inventory aspects exercised by a case. A smoke
// observation can name a contract without satisfying any of its aspects.
func (c Case) observing(contract string, aspects ...int) Case {
	if c.observations == nil {
		c.observations = make(map[string][]int)
	}
	c.observations[contract] = aspects
	return c
}
