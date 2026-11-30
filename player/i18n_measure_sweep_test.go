package main

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// TestTranslatedLabelMeasuresAndWrapsAtTranslatedWidth is the behavioural
// half of the measurement sweep: a label that the catalogue translates must
// be measured at the width it is drawn at, not at its English width. The
// layout path (wrapTextLines) is exercised, so a regression that puts a raw
// font.SizeUTF8 call back into measurement fails here as well as in the
// source guard below.
func TestTranslatedLabelMeasuresAndWrapsAtTranslatedWidth(t *testing.T) {
	if err := ttf.Init(); err != nil {
		t.Fatalf("initialize SDL_ttf: %v", err)
	}
	rw, err := sdl.RWFromMem(libThemeSerifTTF)
	if err != nil {
		t.Fatalf("open the bundled serif: %v", err)
	}
	font, err := ttf.OpenFontRW(rw, 1, 24)
	if err != nil || font == nil {
		t.Fatalf("open the bundled serif at 24 px: %v", err)
	}
	t.Cleanup(func() {
		font.Close()
		uiSetLanguage(uiLanguageDefault)
	})

	uiSetLanguage("en")
	englishWidth, _, _ := measureUIText(font, "Settings")
	rawEnglishWidth, _, _ := font.SizeUTF8("Settings")
	if englishWidth != rawEnglishWidth {
		t.Fatalf("English Settings measured %d, raw font measured %d", englishWidth, rawEnglishWidth)
	}

	// A box that exactly fits the English label must not clip it. Capture this
	// before switching languages: wrapTextLines translates at its entry.
	box := int32(englishWidth) + 2
	if got := wrapTextLines(font, "Settings", box, 1); len(got) != 1 || strings.Contains(got[0], "…") {
		t.Fatalf("English Settings in a %d px box became %q", box, got)
	}

	// A button's hit box is laid out from the same measured width; it must
	// grow with the translation rather than staying at its English size.
	elem := Element{Text: "Settings"}
	englishHit, _ := buttonHitSize(elem, font)

	uiSetLanguage("de")
	translatedWidth, _, _ := measureUIText(font, "Settings")
	rawGermanWidth, _, _ := font.SizeUTF8("Einstellungen")
	if translatedWidth != rawGermanWidth {
		t.Fatalf("German Settings measured %d, its translation measures %d", translatedWidth, rawGermanWidth)
	}
	if translatedWidth <= englishWidth {
		t.Fatalf("German Settings measured %d, no wider than English %d: the translation was not measured", translatedWidth, englishWidth)
	}

	// The same box must ellipsize the wider German label. This is the clipping
	// symptom the sweep fixes: a centred or clipped label laid out at the
	// English width.
	if got := wrapTextLines(font, "Settings", box, 1); len(got) != 1 || !strings.Contains(got[0], "…") {
		t.Fatalf("German Settings in a %d px box became %q, want an ellipsized line", box, got)
	}
	if germanHit, _ := buttonHitSize(elem, font); germanHit <= englishHit {
		t.Fatalf("the German Settings button is %d px wide, no wider than the English %d px", germanHit, englishHit)
	}

	// The content path stays raw: a subtitle or message that happens to be the
	// word "Settings" is not translated while it is wrapped.
	if got := wrapTextLinesRaw(font, "Settings", box, 1); len(got) != 1 || strings.Contains(got[0], "…") {
		t.Fatalf("raw content Settings in a %d px box became %q", box, got)
	}
}

// TestNoUnmarkedRawTextMeasurement is the sweep's guard. Every direct
// font.SizeUTF8 call in non-test code is either a translated measurement
// (measureUIText/measureText, which look the string up first) or content that
// must stay exactly as written and carries the i18n-raw-content marker. A new
// unmarked call fails, so partial progress cannot silently look complete; the
// test also prints the converted and content counts for the backlog.
func TestNoUnmarkedRawTextMeasurement(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var unmarked []string
	contentSites, markedSites, webpageSites, blockedSites, convertedSites := 0, 0, 0, 0, 0
	communityCalls := map[string]int{}
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		data, err := os.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for i, line := range strings.Split(string(data), "\n") {
			if strings.Contains(line, "measureUIText(") && !strings.Contains(line, "func measureUIText(") {
				convertedSites++
			}
			if !strings.Contains(line, ".SizeUTF8(") {
				continue
			}
			if strings.HasPrefix(strings.TrimSpace(line), "//") {
				continue
			}
			if strings.Contains(line, "i18n-raw-content") {
				contentSites++
				markedSites++
				continue
			}
			// The web renderer draws page text; its files are content by
			// definition and are not edited by the sweep.
			if strings.HasPrefix(name, "webpage") {
				contentSites++
				webpageSites++
				continue
			}
			// community.go is the other actor's shared file. Its six raw UI
			// measurements are the restated I18N-1: counted and reported, not
			// quietly treated as content.
			if strings.HasPrefix(name, "community") {
				contentSites++
				blockedSites++
				communityCalls[strings.TrimSpace(line)]++
				continue
			}
			unmarked = append(unmarked, filepath.Base(name)+":"+strconv.Itoa(i+1)+": "+strings.TrimSpace(line))
		}
	}
	t.Logf("translated measurement call sites: %d; raw sites: %d (%d marked content, %d webpage content, %d community UI blocked)", convertedSites, contentSites, markedSites, webpageSites, blockedSites)
	// I18N-1 is restated for these exact six calls, not "whatever is in
	// community.go": a content measurement cannot consume the UI budget, and
	// a converted site cannot be replaced by a different raw one.
	wantCommunity := map[string]int{
		"hw, _, _ := font.SizeUTF8(row.hint)": 1,
		"fw, _, _ := font.SizeUTF8(footer)":   1,
		"w, _, _ := font.SizeUTF8(label)":     2,
		"w, _, _ := font.SizeUTF8(s)":         1,
		"fw, _, _ := medium.SizeUTF8(footer)": 1,
	}
	if blockedSites != 6 {
		t.Fatalf("community.go has %d raw UI measurements, want the six restated in I18N-1", blockedSites)
	}
	for call, want := range wantCommunity {
		if got := communityCalls[call]; got != want {
			t.Fatalf("community.go call %q appears %d times, want %d", call, got, want)
		}
	}
	for call := range communityCalls {
		if _, ok := wantCommunity[call]; !ok {
			t.Fatalf("community.go has a new raw UI measurement not in I18N-1: %q", call)
		}
	}
	if len(unmarked) > 0 {
		t.Fatalf("raw font measurement without a translation or an i18n-raw-content marker:\n%s\n"+
			"measure the string with measureUIText, or mark it as content if it must stay raw", strings.Join(unmarked, "\n"))
	}
}
