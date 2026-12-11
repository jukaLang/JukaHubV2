package main

// cursoricons_test.go — the pointer's icons, its hover mark and its busy ring.
// The pixels themselves need a renderer, so what is checked here is the state
// the drawing reads: which icon a setting asks for, which colour, when the
// pointer changes shape, and when the ring is due.

import (
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func cursorTestConfig(custom map[string]interface{}) *Config {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	for k, v := range custom {
		c.Variables.Custom[k] = v
	}
	return c
}

// TestCursorIconsAreWellFormed keeps every icon a clean bitmap: rectangular,
// only the three bitmap letters, and a hot spot inside the picture.
func TestCursorIconsAreWellFormed(t *testing.T) {
	for shape, spec := range cursorIcons {
		if len(spec.rows) == 0 {
			t.Fatalf("%v: icon has no rows", shape)
		}
		width := len(spec.rows[0])
		for i, row := range spec.rows {
			if len(row) != width {
				t.Fatalf("%v: row %d is %d wide, row 0 is %d", shape, i, len(row), width)
			}
			for _, ch := range row {
				if ch != 'B' && ch != 'W' && ch != '.' {
					t.Fatalf("%v: row %d has %q, want B, W or '.'", shape, i, ch)
				}
			}
		}
		if spec.hotX < 0 || spec.hotX >= int32(width) || spec.hotY < 0 || spec.hotY >= int32(len(spec.rows)) {
			t.Fatalf("%v: hot spot (%d,%d) is outside the %dx%d icon", shape, spec.hotX, spec.hotY, width, len(spec.rows))
		}
		if len(cursorShapeRuns(shape)) == 0 {
			t.Fatalf("%v: icon built no runs", shape)
		}
	}
}

// TestCursorHandOverControl checks the Windows behaviour: the pointer turns
// into a hand only while it is inside a control's rect.
func TestCursorHandOverControl(t *testing.T) {
	oldX, oldY := mouseX, mouseY
	t.Cleanup(func() {
		mouseX, mouseY = oldX, oldY
		cursorHoverShape = cursorArrow
	})
	c := cursorTestConfig(nil)

	cursorHoverShape = cursorArrow
	mouseX, mouseY = 150, 150
	cursorNoteHover(cursorHand, sdl.Rect{X: 100, Y: 100, W: 100, H: 100})
	if got := cursorShownShape(c); got != cursorHand {
		t.Fatalf("over a button the pointer is %v, want the hand", got)
	}

	cursorHoverShape = cursorArrow
	mouseX, mouseY = 20, 20
	cursorNoteHover(cursorHand, sdl.Rect{X: 100, Y: 100, W: 100, H: 100})
	if got := cursorShownShape(c); got != cursorArrow {
		t.Fatalf("off the button the pointer is %v, want the arrow", got)
	}
}

// TestCursorHoverFollowsTheShownPointer pins the hover to the pointer on
// screen: a real mouse left resting over a button cannot claim the hand (and
// so the click frame) for the pad's pointer somewhere else.
func TestCursorHoverFollowsTheShownPointer(t *testing.T) {
	oldX, oldY := mouseX, mouseY
	oldActive, oldDozing, oldVX, oldVY := vcursor.active, vcursor.dozing, vcursor.x, vcursor.y
	t.Cleanup(func() {
		mouseX, mouseY = oldX, oldY
		vcursor.active, vcursor.dozing, vcursor.x, vcursor.y = oldActive, oldDozing, oldVX, oldVY
		cursorHoverShape = cursorArrow
	})
	c := cursorTestConfig(nil)
	r := sdl.Rect{X: 100, Y: 100, W: 100, H: 100}

	// The real mouse rests over the button, but the pad's pointer is up and
	// elsewhere: nothing under that pointer, so no hand under A.
	mouseX, mouseY = 150, 150
	vcursor.active, vcursor.dozing, vcursor.x, vcursor.y = true, false, 20, 20
	cursorHoverShape = cursorArrow
	cursorNoteHover(cursorHand, r)
	if got := cursorShownShape(c); got != cursorArrow {
		t.Fatalf("the pointer away from the button showed %v because the real mouse was over it", got)
	}

	// The pad's pointer moves over the button while the real mouse stays: the
	// hand follows the pointer on screen.
	vcursor.x, vcursor.y = 150, 150
	cursorNoteHover(cursorHand, r)
	if got := cursorShownShape(c); got != cursorHand {
		t.Fatalf("the pointer over the button showed %v, want the hand", got)
	}
}

// TestCursorIdleIcon checks Settings → Cursor icon: the icon the pointer wears
// when nothing claims it, and that the hover hand still wins over it.
func TestCursorIdleIcon(t *testing.T) {
	oldX, oldY := mouseX, mouseY
	t.Cleanup(func() {
		mouseX, mouseY = oldX, oldY
		cursorHoverShape = cursorArrow
	})
	c := cursorTestConfig(map[string]interface{}{cursorIconKey: "dot"})
	cursorHoverShape = cursorArrow
	if got := cursorShownShape(c); got != cursorDot {
		t.Fatalf("idle pointer is %v, want the chosen dot", got)
	}
	mouseX, mouseY = 150, 150
	cursorNoteHover(cursorHand, sdl.Rect{X: 100, Y: 100, W: 100, H: 100})
	if got := cursorShownShape(c); got != cursorHand {
		t.Fatalf("over a button the dot pointer is %v, want the hand", got)
	}
	c.Variables.Custom[cursorIconKey] = "cross"
	if got := cursorIconValue(c); got != cursorCross {
		t.Fatalf("crosshair setting gives %v", got)
	}
	c.Variables.Custom[cursorIconKey] = "nonsense"
	if got := cursorIconValue(c); got != cursorArrow {
		t.Fatalf("unknown icon setting gives %v, want the arrow", got)
	}
}

// TestCursorColourSetting checks Settings → Cursor colour, and the white
// default for a missing or unknown value.
func TestCursorColourSetting(t *testing.T) {
	c := cursorTestConfig(nil)
	if got := cursorPaletteFor(c).Value; got != "white" {
		t.Fatalf("default colour is %q, want white", got)
	}
	c.Variables.Custom[cursorColorKey] = "violet"
	if got := cursorPaletteFor(c).Value; got != "violet" {
		t.Fatalf("chosen colour is %q, want violet", got)
	}
	c.Variables.Custom[cursorColorKey] = "chartreuse"
	if got := cursorPaletteFor(c).Value; got != "white" {
		t.Fatalf("unknown colour is %q, want the white default", got)
	}
	if got := cursorPaletteFor(nil).Value; got != "white" {
		t.Fatalf("nil config colour is %q, want white", got)
	}
}

// TestCursorSettingsRows checks the rows Settings → Controls shows.
func TestCursorSettingsRows(t *testing.T) {
	rows := cursorSettingsRows()
	if len(rows) != 3 {
		t.Fatalf("cursor rows = %d, want 3", len(rows))
	}
	pack, icon, colour := rows[0], rows[1], rows[2]
	if pack.ID != cursorPackKey || icon.ID != cursorIconKey || colour.ID != cursorColorKey {
		t.Fatalf("row ids = %q, %q, %q", pack.ID, icon.ID, colour.ID)
	}
	if got := len(icon.Options(nil)); got != 3 {
		t.Fatalf("icon options = %d, want 3", got)
	}
	if got := len(colour.Options(nil)); got != len(cursorPalettes) {
		t.Fatalf("colour options = %d, want %d", got, len(cursorPalettes))
	}
	c := cursorTestConfig(nil)
	if got := icon.Current(c); got != 0 {
		t.Fatalf("default icon stop = %d, want 0 (arrow)", got)
	}
	if got := colour.Current(c); got != 0 {
		t.Fatalf("default colour stop = %d, want 0 (white)", got)
	}
	c.Variables.Custom[cursorIconKey] = "cross"
	c.Variables.Custom[cursorColorKey] = "green"
	if got := icon.Current(c); got != 2 {
		t.Fatalf("crosshair icon stop = %d, want 2", got)
	}
	for i, p := range cursorPalettes {
		if p.Value == "green" && colour.Current(c) != i {
			t.Fatalf("green colour stop = %d, want %d", colour.Current(c), i)
		}
	}
	if icon.Detail == nil || colour.Detail == nil {
		t.Fatal("a cursor row has no description line")
	}
}

// TestCursorBusyRingWaits checks that a short operation never flashes the
// ring, and that a long one turns it.
func TestCursorBusyRingWaits(t *testing.T) {
	cursorBusySince = time.Time{}
	end := activityBegin("cursor ring test")
	now := time.Now()
	if cursorBusy(now) {
		t.Fatal("the ring is due the instant work starts")
	}
	if !cursorBusy(now.Add(cursorBusyAfter)) {
		t.Fatal("the ring is still off while the work runs")
	}
	end()
	if cursorBusy(now.Add(cursorBusyAfter)) {
		t.Fatal("the ring outlives its work")
	}
}
