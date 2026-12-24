package main

// membudget.go — memory diagnostics and the manual "Free memory" action.
//
// It reads MemAvailable from /proc/meminfo and, when present, the process's
// cgroup memory limit (v2 memory.max/memory.current, v1
// memory.limit_in_bytes/memory.usage_in_bytes). The effective free memory is
// the smaller of the two. The manual "Free memory" action only pauses
// JukaHub's own background services and drops JukaHub-owned caches; it never
// touches system caches or a running game.

import (
	"fmt"
	"os"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	sessionpkg "jukahub/JukaHub/internal/session"
)

const liteManualPauseWindow = 60 * time.Second

// memBudgetReading is one memory budget sample, all in MB except the raw
// cgroup bytes are converted here.
type memBudgetReading struct {
	AvailMB        uint64
	RawAvailMB     uint64
	CgroupLimitMB  uint64
	CgroupUsedMB   uint64
	CgroupPresent  bool
	HasCgroupLimit bool
}

// parseCgroupLimit reads a cgroup memory limit file body. "max" or a very
// large number means no limit. Pure.
func parseCgroupLimit(body string) (limitBytes uint64, ok bool) {
	s := strings.TrimSpace(body)
	if s == "" || strings.EqualFold(s, "max") {
		return 0, false
	}
	v, err := strconv.ParseUint(s, 10, 64)
	if err != nil || v == 0 || v >= 1<<60 {
		return 0, false
	}
	return v, true
}

// parseCgroupUsage reads a cgroup memory usage file body in bytes. Pure.
func parseCgroupUsage(body string) (uint64, bool) {
	v, err := strconv.ParseUint(strings.TrimSpace(body), 10, 64)
	return v, err == nil
}

// readMemBudgetSample reads MemAvailable and any cgroup limit. The cgroup
// limit is consulted when it is at or below the system's total RAM; a limit
// higher than available system memory adds no useful information. Any
// goroutine; two to four small file reads.
func readMemBudgetSample(info memInfo) memBudgetReading {
	r := memBudgetReading{RawAvailMB: info.MemAvail / 1024, AvailMB: info.MemAvail / 1024}
	for _, p := range [][2]string{
		{"/sys/fs/cgroup/memory.max", "/sys/fs/cgroup/memory.current"},
		{"/sys/fs/cgroup/memory/memory.limit_in_bytes", "/sys/fs/cgroup/memory/memory.usage_in_bytes"},
	} {
		raw, err := os.ReadFile(p[0])
		if err != nil {
			continue
		}
		limit, ok := parseCgroupLimit(string(raw))
		if !ok {
			break
		}
		r.CgroupPresent = true
		r.CgroupLimitMB = limit >> 20
		if rawUse, err := os.ReadFile(p[1]); err == nil {
			if used, ok := parseCgroupUsage(string(rawUse)); ok {
				r.CgroupUsedMB = used >> 20
				r.HasCgroupLimit = true
				r.AvailMB = effectiveAvailMB(r.RawAvailMB, limit>>20, used>>20)
			}
		}
		break
	}
	return r
}

// effectiveAvailMB is the smaller of MemAvailable and the cgroup's remaining
// budget (limit - used), in MB. Pure; used to simulate a 1 GB cgroup in tests.
func effectiveAvailMB(rawAvailMB, limitMB, usedMB uint64) uint64 {
	avail := rawAvailMB
	if limitMB > 0 {
		var cgFree uint64
		if limitMB > usedMB {
			cgFree = limitMB - usedMB
		}
		if cgFree < avail {
			avail = cgFree
		}
	}
	return avail
}

// peakRSSMB reads the process's peak resident set size (VmHWM on Linux) in MB.
func peakRSSMB() uint64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(line, "VmHWM:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseUint(fields[1], 10, 64); err == nil {
					return kb / 1024
				}
			}
		}
	}
	return 0
}

// liteDiagnosticsLines are the memory lines in DiagnosticsText: effective free
// memory (with cgroup limit when present) and peak RSS.
func liteDiagnosticsLines() []string {
	r := readMemBudgetSample(readProcMeminfo())
	peak := peakRSSMB()
	var lines []string
	if r.AvailMB > 0 || r.RawAvailMB > 0 || r.CgroupPresent {
		free := fmt.Sprintf("Memory free  : %d MiB effective", r.AvailMB)
		if r.HasCgroupLimit {
			free += fmt.Sprintf(" · cgroup limit %d MiB, used %d MiB", r.CgroupLimitMB, r.CgroupUsedMB)
		}
		if r.AvailMB != r.RawAvailMB {
			free += fmt.Sprintf(" (MemAvailable %d MiB)", r.RawAvailMB)
		}
		lines = append(lines, free)
	} else {
		lines = append(lines, fmt.Sprintf("Memory free  : %d MiB", memAvailNowMB()))
	}
	if peak > 0 {
		lines = append(lines, fmt.Sprintf("Peak RSS     : %d MiB", peak))
	}
	return lines
}

// ── Manual "Free memory" action ──────────────────────────────────────────

var liteManual struct {
	mu     sync.Mutex
	status string
	until  time.Time
}

// liteFreeMemoryManual pauses JukaHub's own background services, drops
// JukaHub's caches (in memory and its cache database) and asks the kernel to
// return the Go heap's free pages. It never touches a running game or a system
// cache outside JukaHub's paths. Any goroutine.
func liteFreeMemoryManual() string {
	if gameScreenSuspended() || len(liveScreenChildren()) > 0 {
		return "A game or app is running; free memory waits until it closes"
	}
	before := memAvailNowMB()
	_, _ = sessionApplyBackgroundServices(sessionpkg.Action{
		Kind: sessionpkg.ActionBackground, Value: "pause",
		Services: []string{"indexing", "updates", "sync", "zeroconf"},
	})
	liteManual.mu.Lock()
	liteManual.until = time.Now().Add(liteManualPauseWindow)
	liteManual.mu.Unlock()
	time.AfterFunc(liteManualPauseWindow, func() {
		if gameScreenSuspended() {
			return
		}
		_, _ = sessionApplyBackgroundServices(sessionpkg.Action{
			Kind: sessionpkg.ActionBackground, Value: "resume",
			Services: []string{"indexing", "updates", "sync", "zeroconf"},
		})
	})
	cancelPrefetchWork()
	debug.FreeOSMemory()
	// JukaHub's own texture and byte caches are cleared on the main thread
	// (EvictCachesForPressure); the byte caches are also safe here.
	memFreeEvictCaches(true)
	debug.FreeOSMemory()
	clearThumbnailDataCache()
	browserClearPageCache()
	conditionalCache.clear()
	// The shared cache DB holds thumbnails and feed answers only; it lives
	// under JukaHub's own data/cache path.
	if db, err := openSharedCache("jukahub.cache"); err == nil {
		_ = cacheClear(db)
	}
	debug.FreeOSMemory()
	after := memAvailNowMB()
	freed := uint64(0)
	if after > before {
		freed = after - before
	}
	status := fmt.Sprintf("Freed %d MB · %d MB free", freed, after)
	liteManual.mu.Lock()
	liteManual.status = status
	liteManual.mu.Unlock()
	logInfo("mem", "manual free memory: %s (peak RSS %d MB)", status, peakRSSMB())
	return status
}

func liteManualStatus() string {
	liteManual.mu.Lock()
	defer liteManual.mu.Unlock()
	return liteManual.status
}

// ── Settings rows ────────────────────────────────────────────────────────

// freeMemorySettingsRow is Settings → Games & emulators → "Free memory".
func freeMemorySettingsRow() setRow {
	return setRow{
		ID: "freeMemory", Label: "Free memory", Kind: setKindAction,
		Detail: func(*Config) string {
			if s := liteManualStatus(); s != "" {
				return s + " · pauses background services for a minute"
			}
			return "Pause background services and drop JukaHub's caches · never touches a running game"
		},
		Open: func(*Config) {
			// The work takes a moment; the press answers at once.
			ShowToast("Freeing memory…", ToastKindInfo)
			go func() {
				msg := liteFreeMemoryManual()
				if tbmAvailable() {
					tbxPost(func() { ShowToast(msg, ToastKindInfo) })
				} else {
					logInfo("mem", "%s", msg)
				}
			}()
		},
	}
}

// tbmAvailable is a small guard so tests without the UI framework can call the
// action; it reports true in the built app.
func tbmAvailable() bool { return true }
