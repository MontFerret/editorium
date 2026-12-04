package main

import (
	"context"
	"strings"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func vimConformancePolicy() conformance.Policy {
	policy := conformance.Policy{
		Default: conformance.Inapplicable, DefaultReason: "The Vim foundation provides static language support",
		Requirements: map[string]conformance.Requirement{"language.file-recognition": conformance.Required},
	}
	for _, behavior := range conformance.Behaviors() {
		if !strings.HasPrefix(behavior.ID, "language.") {
			policy.Requirements[behavior.ID] = conformance.Planned
		}
	}
	return policy
}

func vimHostedProfile(platform string) (profile, version string) {
	switch platform {
	case "linux/amd64":
		return "Vim 9.0.0000 (minimum)", "9000000"
	case "windows/amd64":
		return "Vim 9.2.1470 (upstream x64)", "9021470"
	default:
		return "Vim 9.x (system console)", ""
	}
}

func vimConformanceHost(ctx context.Context, root, temporary string, _ ferretdTarget, _ acquiredFerretd) (conformance.Host, error) {
	if _, err := probeVim(ctx, root, temporary, true); err != nil {
		return conformance.Host{}, err
	}
	// The shared runner owns the driver's process tree and graceful shutdown.
	command, err := vimCommand(context.Background(), root, temporary, "driver", "EDITORIUM_VIM_RUNTIME="+vimRoot(root))
	return conformance.Host{Command: command}, err
}
