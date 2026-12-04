package conformance

import (
	"fmt"
	"io"
	"strings"
)

// WriteGitHubAnnotations highlights a small set of findings from the consolidated report.
func WriteGitHubAnnotations(out io.Writer, report Report) {
	const limit = 8
	level := "warning"
	if !report.GatePassed {
		level = "error"
	}
	count := 0
	seen := make(map[string]bool)
	emit := func(message string) {
		message = briefDiagnostic(message)
		if count == limit || seen[message] {
			return
		}
		seen[message] = true
		count++
		// The title is fixed, so only the command data needs escaping.
		message = strings.ReplaceAll(message, "%", "%25")
		fmt.Fprintf(out, "::%s title=Conformance qualification::%s\n", level, message)
	}

	type unavailableResults struct {
		first CellReport
		count int
	}
	unavailable := make(map[string]unavailableResults)
	nativeFinding := make(map[string]bool)
	for _, row := range report.Cells {
		outcome := reportFinding(row)
		if outcome == "" || row.Requirement != Required {
			continue
		}
		if row.Execute && row.Attempt == nil && (outcome == MissingEvidence || outcome == Blocked) {
			group := unavailable[row.Worker]
			if group.count == 0 {
				group.first = row
			}
			group.count++
			unavailable[row.Worker] = group
			continue
		}
		worker, _ := report.Plan.Worker(row.Worker)
		emit(fmt.Sprintf("%s %s — %s: %s. %s", worker.Editor, worker.Platform, reportFindingID(row), outcome, row.Reason))
		if row.NativeOutcome != "" {
			nativeFinding[row.Worker] = true
		}
	}
	if len(report.Problems) > 0 {
		emit(fmt.Sprintf("%s evidence integrity (%d findings): %s", report.Plan.Profile, len(report.Problems), report.Problems[0]))
	}
	for _, record := range report.Workers {
		worker, _ := report.Plan.Worker(record.Worker)
		if group := unavailable[record.Worker]; group.count > 0 {
			row := group.first
			label := reportFindingID(row)
			if group.count > 1 {
				label += fmt.Sprintf(" and related results (%d affected)", group.count)
			}
			emit(fmt.Sprintf("%s %s — %s: %s. %s", worker.Editor, worker.Platform, label, row.Outcome, row.Reason))
		} else if record.Status != "complete" {
			emit(fmt.Sprintf("%s %s — worker %s. %s", worker.Editor, worker.Platform, record.Status, record.Detail))
		}
		if report.Plan.NeedsNative() && !nativeFinding[record.Worker] {
			switch {
			case record.Native == nil:
				emit(fmt.Sprintf("%s %s — native suite evidence did not arrive", worker.Editor, worker.Platform))
			case record.Native.Outcome != Passed:
				emit(fmt.Sprintf("%s %s — native suite: %s. %s", worker.Editor, worker.Platform, record.Native.Outcome, record.Native.Detail))
			}
		}
	}
	if !report.GatePassed && count == 0 {
		emit(fmt.Sprintf("%s qualification gate failed. See the consolidated report for the qualification scope and verdict.", report.Plan.Profile))
	}
}
