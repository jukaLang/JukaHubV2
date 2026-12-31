package main

// jukalinux_clock.go — the tray clock's card.
//
// A desktop's clock is something you press. The shelf's clock opens a month
// view: the month and year, today's full date, a grid with today marked, and
// arrows to walk the months. The card is a read-only calendar apart from its
// four controls, so while it is up it owns the pad (jlxNavScope) and a press
// anywhere else dismisses it.
//
// It is not a second calendar app: JukaHub's own calendar popover keeps the
// synced events and the agenda. This card answers the two questions a desktop
// clock is asked — what time is it, and what day of the week is the 14th — and
// costs a frame only while it is open.

import (
	"strconv"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxClockOpen opens the clock card on this month from the shelf clock.
func jlxClockOpen() {
	jlxClockOpenFrom("tb:clock")
}

// jlxClockOpenFrom opens the clock card and remembers which clock control
// takes the focus again when the card closes.
func jlxClockOpenFrom(src string) {
	if jlx.screen != jlxScreenDesktop || jlxPrivacyCurtainActive() || jlx.taskView {
		return
	}
	if src == "" {
		src = "tb:clock"
	}
	jlx.clockReturn = src
	now := shotClock(time.Now())
	jlx.clockOpen = true
	jlxQuickLookReset()
	jlx.clockYear, jlx.clockMonth = now.Year(), now.Month()
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.notifyPanel = false
	jlx.controlCenter = false
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.focusID = "clock:prev"
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

// jlxClockClose puts the card away and gives the focus back to the clock that
// opened it.
func jlxClockClose() {
	if !jlx.clockOpen {
		return
	}
	jlx.clockOpen = false
	back := jlx.clockReturn
	if back == "" {
		back = "tb:clock"
	}
	jlx.focusID = back
	jlx.clockReturn = "tb:clock"
	jlx.navFocus = true
	PlayBackSound()
	frameMarkDirty()
}

// jlxClockShownMonth is the month the card is on: the saved one, or today's
// month before it has ever been set.
func jlxClockShownMonth() (int, time.Month) {
	if jlx.clockYear >= 1900 && jlx.clockYear <= 9999 &&
		jlx.clockMonth >= time.January && jlx.clockMonth <= time.December {
		return jlx.clockYear, jlx.clockMonth
	}
	now := shotClock(time.Now())
	return now.Year(), now.Month()
}

// jlxClockStep walks the card a month forward or back. The year follows the
// month, so December's next month is January of the year after it.
func jlxClockStep(delta int) {
	year, month := jlxClockShownMonth()
	month += time.Month(delta)
	for month < time.January {
		month += 12
		year--
	}
	for month > time.December {
		month -= 12
		year++
	}
	jlx.clockYear, jlx.clockMonth = year, month
	PlayNavSound()
	frameMarkDirty()
}

// jlxClockToday puts the card back on this month.
func jlxClockToday() {
	now := shotClock(time.Now())
	jlx.clockYear, jlx.clockMonth = now.Year(), now.Month()
	PlayActivateSound()
	frameMarkDirty()
}

// jlxClockArrow draws one of the month arrows. The whole square is the hit,
// not only the drawn chevron.
func jlxClockArrow(r *sdl.Renderer, L jlxPalette, id string, rect sdl.Rect, glyph string) {
	border := L.border
	if jlx.focusID == id {
		border = L.accent
	}
	jlxPanel(r, rect, jlxS(9), L.raised, border)
	inset := rect.W / 4
	iconDraw(r, glyph, sdl.Rect{X: rect.X + inset, Y: rect.Y + inset, W: rect.W - 2*inset, H: rect.H - 2*inset}, L.ink)
}

// jlxDrawClock paints the clock card over the whole desktop. It is drawn after
// the shelf, so its dismiss layer is the last hit under the pointer: a click
// anywhere but the card goes back to the desktop.
func jlxDrawClock(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || !jlx.clockOpen {
		return
	}
	m := jlxM()
	area := jlxWorkArea()
	jlxAddHit("clock:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlxClockClose()
	})
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 120})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})

	now := shotClock(time.Now())
	year, month := jlxClockShownMonth()
	pad, gap := m.pad, m.gap
	lineCap, lineLabel := m.lineH[jlxRoleCaption], m.lineH[jlxRoleLabel]
	controlH := m.btnH
	dateH := m.lineH[jlxRoleBody]
	// A cell is at least as tall as the day number it holds and wide enough
	// for a two-digit number at the largest text size.
	cellW := jlxS(44)
	if min := dateH + jlxS(20); cellW < min {
		cellW = min
	}
	if min := lineLabel + jlxS(12); cellW < min {
		cellW = min
	}
	if maxW := area.W - 4*pad; 7*cellW > maxW {
		cellW = maxW / 7
		if cellW < 1 {
			cellW = 1
		}
	}
	cellH := cellW
	// The height of everything above and below the grid, with no rows at all.
	fixedH := 2*pad + controlH + jlxS(4) + dateH + jlxS(6) + lineCap + jlxS(4) + jlxS(8) + controlH
	maxH := area.H - 2*pad
	if room := maxH - fixedH; room < 6*cellH {
		cellH = room / 6
		if min := lineLabel + jlxS(4); cellH < min {
			cellH = min
		}
	}
	h := fixedH + 6*cellH
	if h > maxH {
		h = maxH
	}
	w := 7*cellW + 4*pad
	x := area.X + area.W - w - pad
	if x < area.X+pad {
		x = area.X + pad
	}
	y := area.Y + area.H - h - pad
	if jlx.state.Taskbar == "top" {
		// The shelf is above the clock, so the card opens under it.
		y = area.Y + pad
	}
	if y < area.Y+pad {
		y = area.Y + pad
	}
	if y+h > area.Y+area.H-pad {
		y = area.Y + area.H - pad - h
	}

	jlxPanel(r, sdl.Rect{X: x + jlxS(5), Y: y + jlxS(7), W: w, H: h}, jlxS(18), sdl.Color{R: 0, G: 0, B: 0, A: 120}, sdl.Color{})
	jlxPanel(r, sdl.Rect{X: x, Y: y, W: w, H: h}, jlxS(18), L.surface, L.border)
	jlxAddHit("clock:card", sdl.Rect{X: x, Y: y, W: w, H: h}, false, nil)

	// The month's row: a square arrow on each shoulder, the name between.
	navY := y + pad
	prev := sdl.Rect{X: x + pad, Y: navY, W: controlH, H: controlH}
	next := sdl.Rect{X: x + w - pad - controlH, Y: navY, W: controlH, H: controlH}
	jlxClockArrow(r, L, "clock:prev", prev, "back")
	jlxClockArrow(r, L, "clock:next", next, "forward")
	jlxAddHit("clock:prev", prev, true, func(*Config) { jlxClockStep(-1) })
	jlxAddHit("clock:next", next, true, func(*Config) { jlxClockStep(1) })

	title := formatMonthYear(time.Date(year, month, 1, 0, 0, 0, 0, time.Local))
	titleX := prev.X + prev.W + gap
	titleRoom := next.X - gap - titleX
	title = jlxTruncateRaw(config, "heading", title, titleRoom)
	titleW := jlxTextWidthRaw(config, "heading", title)
	jlxTextRaw(r, config, "heading", title, L.ink, titleX+(titleRoom-titleW)/2, jlxMidY(navY, controlH, "heading"))

	// Today's full date, in the language and order the rest of JukaHub uses.
	dateY := navY + controlH + jlxS(4)
	date := jlxTruncateRaw(config, "body", formatDateLong(config, now), w-4*pad)
	dateW := jlxTextWidthRaw(config, "body", date)
	jlxTextRaw(r, config, "body", date, L.muted, x+(w-dateW)/2, dateY)

	// The weekday initials, Sunday first like the grid below them.
	weekY := dateY + dateH + jlxS(6)
	gridX := x + (w-7*cellW)/2
	for i := 0; i < 7; i++ {
		initial := formatWeekdayInitial(time.Weekday(i))
		iw := jlxTextWidthRaw(config, "caption", initial)
		jlxTextRaw(r, config, "caption", initial, L.muted, gridX+int32(i)*cellW+(cellW-iw)/2, weekY)
	}

	// The days. A month that starts late still has six rows to show, so the
	// arrows below never move between months.
	gridY := weekY + lineCap + jlxS(4)
	first := time.Date(year, month, 1, 0, 0, 0, 0, time.Local).Weekday()
	days := icsDaysIn(year, month)
	today := 0
	if year == now.Year() && month == now.Month() {
		today = now.Day()
	}
	for row := int32(0); row < 6; row++ {
		for col := int32(0); col < 7; col++ {
			day := int(row*7+col) - int(first) + 1
			if day < 1 || day > days {
				continue
			}
			cx := gridX + col*cellW
			cy := gridY + row*cellH
			ink := L.ink
			if col == 0 || col == 6 {
				// The weekend steps back, as on a calendar: still readable,
				// never the same weight as the week's own days.
				ink = L.muted
			}
			if day == today {
				dot := cellW / 2
				if dot > cellH {
					dot = cellH
				}
				jlxPanel(r, sdl.Rect{X: cx + (cellW-dot)/2, Y: cy + (cellH-dot)/2, W: dot, H: dot}, dot/2, L.accent, sdl.Color{})
				ink = jlxDarkInk
			}
			number := strconv.Itoa(day)
			nw := jlxTextWidthRaw(config, "label", number)
			jlxTextRaw(r, config, "label", number, ink, cx+(cellW-nw)/2, jlxMidY(cy, cellH, "label"))
		}
	}

	// Today and Close, at the card's own bottom corners.
	footY := gridY + 6*cellH + jlxS(8)
	todayW := jlxWinButtonW(config, "Today")
	closeW := jlxWinButtonW(config, "Close")
	jlxWinButton(r, config, L, "clock:today", sdl.Rect{X: x + 2*pad, Y: footY, W: todayW, H: controlH}, "Today", false, func(*Config) {
		jlxClockToday()
	})
	jlxWinButton(r, config, L, "clock:close", sdl.Rect{X: x + w - 2*pad - closeW, Y: footY, W: closeW, H: controlH}, "Close", false, func(*Config) {
		jlxClockClose()
	})
}
