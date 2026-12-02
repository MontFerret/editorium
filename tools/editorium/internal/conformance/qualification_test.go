package conformance

import (
	"encoding/json"
	"strings"
	"testing"
	"testing/fstest"
)

func TestQualificationPolicyAndExpectedCells(t *testing.T) {
	registry := Select("")
	standard := Policy{Default: Required, Requirements: map[string]Requirement{
		"language.signature": Optional, "language.document-symbols": Optional,
	}}
	synthetic := Policy{Default: Inapplicable, Requirements: map[string]Requirement{
		"language.file-recognition": Required, "language.completion": Required,
		"language.diagnostics": Required, "language.document-sync": Required, "language.format": Required,
		"debugger.cancel-inspection": Planned,
	}}
	cases := append(registry, Case{ID: "language.extra-format", contracts: []string{"language.format"}})
	plan := testQualificationPlan(Development)
	plan.Selection = "language.format"
	plan, err := GeneratePlan(plan, map[string]Policy{"editor": standard}, cases)
	if err != nil {
		t.Fatal(err)
	}
	selection := 0
	for _, cell := range plan.Cells {
		if cell.Execute {
			selection++
			if cell.Case != "language.format" {
				t.Fatalf("unexpected exact selection %s", cell.Case)
			}
		}
	}
	if selection != 1 {
		t.Fatalf("got %d selected cases", selection)
	}
	plan = testQualificationPlan(PullRequest)
	plan, err = GeneratePlan(plan, map[string]Policy{"editor": synthetic}, cases)
	if err != nil {
		t.Fatal(err)
	}
	number := 0
	for _, cell := range plan.Cells {
		if cell.Execute {
			number++
			if !strings.HasPrefix(cell.Case, "language.") {
				t.Fatalf("unexpected native execution for %s", cell.Case)
			}
		}
	}
	if number != 5 {
		t.Fatalf("got %d language cases including the new required case", number)
	}
	for _, test := range []struct {
		name  string
		cases []Case
	}{
		{"duplicate", append(registry, registry[0])},
		{"unknown", append(registry, Case{ID: "new", contracts: []string{"unknown"}})},
		{"missing aspect", Select("language")},
	} {
		t.Run(test.name, func(t *testing.T) {
			if err := ValidatePolicy(test.cases, standard); err == nil {
				t.Fatal("invalid coverage accepted")
			}
		})
	}
}

func TestQualificationEvidenceOutcomes(t *testing.T) {
	plan := testQualificationPlan(PullRequest)
	plan.SchemaVersion = SchemaVersion
	caseID := "language.format"
	plan.Cells = []Cell{{Worker: "worker", Case: caseID, Requirement: Required, Execute: true}}
	scenario := Select(caseID)[0]
	for _, test := range []struct {
		name    string
		change  func(*result, fstest.MapFS)
		gate    bool
		outcome Outcome
	}{
		{"complete", nil, true, Passed},
		{"missing", func(_ *result, fs fstest.MapFS) { delete(fs, "attempt/result.json") }, false, NotExecuted},
		{"duplicate", func(r *result, fs fstest.MapFS) { fs["other/result.json"] = evidenceJSON(t, *r) }, false, Passed},
		{"unexpected", func(r *result, _ fstest.MapFS) { r.Case = "language.hover" }, false, NotExecuted},
		{"wrong revision", func(r *result, _ fstest.MapFS) { r.Revision = "other" }, false, Failed},
		{"wrong daemon", func(r *result, _ fstest.MapFS) { r.DaemonVersion = "other" }, false, Failed},
		{"wrong digest", func(r *result, _ fstest.MapFS) { r.DaemonDigest = strings.Repeat("b", 64) }, false, Failed},
		{"wrong build", func(r *result, _ fstest.MapFS) { r.EditorVersion = "other" }, false, Failed},
		{"wrong run", func(r *result, _ fstest.MapFS) { r.RunID = "other" }, false, Failed},
		{"failed", func(r *result, _ fstest.MapFS) {
			r.Outcome, r.FailurePhase, r.Error = "failed", "scenario", "assertion"
		}, false, Failed},
		{"blocked", func(r *result, _ fstest.MapFS) {
			r.Outcome, r.FailurePhase, r.Error = "blocked", "prepare", "fixture unavailable"
		}, false, Blocked},
		{"missing operation", func(r *result, _ fstest.MapFS) {
			r.Outcome, r.FailurePhase, r.Error = "not implemented", "driver", "required operation absent"
		}, false, NotImplemented},
		{"missing evidence", func(_ *result, fs fstest.MapFS) { delete(fs, "attempt/bridge.log") }, false, Failed},
		{"cleanup failed", func(r *result, _ fstest.MapFS) { r.Cleanup["editor harness 7"] = "still running" }, false, Failed},
	} {
		t.Run(test.name, func(t *testing.T) {
			record := testPassingResult(plan, scenario)
			files := fstest.MapFS{
				"attempt/result.json": {}, "attempt/editor.log": {}, "attempt/bridge.log": {},
				"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
			}
			if test.change != nil {
				test.change(&record, files)
			}
			if _, present := files["attempt/result.json"]; present {
				files["attempt/result.json"] = evidenceJSON(t, record)
			}
			report, err := Aggregate(plan, files, Select(""), true)
			if err != nil {
				t.Fatal(err)
			}
			if report.GatePassed != test.gate || report.Cells[0].Outcome != test.outcome {
				t.Fatalf("gate %t, outcome %s, problems %v", report.GatePassed, report.Cells[0].Outcome, report.Problems)
			}
		})
	}
}

func TestQualificationGapsAndObservation(t *testing.T) {
	plan := testQualificationPlan(Release)
	contract := "runtime.retry"
	policy := Policy{Default: Optional, Requirements: map[string]Requirement{"language.format": Required, contract: Required},
		Exceptions: []Exception{{Contract: contract, Editor: "editor", Version: "profile", Platform: "linux/amd64", Reason: "documented limitation", Evidence: "native coverage", Reconsider: "shared observation"}},
	}
	plan, err := GeneratePlan(plan, map[string]Policy{"editor": policy}, Select(""))
	if err != nil {
		t.Fatal(err)
	}
	result := testPassingResult(plan, Select("language.format")[0])
	files := fstest.MapFS{
		"attempt/result.json": evidenceJSON(t, result), "attempt/editor.log": {}, "attempt/bridge.log": {},
		"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
	}
	report, err := Aggregate(plan, files, Select(""), true)
	if err != nil || !report.GatePassed || !report.Qualified {
		t.Fatalf("approved gap did not qualify: %+v, %v", report.Problems, err)
	}
	delete(files, "attempt/result.json")
	report, err = Aggregate(plan, files, Select(""), false)
	if err != nil || !report.GatePassed || report.Qualified {
		t.Fatalf("observation incorrectly gated or qualified missing case: %+v, %v", report.Problems, err)
	}
}

func testQualificationPlan(profile Profile) Plan {
	return Plan{Run: "run", Revision: "revision", Protocol: "protocol", DaemonVersion: "1.0.0", Profile: profile,
		Workers: []Worker{{ID: "worker", Editor: "editor", EditorProfile: "profile", ExpectedVersion: "version", Platform: "linux/amd64", DaemonArtifact: "archive", DaemonDigest: strings.Repeat("a", 64)}},
	}
}

func testPassingResult(plan Plan, scenario Case) result {
	worker := plan.Workers[0]
	return result{
		SchemaVersion: SchemaVersion, RunID: plan.Run, WorkerID: worker.ID, Profile: plan.Profile, Revision: plan.Revision, Protocol: plan.Protocol,
		DaemonVersion: plan.DaemonVersion, DaemonArtifact: worker.DaemonArtifact, DaemonDigest: worker.DaemonDigest,
		AttemptID: "attempt", Evidence: "attempt", EditorProfile: worker.EditorProfile, Editor: worker.Editor,
		EditorVersion: worker.ExpectedVersion, Platform: worker.Platform, Case: scenario.ID, Contracts: scenario.contracts,
		Outcome: "passed", Cleanup: map[string]string{"editor harness 7": "closed", "temporary environment": "closed", "bridge": "closed"},
		EvidenceFiles: []string{"editor.log", "bridge.log"},
	}
}

func evidenceJSON(t *testing.T, value any) *fstest.MapFile {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	return &fstest.MapFile{Data: data}
}

func TestQualificationOptionalFailureAndCancelledWorker(t *testing.T) {
	plan := testQualificationPlan(PullRequest)
	plan.SchemaVersion = SchemaVersion
	plan.Workers[0].JobName = "Test (ubuntu-24.04)"
	plan.Cells = []Cell{{Worker: "worker", Case: "language.format", Requirement: Optional, Execute: true}}
	record := testPassingResult(plan, Select("language.format")[0])
	record.Outcome, record.Error, record.FailurePhase = "failed", "optional behavior failed", "scenario"
	files := fstest.MapFS{
		"attempt/result.json": evidenceJSON(t, record),
		"worker.json":         evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
	}
	report, err := Aggregate(plan, files, Select(""), true)
	if err != nil || !report.GatePassed || report.Cells[0].Outcome != Failed {
		t.Fatalf("optional behavior incorrectly gated: %v, %v", report.Problems, err)
	}
	plan.Cells[0].Requirement = Required
	report, err = Aggregate(plan, fstest.MapFS{}, Select(""), true, HostedJob{Name: "vscode / Test (ubuntu-24.04)", Status: "completed", Conclusion: "cancelled"})
	if err != nil || report.GatePassed || report.Workers[0].Status != "cancelled" || report.Cells[0].Outcome != NotExecuted {
		t.Fatalf("cancelled worker misclassified: %v, %v", report.Workers, err)
	}
}
