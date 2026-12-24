package main

// synth_nav_test.go — the D-pad reaches every control on the Synth's pages:
// the page tabs above them, the instrument chips on Play and Sound, the pages
// themselves and the pattern strip below (synthDoChrome, synthDoPlay). A
// control is reached when the D-pad can stand on it and A (or Down) acts on
// it — no shoulder needed.

import (
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// synthNavSave keeps the page's state and the project across a test, and gives
// any save the project schedules a folder of its own.
func synthNavSave(t *testing.T) {
	t.Helper()
	t.Chdir(t.TempDir())
	prevUI := synthUI
	synth.mu.Lock()
	prevProj, prevLoaded, prevDirty := synth.proj, synth.loaded, synth.dirty
	synth.mu.Unlock()
	t.Cleanup(func() {
		synthUI = prevUI
		synth.mu.Lock()
		synth.proj, synth.loaded, synth.dirty = prevProj, prevLoaded, prevDirty
		synth.mu.Unlock()
	})
}

func synthNavConfig() *Config {
	return &Config{Scenes: []SceneConfig{{Name: synthSceneName}}}
}

// TestSynthDPadReachesEveryPageTab walks the tab bar: up from the top of a
// page, left and right to every page, and back down to the page.
func TestSynthDPadReachesEveryPageTab(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	synthUI.tab, synthUI.zone, synthUI.lane, synthUI.step = synthTabPattern, synthZoneContent, 0, 0

	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneTabs {
		t.Fatalf("Up from the top lane left the page in zone %d, want the tab bar", synthUI.zone)
	}
	// Right walks the pages in order and keeps the ring on the bar.
	for want := synthTabPlay; want <= synthTabAI; want++ {
		synthDo(synthInRight, config)
		if synthUI.zone != synthZoneTabs {
			t.Fatalf("Right on the tab bar left it for zone %d", synthUI.zone)
		}
		if synthUI.tab != want {
			t.Fatalf("Right on the tab bar reached %q, want %q", synthTabNames[synthUI.tab], synthTabNames[want])
		}
	}
	// The last page is the Pads, which take the D-pad there; Back returns to
	// the page they were opened from.
	synthDo(synthInRight, config)
	if synthUI.tab != synthTabPads {
		t.Fatalf("Right on the tab bar reached %q, want Pads", synthTabNames[synthUI.tab])
	}
	if synthUI.zone != synthZoneContent {
		t.Fatalf("the Pads page was opened in zone %d, want its own controls", synthUI.zone)
	}
	synthLeavePads()
	if synthUI.tab != synthTabAI || synthUI.zone != synthZoneContent {
		t.Fatalf("leaving the Pads page came back to %q in zone %d", synthTabNames[synthUI.tab], synthUI.zone)
	}
	// Back on the page, Up returns to the bar; Left walks it the other way.
	synthUI.aiRow = synthAIRowPrompt
	synthDo(synthInUp, config)
	synthDo(synthInLeft, config)
	if synthUI.tab != synthTabMix {
		t.Fatalf("Left on the tab bar reached %q, want Mix", synthTabNames[synthUI.tab])
	}
	// Down returns to the page, not out of the app.
	synthDo(synthInDown, config)
	if synthUI.zone != synthZoneContent || synthUI.tab != synthTabMix {
		t.Fatalf("Down on the tab bar went to zone %d, page %q", synthUI.zone, synthTabNames[synthUI.tab])
	}
	// A is the same way back, and the Sound page still reaches its chips.
	synthUI.tab = synthTabSound
	synthUI.soundRow = 0
	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneChips {
		t.Fatalf("Up from the first setting left the page in zone %d, want the chips", synthUI.zone)
	}
	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneTabs {
		t.Fatalf("Up on the chips left them for zone %d, want the tab bar", synthUI.zone)
	}
	synthDo(synthInA, config)
	if synthUI.zone != synthZoneContent {
		t.Fatalf("A on the tab bar left the page in zone %d, want its controls", synthUI.zone)
	}
}

// TestSynthDPadReachesThePatternStrip is the band under the page: down from
// the last row or lane, left and right through the eight patterns, and back up.
func TestSynthDPadReachesThePatternStrip(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	synthUI.tab, synthUI.zone = synthTabMix, synthZoneContent
	synthUI.mixRow = len(synthMixRows()) - 1

	synthDo(synthInDown, config)
	if synthUI.zone != synthZoneStrip {
		t.Fatalf("Down from the last setting left the page in zone %d, want the pattern strip", synthUI.zone)
	}
	// Right moves to the next pattern and stays on the strip.
	start := synthSnapshot().Current
	synthDo(synthInRight, config)
	if got, want := synthSnapshot().Current, (start+1)%synthPatterns; got != want {
		t.Fatalf("Right on the strip chose pattern %d, want %d", got, want)
	}
	if synthUI.zone != synthZoneStrip {
		t.Fatalf("Right on the strip left it for zone %d", synthUI.zone)
	}
	// Every one of the eight slots is a press away.
	seen := map[int]bool{}
	for i := 0; i < synthPatterns; i++ {
		seen[synthSnapshot().Current] = true
		synthDo(synthInRight, config)
	}
	if len(seen) != synthPatterns {
		t.Fatalf("walking the strip reached %d of %d patterns", len(seen), synthPatterns)
	}
	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneContent {
		t.Fatalf("Up on the strip left the page in zone %d", synthUI.zone)
	}

	// The Pattern page reaches the strip from its bottom lane too.
	synthUI.tab, synthUI.zone, synthUI.lane = synthTabPattern, synthZoneContent, synthLanes-1
	synthDo(synthInDown, config)
	if synthUI.zone != synthZoneStrip {
		t.Fatalf("Down from the bottom lane left the page in zone %d, want the strip", synthUI.zone)
	}
}

// TestSynthDPadReachesTheInstruments is the chips row: up from Play's pads and
// from Sound's first setting, left and right through the instruments, back down.
func TestSynthDPadReachesTheInstruments(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	synthUI.tab, synthUI.zone, synthUI.playPad = synthTabPlay, synthZoneContent, 0

	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneChips {
		t.Fatalf("Up from the pads left the page in zone %d, want the instrument chips", synthUI.zone)
	}
	seen := map[int]bool{}
	for i := 0; i < synthInsts; i++ {
		seen[synthUI.inst] = true
		synthDo(synthInRight, config)
	}
	if len(seen) != synthInsts {
		t.Fatalf("walking the chips reached %d of %d instruments", len(seen), synthInsts)
	}
	if synthUI.zone != synthZoneChips {
		t.Fatalf("Right on the chips left them for zone %d", synthUI.zone)
	}
	synthDo(synthInDown, config)
	if synthUI.zone != synthZoneContent {
		t.Fatalf("Down on the chips left the page in zone %d", synthUI.zone)
	}

	// The Sound page has the same row above its settings.
	synthUI.tab, synthUI.zone, synthUI.soundRow = synthTabSound, synthZoneContent, 0
	synthDo(synthInUp, config)
	if synthUI.zone != synthZoneChips {
		t.Fatalf("Up from Sound's first setting left it in zone %d, want the chips", synthUI.zone)
	}
}

// TestSynthHeldKeyDoesNotHopBands pins the repeat guards: the press that
// reached a band was the move, so holding the key keeps the ring there instead
// of cycling pages, patterns or instruments.
func TestSynthHeldKeyDoesNotHopBands(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	var scene synthScene
	key := func(k sdl.Keycode, repeat uint8) *sdl.KeyboardEvent {
		return &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Repeat: repeat, Keysym: sdl.Keysym{Sym: k}}
	}

	synthUI.tab, synthUI.zone, synthUI.lane = synthTabPattern, synthZoneContent, 0
	scene.handleKey(key(sdl.K_UP, 0), config)
	if synthUI.zone != synthZoneTabs {
		t.Fatalf("Up from the top lane left the page in zone %d, want the tab bar", synthUI.zone)
	}
	was := synthUI.tab
	scene.handleKey(key(sdl.K_RIGHT, 1), config)
	if synthUI.tab != was || synthUI.zone != synthZoneTabs {
		t.Fatalf("a held Right on the tab bar hopped to %q in zone %d", synthTabNames[synthUI.tab], synthUI.zone)
	}

	synthUI.tab, synthUI.zone = synthTabPattern, synthZoneStrip
	before := synthSnapshot().Current
	scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Which: padRepeatWhich, Button: sdl.CONTROLLER_BUTTON_DPAD_RIGHT}, config)
	if got := synthSnapshot().Current; got != before {
		t.Fatalf("a held Right on the strip changed the pattern from %d to %d", before, got)
	}
	scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_DPAD_RIGHT}, config)
	if got, want := synthSnapshot().Current, (before+1)%synthPatterns; got != want {
		t.Fatalf("a real Right press on the strip chose pattern %d, want %d", got, want)
	}
}

// TestSynthPlayPageWalksAllSevenPads reaches every pad with the D-pad, sounds
// each one it lands on, and plays the one under the ring with A.
func TestSynthPlayPageWalksAllSevenPads(t *testing.T) {
	synthNavSave(t)
	config := synthNavConfig()
	synthUI.tab, synthUI.zone, synthUI.playPad = synthTabPlay, synthZoneContent, 0

	seen := map[int]bool{}
	walk := func(in int) {
		synthUI.padFlash[synthUI.playPad] = time.Time{}
		synthDo(in, config)
		seen[synthUI.playPad] = true
		if synthUI.padFlash[synthUI.playPad].IsZero() {
			t.Fatalf("the pad the D-pad landed on did not sound (pad %d)", synthUI.playPad)
		}
	}
	for _, in := range []int{synthInRight, synthInRight, synthInRight, synthInDown, synthInLeft, synthInLeft, synthInUp, synthInRight, synthInRight} {
		walk(in)
	}
	for pad := 0; pad < 7; pad++ {
		if !seen[pad] {
			t.Fatalf("pad %d was never under the ring", pad)
		}
	}
	// Right stops at the end of the row instead of wrapping.
	synthUI.playPad = 3
	synthDo(synthInRight, config)
	if synthUI.playPad != 3 {
		t.Fatalf("Right past the last pad of the top row went to %d", synthUI.playPad)
	}
	// A plays the pad under the ring again.
	synthUI.playPad = 6
	synthUI.padFlash[6] = time.Time{}
	synthDo(synthInA, config)
	if synthUI.padFlash[6].IsZero() {
		t.Fatal("A did not play the pad under the ring")
	}
}
