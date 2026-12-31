package main

// chat_translate.go — Chat's Translate action: the selected message, put into
// JukaHub's own language by JukaHub's AI (aitranslate_text.go: Groq when a key
// is set, the built-in offline model otherwise) and shown on a card over the
// chat, with Copy and Close.
//
// The card takes the action bar's place: the bar stays open while it is up
// (drawChatSelectionBar draws the card instead of the pills, chatactions.go),
// so the bar's input path, footer hints and the file and picture click guards
// keep working unchanged. The AI call runs on a goroutine; it only ever writes
// the finished answer under chatTranslate.mu with done set, and the frame that
// draws the card applies it (chatTranslateApply), so nothing draws or touches
// SDL from that goroutine.

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	// chatTranslateTimeout bounds one translation.
	chatTranslateTimeout = 60 * time.Second
	// chatTranslateQuoteLines is how much of the original message the card
	// repeats above the translation.
	chatTranslateQuoteLines = 3
	// chatTranslateMaxLines caps the wrapped translation (a message that long
	// is scrolled, not truncated at this bound: it is only a safety limit).
	chatTranslateMaxLines = 600
	// chatTranslateButtons is Copy then Close.
	chatTranslateButtons = 2
	// chatTranslateMaxChars caps what is asked about: a pasted wall of text
	// would spend a minute of the AI's time to translate what fits on no
	// screen. The cut is marked, so the card never pretends it is whole.
	chatTranslateMaxChars = 4000
)

// chatTranslateState is the card. open, busy, the texts and the frame's
// geometry are the main thread's; the goroutine writes only done/done* under
// mu, and the main thread reads those under it too.
type chatTranslateState struct {
	mu     sync.Mutex
	open   bool
	busy   bool
	id     int
	code   string // the language the translation goes into
	native string // its name in its own language
	sender string
	source string
	text   string
	err    string

	// done reports a finished run waiting for the frame to apply it.
	done     bool
	doneID   int
	doneText string
	doneErr  string

	// Main thread only: the card's focus, scroll and last frame's geometry.
	focus     int
	scroll    int
	lines     int
	visible   int
	card      sdl.Rect
	copyRect  sdl.Rect
	closeRect sdl.Rect
}

var chatTranslate chatTranslateState

// chatTranslateReady and chatTranslateAsk are aiTranslateAvailable and
// aiTranslateText, swappable so a test can drive the card without a network.
var (
	chatTranslateReady = aiTranslateAvailable
	chatTranslateAsk   = aiTranslateText
)

// chatTranslateIsOpen reports whether the card is up.
func chatTranslateIsOpen() bool {
	chatTranslate.mu.Lock()
	defer chatTranslate.mu.Unlock()
	return chatTranslate.open
}

// chatTranslateLanguageName names the target language in its own language.
func chatTranslateLanguageName(code string) string {
	if l, ok := aiTextLangFor(code); ok && strings.TrimSpace(l.Native) != "" {
		return l.Native
	}
	return aiTextLangName(code)
}

// chatTranslateStart opens the card for a message and asks JukaHub's AI for the
// translation, into JukaHub's own language unless code names another. It
// reports whether a translation was started (or is already running).
func chatTranslateStart(msg ChatMessage, code string, config *Config) bool {
	text := strings.TrimSpace(msg.Text)
	if text == "" {
		return false
	}
	if !chatTranslateReady() {
		chatTranslateClose()
		showToast(aiTranslateUnavailable(), ToastWarn())
		return false
	}
	if strings.TrimSpace(code) == "" {
		code = uiLanguageCode()
	}
	chatTranslate.mu.Lock()
	if chatTranslate.open && chatTranslate.busy {
		// A press while the last one is still out does not start another.
		chatTranslate.mu.Unlock()
		return false
	}
	if len([]rune(text)) > chatTranslateMaxChars {
		text = ellipsizeRunes(text, chatTranslateMaxChars)
	}
	chatTranslate.id++
	id := chatTranslate.id
	chatTranslate.open = true
	chatTranslate.busy = true
	chatTranslate.code = code
	chatTranslate.native = chatTranslateLanguageName(code)
	chatTranslate.sender = msg.Sender
	chatTranslate.source = text
	chatTranslate.text = ""
	chatTranslate.err = ""
	chatTranslate.done = false
	native := chatTranslate.native
	chatTranslate.mu.Unlock()

	chatTranslate.focus, chatTranslate.scroll = 0, 0
	// The card is drawn where the bar is drawn (chatactions.go), so the bar
	// stays open under it and closes with it.
	chatSelectionBar.open = true
	showToast("Translating into "+native+"…", ToastInfo())
	go chatTranslateRun(id, text, code)
	return true
}

// chatTranslateRun asks the AI on its own goroutine and parks the answer for
// the frame (chatTranslateApply).
func chatTranslateRun(id int, text, code string) {
	ctx, cancel := context.WithTimeout(context.Background(), chatTranslateTimeout)
	defer cancel()
	var (
		out     string
		errText string
	)
	defer func() {
		if r := recover(); r != nil {
			errText = "The translation stopped unexpectedly"
			logWarn("chat", "translate recovered: %v", r)
		}
		chatTranslate.mu.Lock()
		chatTranslate.done = true
		chatTranslate.doneID = id
		chatTranslate.doneText = strings.TrimSpace(out)
		chatTranslate.doneErr = errText
		chatTranslate.mu.Unlock()
	}()
	reply, err := chatTranslateAsk(ctx, text, code)
	if err != nil {
		if err == errAITranslateUnavailable {
			errText = aiTranslateUnavailable()
		} else {
			errText = "Could not translate: " + err.Error()
		}
		return
	}
	out = reply
}

// chatTranslateApply takes a finished run into the card. Main thread, from the
// frame that draws it.
func chatTranslateApply() {
	chatTranslate.mu.Lock()
	if !chatTranslate.done {
		chatTranslate.mu.Unlock()
		return
	}
	id, out, errText := chatTranslate.doneID, chatTranslate.doneText, chatTranslate.doneErr
	chatTranslate.done = false
	if !chatTranslate.open || chatTranslate.id != id {
		// The card was closed (or replaced) while the answer was out: a late
		// answer is dropped rather than shown over something else.
		chatTranslate.mu.Unlock()
		return
	}
	chatTranslate.busy = false
	chatTranslate.text = out
	chatTranslate.err = errText
	chatTranslate.scroll = 0
	chatTranslate.mu.Unlock()
	if errText != "" {
		showToast(errText, ToastWarn())
	}
}

// chatTranslateClose takes the card away and drops any answer still out.
func chatTranslateClose() {
	chatTranslate.mu.Lock()
	chatTranslate.open = false
	chatTranslate.busy = false
	chatTranslate.text = ""
	chatTranslate.err = ""
	chatTranslate.done = false
	chatTranslate.id++
	chatTranslate.mu.Unlock()
	chatTranslate.focus, chatTranslate.scroll, chatTranslate.lines, chatTranslate.visible = 0, 0, 0, 0
	chatTranslate.card = sdl.Rect{}
	chatTranslate.copyRect = sdl.Rect{}
	chatTranslate.closeRect = sdl.Rect{}
}

// chatTranslateCopy puts the translation on the clipboard.
func chatTranslateCopy() {
	chatTranslate.mu.Lock()
	text := chatTranslate.text
	chatTranslate.mu.Unlock()
	if strings.TrimSpace(text) == "" {
		return
	}
	if err := copyTextToClipboard(text, "Chat"); err != nil {
		showToast("Could not copy the translation", ToastWarn())
		return
	}
	showToast("Translation copied", ToastInfo())
}

// chatTranslateActivateFocused runs the focused button.
func chatTranslateActivateFocused() {
	switch chatTranslate.focus {
	case 0:
		chatTranslateCopy()
	case 1:
		chatTranslateClose()
		PlayBackSound()
	}
}

// handleChatTranslateKey drives the card from the keyboard. Every key is
// consumed while it is up, so the chat underneath cannot react.
func handleChatTranslateKey(e *sdl.KeyboardEvent, config *Config) bool {
	if !chatTranslateIsOpen() {
		return false
	}
	if e == nil || e.Type != sdl.KEYDOWN {
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		chatTranslateClose()
		PlayBackSound()
	case sdl.K_LEFT, sdl.K_a:
		if chatTranslate.focus > 0 {
			chatTranslate.focus--
			PlayNavSound()
		}
	case sdl.K_RIGHT, sdl.K_d, sdl.K_TAB:
		if chatTranslate.focus < chatTranslateButtons-1 {
			chatTranslate.focus++
			PlayNavSound()
		}
	case sdl.K_UP, sdl.K_w:
		if chatTranslate.scroll > 0 {
			chatTranslate.scroll--
			PlayNavSound()
		}
	case sdl.K_DOWN, sdl.K_s:
		last := chatTranslate.lines - chatTranslate.visible
		if last < 0 {
			last = 0
		}
		if chatTranslate.scroll < last {
			chatTranslate.scroll++
			PlayNavSound()
		}
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		chatTranslateActivateFocused()
	}
	return true
}

// ctrlChatTranslate is the controller twin of handleChatTranslateKey.
func ctrlChatTranslate(e *sdl.ControllerButtonEvent, config *Config) bool {
	if !chatTranslateIsOpen() {
		return false
	}
	if e == nil {
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		if chatTranslate.focus > 0 {
			chatTranslate.focus--
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		if chatTranslate.focus < chatTranslateButtons-1 {
			chatTranslate.focus++
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		if chatTranslate.scroll > 0 {
			chatTranslate.scroll--
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		last := chatTranslate.lines - chatTranslate.visible
		if last < 0 {
			last = 0
		}
		if chatTranslate.scroll < last {
			chatTranslate.scroll++
			PlayNavSound()
		}
	case sdl.CONTROLLER_BUTTON_A:
		chatTranslateActivateFocused()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		chatTranslateClose()
		PlayBackSound()
	}
	return true
}

// chatTranslateClick handles a click while the card is up: its buttons, and a
// click outside it closes it. Every click is consumed, so nothing behind the
// card reacts.
func chatTranslateClick(mx, my int32, config *Config) bool {
	if !chatTranslateIsOpen() {
		return false
	}
	if chatTranslate.copyRect.W > 0 && pointInRect(mx, my, chatTranslate.copyRect) {
		chatTranslate.focus = 0
		chatTranslateActivateFocused()
		return true
	}
	if chatTranslate.closeRect.W > 0 && pointInRect(mx, my, chatTranslate.closeRect) {
		chatTranslate.focus = 1
		chatTranslateClose()
		PlayBackSound()
		return true
	}
	if chatTranslate.card.W > 0 && !pointInRect(mx, my, chatTranslate.card) {
		chatTranslateClose()
		PlayBackSound()
	}
	return true
}

// chatTranslateWrap wraps text for the card without translating it (the
// message and the answer are content, not interface strings).
func chatTranslateWrap(font *ttf.Font, text string, maxW int32, maxLines int) []string {
	if font == nil || maxW <= 0 || strings.TrimSpace(text) == "" {
		return nil
	}
	return wrapTextLinesRaw(font, sanitizeForFont(font, text), maxW, maxLines)
}

// drawChatTranslateCard draws the card: the language as its title, the message
// it came from quoted above the translation, and Copy and Close.
func drawChatTranslateCard(renderer *sdl.Renderer, config *Config, font *ttf.Font) {
	chatTranslateApply()
	chatTranslate.mu.Lock()
	open, busy := chatTranslate.open, chatTranslate.busy
	native, sender := chatTranslate.native, chatTranslate.sender
	source, text, errText := chatTranslate.source, chatTranslate.text, chatTranslate.err
	chatTranslate.mu.Unlock()
	if !open || renderer == nil {
		return
	}
	bodyFont := FontForRole(config, TypeBody)
	smallFont := FontForRole(config, TypeLabel)
	if bodyFont == nil {
		bodyFont = font
	}
	if smallFont == nil {
		smallFont = bodyFont
	}
	if bodyFont == nil || smallFont == nil {
		return
	}

	// A card over the chat owns the clicks it covers: the link and bubble hit
	// boxes drawn under it are dropped for this frame, so a tap on the card
	// never opens a link or selects a message behind it (the file and picture
	// click handlers already stand down while the action bar is open).
	chatTextLinkRects = chatTextLinkRects[:0]
	chatLinkRects = chatLinkRects[:0]
	chatMessageHits = nil

	drawChatScrim(renderer)
	pad := chatPx(18)
	top := headerBarHeight() + chatPx(8)
	bottom := screenHeight - bottomBarHeight("Chat") - chatPx(10)
	if bottom-top < chatPx(180) {
		top, bottom = chatPx(8), screenHeight-chatPx(8)
	}
	card := sdl.Rect{X: chatPx(16), Y: top, W: screenWidth - chatPx(32), H: bottom - top}
	if card.W < chatPx(240) || card.H < chatPx(140) {
		return
	}
	chatTranslate.card = card
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, card.X, card.Y, card.W)

	inner := sdl.Rect{X: card.X + pad, Y: card.Y + pad, W: card.W - 2*pad, H: card.H - 2*pad}
	lineH := int32(smallFont.Height())
	y := inner.Y

	title := uiT("Translation") + " · " + native
	drawText(renderer, smallFont, ellipsize(smallFont, title, inner.W), inner.X, y, ColorTextPrimary(), textAlignLeft)
	y += lineH + chatPx(6)

	// The message it came from, quoted.
	quote := "“" + source + "”"
	if s := strings.TrimSpace(sender); s != "" {
		quote = s + ": " + quote
	}
	for _, line := range chatTranslateWrap(smallFont, quote, inner.W, chatTranslateQuoteLines) {
		drawText(renderer, smallFont, line, inner.X, y, ColorTextSecondary(), textAlignLeft)
		y += lineH
	}
	y += chatPx(10)

	// Buttons along the bottom: Copy, then Close at the right edge.
	btnH := chatPx(34)
	btnPad := chatPx(22)
	btnY := card.Y + card.H - pad - btnH
	closeLabel, copyLabel := uiT("Close"), uiT("Copy")
	cw, _ := measureText(smallFont, closeLabel)
	ow, _ := measureText(smallFont, copyLabel)
	closeRect := sdl.Rect{X: inner.X + inner.W - (cw + 2*btnPad), Y: btnY, W: cw + 2*btnPad, H: btnH}
	copyRect := sdl.Rect{X: closeRect.X - chatPx(8) - (ow + 2*btnPad), Y: btnY, W: ow + 2*btnPad, H: btnH}
	chatTranslate.closeRect = closeRect
	chatTranslate.copyRect = copyRect

	// The translation, or what happened instead.
	view := sdl.Rect{X: inner.X, Y: y, W: inner.W, H: btnY - chatPx(10) - y}
	if view.H < 0 {
		view.H = 0
	}
	switch {
	case errText != "":
		for i, line := range chatTranslateWrap(bodyFont, errText, view.W, maxInt(1, int(view.H/(int32(bodyFont.Height())+chatPx(2))))) {
			drawText(renderer, bodyFont, line, view.X, view.Y+int32(i)*(int32(bodyFont.Height())+chatPx(2)), DangerInk(), textAlignLeft)
		}
		chatTranslate.lines, chatTranslate.visible = 0, 0
	case busy && text == "":
		drawText(renderer, bodyFont, uiT("Translating…"), view.X, view.Y, ColorTextSecondary(), textAlignLeft)
		chatTranslate.lines, chatTranslate.visible = 0, 0
	default:
		lines := chatTranslateWrap(bodyFont, text, view.W, chatTranslateMaxLines)
		lh := int32(bodyFont.Height()) + chatPx(3)
		visible := 0
		if lh > 0 {
			visible = int(view.H / lh)
		}
		if visible < 1 {
			visible = 1
		}
		chatTranslate.lines, chatTranslate.visible = len(lines), visible
		if chatTranslate.scroll > len(lines)-visible {
			chatTranslate.scroll = len(lines) - visible
		}
		if chatTranslate.scroll < 0 {
			chatTranslate.scroll = 0
		}
		clip := view
		if clip.H > 0 {
			_ = renderer.SetClipRect(&clip)
			for i := chatTranslate.scroll; i < len(lines) && i < chatTranslate.scroll+visible; i++ {
				drawText(renderer, bodyFont, lines[i], view.X, view.Y+int32(i-chatTranslate.scroll)*lh, ColorTextPrimary(), textAlignLeft)
			}
			_ = renderer.SetClipRect(nil)
		}
	}

	drawChatTranslateButton(renderer, config, smallFont, copyLabel, copyRect, chatTranslate.focus == 0)
	drawChatTranslateButton(renderer, config, smallFont, closeLabel, closeRect, chatTranslate.focus == 1)
}

// drawChatTranslateButton is one pill of the card, focused or not.
func drawChatTranslateButton(renderer *sdl.Renderer, config *Config, font *ttf.Font, label string, r sdl.Rect, focused bool) {
	h := r.H
	fill := glassA(14)
	if chatHover(r) {
		fill = glassA(24)
	}
	if focused {
		fill = WithAlpha(glassAccent(), 200)
		drawGlassFocusGlow(renderer, r)
	}
	chatFillRound(renderer, r, h/2, fill)
	chatStrokeRound(renderer, r, h/2, WithAlpha(glassAccent(), 120))
	if focused {
		drawGlassFocusRing(renderer, r, h/2)
	}
	ink := ColorTextPrimary()
	if focused {
		ink = ColorIconDark
	}
	chatTextCentered(renderer, config, font, label, ink, r.X+(r.W-measureWidth(font, label))/2, r)
}

// measureWidth is a label's width, 0 without a font.
func measureWidth(font *ttf.Font, label string) int32 {
	if font == nil {
		return 0
	}
	w, _ := measureText(font, label)
	return w
}
