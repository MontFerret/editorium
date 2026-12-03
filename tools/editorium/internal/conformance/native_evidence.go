package conformance

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"reflect"
	"slices"
	"sort"
	"strings"
)

// NativeRecord binds reports written by one fresh native suite to its planned worker.
type NativeRecord struct {
	Profile                                Profile
	SchemaVersion                          int
	Run, Revision, Protocol, DaemonVersion string
	ObservedDaemonDigest                   string
	Worker                                 Worker
	Outcome                                Outcome
	Detail                                 string
	DurationMS                             int64
	Reports                                map[string]string
}

func NativeReportDigests(files fs.FS, plan Plan, worker string) (map[string]string, error) {
	digests := make(map[string]string)
	var problems error
	var names []string
	suites := make(map[string][]string)
	executed := make(map[string]bool)
	w, ok := plan.Worker(worker)
	if !ok {
		return nil, fmt.Errorf("unknown native worker %s", worker)
	}
	for _, suite := range w.NativeSuites {
		matches, err := fs.Glob(files, suite)
		if err != nil || len(matches) == 0 {
			problems = errors.Join(problems, fmt.Errorf("missing native suite %s", suite))
		}
		suites[suite] = matches
		names = append(names, matches...)
	}
	for _, cell := range plan.Cells {
		if cell.Worker == worker && cell.Exception != nil {
			names = append(names, cell.Exception.Test.Report)
		}
	}
	sort.Strings(names)
	for _, name := range slices.Compact(names) {
		data, err := nativeReportBytes(files, name)
		if err != nil {
			problems = errors.Join(problems, err)
			continue
		}
		digests[name] = fmt.Sprintf("%x", sha256.Sum256(data))
		outcome, err := parseNativeOutcome(data, NativeTest{Report: name})
		executed[name] = outcome == Passed
		if err != nil {
			problems = errors.Join(problems, fmt.Errorf("%s: %w", name, err))
		}
	}
	for _, suite := range w.NativeSuites {
		if !slices.ContainsFunc(suites[suite], func(name string) bool { return executed[name] }) {
			problems = errors.Join(problems, fmt.Errorf("no passing tests in native suite %s", suite))
		}
	}
	return digests, problems
}

func nativeReportBytes(files fs.FS, name string) ([]byte, error) {
	info, err := fs.Stat(files, name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > 16<<20 {
		return nil, fmt.Errorf("invalid native report %s", name)
	}
	return fs.ReadFile(files, name)
}

func nativeTestOutcome(files fs.FS, record NativeRecord, test NativeTest) (Outcome, string) {
	data, err := nativeReportBytes(files, test.Report)
	if err != nil {
		return MissingEvidence, err.Error()
	}
	if record.Reports[test.Report] != fmt.Sprintf("%x", sha256.Sum256(data)) {
		return Failed, "native report digest differs from the suite record"
	}
	outcome, err := parseNativeOutcome(data, test)
	if err != nil {
		return outcome, err.Error()
	}
	return outcome, ""
}

func parseNativeOutcome(data []byte, test NativeTest) (Outcome, error) {
	if strings.HasSuffix(test.Report, ".xml") {
		return junitOutcome(data, test)
	}
	return mochaOutcome(data, test)
}

func RequiredNativeTests(files fs.FS, plan Plan, record NativeRecord) error {
	var problems error
	for _, cell := range plan.Cells {
		if cell.Worker != record.Worker.ID || cell.Exception == nil {
			continue
		}
		test := cell.Exception.Test
		data, err := nativeReportBytes(files, test.Report)
		if err != nil || record.Reports[test.Report] != fmt.Sprintf("%x", sha256.Sum256(data)) {
			continue
		}
		if _, err := parseNativeOutcome(data, NativeTest{Report: test.Report}); err != nil {
			continue
		}
		if outcome, reason := nativeTestOutcome(files, record, test); outcome != Passed {
			problems = errors.Join(problems, fmt.Errorf("%s: %s (%s)", cell.Contract, reason, cell.Exception.Test.Name))
		}
	}
	return problems
}

func junitOutcome(data []byte, test NativeTest) (Outcome, error) {
	var suite struct {
		XMLName  xml.Name `xml:"testsuite"`
		Name     string   `xml:"name,attr"`
		Tests    int      `xml:"tests,attr"`
		Failures int      `xml:"failures,attr"`
		Errors   int      `xml:"errors,attr"`
		Skipped  int      `xml:"skipped,attr"`
		Cases    []struct {
			Name         string    `xml:"name,attr"`
			Class        string    `xml:"classname,attr"`
			Failure      *struct{} `xml:"failure"`
			Error        *struct{} `xml:"error"`
			Skipped      *struct{} `xml:"skipped"`
			FlakyFailure *struct{} `xml:"flakyFailure"`
			FlakyError   *struct{} `xml:"flakyError"`
			RerunFailure *struct{} `xml:"rerunFailure"`
			RerunError   *struct{} `xml:"rerunError"`
		} `xml:"testcase"`
	}
	decoder := xml.NewDecoder(bytes.NewReader(data))
	if err := decoder.Decode(&suite); err != nil {
		return Failed, err
	}
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Failed, err
		}
		if ws, ok := token.(xml.CharData); ok && len(bytes.TrimSpace(ws)) == 0 {
			continue
		}
		if _, ok := token.(xml.Comment); ok {
			continue
		}
		return Failed, fmt.Errorf("unexpected content after JUnit suite")
	}
	skipped := 0
	for _, item := range suite.Cases {
		if item.Skipped != nil {
			skipped++
		}
	}
	if skipped != suite.Skipped {
		return Failed, fmt.Errorf("inconsistent JUnit skipped count")
	}

	if suite.Name == "" || test.Suite != "" && suite.Name != test.Suite || suite.Tests != len(suite.Cases) || suite.Tests == 0 || test.Name == "" && (suite.Failures != 0 || suite.Errors != 0) {
		return Failed, fmt.Errorf("incompatible JUnit suite or case count")
	}
	matches := 0
	for _, c := range suite.Cases {
		if test.Name != "" && (c.Class != test.Suite || c.Name != test.Name) {
			continue
		}
		if c.Name == "" || c.Class == "" || c.Failure != nil || c.Error != nil || c.FlakyFailure != nil || c.FlakyError != nil || c.RerunFailure != nil || c.RerunError != nil {
			return Failed, fmt.Errorf("invalid, failed or retried JUnit test %s", c.Name)
		}
		if c.Class == test.Suite && c.Name == test.Name {
			matches++
			if c.Skipped != nil {
				return MissingEvidence, fmt.Errorf("required native test skipped")
			}
		}
	}
	if test.Name == "" {
		if suite.Tests == skipped {
			return NotExecuted, nil
		}
		return Passed, nil
	}
	return namedTestOutcome(matches)
}

func mochaOutcome(data []byte, test NativeTest) (Outcome, error) {
	type entry struct {
		FullTitle    string
		CurrentRetry *int
	}
	var report struct {
		Tests, Passes, Pending, Failures []entry
		Stats                            struct{ Tests, Passes, Pending, Failures int }
	}
	if err := json.Unmarshal(data, &report); err != nil {
		return Failed, err
	}
	if report.Stats.Tests != len(report.Tests) || report.Stats.Passes != len(report.Passes) || report.Stats.Pending != len(report.Pending) || report.Stats.Failures != len(report.Failures) {
		return Failed, fmt.Errorf("incompatible Mocha counts")
	}
	if len(report.Tests) == 0 || test.Name == "" && len(report.Failures) > 0 || len(report.Tests) != len(report.Passes)+len(report.Pending)+len(report.Failures) {
		return Failed, fmt.Errorf("empty, failed or incomplete Mocha suite")
	}
	counts := make(map[string]int)
	for _, item := range report.Tests {
		if item.FullTitle == "" || item.CurrentRetry == nil || *item.CurrentRetry != 0 {
			return Failed, fmt.Errorf("invalid or retried Mocha test %s", item.FullTitle)
		}
		counts[item.FullTitle]++
	}
	title := test.Suite + " " + test.Name
	matched := 0
	for _, group := range [][]entry{report.Passes, report.Pending, report.Failures} {
		for _, item := range group {
			if counts[item.FullTitle] != 1 || item.CurrentRetry == nil || *item.CurrentRetry != 0 {
				return Failed, fmt.Errorf("duplicate, conflicting or retried Mocha result %s", item.FullTitle)
			}
			delete(counts, item.FullTitle)
			if item.FullTitle == title {
				matched++
			}
		}
	}
	if test.Name == "" {
		if len(report.Passes) == 0 {
			return NotExecuted, nil
		}
		return Passed, nil
	}
	for _, item := range report.Failures {
		if item.FullTitle == title {
			return Failed, fmt.Errorf("required native test failed")
		}
	}
	for _, item := range report.Pending {
		if item.FullTitle == title {
			return MissingEvidence, fmt.Errorf("required native test pending")
		}
	}
	return namedTestOutcome(matched)
}

func namedTestOutcome(matches int) (Outcome, error) {
	switch matches {
	case 0:
		return MissingEvidence, fmt.Errorf("required native test did not run")
	case 1:
		return Passed, nil
	default:
		return Failed, fmt.Errorf("duplicate named native test")
	}
}

func verifyNativeReports(files fs.FS, plan Plan, record NativeRecord) error {
	digests, err := NativeReportDigests(files, plan, record.Worker.ID)
	if err != nil {
		return err
	}
	if !maps.Equal(record.Reports, digests) {
		return fmt.Errorf("native report inventory or content differs from suite record")
	}
	return nil
}

func validateNativeRecord(record NativeRecord, plan Plan, worker Worker) error {
	if record.SchemaVersion != SchemaVersion || record.Profile != plan.Profile || record.Run != plan.Run || record.Revision != plan.Revision || record.Protocol != plan.Protocol || record.DaemonVersion != plan.DaemonVersion || !reflect.DeepEqual(record.Worker, worker) {
		return fmt.Errorf("native suite metadata differs from expected worker %s", worker.ID)
	}
	if record.DurationMS < 0 || (record.Outcome != Passed && record.Outcome != Failed) || record.Outcome == Passed && record.Detail != "" {
		return fmt.Errorf("invalid native suite outcome for %s", worker.ID)
	}
	if record.Outcome == Passed && len(worker.NativeSuites) > 0 && (!validDigest(record.ObservedDaemonDigest) || worker.DaemonDigest != "" && worker.DaemonDigest != record.ObservedDaemonDigest) {
		return fmt.Errorf("native daemon digest differs from expected worker %s", worker.ID)
	}
	return nil
}
