package main

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// maskColorBounds returns the smallest rectangle holding every pixel that
// matches, which locates the masked box in the rendered page.
func maskColorBounds(t *testing.T, img *image.NRGBA, match func(color.NRGBA) bool) sdl.Rect {
	t.Helper()
	minX, minY := int32(1<<30), int32(1<<30)
	maxX, maxY := int32(-1), int32(-1)
	for y := 0; y < img.Bounds().Dy(); y++ {
		for x := 0; x < img.Bounds().Dx(); x++ {
			if !match(headlessPixelAt(img, int32(x), int32(y))) {
				continue
			}
			if int32(x) < minX {
				minX = int32(x)
			}
			if int32(y) < minY {
				minY = int32(y)
			}
			if int32(x) > maxX {
				maxX = int32(x)
			}
			if int32(y) > maxY {
				maxY = int32(y)
			}
		}
	}
	if maxX < minX || maxY < minY {
		t.Fatalf("no pixels matched in rendered page")
	}
	return sdl.Rect{X: minX, Y: minY, W: maxX - minX + 1, H: maxY - minY + 1}
}

func maskBoxSize(layout *webLayout) int32 {
	return int32(math.Round(120 * webCssPixelScale(layout)))
}

func maskGreen(c color.NRGBA) bool {
	return int(c.G) > int(c.R)+60 && int(c.G) > int(c.B)+60
}

func maskRed(c color.NRGBA) bool {
	return int(c.R) > int(c.G)+80 && int(c.R) > int(c.B)+80
}

func maskBlue(c color.NRGBA) bool {
	return int(c.B) > int(c.R)+80 && int(c.B) > int(c.G)+80
}

func maskOrange(c color.NRGBA) bool {
	return int(c.R) > 200 && int(c.G) > 90 && int(c.G) < 190 && int(c.B) < 80
}

func maskNearPageWhite(c color.NRGBA) bool {
	return c.R >= 235 && c.G >= 235 && c.B >= 235
}

// TestBrowserHeadlessMaskGradientFade proves `-webkit-mask-image` with a
// linear gradient fades a background box: opaque on the left, gone on the
// right, and a half-transparent blend in the middle.
func TestBrowserHeadlessMaskGradientFade(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#00ff00;
			-webkit-mask-image:linear-gradient(to right,#000,transparent)}
	</style>
	<div class="box">.</div>`
	_, layout := h.load("maskfade", html)
	img := h.rasterize("maskfade")
	visible := maskColorBounds(t, img, maskGreen)
	side := maskBoxSize(layout)
	box := sdl.Rect{X: visible.X, Y: visible.Y, W: side, H: side}
	left := headlessPixelAt(img, box.X+8, box.Y+box.H/2)
	right := headlessPixelAt(img, box.X+box.W-8, box.Y+box.H/2)
	mid := headlessPixelAt(img, box.X+box.W/2, box.Y+box.H/2)
	if left.R > 40 || left.G < 200 {
		t.Fatalf("masked box left edge not opaque green: %v", left)
	}
	if !maskNearPageWhite(right) {
		t.Fatalf("masked box right edge not faded out: %v", right)
	}
	if mid.R < 70 || mid.R > 190 || mid.G < 200 {
		t.Fatalf("masked box middle is not half blended: %v", mid)
	}
}

// TestBrowserHeadlessMaskImageShorthand proves a url() PNG mask with the
// `mask` shorthand (position/size/repeat) is fetched, decoded and sampled:
// only the opaque centre of the circle mask lets the red box show.
func TestBrowserHeadlessMaskImageShorthand(t *testing.T) {
	const maskSide = 32
	maskImg := image.NewNRGBA(image.Rect(0, 0, maskSide, maskSide))
	for y := 0; y < maskSide; y++ {
		for x := 0; x < maskSide; x++ {
			dx, dy := float64(x)+0.5-maskSide/2, float64(y)+0.5-maskSide/2
			if dx*dx+dy*dy <= (maskSide/2-1)*(maskSide/2-1) {
				maskImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			} else {
				maskImg.SetNRGBA(x, y, color.NRGBA{A: 0})
			}
		}
	}
	uri := headlessImageURI(maskImg)
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#ff0000;
			-webkit-mask:url("` + uri + `") center / contain no-repeat}
	</style>
	<div class="box">.</div>`
	_, layout := h.load("maskimage", html)
	img := h.rasterize("maskimage")
	bounds := maskColorBounds(t, img, maskRed)
	side := maskBoxSize(layout)
	box := sdl.Rect{X: bounds.X + bounds.W/2, Y: bounds.Y + bounds.H/2, W: side, H: side}
	box.X -= box.W / 2
	box.Y -= box.H / 2
	center := headlessPixelAt(img, box.X+box.W/2, box.Y+box.H/2)
	corner := headlessPixelAt(img, box.X+4, box.Y+4)
	edgeMid := headlessPixelAt(img, box.X+box.W/2, box.Y+2)
	if center.R < 200 || center.G > 60 || center.B > 60 {
		t.Fatalf("circle mask centre not red: %v", center)
	}
	if !maskNearPageWhite(corner) {
		t.Fatalf("circle mask corner not masked out: %v", corner)
	}
	if !maskNearPageWhite(edgeMid) {
		t.Fatalf("circle mask top edge not masked out: %v", edgeMid)
	}
}

// TestBrowserHeadlessMaskLuminanceMode proves `mask-mode: luminance` uses the
// mask's brightness instead of its alpha: black hides, white shows.
func TestBrowserHeadlessMaskLuminanceMode(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#0000ff;
			mask-image:linear-gradient(to right,#000,#fff);
			mask-mode:luminance}
	</style>
	<div class="box">.</div>`
	_, layout := h.load("maskluminance", html)
	img := h.rasterize("maskluminance")
	visible := maskColorBounds(t, img, maskBlue)
	side := maskBoxSize(layout)
	// The visible blue part is the right side of the box; its right edge is
	// the box's right edge.
	box := sdl.Rect{X: visible.X + visible.W - side, Y: visible.Y, W: side, H: side}
	left := headlessPixelAt(img, box.X+8, box.Y+box.H/2)
	right := headlessPixelAt(img, box.X+box.W-8, box.Y+box.H/2)
	if !maskNearPageWhite(left) {
		t.Fatalf("luminance mask black side not hidden: %v", left)
	}
	if right.B < 200 || right.R > 60 {
		t.Fatalf("luminance mask white side not opaque blue: %v", right)
	}
}

// TestBrowserHeadlessMaskSizePositionRepeat proves the mask-size,
// mask-position and mask-repeat longhands place a small solid mask tile in
// the box's top-left corner and hide everything outside it.
func TestBrowserHeadlessMaskSizePositionRepeat(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.box{width:120px;height:120px;background:#ff8800;
			mask-image:linear-gradient(#000,#000);
			mask-size:50px 50px;
			mask-position:left top;
			mask-repeat:no-repeat}
	</style>
	<div class="box">.</div>`
	_, layout := h.load("masksizepos", html)
	img := h.rasterize("masksizepos")
	visible := maskColorBounds(t, img, maskOrange)
	side := maskBoxSize(layout)
	box := sdl.Rect{X: visible.X, Y: visible.Y, W: side, H: side}
	in := headlessPixelAt(img, box.X+10, box.Y+10)
	outRight := headlessPixelAt(img, box.X+100, box.Y+box.H/2)
	outBottom := headlessPixelAt(img, box.X+box.W/2, box.Y+100)
	if in.R < 200 || in.G < 100 {
		t.Fatalf("mask tile interior not orange: %v", in)
	}
	if !maskNearPageWhite(outRight) || !maskNearPageWhite(outBottom) {
		t.Fatalf("outside no-repeat mask tile not hidden: right=%v bottom=%v", outRight, outBottom)
	}
}

// TestBrowserHeadlessMaskPositionedBox proves the mask also applies on the
// positioned-layer path (absolute box), not only in-flow group surfaces.
func TestBrowserHeadlessMaskPositionedBox(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		.wrap{position:relative;height:150px}
		.box{position:absolute;left:20px;top:10px;width:120px;height:120px;
			background:#00ff00;
			mask-image:linear-gradient(to right,#000,transparent)}
	</style>
	<div class="wrap"><div class="box">.</div></div>`
	_, layout := h.load("maskpositioned", html)
	img := h.rasterize("maskpositioned")
	visible := maskColorBounds(t, img, maskGreen)
	side := maskBoxSize(layout)
	box := sdl.Rect{X: visible.X, Y: visible.Y, W: side, H: side}
	left := headlessPixelAt(img, box.X+8, box.Y+box.H/2)
	right := headlessPixelAt(img, box.X+box.W-8, box.Y+box.H/2)
	if left.G < 200 || left.R > 40 {
		t.Fatalf("positioned masked box left not green: %v", left)
	}
	if !maskNearPageWhite(right) {
		t.Fatalf("positioned masked box right not faded out: %v", right)
	}
}
