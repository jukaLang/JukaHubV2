package main

// textlab_ui.go — the Text lab screen: one text, a list of things to do with
// it, and a result sheet that can copy itself back into the text.
//
// The screen is an everyday app (osapps.go): A on the input card edits the
// text on the on-screen keyboard, Y pastes the clipboard (a pasted block keeps
// its line breaks, which a keyboard field cannot), X clears it, and A on a row
// runs that row. The result opens in the shared sheet (tbxui.go): Copy puts it
// on the clipboard exactly, "Use as input" feeds a transform into the next one,
// and a generator offers New. The password row's length is changed with
// Left/Right.
//
// The operations themselves are pure and live in textlab.go; this file only
// draws them and routes input.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// textLabSceneName is the app's scene and its config name.
const textLabSceneName = "TextLab"

// textLabSummary is the text measured and phrased once per change: the render
// thread draws these strings instead of counting and formatting the text every
// frame.
type textLabSummary struct {
	counts  textLabCounts
	empty   bool
	preview string
	line    string
	status  string
}

// textLabUI is the app's state. The text and the password length are kept for
// the session only, like the QR maker's last text: a password or a pasted
// config should not be waiting on the card after JukaHub closes.
var textLabUI = struct {
	nav         tbxNav
	text        string
	passwordLen int
	// gen bumps on every change to text; summary is rebuilt from it once.
	gen        int
	summary    textLabSummary
	summaryGen int
	// passwordSub is the password row's line, rebuilt when the length changes.
	passwordSub    string
	passwordSubFor int
	// notice is the one-line outcome that has to stay readable after the toast
	// is gone (screenshot mode never draws a toast): a paste cut to the cap.
	notice string
}{passwordLen: 20, gen: 1}

// textLabEnter runs once per visit.
func textLabEnter(config *Config) {
	// The text is at the top: start there every visit, so a row used last time
	// cannot leave the ring on an off-screen item that A would still run.
	textLabUI.nav.scroll = 0
	textLabUI.nav.focus = "input"
}

// textLabSetText is the one way the text changes: it applies the cap and bumps
// the summary generation, so no path can store more than the screen holds or
// leave the cached summary describing an older string.
// textLabSetText stores the text and reports whether the cap cut it, so a
// caller that warns about a cut does not have to measure the text again.
func textLabSetText(text string) bool {
	text, cut := textLabTextCut(text)
	textLabUI.text = text
	textLabUI.notice = ""
	textLabUI.gen++
	return cut
}

// textLabCountLine is "N characters · N words · N lines", singular when it is 1.
func textLabCountLine(c textLabCounts) string {
	return pluralizeCount(c.chars, "character", "characters") + " · " +
		pluralizeCount(c.words, "word", "words") + " · " +
		pluralizeCount(c.lines, "line", "lines")
}

// textLabCurrent is the cached summary for the text now.
func textLabCurrent() textLabSummary {
	if textLabUI.summaryGen == textLabUI.gen {
		return textLabUI.summary
	}
	c := textLabCount(textLabUI.text)
	s := textLabSummary{counts: c, empty: textLabUI.text == ""}
	s.preview = hintSentence2("No text yet — press %s to type, %s to paste", "A", "Type", "Y", "Paste")
	if textLabUI.text != "" {
		first := textLabUI.text
		if i := strings.IndexByte(first, '\n'); i >= 0 {
			first = first[:i]
		}
		s.preview = strings.TrimSpace(first)
		if s.preview == "" {
			s.preview = "(the first line is blank)"
		}
	}
	if c.chars == 0 {
		s.line = "A type · Y paste (a whole block keeps its lines) · X clear"
	} else {
		s.line = textLabCountLine(c) + " · A edit · Y paste"
		if textLabUI.notice != "" {
			s.line = textLabUI.notice + " · " + textLabCountLine(c)
		}
		s.status = pluralizeCount(c.chars, "char", "chars")
	}
	textLabUI.summary = s
	textLabUI.summaryGen = textLabUI.gen
	return s
}

// textLabPasswordLine is the password row's subtitle, cached per length.
func textLabPasswordLine() string {
	if textLabUI.passwordSubFor != textLabUI.passwordLen || textLabUI.passwordSub == "" {
		textLabUI.passwordSub = pluralizeCount(textLabUI.passwordLen, "character", "characters") + " · Left/Right changes it"
		textLabUI.passwordSubFor = textLabUI.passwordLen
	}
	return textLabUI.passwordSub
}

// textLabHubValue is the Tools hub tile's live line.
func textLabHubValue() (string, bool) {
	s := textLabCurrent()
	if s.empty {
		return "", false
	}
	return pluralizeCount(s.counts.chars, "character", "characters") + " · " +
		pluralizeCount(s.counts.lines, "line", "lines"), true
}

// ── Drawing ───────────────────────────────────────────────────────────────

func textLabRender(renderer *sdl.Renderer, config *Config) {
	summary := textLabCurrent()
	header := tbxHeader("Text lab", "Format, encode, hash and generate — works offline", "code", summary.status, ColorTextAccent())
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, header)
	body := frame.bodyRect()
	nav := &textLabUI.nav
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	x, w := frame.x, frame.w
	y := int32(0)

	// The input card.
	cardH := 14 + fonts.tinyH + 6 + fonts.titleH + 4 + fonts.smallH + 14
	if cardH < 84 {
		cardH = 84
	}
	card := sdl.Rect{X: x, Y: y, W: w, H: cardH}
	screen := card
	screen.Y += top
	textLabDrawInput(renderer, config, fonts, screen, nav.focused("input"), summary)
	nav.add("input", card, 0, false)
	y += cardH + 18

	// The operations, grouped by their own section name.
	rowH := tbxRowHeight(fonts)
	section := ""
	for i, op := range textLabOpList {
		if op.section != section {
			section = op.section
			tbxDrawSection(renderer, config, op.section, op.sectionIcon, x, top+y, w)
			y += tbxSectionHeight
		}
		id := "op:" + op.id
		row := sdl.Rect{X: x, Y: y, W: w, H: rowH}
		screen := row
		screen.Y += top
		subtitle := op.subtitle
		if op.id == "password" {
			subtitle = textLabPasswordLine()
		}
		tbxDrawRow(renderer, config, fonts, screen, tbxRowSpec{
			icon:     op.icon,
			title:    op.title,
			subtitle: subtitle,
			dim:      op.kind == textLabNeedsText && summary.empty,
		}, nav.focused(id))
		nav.add(id, row, 1+i, false)
		y += rowH + 8
	}

	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

// textLabDrawInput paints the input card: the text's glyph, the setting line,
// the first line of the text and its counts.
func textLabDrawInput(renderer *sdl.Renderer, config *Config, fonts tbxFonts, rect sdl.Rect, focused bool, summary textLabSummary) {
	if renderer == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	sysToolCard(renderer, rect, focused)
	badge := int32(44)
	if badge > rect.H-24 {
		badge = rect.H - 24
	}
	box := drawGlassBadge(renderer, sdl.Rect{X: rect.X + 16, Y: rect.Y + (rect.H-badge)/2, W: badge, H: badge})
	DrawHomeIcon(renderer, "text", box, focused)
	x := rect.X + 16 + badge + 16
	w := rect.X + rect.W - 16 - x
	if w < 60 {
		w = 60
	}
	renderText(renderer, config, fonts.tiny, "YOUR TEXT", ColorTextTertiary(), x, rect.Y+14)

	renderText(renderer, config, fonts.title, ellipsize(fonts.title, summary.preview, w), ColorTextPrimary(),
		x, rect.Y+14+fonts.tinyH+6)
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, summary.line, w), ColorTextMuted(),
		x, rect.Y+14+fonts.tinyH+6+fonts.titleH+4)
}

// ── Input ─────────────────────────────────────────────────────────────────

func textLabAction(config *Config, act tbxAction) bool {
	nav := &textLabUI.nav
	switch act {
	case tbxActConfirm:
		textLabActivate(config, nav.focus)
		return true
	case tbxActY:
		// Paste is the way a multi-line text arrives: the keyboard is one line.
		textLabPasteAsk(config)
		return true
	case tbxActX:
		textLabClearAsk(config)
		return true
	case tbxActLeft, tbxActRight:
		if strings.HasPrefix(nav.focus, "op:password") {
			textLabPasswordStep(act == tbxActRight)
			return true
		}
		return tbxNavAction(nav, act)
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

// textLabActivate presses the focused item.
func textLabActivate(config *Config, id string) {
	switch {
	case id == "input":
		textLabEdit(config)
	case strings.HasPrefix(id, "op:"):
		if op, ok := textLabFindOp(strings.TrimPrefix(id, "op:")); ok {
			textLabRunOp(config, op)
		}
	}
}

// textLabEdit opens the keyboard on the text. A text with line breaks cannot
// go into the one-line field without being folded, so that case asks how to
// replace it instead of silently losing the lines.
func textLabEdit(config *Config) {
	if strings.ContainsAny(textLabUI.text, "\n\r\t") {
		// The keyboard field cannot hold this, but the text itself must still be
		// readable: show it exactly, and offer the actions that can change it.
		PlayActivateSound()
		tbxOpenSheet(config, tbxSheetSpec{
			title:    "Your text",
			subtitle: textLabCountLine(textLabCount(textLabUI.text)) + " · the keyboard field is one line",
			icon:     "text",
			body:     textLabUI.text,
			plain:    true,
			tall:     true,
			buttons: []tbxSheetButton{
				{label: "Keep"},
				{label: "Paste", primary: true, run: textLabPaste},
				{label: "Clear", run: textLabClear},
			},
		})
		return
	}
	// Exact: a name field trims, but a text's spaces are part of what will be
	// hashed or formatted.
	osPromptOpenExact("Text", "Text to work on — paste for more than one line", "Keep", textLabUI.text, textLabMaxRunes, func(text string) {
		textLabSetText(text)
		textLabUI.nav.setFocus("input")
	})
}

// textLabPasswordStep widens or narrows the generated password.
func textLabPasswordStep(wider bool) {
	next := textLabUI.passwordLen
	if next == 0 {
		next = 20
	}
	if wider {
		next += textLabPasswordStride
	} else {
		next -= textLabPasswordStride
	}
	if next < textLabPasswordMin {
		next = textLabPasswordMin
	}
	if next > textLabPasswordMax {
		next = textLabPasswordMax
	}
	if next != textLabUI.passwordLen {
		textLabUI.passwordLen = next
		PlayNavSound()
	}
}

// textLabRunOp runs one operation and shows its result.
func textLabRunOp(config *Config, op textLabOp) {
	if op.kind == textLabNeedsText && textLabUI.text == "" {
		ShowToast("Type or paste some text first", ToastKindInfo)
		return
	}
	out, err := op.run(textLabUI.text, textLabOptions{PasswordLen: textLabUI.passwordLen})
	if err != nil {
		PlayErrorSound()
		ShowToast(firstLine(err.Error()), ToastKindWarning)
		return
	}
	PlayActivateSound()
	textLabShowResult(config, op, out)
}

// textLabSheetBody is the result as the sheet reads it. The hash op labels its
// four lines; everything else is the text itself, unchanged.
func textLabSheetBody(op textLabOp, out string) string {
	if op.id == textLabHashOpID {
		h := textLabHashes(textLabUI.text)
		return strings.Join([]string{
			"## SHA-256", h.sha256,
			"", "## SHA-1", h.sha1,
			"", "## MD5", h.md5,
			"", "## CRC32", h.crc32,
			"", "MD5 and SHA-1 are checksums for comparing data, not password security.",
		}, "\n")
	}
	if out == "" {
		return "(there is no text left)"
	}
	return out
}

// textLabResultOverCap reports whether a result is longer than the text the
// screen can hold. The subtitle and the buttons both read it, so the sheet's
// sentence and whether it offers Use as input cannot disagree.
func textLabResultOverCap(out string) bool { return textLabCount(out).chars > textLabMaxRunes }

// textLabSheetSubtitle is the one line under the result's title.
func textLabSheetSubtitle(op textLabOp, out string) string {
	if op.id == textLabHashOpID {
		return "Four checksums of the text"
	}
	c := textLabCount(out)
	if op.kind == textLabGenerates {
		return pluralizeCount(c.chars, "character", "characters")
	}
	line := pluralizeCount(c.chars, "character", "characters") + " · " +
		pluralizeCount(c.lines, "line", "lines")
	if textLabResultOverCap(out) {
		// The encode rows are the first that can grow a text past the cap:
		// say why the sheet has no Use as input instead of letting the cut
		// happen silently on the next row.
		line += " · over the text limit, so not usable as input"
	}
	return line
}

// textLabShowResult opens the result sheet.
func textLabShowResult(config *Config, op textLabOp, out string) {
	buttons := make([]tbxSheetButton, 0, 3)
	switch {
	case op.id == textLabHashOpID:
		h := textLabHashes(textLabUI.text)
		buttons = append(buttons,
			tbxSheetButton{label: "Copy SHA-256", run: func() { textLabCopyText(h.sha256, "SHA-256 copied") }},
			tbxSheetButton{label: "Copy all", primary: true, run: func() {
				textLabCopyText("SHA-256: "+h.sha256+"\n"+
					"SHA-1: "+h.sha1+"\n"+
					"MD5: "+h.md5+"\n"+
					"CRC32: "+h.crc32, "All four checksums copied")
			}},
		)
	case op.kind == textLabGenerates:
		buttons = append(buttons,
			tbxSheetButton{label: "New", run: func() { textLabRunOp(config, op) }},
			tbxSheetButton{label: "Copy", primary: true, run: func() { textLabCopyText(out, "Copied") }},
		)
	default:
		// Use as input caps at the text limit. A longer result would be cut
		// there, and for these rows the cut is still valid-looking data (4,000
		// Base64 characters decode to something), so the button is left out
		// and the subtitle says why; Copy still takes the whole result.
		overCap := textLabResultOverCap(out)
		if overCap {
			buttons = append(buttons,
				tbxSheetButton{label: "Copy", primary: true, run: func() { textLabCopyText(out, "Copied") }},
			)
			break
		}
		buttons = append(buttons,
			tbxSheetButton{label: "Use as input", run: func() {
				cut := textLabSetText(out)
				textLabUI.nav.setFocus("input")
				PlaySuccessSound()
				if cut {
					textLabUI.notice = textLabResultCutNotice
					ShowToast("The result is your text now, "+textLabCutSuffix, ToastKindInfo)
					return
				}
				ShowToast("The result is your text now", ToastKindSuccess)
			}},
			tbxSheetButton{label: "Copy", primary: true, run: func() { textLabCopyText(out, "Copied") }},
		)
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title:    op.title,
		subtitle: textLabSheetSubtitle(op, out),
		icon:     op.icon,
		body:     textLabSheetBody(op, out),
		// A transform's result is shown exactly; only the hash sheet, which
		// this file builds itself, uses the sheet's headings.
		plain:   op.id != textLabHashOpID,
		buttons: buttons,
	})
}

// textLabCopyText puts a result on the clipboard exactly as it is (the shared
// copy helper trims, which would change a text transform's leading spaces) and
// records it in the clipboard history.
func textLabCopyText(text, success string) {
	if text == "" {
		ShowToast("There is nothing to copy", ToastKindInfo)
		return
	}
	if err := clipboardSetText(text); err != nil {
		PlayErrorSound()
		ShowToast("Could not copy: "+firstLine(err.Error()), ToastKindWarning)
		return
	}
	clipPush(text, "Text lab")
	PlaySuccessSound()
	ShowToast(success, ToastKindSuccess)
}

// ── The text itself ───────────────────────────────────────────────────────

// textLabPasteAsk asks before a paste replaces a text that is already there; an
// empty screen has nothing to lose, so Y pastes straight away.
func textLabPasteAsk(config *Config) {
	if textLabUI.text == "" {
		textLabPaste()
		return
	}
	c := textLabCount(textLabUI.text)
	PlayActivateSound()
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Replace the text?",
		subtitle: textLabCountLine(c),
		icon:     "text",
		body:     "The text in this screen is not saved anywhere else. Keep leaves it as it is.",
		buttons: []tbxSheetButton{
			{label: "Keep"},
			{label: "Paste", primary: true, run: textLabPaste},
		},
	})
}

// textLabPaste replaces the text with the clipboard's, line breaks and all.
func textLabPaste() {
	text, err := pasteTextFromClipboard()
	if err != nil {
		ShowToast("Clipboard is unavailable: "+firstLine(err.Error()), ToastKindWarning)
		return
	}
	if text == "" {
		ShowToast("Nothing to paste", ToastKindInfo)
		return
	}
	cut := textLabSetText(text)
	textLabUI.nav.setFocus("input")
	PlaySuccessSound()
	if cut {
		textLabUI.notice = textLabPasteCutNotice
		ShowToast(textLabPasteCutNotice, ToastKindInfo)
		return
	}
	ShowToast("Pasted", ToastKindSuccess)
}

// textLabClearAsk asks before dropping a text that is not empty.
func textLabClearAsk(config *Config) {
	if textLabUI.text == "" {
		ShowToast("There is nothing to clear", ToastKindInfo)
		return
	}
	c := textLabCount(textLabUI.text)
	PlayActivateSound()
	tbxOpenSheet(config, tbxSheetSpec{
		title:    "Clear the text?",
		subtitle: textLabCountLine(c),
		icon:     "trash",
		body:     "The text in this screen is dropped. A copy on the clipboard can be pasted back.",
		buttons: []tbxSheetButton{
			{label: "Cancel"},
			{label: "Clear", run: textLabClear},
		},
	})
}

// textLabClear empties the text.
func textLabClear() {
	textLabSetText("")
	textLabUI.nav.setFocus("input")
	ShowToast("Text cleared", ToastKindInfo)
}

// ── Clicks, wheel and the footer ──────────────────────────────────────────

func textLabClick(mx, my int32, config *Config) bool {
	if tbxSheetVisible(config) {
		tbxSheetMouse(mx, my)
		return true
	}
	it, ok := textLabUI.nav.hit(mx, my)
	if !ok {
		return false
	}
	textLabUI.nav.focus = it.id
	textLabActivate(config, it.id)
	return true
}

func textLabWheel(y int32) bool {
	if y == 0 {
		return false
	}
	if tbxSheetVisible(appConfig) {
		if y > 0 {
			tbxSheetAction(tbxActUp)
		} else {
			tbxSheetAction(tbxActDown)
		}
		return true
	}
	textLabUI.nav.scrollBy(-y * 48)
	return true
}

// textLabFooterHints is the footer: what the focused row does.
func textLabFooterHints() []FooterHint {
	if tbxSheetVisible(appConfig) {
		return tbxSheetHints()
	}
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	switch {
	case textLabUI.nav.focus == "input":
		hints = append(hints,
			FooterHint{Button: "A", Label: "Edit"},
			FooterHint{Button: "Y", Label: "Paste"},
			FooterHint{Button: "X", Label: "Clear"},
		)
	case strings.HasPrefix(textLabUI.nav.focus, "op:password"):
		hints = append(hints,
			FooterHint{Button: "Left/Right", Label: "Length"},
			FooterHint{Button: "A", Label: "Generate"},
			FooterHint{Button: "Y", Label: "Paste"},
		)
	default:
		hints = append(hints,
			FooterHint{Button: "A", Label: "Run"},
			FooterHint{Button: "Y", Label: "Paste"},
		)
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

// ── The scene ─────────────────────────────────────────────────────────────

type textLabScene struct{ sceneBase }

func (textLabScene) render(r *sdl.Renderer, c *Config) bool {
	textLabRender(r, c)
	return true
}

func (textLabScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), textLabAction)
}

func (textLabScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), textLabAction)
}

func init() { registerScene(textLabScene{sceneBase{name: textLabSceneName}}) }
