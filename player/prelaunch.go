package main

// prelaunch.go — making room for a port before it starts.
//
// On a 1 GB handheld JukaHub and the game are competing for the same RAM, and
// the kernel's low-memory killer answers that by freezing the hub — the user
// sees the UI stop for seconds at a time and reads it as the hub being slow.
// The hub cannot avoid being the smaller claim, but it can stop holding what it
// does not need: every texture and byte cache, the Go heap's free pages and the
// kernel's page cache are given back before the port is exec'd, and while the
// port runs the Go runtime is held to a small memory limit so it collects
// instead of growing. Whatever the kernel does after that is logged and
// reported, not hidden.
//
// The steps are the ones the launch's own boost already uses (xboxboost.go
// freeCaches / xboxBoostFreeOSMemory, memfree.go memFreeKernel); this file runs
// them earlier — right before the exec — and states what they gained, which is
// what a "the hub froze again" bug report needs to answer.

import (
	"fmt"
	"runtime/debug"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// portLaunchHeapLimit holds the Go runtime to this while a port runs: it
	// collects rather than grows (runtime/debug.SetMemoryLimit).
	portLaunchHeapLimit = 64 << 20
	// portLaunchFreeTargetMB is the room a port is assumed to need plus the
	// headroom that keeps the kernel from reaching for the hub: the 500 MB
	// budget ports are given plus 150 MB.
	portLaunchFreeTargetMB = 650
	// portLaunchSettle is the pause between the two collections, long enough
	// for the finalizers and the background sweeps to hand pages back.
	portLaunchSettle = 80 * time.Millisecond
	// portLaunchSampleEvery is how often the resident figure is sampled while
	// the port runs, for the peak in the diagnostics report.
	portLaunchSampleEvery = 2 * time.Second
)

// portMemReading is one pair of figures: what JukaHub holds and what the system
// has left to give.
type portMemReading struct {
	RSSMB  uint64
	FreeMB uint64
}

// portLaunchMemory records what the cleanup did, for the log, the toast and the
// diagnostics report.
type portLaunchMemory struct {
	before portMemReading
	after  portMemReading
	// kernel is whether the page cache was actually dropped (root and a
	// writable /proc).
	kernel bool
}

// tight reports whether the room left is under what the port is assumed to
// need plus headroom.
func (m *portLaunchMemory) tight() bool {
	return m != nil && m.after.FreeMB < portLaunchFreeTargetMB
}

// beforeLine is the first INFO line: what the hub held as the launch began.
func (m *portLaunchMemory) beforeLine() string {
	return fmt.Sprintf("before: JukaHub %d MB resident, %d MB free", m.before.RSSMB, m.before.FreeMB)
}

// afterLine is the second INFO line, with what the cleanup gave back. The page
// cache figure is the system's gain in free memory; the resident figure is the
// hub's own.
func (m *portLaunchMemory) afterLine() string {
	rss := uint64(0)
	if m.before.RSSMB > m.after.RSSMB {
		rss = m.before.RSSMB - m.after.RSSMB
	}
	cache := uint64(0)
	if m.after.FreeMB > m.before.FreeMB {
		cache = m.after.FreeMB - m.before.FreeMB
	}
	return fmt.Sprintf("after: JukaHub %d MB resident, %d MB free (freed %d MB resident, %d MB page cache)",
		m.after.RSSMB, m.after.FreeMB, rss, cache)
}

var (
	// portLaunchMemoryLast is the cleanup the running (or last) port got.
	portLaunchMemoryLast atomic.Pointer[portLaunchMemory]
	// portLaunchLimitHeld is whether the Go memory limit is still the launch's
	// small one, and portLaunchOldLimit what to put back (0 restores the
	// runtime's default, which is what an unset limit is).
	portLaunchLimitHeld atomic.Bool
	portLaunchOldLimit  atomic.Int64
	// portLaunchPeakMB is the highest resident figure seen while the port ran.
	portLaunchPeakMB   atomic.Uint64
	portLaunchSampling atomic.Bool
)

// portMemNow reads the two figures the prelaunch lines quote.
func portMemNow() portMemReading {
	st := readSelfMemory()
	return portMemReading{RSSMB: st.rss / (1 << 20), FreeMB: memAvailNowMB()}
}

// prepareForPortLaunch gives the port the RAM: the render caches, the Go heap's
// free pages and the kernel's page cache, then holds the runtime to a small
// memory limit for as long as the port runs. It logs the two INFO lines the
// report is read from, and warns when the room is still under the port's budget.
// Called on the launch path, immediately before the child is configured and
// exec'd; a no-op off the handheld.
func prepareForPortLaunch() {
	if P() == nil || (!IsTrimuiDevice() && !P().IsHandheld()) {
		return
	}
	if portLaunchLimitHeld.Load() {
		// A previous launch never restored (a crash path): put it back before
		// measuring, so "before" is the hub's own figure and not the last
		// port's budget.
		releasePortLaunchMemory()
	}
	m := &portLaunchMemory{before: portMemNow()}
	// The caches first: they are the largest thing the hub holds that the port
	// will never look at (adaptive.go). The launch path is the render thread's,
	// the same place the boost empties them.
	evictAllCachesForPressure()
	debug.FreeOSMemory()
	time.Sleep(portLaunchSettle)
	debug.FreeOSMemory()
	// Writing dirty pages out and dropping the clean cache turns MemAvailable's
	// promise into free pages now; it needs root, which the handheld has. It can
	// stall the UI thread, so run it with a 500 ms cap.
	type kres struct{ ok bool }
	kch := make(chan kres, 1)
	go func() { kch <- kres{ok: memFreeKernel()} }()
	select {
	case r := <-kch:
		m.kernel = r.ok
	case <-time.After(500 * time.Millisecond):
		logWarn("prelaunch", "memFreeKernel timed out")
		m.kernel = false
	}
	m.after = portMemNow()

	portLaunchOldLimit.Store(debug.SetMemoryLimit(portLaunchHeapLimit))
	portLaunchLimitHeld.Store(true)
	portLaunchMemoryLast.Store(m)
	portLaunchPeakMB.Store(m.after.RSSMB)
	startPortResidentSampler()
	// A launch's freezes are the next port's report, not the last one's.
	wakeFreezesReset()

	logInfo("prelaunch", "%s", m.beforeLine())
	logInfo("prelaunch", "%s", m.afterLine())
	if m.tight() {
		logWarn("prelaunch", "still tight: %d MB free (a port is given %d MB) — the kernel may stop JukaHub while it runs",
			m.after.FreeMB, portLaunchFreeTargetMB)
	}
}

// releasePortLaunchMemory restores the Go memory limit once the port is gone, so
// the hub may grow again for its own screens. Called from the port's wait
// goroutine.
func releasePortLaunchMemory() {
	if !portLaunchLimitHeld.Swap(false) {
		return
	}
	debug.SetMemoryLimit(portLaunchOldLimit.Load())
}

// startPortResidentSampler records the hub's peak resident figure while the port
// runs, so the report says what the kernel saw rather than only what the launch
// began with. It stops at the next launch or release.
func startPortResidentSampler() {
	if !portLaunchSampling.CompareAndSwap(false, true) {
		return
	}
	go func() {
		defer portLaunchSampling.Store(false)
		for portLaunchLimitHeld.Load() {
			if rss := readSelfMemory().rss / (1 << 20); rss > portLaunchPeakMB.Load() {
				portLaunchPeakMB.Store(rss)
			}
			time.Sleep(portLaunchSampleEvery)
		}
	}()
}

// portLaunchEnded is the launch's epilogue: the Go memory limit goes back, and a
// port that left the hub frozen for long enough tells the user once, so a stall
// is not read as the hub having been slow.
func portLaunchEnded(name string) {
	releasePortLaunchMemory()
	if msg, ok := wakeFreezePortNotice(name); ok {
		ShowToast(msg, ToastKindWarning)
	}
}

// portLaunchDiagnosticsLines are the report's memory lines: what the last launch
// freed, how often the kernel stopped the hub while it ran, and what the hub
// peaked at. Nothing when no port has been launched this session.
func portLaunchDiagnosticsLines() []string {
	m := portLaunchMemoryLast.Load()
	if m == nil {
		return nil
	}
	lines := []string{
		fmt.Sprintf("Port memory  : before %d MB free / hub %d MB, after cleanup %d MB free / hub %d MB",
			m.before.FreeMB, m.before.RSSMB, m.after.FreeMB, m.after.RSSMB),
	}
	if peak := portLaunchPeakMB.Load(); peak > 0 {
		lines = append(lines, fmt.Sprintf("Peak resident: %d MB during the last port", peak))
	}
	if f := wakeFreezesSummary(); f != "" {
		lines = append(lines, "LMK freezes  : "+f)
	}
	return lines
}

// ── The kernel stopping JukaHub while a port runs ─────────────────────────
//
// wake_resume.go notices the hub was stopped and the system kept running: on
// the handheld that is the low-memory killer freezing the hub because the port
// needs the RAM. Those freezes are the user's "low fps", so they are counted,
// logged at WARN and reported once after the port exits.

// wakeFreezeTally counts the freezes of one launch.
type wakeFreezeTally struct {
	mu      sync.Mutex
	count   int
	longest time.Duration
}

var wakeFreezes wakeFreezeTally

// wakeFreezeNote records one freeze of the hub. Any goroutine (the wake watcher
// calls it).
func wakeFreezeNote(d time.Duration) {
	if d <= 0 {
		return
	}
	wakeFreezes.mu.Lock()
	wakeFreezes.count++
	if d > wakeFreezes.longest {
		wakeFreezes.longest = d
	}
	wakeFreezes.mu.Unlock()
}

// wakeFreezesReset starts a launch's tally over.
func wakeFreezesReset() {
	wakeFreezes.mu.Lock()
	wakeFreezes.count = 0
	wakeFreezes.longest = 0
	wakeFreezes.mu.Unlock()
}

// wakeFreezesSummary is "8 during the last port (longest 1m17s)" for the
// diagnostics report, or "" when the hub was not stopped.
func wakeFreezesSummary() string {
	wakeFreezes.mu.Lock()
	defer wakeFreezes.mu.Unlock()
	if wakeFreezes.count == 0 {
		return ""
	}
	return fmt.Sprintf("%d during the last port launch (longest %s)", wakeFreezes.count,
		shortDuration(wakeFreezes.longest))
}

// wakeFreezePortNotice is the one-time message after a port exits. A freeze
// under ten seconds is not worth a card; a longer one explains the stall the
// user saw and says the port kept the screen — not that the game was
// unaffected: JH-K7NKHB's log shows the hub stopped eight times while the
// card's swap file took the port's pages back at 27 MB/s.
func wakeFreezePortNotice(name string) (string, bool) {
	wakeFreezes.mu.Lock()
	count, longest := wakeFreezes.count, wakeFreezes.longest
	wakeFreezes.mu.Unlock()
	if count == 0 || longest < 10*time.Second {
		return "", false
	}
	if name == "" {
		name = "the game"
	}
	return fmt.Sprintf("memory: the hub was paused %s while %s ran (longest %s) — %s kept the screen, and the hub gives its caches back when the room is short",
		pluralizeCount(count, "time", "times"), name, shortDuration(longest), name), true
}
