package main

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"
)

func TestGradleDaemonGroupsRejectsInvalidPIDAndKeepsOwnedGroup(t *testing.T) {
	registry := fstest.MapFS{
		"9.7.1/daemon-4294967296.out.log": {},
		"9.7.1/daemon-77.out.log":         {},
		"9.7.1/daemon-99.out.log":         {Mode: fs.ModeSymlink},
		"9.7.1/registry.bin.lock":         {},
	}
	groups, err := gradleDaemonGroups(registry)
	if err == nil || !strings.Contains(err.Error(), "4294967296") || len(groups) != 1 || groups[0] != 77 {
		t.Fatalf("unexpected Gradle group evidence %v: %v", groups, err)
	}
}
