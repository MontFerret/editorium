package conformance

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

type WorkerRecord struct {
	Run, Worker, Status, Detail                   string
	SetupMS, DaemonMS, EditorBuildMS, WireBuildMS int64
	Native                                        *NativeRecord       `json:",omitempty"`
	CacheHits                                     map[string]bool     `json:",omitempty"`
	GradleDependencies                            *GradleDependencies `json:",omitempty"`
}

type GradleDependencies struct {
	Modules, SDK, Wrapper string
	PreparationMS         int64
	Online                bool
}

type CellReport struct {
	Cell
	Outcome       Outcome
	Reason        string
	Attempt       *result `json:",omitempty"`
	ResultPath    string  `json:",omitempty"`
	NativeOutcome Outcome `json:",omitempty"`
}

type CoverageRow struct {
	Behavior
	Scenarios map[string][]string
	Status    string
}

type Report struct {
	Plan                  Plan
	Cells                 []CellReport
	Coverage              []CoverageRow
	Workers               []WorkerRecord
	Problems              []string
	Qualified, GatePassed bool
}

func Aggregate(plan Plan, evidence fs.FS, cases []Case, strict bool, jobs ...HostedJob) (Report, error) {
	report := Report{Plan: plan}
	if err := plan.Validate(); err != nil {
		return report, err
	}
	report.Coverage = coverageRows(cases)
	known := make(map[string]Case)
	for _, scenario := range cases {
		known[scenario.ID] = scenario
	}
	type key struct{ Worker, Case string }
	expected := make(map[key]bool)
	for _, cell := range plan.Cells {
		if cell.Execute {
			if known[cell.Case].ID == "" {
				return report, fmt.Errorf("expected case %q is absent from the local registry", cell.Case)
			}
			expected[key{cell.Worker, cell.Case}] = true
		}
	}
	attempts := make(map[key]CellReport)
	seenAttempts := make(map[string]bool)
	workers := make(map[string]WorkerRecord)
	native := make(map[string]NativeRecord)
	nativePaths := make(map[string]string)
	problem := func(path string, err error) {
		report.Problems = append(report.Problems, fmt.Sprintf("%s: %v", path, err))
	}
	err := fs.WalkDir(evidence, ".", func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		switch entry.Name() {
		case "native.json":
			var record NativeRecord
			if err := readEvidenceJSON(evidence, path, &record); err != nil {
				problem(path, err)
				return nil
			}
			w, ok := plan.Worker(record.Worker.ID)
			if !plan.NeedsNative() || !ok || nativePaths[w.ID] != "" {
				problem(path, fmt.Errorf("unexpected or duplicate native suite %q", record.Worker.ID))
				return nil
			}
			if err := validateNativeRecord(record, plan, w); err != nil {
				problem(path, err)
				return nil
			}
			directory, err := fs.Sub(evidence, filepath.ToSlash(filepath.Dir(path)))
			if err != nil {
				return err
			}
			if err := verifyNativeReports(directory, plan, record); err != nil {
				if record.Outcome == Passed {
					record.Outcome = MissingEvidence
				}
				record.Detail = strings.TrimSpace(record.Detail + " " + err.Error())
			}
			native[w.ID], nativePaths[w.ID] = record, path
		case "worker.json":
			var worker WorkerRecord
			if err := readEvidenceJSON(evidence, path, &worker); err != nil {
				problem(path, err)
				return nil
			}
			if _, ok := plan.Worker(worker.Worker); !ok || worker.Run != plan.Run || workers[worker.Worker].Worker != "" || !slices.Contains([]string{"complete", "blocked", "cancelled"}, worker.Status) {
				problem(path, fmt.Errorf("unexpected, incompatible or duplicate worker record %q", worker.Worker))
				return nil
			}
			workers[worker.Worker] = worker
		case "result.json":
			var observed result
			if err := readEvidenceJSON(evidence, path, &observed); err != nil {
				problem(path, err)
				return nil
			}
			id := key{observed.WorkerID, observed.Case}
			if !expected[id] {
				problem(path, fmt.Errorf("unexpected result for %s/%s", id.Worker, id.Case))
				return nil
			}
			attemptKey := observed.WorkerID + "/" + observed.AttemptID
			if attempts[id].Attempt != nil || seenAttempts[attemptKey] {
				problem(path, fmt.Errorf("duplicate or conflicting result for %s/%s", id.Worker, id.Case))
				return nil
			}
			seenAttempts[attemptKey] = true
			worker, _ := plan.Worker(observed.WorkerID)
			outcome := Outcome(observed.Outcome)
			reason := observed.Error
			if err := validateAttempt(observed, path, plan, worker, known[observed.Case], evidence); err != nil {
				problem(path, err)
				outcome, reason = Failed, err.Error()
			}
			attempts[id] = CellReport{Outcome: outcome, Reason: reason, Attempt: &observed, ResultPath: path}
		}
		return nil
	})
	if err != nil {
		return report, err
	}
	for _, worker := range plan.Workers {
		record, ok := workers[worker.ID]
		if !ok {
			record = WorkerRecord{Run: plan.Run, Worker: worker.ID, Status: "missing", Detail: "Worker completion record did not arrive"}
		}
		record.Native = nil
		if suite, exists := native[worker.ID]; exists {
			record.Native = &suite
		}
		if plan.Profile != Development && !plan.Preflight {
			if status, detail := hostedWorkerStatus(plan.Run, worker.JobName, jobs); status != "complete" {
				record.Status = status
				record.Detail = strings.TrimSpace(record.Detail + " " + detail)
			}
		}
		workers[worker.ID] = record
		report.Workers = append(report.Workers, record)
	}
	report.Qualified = len(report.Problems) == 0 && !plan.NoChanges && plan.Profile != Development && !plan.Preflight
	enforcing := strict || plan.Profile == Development || slices.ContainsFunc(plan.Workers, func(w Worker) bool { return w.Enforced })
	report.GatePassed = !enforcing || len(report.Problems) == 0
	if strict && plan.NoChanges {
		report.GatePassed = false
	}
	for _, worker := range report.Workers {
		planned, _ := plan.Worker(worker.Worker)
		if worker.Status != "complete" || plan.NeedsNative() && (worker.Native == nil || worker.Native.Outcome != Passed) {
			report.Qualified = false
			if strict || planned.Enforced || plan.Profile == Development {
				report.GatePassed = false
			}
		}
	}
	for _, cell := range plan.Cells {
		worker, _ := plan.Worker(cell.Worker)
		row := attempts[key{cell.Worker, cell.Case}]
		row.Cell = cell
		if row.Attempt == nil {
			row.Outcome, row.Reason = cell.Outcome, cell.Reason
			if cell.Execute {
				row.Outcome, row.Reason = MissingEvidence, "expected result did not arrive"
				switch record := workers[cell.Worker]; record.Status {
				case "blocked":
					row.Outcome, row.Reason = Blocked, record.Detail
				case "cancelled":
					row.Reason = "worker cancelled: " + record.Detail
				}
			}
		}
		if gap := cell.Exception; gap != nil && plan.NeedsNative() {
			row.NativeOutcome, row.Reason = MissingEvidence, "native suite record did not arrive"
			if file := nativePaths[worker.ID]; file != "" {
				directory := path.Dir(file)
				files, err := fs.Sub(evidence, directory)
				if err != nil {
					return report, err
				}
				row.NativeOutcome, row.Reason = nativeTestOutcome(files, native[worker.ID], gap.Test)
				row.ResultPath = path.Join(directory, gap.Test.Report)
			}
			if row.NativeOutcome != Passed {
				report.Qualified = false
				if strict || worker.Enforced || plan.RequiredOnly || plan.Preflight {
					report.GatePassed = false
				}
			}
		}
		report.Cells = append(report.Cells, row)
		if cell.Requirement != Required || cell.Exception != nil || !cell.Execute && (cell.Case != "" || plan.Profile == Development && !plan.RequiredOnly) {
			continue
		}
		if row.Outcome != Passed {
			report.Qualified = false
			if strict || worker.Enforced || plan.Profile == Development && cell.Execute {
				report.GatePassed = false
			}
		}
	}
	return report, nil
}

func validateAttempt(r result, path string, plan Plan, worker Worker, scenario Case, files fs.FS) error {
	dir := filepath.ToSlash(filepath.Dir(path))
	if r.SchemaVersion != SchemaVersion || r.RunID != plan.Run || r.Profile != plan.Profile ||
		r.Revision != plan.Revision || r.Protocol != plan.Protocol || r.DaemonVersion != worker.ExpectedDaemonVersion(plan.DaemonVersion) ||
		r.Editor != worker.Editor || r.Platform != worker.Platform || r.EditorProfile != worker.EditorProfile ||
		r.DaemonArtifact != worker.DaemonArtifact || !slices.Equal(r.Contracts, scenario.contracts) ||
		r.AttemptID == "" || r.AttemptID != filepath.Base(dir) || r.Evidence != r.AttemptID {
		return fmt.Errorf("result metadata does not match its expected cell or run")
	}
	if worker.DaemonArtifact == "" && (!scenario.withoutDaemon || r.DaemonDigest != "") {
		return fmt.Errorf("unexpected daemon evidence for %s", worker.ID)
	}
	if r.ElapsedMS < 0 || r.InitializationMS < 0 || r.ExecutionMS < 0 || r.CleanupMS < 0 {
		return fmt.Errorf("invalid result timing")
	}
	for resource, status := range r.Cleanup {
		if status != "closed" && Outcome(r.Outcome) != Failed {
			return fmt.Errorf("failed cleanup for %s: %s", resource, status)
		}
	}
	switch Outcome(r.Outcome) {
	case Failed, Blocked, NotImplemented, NotExecuted:
		if r.Error == "" || r.FailurePhase == "" {
			return fmt.Errorf("unsatisfied result lacks failure details")
		}
		return nil
	case Passed:
	default:
		return fmt.Errorf("worker cannot claim outcome %q", r.Outcome)
	}
	if r.EditorVersion == "" || worker.ExpectedVersion != "" && r.EditorVersion != worker.ExpectedVersion {
		return fmt.Errorf("passing result has incorrect editor build")
	}
	if worker.DaemonArtifact != "" && (plan.Profile != Development && !plan.Preflight && worker.DaemonDigest == "" ||
		!validDigest(r.DaemonDigest) || worker.DaemonDigest != "" && r.DaemonDigest != worker.DaemonDigest) {
		return fmt.Errorf("passing result has incorrect daemon digest")
	}
	if r.Error != "" || r.FailurePhase != "" || r.Cleanup["bridge"] != "closed" || r.Cleanup["temporary environment"] != "closed" {
		return fmt.Errorf("passing result lacks successful bridge and temporary environment cleanup")
	}
	if !hasClosedResource(r.Cleanup, "editor harness ") ||
		scenario.ID == "language.lifecycle" && r.Cleanup["workspace language server"] != "closed" ||
		scenario.runtime != nil && r.Cleanup["runtime ownership"] != "closed" ||
		scenario.ID == "runtime.unavailable" && r.Cleanup["unavailable runtime endpoint"] != "closed" ||
		scenario.wire && scenario.debugger == nil && !hasClosedResource(r.Cleanup, "Wire host ") {
		return fmt.Errorf("passing result lacks required owned-resource cleanup evidence")
	}
	attempt, err := fs.Sub(files, dir)
	if err != nil {
		return err
	}
	return validatePassingEvidence(attempt, scenario, r)
}

func hasClosedResource(cleanup map[string]string, prefix string) bool {
	for resource, status := range cleanup {
		if strings.HasPrefix(resource, prefix) && status == "closed" {
			return true
		}
	}
	return false
}

func validDigest(digest string) bool {
	return len(digest) == 64 && strings.IndexFunc(digest, func(r rune) bool {
		return !strings.ContainsRune("0123456789abcdef", r)
	}) < 0
}

func readEvidenceJSON(evidence fs.FS, path string, value any) error {
	stat, err := fs.Stat(evidence, path)
	if err != nil {
		return err
	}
	if stat.Size() > 16<<20 {
		return fmt.Errorf("result exceeds the evidence size limit")
	}
	data, err := fs.ReadFile(evidence, path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func coverageRows(cases []Case) []CoverageRow {
	var rows []CoverageRow
	for _, behavior := range Behaviors() {
		row := CoverageRow{Behavior: behavior, Scenarios: make(map[string][]string), Status: "shared"}
		observed := make(map[string]bool)
		for _, c := range cases {
			for _, coverage := range c.Coverage() {
				if coverage.Contract == behavior.ID {
					row.Scenarios[c.ID] = coverage.Aspects
					for _, aspect := range coverage.Aspects {
						observed[aspect] = true
					}
				}
			}
		}
		switch {
		case len(observed) == 0:
			row.Status = "shared gap"
		case len(observed) < len(behavior.Aspects) || len(behavior.NativeOnly) != 0:
			row.Status = "partial"
		}
		rows = append(rows, row)
	}
	return rows
}

func WriteReport(directory string, report Report) error {
	if err := os.MkdirAll(directory, 0750); err != nil {
		return err
	}
	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		return err
	}
	var combined error
	for name, contents := range map[string][]byte{
		"report.json":    data,
		"summary.md":     []byte(summaryMarkdown(report)),
		"coverage.md":    []byte(coverageMarkdown(report)),
		"conformance.md": []byte(conformanceMarkdown(report)),
	} {
		combined = errors.Join(combined, writeResult(filepath.Join(directory, name), contents))
	}
	return combined
}
