package main

import (
	"os/exec"
)

func vscodeConformanceCommand(root string) *exec.Cmd {
	dir := vscodePackageRoot(root)
	cmd := exec.Command("node", "node_modules/@vscode/test-cli/out/bin.mjs", "--label", "conformance", "--fail-zero", "--forbid-pending")
	cmd.Dir = dir
	return cmd
}
