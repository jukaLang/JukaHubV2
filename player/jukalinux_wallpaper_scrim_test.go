package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// The wallpaper scrim is baked into one texture and copied per frame. It must
// look exactly like the 20 per-frame band fills it replaces, and a second
// frame must reuse the texture instead of baking it again.
func TestJukaLinuxWallpaperScrimMatchesBandsAndReusesTexture(t *testing.T) {
	g := newJlxTestRig(t, 160, 90, 0, false, true)
	jlxWallpaperRelease()
	const id = "midnight-aurora"
	tex := jlxWallpaperTexture(g.r, id)
	if tex == nil {
		t.Skip("wallpaper art is not readable")
	}
	L := jlxPaletteFor("dark")
	dst := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	drawBase := func() {
		_ = g.r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		_ = g.r.SetClipRect(nil)
		jlxSetColor(g.r, sdl.Color{R: 0, G: 0, B: 0, A: 255})
		_ = g.r.FillRect(&dst)
		if !jlxDrawTextureCover(g.r, tex, dst) {
			t.Fatal("the wallpaper picture did not draw")
		}
	}

	// Reference: the old direct bands, frame by frame.
	drawBase()
	jlxDrawWallpaperScrimBands(g.r, screenWidth, screenHeight, false)
	jlxSetColor(g.r, sdl.Color{R: 0, G: 0, B: 0, A: 70})
	_ = g.r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: 1})
	g.r.Present()
	ref := jlxTestSurfaceImage(t, g.surface)

	// Cached path.
	_ = g.r.SetDrawColor(0, 0, 0, 255)
	_ = g.r.Clear()
	if !jlxDrawWallpaperPicture(g.r, tex, L) {
		t.Fatal("the cached wallpaper path did not draw")
	}
	g.r.Present()
	got := jlxTestSurfaceImage(t, g.surface)
	b := ref.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			i := ref.PixOffset(x, y)
			for c := 0; c < 3; c++ {
				d := int(got.Pix[i+c]) - int(ref.Pix[i+c])
				if d < -4 || d > 4 {
					t.Fatalf("pixel %d,%d = %v, direct bands gave %v", x, y, got.Pix[i:i+4], ref.Pix[i:i+4])
				}
			}
		}
	}

	if jlxWallpaperCache.scrimTex == nil {
		t.Fatal("the scrim was not baked")
	}
	first := jlxWallpaperCache.scrimTex
	_ = g.r.SetDrawColor(0, 0, 0, 255)
	_ = g.r.Clear()
	jlxDrawWallpaperPicture(g.r, tex, L)
	if jlxWallpaperCache.scrimTex != first {
		t.Fatal("the scrim was baked again on the next frame")
	}

	jlxWallpaperRelease()
	if jlxWallpaperCache.scrimTex != nil {
		t.Fatal("the scrim texture was not released")
	}
}
