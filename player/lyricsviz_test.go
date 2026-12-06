package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// configWithVisualizer is a bare config whose visualizer style can be set.
func configWithVisualizer() *Config {
	return &Config{Variables: Variables{Custom: map[string]interface{}{}}}
}

// TestLyricStageNamesAreReachable checks the lyric stages are part of the one
// style list the rest of the app steps through: their names resolve back to
// their own index, and every name is unique.
func TestLyricStageNamesAreReachable(t *testing.T) {
	if len(musicVizNames) != lyricStageFirst+len(lyricStageNames) {
		t.Fatalf("musicVizNames has %d styles, want %d sound + %d lyric",
			len(musicVizNames), lyricStageFirst, len(lyricStageNames))
	}
	seen := make(map[string]bool, len(musicVizNames))
	for i, name := range musicVizNames {
		if strings.TrimSpace(name) == "" {
			t.Fatalf("style %d has no name", i)
		}
		if seen[strings.ToLower(name)] {
			t.Fatalf("duplicate style name %q at %d", name, i)
		}
		seen[strings.ToLower(name)] = true
		if i >= lyricStageFirst && name != lyricStageNames[i-lyricStageFirst] {
			t.Fatalf("style %d = %q, want lyric stage %q", i, name, lyricStageNames[i-lyricStageFirst])
		}
		config := configWithVisualizer()
		config.Variables.Custom[musicVizStyleKey] = name
		if got := musicVizStyle(config); got != i {
			t.Fatalf("musicVizStyle(%q) = %d, want %d", name, got, i)
		}
	}
	// The stepping wraps in both directions and lands on a lyric stage.
	config := configWithVisualizer()
	musicVizSetStyle(config, lyricStageFirst+len(lyricStageNames)-1)
	musicVizSetStyle(config, musicVizStyle(config)+1)
	if got := musicVizStyle(config); got != 0 {
		t.Fatalf("stepping past the last style gave %d, want 0", got)
	}
}

// TestLyricRevealCountRevealsInOrder checks the letters arrive one by one and
// the whole line is up shortly after its stamp.
func TestLyricRevealCountRevealsInOrder(t *testing.T) {
	const n = 20
	if got := lyricRevealCount(0, n); got != 0 {
		t.Fatalf("reveal at the stamp = %d, want 0", got)
	}
	if got := lyricRevealCount(-1, n); got != 0 {
		t.Fatalf("reveal before the stamp = %d, want 0", got)
	}
	prev := 0
	for age := 0.0; age < float64(n)*lyricStagePerChar+1; age += 0.01 {
		got := lyricRevealCount(age, n)
		if got < prev {
			t.Fatalf("reveal went backwards at %.2fs: %d after %d", age, got, prev)
		}
		if got-prev > 1 && prev > 0 {
			t.Fatalf("reveal jumped from %d to %d at %.2fs", prev, got, age)
		}
		prev = got
	}
	if got := lyricRevealCount(float64(n)*lyricStagePerChar+lyricStageEnter, n); got != n {
		t.Fatalf("reveal at the end = %d, want %d", got, n)
	}
	if got := lyricRevealCount(1, 0); got != 0 {
		t.Fatalf("reveal of an empty line = %d, want 0", got)
	}
}

// TestLyricLetterEnterRisesToFull checks one letter's arrival never overshoots
// and finishes inside its window.
func TestLyricLetterEnterRisesToFull(t *testing.T) {
	if got := lyricLetterEnter(0, 3); got != 0 {
		t.Fatalf("enter at the stamp = %v, want 0", got)
	}
	// Letter 3 waits 3*lyricStagePerChar (0.135 s) before it starts.
	if got := lyricLetterEnter(0.1, 3); got != 0 {
		t.Fatalf("enter before its turn = %v, want 0", got)
	}
	if got := lyricLetterEnter(3*lyricStagePerChar+lyricStageEnter, 3); got != 1 {
		t.Fatalf("enter at the end of its window = %v, want 1", got)
	}
	if got := lyricLetterEnter(10, 3); got != 1 {
		t.Fatalf("enter long after = %v, want 1", got)
	}
}

// TestLyricLineProgressFollowsTheNextLine checks the karaoke fill uses the
// gap to the next line, and the track's end for the last one.
func TestLyricLineProgressFollowsTheNextLine(t *testing.T) {
	lines := []lyricLine{{At: 10, Text: "one"}, {At: 14, Text: "two"}}
	cases := []struct {
		name     string
		idx      int
		pos, dur float64
		want     float64
	}{
		{"before", 0, 9, 60, 0},
		{"halfway", 0, 12, 60, 0.5},
		{"at the next line", 0, 14, 60, 1},
		{"last line uses the track", 1, 17, 20, 0.5},
		{"no index", -1, 12, 60, 0},
	}
	for _, c := range cases {
		if got := lyricLineProgress(lines, c.idx, c.pos, c.dur); got != c.want {
			t.Fatalf("%s: progress = %v, want %v", c.name, got, c.want)
		}
	}
	// Unknown duration: the last line owns four seconds, not the rest of time.
	if got := lyricLineProgress(lines, 1, 16, 0); got != 0.5 {
		t.Fatalf("last line with no duration = %v, want 0.5", got)
	}
}

// TestLyricFitScaleNeverEnlarges checks short lines keep the face's size and
// long ones are squeezed, never below the floor.
func TestLyricFitScaleNeverEnlarges(t *testing.T) {
	if got := lyricFitScale(100, 800); got != 1 {
		t.Fatalf("a short line scaled to %v, want 1", got)
	}
	if got := lyricFitScale(700, 800); got != 1 {
		t.Fatalf("a line inside the margins scaled to %v, want 1", got)
	}
	// At the stage's own width it is inset to the 90% margin the type needs.
	if got := lyricFitScale(800, 800); got != 0.90 {
		t.Fatalf("a line at the stage width scaled to %v, want 0.90", got)
	}
	long := lyricFitScale(4000, 800)
	if long >= 1 || long < lyricFitFloor {
		t.Fatalf("a very long line scaled to %v, want within [%v,1)", long, lyricFitFloor)
	}
	if got := lyricFitScale(0, 0); got != 1 {
		t.Fatalf("unmeasured line scaled to %v, want 1", got)
	}
}

// TestLyricWrapSplitOnlyBreaksLongLines checks wrapping happens only when the
// line cannot be shrunk far enough, and only at a space.
func TestLyricWrapSplitOnlyBreaksLongLines(t *testing.T) {
	if got := lyricWrapSplit("short line", 100, 800); got != -1 {
		t.Fatalf("a short line split at %d, want -1", got)
	}
	if got := lyricWrapSplit("nospacesatallhere", 4000, 800); got != -1 {
		t.Fatalf("a line with no spaces split at %d, want -1", got)
	}
	text := "the city hums beneath a borrowed sky and every window keeps a light"
	runes := []rune(text)
	k := lyricWrapSplit(text, 4000, 800)
	if k <= 0 || k >= len(runes)-1 {
		t.Fatalf("split index %d out of range for %d runes", k, len(runes))
	}
	if runes[k] != ' ' {
		t.Fatalf("split at rune %q, not a space", runes[k])
	}
	first, second := lyricWrap2(text, 4000, 800)
	if first == "" || second == "" {
		t.Fatalf("wrapped rows = %q / %q, want both non-empty", first, second)
	}
	if strings.Contains(first, second) || strings.Contains(second, first) {
		t.Fatalf("wrapped rows overlap: %q / %q", first, second)
	}
}

// TestLyricGlitchShiftIsSmallAndStable checks Holo Grid's tear is a hash of
// the column and the clock: repeatable, and never more than two pixels.
func TestLyricGlitchShiftIsSmallAndStable(t *testing.T) {
	moved := 0
	for col := int32(0); col < 200; col++ {
		sh := lyricGlitchShift(col, 12.5)
		if sh != lyricGlitchShift(col, 12.5) {
			t.Fatalf("column %d shifted differently twice", col)
		}
		if sh < -2 || sh > 2 {
			t.Fatalf("column %d shifted by %d, want at most 2", col, sh)
		}
		if sh != 0 {
			moved++
		}
	}
	if moved == 0 {
		t.Fatal("no column ever shifts, so the tear never shows")
	}
	if moved > 120 {
		t.Fatalf("%d of 200 columns shift; the picture would be noise", moved)
	}
}

// TestLyricEmptyCaptionStates checks the middle of the stage says something
// useful instead of nothing.
func TestLyricEmptyCaptionStates(t *testing.T) {
	lines := []lyricLine{{At: 1, Text: "a line"}}
	if got := lyricEmptyCaption(lyricStage{lines: lines, idx: 0, live: true}); got != "" {
		t.Fatalf("caption with a line = %q, want empty", got)
	}
	if got := lyricEmptyCaption(lyricStage{live: true}); got != "No lyrics for this track" {
		t.Fatalf("caption with no lyrics = %q", got)
	}
	if got := lyricEmptyCaption(lyricStage{live: false}); got != "Nothing playing" {
		t.Fatalf("caption while stopped = %q", got)
	}
	if got := lyricEmptyCaption(lyricStage{lines: lines, idx: -1, live: true}); got != "…" {
		t.Fatalf("caption before the first line = %q", got)
	}
}

// TestLyricStopsSortThePalette checks the ink always comes from the brighter
// stops, including a light iPod theme whose page colour is pal[3].
func TestLyricStopsSortThePalette(t *testing.T) {
	dark := [4]sdl.Color{{R: 8, G: 11, B: 18}, {R: 60, G: 70, B: 90}, {R: 140, G: 160, B: 200}, {R: 240, G: 245, B: 250}}
	bg, dim, mid, hot := lyricStops(dark)
	if bg != dark[0] || hot != dark[3] {
		t.Fatalf("dark palette stops = %+v %+v %+v %+v", bg, dim, mid, hot)
	}
	light := [4]sdl.Color{{R: 30, G: 30, B: 30}, {R: 120, G: 120, B: 120}, {R: 200, G: 200, B: 200}, {R: 250, G: 250, B: 245}}
	bg, dim, mid, hot = lyricStops(light)
	if bg != light[0] {
		t.Fatalf("light palette background = %+v, want the darkest stop", bg)
	}
	lum := func(c sdl.Color) int { return int(c.R)*299 + int(c.G)*587 + int(c.B)*114 }
	if lum(dim) > lum(mid) || lum(mid) > lum(hot) {
		t.Fatalf("light palette ink is not ordered dim..hot: %+v %+v %+v", dim, mid, hot)
	}
	scrambled := [4]sdl.Color{{R: 200, G: 200, B: 200}, {R: 10, G: 10, B: 10}, {R: 250, G: 250, B: 250}, {R: 90, G: 90, B: 90}}
	bg, _, _, hot = lyricStops(scrambled)
	if lum(bg) >= lum(hot) {
		t.Fatalf("scrambled palette background %+v is not darker than the ink %+v", bg, hot)
	}
}

// TestLyricStageDitherAndPalettesAreIndependent guards the stage against the
// one change that would make it invisible: ink drawn in the background stop.
func TestLyricShadePicksDimMidHot(t *testing.T) {
	pal := [4]sdl.Color{{R: 0, G: 0, B: 0}, {R: 60, G: 60, B: 60}, {R: 150, G: 150, B: 150}, {R: 240, G: 240, B: 240}}
	_, dim, mid, hot := lyricStops(pal)
	if got := lyricShade(dim, mid, hot, 0); got != dim {
		t.Fatalf("shade at 0 = %+v, want dim", got)
	}
	if got := lyricShade(dim, mid, hot, 0.5); got != mid {
		t.Fatalf("shade at 0.5 = %+v, want mid", got)
	}
	if got := lyricShade(dim, mid, hot, 0.95); got != hot {
		t.Fatalf("shade at 0.95 = %+v, want hot", got)
	}
}

// TestLyricStageKeepsItsTypeInsideTheStage draws every lyric stage in the real
// full-screen visualizer at both canvases and checks the type the stage laid
// out stays inside the stage it was given.
func TestLyricStageKeepsItsTypeInsideTheStage(t *testing.T) {
	legibleTestInitFonts(t)
	oldW, oldH := screenWidth, screenHeight
	t.Cleanup(func() { screenWidth, screenHeight = oldW, oldH })
	cfg := &Config{}
	musicContainmentSeed(t)

	music.mu.Lock()
	oldLyrics, oldShow := music.lyrics, music.showLyrics
	music.lyrics = []lyricLine{
		{At: 0.0, Text: "The city hums beneath a borrowed sky"},
		{At: 2.0, Text: "and every window keeps a light for you"},
		{At: 6.0, Text: "so sing it slow"},
	}
	music.position, music.duration = 2.6, 214
	music.showLyrics = true
	music.visualizerFull = true
	music.mu.Unlock()
	t.Cleanup(func() {
		music.mu.Lock()
		music.lyrics, music.showLyrics = oldLyrics, oldShow
		music.mu.Unlock()
	})

	// A line long enough that the stage has to break it in two.
	music.mu.Lock()
	music.lyrics[1].Text = "and every window on the avenue keeps a light for you tonight"
	music.mu.Unlock()

	for _, c := range []struct {
		name          string
		width, height int32
	}{
		{"wide", 1280, 720},
		{"compact", 1024, 768},
	} {
		t.Run(c.name, func(t *testing.T) {
			screenWidth, screenHeight = c.width, c.height
			renderer := musicContainmentRenderer(t, c.width, c.height)
			for i := range lyricStageNames {
				style := lyricStageFirst + i
				musicVizSetStyle(cfg, style)
				lyricDraw.plan = lyricDraw.plan[:0]
				renderMusicFullVisualizer(renderer, cfg)
				stage := musicVisualizerLayout.spectrum
				if stage.W <= 0 || stage.H <= 0 {
					t.Fatalf("%s: %s drew no stage (%+v)", c.name, lyricStageNames[i], stage)
				}
				if stage.Y < 0 || stage.Y+stage.H > c.height {
					t.Fatalf("%s: %s stage %+v is off the canvas", c.name, lyricStageNames[i], stage)
				}
				plan := lyricDraw.plan
				if len(plan) == 0 {
					t.Fatalf("%s: %s laid out no glyphs for a line that exists", c.name, lyricStageNames[i])
				}
				for _, g := range plan {
					if g.x < stage.X || g.x+g.w > stage.X+stage.W {
						t.Fatalf("%s: %s glyph %q at %d..%d is outside the stage %d..%d",
							c.name, lyricStageNames[i], g.text, g.x, g.x+g.w, stage.X, stage.X+stage.W)
					}
					// The stages shift letters by a few pixels (wave, tear,
					// lift) and the shadow sits one pixel lower.
					if g.y < stage.Y-12 || g.y+int32(float64(measureGlyphHeight(t, g))) > stage.Y+stage.H+2 {
						t.Fatalf("%s: %s glyph %q at y=%d is outside the stage %+v",
							c.name, lyricStageNames[i], g.text, g.y, stage)
					}
				}
			}
		})
	}
}

// measureGlyphHeight is the height of a planned glyph at its scale.
func measureGlyphHeight(t *testing.T, g lyricGlyph) int {
	t.Helper()
	font := lyricStageFace(&Config{}, musicVisualizerLayout.spectrum.H)
	if font == nil {
		return 0
	}
	_, h := measureTextRaw(font, g.text)
	return int(float64(h) * g.scale)
}
