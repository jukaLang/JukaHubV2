package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestThreeDSAnaglyphQtConfigRoundTrip(t *testing.T) {
	orig := "[Layout]\nrender_3d\\default=true\nrender_3d=0\n\n[Renderer]\nfactor_3d=7\n"
	cfg := orig
	for _, v := range threeDSAnaglyphQtValues(60) {
		cfg, _ = configSetIn(cfg, v.Key, v.Value, raFormatQtLayout)
	}
	layout, rest, _ := strings.Cut(cfg, "[Renderer]")
	for _, want := range []string{"render_3d\\default=false\n", "render_3d=3\n", "factor_3d\\default=false\n", "factor_3d=60\n"} {
		if !strings.Contains(layout, want) {
			t.Errorf("[Layout] lacks %q:\n%s", want, cfg)
		}
	}
	if rest != "\nfactor_3d=7\n" {
		t.Errorf("another section changed: %q", rest)
	}
	// Keys that were not there go away again.
	cfg, _ = configUnsetIn(cfg, "factor_3d", raFormatQtLayout)
	cfg, _ = configUnsetIn(cfg, `factor_3d\default`, raFormatQtLayout)
	cfg, _ = configSetIn(cfg, "render_3d", "0", raFormatQtLayout)
	cfg, _ = configSetIn(cfg, `render_3d\default`, "true", raFormatQtLayout)
	if cfg != orig {
		t.Errorf("not restored:\n%q\nwant\n%q", cfg, orig)
	}
}

func TestThreeDSAnaglyphQtConfigWithoutSection(t *testing.T) {
	cfg, changed := configSetIn("", "render_3d", "3", raFormatQtLayout)
	if !changed || cfg != "[Layout]\nrender_3d=3\n" {
		t.Fatalf("got %q", cfg)
	}
}

func TestThreeDSAnaglyphDepthAndSwitch(t *testing.T) {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	if threeDSAnaglyphEnabled(c) {
		t.Fatal("must be off by default")
	}
	c.Variables.Custom[threeDSAnaglyphKey] = "true"
	if !threeDSAnaglyphEnabled(c) || threeDSAnaglyphDepth(c) != 60 {
		t.Fatalf("enabled=%v depth=%d", threeDSAnaglyphEnabled(c), threeDSAnaglyphDepth(c))
	}
}

// The launch writes Azahar's own file and the exit puts the player's back.
func TestThreeDSAnaglyphIsPutBackAfterTheGame(t *testing.T) {
	dir := raScopeTestSetup(t)
	path := filepath.Join(dir, "config", "qt-config.ini")
	orig := "[Layout]\nrender_3d\\default=true\nrender_3d=0\n"
	raScopeWrite(t, path, orig)

	threeDSAnaglyphApplyQt(path, 100)
	if got := raScopeRead(t, path); !strings.Contains(got, "render_3d=3\n") || !strings.Contains(got, "factor_3d=100\n") {
		t.Fatalf("not applied:\n%s", got)
	}
	raScopeRestoreNow(t)
	if got := raScopeRead(t, path); got != orig {
		t.Fatalf("not restored:\n%q\nwant\n%q", got, orig)
	}
}
