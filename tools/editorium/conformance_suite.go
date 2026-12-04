package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func runConformanceSuite(ctx context.Context, root string, editors []string) error {
	if os.Getenv("SUITE") != "conformance" {
		return fmt.Errorf("unknown test suite %q (CASE requires SUITE=conformance)", os.Getenv("SUITE"))
	}
	selection := os.Getenv("CASE")
	if !conformance.Matches(selection) {
		return fmt.Errorf("no conformance case matches %q", selection)
	}
	return runLocalConformance(ctx, root, editors, conformance.Plan{Profile: conformance.Development, Selection: selection})
}

func runLocalConformance(ctx context.Context, root string, editors []string, plan conformance.Plan, nativeEnv ...string) error {
	plan, err := buildConformancePlan(ctx, root, editors, plan)
	if err != nil {
		return err
	}
	base := filepath.Join(root, ".dist", "conformance")
	if err := os.MkdirAll(base, 0700); err != nil {
		return err
	}
	directory, err := os.MkdirTemp(base, string(plan.Profile)+"-")
	if err != nil {
		return err
	}
	if err := writeQualificationJSON(filepath.Join(directory, "plan.json"), plan); err != nil {
		return err
	}
	results := filepath.Join(directory, "results")
	if err := os.Mkdir(results, 0700); err != nil {
		return err
	}
	for _, worker := range plan.Workers {
		directory := filepath.Join(results, worker.ID)
		err = errors.Join(err, runConformanceWorker(ctx, root, plan, worker.ID, directory))
		if plan.NeedsNative() {
			err = errors.Join(err, runConformanceNative(ctx, root, plan, worker.ID, directory, nativeEnv))
		}
	}
	options := conformanceReportOptions{strict: true}
	return errors.Join(err, reportConformance(context.WithoutCancel(ctx), root, plan, results, filepath.Join(directory, "report"), options))
}

func enforcedConformanceEditors(editors []string) []string {
	if !slices.ContainsFunc(qualificationHosts(), func(host vscodeTarget) bool {
		return host.Platform == runtime.GOOS && host.Architecture == runtime.GOARCH
	}) {
		return nil
	}
	var enforced []string
	for _, editor := range editors {
		if integration, ok := conformanceAdapter(editor); ok && integration.Enforced {
			enforced = append(enforced, editor)
		}
	}
	return enforced
}
