package main

import (
	"encoding/json"
	"testing"
)

func testLinkConfig(theme string) *Config {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{
		bootStyleKey: "classic",
	}
	if theme != "" {
		c.Variables.Custom["theme_preset"] = theme
	}
	return c
}

func TestBootStyleThemeLinkSetting(t *testing.T) {
	c := testLinkConfig("synthwave")
	if got := bootStyleSetting(c); got != bootStyleClassic {
		t.Fatalf("no link: bootStyleSetting = %q, want classic", got)
	}

	// Link synthwave to Cinematic. The linked style wins while synthwave is
	// active, and another theme still uses the global choice.
	bootStyleThemeLinkSet(c, "synthwave", "cinematic")
	if got := bootStyleSetting(c); got != bootStyleCinematic {
		t.Fatalf("linked: bootStyleSetting = %q, want cinematic", got)
	}
	if got := bootStyleLinkedForTheme(c, "synthwave"); got != bootStyleCinematic {
		t.Fatalf("linked lookup = %q", got)
	}
	if got := bootStyleThemeLinkValue(c); got != "Cinematic" {
		t.Fatalf("link value = %q, want Cinematic", got)
	}
	c.Variables.Custom["theme_preset"] = "dark"
	if got := bootStyleSetting(c); got != bootStyleClassic {
		t.Fatalf("other theme: bootStyleSetting = %q, want classic", got)
	}

	// The link is stored as a JSON object string in Custom.
	raw, _ := c.Variables.Custom[bootStyleThemeLinkKey].(string)
	var m map[string]string
	if err := json.Unmarshal([]byte(raw), &m); err != nil || m["synthwave"] != "cinematic" {
		t.Fatalf("stored link = %q (err %v), want synthwave=cinematic", raw, err)
	}

	// Removing the link brings the global choice back.
	c.Variables.Custom["theme_preset"] = "synthwave"
	bootStyleThemeLinkSet(c, "synthwave", "")
	if got := bootStyleSetting(c); got != bootStyleClassic {
		t.Fatalf("after unlink: bootStyleSetting = %q, want classic", got)
	}
	if got := bootStyleThemeLinkValue(c); got != "Not linked" {
		t.Fatalf("after unlink: value = %q", got)
	}
}

func TestBootStyleThemeLinkStoreEditsLink(t *testing.T) {
	c := testLinkConfig("ember")
	bootStyleThemeLinkSet(c, "ember", "roll")

	// While ember is linked, the Boot animation row edits the link, not the
	// global choice.
	bootStyleStore(c, bootStyleImage)
	if got := bootStyleLinkedForTheme(c, "ember"); got != bootStyleImage {
		t.Fatalf("linked style after store = %q, want image", got)
	}
	if v, _ := customString(c.Variables.Custom, bootStyleKey); v != "classic" {
		t.Fatalf("global bootStyle changed to %q, want classic", v)
	}

	// Unlinked, the same call writes the global choice.
	bootStyleThemeLinkSet(c, "ember", "")
	c.Variables.Custom["theme_preset"] = "dark"
	bootStyleStore(c, bootStyleRoll)
	if got := bootStyleSetting(c); got != bootStyleRoll {
		t.Fatalf("global after store = %q, want roll", got)
	}
}

func TestBootStyleThemeLinkValues(t *testing.T) {
	c := testLinkConfig("synthwave")
	for _, tc := range []struct {
		style string
		want  string
		label string
	}{
		{"cinematic", bootStyleCinematic, "Cinematic"},
		{"none", bootStyleNone, "None"},
		{"random", bootStyleRandom, "Surprise me"},
		{"roll,classic", "roll,classic", "Roll + Classic"},
	} {
		bootStyleThemeLinkSet(c, "synthwave", tc.style)
		if got := bootStyleSetting(c); got != tc.want {
			t.Errorf("link %q: bootStyleSetting = %q, want %q", tc.style, got, tc.want)
		}
		if got := bootStyleThemeLinkValue(c); got != tc.label {
			t.Errorf("link %q: value = %q, want %q", tc.style, got, tc.label)
		}
	}

	// A broken linked word is ignored; the global choice stays in force.
	c.Variables.Custom[bootStyleThemeLinkKey] = `{"synthwave":"nonsense"}`
	if got := bootStyleSetting(c); got != bootStyleClassic {
		t.Fatalf("invalid link: bootStyleSetting = %q, want classic", got)
	}
	// Broken JSON reads as no links.
	c.Variables.Custom[bootStyleThemeLinkKey] = `{not json`
	if got := bootStyleLinkedForTheme(c, "synthwave"); got != "" {
		t.Fatalf("broken JSON link = %q, want none", got)
	}
	// A map written directly (hand-edited config) also works.
	c.Variables.Custom[bootStyleThemeLinkKey] = map[string]interface{}{"synthwave": "roll"}
	if got := bootStyleSetting(c); got != bootStyleRoll {
		t.Fatalf("map link: bootStyleSetting = %q, want roll", got)
	}
}

func TestBootStyleThemeLinkOpen(t *testing.T) {
	c := testLinkConfig("synthwave")
	bootStyleThemeLinkOpen(c)
	if got := bootStyleSetting(c); got != bootStyleClassic {
		t.Fatalf("after link open: bootStyleSetting = %q, want classic", got)
	}
	if got := bootStyleLinkedForTheme(c, "synthwave"); got != bootStyleClassic {
		t.Fatalf("link open did not link the current style: got %q", got)
	}
	bootStyleThemeLinkOpen(c)
	if got := bootStyleLinkedForTheme(c, "synthwave"); got != "" {
		t.Fatalf("second open did not unlink: got %q", got)
	}

	// Without a theme preset the action links nothing.
	empty := testLinkConfig("")
	bootStyleThemeLinkOpen(empty)
	if got := bootStyleLinkedForTheme(empty, ""); got != "" {
		t.Fatalf("no-theme link = %q, want none", got)
	}
}
