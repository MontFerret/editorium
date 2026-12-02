//go:build conformance

package main

import (
	"os"
	"strings"
	"testing"
)

func TestEditorConformance(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	editors := extensionNames()
	if selection := os.Getenv("EDITORIUM_TEST_EDITORS"); selection != "" {
		editors = strings.Split(selection, ",")
	}
	if err := runLocalConformance(t.Context(), root, editors, os.Getenv("CASE"), false); err != nil {
		t.Fatal(err)
	}
}
