package main

// jukalinux_modes.go — the desktop's two skins: JukaLinux and Evergreen.
//
// Evergreen is the same desktop with a green skin: a deep evergreen palette
// (the "evergreen" theme), leaf-green app icons and brand mark, an
// @evergreen.com account domain, and its own name wherever the shell speaks
// about itself. It shares the users, windows, files and settings under
// data/jukalinux: it is one desktop in two colours, not a second install, so a
// user's window arrangement and drafts are the same in both.
//
// The mode is saved with the shell state, so Start JukaLinux/Evergreen at boot
// opens the one that was used last. The Start menu's two entries choose it
// (startmenu.go); the sign-in and setup screens, the email rule and the app
// icons read it from here.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	jlxModeJukaLinux = "jukalinux"
	jlxModeEvergreen = "evergreen"
	// jlxThemeEvergreen is also the Evergreen mode's palette key.
	jlxThemeEvergreen = "evergreen"
)

// jlxNormalizeMode maps a saved or requested mode to one the shell knows.
func jlxNormalizeMode(mode string) string {
	if strings.EqualFold(strings.TrimSpace(mode), jlxModeEvergreen) {
		return jlxModeEvergreen
	}
	return jlxModeJukaLinux
}

// jlxMode is the mode the desktop is in now.
func jlxMode() string {
	return jlxNormalizeMode(jlx.mode)
}

func jlxIsEvergreen() bool {
	return jlxMode() == jlxModeEvergreen
}

// jlxFixedSkin reports whether the mode owns its palette instead of the
// signed-in user's theme. Evergreen is a fixed green skin: it never writes a
// theme to the user's record, and the theme pickers are left out there, so
// opening JukaLinux afterwards is exactly the look it had before.
func jlxFixedSkin() bool {
	return jlxIsEvergreen()
}

// jlxName is the desktop's name in the mode now: "Evergreen" or "JukaLinux".
func jlxName() string {
	if jlxIsEvergreen() {
		return "Evergreen"
	}
	return "JukaLinux"
}

// jlxModeTheme is the look a mode starts with: Evergreen's own green, or the
// default Dark for JukaLinux.
func jlxModeTheme() string {
	if jlxIsEvergreen() {
		return jlxThemeEvergreen
	}
	return "dark"
}

// jlxEvergreenPalette is the Evergreen mode's skin: a deep forest backdrop,
// moss-green raised surfaces, and leaf-green focus and icons.
func jlxEvergreenPalette() jlxPalette {
	return jlxPalette{
		bg:       sdl.Color{R: 5, G: 16, B: 10, A: 255},
		bg2:      sdl.Color{R: 9, G: 30, B: 18, A: 255},
		surface:  sdl.Color{R: 12, G: 35, B: 22, A: 250},
		surface2: sdl.Color{R: 16, G: 45, B: 28, A: 255},
		raised:   sdl.Color{R: 22, G: 58, B: 37, A: 255},
		border:   sdl.Color{R: 42, G: 100, B: 64, A: 255},
		ink:      sdl.Color{R: 240, G: 252, B: 244, A: 255},
		muted:    sdl.Color{R: 169, G: 202, B: 181, A: 255},
		accent:   sdl.Color{R: 78, G: 224, B: 138, A: 255},
		accent2:  sdl.Color{R: 168, G: 224, B: 99, A: 255},
		good:     sdl.Color{R: 78, G: 224, B: 138, A: 255},
		bad:      sdl.Color{R: 255, G: 122, B: 136, A: 255},
	}
}

// jlxIconInk is the colour of a fallback app icon. Evergreen uses the mode's
// leaf green so the shelf, Start and All apps read green at a glance; a real
// logo keeps its own colours.
func jlxIconInk(L jlxPalette) sdl.Color {
	if jlxIsEvergreen() || jlxNormalizeTheme(jlxThemeName()) == jlxThemeEvergreen {
		return L.accent
	}
	return L.ink
}

// jlxSwitchMode closes the desktop and reopens it in the other mode, without
// leaving JukaHub: the windows, session and pins are kept.
func jlxSwitchMode(config *Config, mode string) {
	mode = jlxNormalizeMode(mode)
	if mode == jlxMode() {
		jlxNotice("Already in "+jlxName(), false)
		return
	}
	jlxClose(config)
	jlxOpenMode(config, mode, false)
	jlxNotice("Switched to "+jlxName(), false)
}

// jlxEmailDomainForMode is the domain a new account in this mode ends in.
func jlxEmailDomainForMode() string {
	if jlxIsEvergreen() {
		return "evergreen.com"
	}
	return jlxEmailDomain
}

// jlxEmailDomainDisplayForMode is the brand spelling shown in setup.
func jlxEmailDomainDisplayForMode() string {
	if jlxIsEvergreen() {
		return "Evergreen.com"
	}
	return jlxEmailDomainDisplay
}
