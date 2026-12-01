package conformance

import "strings"

// Case owns the fixtures, operations and assertions shared by every editor.
type Case struct {
	ID                           string
	contracts, files, operations []string
	language                     func(*languageSession) error
}

func Select(filter string) []Case {
	const query = "language/query.fql"
	const sibling = "language/nested/query.fql"
	language := func(id string, extraContracts, files, ops []string, run func(*languageSession) error) Case {
		return Case{id, append([]string{id}, extraContracts...), files, append([]string{"document.open", "shutdown"}, ops...), run}
	}
	cases := []Case{
		{CaseID, []string{"runtime.discover", "runtime.select-named", "debugger.breakpoint", "debugger.frames", "debugger.locals", "debugger.lifecycle"}, []string{"breakpoint-inspection.fql"}, operations, nil},
		language("language.file-recognition", nil, []string{query, "language/control.txt"}, []string{"document.create", "document.close", "server.status"}, recognition),
		language("language.diagnostics", []string{"language.document-sync"}, []string{query, sibling, "language/invalid.fql"}, []string{"document.edit", "document.read", "document.save", "document.close", "diagnostics"}, diagnosticChanges),
		language("language.completion", nil, []string{query}, []string{"document.edit", "completion", "completion.accept", "diagnostics"}, completions),
		language("language.hover", []string{"language.definition"}, []string{query}, []string{"hover", "definition", "diagnostics", "document.edit"}, symbolInformation),
		language("language.format", nil, []string{"language/unformatted.fql", sibling}, []string{"document.edit", "document.read", "document.save", "format", "diagnostics"}, formatting),
		language("language.highlighting", nil, []string{"language/highlighting.fql"}, []string{"highlighting", "diagnostics"}, highlighting),
		language("language.lifecycle", nil, []string{query}, []string{"document.edit", "diagnostics", "server.status", "server.restart", "server.disrupt", "hover"}, lifecycle),
	}
	var selected []Case
	for _, c := range cases {
		if filter == "" || c.ID == filter || strings.HasPrefix(c.ID, filter+".") {
			selected = append(selected, c)
		}
	}
	return selected
}

func Matches(filter string) bool { return len(Select(filter)) > 0 }
