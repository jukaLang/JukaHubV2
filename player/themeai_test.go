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
			return s.Background == "#3b82f6" && s.Accent == "#ec4899"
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
	if p.Background != "#3b82f6" || p.Info != "#ec4899" {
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

	if _, err := themeAIApplySpec(cfg, themeAISpec{Reset: true}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := themePresetName(cfg); got != "hub" {
		t.Fatalf("reset preset = %q, want hub", got)
	}
}
