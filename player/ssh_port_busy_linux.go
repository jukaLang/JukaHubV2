//go:build linux

package main

// ssh_port_busy_linux.go — the /proc half of the busy-port note: which program
// listens on the port SFTP wanted, read from the socket table and the process
// file descriptors. On the handheld this is usually the firmware's SFTPGo or
// SSH server, or a second JukaHub left running after an update.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// sshPortHolder names the program that listens on port, or "" when it cannot
// be told (the socket belongs to a process this one cannot read).
func sshPortHolder(port int) string {
	var tcp []launchRoomTCP
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if data, err := os.ReadFile(name); err == nil {
			tcp = append(tcp, launchRoomParseTCP(data)...)
		}
	}
	inodes := sshListenInodes(tcp, port)
	if len(inodes) == 0 {
		return ""
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return ""
	}
	self := os.Getpid()
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 || pid == self {
			continue
		}
		held := false
		for ino := range launchRoomSockets(pid) {
			if inodes[ino] {
				held = true
				break
			}
		}
		if !held {
			continue
		}
		p := launchRoomReadProc(pid)
		name := strings.TrimSuffix(filepath.Base(p.exe), " (deleted)")
		if name == "" || name == "." || name == string(filepath.Separator) {
			if len(p.argv) > 0 {
				name = filepath.Base(p.argv[0])
			}
		}
		if name != "" && name != "." && name != string(filepath.Separator) {
			return fmt.Sprintf("%s, pid %d", name, pid)
		}
		return fmt.Sprintf("pid %d", pid)
	}
	return ""
}
