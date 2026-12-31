package main

// jland_hud_test.go — the session's two in-world surfaces, with real fonts.
//
// The session sheet's rows and the world's session chip both carry text a
// friend depends on: an invite's address and five-character code, or whose
// world you are in and how many people are there. A row used to draw
// `label · detail` as one ellipsized line, so a narrow card cut the end of the
// detail — the code itself — and a short card dropped the detail whole. Both
// are measured here at the Smart Pro's 1280×720 and the smaller 640×480, with
// the repo's own Inter at the size each surface draws, so a row that cuts the
// code or a chip that runs off the world fails.

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// jlandHudFonts resolves the faces the sheet's rows and the chip draw with —
// the body role the sheet passes to drawGlassRow, and the label role the HUD
// draws the chip in — through the same calls the renderers make.
func jlandHudFonts(t *testing.T) (body, label *ttf.Font) {
	t.Helper()
	legibleTestInitFonts(t)
	config := &Config{}
	body = FontForRole(config, TypeBody)
	label = FontForRole(config, TypeLabel)
	if body == nil || label == nil {
		t.Fatalf("resolve the body and label fonts")
	}
	return body, label
}

// TestJlandSessionRowsKeepTheInvite measures every session row at both
// geometries: the value is drawn whole (its address and code never cut), the
// label takes only the room the value leaves, and a label too long for that
// room is ellipsized while the value stays whole.
func TestJlandSessionRowsKeepTheInvite(t *testing.T) {
	body, _ := jlandHudFonts(t)
	screens := []struct {
		name  string
		width int32
	}{{"1280×720", 1280}, {"640×480", 640}}
	// The rows the session sheet really offers, with the values it draws
	// beside them: the invite of the last session, a failed invite, a nearby
	// room and the host's own offer.
	rows := []struct{ label, detail string }{
		{"Join again", "192.168.1.42:8320 H7KQ2"},
		// The longest invite the session sheet ships: a full IPv6 address.
		{"Join again", "fe80::8c2d:71ff:fe13:9a4b:8320 K7QXZ"},
		{"Try again", "juka-hub.local:8320 K3M9P"},
		{"JUKA2", "Alex's deck · 3 in the world"},
		{"Host a session", "Share this world on your Wi-Fi"},
	}
	for _, screen := range screens {
		rowW := jlandSheetCardWidth(sdl.Rect{W: screen.width}) - 2*OverlayPadX
		for _, row := range rows {
			label, labelX, value, valueX := glassRowTexts(body, row.label, row.detail, rowW)
			// The draw path strips the catalogue markers (uiUnmarkTranslated);
			// the test reads what the player sees, the unmarked text.
			label, value = uiUnmarkTranslated(label), uiUnmarkTranslated(value)
			lw, _ := measureText(body, label)
			vw, _ := measureText(body, value)
			t.Logf("%s: %q + %q in a %d px row → label %q %d px at %d, value %q %d px at %d",
				screen.name, row.label, row.detail, rowW, label, lw, labelX, value, vw, valueX)
			if value != row.detail {
				t.Errorf("%s: the row %q cut its value to %q — the address and code must be drawn whole",
					screen.name, row.label, value)
			}
			if value == "" {
				t.Errorf("%s: the row %q drew no value at all", screen.name, row.label)
			}
			if valueX+int32(vw) > rowW-SpaceSM {
				t.Errorf("%s: the row %q drew its value to %d px, past the %d px inset",
					screen.name, row.label, valueX+int32(vw), rowW-SpaceSM)
			}
			if label != "" && labelX+int32(lw) > valueX-SpaceMD {
				t.Errorf("%s: the row %q drew its label to %d px, into the value at %d px",
					screen.name, row.label, labelX+int32(lw), valueX)
			}
		}
	}
	// A label too long for the room its value leaves is ellipsized, and the
	// value is still drawn whole.
	long := "Restore the world you were playing before this session"
	label, labelX, value, valueX := glassRowTexts(body, long, "192.168.1.42:8320 H7KQ2", 560)
	label, value = uiUnmarkTranslated(label), uiUnmarkTranslated(value)
	lw, _ := measureText(body, label)
	t.Logf("a long label: %q %d px at %d, value %q at %d", label, lw, labelX, value, valueX)
	if label == long {
		t.Errorf("the row drew %q whole; the value needs its room", long)
	}
	if !strings.HasSuffix(label, "…") {
		t.Errorf("the row cut %q without an ellipsis: %q", long, label)
	}
	if value != "192.168.1.42:8320 H7KQ2" {
		t.Errorf("the long label cut the value to %q", value)
	}
	// A value wider than the row alone is ellipsized rather than drawn off
	// the card, and the text is never deleted.
	if _, _, wide, _ := glassRowTexts(body, "Join again", strings.Repeat("a", 120), 200); uiUnmarkTranslated(wide) == "" {
		t.Errorf("a value wider than the row was deleted instead of ellipsized")
	}
}

// TestJlandSessionChipNamesTheSession checks the chip's text (the code while
// hosting, whose world while joined, nothing alone), that the sheet's hint and
// the chip name the same count, and that the chip's own box stays inside the
// world at both geometries with the ore chips below it — the code is never cut
// off the world's edge.
func TestJlandSessionChipNamesTheSession(t *testing.T) {
	_, font := jlandHudFonts(t)
	cases := []struct {
		hosting, joined bool
		room, code      string
		players         int
		want            string
	}{
		{hosting: true, code: "H7KQ2", players: 3, want: "H7KQ2 · 3 in the world"},
		{hosting: true, code: "H7KQ2", players: 1, want: "H7KQ2 · waiting for friends"},
		{hosting: true, players: 2, want: "Session · 2 in the world"},
		{joined: true, room: "Alex's deck", players: 2, want: "In Alex's deck · 2 in the world"},
		{joined: true, room: "Alex's deck", players: 1, want: "In Alex's deck · 1 in the world"},
		{joined: true, players: 1, want: "In a friend's world · 1 in the world"},
		{want: ""},
	}
	for _, c := range cases {
		if got := jlandSessionChipText(c.hosting, c.joined, c.room, c.code, c.players); got != c.want {
			t.Errorf("hosting %v joined %v room %q code %q players %d reads %q, want %q",
				c.hosting, c.joined, c.room, c.code, c.players, got, c.want)
		}
	}
	// The sheet's hint and the chip name the count from one owner: a host on
	// their own is waiting for friends on both, never "1 in the world".
	if got := jlandSessionCount(true, 1); got != "waiting for friends" {
		t.Errorf("a host alone counts %q, want waiting for friends", got)
	}
	if got := jlandSessionCount(true, 3); got != "3 in the world" {
		t.Errorf("three in the world count %q", got)
	}
	if got := jlandSessionCount(false, 1); got != "1 in the world" {
		t.Errorf("a joiner alone counts %q", got)
	}
	if got := jlandSessionCount(false, 0); got != "" {
		t.Errorf("an empty world counts %q, want nothing", got)
	}
	if chip := jlandSessionChipText(true, false, "", "H7KQ2", 1); !strings.Contains(chip, jlandSessionCount(true, 1)) {
		t.Errorf("the chip %q does not say what the sheet's hint says", chip)
	}
	screens := []struct {
		name  string
		width int32
	}{{"1280×720", 1280}, {"640×480", 640}}
	texts := []string{"H7KQ2 · 7 in the world", "In The Legend of Zelda's deck · 12 in the world"}
	for _, screen := range screens {
		room := jlandSessionChipRoom(screen.width)
		if room < 120 || room > screen.width/2 {
			t.Errorf("%s: the chip room %d px is not within half the world (120 px at least)", screen.name, room)
		}
		for _, text := range texts {
			// The chip is drawn with the marks stripped (uiUnmarkTranslated),
			// so the check reads what the player sees.
			drawn := uiUnmarkTranslated(ellipsize(font, text, room))
			w, _ := measureText(font, drawn)
			t.Logf("%s: chip %q → %q %d px in %d px", screen.name, text, drawn, w, room)
			if int32(w) > room {
				t.Errorf("%s: the chip drew %q %d px in a %d px room", screen.name, drawn, w, room)
			}
			if drawn != text && !strings.HasSuffix(drawn, "…") {
				t.Errorf("%s: the chip cut %q without an ellipsis: %q", screen.name, text, drawn)
			}
		}
		// The code is the part a friend types, so it is never the text the
		// chip gives way: the longest shipped device name still keeps it.
		if drawn := uiUnmarkTranslated(ellipsize(font, "H7KQ2 · waiting for friends", room)); !strings.HasPrefix(drawn, "H7KQ2") {
			t.Errorf("%s: the chip reads %q, cutting the code first", screen.name, drawn)
		}
	}

	// The chip's box is one owner (jlandSessionChipRect): it stays inside
	// the world at both geometries — a long room name never pushes it off
	// the left edge — and the ore chips below it keep their line.
	oldHosting, oldCode, oldPlayers := jlandNet.hosting, jlandNet.code, jlandNet.players
	jlandNet.hosting, jlandNet.code, jlandNet.players = true, "H7KQ2", make([]jlandNetPlayer, 3)
	t.Cleanup(func() { jlandNet.hosting, jlandNet.code, jlandNet.players = oldHosting, oldCode, oldPlayers })
	views := []sdl.Rect{{W: 1280, H: 720}, {W: 640, H: 480}}
	for _, view := range views {
		chip, text := jlandSessionChipRect(font, view)
		if chip.W <= 0 || text == "" {
			t.Fatalf("a %dx%d world draws no chip", view.W, view.H)
		}
		if chip.X < view.X+8 || chip.X+chip.W > view.X+view.W-8 {
			t.Errorf("the %dx%d chip %d..%d is off the world's edge", view.W, view.H, chip.X, chip.X+chip.W)
		}
		if chip.Y < view.Y+8 {
			t.Errorf("the %dx%d chip starts above the world", view.W, view.H)
		}
		if top := jlandChipsTop(view, chip); top < chip.Y+chip.H {
			t.Errorf("the %dx%d ore chips at %d px overlap the chip ending at %d px", view.W, view.H, top, chip.Y+chip.H)
		}
	}
	if top := jlandChipsTop(views[0], sdl.Rect{}); top != views[0].Y+12 {
		t.Errorf("with no session the ore chips start at %d px, want %d", top, views[0].Y+12)
	}
}
