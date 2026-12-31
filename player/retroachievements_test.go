package main

import "testing"

// TestRAClampListKeepsTheCursorInView: each column's scroll follows its own
// cursor, stops at the first and the last row, and an empty list resets both —
// RECENT UNLOCKS and GAME PROGRESS scroll apart at their own row pitch.
func TestRAClampListKeepsTheCursorInView(t *testing.T) {
	cursor, scroll := 7, 0
	raClampList(&cursor, &scroll, 30, 5)
	if cursor != 7 || scroll != 3 {
		t.Fatalf("cursor %d scroll %d, want 7 and 3", cursor, scroll)
	}
	cursor = 0
	raClampList(&cursor, &scroll, 30, 5)
	if scroll != 0 {
		t.Fatalf("scroll %d with the first row focused, want 0", scroll)
	}
	cursor = 29
	raClampList(&cursor, &scroll, 30, 5)
	if scroll != 25 {
		t.Fatalf("scroll %d with the last row focused, want 25", scroll)
	}
	cursor, scroll = 4, 2
	raClampList(&cursor, &scroll, 0, 5)
	if cursor != 0 || scroll != 0 {
		t.Fatalf("an empty list left cursor %d scroll %d, want 0 and 0", cursor, scroll)
	}
}

// TestRAPageSnapsTheViewToThePage: a page up lands with its rows in view (the
// cursor at the bottom of the page, the scroll at the row the page starts on),
// not merely with the cursor visible; a page down lands at the top.
func TestRAPageSnapsTheViewToThePage(t *testing.T) {
	cursor, scroll := 2, raPageScroll(2, 5, -1)
	raClampList(&cursor, &scroll, 30, 5)
	if cursor != 2 || scroll != 0 {
		t.Fatalf("a page up left cursor %d scroll %d, want 2 and 0", cursor, scroll)
	}
	cursor, scroll = 12, raPageScroll(12, 5, 1)
	raClampList(&cursor, &scroll, 30, 5)
	if cursor != 12 || scroll != 12 {
		t.Fatalf("a page down left cursor %d scroll %d, want 12 and 12", cursor, scroll)
	}
}

// TestRAPageStepFollowsTheFocusedColumn: a page key or a shoulder moves by the
// rows of the column the focus is in, and by one when nothing rendered.
func TestRAPageStepFollowsTheFocusedColumn(t *testing.T) {
	old := raPanel
	t.Cleanup(func() { raPanel = old })
	raPanel.rows, raPanel.progressRows = 4, 5
	raPanel.column = 0
	if step := raPageStep(); step != 4 {
		t.Fatalf("the recent column steps by %d, want 4", step)
	}
	raPanel.column = 1
	if step := raPageStep(); step != 5 {
		t.Fatalf("the progress column steps by %d, want 5", step)
	}
	raPanel.progressRows = 0
	if step := raPageStep(); step != 1 {
		t.Fatalf("a column that never rendered steps by %d, want 1", step)
	}
}
