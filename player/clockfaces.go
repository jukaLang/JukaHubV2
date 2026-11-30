package main

// clockfaces.go — clock faces for the screensaver and the dock, generated as
// SVG so the geometry is shared by every display size. The hands, ticks and
// OLED-safe pixel shift are pure functions of the time; the renderer can use
// the same numbers without an SVG file. Nothing here draws to a screen.

import (
	"encoding/xml"
	"fmt"
	"html"
	"math"
	"os"
	"strconv"
	"strings"
	"time"
)

var clockFaceNames = map[string]bool{"analogue": true, "digital": true, "minimal": true}

// clockHandAngles returns the three hand angles in degrees clockwise from
// twelve. The hour hand moves with the minutes so it never sits exactly on a
// tick between two hours.
func clockHandAngles(t time.Time) (hour, minute, second float64) {
	sec := float64(t.Second()) + float64(t.Nanosecond())/1e9
	min := float64(t.Minute()) + sec/60
	hourAngle := (float64(t.Hour()%12) + min/60) * 30
	minuteAngle := min * 6
	secondAngle := sec * 6
	return hourAngle, minuteAngle, secondAngle
}

type clockPoint struct{ X, Y float64 }

// clockTickPoints places 12 ticks around a face, starting at twelve and
// going clockwise. A tick's outer radius is the given one; the inner radius
// is a fraction of it for the shorter every-hour marks.
func clockTickPoints(cx, cy, radius float64) []clockPoint {
	points := make([]clockPoint, 0, 12)
	for i := 0; i < 12; i++ {
		angle := float64(i) * math.Pi / 6
		points = append(points, clockPoint{
			X: cx + radius*math.Sin(angle),
			Y: cy - radius*math.Cos(angle),
		})
	}
	return points
}

// clockHandEnd returns a hand's endpoint for an angle in degrees. Length is
// in the same units as the face centre.
func clockHandEnd(cx, cy, length, degrees float64) clockPoint {
	rad := degrees * math.Pi / 180
	return clockPoint{X: cx + length*math.Sin(rad), Y: cy - length*math.Cos(rad)}
}

// clockPixelShift moves the whole face by a small, deterministic offset that
// changes each minute. Bounded to two pixels, it spreads OLED wear without a
// visible jump. A shift of zero at :00 also gives a stable reference frame.
func clockPixelShift(t time.Time) (float64, float64) {
	patterns := [][2]float64{{0, 0}, {-1, 0}, {0, -1}, {1, 0}, {0, 1}, {-1, -1}, {1, -1}, {-1, 1}, {1, 1}}
	shift := patterns[t.Minute()%len(patterns)]
	return float64(shift[0]), float64(shift[1])
}

func svgNum(v float64) string {
	return strconv.FormatFloat(math.Round(v*100)/100, 'f', -1, 64)
}

func svgLine(x1, y1, x2, y2 float64, stroke string, width float64) string {
	return fmt.Sprintf(`<line x1="%s" y1="%s" x2="%s" y2="%s" stroke="%s" stroke-width="%s" stroke-linecap="round"/>`,
		svgNum(x1), svgNum(y1), svgNum(x2), svgNum(y2), stroke, svgNum(width))
}

// renderClockFaceSVG builds one face at the given canvas size. A zero width
// or height falls back to 128; an unknown face is an error so a theme token
// cannot silently draw nothing.
func renderClockFaceSVG(face string, t time.Time, width, height int) (string, error) {
	face = strings.ToLower(strings.TrimSpace(face))
	if !clockFaceNames[face] {
		return "", fmt.Errorf("unknown clock face %q", face)
	}
	if width <= 0 {
		width = 128
	}
	if height <= 0 {
		height = 128
	}
	cx, cy := float64(width)/2, float64(height)/2
	radius := math.Min(cx, cy) * 0.86
	dx, dy := clockPixelShift(t)
	hour, minute, second := clockHandAngles(t)

	var b strings.Builder
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %d %d" width="%d" height="%d" role="img" aria-label="Clock">`, width, height, width, height)
	fmt.Fprintf(&b, `<g transform="translate(%s %s)">`, svgNum(dx), svgNum(dy))

	switch face {
	case "analogue":
		fmt.Fprintf(&b, `<circle cx="%s" cy="%s" r="%s" fill="none" stroke="currentColor" stroke-width="2"/>`, svgNum(cx), svgNum(cy), svgNum(radius))
		for _, tick := range clockTickPoints(cx, cy, radius*0.9) {
			b.WriteString(svgLine(cx, cy, tick.X, tick.Y, "currentColor", 1))
		}
		for _, hand := range []struct {
			angle, length, width float64
		}{{hour, radius * 0.5, 5}, {minute, radius * 0.74, 3}, {second, radius * 0.82, 1}} {
			end := clockHandEnd(cx, cy, hand.length, hand.angle)
			b.WriteString(svgLine(cx, cy, end.X, end.Y, "currentColor", hand.width))
		}
	case "digital":
		label := html.EscapeString(t.Format("15:04"))
		fmt.Fprintf(&b, `<text x="%s" y="%s" text-anchor="middle" dominant-baseline="middle" font-family="monospace" font-size="%s" fill="currentColor">%s</text>`,
			svgNum(cx), svgNum(cy), svgNum(radius*0.5), label)
	case "minimal":
		// Twelve dots and two hands: the OLED-friendly, low-brightness face.
		for _, tick := range clockTickPoints(cx, cy, radius*0.8) {
			fmt.Fprintf(&b, `<circle cx="%s" cy="%s" r="2" fill="currentColor"/>`, svgNum(tick.X), svgNum(tick.Y))
		}
		for _, hand := range []struct {
			angle, length float64
		}{{hour, radius * 0.45}, {minute, radius * 0.68}} {
			end := clockHandEnd(cx, cy, hand.length, hand.angle)
			b.WriteString(svgLine(cx, cy, end.X, end.Y, "currentColor", 3))
		}
	}
	b.WriteString("</g></svg>")
	return b.String(), nil
}

// clockFaceValid checks a generated face is well-formed XML.
func clockFaceValid(svg string) error {
	var node struct {
		XMLName xml.Name
	}
	return xml.Unmarshal([]byte(svg), &node)
}

// handleClockFaceCommand handles
// `JukaHub --clock-face <analogue|digital|minimal> <out.svg> [HH:MM]`.
func handleClockFaceCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--clock-face" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --clock-face <analogue|digital|minimal> <out.svg> [HH:MM]")
		return true, 2
	}
	now := time.Now()
	if len(args) == 4 {
		parsed, err := time.ParseInLocation("15:04", args[3], time.Local)
		if err != nil {
			fmt.Fprintln(os.Stderr, "JukaHub: clock face:", err)
			return true, 1
		}
		now = parsed
	}
	svg, err := renderClockFaceSVG(args[1], now, 128, 128)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: clock face:", err)
		return true, 1
	}
	if err := clockFaceValid(svg); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: clock face:", err)
		return true, 1
	}
	if err := AtomicWrite(args[2], []byte(svg), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: clock face:", err)
		return true, 1
	}
	return true, 0
}
