package main

// cursoricons.go — the pointer's look. The arrow drawn by virtualcursor.go
// becomes one of several icons, takes the colour picked in Settings, turns
// into a hand over anything clickable (the way Windows' pointer does), and
// carries a small turning ring beside it while content is loading. A real
// mouse gets the same hand from the system cursor, so a desktop user sees the
// Windows behaviour on the OS pointer too.
//
// Controls mark themselves while they are drawn: a control that has the
// pointer inside its rect calls cursorNoteHover with the shape it wants. The
// mark is collected for the frame and read back at the end, when the pointer
// is drawn (and the system cursor is set), then cleared for the next frame.
// Drawing is the one place every screen has in common — Settings rows, config
// scene buttons, the in-app browser's elements and the keyboard all pass
// through the shared draw helpers this hooks into.

import (
	"math"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// cursorShape is an icon the pointer can wear.
type cursorShape int

const (
	cursorArrow    cursorShape = iota // the idle default, and the hover default
	cursorHand                        // over something a click would press
	cursorCross                       // an idle icon: a crosshair
	cursorDot                         // an idle icon: a dot
	cursorSizeH                       // over a left or right edge
	cursorSizeV                       // over a top or bottom edge
	cursorSizeNWSE                    // over the top-left or bottom-right corner
	cursorSizeNESW                    // over the top-right or bottom-left corner
)

// The Settings keys, stored like every other custom variable.
const (
	cursorIconKey  = "cursorIcon"
	cursorColorKey = "cursorColor"
	cursorPackKey  = "cursorPack"
)

// cursorIconSpec is one icon: the bitmap (B edge, W fill, '.' clear) and the
// hot spot, in bitmap pixels, that sits on the pointer's position.
type cursorIconSpec struct {
	rows       []string
	hotX, hotY int32
}

var cursorIcons = map[cursorShape]cursorIconSpec{
	cursorArrow: {rows: vcursorBitmap[:]},
	// A pointing hand: the index finger's tip is the hot spot.
	cursorHand: {rows: []string{
		"....BB......",
		"...BWWB.....",
		"...BWWB.....",
		"...BWWB.....",
		"...BWWB.....",
		"...BWWBB....",
		"...BWWBWBB..",
		"...BWWBWWB..",
		"BB.BWWBWWB..",
		"BWB.BWWBWWB.",
		"BWWBBWWBWWB.",
		".BWWBWWBWWB.",
		"..BWWBWWBWB.",
		"...BWWBWWB..",
		"....BWWBB...",
		".....BB.....",
	}, hotX: 4, hotY: 0},
	cursorCross: {rows: []string{
		"....B....",
		"....W....",
		"....W....",
		"....W....",
		"BWWWWWWWB",
		"....W....",
		"....W....",
		"....W....",
		"....B....",
	}, hotX: 4, hotY: 4},
	cursorDot: {rows: []string{
		"..BBB..",
		".BWWWB.",
		"BWWWWWB",
		"BWWWWWB",
		"BWWWWWB",
		".BWWWB.",
		"..BBB..",
	}, hotX: 3, hotY: 3},
	// The four resize arrows: two heads with a bar between them. They are
	// drawn in the pointer's colour like the other bitmap icons, and a real
	// mouse gets the operating system's own resize cursor.
	cursorSizeH: {rows: []string{
		"...............",
		"...............",
		"...............",
		"...............",
		"...............",
		"..B.........B..",
		".BWB.......BWB.",
		"BWWWBBBBBBBWWWB",
		".BWB.......BWB.",
		"..B.........B..",
		"...............",
		"...............",
		"...............",
		"...............",
		"...............",
	}, hotX: 7, hotY: 7},
	cursorSizeV: {rows: []string{
		"...............",
		".......B.......",
		"......BWB......",
		".....BWWWB.....",
		"......BWB......",
		"......BWB......",
		"......BWB......",
		"......BWB......",
		"......BWB......",
		"......BWB......",
		".....BWWWB.....",
		"......BWB......",
		".......B.......",
		"...............",
		"...............",
	}, hotX: 7, hotY: 7},
	cursorSizeNWSE: {rows: []string{
		"...............",
		"..B............",
		".BWB...........",
		"BWWWB..........",
		".BWWWB.........",
		"..BWWWB........",
		"...BWWWB.......",
		"....BWWWB......",
		".....BWWWB.....",
		"......BWWWB....",
		".......BWWWB...",
		"........BWWWB..",
		".........BWB...",
		"..........B....",
		"...............",
	}, hotX: 7, hotY: 7},
	cursorSizeNESW: {rows: []string{
		"...............",
		"............B..",
		"...........BWB.",
		"..........BWWWB",
		".........BWWWB.",
		"........BWWWB..",
		".......BWWWB...",
		"......BWWWB....",
		".....BWWWB.....",
		"....BWWWB......",
		"...BWWWB.......",
		"..BWWWB........",
		"...BWB.........",
		"....B..........",
		"...............",
	}, hotX: 7, hotY: 7},
}

// cursorRuns is the built bitmap of one icon, cached per shape.
var cursorRuns = map[cursorShape][]vcursorRun{}

func cursorShapeRuns(shape cursorShape) []vcursorRun {
	if runs, ok := cursorRuns[shape]; ok {
		return runs
	}
	spec, ok := cursorIcons[shape]
	if !ok {
		spec = cursorIcons[cursorArrow]
	}
	runs := vcursorBuildRuns(spec.rows)
	cursorRuns[shape] = runs
	return runs
}

func cursorShapeSpec(shape cursorShape) cursorIconSpec {
	if spec, ok := cursorIcons[shape]; ok {
		return spec
	}
	return cursorIcons[cursorArrow]
}

// cursorPalette is one colour stop of Settings → Controls → Cursor colour.
// Edge is the outline that keeps the pointer readable on either background.
type cursorPalette struct {
	Value, Label string
	Fill, Edge   sdl.Color
}

var cursorPalettes = []cursorPalette{
	{Value: "white", Label: "White", Fill: sdl.Color{R: 250, G: 250, B: 252, A: 255}, Edge: sdl.Color{R: 20, G: 20, B: 24, A: 255}},
	{Value: "black", Label: "Black", Fill: sdl.Color{R: 18, G: 18, B: 22, A: 255}, Edge: sdl.Color{R: 235, G: 235, B: 240, A: 255}},
	{Value: "amber", Label: "Amber", Fill: sdl.Color{R: 255, G: 196, B: 64, A: 255}, Edge: sdl.Color{R: 60, G: 38, B: 0, A: 255}},
	{Value: "cyan", Label: "Cyan", Fill: sdl.Color{R: 96, G: 222, B: 255, A: 255}, Edge: sdl.Color{R: 0, G: 40, B: 60, A: 255}},
	{Value: "green", Label: "Green", Fill: sdl.Color{R: 120, G: 230, B: 140, A: 255}, Edge: sdl.Color{R: 0, G: 45, B: 20, A: 255}},
	{Value: "pink", Label: "Pink", Fill: sdl.Color{R: 255, G: 140, B: 205, A: 255}, Edge: sdl.Color{R: 55, G: 0, B: 35, A: 255}},
	{Value: "red", Label: "Red", Fill: sdl.Color{R: 255, G: 110, B: 100, A: 255}, Edge: sdl.Color{R: 60, G: 8, B: 5, A: 255}},
	{Value: "violet", Label: "Violet", Fill: sdl.Color{R: 180, G: 150, B: 255, A: 255}, Edge: sdl.Color{R: 30, G: 10, B: 60, A: 255}},
}

func cursorStoredValue(c *Config, key string) string {
	if c == nil {
		return ""
	}
	return strings.ToLower(strings.TrimSpace(customStringValue(c.Variables.Custom, key)))
}

// cursorIconValue is the icon the pointer wears when it is over nothing.
func cursorIconValue(c *Config) cursorShape {
	switch cursorStoredValue(c, cursorIconKey) {
	case "dot":
		return cursorDot
	case "cross":
		return cursorCross
	}
	return cursorArrow
}

// cursorPaletteFor is the colour picked in Settings, white by default.
func cursorPaletteFor(c *Config) cursorPalette {
	want := cursorStoredValue(c, cursorColorKey)
	for _, p := range cursorPalettes {
		if p.Value == want {
			return p
		}
	}
	return cursorPalettes[0]
}

// cursorHoverShape is what the controls drawn this frame asked for. It is
// cleared after the pointer is drawn, so a frame with nothing under the
// pointer falls back to the idle icon.
var cursorHoverShape = cursorArrow

// cursorHoverPoint is where the pointer that is actually drawn sits: the
// virtual cursor while it is up, otherwise the real mouse. A control must
// contain this point to claim the hover, so the hand (and its click frame)
// follows the pointer the user sees, not mouseX/mouseY, which can still hold
// the last real-mouse position while the pad moves the pointer elsewhere.
func cursorHoverPoint() (int32, int32) {
	if vcursor.active && !vcursor.dozing {
		return int32(math.Round(vcursor.x)), int32(math.Round(vcursor.y))
	}
	return mouseX, mouseY
}

// cursorShapeRank orders the pointer's claims: a resize edge is the most
// specific, then a hand, then the idle icons. A stronger claim replaces a
// weaker one, so a rim drawn after a body still gets its resize arrow.
func cursorShapeRank(shape cursorShape) int {
	switch shape {
	case cursorSizeH, cursorSizeV, cursorSizeNWSE, cursorSizeNESW:
		return 3
	case cursorHand:
		return 2
	case cursorArrow:
		return 0
	}
	return 1
}

// cursorNoteHover marks the pointer as over a control when it lies inside r.
// A stronger claim replaces a weaker one; a later equal claim wins, so the
// topmost control keeps the shape.
func cursorNoteHover(shape cursorShape, r sdl.Rect) {
	if r.W <= 0 || r.H <= 0 {
		return
	}
	if x, y := cursorHoverPoint(); !pointInRect(x, y, r) {
		return
	}
	if cursorHoverShape == shape {
		return
	}
	if cursorShapeRank(shape) >= cursorShapeRank(cursorHoverShape) {
		cursorHoverShape = shape
	}
}

// cursorShownShape is the icon to draw right now: the hover shape if a
// control claimed the pointer, the idle icon otherwise.
func cursorShownShape(c *Config) cursorShape {
	if cursorHoverShape != cursorArrow {
		return cursorHoverShape
	}
	return cursorIconValue(c)
}

// ── The busy ring ──────────────────────────────────────────────────────────

// cursorBusySince holds the moment the ring's work started, so a short
// operation does not flick its ring for one frame.
var cursorBusySince time.Time

// cursorBusyAfter is how long work must run before the ring shows.
const cursorBusyAfter = 250 * time.Millisecond

// cursorBusy reports whether work is open long enough to show the ring.
func cursorBusy(now time.Time) bool {
	if !activityBusyActive(now) {
		cursorBusySince = time.Time{}
		return false
	}
	if cursorBusySince.IsZero() {
		cursorBusySince = now
	}
	return now.Sub(cursorBusySince) >= cursorBusyAfter
}

// cursorPointerShown is the point the pointer occupies when it is visible: the
// right-stick pointer while it is up, otherwise the real mouse while its
// cursor is not hidden. ok is false when neither is on screen.
func cursorPointerShown() (int32, int32, bool) {
	// Mouse mode gives the pointer up while the on-screen keyboard is showing
	// (vcursor_mode.go); the D-pad moves the keyboard there.
	if vcursor.active && !vcursor.dozing && !(vcursor.mode && virtualKeyboardActive) {
		return int32(math.Round(vcursor.x)), int32(math.Round(vcursor.y)), true
	}
	if mouseHide.hidden {
		return 0, 0, false
	}
	wx, wy, _ := sdl.GetMouseState()
	x, y := physicalToLogical(wx, wy)
	return x, y, true
}

// cursorSpinnerRender draws the small ring beside the pointer: eight dots
// turning once a second, brightest at the head, in the pointer's colour.
func cursorSpinnerRender(renderer *sdl.Renderer, config *Config, cx, cy int32, now time.Time) {
	if renderer == nil {
		return
	}
	pal := cursorPaletteFor(config)
	const dots = 8
	const radius = int32(10)
	phase := float64(now.UnixNano()%int64(time.Second)) / float64(time.Second)
	head := int(phase * dots)
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	for i := 0; i < dots; i++ {
		ang := (float64(i)/dots)*2*math.Pi - math.Pi/2
		dx := int32(math.Round(math.Cos(ang) * float64(radius)))
		dy := int32(math.Round(math.Sin(ang) * float64(radius)))
		trail := float64((i-head+dots)%dots) / float64(dots-1)
		alpha := uint8(60 + 195*trail)
		// A dark seat under every dot keeps the ring readable on white pages
		// and in the browser, where the pointer crosses bright content.
		_ = renderer.SetDrawColor(pal.Edge.R, pal.Edge.G, pal.Edge.B, uint8(float64(alpha)*0.55))
		_ = renderer.FillRect(&sdl.Rect{X: cx + dx - 2, Y: cy + dy - 2, W: 5, H: 5})
		_ = renderer.SetDrawColor(pal.Fill.R, pal.Fill.G, pal.Fill.B, alpha)
		_ = renderer.FillRect(&sdl.Rect{X: cx + dx - 1, Y: cy + dy - 1, W: 3, H: 3})
	}
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
}

// ── The real mouse ─────────────────────────────────────────────────────────

// cursorSystemCache holds the system cursors SDL built for us, and which one
// is in force, so SDL is only called on a change.
var cursorSystemCache = map[sdl.SystemCursor]*sdl.Cursor{}
var cursorSystemApplied sdl.SystemCursor
var cursorSystemSet bool

// cursorSystemID is the OS cursor for a shape. The resize arrows are the
// system's own, so a real mouse shows the same edge it can drag.
func cursorSystemID(shape cursorShape) sdl.SystemCursor {
	switch shape {
	case cursorHand:
		return sdl.SystemCursor(sdl.SYSTEM_CURSOR_HAND)
	case cursorSizeH:
		return sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZEWE)
	case cursorSizeV:
		return sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENS)
	case cursorSizeNWSE:
		return sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENWSE)
	case cursorSizeNESW:
		return sdl.SystemCursor(sdl.SYSTEM_CURSOR_SIZENESW)
	}
	return sdl.SystemCursor(sdl.SYSTEM_CURSOR_ARROW)
}

// cursorApplySystemCursor hands the real mouse the same shape the drawn
// pointer has: a hand over a control, a resize arrow over an edge, an arrow
// otherwise. The OS draws its own pointer, so this is how a desktop user gets
// the Windows behaviour. Nothing is done while mousehide has the cursor away.
func cursorApplySystemCursor(shape cursorShape, config *Config) {
	if mouseHide.hidden {
		return
	}
	id := cursorSystemID(shape)
	if cursorSystemSet && id == cursorSystemApplied {
		return
	}
	cursor, ok := cursorSystemCache[id]
	if !ok {
		cursor = sdl.CreateSystemCursor(id)
		if cursor == nil {
			return
		}
		cursorSystemCache[id] = cursor
	}
	sdl.SetCursor(cursor)
	cursorSystemApplied, cursorSystemSet = id, true
}

// cursorOverlayRender finishes the pointer for the frame: it sets the system
// cursor's shape, draws the busy ring beside whichever pointer is on screen,
// and clears the collected hover mark for the next frame.
func cursorOverlayRender(renderer *sdl.Renderer, config *Config) {
	defer func() { cursorHoverShape = cursorArrow }()
	cursorApplySystemCursor(cursorShownShape(config), config)
	now := time.Now()
	if !cursorBusy(now) {
		return
	}
	x, y, ok := cursorPointerShown()
	if !ok {
		return
	}
	// Beside the pointer, low and right of the hot spot, so the arrow's tip
	// and the thing it points at stay visible.
	cursorSpinnerRender(renderer, config, x+10, y+22, now)
}

// ── Settings → Controls ────────────────────────────────────────────────────

func cursorIconLabel(shape cursorShape) string {
	switch shape {
	case cursorDot:
		return "Dot"
	case cursorCross:
		return "Crosshair"
	}
	return "Arrow"
}

func cursorPackLabel(value string) string {
	if value == "blossom" {
		return "Blossom"
	}
	return "Default"
}

// cursorSettingsRows are the two pointer rows of Settings → Controls, after
// the mouse mode rows (vcursor_mode.go).
func cursorSettingsRows() []setRow {
	return []setRow{
		{
			ID: cursorPackKey, Label: "Cursor pack", Kind: setKindChoice,
			Detail: setStatic("The pointer's artwork: Blossom draws the hand sprites by Blossom, Default draws the arrow below"),
			Options: func(*Config) []setOption {
				return []setOption{
					{Value: "default", Label: "Default"},
					{Value: "blossom", Label: "Blossom"},
				}
			},
			Current: func(c *Config) int {
				if cursorStoredValue(c, cursorPackKey) == "blossom" {
					return 1
				}
				return 0
			},
			Choose: func(c *Config, value string) {
				setStoreString(c, cursorPackKey, value)
				setToast("Cursor pack: " + cursorPackLabel(value))
			},
		},
		{
			ID: cursorIconKey, Label: "Cursor icon", Kind: setKindChoice,
			Detail: setStatic("The pointer's shape when it is not over a button"),
			Options: func(*Config) []setOption {
				return []setOption{
					{Value: "arrow", Label: "Arrow"},
					{Value: "dot", Label: "Dot"},
					{Value: "cross", Label: "Crosshair"},
				}
			},
			Current: func(c *Config) int {
				switch cursorIconValue(c) {
				case cursorDot:
					return 1
				case cursorCross:
					return 2
				}
				return 0
			},
			Choose: func(c *Config, value string) {
				setStoreString(c, cursorIconKey, value)
				setToast("Cursor icon: " + cursorIconLabel(cursorIconValue(c)))
			},
		},
		{
			ID: cursorColorKey, Label: "Cursor colour", Kind: setKindChoice,
			Detail: setStatic("The pointer's colour; it turns into a hand over a button"),
			Options: func(*Config) []setOption {
				out := make([]setOption, 0, len(cursorPalettes))
				for _, p := range cursorPalettes {
					out = append(out, setOption{Value: p.Value, Label: p.Label})
				}
				return out
			},
			Current: func(c *Config) int {
				want := cursorPaletteFor(c).Value
				for i, p := range cursorPalettes {
					if p.Value == want {
						return i
					}
				}
				return 0
			},
			Choose: func(c *Config, value string) {
				setStoreString(c, cursorColorKey, value)
				setToast("Cursor colour: " + cursorPaletteFor(c).Label)
			},
		},
	}
}
