package main

import "testing"

func consoleAccentsTestThemeFile() themeFile {
	return themeFile{
		Name: "Test", Background: "#101418", ButtonColor: "#1c2230",
		LabelColor: "#e8eefc", InputColor: "#141a26", Surface: "#12141a",
		SurfaceAlt: "#1a1d26", SurfaceRaised: "#222633", TextPrimary: "#f5f8ff",
		TextSecondary: "#c3d0e6", TextTertiary: "#919cab", BorderSubtle: "#ffffff12",
		BorderDefault: "#ffffff23", BorderFocus: "#ffffff78", Success: "#2ecc71",
		Warning: "#f1c40f", Danger: "#e74c3c", Info: "#3498db", Overlay: "#0c0e1440",
	}
}

func TestThemeFileConsoleAccents(t *testing.T) {
	if _, err := (themeFile{}).toPreset(); err == nil {
		t.Fatal("a theme file with no name must fail")
	}
	f := consoleAccentsTestThemeFile()
	f.ConsoleAccents = map[string]string{"SNES": "#8f6bff", "PlayStation": "#3b82f6"}
	preset, err := f.toPreset()
	if err != nil {
		t.Fatalf("valid consoleAccents rejected: %v", err)
	}
	if preset.ConsoleAccents["SNES"] != "#8f6bff" || preset.ConsoleAccents["PlayStation"] != "#3b82f6" {
		t.Fatalf("consoleAccents not carried: %#v", preset.ConsoleAccents)
	}
	f.ConsoleAccents = map[string]string{"SNES": "purple"}
	if _, err := f.toPreset(); err == nil {
		t.Fatal("a non-hex console accent must fail")
	}
	f.ConsoleAccents = map[string]string{"SNES": "#8f6bff", "snes": "#ff0000"}
	if _, err := f.toPreset(); err == nil {
		t.Fatal("two names for the same console must fail")
	}
}

func TestConsoleAccentConfigOverridesTheme(t *testing.T) {
	defer setThemeConsoleAccents(nil)
	setThemeConsoleAccents(map[string]string{"SNES": "#8f6bff"})
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{
		"consoleAccents": map[string]interface{}{"snes": "#ff4d4d"},
	}
	c, ok := consoleAccentFor(cfg, "SNES")
	if !ok || c.R != 0xff || c.G != 0x4d || c.B != 0x4d {
		t.Fatalf("config accent did not win: %#v ok=%v", c, ok)
	}
	cfg.Variables.Custom = map[string]interface{}{
		"consoleAccents": `{"PlayStation":"#3b82f6"}`,
	}
	c, ok = consoleAccentFor(cfg, "PlayStation")
	if !ok || c.B != 0xf6 {
		t.Fatalf("JSON-string accent not read: %#v ok=%v", c, ok)
	}
	if _, ok := consoleAccentFor(cfg, "SNES"); !ok {
		t.Fatal("theme accent should apply when config has no entry for it")
	}
	setThemeConsoleAccents(nil)
	if _, ok := consoleAccentFor(cfg, "SNES"); ok {
		t.Fatal("clearing the theme accents must clear lookups")
	}
}

func TestConsoleAccentMotionTransition(t *testing.T) {
	defer setThemeConsoleAccents(nil)
	setThemeConsoleAccents(map[string]string{"SNES": "#8f6bff", "PlayStation": "#3b82f6"})
	prevClock := uiClockMS
	defer func() { uiClockMS = prevClock }()
	now := uint64(1000)
	uiClockMS = func() uint64 { return now }
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{"reducedMotion": false}
	prevOpen := gameLib.open
	gameLib.open = true
	defer func() { gameLib.open = prevOpen }()

	libraryConsoleAccentUpdate(cfg, "SNES")
	first, ok := libraryConsoleAccentOverride()
	if !ok {
		t.Fatal("SNES accent should be active in the library")
	}
	now += 50
	libraryConsoleAccentUpdate(cfg, "PlayStation")
	mid, ok := libraryConsoleAccentOverride()
	if !ok {
		t.Fatal("PlayStation accent should be active in the library")
	}
	if mid == first {
		t.Fatal("the accent should blend from the previous console, not jump")
	}
	if !libraryConsoleAccentAnimating() {
		t.Fatal("a running blend must keep the frame loop active")
	}
	now += libraryAccentBlendMS + 1
	libraryConsoleAccentUpdate(cfg, "PlayStation")
	done, _ := libraryConsoleAccentOverride()
	if done == mid || libraryConsoleAccentAnimating() {
		t.Fatalf("the blend should settle on the new accent: %#v", done)
	}
	gameLib.open = false
	if _, ok := libraryConsoleAccentOverride(); ok {
		t.Fatal("the override must stop when the library closes")
	}
}
