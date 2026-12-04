package main

import "testing"

// TestSaveManagerPageStepsByTheVisibleRows: the page keys move by the rows that
// fitted the last render, and a panel that never rendered pages by one.
func TestSaveManagerPageStepsByTheVisibleRows(t *testing.T) {
	old := saveManagerVisible
	t.Cleanup(func() { saveManagerVisible = old })
	saveManagerVisible = 0
	if step := saveManagerPageStep(); step != 1 {
		t.Fatalf("a panel that never rendered steps by %d rows, want 1", step)
	}
	saveManagerVisible = 6
	if step := saveManagerPageStep(); step != 6 {
		t.Fatalf("six visible rows step by %d, want 6", step)
	}
}
