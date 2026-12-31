package main

// jukalinux_clockapp.go — the Clock window.
//
// A live analog face with the digital time and date under it, plus a small
// focus timer. It is the desktop's own clock app: the top bar and shelf still
// keep the quick glance, while this window is for sitting down with a timer.
// The second hand and a running timer ask the frame loop for a new frame once
// a second, so an idle desktop with no Clock window open costs nothing.

import (
	"fmt"
	"math"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

type jlxClockApp struct {
	timerEnd   time.Time
	timerTotal time.Duration
	announced  bool
}

func (c *jlxClockApp) running(now time.Time) bool {
	return c != nil && !c.timerEnd.IsZero() && now.Before(c.timerEnd)
}

func (c *jlxClockApp) remaining(now time.Time) time.Duration {
	if c == nil || c.timerEnd.IsZero() {
		return 0
	}
	left := c.timerEnd.Sub(now)
	if left < 0 {
		return 0
	}
	return left
}

func (c *jlxClockApp) start(d time.Duration, now time.Time) {
	c.timerEnd = now.Add(d)
	c.timerTotal = d
	c.announced = false
}

func (c *jlxClockApp) stop() {
	c.timerEnd = time.Time{}
	c.timerTotal = 0
	c.announced = false
}

func jlxOpenClockApp(config *Config) {
	w := jlxWinOpenSingle(jlxWinClockApp, "clock", "Clock", "clock", 420, 520, 260, 360)
	if w == nil {
		return
	}
	if w.clockApp == nil {
		w.clockApp = &jlxClockApp{}
	}
	frameMarkDirty()
}

// jlxClockLine paints one straight segment with enough thickness to read on a
// small screen. SDL has no thick-line call, so it draws a few parallel lines.
func jlxClockLine(r *sdl.Renderer, x1, y1, x2, y2, thick int32, col sdl.Color) {
	if thick < 1 {
		thick = 1
	}
	dx, dy := float64(x2-x1), float64(y2-y1)
	l := math.Hypot(dx, dy)
	if l == 0 {
		return
	}
	px, py := -dy/l, dx/l
	jlxSetColor(r, col)
	for i := -(thick - 1) / 2; i <= thick/2; i++ {
		ox, oy := int32(math.Round(px*float64(i))), int32(math.Round(py*float64(i)))
		_ = r.DrawLine(x1+ox, y1+oy, x2+ox, y2+oy)
	}
}

// jlxClockHand draws one hand from the centre at angle, clockwise from 12.
func jlxClockHand(r *sdl.Renderer, cx, cy int32, angle float64, length, thick int32, col sdl.Color) {
	ex := cx + int32(math.Round(float64(length)*math.Sin(angle)))
	ey := cy - int32(math.Round(float64(length)*math.Cos(angle)))
	jlxClockLine(r, cx, cy, ex, ey, thick, col)
}

func jlxDrawClockApp(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	if w.clockApp == nil {
		w.clockApp = &jlxClockApp{}
	}
	c := w.clockApp
	realNow := time.Now()
	now := shotClock(realNow)

	// A finished focus timer says so once, then goes back to the presets.
	if !c.timerEnd.IsZero() && !realNow.Before(c.timerEnd) {
		if !c.announced {
			c.announced = true
			jlxNotice(uiT("Focus timer finished."), false)
			PlaySuccessSound()
		}
		c.stop()
	}

	pad, gap := m.pad, m.gap
	lhLabel := m.lineH[jlxRoleLabel]
	lhTitle := m.lineH[jlxRoleTitle]
	lhBody := m.lineH[jlxRoleBody]
	// The timer owns the bottom of the window; the clock sits above it.
	timerH := lhLabel + gap + m.btnH
	mainBottom := body.Y + body.H - pad - timerH - gap
	digH := lhTitle + lhBody + gap
	clockTop := body.Y + pad
	clockRoom := mainBottom - clockTop - digH - 2*gap
	radius := (body.W - 2*pad) / 2
	if byHeight := clockRoom / 2; byHeight < radius {
		radius = byHeight
	}
	if radius < jlxS(34) {
		radius = jlxS(34)
	}
	cx := body.X + body.W/2
	cy := clockTop + radius + gap

	// The face: a soft disc, a crisp rim and a faint inner accent ring.
	fillCircle(r, cx, cy, radius, L.surface2)
	drawCircleRing(r, cx, cy, radius, L.border)
	if radius > jlxS(54) {
		drawCircleRing(r, cx, cy, radius-jlxS(5), jlxMix(L.border, L.accent, 0.35))
	}
	// Hour ticks: the quarters are longer and take the accent.
	for i := 0; i < 12; i++ {
		ang := float64(i) * 2 * math.Pi / 12
		inner, outer := radius-jlxS(8), radius-jlxS(3)
		thick := jlxS(2)
		col := L.muted
		if i%3 == 0 {
			inner, thick, col = radius-jlxS(13), jlxS(3), L.accent
		}
		x1 := cx + int32(math.Round(float64(inner)*math.Sin(ang)))
		y1 := cy - int32(math.Round(float64(inner)*math.Cos(ang)))
		x2 := cx + int32(math.Round(float64(outer)*math.Sin(ang)))
		y2 := cy - int32(math.Round(float64(outer)*math.Cos(ang)))
		jlxClockLine(r, x1, y1, x2, y2, thick, col)
	}

	// Hands. The hour hand follows the minutes and the minute hand the
	// seconds, so the face moves smoothly rather than jumping at each tick.
	sec := float64(now.Second()) + float64(now.Nanosecond())/1e9
	min := float64(now.Minute()) + sec/60
	hour := float64(now.Hour()%12) + min/60
	jlxClockHand(r, cx, cy, hour*2*math.Pi/12, radius*46/100, jlxS(5), L.ink)
	jlxClockHand(r, cx, cy, min*2*math.Pi/60, radius*68/100, jlxS(3), L.ink)
	jlxClockHand(r, cx, cy, sec*2*math.Pi/60, radius*78/100, jlxS(1), L.accent)
	fillCircle(r, cx, cy, jlxS(4), L.accent)

	// Digital time and date.
	timeText := now.Format("15:04")
	timeY := cy + radius + gap
	timeW := jlxTextWidthRaw(config, "title", timeText)
	if timeW > body.W-2*pad {
		timeText = jlxTruncateRaw(config, "title", timeText, body.W-2*pad)
		timeW = jlxTextWidthRaw(config, "title", timeText)
	}
	jlxTextRaw(r, config, "title", timeText, L.ink, cx-timeW/2, timeY)
	date := formatDateLong(config, now)
	date = jlxTruncateRaw(config, "body", date, body.W-2*pad)
	dateW := jlxTextWidthRaw(config, "body", date)
	jlxTextRaw(r, config, "body", date, L.muted, cx-dateW/2, timeY+lhTitle)

	// Focus timer at the bottom.
	timerTop := body.Y + body.H - pad - timerH
	if c.running(realNow) {
		left := c.remaining(realNow)
		// Round up so a fresh 25-minute timer shows 25:00, not 24:59.
		secs := int((left + time.Second - 1) / time.Second)
		label := fmt.Sprintf("%s  ·  %02d:%02d", uiT("Focus timer"), secs/60, secs%60)
		label = jlxTruncateRaw(config, "label", label, body.W-2*pad)
		lw := jlxTextWidthRaw(config, "label", label)
		jlxTextRaw(r, config, "label", label, L.ink, cx-lw/2, timerTop)
		stopW := jlxWinButtonW(config, uiT("Stop"))
		btn := sdl.Rect{X: cx - stopW/2, Y: timerTop + lhLabel + gap, W: stopW, H: m.btnH}
		jlxWinButton(r, config, L, jlxWinID(w, "timer:stop"), btn, uiT("Stop"), false, func(*Config) {
			c.stop()
			PlayBackSound()
			frameMarkDirty()
		})
		requestFrameEvery(500)
		return
	}

	hint := uiT("Focus timer")
	hw := jlxTextWidthRaw(config, "label", hint)
	jlxTextRaw(r, config, "label", hint, L.muted, cx-hw/2, timerTop)

	type preset struct {
		label string
		d     time.Duration
	}
	presets := []preset{
		{uiT("5 min"), 5 * time.Minute},
		{uiT("15 min"), 15 * time.Minute},
		{uiT("25 min"), 25 * time.Minute},
	}
	if m.compact {
		// On a compact panel there may not be room for three full words.
		presets[0].label, presets[1].label, presets[2].label = uiT("5m"), uiT("15m"), uiT("25m")
	}
	widths := make([]int32, len(presets))
	total := int32(0)
	for i, p := range presets {
		widths[i] = jlxWinButtonW(config, p.label)
		total += widths[i]
		if i > 0 {
			total += gap
		}
	}
	if total > body.W-2*pad {
		// Last resort on a very narrow window: only the two useful lengths.
		presets = presets[:2]
		widths = widths[:2]
		total = widths[0] + gap + widths[1]
	}
	x := cx - total/2
	for i, p := range presets {
		btn := sdl.Rect{X: x, Y: timerTop + lhLabel + gap, W: widths[i], H: m.btnH}
		p := p
		jlxWinButton(r, config, L, jlxWinID(w, "timer:"+fmt.Sprintf("%d", int(p.d/time.Minute))), btn, p.label, i == len(presets)-1, func(*Config) {
			c.start(p.d, time.Now())
			PlayActivateSound()
			frameMarkDirty()
		})
		x += widths[i] + gap
	}
	// Keep the face and its second hand moving once a second.
	requestFrameEvery(1000)
}
