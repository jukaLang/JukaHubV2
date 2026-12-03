//go:build !linux

package main

// portreclaim_other.go — a PC's processes are its OS's business: a port start
// takes nothing and puts nothing back.

func portReclaimStart() portReclaimResult { return portReclaimResult{} }

func portReclaimRestart(r portReclaimResult) {}
