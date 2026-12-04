package conformance

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestQualificationPolicyAndExpectedCells(t *testing.T) {
	registry := Select("")
	standard := Policy{Default: Required, Requirements: map[string]Requirement{
		"language.signature": Optional, "language.document-symbols": Optional,
	}}
	synthetic := Policy{Default: Inapplicable, DefaultReason: "Language-only test adapter", Requirements: map[string]Requirement{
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
		{"missing", func(_ *result, fs fstest.MapFS) { delete(fs, "attempt/result.json") }, false, MissingEvidence},
		{"duplicate", func(r *result, fs fstest.MapFS) { fs["other/result.json"] = evidenceJSON(t, *r) }, false, Passed},
		{"unexpected", func(r *result, _ fstest.MapFS) { r.Case = "language.hover" }, false, MissingEvidence},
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
		{"empty bridge", func(_ *result, fs fstest.MapFS) { fs["attempt/bridge.log"].Data = nil }, false, Failed},
		{"missing evidence", func(_ *result, fs fstest.MapFS) { delete(fs, "attempt/bridge.log") }, false, Failed},
		{"cleanup failed", func(r *result, _ fstest.MapFS) { r.Cleanup["editor harness 7"] = "still running" }, false, Failed},
	} {
		t.Run(test.name, func(t *testing.T) {
			record := testPassingResult(plan, scenario)
			files := fstest.MapFS{
				"attempt/result.json": {}, "attempt/editor.log": {}, "attempt/bridge.log": {Data: languageFormatTrace()},
				"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
			}
			addNativeFixture(t, plan, files)
			if test.change != nil {
				test.change(&record, files)
			}
			if _, present := files["attempt/result.json"]; present {
				files["attempt/result.json"] = evidenceJSON(t, record)
			}
			report, err := Aggregate(plan, files, Select(""), true, testHostedJob())
			if err != nil {
				t.Fatal(err)
			}
			if report.GatePassed != test.gate || report.Cells[0].Outcome != test.outcome {
				t.Fatalf("gate %t, outcome %s, problems %v", report.GatePassed, report.Cells[0].Outcome, report.Problems)
			}
			summary := summaryMarkdown(report)
			if !strings.Contains(summary, fmt.Sprintf("Gate passed: **%t**", test.gate)) {
				t.Fatalf("summary has wrong verdict:\n%s", summary)
			}
			var annotations strings.Builder
			WriteGitHubAnnotations(&annotations, report)
			if test.gate && annotations.Len() != 0 || !test.gate && !strings.Contains(annotations.String(), "::error title=Conformance qualification::") {
				t.Fatalf("unexpected annotations: %q", annotations.String())
			}
			if test.outcome != Passed && !strings.Contains(summary, fmt.Sprintf("`%s`: %s.", caseID, test.outcome)) {
				t.Fatalf("missing scenario diagnostics:\n%s", summary)
			}
			if len(report.Problems) != 0 && !strings.Contains(summary, "Evidence integrity:") {
				t.Fatalf("missing integrity diagnostics:\n%s", summary)
			}
		})
	}
}

func TestQualificationGapsAndObservation(t *testing.T) {
	plan := testQualificationPlan(Release)
	contract := "runtime.retry"
	policy := Policy{Default: Optional, Requirements: map[string]Requirement{"language.format": Required, contract: Required},
		Exceptions: []Exception{{Contract: contract, Editor: "editor", Version: "profile", Platform: "linux/amd64", Test: NativeTest{"unit.json", "catalog", "retry"}, Reason: "documented limitation", Evidence: "native coverage", Reconsider: "shared observation"}},
	}
	plan, err := GeneratePlan(plan, map[string]Policy{"editor": policy}, Select(""))
	if err != nil {
		t.Fatal(err)
	}
	result := testPassingResult(plan, Select("language.format")[0])
	files := fstest.MapFS{
		"attempt/result.json": evidenceJSON(t, result), "attempt/editor.log": {}, "attempt/bridge.log": {Data: languageFormatTrace()},
		"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
	}
	report, err := Aggregate(plan, files, Select(""), true, testHostedJob())
	if err != nil || report.Qualified || report.GatePassed {
		t.Fatalf("gap qualified without native evidence: %+v %v", report, err)
	}
	addNativeFixture(t, plan, files)
	report, err = Aggregate(plan, files, Select(""), true, testHostedJob())
	if err != nil || !report.GatePassed || !report.Qualified {
		t.Fatalf("approved gap did not qualify: %+v, %v", report.Problems, err)
	}
	delete(files, "attempt/result.json")
	report, err = Aggregate(plan, files, Select(""), false, testHostedJob())
	if err != nil || !report.GatePassed || report.Qualified {
		t.Fatalf("observation incorrectly gated or qualified missing case: %+v, %v", report.Problems, err)
	}
}

func testQualificationPlan(profile Profile) Plan {
	return Plan{Run: "101-1", Revision: "revision", Protocol: "protocol", DaemonVersion: "1.0.0", Profile: profile,
		Workers: []Worker{{ID: "worker", JobName: "Test (ubuntu-24.04)", Editor: "editor", EditorProfile: "profile", ExpectedVersion: "version", Platform: "linux/amd64", DaemonArtifact: "archive", DaemonDigest: strings.Repeat("a", 64)}},
	}
}

func testHostedJob() HostedJob {
	return HostedJob{RunID: 101, RunAttempt: 1, Name: "editor / Test (ubuntu-24.04)", Status: "completed", Conclusion: "success"}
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
	plan.Cells = []Cell{{Worker: "worker", Case: "language.format", Requirement: Optional, Execute: true}}
	record := testPassingResult(plan, Select("language.format")[0])
	record.Outcome, record.Error, record.FailurePhase = "failed", "optional behavior failed", "scenario"
	files := fstest.MapFS{
		"attempt/result.json": evidenceJSON(t, record),
		"worker.json":         evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
	}
	addNativeFixture(t, plan, files)
	report, err := Aggregate(plan, files, Select(""), true, testHostedJob())
	if err != nil || !report.GatePassed || report.Cells[0].Outcome != Failed {
		t.Fatalf("optional behavior incorrectly gated: %v, %v", report.Problems, err)
	}
	plan.Cells[0].Requirement = Required
	job := testHostedJob()
	job.Conclusion = "cancelled"
	report, err = Aggregate(plan, fstest.MapFS{}, Select(""), true, job)
	if err != nil || report.GatePassed || report.Workers[0].Status != "cancelled" || report.Cells[0].Outcome != MissingEvidence {
		t.Fatalf("cancelled worker misclassified: %v, %v", report.Workers, err)
	}
}

func TestLimitedDiscoveryProfile(t *testing.T) {
	policy := Policy{Default: Inapplicable, DefaultReason: "Language-only test adapter", Requirements: map[string]Requirement{"runtime.discover": Required, "debugger.breakpoint": Planned}}
	registry := Select("")
	plan, err := GeneratePlan(testQualificationPlan(PullRequest), map[string]Policy{"editor": policy}, registry)
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range plan.Cells {
		if cell.Execute != (cell.Case == "runtime.discover") || cell.Case == CaseID && cell.Outcome != NotImplemented {
			t.Fatalf("incorrect discovery profile disposition: %+v", cell)
		}
	}
	var mixedOnly []Case
	for _, scenario := range registry {
		if scenario.ID != "runtime.discover" {
			mixedOnly = append(mixedOnly, scenario)
		}
	}
	if err := ValidatePolicy(mixedOnly, policy); err == nil || !strings.Contains(err.Error(), "runtime.discover lacks shared coverage") {
		t.Fatalf("expected missing standalone discovery coverage, got %v", err)
	}
}

func TestWireApplicationEvidence(t *testing.T) {
	for _, test := range []struct {
		name   string
		damage func(*runtimeEvidence, map[string]string, fstest.MapFS)
		want   string
	}{
		{"intact", nil, ""},
		{"trace", func(_ *runtimeEvidence, _ map[string]string, f fstest.MapFS) { delete(f, "wire-B.log") }, "wire-B.log"},
		{"empty trace", func(_ *runtimeEvidence, _ map[string]string, f fstest.MapFS) { f["wire-B.log"].Data = nil }, "wire-B.log"},
		{"cleanup", func(_ *runtimeEvidence, c map[string]string, _ fstest.MapFS) { delete(c, "Wire application B (2)") }, "cleanup for Wire application B (2)"},
		{"swapped traces", func(_ *runtimeEvidence, _ map[string]string, f fstest.MapFS) { f["wire-B.log"] = f["wire-A.log"] }, "wire-B.log lacks Wire readiness"},
		{"wrong PID", func(r *runtimeEvidence, _ map[string]string, _ fstest.MapFS) { r.Applications[1].PID = 3 }, "cleanup for Wire application B (3)"},
		{"record", func(r *runtimeEvidence, _ map[string]string, _ fstest.MapFS) { r.Applications = r.Applications[:1] }, "required Wire application B"},
		{"all B evidence", func(r *runtimeEvidence, c map[string]string, f fstest.MapFS) {
			r.Applications = r.Applications[:1]
			delete(c, "Wire application B (2)")
			delete(f, "wire-B.log")
		}, "required Wire application B"},
		{"orphaned replacement", func(_ *runtimeEvidence, _ map[string]string, f fstest.MapFS) {
			f["wire-replacement.log"] = f["wire-B.log"]
		}, "application record for wire-replacement.log"},
	} {
		t.Run(test.name, func(t *testing.T) {
			scenario := Select("runtime.discover")[0]
			r := testPassingResult(testQualificationPlan(Development), scenario)
			r.Runtime = &runtimeEvidence{Catalogs: []runtimeCatalog{{Default: "App"}}}
			files := fstest.MapFS{"editor.log": {}, "bridge.log": {Data: languageFormatTrace()}}
			for i, name := range []string{"A", "B"} {
				app := &runtimeApplicationEvidence{Name: name, Endpoint: "loopback-" + name, PID: i + 1, Events: []wireEvent{{Event: "ready"}}}
				r.Runtime.Applications = append(r.Runtime.Applications, app)
				r.Cleanup[fmt.Sprintf("Wire application %s (%d)", name, app.PID)] = "closed"
				files["wire-"+name+".log"] = &fstest.MapFile{Data: []byte(fmt.Sprintf(`{"event":"ready","endpoint":%q}`, app.Endpoint))}
			}
			if test.damage != nil {
				test.damage(r.Runtime, r.Cleanup, files)
			}
			err := validatePassingEvidence(files, scenario, r)
			if test.want == "" && err != nil || test.want != "" && (err == nil || !strings.Contains(err.Error(), test.want)) {
				t.Fatalf("got %v, want %q", err, test.want)
			}
		})
	}
}

func TestRequiredLocalGaps(t *testing.T) {
	for _, accepted := range []bool{false, true} {
		plan := testQualificationPlan(Development)
		plan.RequiredOnly = true
		policy := Policy{Default: Inapplicable, DefaultReason: "Language-only test adapter", Requirements: map[string]Requirement{"language.format": Required, "runtime.retry": Required}}
		if accepted {
			policy.Exceptions = []Exception{{Contract: "runtime.retry", Editor: "editor", Version: "profile", Platform: "linux/amd64", Test: NativeTest{"unit.json", "catalog", "retry"}, Reason: "documented gap", Evidence: "native test", Reconsider: "shared retry"}}
		}
		plan, err := GeneratePlan(plan, map[string]Policy{"editor": policy}, Select(""))
		if err != nil {
			t.Fatal(err)
		}
		files := fstest.MapFS{
			"attempt/result.json": evidenceJSON(t, testPassingResult(plan, Select("language.format")[0])),
			"attempt/editor.log":  {}, "attempt/bridge.log": {Data: languageFormatTrace()},
			"worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"}),
		}
		addNativeFixture(t, plan, files)
		report, err := Aggregate(plan, files, Select(""), true)
		if err != nil || report.GatePassed != accepted {
			t.Fatalf("exception %t: gate %t, error %v", accepted, report.GatePassed, err)
		}
	}
}

func TestRuntimeDebuggerLaunchEvidence(t *testing.T) {
	trace := `> 1 launch
< {"id":1,"result":{"outcome":"rejected"}}
> 2 launch
< {"event":"stopped","session":"session"}
< {"id":2,"result":{"session":"session","pid":37}}
> 3 shutdown
< {"id":3,"result":{}}
`
	files := fstest.MapFS{"bridge.log": {Data: []byte(trace)}}
	scenario := Case{runtime: runtimeUnavailable}
	r := result{Runtime: &runtimeEvidence{Debug: []runtimeDebugEvidence{{Launch: launch{Session: "session", PID: 37}, Exited: 37}}}}
	if err := validateLaunchEvidence(files, scenario, r); err != nil {
		t.Fatal(err)
	}
	r.Runtime.Debug[0].Exited = 19
	if err := validateLaunchEvidence(files, scenario, r); err == nil {
		t.Fatal("accepted another adapter's exit")
	}
	r.Runtime.Debug = nil
	if err := validateLaunchEvidence(files, scenario, r); err == nil {
		t.Fatal("accepted missing successful Debug launch")
	}
}

func TestHostLossRequiresDistinctReplacement(t *testing.T) {
	scenario := Select("debugger.suspended-host-loss")[0]
	files := fstest.MapFS{}
	var apps []*runtimeApplicationEvidence
	cleanup := map[string]string{}
	for i, name := range []string{"A", "B", "replacement"} {
		endpoint := "reused"
		if name == "replacement" {
			endpoint = "fresh"
		}
		app := &runtimeApplicationEvidence{Name: name, PID: i + 1, Endpoint: endpoint, Events: []wireEvent{{Event: "ready", Endpoint: endpoint}}}
		apps = append(apps, app)
		files["wire-"+name+".log"] = &fstest.MapFile{Data: []byte(fmt.Sprintf(`{"event":"ready","endpoint":%q}`, endpoint))}
		cleanup[fmt.Sprintf("Wire application %s (%d)", name, app.PID)] = "closed"
	}
	if err := validateApplicationEvidence(files, scenario, apps, cleanup); err != nil {
		t.Fatal(err)
	}
	delete(files, "wire-replacement.log")
	delete(cleanup, "Wire application replacement (3)")
	if err := validateApplicationEvidence(files, scenario, apps[:2], cleanup); err == nil || !strings.Contains(err.Error(), "required Wire application replacement") {
		t.Fatalf("accepted missing recovery fixture: %v", err)
	}
}

func languageFormatTrace() []byte {
	var trace strings.Builder
	for i, op := range []string{"document.open", "document.edit", "document.read", "document.save", "format", "diagnostics", "shutdown"} {
		result := `{"handle":"1","uri":"file:///file","path":"/file","revision":"1","language":"Ferret","diagnostics":[]}`
		if op == "shutdown" {
			result = "{}"
		}
		fmt.Fprintf(&trace, "> %d %s\n< {\"id\":%d,\"result\":%s}\n", i+1, op, i+1, result)
	}
	return []byte(trace.String())
}

func addNativeFixture(t *testing.T, plan Plan, files fstest.MapFS) {
	t.Helper()
	data := []byte(`{"stats":{"tests":1,"passes":1},"tests":[{"fullTitle":"catalog retry","currentRetry":0}],"passes":[{"fullTitle":"catalog retry","currentRetry":0}]}`)
	files["unit.json"] = &fstest.MapFile{Data: data}
	digests, err := NativeReportDigests(files, plan, plan.Workers[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	files["native.json"] = evidenceJSON(t, NativeRecord{Profile: plan.Profile, SchemaVersion: SchemaVersion, Run: plan.Run, Revision: plan.Revision, Protocol: plan.Protocol, DaemonVersion: plan.DaemonVersion, Worker: plan.Workers[0], Outcome: Passed, ObservedDaemonDigest: plan.Workers[0].DaemonDigest, Reports: digests})
}
