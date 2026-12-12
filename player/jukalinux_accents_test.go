package main

// jukalinux_accents_test.go — the accent colours layered over a theme.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestJukaLinuxAccentNormalize(t *testing.T) {
	cases := map[string]string{
		"":           "theme",
		"theme":      "theme",
		"default":    "theme",
		"auto":       "theme",
		"Violet":     "violet",
		"purple":     "violet",
		"emerald":    "emerald",
		"green":      "emerald",
		"amber":      "amber",
		"gold":       "amber",
		"orange":     "amber",
		"rose":       "rose",
		"pink":       "rose",
		"sky":        "sky",
		"blue":       "sky",
		"azure":      "sky",
		"something":  "theme",
		"  SUNSET  ": "theme",
	}
	for in, want := range cases {
		if got := jlxNormalizeAccent(in); got != want {
			t.Errorf("jlxNormalizeAccent(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestJukaLinuxEveryAccentHasALabelAndReadablePairs(t *testing.T) {
	seen := map[string]bool{}
	for _, spec := range jlxAccentList {
		if spec.key == "" || seen[spec.key] {
			t.Fatalf("bad or duplicate accent key %q", spec.key)
		}
		seen[spec.key] = true
		if jlxAccentLabel(spec.key) == "" {
			t.Errorf("%q has no label", spec.key)
		}
	}
	if jlxAccentIndex("theme") != 0 {
		t.Fatal("Default is not first in the picker")
	}
	for _, theme := range jlxThemeOrder {
		base := jlxPaletteFor(theme)
		for _, spec := range jlxAccentList[1:] {
			p := jlxPaletteWithAccent(base, theme, spec.key)
			// The theme owns everything but the accent.
			if p.bg != base.bg || p.surface != base.surface || p.surface2 != base.surface2 ||
				p.raised != base.raised || p.border != base.border || p.ink != base.ink || p.muted != base.muted ||
				p.good != base.good || p.bad != base.bad {
				t.Errorf("accent %q changed more than the accent on %q", spec.key, theme)
			}
			pair, ok := jlxAccentColors(theme, spec.key)
			if !ok || p.accent != pair.primary || p.accent2 != pair.secondary {
				t.Errorf("accent %q did not reach the %q palette", spec.key, theme)
			}
			// A focus ring and a brand rule have to be visible on the backdrop.
			for _, c := range []sdl.Color{p.accent, p.accent2} {
				if ratio := wcagContrast(c, p.bg); ratio < 3 {
					t.Errorf("accent %q on %q has %.2f:1 against the backdrop", spec.key, theme, ratio)
				}
			}
		}
	}
}

func TestJukaLinuxDefaultAccentIsTheThemePair(t *testing.T) {
	for _, theme := range jlxThemeOrder {
		base := jlxPaletteFor(theme)
		p := jlxPaletteWithAccent(base, theme, "")
		if p != base {
			t.Errorf("the default accent changed %q", theme)
		}
	}
}

func TestJukaLinuxAccentPickerAppliesTheChosenColour(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark"}}
	jlx.current = 0

	jlxOpenThemesAccent(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinThemes {
		t.Fatal("Themes did not open a window")
	}
	opened := jlxWinID(w, "accent:"+jlxAccentName())
	if w.focus != opened {
		t.Fatalf("the picker opened on %q, want the accent in use %q", w.focus, opened)
	}

	want := jlxWinID(w, "accent:emerald")
	g.walk(want)
	g.press(sdl.CONTROLLER_BUTTON_A)

	if got := jlxAccentName(); got != "emerald" {
		t.Fatalf("the accent is %q after choosing Emerald, want emerald", got)
	}
	if got := jlx.users[0].Accent; got != "emerald" {
		t.Fatalf("the user's saved accent is %q, want emerald", got)
	}
	pair, _ := jlxAccentColors("dark", "emerald")
	if got := jlxPaletteNow().accent; got != pair.primary {
		t.Fatalf("the palette did not follow the accent: %+v, want %+v", got, pair.primary)
	}
	for _, row := range jlxSettingsRows(g.cfg) {
		if row.label == "Accent" {
			if row.value != "Emerald" {
				t.Fatalf("Settings shows the accent as %q, want Emerald", row.value)
			}
			return
		}
	}
	t.Fatal("Settings has no Accent row")
}

func TestJukaLinuxAccentSurvivesThemeChangeAndSignIn(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark", Accent: "rose"}}
	jlx.current = 0

	jlxThemeApply(g.cfg, "light")
	pair, _ := jlxAccentColors("light", "rose")
	if got := jlxPaletteNow().accent; got != pair.primary {
		t.Fatalf("Light with Rose uses %+v, want %+v", got, pair.primary)
	}
	if jlx.users[0].Accent != "rose" {
		t.Fatalf("changing the theme dropped the accent: %q", jlx.users[0].Accent)
	}

	// The sign-in screen reads the accent of the account being unlocked.
	jlx.screen = jlxScreenLogin
	jlx.login = jlxLogin{userIndex: 0}
	if got := jlxAccentName(); got != "rose" {
		t.Fatalf("sign-in shows the accent as %q, want rose", got)
	}
	// Setup has no accent step: its preview is the theme's own pair.
	jlx.screen = jlxScreenSetup
	if got := jlxAccentName(); got != "theme" {
		t.Fatalf("setup shows the accent as %q, want the theme's own", got)
	}
}

func TestJukaLinuxAccentCycleWrapsAndResets(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark"}}
	jlx.current = 0

	if got := jlxAccentName(); got != "theme" {
		t.Fatalf("a new account starts on %q, want the theme's own accent", got)
	}
	for i := 1; i < len(jlxAccentList); i++ {
		jlxAccentCycle(g.cfg)
		if got, want := jlxAccentName(), jlxAccentList[i].key; got != want {
			t.Fatalf("step %d chose %q, want %q", i, got, want)
		}
	}
	jlxAccentCycle(g.cfg)
	if got := jlxAccentName(); got != "theme" {
		t.Fatalf("a full cycle ended on %q, want the theme's own accent", got)
	}
	if got := jlx.users[0].Accent; got != "" {
		t.Fatalf("the reset stored %q, want an empty value", got)
	}
}

func TestJukaLinuxAccentStoredInTheUserFile(t *testing.T) {
	p := jlxPathsFor(t.TempDir())
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	users := []jlxUser{
		{ID: "u1", Name: "Tester", Theme: "midnight", Accent: "sky"},
		{ID: "u2", Name: "Other", Theme: "light"},
	}
	if err := jlxWriteUsers(p, users); err != nil {
		t.Fatal(err)
	}
	got, err := jlxLoadUsers(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Accent != "sky" || got[1].Accent != "" {
		t.Fatalf("loaded accents %q and %q, want sky and empty", got[0].Accent, got[1].Accent)
	}
	// An old or hand-edited file lands on the theme's own pair.
	users[0].Accent = "not a colour"
	if err := jlxWriteUsers(p, users); err != nil {
		t.Fatal(err)
	}
	got, err = jlxLoadUsers(p)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Accent != "" {
		t.Fatalf("an unreadable accent loaded as %q, want the theme's own", got[0].Accent)
	}
}

func TestJukaLinuxEveryAccentChipIsReachable(t *testing.T) {
	// One panel and one text size is enough for the picker's chips: the layout
	// is the same for each accent, only the ink changes.
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.users = []jlxUser{{ID: "u1", Name: "Tester", LoginKind: "none", Theme: "dark", Accent: "rose"}}
	jlx.current = 0
	jlxOpenThemesAccent(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinThemes {
		t.Fatal("Themes did not open")
	}
	g.frame()
	if w.rows == 0 {
		t.Fatal("the Themes window drew no rows")
	}
	for _, spec := range jlxAccentList {
		if _, ok := jlxNavByID(jlxWinID(w, "accent:"+spec.key)); !ok {
			t.Errorf("the %q accent chip is not a control the pad can reach", spec.key)
		}
	}
}
