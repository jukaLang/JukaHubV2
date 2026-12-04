//go:build linux

package main

// portreclaim_linux.go — the /proc half of portreclaim.go: finding the
// leftovers and the firmware's servers, ending them, and starting the servers
// again once the port is gone.

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"syscall"
	"time"
)

const (
	// portReclaimDaemonGrace is what a server gets to quit on SIGTERM before
	// it is killed: a daemon exits at once, so this is nearly never used up.
	portReclaimDaemonGrace = 300 * time.Millisecond
)

// portReclaimStart gives the port the machine: the untracked apps and games,
// then the firmware's SSH and FTP servers. prepareForPortLaunch drops the page
// cache once after this scan, so doing it here as well would make two blocking
// sync/drop_caches passes immediately before the port starts. Main thread,
// before the port's process exists; a no-op on a PC or a Linux desktop.
func portReclaimStart() portReclaimResult {
	var r portReclaimResult
	if !closeAllScanAllowed() {
		return r
	}
	before := closeAllMemMB()
	// A port or emulator left behind by a crashed JukaHub, another launcher or
	// a port that outlived its script: the same scan and rules "Close all
	// apps & games" uses (closeall.go), so nothing unknown is ever signalled.
	if procs := closeAllScan(nil, false); len(procs) > 0 {
		for _, p := range procs {
			r.closed = append(r.closed, p.label)
		}
		closeAllEndProcs(procs)
	}
	for _, p := range portReclaimDaemonsScan() {
		if portReclaimEndDaemon(p) {
			r.daemons = append(r.daemons, p)
			r.closed = append(r.closed, p.label+" (pid "+strconv.Itoa(p.pid)+")")
		}
	}
	if after := closeAllMemMB(); after > before {
		r.freedMB = after - before
	}
	return r
}

// portReclaimDaemonsScan lists the firmware's SSH and FTP servers running now.
// JukaHub's own process group, its ancestors (launch.sh, the firmware's menu,
// the sshd a test session came in through) and the PIDs launch.sh paused are
// never listed.
func portReclaimDaemonsScan() []portReclaimProc {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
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
	return portReclaimDaemonPick(all, nil, never, func(pid int) ([]string, string) {
		dir := "/proc/" + strconv.Itoa(pid)
		data, err := os.ReadFile(dir + "/cmdline")
		if err != nil {
			return nil, ""
		}
		exe, _ := os.Readlink(dir + "/exe")
		return closeAllSplitCmdline(data), exe
	})
}

// portReclaimDaemonSweep ends the firmware's servers that came back between the
// start's reclaim and the program's exec — a firmware that supervises its
// services starts an SSH server again a moment after it was stopped, and an
// OldBits launcher refuses to start while SSH runs (JH-A2YAWX) — and adds each
// one to r, so the port's exit starts it again too. It names what it ended.
// Main thread, just before the program is exec'd.
func portReclaimDaemonSweep(r *portReclaimResult) []string {
	if r == nil || !closeAllScanAllowed() {
		return nil
	}
	var back []string
	for _, p := range portReclaimDaemonsScan() {
		if portReclaimEndDaemon(p) {
			r.daemons = append(r.daemons, p)
			r.closed = append(r.closed, p.label+" (pid "+strconv.Itoa(p.pid)+", back before the start)")
			back = append(back, p.label+" (pid "+strconv.Itoa(p.pid)+")")
		}
	}
	return back
}

// portReclaimEndDaemon asks one server to quit, then kills it; it reports
// whether the server was running (and is gone now).
func portReclaimEndDaemon(p portReclaimProc) bool {
	if p.pid <= 1 || p.pid == os.Getpid() || !portReclaimAlive(p) {
		return false
	}
	_ = syscall.Kill(p.pid, syscall.SIGTERM)
	_ = syscall.Kill(p.pid, syscall.SIGCONT)
	for deadline := time.Now().Add(portReclaimDaemonGrace); time.Now().Before(deadline); {
		if !portReclaimAlive(p) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	_ = syscall.Kill(p.pid, syscall.SIGKILL)
	for deadline := time.Now().Add(portReclaimDaemonGrace); time.Now().Before(deadline); {
		if !portReclaimAlive(p) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return false
}

// portReclaimAlive reports that p is still the process the scan saw.
func portReclaimAlive(p portReclaimProc) bool {
	return closeAllSameProc(closeAllProc{pid: p.pid, start: p.start})
}

// portReclaimRestart starts the servers this start ended again, from the same
// program and arguments, in a session of their own so they outlive JukaHub's
// next game and its exit. A server already running — the port's own script may
// have started one on the way out (the OldBits launcher's trap restarts sshd) —
// is left alone, so no second daemon is started on a port that is taken.
func portReclaimRestart(r portReclaimResult) {
	running := map[string]bool{}
	for _, p := range portReclaimDaemonsScan() {
		running[p.label] = true
	}
	for _, p := range r.daemons {
		if p.exe == "" || len(p.argv) == 0 {
			continue
		}
		if running[p.label] {
			logInfo("portmaster", "%s already running again after the port", p.label)
			continue
		}
		// The daemon's own folder (a dropbear reads its host keys beside
		// itself), not JukaHub's.
		cmd := exec.Command(p.exe, p.argv[1:]...)
		cmd.Dir = filepath.Dir(p.exe)
		cmd.Env = os.Environ()
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		if err := cmd.Start(); err != nil {
			logWarn("portmaster", "%s not started again after the port: %v", p.label, err)
			continue
		}
		logInfo("portmaster", "%s started again after the port (pid %d)", p.label, cmd.Process.Pid)
		go func() { _ = cmd.Wait() }()
	}
}
