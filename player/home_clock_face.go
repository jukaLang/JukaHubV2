package main

// home_clock_face.go — the Home clock widget's optional analog face
// (ROADMAP_LOG.md, ZyperOS). The digital face stays the default; Analog draws
// a round dial with the date beneath it (and the next alarm when one is
// armed). The choice is Custom "homeClockFace": "digital" or "analog".

import (
	"math"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	homeClockFaceKey     = "homeClockFace"
	homeClockFaceDigital = "digital"
	homeClockFaceAnalog  = "analog"
)

// homeClockAnalog reports whether the Home clock widget draws the analog face.
func homeClockAnalog(c *Config) bool {
	if c == nil || c.Variables.Custom == nil {
		return false
	}
	v, _ := c.Variables.Custom[homeClockFaceKey].(string)
	return strings.ToLower(strings.TrimSpace(v)) == homeClockFaceAnalog
}

// homeClockFaceRow is Settings → Theme & look → Home clock face.
func homeClockFaceRow() setRow {
	return setRow{
		ID: homeClockFaceKey, Label: "Home clock face", Kind: setKindChoice,
		Detail: setStatic("The Home clock widget: digital time, or an analog dial with the date beneath"),
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: homeClockFaceDigital, Label: "Digital", Note: "The time and the date as they show today"},
				{Value: homeClockFaceAnalog, Label: "Analog", Note: "A round dial with the date beneath"},
			}
		},
		Current: func(c *Config) int {
			if homeClockAnalog(c) {
				return 1
			}
			return 0
		},
		Choose: func(c *Config, value string) {
			face, label := homeClockFaceDigital, "Digital"
			if value == homeClockFaceAnalog {
				face, label = homeClockFaceAnalog, "Analog"
			}
			setStoreString(c, homeClockFaceKey, face)
			saveUserConfigDebounced(userConfigFromVariables(c))
			setToast("Home clock face: " + label)
		},
	}
}

// hwpAnalogHand draws one clock hand from the centre at angle degrees clockwise
// from twelve, with a little thickness so it reads on the glass card.
func hwpAnalogHand(r *sdl.Renderer, cx, cy int32, angle, length float64, width int32, ink sdl.Color) {
	end := clockHandEnd(float64(cx), float64(cy), length, angle)
	dx, dy := end.X-float64(cx), end.Y-float64(cy)
	l := math.Hypot(dx, dy)
	if l == 0 {
		return
	}
	px, py := -dy/l, dx/l
	r.SetDrawColor(ink.R, ink.G, ink.B, ink.A)
	half := width / 2
	for i := -half; i <= half; i++ {
		ox := int32(math.Round(px * float64(i)))
		oy := int32(math.Round(py * float64(i)))
		_ = r.DrawLine(cx+ox, cy+oy, int32(math.Round(end.X))+ox, int32(math.Round(end.Y))+oy)
	}
}

// hwpDrawAnalogClock paints the analog clock widget: the round dial, the
// date beneath it, and the next alarm under the date when one is armed. The
// dial and date are sized to the tile (small, wide or tall), and the hands
// are the same angles the clock faces use (clockHandAngles).
func (h *HomeLayout) hwpDrawAnalogClock(renderer *sdl.Renderer, f hwpFonts, b hwpBox, c *hwpClockText, now time.Time, focused bool) {
	in := b.inner
	shown := shotClock(now)
	hourAngle, minuteAngle, _ := clockHandAngles(shown)

	date := c.short
	dateFont := f.meta
	if b.tall {
		date = c.long
		dateFont = f.card
	} else if b.wide {
		date = c.long
		dateFont = f.tile
	}
	gap := scaleY(6, h.Height)
	dateH := int32(dateFont.Height())
	alarmH := int32(0)
	if c.alarm != "" {
		alarmH = gap + int32(f.small.Height())
	}
	chip := sleepTimerHomeChip()
	chipH := int32(0)
	if chip != "" {
		chipH = gap + int32(f.small.Height())
	}
	availH := in.H - dateH - gap - alarmH - chipH
	size := min32(in.W, availH)
	if size < scaleY(28, h.Height) {
		// Too small for a dial: keep the time readable rather than draw a
		// speck.
		v := hwpClockValue(c)
		cands := f.bigCands(false)
		font := hwpPickPairs(f, cands[:], &v, in.W, in.H)
		hwpDrawPairs(renderer, f, font, &v, in.X, in.Y, ColorTextPrimary(), ColorTextMuted())
		return
	}
	total := size + gap + dateH + alarmH + chipH
	top := in.Y + (in.H-total)/2
	cx := in.X + in.W/2
	cy := top + size/2
	radius := float64(size)/2 - float64(scaleY(3, h.Height))

	ringInk, handInk := ColorTextMuted(), ColorTextPrimary()
	if focused {
		accent := glassAccent()
		ringInk, handInk = accent, accent
	}
	r32 := int32(math.Round(radius))
	drawCircleRing(renderer, cx, cy, r32, ringInk)
	// Twelve hour marks as dots; the quarters are a little larger and use
	// the hands' ink.
	tickR := int32(math.Max(1.5, float64(r32)/18))
	for i := 0; i < 12; i++ {
		p := clockHandEnd(float64(cx), float64(cy), radius*0.84, float64(i)*30)
		tr, ink := tickR, ringInk
		if i%3 == 0 {
			tr, ink = tickR+1, handInk
		}
		fillCircle(renderer, int32(math.Round(p.X)), int32(math.Round(p.Y)), tr, ink)
	}
	hwpAnalogHand(renderer, cx, cy, hourAngle, radius*0.48, max32(3, r32/14), handInk)
	hwpAnalogHand(renderer, cx, cy, minuteAngle, radius*0.70, max32(2, r32/22), handInk)
	fillCircle(renderer, cx, cy, max32(2, r32/12), handInk)

	y := top + size + gap
	drawText(renderer, dateFont, ellipsize(dateFont, date, in.W), cx, y, ColorTextMuted(), textAlignCenter)
	nextY := y + dateH
	if c.alarm != "" {
		h.hwpAlarmLine(renderer, f.small, c, cx, nextY+gap, in.W, focused, true)
		nextY += gap + int32(f.small.Height())
	}
	if chip != "" {
		h.hwpSleepTimerChip(renderer, f.small, chip, cx, nextY+gap, in.W, focused, 1)
	}
}
