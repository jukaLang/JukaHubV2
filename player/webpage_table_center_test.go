package main

import "testing"

// TestWebCenterTableKeepsCellTextLeftAligned covers Hacker News' markup: a
// <center> around the page table. A browser centres the table, not the text
// inside its cells, so a cell's words must start at the cell's left edge,
// near the left of the page, not in the middle of it.
func TestWebCenterTableKeepsCellTextLeftAligned(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<center><table width="85%" border="0" cellpadding="0" cellspacing="0">` +
		`<tr><td>Centered or not?</td></tr></table></center>`
	_, layout := h.load("center-table-cell", html)
	rect := h.textRectPrefix(layout, "Centered")
	if limit := h.pageBounds().W / 4; rect.X >= limit {
		t.Fatalf("table cell text starts at x=%d, want left-aligned (< %d): %+v", rect.X, limit, rect)
	}
}
