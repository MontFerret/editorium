package conformance

import (
	"fmt"
	"strings"
)

// Document snapshots are retained across close so the reopen must show the saved
// bytes under a new handle. Fixture paths come from the worker's operating system.
type diagnosticReplay struct {
	documents    map[string]observation
	publications map[string]observation
	root         string
	next         int
}

func newDiagnosticReplay(editor string) *diagnosticReplay {
	r := &diagnosticReplay{documents: make(map[string]observation)}
	// The JetBrains editor modification stamp and its LSP document version are
	// independent. Its driver returns both for versioned diagnostics.
	if editor == "jetbrains" {
		r.publications = make(map[string]observation)
	}
	return r
}

func (r *diagnosticReplay) observe(method string, doc observation) error {
	if r.next == len(diagnosticSteps) {
		return fmt.Errorf("unexpected %s after diagnostics scenario", method)
	}
	step := diagnosticSteps[r.next]
	root, ok := strings.CutSuffix(strings.ReplaceAll(doc.Path, `\`, "/"), "/language/"+step.file)
	if method != step.method || !ok || r.next > 0 && r.root != root {
		return fmt.Errorf("expected %s on %s, received %s on %s", step.method, step.file, method, doc.Path)
	}
	r.root = root
	previous := r.documents[step.file]
	wantText, dirty := previous.Text, previous.Dirty
	switch method {
	case "document.open":
		dirty = false
		if previous.Handle == "" {
			for file, opened := range r.documents {
				if opened.URI == doc.URI {
					return fmt.Errorf("fixture %s shares URI %q with %s", step.file, doc.URI, file)
				}
			}
			wantText = doc.Text
		} else if doc.Handle == previous.Handle || doc.URI != previous.URI {
			return fmt.Errorf("reopening %s did not preserve the file under a fresh handle", doc.Path)
		}
	case "document.edit":
		wantText, dirty = step.edit, true
		if previous.Revision == doc.Revision {
			return fmt.Errorf("edit retained stale revision %s", doc.Revision)
		}
	case "document.save":
		dirty = false
	case "diagnostics":
		if r.publications != nil {
			if err := r.recordPublication(doc); err != nil {
				return err
			}
		}
		if err := checkDiagnostics(doc.Diagnostics, step.errorAt, step.obsolete); err != nil {
			return err
		}
	}
	if method != "document.open" && doc.Handle != previous.Handle {
		return fmt.Errorf("%s returned a different handle for %s", method, doc.Path)
	}
	if step.wantText != "" {
		wantText = step.wantText
	}
	if doc.Text != wantText || doc.Dirty != dirty {
		return fmt.Errorf("%s returned unexpected buffer for %s: text %q, dirty %t", method, doc.Path, doc.Text, doc.Dirty)
	}
	r.documents[step.file] = doc
	r.next++
	return nil
}

func (r *diagnosticReplay) recordPublication(doc observation) error {
	if doc.AnalysisVersion == nil || *doc.AnalysisVersion < 0 {
		return fmt.Errorf("missing or invalid diagnostic analysisVersion for %s", doc.Path)
	}
	if last, ok := r.publications[doc.Handle]; ok {
		version, previousVersion := *doc.AnalysisVersion, *last.AnalysisVersion
		if doc.Revision == last.Revision && version != previousVersion {
			return fmt.Errorf("diagnostic analysisVersion changed on unchanged document %s: %d to %d", doc.Path, previousVersion, version)
		}
		if doc.Revision != last.Revision && version <= previousVersion {
			return fmt.Errorf("stale diagnostic analysisVersion after edit on %s: %d after %d", doc.Path, version, previousVersion)
		}
	}
	r.publications[doc.Handle] = doc
	return nil
}

func (r *diagnosticReplay) complete() error {
	if r.next != len(diagnosticSteps) {
		return fmt.Errorf("diagnostics trace finished %d of %d steps", r.next, len(diagnosticSteps))
	}
	return nil
}
