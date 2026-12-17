package main

// gpu_bake_software_test.go — the shape and background-gradient caches bake
// into software surfaces and upload once, instead of switching the renderer's
// target texture for every new shape or gradient. These tests paint through a
// real software renderer and read the pixels back, so a regression to the
// target-switching path or a wrong upload shows up as a missing or misplaced
// pixel.

import (
	"testing"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

func newBakeTestRenderer(t *testing.T, w, h int32) (*sdl.Renderer, *sdl.Surface) {
	t.Helper()
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("initialize SDL video: %v", err)
	}
	surface, err := sdl.CreateRGBSurface(0, w, h, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("create test surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		t.Fatalf("create software renderer: %v", err)
	}
	return renderer, surface
}

func readBakeTestPixels(t *testing.T, renderer *sdl.Renderer, w, h int32) []byte {
	t.Helper()
	px := make([]byte, int(w*h*4))
	if err := renderer.ReadPixels(nil, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&px[0]), int(w*4)); err != nil {
		t.Fatalf("read pixels: %v", err)
	}
	return px
}

func bakeTestPixel(px []byte, w, x, y int32) sdl.Color {
	off := (int(y)*int(w) + int(x)) * 4
	// ARGB8888 is B,G,R,A in memory.
	return sdl.Color{R: px[off+2], G: px[off+1], B: px[off], A: px[off+3]}
}

func bakeTestColorNear(a, b sdl.Color) bool {
	return abs8(a.R, b.R) <= 2 && abs8(a.G, b.G) <= 2 && abs8(a.B, b.B) <= 2
}

func TestShapeCacheBakesThroughSoftwareSurface(t *testing.T) {
	renderer, surface := newBakeTestRenderer(t, 64, 64)
	defer func() {
		ClearShapeCache()
		renderer.Destroy()
		surface.Free()
	}()
	ClearShapeCache()

	renderer.SetDrawColor(10, 20, 30, 255)
	renderer.Clear()
	beforeDraws := shapeTextures.textureDraws

	shape := sdl.Color{R: 200, G: 40, B: 60, A: 255}
	fillRoundedRect(renderer, 8, 8, 48, 48, 10, shape)
	if got := len(shapeTextures.entries); got != 1 {
		t.Fatalf("first draw cached %d shapes, want 1", got)
	}
	// The second draw must reuse the uploaded texture, not bake again.
	fillRoundedRect(renderer, 8, 8, 48, 48, 10, shape)
	if got := len(shapeTextures.entries); got != 1 {
		t.Fatalf("second draw cached %d shapes in total, want 1", got)
	}
	if got := shapeTextures.textureDraws - beforeDraws; got != 1 {
		t.Fatalf("second draw made %d cache hits, want 1", got)
	}

	px := readBakeTestPixels(t, renderer, 64, 64)
	if got := bakeTestPixel(px, 64, 32, 32); !bakeTestColorNear(got, shape) {
		t.Errorf("shape centre = %+v, want %+v", got, shape)
	}
	if got := bakeTestPixel(px, 64, 2, 2); !bakeTestColorNear(got, sdl.Color{R: 10, G: 20, B: 30, A: 255}) {
		t.Errorf("background corner = %+v, want the cleared background", got)
	}
}

func TestShapeCacheBakesOnSoftwareRenderer(t *testing.T) {
	renderer, surface := newBakeTestRenderer(t, 64, 64)
	defer func() {
		ClearShapeCache()
		renderer.Destroy()
		surface.Free()
	}()
	ClearShapeCache()

	var bakeTarget *sdl.Texture
	called := false
	drawShapeCachedAt(renderer, shapeKindFillRound, 32, 32, sdl.Rect{X: 8, Y: 8, W: 32, H: 32}, 6, 0,
		sdl.Color{R: 200, G: 40, B: 60, A: 255}, func(rr *sdl.Renderer, ox, oy, w, h int32) {
			called = true
			bakeTarget = rr.GetRenderTarget()
			rr.SetDrawColor(200, 40, 60, 255)
			rr.FillRect(&sdl.Rect{X: ox, Y: oy, W: w, H: h})
		})
	if !called {
		t.Fatal("shape paint callback was not called")
	}
	if bakeTarget != nil {
		t.Fatalf("shape bake painted with render target %p; want the software surface (nil target)", bakeTarget)
	}
}

func TestWebShadowCacheBakesOnSoftwareRenderer(t *testing.T) {
	renderer, surface := newBakeTestRenderer(t, 64, 64)
	defer func() {
		ClearShapeCache()
		renderer.Destroy()
		surface.Free()
	}()
	ClearShapeCache()

	key := shapeCacheKey{
		kind:      shapeKindBoxShadow,
		renderer:  renderer,
		color:     sdl.Color{R: 0, G: 0, B: 0, A: 128},
		w:         32,
		h:         32,
		r:         4,
		thickness: 4,
	}
	var bakeTarget *sdl.Texture
	called := false
	ok := drawWebShadowTexture(renderer, sdl.Rect{X: 8, Y: 8, W: 32, H: 32}, key, func(rr *sdl.Renderer) {
		called = true
		bakeTarget = rr.GetRenderTarget()
		rr.SetDrawColor(0, 0, 0, 128)
		rr.FillRect(&sdl.Rect{X: 0, Y: 0, W: 32, H: 32})
	})
	if !ok {
		t.Fatal("drawWebShadowTexture returned false")
	}
	if !called {
		t.Fatal("web shadow paint callback was not called")
	}
	if bakeTarget != nil {
		t.Fatalf("web shadow bake painted with render target %p; want the software surface (nil target)", bakeTarget)
	}
}

func TestBgGradientTextureUsesSoftwareSurface(t *testing.T) {
	renderer, surface := newBakeTestRenderer(t, 32, 32)
	defer func() {
		ClearBgGradientCache()
		renderer.Destroy()
		surface.Free()
	}()
	ClearBgGradientCache()

	want := sdl.Color{R: 12, G: 34, B: 56, A: 255}
	var bakeTarget *sdl.Texture
	tex := buildBgGradientTexture(renderer, 32, 32, func(rr *sdl.Renderer, w, h int32) {
		bakeTarget = rr.GetRenderTarget()
		rr.SetDrawColor(want.R, want.G, want.B, want.A)
		rr.FillRect(&sdl.Rect{X: 0, Y: 0, W: w, H: h})
	})
	if tex == nil {
		t.Fatal("buildBgGradientTexture returned nil")
	}
	defer tex.Destroy()
	if bakeTarget != nil {
		t.Fatalf("gradient bake painted with render target %p; want the software surface (nil target)", bakeTarget)
	}
	if err := renderer.Copy(tex, nil, &sdl.Rect{X: 0, Y: 0, W: 32, H: 32}); err != nil {
		t.Fatalf("copy gradient texture: %v", err)
	}
	px := readBakeTestPixels(t, renderer, 32, 32)
	if got := bakeTestPixel(px, 32, 16, 16); !bakeTestColorNear(got, want) {
		t.Errorf("gradient pixel = %+v, want %+v", got, want)
	}
}

func TestWallpaperScrimTextureUsesSoftwareSurface(t *testing.T) {
	oldW, oldH := screenWidth, screenHeight
	screenWidth, screenHeight = 64, 120
	defer func() {
		screenWidth, screenHeight = oldW, oldH
	}()
	renderer, surface := newBakeTestRenderer(t, 64, 120)
	defer func() {
		ClearBgGradientCache()
		renderer.Destroy()
		surface.Free()
	}()
	ClearBgGradientCache()

	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	scrim := buildWallpaperScrim(renderer)
	if scrim == nil {
		t.Fatal("buildWallpaperScrim returned nil")
	}
	if bgGrads.scrimFailed {
		t.Fatal("wallpaper scrim marked failed")
	}
	if err := renderer.Copy(scrim, nil, &sdl.Rect{X: 0, Y: screenHeight - 80, W: screenWidth, H: 80}); err != nil {
		t.Fatalf("copy scrim texture: %v", err)
	}
	px := readBakeTestPixels(t, renderer, 64, 120)
	top := bakeTestPixel(px, 64, 32, screenHeight-80)
	bottom := bakeTestPixel(px, 64, 32, screenHeight-1)
	if top.R > 100 || top.G > 100 || top.B > 100 {
		t.Errorf("scrim top = %+v, want a dark ramp", top)
	}
	if bottom.R < 240 || bottom.G < 240 || bottom.B < 240 {
		t.Errorf("scrim bottom = %+v, want the clear end of the ramp", bottom)
	}
}
