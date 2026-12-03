//go:build linux

package main

// launchroom_linux.go — launchroom.go's /proc half: the background servers a
// start may stop (and how each starts again), whether one is in use, ending
// them, and running the restore script.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// launchRoomServersScan lists the background servers this start stops — the
// idle ones by launchRoomServerRules, each with what it takes to start it
// again — and a line for each one kept because a connection is open to it.
// One /proc walk; any goroutine.
func launchRoomServersScan() ([]launchRoomServer, []string) {
	return launchRoomServersScanFor(nil)
}

// launchRoomServersScanFor is launchRoomServersScan where force names, by
// label, the servers that stop even with a connection open (nil: none).
func launchRoomServersScanFor(force func(label string) bool) ([]launchRoomServer, []string) {
	if !closeAllScanAllowed() {
		return nil, nil
	}
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, nil
	}
	all := make(map[int]closeAllStat, len(entries))
	for _, e := range entries {
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		data, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if st, ok := closeAllParseStat(data); ok {
			all[pid] = st
		}
	}
	// JukaHub, everything above it (launch.sh, the firmware's menu, the sshd a
	// session came in through), its own process group and what launch.sh
	// paused are never touched.
	never := closeAllAncestors(all, os.Getpid())
	never[os.Getppid()] = true
	if own := syscall.Getpgrp(); own > 1 {
		for pid, st := range all {
			if st.pgid == own {
				never[pid] = true
			}
		}
	}
	for _, pid := range closeAllPausedPids() {
		never[pid] = true
	}
	ownDirs := launchRoomOwnDirs()
	picked := launchRoomPickServers(all, never, launchRoomReadProc, func(pid int, exe string) bool {
		if memFreeOurDescendant(pid) {
			return true // JukaHub's own Syncthing stops through syncthing.go
		}
		for _, dir := range ownDirs {
			if exe != "" && strings.HasPrefix(exe, dir+"/") {
				return true
			}
		}
		return false
	})
	if len(picked) == 0 {
		return nil, nil
	}
	var tcp []launchRoomTCP
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if data, err := os.ReadFile(name); err == nil {
			tcp = append(tcp, launchRoomParseTCP(data)...)
		}
	}
	var out []launchRoomServer
	var kept []string
	for _, s := range picked {
		inodes := launchRoomSockets(s.pid)
		for _, w := range s.workers {
			for ino := range launchRoomSockets(w.pid) {
				inodes[ino] = true
			}
		}
		if launchRoomInUse(tcp, inodes) && (force == nil || !force(s.label)) {
			kept = append(kept, fmt.Sprintf("%s kept: a connection to it is open", s.label))
			continue
		}
		s.cmd = launchRoomRestartCommand(s.exe, s.argv, launchRoomSameFile, launchRoomExists)
		if s.cmd == nil {
			kept = append(kept, fmt.Sprintf("%s kept: no way to start it again", s.label))
			continue
		}
		dir := "/proc/" + strconv.Itoa(s.pid)
		if cwd, err := os.Readlink(dir + "/cwd"); err == nil && strings.HasPrefix(cwd, "/") && !strings.HasSuffix(cwd, " (deleted)") {
			s.dir = cwd
		} else {
			s.dir = "/"
		}
		if raw, err := os.ReadFile(dir + "/environ"); err == nil {
			s.env = launchRoomEnvClean(raw)
		}
		out = append(out, s)
	}
	return out, kept
}

// launchRoomReadProc reads one process for the scan: its command line, its
// program (without the kernel's " (deleted)") and its real user.
func launchRoomReadProc(pid int) launchRoomProc {
	p := launchRoomProc{uid: -1}
	dir := "/proc/" + strconv.Itoa(pid)
	data, err := os.ReadFile(dir + "/cmdline")
	if err != nil {
		return p
	}
	p.argv = closeAllSplitCmdline(data)
	p.exe, _ = os.Readlink(dir + "/exe")
	if status, err := os.ReadFile(dir + "/status"); err == nil {
		for _, line := range strings.Split(string(status), "\n") {
			if f := strings.Fields(line); len(f) >= 2 && f[0] == "Uid:" {
				if uid, err := strconv.Atoi(f[1]); err == nil {
					p.uid = uid
				}
				break
			}
		}
	}
	return p
}

// launchRoomSockets is the socket inodes pid holds open.
func launchRoomSockets(pid int) map[uint64]bool {
	out := make(map[uint64]bool)
	dir := "/proc/" + strconv.Itoa(pid) + "/fd"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		link, err := os.Readlink(dir + "/" + e.Name())
		if err != nil {
			continue
		}
		if ino, ok := launchRoomSocketInode(link); ok {
			out[ino] = true
		}
	}
	return out
}

// launchRoomOwnDirs are JukaHub's folder and its data folder: a program run
// from either is one of JukaHub's own.
func launchRoomOwnDirs() []string {
	var out []string
	if dir := closeAllOwnDir(); dir != "" {
		out = append(out, strings.TrimRight(dir, "/"))
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		if abs, err := filepath.Abs(dir); err == nil {
			out = append(out, strings.TrimRight(abs, "/"))
		}
	}
	return out
}

// launchRoomSameFile reports whether two paths name one file.
func launchRoomSameFile(a, b string) bool {
	ia, err := os.Stat(a)
	if err != nil {
		return false
	}
	ib, err := os.Stat(b)
	return err == nil && os.SameFile(ia, ib)
}

func launchRoomExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// launchRoomEndServers stops servers and their workers: SIGTERM (and SIGCONT,
// so a stopped one acts on it), SIGKILL for what is left after
// launchRoomServerGrace. Only while each is still the process the scan saw.
// It names each one for the log. Off the main thread.
func launchRoomEndServers(servers []launchRoomServer) []string {
	if len(servers) == 0 {
		return nil
	}
	var procs []closeAllProc
	for _, s := range servers {
		procs = append(procs, closeAllProc{pid: s.pid, start: s.start, label: s.label})
		procs = append(procs, s.workers...)
	}
	closeAllSignalProcs(procs, false)
	for deadline := time.Now().Add(launchRoomServerGrace); time.Now().Before(deadline) && closeAllProcsAlive(procs); {
		time.Sleep(20 * time.Millisecond)
	}
	if closeAllProcsAlive(procs) {
		closeAllSignalProcs(procs, true)
		for i := 0; i < 25 && closeAllProcsAlive(procs); i++ {
			time.Sleep(20 * time.Millisecond)
		}
	}
	out := make([]string, 0, len(servers))
	for _, s := range servers {
		name := fmt.Sprintf("%s (pid %d)", s.label, s.pid)
		if closeAllSameProc(closeAllProc{pid: s.pid, start: s.start}) {
			name += " — it did not stop"
		}
		out = append(out, name)
	}
	return out
}

// launchRoomRunScriptText runs a restore script with the system's sh, in a
// session of its own, with the system's own command folders and none of
// JukaHub's libraries (each server gets its own environment back through
// env -i), and returns the lines it printed. wait bounds it; the servers it
// starts outlive it, with their output going nowhere.
func launchRoomRunScriptText(text string, wait time.Duration) ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	cmd := exec.CommandContext(ctx, "/bin/sh", "-s")
	cmd.Stdin = strings.NewReader(text)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "HOME=/"}
	cmd.Dir = "/"
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	// A server that kept the script's output open would hold the wait.
	cmd.WaitDelay = time.Second
	out, err := cmd.CombinedOutput()
	var lines []string
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			lines = append(lines, line)
		}
	}
	return lines, err
}

// launchRoomScriptSafe reports whether p is a restore script JukaHub may run:
// a regular file (not a link) of this user's that no one else can write.
func launchRoomScriptSafe(p string) bool {
	info, err := os.Lstat(p)
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 {
		return false
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(st.Uid) == os.Geteuid()
}
