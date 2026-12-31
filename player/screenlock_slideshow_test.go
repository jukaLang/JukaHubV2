package main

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

func writeScreenlockTestPNG(t *testing.T, path string, c color.RGBA) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatalf("create %s: %v", path, err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatalf("encode %s: %v", path, err)
	}
	if err := f.Close(); err != nil {
		t.Fatalf("close %s: %v", path, err)
	}
}

// A lock-screen slideshow moves from one chosen picture to the next without
// ever showing the default idle screen in between, and skips a picture that
// cannot be decoded instead of stalling on it.
func TestLockScreenSlideshowKeepsAPictureUpAndSkipsBrokenOnes(t *testing.T) {
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Skipf("SDL video is not available: %v", err)
	}
	dir := t.TempDir()
	a := filepath.Join(dir, "a.png")
	c := filepath.Join(dir, "c.png")
	broken := filepath.Join(dir, "b.png")
	writeScreenlockTestPNG(t, a, color.RGBA{R: 200, G: 30, B: 30, A: 255})
	writeScreenlockTestPNG(t, c, color.RGBA{R: 30, G: 30, B: 200, A: 255})
	if err := os.WriteFile(broken, []byte("not a picture"), 0o644); err != nil {
		t.Fatalf("write broken picture: %v", err)
	}

	oldW, oldH := screenWidth, screenHeight
	screenWidth, screenHeight = 64, 64
	surface, err := sdl.CreateRGBSurface(0, 64, 64, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		t.Fatalf("software renderer: %v", err)
	}
	resetScreenlockState()
	saverPicForget("")
	t.Cleanup(func() {
		resetScreenlockState()
		saverPicForget("")
		_ = renderer.Destroy()
		surface.Free()
		screenWidth, screenHeight = oldW, oldH
	})

	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{
		screenlockImagesKey: []string{a, broken, c},
	}}}

	// The first picture decodes on the worker; the default backdrop may show
	// until it is ready.
	deadline := time.Now().Add(5 * time.Second)
	for ssImage.shown != a {
		drawScreenlockImage(renderer, cfg, 255)
		if time.Now().After(deadline) {
			t.Fatalf("first picture never appeared: shown=%q path=%q dead=%v", ssImage.shown, ssImage.path, ssImage.dead)
		}
		time.Sleep(5 * time.Millisecond)
	}

	// Let the dwell time run out. From here on every frame must keep a picture
	// on screen: broken b is skipped and the slideshow lands on c.
	ssImage.shownAt = time.Now().Add(-screenlockSlideInterval - time.Millisecond)
	deadline = time.Now().Add(5 * time.Second)
	for ssImage.shown != c {
		if !drawScreenlockImage(renderer, cfg, 255) {
			t.Fatalf("picture vanished during rotation: shown=%q path=%q dead=%v", ssImage.shown, ssImage.path, ssImage.dead)
		}
		if time.Now().After(deadline) {
			t.Fatalf("slideshow did not reach the picture after the broken one: shown=%q path=%q dead=%v", ssImage.shown, ssImage.path, ssImage.dead)
		}
		time.Sleep(5 * time.Millisecond)
	}
	if !ssImage.dead[broken] {
		t.Fatalf("broken picture was not skipped: dead=%v", ssImage.dead)
	}
	if ssImage.prev == nil {
		t.Fatalf("no previous picture kept for the cross-fade")
	}
	if !drawScreenlockImage(renderer, cfg, 255) {
		t.Fatalf("picture vanished after rotation")
	}

	// Once the fade is over the old texture is released.
	ssImage.shownAt = time.Now().Add(-saverLockFadeIn - time.Millisecond)
	if !drawScreenlockImage(renderer, cfg, 255) {
		t.Fatalf("picture vanished after the fade")
	}
	if ssImage.prev != nil {
		t.Fatalf("previous picture texture was not released after the fade")
	}
}
