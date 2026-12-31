package main

// screenshot_synth.go — the scene dump's extra stills for the Synth: its four
// own pages, the bands the D-pad can stand on (the page tabs, the instrument
// chips and the pattern strip) and the Pads page's own tab bar. The scene
// itself only shows the page it was left on, so a redesign of the other pages
// would otherwise have no picture to review (--scene-dump,
// docs/DEVELOPMENT.md).

import (
	"fmt"
	"time"
)

// shotSynthDumpSteps is appended to a scene dump for a config that has the
// Synth. Each step is a state the D-pad reaches, so the stills show the same
// screens a player sees; the sound device is not talked to.
func shotSynthDumpSteps(w, h int32) []shotStep {
	name := func(s string) string { return fmt.Sprintf("%dx%d/%s.png", w, h, s) }
	idx := func(c *Config) int { return sceneIndexExact(c, synthSceneName) }
	enter := func(c *Config) bool { return shotDumpEnter(c, idx(c)) }
	ready := func(c *Config) bool { return shotOnScene(c, idx(c)) }
	step := func(file string, run func()) shotStep {
		return shotStep{
			file:   name(file),
			settle: 300 * time.Millisecond,
			enter:  enter,
			ready:  ready,
			arrive: func(*Config) {
				// A headless dump has no speaker: keep that answer out of the
				// pictures, the layout is what is being reviewed.
				synthUI.failShow = true
				synthUI.armed = ""
				run()
			},
		}
	}
	return []shotStep{
		step("synth-pattern", func() {
			synthUI.tab, synthUI.zone = synthTabPattern, synthZoneContent
			synthUI.lane, synthUI.step = 2, 4
		}),
		step("synth-pattern-tabs", func() {
			synthUI.tab, synthUI.zone = synthTabPattern, synthZoneTabs
			synthUI.lane, synthUI.step = 2, 4
		}),
		step("synth-pattern-strip", func() {
			synthUI.tab, synthUI.zone = synthTabPattern, synthZoneStrip
			synthUI.lane, synthUI.step = 2, 4
		}),
		step("synth-play", func() {
			synthUI.tab, synthUI.zone = synthTabPlay, synthZoneContent
			synthUI.playPad = 5
			synthUI.inst = synthInstBass
		}),
		step("synth-play-chips", func() {
			synthUI.tab, synthUI.zone = synthTabPlay, synthZoneChips
			synthUI.inst = synthInstLead
		}),
		step("synth-sound", func() {
			synthUI.tab, synthUI.zone = synthTabSound, synthZoneContent
			synthUI.soundRow = 2
			synthUI.inst = synthInstBass
		}),
		step("synth-mix", func() {
			synthUI.tab, synthUI.zone = synthTabMix, synthZoneContent
			synthUI.mixRow = 0
		}),
		{
			file:   name("synth-pads-tabs"),
			settle: 300 * time.Millisecond,
			enter:  enter,
			ready:  ready,
			arrive: func(*Config) {
				synthUI.failShow = true
				synthUI.tab, synthUI.zone = synthTabPads, synthZoneContent
				padsUI.tab, padsUI.band = padsTabPlay, true
				padsUI.cur = 0
			},
			leave: func(*Config) { padsUI.band = false },
		},
	}
}
