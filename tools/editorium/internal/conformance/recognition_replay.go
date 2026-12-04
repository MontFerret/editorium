package conformance

import (
	"fmt"
	"strings"
)

var recognitionSteps = []struct{ method, file string }{
	{"document.open", "control.txt"},
	{"server.status", ""},
	{"document.open", "query.fql"},
	{"document.create", "nested/new.fql"},
	{"document.close", "nested/new.fql"},
	{"document.open", "nested/new.fql"},
}

type recognitionReplay struct {
	next    int
	root    string
	created observation
}

func (r *recognitionReplay) observe(method string, observed observation) error {
	if r.next == len(recognitionSteps) || method != recognitionSteps[r.next].method {
		return fmt.Errorf("unexpected recognition operation %s at step %d", method, r.next+1)
	}
	step := recognitionSteps[r.next]
	if method == "server.status" {
		if observed.PID != 0 {
			return fmt.Errorf("opening plain text started language server %d", observed.PID)
		}
	} else {
		root, ok := strings.CutSuffix(strings.ReplaceAll(observed.Path, `\`, "/"), "/language/"+step.file)
		if !ok || root == "" || r.next != 0 && r.root != root {
			return fmt.Errorf("expected %s within the recognition workspace, received %s", step.file, observed.Path)
		}
		r.root = root
		if observed.Language == "" || strings.EqualFold(observed.Language, "ferret") != (step.file != "control.txt") {
			return fmt.Errorf("%s classified as %q", step.file, observed.Language)
		}
	}
	switch method {
	case "document.create":
		r.created = observed
	case "document.close":
		if observed.Handle != r.created.Handle || observed.URI != r.created.URI || observed.Revision != r.created.Revision {
			return fmt.Errorf("closed document differs from the created document: %+v", observed)
		}
	case "document.open":
		if step.file == "nested/new.fql" && (observed.Handle == r.created.Handle || observed.URI != r.created.URI) {
			return fmt.Errorf("reopen must retain the file URI under a fresh handle: %+v", observed)
		}
	}
	r.next++
	return nil
}

func (r *recognitionReplay) complete() error {
	if r.next != len(recognitionSteps) {
		return fmt.Errorf("recognition trace finished %d of %d steps", r.next, len(recognitionSteps))
	}
	return nil
}
