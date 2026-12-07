package main

// Tests for the Text lab's transformations (textlab.go). The screen is only
// drawing on top of these, so the data rules — key order in JSON, what a word
// boundary is, which line an operation keeps — are pinned here.

import (
	"strings"
	"testing"
	"unicode/utf8"
)

func TestTextLabCount(t *testing.T) {
	cases := []struct {
		text                string
		chars, words, lines int
	}{
		{"", 0, 0, 0},
		{"one", 3, 1, 1},
		{"one two", 7, 2, 1},
		{"one\ntwo", 7, 2, 2},
		{"one\ntwo\n", 8, 2, 2},
		{"one\n\ntwo", 8, 2, 3},
		{"héllo", 5, 1, 1},
	}
	for _, c := range cases {
		got := textLabCount(c.text)
		if got.chars != c.chars || got.words != c.words || got.lines != c.lines {
			t.Errorf("textLabCount(%q) = %+v, want chars %d words %d lines %d",
				c.text, got, c.chars, c.words, c.lines)
		}
	}
}

func TestTextLabWordsSplitCamelAndSeparators(t *testing.T) {
	cases := map[string]string{
		"hello world":       "hello world",
		"fooBar":            "foo bar",
		"HTTPServer":        "http server",
		"hello_world-test":  "hello world test",
		"  spaced  out  ":   "spaced out",
		"don't":             "dont",
		"v2Update":          "v2 update",
		"Pokemon Red (USA)": "pokemon red usa",
		"ünïcode":           "ünïcode",
	}
	for in, want := range cases {
		if got := strings.Join(textLabWords(in), " "); got != want {
			t.Errorf("textLabWords(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestTextLabCaseConversions(t *testing.T) {
	const in = "Hello, fooBar_baz"
	if got := textLabJoinWords(in, "_"); got != "hello_foo_bar_baz" {
		t.Errorf("snake = %q", got)
	}
	if got := textLabJoinWords(in, "-"); got != "hello-foo-bar-baz" {
		t.Errorf("kebab = %q", got)
	}
	if got := textLabCamelCase(in); got != "helloFooBarBaz" {
		t.Errorf("camel = %q", got)
	}
	if got := textLabTitleCase("hello WORLD, don't stop"); got != "Hello World, Don't Stop" {
		t.Errorf("title = %q", got)
	}
	if got := textLabTitleCase("  spaced"); got != "  Spaced" {
		t.Errorf("title with spaces = %q", got)
	}
	if got := textLabJoinWords("", "_"); got != "" {
		t.Errorf("empty snake = %q", got)
	}
}

func TestTextLabJSONKeepsOrderAndNumbers(t *testing.T) {
	in := `{"b": 1, "a": [3, 2, 1], "big": 9007199254740993}`
	pretty, err := textLabJSON(in, true)
	if err != nil {
		t.Fatalf("pretty: %v", err)
	}
	if !strings.Contains(pretty, "\n  \"b\": 1,") || !strings.Contains(pretty, "\n  \"a\": [") {
		t.Errorf("pretty output is not indented: %q", pretty)
	}
	if strings.Index(pretty, `"b"`) > strings.Index(pretty, `"a"`) {
		t.Errorf("key order changed: %q", pretty)
	}
	if !strings.Contains(pretty, "9007199254740993") {
		t.Errorf("a big integer was rounded: %q", pretty)
	}
	compact, err := textLabJSON(pretty, false)
	if err != nil {
		t.Fatalf("compact: %v", err)
	}
	const minified = `{"b":1,"a":[3,2,1],"big":9007199254740993}`
	if compact != minified {
		t.Errorf("minify = %q, want %q", compact, minified)
	}
}

func TestTextLabJSONRejectsGarbage(t *testing.T) {
	for _, in := range []string{"", "   ", "{", "not json", `{"a": 1} trailing`} {
		if out, err := textLabJSON(in, true); err == nil {
			t.Errorf("textLabJSON(%q) = %q without an error", in, out)
		}
	}
	if _, err := textLabJSON(`{"a": 1}`, true); err != nil {
		t.Errorf("valid JSON was refused: %v", err)
	}
}

func TestTextLabLineTidiers(t *testing.T) {
	in := "  beta\nAlpha\nbeta\n\n"
	if got, want := textLabLines(in, textLabSortLines), "  beta\nAlpha\nbeta"; got != want {
		t.Errorf("sort = %q, want %q", got, want)
	}
	if got, want := textLabLines(in, textLabUniqueLines), "  beta\nAlpha\nbeta"; got != want {
		t.Errorf("unique = %q, want %q", got, want)
	}
	if got, want := textLabLines(in, textLabReverseLines), "beta\nAlpha\n  beta"; got != want {
		t.Errorf("reverse = %q, want %q", got, want)
	}
	if got, want := textLabLines(in, textLabTrimLines), "beta\nAlpha\nbeta"; got != want {
		t.Errorf("trim = %q, want %q", got, want)
	}
	if got, want := textLabLines("b\na\nb", textLabUniqueLines), "b\na"; got != want {
		t.Errorf("unique order = %q, want %q", got, want)
	}
	if got := textLabLines("\n\n", textLabSortLines); got != "" {
		t.Errorf("blank block = %q, want empty", got)
	}
	if got, want := textLabLines("b\r\na\r\n", textLabSortLines), "a\nb"; got != want {
		t.Errorf("CRLF sort = %q, want %q", got, want)
	}
	if got, want := textLabLines("  a  \r\n  a  ", textLabTrimLines), "a\na"; got != want {
		t.Errorf("CRLF trim = %q, want %q", got, want)
	}
}

func TestTextLabHashesMatchKnownVectors(t *testing.T) {
	got := textLabHashes("abc")
	if got.sha256 != "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad" {
		t.Errorf("sha256 = %s", got.sha256)
	}
	if got.sha1 != "a9993e364706816aba3e25717850c26c9cd0d89d" {
		t.Errorf("sha1 = %s", got.sha1)
	}
	if got.md5 != "900150983cd24fb0d6963f7d28e17f72" {
		t.Errorf("md5 = %s", got.md5)
	}
	if got.crc32 != "352441c2" {
		t.Errorf("crc32 = %s", got.crc32)
	}
}

// The encoders and decoders are inverses on the texts a config carries, and
// the decoders read the forms a copied value really has. Hex is checked with
// two bytes that are not UTF-8 as well: the screen must say so, not show a
// replacement character and pretend.
func TestTextLabEncodersAndDecoders(t *testing.T) {
	for _, c := range []struct{ text, b64, hex string }{
		{"abc", "YWJj", "616263"},
		{"a b", "YSBi", "612062"},
		{"héllo", "aMOpbGxv", "68c3a96c6c6f"},
	} {
		if got := textLabBase64Encode(c.text); got != c.b64 {
			t.Errorf("Base64(%q) = %q, want %q", c.text, got, c.b64)
		}
		if got := textLabHexEncode(c.text); got != c.hex {
			t.Errorf("hex(%q) = %q, want %q", c.text, got, c.hex)
		}
		if got, err := textLabBase64Decode(c.b64); err != nil || got != c.text {
			t.Errorf("decode(%q) = %q, %v; want %q", c.b64, got, err, c.text)
		}
		if got, err := textLabHexDecode(c.hex); err != nil || got != c.text {
			t.Errorf("hex decode(%q) = %q, %v; want %q", c.hex, got, err, c.text)
		}
	}

	// One value, every form a paste may have: standard, URL-safe, padded or
	// not, and wrapped across lines.
	const subjects = "subjects?"
	for _, in := range []string{"c3ViamVjdHM/", "c3ViamVjdHM_", "c3Viam\r\nVjdHM/"} {
		if got, err := textLabBase64Decode(in); err != nil || got != subjects {
			t.Errorf("Base64 decode(%q) = %q, %v; want %q", in, got, err, subjects)
		}
	}
	for _, in := range []string{"aGVsbG8=", "aGVsbG8"} {
		if got, err := textLabBase64Decode(in); err != nil || got != "hello" {
			t.Errorf("Base64 decode(%q) = %q, %v; want hello", in, got, err)
		}
	}
	// The URL-safe encoder is the alphabet a token needs, and the decoder
	// reads it back (the loop above covers the padded and wrapped forms).
	if got := textLabBase64URLEncode(subjects); got != "c3ViamVjdHM_" {
		t.Errorf("URL-safe Base64(%q) = %q, want c3ViamVjdHM_", subjects, got)
	}

	for _, in := range []string{"48656c6c6f", "48 65 6c 6c 6f", "0x48656c6c6f", "0X48656C6C6F"} {
		if got, err := textLabHexDecode(in); err != nil || got != "Hello" {
			t.Errorf("hex decode(%q) = %q, %v; want Hello", in, got, err)
		}
	}

	// URL encoding is the query-string one (+ for a space), and a percent
	// that runs out of digits is an error, not something to pass through.
	const query = "a b&c=d/é?"
	const escaped = "a+b%26c%3Dd%2F%C3%A9%3F"
	if got := textLabURLEncode(query); got != escaped {
		t.Errorf("URL encode(%q) = %q, want %q", query, got, escaped)
	}
	if got, err := textLabURLDecode(escaped); err != nil || got != query {
		t.Errorf("URL decode(%q) = %q, %v; want %q", escaped, got, err, query)
	}

	// HTML escapes the five markup characters and reads named and numeric
	// entities back.
	const markup = `<b>"x" & 'y'</b>`
	const entities = "&lt;b&gt;&#34;x&#34; &amp; &#39;y&#39;&lt;/b&gt;"
	if got := textLabHTMLEscape(markup); got != entities {
		t.Errorf("HTML escape(%q) = %q, want %q", markup, got, entities)
	}
	if got := textLabHTMLUnescape(entities); got != markup {
		t.Errorf("HTML unescape(%q) = %q, want %q", entities, got, markup)
	}
	if got := textLabHTMLUnescape("&lt;b&gt; &amp; &#39;"); got != "<b> & '" {
		t.Errorf("HTML unescape of named entities = %q", got)
	}
}

// A decoder says what is wrong, and refuses binary instead of mangling it.
func TestTextLabDecodersRejectWhatIsNotText(t *testing.T) {
	bad := []struct {
		name  string
		fn    func(string) (string, error)
		input string
		want  string
	}{
		{"Base64 alphabet", textLabBase64Decode, "not base64!", "not valid Base64"},
		{"Base64 length", textLabBase64Decode, "a", "not valid Base64"},
		{"Base64 padding", textLabBase64Decode, "aGVsbG8==", "not valid Base64"},
		{"Base64 binary", textLabBase64Decode, "//4=", "2 bytes of binary"},
		{"Base64 NUL", textLabBase64Decode, "AA==", "NUL"},
		{"hex digits", textLabHexDecode, "zz", "not valid hex"},
		{"hex pair", textLabHexDecode, "486", "pairs of digits"},
		{"hex binary", textLabHexDecode, "fffe", "2 bytes of binary"},
		{"hex NUL", textLabHexDecode, "00", "NUL"},
		{"URL percent", textLabURLDecode, "%zz", "two hex digits"},
		{"URL binary", textLabURLDecode, "%FF", "1 byte of binary"},
		{"URL NUL", textLabURLDecode, "%00", "NUL"},
	}
	for _, c := range bad {
		got, err := c.fn(c.input)
		if err == nil {
			t.Errorf("%s: %q decoded to %q, want an error", c.name, c.input, got)
			continue
		}
		if !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: error %q does not mention %q", c.name, err, c.want)
		}
	}
}

func TestTextLabUUIDShape(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 200; i++ {
		id, err := textLabUUID()
		if err != nil {
			t.Fatalf("uuid: %v", err)
		}
		if len(id) != 36 || id[8] != '-' || id[13] != '-' || id[18] != '-' || id[23] != '-' {
			t.Fatalf("uuid %q is not 8-4-4-4-12", id)
		}
		if id[14] != '4' {
			t.Fatalf("uuid %q is not version 4", id)
		}
		switch id[19] {
		case '8', '9', 'a', 'b':
		default:
			t.Fatalf("uuid %q has no RFC 4122 variant", id)
		}
		if seen[id] {
			t.Fatalf("uuid %q repeated", id)
		}
		seen[id] = true
	}
}

func TestTextLabPasswordRules(t *testing.T) {
	for _, n := range []int{-5, 0, 12, 20, 48, 200} {
		pw, err := textLabPassword(n)
		if err != nil {
			t.Fatalf("password(%d): %v", n, err)
		}
		want := n
		if want < textLabPasswordMin {
			want = textLabPasswordMin
		}
		if want > textLabPasswordMax {
			want = textLabPasswordMax
		}
		if utf8.RuneCountInString(pw) != want {
			t.Errorf("password(%d) is %d characters, want %d", n, utf8.RuneCountInString(pw), want)
		}
		if !strings.ContainsAny(pw, textLabLowerChars) || !strings.ContainsAny(pw, textLabUpperChars) ||
			!strings.ContainsAny(pw, textLabDigitChars) || !strings.ContainsAny(pw, textLabSymbolChars) {
			t.Errorf("password(%d) missed a character class: %q", n, pw)
		}
		for _, r := range pw {
			if strings.ContainsRune("lIO01 ", r) {
				t.Errorf("password(%d) contains the look-alike %q: %q", n, r, pw)
			}
		}
	}
	seen := map[string]bool{}
	for i := 0; i < 100; i++ {
		pw, err := textLabPassword(20)
		if err != nil {
			t.Fatal(err)
		}
		if seen[pw] {
			t.Fatalf("password repeated: %q", pw)
		}
		seen[pw] = true
	}
}

func TestTextLabPromptCanKeepSpaces(t *testing.T) {
	if got := osPromptSubmitText("  a  ", true); got != "  a  " {
		t.Errorf("exact prompt changed the text to %q", got)
	}
	if got := osPromptSubmitText("  a  ", false); got != "a" {
		t.Errorf("ordinary prompt kept %q, want the trimmed text", got)
	}
}

func TestTextLabSetTextCapsInOnePlace(t *testing.T) {
	defer textLabSetText("")
	long := strings.Repeat("é", textLabMaxRunes+10)
	if !textLabSetText(long) {
		t.Fatal("the setter did not report the 4,000 cut")
	}
	if got := utf8.RuneCountInString(textLabUI.text); got != textLabMaxRunes {
		t.Fatalf("stored %d characters, want the %d cap", got, textLabMaxRunes)
	}
	if _, cut := textLabTextCut("short"); cut {
		t.Fatal("a short text was reported as cut")
	}
}

func TestTextLabWhitespaceIsText(t *testing.T) {
	defer textLabSetText("")
	textLabSetText("  ")
	s := textLabCurrent()
	if s.empty || s.counts.chars != 2 || s.counts.lines != 1 {
		t.Fatalf("two spaces = %+v, want a non-empty two-character text", s)
	}
	if got := textLabHashes("  ").sha256; got != "6c179f21e6f62b629055d8ab40f454ed02e48b68563913473b857d3638e23b28" {
		t.Errorf("sha256 of two spaces = %s", got)
	}
}

func TestTextLabSummaryFollowsTheText(t *testing.T) {
	defer textLabSetText("")
	textLabSetText("one two")
	s := textLabCurrent()
	if s.counts.chars != 7 || s.counts.words != 2 || s.preview != "one two" || s.status != "7 chars" {
		t.Fatalf("summary of two words = %+v", s)
	}
	textLabSetText("first\nsecond")
	s = textLabCurrent()
	if s.counts.lines != 2 || s.preview != "first" || s.counts.chars != 12 {
		t.Fatalf("summary after the text changed = %+v", s)
	}
	textLabSetText("")
	s = textLabCurrent()
	if s.counts.chars != 0 || s.status != "" || !strings.HasPrefix(s.preview, "No text yet") {
		t.Fatalf("summary of empty text = %+v", s)
	}
}

func TestTextLabTilesAreWired(t *testing.T) {
	if !osAppsIsApp(textLabSceneName) {
		t.Fatal("Text lab is not an app, so the hub, Start and the Apps list would skip it")
	}
	if got := osAppsDisplayName(textLabSceneName); got != "Text lab" {
		t.Fatalf("display name = %q", got)
	}
	defer textLabSetText("")
	textLabSetText("one\ntwo")
	var textTile, convertTile *toolsHubTile
	tiles := osAppsHubTiles(func(string) bool { return true })
	for i := range tiles {
		switch tiles[i].id {
		case osAppsTilePrefix + textLabSceneName:
			textTile = &tiles[i]
		case "unitconv":
			convertTile = &tiles[i]
		}
	}
	if textTile == nil {
		t.Fatal("the Everyday apps section has no Text lab tile")
	}
	if textTile.label != "Text lab" || textTile.value != "7 characters · 2 lines" {
		t.Fatalf("Text lab tile = %+v", *textTile)
	}
	if convertTile == nil {
		t.Fatal("the Everyday apps section has no Convert tile")
	}
	if convertTile.label != "Convert" || convertTile.value == "" {
		t.Fatalf("Convert tile = %+v", *convertTile)
	}
}

func TestUnitConvertTileValueHidesErrors(t *testing.T) {
	old := unitResult
	defer func() { unitResult = old }()
	unitResult = ""
	if got := unitConvertTileValue(); strings.HasPrefix(got, "Last:") {
		t.Errorf("empty result shows %q", got)
	}
	for _, errText := range []string{"Error", "Invalid number"} {
		unitResult = errText
		if got := unitConvertTileValue(); strings.HasPrefix(got, "Last:") {
			t.Errorf("error %q shows as the last result: %q", errText, got)
		}
	}
	unitResult = "12.50 °C"
	if got := unitConvertTileValue(); got != "Last: 12.50 °C" {
		t.Errorf("successful result = %q", got)
	}
}

func TestTextLabCatalogIsRunnable(t *testing.T) {
	seen := map[string]bool{}
	generators := 0
	for _, op := range textLabOpList {
		if op.id == "" || op.title == "" || op.section == "" || op.sectionIcon == "" || op.icon == "" {
			t.Errorf("incomplete op: %+v", op)
			continue
		}
		if seen[op.id] {
			t.Errorf("duplicate op id %q", op.id)
		}
		seen[op.id] = true
		if op.kind == textLabGenerates {
			generators++
		}
		if op.run == nil {
			t.Errorf("%s has no run function", op.id)
			continue
		}
		// A decoder needs a sample it can read; everything else runs on the
		// same JSON line, which is what a user's first row usually has.
		text := `{"a": 1}`
		switch op.id {
		case "b64-decode":
			text = "YWJj"
		case "url-decode":
			text = "a%20b"
		case "hex-decode":
			text = "4869"
		case "html-unescape":
			text = "&lt;b&gt;"
		}
		if _, err := op.run(text, textLabOptions{PasswordLen: 20}); err != nil {
			t.Errorf("%s failed on sample text: %v", op.id, err)
		}
	}
	if generators < 2 {
		t.Errorf("only %d generators", generators)
	}
	if _, ok := textLabFindOp("password"); !ok {
		t.Error("password op is missing")
	}
}
