package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func testThemeContrastColor(hex string) sdl.Color {
	c, ok := parseHexColor(hex)
	if !ok {
		panic("bad test colour " + hex)
	}
	return sdl.Color{R: c.R, G: c.G, B: c.B, A: 255}
}

func TestThemeContrastCheckPassesStrongPalette(t *testing.T) {
	s := themeContrastSample{
		Background:    testThemeContrastColor("#000000"),
		Surface:       testThemeContrastColor("#101010"),
		SurfaceAlt:    testThemeContrastColor("#181818"),
		SurfaceRaised: testThemeContrastColor("#202020"),
		TextPrimary:   testThemeContrastColor("#ffffff"),
		TextSecondary: testThemeContrastColor("#dddddd"),
		TextTertiary:  testThemeContrastColor("#bbbbbb"),
		Focus:         testThemeContrastColor("#ffff00"),
	}
	if issues := themeContrastCheck(s); len(issues) != 0 {
		t.Fatalf("strong palette reported %d weak pairs: %+v", len(issues), issues)
	}
	if got := themeContrastSummary(nil); got != "All pairs pass" {
		t.Fatalf("summary = %q", got)
	}
}

func TestThemeContrastCheckFlagsWeakTextAndFocus(t *testing.T) {
	s := themeContrastSample{
		Background:    testThemeContrastColor("#202020"),
		Surface:       testThemeContrastColor("#202020"),
		SurfaceAlt:    testThemeContrastColor("#202020"),
		SurfaceRaised: testThemeContrastColor("#202020"),
		TextPrimary:   testThemeContrastColor("#2a2a2a"),
		TextSecondary: testThemeContrastColor("#ffffff"),
		TextTertiary:  testThemeContrastColor("#ffffff"),
		Focus:         testThemeContrastColor("#242424"),
	}
	issues := themeContrastCheck(s)
	var sawText, sawFocus bool
	for _, issue := range issues {
		if strings.HasPrefix(issue.Label, "Text primary on background") {
			sawText = true
			if issue.Ratio >= issue.Min {
				t.Fatalf("weak text reported ratio %.2f >= %.2f", issue.Ratio, issue.Min)
			}
		}
		if issue.Label == "Focus ring on background" && issue.Blind == "" {
			sawFocus = true
		}
	}
	if !sawText || !sawFocus {
		t.Fatalf("missing weak pairs (text=%v focus=%v): %+v", sawText, sawFocus, issues)
	}
	if got := themeContrastSummary(issues); !strings.HasSuffix(got, "weak pairs") {
		t.Fatalf("summary = %q", got)
	}
}

func TestThemeBlindSimulationKeepsGreys(t *testing.T) {
	grey := testThemeContrastColor("#808080")
	for _, view := range themeBlindViews {
		got := themeBlindSimulate(grey, view.m)
		for _, d := range []int{abs8(got.R, grey.R), abs8(got.G, grey.G), abs8(got.B, grey.B)} {
			if d > 1 {
				t.Fatalf("%s moved grey %v to %v", view.name, grey, got)
			}
		}
	}
}
