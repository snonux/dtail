//go:build !linux

package fs

import (
	"fmt"
	"os"
	"path/filepath"
)

// statWithoutSymlinks returns the directory that the absolute path names if
// none of its elements is a symbolic link. Unlike on Linux, an element swapped
// between the check and the stat can go unnoticed.
func statWithoutSymlinks(path string) (os.FileInfo, error) {
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	if resolved != filepath.Clean(path) {
		return nil, fmt.Errorf("%s leads through a symbolic link", path)
	}
	return os.Lstat(path)
}
