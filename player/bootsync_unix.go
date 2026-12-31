//go:build linux || darwin || freebsd || netbsd || openbsd

package main

// bootsync_unix.go — the last step of the teardown on the handheld.

import "syscall"

// bootSyncFilesystems asks the kernel to write every dirty buffer to its
// device. State stores are written with atomic temp-file + rename without a
// per-save fsync (JUKAHUB_SYNC_STORES=1 restores fsync-every-write); this
// single sync at teardown flushes them along with the cache database, logs and
// the rest before the stock launcher powers the handheld off.
// It reports whether there was anything to do on this platform.
func bootSyncFilesystems() bool {
	syscall.Sync()
	return true
}
