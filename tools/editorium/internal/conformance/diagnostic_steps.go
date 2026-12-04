package conformance

type diagnosticStep struct {
	method, file      string
	edit, wantText    string
	selection         *span
	errorAt, obsolete *span
}

// These steps drive the live editor and validate the observations retained for replay.
var diagnosticSteps = []diagnosticStep{
	{method: "document.open", file: "invalid.fql", wantText: "return )\n"},
	{method: "diagnostics", file: "invalid.fql", errorAt: &span{point{0, 7}, point{0, 8}}},
	{method: "document.open", file: "query.fql"},
	{method: "document.open", file: "nested/query.fql"},
	{method: "diagnostics", file: "query.fql"},
	{method: "diagnostics", file: "nested/query.fql"},
	{method: "document.edit", file: "query.fql", edit: "return [\"🙂\", )]"},
	{method: "diagnostics", file: "query.fql", errorAt: &span{point{0, 14}, point{0, 15}}},
	{method: "document.edit", file: "query.fql", selection: &span{point{0, 0}, point{0, 16}}, edit: "// changed\nreturn )"},
	{method: "diagnostics", file: "query.fql", errorAt: &span{point{1, 7}, point{1, 8}}, obsolete: &span{point{0, 14}, point{0, 15}}},
	{method: "diagnostics", file: "nested/query.fql"},
	{method: "document.edit", file: "query.fql", selection: &span{point{1, 7}, point{1, 8}}, edit: "42", wantText: "// changed\nreturn 42"},
	{method: "diagnostics", file: "query.fql"},
	{method: "document.save", file: "query.fql"},
	{method: "document.close", file: "query.fql"},
	{method: "document.open", file: "query.fql"},
	{method: "diagnostics", file: "query.fql"},
	{method: "document.read", file: "nested/query.fql"},
}
