//go:build linux

package main

// pocketnative_low_linux.go — the recompiler's low-memory probe on Linux.
//
// Pocket Native's app picks RECOMP_FAR from its own low::possible(): it tries
// to reserve the low address range the game's memory uses on an aarch64
// process. When the range can be reserved, direct mode uses absolute addresses
// (RECOMP_FAR=0); when it cannot, the build uses the far form (RECOMP_FAR=1).
// The same probe is made here before the headless build so the command matches
// what the app itself would run on this device.

import (
	"runtime"
	"syscall"
)

const (
	pocketNativeLowFrom = 1 << 16
	pocketNativeLowTo   = 1 << 32
	// mapFixedNoReplace is Linux's MAP_FIXED_NOREPLACE.
	mapFixedNoReplace = 0x100000
)

// pocketNativeLowPossible reports whether this process can reserve the low
// range [64 KB, 4 GB) the way upstream's low::possible() asks.
func pocketNativeLowPossible() bool {
	if runtime.GOARCH != "arm64" {
		return false
	}
	size := uintptr(pocketNativeLowTo - pocketNativeLowFrom)
	flags := syscall.MAP_PRIVATE | syscall.MAP_ANONYMOUS | syscall.MAP_NORESERVE | mapFixedNoReplace
	addr, _, errno := syscall.Syscall6(syscall.SYS_MMAP, uintptr(pocketNativeLowFrom), size, syscall.PROT_NONE, uintptr(flags), ^uintptr(0), 0)
	if errno != 0 || addr != pocketNativeLowFrom {
		if errno == 0 && addr != ^uintptr(0) {
			_, _, _ = syscall.Syscall(syscall.SYS_MUNMAP, addr, size, 0)
		}
		return false
	}
	_, _, _ = syscall.Syscall(syscall.SYS_MUNMAP, addr, size, 0)
	return true
}
