package main

import (
	"archive/zip"
	"bytes"
	"io/fs"
	"testing"
)

func TestVimArchive(t *testing.T) {
	runtime := map[string][]byte{"doc/ferret.txt": []byte("help"), "syntax/ferret.vim": []byte("syntax")}
	data, err := zipVimFiles(runtime)
	if err != nil {
		t.Fatal(err)
	}
	again, err := zipVimFiles(runtime)
	if err != nil || !bytes.Equal(data, again) {
		t.Fatalf("package did not reproduce: %v", err)
	}
	files, err := readVimArchive(data, runtime)
	if err != nil || !bytes.Equal(files["ferret-vim/doc/ferret.txt"], runtime["doc/ferret.txt"]) {
		t.Fatalf("archive did not round-trip: %v", err)
	}
	for name, invalid := range map[string]map[string][]byte{
		"changed": {"doc/ferret.txt": []byte("oops"), "syntax/ferret.vim": []byte("syntax")},
		"escape":  {"doc/ferret.txt": []byte("help"), "../fixture.txt": []byte("test")},
		"extra":   {"doc/ferret.txt": []byte("help"), "syntax/ferret.vim": []byte("syntax"), "test/fixture.fql": []byte("test")},
		"missing": {"doc/ferret.txt": []byte("help")},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := zipVimFiles(invalid)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := readVimArchive(data, runtime); err == nil {
				t.Fatal("invalid package was accepted")
			}
		})
	}
}

func TestVimArchiveRejectsInvalidMembers(t *testing.T) {
	expected := map[string][]byte{"first": []byte("a"), "second": []byte("b")}
	type member struct {
		name string
		mode fs.FileMode
	}
	for _, tc := range []struct {
		name   string
		second member
	}{
		{"duplicate", member{"first", 0o644}},
		{"symlink", member{"second", fs.ModeSymlink | 0o777}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var data bytes.Buffer
			writer := zip.NewWriter(&data)
			for _, file := range []member{{"first", 0o644}, tc.second} {
				header := &zip.FileHeader{Name: vimPackageName + "/" + file.name}
				header.SetMode(file.mode)
				entry, err := writer.CreateHeader(header)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := entry.Write(expected[file.name]); err != nil {
					t.Fatal(err)
				}
			}
			if err := writer.Close(); err != nil {
				t.Fatal(err)
			}
			if _, err := readVimArchive(data.Bytes(), expected); err == nil {
				t.Fatal("invalid ZIP member was accepted")
			}
		})
	}
}
