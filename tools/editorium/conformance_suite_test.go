package main

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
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

func TestNativeAndRequiredConformanceDispatch(t *testing.T) {
	original := conformanceIntegrations
	t.Cleanup(func() { conformanceIntegrations = original })
	editor := conformanceIntegration{Name: "synthetic", Enforced: true,
		Profile: func(string) (string, string, error) { return "profile", "version", nil },
		Policy: func() conformance.Policy {
			return conformance.Policy{
				Default: conformance.Inapplicable, DefaultReason: "Synthetic adapter",
				Requirements: map[string]conformance.Requirement{"language.format": conformance.Required, "language.completion": conformance.Optional},
			}
		},
	}
	editors := []string{editor.Name}
	conformanceIntegrations = []conformanceIntegration{editor}
	t.Setenv("SUITE", "native")
	t.Setenv("CASE", "")
	if err := runExtensions(t.Context(), t.TempDir(), "test", editors); err == nil || !strings.Contains(err.Error(), "synthetic\" does not implement test") {
		t.Fatalf("missing native handler: %v", err)
	}
	if len(enforcedConformanceEditors(editors)) == 0 {
		t.Skipf("ordinary conformance is disabled on %s/%s", runtime.GOOS, runtime.GOARCH)
	}
	for _, suite := range []string{"", "conformance"} {
		t.Run("suite="+suite, func(t *testing.T) {
			t.Setenv("SUITE", suite)
			nativeCalled := false
			conformanceIntegrations[0].Native = func(_ context.Context, _, operation string) error { nativeCalled = operation == "test"; return nil }
			root := t.TempDir()
			writeTestFile(t, filepath.Join(root, "ferretd.json"), []byte(`{"ferretd":"1.0.0"}`), 0600)
			writeTestFile(t, filepath.Join(root, "shared/proto/test.proto"), nil, 0600)
			runTestCommand(t, root, "git", "init")
			runTestCommand(t, root, "git", "add", ".")
			runTestCommand(t, root, "git", "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "-m", "fixture")
			doc := filepath.Join("docs", "architecture", "conformance-testing.md")
			data, err := os.ReadFile(filepath.Join(editoriumTestRepositoryRoot(t), doc))
			if err != nil {
				t.Fatal(err)
			}
			writeTestFile(t, filepath.Join(root, doc), data, 0600)
			// A blocked daemon cache exercises the real failure and reporting path offline.
			writeTestFile(t, filepath.Join(root, ".dist", "ferretd"), nil, 0600)
			err = runExtensions(t.Context(), root, "test", editors)
			if err == nil || !strings.Contains(err.Error(), "conformance qualification is unsatisfied") || nativeCalled != (suite == "") {
				t.Fatalf("native called %t, qualification error %v", nativeCalled, err)
			}
			paths, err := filepath.Glob(filepath.Join(root, ".dist", "conformance", "*", "plan.json"))
			if err != nil || len(paths) != 1 {
				t.Fatalf("plans %v, error %v", paths, err)
			}
			plan, err := readQualificationPlan(paths[0])
			if err != nil {
				t.Fatal(err)
			}
			for _, cell := range plan.Cells {
				want := cell.Case == "language.format" || suite == "conformance" && cell.Case == "language.completion"
				if cell.Execute != want {
					t.Fatalf("wrong selection: %+v", cell)
				}
			}
		})
	}
}
