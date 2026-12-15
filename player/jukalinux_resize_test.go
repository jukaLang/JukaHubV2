package main

// jukalinux_resize_test.go — resizing from the pointer, keyboard and pad.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJukaLinuxResizeCursorsAndHover checks the pointer's resize shapes and
// that the rim keeps its own pointer over a title button.
func TestJukaLinuxResizeCursorsAndHover(t *testing.T) {
	for _, tc := range []struct {
		ex, ey int32
		want   cursorShape
	}{
		{0, 0, cursorArrow},
		{1, 0, cursorSizeH}, {-1, 0, cursorSizeH},
		{0, 1, cursorSizeV}, {0, -1, cursorSizeV},
		{1, 1, cursorSizeNWSE}, {-1, -1, cursorSizeNWSE},
		{1, -1, cursorSizeNESW}, {-1, 1, cursorSizeNESW},
	} {
		if got := jlxResizeCursorShape(tc.ex, tc.ey); got != tc.want {
			t.Errorf("resize cursor for edge %d,%d = %v, want %v", tc.ex, tc.ey, got, tc.want)
		}
	}
	for shape, want := range map[cursorShape]sdl.SystemCursor{
		cursorArrow:    sdl.SystemCursor(sdl.SYSTEM_CURSOR_ARROW),
		cursorHand:     sdl.SystemCursor(sdl.SYSTEM_CURSOR_HAND),
		cursorSizeH:    sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZEWE),
		cursorSizeV:    sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENS),
		cursorSizeNWSE: sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENWSE),
		cursorSizeNESW: sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENESW),
	} {
		if got := cursorSystemID(shape); got != want {
			t.Errorf("system cursor for shape %v = %v, want %v", shape, got, want)
		}
	}
	for _, shape := range []cursorShape{cursorSizeH, cursorSizeV, cursorSizeNWSE, cursorSizeNESW} {
		if _, ok := cursorIcons[shape]; !ok {
			t.Fatalf("the resize shape %v has no bitmap icon", shape)
		}
		if len(cursorShapeRuns(shape)) == 0 {
			t.Fatalf("the resize shape %v built no runs", shape)
		}
		if _, ok := cursorPackFrame(cursorPacks[cursorPackBlossom], shape, false); ok {
			t.Fatalf("the Blossom pack tried to draw the resize shape %v instead of keeping the bitmap", shape)
		}
	}

	oldHover := cursorHoverShape
	oldMouseX, oldMouseY := mouseX, mouseY
	t.Cleanup(func() {
		cursorHoverShape = oldHover
		mouseX, mouseY = oldMouseX, oldMouseY
	})
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	g.frame()
	frame := jlxWinFrame(w)
	check := func(x, y int32, want cursorShape) {
		t.Helper()
		cursorHoverShape = cursorArrow
		jlxMouseMotion(x, y)
		g.frame()
		if cursorHoverShape != want {
			t.Fatalf("pointer at %d,%d showed cursor %v, want %v", x, y, cursorHoverShape, want)
		}
	}
	check(frame.X+frame.W-3, frame.Y+frame.H/2, cursorSizeH)
	check(frame.X+frame.W/2, frame.Y+3, cursorSizeV)
	check(frame.X+frame.W-3, frame.Y+frame.H-3, cursorSizeNWSE)
	check(frame.X+3, frame.Y+frame.H-3, cursorSizeNESW)
	check(frame.X+3, frame.Y+3, cursorSizeNWSE)

	// A still pointer on the edge gets the resize cursor when the frame is
	// drawn again, without another mouse move.
	jlxMouseMotion(frame.X+frame.W-3, frame.Y+frame.H/2)
	cursorHoverShape = cursorArrow
	g.frame()
	if cursorHoverShape != cursorSizeH {
		t.Fatalf("still pointer on the right edge showed %v, want %v", cursorHoverShape, cursorSizeH)
	}

	// The close button owns the top-right corner: its pointer is still the
	// hand, not the diagonal resize arrow underneath it.
	g.frame()
	var close sdl.Rect
	found := false
	for _, h := range jlx.hits {
		if h.id == jlxWinID(w, "close") {
			close, found = h.rect, true
		}
	}
	if !found {
		t.Fatal("the window drew no close button")
	}
	check(close.X+close.W/2, close.Y+1, cursorHand)
}

// TestJukaLinuxPointerResizesPlacedWindow checks that a maximized or snapped
// window is resized from its saved floating rect at the grabbed edge, that an
// outward drag clamped to the work area keeps its placement, and that a click
// on the edge leaves its placement alone.
func TestJukaLinuxPointerResizesPlacedWindow(t *testing.T) {
	oldHover := cursorHoverShape
	oldMouseX, oldMouseY := mouseX, mouseY
	t.Cleanup(func() {
		cursorHoverShape = oldHover
		mouseX, mouseY = oldMouseX, oldMouseY
	})
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	saved := w.rect

	// A click on the edge without movement keeps it maximized and does not
	// leave the title double-click timer armed.
	w.place = jlxPlaceMax
	g.frame()
	frame := jlxWinFrame(w)
	px, py := frame.X+frame.W-2, frame.Y+frame.H/2
	jlxMouseMotion(px, py)
	jlx.titleWin = w.id
	jlxPointerDown(px, py, false, g.cfg)
	if jlx.titleWin != 0 {
		t.Fatal("pressing a resize edge left the title double-click timer armed")
	}
	if !jlx.drag.resize || jlx.drag.win != w.id || w.place != jlxPlaceMax {
		t.Fatalf("pressing the edge of a maximized window started %+v at place %d", jlx.drag, w.place)
	}
	jlxPointerUp(px, py)
	if w.place != jlxPlaceMax || jlx.drag.win != 0 || w.rect != saved {
		t.Fatalf("clicking the edge of a maximized window left place %d, drag %+v, rect %+v", w.place, jlx.drag, w.rect)
	}

	// Maximized: pulling the right edge in 80 px restores the floating height
	// and width at the grabbed edge, not the full screen frame.
	g.frame()
	frame = jlxWinFrame(w)
	px, py = frame.X+frame.W-2, frame.Y+frame.H/2
	jlxMouseMotion(px, py)
	jlxPointerDown(px, py, false, g.cfg)
	jlxMouseMotion(px-80, py)
	jlxPointerUp(px-80, py)
	want := sdl.Rect{X: frame.X + frame.W - saved.W, Y: saved.Y, W: saved.W - 80, H: saved.H}
	if w.place != jlxPlaceNormal || w.rect != want {
		t.Fatalf("resizing a maximized window gave place %d, %+v, want normal, %+v", w.place, w.rect, want)
	}

	// Pulling the bottom edge outward into the shelf changes nothing, so the
	// window stays maximized and keeps its saved floating rect.
	beforeOutward := w.rect
	w.place = jlxPlaceMax
	g.frame()
	frame = jlxWinFrame(w)
	px, py = frame.X+frame.W/2, frame.Y+frame.H-2
	jlxMouseMotion(px, py)
	jlxPointerDown(px, py, false, g.cfg)
	jlxMouseMotion(px, py+20)
	jlxPointerUp(px, py+20)
	if w.place != jlxPlaceMax || w.rect != beforeOutward {
		t.Fatalf("outward bottom drag gave place %d, rect %+v, want maximized, %+v", w.place, w.rect, beforeOutward)
	}

	// Left half: pulling the right edge in 60 px resizes the saved floating
	// rect at that edge and un-snaps it.
	saved = w.rect
	w.place = jlxPlaceLeft
	g.frame()
	frame = jlxWinFrame(w)
	px, py = frame.X+frame.W-2, frame.Y+frame.H/2
	jlxMouseMotion(px, py)
	jlxPointerDown(px, py, false, g.cfg)
	jlxMouseMotion(px-60, py)
	jlxPointerUp(px-60, py)
	want = sdl.Rect{X: frame.X + frame.W - saved.W, Y: saved.Y, W: saved.W - 60, H: saved.H}
	if w.place != jlxPlaceNormal || w.rect != want {
		t.Fatalf("resizing a left-snapped window gave place %d, %+v, want normal, %+v", w.place, w.rect, want)
	}
}

// TestJukaLinuxKeyboardResize checks Super+Shift+arrows and the keyboard
// Move/Resize modes, including Tab corners and restoring a placed window.
func TestJukaLinuxKeyboardResize(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	area := jlxWorkArea()
	w.rect = jlxWinClamp(sdl.Rect{X: 200, Y: 150, W: 500, H: 400}, w, area)
	step := jlxS(24)
	key := func(sym sdl.Keycode, mod uint16) {
		t.Helper()
		if !jlxTestFileKey(cfg, sym, mod) {
			t.Fatalf("key %d with mod %d was not taken", sym, mod)
		}
	}

	// Alt+arrows stay the focused app's keys; they do not resize the window.
	before := w.rect
	jlxTestFileKey(cfg, sdl.K_RIGHT, sdl.KMOD_ALT)
	if w.rect != before {
		t.Fatalf("Alt+Right resized the window: %+v, want %+v", w.rect, before)
	}
	// Super+Shift+arrows resize the lower-right corner directly.
	resizeMod := uint16(sdl.KMOD_GUI | sdl.KMOD_SHIFT)
	key(sdl.K_RIGHT, resizeMod)
	if w.rect.W != before.W+step || w.rect.X != before.X || w.rect.Y != before.Y || w.rect.H != before.H {
		t.Fatalf("Super+Shift+Right gave %+v, want %+v", w.rect, before)
	}
	key(sdl.K_LEFT, resizeMod)
	key(sdl.K_DOWN, resizeMod)
	if w.rect.H != before.H+step || w.rect.W != before.W {
		t.Fatalf("Super+Shift+Down gave %+v, want width %d and height %d", w.rect, before.W, before.H+step)
	}
	key(sdl.K_UP, resizeMod)
	if w.rect != before {
		t.Fatalf("Super+Shift+Up did not restore %+v: got %+v", before, w.rect)
	}

	// Alt+F8 opens Resize; Tab changes the corner and Esc cancels.
	key(sdl.K_F8, sdl.KMOD_ALT)
	if jlx.adjust.win != w.id || !jlx.adjust.resize {
		t.Fatalf("Alt+F8 did not start Resize: %+v", jlx.adjust)
	}
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != 1 || ey != 1 {
		t.Fatalf("Resize started at corner %d,%d, want SE", ex, ey)
	}
	key(sdl.K_TAB, 0)
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != -1 || ey != 1 {
		t.Fatalf("Tab gave corner %d,%d, want SW", ex, ey)
	}
	key(sdl.K_TAB, sdl.KMOD_SHIFT)
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != 1 || ey != 1 {
		t.Fatalf("Shift+Tab gave corner %d,%d, want SE", ex, ey)
	}
	key(sdl.K_TAB, 0) // SW
	start := w.rect
	key(sdl.K_LEFT, 0)
	if w.rect.X != start.X-step || w.rect.W != start.W+step || w.rect.Y != start.Y || w.rect.H != start.H {
		t.Fatalf("SW Left gave %+v, want X %d W %d", w.rect, start.X-step, start.W+step)
	}
	key(sdl.K_DOWN, 0)
	if w.rect.H != start.H+step {
		t.Fatalf("SW Down gave %+v, want height %d", w.rect, start.H+step)
	}
	key(sdl.K_ESCAPE, 0)
	if jlx.adjust.win != 0 || w.rect != start {
		t.Fatalf("Esc did not cancel Resize: adjust %+v, rect %+v, want %+v", jlx.adjust, w.rect, start)
	}

	// Alt+F7 opens Move and Esc cancels.
	key(sdl.K_F7, sdl.KMOD_ALT)
	if jlx.adjust.win != w.id || jlx.adjust.resize {
		t.Fatalf("Alt+F7 did not start Move: %+v", jlx.adjust)
	}
	key(sdl.K_ESCAPE, 0)
	if jlx.adjust.win != 0 || w.rect != start {
		t.Fatalf("Esc did not cancel Move: %+v, %+v", jlx.adjust, w.rect)
	}

	// A placed window takes a normal rect first, then shrinks one step.
	beforePlaced := w.rect
	w.place = jlxPlaceMax
	key(sdl.K_LEFT, resizeMod)
	want := sdl.Rect{
		X: area.X + (area.W-beforePlaced.W)/2,
		Y: area.Y + (area.H-beforePlaced.H)/2,
		W: beforePlaced.W - step,
		H: beforePlaced.H,
	}
	if w.place != jlxPlaceNormal || w.rect != want {
		t.Fatalf("Super+Shift+Left on a maximized window gave place %d, %+v, want normal, %+v", w.place, w.rect, want)
	}
}

// TestJukaLinuxResizeEdgeTable checks that the one edge table drives the
// hit names, directions, pointer shapes, corner labels and rim rects.
func TestJukaLinuxResizeEdgeTable(t *testing.T) {
	if len(jlxResizeEdgeSpecs) != 8 {
		t.Fatalf("resize edge table has %d rows, want 8", len(jlxResizeEdgeSpecs))
	}
	seen := map[string]bool{}
	dirs := map[[2]int32]bool{}
	var corners []string
	for _, spec := range jlxResizeEdgeSpecs {
		if spec.name == "" || seen[spec.name] {
			t.Fatalf("resize edge table has a missing or duplicate name %q", spec.name)
		}
		seen[spec.name] = true
		key := [2]int32{spec.ex, spec.ey}
		if dirs[key] {
			t.Fatalf("resize edge table repeats direction %d,%d", spec.ex, spec.ey)
		}
		dirs[key] = true
		ex, ey, ok := jlxResizeEdge(spec.name)
		if !ok || ex != spec.ex || ey != spec.ey {
			t.Errorf("%s reads as %d,%d,%v, want %d,%d,true", spec.name, ex, ey, ok, spec.ex, spec.ey)
		}
		if got := jlxResizeCursorShape(spec.ex, spec.ey); got != spec.cursor {
			t.Errorf("%s cursor = %v, want %v", spec.name, got, spec.cursor)
		}
		if got, ok := jlxResizeEdgeSpecForName(spec.name); !ok || got != spec {
			t.Errorf("%s lookup = %+v,%v, want %+v,true", spec.name, got, ok, spec)
		}
		if spec.corner != "" {
			corners = append(corners, spec.corner)
			if got := jlxAdjustCornerName(spec.ex, spec.ey); got != spec.corner {
				t.Errorf("%s corner name = %q, want %q", spec.name, got, spec.corner)
			}
		}
		frame := sdl.Rect{X: 100, Y: 50, W: 600, H: 400}
		rect := jlxResizeRimRect(frame, spec.ex, spec.ey, 12, 26)
		if rect.W <= 0 || rect.H <= 0 || rect.X < frame.X || rect.Y < frame.Y || rect.X+rect.W > frame.X+frame.W || rect.Y+rect.H > frame.Y+frame.H {
			t.Errorf("%s rim rect = %+v, outside %+v", spec.name, rect, frame)
		}
	}
	if len(corners) != 4 || corners[0] != "SE" || corners[1] != "SW" || corners[2] != "NW" || corners[3] != "NE" {
		t.Fatalf("corner order = %v, want [SE SW NW NE]", corners)
	}
	if jlxResizeCursorShape(0, 0) != cursorArrow {
		t.Fatal("no edge did not give the arrow")
	}
	if _, _, ok := jlxResizeEdge("grip"); ok {
		t.Fatal("the grip is read as a resize edge")
	}
}

// TestJukaLinuxGripHighlightsOnlyForCornerDrag checks that only a drag of
// the lower-right corner lights the grip, not an edge or another corner.
func TestJukaLinuxGripHighlightsOnlyForCornerDrag(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	for _, tc := range []struct {
		ex, ey int32
		want   bool
	}{
		{1, 1, true},
		{1, 0, false}, {-1, 0, false}, {0, 1, false}, {0, -1, false},
		{1, -1, false}, {-1, 1, false}, {-1, -1, false},
	} {
		jlx.drag = jlxDrag{win: w.id, resize: true, edgeX: tc.ex, edgeY: tc.ey}
		if got := jlxGripDragActive(w); got != tc.want {
			t.Errorf("grip highlight for edge %d,%d = %v, want %v", tc.ex, tc.ey, got, tc.want)
		}
	}
	jlx.drag = jlxDrag{win: w.id, resize: false, edgeX: 1, edgeY: 1}
	if jlxGripDragActive(w) {
		t.Fatal("a move drag lit the grip")
	}
	jlx.drag = jlxDrag{win: w.id + 1, resize: true, edgeX: 1, edgeY: 1}
	if jlxGripDragActive(w) {
		t.Fatal("another window's corner drag lit the grip")
	}

	// The drawn grip uses the same predicate: accent only for the SE drag.
	L := jlxPaletteNow()
	m := jlxM()
	g.frame()
	frame := jlxWinFrame(w)
	grip := sdl.Rect{X: frame.X + frame.W - m.grip, Y: frame.Y + frame.H - m.grip, W: m.grip, H: m.grip}
	off := (m.grip - 8) * 3 / 4
	sx, sy := grip.X+off, grip.Y+grip.H-5
	for _, spec := range jlxResizeEdgeSpecs {
		jlx.drag = jlxDrag{win: w.id, resize: true, edgeX: spec.ex, edgeY: spec.ey}
		g.frame()
		want := L.muted
		if spec.ex > 0 && spec.ey > 0 {
			want = L.accent
		}
		if got := g.pixel(sx, sy); got != want {
			t.Errorf("drawn grip for %s = %+v, want %+v", spec.name, got, want)
		}
	}
}

// TestJukaLinuxResizeHintGeometry checks that the shared hint helper lights
// each edge and both arms of each corner, and leaves the middle alone.
func TestJukaLinuxResizeHintGeometry(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	L := jlxPaletteNow()
	frame := sdl.Rect{X: 200, Y: 120, W: 500, H: 360}
	corner := jlxS(26)
	for _, tc := range []struct {
		name   string
		ex, ey int32
		pts    [][2]int32
	}{
		{"resize-n", 0, -1, [][2]int32{{frame.X + frame.W/2, frame.Y}, {frame.X + corner, frame.Y}}},
		{"resize-s", 0, 1, [][2]int32{{frame.X + frame.W/2, frame.Y + frame.H - 1}}},
		{"resize-w", -1, 0, [][2]int32{{frame.X, frame.Y + frame.H/2}}},
		{"resize-e", 1, 0, [][2]int32{{frame.X + frame.W - 1, frame.Y + frame.H/2}}},
		{"resize-nw", -1, -1, [][2]int32{{frame.X + corner - 1, frame.Y}, {frame.X, frame.Y + corner - 1}}},
		{"resize-ne", 1, -1, [][2]int32{{frame.X + frame.W - corner, frame.Y}, {frame.X + frame.W - 1, frame.Y + corner - 1}}},
		{"resize-sw", -1, 1, [][2]int32{{frame.X, frame.Y + frame.H - corner}, {frame.X + corner - 1, frame.Y + frame.H - 1}}},
		{"resize-se", 1, 1, [][2]int32{{frame.X + frame.W - corner, frame.Y + frame.H - 1}, {frame.X + frame.W - 1, frame.Y + frame.H - corner}}},
	} {
		_ = g.r.SetDrawColor(0, 0, 0, 255)
		_ = g.r.Clear()
		jlxDrawResizeHint(g.r, L, frame, tc.ex, tc.ey, corner)
		g.r.Present()
		for _, p := range tc.pts {
			if got := g.pixel(p[0], p[1]); got != L.accent {
				t.Errorf("%s hint pixel at %d,%d = %+v, want accent %+v", tc.name, p[0], p[1], got, L.accent)
			}
		}
		if got := g.pixel(frame.X+frame.W/2, frame.Y+frame.H/2); got == L.accent {
			t.Errorf("%s hint lit the middle of the frame", tc.name)
		}
	}
}

// TestJukaLinuxResizeClearsTitleDoubleClick checks that starting or ending a
// resize clears the pending title double click, while a title click keeps it.
func TestJukaLinuxResizeClearsTitleDoubleClick(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 0, false, true)
	jlxOpenSettings(g.cfg)
	w := jlxWinTop()
	frame := jlxWinFrame(w)
	x, y := frame.X+frame.W-2, frame.Y+frame.H/2

	jlx.titleWin = w.id
	jlxWinBeginResize(w, x, y, 1, 0)
	if jlx.titleWin != 0 {
		t.Fatal("starting a resize left the title double-click timer armed")
	}

	jlx.titleWin = w.id
	jlxWinEndDrag(x, y)
	if jlx.titleWin != 0 {
		t.Fatal("ending a resize left the title double-click timer armed")
	}

	// A title click without movement is still a title click: its timer must
	// survive so a real double click can maximize.
	jlxWinBeginDrag(w, x, y, false)
	jlx.titleWin = w.id
	jlxWinEndDrag(x, y)
	if jlx.titleWin != w.id {
		t.Fatal("ending a title click cleared the double-click timer")
	}

	// End to end: a quick title click, an edge drag, then another title click
	// must not toggle maximize.
	jlx.titleWin = 0
	g.frame()
	title := func() sdl.Rect {
		t.Helper()
		for _, h := range jlx.hits {
			if h.id == jlxWinID(w, "title") {
				return h.rect
			}
		}
		t.Fatal("the window drew no title bar")
		return sdl.Rect{}
	}
	bar := title()
	tx, ty := bar.X+80, bar.Y+bar.H/2
	jlxMouseMotion(tx, ty)
	jlxPointerDown(tx, ty, false, g.cfg)
	jlxPointerUp(tx, ty)
	if jlx.titleWin != w.id {
		t.Fatalf("the first title click left title timer %d, want %d", jlx.titleWin, w.id)
	}
	frame = jlxWinFrame(w)
	edgeX, edgeY := frame.X+frame.W-2, frame.Y+frame.H/2
	jlxMouseMotion(edgeX, edgeY)
	jlxPointerDown(edgeX, edgeY, false, g.cfg)
	jlxMouseMotion(edgeX-20, edgeY)
	jlxPointerUp(edgeX-20, edgeY)
	if jlx.titleWin != 0 {
		t.Fatalf("an edge drag between title clicks left title timer %d, want 0", jlx.titleWin)
	}
	g.frame()
	bar = title()
	tx, ty = bar.X+80, bar.Y+bar.H/2
	jlxMouseMotion(tx, ty)
	jlxPointerDown(tx, ty, false, g.cfg)
	jlxPointerUp(tx, ty)
	if w.place != jlxPlaceNormal {
		t.Fatalf("title click after an edge drag toggled place to %d, want normal", w.place)
	}
}

// TestJukaLinuxPadResizeCorners checks that Y turns the Resize corner so the
// D-pad can pull every edge, and that A keeps and B cancels the result.
func TestJukaLinuxPadResizeCorners(t *testing.T) {
	jlxTestDesktop(t)
	cfg := &Config{}
	jlxOpenSettings(cfg)
	w := jlxWinTop()
	area := jlxWorkArea()
	w.rect = jlxWinClamp(sdl.Rect{X: 300, Y: 150, W: 500, H: 400}, w, area)
	step := jlxS(24)

	jlxAdjustBegin(w, true)
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != 1 || ey != 1 {
		t.Fatalf("Resize started at corner %d,%d, want SE", ex, ey)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_Y)
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != -1 || ey != 1 {
		t.Fatalf("Y gave corner %d,%d, want SW", ex, ey)
	}
	for _, tc := range []struct {
		ex, ey int32
		name   string
	}{{-1, 1, "SW"}, {-1, -1, "NW"}, {1, -1, "NE"}, {1, 1, "SE"}} {
		if got := jlxAdjustCornerName(tc.ex, tc.ey); got != tc.name {
			t.Errorf("corner name for %d,%d = %q, want %q", tc.ex, tc.ey, got, tc.name)
		}
	}
	// SW: Left pulls the left edge out (wider) and Down pulls the bottom out.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_LEFT)
	want := sdl.Rect{X: 300 - step, Y: 150, W: 500 + step, H: 400}
	if w.rect != want {
		t.Fatalf("SW Left gave %+v, want %+v", w.rect, want)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_DOWN)
	want.H += step
	if w.rect != want {
		t.Fatalf("SW Down gave %+v, want %+v", w.rect, want)
	}
	// SW -> NW -> NE: Right pulls the right edge out and Up the top edge.
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_Y, sdl.CONTROLLER_BUTTON_Y)
	if ex, ey := jlxAdjustEdges(jlx.adjust); ex != 1 || ey != -1 {
		t.Fatalf("two Y presses gave corner %d,%d, want NE", ex, ey)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	want.W += step
	if w.rect != want {
		t.Fatalf("NE Right gave %+v, want %+v", w.rect, want)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_DPAD_UP)
	want.Y -= step
	want.H += step
	if w.rect != want {
		t.Fatalf("NE Up gave %+v, want %+v", w.rect, want)
	}
	before := jlx.adjust.from
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_B)
	if jlx.adjust.win != 0 || w.rect != before {
		t.Fatalf("B did not cancel Resize: adjust %+v, rect %+v, want %+v", jlx.adjust, w.rect, before)
	}

	// Reopen, turn to SW and shrink the left edge; A keeps it.
	jlxAdjustBegin(w, true)
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_Y, sdl.CONTROLLER_BUTTON_DPAD_RIGHT)
	kept := sdl.Rect{X: 300 + step, Y: 150, W: 500 - step, H: 400}
	if w.rect != kept {
		t.Fatalf("SW Right gave %+v, want %+v", w.rect, kept)
	}
	jlxTestTap(cfg, sdl.CONTROLLER_BUTTON_A)
	if jlx.adjust.win != 0 || w.rect != kept {
		t.Fatalf("A did not keep Resize: adjust %+v, rect %+v, want %+v", jlx.adjust, w.rect, kept)
	}

	// The strip follows the input: a keyboard sees arrows/Tab/Enter/Esc, a
	// pad sees D-pad/Y/A/B.
	oldHint := hintKeyboardNow.Load()
	t.Cleanup(func() { hintKeyboardNow.Store(oldHint) })
	hintKeyboardNow.Store(true)
	keyboard := jlxAdjustHints(true, -1, 1)
	if len(keyboard) != 4 || keyboard[0] != (FooterHint{"Arrows", "Resize SW"}) || keyboard[1] != (FooterHint{"Tab", "Corner"}) || keyboard[2].Button != "Enter" || keyboard[3].Button != "Esc" {
		t.Fatalf("keyboard Resize hints = %+v", keyboard)
	}
	moveHints := jlxAdjustHints(false, 0, 0)
	if len(moveHints) != 3 || moveHints[0] != (FooterHint{"Arrows", "Move"}) || moveHints[1].Button != "Enter" || moveHints[2].Button != "Esc" {
		t.Fatalf("keyboard Move hints = %+v", moveHints)
	}
	hintKeyboardNow.Store(false)
	padHints := jlxAdjustHints(true, -1, 1)
	if len(padHints) != 4 || padHints[0] != (FooterHint{"D-pad", "Resize SW"}) || padHints[1] != (FooterHint{"Y", "Corner"}) || padHints[2].Button != "A" || padHints[3].Button != "B" {
		t.Fatalf("pad Resize hints = %+v", padHints)
	}
}
