//go:build linux

package main

import (
	"errors"
	"os"
	"os/exec"
	"syscall"
)

// fastBootDetach gives the installer its own session.
func fastBootDetach(cmd *exec.Cmd) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.Setsid = true
}

// fastBootLockHeld reports whether some process holds the flock on path.
func fastBootLockHeld(path string) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close() // closing releases a lock this probe got
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}
