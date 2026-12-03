package conformance

import (
	"fmt"
	"slices"
	"strings"
)

const SchemaVersion = 2

type Profile string

const (
	Development Profile = "development"
	PullRequest Profile = "pr"
	Release     Profile = "release"
)

type Outcome string

const (
	Passed         Outcome = "passed"
	Failed         Outcome = "failed"
	Unsupported    Outcome = "unsupported"
	NotImplemented Outcome = "not implemented"
	Blocked        Outcome = "blocked"
	NotExecuted    Outcome = "not executed"
)

type Worker struct {
	ID, Editor, EditorProfile, ExpectedVersion, Platform, Runner string
	JobName, DaemonArtifact, DaemonDigest                        string
	Enforced                                                     bool
}

type Cell struct {
	Worker, Case, Contract string
	Requirement            Requirement
	Execute                bool
	Outcome                Outcome    `json:",omitempty"`
	Reason                 string     `json:",omitempty"`
	Exception              *Exception `json:",omitempty"`
}

type Plan struct {
	Proposal                                          map[string]string `json:",omitempty"`
	SchemaVersion                                     int
	Run, Revision, Protocol, DaemonVersion, Selection string
	Profile                                           Profile
	Preflight, WorkingCopy, NoChanges                 bool
	RequiredOnly                                      bool `json:",omitempty"`
	Workers                                           []Worker
	Cells                                             []Cell
}

func GeneratePlan(plan Plan, policies map[string]Policy, cases []Case) (Plan, error) {
	plan.SchemaVersion = SchemaVersion
	for _, worker := range plan.Workers {
		policy, ok := policies[worker.Editor]
		if !ok {
			return plan, fmt.Errorf("missing policy for %s", worker.Editor)
		}
		if err := ValidatePolicy(cases, policy); err != nil {
			return plan, fmt.Errorf("%s: %w", worker.Editor, err)
		}
		exceptions := make(map[string]Exception)
		for _, exception := range policy.Exceptions {
			if exception.Editor != worker.Editor || exception.Platform != worker.Platform || exception.Version != worker.EditorProfile {
				continue
			}
			if exceptions[exception.Contract].Contract != "" || exception.Reason == "" || exception.Evidence == "" || exception.Reconsider == "" {
				return plan, fmt.Errorf("invalid or duplicate exception for %s on %s", exception.Contract, worker.ID)
			}
			exceptions[exception.Contract] = exception
		}
		for _, scenario := range cases {
			requirement := scenarioRequirement(scenario, policy)
			cell := Cell{Worker: worker.ID, Case: scenario.ID, Requirement: requirement}
			switch requirement {
			case Inapplicable, EditorSpecific:
				cell.Outcome, cell.Reason = Unsupported, "central capability policy"
			case Planned:
				cell.Outcome, cell.Reason = NotImplemented, "product capability planned in central policy"
			default:
				cell.Execute = selectedCase(plan.Selection, scenario.ID) && (requirement == Required || plan.Profile == Development && !plan.RequiredOnly)
				if !cell.Execute {
					cell.Outcome, cell.Reason = NotExecuted, "outside the selected profile or case filter"
				}
			}
			plan.Cells = append(plan.Cells, cell)
		}
		for _, behavior := range Behaviors() {
			requirement := policy.Requirement(behavior.ID)
			if behavior.Gap == "" && requirement != Planned {
				continue
			}
			if slices.ContainsFunc(cases, func(c Case) bool {
				status := scenarioRequirement(c, policy)
				return (status == Required || status == Optional) && slices.ContainsFunc(c.Coverage(), func(v Coverage) bool {
					return v.Contract == behavior.ID && len(v.Aspects) != 0
				})
			}) && requirement != Planned {
				continue
			}
			cell := Cell{Worker: worker.ID, Contract: behavior.ID, Requirement: requirement, Outcome: NotImplemented, Reason: behavior.Gap}
			switch requirement {
			case Inapplicable, EditorSpecific:
				cell.Outcome, cell.Reason = Unsupported, "central capability policy"
			case Planned:
				cell.Reason = "product capability planned in central policy"
			}
			if exception, ok := exceptions[behavior.ID]; ok {
				if cell.Outcome != NotImplemented || requirement != Required || behavior.Gap == "" {
					return plan, fmt.Errorf("exception for %s does not describe a required shared gap", behavior.ID)
				}
				cell.Exception = &exception
				delete(exceptions, behavior.ID)
			}
			plan.Cells = append(plan.Cells, cell)
		}
		if len(exceptions) != 0 {
			return plan, fmt.Errorf("%s has an exception for an unknown or now-covered contract", worker.ID)
		}
	}
	return plan, plan.Validate()
}

func (p Plan) Validate() error {
	if p.SchemaVersion != SchemaVersion || p.Run == "" || p.Revision == "" || p.DaemonVersion == "" || p.Protocol == "" {
		return fmt.Errorf("invalid qualification manifest identity")
	}
	switch p.Profile {
	case Development, PullRequest, Release:
	default:
		return fmt.Errorf("unknown qualification profile %q", p.Profile)
	}
	if p.Selection != "" && p.Profile != Development || p.Preflight && p.Profile != Release || p.WorkingCopy && !p.Preflight && p.Profile != Development {
		return fmt.Errorf("invalid filter, preflight or working-copy setting for %s", p.Profile)
	}
	if p.RequiredOnly && (p.Profile != Development || p.Selection != "") {
		return fmt.Errorf("required-only development must use the full local scope")
	}
	if p.NoChanges {
		if p.Profile != PullRequest || len(p.Workers) != 0 || len(p.Cells) != 0 {
			return fmt.Errorf("invalid no-changes manifest")
		}
		return nil
	}
	if len(p.Workers) == 0 || len(p.Cells) == 0 {
		return fmt.Errorf("qualification manifest has no work")
	}
	workers := make(map[string]Worker)
	for _, worker := range p.Workers {
		if worker.ID == "" || worker.Editor == "" || worker.Platform == "" || worker.EditorProfile == "" || worker.DaemonArtifact == "" || workers[worker.ID].ID != "" {
			return fmt.Errorf("invalid or duplicate worker %q", worker.ID)
		}
		workers[worker.ID] = worker
	}
	seen := make(map[[3]string]bool)
	executable := 0
	for _, cell := range p.Cells {
		key := [3]string{cell.Worker, cell.Case, cell.Contract}
		if workers[cell.Worker].ID == "" || (cell.Case == "") == (cell.Contract == "") || !validRequirement(cell.Requirement) || seen[key] {
			return fmt.Errorf("invalid or duplicate cell %v", key)
		}
		if cell.Execute {
			if cell.Case == "" || cell.Outcome != "" || (cell.Requirement != Required && cell.Requirement != Optional) {
				return fmt.Errorf("invalid execution cell %v", key)
			}
			executable++
		}
		seen[key] = true
	}
	if executable == 0 {
		return fmt.Errorf("no applicable conformance cases in the selected scope")
	}
	return nil
}

func (p Plan) Worker(id string) (Worker, bool) {
	for _, worker := range p.Workers {
		if worker.ID == id {
			return worker, true
		}
	}
	return Worker{}, false
}

func selectedCase(filter, scenario string) bool {
	return filter == "" || scenario == filter || strings.HasPrefix(scenario, filter+".")
}
