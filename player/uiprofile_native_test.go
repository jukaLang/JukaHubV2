package main

import (
	"math"
	"testing"
)

// TestBrickProfileDrawsAtItsNativePanel pins the Brick family's canvas to the
// panel it is shown on. At 960x720 SDL had to upscale every frame by 1.0667x,
// which turned glyph edges into steps; at 1024x768 the frame is the panel.
func TestBrickProfileDrawsAtItsNativePanel(t *testing.T) {
	for _, device := range []DeviceModel{DeviceTrimuiBrick, DeviceTrimuiBrickPro, DeviceTrimuiHammer} {
		profile, ok := deviceScreenProfileFor(device)
		if !ok {
			t.Fatalf("%s has no screen profile", device)
		}
		if profile.NativeW != 1024 || profile.NativeH != 768 {
			t.Errorf("%s native = %dx%d, want 1024x768", device, profile.NativeW, profile.NativeH)
		}
		if profile.CanvasW != profile.NativeW || profile.CanvasH != profile.NativeH {
			t.Errorf("%s canvas = %dx%d, want the native panel %dx%d (no resample)",
				device, profile.CanvasW, profile.CanvasH, profile.NativeW, profile.NativeH)
		}
	}

	oldW, oldH := screenWidth, screenHeight
	t.Cleanup(func() { screenWidth, screenHeight = oldW, oldH })
	screenWidth, screenHeight = uiCanvasCompactW, uiCanvasCompactH
	if got := uiTextScaleFactor(); math.Abs(got-0.8) > 1e-9 {
		t.Errorf("compact text scale = %.4f, want 0.8 (1024/1280)", got)
	}
}

// TestBrickGeometryFillsTheNativeCanvas checks the one-time map from the
// 1280x720 design into 1024x768: x shrinks by a fifth and y grows by
// 768/720 = 1.0667x, which is exactly what the old 960x720 canvas got after
// SDL upscaled it.
func TestBrickGeometryFillsTheNativeCanvas(t *testing.T) {
	profile, ok := deviceScreenProfileFor(DeviceTrimuiBrick)
	if !ok {
		t.Fatal("Brick has no screen profile")
	}
	cfg := &Config{
		Width:  1280,
		Height: 720,
		Scenes: []SceneConfig{{Name: "Main", Elements: []Element{{
			Type: "text", Text: "edge", X: 1280, Y: 720,
			Width: StringOrInt("1280"), Height: StringOrInt("720"),
		}}}},
	}
	if !applyScreenProfile(cfg, profile, "test") {
		t.Fatal("the Brick profile was not applied")
	}
	if cfg.Width != 1024 || cfg.Height != 768 ||
		cfg.Variables.ScreenWidth != 1024 || cfg.Variables.ScreenHeight != 768 {
		t.Fatalf("config canvas = %dx%d, screen variables %dx%d, want 1024x768",
			cfg.Width, cfg.Height, cfg.Variables.ScreenWidth, cfg.Variables.ScreenHeight)
	}
	e := cfg.Scenes[0].Elements[0]
	if e.X != 1024 || e.Y != 768 || string(e.Width) != "1024" || string(e.Height) != "768" {
		t.Fatalf("design edge mapped to x=%d y=%d w=%s h=%s, want 1024,768,1024,768",
			e.X, e.Y, e.Width, e.Height)
	}
}

// TestBrickUpgradeFromTheOldCanvasScalesOnce covers a card that ran the old
// 960x720 build: its config says 960x720 and its scene elements are already in
// that space. Mapping 960 -> 1024 must move them to 1024/768 exactly once; a
// second start (design == canvas) must not scale again.
func TestBrickUpgradeFromTheOldCanvasScalesOnce(t *testing.T) {
	profile, ok := deviceScreenProfileFor(DeviceTrimuiBrick)
	if !ok {
		t.Fatal("Brick has no screen profile")
	}
	cfg := &Config{
		Width:  960,
		Height: 720,
		Scenes: []SceneConfig{{Name: "Main", Elements: []Element{{
			Type: "text", Text: "right edge", X: 960, Y: 720,
			Width: StringOrInt("960"), Height: StringOrInt("720"),
		}}}},
	}
	if !applyScreenProfile(cfg, profile, "test") {
		t.Fatal("the Brick profile was not applied")
	}
	check := func(step string) {
		t.Helper()
		e := cfg.Scenes[0].Elements[0]
		if e.X != 1024 || e.Y != 768 || string(e.Width) != "1024" || string(e.Height) != "768" {
			t.Fatalf("%s: old edge is x=%d y=%d w=%s h=%s, want 1024,768,1024,768",
				step, e.X, e.Y, e.Width, e.Height)
		}
	}
	check("first start")
	if !applyScreenProfile(cfg, profile, "test") {
		t.Fatal("the second start lost the Brick profile")
	}
	check("second start")
}

// TestWideProfileKeepsItsCanvasAndType guards the other side: the Smart Pro
// family is not scaled or shrunk by the compact profile's numbers.
func TestWideProfileKeepsItsCanvasAndType(t *testing.T) {
	profile, ok := deviceScreenProfileFor(DeviceTrimuiSmartProS)
	if !ok {
		t.Fatal("Smart Pro S has no screen profile")
	}
	if profile.CanvasW != 1280 || profile.CanvasH != 720 {
		t.Fatalf("Smart Pro S canvas = %dx%d, want 1280x720", profile.CanvasW, profile.CanvasH)
	}
	oldW := screenWidth
	t.Cleanup(func() { screenWidth = oldW })
	screenWidth = profile.CanvasW
	if got := uiTextScaleFactor(); got != 1 {
		t.Fatalf("wide text scale = %.3f, want 1", got)
	}
}
