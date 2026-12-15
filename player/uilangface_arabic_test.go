package main

import "testing"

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
