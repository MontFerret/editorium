package conformance

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
)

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
		found = found || *d.Range == *want
	}
	if want != nil && !found {
		return fmt.Errorf("missing error at %+v in %+v", *want, *got)
	}
	return nil
}

func diagnosticChanges(s *languageSession) error {
	invalid := s.open("document.open", "invalid.fql")
	s.diagnose(invalid, &span{point{0, 7}, point{0, 8}}, nil)
	d := s.open("document.open", "query.fql")
	other := s.open("document.open", "nested/query.fql")
	s.diagnose(d, nil, nil)
	s.diagnose(other, nil, nil)
	original := d.Text
	first := span{point{0, 14}, point{0, 15}}
	d = s.edit(d, "return [\"🙂\", )]", nil)
	s.diagnose(d, &first, nil)
	s.disk(d, original)
	second := span{point{1, 7}, point{1, 8}}
	d = s.edit(d, "// changed\nreturn )", &span{point{0, 0}, point{0, 16}})
	s.diagnose(d, &second, &first)
	s.diagnose(other, nil, nil)
	d = s.edit(d, "42", &second)
	s.diagnose(d, nil, nil)
	s.require(d.Dirty, "corrected buffer was saved unexpectedly")
	s.disk(d, original)
	d = s.document("document.save", d, nil)
	s.disk(d, d.Text)
	s.document("document.close", d, nil)
	reopened := s.open("document.open", "query.fql")
	s.require(reopened.Text == "// changed\nreturn 42" && reopened.Handle != d.Handle, "wrong reopened buffer %+v", reopened)
	s.diagnose(reopened, nil, nil)
	untouched := s.document("document.read", other, nil)
	s.require(untouched.Text == other.Text && !untouched.Dirty, "unrelated document changed")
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
	for _, sample := range []struct {
		text, label string
		cursor      point
	}{
		{"re", "return", point{0, 2}}, {"return ab", "abs", point{0, 9}}, {"return math::ab", "math::abs", point{0, 15}},
		{"let cobaltLocal = 8\nreturn [\"🙂\", coba]", "cobaltLocal", point{1, 18}},
	} {
		d = s.edit(d, sample.text, nil)
		list := s.document("completion", d, map[string]any{"position": sample.cursor}).Candidates
		if s.err == nil {
			s.err = checkCandidate(list, sample.label)
		}
	}
	d = s.edit(d, "retu", nil)
	edited := s.document("completion.accept", d, map[string]any{"position": point{0, 4}, "label": "return"})
	s.require(edited.Text == "return", "completion inserted %q, want return", edited.Text)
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
