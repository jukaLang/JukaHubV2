package main

// Tests for a busy SFTP port: the start has to move to a free one and say
// which port was taken, instead of leaving SFTP off.

import (
	"net"
	"strconv"
	"strings"
	"testing"
)

func TestSSHNextPortsSkipsTheBusyOne(t *testing.T) {
	ports := sshNextPorts(2222)
	if len(ports) == 0 || ports[0] != 2223 {
		t.Fatalf("first candidate = %v, want 2223", ports)
	}
	for _, p := range ports {
		if p == 2222 {
			t.Fatalf("candidates include the busy port: %v", ports)
		}
		if p < 1024 || p > 65535 {
			t.Fatalf("candidate %d is not a usable port", p)
		}
	}
	if len(sshNextPorts(1024)) == 0 {
		t.Fatal("no candidate above the lowest port")
	}
}

func TestSSHListenInodesKeepsOnlyThePort(t *testing.T) {
	tcp := []launchRoomTCP{
		{port: 2222, state: launchRoomTCPListen, inode: 11},
		{port: 2223, state: launchRoomTCPListen, inode: 12},
		{port: 2222, state: launchRoomTCPEstablished, inode: 13},
		{port: 2222, state: launchRoomTCPListen, inode: 14},
	}
	got := sshListenInodes(tcp, 2222)
	if len(got) != 2 || !got[11] || !got[14] {
		t.Fatalf("listen inodes = %v, want 11 and 14", got)
	}
}

func TestSSHStartMovesOffABusyPort(t *testing.T) {
	t.Setenv("JUKAHUB_SSH_KEY_DIR", t.TempDir())
	t.Setenv("JUKAHUB_SSH_ROOT", "")
	t.Setenv("JUKAHUB_SSH_READONLY", "")

	busy, err := net.Listen("tcp", "0.0.0.0:0")
	if err != nil {
		t.Fatalf("hold a port: %v", err)
	}
	defer busy.Close()
	port := busy.Addr().(*net.TCPAddr).Port
	t.Setenv("JUKAHUB_SSH_PORT", strconv.Itoa(port))

	if err := sshSrv.Start(); err != nil {
		t.Fatalf("start on a busy port: %v", err)
	}
	t.Cleanup(sshSrv.Stop)

	if !sshSrv.Running() {
		t.Fatal("server is not running after the start")
	}
	if got := sshSrv.Port(); got == port {
		t.Fatalf("server kept the busy port %d", port)
	}
	note := sshSrv.StartNote()
	if !strings.Contains(note, "busy") || !strings.Contains(note, strconv.Itoa(port)) {
		t.Fatalf("start note = %q, want it to name busy port %d", note, port)
	}
}
