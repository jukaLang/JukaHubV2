package main

import (
	"strings"
	"testing"
)

func TestGameOverlayModesAndStep(t *testing.T) {
	if got := normaliseGameOverlay("bogus"); got != gameOverlayOff {
		t.Fatalf("normaliseGameOverlay(bogus) = %q, want %q", got, gameOverlayOff)
	}
	if got := gameOverlayModeLabel("pt"); got != "Pixel transparency" {
		t.Fatalf("label(pt) = %q", got)
	}

	if got := gameOverlayNext(gameOverlayOff, -1); got != "lcd" {
		t.Fatalf("next -1 from off = %q, want lcd", got)
	}
	if got := gameOverlayNext("lcd", 1); got != gameOverlayOff {
		t.Fatalf("next +1 from lcd = %q, want off", got)
	}
}

func TestGameOverlayNetCommand(t *testing.T) {
	if got := gameOverlayNetCommand(gameOverlayOff, "/tmp/unused.glslp"); got != "SET_SHADER" {
		t.Fatalf("off command = %q, want SET_SHADER", got)
	}
	got := gameOverlayNetCommand("crt", "/data/in-game-overlay.glslp")
	if got != "SET_SHADER /data/in-game-overlay.glslp" {
		t.Fatalf("crt command = %q", got)
	}
}

func TestGameOverlayOverridesLaunchLook(t *testing.T) {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{gameScreenOverlayKey: "pt"}
	mode, auto := videoFilterResolveAuto(c, "", "Game Boy", nil)
	if mode != "pt" || auto {
		t.Fatalf("overlay launch mode = %q auto=%v, want pt/false", mode, auto)
	}

	c.Variables.Custom[gameScreenOverlayKey] = gameOverlayOff
	mode, auto = videoFilterResolveAuto(c, "", "Game Boy", nil)
	if mode != "pt" || !auto {
		t.Fatalf("off overlay should keep Auto PT, got mode=%q auto=%v", mode, auto)
	}

	if !strings.Contains(gameOverlayValue(c), "Off") {
		t.Fatalf("value = %q, want Off", gameOverlayValue(c))
	}
}
