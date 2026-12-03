package main

// gamesuspend.go owns the "who draws to the screen" handshake between JukaHub
// and the full-screen processes it launches: games, emulators, ports, Wine
// apps and external app shortcuts.
//
// The bug it fixes is the launch blink on handheld firmwares. JukaHub and the
// child share one framebuffer, so while both keep presenting, the panel
// alternated between the JukaHub UI and the game. launch_handover_test.go
// documents the identical fight for the same framebuffer after a self-update.
// The rule here is simpler: while any screen-taking child is alive, the main
// loop must not present a single frame.
//
// The counter is atomic on purpose. Every launch site records a start once its
// child has actually started, and the child's Wait goroutine records the exit,
// so both writes happen off the render thread. No lock is involved, which
// means the normal path cannot deadlock: the render thread only ever takes a
// load, and a goroutine that exits late can delay the counter falling to zero,
// never block the loop.
//
// The same start/exit pair also keeps the live commands in a small registry.
// That registry is what lets quitting stop the game: if JukaHub exits while a
// child still owns the framebuffer, the firmware is left showing a frozen
// picture that ignores input, and every later launch inherits it. The registry
// is separate from the counter so the render-thread check stays a single
// atomic load.

import (
	"os/exec"
	"sync"
	"sync/atomic"
	"time"
)

// runningGameChildren counts screen-taking children that are alive right now.
var runningGameChildren atomic.Int32

// screenChildren holds the commands whose start was recorded, so an exit can
// stop them instead of leaving one alive over the framebuffer.
var screenChildren struct {
	mu   sync.Mutex
	cmds map[*exec.Cmd]struct{}
}

// screenChildAudio counts launches that have claimed the TrimUI sound device.
// Claiming it before cmd.Start matters: RetroArch can open ALSA as soon as it
// starts, before noteGameChildStarted runs. A failed start gives it back.
var screenChildAudio struct {
	mu       sync.Mutex
	count    int
	overlays int // alarms and Juka's in-game overlay borrowing paused-game audio
}

var screenChildAudioNeeded = IsTrimuiDevice

func screenChildStart(cmd *exec.Cmd) error {
	// A library launch's RetroArch settings, written as its hooks went, reach
	// the card in one go before the game reads them (racfgscope.go).
	raScopeBatchFlush()
	// Free memory for apps & games: leftovers end and idle servers and
	// JukaHub's helpers stop for the program, the swap goes on, and all of it
	// comes back when the screen is JukaHub's again (launchroom.go). Before
	// the sound and the display are handed over: a leftover may take a moment
	// to end.
	launchRoomBegin(cmd)
	if screenChildAudioNeeded() {
		screenChildAudio.mu.Lock()
		screenChildAudio.count++
		if screenChildAudio.count == 1 {
			audioRouteReleaseForChild()
		}
		screenChildAudio.mu.Unlock()
	}
	// On a KMSDRM display the game needs DRM master from its first frame
	// (drmhandoff.go; a no-op on the framebuffer models).
	drmHandoffRelease()
	if err := cmd.Start(); err != nil {
		screenChildAudioDone()
		if runningGameChildren.Load() == 0 {
			drmHandoffReacquire()
			// Nothing took the screen: what stopped for it comes back.
			launchRoomScreenFree()
		}
		return err
	}
	return nil
}

func screenChildAudioDone() {
	if !screenChildAudioNeeded() {
		return
	}
	screenChildAudio.mu.Lock()
	defer screenChildAudio.mu.Unlock()
	if screenChildAudio.count == 0 {
		return
	}
	screenChildAudio.count--
	if screenChildAudio.count == 0 {
		audioRouteResumeAfterChild()
	}
}

// An alarm or in-game overlay can borrow JukaHub's audio while the game is
// paused. They may overlap, so only the first borrow reopens the output and
// only the last return closes it before the game continues.
func screenChildAudioOverlayBegin() bool {
	if !screenChildAudioNeeded() {
		return false
	}
	screenChildAudio.mu.Lock()
	defer screenChildAudio.mu.Unlock()
	if screenChildAudio.count == 0 {
		return false
	}
	screenChildAudio.overlays++
	if screenChildAudio.overlays == 1 {
		// Music playing under the game keeps its shared output; the overlay
		// joins it there (musicgame.go).
		audioRouteBorrowForOverlay()
	}
	return true
}

func screenChildAudioOverlayEnd() {
	if !screenChildAudioNeeded() {
		return
	}
	screenChildAudio.mu.Lock()
	defer screenChildAudio.mu.Unlock()
	if screenChildAudio.overlays == 0 {
		return
	}
	screenChildAudio.overlays--
	if screenChildAudio.overlays == 0 && screenChildAudio.count > 0 {
		audioRouteReleaseForChild()
	}
}

// noteGameChildStarted records that a screen-taking child has started. Call
// the moment cmd.Start succeeded, so the main loop parks before the child's
// first frame.
func noteGameChildStarted(cmd *exec.Cmd) {
	runningGameChildren.Add(1)
	// Launch sites that start the child themselves still hand over DRM
	// master here (drmhandoff.go; only the first call per launch acts).
	drmHandoffRelease()
	// A manual core/tool install can still be downloading when the user starts a
	// game. Stop its transfer before it competes with the game's reads and GPU
	// work on the handheld; the install can be started again after play.
	if IsTrimuiDevice() && installBarCancelActive() {
		logInfo("handover", "paused an install because a game took the screen")
	}
	// The library's video snap would otherwise keep decoding under the game:
	// the parked main loop no longer runs the code that stops it.
	snapPreviewHalt()
	// The same goes for a video left playing (or floating) behind the launch.
	mediaStopForScreenChild()
	// And for Juka, mid-sentence (tts_api.go).
	jukaSpeakStop()
	// Background music lets go of the speaker at once (bgmusic.go).
	bgmHaltForGame()
	// The voice assistant's model, voice and CPU boost go too (voiceboost.go).
	voiceReleaseForGame()
	// Syncthing pauses every device until JukaHub is back (syncthing.go).
	syncthingKick()
	// A script's or pak's screenshot request file is watched while it runs
	// (launchscripts.go).
	shotRequestWatch()
	if cmd == nil {
		return
	}
	screenChildren.mu.Lock()
	if screenChildren.cmds == nil {
		screenChildren.cmds = make(map[*exec.Cmd]struct{}, 1)
	}
	screenChildren.cmds[cmd] = struct{}{}
	screenChildren.mu.Unlock()
	// Its session is watched for the Verified results (verified_observe.go).
	vfoChildStarted(cmd)
	// launch.sh stops it if JukaHub dies without doing so (crashreport.go).
	crashNoteScreenGroups()
}

// noteGameChildExited records that a screen-taking child is gone. Call from
// the goroutine that reaps the child. An unpaired or duplicate exit is
// tolerated: the count clamps at zero instead of turning the detection off
// forever for later launches.
func noteGameChildExited(cmd *exec.Cmd) {
	// Decrement-and-clamp as one compare-and-swap. The earlier Add(-1) followed
	// by Store(0) let a launch that started in between have its increment
	// overwritten, so the loop un-parked under a live game (a blink); worse, a
	// lost increment could later go negative and hide the next launch.
	for {
		cur := runningGameChildren.Load()
		next := cur - 1
		if next < 0 {
			next = 0
		}
		if runningGameChildren.CompareAndSwap(cur, next) {
			break
		}
	}
	// The last screen-taking child is gone, so JukaHub is on screen again: the
	// pollers that parked for the game (backgroundwork.go) refresh now. This is
	// deliberately before the registry cleanup below, so the wake does not
	// depend on the exit having been paired with a command. A wake while another
	// child still runs is not sent — the count above covers it.
	if runningGameChildren.Load() == 0 {
		// DRM master comes back; the render thread re-sets the mode before
		// its next frame (drmhandoff.go).
		drmHandoffReacquire()
		// The servers and helpers stopped for the program, the kernel's
		// values and the collector come back once no other one follows it
		// within a few seconds (launchroom.go) — whether it quit or crashed.
		launchRoomScreenFree()
	}
	if !gameScreenSuspended() {
		wakeForegroundWork()
		// RetroArch has written its config and gone: the keys JukaHub set for
		// the launch get the user's values back (racfgscope.go; never blocks).
		raScopeScreenFree()
		// A game that ended in its first seconds: the card's read-ahead and
		// JukaHub's threads come back now (faststart.go).
		fastStartScreenFree()
	}
	if cmd == nil {
		return
	}
	screenChildren.mu.Lock()
	delete(screenChildren.cmds, cmd)
	screenChildren.mu.Unlock()
	crashNoteScreenGroups()
}

// The settle delay covers the other half of the blink: the instant the child is
// reaped, the firmware may still be replacing the game's last frame with the
// panel's own. Drawing immediately painted the JukaHub UI over that and then
// over the restored frame, which read as a flash on the way back.
const screenSettleDelay = 300 * time.Millisecond

// screenGroupPoll is how often the reaper re-checks a launcher's process group,
// and screenGroupWatch bounds that wait so a stray daemon cannot keep the UI
// parked forever.
const (
	screenGroupPoll  = 200 * time.Millisecond
	screenGroupWatch = 8 * time.Hour
)

// screenChildReaped finishes a screen hand-off once cmd's Wait returned. A
// launcher script that backgrounds the emulator exits early, so the group is
// polled until it is empty; only then is the screen handed back, after a short
// settle. Call this instead of noteGameChildExited from the reaper goroutine.
func screenChildReaped(cmd *exec.Cmd) {
	if screenChildGroupAlive(cmd) {
		// Named in the log: a helper the script left running (a key mapper,
		// a watcher) keeps the screen parked too, which looks like a black
		// screen; Select + Start held ends the group (gameForceQuit).
		logInfo("handover", "launcher %d exited but its process group is still running (%s); keeping the screen parked",
			cmd.Process.Pid, screenChildGroupNames(cmd))
		deadline := time.Now().Add(screenGroupWatch)
		for screenChildGroupAlive(cmd) && time.Now().Before(deadline) {
			time.Sleep(screenGroupPoll)
		}
	}
	// How it ended, for the Verified results (verified_observe.go; never blocks).
	vfoChildReaped(cmd)
	time.Sleep(screenSettleDelay)
	noteGameChildExited(cmd)
	screenChildAudioDone()
}

// gameScreenSuspended reports whether a screen-taking child is live and the
// main loop must therefore stop presenting frames.
func gameScreenSuspended() bool {
	return runningGameChildren.Load() > 0 || foreignScreenSuspended()
}

// liveScreenChildren snapshots the children that have not been reaped yet.
func liveScreenChildren() []*exec.Cmd {
	screenChildren.mu.Lock()
	defer screenChildren.mu.Unlock()
	if len(screenChildren.cmds) == 0 {
		return nil
	}
	cmds := make([]*exec.Cmd, 0, len(screenChildren.cmds))
	for cmd := range screenChildren.cmds {
		cmds = append(cmds, cmd)
	}
	return cmds
}

// killScreenChildren stops every live child immediately. It never waits, so it
// is safe on the exit deadline where the whole point is to be gone.
func killScreenChildren() {
	for _, cmd := range liveScreenChildren() {
		// The group, not just the leader: a launcher that backgrounded the
		// emulator must not leave it holding the framebuffer after JukaHub is
		// gone, which shows as a frozen picture the firmware cannot clear.
		_ = screenChildKill(cmd)
	}
}

// stopScreenChildren asks every live child to quit, waits up to grace for the
// reapers to see them exit, then kills whatever is left. The wait is bounded
// and never joins a child's Wait goroutine, so a child that ignores the signal
// delays the exit by at most grace and cannot deadlock it.
func stopScreenChildren(grace time.Duration) int {
	cmds := liveScreenChildren()
	if len(cmds) == 0 {
		return 0
	}
	logInfo("exit", "stopping %d running child process(es) before handing the screen back", len(cmds))
	for _, cmd := range cmds {
		// Interrupt is what emulators treat as save-and-quit. Delivered to the
		// group so a wrapper's backgrounded emulator receives it too; not every
		// target has SIGTERM, and none of the emulators handle it differently.
		_ = screenChildSignal(cmd, screenSignalInterrupt)
		// A child paused under the game assistant (or the alarm) would sit out
		// the request until it was killed: it continues, and acts on it at
		// once. A running child ignores the continue.
		_ = alarmSignalChild(cmd, false)
	}
	deadline := time.Now().Add(grace)
	for time.Now().Before(deadline) {
		if len(liveScreenChildren()) == 0 {
			return len(cmds)
		}
		time.Sleep(25 * time.Millisecond)
	}
	for _, cmd := range liveScreenChildren() {
		if cmd.Process != nil {
			logInfo("exit", "child %d ignored the quit request; killing its group", cmd.Process.Pid)
			_ = screenChildKill(cmd)
		}
	}
	return len(cmds)
}
