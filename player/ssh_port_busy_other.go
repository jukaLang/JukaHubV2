//go:build !linux

package main

// ssh_port_busy_other.go — this platform has no /proc, so the busy-port note
// names the port only.

func sshPortHolder(port int) string { return "" }
