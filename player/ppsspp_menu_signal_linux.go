//go:build linux

package main

// ppsspp_menu_signal_linux.go — the /proc half of ppsspp_menu_signal.go: find
// the running JukaHub PPSSPP 2.0 process and send it SIGUSR2.

import (
	"os"
	"strconv"
	"syscall"
)

// ppssppMenuSignalPids lists the running processes whose program is binary,
// from a /proc walk.
func ppssppMenuSignalPids(binary string) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var out []int
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 1 {
			continue
		}
		exe, err := os.Readlink("/proc/" + e.Name() + "/exe")
		if err != nil || !ppssppProcIsProgram(exe, binary) {
			continue
		}
		out = append(out, pid)
	}
	return out
}

// ppssppPauseMenuSignal sends SIGUSR2 (PPSSPP 2.0's pause menu) to the running
// JukaHub PPSSPP 2.0 build, when it is the game on screen. Called by the pad
// watcher (gameassist_linux.go) when Menu goes down; reports whether a process
// was signalled.
func ppssppPauseMenuSignal() bool {
	binary, ok := ppssppMenuSignalBinary(ppssppSnapshot())
	if !ok {
		return false
	}
	sent := false
	for _, pid := range ppssppMenuSignalPids(binary) {
		if syscall.Kill(pid, syscall.SIGUSR2) == nil {
			sent = true
		}
	}
	if sent {
		logDebug("ppsspp", "Menu opens PPSSPP's own pause menu (SIGUSR2)")
	}
	return sent
}
