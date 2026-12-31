package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestClockHandAngles(t *testing.T) {
	at := time.Date(2026, 11, 28, 3, 30, 0, 0, time.UTC)
	hour, minute, second := clockHandAngles(at)
	if math.Abs(hour-105) > 0.01 || minute != 180 || second != 0 {
		t.Fatalf("angles at 03:30 = %v, %v, %v", hour, minute, second)
	}
	_, _, second = clockHandAngles(at.Add(30 * time.Second))
	if second != 180 {
		t.Fatalf("second hand at :30 = %v", second)
	}
}

func TestClockTicksAndShift(t *testing.T) {
	ticks := clockTickPoints(64, 64, 50)
	if len(ticks) != 12 {
		t.Fatalf("got %d ticks", len(ticks))
	}
	if math.Abs(ticks[0].X-64) > 0.01 || math.Abs(ticks[0].Y-14) > 0.01 {
		t.Fatalf("twelve o'clock tick = %+v", ticks[0])
	}
	if math.Abs(ticks[3].X-114) > 0.01 || math.Abs(ticks[3].Y-64) > 0.01 {
		t.Fatalf("three o'clock tick = %+v", ticks[3])
	}
	seen := map[[2]float64]bool{}
	for minute := 0; minute < 60; minute++ {
		dx, dy := clockPixelShift(time.Date(2026, 1, 1, 12, minute, 0, 0, time.UTC))
		if math.Abs(dx) > 1 || math.Abs(dy) > 1 {
			t.Fatalf("shift at minute %d = %v, %v", minute, dx, dy)
		}
		seen[[2]float64{dx, dy}] = true
	}
	if len(seen) < 8 {
		t.Fatalf("only %d distinct shifts across an hour", len(seen))
	}
}

func TestRenderClockFaceSVG(t *testing.T) {
	at := time.Date(2026, 11, 28, 21, 7, 0, 0, time.UTC)
	for _, face := range []string{"analogue", "digital", "minimal"} {
		svg, err := renderClockFaceSVG(face, at, 128, 128)
		if err != nil {
			t.Fatal(err)
		}
		if err := clockFaceValid(svg); err != nil {
			t.Fatalf("%s face is not valid XML: %v", face, err)
		}
		if !strings.Contains(svg, `translate(-1 1)`) {
			t.Fatalf("%s face is missing its pixel shift", face)
		}
		switch face {
		case "digital":
			if !strings.Contains(svg, "21:07") {
				t.Fatalf("digital face = %s", svg)
			}
		case "analogue":
			if strings.Count(svg, "<line") != 15 {
				t.Fatalf("analogue face has %d lines, want 12 ticks + 3 hands", strings.Count(svg, "<line"))
			}
		case "minimal":
			if strings.Count(svg, "<circle") != 12 {
				t.Fatalf("minimal face has %d dots", strings.Count(svg, "<circle"))
			}
		}
	}
	if _, err := renderClockFaceSVG("unknown", at, 128, 128); err == nil {
		t.Fatal("an unknown face was accepted")
	}
}

func TestClockFaceCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "face.svg")
	args := []string{"--clock-face", "digital", out, "09:05"}
	if handled, code := handleClockFaceCommand(args); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "09:05") {
		t.Fatalf("saved face = %s", data)
	}
	if handled, code := handleClockFaceCommand([]string{"--clock-face", "digital", out, "not a time"}); !handled || code != 1 {
		t.Fatalf("bad time = %v, %d", handled, code)
	}
}
