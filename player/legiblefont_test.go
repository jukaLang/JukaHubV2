package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/ttf"
)

// legibleTestFace writes the bundled Inter's bytes under a candidate's file
// name, so the file both resolves in the chain and opens in SDL_ttf.
func legibleTestFace(t *testing.T, dir, name string) string {
	t.Helper()
	data, err := os.ReadFile(homeUIFontFile)
	if err != nil {
		t.Fatalf("read bundled Inter: %v", err)
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

// legibleTestInitFonts brings SDL_ttf up for the font path these tests open.
func legibleTestInitFonts(t testing.TB) {
	t.Helper()
	if err := ttf.Init(); err != nil {
		t.Fatalf("initialize SDL_ttf: %v", err)
	}
}

// legibleTestSetup points the chain at dir and restores the global state.
func legibleTestSetup(t *testing.T, dir string) {
	t.Helper()
	oldA11y, oldDirs := a11y, legibleFontDirs
	t.Cleanup(func() {
		a11y, legibleFontDirs = oldA11y, oldDirs
		legibleFontReset()
		a11yRefreshFonts()
	})
	resetA11yForTest()
	legibleFontDirs = func() []string { return []string{dir} }
	legibleFontReset()
}

func TestLegibleFontChainIsDeterministic(t *testing.T) {
	dir := t.TempDir()
	legibleTestSetup(t, dir)
	a11y.legibleFont = true

	// Nothing installed: the chain resolves to nothing, which the font path
	// reads as "keep the bundled Inter".
	if got := legibleFontFile(); got != "" {
		t.Fatalf("an empty font folder resolved %q", got)
	}
	if face := legibleFontFaceName(); face != "" {
		t.Fatalf("an empty font folder named the face %q", face)
	}

	// Verdana outranks Tahoma and Segoe UI by the chain's own order.
	legibleTestFace(t, dir, "tahoma.ttf")
	legibleTestFace(t, dir, "segoeui.ttf")
	verdana := legibleTestFace(t, dir, "verdana.ttf")
	legibleFontReset()
	if got := legibleFontFile(); got != verdana {
		t.Fatalf("chain picked %q, want Verdana %q", got, verdana)
	}
	if face := legibleFontFaceName(); face != "Verdana" {
		t.Fatalf("chain named %q", face)
	}

	// Atkinson Hyperlegible, when installed, heads the chain.
	atk := legibleTestFace(t, dir, "AtkinsonHyperlegible-Regular.ttf")
	legibleFontReset()
	if got := legibleFontFile(); got != atk {
		t.Fatalf("chain picked %q, want Atkinson %q", got, atk)
	}
	if face := legibleFontFaceName(); face != "Atkinson Hyperlegible" {
		t.Fatalf("chain named %q", face)
	}

	// Bold text with no bold cut falls back to the bundled bold face...
	a11y.boldText = true
	legibleFontReset()
	if got := legibleFontFile(); got != homeUIFontBoldFile {
		t.Fatalf("bold text without a bold cut picked %q, want the default bold %q", got, homeUIFontBoldFile)
	}
	// ...and uses the bold cut when the face ships one.
	bold := legibleTestFace(t, dir, "AtkinsonHyperlegible-Bold.ttf")
	legibleFontReset()
	if got := legibleFontFile(); got != bold {
		t.Fatalf("bold text picked %q, want the bold cut %q", got, bold)
	}
}

func TestLegibleFontFallsBackToBundledInter(t *testing.T) {
	legibleTestInitFonts(t)
	legibleTestSetup(t, t.TempDir())
	a11y.legibleFont = true

	if got := homeUIFontForRole(homeUIFontFile); got != homeUIFontFile {
		t.Fatalf("no installed face still resolved %q", got)
	}
	a11yRefreshFonts()
	cfg := &Config{}
	if font, size := getCachedFont(cfg, "body"); font == nil || size <= 0 {
		t.Fatal("getCachedFont returned no face, so the UI would draw no text")
	}
	if font := getFontSized(cfg, "body", 18); font == nil {
		t.Fatal("getFontSized returned no face with the setting on")
	}
	if font := loadCachedFont(homeUIFontFile, 20); font == nil {
		t.Fatal("loadCachedFont returned no face with the setting on")
	}
}

func TestLegibleFontDrivesTheRealFontPath(t *testing.T) {
	legibleTestInitFonts(t)
	dir := t.TempDir()
	legibleTestSetup(t, dir)
	verdana := legibleTestFace(t, dir, "verdana.ttf")
	a11y.legibleFont = true
	legibleFontReset()

	// The same substitution every role uses at draw time.
	if got := homeUIFontForRole(homeUIFontFile); got != verdana {
		t.Fatalf("the UI face is %q, want %q", got, verdana)
	}
	a11yRefreshFonts()
	cfg := &Config{}
	font, size := getCachedFont(cfg, "body")
	if font == nil || size <= 0 {
		t.Fatal("the resolved face does not open through getCachedFont")
	}
	if font := getFontSized(cfg, "body", 18); font == nil {
		t.Fatal("the resolved face does not open through getFontSized")
	}

	// Bold text on a face without a bold cut uses the bundled bold face.
	a11y.boldText = true
	a11yRefreshFonts()
	if got := homeUIFontForRole(homeUIFontFile); got != homeUIFontBoldFile {
		t.Fatalf("bold text without a bold cut picked %q, want the default bold %q", got, homeUIFontBoldFile)
	}
	a11y.boldText = false

	// Turning the setting off returns every role to the bundled face without a
	// restart; the caches are dropped, so the next frame opens Inter.
	if !a11ySetLegibleFont(false) {
		t.Fatal("the setting did not turn off")
	}
	if got := homeUIFontForRole(homeUIFontFile); got != homeUIFontFile {
		t.Fatalf("after turning off the UI face is %q", got)
	}
	if font, _ := getCachedFont(cfg, "body"); font == nil {
		t.Fatal("the bundled face did not open after turning the setting off")
	}
}

func TestLegibleFontSettingPersistsResetsAndHasARow(t *testing.T) {
	legibleTestSetup(t, t.TempDir())
	cfg := &Config{}

	if !a11ySetLegibleFont(true) || !a11y.legibleFont {
		t.Fatal("the setting did not turn on")
	}
	a11yStore(cfg)
	a11y.legibleFont = false
	a11yLoad(cfg)
	if !a11y.legibleFont {
		t.Fatal("the stored value did not load")
	}

	// The Readable font pick round-trips; a face the chain does not know
	// (a hand-edited config) loads as Auto.
	a11y.legibleFace = "andika"
	a11yStore(cfg)
	a11y.legibleFace = ""
	a11yLoad(cfg)
	if a11y.legibleFace != "andika" {
		t.Fatalf("the stored readable face loaded as %q", a11y.legibleFace)
	}
	cfg.Variables.Custom[a11yKeyLegibleFace] = "../evil.ttf"
	a11yLoad(cfg)
	if a11y.legibleFace != "" {
		t.Fatalf("an unknown readable face loaded as %q", a11y.legibleFace)
	}

	// A value that is not a boolean falls back to off, never to a half state.
	cfg.Variables.Custom[a11yKeyLegibleFont] = "bogus"
	a11yLoad(cfg)
	if a11y.legibleFont {
		t.Fatal("an invalid stored value turned the face on")
	}
	a11y.legibleFace = "andika"
	a11yResetDefaults(cfg)
	if a11y.legibleFont || a11y.legibleFace != "" {
		t.Fatal("reset left the legible face on")
	}

	rows := a11ySettingsSectionRows(t, cfg)
	for _, row := range rows {
		if row.ID != "legibleFont" {
			continue
		}
		if row.Kind != setKindToggle {
			t.Fatalf("legible font row kind = %v", row.Kind)
		}
		row.Set(cfg, true)
		if !a11y.legibleFont || !row.Get(cfg) {
			t.Fatal("the Settings row did not turn the face on")
		}
		row.Set(cfg, false)
		if a11y.legibleFont || row.Get(cfg) {
			t.Fatal("the Settings row did not turn the face off")
		}
		return
	}
	t.Fatal("Settings -> Accessibility has no legibleFont row")
}

// TestUIFontDownloadValidator: a downloaded font (uifont.go) is installed only
// when it is a real TrueType/OpenType file whose map has the basic letters; an
// error page or a cut-off download never becomes the interface face.
func TestUIFontDownloadValidator(t *testing.T) {
	dir := t.TempDir()
	if err := uiFontValidateFile(legibleTestFace(t, dir, "good.ttf")); err != nil {
		t.Fatalf("bundled Inter refused: %v", err)
	}
	page := filepath.Join(dir, "page.ttf")
	if err := os.WriteFile(page, []byte("<!DOCTYPE html><html>404</html>"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := uiFontValidateFile(page); err == nil {
		t.Fatal("an HTML page passed as a font")
	}
	data, err := os.ReadFile(homeUIFontFile)
	if err != nil {
		t.Fatalf("read bundled Inter: %v", err)
	}
	cut := filepath.Join(dir, "cut.ttf")
	if err := os.WriteFile(cut, data[:64], 0o644); err != nil {
		t.Fatal(err)
	}
	if err := uiFontValidateFile(cut); err == nil {
		t.Fatal("a cut-off font passed")
	}
	if uiFontMissingBasics([]runeRange{{'A', 'Z'}, {'a', 'z'}}) != "'0'" {
		t.Fatal("a font with no digits was not caught")
	}
}
