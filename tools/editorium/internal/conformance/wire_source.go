package conformance

import (
	"path/filepath"
	"runtime"
)

func sameWireSource(left, right string) bool {
	return wireSourceKey(left, runtime.GOOS) == wireSourceKey(right, runtime.GOOS)
}

func wireSourceKey(path, platform string) string {
	path = filepath.Clean(path)
	// VS Code lowers the drive letter when translating its file URI into
	// a Wire source name. Keep the exact remainder of the path.
	if platform == "windows" && len(path) >= 3 && path[1] == ':' &&
		(path[2] == '\\' || path[2] == '/') && path[0] >= 'a' && path[0] <= 'z' {
		return string(path[0]-'a'+'A') + path[1:]
	}
	return path
}
