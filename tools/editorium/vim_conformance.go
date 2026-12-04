package main

import (
	"context"
	"strings"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func vimConformancePolicy() conformance.Policy {
	policy := conformance.Policy{
		Default: conformance.Inapplicable, DefaultReason: "Vim provides Ferret language support and program execution",
		Requirements: make(map[string]conformance.Requirement),
		RunOnly:      true,
	}
	for _, behavior := range conformance.Behaviors() {
		switch {
		case strings.HasPrefix(behavior.ID, "debugger."):
			policy.Requirements[behavior.ID] = conformance.Planned
		case strings.HasPrefix(behavior.ID, "language."), strings.HasPrefix(behavior.ID, "runtime."), strings.HasPrefix(behavior.ID, "execution."):
			policy.Requirements[behavior.ID] = conformance.Required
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

func vimConformanceHost(ctx context.Context, root, temporary string, _ ferretdTarget, daemon acquiredFerretd) (conformance.Host, error) {
	if _, err := probeVim(ctx, root, temporary, true); err != nil {
		return conformance.Host{}, err
	}
	// The shared runner owns the driver's process tree and graceful shutdown.
	command, err := vimCommand(context.Background(), root, temporary, "driver",
		"EDITORIUM_VIM_RUNTIME="+vimRoot(root), "EDITORIUM_VIM_BUILT="+vimDevelopmentBridge(root),
		"EDITORIUM_VIM_CATALOG_PROXY="+vimCatalogProxy(root), "EDITORIUM_VIM_PROXY_DAEMON="+daemon.BinaryPath)
	return conformance.Host{Command: command, Daemon: daemon.BinaryPath}, err
}
