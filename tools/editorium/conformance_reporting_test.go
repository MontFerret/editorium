package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestConformanceReportGitHubFlagPreservesVerdict(t *testing.T) {
	root, evidence := t.TempDir(), t.TempDir()
	const guide = "docs/architecture/conformance-testing.md"
	data, err := os.ReadFile(filepath.Join(editoriumTestRepositoryRoot(t), guide))
	if err != nil {
		t.Fatal(err)
	}
	writeTestFile(t, filepath.Join(root, guide), data, 0600)
	writeTestFile(t, filepath.Join(root, "ferretd.json"), []byte(`{"ferretd":"1.0.0"}`), 0600)
	writeTestFile(t, filepath.Join(root, "shared/proto/test.proto"), nil, 0600)
	runTestCommand(t, root, "git", "init")
	runTestCommand(t, root, "git", "add", ".")
	runTestCommand(t, root, "git", "-c", "user.name=Test", "-c", "user.email=test@example.test", "commit", "-m", "fixture")
	plan, err := buildConformancePlan(t.Context(), root, nil, conformance.Plan{Profile: conformance.PullRequest})
	if err != nil {
		t.Fatal(err)
	}
	manifest := filepath.Join(t.TempDir(), "plan.json")
	if err := writeQualificationJSON(manifest, plan); err != nil {
		t.Fatal(err)
	}
	for _, strict := range []bool{false, true} {
		var originalSummary string
		for _, github := range []bool{false, true} {
			output := t.TempDir()
			err := runConformanceCommand(t.Context(), root, []string{
				"report", "--plan", manifest, "--results", evidence, "--out", output,
				"--require-pass=" + strconv.FormatBool(strict), "--github=" + strconv.FormatBool(github),
			})
			if strict && (err == nil || err.Error() != "conformance qualification is unsatisfied") || !strict && err != nil {
				t.Fatalf("strict %t, github %t: unexpected qualification result %v", strict, github, err)
			}
			summary, err := os.ReadFile(filepath.Join(output, "summary.md"))
			if err != nil {
				t.Fatal(err)
			}
			if github && originalSummary != string(summary) {
				t.Fatal("--github changed the consolidated Markdown")
			}
			originalSummary = string(summary)
		}
	}
}

func TestConformanceWorkflowPublication(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("publication uses the Linux report runner's Bash shell")
	}
	workflow, err := os.ReadFile(filepath.Join(editoriumTestRepositoryRoot(t), ".github/workflows/conformance-report.yml"))
	if err != nil {
		t.Fatal(err)
	}
	generation, publication, ok := strings.Cut(string(workflow), "      - name: Publish conformance diagnostics\n        if: always()\n")
	if !ok || !strings.Contains(generation, "--require-pass=\"$REQUIRE_PASS\" --github") {
		t.Fatal("report publication must run independently from generation")
	}
	publication, _, ok = strings.Cut(publication, "      - name: Retain qualification report\n        if: always()\n")
	if !ok {
		t.Fatal("report publication must precede artifact upload")
	}
	for _, test := range []struct {
		name         string
		generator    int
		writeSummary bool
		upload       int
	}{
		{"success", 0, true, 0},
		{"failed qualification with report", 1, true, 0},
		{"missing report", 0, false, 0},
		{"generation failed before writing report", 27, false, 0},
		{"generation failed after writing partial report", 27, true, 0},
		{"upload failed after publication", 0, true, 42},
	} {
		t.Run(test.name, func(t *testing.T) {
			root := t.TempDir()
			summary := filepath.Join(root, ".dist/conformance/report/summary.md")
			jobSummary := filepath.Join(root, "job-summary.md")
			const report = "# Editorium conformance\n\nGate passed: **false**\n- Fixture diagnostic ::error:: as report text\n"
			goScript := "#!/bin/bash\necho 'original qualification command output'\nexit " + strconv.Itoa(test.generator) + "\n"
			writeTestFile(t, filepath.Join(root, "bin/go"), []byte(goScript), 0700)
			if test.writeSummary {
				writeTestFile(t, summary, []byte(report), 0600)
			}
			run := func(script string) (string, int) {
				cmd := exec.CommandContext(t.Context(), "bash", "--noprofile", "--norc", "-eo", "pipefail", "-c", script)
				cmd.Env = append(os.Environ(), "PATH="+filepath.Join(root, "bin")+":"+os.Getenv("PATH"),
					"GITHUB_WORKSPACE="+root, "GITHUB_STEP_SUMMARY="+jobSummary, "SCOPE=vim", "PROFILE=pr")
				output, err := cmd.CombinedOutput()
				if err == nil {
					return string(output), 0
				}
				var exit *exec.ExitError
				if !errors.As(err, &exit) {
					t.Fatal(err)
				}
				return string(output), exit.ExitCode()
			}
			if log, status := run(workflowRunBlock(t, generation)); status != test.generator || !strings.Contains(log, "original qualification command output") {
				t.Fatalf("generation completed with status %d and log %q", status, log)
			}
			log, status := run(workflowRunBlock(t, publication))
			if _, status := run("exit " + strconv.Itoa(test.upload)); status != test.upload {
				t.Fatalf("upload fixture exited %d", status)
			}
			published, err := os.ReadFile(jobSummary)
			if err != nil {
				t.Fatal(err)
			}
			if test.writeSummary {
				first, rest, _ := strings.Cut(log, "\n")
				token, stopped := strings.CutPrefix(first, "::stop-commands::")
				if status != 0 || string(published) != report || !stopped || len(token) != 32 || rest != report+"\n::"+token+"::\n" {
					t.Fatalf("unexpected publication status %d, log %q, summary %q", status, log, published)
				}
			} else {
				const diagnostic = "Conformance report unavailable for vim (pr): summary.md is missing or empty."
				if status != 1 || !strings.Contains(log, diagnostic) || !strings.Contains(string(published), diagnostic) {
					t.Fatalf("unexpected missing report status %d, log %q, summary %q", status, log, published)
				}
			}
		})
	}
}

func workflowRunBlock(t *testing.T, step string) string {
	t.Helper()
	const marker = "        run: |\n"
	start := strings.LastIndex(step, marker)
	if start < 0 {
		t.Fatal("workflow step has no Bash run block")
	}
	return step[start+len(marker):]
}
