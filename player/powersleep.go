package main

// powersleep.go — putting the handheld to sleep from JukaHub (PWR-1).
//
// sleepNow is the one entry point: the power key (powerkey.go) calls it with
// "power-button", the in-game menu with "game-menu". It never blocks the
// caller — the work runs on its own goroutine, one sleep at a time — because
// the steps that matter can take seconds (a sync on a slow card) and the
// in-game menu calls it from the render thread.
//
// The order is the whole design:
//
//  1. Input is muted (powerSleepDropInput), so nothing pressed in a pocket, and
//     not the wake press either, reaches Home or a panel.
//  2. A running game, emulator, port or app is stopped (SIGSTOP to its process
//     group, the alarm's own helper alarmSignalChild), so its audio and its
//     game time freeze — unless something else already paused it: the in-game
//     menu / game assistant overlay and a ringing alarm own their pause, and a
//     group that is already stopped (/proc says "T") is left exactly as it is,
//     so waking never resumes a game under the in-game menu. Music playing in
//     JukaHub is paused the way the alarm pauses it.
//  3. The backlight goes off (devpower.go backlightOff, the display driver's
//     own switch on the TrimUI) and the disks are synced.
//  4. The next JukaHub alarm is put in the RTC's wakealarm, so a sleeping
//     device wakes up in time for it (JukaHub's alarms are its own timers; a
//     suspended process has none) — or, when it comes first, Power off after
//     sleeping's deadline, whose wake saves the game and powers the device
//     off, or sleeps again when it cannot (quickresume.go).
//  5. suspendDevice (lowbattery.go): "mem", else "freeze", with the
//     firmware's input daemon parked for it the way the stock sleep does it
//     (powerSleepSuspend, powerInputParkFlag). The write returns once the
//     device is awake again, and the daemon polls again at once.
//  6. Everything comes back in reverse: the RTC alarm is cleared, the
//     backlight returns to the level it had, the children JukaHub stopped (and
//     only those) continue, music resumes, and input stays muted a moment
//     longer so the wake press does not act on the screen.
//
// When the kernel refuses the suspend ("device or resource busy": a driver
// that is busy, mostly the Wi-Fi radio rejoining after the last wake) or comes
// straight back (a wakeup source fired at once), it is asked again, a moment
// apart, up to powerSleepTries times; before the second try Wi-Fi is switched
// off, as the stock firmware does for every sleep, and the wake switches it
// back on. The kernel's own log lines about the refusal go into JukaHub's log.
// After the last try the sleep becomes a screen-off sleep: backlight off and
// the game stopped until the next power press, with the kernel asked again
// every powerSleepRetryLater, and Power off after sleeping counting its dark
// minutes. That fallback needs the power-key watcher, since nothing else can
// wake it once input is muted; without the watcher the screen comes back with
// a toast instead of leaving a dark device that ignores every button.
//
// A run that ends in the middle of a sleep (a crash elsewhere in JukaHub, the
// out-of-memory killer) cannot give anything back itself: each step leaves a
// marker in the temp directory, and launch.sh (`JukaHub --sleep-restore`) or
// the next start switches the light, the input daemon and Wi-Fi back on
// (powerSleepLeftovers), so the stock menu never comes back on a dark panel
// with a parked pad.
//
// devpower.go's power card Sleep and Auto sleep come through here too
// (devSleepNow calls sleepNow), so there is one suspend and one set of wake
// rules; its per-frame backlight guard leaves the light off while
// powerSleepActive.
//
// Every step is undone by a deferred release, panic or not: a game is never
// left stopped and the screen is never left dark because one step failed —
// except behind the startup lock, which is about to own the screen; the unlock
// gives that one back (bootlock.go).
//
// Wi-Fi is switched off before the suspend on the Smart Pro S
// (powerSleepRadioFirst), and on the others only for a sleep whose suspend was
// refused (above); otherwise the driver handles the suspend itself. Either way wake_resume.go
// notices the gap and gets the network back (wifi_resume.go nudges a slow
// radio). Bluetooth is not touched: restarting it on a wake made the Brick
// Pro's stick reads time out and the kernel panic (nx-redux #258). The
// Bluetooth and PS wake code (bt*_*.go, psremote_wake.go) has no suspend hooks
// and needs none.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// powerSleepWakeMute is how long input stays muted after a wake: long
	// enough for the wake press's own release (and SDL's copy of it) to pass.
	powerSleepWakeMute = 700 * time.Millisecond
	// powerSleepAlarmLead is how early the RTC wakes the device before an
	// alarm, so JukaHub is running again when the minute comes.
	powerSleepAlarmLead = 20 * time.Second
	// powerSleepAlarmHorizon bounds the RTC alarm to the next day; alarms are
	// daily, so nothing further is ever the next one.
	powerSleepAlarmHorizon = 24 * time.Hour
	// powerSleepSpuriousWake is the least a real suspend lasts: a write that
	// returned sooner, with the clocks showing no time asleep, came straight
	// back (a wakeup source fired) and counts as a refused try.
	powerSleepSpuriousWake = time.Second
	// powerSleepTries is how many tries in a row the kernel gets before the
	// screen-off sleep takes over. A refusal is mostly a moment's trouble —
	// device logs show "write /sys/power/state: device or resource busy" on
	// the sleep after a wake, while Wi-Fi joins again — and NextUI's tg5040
	// suspend asks five times too.
	powerSleepTries = 5
	// powerSleepRetryGap is the dark pause between those tries; a power press
	// during it wakes the device as usual.
	powerSleepRetryGap = 2 * time.Second
	// powerSleepRetryLater is how often the screen-off sleep asks the kernel
	// again: whatever refused may have settled, and a real suspend draws a
	// fraction of what an awake device behind a dark panel does.
	powerSleepRetryLater = 2 * time.Minute
	// powerSleepFrameMS is the main loop's frame while a sleep has the panel
	// dark (saverFrameBudget): nobody sees a frame, and a screen-off sleep
	// can last hours.
	powerSleepFrameMS = uint32(500)
	// powerSleepRadioSettle is the pause after the station is taken down for a
	// refused suspend, so the driver has let the radio go before the next try.
	powerSleepRadioSettle = 500 * time.Millisecond
	// powerInputParkSettle is the pause after the firmware input daemon is
	// told to park, so a read it had under way ends before the suspend.
	powerInputParkSettle = 100 * time.Millisecond
	// sleepRestoreArg is `JukaHub --sleep-restore` (handleSleepRestoreCommand).
	sleepRestoreArg = "--sleep-restore"
)

// powerInputParkFlag is the stock firmware's own "suspending" flag: its keymon
// creates it as it blanks the screen for a sleep, and its input daemon
// (trimui_inputd) parks the threads that poll the pad and sticks for as long as
// it is there. A poll that runs into the suspend leaves a bus in the middle of
// a transfer, and the device never wakes up (the Brick Pro's i2c sticks: NextUI
// #836). A var so a test can point it at its own folder.
var powerInputParkFlag = "/tmp/system_suspend"

// powerInputParkedByUs is set when JukaHub raises powerInputParkFlag for a
// suspend of the sleep that is running, and cleared by that sleep's start and
// its wake check: the wake lowers a flag still up after it even when the marker
// that normally says whose it is was lost, because a parked daemon is a pad
// with no buttons (powerInputWakeCheck).
var powerInputParkedByUs atomic.Bool

// powerInputDaemons are the firmware input daemons that read powerInputParkFlag.
var powerInputDaemons = []string{"trimui_inputd", "tsp_inputd"}

// The markers of what a sleep switched off and its wake switches back on, in
// the temp directory (RAM on the handheld, empty at every boot). A run that
// ends in the middle of a sleep — a crash, a kill — leaves them, and the next
// start, or launch.sh at once through `JukaHub --sleep-restore`, puts back
// what they name (powerSleepLeftovers). The backlight's is devpower.go's. The
// sleep's own says a sleep was under way, and that the build that left it
// knows --sleep-restore: launch.sh never starts an older binary with a flag
// it would not know (it would start the whole UI).
func powerInputParkMarker() string  { return filepath.Join(os.TempDir(), "jukahub-system-suspend") }
func powerSleepRadioMarker() string { return filepath.Join(os.TempDir(), "jukahub-sleep-wifi-off") }
func powerSleepMarker() string      { return filepath.Join(os.TempDir(), "jukahub-sleep-active") }

// powerSleep is the state of the one sleep that can run at a time. Any
// goroutine.
var powerSleep struct {
	// active is set from sleepNow until everything has been given back.
	active atomic.Bool
	// screenOff is set while the sleep waits for a press with the kernel
	// not suspended: between refused tries, and in the screen-off sleep.
	screenOff atomic.Bool
	// muteUntil is a UnixNano before which SDL input is dropped.
	muteUntil atomic.Int64
	// wokeAt is when (monotonic, powerMonoNow) the last sleep ended, for the
	// power key's wake-press guard (powerkey.go); 0 before the first.
	wokeAt atomic.Int64
	// pressAt is when (monotonic, powerMonoNow) the power key was last
	// pressed during a sleep: the power-off deadline's wake checks that no
	// press woke the device (quickresume.go).
	pressAt atomic.Int64
	// wake is signalled by a power press while screenOff is up.
	wake chan struct{}
	once sync.Once
}

// powerSleepNextAlarm is the UnixNano of the next JukaHub alarm (0: none),
// kept by powerKeyTick on the main thread, where the alarm list lives, so the
// sleep goroutine never reads that list itself.
var powerSleepNextAlarm atomic.Int64

// sleepNow puts the device to sleep. source names the caller for the log
// ("power-button", "game-menu"). A second call while a sleep is running is
// ignored. Safe from any goroutine; never blocks.
func sleepNow(source string) {
	// The power key while music plays darkens the screen instead, and wakes
	// it again (quickresume.go).
	if source == "power-button" && quickMusicPowerKey() {
		return
	}
	if !powerSleepSupported() {
		showToast("Sleep is not available on this device", ToastInfo())
		return
	}
	// Stock keymon may already have the LCD dark while it tears down Wi-Fi
	// or retries a refused suspend. A second JukaHub sleep in that interval
	// would restore the backlight and rings before keymon is finished. Hold
	// the same short lock its key-down uses to claim the screen, so this check
	// and the active claim cannot cross that press's pending/park transition.
	powerKey.mu.Lock()
	if panelKeyStockPending.Load() != 0 || panelKeyFirmwareFlagUp() {
		powerKey.mu.Unlock()
		logDebug("sleep", "firmware power sleep is still handling the screen")
		return
	}
	if !powerSleep.active.CompareAndSwap(false, true) {
		powerKey.mu.Unlock()
		return
	}
	powerKey.mu.Unlock()
	// A flag a previous sleep left is the wake's to find, never this sleep's to
	// claim as its own (powerInputWakeCheck).
	powerInputParkedByUs.Store(false)
	powerSleep.once.Do(func() { powerSleep.wake = make(chan struct{}, 1) })
	// Drain a stale wake left by a press that arrived after the last sleep.
	select {
	case <-powerSleep.wake:
	default:
	}
	powerSleep.muteUntil.Store(math.MaxInt64)
	go powerSleepRun(source)
}

// powerSleepActive reports whether a sleep is running (being entered, asleep,
// or being undone).
func powerSleepActive() bool { return powerSleep.active.Load() }

// powerSleepWakeFromPress is the power key during a sleep: once the kernel has
// refused a suspend (screenOff) the press is the wake. It reports whether the
// press was taken as the wake.
func powerSleepWakeFromPress() bool {
	powerSleep.pressAt.Store(int64(powerMonoNow()))
	if !powerSleep.screenOff.Load() {
		return false
	}
	select {
	case powerSleep.wake <- struct{}{}:
	default:
	}
	return true
}

// powerSleepJustWoke reports whether the device woke from a JukaHub sleep
// within d.
func powerSleepJustWoke(d time.Duration) bool {
	at := powerSleep.wokeAt.Load()
	return at != 0 && powerMonoNow()-time.Duration(at) < d
}

// powerSleepDropInput is the main loop's filter, called for every SDL event
// before anything else sees it: while asleep, and for a moment after the
// wake, key, button, stick, touch and mouse presses are dropped. Window,
// quit and drop events always pass. Main thread.
func powerSleepDropInput(event sdl.Event) bool {
	// The music screen-off takes its own buttons (quickresume.go).
	if quickDarkDropInput(event) {
		return true
	}
	until := powerSleep.muteUntil.Load()
	if until == 0 || time.Now().UnixNano() >= until {
		return false
	}
	switch event.(type) {
	case *sdl.KeyboardEvent, *sdl.TextInputEvent, *sdl.ControllerButtonEvent, *sdl.ControllerAxisEvent,
		*sdl.JoyButtonEvent, *sdl.JoyAxisEvent, *sdl.JoyHatEvent, *sdl.MouseButtonEvent, *sdl.MouseWheelEvent,
		*sdl.TouchFingerEvent:
		return true
	}
	return false
}

// powerSleepHeld is what a sleep paused and must give back.
type powerSleepHeld struct {
	children []childHandle
	music    bool
}

// powerSleepRun is the sleep itself, on its own goroutine.
func powerSleepRun(source string) {
	var held powerSleepHeld
	lightOff := false
	clearRTC := func() {}
	// How long the kernel really slept, for the wake hooks (sleephooks.go).
	var sleptFor time.Duration
	suspended := false
	defer func() {
		if r := recover(); r != nil {
			logWarn("sleep", "sleep failed: %v", r)
		}
		// Undo in reverse; each step is safe to run after a partial entry, and
		// each is on its own (sleepWakeStep): an unrecovered panic in a
		// goroutine ends the process, so a step that panicked would otherwise
		// take the hub down mid-wake and skip every step after it.
		sleepWakeStep("clear the RTC alarm", clearRTC)
		if lightOff {
			sleepWakeStep("switch the backlight back on", backlightOn)
		}
		// Let the loop draw again only now, with the panel lit: a frame must
		// never be in flight while a GLES suspend is under way, and the wake's
		// first picture has to be a fresh one (panelpaint.go).
		sleepWakeStep("let the panel draw again", func() { panelPaintResume("the wake") })
		// The firmware's input daemon must poll again: a park flag still up is
		// a pad with no buttons (powerInputWakeCheck).
		sleepWakeStep("let the input daemon run again", powerInputWakeCheck)
		// The stick lights come back with the screen (ledsleep.go).
		sleepWakeStep("give the stick lights back", ledSleepWake)
		sleepWakeStep("leave the motor off", hapticsSilence)
		sleepWakeStep("start the game again", func() { powerSleepRelease(held) })
		powerSleep.screenOff.Store(false)
		powerSleep.wokeAt.Store(int64(powerMonoNow()))
		powerSleep.muteUntil.Store(time.Now().Add(powerSleepWakeMute).UnixNano())
		// The wake counts as input, so the idle screen does not start the
		// moment the device is back (devpower.go does the same).
		noteUserInputTime(time.Now())
		powerSleep.active.Store(false)
		go powerKeyReleaseAfterWake(powerKeyWakeGuard, powerKeyGrabMax)
		// The pollers parked behind the game or the dark screen refresh now
		// (backgroundwork.go); the wake watcher handles the network.
		wakeForegroundWork()
		// A hotspot the sleep turned off gives the radio back to Wi-Fi now
		// (hotspot.go; a no-op when there was none).
		hotspotAfterSleep()
		// Wi-Fi a refused suspend switched off comes back, on its own
		// goroutine (the driver may take a moment). Its marker says whether
		// one did, so a later refusal that found the radio already off
		// cannot lose it.
		if powerSleepRadioPending() {
			go powerSleepRadioOn("the wake")
		}
		// Everything is back: nothing for launch.sh to put back now.
		_ = os.Remove(powerSleepMarker())
		// Features that follow a wake (sleephooks.go), last.
		sleepWakeStep("run the wake's own steps", func() { sleepHooksRunWake(source, sleptFor, suspended) })
		// What the next report needs: whether the wake left the light on, the
		// input taking events again, the sleep over or the rings out of their
		// sleep look — a step above that left one behind says so here.
		logInfo("sleep", "%s", powerSleepEndNote(backlightIsOff.Load(), powerSleep.active.Load(),
			ledSleepDark.Load(), powerSleep.muteUntil.Load() > time.Now().Add(time.Second).UnixNano()))
	}()

	logInfo("sleep", "going to sleep (%s)", source)
	// A run that ends from here to the wake leaves this marker: launch.sh
	// then has `JukaHub --sleep-restore` put back what the sleep took.
	if devPowerSupported() {
		if err := os.WriteFile(powerSleepMarker(), []byte("1\n"), 0o600); err != nil {
			logWarn("sleep", "could not mark the sleep for launch.sh: %v", err)
		}
	}
	// Features that act while the game still runs (sleephooks.go).
	sleepHooksRunBefore(source)
	// Stock keymon must not take the wake press for a new sleep.
	powerKeyGrabForSleep(powerKeyStockKeymonRunning())
	// "Lock after sleep" goes up now, before the screen comes back (bootlock.go).
	bootLockNoteSleep()
	held = powerSleepHold()
	// A game stopped mid-rumble leaves the motor running (haptics.go).
	hapticsSilence()
	// A screen recording ends here (screenrec.go; never waits): ffmpeg is not
	// a held child, and across a suspend its wall-clock frames would jump.
	screenRecStop("the handheld went to sleep")
	// Park the GLES panel before the backlight goes: the PowerVR driver hangs
	// when the display is suspended under a frame in flight, which left the
	// Brick's lock screen up with a stopped clock and dead buttons. The sleep
	// keeps the gate parked through every suspend try and the whole screen-off
	// wait; the wake resumes it above (panelpaint.go).
	panelPaintPark("the sleep")
	// devpower.go's switch: the display driver's backlight on the TrimUI,
	// with a marker that lets the next start undo a light a crash left off.
	backlightOff(nil)
	lightOff = true
	// The stick lights go out with the screen, as in the stock sleep, and stay
	// out until the wake: the firmware lights them by itself after a refused
	// suspend (ledsleep.go).
	ledSleepEnter()
	// A hotspot ends before the sleep, with the screen already dark, and Wi-Fi
	// comes back with the wake (hotspotAfterSleep above; a no-op while off).
	hotspotBeforeSleep()
	// On the Smart Pro S the radio goes down before the first try, as for
	// every stock sleep, not only after a refused one: left up it can wake
	// the handheld by itself, which lights the screen again. The wake brings
	// it back (powerSleepRadioPending above).
	if powerSleepRadioFirst(DetectDevice()) {
		powerSleepRadioOff()
	}
	if err := syncDisks(); err != nil {
		logWarn("sleep", "sync before sleep failed: %v", err)
	}
	// Settings → Power off after sleeping: how long before the device wakes
	// itself to save the game and power off (quickresume.go). A sleep only
	// repeats when that wake could not, or need not, power off.
	deadline := quickSleepDeadline()
	// left is what remains of it: a wake the travel lock sends back to sleep
	// re-arms only the rest, so stray presses in a bag never postpone it, and
	// a screen-off sleep's dark minutes count too.
	left := deadline
	// failed counts the tries in a row that did not suspend (refused, or
	// straight back); powerSleepTries of them make the screen-off sleep.
	failed := 0
	for {
		clearRTC()
		clearRTC = powerSleepArmAlarm(left)
		// Only an alarm the RTC really holds now can, gone after the wake,
		// prove the RTC woke the device (quickSleepDeadlineWake).
		rtcArmed, _ := powerRTCAlarmPending()

		// Both clocks that count time asleep, before and after: the
		// difference is how long the device really slept (powerSleepSlept).
		// The kernel's log as it was, so a refusal's own lines can be told
		// from older ones (powerSleepNoteRefused).
		mark := powerSleepKernelMark()
		from := powerMonoNow()
		before := powerSleepReadClocks()
		err := powerSleepSuspend()
		after := powerSleepReadClocks()
		slept, measured := powerSleepSlept(before, after)
		woke := powerSleepWoke(err, slept, measured)
		switch {
		case !woke && err != nil:
			failed++
			powerSleepNoteRefused(failed, "the kernel did not suspend: "+err.Error(), mark)
		case !woke:
			failed++
			powerSleepNoteRefused(failed, "the device came straight back from suspend", mark)
		default:
			failed = 0
			if err != nil {
				// Some TrimUI kernels return an error from /sys/power/state
				// after a completed suspend. Retrying then treats the wake press
				// as another sleep and leaves the panel and input dark.
				logWarn("sleep", "the kernel reported %v after %s asleep; treating this as a wake", err, slept.Round(time.Second))
			}
			logInfo("sleep", "awake after %s%s", slept.Round(time.Second), powerSleepClockNote(before, after))
			sleptFor, suspended = sleptFor+slept, true
			powerKeyNoteOwnWake()
			// Woken by the power-off deadline, not by a press or an alarm:
			// the game is saved and the device powers off, or it sleeps on.
			if measured && quickSleepDeadlineWake(slept, left, from, rtcArmed) {
				switch quickSleepAtDeadline(&held) {
				case quickDeadlineSleepAgain:
					left = deadline
					continue
				case quickDeadlinePoweringOff:
					quickSleepAwaitPowerOff()
					return
				}
			}
			// The travel lock's re-sleep, here while a power off is due: its
			// own loop (travelLockKeepAsleep) arms no RTC, so the deadline
			// would be lost and the held game drained with the battery.
			if deadline > 0 && travelLockEngagedNow() && !travelLockAlarmNear() && !exitRequested.Load() {
				logInfo("sleep", "travel lock: woken with the FN switch locked, back to sleep")
				if left -= slept; left < time.Minute {
					left = time.Minute
				}
				continue
			}
			// With the FN switch holding the travel lock, a wake that is not an
			// alarm's goes straight back to sleep, still dark (travellock.go).
			if travelLockKeepAsleep() {
				return
			}
			// The kernel keeps coming straight back under the lock: the
			// screen-off sleep (which ignores the power press while locked).
			failed = powerSleepTries
		}
		// Not asleep. The screen stays dark meanwhile and a power press
		// wakes the device as from any sleep: a few tries a moment apart,
		// then the screen-off sleep, which asks the kernel again now and
		// then. From the first refusal on every press goes to the wait
		// (powerSleepWakeFromPress) until the wake clears it, also one read
		// while a later try is under way.
		powerSleep.screenOff.Store(true)
		wait := powerSleepRetryGap
		if failed >= powerSleepTries {
			if !powerKeyWatcherLive() {
				// Nothing could end a screen-off sleep: no dark device
				// that ignores every button.
				showToast("This device could not sleep", ToastWarn())
				return
			}
			if failed == powerSleepTries {
				logInfo("sleep", "screen-off sleep until the next power press (the kernel is asked again every %s)", powerSleepRetryLater)
			}
			wait = powerSleepRetryLater
			if deadline > 0 && left < wait {
				wait = max(left, time.Second)
			}
		}
		waitFrom := powerMonoNow()
		if powerSleepScreenOffWait(from, wait) {
			return
		}
		if failed == 1 {
			// The stock firmware takes Wi-Fi down for every sleep: a radio
			// busy with a scan, a join or a frame refuses (or ends) the
			// suspend. The wake switches it back on.
			powerSleepRadioOff()
		}
		if failed < powerSleepTries || deadline <= 0 {
			continue
		}
		// Power off after sleeping counts the screen-off sleep's dark minutes
		// too: a sleep the kernel never took must not run the battery flat
		// with the game held. Its wake saves the game and powers off, or
		// sleeps on (quickresume.go).
		if left -= powerMonoNow() - waitFrom; left > 0 {
			continue
		}
		logInfo("sleep", "the screen-off sleep reached the power-off time")
		switch quickSleepAtDeadline(&held) {
		case quickDeadlineSleepAgain:
			left = deadline
			continue
		case quickDeadlinePoweringOff:
			quickSleepAwaitPowerOff()
		}
		return
	}
}

// powerSleepWoke decides whether a suspend attempt really ended in a wake.
// The clocks take precedence over an error from /sys/power/state: on some
// kernels that write reports failure after the device has already slept.
// Without a usable clock, a successful write is the only evidence available.
func powerSleepWoke(err error, slept time.Duration, measured bool) bool {
	if measured {
		return slept >= powerSleepSpuriousWake
	}
	return err == nil
}

// powerSleepEndNote is the wake's last log line: whether the light is back, the
// input is taking events again, the sleep is over and the rings are out of the
// sleep look. A wake that leaves one of them behind says so, so a report of a
// device that "lags" or whose "controls don't work" after a sleep carries the
// state it ended in. Pure.
func powerSleepEndNote(lightOff, active, ledSleep, muted bool) string {
	light, input, sleep, lights := "back on", "taking events again", "over", "awake"
	if lightOff {
		light = "still off"
	}
	if muted {
		input = "still muted"
	}
	if active {
		sleep = "still running"
	}
	if ledSleep {
		lights = "still dark"
	}
	return "awake again: the backlight is " + light + ", the input is " + input +
		", the sleep is " + sleep + " and the stick lights are " + lights
}

// sleepWakeStep runs one step of a wake (powerSleepRun's deferred undo), keeping
// a panic in it from taking the rest with it: an unrecovered panic in a
// goroutine ends the whole process, so before this the wake would die at a
// panicking step and the steps after it — the screen, the lights, the games,
// the input, powerSleep.active — would never run. Sleep goroutine.
func sleepWakeStep(what string, fn func()) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("sleep", "the wake could not %s: %v", what, r)
		}
	}()
	fn()
}

// powerSleepScreenOffWait keeps the screen dark and the game stopped until the
// next power press, an alarm about to ring or a quit request — reported true,
// the wake — or until limit has passed (false: try the kernel again). The
// caller has raised powerSleep.screenOff, so a press read from then on lands
// in powerSleep.wake; one read since the monotonic time since but before that
// (while the kernel was busy refusing the suspend) is in pressAt, and wakes it
// at once: that press found no wait to end.
func powerSleepScreenOffWait(since, limit time.Duration) bool {
	if at := time.Duration(powerSleep.pressAt.Load()); at != 0 && at >= since && !travelLockEngagedNow() {
		logInfo("sleep", "woken by the power button")
		return true
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	timer := time.NewTimer(limit)
	defer timer.Stop()
	// The stick lights are looked at often right after a try, when the
	// firmware greets the refused suspend's resume, then now and then
	// (ledsleep.go).
	waitFrom := time.Now()
	lights := time.NewTimer(ledSleepCheckFast)
	defer lights.Stop()
	for {
		select {
		case <-lights.C:
			ledSleepKeepDark(true)
			next := ledSleepCheckSlow
			if time.Since(waitFrom) < ledSleepFastFor {
				next = ledSleepCheckFast
			}
			lights.Reset(next)
		case <-powerSleep.wake:
			if travelLockEngagedNow() {
				logInfo("sleep", "travel lock: power press ignored, the FN switch is locked")
				continue
			}
			logInfo("sleep", "woken by the power button")
			return true
		case <-timer.C:
			return false
		case <-ticker.C:
			if exitRequested.Load() {
				return true
			}
			if at := powerSleepNextAlarm.Load(); at > 0 && time.Until(time.Unix(0, at)) <= powerSleepAlarmLead {
				logInfo("sleep", "woken for an alarm")
				return true
			}
		}
	}
}

// powerSleepNoteRefused logs a try that did not suspend: the first in full,
// with what the kernel's own log says about it since mark (the log's last line
// before the try), the last before the screen-off sleep the same way (Wi-Fi
// was off for it, so what still refused is the next thing to look at), the
// ones between quietly.
func powerSleepNoteRefused(failed int, why, mark string) {
	if failed != 1 && failed != powerSleepTries {
		logDebug("sleep", "%s (try %d)", why, failed)
		return
	}
	if failed == 1 {
		logWarn("sleep", "%s", why)
	} else {
		logWarn("sleep", "%s (try %d of %d)", why, failed, powerSleepTries)
	}
	if lines := powerSleepKernelLines(powerSleepKernelLog(), mark); lines != "" {
		logWarn("sleep", "the kernel's log: %s", lines)
	}
}

// powerSleepKernelMark is the kernel log's last line now ("" when it cannot be
// read): powerSleepKernelLines reads only what came after it.
func powerSleepKernelMark() string {
	log := strings.TrimRight(powerSleepKernelLog(), "\r\n")
	if i := strings.LastIndexByte(log, '\n'); i >= 0 {
		return strings.TrimRight(log[i+1:], "\r")
	}
	return log
}

// powerSleepKernelWords mark a kernel log line that says why a suspend failed:
// "PM: Device mmc1:0001 failed to suspend: error -16", "Freezing of tasks
// aborted", "PM: Wakeup pending, aborting suspend", "active wakeup source:
// …", "… returns -16", a driver's own "busy" or "can't suspend".
var powerSleepKernelWords = []string{
	"fail", "abort", "error", "wakeup", "wake up", "busy", "refus", "pending", "can't", "cannot", "unable", "returns -",
}

const (
	// powerSleepKernelLinesMax and powerSleepKernelLineMax bound what goes
	// into JukaHub's log; powerSleepKernelTail is how far back the lines are
	// looked for when the mark is gone (the kernel's ring buffer wrapped).
	powerSleepKernelLinesMax = 4
	powerSleepKernelLineMax  = 160
	powerSleepKernelTail     = 40
)

// powerSleepKernelLines is the lines of log (the kernel's, as the syslog call
// returns it) after mark that say why a suspend failed (powerSleepKernelWords),
// without their "<6>[   12.345678] " prefixes, at most powerSleepKernelLinesMax
// of them joined with " | ". "" when none does: a refusal that leaves no line
// (another suspend under way, the kernel's own sleep switched on) says nothing
// there. Pure.
func powerSleepKernelLines(log, mark string) string {
	lines := strings.Split(strings.ReplaceAll(log, "\r", ""), "\n")
	start := -1
	if mark != "" {
		for i := len(lines) - 1; i >= 0; i-- {
			if lines[i] == mark {
				start = i + 1
				break
			}
		}
	}
	if start < 0 {
		start = max(len(lines)-powerSleepKernelTail, 0)
	}
	var out []string
	for _, line := range lines[start:] {
		text := powerSleepKernelText(line)
		if text == "" {
			continue
		}
		lower := strings.ToLower(text)
		for _, word := range powerSleepKernelWords {
			if strings.Contains(lower, word) {
				out = append(out, text)
				break
			}
		}
		if len(out) == powerSleepKernelLinesMax {
			break
		}
	}
	return strings.Join(out, " | ")
}

// powerSleepKernelText is one kernel log line without its "<level>" and
// "[timestamp]" prefixes, cut to powerSleepKernelLineMax bytes on a rune
// boundary. Pure.
func powerSleepKernelText(line string) string {
	s := strings.TrimSpace(line)
	if strings.HasPrefix(s, "<") {
		if i := strings.IndexByte(s, '>'); i > 0 && i <= 4 {
			s = s[i+1:]
		}
	}
	if strings.HasPrefix(s, "[") {
		if i := strings.IndexByte(s, ']'); i > 0 {
			s = s[i+1:]
		}
	}
	s = strings.TrimSpace(s)
	if len(s) > powerSleepKernelLineMax {
		cut := powerSleepKernelLineMax
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return s
}

// ── What a sleep switches off for the kernel ─────────────────────────────

// powerSleepSuspend is one kernel suspend (suspendDevice) the way the stock
// firmware's own sleep makes it: the firmware's input daemon parks its pad and
// stick polling for it (powerInputPark) and polls again the moment the kernel
// returns — refused, or woken. Only the suspend itself: a daemon parked
// through a screen-off wait would buy nothing. JukaHub's sleep, the travel
// lock's re-sleep and the low-battery suspend all come through here.
func powerSleepSuspend() error {
	unpark := powerInputPark()
	defer unpark()
	// Whatever lit the stick lights since the last look (a refused try's
	// resume greeting) would stay lit for the whole suspend (ledsleep.go).
	ledSleepKeepDark(true)
	return suspendDevice()
}

// powerInputPark raises powerInputParkFlag for a suspend when one of the
// firmware's input daemons runs and returns what lowers it again (a no-op when
// it did nothing): the stock firmware's keymon raises it as its own sleep
// blanks the screen. A flag already up without JukaHub's marker is the
// firmware's own, and stays as it is. The marker goes first, so whatever ends
// this process before the flag comes down leaves a marker for the next start
// or launch.sh to lower it by (powerSleepLeftovers): a daemon left parked would
// leave the stock menu with no buttons.
func powerInputPark() func() {
	if !devPowerSupported() {
		return func() {}
	}
	_, markerErr := os.Stat(powerInputParkMarker())
	if _, err := os.Lstat(powerInputParkFlag); err == nil && markerErr != nil {
		return func() {}
	}
	daemon := procNameRunning(powerInputDaemons)
	if daemon == "" {
		return func() {}
	}
	if err := os.WriteFile(powerInputParkMarker(), []byte("1\n"), 0o600); err != nil {
		logWarn("sleep", "could not record the input daemon's pause: %v", err)
		return func() {}
	}
	if err := os.WriteFile(powerInputParkFlag, nil, 0o644); err != nil {
		_ = os.Remove(powerInputParkMarker())
		logWarn("sleep", "could not pause %s for the sleep: %v", daemon, err)
		return func() {}
	}
	logDebug("sleep", "%s parked for the suspend (%s)", daemon, powerInputParkFlag)
	powerInputParkedByUs.Store(true)
	// A read the daemon had under way ends before anything is frozen.
	time.Sleep(powerInputParkSettle)
	var once sync.Once
	return func() { once.Do(powerInputUnpark) }
}

// powerInputUnpark lowers powerInputParkFlag when JukaHub raised it (its marker
// says so) and the marker with it. Any goroutine.
func powerInputUnpark() {
	if _, err := os.Stat(powerInputParkMarker()); err != nil {
		return
	}
	if err := os.Remove(powerInputParkFlag); err != nil && !os.IsNotExist(err) {
		// The marker stays: the next start, or launch.sh, tries again.
		logWarn("sleep", "could not let the input daemon run again: %v", err)
		return
	}
	// JukaHub's flag is down, so the wake's own check has nothing of its own
	// left to lower: a flag the firmware raises later in the sleep is the
	// keymon's, and powerInputWakeCheck must not take it (a stock sleep's
	// poll into a suspend is the NextUI #836 case).
	powerInputParkedByUs.Store(false)
	_ = os.Remove(powerInputParkMarker())
}

// powerInputWakeCheck is the wake's own look at the park flag. powerInputUnpark
// lowers only a flag whose marker says JukaHub raised it, so a marker lost to a
// crash — or removed by a cleanup that ran while the sleep was still up — would
// leave /tmp/system_suspend up for good, with the firmware's input daemon parked
// and every button dead: the "controls don't work during wake" a report of the
// Smart Pro's sleep describes. A flag JukaHub raised during this sleep comes
// down here without the marker; one it never raised (the firmware's own keymon
// had it up before the sleep) is left alone. Sleep goroutine.
func powerInputWakeCheck() {
	if !powerInputParkedByUs.Swap(false) {
		return
	}
	if _, err := os.Lstat(powerInputParkFlag); err != nil {
		return
	}
	if err := os.Remove(powerInputParkFlag); err != nil {
		logWarn("sleep", "the input daemon's pause flag was still up after the wake and would not come down: %v", err)
		return
	}
	_ = os.Remove(powerInputParkMarker())
	logWarn("sleep", "the input daemon's pause flag was still up after the wake; lowered it so the pad works")
}

// powerSleepRadioOff takes the station down after a refused suspend. Stock
// keymon lowers wlan0 and stops wpa_supplicant before asking the kernel to
// suspend; rfkill alone leaves the netdev up and the busy wiphy can still
// refuse with -EBUSY. Only a radio that is on behind cfg80211's own switch is
// touched: a board power switch, hotspot, JukaHub OS service, Airplane Mode
// and a radio already off are left alone. The marker precedes every change so
// the wake or --sleep-restore can put back only the link and client it found.
func powerSleepRadioOff() {
	if !devPowerSupported() || hotspotHoldsRadio() || jukaosNativeWifiService() {
		return
	}
	powerSleepRadioMu.Lock()
	defer powerSleepRadioMu.Unlock()
	wifiOpMu.Lock()
	defer wifiOpMu.Unlock()
	hotspotState.mu.Lock()
	hotspotWasOn := hotspotState.sleepHeld
	hotspotState.mu.Unlock()
	if hotspotWasOn {
		return
	}
	stack := false
	for _, sw := range rfkillSysfsList(btRfkillRoot, rfkillWlan) {
		if sw.soft || sw.hard {
			return
		}
		stack = stack || sw.stack
	}
	if !stack {
		return
	}
	changed, err := powerSleepRadioOffAt(powerSleepRadioMarker(), wifiInterface(), powerSleepRadioSystemOps())
	if err != nil {
		logWarn("sleep", "could not fully quiet Wi-Fi for the sleep: %v", err)
	}
	if !changed {
		return
	}
	logInfo("sleep", "Wi-Fi station and radio quieted for the sleep; they come back with the wake")
	time.Sleep(powerSleepRadioSettle)
}

// powerSleepRadioFirst reports a model whose Wi-Fi is switched off before
// the first suspend try. Pure.
func powerSleepRadioFirst(model DeviceModel) bool {
	return model == DeviceTrimuiSmartProS
}

// powerSleepRadioState is what JukaHub found before it touched the station.
// The first line of the marker is a version; the old "1\n" marker still means
// only rfkill needs undoing. An invalid interface name is never sent to ioctl
// or a client start, even if a stale marker was damaged.
type powerSleepRadioState struct {
	iface      string
	linkUp     bool
	supplicant bool
}

func (s powerSleepRadioState) marker() []byte {
	if !validIfaceName(s.iface) {
		return []byte("1\n")
	}
	return []byte(fmt.Sprintf("2\n%s\n%t\n%t\n", s.iface, s.linkUp, s.supplicant))
}

func powerSleepRadioMarkerState(raw []byte) powerSleepRadioState {
	if len(raw) > 128 {
		return powerSleepRadioState{}
	}
	lines := strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n")
	if len(lines) != 4 || lines[0] != "2" || !validIfaceName(lines[1]) {
		return powerSleepRadioState{}
	}
	if (lines[2] != "true" && lines[2] != "false") || (lines[3] != "true" && lines[3] != "false") {
		return powerSleepRadioState{}
	}
	if lines[3] == "true" && lines[2] != "true" {
		return powerSleepRadioState{}
	}
	return powerSleepRadioState{iface: lines[1], linkUp: lines[2] == "true", supplicant: lines[3] == "true"}
}

// powerSleepRadioOps keeps the device operations explicit. Tests use a fake
// station, so the rollback is checked without touching the host's network.
type powerSleepRadioOps struct {
	linkUp            func(string) (bool, error)
	setLink           func(string, bool) error
	supplicantRunning func(string) bool
	stopSupplicant    func(string) error
	startSupplicant   func(string) error
	setRadio          func(bool) error
}

func powerSleepRadioSystemOps() powerSleepRadioOps {
	return powerSleepRadioOps{
		linkUp:            powerSleepWiFiLinkUp,
		setLink:           powerSleepWiFiSetLink,
		supplicantRunning: func(iface string) bool { return supplicantPIDFor(iface) > 0 },
		stopSupplicant:    powerSleepStopSupplicant,
		startSupplicant:   powerSleepStartSupplicant,
		setRadio:          func(on bool) error { return rfkillSetRadio(rfkillWlan, on) },
	}
}

// powerSleepRadioOffAt writes the undo first, then does keymon's link/client
// shutdown and blocks the stack switch. A failed block rolls the earlier steps
// back immediately; its marker remains if any undo refused, for a later retry.
func powerSleepRadioOffAt(marker, iface string, ops powerSleepRadioOps) (bool, error) {
	var state powerSleepRadioState
	var errs []error
	if validIfaceName(iface) {
		up, err := ops.linkUp(iface)
		if err != nil {
			errs = append(errs, fmt.Errorf("read %s link: %w", iface, err))
		} else {
			state = powerSleepRadioState{iface: iface, linkUp: up, supplicant: up && ops.supplicantRunning(iface)}
		}
	}
	f, err := os.OpenFile(marker, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if os.IsExist(err) {
		return false, nil // keep an earlier sleep's undo intact
	}
	if err != nil {
		return false, errors.Join(append(errs, fmt.Errorf("record Wi-Fi undo: %w", err))...)
	}
	_, writeErr := f.Write(state.marker())
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		_ = os.Remove(marker) // no station change was made
		return false, errors.Join(append(errs, fmt.Errorf("record Wi-Fi undo: %w", err))...)
	}
	if state.linkUp {
		if err := ops.setLink(iface, false); err != nil {
			errs = append(errs, fmt.Errorf("lower %s: %w", iface, err))
		}
	}
	if state.supplicant {
		if err := ops.stopSupplicant(iface); err != nil {
			errs = append(errs, fmt.Errorf("stop %s supplicant: %w", iface, err))
		}
	}
	if err := ops.setRadio(false); err != nil {
		errs = append(errs, fmt.Errorf("block Wi-Fi radio: %w", err))
		if _, undoErr := powerSleepRadioOnAt(marker, ops); undoErr != nil {
			errs = append(errs, fmt.Errorf("undo failed Wi-Fi switch: %w", undoErr))
		}
		return false, errors.Join(errs...)
	}
	return true, errors.Join(errs...)
}

// powerSleepStartSupplicant restores a client only when the marker says one
// was running. The existing backend refuses a second client on the same radio.
func powerSleepStartSupplicant(iface string) error {
	if supplicantPIDFor(iface) > 0 {
		return nil
	}
	resetWiFiInterfaceCache()
	if got := wifiInterface(); got != iface {
		return fmt.Errorf("Wi-Fi interface changed from %s to %s", iface, got)
	}
	ensureWifiBackendRetry(true)
	if supplicantPIDFor(iface) == 0 {
		return fmt.Errorf("wpa_supplicant did not restart on %s", iface)
	}
	return nil
}

var powerSleepRadioMu sync.Mutex

// powerSleepRadioPending reports whether a sleep's Wi-Fi switch-off still
// waits to be undone (its marker is there).
func powerSleepRadioPending() bool {
	_, err := os.Stat(powerSleepRadioMarker())
	return err == nil
}

// powerSleepRadioOn switches the Wi-Fi radio a sleep switched off back on (its
// marker says so) and has the Wi-Fi keeper look again; after names the moment
// for the log. It reports whether it did. The marker stays when the switch
// refused, for the next try. Any goroutine.
func powerSleepRadioOn(after string) bool {
	powerSleepRadioMu.Lock()
	defer powerSleepRadioMu.Unlock()
	wifiOpMu.Lock()
	defer wifiOpMu.Unlock()
	restored, err := powerSleepRadioOnAt(powerSleepRadioMarker(), powerSleepRadioSystemOps())
	if err != nil {
		logWarn("sleep", "could not fully restore Wi-Fi after %s: %v", after, err)
		return false
	}
	if restored {
		logInfo("sleep", "Wi-Fi station and radio restored after %s", after)
		wifiKeeperKick()
	}
	return restored
}

// powerSleepRadioOnAt tries each owned undo, leaving the marker if any step
// failed. The link is brought up even if rfkill refused, but the supplicant is
// started only when both are ready. A later wake/start can retry the marker.
func powerSleepRadioOnAt(marker string, ops powerSleepRadioOps) (bool, error) {
	raw, err := os.ReadFile(marker)
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("read Wi-Fi undo: %w", err)
	}
	state := powerSleepRadioMarkerState(raw)
	var errs []error
	if err := ops.setRadio(true); err != nil {
		errs = append(errs, fmt.Errorf("unblock Wi-Fi radio: %w", err))
	}
	if state.linkUp {
		if err := ops.setLink(state.iface, true); err != nil {
			errs = append(errs, fmt.Errorf("raise %s: %w", state.iface, err))
		}
	}
	if len(errs) == 0 && state.supplicant {
		if err := ops.startSupplicant(state.iface); err != nil {
			errs = append(errs, fmt.Errorf("restart %s supplicant: %w", state.iface, err))
		}
	}
	if len(errs) != 0 {
		return false, errors.Join(errs...)
	}
	if err := os.Remove(marker); err != nil {
		return false, fmt.Errorf("clear Wi-Fi undo: %w", err)
	}
	return true, nil
}

// powerSleepPanelDark reports a sleep with the panel's light off: the main
// loop then draws a frame every powerSleepFrameMS (saverFrameBudget). Any
// goroutine.
func powerSleepPanelDark() bool { return powerSleepActive() && backlightIsOff.Load() }

// ── What a sleep left behind ─────────────────────────────────────────────

// powerSleepLeftoverNames names what the markers say a sleep still has
// switched off, for launch.sh's line in errors.txt.
func powerSleepLeftoverNames() []string {
	var names []string
	for _, m := range []struct{ path, name string }{
		{backlightMarkerPath(), "the backlight"},
		{powerInputParkMarker(), "the firmware's input daemon"},
		{powerSleepRadioMarker(), "Wi-Fi"},
		{ledSleepMarker(), "the stick lights"},
	} {
		if _, err := os.Stat(m.path); err == nil {
			names = append(names, m.name)
		}
	}
	return names
}

// powerSleepLeftovers switches back on what a sleep switched off and its wake
// never gave back — this process's, or a run's that crashed or was killed in
// the middle of a sleep: the panel's light, the firmware's input daemon and
// the Wi-Fi radio, each only when its marker is there. At start
// (startScreensaverMonitor), at exit (Cleanup) and from launch.sh after a run
// (`JukaHub --sleep-restore`). Never while a sleep runs: its wake does it.
func powerSleepLeftovers() {
	if powerSleepActive() {
		return
	}
	backlightRecover()
	powerInputUnpark()
	powerSleepRadioOn("an interrupted sleep")
	ledSleepLeftovers()
	_ = os.Remove(powerSleepMarker())
}

// handleSleepRestoreCommand is `JukaHub --sleep-restore`: launch.sh runs it
// when a run ended with a sleep's markers still in the temp directory (a
// crash, a kill, with the panel dark), so the stock menu does not come back
// on a dark panel with a parked pad. It touches nothing else and says what it
// put back.
func handleSleepRestoreCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != sleepRestoreArg {
		return false, 0
	}
	left := powerSleepLeftoverNames()
	powerSleepLeftovers()
	if len(left) == 0 {
		fmt.Println("sleep-restore: nothing left switched off by a sleep")
		return true, 0
	}
	still := powerSleepLeftoverNames()
	var done []string
	for _, name := range left {
		kept := false
		for _, s := range still {
			kept = kept || s == name
		}
		if !kept {
			done = append(done, name)
		}
	}
	if len(done) > 0 {
		fmt.Println("sleep-restore: switched back on " + strings.Join(done, ", "))
	}
	if len(still) > 0 {
		fmt.Println("sleep-restore: could not switch back on " + strings.Join(still, ", "))
		return true, 1
	}
	return true, 0
}

func init() {
	// Every exit that runs the deferred cleanup — the Exit button, a power
	// off the sleep's own deadline asked for, a signal, a panic on the main
	// loop — lets the input daemon run and gives Wi-Fi back if a sleep still
	// had them (the light has its own hook, devpower.go).
	Cleanup = append(Cleanup, func() {
		powerInputUnpark()
		powerSleepRadioOn("JukaHub's exit")
		// The firmware's stick lights a sleep put out (ledsleep.go): an exit
		// in the middle of a sleep never reaches its wake.
		ledSleepDark.Store(false)
		ledSleepLeftovers()
	})
}

// childHandle is one screen-taking child this sleep stopped.
type childHandle struct {
	stop func(stop bool) error
	pid  int
}

// powerSleepHold stops the running children and pauses music. A child that is
// owned by another pause (the in-game menu, the game assistant, a ringing
// alarm) or already stopped is left alone, so the wake gives back only what
// the sleep took.
func powerSleepHold() powerSleepHeld {
	var held powerSleepHeld
	if alarmCanPauseChildren() && !gameAssistOverlayActive() && !alarmFiringActive() {
		for _, cmd := range liveScreenChildren() {
			if cmd == nil || cmd.Process == nil {
				continue
			}
			pid := cmd.Process.Pid
			if powerChildGroupStopped(pid) {
				continue
			}
			c := cmd
			if err := alarmSignalChild(c, true); err != nil {
				logWarn("sleep", "could not pause the running game: %v", err)
				continue
			}
			held.children = append(held.children, childHandle{
				stop: func(stop bool) error { return alarmSignalChild(c, stop) },
				pid:  pid,
			})
		}
	}
	music.mu.Lock()
	if music.playing && !music.paused {
		music.paused = true
		held.music = true
	}
	music.mu.Unlock()
	if held.music {
		ClearVideoAudioQueue()
	}
	return held
}

// powerSleepRelease gives back what powerSleepHold took. Children first: a
// game must never be left stopped — except behind the startup lock, which owns
// the screen until its code is entered: a game that resumed itself there would
// run, and draw, behind the lock. Those are held until the unlock gives them
// back (powerSleepReleaseAfterUnlock).
func powerSleepRelease(held powerSleepHeld) {
	// The lock screen comes with the next frame, not with the wake itself, so
	// a "Lock when" = wake that is merely armed counts too (bootLockWakeArmed).
	if (startupLocked() || bootLockWakeArmed.Load()) && (len(held.children) > 0 || held.music) {
		// Parked inside the lock: the drain reads the flag under it, so a
		// bundle joined after a drain is still seen by the next frame.
		powerSleepLockedHeld.Lock()
		powerSleepLockedHeld.held = append(powerSleepLockedHeld.held, held)
		powerSleepParked.Store(true)
		powerSleepLockedHeld.Unlock()
		if startupLocked() {
			logInfo("sleep", "the startup lock is up: what the wake paused stays paused until it is unlocked")
		}
		return
	}
	powerSleepGiveBack(held)
}

// powerSleepGiveBack resumes the children and the music a sleep stopped. It
// does not ask whether the lock is up: the caller owns that decision.
func powerSleepGiveBack(held powerSleepHeld) {
	for _, ch := range held.children {
		// One game's resume that fails or panics must not leave the games after
		// it stopped: a frozen game behind a live hub reads as the handheld
		// hanging.
		ch := ch
		sleepWakeStep(fmt.Sprintf("resume the game (pid %d)", ch.pid), func() {
			if err := ch.stop(false); err != nil {
				logWarn("sleep", "could not resume the game (pid %d): %v", ch.pid, err)
			}
		})
	}
	if held.music {
		music.mu.Lock()
		if music.playing && music.paused {
			music.paused = false
		}
		music.mu.Unlock()
	}
}

// powerSleepLockedHeld is what a wake held back while the startup lock was up.
// A slice: a second sleep during the lock finds the children already stopped
// and holds nothing, but nothing is thrown away either.
var powerSleepLockedHeld struct {
	sync.Mutex
	held []powerSleepHeld
}

// powerSleepParked is true while a held bundle waits for the screen: the
// frame that drained may have run before this sleep's release, and no unlock
// may be coming (the lock can be off), so bootLockTick checks every frame.
var powerSleepParked atomic.Bool

// powerSleepReleaseAfterUnlock gives back what a wake held while the startup
// lock was up. Main thread, every frame the lock is down (bootlock.go).
func powerSleepReleaseAfterUnlock() {
	powerSleepLockedHeld.Lock()
	held := powerSleepLockedHeld.held
	powerSleepLockedHeld.held = nil
	powerSleepParked.Store(false)
	powerSleepLockedHeld.Unlock()
	for _, h := range held {
		powerSleepGiveBack(h)
	}
}

// powerSleepArmAlarm sets the RTC to wake the device shortly before the next
// JukaHub alarm, or after deadline (the power off after sleeping,
// quickresume.go; 0 for none) when that comes first, and returns what clears
// it again. Nothing is armed without either in the next day.
func powerSleepArmAlarm(deadline time.Duration) func() {
	in, armed := powerSleepWakeIn(deadline)
	if !armed {
		return func() {}
	}
	return powerRTCWakeIn(in)
}

// powerSleepWakeIn is when a sleep starting now should wake: shortly before
// the next JukaHub alarm, or after deadline (0: none) when that comes first.
// armed is false when neither falls in the next day. Any goroutine.
func powerSleepWakeIn(deadline time.Duration) (in time.Duration, armed bool) {
	if at := powerSleepNextAlarm.Load(); at > 0 {
		in = time.Until(time.Unix(0, at)) - powerSleepAlarmLead
		armed = in <= powerSleepAlarmHorizon
		if armed && in < 5*time.Second {
			in = 5 * time.Second
		}
	}
	if deadline > 0 && (!armed || deadline < in) {
		in, armed = deadline, true
	}
	return in, armed
}

// rtcSetGen counts JukaHub's own writes of the hardware clock
// (rtcsync_linux.go bumps it before and after each): time asleep read on the
// RTC across one of them measures nothing.
var rtcSetGen atomic.Uint64

// powerSleepClocks is one reading of the clocks that count time asleep.
type powerSleepClocks struct {
	asleep   time.Duration // CLOCK_BOOTTIME − CLOCK_MONOTONIC (powerSleepAsleepClock)
	asleepOK bool
	rtc      int64 // the waking RTC, whole seconds (powerRTCNow)
	rtcOK    bool
	mono     time.Duration // powerMonoNow
	// genPre and genPost are rtcSetGen just before and just after the RTC
	// was read: a pair whose first genPre equals its second genPost had no
	// write of the hardware clock anywhere between its two RTC reads.
	genPre, genPost uint64
}

// powerSleepReadClocks reads them. Any goroutine.
func powerSleepReadClocks() powerSleepClocks {
	var s powerSleepClocks
	s.genPre = rtcSetGen.Load()
	s.asleep, s.asleepOK = powerSleepAsleepClock()
	s.rtc, s.rtcOK = powerRTCNow()
	s.mono = powerMonoNow()
	s.genPost = rtcSetGen.Load()
	return s
}

// powerSleepClockSplit is each clock's own answer for the time asleep between
// two readings. The RTC's is its whole seconds less the monotonic time
// between the readings, less one second for the rounding of whole seconds, so
// it never claims a sleep that did not happen; it is dropped across a write
// of the hardware clock. Pure.
func powerSleepClockSplit(before, after powerSleepClocks) (boot, rtc time.Duration, bootOK, rtcOK bool) {
	if before.asleepOK && after.asleepOK {
		boot, bootOK = after.asleep-before.asleep, true
		if boot < 0 {
			boot = 0
		}
	}
	if before.rtcOK && after.rtcOK && before.genPre == after.genPost && after.rtc >= before.rtc {
		rtc = time.Duration(after.rtc-before.rtc)*time.Second - (after.mono - before.mono) - time.Second
		if rtc < 0 {
			rtc = 0
		}
		rtcOK = true
	}
	return boot, rtc, bootOK, rtcOK
}

// powerSleepSlept is how long the device slept between two readings: the
// longer of the two clocks' answers. BOOTTIME only holds a suspend the kernel
// adds back on resume (from a persistent clock, or the RTC when that is the
// one it set the time from); a kernel that adds none shows no sleep at all,
// while the RTC — the clock the wake alarm itself runs on — kept counting,
// so the RTC is the one trusted. ok is false
// when neither clock could be read twice. Pure.
func powerSleepSlept(before, after powerSleepClocks) (time.Duration, bool) {
	boot, rtc, bootOK, rtcOK := powerSleepClockSplit(before, after)
	switch {
	case bootOK && rtcOK:
		return max(boot, rtc), true
	case bootOK:
		return boot, true
	case rtcOK:
		return rtc, true
	}
	return 0, false
}

// powerSleepClockNote is the log's note when the two clocks disagree on a
// sleep by more than a minute — what a tester on a new kernel needs to see —
// and "" otherwise.
func powerSleepClockNote(before, after powerSleepClocks) string {
	boot, rtc, bootOK, rtcOK := powerSleepClockSplit(before, after)
	if !bootOK || !rtcOK || (boot-rtc < time.Minute && rtc-boot < time.Minute) {
		return ""
	}
	return " (the clocks disagree: BOOTTIME counted " + boot.Round(time.Second).String() +
		", the RTC " + rtc.Round(time.Second).String() + "; the longer counts)"
}

// powerSleepNextAlarmAt is when the next enabled alarm rings (a snooze
// included), or the zero time. Main thread: it reads the alarm list.
func powerSleepNextAlarmAt(now time.Time) time.Time {
	var best time.Time
	consider := func(t time.Time) {
		if t.After(now) && (best.IsZero() || t.Before(best)) {
			best = t
		}
	}
	for i := range alarmStore.Alarms {
		a := alarmStore.Alarms[i]
		if !a.Enabled {
			continue
		}
		if a.SnoozeUntil != "" {
			if until, err := time.Parse(time.RFC3339, a.SnoozeUntil); err == nil {
				consider(until)
			}
		}
		if a.Once != "" {
			// A one-time alarm (a calendar event's) rings on its own date only.
			if day, err := time.ParseInLocation("2006-01-02", a.Once, now.Location()); err == nil && a.FiredOn != a.Once {
				consider(time.Date(day.Year(), day.Month(), day.Day(), a.Hour, a.Minute, 0, 0, now.Location()))
			}
			continue
		}
		at := time.Date(now.Year(), now.Month(), now.Day(), a.Hour, a.Minute, 0, 0, now.Location())
		if a.firedToday(now) || !at.After(now) {
			at = at.AddDate(0, 0, 1)
		}
		consider(at)
	}
	return best
}
