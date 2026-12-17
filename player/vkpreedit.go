package main

// vkpreedit.go — the pre-edit line a physical keyboard's input method reports
// through SDL_TEXTEDITING (for example Microsoft IME, or the input method of a
// Linux desktop). The system owns the composition; JukaHub only shows it so the
// person sees what will be inserted, then SDL_TEXTINPUT commits the text and
// clears it (handleTextInputEvent).

import (
	"strings"
	"unicode"

	"github.com/veandco/go-sdl2/sdl"
)

var textPreedit string

// handleTextEditingEvent keeps the pre-edit a physical keyboard's input method
// reports, so it can be shown above the UI. An empty text clears it.
func handleTextEditingEvent(e *sdl.TextEditingEvent) {
	if e == nil {
		return
	}
	text := e.GetText()
	text = strings.Map(func(r rune) rune {
		if r == 0 || (unicode.IsControl(r) && r != '\t') {
			return -1
		}
		return r
	}, text)
	if strings.TrimSpace(text) == "" {
		textPreedit = ""
		return
	}
	if r := []rune(text); len(r) > 80 {
		text = string(r[:80])
	}
	textPreedit = text
}

func textPreeditClear() { textPreedit = "" }

// renderTextPreedit draws the physical keyboard's composition in a small card
// centered under the header. It is called by the main loop and by the browser
// address-bar modal loop (runInputModal).
func renderTextPreedit(renderer *sdl.Renderer, config *Config) {
	if textPreedit == "" || renderer == nil || config == nil {
		return
	}
	if bootLockOverlayUp() || textInputBlockedByOverlay() {
		return
	}
	font := FontForRole(config, TypeBody)
	if font == nil {
		return
	}
	label := ellipsizeRaw(font, textPreedit, screenWidth-160)
	if label == "" {
		return
	}
	tw, th := measureTextRaw(font, label)
	w, h := tw+40, th+22
	if w > screenWidth-60 {
		w = screenWidth - 60
	}
	x := (screenWidth - w) / 2
	y := headerBarHeight() + 10
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	UICard(renderer, card, DefaultUICardStyle())
	drawTextRaw(renderer, font, label, x+(w-tw)/2, y+(h-th)/2, ColorTextPrimary(), textAlignLeft)
	fillRoundedRect(renderer, x+20, y+h-6, w-40, 2, 1, glassAccent())
}
