package main

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"slices"
	"strings"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

var commitHash = regexp.MustCompile("^[0-9a-f]{40}$")

func buildConformancePlan(ctx context.Context, root string, editors []string, plan conformance.Plan) (conformance.Plan, error) {
	if err := validateQualificationEditors(editors, plan.Profile); err != nil {
		return plan, err
	}
	plan.Editors = slices.Clone(editors)
	plan.Run = qualificationRunID()
	if plan.Run == "" {
		plan.Run = rand.Text()
	}
	revision, err := gitOutput(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return plan, err
	}
	protocol, err := gitOutput(ctx, root, "rev-parse", "HEAD:shared/proto")
	if err != nil {
		return plan, err
	}
	plan.Revision, plan.Protocol = revision, protocol
	status, err := gitOutput(ctx, root, "status", "--porcelain", "--untracked-files=normal")
	if err != nil {
		return plan, err
	}
	plan.WorkingCopy = status != ""
	if plan.WorkingCopy && plan.Profile != conformance.Development && !plan.Preflight {
		return plan, fmt.Errorf("hosted qualification requires a clean checkout")
	}
	if plan.Preflight {
		plan.Proposal, err = conformanceProposal(ctx, root)
		if err != nil {
			return plan, err
		}
	}
	plan.DaemonVersion, err = readFerretdVersion(root)
	if err != nil {
		return plan, err
	}
	plan.NoChanges = len(editors) == 0 && plan.Profile == conformance.PullRequest
	platforms := qualificationHosts()
	local := plan.Profile == conformance.Development || plan.Preflight
	if local {
		platforms = []vscodeTarget{{Platform: runtime.GOOS, Architecture: runtime.GOARCH}}
	}
	policies := make(map[string]conformance.Policy)
	for _, editor := range editors {
		adapter, _ := conformanceAdapter(editor)
		if adapter.Policy == nil {
			return plan, fmt.Errorf("missing capability declaration for %s", editor)
		}
		policies[editor] = adapter.Policy()
		for _, platform := range platforms {
			worker, err := plannedConformanceWorker(root, adapter, platform, local, plan.Selection)
			if err != nil {
				return plan, err
			}
			plan.Workers = append(plan.Workers, worker)
		}
	}
	if !local && slices.ContainsFunc(plan.Workers, func(w conformance.Worker) bool { return w.DaemonArtifact != "" }) {
		_, checksums, err := fetchFerretdChecksums(ctx, plan.DaemonVersion, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "qualification checksum prerequisite: %v\n", err)
		}
		for i := range plan.Workers {
			plan.Workers[i].DaemonDigest = checksums[plan.Workers[i].DaemonArtifact]
		}
	}
	return conformance.GeneratePlan(plan, policies, conformance.Select(""))
}

func plannedConformanceWorker(root string, adapter conformanceIntegration, host vscodeTarget, local bool, selection string) (conformance.Worker, error) {
	platform := host.Platform + "/" + host.Architecture
	profile, version, err := adapter.Profile(root)
	if err != nil {
		return conformance.Worker{}, err
	}
	if !local && adapter.HostedProfile != nil {
		profile, version = adapter.HostedProfile(platform)
	}
	worker := conformance.Worker{
		ID:     strings.Join([]string{adapter.Name, host.Platform, host.Architecture}, "-"),
		Editor: adapter.Name, EditorProfile: profile, ExpectedVersion: version,
		Platform: platform, Runner: host.Runner, NativeSuites: adapter.NativeSuites,
		JobName: adapter.JobLabel + " (" + host.Runner + ")", Enforced: adapter.Enforced, Experimental: adapter.Experimental,
	}
	if adapter.Daemonless == nil || !adapter.Daemonless(selection) {
		target, err := detectHostFerretdTarget(host.Platform, host.Architecture)
		if err != nil {
			return worker, err
		}
		worker.DaemonArtifact = target.Artifact
	}
	return worker, nil
}

func validateQualificationEditors(editors []string, profile conformance.Profile) error {
	if err := validateExtensions(editors); err != nil {
		return err
	}
	if profile == conformance.Admission && !slices.Equal(editors, productionExtensionNames()) {
		return fmt.Errorf("admission requires all production editors")
	}
	for _, editor := range editors {
		adapter, _ := conformanceAdapter(editor)
		if adapter.Experimental && (profile == conformance.Release || profile == conformance.PullRequest && len(editors) != 1) {
			return fmt.Errorf("experimental editor %s requires a dedicated PR or development plan", editor)
		}
	}
	return nil
}

func qualificationHosts() []vscodeTarget {
	// These are the native runner targets already used by both validation
	// workflows. The distribution catalog owns their current runner labels.
	var hosts []vscodeTarget
	for _, target := range vscodeTargets {
		if slices.Contains([]string{"linux-x64", "darwin-arm64", "win32-x64"}, target.FerretdTargetID) {
			hosts = append(hosts, target)
		}
	}
	return hosts
}

func printQualificationRunners() error {
	var runners []string
	for _, host := range qualificationHosts() {
		runners = append(runners, host.Runner)
	}
	return json.NewEncoder(os.Stdout).Encode(runners)
}

func qualificationRunID() string {
	if run, attempt := os.Getenv("GITHUB_RUN_ID"), os.Getenv("GITHUB_RUN_ATTEMPT"); run != "" && attempt != "" {
		return run + "-" + attempt
	}
	return ""
}

func affectedConformanceEditors(ctx context.Context, root, base string) []string {
	production := productionExtensionNames()
	if !commitHash.MatchString(base) {
		return production
	}
	paths, err := commandOutput(ctx, root, nil, "git", "diff", "--no-renames", "--name-only", "-z", base, "HEAD", "--")
	if err != nil {
		return production
	}
	selected := make(map[string]bool)
	for path := range strings.SplitSeq(paths, "\x00") {
		if path == "" || path == "AGENTS.md" || path == "REVIEW.md" || strings.HasPrefix(path, "docs/") || !strings.Contains(path, "/") && strings.HasSuffix(path, ".md") {
			continue
		}
		owner := conformanceChangeOwner(path)
		if owner == "" {
			return production
		}
		selected[owner] = true
	}
	var result []string
	for _, name := range production {
		if selected[name] {
			result = append(result, name)
		}
	}
	return result
}

func conformanceChangeOwner(path string) string {
	for _, integration := range conformanceIntegrations {
		name := integration.Name
		if strings.HasPrefix(path, "extensions/"+name+"/") ||
			path == ".github/workflows/"+name+"-validation.yml" ||
			path == ".github/workflows/release-"+name+".yml" ||
			path == "tools/editorium/"+name+".go" ||
			path == "tools/editorium/"+name+"_test.go" ||
			path == "tools/editorium/"+name+"_conformance.go" ||
			path == "tools/editorium/"+name+"_conformance_test.go" ||
			path == "tools/editorium/"+name+"_package.go" ||
			path == "tools/editorium/"+name+"_package_test.go" {
			return name
		}
	}
	return ""
}

func emitConformanceMatrices(plan conformance.Plan) error {
	for _, editor := range extensionNames() {
		var workers []conformance.Worker
		for _, worker := range plan.Workers {
			if worker.Editor == editor {
				workers = append(workers, worker)
			}
		}
		data, err := json.Marshal(struct {
			Include []conformance.Worker `json:"include"`
		}{workers})
		if err != nil {
			return err
		}
		fmt.Printf("%s=%t\nmatrix-%s=%s\n", editor, len(workers) != 0, editor, data)
	}
	return nil
}

func writeQualificationJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	return writeFileAtomic(path, data, 0o600)
}

func readQualificationPlan(path string) (conformance.Plan, error) {
	var plan conformance.Plan
	data, err := os.ReadFile(path)
	if err != nil {
		return plan, err
	}
	if err = json.Unmarshal(data, &plan); err != nil {
		return plan, err
	}
	return plan, plan.Validate()
}

func qualificationPath(path string) (string, error) {
	if path == "" {
		return "", fmt.Errorf("qualification path is required")
	}
	return filepath.Abs(path)
}

func conformanceProposal(ctx context.Context, root string) (map[string]string, error) {
	paths, err := commandOutput(ctx, root, nil, "git", "diff", "--name-only", "--no-renames", "-z", "HEAD", "--")
	if err != nil {
		return nil, err
	}
	proposal := make(map[string]string)
	for name := range strings.SplitSeq(paths, "\x00") {
		if name == "" {
			continue
		}
		blob, err := gitOutput(ctx, root, "hash-object", "--path="+name, "--", name)
		if err != nil {
			return nil, err
		}
		proposal[name] = blob
	}
	if len(proposal) == 0 {
		return nil, nil
	}
	return proposal, nil
}

func validateConformancePlanInputs(ctx context.Context, root string, plan conformance.Plan) error {
	revision, err := gitOutput(ctx, root, "rev-parse", "HEAD")
	if err != nil {
		return err
	}
	protocol, err := gitOutput(ctx, root, "rev-parse", "HEAD:shared/proto")
	if err != nil {
		return err
	}
	version, err := readFerretdVersion(root)
	if err != nil {
		return err
	}
	if revision != plan.Revision || protocol != plan.Protocol || version != plan.DaemonVersion {
		return fmt.Errorf("qualification checkout or pinned inputs differ from plan for %s", plan.Revision)
	}
	if run := qualificationRunID(); run != "" && run != plan.Run {
		return fmt.Errorf("workflow attempt %q differs from plan %q", run, plan.Run)
	}
	if plan.Preflight {
		proposal, err := conformanceProposal(ctx, root)
		if err != nil {
			return err
		}
		if !reflect.DeepEqual(proposal, plan.Proposal) {
			return fmt.Errorf("release manifests changed since qualification was planned")
		}
	} else if plan.Profile != conformance.Development {
		status, err := gitOutput(ctx, root, "status", "--porcelain", "--untracked-files=normal")
		if err != nil || status != "" {
			return fmt.Errorf("hosted qualification requires the exact clean checkout for %s", plan.Revision)
		}
	}
	if err := validateQualificationEditors(plan.Editors, plan.Profile); err != nil {
		return err
	}
	policies := make(map[string]conformance.Policy)
	local := plan.Profile == conformance.Development || plan.Preflight
	hosts := qualificationHosts()
	if local {
		hosts = []vscodeTarget{{Platform: runtime.GOOS, Architecture: runtime.GOARCH}}
	}
	for _, editor := range plan.Editors {
		adapter, _ := conformanceAdapter(editor)
		if adapter.Policy == nil {
			return fmt.Errorf("missing capability declaration for %s", editor)
		}
		policies[editor] = adapter.Policy()
		for _, host := range hosts {
			expected, err := plannedConformanceWorker(root, adapter, host, local, plan.Selection)
			if err != nil {
				return err
			}
			worker, ok := plan.Worker(expected.ID)
			if expected.DaemonArtifact != "" {
				expected.DaemonDigest = worker.DaemonDigest
			}
			if !ok || !reflect.DeepEqual(worker, expected) {
				return fmt.Errorf("qualification plan does not match expected worker %s", expected.ID)
			}
		}
	}
	if len(plan.Workers) != len(policies)*len(hosts) {
		return fmt.Errorf("qualification plan includes an unexpected worker")
	}
	originalCells := plan.Cells
	plan.Cells = nil
	regenerated, err := conformance.GeneratePlan(plan, policies, conformance.Select(""))
	if err != nil {
		return err
	}
	if !reflect.DeepEqual(regenerated.Cells, originalCells) || !reflect.DeepEqual(regenerated.Contracts, plan.Contracts) {
		return fmt.Errorf("qualification manifest cells differ from the registered policy")
	}
	return nil
}
