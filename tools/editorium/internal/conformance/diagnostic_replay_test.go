package conformance

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestDiagnosticTraceRequiresTheObservedLifecycle(t *testing.T) {
	doc := func(file, handle, text string) observation {
		return observation{Path: `D:\runner\workspace\language\` + file, URI: "file:///D:/workspace/language/" + strings.ReplaceAll(file, `\`, "/"), Handle: handle, Language: "Ferret", Revision: "1", Text: text}
	}
	type reply struct {
		method string
		doc    observation
	}
	diagnose := func(doc observation, errors ...span) reply {
		diagnostics := []diagnostic{}
		for _, location := range errors {
			diagnostics = append(diagnostics, diagnostic{Severity: "error", Range: &location})
		}
		doc.Diagnostics = &diagnostics
		switch doc.Revision {
		case "4":
			doc.AnalysisVersion = new(1)
		case "5":
			doc.AnalysisVersion = new(2)
		case "6":
			doc.AnalysisVersion = new(3)
		default:
			doc.AnalysisVersion = new(0)
		}
		return reply{"diagnostics", doc}
	}
	invalid := doc("invalid.fql", "1", "return )\n")
	query := doc("query.fql", "2", "return 1\n")
	sibling := doc(`nested\query.fql`, "3", "return 2\n")
	first, second, corrected := query, query, query
	first.Revision, first.Text, first.Dirty = "4", "return [\"🙂\", )]", true
	second.Revision, second.Text, second.Dirty = "5", "// changed\nreturn )", true
	corrected.Revision, corrected.Text, corrected.Dirty = "6", "// changed\nreturn 42", true
	saved := corrected
	saved.Dirty = false
	reopened := saved
	reopened.Handle = "4"
	initialSpan := span{point{0, 7}, point{0, 8}}
	emojiSpan := span{point{0, 14}, point{0, 15}}
	secondSpan := span{point{1, 7}, point{1, 8}}
	valid := []reply{
		{"document.open", invalid}, diagnose(invalid, initialSpan),
		{"document.open", query}, {"document.open", sibling}, diagnose(query), diagnose(sibling),
		{"document.edit", first}, diagnose(first, emojiSpan),
		{"document.edit", second}, diagnose(second, secondSpan), diagnose(sibling),
		{"document.edit", corrected}, diagnose(corrected),
		{"document.save", saved}, {"document.close", saved}, {"document.open", reopened},
		diagnose(reopened), {"document.read", sibling},
	}
	checkTrace := func(t *testing.T, editor string, replies []reply, want string) {
		t.Helper()
		var trace strings.Builder
		for i, r := range append(replies, reply{method: "shutdown"}) {
			data, err := json.Marshal(r.doc)
			if err != nil {
				t.Fatal(err)
			}
			fmt.Fprintf(&trace, "> %d %s\n< {\"id\":%d,\"result\":%s}\n", i+1, r.method, i+1, data)
		}
		err := validateLaunchEvidence(fstest.MapFS{"bridge.log": {Data: []byte(trace.String())}}, Select("language.diagnostics")[0], result{Editor: editor})
		if want == "" {
			if err != nil {
				t.Fatal(err)
			}
		} else if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("got %v, want %q", err, want)
		}
	}
	t.Run("VS Code revision without analysisVersion", func(t *testing.T) {
		replies := slices.Clone(valid)
		for i := range replies {
			replies[i].doc.AnalysisVersion = nil
		}
		checkTrace(t, "vscode", replies, "")
	})
	for _, editor := range []string{"jetbrains", "vscode"} {
		t.Run(editor+"/aliased sibling URI", func(t *testing.T) {
			replies := slices.Clone(valid)
			for i := range replies {
				if editor == "vscode" {
					replies[i].doc.AnalysisVersion = nil
				}
				if replies[i].doc.Path == sibling.Path {
					replies[i].doc.URI = query.URI
				}
			}
			checkTrace(t, editor, replies, fmt.Sprintf("fixture nested/query.fql shares URI %q with query.fql", query.URI))
		})
	}
	for _, tc := range []struct {
		name   string
		change func([]reply) []reply
		want   string
	}{
		{"complete", nil, ""},
		{"missing publication version", func(r []reply) []reply { r[1].doc.AnalysisVersion = nil; return r }, "invalid diagnostic analysisVersion"},
		{"negative publication version", func(r []reply) []reply { r[1].doc.AnalysisVersion = new(-1); return r }, "invalid diagnostic analysisVersion"},
		{"stale publication after edit", func(r []reply) []reply { r[9].doc.AnalysisVersion = new(1); return r }, "stale diagnostic analysisVersion"},
		{"changed version on unchanged sibling", func(r []reply) []reply { r[10].doc.AnalysisVersion = new(1); return r }, "analysisVersion changed on unchanged document"},
		{"reopen resets native version", func(r []reply) []reply { r[16].doc.AnalysisVersion = new(0); return r }, ""},
		{"empty initial publication", func(r []reply) []reply { r[1] = diagnose(invalid); return r }, "missing error"},
		{"duplicate", func(r []reply) []reply { r[1] = diagnose(invalid, initialSpan, initialSpan); return r }, "expected one syntax error"},
		{"replacement retained previous error", func(r []reply) []reply { r[9] = diagnose(second, secondSpan, emojiSpan); return r }, "obsolete"},
		{"stale revision", func(r []reply) []reply { r[9].doc.Revision = first.Revision; return r }, "stale diagnostics"},
		{"replacement on sibling", func(r []reply) []reply { r[9] = diagnose(sibling, secondSpan); return r }, "expected diagnostics on query.fql"},
		{"skipped clearing", func(r []reply) []reply { return slices.Delete(r, 12, 13) }, "expected diagnostics on query.fql"},
		{"cleared while still invalid", func(r []reply) []reply { r[11].doc.Text = second.Text; return r }, "unexpected buffer"},
		{"reused handle", func(r []reply) []reply { r[15].doc.Handle = query.Handle; return r }, "fresh handle"},
		{"missing final control", func(r []reply) []reply { return r[:len(r)-1] }, "diagnostics trace finished"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := slices.Clone(valid)
			if tc.change != nil {
				replies = tc.change(replies)
			}
			checkTrace(t, "jetbrains", replies, tc.want)
		})
	}
}
