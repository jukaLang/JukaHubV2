package main

import (
	"image"
	"image/color"
	"math"
	"testing"
)

// circleMaskURI is a round alpha mask, like a site's mask-image icon.
func circleMaskURI() string {
	const side = 32
	img := image.NewNRGBA(image.Rect(0, 0, side, side))
	for y := 0; y < side; y++ {
		for x := 0; x < side; x++ {
			dx, dy := float64(x)+0.5-side/2, float64(y)+0.5-side/2
			if dx*dx+dy*dy <= (side/2-1)*(side/2-1) {
				img.SetNRGBA(x, y, color.NRGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
	}
	return headlessImageURI(img)
}

// TestWebInlineMaskIconPaintsMaskedShape covers an empty inline-block icon
// span: a declared box, a background colour and a mask-image. The background
// fills the box and the mask cuts it to the icon's shape, so the centre is the
// background colour and the corners stay page white. The icon also takes its
// own room on the line, pushing the text after it right.
func TestWebInlineMaskIconPaintsMaskedShape(t *testing.T) {
	uri := circleMaskURI()
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.icon{display:inline-block;min-width:10px;min-height:10px;width:40px;height:40px;
			vertical-align:text-bottom;background-color:#ff0000;
			-webkit-mask-image:url("` + uri + `");mask-image:url("` + uri + `");
			-webkit-mask-position:center;mask-position:center;
			-webkit-mask-repeat:no-repeat;mask-repeat:no-repeat;
			-webkit-mask-size:40px 40px;mask-size:40px 40px}
	</style><div><span class="icon"></span>Menu</div>`
	_, layout := h.load("inline-mask-icon", html)

	var icon *webImagePos
	for i := range layout.Images {
		if layout.Images[i].Icon != nil {
			icon = &layout.Images[i]
			break
		}
	}
	if icon == nil {
		t.Fatalf("the empty inline-block icon span laid out no icon box: images=%+v", layout.Images)
	}
	if icon.Rect.W < 30 || icon.Rect.H < 30 {
		t.Fatalf("icon box collapsed: %+v", icon.Rect)
	}
	img := h.rasterize("inline-mask-icon")

	// Page pixels are offset by the browser's 7 px left gutter.
	const gutter = 7
	bounds := maskColorBounds(t, img, maskRed)
	if bounds.W < icon.Rect.W*3/4 || bounds.H < icon.Rect.H*3/4 {
		t.Fatalf("masked icon shape too small for its box %+v: red bounds %+v", icon.Rect, bounds)
	}
	center := headlessPixelAt(img, gutter+icon.Rect.X+icon.Rect.W/2, icon.Rect.Y+icon.Rect.H/2)
	if center.R < 200 || center.G > 60 || center.B > 60 {
		t.Fatalf("icon centre is not the background colour: %v", center)
	}
	corner := headlessPixelAt(img, gutter+icon.Rect.X+2, icon.Rect.Y+2)
	if !maskNearPageWhite(corner) {
		t.Fatalf("icon corner was not masked out: %v", corner)
	}

	text := h.textRect(layout, "Menu")
	if text.X < icon.Rect.X+icon.Rect.W-4 {
		t.Fatalf("text after the icon starts at x=%d, inside the icon box %+v", text.X, icon.Rect)
	}
}

// TestWebIconOnlyButtonHidesClippedLabel covers Wikipedia's icon-only button:
// the icon span followed by a screen-reader label span that CSS fills with
// `span + span { display:block; position:absolute; width:1px; height:1px;
// overflow:hidden }`. The label must not paint as visible text beside the
// icon, while the icon itself keeps its declared size.
func TestWebIconOnlyButtonHidesClippedLabel(t *testing.T) {
	uri := circleMaskURI()
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.btn{display:inline-flex;align-items:center}
		.btn--icon-only span + span{display:block;position:absolute !important;clip:rect(1px,1px,1px,1px);width:1px;height:1px;margin:-1px;border:0;padding:0;overflow:hidden}
		.icon{display:inline-block;width:32px;height:32px;background-color:#00ff00;
			mask-image:url("` + uri + `");-webkit-mask-image:url("` + uri + `");
			mask-position:center;mask-repeat:no-repeat;mask-size:32px 32px}
	</style><div class="btn btn--icon-only"><span class="icon"></span><span>User menu</span></div>`
	_, layout := h.load("icononly-hidden-label", html)
	var icon *webImagePos
	for i := range layout.Images {
		if layout.Images[i].Icon != nil {
			icon = &layout.Images[i]
			break
		}
	}
	if icon == nil {
		t.Fatalf("the icon-only button laid out no icon box: images=%+v", layout.Images)
	}
	want := int32(math.Round(32 * layout.BaseSize / 16))
	if icon.Rect.W != want || icon.Rect.H != want {
		t.Fatalf("icon box %+v does not keep its declared 32 CSS px size (%d layout px)", icon.Rect, want)
	}
	if _, ok := headlessTextRect(layout, "User menu"); ok {
		t.Fatalf("clipped icon-only label painted as text; runs=%v", headlessRunTexts(layout))
	}
}

// TestWebBlockIconInFlexRowPaintsMaskedShape covers the same icon element when
// it is a direct child of a flex container and is therefore laid out as a
// block item.
func TestWebBlockIconInFlexRowPaintsMaskedShape(t *testing.T) {
	uri := circleMaskURI()
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.row{display:flex;align-items:center}
		.icon{display:inline-block;width:32px;height:32px;background-color:#00ff00;
			mask-image:url("` + uri + `");-webkit-mask-image:url("` + uri + `");
			mask-position:center;mask-repeat:no-repeat;mask-size:32px 32px}
	</style><div class="row"><span class="icon"></span><span>Label</span></div>`
	_, layout := h.load("flex-mask-icon", html)
	var icon *webImagePos
	for i := range layout.Images {
		if layout.Images[i].Icon != nil {
			icon = &layout.Images[i]
			break
		}
	}
	if icon == nil {
		t.Fatalf("the flex-child icon span laid out no icon box: images=%+v", layout.Images)
	}
	img := h.rasterize("flex-mask-icon")
	const gutter = 7
	center := headlessPixelAt(img, gutter+icon.Rect.X+icon.Rect.W/2, icon.Rect.Y+icon.Rect.H/2)
	if center.G < 200 || center.R > 60 || center.B > 60 {
		t.Fatalf("flex icon centre is not the background colour: %v", center)
	}
	corner := headlessPixelAt(img, gutter+icon.Rect.X+2, icon.Rect.Y+2)
	if !maskNearPageWhite(corner) {
		t.Fatalf("flex icon corner was not masked out: %v", corner)
	}
}
