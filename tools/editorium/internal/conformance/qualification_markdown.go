package conformance

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

const (
	maxSummaryBytes = 128 * 1024
	maxDetailBytes  = 512
)

func summaryMarkdown(report Report) string {
	var out strings.Builder
	plan := report.Plan
	fmt.Fprintf(&out, "# Editorium conformance\n\nProfile **%s** · revision `%s` · repository daemon pin `%s`\n\n", plan.Profile, plan.Revision, plan.DaemonVersion)
	fmt.Fprintf(&out, "Required profile satisfied: **%t** · Gate passed: **%t**\n\n", report.Qualified, report.GatePassed)
	if plan.NoChanges {
		out.WriteString("No affected integration selected by the change planner.\n")
		return out.String()
	}
	if plan.WorkingCopy || plan.Preflight || plan.Selection != "" {
		fmt.Fprintf(&out, "Scoped evidence (working copy %t, release preflight %t, selection %q).\n\n", plan.WorkingCopy, plan.Preflight, plan.Selection)
	}
	out.WriteString("| Editor | Platform | Mode | Passed | Failed | Blocked | Missing evidence | Not executed | Unsupported | Not implemented | Accepted gaps |\n| --- | --- | --- | ---: | ---: | ---: | ---: | ---: | ---: | ---: | ---: |\n")
	for _, worker := range plan.Workers {
		counts, exceptions := make(map[Outcome]int), 0
		for _, row := range report.Cells {
			if row.Worker == worker.ID {
				outcome := row.Outcome
				if row.NativeOutcome != "" {
					outcome = row.NativeOutcome
				}
				counts[outcome]++
				if row.Exception != nil {
					exceptions++
				}
			}
		}
		mode := "observation"
		if worker.Experimental {
			mode = "experimental"
		} else if worker.Enforced {
			mode = "enforced"
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %d | %d | %d | %d | %d | %d | %d | %d |\n", worker.Editor, worker.Platform, mode,
			counts[Passed], counts[Failed], counts[Blocked], counts[MissingEvidence], counts[NotExecuted], counts[Unsupported], counts[NotImplemented], exceptions)
	}
	const omission = "\nAdditional diagnostics omitted. See `report.json`, `conformance.md`, and the worker evidence for full details.\n"
	omitted := false
	addDetail := func(line string) {
		if out.Len()+len(line)+len(omission) > maxSummaryBytes {
			omitted = true
			return
		}
		out.WriteString(line)
	}
	for _, worker := range report.Workers {
		var initialization, execution, cleanup int64
		var caches []string
		for _, row := range report.Cells {
			if row.Worker == worker.Worker && row.Attempt != nil {
				initialization += row.Attempt.InitializationMS
				execution += row.Attempt.ExecutionMS
				cleanup += row.Attempt.CleanupMS
			}
		}
		for cache, hit := range worker.CacheHits {
			if cache == "GRADLE" && worker.GradleDependencies != nil {
				continue
			}
			status := "miss"
			if hit {
				status = "hit"
			}
			caches = append(caches, cache+" "+status)
		}
		sort.Strings(caches)
		addDetail(fmt.Sprintf("\n- Worker `%s`: %s. Setup %d ms (daemon %d ms, editor build %d ms, Wire build %d ms). Case initialization %d ms, execution %d ms, cleanup %d ms. %s %s\n",
			worker.Worker, worker.Status, worker.SetupMS, worker.DaemonMS, worker.EditorBuildMS, worker.WireBuildMS, initialization, execution, cleanup,
			markdownDiagnostic(strings.Join(caches, ", ")), markdownDiagnostic(worker.Detail)))
		if plan.NeedsNative() {
			status := string(MissingEvidence)
			if worker.Native != nil {
				status = string(worker.Native.Outcome) + " " + worker.Native.Detail
			}
			addDetail(fmt.Sprintf("  Native suite: %s.\n", markdownDiagnostic(status)))
		}
		if gradle := worker.GradleDependencies; gradle != nil {
			addDetail(fmt.Sprintf("  Gradle preparation %d ms (modules %s, SDK %s, wrapper %s, online resolution %t).\n",
				gradle.PreparationMS, markdownDiagnostic(gradle.Modules), markdownDiagnostic(gradle.SDK), markdownDiagnostic(gradle.Wrapper), gradle.Online))
		}
	}
	for _, problem := range report.Problems {
		addDetail(fmt.Sprintf("\n- Evidence integrity: %s\n", markdownDiagnostic(problem)))
	}
	for _, row := range report.Cells {
		if outcome := reportFinding(row); outcome != "" {
			evidence := ""
			if row.ResultPath != "" {
				evidence = " (" + markdownDiagnostic(row.ResultPath) + ")"
			}
			addDetail(fmt.Sprintf("\n- %s `%s`: %s. %s%s\n", row.Worker, reportFindingID(row), outcome, markdownDiagnostic(row.Reason), evidence))
		}
	}
	if omitted {
		out.WriteString(omission)
	}
	return out.String()
}

func reportFinding(row CellReport) Outcome {
	if row.NativeOutcome != "" && row.NativeOutcome != Passed {
		return row.NativeOutcome
	}
	if row.Execute && row.Outcome != Passed || row.Contract != "" && row.Requirement == Required && row.Outcome == NotImplemented {
		return row.Outcome
	}
	return ""
}

func reportFindingID(row CellReport) string {
	if row.Case != "" {
		return row.Case
	}
	return row.Contract
}

var diagnosticMarkdown = strings.NewReplacer(
	"&", "&amp;", "<", "&lt;", ">", "&gt;", "\\", "\\\\", "`", "\\`", "[", "\\[", "*", "\\*", "_", "\\_", "|", "\\|",
)

func markdownDiagnostic(value string) string {
	return diagnosticMarkdown.Replace(briefDiagnostic(value))
}

func briefDiagnostic(value string) string {
	value = strings.Join(strings.FieldsFunc(value, func(r rune) bool {
		return unicode.IsSpace(r) || unicode.IsControl(r)
	}), " ")
	value = strings.ToValidUTF8(value, "�")
	if len(value) <= maxDetailBytes {
		return value
	}
	end := maxDetailBytes - len("…")
	for !utf8.RuneStart(value[end]) {
		end--
	}
	return value[:end] + "…"
}

func coverageMarkdown(report Report) string {
	var out strings.Builder
	out.WriteString("# Behavioral coverage\n\nNative coverage references are documented in the [behavioral inventory](https://github.com/MontFerret/editorium/blob/" + report.Plan.Revision + "/" + inventory + "#behavioral-coverage-inventory).\n\n")
	out.WriteString("| Contract |")
	for _, editor := range report.Plan.Editors {
		fmt.Fprintf(&out, " %s |", editor)
	}
	out.WriteString(" Shared coverage | Scenario and exercised aspects | Complementary coverage or gap |\n| --- |" + strings.Repeat(" --- |", len(report.Plan.Editors)) + " --- | --- | --- |\n")
	for _, row := range report.Coverage {
		var scenarios, native []string
		for id, aspects := range row.Scenarios {
			if len(aspects) == 0 {
				aspects = []string{"smoke only"}
			}
			scenarios = append(scenarios, id+" ("+strings.Join(aspects, ", ")+")")
		}
		sort.Strings(scenarios)
		for editor, evidence := range row.NativeEvidence {
			native = append(native, editor+": "+evidence)
		}
		native = append(native, row.NativeOnly...)
		sort.Strings(native)
		if row.Gap != "" {
			native = append(native, row.Gap)
		}
		fmt.Fprintf(&out, "| %s |", row.ID)
		for _, editor := range report.Plan.Editors {
			policy := string(report.Plan.Contracts[editor][row.ID])
			for _, cell := range report.Cells {
				if cell.Exception != nil && cell.Exception.Editor == editor && cell.Contract == row.ID {
					policy = string(AcceptedGap)
					break
				}
			}
			fmt.Fprintf(&out, " %s |", policy)
		}
		fmt.Fprintf(&out, " %s | %s | %s |\n", row.Status, markdownCell(strings.Join(scenarios, "; ")), markdownCell(strings.Join(native, "; ")))
	}
	return out.String()
}

func conformanceMarkdown(report Report) string {
	var out strings.Builder
	out.WriteString("# Conformance by editor and platform\n\n| Editor and host | Scenario or contract | Requirement | Outcome | Detail | Evidence |\n| --- | --- | --- | --- | --- | --- |\n")
	for _, row := range report.Cells {
		id := row.Case
		if id == "" {
			id = row.Contract
		}
		detail := row.Reason
		if row.Exception != nil {
			detail = strings.Join([]string{detail, "Native " + string(row.NativeOutcome) + " " + row.Exception.Test.Suite + " " + row.Exception.Test.Name, "Accepted gap for " + row.Exception.Version, row.Exception.Reason, row.Exception.Evidence, "Retire when " + row.Exception.Reconsider}, ". ")
		}
		evidence := row.ResultPath
		if row.Attempt != nil {
			evidence += fmt.Sprintf(" (%d ms)", row.Attempt.ElapsedMS)
		}
		fmt.Fprintf(&out, "| %s | %s | %s | %s | %s | %s |\n", row.Worker, id, row.Requirement, row.Outcome, markdownCell(detail), markdownCell(evidence))
	}
	return out.String()
}

func markdownCell(value string) string {
	lines := strings.FieldsFunc(value, func(r rune) bool { return slices.Contains([]rune{'\r', '\n'}, r) })
	return strings.ReplaceAll(strings.Join(lines, " "), "|", "\\|")
}
