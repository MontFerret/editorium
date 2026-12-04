package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestQualificationInventoryMatchesArchitectureGuide(t *testing.T) {
	report := conformance.Report{}
	for _, behavior := range conformance.Behaviors() {
		report.Coverage = append(report.Coverage, conformance.CoverageRow{Behavior: behavior})
	}
	if err := conformance.AttachNativeEvidence(editoriumTestRepositoryRoot(t), &report); err != nil {
		t.Fatal(err)
	}
	for _, row := range report.Coverage {
		for _, editor := range productionExtensionNames() {
			if row.NativeEvidence[editor] == "" {
				t.Errorf("%s is missing its %s inventory reference", row.ID, editor)
			}
		}
	}
}

func TestQualificationPlansAllCurrentEditorTargets(t *testing.T) {
	plan := conformance.Plan{Run: "run", Revision: "revision", Protocol: "protocol", DaemonVersion: "alpha", Profile: conformance.PullRequest}
	policies := make(map[string]conformance.Policy)
	for _, integration := range conformanceIntegrations {
		if integration.Experimental {
			continue
		}
		profile, version, err := integration.Profile(editoriumTestRepositoryRoot(t))
		if err != nil {
			t.Fatal(err)
		}
		policies[integration.Name] = integration.Policy()
		for _, platform := range qualificationHosts() {
			plan.Workers = append(plan.Workers, conformance.Worker{
				ID: integration.Name + "-" + platform.FerretdTargetID, Editor: integration.Name,
				EditorProfile: profile, ExpectedVersion: version, Platform: platform.Platform + "/" + platform.Architecture,
				Runner: platform.Runner, DaemonArtifact: platform.FerretdTargetID,
			})
		}
	}
	cases := conformance.Select("")
	plan, err := conformance.GeneratePlan(plan, policies, cases)
	if err != nil {
		t.Fatal(err)
	}
	executable, exceptions := 0, 0
	for _, cell := range plan.Cells {
		if cell.Execute {
			executable++
		}
		if cell.Exception != nil {
			exceptions++
		}
	}
	const existingProductionCases = 41
	if executable != existingProductionCases*len(plan.Workers) || exceptions != 2*len(plan.Workers) {
		t.Fatalf("expected every current case and two approved gaps per worker, got %d executions and %d gaps", executable, exceptions)
	}
}

func TestReportScopeRejectsPartialCandidates(t *testing.T) {
	root := editoriumTestRepositoryRoot(t)
	for _, tc := range []struct {
		profile     conformance.Profile
		scope       string
		wantProfile string
		editors     []string
		valid       bool
	}{
		{conformance.Admission, "editorium", "admission", productionExtensionNames(), true},
		{conformance.PullRequest, "vim", "pr", []string{"vim"}, true},
		{conformance.Admission, "editorium", "admission", []string{"vscode"}, false},
		{conformance.Release, "vscode", "release", []string{"jetbrains"}, false},
		{conformance.PullRequest, "vscode", "release", []string{"vscode"}, false},
		{conformance.Release, "vscode", "release", []string{"vscode"}, true},
	} {
		plan := conformance.Plan{Profile: tc.profile, Editors: tc.editors}
		if err := validateReportScope(t.Context(), root, plan, tc.scope, tc.wantProfile, ""); (err == nil) != tc.valid {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}

func TestNativeDaemonMustMatchCandidate(t *testing.T) {
	worker := conformance.Worker{ID: "worker", DaemonArtifact: "host.zip", DaemonDigest: strings.Repeat("a", 64)}
	actual := acquiredFerretd{ArchivePath: "host.zip", Digest: worker.DaemonDigest, Version: "candidate"}
	if err := verifyNativeDaemon(worker, "candidate", actual); err != nil {
		t.Fatal(err)
	}
	for _, change := range []func(*acquiredFerretd){func(a *acquiredFerretd) { a.Digest = strings.Repeat("f", 64) }, func(a *acquiredFerretd) { a.ArchivePath = "other.zip" }, func(a *acquiredFerretd) { a.Version = "other" }} {
		changed := actual
		change(&changed)
		if err := verifyNativeDaemon(worker, "candidate", changed); err == nil {
			t.Fatal("wrong native daemon qualified")
		}
	}
}

func TestNativeGateSurvivesUnavailableQualificationPlan(t *testing.T) {
	original := conformanceIntegrations
	t.Cleanup(func() { conformanceIntegrations = original })
	for _, nativeErr := range []error{nil, errors.New("native tests failed")} {
		called := 0
		conformanceIntegrations = []conformanceIntegration{{Name: "synthetic", Native: func(context.Context, string, string) error { called++; return nativeErr }}}
		root := t.TempDir()
		err := runConformanceCommand(t.Context(), root, []string{"native", "--editor", "synthetic", "--plan", filepath.Join(root, "missing.json"), "--worker", "synthetic", "--out", root})
		if called != 1 || !errors.Is(err, nativeErr) {
			t.Fatalf("native calls %d, got %v, want %v", called, err, nativeErr)
		}
	}
}
