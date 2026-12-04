package main

// portreclaim.go — the machine a port gets at its start.
//
// A port on a 1 GB handheld is short of memory before it opens a file: JukaHub
// itself, the firmware's menu, and whatever a crashed launch left running are
// all still there. The heavy-game boost already hands over JukaHub's own
// textures, its heap, its speech recognizer and the page cache
// (xboxboost.go); this is the other half of the same hand-over, run once just
// before the port starts:
//
//   - every port, emulator or app no JukaHub of this run tracks ends (the same
//     /proc scan and rules "Close all apps & games" uses, closeall.go, so a
//     leftover is closed politely and then firmly, and a PID is only
//     signalled while its start time still matches the scan);
//   - the firmware's own SSH and FTP servers end. A port never needs them, and
//     the device's own OldBits launcher stops SSH the same way before a game
//     (some ports refuse to start while system SSH is on). JukaHub is root
//     here, so each one is started again from the same program and arguments
//     once the port exits — a report or a fix over SSH is still possible
//     afterwards, and nothing is left off for good;
//   - prepareForPortLaunch drops the page cache after these processes end, so
//     their cached files and JukaHub's own caches are cleared in one pass.
//
// What is never touched: init and the kernel, JukaHub itself and everything
// above it (launch.sh, the firmware's own menu — killing the process that drew
// the screen before the game and would have to draw it again after it is how a
// handheld is left with a black screen and no way back), the firmware's input,
// audio and network daemons, JukaHub's own helpers, and the offline AI and the
// voice servers (freeing memory for the game is what stopping them was for).
//
// This runs before the port exists, so there is nothing of it to spare. It is
// off on a PC, and on the handheld PortMaster's own menu keeps its daemons: it
// is not a game, and it installs over the network.

import (
	"fmt"
	"strings"
)

// portReclaimProc is one process the port start ends.
type portReclaimProc struct {
	pid   int
	start uint64   // start time in clock ticks: guards against a reused PID
	label string   // what the log calls it
	exe   string   // its program, for a restart ("": unknown)
	argv  []string // its command line, for a restart
}

// portReclaimResult is what one start took and what to put back.
type portReclaimResult struct {
	closed  []string          // labels, for the log
	daemons []portReclaimProc // the servers started again after the port
	freedMB int
}

// portReclaimDaemonRules are the firmware's own servers a port does not need:
// the ones that move files or open a shell over the network, the same set the
// launch room stops for a program (launchroom.go). A port on a 1 GB handheld
// wants their memory and their CPU time, and an OldBits launcher refuses to
// start while SSH runs at all. Only these names are ever matched: anything
// else that a port might have started itself is the port's business.
//
// MainUI is deliberately absent: it is the firmware's own menu, the process
// JukaHub was started from, and what the handheld goes back to when a game
// ends. Ending it frees its memory and leaves the device with no screen.
var portReclaimDaemonRules = [...]closeAllRule{
	{"sshd", '=', "SSH server"},
	{"dropbear", '^', "SSH server"}, // dropbear, dropbearmulti
	{"ftpd", '=', "FTP server"},     // BusyBox's ftpd
	{"ftpd", '$', "FTP server"},     // vsftpd, bftpd, pure-ftpd
	{"tcpsvd", '=', "FTP server"},   // BusyBox's FTP wrapper around ftpd
	{"telnetd", '=', "Telnet server"},
	{"smbd", '=', "Samba"},
	{"nmbd", '=', "Samba"},
	{"sftpgo", '=', "SFTPGo"},
	{"filebrowser", '=', "File Browser"},
	{"syncthing", '=', "Syncthing"},
}

// portReclaimDaemonLabel names a server this start may end, or "". Pure.
func portReclaimDaemonLabel(name string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return "", false
	}
	for _, r := range portReclaimDaemonRules {
		if closeAllRuleMatch(r, lower) {
			return r.label, true
		}
	}
	return "", false
}

// portReclaimDaemonPick is the daemon half of the scan: the process table by
// PID, PIDs spared with their groups and descendants (spare), PIDs never
// touched (never: JukaHub, its ancestors, its own process group), and a reader
// for the command line and program. Pure given its reader.
func portReclaimDaemonPick(all map[int]closeAllStat, spare, never map[int]bool,
	read func(pid int) ([]string, string)) []portReclaimProc {
	var out []portReclaimProc
	for pid, st := range all {
		if pid <= 2 || never[pid] || st.kernel() || st.state == 'Z' || st.state == 'X' {
			continue
		}
		if spare[pid] || spare[st.pgid] || closeAllUnder(all, pid, spare) {
			continue
		}
		argv, exe := read(pid)
		if len(argv) == 0 {
			continue // a kernel thread, or a process on its way out
		}
		names := []string{st.comm, closeAllBase(argv[0])}
		if exe != "" {
			names = append(names, closeAllBase(exe))
		}
		label := ""
		for _, n := range names {
			if l, ok := portReclaimDaemonLabel(n); ok {
				label = l
				break
			}
		}
		if label == "" {
			continue
		}
		out = append(out, portReclaimProc{pid: pid, start: st.start, label: label, exe: exe, argv: argv})
	}
	// Lowest PID first: the order the firmware started them in, and a stable
	// order for the log.
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].pid < out[j-1].pid; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}

// summary is the launch log's line: what was closed, and what comes back.
func (r portReclaimResult) summary() string {
	if len(r.closed) == 0 && r.freedMB == 0 {
		return "nothing else was running to close"
	}
	line := "the machine given to the port: closed " + strings.Join(r.closed, ", ")
	if len(r.daemons) > 0 {
		line += fmt.Sprintf(" (%d started again when it exits)", len(r.daemons))
	}
	if r.freedMB > 0 {
		line += fmt.Sprintf("; %d MB came back", r.freedMB)
	}
	return line
}

// restart puts back the servers this start ended. Any goroutine, once the port
// is gone; a no-op elsewhere.
func (r portReclaimResult) restart() {
	if len(r.daemons) == 0 {
		return
	}
	portReclaimRestart(r)
}
