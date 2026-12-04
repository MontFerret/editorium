package conformance

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

type point struct {
	Line   int `json:"line"`
	Column int `json:"column"`
}
type span struct {
	Start point `json:"start"`
	End   point `json:"end"`
}
type diagnostic struct {
	Severity, Message string
	Range             *span
}
type observation struct {
	Path, URI, Handle, Revision, Language, Text, Hover, Failure string
	Dirty                                                       bool
	Diagnostics                                                 *[]diagnostic
	AnalysisVersion                                             *int `json:"analysisVersion,omitempty"`
	Candidates                                                  *[]string
	Target                                                      *struct {
		Path     string
		Position *point
	}
	Categories []string
	Signatures []string
	Symbols    []string
	PID        int
}

type languageSession struct {
	waitForExit            func(time.Duration) error
	ctx                    context.Context
	bridge                 *bridge
	workspace, fixtureRoot string
	editor                 string
	phase                  *string
	err                    error
}

// Retain the first failed step. Later steps issue no editor operations.
func (s *languageSession) require(ok bool, format string, args ...any) {
	if !ok && s.err == nil {
		s.err = fmt.Errorf(format, args...)
	}
}
func (s *languageSession) call(method string, args map[string]any) (out observation) {
	if s.err != nil {
		return
	}
	*s.phase = method
	s.err = s.bridge.call(s.ctx, method, args, &out)
	return
}
func (s *languageSession) open(method, file string) observation {
	path := filepath.Join(s.workspace, "language", file)
	out := s.call(method, map[string]any{"path": path})
	s.require(filepath.Clean(out.Path) == path && out.URI != "" && out.Handle != "" && out.Revision != "" && out.Language != "", "missing or incorrect document identity: %+v", out)
	return out
}
func (s *languageSession) document(method string, d observation, args map[string]any) observation {
	if args == nil {
		args = map[string]any{}
	}
	args["handle"] = d.Handle
	args["revision"] = d.Revision
	out := s.call(method, args)
	s.require(out.Handle == d.Handle && out.URI == d.URI && out.Path == d.Path && out.Revision != "", "%s returned a different document: %+v", method, out)
	if s.err == nil {
		s.err = checkDocumentRevision(method, d.Revision, out.Revision)
	}
	return out
}
func (s *languageSession) edit(d observation, text string, r *span) observation {
	args := map[string]any{"text": text}
	if r != nil {
		args["range"] = r
	}
	return s.document("document.edit", d, args)
}
func (s *languageSession) diagnose(d observation, want *span, obsolete *span) {
	out := s.document("diagnostics", d, nil)
	if s.err != nil {
		return
	}
	s.err = checkDiagnostics(out.Diagnostics, want, obsolete)
}
func (s *languageSession) disk(d observation, want string) {
	if s.err != nil {
		return
	}
	data, err := os.ReadFile(d.Path)
	s.require(err == nil && string(data) == want, "saved bytes for %s = %q (%v), want %q", d.Path, data, err, want)
}
func (s *languageSession) golden(name string) string {
	data, err := os.ReadFile(filepath.Join(s.fixtureRoot, "language", name))
	s.require(err == nil, "read golden %s: %v", name, err)
	return string(data)
}
func (s *languageSession) hover(d observation, p point, fragments ...string) {
	value := s.document("hover", d, map[string]any{"position": p}).Hover
	for _, part := range fragments {
		s.require(strings.Contains(strings.ToLower(value), strings.ToLower(part)), "hover at %+v missing %q in %q", p, part, value)
	}
}
