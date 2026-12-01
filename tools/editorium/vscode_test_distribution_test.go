package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPinnedVSCodeTestArchives(t *testing.T) {
	root, err := repositoryRoot()
	if err != nil {
		t.Fatal(err)
	}
	for _, target := range []string{"linux-x64", "darwin-arm64", "win32-x64"} {
		if _, err := selectVSCodeTestArchive(t.Context(), root, "pinned", target, nil); err != nil {
			t.Errorf("pinned %s: %v", target, err)
		}
	}
}

func TestVSCodeArchiveIsVerifiedOnEveryUse(t *testing.T) {
	directory := t.TempDir()
	contents := testTarGzip(t, map[string][]byte{"nested/code": []byte("executable")})
	archive := vscodeTestArchive{
		URL:    "https://example.test/archive",
		SHA256: fmt.Sprintf("%x", sha256.Sum256(contents)),
	}
	attempts := 0
	client := doerFunc(func(*http.Request) (*http.Response, error) {
		attempts++
		return testResponse(200, contents), nil
	})

	for range 2 {
		path, err := acquireVSCodeTestArchive(t.Context(), directory, archive, client)
		if err != nil {
			t.Fatal(err)
		}
		executable, err := stageVSCodeTestArchive(t.Context(), directory, path, "nested/code")
		if err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(executable)
		if err != nil || !bytes.Equal(got, []byte("executable")) {
			t.Fatalf("staged executable = %q, %v", got, err)
		}
	}
	writeTestFile(t, vscodeTestArchivePath(directory, archive), []byte("corrupt archive"), 0o644)
	if _, err := acquireVSCodeTestArchive(t.Context(), directory, archive, client); err == nil || !strings.Contains(err.Error(), "checksum mismatch") {
		t.Fatalf("corrupt archive error = %v", err)
	}
	if attempts != 1 || regularFile(vscodeTestArchivePath(directory, archive)) {
		t.Fatalf("archive downloads = %d, corrupt download still exists = %t", attempts, regularFile(vscodeTestArchivePath(directory, archive)))
	}
}

func TestReleaseRefreshReplacesCachedFerretdManifests(t *testing.T) {
	root := pinnedTestRoot(t)
	_, contents := jetbrainsReleaseFixtures(t)
	for _, target := range ferretdTargets {
		writeTestFile(t, filepath.Join(root, ".dist", "ferretd", "2.0.0-alpha.2", target.ID, checksumAsset), []byte("stale"), 0o644)
	}
	attempts := 0
	client := doerFunc(func(request *http.Request) (*http.Response, error) {
		attempts++
		if !strings.HasSuffix(request.URL.Path, "/"+checksumAsset) {
			t.Fatalf("unexpected request %s", request.URL)
		}
		return testResponse(200, contents), nil
	})
	if err := refreshFerretdChecksums(t.Context(), root, client); err != nil {
		t.Fatal(err)
	}
	for _, target := range ferretdTargets {
		got, err := os.ReadFile(filepath.Join(root, ".dist", "ferretd", "2.0.0-alpha.2", target.ID, checksumAsset))
		if err != nil || !bytes.Equal(got, contents) {
			t.Fatalf("manifest for %s = %q, %v", target.ID, got, err)
		}
	}
	if attempts != 1 {
		t.Fatalf("manifest downloads = %d", attempts)
	}
}
