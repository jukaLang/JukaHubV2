//go:build linux

package main

import (
	"path/filepath"
	"syscall"
)

// jlxPkgFreeBytes returns the free bytes on the filesystem holding path.
func jlxPkgFreeBytes(path string) int64 {
	for path != "" {
		var st syscall.Statfs_t
		if err := syscall.Statfs(path, &st); err == nil {
			return int64(st.Bavail) * int64(st.Bsize)
		}
		parent := filepath.Dir(path)
		if parent == path {
			return 0
		}
		path = parent
	}
	return 0
}
