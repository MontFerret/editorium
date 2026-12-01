//go:build conformance

package main

import (
	"context"
	"os/exec"
)

func vscodeConformanceCommand(ctx context.Context, root string) (*exec.Cmd, error) {
	dir := vscodePackageRoot(root)
	if err := runVSCodeScript(ctx, dir, nil, "compile"); err != nil {
		return nil, err
	}
	cmd := exec.Command("node", "node_modules/@vscode/test-cli/out/bin.mjs", "--label", "conformance", "--fail-zero", "--forbid-pending")
	cmd.Dir = dir
	return cmd, nil
}
