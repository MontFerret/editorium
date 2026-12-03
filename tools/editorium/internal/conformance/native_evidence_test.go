package conformance

import (
	"bytes"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestNativeGapQualification(t *testing.T) {
	baseline := testQualificationPlan(Release)
	baseline.Workers[0].NativeSuites = []string{"unit.json"}
	policy := Policy{Default: Optional, Requirements: map[string]Requirement{"language.format": Required, "runtime.retry": Required}, Exceptions: []Exception{{Contract: "runtime.retry", Editor: "editor", Version: "profile", Platform: "linux/amd64", Reason: "live fault unavailable", Evidence: "native regression", Reconsider: "observable shared fault", Test: NativeTest{"unit.json", "catalog", "retry"}}}}
	plan, err := GeneratePlan(baseline, map[string]Policy{"editor": policy}, Select(""))
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(fstest.MapFS, *NativeRecord)
		pass   bool
	}{
		{"complete", nil, true},
		{"missing suite", func(f fstest.MapFS, _ *NativeRecord) { delete(f, "native.json") }, false},
		{"missing report", func(f fstest.MapFS, _ *NativeRecord) { delete(f, "unit.json") }, false},
		{"tampered report", func(f fstest.MapFS, _ *NativeRecord) { f["unit.json"].Data = append(f["unit.json"].Data, ' ') }, false},
		{"stale revision", func(_ fstest.MapFS, r *NativeRecord) { r.Revision = "stale" }, false},
		{"other platform", func(_ fstest.MapFS, r *NativeRecord) { r.Worker.Platform = "windows/amd64" }, false},
		{"other daemon", func(_ fstest.MapFS, r *NativeRecord) { r.Worker.DaemonDigest = strings.Repeat("f", 64) }, false},
		{"interrupted suite", func(_ fstest.MapFS, r *NativeRecord) { r.Outcome = Failed; r.Detail = "interrupted" }, false},
		{"duplicate suite", func(f fstest.MapFS, _ *NativeRecord) { f["second/native.json"] = f["native.json"] }, false},
		{"wrong attempt", func(_ fstest.MapFS, r *NativeRecord) { r.Run = "another attempt" }, false},
		{"unsupported claim by driver", func(f fstest.MapFS, _ *NativeRecord) {
			r := testPassingResult(plan, Select("language.format")[0])
			r.Outcome = string(Unsupported)
			f["attempt/result.json"] = evidenceJSON(t, r)
		}, false},
		{"shutdown only", func(f fstest.MapFS, _ *NativeRecord) {
			f["attempt/bridge.log"].Data = []byte("> 1 shutdown\n< {\"id\":1,\"result\":{}}\n")
		}, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			files := fstest.MapFS{"attempt/result.json": evidenceJSON(t, testPassingResult(plan, Select("language.format")[0])), "attempt/bridge.log": {Data: languageFormatTrace()}, "attempt/editor.log": {}, "worker.json": evidenceJSON(t, WorkerRecord{Run: plan.Run, Worker: "worker", Status: "complete"})}
			addNativeFixture(t, plan, files)
			if test.change != nil {
				var record NativeRecord
				if err := json.Unmarshal(files["native.json"].Data, &record); err != nil {
					t.Fatal(err)
				}
				test.change(files, &record)
				if files["native.json"] != nil {
					files["native.json"] = evidenceJSON(t, record)
				}
			}
			for _, strict := range []bool{false, true} {
				report, err := Aggregate(plan, files, Select(""), strict, testHostedJob())
				if err != nil || report.Qualified != test.pass || report.GatePassed != (test.pass || !strict) {
					t.Fatalf("strict %t: qualified %t, gate %t, %v, %v", strict, report.Qualified, report.GatePassed, report.Problems, err)
				}
				for _, cell := range report.Cells {
					if cell.Exception != nil && (cell.Outcome != AcceptedGap || test.pass && cell.NativeOutcome != Passed) {
						t.Fatalf("incorrect gap disposition %+v", cell)
					}
				}
				again, err := Aggregate(plan, files, Select(""), strict, testHostedJob())
				a, _ := json.Marshal(report)
				b, _ := json.Marshal(again)
				if err != nil || !bytes.Equal(a, b) || summaryMarkdown(report) != summaryMarkdown(again) || coverageMarkdown(report) != coverageMarkdown(again) || conformanceMarkdown(report) != conformanceMarkdown(again) {
					t.Fatal("unstable reports")
				}
			}
		})
	}
}

func TestExactNativeResults(t *testing.T) {
	for _, test := range []struct {
		entry   string
		outcome Outcome
	}{
		{"", MissingEvidence}, {"<skipped/>", MissingEvidence}, {"<failure/>", Failed}, {"<error/>", Failed}, {"<flakyFailure/>", Failed}, {"<rerunError/>", Failed}, {"passed", Passed}, {"duplicate", Failed},
	} {
		t.Run("junit/"+test.entry, func(t *testing.T) {
			row := `<testcase classname="catalog" name="retry">` + test.entry + `</testcase>`
			count := 1
			switch test.entry {
			case "":
				row = `<testcase classname="catalog" name="other"/>`
			case "passed":
				row = `<testcase classname="catalog" name="retry"/>`
			case "duplicate":
				row += row
				count = 2
			}
			skipped := 0
			if test.entry == "<skipped/>" {
				skipped = 1
			}
			data := fmt.Sprintf(`<testsuite name="catalog" tests="%d" skipped="%d">%s</testsuite>`, count, skipped, row)
			if got, _ := junitOutcome([]byte(data), NativeTest{"test.xml", "catalog", "retry"}); got != test.outcome {
				t.Errorf("got %s", got)
			}
		})
	}
	for _, test := range []struct {
		group, title string
		retry        int
		outcome      Outcome
	}{
		{"passes", "catalog retry", 0, Passed}, {"passes", "catalog retry", 1, Failed}, {"passes", "different retry", 0, MissingEvidence}, {"pending", "catalog retry", 0, MissingEvidence}, {"failures", "catalog retry", 0, Failed},
	} {
		entry := fmt.Sprintf(`{"fullTitle":%q,"currentRetry":%d}`, test.title, test.retry)
		data := fmt.Sprintf(`{"stats":{"tests":1,%q:1},"tests":[%s],%q:[%s]}`, test.group, entry, test.group, entry)
		if got, _ := mochaOutcome([]byte(data), NativeTest{"unit.json", "catalog", "retry"}); got != test.outcome {
			t.Errorf("%s: got %s", data, got)
		}
	}
}

func TestUnsupportedRequiresReason(t *testing.T) {
	policy := Policy{Default: Optional, Requirements: map[string]Requirement{"execution.wire": Inapplicable, "language.format": Required}}
	if err := ValidatePolicy(Select(""), policy); err == nil {
		t.Fatal("unsupported contract accepted without rationale")
	}
	policy.Reasons = map[string]string{"execution.wire": "editor has no hosted execution"}
	plan, err := GeneratePlan(testQualificationPlan(PullRequest), map[string]Policy{"editor": policy}, Select(""))
	if err != nil {
		t.Fatal(err)
	}
	for _, cell := range plan.Cells {
		if cell.Contract == "execution.wire" && cell.Outcome == Unsupported && cell.Reason == policy.Reasons[cell.Contract] {
			return
		}
	}
	t.Fatal("explicit unsupported reason missing from plan")
}

func TestJUnitRejectsContradictoryOrTrailingEvidence(t *testing.T) {
	base := `<testsuite name="catalog" tests="1" skipped="0"><testcase classname="catalog" name="retry"/></testsuite>`
	for _, report := range []string{base + base, strings.Replace(base, `skipped="0"`, `skipped="1"`, 1)} {
		if got, _ := junitOutcome([]byte(report), NativeTest{"test.xml", "catalog", "retry"}); got != Failed {
			t.Fatal("invalid JUnit qualified")
		}
	}
}

func TestAllPendingNativeSuite(t *testing.T) {
	data := []byte(`{"stats":{"tests":1,"pending":1},"tests":[{"fullTitle":"integration run","currentRetry":0}],"pending":[{"fullTitle":"integration run","currentRetry":0}]}`)
	if got, _ := mochaOutcome(data, NativeTest{Report: "integration.json"}); got != NotExecuted {
		t.Fatal("all-pending integration suite qualified")
	}
}

func TestKnownSkipStillFailsNativeWhenSiblingReportMissing(t *testing.T) {
	plan := testQualificationPlan(Release)
	plan.Workers[0].NativeSuites = []string{"unit.json", "integration.json"}
	plan.Cells = []Cell{{Worker: "worker", Contract: "runtime.retry", Exception: &Exception{Test: NativeTest{"unit.json", "catalog", "retry"}}}}
	files := fstest.MapFS{"unit.json": {Data: []byte(`{"stats":{"tests":1,"pending":1},"tests":[{"fullTitle":"catalog retry","currentRetry":0}],"pending":[{"fullTitle":"catalog retry","currentRetry":0}]}`)}}
	hashes, err := NativeReportDigests(files, plan, "worker")
	if err == nil {
		t.Fatal("missing integration suite qualified")
	}
	if err := RequiredNativeTests(files, plan, NativeRecord{Worker: plan.Workers[0], Reports: hashes}); err == nil {
		t.Fatal("known mandatory skip was hidden by missing integration suite")
	}
}

func TestLanguageTraceRejectsUnopenedOrClosedDocument(t *testing.T) {
	open := make(map[string]observation)
	original := json.RawMessage(`{"handle":"1","uri":"file:///a","path":"/a","revision":"1","language":"Ferret"}`)
	if err := validateLanguageReply("document.open", original, open, nil); err != nil {
		t.Fatal(err)
	}
	wrong := json.RawMessage(`{"handle":"2","uri":"file:///a","path":"/a","revision":"1"}`)
	if err := validateLanguageReply("document.read", wrong, open, nil); err == nil {
		t.Fatal("unopened handle accepted")
	}
	if err := validateLanguageReply("document.close", original, open, nil); err != nil {
		t.Fatal(err)
	}
	if err := validateLanguageReply("document.read", original, open, nil); err == nil {
		t.Fatal("closed handle accepted")
	}
}
