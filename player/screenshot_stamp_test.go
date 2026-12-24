package main

import (
	"testing"
	"time"
)

func TestScreenshotStampLines(t *testing.T) {
	lines := screenshotStampLines(screenshotStampInfo{Title: "Contra", Console: "NES", Elapsed: 3723 * time.Second})
	if len(lines) != 2 || lines[0] != "Contra" || lines[1] != "NES · 1:02:03" {
		t.Fatalf("lines = %q, want title and console + session time", lines)
	}
	lines = screenshotStampLines(screenshotStampInfo{Title: "  Supér  Mario\t", Elapsed: 0})
	if len(lines) != 2 || lines[0] != "Sup?r Mario" || lines[1] != "0:00" {
		t.Fatalf("lines = %q, want ASCII-folded title and zero clock", lines)
	}
}

func TestScreenshotStampEnabledDefaultOff(t *testing.T) {
	if screenshotStampEnabled(nil) {
		t.Fatal("nil config must leave the stamp off")
	}
	c := &Config{}
	if screenshotStampEnabled(c) {
		t.Fatal("empty Custom must leave the stamp off")
	}
	c.Variables.Custom = map[string]interface{}{screenshotStampKey: true}
	if !screenshotStampEnabled(c) {
		t.Fatal("explicit true must turn the stamp on")
	}
}

func TestStampRGBADrawsCornerCard(t *testing.T) {
	const w, h = 640, 360
	pix := make([]byte, w*h*4)
	for i := 0; i < len(pix); i += 4 {
		pix[i], pix[i+1], pix[i+2], pix[i+3] = 40, 60, 80, 255
	}
	before := append([]byte(nil), pix...)
	stampRGBA(pix, w*4, w, h, screenshotStampInfo{Title: "Super Metroid", Console: "SNES", Elapsed: 125 * time.Second})
	changed := 0
	for i := 0; i < len(pix); i += 4 {
		if pix[i] != before[i] || pix[i+1] != before[i+1] || pix[i+2] != before[i+2] {
			changed++
		}
		if pix[i+3] != 255 {
			t.Fatalf("pixel alpha = %d, want opaque", pix[i+3])
		}
	}
	if changed == 0 {
		t.Fatal("stamp did not change any pixel")
	}
	// The top-left quarter stays untouched: the stamp sits in the corner.
	for y := 0; y < h/2; y++ {
		for x := 0; x < w/2; x++ {
			i := y*w*4 + x*4
			if pix[i] != before[i] || pix[i+1] != before[i+1] || pix[i+2] != before[i+2] {
				t.Fatalf("pixel (%d,%d) changed outside the corner stamp", x, y)
			}
		}
	}
}
