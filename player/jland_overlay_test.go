package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJlandChatOverlayFillIsTransparentBlack checks the always-on chat panel is
// a transparent black wash, not an opaque card: the world shows through it.
func TestJlandChatOverlayFillIsTransparentBlack(t *testing.T) {
	fill := jlandChatOverlayFill()
	if fill.R != 0 || fill.G != 0 || fill.B != 0 {
		t.Fatalf("the chat overlay fill is %+v, want black", fill)
	}
	if fill.A == 0 || fill.A >= 255 {
		t.Fatalf("the chat overlay fill alpha is %d, want transparent (between 1 and 254)", fill.A)
	}
}

// TestJlandChatOverlayShowsCommunityChatAlone checks the top-left list reads
// the Discord community channel with no session running, newest last, capped
// to a short list.
func TestJlandChatOverlayShowsCommunityChatAlone(t *testing.T) {
	resetJlandChatForTest(t)
	oldAt, oldSig, oldLines := jlandUI.overlayAt, jlandUI.overlaySig, jlandUI.overlayLines
	t.Cleanup(func() { jlandUI.overlayAt, jlandUI.overlaySig, jlandUI.overlayLines = oldAt, oldSig, oldLines })
	jlandUI.overlayAt, jlandUI.overlaySig, jlandUI.overlayLines = 0, "", nil

	for i := 0; i < 10; i++ {
		postChatMessageFiles("You", fmt.Sprintf("community line %02d", i), nil, false)
	}
	if jlandNet.active() {
		t.Fatal("the test needs no session")
	}
	lines := jlandChatOverlayLines(sdl.GetTicks64())
	if len(lines) == 0 || len(lines) > 8 {
		t.Fatalf("the solo overlay returned %d lines, want 1..8", len(lines))
	}
	if lines[len(lines)-1].Text != "community line 09" {
		t.Fatalf("the newest overlay line is %q, want the newest channel message", lines[len(lines)-1].Text)
	}
	if lines[len(lines)-1].Name != "You" {
		t.Fatalf("the newest overlay line names %q, want the sender", lines[len(lines)-1].Name)
	}
	for _, line := range lines {
		if hasControlRune(line.Name) || hasControlRune(line.Text) {
			t.Fatalf("an overlay line carries a control character: %+v", line)
		}
	}
}

// TestJlandChatOverlayLayoutIsTopLeftAndSmall checks the chat panel sits at
// the top-left of the game view, stays inside it at both handheld geometries,
// draws small wrapped lines with the username beside the message, and keeps
// the newest message last.
func TestJlandChatOverlayLayoutIsTopLeftAndSmall(t *testing.T) {
	legibleTestInitFonts(t)
	font, _ := getCachedFont(&Config{}, "small")
	if font == nil {
		t.Fatal("resolve the small font")
	}
	lines := []jlandChatLine{
		{Name: "Ada", Text: "hello", Source: "discord"},
		{Name: "", Text: "Bo joined the world"},
		{Name: "Bo", Text: strings.Repeat("dig towards the blue stone ", 8)},
		{Name: "Cy", Text: "meet at the big tree"},
		{Name: "Ada", Text: "coming", State: "sending"},
	}
	for _, size := range [][2]int32{{1280, 720}, {640, 480}} {
		view := sdl.Rect{X: 0, Y: 40, W: size[0], H: size[1] - 40}
		panel, rows := jlandChatOverlayLayout(font, view, lines)
		if panel.W <= 0 || panel.H <= 0 {
			t.Fatalf("%dx%d: the chat overlay drew no panel", size[0], size[1])
		}
		if panel.X != view.X+10 || panel.Y != view.Y+10 {
			t.Errorf("%dx%d: chat panel at %d,%d, want top-left %d,%d", size[0], size[1], panel.X, panel.Y, view.X+10, view.Y+10)
		}
		if panel.X < view.X || panel.Y < view.Y || panel.X+panel.W > view.X+view.W || panel.Y+panel.H > view.Y+view.H {
			t.Errorf("%dx%d: chat panel %+v runs outside the view %+v", size[0], size[1], panel, view)
		}
		if len(rows) == 0 || len(rows) > 8 {
			t.Fatalf("%dx%d: chat overlay has %d rows, want 1..8", size[0], size[1], len(rows))
		}
		// The newest message can wrap onto a continuation line: join the rows
		// back to its username row.
		var newest []string
		for i := len(rows) - 1; i >= 0; i-- {
			newest = append([]string{rows[i].Text}, newest...)
			if rows[i].Name != "" {
				break
			}
		}
		if joined := strings.Join(newest, " "); !strings.HasPrefix(joined, "coming") || !strings.Contains(joined, "sending") {
			t.Errorf("%dx%d: the newest message is %q, want the newest message last with its state", size[0], size[1], joined)
		}
		wrapped := false
		for i, row := range rows {
			if row.Y < panel.Y || row.Y+int32(font.Height()) > panel.Y+panel.H {
				t.Errorf("%dx%d: row %d at y %d sits outside the panel %+v", size[0], size[1], i, row.Y, panel)
			}
			if row.TextX <= panel.X || row.TextX >= panel.X+panel.W {
				t.Errorf("%dx%d: row %d text starts at %d, outside the panel %+v", size[0], size[1], i, row.TextX, panel)
			}
			if row.Name != "" {
				nameW, _ := measureText(font, row.Name)
				if row.TextX < row.X+nameW {
					t.Errorf("%dx%d: row %d text starts at %d, under the username %q ending at %d", size[0], size[1], i, row.TextX, row.Name, row.X+nameW)
				}
			} else {
				wrapped = true
			}
			if i > 0 && row.Y <= rows[i-1].Y {
				t.Errorf("%dx%d: row %d is not below row %d", size[0], size[1], i, i-1)
			}
		}
		if !wrapped {
			t.Errorf("%dx%d: a long message did not wrap onto a continuation line", size[0], size[1])
		}
	}
	// Nothing to show means no panel at all.
	if panel, rows := jlandChatOverlayLayout(font, sdl.Rect{W: 1280, H: 720}, nil); panel.W != 0 || len(rows) != 0 {
		t.Errorf("an empty chat list still drew a panel %+v with %d rows", panel, len(rows))
	}
}
