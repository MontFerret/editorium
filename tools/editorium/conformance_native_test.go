package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestNativeWorkerFailsWhenRequiredJUnitClassIsMissing(t *testing.T) {
	root := editoriumTestRepositoryRoot(t)
	plan, err := buildConformancePlan(t.Context(), root, []string{"jetbrains"}, conformance.Plan{Profile: conformance.Development, RequiredOnly: true})
	if err != nil {
		t.Fatal(err)
	}
	var missing, sibling conformance.NativeTest
	for _, cell := range plan.Cells {
		if cell.Exception == nil {
			continue
		}
		switch cell.Contract {
		case "runtime.retry":
			missing = cell.Exception.Test
		case "debugger.cancel-inspection":
			sibling = cell.Exception.Test
		}
	}
	if missing.Report == "" || sibling.Report == "" {
		t.Skip("current host has no approved JetBrains gap tests")
	}
	worker := plan.Workers[0]
	adapter, _ := conformanceAdapter(worker.Editor)
	var reportDir string
	adapter.Test = func(_ context.Context, _ string, env []string, verify func(acquiredFerretd) error) error {
		for _, entry := range env {
			if directory, ok := strings.CutPrefix(entry, "EDITORIUM_NATIVE_REPORTS="); ok {
				reportDir = directory
			}
		}
		if reportDir == "" {
			t.Fatal("missing native reports directory")
		}
		for _, test := range []conformance.NativeTest{{Report: "test/TEST-Other.xml", Suite: "Other", Name: "passes"}, sibling} {
			data := fmt.Sprintf(`<testsuite name="%s" tests="1"><testcase classname="%s" name="%s"/></testsuite>`, test.Suite, test.Suite, test.Name)
			writeTestFile(t, filepath.Join(reportDir, test.Report), []byte(data), 0600)
		}
		return verify(acquiredFerretd{Version: plan.DaemonVersion, ArchivePath: worker.DaemonArtifact, Digest: strings.Repeat("a", 64)})
	}
	original := conformanceIntegrations
	t.Cleanup(func() { conformanceIntegrations = original })
	conformanceIntegrations = []conformanceIntegration{adapter}
	err = runConformanceNative(t.Context(), root, plan, worker.ID, t.TempDir(), nil)
	if err == nil {
		t.Fatal("worker passed with missing required class")
	}
	data, readErr := os.ReadFile(filepath.Join(reportDir, "native.json"))
	if readErr != nil {
		t.Fatal(readErr)
	}
	var record conformance.NativeRecord
	if err := json.Unmarshal(data, &record); err != nil {
		t.Fatal(err)
	}
	if record.Outcome != conformance.Failed || record.Detail != err.Error() || record.Reports[sibling.Report] == "" {
		t.Fatalf("record differs from worker failure: %+v, %v", record, err)
	}
	for _, want := range []string{"runtime.retry", missing.Name, missing.Report} {
		if !strings.Contains(record.Detail, want) {
			t.Errorf("failure detail lacks %q: %s", want, record.Detail)
		}
	}
}
