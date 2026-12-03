package main

// launchroom_test.go — what Free memory for apps & games reads from the
// system and what it hands to sh (launchroom.go): /proc/net/tcp, a process's
// environment, which processes are servers, the restore script's quoting,
// and the path launch.sh runs it from.

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// A server is in use while a connection is established on a port it listens
// on — IPv4 or IPv6 — and idle otherwise; an outgoing connection from some
// other port does not count.
func TestLaunchRoomTCPInUse(t *testing.T) {
	tcp4 := []byte(`  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 1001 1 0000000000000000 100 0 0 10 0
   1: 0100A8C0:0016 0500A8C0:C35A 01 00000000:00000000 02:000AF0B2 00000000     0        0 1002 4 0000000000000000 20 4 30 10 -1
   2: 0100A8C0:9C40 08080808:01BB 01 00000000:00000000 00:00000000 00000000     0        0 1003 1 0000000000000000 20 4 30 10 -1
   3: 00000000:01BD 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 2001 1 0000000000000000 100 0 0 10 0
garbage line
`)
	tcp6 := []byte(`  sl  local_address                         remote_address                        st tx_queue rx_queue tr tm->when retrnsmt   uid  timeout inode
   0: 00000000000000000000000000000000:0015 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000     0        0 3001 1 0000000000000000 100 0 0 10 0
`)
	socks := append(launchRoomParseTCP(tcp4), launchRoomParseTCP(tcp6)...)
	if len(socks) != 5 {
		t.Fatalf("parsed %d sockets, want 5: %+v", len(socks), socks)
	}
	if s := socks[0]; s.port != 22 || s.state != launchRoomTCPListen || s.inode != 1001 {
		t.Fatalf("first socket = %+v, want port 22 listening, inode 1001", s)
	}
	if s := socks[4]; s.port != 21 || s.state != launchRoomTCPListen || s.inode != 3001 {
		t.Fatalf("the IPv6 socket = %+v, want port 21 listening, inode 3001", s)
	}
	if !launchRoomInUse(socks, map[uint64]bool{1001: true}) {
		t.Error("an SSH server with a session open was taken for idle")
	}
	if launchRoomInUse(socks, map[uint64]bool{2001: true}) {
		t.Error("Samba (445) with nobody connected was taken for busy")
	}
	if launchRoomInUse(socks, map[uint64]bool{3001: true}) {
		t.Error("an FTP server with nobody connected was taken for busy")
	}
	if launchRoomInUse(socks, map[uint64]bool{1003: true}) {
		t.Error("an outgoing connection made a server busy")
	}
	for link, want := range map[string]uint64{"socket:[1002]": 1002, "pipe:[7]": 0, "socket:[]": 0, "/dev/null": 0} {
		if got, ok := launchRoomSocketInode(link); got != want || ok != (want != 0) {
			t.Errorf("%q read as %d %v", link, got, ok)
		}
	}
}

// Only shell names reach env(1): an entry it would read as an option or as
// the command, or that sh could not name, is dropped.
func TestLaunchRoomEnvClean(t *testing.T) {
	raw := []byte("PATH=/usr/bin:/bin\x00HOME=/root\x00-x=1\x00=empty\x001BAD=1\x00NOEQ\x00LD_LIBRARY_PATH=/usr/trimui/lib\x00TITLE=a b 'c'\x00")
	got := strings.Join(launchRoomEnvClean(raw), "|")
	want := "PATH=/usr/bin:/bin|HOME=/root|LD_LIBRARY_PATH=/usr/trimui/lib|TITLE=a b 'c'"
	if got != want {
		t.Fatalf("environment = %q, want %q", got, want)
	}
}

// The scan takes idle servers by name, never JukaHub, what runs above it,
// one of its own, another user's process or a server's own workers — and
// lists those workers with their master.
func TestLaunchRoomPickServers(t *testing.T) {
	stat := func(pid, ppid int, comm string) closeAllStat {
		return closeAllStat{pid: pid, ppid: ppid, pgid: pid, comm: comm, state: 'S', start: uint64(pid)}
	}
	all := map[int]closeAllStat{
		1:   stat(1, 0, "init"),
		50:  stat(50, 1, "dropbear"), // the firmware's SSH server
		51:  stat(51, 50, "dropbear"),
		60:  stat(60, 1, "tcpsvd"), // BusyBox's FTP server
		61:  stat(61, 60, "ftpd"),
		70:  stat(70, 1, "syncthing"), // JukaHub's own
		80:  stat(80, 1, "smbd"),      // another user's
		90:  stat(90, 1, "sshd"),      // above JukaHub: a session came in through it
		100: stat(100, 1, "tcpsvd"),   // a web server, not one of the rules
		110: stat(110, 1, "wpa_supplicant"),
		120: stat(120, 1, "sftpgo"),
	}
	read := func(pid int) launchRoomProc {
		p := launchRoomProc{uid: 0}
		switch pid {
		case 50, 51:
			p.argv, p.exe = []string{"/usr/sbin/dropbear", "-R"}, "/usr/sbin/dropbear"
		case 60:
			p.argv, p.exe = []string{"tcpsvd", "-vE", "0.0.0.0", "21", "ftpd", "-w", "/mnt/SDCARD"}, "/bin/busybox"
		case 61:
			p.argv, p.exe = []string{"ftpd", "-w", "/mnt/SDCARD"}, "/bin/busybox"
		case 70:
			p.argv, p.exe = []string{"/mnt/SDCARD/Apps/JukaHub/data/syncthing/syncthing", "serve"}, "/mnt/SDCARD/Apps/JukaHub/data/syncthing/syncthing"
		case 80:
			p.argv, p.exe, p.uid = []string{"smbd", "-D"}, "/usr/sbin/smbd", 1000
		case 90:
			p.argv, p.exe = []string{"/usr/sbin/sshd", "-D"}, "/usr/sbin/sshd"
		case 100:
			p.argv, p.exe = []string{"tcpsvd", "0", "80", "httpd", "-i"}, "/bin/busybox"
		case 110:
			p.argv, p.exe = []string{"wpa_supplicant", "-B"}, "/usr/sbin/wpa_supplicant"
		case 120:
			p.argv, p.exe = []string{"/usr/bin/sftpgo", "serve"}, "/usr/bin/sftpgo"
		}
		return p
	}
	ours := func(pid int, exe string) bool { return strings.HasPrefix(exe, "/mnt/SDCARD/Apps/JukaHub/") }
	got := launchRoomPickServers(all, map[int]bool{1: true, 90: true}, read, ours)
	var names []string
	for _, s := range got {
		names = append(names, s.label)
	}
	if strings.Join(names, ",") != "SSH server,FTP server,SFTPGo" || got[0].pid != 50 || got[1].pid != 60 || got[2].pid != 120 {
		t.Fatalf("picked %v (%+v), want the SSH server 50, the FTP server 60 and SFTPGo 120", names, got)
	}
	if len(got[0].workers) != 1 || got[0].workers[0].pid != 51 || len(got[1].workers) != 1 || got[1].workers[0].pid != 61 {
		t.Fatalf("workers = %+v and %+v, want 51 with the SSH server and 61 with the FTP server", got[0].workers, got[1].workers)
	}
}

// A server starts again by the command line it ran with: a BusyBox applet
// under its own name, a program by a bare name from its program file, and a
// command line rewritten into a title from its program alone. Nothing for a
// program that is gone or would confuse env(1).
func TestLaunchRoomRestartCommand(t *testing.T) {
	same := func(a, b string) bool { return a == b || (a == "/usr/sbin/telnetd" && b == "/bin/busybox") }
	exists := func(p string) bool { return false }
	for _, tc := range []struct {
		exe  string
		argv []string
		want string
	}{
		{"/usr/sbin/dropbear", []string{"/usr/sbin/dropbear", "-R", "-p", "22"}, "/usr/sbin/dropbear -R -p 22"},
		{"/bin/busybox", []string{"/usr/sbin/telnetd", "-l", "/bin/sh"}, "/usr/sbin/telnetd -l /bin/sh"},
		{"/bin/busybox", []string{"tcpsvd", "-vE", "0.0.0.0", "21", "ftpd"}, "/bin/busybox tcpsvd -vE 0.0.0.0 21 ftpd"},
		{"/usr/sbin/smbd", []string{"smbd", "-D"}, "/usr/sbin/smbd -D"},
		{"/usr/sbin/sshd", []string{"sshd: /usr/sbin/sshd [listener] 0 of 10-100 startups"}, "/usr/sbin/sshd"},
		{"/usr/sbin/sshd (deleted)", []string{"sshd"}, ""},
		{"/odd=path/sshd", []string{"sshd"}, ""},
		{"", []string{"sshd"}, ""},
	} {
		if got := strings.Join(launchRoomRestartCommand(tc.exe, tc.argv, same, exists), " "); got != tc.want {
			t.Errorf("%s %q starts again as %q, want %q", tc.exe, tc.argv, got, tc.want)
		}
	}
}

// The restore script quotes every word: a command line or an environment
// holding quotes, $(...), backticks or a newline stays one word and runs
// nothing, and sh reads the whole script.
func TestLaunchRoomScriptQuoting(t *testing.T) {
	hostile := "it's $(touch pwned) `touch pwned2`\nrm -rf /"
	s := launchRoomServer{label: "SSH server", comm: "dropbear", exe: "/usr/sbin/dropbear", dir: "/",
		env: []string{"BANNER=" + hostile}, cmd: []string{"/usr/sbin/dropbear", "-b", hostile}}
	w := saverSysfsWrite{Path: "/proc/sys/vm/watermark_scale_factor", Original: "10", Written: "100"}
	script := launchRoomScript([]launchRoomServer{s}, []saverSysfsWrite{w})
	if !strings.Contains(script, "put '/proc/sys/vm/watermark_scale_factor' '100' '10'\n") {
		t.Fatalf("no put line for the watermark:\n%s", script)
	}
	if !strings.Contains(script, shellQuote("BANNER="+hostile)) || !strings.Contains(script, shellQuote(hostile)) {
		t.Fatalf("a hostile word was not single-quoted:\n%s", script)
	}
	if runtime.GOOS == "windows" {
		return
	}
	sh, err := exec.LookPath("sh")
	if err != nil {
		t.Skip("no sh to read the script")
	}
	dir := t.TempDir()
	p := filepath.Join(dir, "restore.sh")
	if err := os.WriteFile(p, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(sh, "-n", p).CombinedOutput(); err != nil {
		t.Fatalf("sh -n rejects the script: %v\n%s", err, out)
	}
}

// launch.sh runs the script JukaHub writes, at the same path.
func TestLaunchRoomScriptPathInLaunchScript(t *testing.T) {
	data, err := os.ReadFile("launch.sh")
	if err != nil {
		t.Skipf("launch.sh not next to the package: %v", err)
	}
	if !strings.Contains(string(data), "LAUNCH_RESTORE="+launchRoomScriptPath+"\n") {
		t.Fatalf("launch.sh does not run %s: a JukaHub killed during an app would leave its servers stopped", launchRoomScriptPath)
	}
}
