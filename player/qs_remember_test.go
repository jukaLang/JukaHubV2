package main

// qs_remember_test.go — Quick Settings reopening on the row last used.

import "testing"

func TestQsFocusIndexID(t *testing.T) {
	slots := []qsSlot{{ID: "wifi"}, {ID: "volume"}, {ID: "brightness"}}
	if got := qsFocusIndexID(slots, "brightness"); got != 2 {
		t.Fatalf("remembered brightness = %d, want 2", got)
	}
	// Moving the focus to a row updates the remembered id on the panel's next render.
	prev := qs
	prevLay := qsLay
	t.Cleanup(func() {
		qs = prev
		qsLay = prevLay
	})
	qsLay.slots = slots
	qs.cursor = 1
	if f, ok := qsFocused(); !ok || f.ID != "volume" {
		t.Fatalf("focused = %#v ok=%v, want volume", f, ok)
	}
	qs.lastRow = qsLay.slots[qs.cursor].ID
	// A row hidden since (not in this layout) falls back to the first row.
	if got := qsFocusIndexID(slots[:1], qs.lastRow); got != 0 {
		t.Fatalf("hidden remembered row = %d, want 0", got)
	}
	// Rebuilding the layout and applying the remembered id returns to it.
	qs.cursor = 0
	qs.cursor = qsFocusIndexID(slots, qs.lastRow)
	if qs.cursor != 1 {
		t.Fatalf("reopened cursor = %d, want 1", qs.cursor)
	}
}
