package main

// powerkey.go — the handheld's power button (PWR-1).
//
// The key is read from the kernel's input device for the PMIC's power key
// (powerkey_linux.go: "axp2202-pek" on the Smart Pro), the way
// volumebuttons.go reads the volume keys: grabbed only during JukaHub's own
// sleep (powerkeygrab.go), so otherwise the firmware and a running game still
// get every event, and the gamepad's own
// device is never opened at all. That is what lets the key work on Home, on
// every JukaHub screen and while a game, emulator or port owns the screen.
// On stock TrimUI firmware, /usr/trimui/bin/keymon reads that same PMIC node
// and controls the LCD and suspend itself. JukaHub leaves each physical press
// to it, so one press never starts two independent sleeps.
//
// Without stock keymon, what a press does (Settings → Power & battery → Power
// button):
//   - Sleep (the default): a short press sleeps the device (sleepNow,
//     powersleep.go), game paused and all;
//   - Exit card: a short press opens Home's "Exit JukaHub?" card
//     (home_power.go) instead;
//   - Nothing: JukaHub leaves the key to the firmware entirely.
//
// Without stock keymon, a long press (powerKeyLongPress) on Home or any
// JukaHub screen opens the Exit card in both Sleep and Exit-card modes. While
// a game owns the screen, a long press does nothing in JukaHub: the firmware's
// own long press (its
// force-quit, then the PMIC's hard power-off) is left exactly as it was, and
// JukaHub cannot draw a card over a running game anyway.
//
// Other firmware handlers may sleep on the key without the verified stock
// keymon executable. JukaHub still guards against a second sleep there:
//   - a short press is acted on only after powerKeyFirmwareWait; if the
//     device slept in that time (CLOCK_BOOTTIME ran ahead of CLOCK_MONOTONIC,
//     or the RTC did on a kernel that adds no suspend to BOOTTIME:
//     powerSleepSlept), the firmware did it, JukaHub stands down and
//     remembers that for the session (powerKeyFirmwareSleeps): later presses
//     are left to the firmware. Measured on BOOTTIME alone, such a kernel
//     showed no sleep at all, and JukaHub slept the device a second time the
//     moment the firmware's wake brought it back;
//   - a press whose read finds the device just slept is the wake press, and
//     is swallowed (as is every press during and just after a JukaHub sleep);
//   - and if the device sleeps again on its own within a few seconds of
//     waking from a JukaHub sleep, the firmware saw the same press: JukaHub
//     stands down the same way and says so once;
//   - a NextUI pak game's minarch reads the key itself (its own sleep and
//     power off), so while one holds the screen, and a moment after, JukaHub
//     acts on no press at all (nextuiPakOwnsPowerKey, nextui.go).
//
// The watcher is Linux-only; elsewhere powerKeyWatcherLive is false and the
// Settings row is hidden.

import (
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// powerButtonKey is the Custom setting behind the Settings row.
	powerButtonKey = "powerButton"
	// powerKeyLongPress is how long a hold must last to open the Exit card.
	powerKeyLongPress = 1500 * time.Millisecond
	// powerKeyFirmwareWait is how long after a short press JukaHub waits to
	// see whether the firmware put the device to sleep itself.
	powerKeyFirmwareWait = 900 * time.Millisecond
	// powerKeySleptMin is how far the time-asleep clock must move for "the
	// device slept" — far above the clocks' jitter, far below any real sleep.
	powerKeySleptMin = 400 * time.Millisecond
	// powerKeyWakeGuard is how long after a JukaHub wake a power press is
	// still taken for the wake press itself.
	powerKeyWakeGuard = 1500 * time.Millisecond
	// powerKeyDoubleWindow is how soon after a JukaHub wake another sleep
	// counts as the firmware acting on the same press.
	powerKeyDoubleWindow = 5 * time.Second
	// powerKeySampleTick is how often the time-asleep clock is sampled while
	// the watcher runs (two cheap clock reads).
	powerKeySampleTick = 500 * time.Millisecond
	// powerKeyCardWait bounds the wait for Home after a long press elsewhere.
	powerKeyCardWait = 3 * time.Second
	// powerKeyRTCSure is the least time asleep the RTC alone must show before
	// JukaHub stands down for the session (powerKeySleptSure): far beyond its
	// whole-second rounding, and beyond a small correction something outside
	// JukaHub (an NTP hook running hwclock) could write into it.
	powerKeyRTCSure = 3 * time.Second
)

// powerKeyMode is what a short press does.
type powerKeyMode int32

const (
	powerKeySleep powerKeyMode = iota
	powerKeyExitCard
	powerKeyNothing
)

// powerKeyModes are the Settings choices, in carousel order.
var powerKeyModes = []struct {
	mode  powerKeyMode
	value string
	label string
}{
	{powerKeySleep, "sleep", "Sleep"},
	{powerKeyExitCard, "exit", "Exit card"},
	{powerKeyNothing, "off", "Nothing"},
}

var (
	// powerKeyModeLive is the setting, mirrored for the watcher goroutines.
	powerKeyModeLive atomic.Int32
	// powerKeyLive is set once at least one power-key device is being read.
	powerKeyLive atomic.Bool
	// powerKeyFirmwareSleeps is set once the firmware was seen sleeping the
	// device on the key itself; JukaHub then only swallows the wake press.
	powerKeyFirmwareSleeps atomic.Bool
	// powerKeyStockOwnerNoted logs once when the stock keymon is found on the
	// same PMIC event device as this watcher.
	powerKeyStockOwnerNoted atomic.Bool
	// powerKeyStockOwnerLive is a once-a-second UI snapshot. The key-down path
	// checks /proc afresh so a daemon restart cannot race ownership.
	powerKeyStockOwnerLive atomic.Bool
	// powerKeyCardRequested asks the main loop to open the Exit card.
	powerKeyCardRequested atomic.Bool
	// powerMonoBase is the reference for the monotonic stamps below; Go's
	// monotonic clock does not count time suspended on Linux.
	powerMonoBase = time.Now()
	// powerOwnWakeMono is when (monotonic, since powerMonoBase) the last
	// JukaHub sleep ended; 0 before the first.
	powerOwnWakeMono atomic.Int64
	// powerKeyLastDown is when (monotonic) the power key was last pressed,
	// whoever owns it: a NextUI game's deadline wake checks that no press
	// woke the device (nextui_sleep.go). 0 before the first.
	powerKeyLastDown atomic.Int64
	// powerKeySleepsSeen counts the sleeps the key's sampler (or a wake
	// press) noticed, whoever slept the device and on either clock: the
	// display guard watches the wake that follows (displayguard_linux.go),
	// also where the wake watcher's BOOTTIME-only count misses it.
	powerKeySleepsSeen atomic.Uint64
)

// powerMonoNow is the monotonic time since powerMonoBase.
func powerMonoNow() time.Duration { return time.Since(powerMonoBase) }

// powerKeyWatcherLive reports whether the power key is being read.
func powerKeyWatcherLive() bool { return powerKeyLive.Load() }

// powerKeyModeFor reads the setting; anything unknown is Sleep.
func powerKeyModeFor(config *Config) powerKeyMode {
	if config == nil {
		return powerKeySleep
	}
	v, _ := customString(config.Variables.Custom, powerButtonKey)
	v = strings.ToLower(strings.TrimSpace(v))
	for _, m := range powerKeyModes {
		if m.value == v {
			return m.mode
		}
	}
	return powerKeySleep
}

// powerKeyNoteConfig mirrors the setting for the watcher.
func powerKeyNoteConfig(config *Config) {
	powerKeyModeLive.Store(int32(powerKeyModeFor(config)))
}

// powerKeyModeNow is the mirrored setting.
func powerKeyModeNow() powerKeyMode { return powerKeyMode(powerKeyModeLive.Load()) }

// powerButtonSettingsRow is Settings → Power & battery → Power button, shown
// only where the key can be read.
func powerButtonSettingsRow() setRow {
	return setRow{
		ID: powerButtonKey, Label: "Power button", Kind: setKindChoice,
		Visible: func(*Config) bool { return powerKeyWatcherLive() },
		Detail: func(c *Config) string {
			if powerKeyStockOwnerLive.Load() {
				return "The stock firmware controls this button and sleeps the device"
			}
			switch powerKeyModeFor(c) {
			case powerKeyExitCard:
				return "A press asks to exit JukaHub"
			case powerKeyNothing:
				return "JukaHub leaves the power button to the firmware"
			}
			if powerKeyFirmwareSleeps.Load() {
				return "The firmware already sleeps on a press, so JukaHub leaves it to it"
			}
			return "A press sleeps, even in a game; hold it to exit"
		},
		Disabled: func(*Config) bool { return powerKeyStockOwnerLive.Load() },
		Options: func(*Config) []setOption {
			out := make([]setOption, 0, len(powerKeyModes))
			for _, m := range powerKeyModes {
				out = append(out, setOption{Value: m.value, Label: m.label})
			}
			return out
		},
		Current: func(c *Config) int {
			if powerKeyStockOwnerLive.Load() {
				return -1 // show Value instead of a JukaHub choice the firmware ignores
			}
			mode := powerKeyModeFor(c)
			for i, m := range powerKeyModes {
				if m.mode == mode {
					return i
				}
			}
			return 0
		},
		Value: func(c *Config) string {
			if powerKeyStockOwnerLive.Load() {
				return "Firmware sleep"
			}
			mode := powerKeyModeFor(c)
			for _, m := range powerKeyModes {
				if m.mode == mode {
					return m.label
				}
			}
			return ""
		},
		Choose: func(c *Config, value string) {
			if c == nil || powerKeyStockKeymonRunning() {
				return
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			c.Variables.Custom[powerButtonKey] = value
			saveUserConfigDebounced(userConfigFromVariables(c))
			powerKeyNoteConfig(c)
			for _, m := range powerKeyModes {
				if m.value == value {
					setToast("Power button: " + m.label)
				}
			}
		},
	}
}

// ── The panel gate on a power press ─────────────────────────────────────
//
// A firmware that sleeps on the key itself gives JukaHub no /sys/power/state
// call to park the GLES panel around. Stock keymon raises system_suspend when
// it turns the LCD off and removes it after restoring the LCD, so its press
// parks the gate through that interval. Other firmwares get the short timer.
// panelpaint.go owns the gate itself.

// panelKeyPressGen separates a later press's resume from an earlier one: only
// the newest press may let the panel draw again.
var panelKeyPressGen atomic.Uint64

// A stock-keymon press owns the screen until its release and panel restore
// have finished. The independent wake watcher must not reopen a new press's
// gate just because it noticed the previous suspend a little late.
var panelKeyStockPending atomic.Uint64

// panelKeyPressHold is how long a press's park waits for the device to go
// down before it lets the panel draw again. A variable so a test does not
// have to sit through the real delay.
var panelKeyPressHold = powerKeyFirmwareWait + 500*time.Millisecond

// Stock keymon raises /tmp/system_suspend on the key's release, after it
// switches the LCD off. Give that write a moment to land before deciding the
// press did not sleep. It removes the flag only after restoring the panel,
// including after a refused suspend.
var panelKeyFirmwareReleaseGrace = 500 * time.Millisecond

const (
	panelKeyFirmwarePoll    = 100 * time.Millisecond
	panelKeyFirmwareMaxHold = 30 * time.Second
)

// panelKeyParkForPowerKey parks for a press that may sleep the device. The
// device may go down before the timer runs; timers do not count suspended
// time, so the resume lands after the wake at the latest. A long hold's Exit
// card opens at powerKeyLongPress (1.5 s), after this 1.4 s resume.
func panelKeyParkForPowerKey() {
	gen := panelKeyPressGen.Add(1)
	panelKeyParkForPowerKeyGen(gen)
}

func panelKeyParkForPowerKeyGen(gen uint64) {
	if !panelKeyPressDue(gen) {
		return
	}
	panelPaintClaimPark("the power key")
	panelKeyWatchPowerKeyGen(gen)
}

func panelKeyWatchPowerKeyGen(gen uint64) {
	panelPaintWaitPark()
	time.AfterFunc(panelKeyPressHold, func() {
		if !panelKeyPressDue(gen) {
			return // a newer press owns the gate, or a sleep's wake does
		}
		panelPaintResumeForPress(gen, "the power press did not sleep")
	})
}

// panelKeyParkForStockKeymon keeps JukaHub's GLES frames out of keymon's
// suspend. The firmware raises its flag on release, so the grace starts then,
// not on key-down. The gate stays parked until keymon has restored the LCD
// and lowered the flag, even if it delayed or refused the kernel suspend.
func panelKeyParkForStockKeymon(gen uint64, released <-chan struct{}) {
	if !panelKeyPressDue(gen) {
		return
	}
	panelPaintClaimPark("the power key")
	panelKeyWatchStockKeymon(gen, released)
}

func panelKeyWatchStockKeymon(gen uint64, released <-chan struct{}) {
	panelPaintWaitPark()
	select {
	case <-released:
	case <-time.After(panelKeyFirmwareMaxHold):
		logWarn("sleep", "the power key's release was not seen; checking the firmware's suspend state")
	}
	time.Sleep(panelKeyFirmwareReleaseGrace)
	panelKeyResumeAfterFirmware(gen, "stock keymon restored the panel", true)
}

// panelKeyFirmwareFlagUp reports that the stock firmware is still handling
// the display or suspend. The keymon removes this flag only after its panel
// restore; JukaHub also uses it for its own suspend, whose wake owns the gate.
func panelKeyFirmwareFlagUp() bool {
	_, err := os.Lstat(powerInputParkFlag)
	return err == nil
}

// panelKeyResumeAfterFirmware waits for keymon's display/input restore before
// drawing again. A newer press or a JukaHub sleep takes the gate away. A flag
// still up means the firmware has not finished restoring its panel and input.
func panelKeyResumeAfterFirmware(gen uint64, why string, stockWaiter bool) {
	if stockWaiter {
		defer panelKeyStockPending.CompareAndSwap(gen, 0)
	}
	deadline := time.Now().Add(panelKeyFirmwareMaxHold)
	warned := false
	for panelKeyPressDue(gen) && panelKeyFirmwareFlagUp() {
		if !warned && time.Now().After(deadline) {
			logWarn("sleep", "the firmware's suspend flag stayed up for %s; still waiting for the panel and input to return", panelKeyFirmwareMaxHold)
			warned = true
		}
		ledSleepKeepDark(true)
		time.Sleep(panelKeyFirmwarePoll)
	}
	if panelKeyPressDue(gen) {
		if stockWaiter {
			ledSleepWakeForPress(gen)
			panelPaintResumeForPress(gen, why)
		} else {
			ledSleepWakeForNotice(gen)
			panelPaintResumeForNotice(gen, why)
		}
	}
}

// panelKeyPressDue reports whether this press still owns the gate and no sleep
// is running. Pure apart from the atomics; called by the timer and tested.
func panelKeyPressDue(gen uint64) bool {
	return panelKeyPressGen.Load() == gen && !powerSleepActive()
}

// ── The press state machine ─────────────────────────────────────────────

// powerKey is the one key's state. Several devices may report it; a press
// while it is already down (or a release while up) is ignored.
var powerKey struct {
	mu        sync.Mutex
	down      bool
	gen       uint64
	swallow   bool // this press was the wake press
	longFired bool
	firmware  bool          // stock keymon owned this press from key-down
	release   chan struct{} // closed at key-up for the stock keymon panel gate
	// press is the time-asleep clocks (BOOTTIME and the RTC,
	// powerSleepReadClocks) read when the press came.
	press powerSleepClocks
	// last is the sampler's latest reading of them, or a press's when that
	// came later (its mono is when it was taken); lastOK once there is one.
	last   powerSleepClocks
	lastOK bool
	// jumpMono is when (monotonic) the sampler last saw the device had
	// slept; a press soon after is the wake press even when the sampler ran
	// before the press was read.
	jumpMono time.Duration
}

// powerKeySleptBetween reports whether the device slept more than least
// between two readings of the time-asleep clocks: the longer of BOOTTIME's
// and the RTC's answers (powerSleepSlept). Pure.
func powerKeySleptBetween(before, after powerSleepClocks, least time.Duration) bool {
	slept, ok := powerSleepSlept(before, after)
	return ok && slept > least
}

// powerKeySleptSure is powerKeySleptBetween for the one decision that lasts
// the session, JukaHub standing down for the firmware: BOOTTIME's answer
// counts from least, the RTC's alone only from powerKeyRTCSure, since only
// JukaHub's own writes of the hardware clock are fenced off (rtcSetGen).
// Pure.
func powerKeySleptSure(before, after powerSleepClocks, least time.Duration) bool {
	boot, rtc, bootOK, rtcOK := powerSleepClockSplit(before, after)
	return (bootOK && boot > least) || (rtcOK && rtc > max(least, powerKeyRTCSure))
}

// powerKeyEdge feeds one press (down) or release from a device reader.
func powerKeyEdge(down bool) {
	now := powerSleepReadClocks()
	// The stock TrimUI keymon reads the same PMIC event device and toggles the
	// LCD on release. Choose one owner at key-down; a kernel suspend refusal
	// cannot be used to learn ownership after keymon has blanked the screen.
	// A grabbed key never reached keymon: the press is JukaHub's
	// (powerkeygrab.go).
	grabbed := powerKeyGrabbed.Load()
	firmware := down && !grabbed && (powerKeyStockKeymonRunning() || panelKeyStockPending.Load() != 0 || panelKeyFirmwareFlagUp())
	if down {
		if !grabbed {
			powerKeyStockOwnerLive.Store(firmware)
		}
		powerKeyLastDown.Store(int64(now.mono))
	}
	powerKey.mu.Lock()
	if down {
		if powerKey.down {
			powerKey.mu.Unlock()
			return
		}
		powerKey.down = true
		powerKey.gen++
		gen := powerKey.gen
		panelGen := panelKeyPressGen.Add(1)
		powerKey.longFired = false
		powerKey.firmware = firmware
		powerKey.release = nil
		if firmware {
			powerKey.release = make(chan struct{})
		}
		release := powerKey.release
		// A press that follows a suspend is the wake press, whoever slept
		// the device. Its panel gate is opened below, and it must not park a
		// panel that is about to draw the lock screen.
		woke := !powerSleepActive() && (powerSleepJustWoke(powerKeyWakeGuard) ||
			(powerKey.lastOK && powerKeySleptBetween(powerKey.last, now, powerKeySleptMin)) ||
			(powerKey.jumpMono != 0 && now.mono-powerKey.jumpMono < powerKeyWakeGuard))
		swallow := false
		switch {
		case powerSleepActive():
			// Asleep in JukaHub (or on the way in or out): a press during the
			// screen-off sleep is the wake; any other press is not acted on.
			powerSleepWakeFromPress()
			swallow = true
		case !firmware && quickMusicDarkPress():
			// The screen is dark for music (quickresume.go): this press
			// lights it, at once.
			swallow = true
		case powerSleepJustWoke(powerKeyWakeGuard):
			swallow = true
		case powerKey.lastOK && powerKeySleptBetween(powerKey.last, now, powerKeySleptMin):
			// The device slept since the sampler last looked (the firmware's
			// sleep, or an RTC wake): this press woke it.
			swallow = true
			powerKeySleepsSeen.Add(1)
		case powerKey.jumpMono != 0 && now.mono-powerKey.jumpMono < powerKeyWakeGuard:
			// The sampler got there first after the same wake.
			swallow = true
		}
		powerKey.swallow = swallow
		powerKey.press = now
		powerKey.last, powerKey.lastOK = now, true
		// Every distinct stock-keymon press can change the LCD, including a
		// quick second press inside the generic wake guard. Claim the gate even
		// while a game has the screen: it may hand control back before keymon
		// finishes. Other firmware keeps the older Sleep-mode guard.
		stockPress := firmware && !powerSleepActive()
		park := stockPress || (!firmware && !woke && !swallow && powerKeyModeNow() == powerKeySleep &&
			!powerSleepActive() && !nextuiPakOwnsPowerKey() && !gameScreenSuspended())
		if stockPress {
			panelKeyStockPending.Store(panelGen)
		}
		if park {
			panelPaintClaimPark("the power key")
		}
		powerKey.mu.Unlock()
		if woke && !firmware {
			panelPaintWakePress()
		}
		if swallow {
			logDebug("power", "power key: wake press swallowed")
			if !stockPress {
				return
			}
		}
		if firmware && !powerKeyStockOwnerNoted.Swap(true) {
			logInfo("power", "stock keymon owns the power button; JukaHub leaves physical presses to it")
		}
		// A Sleep-mode press may be the firmware's own suspend, and JukaHub
		// never reaches /sys/power/state for it: park now, while the firmware
		// is still deciding, or the suspend can land under a Present. This is
		// true of the first press after a reboot too, not only after the
		// firmware's handling has been learned. A JukaHub sleep parks the
		// same gate on its way down. Stock keymon's flag, or the fallback
		// timer on other firmware, opens it again (panelpaint.go).
		if stockPress {
			// The stock firmware also blanks a game's screen. Even when the
			// previous press was a wake, its LED loop follows this press.
			ledSleepEnter()
			go panelKeyWatchStockKeymon(panelGen, release)
		} else if park {
			go panelKeyWatchPowerKeyGen(panelGen)
		}
		if !firmware {
			time.AfterFunc(powerKeyLongPress, func() { powerKeyLongDue(gen) })
		}
		return
	}
	if !powerKey.down {
		powerKey.mu.Unlock()
		return
	}
	powerKey.down = false
	act := !powerKey.swallow && !powerKey.longFired && !powerKey.firmware
	gen, press := powerKey.gen, powerKey.press
	release := powerKey.release
	powerKey.release = nil
	powerKey.mu.Unlock()
	if release != nil {
		close(release)
	}
	if act {
		go powerKeyShortPress(gen, press)
	}
}

// powerKeyLongDue fires powerKeyLongPress after a press that is still held.
func powerKeyLongDue(gen uint64) {
	powerKey.mu.Lock()
	if !powerKey.down || powerKey.gen != gen || powerKey.swallow || powerKey.firmware {
		powerKey.mu.Unlock()
		return
	}
	powerKey.longFired = true
	powerKey.mu.Unlock()
	if powerKeyModeNow() == powerKeyNothing || powerKeyStockKeymonRunning() || gameScreenSuspended() || powerSleepActive() || nextuiPakOwnsPowerKey() {
		return
	}
	// "Ask before power off" Off: the hold powers off, no card (power_options.go).
	if powerOptKeyHoldOff() {
		return
	}
	logInfo("power", "power key held: Exit card")
	powerKeyCardRequested.Store(true)
}

// powerKeyShortPress acts on a short press once the firmware has had its
// chance; press is the time-asleep clocks read at the press. Its own
// goroutine.
func powerKeyShortPress(gen uint64, press powerSleepClocks) {
	mode := powerKeyModeNow()
	if mode == powerKeyNothing {
		return
	}
	// A stock keymon that started after this press's key-down can still see
	// its release. Firmware ownership always wins over a delayed JukaHub action.
	if powerKeyStockKeymonRunning() || panelKeyStockPending.Load() != 0 || panelKeyFirmwareFlagUp() {
		return
	}
	// A NextUI pak game: minarch sleeps and powers off on the key itself
	// (nextui.go). Asked before the firmware wait, so its sleep is not
	// learned as the firmware's for the rest of the session.
	if nextuiPakOwnsPowerKey() {
		return
	}
	if powerKeyFirmwareSleeps.Load() && mode == powerKeySleep {
		return
	}
	time.Sleep(powerKeyFirmwareWait)
	powerKey.mu.Lock()
	newer := powerKey.gen != gen
	powerKey.mu.Unlock()
	if newer {
		return
	}
	if powerKeyStockKeymonRunning() || panelKeyStockPending.Load() != 0 || panelKeyFirmwareFlagUp() {
		return
	}
	after := powerSleepReadClocks()
	if powerKeySleptSure(press, after, powerKeySleptMin) {
		powerKeyLearnFirmware("the device slept on the press without JukaHub")
		return
	}
	if powerKeySleptBetween(press, after, powerKeySleptMin) {
		// A short sleep only the RTC saw: not enough to stand down for the
		// session, but this press was the firmware's.
		logInfo("power", "the device slept on the press without JukaHub (seen on the RTC only); this press is left to the firmware")
		return
	}
	switch mode {
	case powerKeySleep:
		sleepNow("power-button")
	case powerKeyExitCard:
		if !gameScreenSuspended() && !powerSleepActive() {
			powerKeyCardRequested.Store(true)
		}
	}
}

// powerKeyLearnFirmware records that the firmware sleeps on the key itself.
func powerKeyLearnFirmware(why string) {
	if powerKeyFirmwareSleeps.Swap(true) {
		return
	}
	logInfo("power", "firmware handles the power key (%s); JukaHub stands down for this session", why)
}

// powerKeyNoteOwnWake is called when a JukaHub sleep ends with a real suspend.
func powerKeyNoteOwnWake() {
	powerOwnWakeMono.Store(int64(powerMonoNow()))
}

// powerKeySampler keeps the time-asleep clock's latest reading for the wake
// press test, and spots the firmware sleeping again right after a JukaHub
// sleep. Its own goroutine, started with the watcher.
func powerKeySampler() {
	ticker := time.NewTicker(powerKeySampleTick)
	defer ticker.Stop()
	for range ticker.C {
		now := powerSleepReadClocks()
		powerKey.mu.Lock()
		prev, prevOK := powerKey.last, powerKey.lastOK
		powerKey.last, powerKey.lastOK = now, true
		jumped := prevOK && powerKeySleptBetween(prev, now, powerKeySleptMin)
		if jumped {
			powerKey.jumpMono = now.mono
		}
		powerKey.mu.Unlock()
		if jumped {
			powerKeySleepsSeen.Add(1)
		}
		if !jumped || !powerKeySleptSure(prev, now, time.Second) || powerSleepActive() || nextuiPakOwnsPowerKey() {
			continue // minarch's own sleep is not the firmware's (nextui.go)
		}
		own := time.Duration(powerOwnWakeMono.Load())
		if own == 0 || own > prev.mono {
			continue // no JukaHub sleep yet, or this gap was JukaHub's own
		}
		if prev.mono-own < powerKeyDoubleWindow && powerKeyModeNow() == powerKeySleep && !powerKeyFirmwareSleeps.Load() {
			powerKeyLearnFirmware("it slept again right after JukaHub's sleep")
			showToast("The firmware sleeps on the power button itself — JukaHub leaves it to it", ToastInfo())
		}
	}
}

// ── Main loop ─────────────────────────────────────────────────────────────

// powerKeyCard is a long press's wait for Home. Main thread.
var powerKeyCard struct {
	pending bool
	since   time.Time
}

// powerKeyTickAt throttles the once-a-second work. Main thread.
var powerKeyTickAt time.Time

// powerKeyTick is the main loop's part, once a frame — and once per parked
// iteration while a game owns the screen (parked): it mirrors the setting,
// keeps the next alarm's time for the sleep's RTC wake (the alarm list is
// main-thread data), and opens the Exit card a long press asked for.
func powerKeyTick(config *Config, parked bool) {
	now := time.Now()
	if now.Sub(powerKeyTickAt) >= time.Second {
		powerKeyTickAt = now
		powerKeyNoteConfig(config)
		powerKeyStockOwnerLive.Store(powerKeyStockKeymonSnapshot())
		if at := powerSleepNextAlarmAt(now); at.IsZero() {
			powerSleepNextAlarm.Store(0)
		} else {
			powerSleepNextAlarm.Store(at.UnixNano())
		}
		// The FN switch as the power button's hold switch (travellock.go).
		travelLockTick(config)
	}
	// The FN switch's other actions: mute, lights off, airplane mode
	// (fnswitch.go). Not throttled here: it throttles itself to 100 ms.
	fnSwitchTick(config, parked)
	// The power-on resume and the music screen-off (quickresume.go).
	quickResumeTick(config, parked)
	// A held key's power off when "Ask before power off" is Off (power_options.go).
	powerOptKeyTick(config, parked)
	// A tap on the Smart Pro S's Home key (frontkeys_home.go).
	frontHomeKeyTick(config, parked)
	if parked {
		// No card over a running game; a request made just before it took
		// the screen is dropped rather than popping up after it.
		powerKeyCardRequested.Store(false)
		powerKeyCard.pending = false
		return
	}
	if powerKeyCardRequested.Swap(false) {
		powerKeyCard.pending, powerKeyCard.since = true, now
	}
	if powerKeyCard.pending {
		if now.Sub(powerKeyCard.since) > powerKeyCardWait {
			powerKeyCard.pending = false
			return
		}
		if homePowerOpenFromKey(config) {
			powerKeyCard.pending = false
		}
	}
}

// ── Finding the key ──────────────────────────────────────────────────────

// evdevKeyPower is KEY_POWER.
const evdevKeyPower = 116

// powerKeyPickDevices chooses the input devices to read the power key from
// (their "eventN" nodes): those that can send KEY_POWER and are not a gamepad
// (BTN_SOUTH) — the pad is the game's and is never opened here. A PMIC power
// key by name ("axp2202-pek", any "*-pek", "power") wins over the rest, so a
// USB keyboard's power key is only used where nothing better exists. Pure.
func powerKeyPickDevices(devs []evdevDevice) []string {
	var named, other []string
	for _, d := range devs {
		if d.Handler == "" || d.Name == mbridgeMouseName || !evdevHas(d.Key, evdevKeyPower) || evdevHas(d.Key, evdevBtnSouth) {
			continue
		}
		name := strings.ToLower(d.Name)
		// "pek" is the AXP PMICs' power-enable key (axp2202-pek on the
		// A133P handhelds; the Smart Pro S's AXP717 BSP driver may name it
		// differently, hence any "axp" device and the pwrkey spelling).
		if strings.Contains(name, "pek") || strings.Contains(name, "power") ||
			strings.Contains(name, "pwrkey") || strings.HasPrefix(name, "axp") {
			named = append(named, d.Handler)
		} else {
			other = append(other, d.Handler)
		}
	}
	if len(named) > 0 {
		return named
	}
	return other
}

// startPowerKeyWatcher starts reading the power key where the platform can.
func startPowerKeyWatcher() {
	powerKeyWatchOnce.Do(func() {
		// The handheld only (devPowerSupported): a Linux PC's power key is
		// its desktop's, not a launcher's.
		if devPowerSupported() && powerKeyStartDevices() {
			powerKeyLive.Store(true)
			go powerKeySampler()
		}
	})
}

var powerKeyWatchOnce sync.Once
