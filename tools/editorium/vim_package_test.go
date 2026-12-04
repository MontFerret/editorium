package main

import (
	"bytes"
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
