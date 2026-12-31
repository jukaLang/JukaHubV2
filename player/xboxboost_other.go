//go:build !linux

package main

// xboxboost_other.go — Xbox boost is the handheld's (xboxboost.go): off Linux
// there are no cores, GPU nodes, priorities, threads or radios for it to
// touch. The plans, the thread bookkeeping and the radio commands have no
// build tag (xboxboost_plan.go, xboxboost_hub.go, xboxboost_wifi.go) so the
// tests can drive them; only the kernel calls they wrap are the handheld's.

func xboxBoostHardwarePlan(target string) []saverSysfsWrite { return nil }

// xboxBoostGameDisk is the disk a launch's file sits on: no block devices to
// tune off the handheld.
func xboxBoostGameDisk(string) string { return "" }

var xboxBoostRenice = func(pid int) error { return nil }

// xboxBoostPin holds the game to the fast cluster: there is none here.
func xboxBoostPin(pid int) string { return "" }
