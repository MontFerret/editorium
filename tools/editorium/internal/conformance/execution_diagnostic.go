package conformance

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

func checkExecutionDiagnostic(s *executionSession, r *executionEvidence, message string, line int) {
	if s.err != nil {
		return
	}
	*s.phase = "execution diagnostic"
	raw := r.Terminal.Raw
	s.require(strings.Contains(strings.ToLower(raw), message),
		"diagnostic for %s lacks %q: %s", r.Source.Path, message, raw)
	if line == 0 {
		return
	}
	relative, err := filepath.Rel(s.workspace, r.Source.Path)
	if err != nil {
		s.err = err
		return
	}
	paths := regexp.QuoteMeta(filepath.ToSlash(r.Source.Path)) + "|" + regexp.QuoteMeta(filepath.ToSlash(relative))
	location := regexp.MustCompile(fmt.Sprintf(`(?m)^(?:%s):%d:[1-9][0-9]*(?:\s|$)`, paths, line))
	s.require(location.MatchString(strings.ReplaceAll(raw, "\\", "/")),
		"diagnostic for %s lacks source location on line %d: %s", r.Source.Path, line, raw)
}
