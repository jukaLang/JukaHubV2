package main

// webpage_svg_foreign_test.go — offline pixel tests for HTML inside SVG
// <foreignObject>: inline SVG, an SVG file loaded as <img>, a CSS background
// SVG, an external sprite symbol, and a transformed/offset object.

import (
	"encoding/base64"
	"image"
	"image/color"
	"net/http"
	"net/http/httptest"
	"testing"
)

func foreignObjectRed(c color.NRGBA) bool {
	return c.A > 180 && c.R > 180 && c.G < 100 && c.B < 100
}

func foreignObjectBlue(c color.NRGBA) bool {
	return c.A > 120 && c.B > 120 && c.R < 120 && c.G < 120
}

const foreignObjectHTML = `<style>body{margin:0}div{margin:0}</style>` +
	`<div xmlns="http://www.w3.org/1999/xhtml" style="width:80px;height:40px;background:#ff0000"></div>` +
	`<div style="font-size:20px;line-height:24px;color:#0000ff">Hello</div>`

const foreignObjectBody = `<rect width="200" height="120" fill="#ffffff"/>` +
	`<foreignObject x="20" y="20" width="160" height="80">` + foreignObjectHTML + `</foreignObject>`

const foreignObjectSVG = `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
	foreignObjectBody + `</svg>`

func foreignObjectServer(t *testing.T, path, body string) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/svg+xml")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestBrowserHeadlessInlineSVGForeignObject(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreigninline", `<style>body{margin:0}</style>`+foreignObjectSVG)
	img := h.rasterize("foreigninline")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 1000 {
		t.Fatalf("inline foreignObject painted %d red pixels, want the 80x40 HTML block", redCount)
	}
	// The HTML block sits at the foreignObject's (20,20) plus the page's 6px
	// content inset, and the page starts 7px in from the left.
	if minX < int(7+20*scale)-2 || maxX > int(7+106*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(60*scale)+2 {
		t.Fatalf("inline foreignObject red block bounds (%d,%d)-(%d,%d), want about x=%d..%d y=%d..%d",
			minX, minY, maxX, maxY, int(7+26*scale), int(7+106*scale), int(20*scale), int(60*scale))
	}

	blueCount, blueMinX, blueMinY, blueMaxX, blueMaxY := svgTestPixels(img, foreignObjectBlue)
	if blueCount < 20 {
		t.Fatalf("inline foreignObject painted %d blue text pixels, want the Hello label", blueCount)
	}
	if blueMinX < int(7+20*scale)-2 || blueMaxX > int(7+180*scale)+2 ||
		blueMinY <= maxY || blueMaxY > int(100*scale)+2 {
		t.Fatalf("inline foreignObject text bounds (%d,%d)-(%d,%d), want it below the red block inside the object",
			blueMinX, blueMinY, blueMaxX, blueMaxY)
	}
}

func TestBrowserHeadlessSVGFileForeignObject(t *testing.T) {
	srv := foreignObjectServer(t, "/label.svg", foreignObjectSVG)
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}img{display:block}</style>` +
		`<img src="/label.svg" width="200" height="120">`
	_, layout := h.loadAt("foreignfile", html, srv.URL+"/page.html")
	img := h.rasterize("foreignfile")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 1000 {
		t.Fatalf("SVG file foreignObject painted %d red pixels, want the 80x40 HTML block", redCount)
	}
	if minX < int(7+20*scale)-2 || maxX > int(7+106*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(60*scale)+2 {
		t.Fatalf("SVG file foreignObject red block bounds (%d,%d)-(%d,%d), want it inside the object",
			minX, minY, maxX, maxY)
	}
	blueCount, _, blueMinY, _, blueMaxY := svgTestPixels(img, foreignObjectBlue)
	if blueCount < 20 || blueMinY <= maxY || blueMaxY > int(100*scale)+2 {
		t.Fatalf("SVG file foreignObject text count=%d bounds y=%d..%d, want it below the red block",
			blueCount, blueMinY, blueMaxY)
	}
}

func TestBrowserHeadlessCSSBackgroundSVGForeignObject(t *testing.T) {
	srv := foreignObjectServer(t, "/label.svg", foreignObjectSVG)
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.pic{width:200px;height:120px;` +
		`background-image:url('/label.svg');background-size:200px 120px;background-repeat:no-repeat}</style>` +
		`<div class="pic"></div>`
	_, layout := h.loadAt("foreignbackground", html, srv.URL+"/page.html")
	img := h.rasterize("foreignbackground")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 1000 {
		t.Fatalf("CSS background foreignObject painted %d red pixels, want the 80x40 HTML block", redCount)
	}
	if minX < int(7+20*scale)-2 || maxX > int(7+106*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(60*scale)+2 {
		t.Fatalf("CSS background foreignObject red block bounds (%d,%d)-(%d,%d), want it inside the object",
			minX, minY, maxX, maxY)
	}
	blueCount, _, blueMinY, _, blueMaxY := svgTestPixels(img, foreignObjectBlue)
	if blueCount < 20 || blueMinY <= maxY || blueMaxY > int(100*scale)+2 {
		t.Fatalf("CSS background foreignObject text count=%d bounds y=%d..%d, want it below the red block",
			blueCount, blueMinY, blueMaxY)
	}
}

func TestBrowserHeadlessExternalSpriteForeignObject(t *testing.T) {
	sprite := `<svg xmlns="http://www.w3.org/2000/svg"><symbol id="label" viewBox="0 0 200 120">` +
		foreignObjectBody + `</symbol></svg>`
	srv := foreignObjectServer(t, "/sprite.svg", sprite)
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<use href="/sprite.svg#label"/></svg>`
	_, layout := h.loadAt("foreignsprite", html, srv.URL+"/page.html")
	img := h.rasterize("foreignsprite")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 1000 {
		t.Fatalf("sprite foreignObject painted %d red pixels, want the 80x40 HTML block", redCount)
	}
	if minX < int(7+20*scale)-2 || maxX > int(7+106*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(60*scale)+2 {
		t.Fatalf("sprite foreignObject red block bounds (%d,%d)-(%d,%d), want it inside the object",
			minX, minY, maxX, maxY)
	}
	blueCount, _, blueMinY, _, blueMaxY := svgTestPixels(img, foreignObjectBlue)
	if blueCount < 20 || blueMinY <= maxY || blueMaxY > int(100*scale)+2 {
		t.Fatalf("sprite foreignObject text count=%d bounds y=%d..%d, want it below the red block",
			blueCount, blueMinY, blueMaxY)
	}
}

func TestBrowserHeadlessForeignObjectDataImage(t *testing.T) {
	pic := base64.StdEncoding.EncodeToString(svgRemotePNG(t, 20, 20, color.NRGBA{R: 255, A: 255}))
	html := `<style>body{margin:0}img{display:block}</style>` +
		`<img src="data:image/png;base64,` + pic + `" style="width:40px;height:40px">`
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="80" viewBox="0 0 160 80">` +
		`<foreignObject x="20" y="20" width="100" height="60">` + html + `</foreignObject></svg>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreigndataimg", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreigndataimg")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 200 {
		t.Fatalf("foreignObject data-URI picture painted %d red pixels, want about 40x40 CSS", redCount)
	}
	if minX < int(7+20*scale)-2 || maxX > int(7+80*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(80*scale)+2 {
		t.Fatalf("foreignObject data-URI picture bounds (%d,%d)-(%d,%d), want it inside the object",
			minX, minY, maxX, maxY)
	}
}

func TestBrowserHeadlessForeignObjectClipPath(t *testing.T) {
	html := `<style>body{margin:0}div{margin:0}</style>` +
		`<div style="width:160px;height:80px;background:#ff0000"></div>`
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<defs><clipPath id="left"><rect x="0" y="0" width="100" height="120"/></clipPath></defs>` +
		`<foreignObject x="20" y="20" width="160" height="80" clip-path="url(#left)">` + html + `</foreignObject></svg>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignclip", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreignclip")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 1000 {
		t.Fatalf("clipped foreignObject painted %d red pixels, want the left part of the HTML block", redCount)
	}
	if minX < int(7+20*scale)-2 || maxX > int(7+110*scale)+2 ||
		minY < int(20*scale)-2 || maxY > int(100*scale)+2 {
		t.Fatalf("clipped foreignObject red block bounds (%d,%d)-(%d,%d), want it cut at the clip path",
			minX, minY, maxX, maxY)
	}
}

func TestBrowserHeadlessTransformedSVGForeignObject(t *testing.T) {
	html := `<style>body{margin:0}div{margin:0}</style>` +
		`<div style="width:60px;height:30px;background:#ff0000"></div>`
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<rect width="200" height="120" fill="#ffffff"/>` +
		`<g transform="translate(40 10)">` +
		`<foreignObject x="20" y="20" width="100" height="60">` + html + `</foreignObject>` +
		`</g></svg>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreigntransform", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreigntransform")
	scale := webCssPixelScale(layout)

	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	if redCount < 500 {
		t.Fatalf("transformed foreignObject painted %d red pixels, want the 60x30 HTML block", redCount)
	}
	// The group moves the object by (40,10); the object is at (20,20) and the
	// HTML content starts 6px in, so the block starts at x=66, y=30.
	if minX < int(7+66*scale)-2 || maxX > int(7+126*scale)+2 ||
		minY < int(30*scale)-2 || maxY > int(60*scale)+2 {
		t.Fatalf("transformed foreignObject red block bounds (%d,%d)-(%d,%d), want about x=%d..%d y=%d..%d",
			minX, minY, maxX, maxY, int(7+66*scale), int(7+126*scale), int(30*scale), int(60*scale))
	}
}

const foreignObjectBlueBlock = `<style>body{margin:0}div{margin:0}</style>` +
	`<div style="width:80px;height:40px;background:#0000ff"></div>`

const foreignObjectRedBlock = `<style>body{margin:0}div{margin:0}</style>` +
	`<div style="width:80px;height:40px;background:#ff0000"></div>`

// foreignObjectEffectDefs supplies a colour-changing filter (any opaque source
// pixel becomes red) and a luminance mask with an opaque black strip, a
// half-alpha grey strip and an uncovered strip.
func foreignObjectEffectDefs() string {
	return `<defs>` +
		`<filter id="toRed"><feColorMatrix type="matrix" values="0 0 0 1 0  0 0 0 0 0  0 0 0 0 0  0 0 0 1 0"/></filter>` +
		`<mask id="split" maskUnits="userSpaceOnUse" x="0" y="0" width="200" height="120">` +
		`<rect x="0" y="0" width="200" height="120" fill="#ffffff"/>` +
		`<rect x="20" y="20" width="40" height="80" fill="#000000"/>` +
		`<rect x="60" y="20" width="20" height="80" fill="#808080"/>` +
		`</mask></defs>`
}

func foreignObjectFilterSVG(inner string) string {
	return `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		foreignObjectEffectDefs() + `<rect width="200" height="120" fill="#ffffff"/>` + inner + `</svg>`
}

func foreignObjectCombinedSVG() string {
	return foreignObjectFilterSVG(`<g mask="url(#split)" filter="url(#toRed)">` +
		`<foreignObject x="20" y="20" width="160" height="80">` + foreignObjectBlueBlock + `</foreignObject></g>`)
}

// foreignObjectCheckMaskedFiltered samples the masked/filtered blue HTML block:
// the black mask strip hides it, the grey strip leaves muted red, and the
// uncovered strip is pure red from the filter.
func foreignObjectCheckMaskedFiltered(t *testing.T, img *image.NRGBA, scale float64, label string) {
	t.Helper()
	at := func(x, y float64) color.NRGBA {
		return img.NRGBAAt(int(7+x*scale), int(y*scale))
	}
	hidden := at(40, 40)
	if hidden.R < 220 || hidden.G < 200 || hidden.B < 200 {
		t.Fatalf("%s: black mask strip did not hide the filtered HTML: %+v", label, hidden)
	}
	partial := at(70, 40)
	if partial.R < 220 || partial.G < 80 || partial.G > 180 || partial.B < 80 || partial.B > 180 {
		t.Fatalf("%s: half-alpha mask strip should leave muted red, got %+v", label, partial)
	}
	full := at(90, 40)
	if !foreignObjectRed(full) {
		t.Fatalf("%s: uncovered filtered HTML should be red, got %+v", label, full)
	}
}

func TestBrowserHeadlessForeignObjectMaskInline(t *testing.T) {
	markup := foreignObjectFilterSVG(`<foreignObject x="20" y="20" width="160" height="80" mask="url(#split)">` +
		foreignObjectRedBlock + `</foreignObject>`)
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignmaskinline", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreignmaskinline")
	scale := webCssPixelScale(layout)
	at := func(x, y float64) color.NRGBA { return img.NRGBAAt(int(7+x*scale), int(y*scale)) }
	if hidden := at(40, 40); hidden.R < 220 || hidden.G < 200 || hidden.B < 200 {
		t.Fatalf("mask black strip did not hide foreignObject HTML: %+v", hidden)
	}
	if partial := at(70, 40); partial.R < 220 || partial.G < 80 || partial.G > 180 || partial.B < 80 || partial.B > 180 {
		t.Fatalf("half-alpha mask strip should mute red, got %+v", partial)
	}
	if full := at(90, 40); !foreignObjectRed(full) {
		t.Fatalf("uncovered mask strip should show red HTML, got %+v", full)
	}
}

func TestBrowserHeadlessForeignObjectFilterInline(t *testing.T) {
	markup := foreignObjectFilterSVG(`<g filter="url(#toRed)">` +
		`<foreignObject x="20" y="20" width="160" height="80">` + foreignObjectBlueBlock + `</foreignObject></g>`)
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignfilterinline", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreignfilterinline")
	scale := webCssPixelScale(layout)
	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	blueCount, _, _, _, _ := svgTestPixels(img, foreignObjectBlue)
	if redCount < 1000 {
		t.Fatalf("filtered foreignObject painted %d red pixels, want the filtered blue block", redCount)
	}
	if blueCount > redCount/20 {
		t.Fatalf("filter left %d blue pixels behind (red=%d)", blueCount, redCount)
	}
	if minX < int(7+15*scale)-2 || maxX > int(7+110*scale)+2 ||
		minY < int(15*scale)-2 || maxY > int(65*scale)+2 {
		t.Fatalf("filtered foreignObject bounds (%d,%d)-(%d,%d) outside its box", minX, minY, maxX, maxY)
	}
}

func TestBrowserHeadlessForeignObjectFilterFloodCompositeInline(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<defs><filter id="flood">` +
		`<feFlood flood-color="#ff0000" result="red"/>` +
		`<feComposite in="red" in2="SourceGraphic" operator="in"/>` +
		`</filter></defs>` +
		`<rect width="200" height="120" fill="#ffffff"/>` +
		`<foreignObject x="20" y="20" width="160" height="80" filter="url(#flood)">` +
		foreignObjectBlueBlock + `</foreignObject></svg>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignfilterflood", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreignfilterflood")
	redCount, minX, minY, maxX, maxY := svgTestPixels(img, foreignObjectRed)
	blueCount, _, _, _, _ := svgTestPixels(img, foreignObjectBlue)
	if redCount < 1000 {
		t.Fatalf("feFlood/feComposite painted %d red pixels, want the filtered blue block", redCount)
	}
	if blueCount > redCount/20 {
		t.Fatalf("feFlood/feComposite left %d blue pixels behind (red=%d)", blueCount, redCount)
	}
	scale := webCssPixelScale(layout)
	if minX < int(7+15*scale)-2 || maxX > int(7+110*scale)+2 ||
		minY < int(15*scale)-2 || maxY > int(65*scale)+2 {
		t.Fatalf("feFlood/feComposite bounds (%d,%d)-(%d,%d) outside the object box", minX, minY, maxX, maxY)
	}
}

func TestBrowserHeadlessForeignObjectFilterBlurInline(t *testing.T) {
	markup := `<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<defs><filter id="blur"><feGaussianBlur stdDeviation="8"/></filter></defs>` +
		`<rect width="200" height="120" fill="#ffffff"/>` +
		`<foreignObject x="20" y="20" width="160" height="80" filter="url(#blur)">` +
		foreignObjectRedBlock + `</foreignObject></svg>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignfilterblur", `<style>body{margin:0}</style>`+markup)
	img := h.rasterize("foreignfilterblur")
	scale := webCssPixelScale(layout)
	if scale < 0.5 {
		t.Fatalf("unexpected page scale %.2f", scale)
	}
	spread := func(c color.NRGBA) bool {
		return c.A > 80 && c.R > 180 && int(c.R) > int(c.G)+15 && int(c.R) > int(c.B)+15
	}
	allCount, allMinX, _, _, _ := svgTestPixels(img, spread)
	solidCount, solidMinX, _, _, _ := svgTestPixels(img, foreignObjectRed)
	if allCount < 500 || solidCount < 200 {
		t.Fatalf("blurred foreignObject missing red pixels: spread=%d solid=%d", allCount, solidCount)
	}
	if allMinX >= solidMinX-4 {
		t.Fatalf("feGaussianBlur did not spread foreignObject HTML: reddish minX=%d, solid minX=%d", allMinX, solidMinX)
	}
}

func TestBrowserHeadlessForeignObjectMaskFilterInline(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("foreignmaskfilterinline", `<style>body{margin:0}</style>`+foreignObjectCombinedSVG())
	img := h.rasterize("foreignmaskfilterinline")
	scale := webCssPixelScale(layout)
	foreignObjectCheckMaskedFiltered(t, img, scale, "inline foreignObject")
	blueCount, _, _, _, _ := svgTestPixels(img, foreignObjectBlue)
	if blueCount > 100 {
		t.Fatalf("inline foreignObject filter+mask left %d blue pixels", blueCount)
	}
}

func TestBrowserHeadlessSVGFileForeignObjectMaskFilter(t *testing.T) {
	srv := foreignObjectServer(t, "/effects.svg", foreignObjectCombinedSVG())
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}img{display:block}</style>` +
		`<img src="/effects.svg" width="200" height="120">`
	_, layout := h.loadAt("foreignfilemaskfilter", html, srv.URL+"/page.html")
	img := h.rasterize("foreignfilemaskfilter")
	foreignObjectCheckMaskedFiltered(t, img, webCssPixelScale(layout), "SVG file foreignObject")
}

func TestBrowserHeadlessCSSBackgroundSVGForeignObjectMaskFilter(t *testing.T) {
	srv := foreignObjectServer(t, "/effects.svg", foreignObjectCombinedSVG())
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}.pic{width:200px;height:120px;` +
		`background-image:url('/effects.svg');background-size:200px 120px;background-repeat:no-repeat}</style>` +
		`<div class="pic"></div>`
	_, layout := h.loadAt("foreignbackgroundmaskfilter", html, srv.URL+"/page.html")
	img := h.rasterize("foreignbackgroundmaskfilter")
	foreignObjectCheckMaskedFiltered(t, img, webCssPixelScale(layout), "CSS background foreignObject")
}

func TestBrowserHeadlessExternalSpriteForeignObjectMaskFilter(t *testing.T) {
	sprite := `<svg xmlns="http://www.w3.org/2000/svg">` + foreignObjectEffectDefs() +
		`<symbol id="label" viewBox="0 0 200 120">` +
		`<rect width="200" height="120" fill="#ffffff"/>` +
		`<g mask="url(#split)" filter="url(#toRed)">` +
		`<foreignObject x="20" y="20" width="160" height="80">` + foreignObjectBlueBlock + `</foreignObject></g>` +
		`</symbol></svg>`
	srv := foreignObjectServer(t, "/sprite-effects.svg", sprite)
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0}</style>` +
		`<svg xmlns="http://www.w3.org/2000/svg" width="200" height="120" viewBox="0 0 200 120">` +
		`<use href="/sprite-effects.svg#label"/></svg>`
	_, layout := h.loadAt("foreignsprite-maskfilter", html, srv.URL+"/page.html")
	img := h.rasterize("foreignsprite-maskfilter")
	foreignObjectCheckMaskedFiltered(t, img, webCssPixelScale(layout), "external sprite foreignObject")
}
