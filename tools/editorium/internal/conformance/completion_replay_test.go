package conformance

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCompletionTraceRequiresEachLiveObservation(t *testing.T) {
	type reply struct {
		method string
		doc    observation
	}
	doc := observation{Handle: "open", Path: "/query.fql", URI: "file:///query.fql", Revision: "initial", Language: "ferret"}
	valid := []reply{{"document.open", doc}}
	doc.Diagnostics = &[]diagnostic{}
	valid = append(valid, reply{"diagnostics", doc})
	for _, sample := range completionSamples {
		doc.Text, doc.Revision = sample.text, "edit-"+sample.label
		valid = append(valid, reply{"document.edit", doc})
		if sample.method == "completion" {
			doc.Candidates = &[]string{sample.label}
		} else {
			doc.Text, doc.Revision = "return", "accepted"
		}
		valid = append(valid, reply{sample.method, doc})
	}
	for _, tc := range []struct {
		name      string
		change    func([]reply) []reply
		wantError string
	}{
		{"complete", nil, ""},
		{"missing sample", func(r []reply) []reply { return slices.Delete(r, 4, 6) }, "expected edit"},
		{"missing acceptance", func(r []reply) []reply { return r[:len(r)-1] }, "finished 4 of 5"},
		{"empty candidates", func(r []reply) []reply { r[3].doc.Candidates = &[]string{}; return r }, "missing completion candidate"},
		{"wrong label", func(r []reply) []reply { r[5].doc.Candidates = &[]string{"return"}; return r }, "missing completion candidate"},
		{"stale revision", func(r []reply) []reply { r[3].doc.Revision = "initial"; return r }, "stale completion"},
		{"wrong handle", func(r []reply) []reply { r[3].doc.Handle = "other"; return r }, "document handle"},
		{"wrong insertion", func(r []reply) []reply { r[len(r)-1].doc.Text = "retu"; return r }, "completion inserted"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			replies := slices.Clone(valid)
			if tc.change != nil {
				replies = tc.change(replies)
			}
			replies = append(replies, reply{method: "shutdown"})
			var trace strings.Builder
			for i, r := range replies {
				data, err := json.Marshal(r.doc)
				if err != nil {
					t.Fatal(err)
				}
				fmt.Fprintf(&trace, "> %d %s\n< {\"id\":%d,\"result\":%s}\n", i+1, r.method, i+1, data)
			}
			files := fstest.MapFS{"bridge.log": {Data: []byte(trace.String())}}
			err := validateLaunchEvidence(files, Select("language.completion")[0], result{})
			if tc.wantError == "" {
				if err != nil {
					t.Fatal(err)
				}
			} else if err == nil || !strings.Contains(err.Error(), tc.wantError) {
				t.Fatalf("got %v, want %q", err, tc.wantError)
			}
		})
	}
}
