//go:build !linux

package main

import "os/exec"

func fastBootDetach(*exec.Cmd) {}

func fastBootLockHeld(string) bool { return false }
