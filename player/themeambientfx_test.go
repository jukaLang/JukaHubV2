package main

import (
	"testing"
)

// TestThemeAmbientMapsEveryGameTheme checks each game theme preset gets its
// own backdrop effect kind and colours, while colour presets with no game
// identity keep the shared ambient background.
func TestThemeAmbientMapsEveryGameTheme(t *testing.T) {
	for _, theme := range []struct {
		key   string
		kind  string
		count int
	}{
		{"halo", "orbit", 3},
		{"doom", "ember", 4},
		{"final-fantasy", "sparkle", 4},
		{"zelda", "petal", 4},
		{"minecraft", "streak", 4},
		{"sonic", "streak", 3},
		{"pokemon", "sparkle", 4},
		{"portal", "ripple", 2},
		{"stardew", "sparkle", 4},
		{"animal-crossing", "petal", 4},
		{"among-us", "sparkle", 4},
		{"terraria", "ripple", 2},
		{"koi-pond", "ripple", 2},
		{"gta6", "tropic", 4},
		{"metroid", "sparkle", 4},
		{"resident-evil", "ripple", 3},
		{"tetris", "streak", 4},
		{"fallout", "sparkle", 4},
	} {
		fx := themeAmbientFor(theme.key)
		if fx == nil {
			t.Fatalf("%q: no backdrop effect defined", theme.key)
		}
		if fx.kind != theme.kind {
			t.Errorf("%q: kind %q, want %q", theme.key, fx.kind, theme.kind)
		}
		if len(fx.blobs) != theme.count {
			t.Errorf("%q: %d blobs, want %d", theme.key, len(fx.blobs), theme.count)
		}
	}
	for _, noEffect := range []string{"dark", "light", "oled", "midnight", "synthwave", "pipboy"} {
		if fx := themeAmbientFor(noEffect); fx != nil {
			t.Errorf("%q: unexpected backdrop effect", noEffect)
		}
	}
}

// TestThemeAmbientDisabledByReducedMotion verifies the backdrop feeling
// stops when Reduced Motion or Low Power is on, so it never fights an
// accessibility or battery-saver choice.
func TestThemeAmbientDisabledByReducedMotion(t *testing.T) {
	// Nothing motioned when nil config.
	if renderThemeAmbientBackground(nil, nil) {
		t.Error("nil config should draw nothing")
	}
	// Nothing motioned when low power / reduced motion.
	for _, cfg := range []Config{
		{Variables: Variables{LowPower: true}},
		{Variables: Variables{ReducedMotion: true}},
		{Variables: Variables{LowPower: true, ReducedMotion: true}},
	} {
		if renderThemeAmbientBackground(nil, &cfg) {
			t.Error("motion should be off with Low Power or Reduced Motion")
		}
	}
	// Nothing is drawn when no theme effect exists, even though motion is on.
	if renderThemeAmbientBackground(nil, &Config{Variables: Variables{}}) {
		t.Error("unknown theme should not draw an ambient effect")
	}
}

// TestThemeAmbientDrawsOnRenderer verifies the theme effect paints tinted
// glows onto a live renderer.
func TestThemeAmbientDrawsOnRenderer(t *testing.T) {
	renderer := menuContainmentRenderer(t, 1280, 720)
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{"theme_preset": "halo"}}}
	if !renderThemeAmbientBackground(renderer, cfg) {
		t.Error("halo should draw its ambient backdrop")
	}
	cfg = &Config{Variables: Variables{Custom: map[string]interface{}{"theme_preset": "doom"}}}
	if !renderThemeAmbientBackground(renderer, cfg) {
		t.Error("doom should draw its ambient backdrop")
	}
	cfg = &Config{Variables: Variables{Custom: map[string]interface{}{"theme_preset": "final-fantasy"}}}
	if !renderThemeAmbientBackground(renderer, cfg) {
		t.Error("final-fantasy should draw its ambient backdrop")
	}
	cfg = &Config{Variables: Variables{Custom: map[string]interface{}{"theme_preset": "gta6"}}}
	if !renderThemeAmbientBackground(renderer, cfg) {
		t.Error("gta6 should draw its ambient backdrop")
	}
	for _, key := range []string{"metroid", "resident-evil", "tetris", "fallout"} {
		cfg = &Config{Variables: Variables{Custom: map[string]interface{}{"theme_preset": key}}}
		if !renderThemeAmbientBackground(renderer, cfg) {
			t.Errorf("%s should draw its ambient backdrop", key)
		}
	}
}
