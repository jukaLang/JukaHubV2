package main

// jukalinux_evergreen_test.go — the Evergreen mode: a fixed green skin with
// green icons and its own @evergreen.com account domain. It must not change
// the user's JukaLinux theme, so switching back is the look it was before.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxEvergreenPaletteIsGreen(t *testing.T) {
	p := jlxEvergreenPalette()
	colours := map[string]sdl.Color{
		"backdrop": p.bg, "backdrop 2": p.bg2, "surface": p.surface,
		"surface 2": p.surface2, "raised": p.raised, "border": p.border,
		"accent": p.accent, "accent 2": p.accent2,
	}
	for name, c := range colours {
		if c.G <= c.R || c.G <= c.B {
			t.Errorf("the %s colour %+v is not green", name, c)
		}
	}
	if got := jlxThemeLabel(jlxThemeEvergreen); got != "Evergreen" {
		t.Errorf("the evergreen theme is labelled %q, want Evergreen", got)
	}
	if got := jlxThemeDescription(jlxThemeEvergreen); got == "" {
		t.Error("the evergreen theme has no description")
	}
	for _, alias := range []string{"evergreen", "green", "forest", "GREEN"} {
		if got := jlxNormalizeTheme(alias); got != jlxThemeEvergreen {
			t.Errorf("jlxNormalizeTheme(%q) = %q, want %q", alias, got, jlxThemeEvergreen)
		}
	}
	if got := jlxPaletteFor(jlxThemeEvergreen); got != p {
		t.Errorf("the evergreen theme does not use the Evergreen palette")
	}
	if jlxThemeIndex(jlxThemeEvergreen) < 0 {
		t.Error("the Evergreen theme is not in the Themes window order")
	}
}

func TestJukaLinuxEvergreenAccountsAndName(t *testing.T) {
	prev := jlx.mode
	jlx.mode = jlxModeEvergreen
	t.Cleanup(func() { jlx.mode = prev })

	if got := jlxName(); got != "Evergreen" {
		t.Fatalf("the desktop calls itself %q, want Evergreen", got)
	}
	for _, email := range []string{
		"stepan@evergreen.com",
		"a.b_c@evergreen.com",
		"PLAYER@EVERGREEN.COM",
	} {
		if !jlxEmailOK(email) {
			t.Errorf("jlxEmailOK(%q) = false, want true in Evergreen", email)
		}
	}
	for _, email := range []string{
		"stepan@jukalang.com",
		"stepan@example.com",
		"@evergreen.com",
		"step an@evergreen.com",
		"a@evergreen.com.evil",
	} {
		if jlxEmailOK(email) {
			t.Errorf("jlxEmailOK(%q) = true, want false in Evergreen", email)
		}
	}
	if got := jlxEmailDomainForMode(); got != "evergreen.com" {
		t.Errorf("the account domain is %q, want evergreen.com", got)
	}
	if got := jlxEmailDomainDisplayForMode(); got != "Evergreen.com" {
		t.Errorf("the setup spelling is %q, want Evergreen.com", got)
	}
	if got := jlxEmailName("little.jane@evergreen.com"); got != "Little Jane" {
		t.Errorf("the name from an Evergreen address is %q, want Little Jane", got)
	}
	if got := jlxEmailName("@evergreen.com"); got != "Evergreen user" {
		t.Errorf("the empty address names %q, want Evergreen user", got)
	}
}

func TestJukaLinuxModesAreInStart(t *testing.T) {
	found := map[string]bool{}
	for _, group := range startMenuGroups(&Config{}) {
		for _, entry := range group.items {
			found[entry.name] = true
		}
	}
	for _, name := range []string{"JukaLinux", "Evergreen"} {
		if !found[name] {
			t.Errorf("Start has no %s entry", name)
		}
	}
}

// Evergreen is a fixed green skin. It must leave the user's theme (and accent)
// alone, so opening JukaLinux afterwards is exactly the look it was before.
func TestJukaLinuxEvergreenDoesNotChangeTheJukaLinuxTheme(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark"}}
	jlx.current = 0
	jlx.state.Current = "u1"

	jlx.mode = jlxModeEvergreen
	if got, want := jlxPaletteNow(), jlxEvergreenPalette(); got != want {
		t.Fatalf("the Evergreen desktop palette is %+v, want the green one %+v", got, want)
	}
	if got, want := jlxIconInk(jlxPaletteNow()), jlxEvergreenPalette().accent; got != want {
		t.Fatalf("the app icons are %+v, want the green accent %+v", got, want)
	}
	if got := jlx.users[0].Theme; got != "dark" {
		t.Fatalf("opening Evergreen changed the user's theme to %q, want dark", got)
	}
	// A theme picked while Evergreen is open is refused, so the skin cannot
	// promise a look it will not keep.
	jlxThemeApply(g.cfg, "oled")
	if got := jlx.users[0].Theme; got != "dark" {
		t.Fatalf("a theme change in Evergreen saved %q, want dark", got)
	}

	// The green belongs to the mode, not to the account: JukaLinux is navy.
	jlx.mode = jlxModeJukaLinux
	if got, want := jlxPaletteNow(), jlxDarkPalette(); got != want {
		t.Fatalf("JukaLinux after Evergreen is %+v, want its dark palette %+v", got, want)
	}
	if got, want := jlx.users[0].Theme, "dark"; got != want {
		t.Fatalf("JukaLinux's theme is %q, want %q", got, want)
	}

	// The sign-in screen is green before any user is picked.
	jlx.mode = jlxModeEvergreen
	jlx.screen = jlxScreenLogin
	if got, want := jlxPaletteNow(), jlxEvergreenPalette(); got != want {
		t.Fatalf("the Evergreen sign-in palette is %+v, want the green one %+v", got, want)
	}
}

func TestJukaLinuxEvergreenHidesTheThemePickers(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.mode = jlxModeEvergreen

	for _, app := range jlxBuiltinApps(g.cfg) {
		if app.Name == "Themes" {
			t.Error("Evergreen still lists the Themes app")
		}
	}
	for _, row := range jlxSettingsRows(g.cfg) {
		if row.label == "Theme" || row.label == "Accent" {
			t.Errorf("Evergreen still lists the %q setting", row.label)
		}
	}
	if got := len(jlxSetupStepNamesForMode()); got != jlxSetupTheme {
		t.Fatalf("Evergreen setup shows %d steps, want the %d before Look", got, jlxSetupTheme)
	}

	jlx.mode = jlxModeJukaLinux
	themes := false
	for _, app := range jlxBuiltinApps(g.cfg) {
		if app.Name == "Themes" {
			themes = true
		}
	}
	if !themes {
		t.Error("JukaLinux lost the Themes app")
	}
	if got := len(jlxSetupStepNamesForMode()); got != len(jlxSetupStepNames) {
		t.Fatalf("JukaLinux setup shows %d steps, want %d", got, len(jlxSetupStepNames))
	}
}
