package conformance

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQualificationReportPresentation(t *testing.T) {
	const failure = "expected 100%0A\r\n::warning::unexpected <value>"
	plan := Plan{Profile: PullRequest, Workers: []Worker{
		{ID: "vscode-linux", Editor: "vscode", Platform: "linux/amd64"},
		{ID: "jetbrains-macos", Editor: "jetbrains", Platform: "darwin/arm64"},
		{ID: "vim-win", Editor: "vim", Platform: "windows/amd64"},
	}}
	report := Report{
		Plan: plan, GatePassed: true,
		Workers: []WorkerRecord{{Worker: "vscode-linux", Status: "complete"}, {Worker: "jetbrains-macos", Status: "complete"}, {Worker: "vim-win", Status: "complete"}},
		Cells: []CellReport{
			{Cell: Cell{Worker: "vscode-linux", Case: "language.format", Requirement: Required, Execute: true}, Outcome: Failed, Reason: failure},
			{Cell: Cell{Worker: "jetbrains-macos", Contract: "runtime.retry", Requirement: Required}, Outcome: NotImplemented, Reason: "required observation missing"},
			{Cell: Cell{Worker: "vim-win", Case: "recognition.first", Requirement: Required, Execute: true}, Outcome: MissingEvidence, Reason: "expected result did not arrive"},
			{Cell: Cell{Worker: "vim-win", Case: "recognition.second", Requirement: Required, Execute: true}, Outcome: MissingEvidence, Reason: "expected result did not arrive"},
			{Cell: Cell{Worker: "vim-win", Case: "language.format", Requirement: Optional}, Outcome: NotExecuted},
		},
	}
	summary := summaryMarkdown(report)
	for _, want := range []string{
		"Profile **pr**", "Required profile satisfied: **false** · Gate passed: **true**",
		"| vscode | linux/amd64 | observation | 0 | 1 |", "| jetbrains | darwin/arm64 |", "| vim | windows/amd64 | observation | 0 | 0 | 0 | 2 | 1 |",
		"`language.format`: failed. expected 100%0A ::warning::unexpected &lt;value&gt;", "`runtime.retry`: not implemented.",
	} {
		if !strings.Contains(summary, want) {
			t.Errorf("summary is missing %q:\n%s", want, summary)
		}
	}

	var annotations strings.Builder
	WriteGitHubAnnotations(&annotations, report)
	output := annotations.String()
	for _, want := range []string{
		"::warning title=Conformance qualification::vscode linux/amd64 — language.format: failed. expected 100%250A ::warning::unexpected <value>",
		"jetbrains darwin/arm64 — runtime.retry: not implemented", "vim windows/amd64 — recognition.first and related results (2 affected): missing evidence",
	} {
		if !strings.Contains(output, want) {
			t.Errorf("annotations are missing %q:\n%s", want, output)
		}
	}
	if strings.Contains(output, "recognition.second") || strings.Contains(output, "\n::warning::") {
		t.Fatalf("unexpected annotation output:\n%s", output)
	}
}

func TestQualificationReportPresentationBounds(t *testing.T) {
	report := Report{Plan: Plan{Profile: PullRequest, Workers: []Worker{{ID: "vim-linux", Editor: "vim", Platform: "linux/amd64"}}}}
	for i := range 500 {
		report.Cells = append(report.Cells, CellReport{
			Cell:    Cell{Worker: "vim-linux", Case: "language.file-recognition", Requirement: Required, Execute: true},
			Outcome: Failed, Reason: strings.Repeat("🙂", 300) + string(rune('a'+i)),
		})
	}
	summary := summaryMarkdown(report)
	if len(summary) > maxSummaryBytes || !utf8.ValidString(summary) || !strings.Contains(summary, "Additional diagnostics omitted") {
		t.Fatalf("invalid bounded summary with %d bytes", len(summary))
	}
	var annotations strings.Builder
	for i := range report.Cells {
		report.Cells[i].Reason = string(rune('a'+i)) + report.Cells[i].Reason
	}
	WriteGitHubAnnotations(&annotations, report)
	if strings.Count(annotations.String(), "::error title=") != 8 {
		t.Fatalf("unexpected annotation count:\n%s", annotations.String())
	}

	noChanges := summaryMarkdown(Report{Plan: Plan{Profile: PullRequest, NoChanges: true}, GatePassed: true})
	if !strings.Contains(noChanges, "Gate passed: **true**") || !strings.Contains(noChanges, "No affected integration selected") {
		t.Fatalf("empty selection lost its verdict:\n%s", noChanges)
	}
}
