package main

// screenshot_stamp.go — optional info stamp on saved screenshots.
//
// Settings → Controls → Info stamp on screenshots (off by default) draws a
// small card in the bottom-right corner of every saved PNG: the game title,
// its console and how long the session had run when the picture was taken
// (JukaHub screens carry JukaHub and the app's running time instead). The
// stamp is drawn into the same pixel buffer before the PNG is encoded and
// written through screenshotPath / os.WriteFile, the same safe path as any
// screenshot, so the saved file itself carries the text; no sidecar and no
// card folder is touched. The text uses the bundled pixel face so the stamp
// works on the saving goroutine, in JukaHub and over a game alike.

import (
	"image"
	"strings"
	"time"
	"unicode"

	"golang.org/x/image/font"
	"golang.org/x/image/font/basicfont"
	"golang.org/x/image/math/fixed"
)

// screenshotStampKey is the Custom variable behind the Settings switch.
const screenshotStampKey = "screenshotInfoStamp"

// screenshotAppStart is when JukaHub started, the session time stamped on a
// screenshot taken outside a game.
var screenshotAppStart = time.Now()

// screenshotStampEnabled reports Settings → Controls → Info stamp on
// screenshots. Off by default.
func screenshotStampEnabled(config *Config) bool {
	if config == nil {
		return false
	}
	return customBool(config.Variables.Custom, screenshotStampKey, false)
}

// screenshotStampSettingsRow is the Settings → Controls switch.
func screenshotStampSettingsRow() setRow {
	return setRow{
		ID: screenshotStampKey, Label: "Info stamp on screenshots", Kind: setKindToggle,
		Detail: setStatic("Add the game, console and session time in the corner of saved screenshots"),
		Get:    screenshotStampEnabled,
		Set: func(c *Config, on bool) {
			if c == nil {
				return
			}
			if c.Variables.Custom == nil {
				c.Variables.Custom = map[string]interface{}{}
			}
			c.Variables.Custom[screenshotStampKey] = on
			saveUserConfigDebounced(userConfigFromVariables(c))
			setToast("Info stamp on screenshots " + setOnOff(on))
		},
	}
}

// screenshotStampInfo is what the stamp says: the game title, its console and
// the session time at capture.
type screenshotStampInfo struct {
	Title   string
	Console string
	Elapsed time.Duration
}

// screenshotStampNow builds the stamp for a JukaHub screen capture. A game
// running under the assistant gives its title and console; otherwise the
// stamp names JukaHub and its running time.
func screenshotStampNow(now time.Time) screenshotStampInfo {
	g := gaSessionSnapshot()
	if g.running && strings.TrimSpace(g.title) != "" {
		elapsed := time.Duration(0)
		if !g.started.IsZero() {
			elapsed = now.Sub(g.started)
		}
		if elapsed < 0 {
			elapsed = 0
		}
		return screenshotStampInfo{Title: g.title, Console: g.system, Elapsed: elapsed}
	}
	elapsed := now.Sub(screenshotAppStart)
	if elapsed < 0 {
		elapsed = 0
	}
	return screenshotStampInfo{Title: "JukaHub", Elapsed: elapsed}
}

// screenshotStampGame builds the stamp for a game screenshot taken at at.
func screenshotStampGame(at time.Time) screenshotStampInfo {
	g := gaSessionSnapshot()
	title := strings.TrimSpace(g.title)
	if title == "" {
		title = strings.TrimSpace(screenRecGameTitleNow())
	}
	if title == "" {
		title = "Game"
	}
	elapsed := time.Duration(0)
	if !g.started.IsZero() {
		elapsed = at.Sub(g.started)
	}
	if elapsed < 0 {
		elapsed = 0
	}
	return screenshotStampInfo{Title: title, Console: strings.TrimSpace(g.system), Elapsed: elapsed}
}

// screenshotStampASCII keeps only the glyphs the pixel face has, folding
// spaces and replacing anything else with '?'.
func screenshotStampASCII(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 0x20 && r <= 0x7e:
			b.WriteRune(r)
		case unicode.IsSpace(r):
			b.WriteByte(' ')
		default:
			b.WriteByte('?')
		}
	}
	return strings.Join(strings.Fields(b.String()), " ")
}

// screenshotStampLines is the stamp's text: the title on the first line and
// the console and session time on the second.
func screenshotStampLines(info screenshotStampInfo) []string {
	title := screenshotStampASCII(info.Title)
	if title == "" {
		title = "Screenshot"
	}
	meta := screenshotStampASCII(info.Console)
	clock := formatDuration(max(info.Elapsed, 0).Seconds())
	if meta != "" {
		meta += " · " + clock
	} else {
		meta = clock
	}
	return []string{title, meta}
}

func stampFit(text string, maxChars int) string {
	if maxChars < 1 {
		maxChars = 1
	}
	r := []rune(text)
	if len(r) <= maxChars {
		return text
	}
	if maxChars <= 3 {
		return string(r[:maxChars])
	}
	return string(r[:maxChars-3]) + "..."
}

// stampBlendPixel puts one source-over pixel onto an opaque RGBA buffer.
func stampBlendPixel(pix []byte, stride, w, h, x, y int, r, g, b, a uint8) {
	if x < 0 || y < 0 || x >= w || y >= h || a == 0 {
		return
	}
	i := y*stride + x*4
	if i+3 >= len(pix) {
		return
	}
	if a == 255 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = r, g, b, 255
		return
	}
	sa, ia := int(a), 255-int(a)
	pix[i] = uint8((int(r)*sa + int(pix[i])*ia) / 255)
	pix[i+1] = uint8((int(g)*sa + int(pix[i+1])*ia) / 255)
	pix[i+2] = uint8((int(b)*sa + int(pix[i+2])*ia) / 255)
	pix[i+3] = 255
}

func stampFillRect(pix []byte, stride, w, h, x0, y0, x1, y1 int, r, g, b, a uint8) {
	x0, y0 = max(x0, 0), max(y0, 0)
	x1, y1 = min(x1, w), min(y1, h)
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			stampBlendPixel(pix, stride, w, h, x, y, r, g, b, a)
		}
	}
}

// stampDrawLine renders one line with the pixel face and blits it scaled.
func stampDrawLine(pix []byte, stride, w, h int, text string, x, y, scale int) {
	if text == "" || scale < 1 {
		return
	}
	face := basicfont.Face7x13
	m := face.Metrics()
	asc, lh := m.Ascent.Ceil(), m.Height.Ceil()
	if lh <= 0 {
		lh = 13
	}
	tw := font.MeasureString(face, text).Ceil()
	if tw <= 0 {
		return
	}
	tmp := image.NewRGBA(image.Rect(0, 0, tw, lh))
	d := font.Drawer{Dst: tmp, Src: image.White, Face: face, Dot: fixed.P(0, asc)}
	d.DrawString(text)
	for ty := 0; ty < lh; ty++ {
		for tx := 0; tx < tw; tx++ {
			a := tmp.Pix[ty*tmp.Stride+tx*4+3]
			if a == 0 {
				continue
			}
			for sy := 0; sy < scale; sy++ {
				for sx := 0; sx < scale; sx++ {
					stampBlendPixel(pix, stride, w, h, x+tx*scale+sx, y+ty*scale+sy, 255, 255, 255, a)
				}
			}
		}
	}
}

// stampRGBA draws the stamp card onto an opaque R, G, B, A pixel buffer.
// Any goroutine; the buffer belongs to the saver.
func stampRGBA(pix []byte, stride, w, h int, info screenshotStampInfo) {
	if w <= 0 || h <= 0 || stride < w*4 || len(pix) < stride*(h-1)+w*4 {
		return
	}
	lines := screenshotStampLines(info)
	if len(lines) == 0 {
		return
	}
	face := basicfont.Face7x13
	scale := 2
	if w < 640 {
		scale = 1
	} else if w >= 1800 {
		scale = 3
	}
	maxLineW := w * 58 / 100
	if maxLineW < 80*scale {
		maxLineW = w * 90 / 100
	}
	maxChars := maxLineW / (7 * scale)
	if maxChars < 4 {
		maxChars = 4
	}
	for i := range lines {
		lines[i] = stampFit(lines[i], maxChars)
	}
	lh := face.Metrics().Height.Ceil()
	if lh <= 0 {
		lh = 13
	}
	lineH := lh*scale + 4*scale
	textW := 0
	for _, line := range lines {
		if tw := font.MeasureString(face, line).Ceil(); tw*scale > textW {
			textW = tw * scale
		}
	}
	pad := 6 * scale
	boxW := textW + 2*pad
	boxH := len(lines)*lineH - 4*scale + 2*pad
	margin := max(8, w/64)
	x0 := w - margin - boxW
	y0 := h - margin - boxH
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	x1, y1 := min(x0+boxW, w), min(y0+boxH, h)
	// A translucent black card with a thin light edge, so the text reads on
	// any picture.
	stampFillRect(pix, stride, w, h, x0, y0, x1, y1, 0, 0, 0, 170)
	stampFillRect(pix, stride, w, h, x0, y0, x1, y0+1, 255, 255, 255, 80)
	stampFillRect(pix, stride, w, h, x0, y1-1, x1, y1, 255, 255, 255, 80)
	stampFillRect(pix, stride, w, h, x0, y0, x0+1, y1, 255, 255, 255, 80)
	stampFillRect(pix, stride, w, h, x1-1, y0, x1, y1, 255, 255, 255, 80)
	for i, line := range lines {
		stampDrawLine(pix, stride, w, h, line, x0+pad, y0+pad+i*lineH, scale)
	}
}
