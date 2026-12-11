package main

// cursorpack_test.go — the artwork packs behind Settings → Controls → Cursor
// pack. The choice was stored and never read before this, so these tests pin
// what a user now sees: the pack's own frames (arrow, pointing hand, the hand's
// click frame) rasterised from the designer's SVG, each with a hot spot on the
// tip, and the default pack still drawing the bitmap icons.

import (
	"bytes"
	"image"
	"image/png"
	"math"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func TestCursorPackName(t *testing.T) {
	cases := []struct {
		value string
		want  string
	}{
		{"", ""},
		{"default", ""},
		{"Default", ""},
		{"blossom", cursorPackBlossom},
		{"Blossom", cursorPackBlossom},
		{" blossom ", cursorPackBlossom},
		{"nonsense", ""},
	}
	for _, c := range cases {
		cfg := &Config{}
		if c.value != "" {
			cfg.Variables.Custom = map[string]interface{}{cursorPackKey: c.value}
		}
		if got := cursorPackName(cfg); got != c.want {
			t.Errorf("cursorPackName(%q) = %q, want %q", c.value, got, c.want)
		}
	}
	if got := cursorPackName(nil); got != "" {
		t.Errorf("cursorPackName(nil) = %q, want the default pack", got)
	}
}

// TestCursorPackRowKeepsAWayBack checks Settings → Controls → Cursor pack is
// a two-way choice: both values are listed, the current one is marked, and the
// default is always offered, so a pack that draws badly can be undone.
func TestCursorPackRowKeepsAWayBack(t *testing.T) {
	rows := cursorSettingsRows()
	if len(rows) == 0 || rows[0].ID != cursorPackKey {
		t.Fatalf("the first cursor row is %q, want the pack row", rows[0].ID)
	}
	opts := rows[0].Options(nil)
	values := make([]string, 0, len(opts))
	for _, o := range opts {
		values = append(values, o.Value)
	}
	if len(values) != 2 || values[0] != cursorPackDefaultName || values[1] != cursorPackBlossom {
		t.Fatalf("pack options = %v, want default then blossom", values)
	}
	plain := cursorTestConfig(nil)
	if got := rows[0].Current(plain); got != 0 {
		t.Fatalf("default pack stop = %d, want 0", got)
	}
	picked := cursorTestConfig(map[string]interface{}{cursorPackKey: cursorPackBlossom})
	if got := rows[0].Current(picked); got != 1 {
		t.Fatalf("blossom pack stop = %d, want 1", got)
	}
	if rows[0].Detail == nil {
		t.Fatal("the pack row has no description line")
	}
}

func TestCursorPackFrame(t *testing.T) {
	art := cursorPacks[cursorPackBlossom]
	cases := []struct {
		name    string
		shape   cursorShape
		pressed bool
		want    string
		ok      bool
	}{
		{"idle", cursorArrow, false, art.Idle, true},
		{"hover", cursorHand, false, art.Hover, true},
		{"click", cursorHand, true, art.Press, true},
		// A over empty page presses nothing: the click mark belongs to the hand
		// that is over something, and the pointer keeps its arrow.
		{"click over nothing is not the click frame", cursorArrow, true, art.Idle, true},
		// A dot or crosshair is not part of a pack: its bitmap icon stays.
		{"dot", cursorDot, false, "", false},
		{"crosshair", cursorCross, false, "", false},
	}
	for _, c := range cases {
		got, ok := cursorPackFrame(art, c.shape, c.pressed)
		if got != c.want || ok != c.ok {
			t.Errorf("%s: frame = %q, %v; want %q, %v", c.name, got, ok, c.want, c.ok)
		}
	}
	// The click frame is a different drawing from the hover one, or pressing
	// over a control would look like nothing happened.
	if art.Press == art.Hover || art.Press == art.Idle {
		t.Fatalf("the pack's frames are not distinct: %+v", art)
	}
}

// TestCursorPackFramesRasterize draws every frame the way the pointer does and
// checks the rasteriser really produced the artwork: pixels with alpha, a hot
// spot on the topmost drawn pixel, and an arrow whose tip is in the frame's
// left half (a hand's fingertip is further in).
func TestCursorPackFramesRasterize(t *testing.T) {
	art := cursorPacks[cursorPackBlossom]
	frames := map[string]string{
		"arrow": art.Idle,
		"hand":  art.Hover,
		"click": art.Press,
	}
	for name, path := range frames {
		pngBytes, w, h, ok := cursorPackImage(path)
		if !ok {
			t.Fatalf("%s (%s) did not rasterise", name, path)
		}
		if w <= 0 || h <= 0 || w > cursorPackMaxSide || h > cursorPackMaxSide {
			t.Fatalf("%s is %d×%d logical px", name, w, h)
		}
		frame, err := png.Decode(bytes.NewReader(pngBytes))
		if err != nil {
			t.Fatalf("%s: decode: %v", name, err)
		}
		// The raster is bigger than the drawn size (the sampler blends real
		// pixels on the way down/up), which is what keeps the vector crisp.
		if tw := frame.Bounds().Dx(); tw < int(w) || tw > int(w)*3 {
			t.Fatalf("%s raster is %d px wide for a %d px frame", name, tw, w)
		}
		if th := frame.Bounds().Dy(); th < int(h) {
			t.Fatalf("%s raster is %d px tall for a %d px frame", name, th, h)
		}
		hotX, hotY, ok := cursorPackHotspot(frame)
		if !ok {
			t.Fatalf("%s has no opaque pixel: the artwork did not draw", name)
		}
		if hotX < 0 || hotY < 0 || hotX >= int32(frame.Bounds().Dx()) || hotY >= int32(frame.Bounds().Dy()) {
			t.Fatalf("%s hot spot %d,%d is outside the raster", name, hotX, hotY)
		}
		// The hot spot is the topmost drawn pixel: nothing is drawn above it.
		for row := 0; row < int(hotY); row++ {
			for col := 0; col < frame.Bounds().Dx(); col++ {
				if _, _, _, a := frame.At(col, row).RGBA(); a>>8 >= cursorPackAlpha {
					t.Fatalf("%s draws at %d,%d above its hot spot row %d", name, col, row, hotY)
				}
			}
		}
		covered := 0
		for row := 0; row < frame.Bounds().Dy(); row++ {
			for col := 0; col < frame.Bounds().Dx(); col++ {
				if _, _, _, a := frame.At(col, row).RGBA(); a>>8 >= cursorPackAlpha {
					covered++
				}
			}
		}
		total := frame.Bounds().Dx() * frame.Bounds().Dy()
		if covered*100/total < 5 {
			t.Fatalf("%s covers %d of %d pixels: the artwork is nearly empty", name, covered, total)
		}
		if name == "arrow" && hotX*2 > int32(frame.Bounds().Dx()) {
			t.Fatalf("the arrow's tip is at x=%d of %d: that is not its left tip", hotX, frame.Bounds().Dx())
		}
		// The hot spot is scaled to the drawn size, and lands inside it.
		if sx := cursorPackScaleHot(hotX, int32(frame.Bounds().Dx()), w); sx < 0 || sx >= w {
			t.Fatalf("%s hot spot x scaled to %d, outside the drawn %d", name, sx, w)
		}
		if sy := cursorPackScaleHot(hotY, int32(frame.Bounds().Dy()), h); sy < 0 || sy >= h {
			t.Fatalf("%s hot spot y scaled to %d, outside the drawn %d", name, sy, h)
		}
	}
}

// TestCursorPackMissingArtFallsBack pins the never-vanish rule: a pack whose
// artwork cannot be read answers "not drawn", so the caller keeps its bitmap
// icon instead of leaving the screen without a pointer.
func TestCursorPackMissingArtFallsBack(t *testing.T) {
	if _, _, _, ok := cursorPackImage("cursorsprites/blossom/nope.svg"); ok {
		t.Fatal("a missing frame rasterised")
	}
	if _, ok := cursorPackTexture(nil, "cursorsprites/blossom/point.svg"); ok {
		t.Fatal("a frame was drawn without a renderer")
	}
	if cursorPackDraw(nil, &Config{}, cursorArrow) {
		t.Fatal("a frame was drawn without a renderer")
	}
}

// cursorTestSurface draws into a software renderer, the way the pointer is
// drawn over a finished frame, and hands back the pixels.
type cursorTestSurface struct {
	surface  *sdl.Surface
	renderer *sdl.Renderer
}

func newCursorTestSurface(t *testing.T, w, h int32) *cursorTestSurface {
	t.Helper()
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("SDL video: %v", err)
	}
	surface, err := sdl.CreateRGBSurface(0, w, h, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		t.Fatalf("software renderer: %v", err)
	}
	// Frames are cached by artwork path; a texture made by another test's
	// renderer would not draw here.
	cursorPackClearCache()
	t.Cleanup(func() {
		cursorPackClearCache()
		_ = renderer.Destroy()
		surface.Free()
	})
	return &cursorTestSurface{surface: surface, renderer: renderer}
}

// draw paints one pointer state over a flat green background and reads the
// pixels back.
func (s *cursorTestSurface) draw(t *testing.T, cfg *Config, x, y float64, shape cursorShape, pressed bool) *image.NRGBA {
	t.Helper()
	prevActive, prevX, prevY, prevPressed, prevShape := vcursor.active, vcursor.x, vcursor.y, vcursor.pressed, cursorHoverShape
	vcursor.active, vcursor.x, vcursor.y, vcursor.pressed = true, x, y, pressed
	cursorHoverShape = shape
	t.Cleanup(func() {
		vcursor.active, vcursor.x, vcursor.y, vcursor.pressed, cursorHoverShape = prevActive, prevX, prevY, prevPressed, prevShape
	})
	_ = s.renderer.SetDrawColor(0, 160, 0, 255)
	_ = s.renderer.Clear()
	vcursorRender(s.renderer, cfg)
	s.renderer.Present()
	conv, err := s.surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil || conv == nil {
		t.Fatalf("convert: %v", err)
	}
	defer conv.Free()
	w, h, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for row := 0; row < h; row++ {
		copy(img.Pix[row*img.Stride:row*img.Stride+w*4], src[row*pitch:row*pitch+w*4])
	}
	return img
}

// cursorDrawnPixels counts what differs from the background and where the
// topmost drawn pixel is.
func cursorDrawnPixels(img *image.NRGBA) (count, topY, topX int) {
	topY, topX = -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R == 0 && c.G == 160 && c.B == 0 && c.A == 255 {
				continue
			}
			count++
			if topY < 0 {
				topY, topX = y, x
			}
		}
	}
	return count, topY, topX
}

// cursorDrawnBounds is the box around what differs from the test background.
// The click-frame test uses it to compare where the hand's body sits, not just
// that some pixels were drawn.
func cursorDrawnBounds(img *image.NRGBA) (minX, minY, maxX, maxY int) {
	minX, minY, maxX, maxY = -1, -1, -1, -1
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := b.Min.X; x < b.Max.X; x++ {
			c := img.NRGBAAt(x, y)
			if c.R == 0 && c.G == 160 && c.B == 0 && c.A == 255 {
				continue
			}
			if minX < 0 || x < minX {
				minX = x
			}
			if minY < 0 || y < minY {
				minY = y
			}
			if x > maxX {
				maxX = x
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	return minX, minY, maxX, maxY
}

// TestCursorPackClickFrameKeepsTheHoverAnchor pins the hand in place when A is
// pressed. The click artwork bends the finger, so its topmost pixel is the
// knuckle 12 raster pixels down, not the fingertip; anchoring that pixel moved
// the whole hand up under the pointer (the reported click-sprite shift). The
// click frame now uses the hover tip's anchor, and the hand's body stays put.
func TestCursorPackClickFrameKeepsTheHoverAnchor(t *testing.T) {
	s := newCursorTestSurface(t, 120, 120)
	blossom := &Config{}
	blossom.Variables.Custom = map[string]interface{}{cursorPackKey: cursorPackBlossom}
	art := cursorPacks[cursorPackBlossom]
	hoverTex, ok := cursorPackTexture(s.renderer, art.Hover)
	if !ok {
		t.Fatal("the hover frame did not rasterise")
	}
	pressTex, ok := cursorPackTexture(s.renderer, art.Press)
	if !ok {
		t.Fatal("the click frame did not rasterise")
	}
	ax, ay := cursorPackAnchor(s.renderer, art, art.Press, pressTex)
	if ax != hoverTex.hotX || ay != hoverTex.hotY {
		t.Fatalf("the click frame is anchored at %d,%d, want the hover tip %d,%d", ax, ay, hoverTex.hotX, hoverTex.hotY)
	}

	hover := s.draw(t, blossom, 60, 60, cursorHand, false)
	press := s.draw(t, blossom, 60, 60, cursorHand, true)
	hMinX, _, hMaxX, hMaxY := cursorDrawnBounds(hover)
	pMinX, _, pMaxX, pMaxY := cursorDrawnBounds(press)
	near := func(a, b int) bool {
		d := a - b
		return d >= -1 && d <= 1
	}
	if !near(hMinX, pMinX) || !near(hMaxX, pMaxX) || !near(hMaxY, pMaxY) {
		t.Fatalf("the click frame moved the hand: hover x %d..%d bottom %d, press x %d..%d bottom %d",
			hMinX, hMaxX, hMaxY, pMinX, pMaxX, pMaxY)
	}
}

// TestCursorPackFrameFollowsHoverNotA locks the rule at the state level: the
// frame is chosen from what the pointer is over, never from A alone. A held
// over empty page is the idle arrow; A held over a control is the click mark;
// letting go there returns to the hover hand, not to the arrow.
func TestCursorPackFrameFollowsHoverNotA(t *testing.T) {
	art := cursorPacks[cursorPackBlossom]
	prevHover, prevX, prevY := cursorHoverShape, mouseX, mouseY
	t.Cleanup(func() { cursorHoverShape, mouseX, mouseY = prevHover, prevX, prevY })

	// Nothing under the pointer: the hover mark is the arrow, so even a held A
	// draws the idle frame.
	mouseX, mouseY, cursorHoverShape = -100, -100, cursorArrow
	if shape := cursorShownShape(&Config{}); shape != cursorArrow {
		t.Fatalf("nothing under the pointer showed shape %v, want the arrow", shape)
	}
	if got, ok := cursorPackFrame(art, cursorShownShape(&Config{}), true); !ok || got != art.Idle {
		t.Fatalf("A held over nothing drew %q (ok=%v), want the idle frame %q", got, ok, art.Idle)
	}

	// A control claims the pointer: press draws the click mark, release the
	// hover hand.
	mouseX, mouseY = 100, 100
	cursorNoteHover(cursorHand, sdl.Rect{X: 90, Y: 90, W: 20, H: 20})
	shape := cursorShownShape(&Config{})
	if shape != cursorHand {
		t.Fatalf("the control under the pointer showed shape %v, want the hand", shape)
	}
	if got, ok := cursorPackFrame(art, shape, true); !ok || got != art.Press {
		t.Fatalf("A held over a control drew %q (ok=%v), want the click frame %q", got, ok, art.Press)
	}
	if got, ok := cursorPackFrame(art, shape, false); !ok || got != art.Hover {
		t.Fatalf("A released over a control drew %q (ok=%v), want the hover frame %q", got, ok, art.Hover)
	}
	// Leaving the control while A is still held puts the arrow back at once:
	// the frame follows the hover, not the key.
	cursorHoverShape = cursorArrow
	if got, ok := cursorPackFrame(art, cursorShownShape(&Config{}), true); !ok || got != art.Idle {
		t.Fatalf("A held after leaving the control drew %q (ok=%v), want the idle frame %q", got, ok, art.Idle)
	}
}

// TestCursorPackDrawsAtThePointer is the user's complaint, drawn: with the
// Blossom pack chosen the pointer really is the artwork, its tip sits on the
// pointer position, pressing shows the pack's click frame instead of turning
// the pointer blue, and Default still draws the bitmap icon.
func TestCursorPackDrawsAtThePointer(t *testing.T) {
	s := newCursorTestSurface(t, 120, 120)
	blossom := &Config{}
	blossom.Variables.Custom = map[string]interface{}{cursorPackKey: cursorPackBlossom}
	const px, py = 60.0, 60.0

	hover := s.draw(t, blossom, px, py, cursorHand, false)
	count, topY, topX := cursorDrawnPixels(hover)
	if count == 0 {
		t.Fatal("the Blossom pack drew nothing: the pointer is invisible")
	}
	// The frame's hot spot is on the pointer position, so the topmost drawn
	// pixel is the pointer's row, at the fingertip.
	if topY != int(py) {
		t.Fatalf("the pointer's topmost pixel is at y=%d, want the pointer's row %d", topY, int(py))
	}
	if math.Abs(float64(topX)-px) > 4 {
		t.Fatalf("the pointer's tip is at x=%d, want it near %d", topX, int(px))
	}

	press := s.draw(t, blossom, px, py, cursorHand, true)
	pressCount, _, _ := cursorDrawnPixels(press)
	if pressCount == 0 {
		t.Fatal("pressing drew nothing")
	}
	if bytes.Equal(hover.Pix, press.Pix) {
		t.Fatal("the pressed pointer is the same drawing: the pack's click frame was not used")
	}
	// The old press colour was a hard-coded blue; nothing draws it now.
	for y := 0; y < press.Bounds().Dy(); y++ {
		for x := 0; x < press.Bounds().Dx(); x++ {
			c := press.NRGBAAt(x, y)
			if c.R == 120 && c.G == 190 && c.B == 255 {
				t.Fatalf("the pressed pointer drew the old blue at %d,%d", x, y)
			}
		}
	}

	// A over empty page draws no click mark: the pointer keeps its arrow, so
	// the sprite cannot pop up wherever A is pushed (the reported complaint).
	idle := s.draw(t, blossom, px, py, cursorArrow, false)
	emptyPress := s.draw(t, blossom, px, py, cursorArrow, true)
	if !bytes.Equal(idle.Pix, emptyPress.Pix) {
		t.Fatal("pressing A over nothing changed the pointer: the pack's click frame is for a control only")
	}

	// Default draws the bitmap arrow, and a press keeps the chosen colour.
	plain := &Config{}
	arrow := s.draw(t, plain, px, py, cursorArrow, false)
	if n, _, _ := cursorDrawnPixels(arrow); n == 0 {
		t.Fatal("Default drew nothing: its bitmap arrow is gone")
	}
	arrowPress := s.draw(t, plain, px, py, cursorArrow, true)
	for y := 0; y < arrowPress.Bounds().Dy(); y++ {
		for x := 0; x < arrowPress.Bounds().Dx(); x++ {
			c := arrowPress.NRGBAAt(x, y)
			if c.R == 120 && c.G == 190 && c.B == 255 {
				t.Fatalf("Default's pressed pointer turned blue at %d,%d", x, y)
			}
		}
	}
}

// TestCursorButtonClickFrameEndsOnReleaseAndHide follows A through the input
// path: down selects the click frame over a control, up returns to the hover
// hand, and hiding the pointer drops a held click. A stuck pressed flag would
// leave the click sprite up after the user let go (the reported complaint).
func TestCursorButtonClickFrameEndsOnReleaseAndHide(t *testing.T) {
	recordSyntheticEvents(t)
	prevVC, prevShape := vcursor, cursorHoverShape
	t.Cleanup(func() { vcursor, cursorHoverShape = prevVC, prevShape })
	vcursor = vcursorState{active: true, x: 60, y: 60}
	cursorHoverShape = cursorHand
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{cursorPackKey: cursorPackBlossom}
	art := cursorPacks[cursorPackBlossom]
	down := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A}
	up := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_A}

	if !vcursorButton(down, cfg) {
		t.Fatal("A down was not taken by the pointer")
	}
	if !vcursor.pressed {
		t.Fatal("A down did not press the pointer")
	}
	if frame, ok := cursorPackFrame(art, cursorShownShape(cfg), vcursor.pressed); !ok || frame != art.Press {
		t.Fatalf("A down over a control draws %q (ok=%v), want the click frame %q", frame, ok, art.Press)
	}
	if !vcursorButton(up, cfg) {
		t.Fatal("A up was not taken by the pointer")
	}
	if vcursor.pressed {
		t.Fatal("A up left the pointer pressed: the click sprite would stay up")
	}
	if frame, ok := cursorPackFrame(art, cursorShownShape(cfg), vcursor.pressed); !ok || frame != art.Hover {
		t.Fatalf("A up over a control draws %q (ok=%v), want the hover hand %q", frame, ok, art.Hover)
	}

	// A held click must also end when the pointer is put away.
	vcursorButton(down, cfg)
	vcursorHide()
	if vcursor.pressed {
		t.Fatal("hiding the pointer left a held click down")
	}
}

// TestCursorPressedClearsAfterAStaleGap pins the recovery rule: a release that
// happened while a modal loop or a launched game held the main loop can be
// missed, so the next tick after a long gap drops the click.
func TestCursorPressedClearsAfterAStaleGap(t *testing.T) {
	recordSyntheticEvents(t)
	prevVC, prevChord, prevShape := vcursor, vcursorChord, cursorHoverShape
	t.Cleanup(func() { vcursor, vcursorChord, cursorHoverShape = prevVC, prevChord, prevShape })
	vcursor = vcursorState{active: true, x: 60, y: 60, pressed: true, last: time.Now().Add(-3 * time.Second), used: time.Now()}
	vcursorChord = vcursorChordState{}
	cursorHoverShape = cursorHand
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{cursorPackKey: cursorPackBlossom}

	vcursorTick(cfg)
	if vcursor.pressed {
		t.Fatal("the click survived a stale gap: the click sprite would stay up")
	}
}

// TestCursorBitmapsStayTheirColour checks the palettes the bitmap path draws
// with, all of them light or dark choices the user picked: a press no longer
// overrides the fill colour (the pointer used to turn blue while A was held,
// which hid a pack's own click mark).
func TestCursorBitmapsStayTheirColour(t *testing.T) {
	for _, pal := range cursorPalettes {
		if pal.Fill.B > 200 && pal.Fill.R < 160 && pal.Fill.G < 200 {
			t.Fatalf("%s is a blue fill (%v): the pointer's colour must be the one chosen", pal.Value, pal.Fill)
		}
	}
}
