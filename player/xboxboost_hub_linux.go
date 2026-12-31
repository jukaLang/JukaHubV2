//go:build linux

package main

// xboxboost_hub_linux.go — the kernel half of xboxboost_hub.go: setpriority
// and ioprio_set behind the seams that file reads, and holding a game to the
// fast cluster. Everything that decides which thread moves, what it had and
// where it goes back to is in xboxboost_hub.go, without a build tag, so it is
// tested on a fake thread directory rather than only on a live /proc.
//
// Two things xboxboost_hub.go does on Linux, from 2026-11-21 ("improve
// performance even further"):
//
//   - JukaHub steps back: every thread of JukaHub's own process goes to nice
//     xboxBoostHubNice and the idle I/O class while a boosted game plays, so a
//     cover scan, a sync or a download that wakes in the background takes a
//     core and the card only when the game does not want them. Only threads
//     at a lower nice (or a busier I/O class) are moved, each one's value is
//     remembered, and the end of the game puts back exactly those still at
//     the boost's value — a worker that lowered itself on purpose (the library
//     index's CRC pass sits at nice 19, idle I/O) is never raised. Threads
//     Go starts during the game inherit the stepped-back values and are reset
//     to normal with the rest. JukaHub's own priority dies with it, so a crash
//     leaves nothing to put back — which is why the crash marker covers the
//     sysfs and Wi-Fi values and not these.
//   - the fast cluster: on a chip with two CPU clusters of different top
//     clocks (the Smart Pro S's A523: four Cortex-A55 at 2.0 GHz, four at
//     1.4 GHz), the game's first process is held to the faster cluster's
//     CPUs at its start, before it starts the emulator, which inherits that.
//     A scheduler that put the emulator's main thread on the slow cluster
//     loses a third of its speed there. One cluster (the A133P), or a fast
//     cluster under four CPUs, changes nothing.

import (
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

// init points xboxboost_hub.go's seams at the kernel.
func init() {
	xboxBoostThreadNiceSet = func(tid, nice int) error {
		return unix.Setpriority(unix.PRIO_PROCESS, tid, nice)
	}
	xboxBoostThreadIOPrioGet = func(tid int) (int, bool) {
		prio, _, errno := unix.Syscall(unix.SYS_IOPRIO_GET, 1, uintptr(tid), 0)
		return int(prio), errno == 0
	}
	xboxBoostThreadIOPrioSet = func(tid, prio int) error {
		if _, _, errno := unix.Syscall(unix.SYS_IOPRIO_SET, 1, uintptr(tid), uintptr(prio)); errno != 0 {
			return errno
		}
		return nil
	}
	xboxBoostThreadIOPrioBack = fastStartIOBack
}

// xboxBoostPin holds pid to the fast cluster; it returns the CPUs, or "" when
// nothing was pinned.
func xboxBoostPin(pid int) string {
	cpus := xboxBoostFastCPUs(cpufreqRoot)
	if len(cpus) == 0 || pid <= 0 {
		return ""
	}
	var set unix.CPUSet
	set.Zero()
	names := make([]string, 0, len(cpus))
	for _, c := range cpus {
		set.Set(c)
		names = append(names, strconv.Itoa(c))
	}
	if err := unix.SchedSetaffinity(pid, &set); err != nil {
		logInfo("xbox", "boost: could not hold the game to CPUs %s (%v)", strings.Join(names, ","), err)
		return ""
	}
	return strings.Join(names, ",")
}
