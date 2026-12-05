package main

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"runtime"
	"runtime/debug"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Adaptive frame rate controller
// ──────────────────────────────────────────────────────────────────────

// FrameRateMode represents the current rendering cadence.
type FrameRateMode int

const (
	FrameRateActive   FrameRateMode = iota // 60 fps – user is interacting
	FrameRateIdle                          // 30 fps – no input for a while
	FrameRateDeepIdle                      // 20 fps – no input for a long time
)

// frameProfile holds the render delay (ms) for each cadence mode.
type frameProfile struct {
	Active uint32
	Idle   uint32
	Deep   uint32
	// Burst is the shortest frame a short motion the eye follows may ask
	// for past Active (requestFrameBurst): the focus ring's bounce.
	Burst uint32
}

// frameProfileFor returns the cadence for the target platform. The handheld
// caps at 30fps: the TSP cannot sustain 60fps while drawing menus, the
// on-screen keyboard or decoded video, so the extra frames only cost battery
// and heat and make input feel later than it is. The one exception is the
// focus ring's bounce (Burst): a 300 ms move drawn at 30 fps is nine frames,
// and its overshoot and swing back fall into three of them — the "choppy
// bounce" Juka saw on the Smart Pro on 2026-11-17. For that third of a second
// the handheld draws as fast as it can, up to 60 fps.
func frameProfileFor(handheld bool) frameProfile {
	if handheld {
		return frameProfile{Active: 33, Idle: 42, Deep: 66, Burst: 16} // ~30 / 24 / 15 fps, bursts ~60
	}
	return frameProfile{Active: 16, Idle: 33, Deep: 50, Burst: 16} // ~60 / 30 / 20 fps
}

// delayFor returns the sleep for a mode. LowPower caps the cadence at the idle
// profile instead of the fastest one; it must never be passed to
// SetAnimationActive, which would turn the battery setting into 60fps.
func (p frameProfile) delayFor(mode FrameRateMode, lowPower bool) uint32 {
	if lowPower {
		return p.Idle
	}
	switch mode {
	case FrameRateActive:
		return p.Active
	case FrameRateIdle:
		return p.Idle
	default:
		return p.Deep
	}
}

// fps reports the approximate frames per second of a mode (for diagnostics).
func (p frameProfile) fps(mode FrameRateMode) int {
	d := p.delayFor(mode, false)
	if d == 0 {
		return 0
	}
	return int(1000 / d)
}

// FrameRateController dynamically adjusts the render delay based on user
// activity. On TSP (ARM64, battery-powered), slowing down when idle halves
// GPU/CPU utilisation and noticeably extends battery life.
type FrameRateController struct {
	mu              sync.Mutex
	lastInputTime   uint64
	idleThreshold   uint64 // ms before switching to Idle
	deepThreshold   uint64 // ms before switching to DeepIdle
	currentMode     FrameRateMode
	animationActive bool // transitions, hover anims, etc. keep the fastest mode
	lowPower        bool // user setting: always use the slowest cadence
	// performancePinned is the Performance power mode: never idle-throttle,
	// even when nothing has been touched for a while. It is a user choice
	// from quicksettings, not an animation trigger like animationActive.
	performancePinned bool
	profile           frameProfile
	// videoActive is a video on screen that is playing: it gets the active
	// cadence whatever the power setting, or a 30 fps clip judders at 24.
	videoActive bool
	// gameActive is an arcade minigame being played (games.go). It is the one
	// answer both halves of the frame decision need: dirty-frame presentation
	// draws every iteration while it is set, and the main loop gives it the
	// same 60 fps budget as the hub's other real-time apps
	// (realtimeapps.go). Without it the games fell to the 1 Hz idle redraw —
	// Flappy moved about a frame a second, so Juka asked why it was so slow
	// (2026-12-05).
	gameActive bool
	// backdropMS is what the moving pictures drawn in the last frame asked
	// for (requestFrameEvery): a new frame at least every backdropMS ms, 0
	// when nothing on screen moves by itself.
	backdropMS uint32
	// backdropPastLowPower is a request the Low Power setting does not cap
	// at its idle cadence (requestFrameEveryPastLowPower): the liquid
	// background's moving water.
	backdropPastLowPower bool
	// backdropBurst is a request that may pass the active cadence too, up
	// to profile.Burst (requestFrameBurst).
	backdropBurst bool
	// costMS is a running average of what a frame costs (Pace), and fast
	// whether it is low enough for Faster menus' 60 fps step (Delay): on at
	// frameFastMS or less, off again over frameSlowMS.
	costMS float64
	fast   bool
}

// Faster menus' 60 fps step (uiboost.go): frames this cheap hold 60 fps with
// room to spare; the gap between the two keeps one slow frame (a cover
// decoding) from flipping the cadence back and forth.
const (
	frameFastMS = 11.0
	frameSlowMS = 14.0
)

// NewFrameRateController creates a controller tuned for the given platform.
func NewFrameRateController() *FrameRateController {
	handheld := IsTrimuiDevice()
	fc := &FrameRateController{
		lastInputTime: sdl.GetTicks64(),
		currentMode:   FrameRateActive,
		profile:       frameProfileFor(handheld),
	}
	if handheld {
		fc.idleThreshold = 3000  // 3s → 24fps
		fc.deepThreshold = 10000 // 10s → 15fps
	} else {
		fc.idleThreshold = 5000
		fc.deepThreshold = 20000
	}
	return fc
}

// NotifyInput records that user input occurred, resetting the idle timer.
func (fc *FrameRateController) NotifyInput() {
	fc.mu.Lock()
	fc.lastInputTime = sdl.GetTicks64()
	if fc.currentMode != FrameRateActive {
		// Only waking from deep idle is logged: under Low Power (the handheld's
		// default) every press flipped Active ↔ Idle with two lines, and they
		// filled the recent log of every bug report (2026-11-25).
		if fc.currentMode == FrameRateDeepIdle {
			logDebug("framerate", "→ Active (%d fps)", fc.profile.fps(FrameRateActive))
		}
		fc.currentMode = FrameRateActive
	}
	fc.mu.Unlock()
	// The screen must show what this press changed, including presses that
	// arrive from outside SDL's event loop (the companion, voice, a VNC
	// click): dirty-frame presentation draws on the next iteration
	// (dirtyframe.go).
	frameMarkDirty()
	// Faster menus: the CPU speeds up for the frames this press asked for
	// (uiboost.go; a no-op off the handheld or with the row off).
	uiBoostNote(uiBoostPress)
}

// LastInput is the SDL tick of the last NotifyInput (0 on a nil controller).
func (fc *FrameRateController) LastInput() uint64 {
	if fc == nil {
		return 0
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.lastInputTime
}

// SetAnimationActive selects the fastest cadence while transitions or
// animations are running.
func (fc *FrameRateController) SetAnimationActive(active bool) {
	fc.mu.Lock()
	fc.animationActive = active
	fc.mu.Unlock()
}

// SetLowPower caps the cadence at the idle profile regardless of activity.
// This is what the LowPower setting means; it is not an animation trigger.
func (fc *FrameRateController) SetLowPower(low bool) {
	fc.mu.Lock()
	fc.lowPower = low
	fc.mu.Unlock()
} // SetPerformance pins the cadence at the active profile: the Performance
// power mode keeps the full frame rate even when the app sits idle.
func (fc *FrameRateController) SetPerformance(on bool) {
	fc.mu.Lock()
	fc.performancePinned = on
	fc.mu.Unlock()
}

// SetGameActive reports whether an arcade minigame is being played. nil-safe:
// the games call it from their tick without knowing whether the loop has a
// controller.
func (fc *FrameRateController) SetGameActive(on bool) {
	if fc == nil {
		return
	}
	fc.mu.Lock()
	fc.gameActive = on
	fc.mu.Unlock()
}

// GameActive reports whether a minigame is being played (false on a nil
// controller). Dirty-frame presentation asks: a game draws every frame.
func (fc *FrameRateController) GameActive() bool {
	if fc == nil {
		return false
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.gameActive
}

// SetVideoActive reports whether a playing video is on screen. The decoder
// hands the loop its newest frame, so the loop's cadence is the frame rate the
// viewer sees: idling down to 15 fps ten seconds into a film made it stutter.
func (fc *FrameRateController) SetVideoActive(on bool) {
	fc.mu.Lock()
	fc.videoActive = on
	fc.mu.Unlock()
}

// SetBackdropFrame reports what the moving pictures drawn in the frame just
// finished need: a new frame at least every ms milliseconds, or 0 when
// nothing moves by itself (adaptiveTick feeds it from requestFrameEvery). A
// moving backdrop is not someone using the screen, so it never shortens the
// cadence below the active one, and under Low Power it keeps the idle cadence
// — the cap that setting promises — but gets it whole (Pace): the liquid
// background's water stepped at 30 Hz but drawn at 15–24 fps moved in jerks,
// and an animated wallpaper of 25 frames a second played at 15. pastLowPower
// lifts that cap for the frame (requestFrameEveryPastLowPower): the moving
// water's request, which Low Power — the handheld's default — does not cap.
// burst lets the request pass the active cadence as well (requestFrameBurst).
func (fc *FrameRateController) SetBackdropFrame(ms uint32, pastLowPower, burst bool) {
	fc.mu.Lock()
	fc.backdropMS = ms
	fc.backdropPastLowPower = pastLowPower
	fc.backdropBurst = burst
	fc.mu.Unlock()
}

// BackdropRequested reports whether the pictures drawn in the last frame said
// something on screen moves by itself (requestFrameEvery). Dirty-frame
// presentation (dirtyframe.go) asks: a moving backdrop needs every frame.
func (fc *FrameRateController) BackdropRequested() bool {
	if fc == nil {
		return false
	}
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.backdropMS > 0
}

// backdropDelay folds a moving backdrop's request into the delay a mode gave:
// never faster than the active cadence (Burst for a burst request), never past
// Low Power's idle cap (the caller passes lowPower false for a request that
// may pass it), and never slower than the mode already was.
func (p frameProfile) backdropDelay(delay, want uint32, lowPower, burst bool) uint32 {
	if want == 0 {
		return delay
	}
	floor := p.Active
	if burst && p.Burst > 0 && p.Burst < floor {
		floor = p.Burst
	}
	want = max(want, floor)
	if lowPower {
		want = max(want, p.Idle)
	}
	return min(delay, want)
}

// uiBoostPressing reports whether the UI boost's real deadline is still in
// force. now is wall-clock milliseconds, matching uiBoostUntil (Unix nanos).
// Pure apart from the atomics, so the window can be tested without a frame.
func uiBoostPressing(nowMS uint64) bool {
	if !uiBoostOn.Load() || !uiBoostLive.Load() {
		return false
	}
	until := uiBoostUntil.Load()
	if until <= 0 {
		return false
	}
	return nowMS < uint64(until/int64(time.Millisecond))
}

// Delay returns the recommended ms to sleep this frame and updates the
// internal mode based on elapsed idle time.
func (fc *FrameRateController) Delay() uint32 {
	fc.mu.Lock()
	now := sdl.GetTicks64()
	elapsed := now - fc.lastInputTime
	animation := fc.animationActive
	lowPower := fc.lowPower
	pinned := fc.performancePinned
	video := fc.videoActive
	backdrop := fc.backdropMS
	backdropPast := fc.backdropPastLowPower
	backdropBurst := fc.backdropBurst
	fast := fc.fast

	fc.mu.Unlock()

	// Faster menus (uiboost.go): while the CPU boost is actually up Low
	// Power's cap is off and the active cadence may use Burst. The old
	// 1.5 s window missed the 4 s return and 6 s start holds, so menus fell
	// back to 24 fps while the chip was still boosted for the screen they
	// had just opened.
	pressing := uiBoostPressing(uint64(time.Now().UnixMilli()))
	capped := lowPower && !pressing

	var mode FrameRateMode
	switch {
	case pinned || video:
		// Performance, or a playing video: answer an idle query with the
		// fastest cadence.
		mode = FrameRateActive
	case capped && elapsed < fc.deepThreshold:
		mode = FrameRateIdle
	case animation || elapsed < fc.idleThreshold:
		mode = FrameRateActive
	case elapsed < fc.deepThreshold:
		mode = FrameRateIdle
	default:
		mode = FrameRateDeepIdle
	}

	fc.mu.Lock()
	if mode != fc.currentMode {
		// Into and out of deep idle only (see NotifyInput).
		if mode == FrameRateDeepIdle || fc.currentMode == FrameRateDeepIdle {
			logDebug("framerate", "→ %v (%d fps, idle %dms)", mode, fc.profile.fps(mode), elapsed)
		}
		fc.currentMode = mode
	}
	fc.mu.Unlock()

	if video {
		// Low Power's slower cadence is for menus; a clip shown at 24 of its
		// 30 frames a second judders, and the decoder is the real cost anyway.
		return fc.profile.Active
	}
	delay := fc.profile.delayFor(mode, capped)
	if pressing && fast && mode == FrameRateActive && fc.profile.Burst > 0 && uiBoostLive.Load() {
		delay = min(delay, fc.profile.Burst)
	}
	return fc.profile.backdropDelay(delay, backdrop, capped && !backdropPast, backdropBurst)
}

// CurrentMode returns the current frame rate mode (for diagnostics).
func (fc *FrameRateController) CurrentMode() FrameRateMode {
	fc.mu.Lock()
	defer fc.mu.Unlock()
	return fc.currentMode
}

// Pace returns how long the loop should sleep after a frame that took spent.
//
// While the user is pressing buttons, something animates, a video plays or
// the backdrop moves, the cadence is a frame budget: the frame's own cost
// comes out of it, so the handheld's 33 ms profile really is 30 fps. A plain
// sleep after the frame made it 33 ms plus the 10–20 ms the A53 spends
// drawing — about 20 fps while navigating. Once nothing is touched and
// nothing moves the sleep stays whole, which is the cheaper cadence idle
// screens are meant to have.
func (fc *FrameRateController) Pace(spent time.Duration) uint32 {
	fc.noteFrameCost(spent)
	delay := fc.Delay()
	fc.mu.Lock()
	busy := fc.animationActive || fc.performancePinned || fc.videoActive || fc.backdropMS > 0 ||
		sdl.GetTicks64()-fc.lastInputTime < fc.idleThreshold
	fc.mu.Unlock()
	if !busy || spent <= 0 {
		return delay
	}
	ms := uint32(spent / time.Millisecond)
	if ms >= delay {
		// The frame used the whole budget: yield for a moment so input and
		// the decoder goroutines still get the CPU.
		return 1
	}
	return delay - ms
}

// noteFrameCost folds one frame's cost into the running average Faster menus'
// 60 fps step reads (Delay): a screen whose frames take longer than that step
// allows keeps its 30 fps, and the average follows within a few frames.
func (fc *FrameRateController) noteFrameCost(spent time.Duration) {
	if spent <= 0 {
		return
	}
	ms := float64(spent) / float64(time.Millisecond)
	fc.mu.Lock()
	if fc.costMS <= 0 {
		fc.costMS = ms
	} else {
		fc.costMS += (ms - fc.costMS) * 0.2
	}
	switch {
	case !fc.fast && fc.costMS <= frameFastMS:
		fc.fast = true
	case fc.fast && fc.costMS > frameSlowMS:
		fc.fast = false
	}
	fc.mu.Unlock()
}

// ── Frame requests from moving pictures ─────────────────────────────────

// frameWant is the shortest frame interval anything drawn in the current
// frame asked for, and the frame (frameCount) it was asked in.
var frameWant struct {
	ms    uint32
	frame uint64
	// pastLowPower: a request of this frame may pass Low Power's cap
	// (requestFrameEveryPastLowPower).
	pastLowPower bool
	// burst: a request of this frame may pass the active cadence too
	// (requestFrameBurst).
	burst bool
}

// requestFrameEvery is how a picture that moves by itself — the liquid
// background's water, an animated wallpaper, the living background — asks
// the frame-rate governor for a new frame at least every ms milliseconds. It
// is asked from the draw, every frame the picture is drawn moving, so it only
// counts while the picture is on screen: a screen that stops drawing the
// backdrop (a video, a game, a full-screen page) stops asking, and so does a
// picture that has come to rest. 1 means as fast as the active cadence goes.
// The shortest request of the frame wins. Main thread only.
func requestFrameEvery(ms uint32) {
	if ms == 0 {
		ms = 1
	}
	if frameWant.frame != frameCount {
		// The frame's first request: what an earlier frame asked is over.
		frameWant.ms, frameWant.frame, frameWant.pastLowPower, frameWant.burst = ms, frameCount, false, false
	} else if frameWant.ms == 0 || ms < frameWant.ms {
		frameWant.ms = ms
	}
}

// requestFrameEveryPastLowPower is requestFrameEvery for the one picture the
// Low Power setting does not cap at its idle cadence: the liquid background's
// moving water (liquidbg.go). Low Power is the handheld's default, and the
// water at its 24 fps was the "slow framerate" a tester reported. The active
// cadence still bounds it, the idle screens' own budget (saver_power.go)
// still stretches the sleep, and under Battery Saver the water asks with
// requestFrameEvery and keeps the cap.
func requestFrameEveryPastLowPower(ms uint32) {
	requestFrameEvery(ms)
	frameWant.pastLowPower = true
}

// requestFrameBurst asks for frames as fast as the device can draw them, up to
// the profile's Burst (60 fps), past both Low Power's cap and the handheld's
// 30 fps active cadence: only for a short move the eye follows — the focus
// ring's bounce (homefocusglide.go), a third of a second per step. Battery
// Saver's frames ask with requestFrameEvery instead and keep their cap.
func requestFrameBurst() {
	requestFrameEveryPastLowPower(1)
	frameWant.burst = true
}

// adaptiveTick is this file's per-frame work on the main loop, once the
// frame is drawn and before its sleep is worked out: it hands the governor
// what the frame's moving pictures asked for, and now and then logs how much
// memory JukaHub uses. Modal loops (the on-screen keyboard, the shutdown
// card) present without coming here; what they ask for lands in the frame
// they return to.
func adaptiveTick() {
	want, past, burst := uint32(0), false, false
	if frameWant.frame == frameCount {
		want, past, burst = frameWant.ms, frameWant.pastLowPower, frameWant.burst
	}
	frameWant.ms, frameWant.pastLowPower, frameWant.burst = 0, false, false
	if frameRateCtrl != nil {
		frameRateCtrl.SetBackdropFrame(want, past, burst)
	}
	memoryLogTick(time.Now())
}

// The memory line (memstat.go) is logged a minute in, once startup has
// settled, and every five minutes after: often enough that a bug report's
// log shows what the app held, rare enough to cost nothing.
const (
	memLogFirst = time.Minute
	memLogEvery = 5 * time.Minute
)

var memLogNext time.Time

// memoryLogTick logs the memory line when it is due. Main thread: the
// texture caches it adds up are the render thread's.
func memoryLogTick(now time.Time) {
	if memLogNext.IsZero() {
		memLogNext = now.Add(memLogFirst)
		return
	}
	if now.Before(memLogNext) {
		return
	}
	memLogNext = now.Add(memLogEvery)
	logInfo("mem", "%s", memoryReportLine())
}

// ──────────────────────────────────────────────────────────────────────
// Memory pressure monitor (Linux /proc/meminfo)
// ──────────────────────────────────────────────────────────────────────

// MemoryPressureLevel indicates how much free RAM is left.
type MemoryPressureLevel int

const (
	MemNormal   MemoryPressureLevel = iota // >150 MB free
	MemWarning                             // 80–150 MB free
	MemCritical                            // <80 MB free
)

// memInfo caches parsed /proc/meminfo values. InactiveAnon, SwapTotal and
// SwapFree say what swap could take in (memSwapCreditMB, memswap.go).
type memInfo struct {
	MemTotal     uint64 // kB
	MemFree      uint64 // kB
	MemAvail     uint64 // kB
	Buffers      uint64 // kB
	Cached       uint64 // kB
	InactiveAnon uint64 // kB
	SwapTotal    uint64 // kB
	SwapFree     uint64 // kB
	Timestamp    time.Time
}

// MemoryMonitor periodically reads /proc/meminfo on Linux and exposes the
// current pressure level. On Windows (no /proc), it falls back to Go's
// runtime heap stats.
type MemoryMonitor struct {
	mu     sync.Mutex
	info   memInfo
	level  MemoryPressureLevel
	stopCh chan struct{}
}

// NewMemoryMonitor starts a background goroutine that polls memory every 5s.
func NewMemoryMonitor() *MemoryMonitor {
	mm := &MemoryMonitor{
		level:  MemNormal,
		stopCh: make(chan struct{}),
	}
	go mm.poll()
	return mm
}

func (mm *MemoryMonitor) poll() {
	ticker := time.NewTicker(5 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-mm.stopCh:
			return
		case <-ticker.C:
			mm.refresh()
		}
	}
}

func (mm *MemoryMonitor) refresh() {
	var info memInfo
	if runtime.GOOS == "linux" {
		info = readProcMeminfo()
	} else {
		// Fallback: use Go runtime stats as a rough proxy.
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		info.MemTotal = 1 << 30 // assume ~1 GB
		info.MemAvail = info.MemTotal - m.Sys/1024
		info.MemFree = info.MemAvail
	}
	info.Timestamp = time.Now()

	var level MemoryPressureLevel
	availMB := info.MemAvail / 1024
	switch {
	case availMB < 80:
		level = MemCritical
	case availMB < 150:
		level = MemWarning
	default:
		level = MemNormal
	}

	mm.mu.Lock()
	mm.info = info
	previousLevel := mm.level
	mm.level = level
	mm.mu.Unlock()

	if level != previousLevel {
		names := map[MemoryPressureLevel]string{MemNormal: "Normal", MemWarning: "Warning", MemCritical: "Critical"}
		logInfo("mem", "Pressure: %s (avail %d MB)", names[level], availMB)
	}
	// The same reading drives the automatic free-up and the swap setup
	// (memfree.go): no second /proc reader.
	memWatchTick(info)
}

// Level returns the current memory pressure level.
func (mm *MemoryMonitor) Level() MemoryPressureLevel {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	return mm.level
}

// AvailableMB returns the estimated available memory in MB.
func (mm *MemoryMonitor) AvailableMB() uint64 {
	mm.mu.Lock()
	defer mm.mu.Unlock()
	return mm.info.MemAvail / 1024
}

// Stop terminates the background polling goroutine.
func (mm *MemoryMonitor) Stop() {
	close(mm.stopCh)
}

// readProcMeminfo parses /proc/meminfo for key values.
func readProcMeminfo() memInfo {
	data, err := os.ReadFile("/proc/meminfo")
	if err != nil {
		return memInfo{}
	}
	return parseProcMeminfo(data)
}

// parseProcMeminfo reads the values memInfo keeps out of /proc/meminfo's
// "Name: value kB" lines. Pure.
func parseProcMeminfo(data []byte) memInfo {
	var info memInfo
	scanner := bufio.NewScanner(bytes.NewReader(data))
	for scanner.Scan() {
		parts := strings.Fields(scanner.Text())
		if len(parts) < 2 {
			continue
		}
		val, _ := strconv.ParseUint(parts[1], 10, 64)
		switch parts[0] {
		case "MemTotal:":
			info.MemTotal = val
		case "MemFree:":
			info.MemFree = val
		case "MemAvailable:":
			info.MemAvail = val
		case "Buffers:":
			info.Buffers = val
		case "Cached:":
			info.Cached = val
		case "Inactive(anon):":
			info.InactiveAnon = val
		case "SwapTotal:":
			info.SwapTotal = val
		case "SwapFree:":
			info.SwapFree = val
		}
	}
	return info
}

// ──────────────────────────────────────────────────────────────────────
// Adaptive eviction — clear caches under memory pressure
// ──────────────────────────────────────────────────────────────────────

// cacheEvictor rate-limits pressure cleanup. The main loop polls every ten
// frames, so without this a device sitting under MemCritical re-cleared every
// texture cache and ran a full GC several times a second: that was the hitch
// users saw when a transition happened while RAM was tight.
var cacheEvictor = &cachePressureEvictor{}

// evictUnderGame decides what a memory level does while a game owns the
// screen: only Critical clears JukaHub's caches, which is the memory a port
// running out of room then swaps for (JH-K7NKHB). Pure.
func evictUnderGame(level MemoryPressureLevel) bool { return level == MemCritical }

// evictUnderGameNow is the game branch of EvictCachesForPressure: the
// level, the evictor's cooldown and the full clear (evict) the caller
// supplies — the clock is passed in, so the branch runs in a test without
// SDL. A Warning level (or a Critical one with the assistant's overlay or a
// ringing alarm up) runs the light clear the hub can give back without
// drawing over the paused game. Main thread.
func evictUnderGameNow(level MemoryPressureLevel, nowMS uint64, evict func()) bool {
	if level != MemCritical && level != MemWarning {
		return false
	}
	if !cacheEvictor.shouldAct(level, nowMS) {
		return false
	}
	if gameAssistOverlayActive() || alarmFiringActive() {
		// The hub is drawing over a paused game: its text and shapes stay
		// (a game that runs with the assistant up keeps drawing them), and
		// at Critical what it never draws goes.
		if level != MemCritical {
			return false
		}
		logInfo("mem", "Critical while a game runs (the hub is drawing over it): clearing what it does not draw")
		gameLightEvict()
		return true
	}
	if level == MemWarning {
		// The report had 39 s between Warning and Critical: the light
		// clear here is what keeps the first long stop from being long.
		logInfo("mem", "Warning while a game runs: clearing what the hub can give back")
		gameLightEvict()
		return true
	}
	logTextureMemoryStats("game-critical-evict")
	logInfo("mem", "Critical while a game runs: clearing JukaHub's caches for it")
	evict()
	return true
}

// evictCachesUnderGame is the light clear a game's pressure gets: the byte
// caches, the page cache and the textures the hub draws no overlay with —
// not its text and shapes, and no redraw. Main thread.
func evictCachesUnderGame() {
	clearAppIconCache()
	clearChatImageCache()
	clearChatAvatarCache()
	clearThumbnailCache()
	clearThumbnailDataCache()
	conditionalCache.clear()
	visionCacheClear()
	pstoreTexClear()
	homebrewTexClear()
	browserClearPageCache()
	ClearBgGradientCache()
	gifWallShrinkForPressure()
}

// gameLightEvict is the light clear the branch runs (a seam for the test:
// the branch itself needs SDL's clock).
var gameLightEvict = evictCachesUnderGame

// pressureTick is the main loop's memory-pressure check: on the handheld,
// and once every ten iterations (EvictCachesForPressure's cadence). The
// drawing loop and the parked one call it alike, so a game's pressure is
// checked as the hub's own is (JH-K7NKHB). Main thread.
func pressureTick(mm *MemoryMonitor, frames uint64) bool {
	if !IsTrimuiDevice() || mm == nil || frames%10 != 0 {
		return false
	}
	return EvictCachesForPressure(mm)
}

// EvictCachesForPressure clears render caches proportional to the current
// memory pressure level. Returns true if any cache was evicted. A free-up
// on another goroutine (memfree.go) may ask for an eviction whatever the
// level: it runs first, here on the main thread, which owns the textures.
// A game owns the screen in the drawing loop's place (the parked loop,
// main.go), and only a Critical level clears the caches there
// (evictUnderGame).
func EvictCachesForPressure(mm *MemoryMonitor) bool {
	if want := memFreeTakeEvict(); want != 0 {
		if gameScreenSuspended() {
			// A port owns the device while it runs: the free-up's own teardown
			// and a GC would take RAM the port is about to use. The request
			// is answered so nothing waits on it; a Critical level still
			// clears the caches below, when that is what the port needs.
			memFreeEvictDone.Add(1)
			return false
		}
		if want >= memEvictFull {
			logInfo("mem", "Making room: clearing every texture and byte cache")
			evictAllCachesForPressure()
		} else {
			trimCachesForPressure()
		}
		memFreeEvictDone.Add(1)
		return true
	}
	if mm == nil {
		return false
	}
	// A port owns the device while it runs: no redraw and no GC — JukaHub is
	// the accessory (ports.go's prelaunch cleanup already gave back what it
	// could before the port was exec'd, prelaunch.go). Its caches stay while
	// the room looks enough (vram.go's hand-over frees nothing then), but a
	// Critical level clears them now: JH-K7NKHB's log shows Streets of Rage 4
	// running with 29 MB free two minutes in, JukaHub stopped eight times
	// (the longest 1m17s, the UI thread's gap 1m44s) and the card's swap
	// file taking the port's pages back at 27 MB/s — the hub's caches are
	// exactly the memory the port swaps for. A Warning level only says so.
	if gameScreenSuspended() {
		level := MemNormal
		if mm != nil {
			level = mm.Level()
		}
		if evictUnderGameNow(level, sdl.GetTicks64(), evictAllCachesForPressure) {
			// The freed heap leaves JukaHub's resident figure off the render
			// thread, as the hub's own Critical branch does.
			go debug.FreeOSMemory()
			return true
		}
		return false
	}
	level := mm.Level()
	if !cacheEvictor.shouldAct(level, sdl.GetTicks64()) {
		return false
	}
	switch level {
	case MemCritical:
		logTextureMemoryStats("critical-evict")
		logInfo("mem", "Critical: clearing every texture and byte cache")
		evictAllCachesForPressure()
		// Reclaim the freed heap off the render thread. runtime.GC() here used
		// to block the frame that was drawing a transition.
		go debug.FreeOSMemory()
		return true
	case MemWarning:
		logInfo("mem", "Warning: trimming text cache (50%%)")
		TrimTextCache(512 / 2) // keep only half
		return true
	}
	return false
}

// trimCachesForPressure is a free-up's light eviction (memEvictTrim): half
// the text cache and the byte caches, which are refetched rather than
// redrawn. Main thread.
func trimCachesForPressure() {
	TrimTextCache(512 / 2)
	clearThumbnailDataCache()
	conditionalCache.clear()
	visionCacheClear()
}

// evictAllCachesForPressure clears every texture and byte cache. Main thread.
func evictAllCachesForPressure() {
	ClearTextCache()
	// Shape textures hold the palette in their pixels just like text does.
	ClearShapeCache()
	ClearIconAtlas()
	// The gradient textures are the largest cached surfaces — free first.
	ClearBgGradientCache()
	// An animated wallpaper keeps only its first frame: its frames are up
	// to 40 MB of textures (gifwall.go).
	gifWallShrinkForPressure()
	clearHomeTextCache()
	clearThumbnailCache()
	// Launcher icons, chat images and avatars are textures too. Each was
	// bounded by a count alone until the cache-budget pass, so a launcher of
	// large icons or a chat of photos could hold megabytes under a cap that
	// only counted entries.
	clearAppIconCache()
	clearChatImageCache()
	clearChatAvatarCache()
	// The Ports Store's screenshots (ports_store_images.go) and Get
	// Homebrew's covers (homebrew_store_images.go).
	pstoreTexClear()
	homebrewTexClear()
	// The bytes side: downloaded thumbnail payloads waiting for the renderer,
	// and the validated feed bodies kept for conditional requests. Both are
	// refetchable, so dropping them costs a round trip, not state.
	clearThumbnailDataCache()
	conditionalCache.clear()
	visionCacheClear()
	// The page cache holds whole articles and their images. Dropping it
	// costs the user one refetch on Back, which beats being killed for RAM.
	browserClearPageCache()
}

// clearThumbnailCache destroys all cached thumbnail textures.
func clearThumbnailCache() {
	getThumbnailTextures().Clear()
}

// TrimTextCache reduces the text cache to at most keepEntries entries,
// evicting the oldest LRU entries first.
func TrimTextCache(keepEntries int) {
	if globalTextCache != nil {
		globalTextCache.TrimTo(keepEntries)
	}
}

// ──────────────────────────────────────────────────────────────────────
// Startup diagnostics — log device capabilities once
// ──────────────────────────────────────────────────────────────────────

// LogDeviceDiagnostics prints a one-time summary of the device's capabilities
// so TSP-specific tuning decisions are visible in logs.
func LogDeviceDiagnostics() {
	var m runtime.MemStats
	runtime.ReadMemStats(&m)

	logInfo("device", "Platform: %s | Arch: %s | CPUs: %d",
		runtime.GOOS, runtime.GOARCH, runtime.NumCPU())
	logInfo("device", "Heap: %d MB | Sys: %d MB | NumGC: %d",
		m.HeapAlloc/1024/1024, m.Sys/1024/1024, m.NumGC)

	if runtime.GOOS == "linux" {
		info := readProcMeminfo()
		logInfo("device", "RAM: %d MB total, %d MB available",
			info.MemTotal/1024, info.MemAvail/1024)
	}

	if IsTrimuiDevice() {
		logInfo("device", "TrimUI mode: text cache 512 entries, adaptive FPS enabled")
	} else {
		logInfo("device", "Non-TrimUI mode: text cache 2048 entries, standard FPS")
	}

	// Texture accounting starts near zero and grows as the user browses; the
	// baseline still proves the budgets are what this build expects.
	s := collectTextureMemoryStats()
	logInfo("tex", "startup: total=%d MB (text=%d, labels=%d, thumbs=%d, video-overlay=%d, frame=%d, ui-layer=%d)",
		s.Total()>>20, s.TextCache>>20, s.HomeText>>20, s.Thumbnails>>20, s.VideoOverlay>>20, s.VideoFrame>>20, s.UILayer>>20)
	logInfo("tex", "thumbnail texture budget: %d MB", thumbnailTextureBudgetBytes()>>20)
}

// renderPipeline is the one startup snapshot of what SDL actually handed us:
// the video backend in use, the 2D renderer and where its cost lands, and the
// largest texture the device accepts. On the A133P these four fields are the
// whole story of whether the shell runs on the GE8300 or silently fell back
// to software, which is why they are captured in one place and logged verbatim
// rather than inferred elsewhere.
type renderPipeline struct {
	VideoDriver  string
	Renderer     string
	Acceleration string // "gpu" or "software"
	MaxTexture   string // "WxH", or "unknown" when the query fails
	// TargetTextures tells us whether effects that render through a texture
	// can work. On the A523's Mali/DRM stack a silent "no" would be visible as
	// missing glass and animations, not as an error, so log it at startup.
	TargetTextures bool
}

// renderPipelineInfo reads the facts out of SDL. Extracted so the device
// build's values (and the software fallback path) can be verified against a
// real renderer in tests instead of only being eyeballed in a boot log.
func renderPipelineInfo(renderer *sdl.Renderer) renderPipeline {
	p := renderPipeline{Acceleration: "unknown", MaxTexture: "unknown"}
	p.VideoDriver = "unknown"
	if drv, err := sdl.GetCurrentVideoDriver(); err == nil {
		p.VideoDriver = drv
	}
	if renderer == nil {
		return p
	}
	if info, err := renderer.GetInfo(); err == nil {
		p.Renderer = info.Name
		p.MaxTexture = fmt.Sprintf("%dx%d", info.MaxTextureWidth, info.MaxTextureHeight)
		p.TargetTextures = info.Flags&sdl.RENDERER_TARGETTEXTURE != 0
		if info.Flags&sdl.RENDERER_SOFTWARE != 0 {
			p.Acceleration = "software"
		} else if info.Flags&sdl.RENDERER_ACCELERATED != 0 {
			p.Acceleration = "gpu"
		}
	}
	return p
}

// logRenderPipeline fires the structured "render pipeline" log line from the
// fact gathering above.
func logRenderPipeline(renderer *sdl.Renderer) {
	p := renderPipelineInfo(renderer)
	Log().Info("render pipeline",
		"video_driver", p.VideoDriver,
		"renderer", p.Renderer,
		"acceleration", p.Acceleration,
		"max_texture", p.MaxTexture,
		"target_textures", p.TargetTextures,
	)
}
