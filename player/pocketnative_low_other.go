//go:build !linux

package main

// pocketNativeLowPossible is false off Linux: the recompiler only runs on the
// handheld (see pocketnative_low_linux.go).
func pocketNativeLowPossible() bool { return false }
