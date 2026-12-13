package main

// jukalinux_themes.go — the Themes window.
//
// The desktop used to have one switch: dark or light (F2). The Themes window
// is the fuller answer: every look the shell knows, each with a miniature of
// its own palette, picked with A and applied at once. It is a list like
// Settings, so it uses the window manager's row controls ("row:<n>", D-pad
// and L2/R2) and each row's act writes the choice to the signed-in user.
//
// F2 keeps its quick dark/light flip (jlxToggleTheme); the six looks live
// here. The palette definitions themselves are in jukalinux.go.

import (
	"fmt"
	"strconv"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxOpenThemes opens the Themes window, or brings the open one forward and
// puts the highlight on the theme in use.
func jlxOpenThemes(config *Config) {
	jlxOpenThemesAt(config, "")
}

// jlxOpenThemesAccent is Settings' Accent row: the same window, with the
// highlight on the accent chips instead of the theme list.
func jlxOpenThemesAccent(config *Config) {
	jlxOpenThemesAt(config, "accent")
}

func jlxOpenThemesAt(config *Config, part string) {
	w := jlxWinOpenSingle(jlxWinThemes, "themes", "Themes", "palette", 720, 600, 420, 280)
	if w == nil {
		return
	}
	if w.focus == "" || part == "accent" {
		target := "row:" + strconv.Itoa(jlxThemeIndex(jlxThemeName()))
		if part == "accent" {
			target = "accent:" + jlxAccentName()
		}
		w.focus = jlxWinID(w, target)
		if jlxActiveWindow() == w {
			jlx.focusID = w.focus
			jlx.navFocus = true
		}
	}
	frameMarkDirty()
}

func jlxDrawThemes(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	note := uiT("The look of the desk, its shelf and every window.")
	count := fmt.Sprintf(uiT("%d themes"), len(jlxThemeOrder))
	countW := jlxTextWidth(config, "caption", count)
	noteW := body.W - 2*m.pad - countW - m.gap
	if noteW < body.W/2 {
		noteW = body.W / 2
	}
	top := jlxWrappedText(r, config, "caption", note, L.muted, body.X+m.pad, body.Y+m.pad, noteW, 2) + m.gap
	if countW < body.W {
		jlxRightText(r, config, "caption", count, L.muted, body.X+body.W-m.pad, body.Y+m.pad)
	}
	top = jlxDrawAccentBar(r, config, L, w, sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad}) + m.gap

	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	swW := jlxS(84)
	if swW > list.W/3 {
		swW = list.W / 3
	}
	// The description takes as many lines as it needs under the name, up to
	// four. The number is measured, not a fixed width: at half of a Brick's
	// panel with large text, one or two lines cut the longer descriptions.
	checkW := m.icon + m.gap
	textRoom := list.W - m.pad - (m.pad + swW + m.pad) - m.pad - checkW
	descLines := 1
	if captionFont := jlxFont(config, "caption"); captionFont != nil {
		for _, key := range jlxThemeOrder {
			n := len(wrapTextLinesRaw(captionFont, jlxThemeDescription(key), textRoom, 99))
			if n > descLines {
				descLines = n
			}
		}
	}
	if descLines > 4 {
		descLines = 4
	}
	narrow := descLines > 1
	rowH := m.row2H + m.gap
	if narrow {
		rowH += int32(descLines-1) * (m.lineH[jlxRoleCaption] + jlxS(4))
	}
	// Six looks do not fill a tall window. Let the rows grow into it, up to a
	// size where the miniature still reads, instead of leaving a dead half.
	if fit := list.H / int32(len(jlxThemeOrder)); fit > rowH {
		rowH = fit
		if max := jlxS(104); rowH > max {
			rowH = max
		}
	}
	first, last := jlxListWindow(w, len(jlxThemeOrder), int(list.H/rowH))
	current := jlxThemeName()
	lhBody, lhCap := m.lineH[jlxRoleBody], m.lineH[jlxRoleCaption]
	descH := lhCap
	if narrow {
		descH = int32(descLines)*lhCap + int32(descLines-1)*jlxS(4)
	}
	for i := first; i < last; i++ {
		key := jlxThemeOrder[i]
		// The miniature is what choosing this row gives, so it carries the
		// accent that is on now; the theme still owns its backdrop and ink.
		p := jlxPaletteWithAccent(jlxPaletteFor(key), key, jlxAccentName())
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		rect := sdl.Rect{X: list.X, Y: list.Y + int32(i-first)*rowH, W: list.W - m.pad, H: rowH - m.gap}
		selected := current == key
		fill, border := L.raised, L.border
		if selected {
			fill = jlxMix(L.raised, L.accent, 0.10)
			border = L.accent
		}
		if jlx.focusID == id {
			border = L.accent
		}
		jlxPanel(r, rect, m.radius, fill, border)

		sw := sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad, W: swW, H: rect.H - 2*m.pad}
		jlxThemeSwatch(r, sw, p)

		checkW := int32(0)
		if selected {
			checkW = m.icon + m.gap
		}
		tx := sw.X + sw.W + m.pad
		room := rect.X + rect.W - m.pad - checkW - tx
		ty := rect.Y + (rect.H-lhBody-descH)/2
		jlxTextRaw(r, config, "body", jlxTruncateRaw(config, "body", jlxThemeLabel(key), room), L.ink, tx, ty)
		desc := jlxThemeDescription(key)
		if narrow {
			jlxWrappedText(r, config, "caption", desc, L.muted, tx, ty+lhBody, room, descLines)
		} else {
			jlxTextRaw(r, config, "caption", jlxTruncateRaw(config, "caption", desc, room), L.muted, tx, ty+lhBody)
		}
		if selected {
			iconDraw(r, "check", sdl.Rect{X: rect.X + rect.W - m.pad - m.icon, Y: rect.Y + (rect.H-m.icon)/2, W: m.icon, H: m.icon}, L.accent)
		}
		jlxAddHit(id, rect, true, func(c *Config) { jlxThemeApply(c, key) })
	}
	jlxScrollMark(r, L, list, first, last-first, len(jlxThemeOrder))
}

// jlxDrawAccentBar is the row of accent chips under the window's note. Each
// chip previews the accent on the current theme, so the same choice can look
// different on paper and on navy before it is pressed. It returns the bottom
// of the row.
func jlxDrawAccentBar(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, area sdl.Rect) int32 {
	m := jlxM()
	if area.W <= 0 {
		return area.Y
	}
	theme, current := jlxThemeName(), jlxAccentName()
	label := uiT("Accent")
	labelLine := jlxMidY(area.Y, m.lineH[jlxRoleCaption], "caption")
	jlxText(r, config, "caption", label, L.muted, area.X, labelLine)
	if room := area.W - jlxTextWidth(config, "caption", label) - m.pad; room > 0 {
		if value := jlxAccentLabel(current); jlxTextWidth(config, "caption", value) < room {
			jlxRightText(r, config, "caption", value, L.muted, area.X+area.W, labelLine)
		}
	}

	swY := area.Y + m.lineH[jlxRoleCaption] + m.gap
	swH := m.rowH
	if swH < jlxS(24) {
		swH = jlxS(24)
	}
	n := int32(len(jlxAccentList))
	swW := (area.W - (n-1)*m.gap) / n
	if swW < jlxS(22) {
		swW = jlxS(22)
	}
	for i, spec := range jlxAccentList {
		key := spec.key
		id := jlxWinID(w, "accent:"+key)
		rect := sdl.Rect{X: area.X + int32(i)*(swW+m.gap), Y: swY, W: swW, H: swH}
		if rect.X+rect.W > area.X+area.W {
			break
		}
		pair := jlxAccentSwatch(theme, key)
		border := L.border
		if jlx.focusID == id {
			border = L.ink
		}
		jlxPanel(r, rect, jlxS(10), pair.primary, border)
		// The secondary runs as a foot under the chip, the way it runs into
		// the primary along the brand rule.
		stripH := rect.H / 5
		if stripH < 3 {
			stripH = 3
		}
		jlxSetColor(r, pair.secondary)
		_ = r.FillRect(&sdl.Rect{X: rect.X + 2, Y: rect.Y + rect.H - stripH - 1, W: rect.W - 4, H: stripH})
		if key == current {
			size := rect.H * 2 / 5
			iconDraw(r, "check", sdl.Rect{X: rect.X + (rect.W-size)/2, Y: rect.Y + (rect.H-size)/2, W: size, H: size}, contrastText(pair.primary))
		}
		jlxAddHit(id, rect, true, func(c *Config) { jlxAccentApply(c, key) })
	}
	return swY + swH
}

// jlxThemeSwatch is a theme in miniature: its backdrop, a window with the
// raised surface and a title bar, and the accent rule and text bars that tell
// one look from another at a glance.
func jlxThemeSwatch(r *sdl.Renderer, rect sdl.Rect, p jlxPalette) {
	if r == nil || rect.W < jlxS(24) || rect.H < jlxS(18) {
		return
	}
	jlxPanel(r, rect, jlxS(8), p.bg, p.border)
	inner := sdl.Rect{X: rect.X + jlxS(4), Y: rect.Y + jlxS(4), W: rect.W - jlxS(8), H: rect.H - jlxS(8)}
	if inner.W < jlxS(12) || inner.H < jlxS(12) {
		return
	}
	titleH := inner.H / 4
	if titleH < 3 {
		titleH = 3
	}
	jlxPanel(r, sdl.Rect{X: inner.X, Y: inner.Y, W: inner.W, H: titleH}, jlxS(4), p.surface2, p.border)
	jlxBrandRule(r, sdl.Rect{X: inner.X + 1, Y: inner.Y + titleH - 1, W: inner.W - 2, H: 1}, p)

	body := sdl.Rect{X: inner.X + inner.W/8, Y: inner.Y + titleH + inner.H/8, W: inner.W * 3 / 4, H: inner.H - titleH - inner.H/4}
	if body.W < jlxS(8) || body.H < jlxS(6) {
		return
	}
	jlxPanel(r, body, jlxS(4), p.surface, p.border)
	line := body.H / 4
	if line < 2 {
		line = 2
	}
	bars := []struct {
		c   sdl.Color
		y   int32
		len int32
	}{
		{p.ink, body.Y + line/2, body.W * 3 / 5},
		{p.muted, body.Y + line*3/2, body.W * 2 / 5},
		{p.accent, body.Y + line*5/2, body.W / 2},
	}
	for _, b := range bars {
		jlxSetColor(r, b.c)
		_ = r.FillRect(&sdl.Rect{X: body.X + body.W/6, Y: b.y, W: b.len, H: line})
	}
}
