package main

// ssh_port_busy.go — what the SFTP start does when its port is already taken.
//
// On a handheld another program can hold port 2222: the firmware's own file
// or SSH server (SFTPGo, dropbear) or a second JukaHub left running after an
// update. The start then failed with "bind: address already in use" and SFTP
// stayed off, with nothing saying who held the port.
//
// The server now moves to the next free port and records a note that names the
// port and, on Linux, the program holding it (/proc/net/tcp plus /proc/PID/fd),
// so a transfer can still happen and the cause is visible.

import (
	"errors"
	"strings"
	"syscall"
)

// sshAddrInUse reports whether err is the kernel refusing a busy address.
// Both messages are checked: Windows words it differently from Linux, and the
// error travels wrapped through startAt.
func sshAddrInUse(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, syscall.EADDRINUSE) {
		return true
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "address already in use") ||
		strings.Contains(msg, "only one usage of each socket address")
}

// sshNextPorts lists the ports a start tries after one is busy: the next few
// above it, then the next few below. Pure.
func sshNextPorts(port int) []int {
	out := make([]int, 0, 18)
	for i := 1; i <= 9 && port+i < 65536; i++ {
		out = append(out, port+i)
	}
	for i := 1; i <= 9 && port-i > 1023; i++ {
		out = append(out, port-i)
	}
	return out
}

// sshListenInodes is the socket inode of every LISTEN row on port. Pure.
func sshListenInodes(tcp []launchRoomTCP, port int) map[uint64]bool {
	out := make(map[uint64]bool)
	for _, s := range tcp {
		if s.state == launchRoomTCPListen && s.port == port {
			out[s.inode] = true
		}
	}
	return out
}
