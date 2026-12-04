package conformance

import (
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestRecognitionEvidence(t *testing.T) {
	const root = `C:\Editorium Test\workspace\language\`
	control := observation{Path: root + `control.txt`, URI: "control", Handle: "1", Revision: "1", Language: "text"}
	query := observation{Path: root + `query.fql`, URI: "query", Handle: "2", Revision: "1", Language: "ferret"}
	created := observation{Path: root + `nested\new.fql`, URI: "new", Handle: "3", Revision: "1", Language: "ferret"}
	reopened := created
	reopened.Handle = "4"
	scenario := Select("language.file-recognition")[0]
	for _, test := range []struct {
		name   string
		change func([]observation)
	}{
		{"passing", nil},
		{"control", func(d []observation) { d[0].Language = "ferret" }},
		{"server started", func(d []observation) { d[1].PID = 123 }},
		{"wrong query", func(d []observation) { d[2].Path = root + "fake.fql" }},
		{"unrecognized creation", func(d []observation) { d[3].Language = "text" }},
		{"reused handle", func(d []observation) { d[5].Handle = d[3].Handle }},
		{"different URI", func(d []observation) { d[5].URI = "different" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			observations := []observation{control, {}, query, created, created, reopened}
			if test.change != nil {
				test.change(observations)
			}
			var trace strings.Builder
			for i, observed := range observations {
				id := i + 1
				fmt.Fprintf(&trace, "> %d %s\n< {\"id\":%d,\"result\":%s}\n", id, recognitionSteps[i].method, id, evidenceJSON(t, observed).Data)
			}
			fmt.Fprint(&trace, "> 7 shutdown\n< {\"id\":7,\"result\":{}}\n")
			err := validateLaunchEvidence(fstest.MapFS{"bridge.log": {Data: []byte(trace.String())}}, scenario, result{})
			if (err == nil) != (test.change == nil) {
				t.Fatalf("recognition replay returned %v", err)
			}
		})
	}
}
