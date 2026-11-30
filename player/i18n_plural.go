package main

import "strings"

// pluralForm returns the CLDR plural category for n in the given language:
// "one", "few", "many" or "other". Unknown languages fall back to English
// rules (one/other). This is a documented test seam for the catalogue's
// upcoming plural keys: no shipped string uses a plural category yet, and
// i18n_plural_test.go pins the CLDR rules until one does.
func pluralForm(lang string, n int) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "ru", "uk", "be":
		return pluralFormSlavic(n)
	case "pl":
		return pluralFormPolish(n)
	default:
		if n == 1 {
			return "one"
		}
		return "other"
	}
}

// pluralFormSlavic implements the Russian/Ukrainian/Belarusian CLDR rules.
func pluralFormSlavic(n int) string {
	nn := n
	if nn < 0 {
		nn = -nn
	}
	// handle decimals: treat fractional as "other"
	// (n is int here, so no fractional case)
	mod10 := nn % 10
	mod100 := nn % 100
	if mod10 == 1 && mod100 != 11 {
		return "one"
	}
	if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		return "few"
	}
	if mod10 == 0 || (mod10 >= 5 && mod10 <= 9) || (mod100 >= 11 && mod100 <= 14) {
		return "many"
	}
	return "other"
}

// pluralFormPolish implements Polish CLDR rules.
func pluralFormPolish(n int) string {
	nn := n
	if nn < 0 {
		nn = -nn
	}
	if nn == 1 {
		return "one"
	}
	mod10 := nn % 10
	mod100 := nn % 100
	if mod10 >= 2 && mod10 <= 4 && (mod100 < 12 || mod100 > 14) {
		return "few"
	}
	return "many"
}
