package main

// vkphysical.go — the physical keyboard's language switch and layout mapping.
//
// The on-screen keyboard's languages (vklayouts.go) are shared with a real
// keyboard: Ctrl+Shift cycles the same list, and a physical key types the
// active layout's character by its place on a US QWERTY keyboard. The mapping
// goes through SDL scancodes, the physical key positions, so it works whatever
// layout the operating system has selected: a Russian layout turns the F key
// into а, and switching back to English turns it into f again. A layout with
// Compose (Japanese romaji, Chinese pinyin) leaves the letters to the input
// method (vkime.go).

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

// vkPhysRowKeys are the physical key positions of each letter row in US
// QWERTY order. A layout's Rows are zipped onto them: its first row's first
// key sits where Q is, and so on. Extra layout keys land on the punctuation
// keys at the row's end (ü on [, ö on ;, ...), matching the standard
// keyboards; Physical overrides what the phone rows cannot express.
var vkPhysRowKeys = [3][]string{
	{"q", "w", "e", "r", "t", "y", "u", "i", "o", "p", "[", "]", "\\"},
	{"a", "s", "d", "f", "g", "h", "j", "k", "l", ";", "'"},
	{"z", "x", "c", "v", "b", "n", "m", ",", ".", "/"},
}

// vkPhysKeyForScancode names a printable physical key by its US QWERTY
// character, or returns false for a key that types no character.
func vkPhysKeyForScancode(sc sdl.Scancode) (string, bool) {
	if sc >= sdl.SCANCODE_A && sc <= sdl.SCANCODE_Z {
		return string(rune('a' + (sc - sdl.SCANCODE_A))), true
	}
	if sc >= sdl.SCANCODE_1 && sc <= sdl.SCANCODE_0 {
		return string("1234567890"[sc-sdl.SCANCODE_1]), true
	}
	switch sc {
	case sdl.SCANCODE_MINUS:
		return "-", true
	case sdl.SCANCODE_EQUALS:
		return "=", true
	case sdl.SCANCODE_LEFTBRACKET:
		return "[", true
	case sdl.SCANCODE_RIGHTBRACKET:
		return "]", true
	case sdl.SCANCODE_BACKSLASH, sdl.SCANCODE_NONUSHASH, sdl.SCANCODE_NONUSBACKSLASH:
		return "\\", true
	case sdl.SCANCODE_SEMICOLON:
		return ";", true
	case sdl.SCANCODE_APOSTROPHE:
		return "'", true
	case sdl.SCANCODE_GRAVE:
		return "`", true
	case sdl.SCANCODE_COMMA:
		return ",", true
	case sdl.SCANCODE_PERIOD:
		return ".", true
	case sdl.SCANCODE_SLASH:
		return "/", true
	}
	return "", false
}

// vkPhysShiftedKey is the US Shift form of a canonical key, used when a key
// from another layout's punctuation row falls back to the US layout.
func vkPhysShiftedKey(key string) string {
	switch key {
	case "-":
		return "_"
	case "=":
		return "+"
	case "[":
		return "{"
	case "]":
		return "}"
	case "\\":
		return "|"
	case ";":
		return ":"
	case "'":
		return "\""
	case "`":
		return "~"
	case ",":
		return "<"
	case ".":
		return ">"
	case "/":
		return "?"
	case "1":
		return "!"
	case "2":
		return "@"
	case "3":
		return "#"
	case "4":
		return "$"
	case "5":
		return "%"
	case "6":
		return "^"
	case "7":
		return "&"
	case "8":
		return "*"
	case "9":
		return "("
	case "0":
		return ")"
	}
	return key
}

// vkPhysIsModifier reports whether a scancode is a modifier key.
func vkPhysIsModifier(sc sdl.Scancode) bool {
	switch sc {
	case sdl.SCANCODE_LCTRL, sdl.SCANCODE_RCTRL,
		sdl.SCANCODE_LSHIFT, sdl.SCANCODE_RSHIFT,
		sdl.SCANCODE_LALT, sdl.SCANCODE_RALT,
		sdl.SCANCODE_LGUI, sdl.SCANCODE_RGUI:
		return true
	}
	return false
}

// vkLayoutPhysCache holds each layout's canonical-key → character map, built
// once from its Rows and Physical overrides.
var vkLayoutPhysCache = map[string]map[string]string{}

func vkLayoutPhysMap(l *vkLayout) map[string]string {
	if l == nil || l.Compose != "" {
		return nil
	}
	if m, ok := vkLayoutPhysCache[l.ID]; ok {
		return m
	}
	m := map[string]string{}
	rows := vkLayoutRows(l)
	for i := 0; i < 3; i++ {
		for j, tok := range rows[i] {
			if j < len(vkPhysRowKeys[i]) {
				m[vkPhysRowKeys[i][j]] = tok
			}
		}
	}
	for k, v := range l.Physical {
		m[k] = v
	}
	vkLayoutPhysCache[l.ID] = m
	return m
}

// vkLayoutOwnRuneCache holds the characters each layout itself puts on keys,
// including punctuation rows before Physical overrides. A rune the active
// layout already types (French's apostrophe) stays as the OS sent it.
var vkLayoutOwnRuneCache = map[string]map[rune]bool{}

func vkLayoutOwnRune(l *vkLayout, r rune) bool {
	if l == nil {
		return false
	}
	m, ok := vkLayoutOwnRuneCache[l.ID]
	if !ok {
		m = map[rune]bool{}
		for _, row := range vkLayoutRows(l) {
			for _, tok := range row {
				for _, c := range tok {
					m[c] = true
				}
			}
		}
		for _, v := range l.Physical {
			for _, c := range v {
				m[c] = true
			}
		}
		vkLayoutOwnRuneCache[l.ID] = m
	}
	return m[r]
}

// vkPhysForeignRunes is the set of characters the non-Latin layouts put on
// keys (Cyrillic, Greek, Arabic, and their punctuation). A punctuation rune
// in this set came from another layout's key and follows the active layout;
// a symbol outside it (French AZERTY's &, for one) stays the OS's own.
var vkPhysForeignRunes map[rune]bool

func vkPhysForeignRune(r rune) bool {
	if vkPhysForeignRunes == nil {
		vkPhysForeignRunes = map[rune]bool{}
		add := func(s string) {
			rs := []rune(s)
			if len(rs) == 1 {
				vkPhysForeignRunes[rs[0]] = true
				return
			}
			for _, c := range rs {
				vkPhysForeignRunes[c] = true
			}
		}
		for i := range vkLayouts {
			l := &vkLayouts[i]
			if !l.NonLatin || l.Compose != "" {
				continue
			}
			for _, row := range vkLayoutRows(l) {
				for _, tok := range row {
					add(tok)
					if len([]rune(tok)) == 1 && !unicode.IsLetter([]rune(tok)[0]) {
						add(vkPhysShiftedKey(tok))
					}
				}
			}
			for _, v := range l.Physical {
				add(v)
				if len([]rune(v)) == 1 && !unicode.IsLetter([]rune(v)[0]) {
					add(vkPhysShiftedKey(v))
				}
			}
		}
	}
	return vkPhysForeignRunes[r]
}

// vkPhysicalText maps one physical key's text (from SDL_TEXTINPUT, with its
// scancode and modifiers) through layout l. Text that is not a single typed
// character (an input method's commit, a dead key's accented letter) passes
// through unchanged, and a layout with a compose method leaves the letters to
// its input method.
func vkPhysicalText(sc sdl.Scancode, mod uint16, text string, l *vkLayout) string {
	if text == "" || l == nil || l.Compose != "" {
		return text
	}
	runes := []rune(text)
	if len(runes) != 1 {
		return text
	}
	r := runes[0]
	key, ok := vkPhysKeyForScancode(sc)
	if !ok {
		return text
	}
	// A non-ASCII Latin letter is the OS's own dead key or AltGr (é, ü):
	// leave it as typed instead of flattening it to a plain letter.
	if r > 0x7f && unicode.Is(unicode.Latin, r) {
		return text
	}
	m := vkLayoutPhysMap(l)
	out, mapped := m[key]
	if !mapped {
		// A letter from another layout (a Cyrillic key on a Russian OS)
		// turns back into the US key's character for a layout that has no
		// key there (English's punctuation row).
		if unicode.IsLetter(r) {
			out = key
			if unicode.IsUpper(r) {
				out = vkPhysShiftedKey(key)
			}
			if out == text {
				return text
			}
			return out
		}
		// Punctuation and digits stay the OS's own unless they are what
		// another layout put on this key (Russian's period on /, Greek's
		// semicolon on Q); then they follow the active layout's US key.
		usShift := (mod&sdl.KMOD_SHIFT != 0) != (mod&sdl.KMOD_CAPS != 0)
		us := key
		if usShift {
			us = vkPhysShiftedKey(key)
		}
		if string(r) == us || string(r) == key {
			return text
		}
		if vkLayoutOwnRune(l, r) || !vkPhysForeignRune(r) {
			return text
		}
		out = key
		if usShift {
			out = vkPhysShiftedKey(key)
		}
		if out == text {
			return text
		}
		return out
	}
	if out == "" {
		return text
	}
	upper := false
	if unicode.IsLetter(r) {
		upper = unicode.IsUpper(r)
	} else {
		// A punctuation key mapped to a letter (Turkish ; → i, Russian
		// , → б): Shift and Caps Lock choose the letter's case.
		upper = (mod&sdl.KMOD_SHIFT != 0) != (mod&sdl.KMOD_CAPS != 0)
	}
	if upper {
		out = vkUpperKey(l, out)
	}
	if out == text {
		return text
	}
	return out
}

// vkPhysPending is the last printable key pressed, waiting for SDL's text
// event to say what the OS typed for it.
var vkPhysPending struct {
	scan sdl.Scancode
	mod  uint16
	at   uint64
	ok   bool
}

// vkPhysLastRaw and vkPhysLastMapped remember the last physical text event
// before and after the layout mapping, so a shortcut that drops its own key
// text (Notes' N, Home's /) recognises the mapped character too.
var vkPhysLastRaw, vkPhysLastMapped string

// vkPhysScancodeForChar is the inverse of vkPhysKeyForScancode for a US
// character.
func vkPhysScancodeForChar(r rune) (sdl.Scancode, bool) {
	if r >= 'a' && r <= 'z' {
		return sdl.SCANCODE_A + sdl.Scancode(r-'a'), true
	}
	if r >= 'A' && r <= 'Z' {
		return sdl.SCANCODE_A + sdl.Scancode(r-'A'), true
	}
	if r >= '1' && r <= '9' {
		return sdl.SCANCODE_1 + sdl.Scancode(r-'1'), true
	}
	if r == '0' {
		return sdl.SCANCODE_0, true
	}
	switch r {
	case '-':
		return sdl.SCANCODE_MINUS, true
	case '=':
		return sdl.SCANCODE_EQUALS, true
	case '[':
		return sdl.SCANCODE_LEFTBRACKET, true
	case ']':
		return sdl.SCANCODE_RIGHTBRACKET, true
	case '\\':
		return sdl.SCANCODE_BACKSLASH, true
	case ';':
		return sdl.SCANCODE_SEMICOLON, true
	case '\'':
		return sdl.SCANCODE_APOSTROPHE, true
	case '`':
		return sdl.SCANCODE_GRAVE, true
	case ',':
		return sdl.SCANCODE_COMMA, true
	case '.':
		return sdl.SCANCODE_PERIOD, true
	case '/':
		return sdl.SCANCODE_SLASH, true
	}
	return 0, false
}

// vkPhysicalSkipText is the layout-mapped form of a shortcut's own key text.
func vkPhysicalSkipText(skip string) string {
	rs := []rune(skip)
	if len(rs) != 1 {
		return skip
	}
	sc, ok := vkPhysScancodeForChar(rs[0])
	if !ok {
		return skip
	}
	return vkPhysicalText(sc, 0, skip, vkCurrentLayout())
}

// vkTextIsSkip reports whether text is the text event of a shortcut key whose
// character is skip (the raw OS character or its mapped layout character).
func vkTextIsSkip(text, skip string) bool {
	if skip == "" {
		return false
	}
	if strings.EqualFold(text, skip) {
		return true
	}
	if vkPhysLastMapped != "" && vkPhysLastMapped == text && strings.EqualFold(vkPhysLastRaw, skip) {
		return true
	}
	return strings.EqualFold(text, vkPhysicalSkipText(skip))
}

// vkSetTextInputEvent replaces a text event's buffer with text, truncated on a
// rune boundary when it does not fit.
func vkSetTextInputEvent(e *sdl.TextInputEvent, text string) {
	if e == nil {
		return
	}
	for i := range e.Text {
		e.Text[i] = 0
	}
	b := []byte(text)
	if max := len(e.Text) - 1; len(b) > max {
		b = b[:max]
		for len(b) > 0 && !utf8.Valid(b) {
			b = b[:len(b)-1]
		}
	}
	copy(e.Text[:], b)
}

// vkPhysNoteEvent runs at the top of the event loops. It records the physical
// key behind the next text event, maps that text through the active layout,
// and watches Ctrl+Shift for a language cycle. Synthetic events (WindowID 0:
// the Phone Companion and VNC) pass through untouched.
func vkPhysNoteEvent(event sdl.Event, config *Config) {
	switch e := event.(type) {
	case *sdl.KeyboardEvent:
		vkPhysNoteKey(e)
		vkLangChordEvent(e, config)
	case *sdl.TextInputEvent:
		vkPhysNoteText(e)
	case *sdl.MouseButtonEvent:
		// Ctrl+Shift+click is not a language switch.
		if e != nil && e.Type == sdl.MOUSEBUTTONDOWN && (vkLangChord.ctrl || vkLangChord.shift) {
			vkLangChord.dirty = true
			vkLangChord.armed = false
		}
	case *sdl.WindowEvent:
		// A lost key-up while the window was in the background must not leave
		// Ctrl or Shift stuck down.
		if e != nil && e.Event == sdl.WINDOWEVENT_FOCUS_LOST {
			vkLangChord.ctrl, vkLangChord.shift, vkLangChord.alt, vkLangChord.gui = false, false, false, false
			vkLangChord.armed, vkLangChord.dirty = false, false
			vkPhysPending.ok = false
		}
	}
}

func vkPhysNoteKey(e *sdl.KeyboardEvent) {
	if e == nil || e.WindowID == 0 {
		return
	}
	if e.Type == sdl.KEYUP {
		if !vkPhysIsModifier(e.Keysym.Scancode) {
			vkPhysPending.ok = false
		}
		return
	}
	if e.Type != sdl.KEYDOWN {
		return
	}
	if vkPhysIsModifier(e.Keysym.Scancode) {
		return
	}
	if e.Keysym.Mod&(sdl.KMOD_CTRL|sdl.KMOD_ALT|sdl.KMOD_GUI) != 0 {
		vkPhysPending.ok = false
		return
	}
	if _, ok := vkPhysKeyForScancode(e.Keysym.Scancode); ok {
		vkPhysPending.scan = e.Keysym.Scancode
		vkPhysPending.mod = e.Keysym.Mod
		vkPhysPending.at = sdl.GetTicks64()
		vkPhysPending.ok = true
		return
	}
	vkPhysPending.ok = false
}

func vkPhysNoteText(e *sdl.TextInputEvent) {
	if e == nil || e.WindowID == 0 || !vkPhysPending.ok {
		return
	}
	sc, mod, at := vkPhysPending.scan, vkPhysPending.mod, vkPhysPending.at
	vkPhysPending.ok = false
	now := sdl.GetTicks64()
	if now < at || now-at > 500 {
		return
	}
	if mod&(sdl.KMOD_CTRL|sdl.KMOD_ALT|sdl.KMOD_GUI) != 0 {
		return
	}
	text := e.GetText()
	if text == "" {
		return
	}
	out := vkPhysicalText(sc, mod, text, vkCurrentLayout())
	vkPhysLastRaw, vkPhysLastMapped = text, out
	if out != text {
		vkSetTextInputEvent(e, out)
	}
}

// vkLangChord is Ctrl+Shift held and released without another key: the
// physical keyboard's language switch.
var vkLangChord struct {
	ctrl  bool
	shift bool
	alt   bool
	gui   bool
	armed bool
	dirty bool
}

// vkLangChordEvent watches modifier presses and releases. A cycle fires when
// Ctrl+Shift was pressed alone and either modifier is let go; any other key
// pressed in between (Ctrl+Shift+S, Ctrl+Shift+V, ...) cancels it.
func vkLangChordEvent(e *sdl.KeyboardEvent, config *Config) {
	if e == nil || e.WindowID == 0 {
		return
	}
	sc := e.Keysym.Scancode
	if e.Type == sdl.KEYDOWN {
		if vkPhysIsModifier(sc) {
			if e.Repeat != 0 {
				return
			}
			switch sc {
			case sdl.SCANCODE_LCTRL, sdl.SCANCODE_RCTRL:
				vkLangChord.ctrl = true
			case sdl.SCANCODE_LSHIFT, sdl.SCANCODE_RSHIFT:
				vkLangChord.shift = true
			case sdl.SCANCODE_LALT, sdl.SCANCODE_RALT:
				vkLangChord.alt = true
			case sdl.SCANCODE_LGUI, sdl.SCANCODE_RGUI:
				vkLangChord.gui = true
			}
			if vkLangChord.alt || vkLangChord.gui {
				vkLangChord.armed = false
				vkLangChord.dirty = true
			} else if vkLangChord.ctrl && vkLangChord.shift && !vkLangChord.dirty {
				vkLangChord.armed = true
			}
			return
		}
		if vkLangChord.ctrl || vkLangChord.shift || vkLangChord.alt || vkLangChord.gui {
			vkLangChord.dirty = true
			vkLangChord.armed = false
		}
		return
	}
	if e.Type != sdl.KEYUP || !vkPhysIsModifier(sc) {
		return
	}
	switch sc {
	case sdl.SCANCODE_LCTRL, sdl.SCANCODE_RCTRL:
		vkLangChord.ctrl = false
	case sdl.SCANCODE_LSHIFT, sdl.SCANCODE_RSHIFT:
		vkLangChord.shift = false
	case sdl.SCANCODE_LALT, sdl.SCANCODE_RALT:
		vkLangChord.alt = false
	case sdl.SCANCODE_LGUI, sdl.SCANCODE_RGUI:
		vkLangChord.gui = false
	}
	armed := vkLangChord.armed
	vkLangChord.armed = false
	if armed && !(vkLangChord.ctrl && vkLangChord.shift) && !vkLangChord.alt && !vkLangChord.gui && !vkLangChord.dirty {
		vkLangChord.dirty = false
		vkCycleLanguage(config)
	}
	if !vkLangChord.ctrl && !vkLangChord.shift && !vkLangChord.alt && !vkLangChord.gui {
		vkLangChord.dirty = false
	}
}
