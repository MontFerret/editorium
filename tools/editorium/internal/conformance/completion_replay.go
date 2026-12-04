package conformance

import "fmt"

// A completion trace edits one document before each query or acceptance.
type completionReplay struct {
	handle string
	next   int
	edited bool
}

func (r *completionReplay) observe(method string, doc observation) error {
	switch method {
	case "document.open":
		if r.handle != "" {
			return fmt.Errorf("unexpected second document in completion trace")
		}
		r.handle = doc.Handle
		return nil
	case "diagnostics":
		return checkDiagnostics(doc.Diagnostics, nil, nil)
	}
	if r.next >= len(completionSamples) || doc.Handle != r.handle {
		return fmt.Errorf("unexpected %s for completion document %q", method, doc.Handle)
	}
	sample := completionSamples[r.next]
	if !r.edited {
		if method != "document.edit" || doc.Text != sample.text {
			return fmt.Errorf("expected edit to %q before requesting %q", sample.text, sample.label)
		}
		r.edited = true
		return nil
	}
	if method != sample.method {
		return fmt.Errorf("expected %s for %q, received %s", sample.method, sample.label, method)
	}
	if err := sample.check(doc); err != nil {
		return err
	}
	r.next++
	r.edited = false
	return nil
}

func (r *completionReplay) complete() error {
	if r.next != len(completionSamples) {
		return fmt.Errorf("completion trace finished %d of %d samples", r.next, len(completionSamples))
	}
	return nil
}
