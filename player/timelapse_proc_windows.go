//go:build windows

package main

// timelapse_proc_windows.go — Windows has no framebuffer to record; these
// keep timelapse.go building.

import "os/exec"

func timelapseProcAttr(*exec.Cmd) {}

func timelapseLowerPriority(*exec.Cmd) {}
