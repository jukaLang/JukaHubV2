package main

import "strings"

// pluralForm returns the CLDR plural category for n in the given language:
// "one", "few", "many" or "other". The rules below are the CLDR cardinal ones
// for the languages the interface ships (uiLanguages in i18n.go): English, the
// Romance and Germanic list, Russian and Ukrainian, and Japanese, Korean and
// Chinese; anything else gets English's rules.
//
// CLDR is finer than "1 or not 1". French and Portuguese count zero as "one"
// ("0 jour", "0 dia"); Spanish, Italian, French and Portuguese have a "many"
// for exact millions; Japanese, Korean and Chinese have only "other". A
// translator may need any of them, so the catalogue's plural keys can ask for
// the category instead of guessing from n == 1.
//
// This is a documented test seam for the catalogue's plural keys: no shipped
// string uses a category yet, so which form a language shows for a count is
// still the translator's to write. i18n_plural_test.go pins every shipped
// language's rules until one does.
func pluralForm(lang string, n int) string {
	if n < 0 {
		n = -n
	}
	// A hand-written "pt_BR" is the same language as "pt-BR".
	lang = strings.ReplaceAll(strings.ToLower(strings.TrimSpace(lang)), "_", "-")
	switch lang {
	case "ru", "uk", "be":
		return pluralFormSlavic(n)
	case "pl":
		return pluralFormPolish(n)
	case "ja", "ko", "zh", "zh-cn", "zh-hans", "zh-hant", "zh-tw",
		"th", "vi", "id", "ms", "tr", "fil", "lo", "my", "km":
		// One form for every count.
		return "other"
	case "fr", "pt", "pt-br":
		// CLDR: "one" covers zero and one.
		if n <= 1 {
			return "one"
		}
		if n%1000000 == 0 {
			return "many"
		}
		return "other"
	case "es", "it":
		if n == 1 {
			return "one"
		}
		// "many" is the exact millions, never zero (CLDR asks i != 0).
		if n != 0 && n%1000000 == 0 {
			return "many"
		}
		return "other"
	}
	// English, German and the rest: one for exactly 1.
	if n == 1 {
		return "one"
	}
	return "other"
}

// pluralFormSlavic implements the Russian/Ukrainian/Belarusian CLDR rules.
func pluralFormSlavic(n int) string {
	mod10 := n % 10
	mod100 := n % 100
	if mod10 == 1 && mod100 != 11 {
		return "one"
	}
	if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		return "few"
	}
	// Everything else, zero included ("0 игр").
	return "many"
}

// pluralFormPolish implements Polish CLDR rules.
func pluralFormPolish(n int) string {
	if n == 1 {
		return "one"
	}
	mod10 := n % 10
	mod100 := n % 100
	if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		return "few"
	}
	return "many"
}
