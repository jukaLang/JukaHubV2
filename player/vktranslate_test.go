package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// vkLangTestSetup puts the keyboard on a handheld-sized screen with its own
// config, and hands back the state to restore: the layout and target caches and
// the config are package globals.
func vkLangTestSetup(t *testing.T, custom map[string]interface{}) *Config {
	t.Helper()
	oldConfig, oldW, oldH := appConfig, screenWidth, screenHeight
	oldSig, oldLayer, oldTarget := vkLayoutSig, vkLayer, vkTarget
	oldWrites := userConfigWritesEnabled
	oldPopup := vkPopup
	if custom == nil {
		custom = map[string]interface{}{}
	}
	c := &Config{Variables: Variables{Custom: custom}}
	appConfig = c
	screenWidth, screenHeight = 1280, 720
	vkLayoutSig = ""
	vkLayer, vkTarget = vkLayerLetters, vkTargetScene
	userConfigWritesEnabled = false
	vkPopupClose()
	t.Cleanup(func() {
		appConfig, screenWidth, screenHeight = oldConfig, oldW, oldH
		vkLayoutSig, vkLayer, vkTarget = oldSig, oldLayer, oldTarget
		userConfigWritesEnabled = oldWrites
		vkPopup = oldPopup
	})
	return c
}

// The Translate chip is a tool of its own, beside the globe and not instead of
// it, and it has room for its word.
func TestVKTranslateIsAToolChip(t *testing.T) {
	if vkToolTranslate <= vkToolClear || vkToolTranslate >= vkToolGlobe {
		t.Fatalf("Translate is chip %d; want it between Clear (%d) and the globe (%d)", vkToolTranslate, vkToolClear, vkToolGlobe)
	}
	if vkToolCount != 9 {
		t.Fatalf("tool chips = %d, want 9 with Translate", vkToolCount)
	}
	if got := vkToolLabel(vkToolTranslate, false); got != "Translate" {
		t.Fatalf("wide label = %q, want Translate", got)
	}
	if got := vkToolLabel(vkToolTranslate, true); got == "" {
		t.Fatal("narrow sheet has no Translate label")
	}
	if vkToolDesignWidth(vkToolTranslate, false) < 80 || vkToolDesignWidth(vkToolTranslate, true) < 40 {
		t.Fatalf("Translate chip widths = %d wide, %d narrow", vkToolDesignWidth(vkToolTranslate, false), vkToolDesignWidth(vkToolTranslate, true))
	}
}

// Translate needs something to translate and never offers a password.
func TestVKTranslateChipNeedsTextAndNoPassword(t *testing.T) {
	oldTarget, oldInput, oldPass := vkTarget, inputTextBuffer, wifiPassphraseBuffer
	t.Cleanup(func() {
		vkTarget, inputTextBuffer, wifiPassphraseBuffer = oldTarget, oldInput, oldPass
	})
	vkLangTestSetup(t, nil)

	vkTarget = vkTargetScene
	inputTextBuffer = ""
	if vkToolEnabled(vkToolTranslate) {
		t.Fatal("an empty field offered Translate")
	}
	inputTextBuffer = "hello"
	if !vkToolEnabled(vkToolTranslate) {
		t.Fatal("typed text did not offer Translate")
	}
	vkTarget = vkTargetWiFi
	wifiPassphraseBuffer = "hunter2"
	if vkToolEnabled(vkToolTranslate) {
		t.Fatal("a password field offered Translate")
	}
}

// With one layout on, a press on the globe lists every layout the keyboard has
// (plus the settings row), and picking an off layout turns it on and switches
// to it: clicking the chip changes the language on a fresh install too.
func TestVKGlobeWithOneLayoutListsThemAll(t *testing.T) {
	c := vkLangTestSetup(t, map[string]interface{}{
		vkKeyLayouts: "en-US", vkKeyLayout: "en-US", vkKeySounds: false,
	})
	vkOpenAllLanguages(sdl.Rect{X: 100, Y: 100, W: 80, H: 40})

	if got, want := len(vkPopup.items), len(vkLayouts)+1; got != want {
		t.Fatalf("items = %d, want every layout plus the settings row (%d)", got, want)
	}
	if last := vkPopup.items[len(vkPopup.items)-1]; last != vkPopupSettingsItem {
		t.Fatalf("last item = %q, want the settings row", last)
	}
	if vkPopup.window != vkLangPopupRows || len(vkPopup.rects) != vkLangPopupRows {
		t.Fatalf("window = %d, rows drawn = %d, want %d", vkPopup.window, len(vkPopup.rects), vkLangPopupRows)
	}
	if got := vkPopup.items[vkPopup.focus]; got != "English (US)" {
		t.Fatalf("focus is %q, want the layout in use", got)
	}

	de := -1
	for i := range vkLayouts {
		if vkLayouts[i].ID == "de" {
			de = i
		}
	}
	if de < 0 {
		t.Fatal("there is no German layout to pick")
	}
	vkPopupPick(de, c)
	if got := vkCurrentLayout().ID; got != "de" {
		t.Fatalf("layout after the pick = %q, want de", got)
	}
	if raw := vkCustomString(c, vkKeyLayouts); !strings.Contains(raw, "de") {
		t.Fatalf("enabled layouts = %q, want de added", raw)
	}
}

// The Translate picker lists every language JukaHub's AI takes, in a window that
// scrolls with the highlight.
func TestVKTranslatePickerListsEveryLanguage(t *testing.T) {
	vkLangTestSetup(t, map[string]interface{}{vkKeySounds: false})
	vkOpenTranslatePicker()

	if vkPopup.kind != vkPopupTranslate {
		t.Fatalf("popup kind = %d, want the Translate picker", vkPopup.kind)
	}
	if got, want := len(vkPopup.items), len(aiTextLangs); got != want {
		t.Fatalf("items = %d, want %d languages", got, want)
	}
	for i, l := range aiTextLangs {
		if vkPopup.items[i] != l.Native {
			t.Fatalf("item %d = %q, want %q", i, vkPopup.items[i], l.Native)
		}
	}
	if len(vkPopup.rects) != vkLangPopupRows {
		t.Fatalf("rows drawn = %d, want %d", len(vkPopup.rects), vkLangPopupRows)
	}

	// Walking to the end scrolls the window so the focus is on screen, and the
	// first drawn row is the list's last page.
	vkPopup.focus = len(vkPopup.items) - 1
	vkLayoutPopup()
	if len(vkPopup.rects) != vkLangPopupRows {
		t.Fatalf("rows after scrolling = %d", len(vkPopup.rects))
	}
	if vkPopup.first+len(vkPopup.rects) != len(vkPopup.items) {
		t.Fatalf("window starts at %d with %d rows over %d items; want it to end the list", vkPopup.first, len(vkPopup.rects), len(vkPopup.items))
	}
	if vkPopup.first <= 0 {
		t.Fatal("the window did not scroll")
	}
}

// The tool row keeps every chip on the sheet at the Smart Pro's 640×480, the
// translation chip and its word included.
func TestVKToolsFitOnAHandheldScreen(t *testing.T) {
	vkLangTestSetup(t, map[string]interface{}{vkKeySounds: false})
	screenWidth, screenHeight = 640, 480
	vkLayoutSig = ""
	vkEnsureLayout()

	right := vkGeom.content.X + vkGeom.content.W
	leftmost := right
	for chip := vkTool(0); chip < vkToolCount; chip++ {
		r := vkGeom.tools[chip]
		if r.W <= 0 {
			t.Fatalf("chip %d has no room", chip)
		}
		if r.X < vkGeom.content.X {
			t.Fatalf("chip %d starts at %d, left of the sheet's %d", chip, r.X, vkGeom.content.X)
		}
		if r.X+r.W > right {
			t.Fatalf("chip %d ends at %d, past the sheet's %d", chip, r.X+r.W, right)
		}
		if r.X < leftmost {
			leftmost = r.X
		}
	}
	if leftmost <= vkGeom.content.X {
		t.Fatalf("the tool row starts at %d, leaving no room for the field's name", leftmost)
	}

	// No two chips overlap: sort by X through the enum's own right-to-left fill
	// by asking a chip if it covers another's centre.
	for a := vkTool(0); a < vkToolCount; a++ {
		for b := a + 1; b < vkToolCount; b++ {
			ra, rb := vkGeom.tools[a], vkGeom.tools[b]
			if ra.X < rb.X+rb.W && rb.X < ra.X+ra.W {
				t.Fatalf("chips %d and %d overlap", a, b)
			}
		}
	}
}

// The cleaning of a model's answer and the language lookup are what the chip
// relies on; the shared file's prompts are pinned here too.
func TestVKTranslateCleanAndLanguageNames(t *testing.T) {
	cases := []struct{ in, want string }{
		{"Hallo", "Hallo"},
		{"   Halle   ", "Halle"},
		{"Translation:\nHallo", "Hallo"},
		{"Here is the translation:\n\nHallo", "Hallo"},
		{"```\nHallo\n```", "Hallo"},
		{"\"Hallo\"", "Hallo"},
		{"“Hallo”", "Hallo"},
		{"«Hallo»", "Hallo"},
		{"a \"quoted\" word", "a \"quoted\" word"},
	}
	for _, c := range cases {
		if got := aiTranslateClean(c.in); got != c.want {
			t.Errorf("clean(%q) = %q, want %q", c.in, got, c.want)
		}
	}

	for _, c := range []struct{ code, english string }{
		{"de", "German"}, {"DE", "German"}, {"German", "German"}, {"pt-BR", "Brazilian Portuguese"},
		{"ja", "Japanese"}, {"xx", "xx"},
	} {
		if got := aiTextLangName(c.code); got != c.english {
			t.Errorf("language name of %q = %q, want %q", c.code, got, c.english)
		}
	}
	prompt := aiTranslatePrompt("Good morning", "de")
	if !strings.Contains(prompt, "German") || !strings.Contains(prompt, "Good morning") {
		t.Fatalf("prompt does not name the language and the text: %q", prompt)
	}
	if len(aiTextLangs) < 20 {
		t.Fatalf("only %d languages offered; want the picker to reach any language", len(aiTextLangs))
	}
}
