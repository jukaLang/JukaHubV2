package main

import (
	"testing"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// A white frame must come out white in the middle: red from the left eye plus
// cyan from the right. If the second eye overwrites the first, red is lost.
func TestAnaglyphCompositeKeepsBothEyes(t *testing.T) {
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, 64, 32, 32, uint32(sdl.PIXELFORMAT_ARGB8888))
	if err != nil {
		t.Skipf("no SDL surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Skipf("no software renderer: %v", err)
	}
	defer renderer.Destroy()

	oldW, oldH := screenWidth, screenHeight
	screenWidth, screenHeight = 64, 32
	defer func() {
		anaglyphCleanup()
		screenWidth, screenHeight = oldW, oldH
	}()
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{"anaglyph3d": true}

	anaglyphBegin(renderer, c)
	_ = renderer.SetDrawColor(255, 255, 255, 255)
	_ = renderer.FillRect(nil)
	anaglyphEnd(renderer, c)

	px := make([]byte, 4)
	if err := renderer.ReadPixels(&sdl.Rect{X: 32, Y: 16, W: 1, H: 1}, uint32(sdl.PIXELFORMAT_ARGB8888), unsafe.Pointer(&px[0]), 4); err != nil {
		t.Fatalf("read pixel: %v", err)
	}
	// ARGB8888 is stored little-endian: B, G, R, A.
	if px[2] < 250 || px[1] < 250 || px[0] < 250 {
		t.Fatalf("centre pixel R=%d G=%d B=%d, want white", px[2], px[1], px[0])
	}
}

// A side-by-side video with two white eyes must come out white: red from the
// left eye plus cyan from the right.
func TestVideoAnaglyphKeepsBothEyes(t *testing.T) {
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, 64, 32, 32, uint32(sdl.PIXELFORMAT_ARGB8888))
	if err != nil {
		t.Skipf("no SDL surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Skipf("no software renderer: %v", err)
	}
	defer renderer.Destroy()
	frame, err := sdl.CreateRGBSurfaceWithFormat(0, 96, 32, 32, uint32(sdl.PIXELFORMAT_ARGB8888))
	if err != nil {
		t.Fatal(err)
	}
	defer frame.Free()
	_ = frame.FillRect(nil, 0xffffffff)
	tex, err := renderer.CreateTextureFromSurface(frame)
	if err != nil {
		t.Fatal(err)
	}
	defer tex.Destroy()

	oldApp := appConfig
	defer func() { appConfig = oldApp }()
	appConfig = &Config{}
	appConfig.Variables.Custom = map[string]interface{}{"videoAnaglyph3d": "true"}

	drawVideoFrameAreaSized(renderer, tex, 96, 32, 0, 0, 64, 32)

	px := make([]byte, 4)
	if err := renderer.ReadPixels(&sdl.Rect{X: 32, Y: 16, W: 1, H: 1}, uint32(sdl.PIXELFORMAT_ARGB8888), unsafe.Pointer(&px[0]), 4); err != nil {
		t.Fatalf("read pixel: %v", err)
	}
	if px[2] < 250 || px[1] < 250 || px[0] < 250 {
		t.Fatalf("centre pixel R=%d G=%d B=%d, want white", px[2], px[1], px[0])
	}
}
