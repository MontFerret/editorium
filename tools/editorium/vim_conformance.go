package main

import (
	"context"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func vimConformancePolicy() conformance.Policy {
	return conformance.Policy{Default: conformance.Required, NativeInspectionCancellation: true, CatalogRetry: true}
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
