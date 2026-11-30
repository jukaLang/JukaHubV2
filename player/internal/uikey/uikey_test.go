package uikey

import "testing"

func TestParse(t *testing.T) {
	for _, tc := range []struct {
		key  string
		want bool
	}{
		{"Settings", false},
		{"%d headphones", true},
		{"abc %d%s", false},    // two placeholders side by side
		{"ab %d", false},       // fewer than three literal characters
		{"%[1]d items", false}, // key placeholders are not indexed
		{"%d of %d", false},    // only "of" is literal
		{"%d of %s", false},
		{"%d of %d items", true},
		{"%d of %[2]s", true}, // indexed placeholders are literal in a key
		{"%d %% done", true},
		{"Launching %s", true},
		{"Hidden %s", false}, // a title could start with this one-word prefix
	} {
		if _, _, ok := Parse(tc.key); ok != tc.want {
			t.Errorf("Parse(%q) ok = %v, want %v", tc.key, ok, tc.want)
		}
	}
}

func TestPlaceholders(t *testing.T) {
	if got := string(Placeholders("%[2]s of %d 100%%")); got != "sd" {
		t.Fatalf("Placeholders = %q, want sd", got)
	}
	if got := string(Placeholders("plain")); got != "" {
		t.Fatalf("a key without placeholders = %q", got)
	}
}

func TestSamePlaceholders(t *testing.T) {
	_, kinds, ok := Parse("%d of %s items")
	if !ok {
		t.Fatal("the key did not parse")
	}
	for _, tc := range []struct {
		value string
		want  bool
	}{
		{"%d of %s items", true},
		{"%[2]s parmi %[1]d", true},
		{"%[1]d of %[2]s", true},
		{"%d", false},
		{"%s", false},
		{"%d of %[2]s", true}, // two placeholders, reordered
	} {
		if got := SamePlaceholders(kinds, tc.value); got != tc.want {
			t.Errorf("SamePlaceholders(%q) = %v, want %v", tc.value, got, tc.want)
		}
	}
}

func TestPluralCategory(t *testing.T) {
	for _, cat := range []string{"one", "few", "many", "other"} {
		if !PluralCategory(cat) {
			t.Errorf("%q is not accepted", cat)
		}
	}
	for _, cat := range []string{"zero", "two", ""} {
		if PluralCategory(cat) {
			t.Errorf("%q is accepted", cat)
		}
	}
}
