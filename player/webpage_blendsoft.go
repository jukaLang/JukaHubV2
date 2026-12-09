package main

import (
	"math"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// webSoftwareBlendColor blends src over dst for the given mode. Both colours are
// treated as sRGB in [0,1]. Alpha is combined with the simple over operator.
func webSoftwareBlendColor(mode int, src, dst sdl.Color) sdl.Color {
	sr, sg, sb := float64(src.R)/255, float64(src.G)/255, float64(src.B)/255
	dr, dg, db := float64(dst.R)/255, float64(dst.G)/255, float64(dst.B)/255
	sa, da := float64(src.A)/255, float64(dst.A)/255

	var r, g, b float64
	switch mode {
	case webBlendNormal:
		r, g, b = sr, sg, sb
	case webBlendMultiply:
		r, g, b = sr*dr, sg*dg, sb*db
	case webBlendScreen:
		r, g, b = 1-(1-sr)*(1-dr), 1-(1-sg)*(1-dg), 1-(1-sb)*(1-db)
	case webBlendOverlay:
		r = webOverlayChannel(sr, dr)
		g = webOverlayChannel(sg, dg)
		b = webOverlayChannel(sb, db)
	case webBlendDarken:
		r, g, b = webMin(sr, dr), webMin(sg, dg), webMin(sb, db)
	case webBlendLighten:
		r, g, b = webMax(sr, dr), webMax(sg, dg), webMax(sb, db)
	case webBlendColorDodge:
		r = webColorDodge(sr, dr)
		g = webColorDodge(sg, dg)
		b = webColorDodge(sb, db)
	case webBlendColorBurn:
		r = webColorBurn(sr, dr)
		g = webColorBurn(sg, dg)
		b = webColorBurn(sb, db)
	case webBlendHardLight:
		r = webOverlayChannel(dr, sr)
		g = webOverlayChannel(dg, sg)
		b = webOverlayChannel(db, sb)
	case webBlendSoftLight:
		r = webSoftLight(sr, dr)
		g = webSoftLight(sg, dg)
		b = webSoftLight(sb, db)
	case webBlendDifference:
		r, g, b = math.Abs(sr-dr), math.Abs(sg-dg), math.Abs(sb-db)
	case webBlendExclusion:
		r, g, b = sr+dr-2*sr*dr, sg+dg-2*sg*dg, sb+db-2*sb*db
	case webBlendHue:
		r, g, b = webHueBlend(sr, sg, sb, dr, dg, db)
	case webBlendSaturation:
		r, g, b = webSaturationBlend(sr, sg, sb, dr, dg, db)
	case webBlendColor:
		r, g, b = webColorBlend(sr, sg, sb, dr, dg, db)
	case webBlendLuminosity:
		r, g, b = webLuminosityBlend(sr, sg, sb, dr, dg, db)
	default:
		r, g, b = sr, sg, sb
	}

	// alpha compositing (over)
	outA := sa + da*(1-sa)
	var outR, outG, outB float64
	if outA > 0 {
		outR = (r*sa + dr*da*(1-sa)) / outA
		outG = (g*sa + dg*da*(1-sa)) / outA
		outB = (b*sa + db*da*(1-sa)) / outA
	}
	return sdl.Color{
		R: uint8(math.Round(outR * 255)),
		G: uint8(math.Round(outG * 255)),
		B: uint8(math.Round(outB * 255)),
		A: uint8(math.Round(outA * 255)),
	}
}

// webReadBackdropColor reads one pixel from the renderer's current target at the
// centre of the given rectangle, so a software blend can use the backdrop.
func webReadBackdropColor(r *sdl.Renderer, x, y, w, h int32) sdl.Color {
	if w <= 0 || h <= 0 {
		return sdl.Color{R: 255, G: 255, B: 255, A: 255}
	}
	cx, cy := x+w/2, y+h/2
	rect := sdl.Rect{X: cx, Y: cy, W: 1, H: 1}
	buf := make([]byte, 4)
	if err := r.ReadPixels(&rect, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), 4); err != nil {
		return sdl.Color{R: 255, G: 255, B: 255, A: 255}
	}
	return sdl.Color{B: buf[0], G: buf[1], R: buf[2], A: buf[3]}
}

func webMin(a, b float64) float64 {
	if a < b {
		return a
	}
	return b
}
func webMax(a, b float64) float64 {
	if a > b {
		return a
	}
	return b
}
func webOverlayChannel(src, dst float64) float64 {
	if dst <= 0.5 {
		return 2 * src * dst
	}
	return 1 - 2*(1-src)*(1-dst)
}
func webColorDodge(src, dst float64) float64 {
	if src >= 1 {
		return 1
	}
	return webMin(1, dst/(1-src))
}
func webColorBurn(src, dst float64) float64 {
	if src <= 0 {
		return 0
	}
	return 1 - webMin(1, (1-dst)/src)
}
func webSoftLight(src, dst float64) float64 {
	if src <= 0.5 {
		return dst - (1-2*src)*dst*(1-dst)
	}
	d := 1.0
	if dst <= 0.25 {
		d = ((16*dst-12)*dst + 4) * dst
	} else {
		d = math.Sqrt(dst)
	}
	return dst + (2*src-1)*(d-dst)
}

// HSL helpers
func webHueBlend(sr, sg, sb, dr, dg, db float64) (float64, float64, float64) {
	sh, ss, _, _ := webRGBToHSL(sr, sg, sb)
	_, _, dl, _ := webRGBToHSL(dr, dg, db)
	r, g, b := webHSLToRGB(sh, ss, dl)
	return r, g, b
}
func webSaturationBlend(sr, sg, sb, dr, dg, db float64) (float64, float64, float64) {
	_, ss, _, _ := webRGBToHSL(sr, sg, sb)
	dh, _, dl, _ := webRGBToHSL(dr, dg, db)
	r, g, b := webHSLToRGB(dh, ss, dl)
	return r, g, b
}
func webColorBlend(sr, sg, sb, dr, dg, db float64) (float64, float64, float64) {
	sh, ss, _, _ := webRGBToHSL(sr, sg, sb)
	_, _, dl, _ := webRGBToHSL(dr, dg, db)
	r, g, b := webHSLToRGB(sh, ss, dl)
	return r, g, b
}
func webLuminosityBlend(sr, sg, sb, dr, dg, db float64) (float64, float64, float64) {
	_, _, sl, _ := webRGBToHSL(sr, sg, sb)
	dh, ds, _, _ := webRGBToHSL(dr, dg, db)
	r, g, b := webHSLToRGB(dh, ds, sl)
	return r, g, b
}
