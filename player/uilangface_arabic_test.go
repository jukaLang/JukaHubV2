package main

import (
	"encoding/json"
	"strings"
	"testing"
	"unicode"
)

// TestArabicLanguageHasItsOwnFace checks that Arabic is drawn in its own Noto
// Sans Arabic face, like Japanese, Korean and Chinese: the catalogue lists it
// and the language names it, so picking Arabic downloads the font.
func TestArabicLanguageHasItsOwnFace(t *testing.T) {
	e, ok := uiLanguageScriptFace("ar")
	if !ok {
		t.Fatal("Arabic has no script face")
	}
	if e.ID != "notosansarabic" || e.Name != "Noto Sans Arabic" {
		t.Fatalf("Arabic face is %q/%q", e.ID, e.Name)
	}
	if e.Repo == "" || uiFontExt(e.Regular) == "" || e.KB <= 0 {
		t.Fatalf("Arabic face entry is incomplete: %+v", e)
	}
	if _, ok := uiFontEntryFor("notosansarabic"); !ok {
		t.Fatal("the font catalogue has no notosansarabic entry")
	}
}

// TestArabicNameIsEnglishBeforeItsFont lands is the reported defect: Settings
// drew "…" for the language because the name was Arabic and the UI font has no
// Arabic letters. With no Arabic face on the card the row must read "Arabic".
func TestArabicNameIsEnglishBeforeItsFont(t *testing.T) {
	var arabic uiLanguage
	for _, l := range uiLanguages {
		if l.Code == "ar" {
			arabic = l
		}
	}
	if arabic.Code == "" {
		t.Fatal("Arabic is not in the language list")
	}
	e, _ := uiLanguageScriptFace("ar")
	if uiScriptFacePath(e) != "" {
		t.Skip("the Arabic face is installed here, so the row may show its own name")
	}
	if label := uiLanguageLabel(arabic); label != "Arabic" {
		t.Fatalf("Arabic row reads %q, want \"Arabic\" until its font is here", label)
	}
	if uiLanguageDrawable("ar") {
		t.Fatal("Arabic reports as drawable without its face")
	}
}

// TestArabicInterfaceRowsAreArabic checks the defect people reported: the
// Arabic catalogue was a copy of Spanish, so picking Arabic showed Latin words.
// Every shipped Arabic string must be Arabic, not Spanish or English.
func TestArabicInterfaceRowsAreArabic(t *testing.T) {
	for _, file := range []string{"ar.json", "ar.tour.json", "ar.trophies.json"} {
		data, err := uiCatalogFiles.ReadFile("i18n/" + file)
		if err != nil {
			t.Fatal(err)
		}
		var f uiCatalogFile
		if err := json.Unmarshal(data, &f); err != nil {
			t.Fatal(err)
		}
		arabic, total := 0, 0
		for k, raw := range f.Strings {
			var v string
			if json.Unmarshal(raw, &v) != nil {
				var forms map[string]string
				if json.Unmarshal(raw, &forms) != nil {
					t.Errorf("%s: %q has no text", file, k)
					continue
				}
				for _, form := range forms {
					total++
					if containsArabic(form) {
						arabic++
					}
				}
				continue
			}
			total++
			if containsArabic(v) {
				arabic++
			}
		}
		if total == 0 || arabic*100/total < 98 {
			t.Errorf("%s: only %d of %d strings have Arabic letters", file, arabic, total)
		}
	}
}

func containsArabic(s string) bool {
	for _, r := range s {
		if r >= 0x0600 && r <= 0x06FF {
			return true
		}
	}
	return false
}

// TestArabicTextIsShapedAndRightToLeft checks that an Arabic label is joined
// into presentation forms and laid out right to left, while a number and its
// Latin unit stay in their own order.
func TestArabicTextIsShapedAndRightToLeft(t *testing.T) {
	logical := "الإعدادات: الصوت"
	got := uiArabicVisual(logical)
	if got == logical {
		t.Fatal("Arabic text was not shaped")
	}
	if containsArabic(got) {
		t.Fatalf("Arabic letters were not turned into presentation forms: %q", got)
	}
	for _, r := range got {
		if r >= 0xFE70 && r <= 0xFEFC {
			continue
		}
		if unicode.IsLetter(r) {
			t.Fatalf("unshaped Arabic letter %q in %q", r, got)
		}
	}
	if again := uiArabicVisual(got); again != got {
		t.Fatalf("already shaped text was shaped again: %q -> %q", got, again)
	}
	mixed := uiArabicVisual("الحجم: %d MB")
	if !strings.Contains(mixed, "%d MB") {
		t.Fatalf("the number and its unit changed order: %q", mixed)
	}
	if strings.Contains(mixed, "الحجم") {
		t.Fatalf("the Arabic word was not shaped: %q", mixed)
	}
}

// TestArabicTranslationIsDrawnArabic checks the path the interface uses:
// with Arabic in force, uiT returns Arabic in drawn (shaped) form.
func TestArabicTranslationIsDrawnArabic(t *testing.T) {
	uiSetLanguage("ar")
	defer uiSetLanguage(uiLanguageDefault)
	got := uiT("Settings")
	if got == "Settings" || got == "" {
		t.Fatalf("uiT(Settings) = %q, want Arabic", got)
	}
	shaped := false
	for _, r := range got {
		if r >= 0xFB50 && r <= 0xFEFC {
			shaped = true
		}
	}
	if !shaped || containsArabic(got) {
		t.Fatalf("uiT(Settings) = %q, want shaped Arabic in presentation forms", got)
	}
	if strings.Contains(got, "Ajustes") {
		t.Fatalf("uiT(Settings) = %q, still Spanish", got)
	}
}

// TestArabicLanguageAlias accepts the name and the native spelling, so a
// hand-edited config or a locale keeps Arabic.
func TestArabicLanguageAlias(t *testing.T) {
	for _, in := range []string{"ar", "Arabic", "ARABIC", "العربية", " ar "} {
		if got := uiLanguageLocaleAlias(in); got != "ar" {
			t.Fatalf("uiLanguageLocaleAlias(%q) = %q, want ar", in, got)
		}
	}
}

// TestArabicNameIsShapedForDrawing joins the letters and reverses them, which
// is how a right-to-left name is read; a face without the presentation forms
// makes the row fall back to English (uiLanguageLabel).
func TestArabicNameIsShapedForDrawing(t *testing.T) {
	const native = "العربية"
	got := uiLanguageNativeText("ar", native)
	if got == native {
		t.Fatalf("Arabic name was not shaped: %q", got)
	}
	shaped := webShapeArabic([]rune(native))
	for i, j := 0, len(shaped)-1; i < j; i, j = i+1, j-1 {
		shaped[i], shaped[j] = shaped[j], shaped[i]
	}
	if got != string(shaped) {
		t.Fatalf("shaped name = %q, want %q", got, string(shaped))
	}
	if other := uiLanguageNativeText("es", "Español"); other != "Español" {
		t.Fatalf("a left-to-right name was changed: %q", other)
	}
}
