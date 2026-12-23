//go:build linux

package fs

import (
	"fmt"
	"os"
	"strings"

	"golang.org/x/sys/unix"
)

// statWithoutSymlinks returns the directory that the absolute path names if
// none of its elements is a symbolic link. It goes down the path element by
// element, holding each directory open, so that no element can be swapped
// behind the check. O_PATH needs no read permission on them.
func statWithoutSymlinks(path string) (os.FileInfo, error) {
	const flags = unix.O_PATH | unix.O_DIRECTORY | unix.O_NOFOLLOW | unix.O_CLOEXEC
	fd, err := unix.Open("/", flags, 0)
	if err != nil {
		return nil, fmt.Errorf("open /: %w", err)
	}
	for _, element := range strings.Split(path, "/") {
		if element == "" {
			continue
		}
		next, err := unix.Openat(fd, element, flags, 0)
		_ = unix.Close(fd)
		if err != nil {
			// ENOTDIR for a symbolic link.
			return nil, fmt.Errorf("open %q of %s without following symbolic links: %w", element, path, err)
		}
		fd = next
	}
	dir := os.NewFile(uintptr(fd), path)
	defer func() { _ = dir.Close() }()
	return dir.Stat()
}
