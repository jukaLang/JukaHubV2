package main

// jland_overlay.go — the always-on chat in the top-left corner of the world:
// a see-through black panel of small lines, the name beside each message. It
// reads the session's feed while one runs and the community channel without
// one, so someone playing alone still sees what is being said.

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

const (
	jlandOverlayRows    = 8   // lines on screen
	jlandOverlayWraps   = 3   // lines one message may take
	jlandOverlayRefresh = 500 // ms between readings of the chat
	jlandOverlayPad     = 8   // inside the panel
	jlandOverlayMargin  = 10  // from the view's corner
	jlandOverlayMaxW    = 460 // on a wide view
)

// jlandChatOverlayRow is one drawn line. Name is empty on a message's
// continuation lines.
type jlandChatOverlayRow struct {
	Name, Text    string
	X, Y, TextX   int32
	FromCommunity bool
}

func jlandChatOverlayFill() sdl.Color { return sdl.Color{A: 110} }

func jlandOverlayClean(s string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s))
}

// jlandChatOverlayLines is the newest messages, oldest first. The chat is read
// at most every jlandOverlayRefresh, not every frame.
func jlandChatOverlayLines(now uint64) []jlandChatLine {
	sig := fmt.Sprint(jlandNet.active(), len(jlandNet.chat), jlandCloudChatCount())
	if jlandUI.overlayAt != 0 && sig == jlandUI.overlaySig && now-jlandUI.overlayAt < jlandOverlayRefresh {
		return jlandUI.overlayLines
	}
	lines := jlandChatLogLines()
	if len(lines) > jlandOverlayRows {
		lines = lines[len(lines)-jlandOverlayRows:]
	}
	for i := range lines {
		lines[i].Name = jlandOverlayClean(lines[i].Name)
		lines[i].Text = jlandOverlayClean(lines[i].Text)
	}
	jlandUI.overlayAt, jlandUI.overlaySig, jlandUI.overlayLines = max(now, 1), sig, lines
	return lines
}

// jlandChatOverlayLayout places the lines at the view's top-left. Older
// messages give way to newer ones when they do not all fit.
func jlandChatOverlayLayout(font *ttf.Font, view sdl.Rect, lines []jlandChatLine) (sdl.Rect, []jlandChatOverlayRow) {
	if font == nil || len(lines) == 0 {
		return sdl.Rect{}, nil
	}
	lineH := int32(font.Height()) + 2
	maxW := min(int32(jlandOverlayMaxW), view.W/2)
	fit := min(jlandOverlayRows, int((view.H-2*jlandOverlayMargin-2*jlandOverlayPad)/lineH))
	inner := maxW - 2*jlandOverlayPad
	if fit <= 0 || inner <= 0 {
		return sdl.Rect{}, nil
	}
	var rows []jlandChatOverlayRow
	// Newest first, whole messages only (the newest may be cut to fit).
	for i := len(lines) - 1; i >= 0 && len(rows) < fit; i-- {
		line := lines[i]
		name := line.Name
		if name != "" {
			name = ellipsize(font, name, inner*2/5)
		}
		nameW := int32(0)
		if name != "" {
			w, _ := measureText(font, name+"  ")
			nameW = w
		}
		text := jlandChatLineLabel(line.Text, line)
		// The first line shares its row with the name; the rest wrap at the
		// full width.
		first := wrapTextLinesRaw(font, text, inner-nameW, jlandOverlayWraps)
		if len(first) == 0 {
			continue
		}
		parts := first[:1]
		if len(first) > 1 {
			rest := strings.TrimSpace(strings.TrimPrefix(text, first[0]))
			parts = append(parts, wrapTextLinesRaw(font, rest, inner, jlandOverlayWraps-1)...)
		}
		if len(rows)+len(parts) > fit {
			if len(rows) > 0 {
				break
			}
			parts = parts[:fit]
		}
		msg := make([]jlandChatOverlayRow, len(parts))
		for j, part := range parts {
			msg[j] = jlandChatOverlayRow{Text: part, FromCommunity: line.Source == "discord"}
		}
		msg[0].Name = name
		rows = append(msg, rows...)
	}
	if len(rows) == 0 {
		return sdl.Rect{}, nil
	}
	panel := sdl.Rect{X: view.X + jlandOverlayMargin, Y: view.Y + jlandOverlayMargin, H: int32(len(rows))*lineH + 2*jlandOverlayPad}
	widest := int32(0)
	for j := range rows {
		row := &rows[j]
		row.X, row.Y = panel.X+jlandOverlayPad, panel.Y+jlandOverlayPad+int32(j)*lineH
		row.TextX = row.X
		if row.Name != "" {
			w, _ := measureText(font, row.Name+"  ")
			row.TextX += w
		}
		tw, _ := measureText(font, row.Text)
		widest = max(widest, row.TextX+tw-row.X)
	}
	panel.W = min(widest+2*jlandOverlayPad, maxW)
	return panel, rows
}

// jlandDrawChatOverlay draws the panel.
func jlandDrawChatOverlay(r *sdl.Renderer, config *Config, font *ttf.Font, view sdl.Rect) {
	lines := jlandChatOverlayLines(sdl.GetTicks64())
	// The layout is rebuilt only when its inputs changed: the chat's lines
	// (they change with overlayAt and overlaySig), the view it sits in and the
	// font it is wrapped in. Between rebuilds the panel and its rows are
	// reused whole.
	ui := &jlandUI
	if ui.layoutAt != ui.overlayAt || ui.layoutSig != ui.overlaySig ||
		ui.layoutView != view || ui.layoutFont != font {
		ui.layoutPanel, ui.layoutRows = jlandChatOverlayLayout(font, view, lines)
		ui.layoutAt, ui.layoutSig = ui.overlayAt, ui.overlaySig
		ui.layoutView, ui.layoutFont = view, font
	}
	panel, rows := ui.layoutPanel, ui.layoutRows
	if len(rows) == 0 {
		return
	}
	fillRoundedRect(r, panel.X, panel.Y, panel.W, panel.H, 10, jlandChatOverlayFill())
	white := sdl.Color{R: 240, G: 244, B: 250, A: 255}
	for _, row := range rows {
		if row.Name != "" {
			ink := sdl.Color{R: 120, G: 220, B: 255, A: 255}
			if row.FromCommunity {
				ink = glassAccent()
			}
			renderText(r, config, font, row.Name, ink, row.X, row.Y)
		}
		renderText(r, config, font, row.Text, white, row.TextX, row.Y)
	}
}
