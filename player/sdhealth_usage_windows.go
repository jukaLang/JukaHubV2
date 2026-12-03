//go:build windows

package main

import "golang.org/x/sys/windows"

// diskUsage reports total and free bytes for the volume holding path. The
// POSIX statfs behind freeBytes does not exist on Windows, so SD health uses
// the same kernel call the Files Locations list does.
func diskUsage(path string) (total, free int64, err error) {
	p, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return 0, 0, err
	}
	var avail, totalBytes, freeBytes uint64
	if err := windows.GetDiskFreeSpaceEx(p, &avail, &totalBytes, &freeBytes); err != nil {
		return 0, 0, err
	}
	return int64(totalBytes), int64(avail), nil
}
