package main

// portreclaim_test.go — the decision a port start makes about the rest of the
// machine (portreclaim.go): which servers go, which processes are never
// touched, and what the launch log says.

import (
	"strings"
	"testing"
)

// The firmware's own network servers (SSH, FTP, Telnet, Samba, SFTPGo, File
// Browser, Syncthing) are what a port start ends; the firmware's menu, the
// input/audio daemons and JukaHub's own helpers are not.
func TestPortReclaimDaemonTable(t *testing.T) {
	for _, name := range []string{"sshd", "dropbear", "dropbearmulti", "ftpd", "vsftpd", "bftpd", "tcpsvd",
		"telnetd", "smbd", "nmbd", "sftpgo", "filebrowser", "syncthing"} {
		if label, ok := portReclaimDaemonLabel(name); !ok || label == "" {
			t.Errorf("%s is not closed for a port", name)
		}
	}
	// MainUI is the firmware's own menu and the process JukaHub was started
	// from: ending it leaves the handheld with no screen to go back to.
	for _, name := range []string{"", "MainUI", "mainui", "init", "bash", "game", "juka", "juka-whisper", "retroarch", "wpa_supplicant", "bluealsa", "trimui_inputd"} {
		if label, ok := portReclaimDaemonLabel(name); ok {
			t.Errorf("%s was taken for a server to close (%q)", name, label)
		}
	}
}

// The daemon pick spares JukaHub's ancestors (the menu, the sshd a session came
// in through), the port's own process and everything under it — and leaves a
// leftover port to the app scan, which has its own rules.
func TestPortReclaimDaemonPickSparesTheMenuAndThePort(t *testing.T) {
	stat := func(pid, ppid, pgid int, comm string) closeAllStat {
		return closeAllStat{pid: pid, ppid: ppid, pgid: pgid, comm: comm, state: 'S'}
	}
	all := map[int]closeAllStat{
		1:   stat(1, 0, 1, "init"),
		50:  stat(50, 1, 50, "MainUI"),
		100: stat(100, 1, 100, "sshd"),  // the firmware's own SSH server
		300: stat(300, 10, 300, "bash"), // the port about to start
		301: stat(301, 1, 301, "game"),  // a port a crashed JukaHub left
		400: stat(400, 1, 400, "vsftpd"),
		410: stat(410, 300, 300, "sshd"), // one the port started itself
		9:   {pid: 9, ppid: 2, comm: "kworker", state: 'S', flags: closeAllKThread},
	}
	read := func(pid int) ([]string, string) {
		switch pid {
		case 100:
			return []string{"sshd", "-D"}, "/usr/sbin/sshd"
		case 400:
			return []string{"/usr/sbin/vsftpd", "/etc/vsftpd.conf"}, "/usr/sbin/vsftpd"
		case 410:
			return []string{"sshd"}, "/usr/sbin/sshd"
		}
		return []string{"x"}, ""
	}
	got := portReclaimDaemonPick(all,
		map[int]bool{300: true},         // the port starting now, with its group
		map[int]bool{1: true, 50: true}, // JukaHub's ancestors: init, the menu
		read)
	var pids []int
	for _, p := range got {
		pids = append(pids, p.pid)
	}
	if len(pids) != 2 || pids[0] != 100 || pids[1] != 400 {
		t.Fatalf("picked %v, want the firmware's sshd and vsftpd only", pids)
	}
	if got[0].label != "SSH server" || got[0].exe != "/usr/sbin/sshd" ||
		strings.Join(got[0].argv, " ") != "sshd -D" {
		t.Fatalf("the SSH server's restart data was not kept: %+v", got[0])
	}
	if got[1].label != "FTP server" || strings.Join(got[1].argv, " ") != "/usr/sbin/vsftpd /etc/vsftpd.conf" {
		t.Fatalf("the FTP server's restart data was not kept: %+v", got[1])
	}
}

// The launch log line says what went, that it comes back, and how much memory
// the port got.
func TestPortReclaimSummary(t *testing.T) {
	if got := (portReclaimResult{}).summary(); !strings.Contains(got, "nothing") {
		t.Fatalf("an empty result reads as %q", got)
	}
	// Nothing to put back: restart is a no-op and must not panic.
	(portReclaimResult{}).restart()

	r := portReclaimResult{
		closed:  []string{"Port controls", "SSH server (pid 100)"},
		daemons: []portReclaimProc{{pid: 100, label: "SSH server"}},
		freedMB: 12,
	}
	got := r.summary()
	for _, want := range []string{"Port controls", "SSH server (pid 100)", "started again when it exits", "12 MB came back"} {
		if !strings.Contains(got, want) {
			t.Errorf("the log line does not say %q: %q", want, got)
		}
	}
}
