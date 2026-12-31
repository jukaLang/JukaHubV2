package main

// launchroom.go — Settings → Games & emulators → "Free memory for apps &
// games": the handheld handed to whatever JukaHub starts, and handed back.
//
// Juka (2026-12-02): "Improve launching and improve memory allocation when
// launching 3rd party apps...make sure swap space is used and all processes
// that are not necessary are killed (and enabled back when quit or
// crashed)". Everything JukaHub starts — an app from Apps or the App Center,
// a port, a Windows program under Wine, an Android game, an emulator, a game
// from the library — goes through gamesuspend.go's screen hand-over, so this
// takes part there, once per stretch of play: from the first program that
// takes the screen until the last one has gone, and launchRoomLinger more, so
// a game started straight after another does not stop and start everything
// in between.
//
// At the start (launchRoomBegin, just before the program starts):
//
//   - the processes are read once, before the program exists, so nothing of
//     it can be taken for one of them:
//   - an app or game no JukaHub of this run tracks (an emulator a crashed
//     JukaHub left, a port that outlived its script) ends for good, with the
//     rules and the polite-then-firm ending of "Close all apps & games"
//     (closeall.go), and before the program starts: a Wine server left behind
//     must be gone before a new Wine program looks for one;
//   - an idle background server stops until the program ends: SSH, FTP and
//     Telnet servers, Samba, SFTPGo, File Browser and a Syncthing that is not
//     JukaHub's own (launchRoomServerRules). Idle means no connection is open
//     to it (/proc/net/tcp): a server somebody is using right now is
//     necessary and stays. Its program, arguments, folder and environment
//     are kept so that it comes back exactly as it ran;
//   - what to put back is written to launchRoomScriptPath — a short sh
//     script — before a server is signalled, so it is put back whatever
//     stops first (below);
//   - on a goroutine, beside the program's own start: the swap goes on now
//     (zram where the kernel has it, the card's swap file when it is already
//     written: memSwapLaunch — nothing is written to the card under a game),
//     the kernel reclaims sooner (vm.watermark_scale_factor, and with zram a
//     swappiness that moves idle pages into it rather than dropping the
//     program's own), the servers above stop, JukaHub's own Syncthing stops
//     (syncthing.go), its idle helpers go (memFreeStopHelpers: a Piper voice,
//     the speech recognizer unless "Hey Juka" keeps it, the offline AI's
//     server, the video link prefetch, the media library scan) and its Go
//     heap is handed back and kept small (GOGC launchRoomGOGC);
//   - on the main thread, at the top of the first parked frame (main.go):
//     JukaHub's textures and byte caches are emptied and the kernel's page
//     cache dropped and compacted — except for a library game on a console
//     the handheld plays with room to spare, whose caches are only trimmed so
//     the menu is back at once (launchRoomTookScreen).
//
// When the last program has ended — it quit or it crashed — and
// launchRoomLinger has passed, the script runs: each server that is not
// running again by itself starts from its own program, arguments, folder and
// environment (in the system's mount namespace when JukaHub runs in JukaHub
// OS's own, where nsenter is there), and each kernel value that still holds
// what was written goes back. JukaHub's Syncthing starts again and its
// collector gets its setting back. If JukaHub quits first, its exit hook runs
// the script; if it is killed, launch.sh runs it once JukaHub is gone; and a
// script still there at the next start runs then (launchRoomRecover).
//
// What is never touched: init and the kernel's threads, JukaHub and every
// process above it (launch.sh, the firmware's menu, the shell a session came
// in through), JukaHub's own process group and helpers, the processes
// launch.sh paused, a process another user runs, the firmware's input, audio,
// Wi-Fi, Bluetooth and VPN daemons, and any process whose name is in neither
// table. On by default on the TrimUI handhelds (1 GB); the row shows there
// only, and a PC's processes are its owner's. JUKAHUB_LAUNCH_ROOM=0 turns it
// off for a run.

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// launchRoomSetting is the Settings switch.
	launchRoomSetting = "launchFreeMemory"
	// launchRoomLinger is how long after the last program the session waits
	// before it puts everything back: a game started from the menu at once is
	// the same stretch of play.
	launchRoomLinger = 3 * time.Second
	// launchRoomServerGrace is what a server gets to quit on SIGTERM before it
	// is killed: a daemon quits at once.
	launchRoomServerGrace = 400 * time.Millisecond
	// launchRoomGOGC is JukaHub's collector while a program plays: the heap
	// grows a quarter past what it holds instead of the handheld's 60 %.
	launchRoomGOGC = 25
	// launchRoomNoGC marks a session that did not change the collector.
	launchRoomNoGC = -2
	// launchRoomWatermark is vm.watermark_scale_factor while a program plays
	// (in ten-thousandths of the RAM: 1 %, about 10 MB on a 1 GB handheld,
	// against the kernel's 0.1 %): kswapd frees that much ahead of the
	// program's allocations instead of the program waiting for it.
	launchRoomWatermark = 100
	// launchRoomZramSwappiness is vm.swappiness while a program plays with
	// zram on: idle pages go into compressed RAM before the program's own
	// files are dropped and read from the card again.
	launchRoomZramSwappiness = 100
	// launchRoomHelperWait bounds the wait for another free-up's lock.
	launchRoomHelperWait = 2 * time.Second
	// launchRoomSwapWait is how long the log line waits for the swap.
	launchRoomSwapWait = 3 * time.Second
	// launchRoomRunWait bounds a run of the restore script.
	launchRoomRunWait = 10 * time.Second
	// launchRoomExitWait bounds it when JukaHub quits.
	launchRoomExitWait = 3 * time.Second
	// launchRoomRecoverWait bounds a start's wait for the restore an earlier
	// run left.
	launchRoomRecoverWait = 2 * time.Second
	// launchRoomKernelRecent: a page-cache drop this recent is not done again.
	launchRoomKernelRecent = 10 * time.Second
	// launchRoomHandoffSettle is how long a hand-off's scan waits after the
	// servers a lingering session put back were started again: each starts in
	// the background, and the scan must see it to stop it.
	launchRoomHandoffSettle = 300 * time.Millisecond
	// launchRoomSSHLabel names the SSH servers in launchRoomServerRules.
	launchRoomSSHLabel = "SSH server"
)

// launchRoomScriptPath is the restore script: in RAM, so a reboot (which
// starts every server and resets every kernel value anyway) takes it, and
// where launch.sh looks for it (LAUNCH_RESTORE). A variable for the tests.
var launchRoomScriptPath = "/tmp/jukahub-launch-restore.sh"

// launchRoomHandoffPath is a hand-off's restore script: the servers stopped
// for a game JukaHub closes for (oldbits_handoff.go), which the hand-off script
// starts again once the game ends (hakux_handoff.go's RESTORE). Not
// launchRoomScriptPath: launch.sh runs that one as soon as JukaHub has gone —
// before the game starts.
var launchRoomHandoffPath = "/tmp/jukahub-handoff-restore.sh"

// launchRoomVMRoot is where the kernel's memory values are (a variable for
// the tests).
var launchRoomVMRoot = "/proc/sys/vm"

// launchRoomServer is one background server a start stopped, and what it
// takes to start it again.
type launchRoomServer struct {
	pid     int
	start   uint64 // start time in clock ticks: guards against a reused PID
	label   string // what the log calls it
	comm    string // its name in the kernel, which the restore checks
	exe     string
	argv    []string
	workers []closeAllProc // the processes it started for itself, ended with it
	dir     string         // its working folder
	env     []string       // its environment, NAME=value
	cmd     []string       // the command line that starts it again
}

// launchRoomProc is what the server scan reads of one process.
type launchRoomProc struct {
	argv []string
	exe  string
	uid  int // -1 when unknown
}

// launchRoom is the session: one stretch of play.
var launchRoom struct {
	mu      sync.Mutex
	active  bool
	gen     uint64 // a new launch, and the end of a session, move it on
	label   string // the program, for the log
	since   time.Time
	light   bool // this launch is a library game the handheld plays with room to spare
	servers []launchRoomServer
	writes  []saverSysfsWrite
	gcPrev  int
	timer   *time.Timer
	work    chan struct{} // closed when this launch's background half is done
	status  string        // the row's second line
	hooked  bool          // the exit hook is registered (main thread)
}

var (
	// launchRoomSwitch is the row for goroutines: 0 not read yet (the
	// default counts), 1 off, 2 on. The main thread publishes it after the
	// first frame and on every change.
	launchRoomSwitch atomic.Int32
	// launchRoomDefault caches launchRoomDefaultOn: 0 unknown, 1 off, 2 on.
	launchRoomDefault atomic.Int32
	// launchRoomHolding is true from a session's start until its end; JukaHub's
	// Syncthing keeps away meanwhile (syncthing.go).
	launchRoomHolding atomic.Bool
	// launchRoomRecovering is the restore an earlier run left, while it runs.
	launchRoomRecovering atomic.Pointer[chan struct{}]
	// launchRoomEnvOff is JUKAHUB_LAUNCH_ROOM=0: off for this run.
	launchRoomEnvOff = os.Getenv("JUKAHUB_LAUNCH_ROOM") == "0"
)

func init() {
	// A program can start on a goroutine (a Windows one does): the row's
	// value is published for it from the main thread.
	deferStartupTask("launch-room", func() { launchRoomPublish(launchRoomEnabled(appConfig)) })
	gameLaunchRegisterStarted(launchRoomLibraryStarted)
}

// ── The switch ──────────────────────────────────────────────────────────────

// launchRoomSupported: TrimUI handhelds, where JukaHub runs as root and every
// process on the device serves the player.
func launchRoomSupported() bool {
	return runtime.GOOS == "linux" && IsTrimuiDevice()
}

// launchRoomDefaultOn is the switch's default: on with 1.5 GB of RAM or less
// (every TrimUI handheld has 1 GB). The RAM is read once.
func launchRoomDefaultOn() bool {
	switch launchRoomDefault.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	on := launchRoomSupported()
	if on {
		ram := deviceRAMMB()
		on = ram > 0 && ram <= memWatchSmallMB
	}
	v := int32(1)
	if on {
		v = 2
	}
	launchRoomDefault.Store(v)
	return on
}

// launchRoomEnabled reads the switch. Main thread (the config).
func launchRoomEnabled(c *Config) bool {
	def := launchRoomDefaultOn()
	if c == nil {
		return def
	}
	return customBool(c.Variables.Custom, launchRoomSetting, def)
}

// launchRoomPublish hands the switch to the goroutines.
func launchRoomPublish(on bool) {
	v := int32(1)
	if on {
		v = 2
	}
	launchRoomSwitch.Store(v)
}

// launchRoomOn reports whether a start takes the hand-over. Any goroutine.
func launchRoomOn() bool {
	if launchRoomEnvOff || !launchRoomSupported() {
		return false
	}
	switch launchRoomSwitch.Load() {
	case 1:
		return false
	case 2:
		return true
	}
	return launchRoomDefaultOn()
}

// launchRoomSettingsRow is Settings → Games & emulators → "Free memory for
// apps & games", below Extra memory (swap).
func launchRoomSettingsRow() setRow {
	return setRow{
		ID: launchRoomSetting, Label: "Free memory for apps & games", Kind: setKindToggle,
		Visible: func(*Config) bool { return launchRoomSupported() },
		Detail:  launchRoomSettingDetail,
		Get:     launchRoomEnabled,
		Set: func(c *Config, on bool) {
			setStoreBool(c, launchRoomSetting, on)
			launchRoomPublish(on)
			setToast("Free memory for apps & games: " + setOnOff(on))
		},
	}
}

// launchRoomSettingDetail is the row's second line: the last start's account,
// or what the switch does. Cheap: drawn every frame.
func launchRoomSettingDetail(c *Config) string {
	if !launchRoomEnabled(c) {
		return "Off: apps and games start beside everything already running"
	}
	launchRoom.mu.Lock()
	s := launchRoom.status
	launchRoom.mu.Unlock()
	if s != "" {
		return s
	}
	return "Idle servers and JukaHub's helpers stop while an app or game runs, and start again after"
}

func launchRoomSetStatus(s string) {
	launchRoom.mu.Lock()
	launchRoom.status = s
	launchRoom.mu.Unlock()
}

// ── A start ─────────────────────────────────────────────────────────────────

// launchRoomBegin is the hand-over's start: screenChildStart calls it just
// before a program takes the screen, on whichever goroutine starts it (the
// main thread for most). The process table is read here, before the program
// exists, and leftovers end here too; everything slow runs on a goroutine.
func launchRoomBegin(cmd *exec.Cmd) {
	if !launchRoomOn() {
		return
	}
	// A restore an earlier run left (launchRoomRecover) goes first: its
	// servers must be up before this start reads which ones run.
	if p := launchRoomRecovering.Load(); p != nil {
		select {
		case <-*p:
		case <-time.After(launchRoomRecoverWait):
		}
	}
	label := closeAllCmdLabel(cmd)
	before := memAvailNowMB()
	launchRoom.mu.Lock()
	if launchRoom.timer != nil {
		launchRoom.timer.Stop()
		launchRoom.timer = nil
	}
	fresh := !launchRoom.active
	if fresh {
		launchRoom.active = true
		launchRoom.since = time.Now()
		launchRoom.servers, launchRoom.writes = nil, nil
		launchRoom.gcPrev = launchRoomNoGC
	}
	launchRoom.gen++
	gen := launchRoom.gen
	launchRoom.label = label
	launchRoom.light = false
	done := make(chan struct{})
	launchRoom.work = done
	launchRoom.mu.Unlock()
	launchRoomHolding.Store(true)

	closed := launchRoomEndLeftovers()
	servers, kept := launchRoomServersScan()
	if len(servers) > 0 {
		launchRoom.mu.Lock()
		if launchRoom.active && launchRoom.gen == gen {
			launchRoom.servers = append(launchRoom.servers, servers...)
			launchRoomSaveScriptLocked()
		} else {
			servers = nil // the session ended meanwhile: nothing would put them back
		}
		launchRoom.mu.Unlock()
	}
	go launchRoomWork(gen, fresh, label, closed, servers, kept, before, done)
}

// launchRoomEndLeftovers ends the apps and games no JukaHub of this run
// tracks — closeall.go's scan, never one of JukaHub's own children — before
// the program starts, and names them. Rarely anything: a crashed run's
// emulator, a port that outlived its script, a Wine server left over.
func launchRoomEndLeftovers() []string {
	if !closeAllRunning.CompareAndSwap(false, true) {
		return nil // a "Close all apps & games" is doing just that
	}
	defer closeAllRunning.Store(false)
	var procs []closeAllProc
	for _, p := range closeAllScan(liveScreenChildren(), false) {
		if !memFreeOurDescendant(p.pid) {
			procs = append(procs, p)
		}
	}
	if len(procs) == 0 {
		return nil
	}
	var labels closeAllLabels
	for _, p := range procs {
		labels.add(p.label)
	}
	logInfo("mem", "closing what was left running before the start: %s", strings.Join(labels.list, ", "))
	closeAllEndProcs(procs)
	return labels.list
}

// launchRoomWork is a start's slow half, beside the program's own start: the
// swap, the kernel's values, the servers, JukaHub's own helpers and heap, and
// one log line for all of it. done closes when it is over.
func launchRoomWork(gen uint64, fresh bool, label string, closed []string, servers []launchRoomServer, kept []string, before uint64, done chan struct{}) {
	defer close(done)
	defer func() {
		if r := recover(); r != nil {
			logWarn("mem", "freeing memory for %s stopped: %v", label, r)
		}
	}()
	// The swap first, on its own: the program may need it in its first
	// seconds, and the kernel takes a moment to switch a big file on.
	swapNote := make(chan string, 1)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				swapNote <- fmt.Sprintf("not switched on (%v)", r)
			}
		}()
		swapNote <- memSwapLaunch()
	}()
	var parts []string
	if len(closed) > 0 {
		parts = append(parts, "closed "+strings.Join(closed, ", ")+" left running")
	}
	if fresh {
		if note := launchRoomTuneNow(gen); note != "" {
			parts = append(parts, note)
		}
	}
	var stopped []string
	if ended := launchRoomEndServers(servers); len(ended) > 0 {
		stopped = append(stopped, ended...)
	}
	parts = append(parts, kept...)
	if syncthingSnapshotNow().Phase == syncthingPhaseRunning {
		// Its worker stops it (syncthing.go): a program has the screen and
		// launchRoomHolding is set.
		syncthingKick()
		stopped = append(stopped, "JukaHub's Syncthing")
	}
	if len(stopped) > 0 {
		parts = append(parts, "stopped "+strings.Join(stopped, ", ")+" until it ends")
	}
	ctx, cancel := context.WithTimeout(context.Background(), launchRoomHelperWait)
	if memFreeLock(ctx) {
		helpers := memFreeStopHelpers(memFreeGame)
		memFree.mu.Unlock()
		if len(helpers) > 0 {
			parts = append(parts, strings.Join(helpers, ", ")+" stopped")
		}
	}
	cancel()
	debug.FreeOSMemory()
	if fresh {
		if note := launchRoomTightenGC(gen); note != "" {
			parts = append(parts, note)
		}
	}
	select {
	case note := <-swapNote:
		if note != "" {
			parts = append(parts, "swap: "+note)
		}
	case <-time.After(launchRoomSwapWait):
		parts = append(parts, "swap: still switching on")
	}
	after := memAvailNowMB()
	line := strings.Join(parts, "; ")
	if line == "" {
		line = "nothing else was running to stop"
	}
	logInfo("mem", "free memory for %s: %s; %d MB available (%d MB before)", label, line, after, before)
	what := "nothing else to stop"
	if n := len(stopped) + len(closed); n > 0 {
		what = closeAllJoinNames(append(append([]string(nil), stopped...), closed...), 2) + " stopped"
	}
	launchRoomSetStatus(fmt.Sprintf("Last start: %s · %s free", what, memShort(after<<20)))
}

// launchRoomLibraryStarted is the library's started hook (gamelaunch_hooks.go:
// the main thread, just after the game's process started): a game on a
// console the handheld plays with room to spare gets JukaHub's caches trimmed
// rather than emptied, so the menu is back at once after it.
func launchRoomLibraryStarted(game libraryGame, launcher string, cmd *exec.Cmd) {
	light := xboxBoostKindForGame(game) == xboxBoostNone
	launchRoom.mu.Lock()
	if launchRoom.active {
		launchRoom.light = light
	}
	launchRoom.mu.Unlock()
}

// launchRoomTookScreen is the main loop's call at the top of the first frame
// a program has the screen (main.go, beside vramGameTookScreen: nothing holds
// a texture there). JukaHub's textures and byte caches go, and the kernel's
// page cache after the servers have gone; a light library game with room to
// spare only trims them. Main thread.
func launchRoomTookScreen() {
	launchRoom.mu.Lock()
	active, light, gen, work, label := launchRoom.active, launchRoom.light, launchRoom.gen, launchRoom.work, launchRoom.label
	launchRoom.mu.Unlock()
	if !active {
		return
	}
	if light && memHeadroomMB(memWatchFloorMB+memWatchMarginMB) >= memWatchFloorMB+memWatchMarginMB {
		trimCachesForPressure()
		logDebug("mem", "free memory for %s: JukaHub's caches trimmed (a game the handheld plays with room to spare)", label)
		return
	}
	evictAllCachesForPressure()
	go launchRoomKernel(gen, work, label)
}

// launchRoomKernel drops the page cache and compacts memory once a start's
// servers are gone, unless the heavy-game boost does it (xboxboost.go),
// something else just did (a port's own clean-up before its start), or the
// program has already ended (the sync would only slow the menu down).
func launchRoomKernel(gen uint64, work chan struct{}, label string) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("mem", "dropping the page cache for %s stopped: %v", label, r)
		}
	}()
	if work != nil {
		select {
		case <-work:
		case <-time.After(launchRoomRunWait):
		}
	}
	if xboxBoostLive.Load() || time.Since(time.Unix(0, memFreeKernelAt.Load())) < launchRoomKernelRecent {
		return
	}
	launchRoom.mu.Lock()
	current := launchRoom.active && launchRoom.gen == gen
	launchRoom.mu.Unlock()
	if !current || !gameScreenSuspended() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), launchRoomHelperWait)
	defer cancel()
	if !memFreeLock(ctx) {
		return
	}
	before := memAvailNowMB()
	ran := memFreeKernel()
	if ran {
		memFree.kernelAt = time.Now()
	}
	memFree.mu.Unlock()
	if ran {
		logInfo("mem", "free memory for %s: JukaHub's caches emptied, page cache dropped and memory compacted: %d MB available (%d MB before)",
			label, memAvailNowMB(), before)
	}
}

// ── The kernel's values ─────────────────────────────────────────────────────

// launchRoomTunePlan is what a session writes, given the values the kernel
// holds now: the watermark scale up to launchRoomWatermark where it is lower,
// and with zram on, a swappiness of launchRoomZramSwappiness where it is
// lower. A value that cannot be read is left alone. Pure.
func launchRoomTunePlan(root, watermark, swappiness string, zram bool) []saverSysfsWrite {
	var plan []saverSysfsWrite
	if n, err := strconv.Atoi(strings.TrimSpace(watermark)); err == nil && n < launchRoomWatermark {
		plan = append(plan, saverSysfsWrite{Path: root + "/watermark_scale_factor",
			Original: strings.TrimSpace(watermark), Written: strconv.Itoa(launchRoomWatermark)})
	}
	if zram {
		if n, err := strconv.Atoi(strings.TrimSpace(swappiness)); err == nil && n < launchRoomZramSwappiness {
			plan = append(plan, saverSysfsWrite{Path: root + "/swappiness",
				Original: strings.TrimSpace(swappiness), Written: strconv.Itoa(launchRoomZramSwappiness)})
		}
	}
	return plan
}

// launchRoomTuneNow writes the session's kernel values, records what the
// kernel took (with what it held before) in the session and its restore
// script, and returns the log's account ("" when nothing changed). A value
// left behind by a crash in between is harmless and goes at the next boot.
func launchRoomTuneNow(gen uint64) string {
	zram := false
	for _, e := range memSwapList() {
		if e.zram() {
			zram = true
		}
	}
	plan := launchRoomTunePlan(launchRoomVMRoot, saverReadTrimmed(launchRoomVMRoot+"/watermark_scale_factor"),
		saverReadTrimmed(launchRoomVMRoot+"/swappiness"), zram)
	var made []saverSysfsWrite
	var notes []string
	for _, w := range plan {
		if err := os.WriteFile(w.Path, []byte(w.Written+"\n"), 0o644); err != nil {
			logDebug("mem", "free memory: %s left at %s (%v)", w.Path, w.Original, err)
			continue
		}
		if got := saverReadTrimmed(w.Path); got != "" {
			w.Written = got
		}
		made = append(made, w)
		notes = append(notes, filepath.Base(w.Path)+" "+w.Original+" → "+w.Written)
	}
	if len(made) == 0 {
		return ""
	}
	launchRoom.mu.Lock()
	if launchRoom.active && launchRoom.gen >= gen {
		launchRoom.writes = append(launchRoom.writes, made...)
		launchRoomSaveScriptLocked()
		launchRoom.mu.Unlock()
	} else {
		// The session ended meanwhile: put them back now.
		launchRoom.mu.Unlock()
		saverRestoreWrites(made)
		return ""
	}
	return "kernel reclaims sooner (" + strings.Join(notes, ", ") + ")"
}

// launchRoomTightenGC keeps JukaHub's heap small while a program plays,
// unless GOGC/GOMEMLIMIT came from the environment, the start-up's hold has
// the collector, or it is already as tight. It records what to put back and
// returns the log's account.
func launchRoomTightenGC(gen uint64) string {
	if os.Getenv("GOGC") != "" || os.Getenv("GOMEMLIMIT") != "" {
		return ""
	}
	startupGC.mu.Lock()
	held := startupGC.held && !startupGC.done
	startupGC.mu.Unlock()
	if held {
		return ""
	}
	prev := debug.SetGCPercent(launchRoomGOGC)
	if prev < 0 || prev <= launchRoomGOGC {
		debug.SetGCPercent(prev) // off, or already tighter: not ours to change
		return ""
	}
	launchRoom.mu.Lock()
	if !launchRoom.active || launchRoom.gen < gen {
		launchRoom.mu.Unlock()
		debug.SetGCPercent(prev)
		return ""
	}
	if launchRoom.gcPrev == launchRoomNoGC {
		launchRoom.gcPrev = prev
	}
	launchRoom.mu.Unlock()
	return fmt.Sprintf("JukaHub's heap kept small (GOGC %d → %d)", prev, launchRoomGOGC)
}

// launchRoomLoosenGC gives the collector its setting back, unless something
// else changed it meanwhile.
func launchRoomLoosenGC(prev int) {
	if prev == launchRoomNoGC {
		return
	}
	if cur := debug.SetGCPercent(prev); cur != launchRoomGOGC {
		debug.SetGCPercent(cur)
	}
}

// ── The end ─────────────────────────────────────────────────────────────────

// launchRoomScreenFree is noteGameChildExited's word once no program has the
// screen (and screenChildStart's after a start that failed): the session ends
// launchRoomLinger later, unless another program starts first. Any
// goroutine.
func launchRoomScreenFree() {
	launchRoom.mu.Lock()
	defer launchRoom.mu.Unlock()
	if !launchRoom.active {
		return
	}
	if launchRoom.timer != nil {
		launchRoom.timer.Stop()
	}
	gen := launchRoom.gen
	launchRoom.timer = time.AfterFunc(launchRoomLinger, func() { launchRoomEnd(gen, "it ended") })
}

// launchRoomEnd ends the session of generation gen and puts everything back,
// unless another program has the screen by now (its end comes back here).
func launchRoomEnd(gen uint64, why string) {
	if runningGameChildren.Load() > 0 {
		return
	}
	if t, ok := launchRoomTake(gen, false); ok {
		t.restore(why, launchRoomRunWait)
	}
}

// launchRoomTaken is an ended session's account, for its restore.
type launchRoomTaken struct {
	label   string
	since   time.Time
	servers []launchRoomServer
	writes  []saverSysfsWrite
	gcPrev  int
}

// launchRoomTake ends the session (of generation gen, or whichever is live
// with anyGen) and hands back what it holds. Its script stays until the
// restore has run, so a JukaHub killed in between still has launch.sh put
// everything back.
func launchRoomTake(gen uint64, anyGen bool) (launchRoomTaken, bool) {
	launchRoom.mu.Lock()
	defer launchRoom.mu.Unlock()
	if !launchRoom.active || (!anyGen && launchRoom.gen != gen) {
		return launchRoomTaken{}, false
	}
	t := launchRoomTaken{label: launchRoom.label, since: launchRoom.since,
		servers: launchRoom.servers, writes: launchRoom.writes, gcPrev: launchRoom.gcPrev}
	launchRoom.active = false
	launchRoom.servers, launchRoom.writes = nil, nil
	launchRoom.gcPrev = launchRoomNoGC
	if launchRoom.timer != nil {
		launchRoom.timer.Stop()
		launchRoom.timer = nil
	}
	launchRoom.gen++
	launchRoomHolding.Store(false)
	return t, true
}

// restore puts back what the session stopped and changed: the servers and
// the kernel's values through the same script launch.sh would run, then the
// collector and JukaHub's Syncthing. wait bounds the script. The script's
// file goes once it has run — unless a new session holds by then, whose own
// it may be (running one twice does no harm).
func (t launchRoomTaken) restore(why string, wait time.Duration) {
	var lines []string
	if len(t.servers) > 0 || len(t.writes) > 0 {
		out, err := launchRoomRunScriptText(launchRoomScript(t.servers, t.writes), wait)
		lines = out
		if err != nil {
			logWarn("mem", "putting back what %s's start stopped: %v", t.label, err)
		}
		launchRoom.mu.Lock()
		if !launchRoom.active {
			_ = os.Remove(launchRoomScriptPath)
		}
		launchRoom.mu.Unlock()
	}
	launchRoomLoosenGC(t.gcPrev)
	// Its worker starts it again now that nothing holds it.
	syncthingKick()
	summary := strings.Join(lines, "; ")
	if summary == "" {
		summary = "nothing to put back"
	}
	logInfo("mem", "free memory for %s over after %s (%s): %s", t.label, time.Since(t.since).Round(time.Second), why, summary)
}

// launchRoomShutdown is the exit hook: a session still on when JukaHub quits
// is put back now.
func launchRoomShutdown() {
	if t, ok := launchRoomTake(0, true); ok {
		t.restore("JukaHub is quitting", launchRoomExitWait)
	}
}

// launchRoomRecover runs a restore script an earlier run left — JukaHub was
// killed during an app and launch.sh did not run it — and registers the exit
// hook. main, at start-up, on the main thread; the script runs on a goroutine
// that a start waits for.
func launchRoomRecover() {
	if !launchRoom.hooked {
		launchRoom.hooked = true
		Cleanup = append(Cleanup, launchRoomShutdown)
	}
	if !launchRoomSupported() {
		return
	}
	p := launchRoomScriptPath
	if _, err := os.Lstat(p); err != nil {
		return
	}
	if !launchRoomScriptSafe(p) {
		logWarn("mem", "not running %s: it is not a file only JukaHub writes", p)
		return
	}
	done := make(chan struct{})
	launchRoomRecovering.Store(&done)
	go func() {
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				logWarn("mem", "putting back what an earlier run stopped: %v", r)
			}
		}()
		data, err := os.ReadFile(p)
		if err != nil {
			return
		}
		lines, err := launchRoomRunScriptText(string(data), launchRoomRunWait)
		if err != nil {
			logWarn("mem", "putting back what an earlier run stopped: %v", err)
		}
		launchRoom.mu.Lock()
		if !launchRoom.active {
			_ = os.Remove(p)
		}
		launchRoom.mu.Unlock()
		logInfo("mem", "put back what an app's start had stopped when JukaHub last quit: %s", strings.Join(lines, "; "))
	}()
}

// ── A game JukaHub closes for ───────────────────────────────────────────────

// launchRoomHandoffStop stops the background servers for a game JukaHub closes
// for (oldbits_handoff.go), the ones a start beside JukaHub would stop: SSH
// even with a connection open — an OldBits game's launcher refuses to start
// while it runs, and portreclaim.go ends it for every port beside JukaHub — and
// with all set (Free memory for apps & games) the other idle ones
// launchRoomServerRules names. What starts them again is written to
// launchRoomHandoffPath before any is signalled; the hand-off script runs it
// once the game ends. A session still holding — a game that ended a moment ago
// — puts back what it stopped first, or its restore would start a server again
// as JukaHub closes, under the next game; so does a restore an earlier hand-off
// left. It names what stopped. Main thread, before JukaHub quits.
func launchRoomHandoffStop(all bool) []string {
	if !launchRoomSupported() {
		return nil
	}
	launchRoomHandoffRecover()
	if t, ok := launchRoomTake(0, true); ok {
		t.restore("a game takes the handheld with JukaHub closed", launchRoomRunWait)
		if len(t.servers) > 0 {
			time.Sleep(launchRoomHandoffSettle)
		}
	}
	servers, kept := launchRoomServersScanFor(func(label string) bool { return label == launchRoomSSHLabel })
	var picked []launchRoomServer
	for _, s := range servers {
		if all || s.label == launchRoomSSHLabel {
			picked = append(picked, s)
		}
	}
	for _, line := range kept {
		if all || strings.HasPrefix(line, launchRoomSSHLabel) {
			logInfo("mem", "for the game JukaHub closes for: %s", line)
		}
	}
	if len(picked) == 0 {
		return nil
	}
	if !launchRoomWriteScript(launchRoomHandoffPath, launchRoomScript(picked, nil)) {
		return nil // nothing would start them again: they keep running
	}
	return launchRoomEndServers(picked)
}

// launchRoomHandoffRecover starts again the servers stopped for a game JukaHub
// closed for when the hand-off script was ended before it could (its restore
// script is still there), once that game is over. Any goroutine.
func launchRoomHandoffRecover() {
	p := launchRoomHandoffPath
	if _, err := os.Lstat(p); err != nil {
		return
	}
	if !launchRoomScriptSafe(p) {
		logWarn("mem", "not running %s: it is not a file only JukaHub writes", p)
		return
	}
	data, err := os.ReadFile(p)
	if err != nil {
		return
	}
	lines, err := launchRoomRunScriptText(string(data), launchRoomRunWait)
	if err != nil {
		logWarn("mem", "putting back what a game JukaHub closed for had stopped: %v", err)
	}
	_ = os.Remove(p)
	logInfo("mem", "put back what a game JukaHub closed for had stopped: %s", strings.Join(lines, "; "))
}

// ── The restore script ──────────────────────────────────────────────────────

// launchRoomSaveScriptLocked writes the session's restore script. Under
// launchRoom.mu.
func launchRoomSaveScriptLocked() {
	if !launchRoomWriteScript(launchRoomScriptPath, launchRoomScript(launchRoom.servers, launchRoom.writes)) {
		logWarn("mem", "free memory: what stops comes back only if JukaHub stays up")
	}
}

// launchRoomWriteScript writes a restore script to p: a new file (mode 0600,
// which launchRoomScriptSafe asks for) renamed over the old one, so launch.sh
// or a hand-off script never finds half of it. It reports whether p holds text.
func launchRoomWriteScript(p, text string) bool {
	f, err := os.CreateTemp(filepath.Dir(p), filepath.Base(p)+".*")
	if err != nil {
		logWarn("mem", "free memory: the restore script %s was not written (%v)", p, err)
		return false
	}
	tmp := f.Name()
	_, werr := f.WriteString(text)
	cerr := f.Close()
	if werr != nil || cerr != nil {
		_ = os.Remove(tmp)
		logWarn("mem", "free memory: the restore script %s was not written (%v %v)", p, werr, cerr)
		return false
	}
	if err := os.Rename(tmp, p); err != nil {
		_ = os.Remove(tmp)
		logWarn("mem", "free memory: the restore script %s was not written (%v)", p, err)
		return false
	}
	return true
}

// launchRoomScriptHead defines what the lines after it call: put (a kernel
// value back where it still holds what was written) and up (a server started
// again from its own program, folder and environment, unless it runs again
// already), in the system's mount namespace when the script runs in another
// and nsenter is there, in a session of its own when setsid is there.
const launchRoomScriptHead = `#!/bin/sh
# Written by JukaHub when an app or game started (launchroom.go): the servers
# it stopped and the kernel values it changed for it. JukaHub runs this when the
# app ends, launch.sh if JukaHub stopped first, and JukaHub's next start one
# left behind. Running it twice does no harm.
NS=
if command -v nsenter >/dev/null 2>&1 &&
	[ "$(readlink /proc/self/ns/mnt 2>/dev/null)" != "$(readlink /proc/1/ns/mnt 2>/dev/null)" ]; then
	NS="nsenter -t 1 -m --"
fi
SID=
command -v setsid >/dev/null 2>&1 && SID=setsid
put() {
	v=
	read -r v 2>/dev/null <"$1" || return 0
	[ "$v" = "$2" ] || return 0
	echo "$3" 2>/dev/null >"$1" && echo "put back ${1##*/} $3"
}
running() {
	for p in /proc/[0-9]*; do
		c=
		read -r c 2>/dev/null <"$p/comm" || continue
		[ "$c" = "$2" ] || continue
		[ "$(readlink "$p/exe" 2>/dev/null)" = "$1" ] && return 0
	done
	return 1
}
up() {
	label=$1 exe=$2 comm=$3 dir=$4
	shift 4
	if running "$exe" "$comm"; then
		echo "$label running again by itself"
		return 0
	fi
	(cd "$dir" 2>/dev/null || cd /; exec $SID $NS env -i "$@") </dev/null >/dev/null 2>&1 &
	echo "$label started again"
}
`

// launchRoomScript is the restore script for servers and writes: every word
// single-quoted (shellQuote), so nothing a server's command line or
// environment holds can run as a command of its own. Values newest first,
// as saverRestoreWrites does. Pure.
func launchRoomScript(servers []launchRoomServer, writes []saverSysfsWrite) string {
	var b strings.Builder
	b.WriteString(launchRoomScriptHead)
	for i := len(writes) - 1; i >= 0; i-- {
		w := writes[i]
		if w.Path == "" || w.Original == "" || w.Written == "" {
			continue
		}
		b.WriteString("put " + shellQuote(w.Path) + " " + shellQuote(w.Written) + " " + shellQuote(w.Original) + "\n")
	}
	for _, s := range servers {
		if len(s.cmd) == 0 || s.exe == "" || s.comm == "" {
			continue
		}
		dir := s.dir
		if dir == "" {
			dir = "/"
		}
		words := []string{"up", shellQuote(s.label), shellQuote(s.exe), shellQuote(s.comm), shellQuote(dir)}
		for _, kv := range s.env {
			words = append(words, shellQuote(kv))
		}
		for _, a := range s.cmd {
			words = append(words, shellQuote(a))
		}
		b.WriteString(strings.Join(words, " ") + "\n")
	}
	return b.String()
}

// ── Which servers (pure; the scan is launchroom_linux.go) ──────────────────

// launchRoomServerRules are the background servers a start may stop: what
// moves files or opens a shell over the network, which nothing on the
// handheld's screen needs while a program plays. Only these names are ever
// matched — the firmware's input, audio, Wi-Fi, Bluetooth and VPN daemons
// are in no table here.
var launchRoomServerRules = [...]closeAllRule{
	{"dropbear", '=', launchRoomSSHLabel},
	{"dropbearmulti", '=', launchRoomSSHLabel},
	{"sshd", '=', launchRoomSSHLabel},
	{"ftpd", '=', "FTP server"}, // BusyBox's
	{"ftpd", '$', "FTP server"}, // vsftpd, bftpd, pure-ftpd, proftpd, tftpd
	{"telnetd", '=', "Telnet server"},
	{"smbd", '=', "Samba"},
	{"nmbd", '=', "Samba"},
	{"sftpgo", '=', "SFTPGo"},
	{"filebrowser", '=', "File Browser"},
	{"syncthing", '=', "Syncthing"},
}

// launchRoomRuleLabel is the server a process name is, by the rules. Pure.
func launchRoomRuleLabel(name string) (string, bool) {
	lower := strings.ToLower(strings.TrimSpace(name))
	if lower == "" {
		return "", false
	}
	for _, r := range launchRoomServerRules {
		if closeAllRuleMatch(r, lower) {
			return r.label, true
		}
	}
	return "", false
}

// launchRoomCommCandidate reports whether a process's name in the kernel
// (comm, 15 characters at most) can be a server's: the scan reads a command
// line only for these. Pure.
func launchRoomCommCandidate(comm string) bool {
	if strings.EqualFold(strings.TrimSpace(comm), "tcpsvd") {
		return true
	}
	_, ok := launchRoomRuleLabel(comm)
	return ok
}

// launchRoomServerLabel names a background server a start may stop, from its
// name in the kernel (comm), its command line and its program. BusyBox's
// tcpsvd listens for another program and starts it per connection: it is
// the server it starts (tcpsvd running ftpd is the FTP server), and nothing
// when that program is not one. Pure.
func launchRoomServerLabel(comm string, argv []string, exe string) (string, bool) {
	names := []string{comm}
	if len(argv) > 0 {
		names = append(names, closeAllBase(argv[0]))
	}
	if exe != "" {
		names = append(names, closeAllBase(exe))
	}
	for _, n := range names {
		if strings.EqualFold(strings.TrimSpace(n), "tcpsvd") {
			for i := 1; i < len(argv); i++ {
				if label, ok := launchRoomRuleLabel(closeAllBase(argv[i])); ok {
					return label, true
				}
			}
			return "", false
		}
	}
	for _, n := range names {
		if label, ok := launchRoomRuleLabel(n); ok {
			return label, true
		}
	}
	return "", false
}

// launchRoomPickServers is the scan's decision over a process table: the
// servers launchRoomServerRules names — never a process in never (JukaHub,
// what runs above it, its own process group, what launch.sh paused), a
// kernel thread, a zombie, one of JukaHub's own (ours), one another user runs,
// or a worker (a process whose parent is a server: it ends with its master,
// among whose workers it is listed). Lowest PID first. Pure given read and
// ours.
func launchRoomPickServers(all map[int]closeAllStat, never map[int]bool,
	read func(pid int) launchRoomProc, ours func(pid int, exe string) bool) []launchRoomServer {
	seen := make(map[int]launchRoomProc)
	info := func(pid int) launchRoomProc {
		if p, ok := seen[pid]; ok {
			return p
		}
		p := read(pid)
		seen[pid] = p
		return p
	}
	server := func(pid int) (string, bool) {
		st, ok := all[pid]
		if !ok || st.kernel() || st.state == 'Z' || st.state == 'X' || !launchRoomCommCandidate(st.comm) {
			return "", false
		}
		p := info(pid)
		if len(p.argv) == 0 {
			return "", false
		}
		return launchRoomServerLabel(st.comm, p.argv, p.exe)
	}
	var out []launchRoomServer
	for pid, st := range all {
		if pid <= 2 || never[pid] {
			continue
		}
		label, ok := server(pid)
		if !ok {
			continue
		}
		if _, parent := server(st.ppid); parent && st.ppid > 1 {
			continue // a worker: its master is the server
		}
		p := info(pid)
		if p.uid != 0 || ours(pid, p.exe) {
			continue
		}
		out = append(out, launchRoomServer{pid: pid, start: st.start, label: label, comm: st.comm,
			exe: p.exe, argv: append([]string(nil), p.argv...)})
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && out[j].pid < out[j-1].pid; j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	for i := range out {
		for pid, st := range all {
			if st.ppid == out[i].pid && pid != out[i].pid && !st.kernel() && st.state != 'Z' && st.state != 'X' {
				out[i].workers = append(out[i].workers, closeAllProc{pid: pid, start: st.start, label: out[i].label})
			}
		}
	}
	return out
}

// launchRoomTCP is one socket of /proc/net/tcp or tcp6: its local port, its
// state (the kernel's TCP_* number) and its inode.
type launchRoomTCP struct {
	port  int
	state int
	inode uint64
}

const (
	launchRoomTCPEstablished = 0x01
	launchRoomTCPListen      = 0x0A
)

// launchRoomParseTCP reads /proc/net/tcp or /proc/net/tcp6: a header, then "sl
// local rem st tx:rx tr:when retrnsmt uid timeout inode …" with addresses as
// hex "ADDR:PORT" and the state in hex. Malformed lines are skipped. Pure.
func launchRoomParseTCP(data []byte) []launchRoomTCP {
	var out []launchRoomTCP
	for _, line := range strings.Split(string(data), "\n") {
		f := strings.Fields(line)
		if len(f) < 10 || !strings.HasSuffix(f[0], ":") {
			continue
		}
		i := strings.LastIndexByte(f[1], ':')
		if i < 0 {
			continue
		}
		port, e1 := strconv.ParseUint(f[1][i+1:], 16, 16)
		state, e2 := strconv.ParseUint(f[3], 16, 8)
		inode, e3 := strconv.ParseUint(f[9], 10, 64)
		if e1 != nil || e2 != nil || e3 != nil {
			continue
		}
		out = append(out, launchRoomTCP{port: int(port), state: int(state), inode: inode})
	}
	return out
}

// launchRoomSocketInode reads a /proc/PID/fd link of a socket: "socket:[N]".
// Pure.
func launchRoomSocketInode(link string) (uint64, bool) {
	const pre = "socket:["
	if !strings.HasPrefix(link, pre) || !strings.HasSuffix(link, "]") || len(link) <= len(pre)+1 {
		return 0, false
	}
	n, err := strconv.ParseUint(link[len(pre):len(link)-1], 10, 64)
	return n, err == nil
}

// launchRoomInUse reports whether a server whose sockets are inodes has a
// connection open: a socket established on a port it listens on. A server
// that listens on no TCP port is never in use by this measure. Pure.
func launchRoomInUse(tcp []launchRoomTCP, inodes map[uint64]bool) bool {
	ports := make(map[int]bool)
	for _, s := range tcp {
		if s.state == launchRoomTCPListen && inodes[s.inode] {
			ports[s.port] = true
		}
	}
	if len(ports) == 0 {
		return false
	}
	for _, s := range tcp {
		if s.state == launchRoomTCPEstablished && ports[s.port] {
			return true
		}
	}
	return false
}

// launchRoomEnvClean is a process's environment (/proc/PID/environ, NUL
// separated) as env(1) takes it: the NAME=value entries whose name is a
// shell name, in order. Pure.
func launchRoomEnvClean(raw []byte) []string {
	var out []string
	for _, kv := range strings.Split(string(raw), "\x00") {
		name, _, ok := strings.Cut(kv, "=")
		if ok && launchRoomEnvName(name) {
			out = append(out, kv)
		}
	}
	return out
}

// launchRoomEnvName reports a shell variable name: a letter or underscore,
// then letters, digits and underscores. Pure.
func launchRoomEnvName(s string) bool {
	if s == "" {
		return false
	}
	for i, r := range s {
		switch {
		case r == '_', r >= 'A' && r <= 'Z', r >= 'a' && r <= 'z':
		case i > 0 && r >= '0' && r <= '9':
		default:
			return false
		}
	}
	return true
}

// launchRoomMultiCall are programs that are several programs and pick one by
// the name they are started under, which a restart passes as the first
// argument instead.
var launchRoomMultiCall = map[string]bool{"busybox": true, "toybox": true, "dropbearmulti": true}

// launchRoomRestartCommand is the command line that starts a server again:
// its own command line when its first word is its program by another path
// (a BusyBox applet's link, which keeps the applet's name); for a multi-call
// program started by a bare name, the program with that name first; else its
// program with its arguments. A command line a process rewrote into a title
// ("sshd: /usr/sbin/sshd [listener]") keeps only the program. nil when
// nothing could start it safely: no program, a program that is gone, or
// one with a character env(1) or the script would misread. Pure given
// sameFile and exists.
func launchRoomRestartCommand(exe string, argv []string, sameFile func(a, b string) bool, exists func(p string) bool) []string {
	if exe == "" || len(argv) == 0 || strings.HasSuffix(exe, " (deleted)") || strings.ContainsAny(exe, "=\n") {
		return nil
	}
	first := argv[0]
	if strings.HasPrefix(first, "/") && sameFile(first, exe) && !strings.Contains(first, "=") {
		return append([]string(nil), argv...)
	}
	if strings.ContainsAny(first, " :") && !exists(first) {
		return []string{exe} // a process title over the command line
	}
	if launchRoomMultiCall[filepath.Base(exe)] {
		if name := closeAllBase(first); name != "" && name != filepath.Base(exe) {
			return append([]string{exe, name}, argv[1:]...)
		}
	}
	return append([]string{exe}, argv[1:]...)
}
