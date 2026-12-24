package main

// themefont.go — fonts that travel with a theme, downloaded on demand.
//
// A theme may name a face from uiFontCatalog in its "font" key. That face is
// installed through the very same downloader as Settings → Display → Font
// (uiFontStartDownload), never bundled with the app: picking a theme whose
// face is not on the card yet fetches it in the background, draws in Inter
// until it lands, then switches the interface over. Nothing is downloaded when
// the owner has picked a font of their own, when Legible reading font is on,
// or when the face cannot draw the interface language (uiFontLanguageGap).
//
// The theme's font is not written to the saved uiFont preference: it follows
// the active theme, so switching back to a plain palette goes back to Inter
// without erasing the owner's own choice.

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/ttf"
)

// uiFontThemeEnsure downloads a theme's catalogue face when it is not on the
// card yet. choice is the normalized theme font, explicit the owner's stored
// choice ("" when the interface follows the theme), gen the font generation at
// the time the theme was installed. Main thread.
func uiFontThemeEnsure(choice, explicit string, gen int) {
	if testing.Testing() || choice == "" || explicit != "" || a11y.legibleFont {
		return
	}
	e, ok := uiFontEntryFor(choice)
	if !ok {
		return
	}
	if installed, _ := uiFontInstalled(e); installed {
		return
	}
	// A face missing the interface's letters would be refused by
	// uiFontResolveLocked anyway: don't spend data on it.
	if uiLanguageCode() != uiLanguageDefault && !legibleEntryDraws(e, uiLanguageCode()) {
		return
	}
	if busy, _ := uiFontDownloadStatus(); busy != "" {
		// Another font is installing (a manual pick or the legible reading
		// face); it wins for now. Selecting the theme again will retry.
		return
	}
	uiFontStartDownload(e, func(err error) {
		uiFontState.Lock()
		still := uiFontState.gen == gen && uiFontState.choice == "" && uiFontState.themeChoice == choice
		uiFontState.Unlock()
		if err != nil {
			if still {
				logWarn("font", "theme font %s: %v", e.Name, uiFontProblem(err))
				ShowToast("Could not download theme font "+e.Name+": "+uiFontProblem(err), ToastKindWarning)
			}
			return
		}
		if !still {
			ShowToast(e.Name+" installed", ToastKindSuccess)
			return
		}
		if msg := uiFontLanguageRefusal(e.ID); msg != "" {
			ShowToast(msg, ToastKindWarning)
			return
		}
		uiFontThemeSet(choice)
		// The face was not on the card when the theme was installed, so the
		// cached Inter labels have to go now that it is.
		a11yRefreshFonts()
		fontStyleCache = make(map[string]*ttf.Font)
		ShowToast("Theme font: "+e.Name, ToastKindSuccess)
	})
}

// themeFontValid reports whether choice is a legal theme font: empty or
// "inter" (the bundled default), a uiFontCatalog id, or a plain
// "file:<name>.ttf/.otf" in the fonts folder.
func themeFontValid(choice string) bool {
	choice = uiFontNormalize(choice)
	if choice == "" {
		return true
	}
	if _, ok := uiFontEntryFor(choice); ok {
		return true
	}
	if name, ok := strings.CutPrefix(choice, uiFontFilePrefix); ok {
		return name == filepath.Base(name) && name != "." && name != ".." && uiFontExt(name) != ""
	}
	return false
}

// themeFontName is the display name of a theme's font choice.
func themeFontName(choice string) string {
	return uiFontChoiceName(uiFontNormalize(choice))
}

// uiFontThemeChoice is the active theme's font choice, "" for Inter.
func uiFontThemeChoice() string {
	uiFontState.Lock()
	defer uiFontState.Unlock()
	return uiFontState.themeChoice
}

// themeFontWantedName reports the name of the face the interface would draw
// for the active theme when the owner has not picked a font of their own.
func themeFontWantedName() string {
	choice := uiFontChoice()
	if choice != "" {
		return ""
	}
	uiFontState.Lock()
	theme := uiFontState.themeChoice
	resolved, regular := uiFontState.resolved, uiFontState.regular
	uiFontState.Unlock()
	if theme == "" {
		return ""
	}
	// While the theme's font is downloading, name it so the Font row can say
	// that the theme is bringing it in.
	if !resolved || regular == "" {
		return themeFontName(theme)
	}
	return themeFontName(theme)
}
