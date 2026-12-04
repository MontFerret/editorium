package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"time"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func runConformanceWorker(ctx context.Context, root string, plan conformance.Plan, id, destination string) (err error) {
	worker, ok := plan.Worker(id)
	if !ok || worker.Platform != runtime.GOOS+"/"+runtime.GOARCH {
		return fmt.Errorf("worker %q is unavailable on %s/%s", id, runtime.GOOS, runtime.GOARCH)
	}
	if err := os.Mkdir(destination, 0700); err != nil {
		return err
	}
	record := conformance.WorkerRecord{Run: plan.Run, Worker: id, Status: "blocked"}
	began := time.Now()
	record.CacheHits = conformanceCacheHits()
	record.GradleDependencies = conformanceGradleDependencies()
	defer func() {
		if record.SetupMS == 0 {
			record.SetupMS = time.Since(began).Milliseconds()
		}
		if err != nil {
			record.Detail = err.Error()
		}
		err = errors.Join(err, writeQualificationJSON(filepath.Join(destination, "worker.json"), record))
	}()
	if err := validateConformancePlanInputs(ctx, root, plan); err != nil {
		return err
	}
	adapter, ok := conformanceAdapter(worker.Editor)
	if !ok {
		return fmt.Errorf("missing conformance adapter for %s", worker.Editor)
	}
	var host ferretdTarget
	var daemon acquiredFerretd
	if worker.DaemonArtifact != "" {
		host, err = detectHostFerretdTarget(runtime.GOOS, runtime.GOARCH)
		if err != nil {
			return err
		}
		if !plan.Preflight && plan.Profile != conformance.Development && worker.DaemonDigest == "" {
			return fmt.Errorf("the expected official daemon checksum is unavailable")
		}
		started := time.Now()
		daemon, err = acquireFerretd(ctx, root, host, nil)
		record.DaemonMS = time.Since(started).Milliseconds()
		if err != nil {
			return err
		}
		if plan.DaemonVersion != daemon.Version || worker.DaemonArtifact != host.Artifact ||
			worker.DaemonDigest != "" && worker.DaemonDigest != daemon.Digest {
			return fmt.Errorf("acquired daemon differs from planned artifact %s", worker.DaemonArtifact)
		}
	}
	if adapter.Prepare != nil && worker.DaemonArtifact != "" {
		started := time.Now()
		prepared, cancel := context.WithTimeout(ctx, 12*time.Minute)
		err := adapter.Prepare(prepared, root)
		cancel()
		record.EditorBuildMS = time.Since(started).Milliseconds()
		if err != nil {
			return err
		}
	}
	cases := make(map[string]conformance.Case)
	needsWire := false
	for _, cell := range plan.Cells {
		if cell.Worker != id || !cell.Execute {
			continue
		}
		matches := conformance.Select(cell.Case)
		if len(matches) == 0 || matches[0].ID != cell.Case {
			return fmt.Errorf("planned scenario %q is absent", cell.Case)
		}
		cases[cell.Case] = matches[0]
		needsWire = needsWire || matches[0].NeedsWire()
	}
	var binary string
	if needsWire {
		staging, err := os.MkdirTemp("", "editorium-wire-build-")
		if err != nil {
			return err
		}
		defer func() {
			if cleanup := os.RemoveAll(staging); cleanup != nil {
				record.Status = "blocked"
				err = errors.Join(err, cleanup)
			}
		}()
		started := time.Now()
		binary, err = conformance.BuildWireFixture(ctx, root, staging, daemon.BinaryPath)
		record.WireBuildMS = time.Since(started).Milliseconds()
		if err != nil {
			return err
		}
	}
	record.SetupMS = time.Since(began).Milliseconds()
	record.Status = "complete"
	if plan.Profile != conformance.Development {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, 60*time.Minute)
		defer cancel()
	}
	for _, cell := range plan.Cells {
		scenario, ok := cases[cell.Case]
		if cell.Worker != id || !ok || !cell.Execute {
			continue
		}
		if ctx.Err() != nil {
			record.Status = "cancelled"
			return errors.Join(err, ctx.Err())
		}
		attempt, cancel := context.WithTimeout(ctx, 8*time.Minute)
		evidence, failure := conformance.Run(attempt, conformance.Target{
			Root: root, Editor: worker.Editor, Profile: plan.Profile, EditorProfile: worker.EditorProfile,
			Revision: plan.Revision, Protocol: plan.Protocol, RunID: plan.Run, WorkerID: id,
			DaemonVersion: daemon.Version, DaemonArtifact: host.Artifact, DaemonDigest: daemon.Digest,
			ResultDirectory: destination, WireBinary: binary,
			Prepare: func(ctx context.Context, tmp string) (conformance.Host, error) {
				return adapter.Host(ctx, root, tmp, host, daemon)
			},
		}, scenario)
		cancel()
		fmt.Printf("%s/%s evidence: %s\n", id, scenario.ID, evidence)
		if failure != nil {
			fmt.Fprintf(os.Stderr, "%s: %v\n", scenario.ID, failure)
			err = errors.Join(err, fmt.Errorf("%s: %w", scenario.ID, failure))
		}
	}
	return err
}

func conformanceGradleDependencies() *conformance.GradleDependencies {
	cache := os.Getenv("EDITORIUM_GRADLE_CACHE_STATE")
	if cache != "exact" && cache != "fallback" && cache != "miss" {
		return nil
	}
	duration, err := strconv.ParseInt(os.Getenv("EDITORIUM_GRADLE_PREPARATION_MS"), 10, 64)
	if err != nil || duration < 0 {
		return nil
	}
	return &conformance.GradleDependencies{
		Modules: cache, SDK: os.Getenv("EDITORIUM_GRADLE_SDK_CACHE_STATE"),
		Wrapper: os.Getenv("EDITORIUM_GRADLE_WRAPPER_CACHE_STATE"), PreparationMS: duration,
		Online: os.Getenv("EDITORIUM_GRADLE_PREPARATION_ONLINE") == "true",
	}
}

func conformanceCacheHits() map[string]bool {
	hits := make(map[string]bool)
	for _, cache := range []string{"GO", "NPM", "GRADLE", "FERRETD", "VSCODE"} {
		switch os.Getenv("EDITORIUM_CACHE_" + cache) {
		case "true":
			hits[cache] = true
		case "false":
			hits[cache] = false
		}
	}
	return hits
}
