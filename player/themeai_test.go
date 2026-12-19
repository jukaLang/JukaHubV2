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

	if _, err := themeAIApplySpec(cfg, themeAISpec{Reset: true}); err != nil {
		t.Fatalf("reset: %v", err)
	}
	if got := themePresetName(cfg); got != "hub" {
		t.Fatalf("reset preset = %q, want hub", got)
	}
}
