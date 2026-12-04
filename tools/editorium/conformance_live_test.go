//go:build conformance

package main

import (
	"os"
	"strings"
	"testing"

	"github.com/MontFerret/editorium/tools/editorium/internal/conformance"
)

func TestEditorConformance(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	editors := productionExtensionNames()
	if selection := os.Getenv("EDITORIUM_TEST_EDITORS"); selection != "" {
		editors = strings.Split(selection, ",")
	}
	if err := runLocalConformance(t.Context(), root, editors, conformance.Plan{Profile: conformance.Development, Selection: os.Getenv("CASE")}); err != nil {
		t.Fatal(err)
	}
}
