package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func runConformanceSuite(ctx context.Context, root string, editors []string) error {
	if os.Getenv("SUITE") != "conformance" {
		return fmt.Errorf("unknown test suite %q (CASE requires SUITE=conformance)", os.Getenv("SUITE"))
	}
	if !conformance.Matches(os.Getenv("CASE")) {
		return fmt.Errorf("no conformance case matches %q", os.Getenv("CASE"))
	}
	return runCommand(ctx, filepath.Join(root, "tools", "editorium"), []string{"EDITORIUM_TEST_EDITORS=" + strings.Join(editors, ",")}, "go", "test", "-tags=conformance", "-count=1", "-timeout=30m", "-v", "-run", "^TestEditorConformance$", ".")
}
