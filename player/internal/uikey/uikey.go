// Package uikey parses the interface catalogue's keys: the English strings
// with %d/%s placeholders that the player matches and tools/i18n-gaps checks.
// Both use this package so a key the checker accepts is a key the player can
// match.
package uikey

import "strings"

// Parse splits a key with placeholders. ok is false for a key with no
// placeholder (an exact key), with two placeholders side by side, with fewer
// than three literal characters in all, or for the one-word "%s" prefix that
// would rewrite a game title (see below).
func Parse(key string) (lits []string, kinds []byte, ok bool) {
	start := 0
	for i := 0; i+1 < len(key); i++ {
		if key[i] != '%' {
			continue
		}
		switch key[i+1] {
		case 'd', 's':
			lits = append(lits, key[start:i])
			kinds = append(kinds, key[i+1])
			start = i + 2
			i++
		case '%':
			i++
		}
	}
	if len(kinds) == 0 {
		return nil, nil, false
	}
	lits = append(lits, key[start:])
	for i := 1; i < len(lits)-1; i++ {
		if lits[i] == "" {
			return nil, nil, false
		}
	}
	// A key that is (almost) all placeholder ("%s", "%d %s") would match
	// every label on screen.
	if len(strings.TrimSpace(strings.Join(lits, ""))) < 3 {
		return nil, nil, false
	}
	// "Word %s" with nothing after the capture would also rewrite a game
	// title or file name that merely starts with that word ("Hidden Dragon"
	// → "Dragon oculto", "Still Life" → "Aún Life"). Only progress verbs
	// ("Launching %s", "Fetching %s"), which titles do not start with, keep
	// that shape; other one-word prefixes stay English.
	if len(kinds) == 1 && kinds[0] == 's' && lits[1] == "" {
		if w := lits[0]; strings.Count(w, " ") == 1 && strings.HasSuffix(w, " ") && !strings.HasSuffix(w, "ing ") {
			return nil, nil, false
		}
	}
	return lits, kinds, true
}

// SamePlaceholders reports whether value names exactly the placeholders the
// parsed key expects (kinds), in any order: the player drops a value that
// names different ones.
func SamePlaceholders(kinds []byte, value string) bool {
	got := Placeholders(value)
	if len(got) != len(kinds) {
		return false
	}
	wantD, gotD := 0, 0
	for _, k := range kinds {
		if k == 'd' {
			wantD++
		}
	}
	for _, k := range got {
		if k == 'd' {
			gotD++
		}
	}
	return wantD == gotD
}

// PluralCategory reports whether cat is a CLDR cardinal category the player's
// pluralForm returns for a shipped language.
func PluralCategory(cat string) bool {
	switch cat {
	case "one", "few", "many", "other":
		return true
	}
	return false
}

// Placeholders lists a string's placeholder letters in order (%[n]x counts as
// x); a catalogue test compares a key's with its value's.
func Placeholders(s string) []byte {
	var out []byte
	for i := 0; i+1 < len(s); i++ {
		if s[i] != '%' {
			continue
		}
		switch c := s[i+1]; c {
		case 'd', 's':
			out = append(out, c)
			i++
		case '%':
			i++
		case '[':
			if i+4 < len(s) && s[i+3] == ']' && (s[i+4] == 'd' || s[i+4] == 's') {
				out = append(out, s[i+4])
				i += 4
			}
		}
	}
	return out
}
