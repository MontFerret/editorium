package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows"
)

// Resolve the opened object. A junction's reparse target can use a different
// spelling from the path returned by Vim (including Windows short names).
func physicalPath(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	buffer := make([]uint16, 260)
	for {
		size, err := windows.GetFinalPathNameByHandle(windows.Handle(file.Fd()), &buffer[0], uint32(len(buffer)), 0)
		if err != nil {
			return "", fmt.Errorf("resolve %q: %w", path, err)
		}
		if size >= uint32(len(buffer)) {
			buffer = make([]uint16, size+1)
			continue
		}
		resolved := windows.UTF16ToString(buffer[:size])
		switch {
		case strings.HasPrefix(resolved, `\\?\UNC\`):
			return `\\` + strings.TrimPrefix(resolved, `\\?\UNC\`), nil
		case strings.HasPrefix(resolved, `\\?\`):
			dos := strings.TrimPrefix(resolved, `\\?\`)
			if len(filepath.VolumeName(dos)) == 2 && filepath.IsAbs(dos) {
				return dos, nil
			}
		}
		return resolved, nil
	}
}
