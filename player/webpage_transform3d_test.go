package main

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestWebMat4ParseTransform3D checks the 4x4 matrix reader on the CSS
// functions the 3D compositor adds: a half turn about y maps x to -x, a
// transform-list perspective projects a translated z toward the viewer, and
// translate3d keeps only its z part because layout owns x and y.
func TestWebMat4ParseTransform3D(t *testing.T) {
	m, ok, spatial := webMat4ParseTransform("rotateY(180deg)", 16)
	if !ok || !spatial {
		t.Fatalf("rotateY(180deg): ok=%v spatial=%v", ok, spatial)
	}
	if x, _, _ := webMat4Project(m, 10, 0, 0); x > -9.99 || x < -10.01 {
		t.Fatalf("rotateY(180deg) maps x=10 to %v, want -10", x)
	}

	m, ok, spatial = webMat4ParseTransform("perspective(200px) translateZ(100px)", 16)
	if !ok || !spatial {
		t.Fatalf("perspective+translateZ: ok=%v spatial=%v", ok, spatial)
	}
	if x, _, w := webMat4Project(m, 10, 0, 0); w < 0.49 || w > 0.51 || x < 19.9 || x > 20.1 {
		t.Fatalf("perspective(200px) translateZ(100px): x=%v w=%v, want x=20 w=0.5", x, w)
	}

	m, ok, _ = webMat4ParseTransform("translate3d(10px, 20px, 30px)", 16)
	if !ok || m[14] != 30 || m[12] != 0 || m[13] != 0 {
		t.Fatalf("translate3d kept x/y in the matrix: ok=%v m=%v", ok, m)
	}

	rm, ok, spatial := webRotateProperty3D([]string{"y", "90deg"}, 16)
	if !ok || !spatial {
		t.Fatalf("rotate: y 90deg: ok=%v spatial=%v", ok, spatial)
	}
	if x, _, _ := webMat4Project(rm, 0, 0, 10); x < 9.99 || x > 10.01 {
		t.Fatalf("rotate: y 90deg maps z=10 to x=%v, want 10", x)
	}
}

func transform3DColorBounds(img *image.NRGBA, page sdl.Rect, match func(color.NRGBA) bool) (sdl.Rect, int) {
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	count := 0
	for y := page.Y; y < page.Y+page.H && int(y) < img.Bounds().Dy(); y++ {
		for x := page.X; x < page.X+page.W && int(x) < img.Bounds().Dx(); x++ {
			if !match(headlessPixelAt(img, x, y)) {
				continue
			}
			count++
			if x < minX {
				minX = x
			}
			if y < minY {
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
	if count == 0 {
		return sdl.Rect{}, 0
	}
	return sdl.Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}, count
}

func transform3DRed(c color.NRGBA) bool {
	return int(c.R) > 200 && int(c.G) < 70 && int(c.B) < 70
}

func transform3DBlue(c color.NRGBA) bool {
	return int(c.B) > 200 && int(c.R) < 70 && int(c.G) < 70
}

// TestBrowserHeadlessTransform3DBackfaceHidden proves `backface-visibility:
// hidden` removes a surface turned away by rotateY(180deg), while `visible`
// still paints it.
func TestBrowserHeadlessTransform3DBackfaceHidden(t *testing.T) {
	h := newHeadlessBrowser(t)
	page := h.pageRect()

	html := `<style>html,body{margin:0}
		.card{width:120px;height:120px;background:#ff0000;transform:rotateY(180deg);backface-visibility:hidden}
	</style><div class="card"></div>`
	h.load("t3dbackhidden", html)
	img := h.rasterize("t3dbackhidden")
	if bounds, n := transform3DColorBounds(img, page, transform3DRed); n != 0 {
		t.Fatalf("backface-visibility:hidden painted %d red pixels in %v", n, bounds)
	}

	html = `<style>html,body{margin:0}
		.card{width:120px;height:120px;background:#ff0000;transform:rotateY(180deg);backface-visibility:visible}
	</style><div class="card"></div>`
	h.load("t3dbackvisible", html)
	img = h.rasterize("t3dbackvisible")
	if bounds, n := transform3DColorBounds(img, page, transform3DRed); n < 1000 || bounds.W < 110 || bounds.H < 110 {
		t.Fatalf("visible back face painted %d red pixels in %v, want the 120x120 box", n, bounds)
	}
}

// TestBrowserHeadlessTransform3DPerspectiveScale proves a child's
// translateZ(100px) inside a `perspective: 200px` parent grows the child by
// 200/(200-100) = 2x about perspective-origin.
func TestBrowserHeadlessTransform3DPerspectiveScale(t *testing.T) {
	h := newHeadlessBrowser(t)
	page := h.pageRect()
	pageHTML := func(transform string) string {
		return `<style>html,body{margin:0}
			.stage{position:relative;width:400px;height:300px;perspective:200px}
			.card{position:absolute;left:160px;top:110px;width:80px;height:80px;background:#0000ff;` + transform + `}
		</style><div class="stage"><div class="card"></div></div>`
	}
	_, layout := h.load("t3dpersp_ctl", pageHTML(""))
	plain := h.rasterize("t3dpersp_ctl")
	plainBounds, plainN := transform3DColorBounds(plain, page, transform3DBlue)

	h.load("t3dpersp_z", pageHTML("transform:translateZ(100px)"))
	big := h.rasterize("t3dpersp_z")
	bigBounds, bigN := transform3DColorBounds(big, page, transform3DBlue)
	if plainN < 4000 || bigN < 10000 {
		t.Fatalf("blue card missing: plain=%d (%v) translated=%d (%v)", plainN, plainBounds, bigN, bigBounds)
	}
	// The headless page lays CSS px out at the layout's base/16 scale, so the
	// 80px card is 80*scale raster pixels wide and 2x perspective scaling
	// doubles that.
	side := int32(math.Round(80 * webCssPixelScale(layout)))
	if plainBounds.W < side-15 || plainBounds.W > side+15 || plainBounds.H < side-15 || plainBounds.H > side+15 {
		t.Fatalf("untransformed child bounds %v, want about %dx%d", plainBounds, side, side)
	}
	if bigBounds.W < 2*side-35 || bigBounds.W > 2*side+35 || bigBounds.H < 2*side-35 || bigBounds.H > 2*side+35 {
		t.Fatalf("translateZ(100px) child bounds %v, want about %dx%d", bigBounds, 2*side, 2*side)
	}
	cxPlain := plainBounds.X + plainBounds.W/2
	cxBig := bigBounds.X + bigBounds.W/2
	cyPlain := plainBounds.Y + plainBounds.H/2
	cyBig := bigBounds.Y + bigBounds.H/2
	if d := cxBig - cxPlain; d < -10 || d > 10 {
		t.Fatalf("perspective scaled about the wrong x: centre %d -> %d", cxPlain, cxBig)
	}
	if d := cyBig - cyPlain; d < -10 || d > 10 {
		t.Fatalf("perspective scaled about the wrong y: centre %d -> %d", cyPlain, cyBig)
	}
}

// TestBrowserHeadlessTransform3DRotateYTrapezoid proves rotateY() with a
// perspective parent draws a trapezoid: the edge that swings toward the viewer
// is taller than the edge that swings away.
func TestBrowserHeadlessTransform3DRotateYTrapezoid(t *testing.T) {
	h := newHeadlessBrowser(t)
	page := h.pageRect()
	html := `<style>html,body{margin:0}
		.stage{position:relative;width:400px;height:300px;perspective:300px}
		.card{position:absolute;left:160px;top:110px;width:80px;height:80px;background:#0000ff;transform:rotateY(35deg)}
	</style><div class="stage"><div class="card"></div></div>`
	_, layout := h.load("t3drotatey", html)
	img := h.rasterize("t3drotatey")
	bounds, n := transform3DColorBounds(img, page, transform3DBlue)
	if n < 3000 {
		t.Fatalf("rotateY card missing: %d blue pixels (%v)", n, bounds)
	}
	cardW := 80 * webCssPixelScale(layout)
	if float64(bounds.W) > 0.9*cardW || float64(bounds.W) < 0.65*cardW {
		t.Fatalf("rotateY(35deg) card still %d wide, want a foreshortened trapezoid near %.0f", bounds.W, cardW*math.Cos(35*math.Pi/180))
	}
	columnHeight := func(x int32) int {
		top, bottom := int32(-1), int32(-1)
		for y := bounds.Y - 2; y < bounds.Y+bounds.H+2; y++ {
			if transform3DBlue(headlessPixelAt(img, x, y)) {
				if top < 0 {
					top = y
				}
				bottom = y
			}
		}
		if top < 0 {
			return 0
		}
		return int(bottom - top + 1)
	}
	leftH := columnHeight(bounds.X + 4)
	rightH := columnHeight(bounds.X + bounds.W - 5)
	if leftH < rightH+5 {
		t.Fatalf("rotateY trapezoid: left edge %dpx, right edge %dpx (want the nearer left edge taller)", leftH, rightH)
	}
}

// TestBrowserHeadlessMaskCompositeSubtract proves a two-layer mask with
// `mask-composite: subtract` combines the layers: the left-half layer minus
// the top-half layer leaves only the bottom-left quadrant of the green box.
func TestBrowserHeadlessMaskCompositeSubtract(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>html,body{margin:0}
		.box{width:120px;height:120px;background:#00ff00;
			mask-image:linear-gradient(to right,#000 50%,transparent 50%),linear-gradient(to bottom,#000 50%,transparent 50%);
			-webkit-mask-image:linear-gradient(to right,#000 50%,transparent 50%),linear-gradient(to bottom,#000 50%,transparent 50%);
			mask-composite:subtract}
	</style><div class="box"></div>`
	_, layout := h.load("maskcomposite", html)
	img := h.rasterize("maskcomposite")
	page := h.pageRect()
	bx, by := page.X, int32(0)
	bw := int32(math.Round(120 * webCssPixelScale(layout)))
	bh := bw
	if len(layout.Floats) > 0 {
		f := &layout.Floats[0]
		bx += f.X
		by += f.Y
		if f.W > 0 {
			bw = f.W
		}
		if f.H > 0 {
			bh = f.H
		}
	}
	qxL, qxR := bx+bw/4, bx+3*bw/4
	qyT, qyB := by+bh/4, by+3*bh/4
	visible := headlessPixelAt(img, qxL, qyB)
	topLeft := headlessPixelAt(img, qxL, qyT)
	topRight := headlessPixelAt(img, qxR, qyT)
	bottomRight := headlessPixelAt(img, qxR, qyB)
	if visible.R > 60 || visible.G < 190 {
		t.Fatalf("bottom-left quadrant not green: %v (box %d,%d %dx%d)", visible, bx, by, bw, bh)
	}
	if !maskNearPageWhite(topLeft) || !maskNearPageWhite(topRight) || !maskNearPageWhite(bottomRight) {
		t.Fatalf("mask-composite subtract leaked outside the bottom-left quadrant: tl=%v tr=%v br=%v", topLeft, topRight, bottomRight)
	}
	// The box has a single layer: nothing may paint below it either (an empty
	// box that stayed in the flow painted a raw second copy under its layer).
	if below := headlessPixelAt(img, bx+bw/2, by+bh+24); !maskNearPageWhite(below) {
		t.Fatalf("masked empty box painted again below its layer: %v", below)
	}
}

// TestBrowserHeadlessClipPathPath proves `clip-path: path(...)` flattens an
// SVG path into contours and clips the element's surface: only the triangle
// x+y<=120 of the 120x120 green box stays painted.
func TestBrowserHeadlessClipPathPath(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>html,body{margin:0}
		.box{width:120px;height:120px;background:#00ff00;clip-path:path("M 0 0 L 120 0 L 0 120 Z")}
	</style><div class="box"></div>`
	h.load("clippathpath", html)
	img := h.rasterize("clippathpath")
	x0, y0 := h.pageRect().X, int32(0)
	inside := headlessPixelAt(img, x0+20, y0+20)
	outside := headlessPixelAt(img, x0+95, y0+95)
	edge := headlessPixelAt(img, x0+10, y0+100)
	if inside.R > 60 || inside.G < 190 {
		t.Fatalf("path() clip removed a point inside the triangle: %v", inside)
	}
	if edge.R > 60 || edge.G < 190 {
		t.Fatalf("path() clip removed a point inside the triangle near its edge: %v", edge)
	}
	if !maskNearPageWhite(outside) {
		t.Fatalf("path() clip kept a point outside the triangle: %v", outside)
	}
	// evenodd with a hole: the same triangle doubled (a subpath inside) keeps
	// the outer area and drops the hole in nonzero/evenodd as expected.
	shape := webParseClipPath(`path(evenodd, "M0 0 H120 V120 H0 Z M40 40 H80 V80 H40 Z")`, 120, 120)
	if shape.kind != webClipPathPathShape || !shape.evenOdd {
		t.Fatalf("path(evenodd) parsed to kind=%v evenOdd=%v", shape.kind, shape.evenOdd)
	}
	if !shape.contains(10, 10) {
		t.Fatalf("path(evenodd) dropped a point in the outer ring")
	}
	if shape.contains(60, 60) {
		t.Fatalf("path(evenodd) kept a point in the hole")
	}
}
