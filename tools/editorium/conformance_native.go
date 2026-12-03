package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

// Use an exclusive directory so reports left by another invocation cannot attest this suite.
func runConformanceNative(ctx context.Context, root string, plan conformance.Plan, id, workerDirectory string, environment []string) error {
	worker, ok := plan.Worker(id)
	if !ok {
		return fmt.Errorf("unknown native worker %s", id)
	}
	adapter, ok := conformanceAdapter(worker.Editor)
	if !ok {
		return fmt.Errorf("unknown native editor %s", worker.Editor)
	}
	if plan.Profile == conformance.Admission || plan.Profile == conformance.Release {
		environment = append(environment, "FERRET_TEST_PASSIVE_HOST_LOSS=1")
	}
	if worker.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return nativeWithoutEvidence(ctx, root, adapter, environment, fmt.Errorf("worker %s does not match the host", id))
	}
	if err := validateConformancePlanInputs(ctx, root, plan); err != nil {
		return nativeWithoutEvidence(ctx, root, adapter, environment, err)
	}
	if err := os.MkdirAll(workerDirectory, 0700); err != nil {
		return nativeWithoutEvidence(ctx, root, adapter, environment, err)
	}
	reports, err := os.MkdirTemp(workerDirectory, "native-")
	if err != nil {
		return nativeWithoutEvidence(ctx, root, adapter, environment, err)
	}
	record := conformance.NativeRecord{Profile: plan.Profile, SchemaVersion: conformance.SchemaVersion, Run: plan.Run, Revision: plan.Revision, Protocol: plan.Protocol, DaemonVersion: plan.DaemonVersion, Worker: worker, Outcome: conformance.Passed}
	environment = append(environment, "EDITORIUM_NATIVE_REPORTS="+reports)
	start := time.Now()
	var nativeErr error
	if adapter.Test != nil {
		nativeErr = adapter.Test(ctx, root, environment, func(actual acquiredFerretd) error {
			record.ObservedDaemonDigest = actual.Digest
			return verifyNativeDaemon(worker, plan.DaemonVersion, actual)
		})
	} else if adapter.Native != nil {
		nativeErr = adapter.Native(ctx, root, "test")
	} else {
		nativeErr = fmt.Errorf("extension %q does not implement test", worker.Editor)
	}
	record.DurationMS = time.Since(start).Milliseconds()

	hashes, err := conformance.NativeReportDigests(os.DirFS(reports), plan, id)
	record.Reports = hashes
	// A complete native report can establish a missing, skipped or failed mandatory test.
	nativeErr = errors.Join(nativeErr, conformance.RequiredNativeTests(os.DirFS(reports), plan, record))
	if problem := errors.Join(nativeErr, err); problem != nil {
		record.Outcome, record.Detail = conformance.Failed, problem.Error()
		fmt.Fprintln(os.Stderr, problem)
	}
	if writeErr := writeQualificationJSON(filepath.Join(reports, "native.json"), record); writeErr != nil {
		fmt.Fprintln(os.Stderr, "Cannot retain native evidence:", writeErr)
	}
	return nativeErr
}

func verifyNativeDaemon(worker conformance.Worker, version string, actual acquiredFerretd) error {
	if actual.Version != version || filepath.Base(actual.ArchivePath) != worker.DaemonArtifact || actual.Digest == "" || worker.DaemonDigest != "" && actual.Digest != worker.DaemonDigest {
		return fmt.Errorf("native daemon %s (%s, %s) differs from worker %s", filepath.Base(actual.ArchivePath), actual.Version, actual.Digest, worker.ID)
	}
	return nil
}

func nativeWithoutEvidence(ctx context.Context, root string, adapter conformanceIntegration, environment []string, reason error) error {
	fmt.Fprintln(os.Stderr, "Native evidence unavailable:", reason)
	if adapter.Test != nil {
		return adapter.Test(ctx, root, environment, nil)
	}
	if adapter.Native == nil {
		return fmt.Errorf("extension %q does not implement test", adapter.Name)
	}
	return adapter.Native(ctx, root, "test")
}
