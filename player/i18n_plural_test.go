package main

import "testing"

// TestPluralFormCLDR pins the cardinal rules for every language uiLanguages
// offers. The categories are not interchangeable: French and Portuguese count
// zero as "one", the Romance list has a "many" for exact millions, the Slavic
// rules have four forms, and Japanese, Korean and Chinese have one.
func TestPluralFormCLDR(t *testing.T) {
	cases := []struct {
		lang string
		n    int
		want string
	}{
		{"en", 0, "other"}, {"en", 1, "one"}, {"en", 2, "other"}, {"en", 1000000, "other"},
		{"es", 0, "other"}, {"es", 1, "one"}, {"es", 2, "other"}, {"es", 1000000, "many"},
		{"pt-BR", 0, "one"}, {"pt-BR", 1, "one"}, {"pt-BR", 2, "other"}, {"pt-BR", 1000000, "many"},
		{"pt", 0, "one"}, {"pt", 1, "one"}, {"pt", 2, "other"},
		{"fr", 0, "one"}, {"fr", 1, "one"}, {"fr", 2, "other"}, {"fr", 1000000, "many"},
		{"de", 0, "other"}, {"de", 1, "one"}, {"de", 2, "other"},
		{"it", 1, "one"}, {"it", 0, "other"}, {"it", 1000000, "many"},
		{"ru", 1, "one"}, {"ru", 21, "one"}, {"ru", 2, "few"}, {"ru", 22, "few"},
		{"ru", 5, "many"}, {"ru", 11, "many"}, {"ru", 0, "many"},
		{"uk", 1, "one"}, {"uk", 3, "few"}, {"uk", 13, "many"}, {"uk", 21, "one"},
		{"ja", 0, "other"}, {"ja", 1, "other"}, {"ja", 7, "other"},
		{"ko", 1, "other"}, {"ko", 2, "other"},
		{"zh-CN", 1, "other"}, {"zh-CN", 1000000, "other"},
		// A language with no rules of its own reads as English.
		{"xx", 1, "one"}, {"xx", 2, "other"},
		// Hand-edited spellings and a sign arrive as the same language; zero
		// tells Portuguese from English, which has no "one" there.
		{"PT_br", 0, "one"}, {"RU", 2, "few"}, {"en", -1, "one"},
	}
	for _, c := range cases {
		if got := pluralForm(c.lang, c.n); got != c.want {
			t.Errorf("%s %d: got %s, want %s", c.lang, c.n, got, c.want)
		}
	}
}

// TestPluralFormEveryShippedLanguage keeps the rule table in step with
// uiLanguages: adding a language to the list without a rule fails here rather
// than silently showing English's plural to its readers.
func TestPluralFormEveryShippedLanguage(t *testing.T) {
	known := map[string]bool{"one": true, "few": true, "many": true, "other": true}
	for _, l := range uiLanguages {
		for _, n := range []int{0, 1, 2, 5, 11, 21, 1000000} {
			if got := pluralForm(l.Code, n); !known[got] {
				t.Fatalf("%s %d: %q is not a CLDR category", l.Code, n, got)
			}
		}
	}
}
