package main

import (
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
		for _, editor := range extensionNames() {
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
	if executable != len(cases)*len(plan.Workers) || exceptions != 2*len(plan.Workers) {
		t.Fatalf("expected every current case and two approved gaps per worker, got %d executions and %d gaps", executable, exceptions)
	}
}
