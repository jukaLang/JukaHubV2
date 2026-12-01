//go:build !linux

package main

// faststart_other.go — the card's read-ahead is the handheld's
// (faststart_linux.go); the launch batch (racfgscope.go) works everywhere, and
// the step's bookkeeping (faststart_hub.go) has no build tag so its tests can
// run here.

func fastStartReadAheadPlan(paths ...string) []saverSysfsWrite { return nil }

func fastStartApply(plan []saverSysfsWrite) []saverSysfsWrite { return nil }
