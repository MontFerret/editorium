package conformance

import (
	"strings"
	"testing"
	"testing/fstest"
)

func TestHostedConclusionsRequiredForQualification(t *testing.T) {
	plan := testQualificationPlan(PullRequest)
	plan.SchemaVersion = SchemaVersion
	scenario := Select("language.format")[0]
	plan.Cells = []Cell{{Worker: "worker", Case: scenario.ID, Requirement: Required, Execute: true}}
	files := fstest.MapFS{
		"attempt/result.json": evidenceJSON(t, testPassingResult(plan, scenario)),
		"attempt/editor.log":  {}, "attempt/bridge.log": {Data: languageFormatTrace()},
		"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
	}
	addNativeFixture(t, plan, files)
	success := testHostedJob()
	other, cancelled, running, staleRun, staleAttempt := success, success, success, success, success
	other.Name = "unrelated"
	cancelled.Conclusion = "cancelled"
	running.Status = "in_progress"
	staleRun.RunID++
	staleAttempt.RunAttempt++
	for _, tc := range []struct {
		name               string
		jobs               []HostedJob
		wantStatus, detail string
	}{
		{"complete", []HostedJob{success, other}, "complete", ""},
		{"empty", nil, "blocked", "found 0"},
		{"missing worker", []HostedJob{other}, "blocked", "found 0"},
		{"duplicate", []HostedJob{success, success}, "blocked", "found 2"},
		{"cancelled after upload", []HostedJob{cancelled}, "cancelled", "cancelled"},
		{"running", []HostedJob{running}, "blocked", "in_progress"},
		{"another run", []HostedJob{staleRun}, "blocked", "belongs to"},
		{"another attempt", []HostedJob{staleAttempt}, "blocked", "belongs to"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			for _, strict := range []bool{false, true} {
				report, err := Aggregate(plan, files, []Case{scenario}, strict, tc.jobs...)
				if err != nil {
					t.Fatal(err)
				}
				worker := report.Workers[0]
				pass := tc.wantStatus == "complete"
				if worker.Status != tc.wantStatus || !strings.Contains(worker.Detail, tc.detail) ||
					report.Qualified != pass || report.GatePassed != (pass || !strict) || report.Cells[0].Outcome != Passed {
					t.Fatalf("strict=%t worker=%+v qualified=%t gate=%t", strict, worker, report.Qualified, report.GatePassed)
				}
			}
		})
	}
}
