package conformance

import (
	"fmt"
	"io/fs"
	"slices"
	"strings"
)

type Requirement string

const (
	Required       Requirement = "required"
	Optional       Requirement = "optional"
	EditorSpecific Requirement = "editor-specific"
	Inapplicable   Requirement = "unsupported"
	Planned        Requirement = "not implemented"
)

// Behavior lists the shared observations needed to cover an inventory contract.
type Behavior struct {
	ID             string
	Aspects        []string
	NativeOnly     []string          `json:",omitempty"`
	NativeEvidence map[string]string `json:",omitempty"`
	Gap            string            `json:",omitempty"`
}

type Coverage struct {
	Contract string
	Aspects  []string
}

type NativeTest struct {
	Report, Suite, Name string
}

type Exception struct {
	Test                                                              NativeTest
	Contract, Editor, Version, Platform, Reason, Evidence, Reconsider string
}

type Policy struct {
	Default                      Requirement
	DefaultReason                string
	Reasons                      map[string]string
	Requirements                 map[string]Requirement
	Exceptions                   []Exception
	RunOnly                      bool
	CatalogRetry                 bool
	NativeInspectionCancellation bool
}

const inventory = "docs/architecture/conformance-testing.md"

func Behaviors() []Behavior {
	var behaviors []Behavior
	for _, line := range strings.Split(behaviorInventory, "\n") {
		id, aspects, ok := strings.Cut(line, "|")
		if !ok {
			continue
		}
		behavior := Behavior{ID: id, Aspects: strings.Split(aspects, "; ")}
		switch id {
		case "runtime.retry":
			behavior.Gap = "The production editor path has no qualified recoverable discovery fault against the live pinned daemon"
			behavior.NativeEvidence = map[string]string{
				"vscode":    "extensions/vscode/src/test/runtime-coordinator.test.ts (live-generation retry)",
				"jetbrains": "extensions/jetbrains/src/test/kotlin/org/ferretlang/jetbrains/daemon/FerretdRuntimeDiscoveryTest.kt (same-daemon retry)",
			}
		case "debugger.cancel-inspection":
			behavior.Gap = "Native Step Over did not interrupt the held Variables request on VS Code in the recorded probe"
			behavior.NativeEvidence = map[string]string{
				"vscode":    "Targeted cancel forwarding ([v-cancel-page] in " + inventory + ")",
				"jetbrains": "Held and queued page cancellation ([j-cancel-page] in " + inventory + ")",
			}
		}
		switch id {
		case "language.highlighting":
			behavior.NativeOnly = []string{"TextMate fallback and theme rendering"}
		case "language.format":
			behavior.NativeOnly = []string{"format on save and formatter routing"}
		case "execution.result":
			behavior.NativeOnly = []string{"absent output when a runtime does not deliver a value"}
		case "execution.isolation":
			behavior.NativeOnly = []string{"same-file admission"}
		case "runtime.configure":
			behavior.NativeOnly = []string{"settings persistence and editor-specific controls"}
		case "runtime.reconnect":
			behavior.NativeOnly = []string{"Debug application loss and replacement (also exercised under debugger.suspended-host-loss)"}
		}
		behaviors = append(behaviors, behavior)
	}
	return behaviors
}

const behaviorInventory = `
language.file-recognition|Ferret classification and unrelated-file isolation
language.highlighting|semantic token distinctions
language.diagnostics|syntax span, replacement, clearing and document isolation
language.completion|native suggestions and acceptance in an unsaved buffer
language.hover|standard and declared symbol information
language.definition|same-document native source navigation
language.signature|native call-site signature help
language.document-symbols|native document outline
language.format|saved and dirty formatting, idempotence and sibling isolation
language.document-sync|saved and unsaved document versions, edit ranges and reopen
language.lifecycle|lazy analysis, restart, process loss and recovery
execution.local|saved and edited local Run
execution.wire|hosted Run, binding and release
execution.bindings|typed JSON bindings on local and hosted Run
execution.working-directory|workspace source resolution and runtime file root
execution.result|typed and null output
execution.compile-failure|source diagnostic and hosted binding release
execution.runtime-failure|failed Run and diagnostic
execution.cancel|startup cancellation; active cancellation
execution.isolation|Run and Debug isolation; sibling Run isolation
runtime.configure|first-use configuration and pending transition
runtime.discover|native catalog and unresolved selection
runtime.select-default|local and hosted defaults for Run; local and hosted defaults for Debug
runtime.select-named|exact names under a different default
runtime.config-change|path change with active work; same-path edit with active work; same-path edit with idle daemon
runtime.reload|adoption after release; malformed replacement and repair
runtime.retry|discovery retry on the same live replacement
runtime.unavailable|offline selection, rejection and recovery
runtime.reconnect|application loss and replacement without Run replay
debugger.lifecycle|explicit Stop and adapter cleanup; normal completion
debugger.breakpoint|verified breakpoint and stop; relocated breakpoint
debugger.frames|reported frame position; native frame selection and source navigation
debugger.locals|local value; typed and shadowed locals
debugger.parameters|named bound parameters
debugger.evaluate|selected-frame evaluation and recovery
debugger.watch|watch registration, expansion, refresh and removal
debugger.control|step over, into, out and continue
debugger.nested|actual children and nested leaf
debugger.collection-kinds|named, indexed, mixed and unreadable views
debugger.lazy-pages|bounded Wire pages and provider reads; bounded local pages
debugger.unknown-size|exact traversal with an unknown count
debugger.stale-inspection|late reply isolation across stops
debugger.cancel-inspection|native cancellation during an outstanding read
debugger.suspended-host-loss|passive host loss, adapter exit and deliberate recovery
`

func (p Policy) Requirement(contract string) Requirement {
	if requirement, ok := p.Requirements[contract]; ok {
		return requirement
	}
	return p.Default
}

func (c Case) Coverage() []Coverage {
	var coverage []Coverage
	for _, behavior := range Behaviors() {
		if !slices.Contains(c.contracts, behavior.ID) {
			continue
		}
		observations, explicit := c.observations[behavior.ID]
		var aspects []string
		if !explicit && len(behavior.Aspects) == 1 {
			aspects = behavior.Aspects
		}
		for _, index := range observations {
			if index >= 0 && index < len(behavior.Aspects) {
				aspects = append(aspects, behavior.Aspects[index])
			}
		}
		coverage = append(coverage, Coverage{behavior.ID, aspects})
	}
	return coverage
}

func ValidatePolicy(cases []Case, policy Policy) error {
	known := make(map[string]Behavior)
	for _, behavior := range Behaviors() {
		known[behavior.ID] = behavior
	}
	if !validRequirement(policy.Default) {
		return fmt.Errorf("invalid default requirement %q", policy.Default)
	}
	for contract, requirement := range policy.Requirements {
		if _, ok := known[contract]; !ok || !validRequirement(requirement) {
			return fmt.Errorf("invalid requirement for contract %q: %q", contract, requirement)
		}
	}
	for _, behavior := range Behaviors() {
		if requirement := policy.Requirement(behavior.ID); requirement == Inapplicable || requirement == EditorSpecific {
			if policy.unsupportedReason(behavior.ID) == "" {
				return fmt.Errorf("unsupported contract %s needs a rationale", behavior.ID)
			}
		}
	}
	for _, exception := range policy.Exceptions {
		if !fs.ValidPath(exception.Test.Report) || (!strings.HasSuffix(exception.Test.Report, ".xml") && !strings.HasSuffix(exception.Test.Report, ".json")) || exception.Test.Suite == "" || exception.Test.Name == "" {
			return fmt.Errorf("gap %s needs an exact native report, suite and test", exception.Contract)
		}
	}
	covered := make(map[string]map[string]bool)
	seen := make(map[string]bool)
	for _, scenario := range cases {
		if scenario.ID == "" || seen[scenario.ID] || len(scenario.contracts) == 0 {
			return fmt.Errorf("invalid or duplicate scenario %q", scenario.ID)
		}
		seen[scenario.ID] = true
		for _, contract := range scenario.contracts {
			behavior, ok := known[contract]
			if !ok {
				return fmt.Errorf("scenario %s names unknown contract %s", scenario.ID, contract)
			}
			aspects, explicit := scenario.observations[contract]
			if len(behavior.Aspects) > 1 && !explicit {
				return fmt.Errorf("scenario %s must declare the aspects of %s", scenario.ID, contract)
			}
			for _, index := range aspects {
				if index < 0 || index >= len(behavior.Aspects) {
					return fmt.Errorf("scenario %s names an unknown aspect of %s", scenario.ID, contract)
				}
			}
		}
		for contract := range scenario.observations {
			if !slices.Contains(scenario.contracts, contract) {
				return fmt.Errorf("scenario %s observes undeclared contract %s", scenario.ID, contract)
			}
		}
		if scenarioRequirement(scenario, policy) != Required {
			continue
		}
		for _, observation := range scenario.Coverage() {
			if covered[observation.Contract] == nil {
				covered[observation.Contract] = make(map[string]bool)
			}
			for _, aspect := range observation.Aspects {
				covered[observation.Contract][aspect] = true
			}
		}
	}
	for _, behavior := range Behaviors() {
		if policy.Requirement(behavior.ID) != Required || behavior.Gap != "" {
			continue
		}
		for i, aspect := range behavior.Aspects {
			if policy.RunOnly && (behavior.ID == "execution.isolation" && i == 0 ||
				behavior.ID == "runtime.select-default" && i == 1) {
				continue
			}
			if !covered[behavior.ID][aspect] {
				return fmt.Errorf("required contract %s lacks shared coverage for %s", behavior.ID, aspect)
			}
		}
	}
	return nil
}

func (p Policy) unsupportedReason(contract string) string {
	if _, explicit := p.Requirements[contract]; explicit {
		return strings.TrimSpace(p.Reasons[contract])
	}
	return strings.TrimSpace(p.DefaultReason)
}

func validRequirement(requirement Requirement) bool {
	switch requirement {
	case Required, Optional, EditorSpecific, Inapplicable, Planned:
		return true
	}
	return false
}

// A scenario is executable only when every one of its prerequisite contracts is
// applicable. ValidatePolicy checks required aspects across runnable scenarios.
func scenarioRequirement(scenario Case, policy Policy) Requirement {
	if scenarioInapplicableReason(scenario, policy) != "" {
		return Inapplicable
	}
	requirement := Optional
	var unavailable Requirement
	for _, contract := range scenario.contracts {
		switch status := policy.Requirement(contract); status {
		case Required:
			requirement = Required
		case Planned:
			unavailable = Planned
		case Inapplicable, EditorSpecific:
			if unavailable == "" {
				unavailable = status
			}
		}
	}
	if unavailable == "" {
		return requirement
	}
	return unavailable
}

func scenarioInapplicableReason(scenario Case, policy Policy) string {
	switch {
	case scenario.ID == "runtime.retry" && (policy.CatalogRetry || policy.RunOnly):
		return ""
	case scenario.ID == "debugger.cancel-inspection" && !policy.NativeInspectionCancellation:
		return "native inspection cancellation is covered by the existing editor qualification policy"
	case scenario.runCoverage == runAndDebugCoverage && policy.RunOnly:
		return "scenario requires debugger support"
	case scenario.runCoverage == runOnlyCoverage && !policy.RunOnly:
		return "this scenario exercises the Run-only adapter"
	default:
		return ""
	}
}

func (c Case) NeedsWire() bool { return c.wire || c.runtime != nil }
