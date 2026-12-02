package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestInstalledVSIXEvidenceIsTiedToExactPublishedBytes(t *testing.T) {
	root := editoriumTestRepositoryRoot(t)
	stage := t.TempDir()
	target := vscodeTarget{ID: "linux-x64"}
	archive := filepath.Join(stage, vsixFilename("1.2.3", target))
	evidence := filepath.Join(stage, "installed.json")
	if err := os.WriteFile(archive, []byte("tested package"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := recordInstalledVSIX(t.Context(), root, target.ID, archive, evidence, func() error { return nil }); err != nil {
		t.Fatal(err)
	}
	if err := checkInstalledReleaseVSIX(root, stage, evidence, "1.2.3"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(archive, []byte("different package"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := checkInstalledReleaseVSIX(root, stage, evidence, "1.2.3"); err == nil {
		t.Fatal("publication accepted an archive with a different digest")
	}
}
