package main

// jukalinux_quicklook.go — Quick Look, Files' preview card.
//
// macOS Quick Look shows what a file holds without opening it: press Space on
// the selected file and a card shows its first lines, or its size and date
// when there is nothing to read. JukaLinux's Quick Look is the same: Space on
// a Files row, or Quick Look in the Files window menu, opens a centred card
// over the desktop. A text file shows its first lines; a folder shows what is
// in it; a picture or any other file shows what it is, and Open hands it to
// the desktop's usual app. Space, Esc, B or a click outside closes it.
//
// The card owns the pad while it is up (jlxNavScope), as the clock card does,
// and it is never saved: a restart opens the desktop without it.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// jlxQuickLookMaxBytes is the largest file Quick Look reads for a preview.
	// A big file is described by its size instead of being loaded.
	jlxQuickLookMaxBytes = 128 << 10
	// jlxQuickLookMaxLines caps what a text or folder preview keeps, so a huge
	// log or folder costs one small string.
	jlxQuickLookMaxLines = 200
)

// jlxQuickLook is the preview card's state. It is a snapshot taken when the
// card opens: the file is not read again while the card is up.
type jlxQuickLook struct {
	open bool
	// win is the Files window the preview came from, and returnFocus the row
	// that had the focus, which gets it back when the card closes.
	win         int
	dir         string
	name        string
	returnFocus string
	icon        string
	title       string
	info        string
	// body is the preview's own text (file lines or folder entries), drawn as
	// written. note is the sentence shown when there is nothing to read.
	body string
	note string
}

// jlxQuickLookOpen previews one entry of a Files window.
func jlxQuickLookOpen(w *jlxWindow, entry jlxFileEntry) {
	if jlx.screen != jlxScreenDesktop || jlxPrivacyCurtainActive() || w == nil || w.files == nil {
		return
	}
	f := w.files
	f.mu.Lock()
	dir := f.dir
	f.mu.Unlock()
	path := filepath.Join(dir, entry.name)
	q := jlxQuickLook{
		open:        true,
		win:         w.id,
		dir:         dir,
		name:        entry.name,
		returnFocus: jlxQuickLookReturn(),
		icon:        jlxFileIcon(entry),
		title:       entry.name,
		info:        formatBytes(uint64(entry.size)) + " · " + entry.mod.Format("2006-01-02 15:04"),
	}
	switch {
	case entry.dir:
		q.icon = "folder"
		entries, err := os.ReadDir(path)
		if err != nil {
			q.info = uiT("Folder")
			q.note = "This folder cannot be read."
			break
		}
		q.info = pluralizeCount(len(entries), "item", "items")
		names := make([]string, 0, min(len(entries), jlxQuickLookMaxLines))
		for i, e := range entries {
			if i >= jlxQuickLookMaxLines {
				break
			}
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		if len(names) == 0 {
			q.note = "This folder is empty."
		} else {
			q.body = strings.Join(names, "\n")
		}
	case isImageExtension(filepath.Ext(entry.name)):
		q.icon = "image"
		q.note = "Open it to view the picture."
	case entry.size <= jlxQuickLookMaxBytes && jlxLooksLikeText(path):
		data, err := os.ReadFile(path)
		if err != nil {
			q.note = "This file cannot be read."
			break
		}
		q.body = jlxQuickLookText(string(data))
		if q.body == "" {
			q.note = "This file is empty."
		}
	default:
		q.note = "No preview for this file. Open it in its app."
	}
	jlx.quickLook = q
	// The card is the only surface in front: the shell's other menus close, as
	// they do when the clock card opens.
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.switcher.open = false
	jlx.taskView = false
	jlx.adjust = jlxAdjust{}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "ql:open"
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

// jlxQuickLookReturn is the focus to give back on close: not a menu row,
// which is gone by then.
func jlxQuickLookReturn() string {
	if strings.HasPrefix(jlx.focusID, "menu:") {
		return ""
	}
	return jlx.focusID
}

// jlxQuickLookText is the text a preview shows: the first jlxQuickLookMaxLines
// lines, with Windows line endings, tabs and invalid UTF-8 made harmless for
// the font renderer. A line is capped at 512 runes; the card truncates it to
// its own width again when drawn.
func jlxQuickLookText(data string) string {
	data = strings.ReplaceAll(data, "\r\n", "\n")
	data = strings.ReplaceAll(data, "\r", "\n")
	if !utf8.ValidString(data) {
		data = strings.ToValidUTF8(data, "?")
	}
	lines := strings.Split(data, "\n")
	if len(lines) > jlxQuickLookMaxLines {
		lines = lines[:jlxQuickLookMaxLines]
	}
	for i, line := range lines {
		line = strings.ReplaceAll(line, "\t", "    ")
		if r := []rune(line); len(r) > 512 {
			line = string(r[:512])
		}
		lines[i] = line
	}
	return strings.Join(lines, "\n")
}

// jlxQuickLookClose puts the card away and gives the Files row its focus back.
func jlxQuickLookClose() {
	if !jlx.quickLook.open {
		return
	}
	back := jlx.quickLook.returnFocus
	jlx.quickLook = jlxQuickLook{}
	if back != "" {
		jlx.focusID = back
	} else {
		jlxSetFocusDefault()
	}
	jlx.navFocus = true
	PlayBackSound()
	frameMarkDirty()
}

// jlxQuickLookReset clears the card without touching the focus: the desktop
// or another surface is taking the frame.
func jlxQuickLookReset() {
	if jlx.quickLook.open {
		jlx.quickLook = jlxQuickLook{}
	}
}

// jlxQuickLookActivate opens the previewed entry the way its Files row would:
// the folder in Files, a picture in JukaHub's viewer, text in the Text Editor.
func jlxQuickLookActivate(config *Config) {
	q := jlx.quickLook
	if !q.open {
		return
	}
	w := jlxWinByID(q.win)
	if w == nil || w.kind != jlxWinFiles || w.files == nil {
		jlxQuickLookClose()
		return
	}
	row := -1
	for i, e := range jlxFilesView(w.files) {
		if e.name == q.name {
			row = i
			break
		}
	}
	jlxQuickLookReset()
	if row < 0 {
		jlxSetFocusDefault()
		frameMarkDirty()
		return
	}
	jlx.focusID = jlxWinID(w, "row:"+fmt.Sprint(row))
	jlxFilesOpenEntry(w, config, row)
	frameMarkDirty()
}

// jlxDrawQuickLook paints the card over the desktop. Its dismiss layer is the
// last hit under the pointer except for the card itself, so a click anywhere
// else goes back to the desktop, as a click outside the clock card does.
func jlxDrawQuickLook(r *sdl.Renderer, config *Config, L jlxPalette) {
	q := &jlx.quickLook
	if r == nil || !q.open {
		return
	}
	m := jlxM()
	jlxAddHit("ql:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlxQuickLookClose()
	})
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 140})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})

	area := jlxWorkArea()
	pad := m.pad
	w := jlxS(640)
	if maxW := screenWidth - 4*pad; w > maxW {
		w = maxW
	}
	if w < 4*pad {
		w = screenWidth
	}
	h := jlxS(440)
	if maxH := screenHeight - 4*pad; h > maxH {
		h = maxH
	}
	if h < m.btnH+4*pad {
		h = screenHeight - 2*pad
	}
	x := area.X + (area.W-w)/2
	y := area.Y + (area.H-h)/2
	if x < pad {
		x = pad
	}
	if y < pad {
		y = pad
	}
	card := sdl.Rect{X: x, Y: y, W: w, H: h}
	jlxPanel(r, sdl.Rect{X: x + jlxS(5), Y: y + jlxS(7), W: w, H: h}, jlxS(18), sdl.Color{R: 0, G: 0, B: 0, A: 120}, sdl.Color{})
	jlxPanel(r, card, jlxS(18), L.surface, L.border)
	jlxAddHit("ql:card", card, false, nil)

	// Head: the file's icon, its name and one line about it.
	iconSize := m.icon + jlxS(8)
	iconY := y + pad + (m.lineH[jlxRoleTitle]-iconSize)/2
	if iconY < y+pad {
		iconY = y + pad
	}
	iconDraw(r, q.icon, sdl.Rect{X: x + 2*pad, Y: iconY, W: iconSize, H: iconSize}, L.accent)
	textX := x + 3*pad + iconSize
	room := x + w - 2*pad - textX
	if room < 0 {
		room = 0
	}
	title := jlxTruncateRaw(config, "title", q.title, room)
	jlxTextRaw(r, config, "title", title, L.ink, textX, y+pad)
	infoY := y + pad + m.lineH[jlxRoleTitle] + jlxS(2)
	if q.info != "" {
		jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", q.info, room), L.muted, textX, infoY)
	}

	// Open and Close at the card's bottom corners.
	btnY := y + h - pad - m.btnH
	openW := jlxWinButtonW(config, "Open")
	closeW := jlxWinButtonW(config, "Close")
	if openW+closeW+m.gap > w-4*pad {
		roomW := (w - 4*pad - m.gap) / 2
		if roomW < jlxS(48) {
			roomW = jlxS(48)
		}
		openW, closeW = roomW, roomW
	}
	jlxWinButton(r, config, L, "ql:open", sdl.Rect{X: x + w - 2*pad - closeW - m.gap - openW, Y: btnY, W: openW, H: m.btnH}, "Open", true, func(c *Config) {
		jlxQuickLookActivate(c)
	})
	jlxWinButton(r, config, L, "ql:close", sdl.Rect{X: x + w - 2*pad - closeW, Y: btnY, W: closeW, H: m.btnH}, "Close", false, func(*Config) {
		jlxQuickLookClose()
	})

	// The preview's own lines, or the sentence that says why there are none.
	bodyTop := infoY + m.lineH[jlxRoleCaption] + pad
	bodyBottom := btnY - pad
	lh := m.lineH[jlxRoleBody]
	if bodyBottom-bodyTop < lh {
		return
	}
	bodyX := x + 2*pad
	bodyW := w - 4*pad
	if q.body != "" {
		lines := strings.Split(q.body, "\n")
		maxLines := int((bodyBottom - bodyTop) / lh)
		for i := 0; i < len(lines) && i < maxLines; i++ {
			line := jlxTruncateRaw(config, "body", lines[i], bodyW)
			jlxTextRaw(r, config, "body", line, L.ink, bodyX, bodyTop+int32(i)*lh)
		}
		return
	}
	if q.note != "" {
		jlxWrappedText(r, config, "body", q.note, L.muted, bodyX, bodyTop, bodyW, 4)
	}
}
