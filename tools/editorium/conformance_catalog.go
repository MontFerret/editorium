package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

type conformanceIntegration struct {
	NativeSuites  []string
	Test          func(context.Context, string, []string, func(acquiredFerretd) error) error
	JobLabel      string
	Policy        func() conformance.Policy
	Name          string
	Profile       func(string) (string, string, error)
	HostedProfile func(string) (string, string)
	Native        func(context.Context, string, string) error
	Prepare       func(context.Context, string) error
	Host          func(context.Context, string, string, ferretdTarget, acquiredFerretd) (conformance.Host, error)
	Enforced      bool
	Experimental  bool
	Daemonless    func(string) bool
}

var conformanceIntegrations = []conformanceIntegration{
	{
		Name:         "jetbrains",
		Test:         testJetBrainsCandidate,
		NativeSuites: []string{"test/*.xml", "ferretdIntegrationTest/*.xml"},
		Native:       runJetBrainsOperation,
		JobLabel:     "Test",
		Policy: func() conformance.Policy {
			return commonConformancePolicy("jetbrains", "2026.2.0.1@IU-262.8665.337",
				junitTest("test", "org.ferretlang.jetbrains.daemon.FerretdRuntimeDiscoveryTest", "failedReplacementDiscoveryRetriesOnTheSameDaemonAndUnblocksLaunchOnlyOnSuccess"),
				junitTest("ferretdIntegrationTest", "org.ferretlang.jetbrains.integration.FerretCollectionInspectionIntegrationTest", "cancellingHeldAndQueuedPagesSkipsTheirWireReads"))
		},
		Profile: jetbrainsConformanceProfile,
		Host:    jetbrainsConformanceHost,
		Prepare: prepareJetBrainsConformance,
	},
	{
		Name:         "vscode",
		Test:         testVSCodeCandidate,
		NativeSuites: []string{"unit.json", "integration.json"},
		Native:       runVSCodeOperation,
		JobLabel:     "Test VS Code",
		Policy: func() conformance.Policy {
			return commonConformancePolicy("vscode", "1.95.0@912bb683695358a54ae0c670461738984cbb5b95",
				conformance.NativeTest{Report: "unit.json", Suite: "window runtime catalog", Name: "reports discovery failures to Run and preserves live replacement on retry"},
				conformance.NativeTest{Report: "unit.json", Suite: "owned Ferret debug adapter", Name: "preserves inspection capabilities, page identities, virtual metadata and targeted cancellation"})
		},
		Profile: vscodeConformanceProfile,
		Prepare: func(ctx context.Context, root string) error {
			return runVSCodeScript(ctx, vscodePackageRoot(root), nil, "compile")
		},
		Host: func(_ context.Context, root, temporary string, _ ferretdTarget, daemon acquiredFerretd) (conformance.Host, error) {
			return conformance.Host{Command: vscodeConformanceCommand(root), Daemon: daemon.BinaryPath,
				LogDirectory: filepath.Join(temporary, "vscode-profile", "user-data", "logs")}, nil
		},
	},
	{
		Name: "vim", Experimental: true,
		Daemonless: func(selection string) bool { return selection == "language.file-recognition" },
		Test:       testVim, NativeSuites: []string{"vim.xml"}, Native: runVimOperation,
		JobLabel: "Test Vim", Policy: vimConformancePolicy,
		Profile:       func(string) (string, string, error) { return "Vim 9.x", "", nil },
		HostedProfile: vimHostedProfile, Host: vimConformanceHost, Prepare: prepareVimConformance,
	},
}

func conformanceAdapter(editor string) (conformanceIntegration, bool) {
	for _, integration := range conformanceIntegrations {
		if integration.Name == editor {
			return integration, true
		}
	}
	return conformanceIntegration{}, false
}

func vscodeConformanceProfile(root string) (string, string, error) {
	path := filepath.Join(vscodePackageRoot(root), "test", "vscode-distributions.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return "", "", err
	}
	var pin struct{ Version, Commit string }
	if err := json.Unmarshal(data, &pin); err != nil {
		return "", "", err
	}
	return pin.Version + "@" + pin.Commit, pin.Version, nil
}

var jetbrainsTestIDE = regexp.MustCompile(`(?m)^\s*intellijIdea\("([^"]+)"\)\s*$`)

func jetbrainsConformanceProfile(root string) (string, string, error) {
	data, err := os.ReadFile(filepath.Join(jetbrainsPackageRoot(root), "build.gradle.kts"))
	if err != nil {
		return "", "", err
	}
	pins := jetbrainsTestIDE.FindAllSubmatch(data, -1)
	if len(pins) != 1 {
		return "", "", fmt.Errorf("JetBrains Gradle dependencies must pin one test IDE")
	}
	build, err := jetbrainsProperty(root, "testIdeBuild")
	if err != nil {
		return "", "", err
	}
	return string(pins[0][1]) + "@" + build, build, nil
}

func commonConformancePolicy(editor, exceptionVersion string, retry, cancel conformance.NativeTest) conformance.Policy {
	policy := conformance.Policy{
		Default: conformance.Required,
		Requirements: map[string]conformance.Requirement{
			"language.signature":        conformance.Optional,
			"language.document-symbols": conformance.Optional,
		},
	}
	for _, platform := range []string{"linux/amd64", "darwin/arm64", "windows/amd64"} {
		policy.Exceptions = append(policy.Exceptions,
			conformance.Exception{
				Contract: "runtime.retry", Test: retry, Editor: editor, Version: exceptionVersion, Platform: platform,
				Reason:     "The live daemon serves an in-memory startup catalog",
				Evidence:   "Behavioral inventory runtime.retry and its two native discovery retry tests",
				Reconsider: "a deterministic recoverable discovery failure can be observed on the same live replacement",
			},
			conformance.Exception{
				Contract: "debugger.cancel-inspection", Test: cancel, Editor: editor, Version: exceptionVersion, Platform: platform,
				Reason:     "The native editors differ in cancellation of an outstanding Variables request",
				Evidence:   "Architecture guide December 2 cancellation gap and the targeted native cancellation regressions",
				Reconsider: "an outstanding read can be interrupted and continued session usability observed in both native drivers",
			},
		)
	}
	return policy
}

func junitTest(task, class, name string) conformance.NativeTest {
	return conformance.NativeTest{Report: task + "/TEST-" + class + ".xml", Suite: class, Name: name}
}
