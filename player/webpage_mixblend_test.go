package main

import (
	"image"
	"image/color"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestBrowserHeadlessMixBlendMultiply verifies that mix-blend-mode: multiply
// composites a box over its backdrop instead of replacing it.
func TestBrowserHeadlessMixBlendMultiply(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{width:200px;height:200px;background:#ff0000}
		.box{width:200px;height:200px;background:#808080;mix-blend-mode:multiply}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, _ = h.load("mixblend", html)
	raster := h.rasterize("mixblend")
	px := headlessPixelAt(raster, 100, 100)
	// red (255,0,0) * gray (128,128,128) = (128,0,0)
	if px.R < 80 || px.R > 180 || px.G > 40 || px.B > 40 {
		t.Fatalf("multiply did not blend: pixel=%v (want dark red)", px)
	}
	_ = sdl.Color{}
}

// mixBlendPage stages a red (or given) backdrop with a positioned box over it
// that carries the mode under test. The two boxes overlap exactly, so the
// blended box's own middle is the blend of the two colours and nothing else.
// The page has a line of flow text above and below so the blocks are laid out.
func mixBlendPage(backdrop, source, mode string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:260px;height:200px}
		.back{width:260px;height:200px;background:` + backdrop + `;color:#ffffff}
		.blend{position:absolute;left:0;top:0;width:200px;height:150px;background:` + source + `;` + mode + `}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="back">Back</div><div class="blend">Blend</div></div>
		<p>Tail line</p>`
}

// mixBlendSample returns the pixel at the middle of the laid-out blended box:
// the last layer the fixture made, which is the positioned box under test, at
// the middle of its own background — the same point in every variant.
func mixBlendSample(t *testing.T, layout *webLayout, img *image.NRGBA) color.NRGBA {
	t.Helper()
	for i := len(layout.Floats) - 1; i >= 0; i-- {
		f := &layout.Floats[i]
		if len(f.Backgrounds) == 0 {
			continue
		}
		bg := f.Backgrounds[0]
		return headlessPixelAt(img, f.X+bg.Rect.X+bg.Rect.W/2, f.Y+bg.Rect.Y+bg.Rect.H/2)
	}
	t.Fatalf("the blended box was not laid out as a layer with a background")
	return color.NRGBA{}
}

// mixBlendNear reports whether c is within tol of (r,g,b) on every channel.
func mixBlendNear(c color.NRGBA, r, g, b uint8, tol int) bool {
	d := func(x, y uint8) int {
		if x > y {
			return int(x - y)
		}
		return int(y - x)
	}
	return d(c.R, r) <= tol && d(c.G, g) <= tol && d(c.B, b) <= tol
}

// TestBrowserHeadlessMixBlendLayerModes rasterises the same geometry four times
// and checks the blended layer's pixel against the CSS compositing and blending
// spec: multiply of red and green is black, screen of the two is yellow,
// difference of #804020 and #40c080 is (64,128,96), and `normal` is the source
// colour itself — the composite the layer gave before there was a blend.
func TestBrowserHeadlessMixBlendLayerModes(t *testing.T) {
	for _, tc := range []struct {
		name     string
		mode     string
		backdrop string
		source   string
		want     [3]uint8
	}{
		{"multiply", "mix-blend-mode:multiply", "#ff0000", "#00ff00", [3]uint8{0, 0, 0}},
		{"screen", "mix-blend-mode:screen", "#ff0000", "#00ff00", [3]uint8{255, 255, 0}},
		{"difference", "mix-blend-mode:difference", "#804020", "#40c080", [3]uint8{64, 128, 96}},
		{"normal", "", "#ff0000", "#00ff00", [3]uint8{0, 255, 0}},
	} {
		h := newHeadlessBrowser(t)
		_, layout := h.load("mixblend-"+tc.name, mixBlendPage(tc.backdrop, tc.source, tc.mode))
		raster := h.rasterize("mixblend-" + tc.name)
		px := mixBlendSample(t, layout, raster)
		if !mixBlendNear(px, tc.want[0], tc.want[1], tc.want[2], 6) {
			t.Fatalf("%s blended %s over %s to %+v, want %v", tc.mode, tc.source, tc.backdrop, px, tc.want)
		}
	}
}

// mixBlendIsolationPage stages a red band on the page and, over it, a
// transformed ancestor — a transform is a stacking context, so the ancestor is
// painted on a surface of its own — holding the green multiply box. Only the
// ancestor's `background` changes between the two variants, so the same pixel
// shows what the box blended with: the ancestor's own surface content, never the
// red band outside it.
func mixBlendIsolationPage(ancestorBackground string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:#ff0000;color:#ffffff}
		.iso{position:absolute;left:0;top:0;width:200px;height:150px;background:` + ancestorBackground + `;transform:rotate(0.01deg)}
		.blend{position:absolute;left:0;top:0;width:200px;height:150px;background:#00ff00;mix-blend-mode:multiply;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso">Outer<div class="blend">Blend</div></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessMixBlendIsolation renders the green multiply box twice:
// once inside a transformed ancestor (a stacking context painted on a surface of
// its own, so the red band on the page is outside that surface and cannot be its
// backdrop) and once as a page-level layer over the same red band. Isolated, the
// box keeps its own colour; unisolated, it multiplies with the band and goes
// black. The band is painted in both pages and the source colour is the same, so
// the pair isolates the isolation rule itself.
func TestBrowserHeadlessMixBlendIsolation(t *testing.T) {
	isolated := newHeadlessBrowser(t)
	_, layout := isolated.load("mixblend-iso", mixBlendIsolationPage("#ffffff"))
	raster := isolated.rasterize("mixblend-iso")
	if px := mixBlendSample(t, layout, raster); !mixBlendNear(px, 0, 255, 0, 8) {
		t.Fatalf("inside the isolating ancestor the box blended to %+v, want green: the red band painted outside the ancestor's surface is not its backdrop", px)
	}
	open := newHeadlessBrowser(t)
	_, openLayout := open.load("mixblend-open", mixBlendPage("#ff0000", "#00ff00", "mix-blend-mode:multiply"))
	raster = open.rasterize("mixblend-open")
	if px := mixBlendSample(t, openLayout, raster); !mixBlendNear(px, 0, 0, 0, 8) {
		t.Fatalf("the same box with no isolating ancestor blended to %+v, want black: over the page the red band is the backdrop", px)
	}
}

// mixBlendGroupPage stages an isolating ancestor over a red band. The ancestor
// paints its own `ancestorBackground` (and a line of its own text, so it has a
// surface of its own) and holds a `mix-blend-mode` box. The ancestor's own paint
// belongs to the group's backdrop, so the box blends with it; the band behind
// the group is outside that backdrop and cannot be blended with.
func mixBlendGroupPage(ancestorStyle, ancestorBackground, band, source, mode string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:` + band + `;color:#000000}
		.iso{position:absolute;left:0;top:0;width:200px;height:150px;background:` + ancestorBackground + `;` + ancestorStyle + `}
		.blend{position:absolute;left:0;top:0;width:200px;height:150px;background:` + source + `;` + mode + `;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso">Outer<div class="blend">Blend</div></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessMixBlendGroupBackground rasterises a blended child inside
// isolating ancestors and checks the pixel against the spec's blend of the
// child's colour and the ancestor's own background — the group element's paint
// is inside the group composite, as Chrome composites it. A partly transparent
// ancestor background blends only where that backdrop has alpha.
func TestBrowserHeadlessMixBlendGroupBackground(t *testing.T) {
	const rotate = "transform:rotate(0.01deg)"
	for _, tc := range []struct {
		name     string
		ancestor string
		bg       string
		source   string
		mode     string
		want     [3]uint8
	}{
		{"transform-multiply", rotate, "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 0, 0}},
		{"transform-screen", rotate, "#ff0000", "#00ff00", "mix-blend-mode:screen", [3]uint8{255, 255, 0}},
		{"transform-difference", rotate, "#804020", "#40c080", "mix-blend-mode:difference", [3]uint8{64, 128, 96}},
		{"opacity-multiply", "opacity:0.5", "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{127, 127, 127}},
		{"isolate-multiply", "isolation:isolate", "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 0, 0}},
		{"translucent-multiply", rotate, "rgba(255,0,0,0.5)", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 127, 0}},
	} {
		h := newHeadlessBrowser(t)
		_, layout := h.load("mixblend-group-"+tc.name, mixBlendGroupPage(tc.ancestor, tc.bg, "#ffffff", tc.source, tc.mode))
		raster := h.rasterize("mixblend-group-" + tc.name)
		px := mixBlendSample(t, layout, raster)
		if !mixBlendNear(px, tc.want[0], tc.want[1], tc.want[2], 8) {
			t.Fatalf("%s: %s over a group background %s painted %+v, want %v (the group element's own background is the backdrop)", tc.name, tc.mode, tc.bg, px, tc.want)
		}
	}
}

// TestBrowserHeadlessMixBlendGroupIsolation checks the other direction: the same
// box inside the same isolating ancestor over the same red band, but with a
// transparent ancestor background. The group has no ink of its own, so the box
// multiplies with nothing and keeps its colour — the band behind the group is
// never its backdrop — while the identical page-level box over that band goes
// black.
func TestBrowserHeadlessMixBlendGroupIsolation(t *testing.T) {
	isolated := newHeadlessBrowser(t)
	_, layout := isolated.load("mixblend-group-clear", mixBlendGroupPage("transform:rotate(0.01deg)", "transparent", "#ff0000", "#00ff00", "mix-blend-mode:multiply"))
	raster := isolated.rasterize("mixblend-group-clear")
	if px := mixBlendSample(t, layout, raster); !mixBlendNear(px, 0, 255, 0, 8) {
		t.Fatalf("inside the isolating ancestor with no background of its own the box painted %+v, want green: the red band behind the group is not its backdrop", px)
	}
	open := newHeadlessBrowser(t)
	_, openLayout := open.load("mixblend-group-open", mixBlendPage("#ff0000", "#00ff00", "mix-blend-mode:multiply"))
	raster = open.rasterize("mixblend-group-open")
	if px := mixBlendSample(t, openLayout, raster); !mixBlendNear(px, 0, 0, 0, 8) {
		t.Fatalf("the same box with no isolating ancestor painted %+v, want black: over the page the red band is the backdrop", px)
	}
}

// TestBrowserHeadlessMixBlendIsolationSurface covers `isolation: isolate` with
// no transform and no fade: the group still needs a surface of its own, or the
// blended child would multiply with the page ink behind the group.
func TestBrowserHeadlessMixBlendIsolationSurface(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("mixblend-isolate-surface", mixBlendGroupPage("isolation:isolate", "transparent", "#ff0000", "#00ff00", "mix-blend-mode:multiply"))
	raster := h.rasterize("mixblend-isolate-surface")
	if px := mixBlendSample(t, layout, raster); !mixBlendNear(px, 0, 255, 0, 8) {
		t.Fatalf("inside `isolation: isolate` with a transparent background the box painted %+v, want green: the red band is outside the group", px)
	}
}

// mixBlendEmptyGroupPage stages an isolating ancestor whose *only* paint is its
// own background: no text, no borders, nothing but the blended box nested inside
// it. The ancestor's box never reaches the flow paint pass, so its background has
// no paint record to lift — the group surface has to carry it all the same, or
// the box inside blends with nothing.
func mixBlendEmptyGroupPage(ancestorStyle, ancestorBackground, source, mode string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:#ffffff;color:#000000}
		.iso{position:absolute;left:0;top:0;width:200px;height:150px;background:` + ancestorBackground + `;` + ancestorStyle + `}
		.blend{position:absolute;left:0;top:0;width:200px;height:150px;background:` + source + `;` + mode + `;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso"><div class="blend">Blend</div></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessMixBlendEmptyGroupBackground covers the isolating ancestor
// whose only paint is its own background. The group surface is made for it and
// its background is painted into that surface before the nested box, so the box
// blends with the ancestor's own colour — and a partly transparent ancestor
// background blends only where that backdrop has alpha.
func TestBrowserHeadlessMixBlendEmptyGroupBackground(t *testing.T) {
	const rotate = "transform:rotate(0.01deg)"
	for _, tc := range []struct {
		name     string
		ancestor string
		bg       string
		source   string
		mode     string
		want     [3]uint8
	}{
		{"transform-multiply", rotate, "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 0, 0}},
		{"transform-screen", rotate, "#ff0000", "#00ff00", "mix-blend-mode:screen", [3]uint8{255, 255, 0}},
		{"transform-difference", rotate, "#804020", "#40c080", "mix-blend-mode:difference", [3]uint8{64, 128, 96}},
		{"isolate-multiply", "isolation:isolate", "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 0, 0}},
		{"isolate-screen", "isolation:isolate", "#ff0000", "#00ff00", "mix-blend-mode:screen", [3]uint8{255, 255, 0}},
		{"opacity-multiply", "opacity:0.5", "#ff0000", "#00ff00", "mix-blend-mode:multiply", [3]uint8{127, 127, 127}},
		{"translucent-multiply", rotate, "rgba(255,0,0,0.5)", "#00ff00", "mix-blend-mode:multiply", [3]uint8{0, 127, 0}},
	} {
		h := newHeadlessBrowser(t)
		_, layout := h.load("mixblend-empty-group-"+tc.name, mixBlendEmptyGroupPage(tc.ancestor, tc.bg, tc.source, tc.mode))
		raster := h.rasterize("mixblend-empty-group-" + tc.name)
		px := mixBlendSample(t, layout, raster)
		if !mixBlendNear(px, tc.want[0], tc.want[1], tc.want[2], 8) {
			t.Fatalf("%s: %s over an otherwise empty group background %s painted %+v, want %v (the ancestor's own background is the group backdrop)", tc.name, tc.mode, tc.bg, px, tc.want)
		}
	}
}

// TestBrowserHeadlessMixBlendEmptyGroupNeedsSurface is the control for the test
// above: the same empty ancestor with a transparent background has no ink of its
// own, so the box inside keeps its colour — whatever its isolating style — and
// the red band behind the group is never its backdrop.
func TestBrowserHeadlessMixBlendEmptyGroupNeedsSurface(t *testing.T) {
	for _, tc := range []struct {
		ancestor string
		want     [3]uint8
	}{
		// A transform or `isolation: isolate` group composites at full alpha,
		// so an empty group leaves the box's own colour.
		{"transform:rotate(0.01deg)", [3]uint8{0, 255, 0}},
		{"isolation:isolate", [3]uint8{0, 255, 0}},
		// An `opacity` group still fades its whole target once, so the box's
		// colour reaches the page at half strength over the white band — and
		// not one bit of the multiply it would have done with page ink.
		{"opacity:0.5", [3]uint8{127, 255, 127}},
	} {
		h := newHeadlessBrowser(t)
		_, layout := h.load("mixblend-empty-group-clear-"+tc.ancestor, mixBlendEmptyGroupPage(tc.ancestor, "transparent", "#00ff00", "mix-blend-mode:multiply"))
		raster := h.rasterize("mixblend-empty-group-clear-" + tc.ancestor)
		if px := mixBlendSample(t, layout, raster); !mixBlendNear(px, tc.want[0], tc.want[1], tc.want[2], 8) {
			t.Fatalf("%q: inside an empty group background the box painted %+v, want %v", tc.ancestor, px, tc.want)
		}
	}
}

// mixBlendOwnPaintFloat finds the float that carries an isolating ancestor's own
// paint: the one whose paint list has the most entries (its background and its
// border edges live there).
func mixBlendOwnPaintFloat(t *testing.T, layout *webLayout) *webFloat {
	t.Helper()
	var best *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if len(f.Rects)+len(f.Backgrounds) > 0 && (best == nil || len(f.Rects)+len(f.Backgrounds) > len(best.Rects)+len(best.Backgrounds)) {
			best = f
		}
	}
	if best == nil {
		t.Fatalf("no float carries the isolating ancestor's own paint")
	}
	return best
}

// mixBlendBorderPage stages an isolating ancestor whose only paint is its border,
// with a green multiply box covering that border. `border` is empty in the control
// page, so the ancestor has no own paint at all.
func mixBlendBorderPage(border string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:#ffffff;color:#000000}
		.iso{position:absolute;left:20px;top:10px;width:160px;height:120px;background:transparent;` + border + `isolation:isolate}
		.blend{position:absolute;left:-12px;top:-12px;width:200px;height:150px;background:#00ff00;mix-blend-mode:multiply;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso"><div class="blend">Blend</div></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessMixBlendBorderIsGroupBackdrop checks that an isolating
// ancestor whose only paint is its border paints that border inside its group
// surface, before the layers nested in it, so the blended box multiplies with the
// border's colour: green over blue is black. The control page drops the border,
// leaving the page white behind the box, and the same pixel reads green.
func TestBrowserHeadlessMixBlendBorderIsGroupBackdrop(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("mixblend-border-group", mixBlendBorderPage("border:12px solid #0000ff;"))
	raster := h.rasterize("mixblend-border-group")
	f := mixBlendOwnPaintFloat(t, layout)
	if len(f.Rects) < 4 {
		t.Fatalf("the border-only ancestor's layer carries %d rects, want its four border edges", len(f.Rects))
	}
	// Walk the ancestor.s left edge: somewhere along it the multiply box covers
	// the border, and green over blue is black. The scan is a few pixels wide
	// because the border.s own width comes from layout, not from the test.
	y := f.Y + f.H/2
	black := 0
	for x := f.X - 20; x <= f.X+20; x++ {
		px := headlessPixelAt(raster, x, y)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			black++
		}
	}
	if black == 0 {
		t.Fatalf("no blended pixel along the border edge at y=%d (x %d..%d): the border is not in the group backdrop", y, f.X-20, f.X+20)
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("mixblend-border-control", mixBlendBorderPage(""))
	controlRaster := control.rasterize("mixblend-border-control")
	cf := mixBlendOwnPaintFloat(t, controlLayout)
	cy := cf.Y + cf.H/2
	for x := cf.X - 20; x <= cf.X+20; x++ {
		px := headlessPixelAt(controlRaster, x, cy)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			t.Fatalf("without a border the same box painted black at (%d,%d): the black above has to come from the border", x, cy)
		}
	}
}

// mixBlendNoDescendantPage stages an isolating ancestor with own paint and no
// descendants at all: nothing inside it, no layer, no rows.
func mixBlendNoDescendantPage(style, own string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:#ffffff;color:#000000}
		.iso{position:absolute;left:20px;top:10px;width:160px;height:120px;` + own + `;` + style + `}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso"></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessIsolatingAncestorWithNoDescendantsPaintsOwnBackground checks
// the other half: a layer whose box emits no rows and holds nothing at all still
// paints its own background, at its own box, composited once.
func TestBrowserHeadlessIsolatingAncestorWithNoDescendantsPaintsOwnBackground(t *testing.T) {
	for _, style := range []string{"isolation:isolate", "transform:rotate(0.01deg)", "opacity:0.5"} {
		h := newHeadlessBrowser(t)
		_, layout := h.load("mixblend-nodesc-"+style, mixBlendNoDescendantPage(style, "background:#ff0000"))
		raster := h.rasterize("mixblend-nodesc-" + style)
		f := mixBlendOwnPaintFloat(t, layout)
		x, y := f.X+f.W/2, f.Y+f.H/2
		want := [3]uint8{255, 0, 0}
		if style == "opacity:0.5" {
			// The group fades once, over the white band behind it.
			want = [3]uint8{255, 128, 128}
		}
		if px := headlessPixelAt(raster, x, y); !mixBlendNear(px, want[0], want[1], want[2], 8) {
			t.Fatalf("%q with no descendants: its box painted %+v at (%d,%d), want %v", style, px, x, y, want)
		}
	}
	// The control: the same box with nothing to paint is not there at all, so the
	// background above has to come from the ancestor's own paint.
	h := newHeadlessBrowser(t)
	_, _ = h.load("mixblend-nodesc-control", mixBlendNoDescendantPage("isolation:isolate", "background:transparent"))
	raster := h.rasterize("mixblend-nodesc-control")
	if px := headlessPixelAt(raster, 120, 140); !mixBlendNear(px, 255, 255, 255, 8) {
		t.Fatalf("without own paint the empty isolating ancestor painted %+v at (120,140), want the white page", px)
	}
}

// mixBlendCurrentColorBorderPage stages an isolating ancestor whose border has no
// colour of its own: it is currentColor, from the element's own `color`, and a
// green multiply box covers that border.
func mixBlendCurrentColorBorderPage(border string) string {
	return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.band{width:300px;height:220px;background:#ffffff;color:#000000}
		.iso{position:absolute;left:20px;top:10px;width:160px;height:120px;color:#0000ff;` + border + `isolation:isolate}
		.blend{position:absolute;left:-12px;top:-12px;width:200px;height:150px;background:#00ff00;mix-blend-mode:multiply;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="band">Band</div><div class="iso"><div class="blend">Blend</div></div></div>
		<p>Tail line</p>`
}

// TestBrowserHeadlessMixBlendCurrentColorBorderIsGroupBackdrop proves that a
// border declared without a colour reaches the group surface as currentColor
// (the element's own computed `color`), not as a transparent edge: the multiply
// box covering it blends green with that blue into black, and the control page
// without the border leaves the same pixels unblended.
func TestBrowserHeadlessMixBlendCurrentColorBorderIsGroupBackdrop(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("mixblend-currentcolor-border", mixBlendCurrentColorBorderPage("border:12px solid;"))
	raster := h.rasterize("mixblend-currentcolor-border")
	f := mixBlendOwnPaintFloat(t, layout)
	if len(f.Rects) < 4 {
		t.Fatalf("the currentColor border's layer carries %d rects, want its four border edges", len(f.Rects))
	}
	// The surface's own paint carries the resolved colour: four blue edges.
	blue := 0
	for _, r := range f.Rects {
		if r.Color.B > 150 && r.Color.R < 60 && r.Color.G < 60 {
			blue++
		}
	}
	if blue < 4 {
		t.Fatalf("the surface's own border rects carry %d blue edges, want four: currentColor did not resolve to the element's colour", blue)
	}
	y := f.Y + f.H/2
	blended := 0
	for x := f.X - 20; x <= f.X+20; x++ {
		px := headlessPixelAt(raster, x, y)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			blended++
		}
	}
	if blended == 0 {
		t.Fatalf("no blended pixel along the currentColor border at y=%d: the border colour did not reach the group backdrop", y)
	}
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("mixblend-currentcolor-control", mixBlendCurrentColorBorderPage(""))
	controlRaster := control.rasterize("mixblend-currentcolor-control")
	cf := mixBlendOwnPaintFloat(t, controlLayout)
	cy := cf.Y + cf.H/2
	for x := cf.X - 20; x <= cf.X+20; x++ {
		px := headlessPixelAt(controlRaster, x, cy)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			t.Fatalf("without a border the same box painted black at (%d,%d): the black above is the currentColor border", x, cy)
		}
	}
}

// TestBrowserHeadlessIsolatingOwnPaintMatchesFlowControl checks that an isolating
// ancestor's own background image lands exactly where the flow paint pass puts it
// on an identical non-isolating box: same tile rects relative to each box's own
// origin, and the same pixels at the same offsets.
func TestBrowserHeadlessIsolatingOwnPaintMatchesFlowControl(t *testing.T) {
	css := `background-image:linear-gradient(90deg,#ff0000,#0000ff);background-size:40px 100%;background-repeat:repeat-x`
	isoPage := `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.iso{position:absolute;left:20px;top:10px;width:160px;height:120px;` + css + `;isolation:isolate}
		</style>
		<p>Lead</p>
		<div class="stage"><div class="iso"></div></div>
		<p>Tail</p>`
	ctlPage := `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.ctl{width:160px;height:120px;` + css + `}
		</style>
		<p>Lead</p>
		<div class="ctl">B</div>
		<p>Tail</p>`
	h := newHeadlessBrowser(t)
	_, isoLayout := h.load("mixblend-ownpaint-iso", isoPage)
	isoRaster := h.rasterize("mixblend-ownpaint-iso")
	control := newHeadlessBrowser(t)
	_, ctlLayout := control.load("mixblend-ownpaint-ctl", ctlPage)
	ctlRaster := control.rasterize("mixblend-ownpaint-ctl")

	f := mixBlendOwnPaintFloat(t, isoLayout)
	// A layer's own paint is layer-local: its origin is (0,0), not the float's
	// page position, which is what the surface is composited at.
	isoTiles := make([]sdl.Rect, 0, 8)
	for _, bg := range f.Backgrounds {
		if bg.HasGradient {
			isoTiles = append(isoTiles, bg.Rect)
		}
	}
	// The control's box is its own full-box background entry.
	var ctlX, ctlY int32
	ctlTiles := make([]sdl.Rect, 0, 8)
	boxID := 0
	for _, bg := range ctlLayout.Backgrounds {
		if bg.HasGradient {
			ctlTiles = append(ctlTiles, bg.Rect)
			continue
		}
		if boxID == 0 && bg.Rect.W >= 200 && bg.Rect.H >= 120 {
			boxID, ctlX, ctlY = bg.BoxID, bg.Rect.X, bg.Rect.Y
		}
	}
	if len(isoTiles) == 0 || len(ctlTiles) == 0 {
		t.Fatalf("background tiles missing: isolating %d, control %d", len(isoTiles), len(ctlTiles))
	}
	// The surface's own copy is the repeated ramp, not one stretched tile: the
	// tiles are the same size and abut, and the ramp repeats with the tile's
	// period. These facts are read off the isolating box alone, so a collapse of
	// the tile path shows up here even though the control uses the same builder.
	if len(isoTiles) < 2 {
		t.Fatalf("the isolating surface carries %d background tiles: the ramp was not repeated", len(isoTiles))
	}
	period := int32(0)
	for _, tile := range isoTiles {
		if tile.W > period {
			period = tile.W
		}
	}
	for i := 1; i < len(isoTiles); i++ {
		if isoTiles[i].W != isoTiles[i-1].W && isoTiles[i].W != period && isoTiles[i-1].W != period {
			t.Fatalf("tiles are not the same size: %+v then %+v", isoTiles[i-1], isoTiles[i])
		}
		if isoTiles[i].Y != isoTiles[0].Y {
			t.Fatalf("tiles are on different rows: %+v then %+v", isoTiles[0], isoTiles[i])
		}
	}
	if period < 8 {
		t.Fatalf("the widest tile is %d px: the surface holds one stretched ramp", period)
	}
	// Same tile geometry, relative to each box's own origin.
	if len(isoTiles) != len(ctlTiles) {
		t.Fatalf("isolating box painted %d tiles, the identical control %d", len(isoTiles), len(ctlTiles))
	}
	for i := range isoTiles {
		a, b := isoTiles[i], ctlTiles[i]
		if a.W != b.W || a.H != b.H || a.X != b.X-ctlX || a.Y != b.Y-ctlY {
			t.Fatalf("tile %d differs: isolating %+v, control %+v at origin %d,%d", i, a, b, ctlX, ctlY)
		}
	}
	// And the same pixels at the same offsets, well inside the box.
	ink := 0
	for _, dy := range []int32{60, 80, 100} {
		for _, dx := range []int32{20, 35, 50, 65, 80, 95, 110, 125, 140} {
			a := headlessPixelAt(isoRaster, f.X+dx, f.Y+dy)
			b := headlessPixelAt(ctlRaster, ctlX+dx, ctlY+dy)
			if !mixBlendNear(a, b.R, b.G, b.B, 4) {
				t.Fatalf("offset (%d,%d): isolating %+v, identical non-isolating control %+v", dx, dy, a, b)
			}
			if a.R > 0 || a.B > 0 {
				ink++
			}
		}
	}
	if ink == 0 {
		t.Fatalf("neither box painted its background")
	}
	t.Logf("isolating surface: %d tiles, period %d px, control %d tiles, first tile %+v vs %+v", len(isoTiles), period, len(ctlTiles), isoTiles[0], ctlTiles[0])
	// The ramp repeats: the same point inside two consecutive full tiles is the
	// same colour again (the first and last tiles are clipped at the box's edge).
	ry := f.Y + 90
	var tileA, tileB sdl.Rect
	for i := 1; i < len(isoTiles); i++ {
		if isoTiles[i].W == period && isoTiles[i-1].W == period {
			tileA, tileB = isoTiles[i-1], isoTiles[i]
			break
		}
	}
	if tileB.W == 0 {
		t.Fatalf("no two full tiles to compare: %+v", isoTiles)
	}
	first := headlessPixelAt(isoRaster, f.X+tileA.X+period/2, ry)
	again := headlessPixelAt(isoRaster, f.X+tileB.X+period/2, ry)
	if first.R == 255 && first.G == 255 && first.B == 255 {
		t.Fatalf("the sample inside %+v is blank: the surface did not paint the ramp", tileA)
	}
	if !mixBlendNear(first, again.R, again.G, again.B, 8) {
		t.Fatalf("the ramp did not repeat: %+v in %+v, %+v in the next tile %+v", first, tileA, again, tileB)
	}
}

// TestBrowserHeadlessMixBlendCurrentColorBorderSurfaceOnly proves the currentColor
// edge is painted by the group surface itself: the isolating ancestor's box has no
// paint block of its own (its only child is an empty positioned box, which is a
// layer, not text), so the flow pass never paints that border. The multiply box
// covering it blends green with the element's `color` into black, and dropping the
// border removes those pixels.
func TestBrowserHeadlessMixBlendCurrentColorBorderSurfaceOnly(t *testing.T) {
	page := func(border string) string {
		return `<style>
		body{margin:0;font:20px/30px sans-serif;background:#ffffff}
		.stage{position:relative;width:300px;height:220px}
		.iso{position:absolute;left:20px;top:10px;width:160px;height:120px;color:#0000ff;` + border + `isolation:isolate}
		.blend{position:absolute;left:-12px;top:-12px;width:200px;height:150px;background:#00ff00;mix-blend-mode:multiply;z-index:-1}
		</style>
		<p>Lead line</p>
		<div class="stage"><div class="iso"><div class="blend"></div></div></div>
		<p>Tail line</p>`
	}
	h := newHeadlessBrowser(t)
	_, layout := h.load("mixblend-currentcolor-surface", page("border:12px solid;"))
	raster := h.rasterize("mixblend-currentcolor-surface")
	f := mixBlendOwnPaintFloat(t, layout)
	if len(f.Rects) < 4 {
		t.Fatalf("the currentColor border's layer carries %d rects, want its four border edges", len(f.Rects))
	}
	y := f.Y + f.H/2
	blended := 0
	for x := f.X - 20; x <= f.X+20; x++ {
		px := headlessPixelAt(raster, x, y)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			blended++
		}
	}
	if blended == 0 {
		t.Fatalf("no blended pixel along the currentColor border at y=%d: the surface's own edge did not reach the group backdrop", y)
	}
	band := headlessPixelAt(raster, f.X+8, y)
	t.Logf("border band at (%d,%d): %+v (element colour #0000ff multiplied by the #00ff00 child), %d px of the band blended", f.X+8, y, band, blended)
	control := newHeadlessBrowser(t)
	_, controlLayout := control.load("mixblend-currentcolor-surface-control", page(""))
	controlRaster := control.rasterize("mixblend-currentcolor-surface-control")
	cf := mixBlendOwnPaintFloat(t, controlLayout)
	cy := cf.Y + cf.H/2
	for x := cf.X - 20; x <= cf.X+20; x++ {
		px := headlessPixelAt(controlRaster, x, cy)
		if px.R < 24 && px.G < 24 && px.B < 24 && px.A > 200 {
			t.Fatalf("without a border the same box painted black at (%d,%d): the black above is the currentColor edge", x, cy)
		}
	}
	control_ := headlessPixelAt(controlRaster, cf.X+8, cy)
	t.Logf("same offset without the border: %+v (the child's green over the white band, so the black band is the edge)", control_)
	if !(band.R < 24 && band.G < 24 && band.B < 24) {
		t.Fatalf("the band's centre is %+v, not the border colour multiplied by the child", band)
	}
	if band.R == control_.R && band.G == control_.G && band.B == control_.B {
		t.Fatalf("with and without the border the band is %+v at the same pixels: nothing on the surface painted the edge", band)
	}
}
