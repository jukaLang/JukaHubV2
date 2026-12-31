//go:build linux

package main

// fwprocs_linux.go — fwprocs.go's /proc half: finding the firmware processes
// JukaHub does not use, recording how each ran, ending them, and starting
// them again.

import (
	"errors"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// fwProcsSupported: TrimUI handhelds, where the firmware runs these services
// and JukaHub runs as root.
func fwProcsSupported() bool {
	return IsTrimuiDevice()
}

// fwProcsScan lists the running firmware processes JukaHub does not use that
// can be started again from their own program, arguments, folder and
// environment. A network server with a connection open is in use and is left
// alone. One /proc walk; any goroutine.
func fwProcsScan() []fwProcsProc {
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
	var tcp []launchRoomTCP
	for _, name := range []string{"/proc/net/tcp", "/proc/net/tcp6"} {
		if data, err := os.ReadFile(name); err == nil {
			tcp = append(tcp, launchRoomParseTCP(data)...)
		}
	}
	var out []fwProcsProc
	for pid, st := range all {
		if pid <= 2 || never[pid] || st.kernel() || st.state == 'Z' || st.state == 'X' {
			continue
		}
		if !fwProcsCommCandidate(st.comm) {
			continue
		}
		p := launchRoomReadProc(pid)
		if len(p.argv) == 0 || p.uid != 0 {
			continue
		}
		label, ok := fwProcLabel(st.comm, p.argv, p.exe)
		if !ok {
			continue
		}
		if memFreeOurDescendant(pid) {
			continue // JukaHub's own Syncthing stops through syncthing.go
		}
		own := false
		for _, dir := range ownDirs {
			if p.exe != "" && strings.HasPrefix(p.exe, dir+"/") {
				own = true
			}
		}
		if own {
			continue
		}
		if launchRoomInUse(tcp, launchRoomSockets(pid)) {
			logInfo("fwprocs", "%s kept: a connection to it is open", label)
			continue
		}
		cmd := launchRoomRestartCommand(p.exe, p.argv, launchRoomSameFile, launchRoomExists)
		if len(cmd) == 0 {
			continue // no way to start it again: leave it running
		}
		info := fwProcSaved{Version: fwProcsStateVersion, Label: label, Comm: st.comm, Exe: p.exe, Args: cmd}
		dir := "/proc/" + strconv.Itoa(pid)
		if cwd, err := os.Readlink(dir + "/cwd"); err == nil && strings.HasPrefix(cwd, "/") && !strings.HasSuffix(cwd, " (deleted)") {
			info.Dir = cwd
		} else {
			info.Dir = "/"
		}
		if rawEnv, err := os.ReadFile(dir + "/environ"); err == nil {
			info.Env = launchRoomEnvClean(rawEnv)
		}
		out = append(out, fwProcsProc{pid: pid, start: st.start, info: info})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].pid < out[j].pid })
	return out
}

// fwProcsRunning reports whether a process with that comm or program runs now.
func fwProcsRunning(comm, exe string) bool {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return false
	}
	for _, e := range entries {
		if _, err := strconv.Atoi(e.Name()); err != nil {
			continue
		}
		dir := "/proc/" + e.Name()
		data, err := os.ReadFile(dir + "/stat")
		if err != nil {
			continue
		}
		st, ok := closeAllParseStat(data)
		if !ok || st.kernel() || st.state == 'Z' || st.state == 'X' {
			continue
		}
		if comm != "" && strings.EqualFold(st.comm, comm) {
			return true
		}
		if exe != "" {
			if target, err := os.Readlink(dir + "/exe"); err == nil && strings.TrimSuffix(target, " (deleted)") == exe {
				return true
			}
		}
	}
	return false
}

// fwProcsEnd stops the processes the scan found: SIGTERM (and SIGCONT, so a
// stopped one acts on it), SIGKILL for what is left after fwProcsGrace. Only
// while each is still the process the scan saw.
func fwProcsEnd(procs []fwProcsProc) {
	if len(procs) == 0 {
		return
	}
	ps := make([]closeAllProc, 0, len(procs))
	for _, p := range procs {
		ps = append(ps, closeAllProc{pid: p.pid, start: p.start, label: p.info.Label})
	}
	closeAllSignalProcs(ps, false)
	for deadline := time.Now().Add(fwProcsGrace); time.Now().Before(deadline) && closeAllProcsAlive(ps); {
		time.Sleep(20 * time.Millisecond)
	}
	if !closeAllProcsAlive(ps) {
		return
	}
	closeAllSignalProcs(ps, true)
	for i := 0; i < 25 && closeAllProcsAlive(ps); i++ {
		time.Sleep(20 * time.Millisecond)
	}
}

// fwProcsStart starts a recorded process again, detached from JukaHub so it
// outlives this exit.
func fwProcsStart(saved *fwProcSaved) error {
	if saved == nil || saved.Exe == "" || len(saved.Args) == 0 {
		return errors.New("no recorded firmware process")
	}
	cmd := exec.Command(saved.Args[0], saved.Args[1:]...)
	if saved.Dir != "" {
		cmd.Dir = saved.Dir
	}
	if len(saved.Env) > 0 {
		cmd.Env = saved.Env
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return err
	}
	return cmd.Process.Release()
}
