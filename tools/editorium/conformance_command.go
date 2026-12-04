package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func runConformanceCommand(ctx context.Context, root string, args []string) error {
	if len(args) == 0 {
		return usageError("conformance requires plan, run, native, or report")
	}
	flags := flag.NewFlagSet("conformance "+args[0], flag.ContinueOnError)
	switch args[0] {
	case "plan":
		profile := flags.String("profile", string(conformance.Development), "development, pr, admission, or release")
		editor := flags.String("editor", "", "select one integration")
		selection := flags.String("case", "", "select a scenario ID or domain for development")
		changedSince := flags.String("changed-since", "", "select affected integrations since this Git revision")
		out := flags.String("out", "", "expected manifest path")
		github := flags.Bool("github", false, "print GitHub job matrix outputs")
		if err := parseQualificationFlags(flags, args[1:]); err != nil {
			return err
		}
		if *profile != string(conformance.Development) && *profile != string(conformance.PullRequest) && *profile != string(conformance.Release) && *profile != string(conformance.Admission) {
			return fmt.Errorf("unknown qualification profile %q", *profile)
		}
		if *selection != "" && (*profile != string(conformance.Development) || !conformance.Matches(*selection)) {
			return fmt.Errorf("invalid qualification case selection %q", *selection)
		}
		editors := productionExtensionNames()
		if *changedSince != "" {
			if *profile != string(conformance.PullRequest) || *editor != "" {
				return fmt.Errorf("--changed-since requires the unscoped pr profile")
			}
			editors = affectedConformanceEditors(ctx, root, *changedSince)
		}
		if *editor != "" {
			editors = []string{*editor}
			if err := validateExtensions(editors); err != nil {
				return err
			}
		}
		if *profile == string(conformance.Release) && *editor == "" {
			return fmt.Errorf("the release profile requires --editor")
		}
		destination, err := qualificationPath(*out)
		if err != nil {
			return err
		}
		plan, err := buildConformancePlan(ctx, root, editors, conformance.Plan{Profile: conformance.Profile(*profile), Selection: *selection})
		if err != nil {
			return err
		}
		if err := writeQualificationJSON(destination, plan); err != nil {
			return err
		}
		if *github {
			return emitConformanceMatrices(plan)
		}
		return nil
	case "run", "native", "report":
		manifest := flags.String("plan", "", "expected qualification manifest")
		out := flags.String("out", "", "output directory")
		var worker, results, jobPath, scope, profile, base *string
		var nativeEditor *string
		if args[0] == "native" {
			nativeEditor = flags.String("editor", "", "editor owning the mandatory native suite")
		}
		var strict, incomplete, github *bool
		if args[0] != "report" {
			worker = flags.String("worker", "", "expected worker ID")
		} else {
			incomplete = flags.Bool("incomplete-download", false, "worker artifact download was incomplete")
			scope = flags.String("expect-scope", "", "expected CI scope (editorium or one editor)")
			profile = flags.String("expect-profile", "", "expected CI profile")
			base = flags.String("base", "", "change base for the PR dispatcher")
			results = flags.String("results", "", "directory containing evidence")
			jobPath = flags.String("jobs", "", "GitHub jobs JSON lines for this run attempt")
			strict = flags.Bool("require-pass", false, "enforce all required results during observation")
			github = flags.Bool("github", false, "emit GitHub Actions annotations")
		}
		if err := parseQualificationFlags(flags, args[1:]); err != nil {
			return err
		}
		destination, err := qualificationPath(*out)
		if err != nil {
			return err
		}
		plan, err := readQualificationPlan(*manifest)
		if nativeEditor != nil {
			adapter, ok := conformanceAdapter(*nativeEditor)
			if !ok {
				return fmt.Errorf("unknown native editor %q", *nativeEditor)
			}
			if w, ok := plan.Worker(*worker); !ok || w.Editor != adapter.Name {
				err = errors.Join(err, fmt.Errorf("plan does not name native editor %s for %s", adapter.Name, *worker))
			}
			if err != nil {
				return nativeWithoutEvidence(ctx, root, adapter, nil, err)
			}
			return runConformanceNative(ctx, root, plan, *worker, destination, nil)
		}
		if err != nil {
			return err
		}
		if worker != nil {
			return runConformanceWorker(ctx, root, plan, *worker, destination)
		}
		if *scope != "" || *profile != "" {
			if err := validateReportScope(ctx, root, plan, *scope, *profile, *base); err != nil {
				return err
			}
		}
		evidence, err := qualificationPath(*results)
		if err != nil {
			return err
		}
		jobs, err := readQualificationJobs(*jobPath)
		if err != nil {
			return err
		}
		options := conformanceReportOptions{strict: *strict || plan.Profile == conformance.Admission, incomplete: *incomplete, github: *github}
		return reportConformance(ctx, root, plan, evidence, destination, options, jobs...)
	default:
		return usageError(fmt.Sprintf("unknown conformance operation %q", args[0]))
	}
}

func parseQualificationFlags(flags *flag.FlagSet, arguments []string) error {
	if err := flags.Parse(arguments); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected arguments %v", flags.Args())
	}
	return nil
}

type conformanceReportOptions struct {
	strict, incomplete, github bool
}

func reportConformance(ctx context.Context, root string, plan conformance.Plan, evidence, output string, options conformanceReportOptions, jobs ...conformance.HostedJob) error {
	if err := validateConformancePlanInputs(ctx, root, plan); err != nil {
		return err
	}
	files, err := os.OpenRoot(evidence)
	if err != nil {
		return err
	}
	defer files.Close()
	report, err := conformance.Aggregate(plan, files.FS(), conformance.Select(""), options.strict, jobs...)
	if err != nil {
		return err
	}
	if options.incomplete && !plan.NoChanges {
		report.Qualified = false
		report.Problems = append(report.Problems, "Worker artifact download was incomplete")
		if options.strict || slices.ContainsFunc(plan.Workers, func(w conformance.Worker) bool { return w.Enforced }) {
			report.GatePassed = false
		}
	}
	if err := conformance.AttachNativeEvidence(root, &report); err != nil {
		return err
	}
	if err := conformance.WriteReport(output, report); err != nil {
		return err
	}
	fmt.Println("Conformance report:", filepath.Join(output, "summary.md"))
	if options.github {
		conformance.WriteGitHubAnnotations(os.Stdout, report)
	}
	if !report.GatePassed {
		return fmt.Errorf("conformance qualification is unsatisfied")
	}
	return nil
}

func validateReportScope(ctx context.Context, root string, plan conformance.Plan, scope, profile, base string) error {
	if string(plan.Profile) != profile || plan.Preflight || plan.WorkingCopy {
		return fmt.Errorf("expected hosted %s qualification", profile)
	}
	var editors []string
	switch scope {
	case "editorium":
		switch plan.Profile {
		case conformance.Admission:
			editors = productionExtensionNames()
		case conformance.PullRequest:
			editors = affectedConformanceEditors(ctx, root, base)
		default:
			return fmt.Errorf("invalid combined qualification profile %q", profile)
		}
	default:
		editors = []string{scope}
		if err := validateExtensions(editors); err != nil {
			return err
		}
	}
	if !slices.Equal(editors, plan.Editors) || plan.NoChanges != (len(editors) == 0) {
		return fmt.Errorf("expected editors %v, received %v", editors, plan.Editors)
	}
	return nil
}
