package main

import (
	"strings"
	"testing"
)

func TestConformanceSelectorsFailBeforeStartingAnEditor(t *testing.T) {
	for _, test := range []struct{ suite, selection, reason string }{
		{"conformance", "debug", "no conformance case matches"},
		{"missing", "", "unknown test suite"},
		{"", "debugger", "CASE requires SUITE=conformance"},
	} {
		t.Run(test.suite+"/"+test.selection, func(t *testing.T) {
			t.Setenv("SUITE", test.suite)
			t.Setenv("CASE", test.selection)
			err := runExtensions(t.Context(), t.TempDir(), "test", nil)
			if err == nil || !strings.Contains(err.Error(), test.reason) {
				t.Fatalf("got %v, want %s", err, test.reason)
			}
		})
	}
}
