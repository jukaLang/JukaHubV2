package main

// boxartaccent_test.go — box art accents in the Games library: console
// accents win, the theme file can turn box art accents off, and the colour
// comes from a cover decoded from disk.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func TestThemeFileBoxArtAccentsOff(t *testing.T) {
	off := false
	f := consoleAccentsTestThemeFile()
	f.BoxArtAccents = &off
	p, err := f.toPreset()
	if err != nil {
		t.Fatalf("theme file rejected: %v", err)
	}
	if p.BoxArtAccents == nil || *p.BoxArtAccents {
		t.Fatalf("boxArtAccents false not carried: %#v", p.BoxArtAccents)
	}
	defer setThemeBoxArtAccents(nil)
	setThemeBoxArtAccents(p.BoxArtAccents)
	if boxArtAccentsEnabled() {
		t.Fatal("a theme with boxArtAccents false must turn box art accents off")
	}
	// Absent keeps them on.
	f.BoxArtAccents = nil
	p, err = f.toPreset()
	if err != nil {
		t.Fatalf("theme file rejected: %v", err)
	}
	setThemeBoxArtAccents(p.BoxArtAccents)
	if !boxArtAccentsEnabled() {
		t.Fatal("box art accents should be on when the theme does not turn them off")
	}
}

func TestLibraryAccentPrefersConsoleThenBoxArt(t *testing.T) {
	boxArtAccentReset()
	boxArtAccentCache.mu.Lock()
	boxArtAccentCache.colours["/art/game.png"] = sdl.Color{R: 200, G: 30, B: 90, A: 255}
	boxArtAccentCache.mu.Unlock()
	t.Cleanup(func() {
		boxArtAccentReset()
		setThemeConsoleAccents(nil)
		setThemeBoxArtAccents(nil)
	})
	setThemeConsoleAccents(map[string]string{"SNES": "#8f6bff"})

	col, ok := libraryAccentTarget(&Config{}, "SNES", "/art/game.png")
	if !ok || col.R != 0x8f || col.G != 0x6b || col.B != 0xff {
		t.Fatalf("console accent should win: %#v ok=%v", col, ok)
	}
	setThemeConsoleAccents(nil)
	col, ok = libraryAccentTarget(&Config{}, "SNES", "/art/game.png")
	if !ok || col.R != 200 || col.G != 30 || col.B != 90 {
		t.Fatalf("box art accent should apply without a console accent: %#v ok=%v", col, ok)
	}
	off := false
	setThemeBoxArtAccents(&off)
	if _, ok := libraryAccentTarget(&Config{}, "SNES", "/art/game.png"); ok {
		t.Fatal("boxArtAccents false must stop the box art accent")
	}
}

// waitBoxArtAccent polls until path has a decoded colour, a remembered
// failure, or the deadline passes.
func waitBoxArtAccent(path string) (col sdl.Color, ok bool) {
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if col, ok = boxArtAccentFor(path); ok {
			return col, true
		}
		boxArtAccentCache.mu.Lock()
		failed := boxArtAccentCache.failed[path] && !boxArtAccentCache.pending[path]
		boxArtAccentCache.mu.Unlock()
		if failed {
			return sdl.Color{}, false
		}
		time.Sleep(10 * time.Millisecond)
	}
	return sdl.Color{}, false
}

func TestBoxArtAccentDecodesCover(t *testing.T) {
	boxArtAccentReset()
	t.Cleanup(boxArtAccentReset)

	path := filepath.Join(t.TempDir(), "cover.png")
	pic := image.NewNRGBA(image.Rect(0, 0, 24, 24))
	for y := 0; y < 24; y++ {
		for x := 0; x < 24; x++ {
			pic.SetNRGBA(x, y, color.NRGBA{R: 220, G: 40, B: 120, A: 255})
		}
	}
	file, err := os.Create(path)
	if err != nil {
		t.Fatalf("create cover: %v", err)
	}
	if err := png.Encode(file, pic); err != nil {
		file.Close()
		t.Fatalf("encode cover: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatalf("close cover: %v", err)
	}

	if _, ok := boxArtAccentFor(path); ok {
		t.Fatal("the first call starts the decode and should not report a colour yet")
	}
	col, ok := waitBoxArtAccent(path)
	if !ok {
		t.Fatal("the cover colour did not decode in time")
	}
	if col != (sdl.Color{R: 220, G: 40, B: 120, A: 255}) {
		t.Fatalf("cover colour = %#v, want 220/40/120/255", col)
	}
	// The colour is cached: the next call returns it at once.
	if again, ok := boxArtAccentFor(path); !ok || again != col {
		t.Fatalf("cached colour = %#v ok=%v, want %#v", again, ok, col)
	}
	// A missing cover reports no colour.
	if _, ok := boxArtAccentFor(filepath.Join(t.TempDir(), "missing.png")); ok {
		t.Fatal("a missing cover has no colour")
	}
	// A file that is not a picture fails once and is remembered as failed,
	// so it is not retried every frame.
	bad := filepath.Join(t.TempDir(), "bad.png")
	if err := os.WriteFile(bad, []byte("not a picture"), 0o644); err != nil {
		t.Fatalf("write bad cover: %v", err)
	}
	if _, ok := waitBoxArtAccent(bad); ok {
		t.Fatal("a bad cover should not report a colour")
	}
	boxArtAccentCache.mu.Lock()
	failed := boxArtAccentCache.failed[bad]
	pending := boxArtAccentCache.pending[bad]
	boxArtAccentCache.mu.Unlock()
	if !failed || pending {
		t.Fatalf("bad cover failed=%v pending=%v, want failed and not pending", failed, pending)
	}
	if _, ok := boxArtAccentFor(bad); ok {
		t.Fatal("a remembered failure should stay without a colour")
	}
}
