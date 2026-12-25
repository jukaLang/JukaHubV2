package main

// synth_features_test.go covers the Synth's newer tools: master drive and
// reverb in the engine, the added presets and kits, Undo / Redo history, and
// the Mix rows and keys that reach them.

import (
	"math"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// synthFeatureSave keeps the page state, project and history across a test.
func synthFeatureSave(t *testing.T) {
	t.Helper()
	prevUI := synthUI
	synth.mu.Lock()
	prevProj, prevLoaded, prevDirty := synth.proj, synth.loaded, synth.dirty
	prevUndo := append([]synthProject(nil), synth.undo...)
	prevRedo := append([]synthProject(nil), synth.redo...)
	synth.mu.Unlock()
	t.Cleanup(func() {
		synthUI = prevUI
		synth.mu.Lock()
		synth.proj, synth.loaded, synth.dirty = prevProj, prevLoaded, prevDirty
		synth.undo, synth.redo = append([]synthProject(nil), prevUndo...), append([]synthProject(nil), prevRedo...)
		synth.mu.Unlock()
	})
}

// renderSynthKick renders one kick hit with the project tuned by tune.
func renderSynthKick(t *testing.T, frames int, tune func(p *synthProject)) []float32 {
	t.Helper()
	const rate = 44100
	p := synthDefaultProject()
	p.DelayFB = 0
	p.Master = 0.8
	for i := range p.Drums {
		p.Drums[i].Delay, p.Drums[i].Pan, p.Drums[i].Volume = 0, 0.5, 0.9
	}
	// A short kick, so the dry tail has died away before the tail check.
	p.Drums[synthLaneKick].Decay = 0.05
	for i := range p.Tones {
		p.Tones[i].Delay = 0
	}
	if tune != nil {
		tune(&p)
	}
	e := newSynthEngine(rate)
	e.proj = &p
	e.drumHit(synthLaneKick, 1)
	out := make([]float32, frames*2)
	for done := 0; done < frames; {
		n := min(512, frames-done)
		e.render(out[2*done:], n)
		done += n
	}
	return out
}

func TestSynthMasterReverbAndDrive(t *testing.T) {
	const rate = 44100
	frames := int(1.2 * rate)
	energy := func(out []float32, from float64) float64 {
		sum := 0.0
		start := int(from*rate) * 2
		for i := start; i < len(out); i++ {
			v := float64(out[i])
			if math.IsNaN(v) || math.IsInf(v, 0) {
				t.Fatalf("sample %d is not a number", i)
			}
			if v < -1.0001 || v > 1.0001 {
				t.Fatalf("sample %d = %v, outside -1..1", i, v)
			}
			sum += math.Abs(v)
		}
		return sum
	}
	dry := renderSynthKick(t, frames, func(p *synthProject) {
		p.Drive, p.Reverb, p.ReverbRoom = 0, 0, 0
	})
	wet := renderSynthKick(t, frames, func(p *synthProject) {
		p.Drive, p.Reverb, p.ReverbRoom = 0, 0.8, 0.8
	})
	dryTail, wetTail := energy(dry, 0.65), energy(wet, 0.65)
	if wetTail <= dryTail*4+0.05 {
		t.Fatalf("reverb tail = %v, dry tail = %v; want a clear tail", wetTail, dryTail)
	}
	// Drive changes the sound and still stays inside the output range.
	clean := renderSynthKick(t, int(0.4*rate), func(p *synthProject) {
		p.Drive, p.Reverb = 0, 0
	})
	driven := renderSynthKick(t, int(0.4*rate), func(p *synthProject) {
		p.Drive, p.Reverb = 0.9, 0
	})
	energy(driven, 0) // also checks bounds and finite samples
	diff := 0.0
	for i := range clean {
		diff += math.Abs(float64(clean[i] - driven[i]))
	}
	if diff < 0.5 {
		t.Fatalf("drive changed the sound by only %v, want an audible difference", diff)
	}
	// A project loaded from a hand-edited file is clamped before it reaches
	// the engine.
	p := synthProject{Drive: 5, Reverb: -2, ReverbRoom: math.NaN()}
	p.sanitize()
	if p.Drive != 1 || p.Reverb != 0 || p.ReverbRoom != 0 {
		t.Fatalf("sanitize gave drive=%v reverb=%v room=%v, want 1/0/0", p.Drive, p.Reverb, p.ReverbRoom)
	}
}

func TestSynthAddedPresetsAndKits(t *testing.T) {
	wantPresets := map[int][]string{
		synthInstBass:   {"Wobble"},
		synthInstLead:   {"Sync"},
		synthInstChords: {"Strings", "Brass"},
	}
	for inst, names := range wantPresets {
		have := map[string]bool{}
		for _, p := range synthPresets[inst] {
			have[p.name] = true
		}
		for _, name := range names {
			if !have[name] {
				t.Fatalf("%s has no preset %q", synthLaneNames[inst], name)
			}
		}
	}
	for _, kit := range []string{"Acoustic", "Trap"} {
		found := false
		for _, k := range synthDrumKits {
			if k.name == kit {
				found = true
			}
		}
		if !found {
			t.Fatalf("no drum kit named %q", kit)
		}
	}
	// Every factory sound survives a round through the project: applying it
	// and sanitising keeps every field in range.
	p := synthDefaultProject()
	for inst := 0; inst < synthInsts; inst++ {
		n := len(synthPresets[inst])
		if inst == synthInstDrums {
			n = len(synthDrumKits)
		}
		for i := 0; i < n; i++ {
			synthApplyPreset(&p, inst, i)
			p.sanitize()
			if got := synthPresetName(&p, inst); got == "" {
				t.Fatalf("instrument %d preset %d has no name", inst, i)
			}
		}
	}
	for _, k := range synthDrumKits {
		for d, drum := range k.drums {
			for _, v := range []float64{drum.Tune, drum.Decay, drum.Volume, drum.Pan, drum.Delay} {
				if v < 0 || v > 1 {
					t.Fatalf("kit %q drum %d has out-of-range value %v", k.name, d, v)
				}
			}
		}
	}
}

func TestSynthUndoRedoHistory(t *testing.T) {
	synthFeatureSave(t)
	synth.mu.Lock()
	synth.loaded = true
	synth.proj = synthDefaultProject()
	synth.undo, synth.redo = nil, nil
	synth.mu.Unlock()

	start := synthSnapshot().BPM
	synthEdit(func(p *synthProject, e *synthEngine) { p.BPM = 130 })
	synthEdit(func(p *synthProject, e *synthEngine) {
		p.Patterns[0].Lanes[synthLaneBass][3] = synthStep{On: true, Note: 5}
	})
	// An edit that changes nothing does not grow the history.
	synth.mu.Lock()
	before := len(synth.undo)
	synth.mu.Unlock()
	synthEdit(func(p *synthProject, e *synthEngine) { p.BPM = p.BPM })
	synth.mu.Lock()
	after := len(synth.undo)
	synth.mu.Unlock()
	if after != before {
		t.Fatalf("a no-op edit added %d undo steps", after-before)
	}

	if !synthUndo() {
		t.Fatal("first Undo reported nothing to undo")
	}
	p := synthSnapshot()
	if p.BPM != 130 || p.Patterns[0].Lanes[synthLaneBass][3].On {
		t.Fatalf("first Undo left bpm=%d step on=%v, want the pattern edit taken back", p.BPM, p.Patterns[0].Lanes[synthLaneBass][3].On)
	}
	if !synthUndo() {
		t.Fatal("second Undo reported nothing to undo")
	}
	if got := synthSnapshot().BPM; got != start {
		t.Fatalf("second Undo left bpm=%d, want %d", got, start)
	}
	if synthUndo() {
		t.Fatal("Undo succeeded with an empty history")
	}
	if !synthRedo() || synthSnapshot().BPM != 130 {
		t.Fatal("Redo did not put the tempo edit back")
	}
	if !synthRedo() || !synthSnapshot().Patterns[0].Lanes[synthLaneBass][3].On {
		t.Fatal("second Redo did not put the pattern edit back")
	}
	if synthRedo() {
		t.Fatal("Redo succeeded with nothing to redo")
	}
	// A new edit drops the Redo branch.
	synthUndo()
	synthEdit(func(p *synthProject, e *synthEngine) { p.Swing = 0.4 })
	if synthRedo() {
		t.Fatal("Redo survived a new edit")
	}
	// The history stops at synthUndoMax and keeps the newest steps.
	for i := 0; i < synthUndoMax+10; i++ {
		synthEdit(func(p *synthProject, e *synthEngine) { p.BPM = 60 + i%40 })
	}
	synth.mu.Lock()
	n := len(synth.undo)
	synth.mu.Unlock()
	if n != synthUndoMax {
		t.Fatalf("undo history = %d steps, want the cap %d", n, synthUndoMax)
	}
}

func TestSynthUndoRedoKeysAndPad(t *testing.T) {
	synthFeatureSave(t)
	synth.mu.Lock()
	synth.loaded = true
	synth.proj = synthDefaultProject()
	synth.undo, synth.redo = nil, nil
	synth.mu.Unlock()
	synthUI.tab, synthUI.zone = synthTabPattern, synthZoneContent
	scene := synthScene{}

	key := func(sym sdl.Keycode, mod sdl.Keymod) {
		scene.handleKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sym, Mod: uint16(mod)}}, nil)
	}
	pad := func(button uint8) {
		scene.handleController(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button, Which: 0}, nil)
	}
	start := synthSnapshot().BPM
	synthEdit(func(p *synthProject, e *synthEngine) { p.BPM = 133 })
	key(sdl.K_z, sdl.KMOD_CTRL)
	if got := synthSnapshot().BPM; got != start {
		t.Fatalf("Ctrl+Z left bpm=%d, want %d", got, start)
	}
	key(sdl.K_y, sdl.KMOD_CTRL)
	if got := synthSnapshot().BPM; got != 133 {
		t.Fatalf("Ctrl+Y left bpm=%d, want 133", got)
	}
	key(sdl.K_z, sdl.KMOD_CTRL)
	key(sdl.K_z, sdl.KMOD_CTRL|sdl.KMOD_SHIFT)
	if got := synthSnapshot().BPM; got != 133 {
		t.Fatalf("Ctrl+Shift+Z left bpm=%d, want 133", got)
	}

	// A pad's stick clicks undo and redo.
	synthEdit(func(p *synthProject, e *synthEngine) { p.BPM = 141 })
	pad(sdl.CONTROLLER_BUTTON_LEFTSTICK)
	if got := synthSnapshot().BPM; got != 133 {
		t.Fatalf("L3 undo left bpm=%d, want 133", got)
	}
	pad(sdl.CONTROLLER_BUTTON_RIGHTSTICK)
	if got := synthSnapshot().BPM; got != 141 {
		t.Fatalf("R3 redo left bpm=%d, want 141", got)
	}
	// L3 on the Play page or Pattern page maps to Undo / Redo, not a Pads key.
	if synthPadAction(&sdl.ControllerButtonEvent{Button: sdl.CONTROLLER_BUTTON_LEFTSTICK}) != synthInUndo ||
		synthPadAction(&sdl.ControllerButtonEvent{Button: sdl.CONTROLLER_BUTTON_RIGHTSTICK}) != synthInRedo {
		t.Fatal("pad stick clicks are not mapped to Undo / Redo")
	}
}

func TestSynthMixRowsForEffectsAndUndo(t *testing.T) {
	rows := synthMixRows()
	if len(rows) != 20 {
		t.Fatalf("Mix rows = %d, want 20 for two full columns of 10", len(rows))
	}
	labels := map[string]bool{}
	for _, r := range rows {
		labels[r.label] = true
	}
	for _, want := range []string{"Drive", "Reverb", "Reverb room", "Undo", "Redo"} {
		if !labels[want] {
			t.Fatalf("Mix is missing the %q row: %v", want, labels)
		}
	}
	// The three new effect rows sit on the right column, after the settings
	// on the left, so the two 10-row columns still fit the page.
	for i, r := range rows {
		switch r.label {
		case "Drive", "Reverb", "Reverb room":
			if i < 10 {
				t.Fatalf("%s is row %d, want the right column (index 10 or later)", r.label, i)
			}
		}
	}
	// The Drive, Reverb and Room sliders edit the project and read back.
	p := synthDefaultProject()
	for _, r := range rows {
		switch r.label {
		case "Drive", "Reverb", "Reverb room":
			r.set(&p, 0.33)
			if got := r.get(&p); math.Abs(got-0.33) > 1e-9 {
				t.Fatalf("%s slider set to 0.33 reads %v", r.label, got)
			}
			if r.text == nil || !strings.Contains(r.text(&p), "%") {
				t.Fatalf("%s slider has no percent text", r.label)
			}
		}
	}
}
