package main

// Tests for the Text lab screen, not just its pure transformations: every test
// here enters through the same functions a key press uses (textLabAction) and
// reads the sheet the screen actually built. Rendering is the only part left
// out (a test binary has no window); the scene dump covers that separately.

import (
	"crypto/md5"
	"crypto/sha1"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"hash/crc32"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

// textLabSession is one test's config, clipboard and captured copies.
type textLabSession struct {
	t      *testing.T
	cfg    *Config
	pasted string
	copied []string
}

// newTextLabSession makes the Text lab the current scene and stubs the system
// clipboard, which is the one dependency a headless run cannot have.
func newTextLabSession(t *testing.T) *textLabSession {
	t.Helper()
	oldApp, oldScene := appConfig, currentSceneIndex
	oldGet, oldSet := clipboardGetText, clipboardSetText
	oldHistory := append([]clipEntry(nil), clipHistory...)
	s := &textLabSession{t: t, cfg: &Config{Scenes: []SceneConfig{{Name: textLabSceneName}}}}
	appConfig, currentSceneIndex = s.cfg, 0
	clipboardGetText = func() (string, error) { return s.pasted, nil }
	clipboardSetText = func(text string) error {
		s.copied = append(s.copied, text)
		s.pasted = text // the next Paste reads what was last copied, as a clipboard does
		return nil
	}
	tbxCloseSheet()
	textLabUI.nav = tbxNav{}
	textLabUI.passwordLen = 20
	textLabUI.passwordSub = ""
	textLabUI.passwordSubFor = 0
	textLabSetText("")
	clearToastAfterTest(t)
	t.Cleanup(func() {
		tbxCloseSheet()
		textLabSetText("")
		textLabUI.nav = tbxNav{}
		appConfig, currentSceneIndex = oldApp, oldScene
		clipboardGetText, clipboardSetText = oldGet, oldSet
		clipHistory = oldHistory
	})
	return s
}

// press sends the same action a key or pad press sends.
func (s *textLabSession) press(act tbxAction) {
	s.t.Helper()
	if !textLabAction(s.cfg, act) {
		s.t.Fatalf("Text lab did not handle %v", act)
	}
}

// pasteIntoEmpty sends Y with a stubbed clipboard and asserts the quick path
// (no confirmation for an empty screen).
func (s *textLabSession) pasteIntoEmpty(text string) {
	s.t.Helper()
	textLabSetText("")
	s.pasted = text
	textLabUI.nav.focus = "input"
	s.press(tbxActY)
	if tbxSheetVisible(s.cfg) {
		s.t.Fatalf("an empty screen asked before pasting: %+v", tbxSheet.spec)
	}
	want, _ := textLabTextCut(text)
	if textLabUI.text != want {
		s.t.Fatalf("pasted %d characters, want %d", utf8.RuneCountInString(textLabUI.text), utf8.RuneCountInString(want))
	}
}

// activate presses A on a row (or the input card).
func (s *textLabSession) activate(id string) {
	s.t.Helper()
	textLabUI.nav.focus = id
	s.press(tbxActConfirm)
}

// button presses a button of the open sheet by its label.
func (s *textLabSession) button(label string) {
	s.t.Helper()
	if !tbxSheetVisible(s.cfg) {
		s.t.Fatalf("no sheet is open for the %q button", label)
	}
	for i, b := range tbxSheet.spec.buttons {
		if b.label == label {
			tbxSheetActivate(i)
			return
		}
	}
	s.t.Fatalf("sheet %q has no %q button (buttons: %v)", tbxSheet.spec.title, label, textLabSheetLabels())
}

func textLabSheetLabels() []string {
	labels := make([]string, 0, len(tbxSheet.spec.buttons))
	for _, b := range tbxSheet.spec.buttons {
		labels = append(labels, b.label)
	}
	return labels
}

// sheet returns the open sheet and fails when there is none.
func (s *textLabSession) sheet() tbxSheetSpec {
	s.t.Helper()
	if !tbxSheetVisible(s.cfg) {
		s.t.Fatal("expected a sheet, none is open")
	}
	return tbxSheet.spec
}

// closeSheet backs out of the open sheet, the way B does.
func (s *textLabSession) closeSheet() {
	s.t.Helper()
	if tbxSheetVisible(s.cfg) {
		tbxSheetAction(tbxActBack)
	}
}

func (s *textLabSession) toast() string {
	currentToastMu.Lock()
	defer currentToastMu.Unlock()
	return currentToast.Message
}

func TestTextLabPastesMultiLineAndReadsItBack(t *testing.T) {
	s := newTextLabSession(t)
	const text = "first line\nsecond line"
	s.pasteIntoEmpty(text)

	summary := textLabCurrent()
	if summary.counts.lines != 2 || summary.preview != "first line" || summary.empty {
		t.Fatalf("card summary = %+v", summary)
	}

	s.activate("input")
	spec := s.sheet()
	if spec.title != "Your text" || !spec.plain || !spec.tall || spec.body != text {
		t.Fatalf("read sheet = title %q plain %v tall %v body %q", spec.title, spec.plain, spec.tall, spec.body)
	}
	if got := strings.Join(textLabSheetLabels(), ","); got != "Keep,Paste,Clear" {
		t.Fatalf("read sheet buttons = %s", got)
	}
	s.button("Keep")
	if textLabUI.text != text {
		t.Fatalf("Keep changed the text to %q", textLabUI.text)
	}

	s.activate("input")
	s.button("Clear")
	if textLabUI.text != "" {
		t.Fatalf("the read sheet's Clear left %q", textLabUI.text)
	}

	// The read sheet's own Paste is a second way to replace what is there.
	// Put the multi-line text back first, because the sheet only opens for a
	// text a one-line field cannot hold.
	s.pasteIntoEmpty(text)
	s.activate("input")
	if err := clipboardSetText("replacement text"); err != nil {
		t.Fatalf("clipboard: %v", err)
	}
	s.button("Paste")
	if textLabUI.text != "replacement text" {
		t.Fatalf("the read sheet's Paste left %q", textLabUI.text)
	}

	// The paste left one line, so A would open the keyboard, not the read
	// sheet; X is the clear path that still asks.
	s.press(tbxActX)
	s.button("Clear")
	if textLabUI.text != "" {
		t.Fatalf("Clear left %q", textLabUI.text)
	}
}

func TestTextLabReplaceAndClearAskFirst(t *testing.T) {
	s := newTextLabSession(t)
	s.pasteIntoEmpty("old")

	s.pasted = "new"
	s.press(tbxActY)
	spec := s.sheet()
	if spec.title != "Replace the text?" {
		t.Fatalf("replace sheet title = %q", spec.title)
	}
	s.button("Keep")
	if textLabUI.text != "old" {
		t.Fatalf("Keep replaced the text with %q", textLabUI.text)
	}

	s.press(tbxActY)
	s.button("Paste")
	if textLabUI.text != "new" {
		t.Fatalf("Paste left %q", textLabUI.text)
	}

	s.press(tbxActX)
	spec = s.sheet()
	if spec.title != "Clear the text?" {
		t.Fatalf("clear sheet title = %q", spec.title)
	}
	s.button("Cancel")
	if textLabUI.text != "new" {
		t.Fatalf("Cancel cleared the text")
	}

	s.press(tbxActX)
	s.button("Clear")
	if textLabUI.text != "" {
		t.Fatalf("Clear left %q", textLabUI.text)
	}
}

func TestTextLabFormatCaseTidyAndUseAsInput(t *testing.T) {
	s := newTextLabSession(t)
	const compact = `{"b": 1, "a": 2}`
	textLabSetText(compact)
	s.activate("op:json-pretty")
	spec := s.sheet()
	if !spec.plain || !strings.Contains(spec.body, "\n  \"b\": 1") {
		t.Fatalf("pretty sheet = plain %v body %q", spec.plain, spec.body)
	}
	s.button("Use as input")
	if textLabUI.text != spec.body {
		t.Fatalf("Use as input stored %q, want the sheet's %q", textLabUI.text, spec.body)
	}

	textLabSetText("HTTPServer fooBar")
	s.activate("op:snake")
	spec = s.sheet()
	if spec.body != "http_server_foo_bar" {
		t.Fatalf("snake = %q", spec.body)
	}
	s.button("Copy")
	if got := s.copied[len(s.copied)-1]; got != "http_server_foo_bar" {
		t.Fatalf("Copy put %q on the clipboard", got)
	}

	textLabSetText("b\na\nb")
	s.activate("op:unique-lines")
	if spec = s.sheet(); spec.body != "b\na" {
		t.Fatalf("unique = %q", spec.body)
	}
	s.closeSheet()

	textLabSetText("b\r\na\r\n")
	s.activate("op:sort-lines")
	if spec = s.sheet(); spec.body != "a\nb" {
		t.Fatalf("CRLF sort = %q", spec.body)
	}
	if textLabUI.text != "b\r\na\r\n" {
		t.Fatalf("the stored text lost its CRLF: %q", textLabUI.text)
	}
	s.closeSheet()
}

// Every row of the screen, not only the one used above, opens the same sheet
// with that operation's result and can put it on the clipboard. The pure test
// runs the catalog; this one runs the row press and the button a controller
// would use.
func TestTextLabEveryOperationOpensAndCopies(t *testing.T) {
	cases := []struct {
		id, input, title, body string
	}{
		{"op:json-min", `{ "a": 1 }`, "JSON, one line", `{"a":1}`},
		{"op:json-pretty", `{"a":1}`, "JSON, pretty", "{\n  \"a\": 1\n}"},
		{"op:upper", "abc", "UPPER CASE", "ABC"},
		{"op:lower", "ABC", "lower case", "abc"},
		{"op:title", "hello world", "Title Case", "Hello World"},
		{"op:kebab", "Hello World", "kebab-case", "hello-world"},
		{"op:snake", "Hello World", "snake_case", "hello_world"},
		{"op:sort-lines", "b\na", "Sort lines", "a\nb"},
		{"op:unique-lines", "a\na", "Remove duplicate lines", "a"},
		{"op:camel", "hello world", "camelCase", "helloWorld"},
		{"op:reverse-lines", "a\nb", "Reverse the line order", "b\na"},
		{"op:trim-lines", " a \n b ", "Trim every line", "a\nb"},
		{"op:b64-encode", "abc", "Base64 encode", "YWJj"},
		{"op:b64-url", "subjects?", "Base64 URL-safe", "c3ViamVjdHM_"},
		{"op:b64-decode", "YWJj", "Base64 decode", "abc"},
		{"op:url-encode", "a b", "URL encode", "a+b"},
		{"op:url-decode", "a+b", "URL decode", "a b"},
		{"op:hex-encode", "Hi", "Hex encode", "4869"},
		{"op:hex-decode", "4869", "Hex decode", "Hi"},
		{"op:html-escape", "<b>", "HTML escape", "&lt;b&gt;"},
		{"op:html-unescape", "&lt;b&gt;", "HTML unescape", "<b>"},
	}
	s := newTextLabSession(t)
	for _, c := range cases {
		textLabSetText(c.input)
		s.activate(c.id)
		spec := s.sheet()
		if spec.title != c.title || spec.body != c.body || !spec.plain {
			t.Fatalf("%s: sheet = %q, plain %v, body %q; want %q, body %q", c.id, spec.title, spec.plain, spec.body, c.title, c.body)
		}
		s.button("Copy")
		if got := s.copied[len(s.copied)-1]; got != c.body {
			t.Fatalf("%s: Copy = %q, want %q", c.id, got, c.body)
		}
		s.closeSheet()
	}
}

// An encoded result can be longer than the text cap. The sheet shows and
// copies all of it, but offers no Use as input: that path cuts at 4,000, and a
// cut Base64 string is still valid Base64 for different bytes.
func TestTextLabOverCapResultKeepsItsCopyButLosesUseAsInput(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText(strings.Repeat("x", 3100))
	s.activate("op:b64-encode")
	spec := s.sheet()
	if n := utf8.RuneCountInString(spec.body); n <= textLabMaxRunes {
		t.Fatalf("the result is %d characters, want more than the %d cap", n, textLabMaxRunes)
	}
	if !strings.Contains(spec.subtitle, "not usable as input") {
		t.Fatalf("subtitle = %q, want it to explain the cap", spec.subtitle)
	}
	for _, b := range spec.buttons {
		if b.label == "Use as input" {
			t.Fatal("the sheet offers Use as input for a result that would be cut")
		}
	}
	s.button("Copy")
	if got := s.copied[len(s.copied)-1]; got != spec.body {
		t.Fatalf("Copy = %d characters, want the whole %d-character result", len(got), len(spec.body))
	}
	s.closeSheet()

	// How far over the cap a row goes must not matter: escaping every `<` of a
	// full text is the widest result the screen can make.
	textLabSetText(strings.Repeat("<", textLabMaxRunes))
	s.activate("op:html-escape")
	spec = s.sheet()
	if n := utf8.RuneCountInString(spec.body); n <= textLabMaxRunes {
		t.Fatalf("the escaped result is %d characters, want more than the %d cap", n, textLabMaxRunes)
	}
	for _, b := range spec.buttons {
		if b.label == "Use as input" {
			t.Fatal("the escape sheet offers Use as input for an over-cap result")
		}
	}
	s.button("Copy")
	if got := s.copied[len(s.copied)-1]; got != spec.body {
		t.Fatalf("escaped Copy = %d characters, want the whole %d-character result", len(got), len(spec.body))
	}
}

// Exactly at the cap is still usable: the sheet keeps Use as input and the
// text lands whole, with no cut notice. This is the boundary the over-cap
// guard must not cross.
func TestTextLabResultAtTheCapIsStillUsable(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText(strings.Repeat("x", 3000)) // Base64 is 4,000 characters, no padding
	s.activate("op:b64-encode")
	spec := s.sheet()
	if n := utf8.RuneCountInString(spec.body); n != textLabMaxRunes {
		t.Fatalf("the result is %d characters, want exactly the %d cap", n, textLabMaxRunes)
	}
	if strings.Contains(spec.subtitle, "not usable") {
		t.Fatalf("subtitle = %q, want no cap warning at the limit", spec.subtitle)
	}
	s.button("Use as input")
	if textLabUI.text != spec.body {
		t.Fatalf("Use as input stored %d characters, want the %d-character result",
			utf8.RuneCountInString(textLabUI.text), utf8.RuneCountInString(spec.body))
	}
	if textLabUI.notice != "" {
		t.Fatalf("notice = %q, want no cut notice at the limit", textLabUI.notice)
	}
}

// A value the decoder cannot read is a warning toast, not a result sheet with
// a half-decoded body.
func TestTextLabDecodeErrorsAreWarnings(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText("not base64!")
	s.activate("op:b64-decode")
	if tbxSheetVisible(s.cfg) {
		t.Fatal("an invalid Base64 value opened a result sheet")
	}
	if msg := s.toast(); !strings.Contains(msg, "Base64") {
		t.Fatalf("toast = %q, want it to name Base64", msg)
	}
}

func TestTextLabHashSheetsAndCopyPaths(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText("abc")
	s.activate("op:hash")
	spec := s.sheet()
	if spec.plain {
		t.Fatal("the hash sheet needs its headings, but its body is plain")
	}
	const shaABC = "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad"
	if !strings.Contains(spec.body, shaABC) {
		t.Fatalf("hash sheet body = %q", spec.body)
	}
	s.button("Copy SHA-256")
	if got := s.copied[len(s.copied)-1]; got != shaABC {
		t.Fatalf("Copy SHA-256 = %q", got)
	}

	textLabSetText("  ")
	s.activate("op:hash")
	spec = s.sheet()
	const shaSpaces = "6c179f21e6f62b629055d8ab40f454ed02e48b68563913473b857d3638e23b28"
	if !strings.Contains(spec.body, shaSpaces) {
		t.Fatalf("whitespace hash sheet = %q", spec.body)
	}
	s.button("Copy all")
	spaces := []byte("  ")
	wantAll := fmt.Sprintf("SHA-256: %x\nSHA-1: %x\nMD5: %x\nCRC32: %08x",
		sha256.Sum256(spaces), sha1.Sum(spaces), md5.Sum(spaces), crc32.ChecksumIEEE(spaces))
	if got := s.copied[len(s.copied)-1]; got != wantAll {
		t.Fatalf("Copy all = %q, want %q", got, wantAll)
	}

	const crlf = "b\r\na\r\n"
	sum := sha256.Sum256([]byte(crlf))
	textLabSetText(crlf)
	s.activate("op:hash")
	spec = s.sheet()
	if !strings.Contains(spec.body, hex.EncodeToString(sum[:])) {
		t.Fatalf("the hash normalized CRLF: body %q", spec.body)
	}
	s.closeSheet()
}

func TestTextLabGeneratesUUIDAndPassword(t *testing.T) {
	s := newTextLabSession(t)
	s.activate("op:uuid")
	spec := s.sheet()
	if len(spec.body) != 36 || spec.body[14] != '4' || !spec.plain {
		t.Fatalf("UUID sheet = plain %v body %q", spec.plain, spec.body)
	}
	s.button("Copy")
	if got := s.copied[len(s.copied)-1]; got != spec.body {
		t.Fatalf("UUID copy = %q, want %q", got, spec.body)
	}

	textLabUI.nav.focus = "op:password"
	s.press(tbxActRight)
	s.press(tbxActRight)
	if textLabUI.passwordLen != 28 {
		t.Fatalf("password length = %d, want 28", textLabUI.passwordLen)
	}
	s.activate("op:password")
	spec = s.sheet()
	pw := spec.body
	if utf8.RuneCountInString(pw) != 28 || !spec.plain {
		t.Fatalf("password sheet = plain %v body %q", spec.plain, pw)
	}
	for _, class := range textLabPasswordClasses {
		if !strings.ContainsAny(pw, class) {
			t.Fatalf("password %q missed a class", pw)
		}
	}
	s.button("New")
	if !tbxSheetVisible(s.cfg) {
		t.Fatal("New did not open a second password")
	}
	if second := tbxSheet.spec.body; second == pw {
		t.Fatalf("New repeated the password %q", pw)
	}
	s.closeSheet()
}

func TestTextLabWhitespaceOnlyIsText(t *testing.T) {
	s := newTextLabSession(t)
	s.pasteIntoEmpty("  ")
	if s := textLabCurrent(); s.empty || s.counts.chars != 2 {
		t.Fatalf("whitespace summary = %+v", s)
	}
	s.activate("op:hash")
	spec := s.sheet()
	if !strings.Contains(spec.body, "6c179f21e6f62b629055d8ab40f454ed02e48b68563913473b857d3638e23b28") {
		t.Fatalf("whitespace hash = %q", spec.body)
	}
	s.button("Copy SHA-256")
	if got := s.copied[len(s.copied)-1]; got != "6c179f21e6f62b629055d8ab40f454ed02e48b68563913473b857d3638e23b28" {
		t.Fatalf("copied %q", got)
	}
}

func TestTextLabOverCapPasteSaysSo(t *testing.T) {
	s := newTextLabSession(t)
	s.pasteIntoEmpty(strings.Repeat("é", textLabMaxRunes+5))
	if got := utf8.RuneCountInString(textLabUI.text); got != textLabMaxRunes {
		t.Fatalf("stored %d characters, want the %d cap", got, textLabMaxRunes)
	}
	if !utf8.ValidString(textLabUI.text) {
		t.Fatal("the cut split a rune")
	}
	want := strings.Repeat("é", textLabMaxRunes)
	if textLabUI.text != want {
		t.Fatalf("stored %q, want the first %d characters", textLabUI.text, textLabMaxRunes)
	}
	if !strings.Contains(textLabCurrent().line, "Pasted, cut to 4,000 characters") {
		t.Fatalf("the card does not say it was cut: %q", textLabCurrent().line)
	}
	if !strings.Contains(s.toast(), "cut to 4,000 characters") {
		t.Fatalf("toast = %q", s.toast())
	}

	textLabSetText("plain")
	if strings.Contains(textLabCurrent().line, "cut to 4,000") {
		t.Fatalf("the cap notice survived a new text: %q", textLabCurrent().line)
	}
}

func TestTextLabResultIsShownLiterally(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText("## HEADING\n• bullet")
	s.activate("op:lower")
	spec := s.sheet()
	if !spec.plain {
		t.Fatal("a transformed text was shown with the sheet's markup")
	}
	if spec.body != "## heading\n• bullet" {
		t.Fatalf("literal result = %q", spec.body)
	}
	s.closeSheet()

	textLabSetText("abc")
	s.activate("op:hash")
	if s.sheet().plain {
		t.Fatal("the hash sheet's own headings were turned off")
	}
	s.closeSheet()
}

// A on a one-line text opens the app's own keyboard prompt, not the read
// sheet, and Done hands the field back exactly: the spaces are part of what a
// hash or a format would be computed over. osPromptTake/osPromptRun are the
// two calls vkeyboard.go makes when Done is pressed.
func TestTextLabSingleLineOpensTheExactPrompt(t *testing.T) {
	s := newTextLabSession(t)
	textLabSetText("  keep me  ")
	s.activate("input")
	defer func() {
		osPrompt.submit = nil
		virtualKeyboardActive = false
		sdl.StopTextInput()
	}()
	if !virtualKeyboardActive {
		t.Fatal("A did not open the keyboard")
	}
	if osPrompt.title != "TEXT" || !osPrompt.keepSpaces || osPrompt.max != textLabMaxRunes {
		t.Fatalf("prompt = title %q keepSpaces %v max %d", osPrompt.title, osPrompt.keepSpaces, osPrompt.max)
	}
	if osPrompt.buffer != "  keep me  " {
		t.Fatalf("prompt seed = %q", osPrompt.buffer)
	}
	submit := osPromptTake()
	if submit == nil {
		t.Fatal("the prompt has no callback")
	}
	osPromptRun(submit, "  changed text  ")
	if textLabUI.text != "  changed text  " {
		t.Fatalf("Done stored %q", textLabUI.text)
	}
	if textLabUI.nav.focus != "input" {
		t.Fatalf("Done left focus on %q", textLabUI.nav.focus)
	}
}

func TestUnitConvertTileUsesRealConversion(t *testing.T) {
	oldCategory, oldFrom, oldTo, oldInput, oldResult := unitCategory, unitFrom, unitTo, unitInputValue, unitResult
	defer func() {
		unitCategory, unitFrom, unitTo, unitInputValue, unitResult = oldCategory, oldFrom, oldTo, oldInput, oldResult
	}()
	enter := func() {
		handleUnitInput(&sdl.KeyboardEvent{
			Type:   sdl.KEYDOWN,
			Keysym: sdl.Keysym{Sym: sdl.K_RETURN},
		}, &Config{})
	}
	unitPickCategory("length")
	unitFrom, unitTo, unitInputValue = "km", "m", "1"
	enter()
	if unitResult != "1000" {
		t.Fatalf("1 km in m = %q", unitResult)
	}
	if got := unitConvertTileValue(); got != "Last: 1000" {
		t.Fatalf("tile after a conversion = %q", got)
	}

	unitInputValue = "not a number"
	enter()
	if unitResult != "Invalid number" {
		t.Fatalf("bad input result = %q", unitResult)
	}
	if got := unitConvertTileValue(); got != "Length, weight, temperature and more" {
		t.Fatalf("tile after a bad number = %q", got)
	}

	unitFrom, unitTo, unitInputValue = "km", "zzz", "1"
	enter()
	if unitResult != "Error" {
		t.Fatalf("unknown unit result = %q", unitResult)
	}
	if got := unitConvertTileValue(); got != "Length, weight, temperature and more" {
		t.Fatalf("tile after an unknown unit = %q", got)
	}
	// Convert must survive a config that has no other Everyday app.
	only := osAppsHubTiles(func(scene string) bool { return scene == "UnitConverter" })
	if len(only) != 1 || only[0].id != "unitconv" {
		t.Fatalf("Convert without Stopwatch = %+v", only)
	}
	hub := osAppsHubTiles(func(string) bool { return true })
	labels := make([]string, 0, len(hub))
	for _, tile := range hub {
		labels = append(labels, tile.label)
	}
	calc, conv := -1, -1
	for i, label := range labels {
		switch label {
		case "Calculator":
			calc = i
		case "Convert":
			conv = i
		}
	}
	if calc < 0 || conv < 0 || conv != calc+1 {
		t.Fatalf("Convert is not beside Calculator: %v", labels)
	}
}
