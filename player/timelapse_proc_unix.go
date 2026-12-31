//go:build !windows

package main

// timelapse_proc_unix.go — the time-lapse's ffmpeg runs in its own process
// group at the lowest CPU priority, so a grab never slows the game and an
// encode never slows JukaHub.

import (
	"os/exec"
	"syscall"
)

// timelapseProcAttr puts the child in its own process group: the priority
// below reaches every thread, and a stopped game's group never takes it.
func timelapseProcAttr(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setpgid = true
}

// timelapseLowerPriority sets nice 19 on the child's process group, the same
// step syncthingLowerPriority takes. Linux keeps a nice value per thread, and
// PRIO_PGRP reaches every thread that exists; threads started later inherit
// it. Best effort.
func timelapseLowerPriority(cmd *exec.Cmd) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	if err := syscall.Setpriority(syscall.PRIO_PGRP, cmd.Process.Pid, 19); err != nil {
		logDebug("timelapse", "nice 19: %v", err)
	}
}
