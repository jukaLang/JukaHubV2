package main

// ledsleep.go — the stick lights while JukaHub's sleep has the panel dark.
//
// The stock firmware's sleep puts the stick lights out with the screen.
// JukaHub's own sleep (powersleep.go) never touched them: whatever they showed
// stayed on behind the dark screen, and worse, they came on by themselves in
// the middle of a sleep. A suspend the kernel refuses (most sleeps after the
// first, while Wi-Fi joins again) is a resume for the drivers, and the
// firmware's LED service greets every resume with its own animation — a device
// log shows effect_lr rewritten in the very second of a wake. The sleep's next
// try then suspended the handheld with the rings lit, and they stayed lit
// until the power button woke it and the greeting ran out ("the LED lights up
// while the screen is off and goes off again when I press power"). Dark rings
// were never looked at again either: the steady check (ledanim.go) only
// watches lit ones.
//
// So a sleep with the panel dark owns the rings' brightness:
//
//   - With JukaHub's lights on, the LED loop paints the sleep's look
//     (ledSleepFrame): dark, but for the Standby glow and the Charging light
//     where the user switched them on; never handed back to the firmware, not
//     even over a game.
//   - With them off (the rings are the firmware's), the sleep turns every
//     brightness node of the rings to 0 itself, after noting what each held,
//     and the wake puts back the ones that were lit.
//   - Either way, right before every suspend (powerSleepSuspend) and a few
//     times a second while the screen-off sleep waits, a brightness node above
//     0 where the rings should be dark is set to 0 again (ledSleepKeepDark);
//     the LED loop does the same for its own dark frames (ledAnimDarkWatch),
//     also for a while after the wake, when the firmware's greeting comes.
//
// Only the brightness (max_scale*) is written: 0 there puts a zone out
// whatever its effect and colour, and nothing re-arms, so nothing blinks.
// A run that ends in the middle of a sleep leaves what it took in a marker in
// the temp directory, which `JukaHub --sleep-restore` and the next start put
// back (powerSleepLeftovers), as for the backlight and the input daemon.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	// ledSleepCheckFast is how often a sleep looks at the rings during the
	// first ledSleepFastFor of each wait for the power button: a refused
	// suspend's resume greeting comes within a second or so of it.
	ledSleepCheckFast = 250 * time.Millisecond
	ledSleepFastFor   = 3 * time.Second
	// ledSleepCheckSlow spaces the looks for the rest of a screen-off sleep,
	// which can last hours.
	ledSleepCheckSlow = 2 * time.Second
	// ledAnimWakeDarkWatch is how long after a wake the LED loop still reads
	// its dark rings back (ledAnimDarkWatch).
	ledAnimWakeDarkWatch = 20 * time.Second
	// ledSleepMarkerMax bounds the marker read back after a crash.
	ledSleepMarkerMax = 4 << 10
)

// ledSleepDark is raised while a sleep has the panel dark, from the backlight
// going off to it coming on again. Any goroutine.
var ledSleepDark atomic.Bool

// A stock-keymon press and JukaHub's own sleep can enter or leave the LED
// sleep look from different goroutines. Serialize the snapshot and restore so
// a second entry cannot replace the original brightness with its dark zero.
var ledSleepTransition sync.Mutex

// ledSleepNode is one brightness node of the rings and the value it held when
// the sleep began, -1 when that could not be read.
type ledSleepNode struct {
	path  string
	value int
}

// ledSleepState is what one sleep took from the rings. Under its lock; where
// ledAnimState's lock is needed too, that one is taken first.
var ledSleepState struct {
	sync.Mutex
	// nodes is every brightness node the rings have, with the value it held
	// before the sleep: the firmware's own, or the one the LED loop keeps to
	// give back when it had the rings (the firmware's look either way).
	nodes []ledSleepNode
	// zeroed marks the nodes the sleep itself put out while the rings were
	// the firmware's: the wake gives back the lit ones.
	zeroed map[string]bool
	// relit counts the times something lit the rings during the sleep, and
	// relitWhat names the first, for the wake's log line.
	relit     int
	relitWhat string
}

// ledSleepMarker is where a sleep notes the brightness it took from the
// firmware's rings, for a run that ends before the wake.
var ledSleepMarkerPath = filepath.Join(os.TempDir(), "jukahub-sleep-leds")

func ledSleepMarker() string { return ledSleepMarkerPath }

// ledSleepScaleNodes lists the rings' brightness nodes in dir: the scale node
// of every writable zone, once each (ledAnimZones). The firmware ships them
// read-only, so they are unlocked first, as the LED loop's take does. Empty
// where the driver is not there.
func ledSleepScaleNodes(dir string) []string {
	if _, err := os.Stat(dir); err != nil {
		return nil
	}
	ledAnimUnlock(dir)
	var out []string
	seen := make(map[string]bool, 4)
	for _, z := range ledAnimZones(dir) {
		if seen[z.scale] {
			continue
		}
		seen[z.scale] = true
		out = append(out, filepath.Join(dir, z.scale))
	}
	return out
}

// ledSleepEnter is the sleep's first step for the lights, right after the
// backlight went off: from now on the LED loop paints the sleep's look, and
// the firmware's rings are put out. The stock-keymon power-key path also
// enters this look as soon as it parks the panel.
func ledSleepEnter() { ledSleepEnterAt(ledAnimDir) }

func ledSleepEnterAt(dir string) {
	ledSleepTransition.Lock()
	defer ledSleepTransition.Unlock()
	if ledSleepDark.Load() {
		return
	}
	paths := ledSleepScaleNodes(dir)
	st := &ledAnimState
	st.Lock()
	nodes := make([]ledSleepNode, 0, len(paths))
	for _, path := range paths {
		raw := ""
		if st.taken {
			// The loop has the rings: what they held before it is the look
			// it keeps to give back.
			for _, s := range st.scales {
				if filepath.Join(dir, s.file) == path {
					raw = s.saved
				}
			}
		} else {
			raw = ledAnimRead(dir, filepath.Base(path))
		}
		n, err := strconv.Atoi(strings.TrimSpace(raw))
		if err != nil {
			n = -1
		}
		nodes = append(nodes, ledSleepNode{path: path, value: n})
	}
	ledSleepState.Lock()
	ledSleepState.nodes = nodes
	ledSleepState.zeroed = make(map[string]bool, len(nodes))
	ledSleepState.relit, ledSleepState.relitWhat = 0, ""
	ledSleepState.Unlock()
	st.Unlock()
	ledSleepDark.Store(true)
	ledSleepKeepDark(false)
}

// ledSleepFrame is the LED loop's frame while a sleep has the panel dark: the
// Standby glow or the Charging light (its bar too) where the user switched
// them on and they are due, dark otherwise — the user's mode, Juka's layer,
// the low-battery pulse and the rainbow all wait for the wake. LED loop.
func ledSleepFrame(l ledLayers, now time.Time) (uint8, uint8, uint8) {
	switch {
	case l.ind == ledIndCharging && l.x.chargeBar:
		r, g, b, fill := ledBattBarColor(l.x, now)
		ledAnimFill.Store(fill)
		return r, g, b
	case l.ind == ledIndCharging || l.ind == ledIndStandby:
		ledAnimFill.Store(0)
		return ledIndicatorColor(l.ind, l.x, now)
	}
	ledAnimFill.Store(0)
	return 0, 0, 0
}

// ledSleepKeepDark puts out a brightness node that is lit where the rings
// should be dark while the sleep has the panel dark. later says it is a look
// after the sleep began (before a suspend, during the wait), when a lit node
// is something else's doing and is counted for the log. With the LED loop's
// look lit (the Standby glow, the Charging light) or on its way down, the loop
// is left to it. Sleep goroutine.
func ledSleepKeepDark(later bool) {
	if !ledSleepDark.Load() {
		return
	}
	st := &ledAnimState
	st.Lock()
	defer st.Unlock()
	if st.taken && (st.lastScale != 0 || st.dipping || st.rising) {
		return
	}
	ledSleepState.Lock()
	defer ledSleepState.Unlock()
	changed := false
	for _, nd := range ledSleepState.nodes {
		n, ok := readLEDInt(nd.path)
		if !ok || n <= 0 {
			continue
		}
		if err := writeLEDFile(nd.path, "0"); err != nil {
			continue
		}
		if later {
			ledSleepNoteRelitLocked(filepath.Base(nd.path) + "=" + strconv.Itoa(n))
		}
		if !st.taken && nd.value > 0 && !ledSleepState.zeroed[nd.path] {
			ledSleepState.zeroed[nd.path] = true
			changed = true
		}
	}
	if changed {
		ledSleepWriteMarkerLocked()
	}
}

// ledSleepNoteRelit counts a lit node the LED loop put out during a sleep or
// just after it (ledAnimDarkWatch). Under ledAnimState's lock.
func ledSleepNoteRelit(what string) {
	ledSleepState.Lock()
	ledSleepNoteRelitLocked(what)
	ledSleepState.Unlock()
}

// ledSleepNoteRelitLocked is ledSleepNoteRelit with ledSleepState held: the
// first one of a sleep is logged at once (it names what lit them), the rest
// are counted for the wake's line.
func ledSleepNoteRelitLocked(what string) {
	ledSleepState.relit++
	if ledSleepState.relit == 1 {
		ledSleepState.relitWhat = what
		LogScene("led").Info("stick lights: lit by something else while the screen is off; dark again", "node", what)
	}
}

// ledSleepWriteMarkerLocked records the nodes the sleep put out from a lit
// value, for --sleep-restore after a crash. ledSleepState held.
func ledSleepWriteMarkerLocked() {
	var b strings.Builder
	for _, nd := range ledSleepState.nodes {
		if ledSleepState.zeroed[nd.path] && nd.value > 0 {
			fmt.Fprintf(&b, "%s %d\n", nd.path, nd.value)
		}
	}
	if b.Len() == 0 {
		_ = os.Remove(ledSleepMarker())
		return
	}
	if err := os.WriteFile(ledSleepMarker(), []byte(b.String()), 0o600); err != nil {
		logWarn("sleep", "could not record the stick lights for the sleep: %v", err)
	}
}

// ledSleepTakenScale is the value a brightness node held before the sleep put
// it out, for the LED loop's take during a sleep (ledAnimTake): what the node
// reads now is the sleep's 0, not the firmware's look. Under ledAnimState's
// lock.
func ledSleepTakenScale(path string) (string, bool) {
	ledSleepState.Lock()
	defer ledSleepState.Unlock()
	for _, nd := range ledSleepState.nodes {
		if nd.path == path && ledSleepState.zeroed[nd.path] && nd.value > 0 {
			return strconv.Itoa(nd.value), true
		}
	}
	return "", false
}

// ledSleepWake gives the rings back as the sleep ends, right after the
// backlight came on: the LED loop's next frame paints the awake look over
// whatever the firmware's wake greeting wrote, or the firmware's rings get the
// brightness the sleep took. JukaHub's own sleep calls this in its deferred
// undo; a stock-keymon wake calls ledSleepWakeForPress instead.
func ledSleepWake() {
	ledSleepTransition.Lock()
	defer ledSleepTransition.Unlock()
	ledSleepWakeLocked()
}

// ledSleepWakeForPress refuses an older stock-keymon waiter's wake after a
// newer power press or JukaHub sleep has taken over.
func ledSleepWakeForPress(gen uint64) {
	ledSleepTransition.Lock()
	defer ledSleepTransition.Unlock()
	if panelKeyPressDue(gen) {
		ledSleepWakeLocked()
	}
}

// A clock-based wake notice can trail a newer physical power press. Its LED
// restore is allowed only when no stock-keymon press currently owns the dark
// screen; the check and restore stay under the transition lock.
func ledSleepWakeForNotice(gen uint64) {
	ledSleepTransition.Lock()
	defer ledSleepTransition.Unlock()
	if panelKeyPressDue(gen) && panelKeyStockPending.Load() == 0 {
		ledSleepWakeLocked()
	}
}

// ledSleepWakeLocked restores the snapshot under ledSleepTransition.
func ledSleepWakeLocked() {
	if !ledSleepDark.Swap(false) {
		return
	}
	st := &ledAnimState
	st.Lock()
	ledSleepState.Lock()
	if st.taken {
		ledAnimSleepWokeLocked()
	} else {
		for _, nd := range ledSleepState.nodes {
			if ledSleepState.zeroed[nd.path] && nd.value > 0 {
				_ = writeLEDFile(nd.path, strconv.Itoa(nd.value))
			}
		}
	}
	relit, what := ledSleepState.relit, ledSleepState.relitWhat
	ledSleepState.nodes, ledSleepState.zeroed = nil, nil
	ledSleepState.relit, ledSleepState.relitWhat = 0, ""
	ledSleepState.Unlock()
	st.Unlock()
	_ = os.Remove(ledSleepMarker())
	if relit > 0 {
		LogScene("led").Info("stick lights: put out again during the sleep", "times", relit, "first", what)
	}
}

// ledSleepMarkerLine reads one marker line: a brightness node of the TrimUI
// rings' own driver and a value it may hold. Anything else is refused — the
// temp directory is no place to take a path to write from. Pure.
func ledSleepMarkerLine(line string) (string, int, bool) {
	fields := strings.Fields(line)
	if len(fields) != 2 {
		return "", 0, false
	}
	path := filepath.Clean(fields[0])
	if filepath.Dir(path) != ledAnimDir || !strings.HasPrefix(filepath.Base(path), "max_scale") {
		return "", 0, false
	}
	n, err := strconv.Atoi(fields[1])
	if err != nil || n <= 0 || n > 255 {
		return "", 0, false
	}
	return path, n, true
}

// ledSleepLeftovers gives the firmware's rings back the brightness a sleep
// took and never returned — this run's after a failed wake, or a crashed run's
// (powerSleepLeftovers: the next start, Cleanup, launch.sh's --sleep-restore).
// Never while a sleep runs: its wake does it.
func ledSleepLeftovers() {
	if ledSleepDark.Load() {
		return
	}
	path := ledSleepMarker()
	data, err := os.ReadFile(path)
	if err != nil {
		return
	}
	if len(data) > ledSleepMarkerMax {
		data = data[:ledSleepMarkerMax]
	}
	for _, line := range strings.Split(string(data), "\n") {
		node, value, ok := ledSleepMarkerLine(line)
		if !ok {
			continue
		}
		if info, err := os.Lstat(node); err != nil || !info.Mode().IsRegular() {
			continue
		}
		_ = writeLEDFile(node, strconv.Itoa(value))
	}
	_ = os.Remove(path)
}
