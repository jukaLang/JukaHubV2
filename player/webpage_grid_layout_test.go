package main

import (
	"testing"
)

// TestBrowserHeadlessCSSGrid2x2 checks a four-item 2x2 grid places its items
// in the expected cells.
func TestBrowserHeadlessCSSGrid2x2(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.g{display:grid;grid-template-columns:1fr 1fr;grid-template-rows:1fr 1fr;gap:8px}
.g>div{padding:8px}
</style>
<div class="g">
<div>A</div><div>B</div><div>C</div><div>D</div>
</div>`
	_, layout := h.load("grid-2x2", html)
	rA := h.textRect(layout, "A")
	rB := h.textRect(layout, "B")
	rC := h.textRect(layout, "C")
	rD := h.textRect(layout, "D")
	if rA.W <= 0 || rB.W <= 0 || rC.W <= 0 || rD.W <= 0 {
		t.Fatal("missing grid item text")
	}
	if !(rA.X < rB.X && rA.Y < rC.Y) {
		t.Fatalf("A is not top-left: A=%+v B=%+v C=%+v", rA, rB, rC)
	}
	if !(rB.X > rA.X && rB.Y < rD.Y) {
		t.Fatalf("B is not top-right: B=%+v D=%+v", rB, rD)
	}
	if !(rC.X < rD.X && rC.Y > rA.Y) {
		t.Fatalf("C is not bottom-left: C=%+v D=%+v", rC, rD)
	}
	if !(rD.X > rC.X && rD.Y > rB.Y) {
		t.Fatalf("D is not bottom-right: D=%+v", rD)
	}
}

// TestBrowserHeadlessCSSGridNamedAreas checks a named-area template.
func TestBrowserHeadlessCSSGridNamedAreas(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.g{display:grid;grid-template-areas:"header header" "sidebar main";grid-template-columns:100px 1fr;gap:8px}
</style>
<div class="g">
<div style="grid-area:header">H</div>
<div style="grid-area:sidebar">S</div>
<div style="grid-area:main">M</div>
</div>`
	_, layout := h.load("grid-named-areas", html)
	hr := h.textRect(layout, "H")
	sr := h.textRect(layout, "S")
	mr := h.textRect(layout, "M")
	if hr.W <= 0 || sr.W <= 0 || mr.W <= 0 {
		t.Fatal("missing grid item text")
	}
	if !(hr.Y < sr.Y && hr.Y < mr.Y) {
		t.Fatalf("header is not on top: H=%+v S=%+v M=%+v", hr, sr, mr)
	}
	if !(sr.X < mr.X) {
		t.Fatalf("sidebar is not left of main: S=%+v M=%+v", sr, mr)
	}
}
