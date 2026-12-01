//go:build linux

package main

// xboxboost_linux.go — the hardware half of Xbox boost (xboxboost.go): parked
// cores, the GPU's and the memory controller's devfreq nodes, the card's
// read-ahead and the game's priority. The plans themselves are in
// xboxboost_plan.go, the thread step-back in xboxboost_hub.go and the radios
// in xboxboost_wifi.go, all without a build tag so their tests can build a
// fake /sys tree, a fake thread directory and a fake command runner; what is
// here needs the kernel.

import (
	"path/filepath"
	"strings"
	"syscall"
)

// xboxBoostHardwarePlan is the boost's sysfs writes for a launch of target, in
// the order they must happen: parked cores first (a core must be online before
// the launch profile can set its governor), then the GPU, the memory clock
// and the read-ahead of the disk target is read from.
func xboxBoostHardwarePlan(target string) []saverSysfsWrite {
	plan := xboxBoostCorePlan(cpufreqRoot)
	plan = append(plan, xboxBoostGPUPlan(xboxBoostDevfreqRoot)...)
	plan = append(plan, xboxBoostMemPlan(xboxBoostDevfreqRoot)...)
	return append(plan, xboxBoostReadAheadPlan(target)...)
}

// xboxBoostReadAheadPlan raises the read-ahead of the disk target is read
// from to xboxBoostReadAheadKB, where it is lower.
func xboxBoostReadAheadPlan(target string) []saverSysfsWrite {
	return xboxBoostReadAheadPlanFor(xboxBoostDiskOf(target))
}

// xboxBoostGameDisk is xboxBoostDiskOf for the shared plan code
// (xboxboost_plan.go), which knows nothing about block devices.
func xboxBoostGameDisk(target string) string { return xboxBoostDiskOf(target) }

// xboxBoostDiskOf names the whole disk (not the partition) holding path —
// mmcblk1 for a game on the card — through sdMoveDiskOf (sdmove_linux.go).
// "" for a file on no block device (a network drive, tmpfs, a FUSE mount) or
// a disk without a queue to tune.
func xboxBoostDiskOf(path string) string {
	if strings.TrimSpace(path) == "" {
		return ""
	}
	name := sdMoveDiskOf(path)
	if !xboxBoostDiskName(name) || !regularFile(filepath.Join(xboxBoostBlockRoot, name, "queue", "read_ahead_kb")) {
		return ""
	}
	return name
}

// xboxBoostRenice sets the game's process group (the launch leads its own:
// screenChildGroupConfigure) to xboxBoostNice. What the launch script starts
// afterwards inherits it. A variable so the failure the log reports (\"priority
// unchanged\") can be provoked in a test without running a game.
var xboxBoostRenice = func(pid int) error {
	return syscall.Setpriority(syscall.PRIO_PGRP, pid, xboxBoostNice)
}
