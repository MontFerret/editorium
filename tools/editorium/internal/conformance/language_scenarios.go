package conformance

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

func checkDocumentRevision(method, previous, observed string) error {
	switch method {
	case "document.edit", "format", "completion.accept", "document.save":
		return nil
	}
	if observed != previous {
		return fmt.Errorf("stale %s observation: got revision %q, want %q", method, observed, previous)
	}
	return nil
}

func recognition(s *languageSession) error {
	control := s.open("document.open", "control.txt")
	s.require(!strings.EqualFold(control.Language, "ferret"), "control classified as %q", control.Language)
	status := s.call("server.status", nil)
	s.require(status.PID == 0, "opening plain text started language server %d", status.PID)
	existing := s.open("document.open", "query.fql")
	created := s.open("document.create", "nested/new.fql")
	s.document("document.close", created, nil)
	reopened := s.open("document.open", "nested/new.fql")
	for _, d := range []observation{existing, created, reopened} {
		s.require(strings.EqualFold(d.Language, "ferret"), "%s classified as %q", d.Path, d.Language)
	}
	s.require(reopened.Handle != created.Handle, "reopened document reused handle %q", created.Handle)
	return s.err
}

func checkDiagnostics(got *[]diagnostic, want, obsolete *span) error {
	if got == nil {
		return fmt.Errorf("analysis did not return a diagnostic publication")
	}
	errors := 0
	found := false
	for _, d := range *got {
		if d.Severity != "error" {
			continue
		}
		if want == nil {
			return fmt.Errorf("unexpected error %+v", d)
		}
		if d.Range == nil {
			return fmt.Errorf("error lacks a source range: %+v", d)
		}
		if obsolete != nil && *d.Range == *obsolete {
			return fmt.Errorf("obsolete error at %+v: %s", *obsolete, d.Message)
		}
		errors++
		found = found || *d.Range == *want
	}
	if want != nil && !found {
		return fmt.Errorf("missing error at %+v in %+v", *want, *got)
	}
	if errors > 1 {
		return fmt.Errorf("expected one syntax error at %+v, received %d", *want, errors)
	}
	return nil
}

func diagnosticChanges(s *languageSession) error {
	checks := newDiagnosticReplay(s.editor)
	var saved string
	for _, step := range diagnosticSteps {
		previous := checks.documents[step.file]
		var doc observation
		switch step.method {
		case "document.open":
			doc = s.open(step.method, step.file)
			if step.file == "query.fql" && previous.Handle == "" {
				saved = doc.Text
			}
		case "document.edit":
			doc = s.edit(previous, step.edit, step.selection)
		default:
			doc = s.document(step.method, previous, nil)
		}
		if s.err != nil {
			return s.err
		}
		if err := checks.observe(step.method, doc); err != nil {
			return err
		}
		if step.method == "diagnostics" && doc.Dirty {
			s.disk(doc, saved)
		}
		if step.method == "document.save" {
			s.disk(doc, doc.Text)
		}
	}
	return s.err
}

func checkCandidate(items *[]string, want string) error {
	if items == nil {
		return fmt.Errorf("completion returned no result for %q", want)
	}
	if !slices.Contains(*items, want) {
		return fmt.Errorf("missing completion candidate %q in %v", want, *items)
	}
	return nil
}
func completions(s *languageSession) error {
	d := s.open("document.open", "query.fql")
	s.diagnose(d, nil, nil)
	for _, sample := range completionSamples {
		d = s.edit(d, sample.text, nil)
		args := map[string]any{"position": sample.cursor}
		if sample.method == "completion.accept" {
			args["label"] = sample.label
		}
		out := s.document(sample.method, d, args)
		if s.err == nil {
			s.err = sample.check(out)
		}
	}
	return s.err
}

func symbolInformation(s *languageSession) error {
	d := s.open("document.open", "query.fql")
	s.diagnose(d, nil, nil)
	s.hover(d, point{2, 8}, "add", "left", "right")
	target := s.document("definition", d, map[string]any{"position": point{2, 12}}).Target
	s.require(target != nil && filepath.Clean(target.Path) == d.Path && target.Position != nil && *target.Position == (point{0, 4}), "unexpected definition: %+v", target)
	d = s.edit(d, "return abs(-1)", nil)
	s.hover(d, point{0, 8}, "abs", "number", "float", "absolute")
	return s.err
}

func checkFormatted(text, want string) error {
	if text != want {
		return fmt.Errorf("formatted text = %q, want %q", text, want)
	}
	return nil
}
func formatting(s *languageSession) error {
	d := s.open("document.open", "unformatted.fql")
	other := s.open("document.open", "nested/query.fql")
	s.diagnose(d, nil, nil)
	original := d.Text
	for i, name := range []string{"formatted.golden", "dirty.golden"} {
		if i == 1 {
			d = s.edit(d, "LET result={first:1,second:2}\nRETURN result\n", nil)
		}
		d = s.document("format", d, nil)
		want := s.golden(name)
		if s.err == nil {
			s.err = checkFormatted(d.Text, want)
		}
		again := s.document("format", d, nil)
		s.require(again.Text == d.Text && again.Revision == d.Revision, "second format changed the formatted document")
		s.disk(d, original)
	}
	untouched := s.document("document.read", other, nil)
	s.require(untouched.Text == other.Text && !untouched.Dirty, "format changed sibling")
	d = s.document("document.save", d, nil)
	s.disk(d, d.Text)
	return s.err
}

func highlighting(s *languageSession) error {
	d := s.open("document.open", "highlighting.fql")
	s.diagnose(d, nil, nil)
	observed := s.document("highlighting", d, map[string]any{"positions": []point{{0, 4}, {1, 1}, {1, 5}, {1, 13}, {2, 17}}})
	want := []string{"comment", "keyword", "identifier", "number", "string"}
	s.require(slices.Equal(observed.Categories, want), "highlight categories %v, want %v", observed.Categories, want)
	return s.err
}

func lifecycle(s *languageSession) error {
	d := s.open("document.open", "query.fql")
	s.diagnose(d, nil, nil)
	original := d.Text
	d = s.edit(d, "func dirtySymbol(x) => x\nreturn dirtySymbol(3)", nil)
	s.hover(d, point{1, 12}, "dirtySymbol", "x")
	previous := s.call("server.status", nil).PID
	s.require(previous > 0, "no independent language server process")
	for _, op := range []string{"server.restart", "server.disrupt"} {
		transition := s.call(op, map[string]any{"pid": previous})
		s.require(transition.PID == previous, "missing exit of previous language server %d", previous)
		if op == "server.disrupt" {
			s.require(transition.Failure != "", "editor did not report the observed server loss")
			s.call("server.restart", nil)
		}
		s.diagnose(d, nil, nil)
		s.hover(d, point{1, 12}, "dirtySymbol", "x")
		current := s.call("server.status", nil).PID
		s.require(current > 0 && current != previous, "server process did not change from %d", previous)
		previous = current
		s.disk(d, original)
	}
	if s.err == nil {
		s.waitForExit, s.err = observeLSPExit(previous)
	}
	return s.err
}
