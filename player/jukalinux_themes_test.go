package main

// jukalinux_themes_test.go — the Themes window and the looks it offers.

import (
	"strconv"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxThemeNormalize(t *testing.T) {
	cases := map[string]string{
		"":               "dark",
		"dark":           "dark",
		"Light":          "light",
		"paper":          "light",
		"day":            "light",
		"midnight":       "midnight",
		"night":          "midnight",
		"OLED":           "oled",
		"black":          "oled",
		"sunset":         "sunset",
		"warm":           "sunset",
		"highcontrast":   "highcontrast",
		"high-contrast":  "highcontrast",
		"contrast":       "highcontrast",
		"accessible":     "highcontrast",
		"something else": "dark",
	}
	for in, want := range cases {
		if got := jlxNormalizeTheme(in); got != want {
			t.Errorf("jlxNormalizeTheme(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJukaLinuxEveryThemeHasItsOwnPalette(t *testing.T) {
	seen := map[jlxPalette]string{}
	for _, key := range jlxThemeOrder {
		if label := jlxThemeLabel(key); label == "" {
			t.Errorf("%q has no label", key)
		}
		if desc := jlxThemeDescription(key); desc == "" {
			t.Errorf("%q has no description", key)
		}
		p := jlxPaletteFor(key)
		if other, ok := seen[p]; ok {
			t.Errorf("%q and %q share a palette", key, other)
		}
		seen[p] = key
	}
	if len(seen) != len(jlxThemeOrder) {
		t.Fatalf("%d palettes for %d themes", len(seen), len(jlxThemeOrder))
	}
	if jlxThemeIndex("dark") != 0 || jlxThemeIndex("highcontrast") != len(jlxThemeOrder)-1 {
		t.Fatal("the order does not start at Dark and end at High Contrast")
	}
}

func TestJukaLinuxThemePickerAppliesTheChosenLook(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark"}}
	jlx.current = 0

	jlxOpenThemes(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinThemes {
		t.Fatal("Themes did not open a window")
	}
	idx := jlxThemeIndex("midnight")
	if idx < 0 {
		t.Fatal("Midnight is not in the theme order")
	}
	id := jlxWinID(w, "row:"+strconv.Itoa(idx))
	g.walk(id)
	g.press(sdl.CONTROLLER_BUTTON_A)

	if got := jlxThemeName(); got != "midnight" {
		t.Fatalf("the theme is %q after choosing Midnight, want midnight", got)
	}
	if got := jlx.users[0].Theme; got != "midnight" {
		t.Fatalf("the user's saved theme is %q, want midnight", got)
	}
	if got, want := jlxPaletteNow().accent, jlxMidnightPalette().accent; got != want {
		t.Fatalf("the palette did not follow the theme: accent %+v, want %+v", got, want)
	}
}

func TestJukaLinuxThemePickerOpensOnTheCurrentLook(t *testing.T) {
	g := newJlxTestRig(t, 960, 544, 3.95, true, false)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "sunset"}}
	jlx.current = 0

	jlxOpenThemes(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinThemes {
		t.Fatal("Themes did not open")
	}
	want := jlxWinID(w, "row:"+strconv.Itoa(jlxThemeIndex("sunset")))
	if w.focus != want {
		t.Fatalf("the window opened on %q, want the current theme %q", w.focus, want)
	}
	g.frame()
	if w.rows == 0 {
		t.Fatal("the Themes window drew no rows")
	}
}

func TestJukaLinuxToggleThemeFlipsDarkAndLight(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark"}}
	jlx.current = 0

	jlxToggleTheme(g.cfg)
	if got := jlxThemeName(); got != "light" {
		t.Fatalf("F2 from Dark chose %q, want light", got)
	}
	jlxToggleTheme(g.cfg)
	if got := jlxThemeName(); got != "dark" {
		t.Fatalf("F2 from Light chose %q, want dark", got)
	}
	// From a richer look the quick switch still lands on a daytime default.
	jlxThemeApply(g.cfg, "sunset")
	jlxToggleTheme(g.cfg)
	if got := jlxThemeName(); got != "light" {
		t.Fatalf("F2 from Sunset chose %q, want light", got)
	}
}

func TestJukaLinuxSetupThemeCycleWalksEveryLook(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.screen = jlxScreenSetup
	jlx.setup = jlxSetup{step: jlxSetupTheme, theme: "dark"}

	for i := 0; i < len(jlxThemeOrder); i++ {
		if got, want := jlxThemeName(), jlxThemeOrder[i]; got != want {
			t.Fatalf("step %d shows %q, want %q", i, got, want)
		}
		jlxThemeCycle(g.cfg)
	}
	if got := jlxThemeName(); got != "dark" {
		t.Fatalf("a full cycle ended on %q, want dark", got)
	}
}

func TestJukaLinuxThemesIsABuiltInApp(t *testing.T) {
	for _, app := range jlxBuiltinApps(&Config{}) {
		if app.Internal == "themes" {
			if app.Name != "Themes" || app.Icon != "palette" {
				t.Fatalf("the Themes app is %q with icon %q", app.Name, app.Icon)
			}
			return
		}
	}
	t.Fatal("Themes is not a built-in app")
}
