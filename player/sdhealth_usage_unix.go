//go:build linux || darwin || freebsd || netbsd || openbsd

package main

import "fmt"

// diskUsage reports total and free bytes for the filesystem holding path.
func diskUsage(path string) (total, free int64, err error) {
	var st syscallStatfs
	if err := statfs(path, &st); err != nil {
		return 0, 0, err
	}
	if st.Bsize <= 0 {
		return 0, 0, fmt.Errorf("statfs reported block size %d", st.Bsize)
	}
	return st.Blocks * st.Bsize, st.Bavail * st.Bsize, nil
}
