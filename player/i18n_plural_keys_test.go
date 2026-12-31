package main

import (
	"fmt"
	"testing"
)

// TestCataloguePluralForms: a counted key's value may be an object of CLDR
// forms; the pattern picks the form from the count it captured. French covers
// one/many/other here, Russian covers few.
func TestCataloguePluralForms(t *testing.T) {
	fr, err := uiParseCatalog("fr", []byte(`{
		"language": "fr",
		"strings": {
			"%d headphones": {"one": "%d casque", "many": "%d millions de casques", "other": "%d casques"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	ru, err := uiParseCatalog("ru", []byte(`{
		"language": "ru",
		"strings": {
			"%d headphones": {"one": "%d наушник", "few": "%d наушника", "many": "%d наушников"}
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		cat  *uiCatalog
		n    int
		want string
	}{
		{fr, 1, "1 casque"},
		{fr, 3, "3 casques"},                         // other
		{fr, 1000000, "1000000 millions de casques"}, // many
		{ru, 1, "1 наушник"},                         // one
		{ru, 2, "2 наушника"},                        // few
		{ru, 5, "5 наушников"},                       // many
	} {
		if got := tc.cat.translatePlain(fmt.Sprintf("%d headphones", tc.n)); got != tc.want {
			t.Errorf("%s %d: got %q, want %q", tc.cat.code, tc.n, got, tc.want)
		}
	}
}

// TestCataloguePluralFormFallbackAndDrop: a missing category uses "other"; a
// form whose placeholders differ from the key is dropped, not drawn with the
// wrong captures; a key with only one form uses it for every count.
func TestCataloguePluralFormFallbackAndDrop(t *testing.T) {
	cat, err := uiParseCatalog("fr", []byte(`{
		"language": "fr",
		"strings": {
			"%d headphones": {"one": "%s casque", "other": "%d casques"},
			"%d layer(s)": {"one": "%d couche"},
			"Settings": {"one": "Ajustes"},
			"%[1]d items": "%[1]d articles",
			"%d items": "%[1]d articles"
		}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cat.translatePlain("1 headphones"); got != "1 casques" {
		t.Fatalf("a mismatched form was drawn: %q", got)
	}
	if got := cat.translatePlain("1000001 headphones"); got != "1000001 casques" {
		t.Fatalf("a missing category did not fall back: %q", got)
	}
	if got := cat.translatePlain("2 layer(s)"); got != "2 couche" {
		t.Fatalf("a single form was not used: %q", got)
	}
	if got := cat.translatePlain("Settings"); got != "Settings" {
		t.Fatalf("a plural object on a key with no count was used: %q", got)
	}
	if got := cat.translatePlain("%[1]d items"); got != "%[1]d items" {
		t.Fatalf("an exact key's value with a placeholder was used: %q", got)
	}
	if got := cat.translatePlain("2 items"); got != "2 articles" {
		t.Fatalf("a reordered value was not used: %q", got)
	}
}

// TestShippedCataloguePluralForms: the AutoEq panel's match and headphone
// counts carry plural forms in the shipped catalogues, and the count the panel
// draws picks the form.
func TestShippedCataloguePluralForms(t *testing.T) {
	for _, tc := range []struct {
		code string
		key  string
		n    int
		want string
	}{
		{"uk", "%d headphones", 1, "Навушник: 1"},
		{"uk", "%d headphones", 2, "Навушники: 2"},
		{"uk", "%d headphones", 5, "Навушників: 5"},
		{"uk", "%d match", 1, "1 збіг"},
		{"uk", "%d match", 2, "2 збіги"},
		{"ru", "%d match", 5, "5 совпадений"},
		{"fr", "%d match", 1, "1 résultat"},
		{"fr", "%d match", 2, "2 résultats"},
		{"de", "%d match", 1, "1 Treffer"},
	} {
		data, err := uiCatalogFiles.ReadFile("i18n/" + tc.code + ".json")
		if err != nil {
			t.Fatal(err)
		}
		cat, err := uiParseCatalog(tc.code, data)
		if err != nil {
			t.Fatal(err)
		}
		if got := cat.translatePlain(fmt.Sprintf(tc.key, tc.n)); got != tc.want {
			t.Errorf("%s %q %d: got %q, want %q", tc.code, tc.key, tc.n, got, tc.want)
		}
	}
}

// TestCataloguePluralGroupedCounts: a count grouped the way formatNumber
// writes it still chooses a form, and the chosen form keeps the grouped
// digits; a decimal or a wrongly grouped number is not a count and stays
// English.
func TestCataloguePluralGroupedCounts(t *testing.T) {
	cat, err := uiParseCatalog("fr", []byte(`{
		"language": "fr",
		"strings": {"%d headphones": {"one": "%d casque", "other": "%d casques"}}
	}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ in, want string }{
		{"12\u00a0345 headphones", "12\u00a0345 casques"},
		{"12,345 headphones", "12,345 casques"},
		{"1.234.567 headphones", "1.234.567 casques"},
		{"1,5 headphones", "1,5 headphones"},
		{"1,2345 headphones", "1,2345 headphones"},
	} {
		if got := cat.translatePlain(tc.in); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.in, got, tc.want)
		}
	}
}
