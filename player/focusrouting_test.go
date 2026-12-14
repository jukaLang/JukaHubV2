package main

import "testing"

// TestJukaLinuxFocusRouting checks that activating a window makes it the
// single input owner, and that focus can move between windows.
func TestJukaLinuxFocusRouting(t *testing.T) {
	jlxTestDesktop(t)
	w1 := jlxWinOpen(jlxWinSettings, "settings", "Settings", "settings", 600, 520, 420, 240)
	if w1 == nil {
		t.Fatal("first window did not open")
	}
	w2 := jlxWinOpen(jlxWinTerm, "terminal", "Terminal", "terminal", 720, 430, 380, 220)
	if w2 == nil {
		t.Fatal("second window did not open")
	}
	if got := jlxActiveWindow(); got == nil || got.id != w2.id {
		t.Fatalf("newest window is not active: got %v want %d", got, w2.id)
	}
	jlxWinActivate(w1.id)
	if got := jlxActiveWindow(); got == nil || got.id != w1.id {
		t.Fatalf("activated window is not active: got %v want %d", got, w1.id)
	}
	jlxDesktopFocus()
	if got := jlxActiveWindow(); got != nil {
		t.Fatalf("desktop focus did not clear the active window: %v", got)
	}
}
