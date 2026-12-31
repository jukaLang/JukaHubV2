package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestThemeAILocalParse(t *testing.T) {
	cases := []struct {
		req  string
		want func(themeAISpec) bool
	}{
		{"make it a PS5 style", func(s themeAISpec) bool { return s.Preset == "convert-ps5" }},
		{"dark blue background with pink accent", func(s themeAISpec) bool {
			return s.Background != "" && wcagLuminance(hexRGBA(s.Background)) < wcagLuminance(hexRGBA("#3b82f6")) && s.Accent == "#ec4899"
		}},
		{"carousel layout with round corners", func(s themeAISpec) bool {
			return s.Layout == homeArrangementCarousel && s.TileRadius != nil && *s.TileRadius == 24
		}},
		{"bigger text", func(s themeAISpec) bool { return s.TextScale != nil && *s.TextScale == 120 }},
		{"reset the theme", func(s themeAISpec) bool { return s.Reset }},
		{"make it blue", func(s themeAISpec) bool { return s.Accent == "#3b82f6" }},
		{"call it Midnight with #101820 background and #00ffaa accent", func(s themeAISpec) bool {
			return s.Name == "Midnight" && s.Background == "#101820" && s.Accent == "#00ffaa"
		}},
		{"cyan glow, orange border, warning yellow, overlay #00000088", func(s themeAISpec) bool {
			return s.Bloom == "#14b8a6" && s.BorderDefault == "#f97316" && s.Warning == "#eab308" && s.Overlay == "#00000088"
		}},
		{"red surface alt and grey secondary text", func(s themeAISpec) bool {
			return s.SurfaceAlt == "#ef4444" && s.TextSecondary == "#6b7280"
		}},
		{"make it cozy", func(s themeAISpec) bool {
			return s.Preset == "midnight" && s.Name == "Cozy" && s.Background == "#1a1210" && s.Accent == "#e8a05c" && s.Bloom2 != ""
		}},
		{"pastel pink theme", func(s themeAISpec) bool {
			return s.Preset == "light" && s.Name == "Pastel" && s.Accent != "" && s.Accent != "#ec4899" && s.Bloom != ""
		}},
		{"make it pink and cyan", func(s themeAISpec) bool {
			return s.Accent == "#ec4899" && s.Bloom == "#14b8a6"
		}},
		{"use the Neon Horizon wallpaper", func(s themeAISpec) bool { return s.Wallpaper == "neon-horizon" }},
		{"make it a forest wallpaper", func(s themeAISpec) bool { return s.Wallpaper == "misty-forest" }},
		{"no wallpaper", func(s themeAISpec) bool { return s.Wallpaper == "none" }},
		{"remove the wallpaper", func(s themeAISpec) bool { return s.Wallpaper == "none" }},
		{"darker and warmer", func(s themeAISpec) bool {
			return s.Brighten != nil && *s.Brighten < 0 && s.Warmth != nil && *s.Warmth > 0
		}},
		{"more vivid", func(s themeAISpec) bool { return s.Saturate != nil && *s.Saturate > 0 }},
		{"more contrast", func(s themeAISpec) bool { return s.Contrast != nil && *s.Contrast > 0 }},
		{"make it a Tokyo Night style", func(s themeAISpec) bool { return s.Preset == "tokyonight" }},
		{"ruby theme", func(s themeAISpec) bool { return s.Preset == "ruby" }},
		{"midnight theme with cyan accent", func(s themeAISpec) bool {
			return s.Preset == "midnight" && s.Accent == "#14b8a6" && s.Background == ""
		}},
		{"make it monochrome", func(s themeAISpec) bool { return s.Preset == "mono" }},
		{"make it sunset", func(s themeAISpec) bool { return s.Preset == "sunset" }},
		{"text size 130", func(s themeAISpec) bool { return s.TextScale != nil && *s.TextScale == 130 }},
		{"surprise me", func(s themeAISpec) bool { return s.Preset != "" || s.Background != "" }},
	}
	for _, c := range cases {
		spec, ok := themeAIParseLocal(c.req)
		if !ok || !c.want(spec) {
			t.Fatalf("%q -> %+v (ok=%v)", c.req, spec, ok)
		}
	}
	if _, ok := themeAIParseLocal("hello there"); ok {
		t.Fatal("a plain greeting should not parse as a theme request")
	}
	if got := themeAIWallpaperResolve("call it Neon Horizon"); got != "" {
		t.Fatalf("a theme name must not set a wallpaper, got %q", got)
	}
	if got := themeAIWallpaperResolve("remove the wallpaper"); got != "none" {
		t.Fatalf("remove wallpaper -> %q, want none", got)
	}
}

// TestThemeAILocalParseGameThemes recognises the shipped game themes by
// their own phrases. The game themes are files, and a file only reaches
// themePresets through a load — the app does one at startup — so this test
// does one too and puts the preset registry back afterwards. It checks the
// presets it needs landed rather than every load result, since themes/ may
// carry a work-in-progress palette of the developer's own.
func TestThemeAILocalParseGameThemes(t *testing.T) {
	savedPresets := make(map[string]ThemePreset, len(themePresets))
	for id, p := range themePresets {
		savedPresets[id] = p
	}
	savedOrder := append([]string(nil), themePresetOrder...)
	t.Cleanup(func() {
		for id := range themePresets {
			if _, ok := savedPresets[id]; !ok {
				delete(themePresets, id)
			}
		}
		for id, p := range savedPresets {
			themePresets[id] = p
		}
		themePresetOrder = savedOrder
	})
	_, failed := LoadThemeFiles(themeDir)
	for path, err := range failed {
		t.Logf("load %s: %v", path, err)
	}

	for _, c := range []struct {
		req    string
		preset string
	}{
		{"make it a Halo theme", "halo"},
		{"zelda theme", "zelda"},
		{"resident evil theme", "resident-evil"},
		{"tetris theme", "tetris"},
		{"fallout theme", "fallout"},
		{"metroid theme", "metroid"},
		{"make it gta6", "gta6"},
	} {
		if _, ok := themePresets[c.preset]; !ok {
			t.Fatalf("%s: preset not registered by the load", c.preset)
		}
		spec, ok := themeAIParseLocal(c.req)
		if !ok || spec.Preset != c.preset {
			t.Errorf("%q -> preset %q (ok=%v), want %q", c.req, spec.Preset, ok, c.preset)
		}
	}
}

// TestThemeAIAdjustPalette covers relative changes and keeps 8-digit border
// colours in their alpha form.
func TestThemeAIAdjustPalette(t *testing.T) {
	f := themeFileFromPreset(themePresets["hub"], "Test")
	origAlphaLen := len(strings.TrimPrefix(f.BorderSubtle, "#"))
	bright := -25
	sat := 30
	warm := 25
	contrast := 20
	themeAIAdjustPalette(&f, themeAISpec{Brighten: &bright, Saturate: &sat, Warmth: &warm, Contrast: &contrast})
	if wcagLuminance(hexRGBA(f.Background)) >= wcagLuminance(hexRGBA(themePresets["hub"].Background)) {
		t.Fatalf("darker background stayed at %s", f.Background)
	}
	if got := len(strings.TrimPrefix(f.BorderSubtle, "#")); got != origAlphaLen {
		t.Fatalf("border alpha form changed: %s (len %d, want %d)", f.BorderSubtle, got, origAlphaLen)
	}
	if _, err := f.toPreset(); err != nil {
		t.Fatalf("adjusted theme is invalid: %v", err)
	}
	f2 := themeFileFromPreset(themePresets["hub"], "Test")
	light := 25
	themeAIAdjustPalette(&f2, themeAISpec{Brighten: &light})
	if wcagLuminance(hexRGBA(f2.Background)) <= wcagLuminance(hexRGBA(themePresets["hub"].Background)) {
		t.Fatalf("lighter background stayed at %s", f2.Background)
	}
}

// TestThemeAIParseJSON covers model answers with prose, fences, a direct theme
// object and a reply that changes no theme.
func TestThemeAIParseJSON(t *testing.T) {
	raw := "Here you go:\n```json\n{\"reply\":\"Done\",\"theme\":{\"bloom\":\"#00ffff\",\"overlay\":\"#000000aa\",\"borderFocus\":\"#ff00aa\"}}\n```"
	spec, ok := themeAIParseJSON(raw)
	if !ok || spec.Bloom != "#00ffff" || spec.Overlay != "#000000aa" || spec.BorderFocus != "#ff00aa" {
		t.Fatalf("envelope parse: %+v ok=%v", spec, ok)
	}
	if got := themeAIEnvelopeReply(raw); got != "Done" {
		t.Errorf("reply = %q, want Done", got)
	}
	spec, ok = themeAIParseJSON(`{"name":"Neon","surfaceRaised":"#222222","textScale":125}`)
	if !ok || spec.Name != "Neon" || spec.SurfaceRaised != "#222222" || spec.TextScale == nil || *spec.TextScale != 125 {
		t.Fatalf("direct spec parse: %+v ok=%v", spec, ok)
	}
	if _, ok := themeAIParseJSON(`{"reply":"Just talking"}`); ok {
		t.Fatal("a reply with no theme change must not apply a theme")
	}
	if _, ok := themeAIParseJSON("not json at all"); ok {
		t.Fatal("plain text parsed as JSON")
	}
}

func TestThemeAIApplyWritesAndApplies(t *testing.T) {
	oldDir := themeDir
	themeDir = t.TempDir()
	defer func() { themeDir = oldDir }()
	oldCfg := appConfig
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	appConfig = cfg
	defer func() {
		appConfig = oldCfg
		forgetThemePreset(themeAIThemeID)
	}()

	spec, _ := themeAIParseLocal("make it a PS5 style")
	if _, err := themeAIApplySpec(cfg, spec); err != nil {
		t.Fatalf("apply PS5: %v", err)
	}
	if got := themePresetName(cfg); got != themeAIThemeID {
		t.Fatalf("active preset = %q, want %q", got, themeAIThemeID)
	}
	if _, err := os.Stat(filepath.Join(themeDir, themeAIThemeID+".json")); err != nil {
		t.Fatalf("theme file not written: %v", err)
	}
	if p := themePresets[themeAIThemeID]; p.CarouselStyle != homeCarouselHub || p.Arrangement != homeArrangementCarousel {
		t.Fatalf("PS5 look not kept: %+v", p)
	}

	spec2, _ := themeAIParseLocal("dark blue background with pink accent")
	if _, err := themeAIApplySpec(cfg, spec2); err != nil {
		t.Fatalf("apply colours: %v", err)
	}
	p := themePresets[themeAIThemeID]
	if p.Background == "#3b82f6" || wcagLuminance(hexRGBA(p.Background)) >= wcagLuminance(hexRGBA("#3b82f6")) || p.Info != "#ec4899" {
		t.Fatalf("colours not applied: bg=%s info=%s", p.Background, p.Info)
	}
	if !strings.EqualFold(p.Surface, p.Surface) || p.Surface == "" {
		t.Fatalf("surface not derived: %q", p.Surface)
	}

	spec3, _ := themeAIParseLocal("call it Neon with #050510 background, #ff8800 bloom, #000000aa overlay and #22d3ee border focus")
	if _, err := themeAIApplySpec(cfg, spec3); err != nil {
		t.Fatalf("apply extended fields: %v", err)
	}
	p = themePresets[themeAIThemeID]
	if p.Name != "Neon" || p.Background != "#050510" || p.Bloom != "#ff8800" || p.Overlay != "#000000aa" || p.BorderFocus != "#22d3ee" {
		t.Fatalf("extended fields not applied: name=%q bg=%q bloom=%q overlay=%q borderFocus=%q", p.Name, p.Background, p.Bloom, p.Overlay, p.BorderFocus)
	}
	data, err := os.ReadFile(filepath.Join(themeDir, themeAIThemeID+".json"))
	if err != nil {
		t.Fatalf("read AI theme json: %v", err)
	}
	if !strings.Contains(string(data), `"bloom": "#ff8800"`) || !strings.Contains(string(data), `"overlay": "#000000aa"`) {
		t.Errorf("AI theme json missing extended fields: %s", data)
	}

	mood, ok := themeAIParseLocal("make it cozy")
	if !ok {
		t.Fatal("cozy request did not parse")
	}
	if _, err := themeAIApplySpec(cfg, mood); err != nil {
		t.Fatalf("apply mood: %v", err)
	}
	p = themePresets[themeAIThemeID]
	if p.Name != "Cozy" || p.Background != "#1a1210" || p.Info != "#e8a05c" || p.Bloom != "#c96f4a" {
		t.Fatalf("mood not applied: name=%q bg=%q info=%q bloom=%q", p.Name, p.Background, p.Info, p.Bloom)
	}

	bright, sat, warm, contrast := -30, 15, 20, 15
	spec4 := themeAISpec{
		Preset: "hub", Brighten: &bright, Saturate: &sat, Warmth: &warm, Contrast: &contrast,
		ConsoleAccents: map[string]string{"SNES": "#8f6bff", "bad": "notacolour"},
	}
	if _, err := themeAIApplySpec(cfg, spec4); err != nil {
		t.Fatalf("apply adjustments: %v", err)
	}
	p = themePresets[themeAIThemeID]
	if wcagLuminance(hexRGBA(p.Background)) >= wcagLuminance(hexRGBA(themePresets["hub"].Background)) {
		t.Fatalf("darker adjusted background = %s", p.Background)
	}
	if p.ConsoleAccents["SNES"] != "#8f6bff" {
		t.Fatalf("console accent not applied: %+v", p.ConsoleAccents)
	}
	if _, exists := p.ConsoleAccents["bad"]; exists {
		t.Fatalf("invalid console accent was kept: %+v", p.ConsoleAccents)
	}

	if _, err := themeAIApplySpec(cfg, themeAISpec{Reset: true}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := themePresetName(cfg); got != "hub" {
		t.Fatalf("reset preset = %q, want hub", got)
	}
}
