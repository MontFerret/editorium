package main

import (
	"slices"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestVimConformancePlan(t *testing.T) {
	root := editoriumTestRepositoryRoot(t)
	plan, err := buildConformancePlan(t.Context(), root, []string{"vim"}, conformance.Plan{Profile: conformance.Development})
	if err != nil {
		t.Fatal(err)
	}
	var selected []string
	for _, cell := range plan.Cells {
		if cell.Execute {
			selected = append(selected, cell.Case)
		}
		if cell.Exception != nil {
			t.Fatalf("Vim received a coverage exception: %+v", cell.Exception)
		}
	}
	if !slices.Equal(selected, []string{"language.file-recognition"}) {
		t.Fatalf("unexpected cases %v", selected)
	}
	worker := &plan.Workers[0]
	if worker.DaemonArtifact != "" || worker.DaemonDigest != "" || !worker.Experimental || worker.Enforced {
		t.Fatalf("unexpected Vim worker: %+v", *worker)
	}
	if err := validateConformancePlanInputs(t.Context(), root, plan); err != nil {
		t.Fatal(err)
	}
	worker.DaemonDigest = strings.Repeat("a", 64)
	if err := validateConformancePlanInputs(t.Context(), root, plan); err == nil {
		t.Fatal("daemon digest was accepted on a static worker")
	}
	for _, profile := range []conformance.Profile{conformance.Admission, conformance.Release} {
		if err := validateQualificationEditors([]string{"vim"}, profile); err == nil {
			t.Fatalf("experimental Vim was admitted to %s", profile)
		}
	}
	if err := validateQualificationEditors(extensionNames(), conformance.PullRequest); err == nil {
		t.Fatal("Vim was admitted to a production PR plan")
	}
	if plan.Contracts["vim"]["language.highlighting"] != conformance.Inapplicable || plan.Contracts["vim"]["debugger.cancel-inspection"] != conformance.Planned {
		t.Fatalf("unexpected policy: %+v", plan.Contracts["vim"])
	}
}

func TestDaemonlessWorkerRejectsDaemonScenario(t *testing.T) {
	root := editoriumTestRepositoryRoot(t)
	plan, err := buildConformancePlan(t.Context(), root, []string{"vim"}, conformance.Plan{Profile: conformance.Development})
	if err != nil {
		t.Fatal(err)
	}
	plan.Cells = nil
	policy := vimConformancePolicy()
	policy.Requirements["language.completion"] = conformance.Required
	if _, err := conformance.GeneratePlan(plan, map[string]conformance.Policy{"vim": policy}, conformance.Select("")); err == nil || !strings.Contains(err.Error(), "requires a daemon for language.completion") {
		t.Fatalf("incompatible plan returned %v", err)
	}
}
