//go:build !linux

package main

// jlxPkgFreeBytes is unknown outside Linux; the backend's own space checks apply.
func jlxPkgFreeBytes(path string) int64 { return 0 }
