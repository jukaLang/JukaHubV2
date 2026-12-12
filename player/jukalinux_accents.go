package main

// jukalinux_accents.go — the accent colours that sit on top of a theme.
//
// A theme owns the backdrop, the surfaces and the ink; the accent is the one
// colour family the user can change without changing the look. It is the
// focus ring, the brand rule on the shelf and in title bars, the selected row
// and the logo's light behind the wallpaper. Each accent is a pair — a primary
// and the colour the brand rule runs into — with a variant per kind of theme,
// so the same name stays readable on paper, on navy and in High Contrast.
//
// The theme's own pair is the first choice ("theme", shown as Default), so a
// record written before accents existed, and a user who never opens the
// picker, keep exactly the palette their theme was designed with.

import "github.com/veandco/go-sdl2/sdl"

// jlxAccentPair is one accent: the primary ink and the colour it blends into
// along the brand rule.
type jlxAccentPair struct {
	primary, secondary sdl.Color
}

// jlxAccent is one choice in the picker, with the pair it uses on each kind of
// theme. High Contrast gets its own, brighter set: an accent there still has
// to clear the contrast the theme promises.
type jlxAccent struct {
	key, label string
	onDark     jlxAccentPair
	onLight    jlxAccentPair
	onContrast jlxAccentPair
}

// jlxAccentList is the picker's order. Default stays first: it is the theme's
// own pair, the value an empty record means, and the reset in the menu.
var jlxAccentList = []jlxAccent{
	{key: "theme", label: "Default"},
	{
		key: "violet", label: "Violet",
		onDark:     jlxAccentPair{hexRGBA("#A78BFA"), hexRGBA("#F472B6")},
		onLight:    jlxAccentPair{hexRGBA("#6D28D9"), hexRGBA("#BE185D")},
		onContrast: jlxAccentPair{hexRGBA("#D8B4FE"), hexRGBA("#FBCFE8")},
	},
	{
		key: "emerald", label: "Emerald",
		onDark:     jlxAccentPair{hexRGBA("#34D399"), hexRGBA("#A3E635")},
		onLight:    jlxAccentPair{hexRGBA("#047857"), hexRGBA("#4D7C0F")},
		onContrast: jlxAccentPair{hexRGBA("#00FF88"), hexRGBA("#B9FF66")},
	},
	{
		key: "amber", label: "Amber",
		onDark:     jlxAccentPair{hexRGBA("#FBBF24"), hexRGBA("#FB7185")},
		onLight:    jlxAccentPair{hexRGBA("#92400E"), hexRGBA("#BE123C")},
		onContrast: jlxAccentPair{hexRGBA("#FFC400"), hexRGBA("#FFFFFF")},
	},
	{
		key: "rose", label: "Rose",
		onDark:     jlxAccentPair{hexRGBA("#FB7185"), hexRGBA("#C084FC")},
		onLight:    jlxAccentPair{hexRGBA("#BE123C"), hexRGBA("#7E22CE")},
		onContrast: jlxAccentPair{hexRGBA("#FF80AB"), hexRGBA("#FFD1E3")},
	},
	{
		key: "sky", label: "Sky",
		onDark:     jlxAccentPair{hexRGBA("#38BDF8"), hexRGBA("#818CF8")},
		onLight:    jlxAccentPair{hexRGBA("#0369A1"), hexRGBA("#4338CA")},
		onContrast: jlxAccentPair{hexRGBA("#66D9FF"), hexRGBA("#CCCCFF")},
	},
}

// jlxAccentSpec is one entry by key, normalized.
func jlxAccentSpec(key string) (jlxAccent, bool) {
	key = jlxNormalizeAccent(key)
	for _, a := range jlxAccentList {
		if a.key == key {
			return a, true
		}
	}
	return jlxAccent{}, false
}

// jlxAccentLabel is the word the picker and Settings show for an accent.
func jlxAccentLabel(key string) string {
	if a, ok := jlxAccentSpec(key); ok {
		return a.label
	}
	return "Default"
}

// jlxAccentIndex is an accent's place in the picker.
func jlxAccentIndex(key string) int {
	key = jlxNormalizeAccent(key)
	for i, a := range jlxAccentList {
		if a.key == key {
			return i
		}
	}
	return 0
}

// jlxAccentAt is the key at a place in the picker, wrapping at both ends.
func jlxAccentAt(i int) string {
	return jlxAccentList[jlxWrapIndex(i, len(jlxAccentList))].key
}

// jlxAccentColors is the pair an accent uses on a theme. The theme's own
// accent reports false: there is nothing to override.
func jlxAccentColors(theme, key string) (jlxAccentPair, bool) {
	key = jlxNormalizeAccent(key)
	if key == "theme" {
		return jlxAccentPair{}, false
	}
	spec, ok := jlxAccentSpec(key)
	if !ok {
		return jlxAccentPair{}, false
	}
	switch jlxNormalizeTheme(theme) {
	case "light":
		return spec.onLight, true
	case "highcontrast":
		return spec.onContrast, true
	}
	return spec.onDark, true
}

// jlxAccentSwatch is the pair a chip shows on the current theme, including
// Default, which previews the theme's own two colours.
func jlxAccentSwatch(theme, key string) jlxAccentPair {
	if pair, ok := jlxAccentColors(theme, key); ok {
		return pair
	}
	p := jlxPaletteFor(theme)
	return jlxAccentPair{p.accent, p.accent2}
}

// jlxPaletteWithAccent lays an accent over a theme palette. Only the accent
// pair changes: the backdrop, surfaces and ink stay the theme's, so the accent
// can never make a label unreadable on its own surface.
func jlxPaletteWithAccent(p jlxPalette, theme, key string) jlxPalette {
	if pair, ok := jlxAccentColors(theme, key); ok {
		p.accent, p.accent2 = pair.primary, pair.secondary
	}
	return p
}

// jlxAccentName is the accent of the look on screen: the setup screen has no
// accent step, so it takes the theme's own; elsewhere it is the signed-in (or
// signing-in) user's choice.
func jlxAccentName() string {
	if jlx.screen == jlxScreenSetup {
		return "theme"
	}
	if u := jlxCurrentUser(nil); u != nil {
		return jlxNormalizeAccent(u.Accent)
	}
	if u := jlxLoginUser(); u != nil {
		return jlxNormalizeAccent(u.Accent)
	}
	return "theme"
}

// jlxAccentApply makes an accent the look's, and saves it on the account.
func jlxAccentApply(config *Config, key string) {
	key = jlxNormalizeAccent(key)
	if jlx.screen == jlxScreenSetup {
		return
	}
	u := jlxCurrentUser(config)
	if jlx.screen == jlxScreenLogin {
		u = jlxLoginUser()
	}
	if u == nil || jlxNormalizeAccent(u.Accent) == key {
		return
	}
	if key == "theme" {
		u.Accent = ""
	} else {
		u.Accent = key
	}
	if err := jlxWriteUsers(jlx.paths, jlx.users); err != nil {
		jlxNotice("Could not save the accent: "+err.Error(), true)
	}
	PlayToggleSound()
	frameMarkDirty()
}

// jlxAccentCycle is the picker's menu item: the next accent, wrapping to
// Default after the last colour.
func jlxAccentCycle(config *Config) {
	jlxAccentApply(config, jlxAccentAt(jlxAccentIndex(jlxAccentName())+1))
}
