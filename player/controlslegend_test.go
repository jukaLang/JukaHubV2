package main

// controlslegend_test.go — the controller legend's card is as wide as its rows
// need and never wider than the screen (controlslegend.go).

import "testing"

func TestLegendCardWidthGrowsForItsContent(t *testing.T) {
	const base = int32(420) // qsPanelWide + 20
	const maxW = int32(1256)
	cases := []struct {
		name string
		want int32
		got  int32
	}{
		// The list's own width still holds short rows.
		{"rows fit the base width", base, legendCardWidth(base, 300, maxW)},
		// A longer label in another language widens the card instead of being
		// cut to "На…".
		{"a long label widens the card", 560, legendCardWidth(base, 560, maxW)},
		// Never narrower than the base, whatever the rows measure.
		{"a narrow card keeps the base", base, legendCardWidth(base, 0, maxW)},
		// The screen's margin wins: the rest of the label is ellipsized there.
		{"the screen caps it", maxW, legendCardWidth(base, 2000, maxW)},
		// An unknown screen size caps nothing.
		{"no screen width", 900, legendCardWidth(base, 900, 0)},
	}
	for _, c := range cases {
		if got := legendCardWidth(base, c.want, maxW); got != c.got {
			t.Errorf("%s: legendCardWidth = %d, want %d", c.name, got, c.got)
		}
	}
}
