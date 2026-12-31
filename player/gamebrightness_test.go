package main

import "testing"

func TestGameBrightnessLadder(t *testing.T) {
	if got := normaliseGameBrightness(0); got != 0 {
		t.Fatalf("0 = %d, want 0 (follow settings)", got)
	}
	if got := normaliseGameBrightness(-5); got != 0 {
		t.Fatalf("-5 = %d, want 0", got)
	}
	if got := normaliseGameBrightness(150); got != 100 {
		t.Fatalf("150 = %d, want 100", got)
	}
	if got := gameBrightnessValue(0); got != "Follow settings" {
		t.Fatalf("value 0 = %q", got)
	}
	if got := gameBrightnessValue(40); got != "40%" {
		t.Fatalf("value 40 = %q", got)
	}

	// Steps move one stop along the ladder and stop at both ends.
	if got := cycleGameBrightness(0, 1); got != 10 {
		t.Fatalf("cycle 0 +1 = %d, want 10", got)
	}
	if got := cycleGameBrightness(0, -1); got != 0 {
		t.Fatalf("cycle 0 -1 = %d, want 0", got)
	}
	if got := cycleGameBrightness(100, 1); got != 100 {
		t.Fatalf("cycle 100 +1 = %d, want 100", got)
	}
	if got := cycleGameBrightness(50, -1); got != 40 {
		t.Fatalf("cycle 50 -1 = %d, want 40", got)
	}
}

func TestGameBrightnessStoredOption(t *testing.T) {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	// An out-of-range value in game-options.json is clamped when loaded.
	o := normaliseGameOptions(gameOptions{Brightness: 150})
	if o.Brightness != 100 {
		t.Fatalf("stored 150 normalised to %d, want 100", o.Brightness)
	}
	if o.empty() {
		t.Fatal("a game with a brightness override is not empty")
	}
	// A game with no brightness override is empty and follows Settings.
	if !normaliseGameOptions(gameOptions{}).empty() {
		t.Fatal("an empty game options record must stay empty")
	}
}
