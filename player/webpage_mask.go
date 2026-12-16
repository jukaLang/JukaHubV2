package main

// webpage_mask.go — CSS masking: mask-image / mask shorthand.
//
// A mask paints a linear, radial or conic gradient, or a url() image, into the
// element's border box and uses its alpha (or luminance when mask-mode says
// so) to fade the element's whole composited surface. The mask is applied to
// the group surface the layer compositor already builds for an element with
// opacity, a filter, a clip path or a transform, so it covers the element's
// background, borders, text, images and positioned children together.
//
// Supported surface:
//   - mask-image / -webkit-mask-image and the mask / -webkit-mask shorthand,
//     one mask layer (the first in the comma list);
//   - mask-size, mask-position, mask-repeat (repeat, repeat-x, repeat-y and
//     no-repeat) on gradients and url() images;
//   - mask-mode: alpha (default, match-source) and luminance;
//   - linear-gradient(), radial-gradient() and conic-gradient(), including the
//     repeating forms.
//
// Not modelled: multiple mask layers, mask-composite, mask-origin/mask-clip
// other than border-box, and `mask-border`.

import (
	"bytes"
	"image"
	"image/draw"
	"math"
	"strings"
	"sync"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// webParseMaskDecls reads the mask properties from one element's cascaded
// declarations into st. Only the first mask layer is modelled.
func webParseMaskDecls(st *webStyle, decls map[string]string) {
	maskImage, hasImage := decls["mask-image"]
	if !hasImage {
		if v, ok := decls["-webkit-mask-image"]; ok {
			maskImage, hasImage = v, true
		}
	}
	maskShort, hasShort := decls["mask"]
	if !hasShort {
		if v, ok := decls["-webkit-mask"]; ok {
			maskShort, hasShort = v, true
		}
	}
	if !hasImage && !hasShort {
		return
	}
	clear := func() {
		st.HasMask = false
		st.MaskLayer = webBackgroundLayerStyle{}
	}
	var layer webBackgroundLayerStyle
	mode := ""
	if hasImage {
		first := ""
		if parts := webSplitSelectorList(maskImage); len(parts) > 0 {
			first = strings.TrimSpace(parts[0])
		}
		if first == "" || strings.EqualFold(first, "none") {
			clear()
			return
		}
		layer.Repeat = "repeat"
		if src := webBackgroundURL(first); src != "" {
			layer.Image = src
		} else if g, ok := webParseGradient(first); ok {
			ramp := g
			layer.Gradient, layer.HasGradient = &ramp, true
		}
	} else {
		first := ""
		if parts := webSplitSelectorList(maskShort); len(parts) > 0 {
			first = strings.TrimSpace(parts[0])
		}
		if first == "" || strings.EqualFold(first, "none") {
			clear()
			return
		}
		layer = webBackgroundShorthandLayer(first)
		for _, field := range webCSSSpaceFields(first) {
			switch strings.ToLower(strings.TrimSpace(field)) {
			case "luminance":
				mode = "luminance"
			case "alpha":
				mode = "alpha"
			}
		}
	}
	// The longhands override the layer the shorthand wrote, as in CSS.
	for _, key := range []string{"mask-size", "-webkit-mask-size"} {
		if v, ok := decls[key]; ok {
			layer.Size = webMaskCleanSize(webLayerListValue(webSplitSelectorList(v), 0))
		}
	}
	for _, key := range []string{"mask-position", "-webkit-mask-position"} {
		if v, ok := decls[key]; ok {
			layer.Position = webLayerListValue(webSplitSelectorList(v), 0)
		}
	}
	for _, key := range []string{"mask-repeat", "-webkit-mask-repeat"} {
		if v, ok := decls[key]; ok {
			layer.Repeat = webLayerListValue(webSplitSelectorList(v), 0)
		}
	}
	if v, ok := decls["mask-mode"]; ok {
		switch strings.ToLower(strings.TrimSpace(webLayerListValue(webSplitSelectorList(v), 0))) {
		case "luminance":
			mode = "luminance"
		case "alpha":
			mode = "alpha"
		}
	}
	layer.Size = webMaskCleanSize(layer.Size)
	if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
		clear()
		return
	}
	if mode == "" {
		mode = "alpha"
	}
	st.MaskLayer = layer
	st.MaskMode = mode
	st.HasMask = true
}

// webMaskCleanSize keeps only the size tokens of a mask-size value, dropping
// geometry-box, compositing and masking-mode words a shorthand may carry.
func webMaskCleanSize(value string) string {
	var keep []string
	for _, field := range webCSSSpaceFields(value) {
		lower := strings.ToLower(strings.TrimSpace(field))
		if lower == "" {
			continue
		}
		switch lower {
		case "auto", "cover", "contain":
			keep = append(keep, lower)
			continue
		}
		if _, ok := webPercentValue(lower); ok {
			keep = append(keep, field)
			continue
		}
		if webLength(lower, 16) != 0 || strings.HasPrefix(lower, "calc(") || strings.HasPrefix(lower, "min(") || strings.HasPrefix(lower, "max(") || strings.HasPrefix(lower, "clamp(") {
			keep = append(keep, field)
		}
	}
	if len(keep) > 2 {
		keep = keep[:2]
	}
	return strings.Join(keep, " ")
}

// webFloatMask returns the mask layer and mode of a layer's element, if any.
func webFloatMask(doc *webDocument, f *webFloat) (webBackgroundLayerStyle, string, bool) {
	if doc == nil || f == nil {
		return webBackgroundLayerStyle{}, "", false
	}
	var st *webStyle
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		ls := &doc.Layers[f.Layer-1].style
		if ls.HasMask {
			st = ls
		}
	}
	if st == nil && f.Root != 0 {
		if box, ok := doc.Boxes[f.Root]; ok && box.style.HasMask {
			st = &box.style
		}
	}
	if st == nil || !st.HasMask {
		return webBackgroundLayerStyle{}, "", false
	}
	if st.MaskLayer.Image == "" && (!st.MaskLayer.HasGradient || st.MaskLayer.Gradient == nil) {
		return webBackgroundLayerStyle{}, "", false
	}
	mode := st.MaskMode
	if mode == "" {
		mode = "alpha"
	}
	return st.MaskLayer, mode, true
}

// webApplyMaskToTexture fades the pixels of a rendered group surface by a CSS
// mask. The surface's element box sits at (boxX, boxY) with size boxW×boxH
// inside the texture; pixels outside the box are masked away, as
// mask-clip: border-box does.
func webApplyMaskToTexture(r *sdl.Renderer, tex *sdl.Texture, tw, th, boxX, boxY, boxW, boxH int32, doc *webDocument, layout *webLayout, layer webBackgroundLayerStyle, mode string) {
	if r == nil || tex == nil || tw <= 0 || th <= 0 || boxW <= 0 || boxH <= 0 {
		return
	}
	if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
		return
	}
	scale := webCssPixelScale(layout)
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	var src *image.NRGBA
	if layer.Image != "" && !layer.HasGradient {
		src = webMaskImageSource(doc, layer.Image)
		if src == nil {
			// A mask image that has not arrived (or failed to decode) leaves
			// the element unmasked rather than making it vanish.
			return
		}
	}
	box := sdl.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}
	layerRect := webMaskLayerRect(box, layer, doc, scale, src)
	if layerRect.W <= 0 || layerRect.H <= 0 {
		return
	}
	buf := make([]byte, int(tw)*int(th)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: tw, H: th}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(tw*4)); err != nil {
		return
	}
	lum := mode == "luminance"
	repX, repY := webBackgroundRepeatModes(layer.Repeat)
	lx, ly := int64(layerRect.X), int64(layerRect.Y)
	lw, lh := int64(layerRect.W), int64(layerRect.H)
	var sw, sh int
	if src != nil {
		sw, sh = src.Bounds().Dx(), src.Bounds().Dy()
	}
	fw, fh := float64(lw), float64(lh)
	// Resolve a linear mask gradient once, not once per pixel. An axis-
	// aligned linear mask (the usual `to right`/`to bottom` fade) varies along
	// only one axis, so its per-pixel factor is built once into a column or
	// row table and reused across the surface.
	var lin webGradient
	var linUX, linUY, linLen float64
	linReady := false
	if layer.HasGradient && layer.Gradient != nil && !layer.Gradient.Conic && !layer.Gradient.Radial {
		g := *layer.Gradient
		linUX, linUY = webGradDirection(g, fw, fh)
		linLen = math.Abs(fw*linUX) + math.Abs(fh*linUY)
		if linLen > 0 {
			pxLen := linLen / scale
			if pxLen <= 0 {
				pxLen = 1
			}
			lin = webGradientResolve(g, pxLen)
			linReady = true
		}
	}
	maskFactor := func(c sdl.Color) float64 {
		f := float64(c.A) / 255
		if lum {
			f *= (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
		}
		return f
	}
	var colFactors, rowFactors []float64
	if linReady && !lin.Angled {
		if lin.Vertical {
			rowFactors = make([]float64, max(boxH, 0))
			for yi := int32(0); yi < boxH; yi++ {
				dy := int64(boxY+yi) - ly
				ok := true
				if repY == webRepeatNone {
					if dy < 0 || dy >= lh {
						ok = false
					}
				} else {
					dy = webMaskMod(dy, lh)
				}
				if ok {
					t := ((fw/2-fw/2)*linUX+(float64(dy)-fh/2)*linUY)/linLen + 0.5
					rowFactors[yi] = maskFactor(webGradColorIn(lin, t, math.Inf(-1), math.Inf(1)))
				}
			}
		} else {
			colFactors = make([]float64, max(boxW, 0))
			for xi := int32(0); xi < boxW; xi++ {
				dx := int64(boxX+xi) - lx
				ok := true
				if repX == webRepeatNone {
					if dx < 0 || dx >= lw {
						ok = false
					}
				} else {
					dx = webMaskMod(dx, lw)
				}
				if ok {
					t := ((float64(dx)-fw/2)*linUX+(fh/2-fh/2)*linUY)/linLen + 0.5
					colFactors[xi] = maskFactor(webGradColorIn(lin, t, math.Inf(-1), math.Inf(1)))
				}
			}
		}
	}
	for y := int32(0); y < th; y++ {
		for x := int32(0); x < tw; x++ {
			idx := (int(y)*int(tw) + int(x)) * 4
			factor := 0.0
			if x >= boxX && x < boxX+boxW && y >= boxY && y < boxY+boxH {
				if colFactors != nil {
					factor = colFactors[x-boxX]
				} else if rowFactors != nil {
					factor = rowFactors[y-boxY]
				} else {
					dx := int64(x) - lx
					dy := int64(y) - ly
					okX, okY := true, true
					if repX == webRepeatNone {
						if dx < 0 || dx >= lw {
							okX = false
						}
					} else {
						dx = webMaskMod(dx, lw)
					}
					if repY == webRepeatNone {
						if dy < 0 || dy >= lh {
							okY = false
						}
					} else {
						dy = webMaskMod(dy, lh)
					}
					if okX && okY {
						if layer.HasGradient && layer.Gradient != nil {
							if linReady {
								t := ((float64(dx)-fw/2)*linUX+(float64(dy)-fh/2)*linUY)/linLen + 0.5
								factor = maskFactor(webGradColorIn(lin, t, math.Inf(-1), math.Inf(1)))
							} else {
								factor = maskFactor(webMaskGradientSample(*layer.Gradient, float64(dx), float64(dy), fw, fh, scale))
							}
						} else if src != nil && sw > 0 && sh > 0 {
							sx := int(float64(dx) / fw * float64(sw))
							if sx >= sw {
								sx = sw - 1
							}
							if sx < 0 {
								sx = 0
							}
							sy := int(float64(dy) / fh * float64(sh))
							if sy >= sh {
								sy = sh - 1
							}
							if sy < 0 {
								sy = 0
							}
							c := src.NRGBAAt(sx, sy)
							factor = float64(c.A) / 255
							if lum {
								factor *= (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
							}
						}
					}
				}
			}
			// SDL's software render targets keep straight (non-premultiplied)
			// colour, so the mask fades the pixel by scaling only its alpha.
			if factor >= 1 {
				continue
			}
			if factor <= 0 {
				buf[idx+3] = 0
				continue
			}
			buf[idx+3] = uint8(math.Round(float64(buf[idx+3]) * factor))
		}
	}
	_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(tw*4))
}

func webMaskMod(v, m int64) int64 {
	if m <= 0 {
		return 0
	}
	r := v % m
	if r < 0 {
		r += m
	}
	return r
}

// webMaskLayerRect resolves mask-size/position against the element's box.
// cover scales a mask image to cover the box, anchored by mask-position.
func webMaskLayerRect(box sdl.Rect, layer webBackgroundLayerStyle, doc *webDocument, scale float64, src *image.NRGBA) sdl.Rect {
	rect, fit := webBackgroundLayerGeometry(box, layer, doc, scale)
	if src != nil && fit == webObjectFitCover {
		sw, sh := float64(src.Bounds().Dx()), float64(src.Bounds().Dy())
		if sw > 0 && sh > 0 {
			sc := math.Max(float64(box.W)/sw, float64(box.H)/sh)
			w := int32(math.Round(sw * sc))
			h := int32(math.Round(sh * sc))
			if w < 1 {
				w = 1
			}
			if h < 1 {
				h = 1
			}
			px, py := webObjectPositionFraction(layer.Position, box.W, box.H)
			return sdl.Rect{
				X: box.X + int32(math.Round(float64(box.W-w)*px)),
				Y: box.Y + int32(math.Round(float64(box.H-h)*py)),
				W: w, H: h,
			}
		}
	}
	return rect
}

// webMaskGradientSample reads a mask gradient at (qx, qy) inside a tile box
// w×h. scale converts CSS px stops and centres to layout pixels.
func webMaskGradientSample(g webGradient, qx, qy, w, h, scale float64) sdl.Color {
	if w <= 0 || h <= 0 || (len(g.Stops) == 0 && len(g.Raw) == 0) {
		return sdl.Color{}
	}
	if g.Conic {
		cx, cy := webGradCentre(g, 0, 0, w, h, scale)
		deg := math.Atan2(qx-cx, -(qy-cy)) * 180 / math.Pi
		t := math.Mod(deg-g.From, 360)
		if t < 0 {
			t += 360
		}
		t /= 360
		gg := webGradientResolve(g, 1)
		return webGradColorIn(gg, t, math.Inf(-1), math.Inf(1))
	}
	if g.Radial {
		cx, cy := webGradCentre(g, 0, 0, w, h, scale)
		rx, ry := webGradRadialSize(g, w, h, cx, cy, scale)
		if rx <= 0 || ry <= 0 {
			return sdl.Color{}
		}
		t := math.Hypot((qx-cx)/rx, (qy-cy)/ry)
		pxLen := math.Max(rx, ry) / scale
		if pxLen <= 0 {
			pxLen = 1
		}
		gg := webGradientResolve(g, pxLen)
		return webGradColorIn(gg, t, math.Inf(-1), math.Inf(1))
	}
	ux, uy := webGradDirection(g, w, h)
	length := math.Abs(w*ux) + math.Abs(h*uy)
	if length <= 0 {
		return sdl.Color{}
	}
	t := ((qx-w/2)*ux+(qy-h/2)*uy)/length + 0.5
	pxLen := length / scale
	if pxLen <= 0 {
		pxLen = 1
	}
	gg := webGradientResolve(g, pxLen)
	return webGradColorIn(gg, t, math.Inf(-1), math.Inf(1))
}

// Decoded mask images are cached by their resolved address: a mask is applied
// on every frame the surface is painted, and decoding a PNG per frame would
// cost the handheld more than the mask itself.
var webMaskImageCache struct {
	sync.Mutex
	m map[string]*image.NRGBA
}

func webMaskImageSource(doc *webDocument, key string) *image.NRGBA {
	if doc == nil || key == "" {
		return nil
	}
	webMaskImageCache.Lock()
	if img, ok := webMaskImageCache.m[key]; ok {
		webMaskImageCache.Unlock()
		return img
	}
	webMaskImageCache.Unlock()
	raw := doc.imageBytes(key)
	if len(raw) == 0 {
		return nil
	}
	src, _, err := image.Decode(bytes.NewReader(raw))
	if err != nil {
		return nil
	}
	sw, sh := src.Bounds().Dx(), src.Bounds().Dy()
	if sw <= 0 || sh <= 0 || int64(sw)*int64(sh) > 16_000_000 {
		return nil
	}
	nr := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	draw.Draw(nr, nr.Bounds(), src, src.Bounds().Min, draw.Src)
	webMaskImageCache.Lock()
	if webMaskImageCache.m == nil || len(webMaskImageCache.m) >= 24 {
		webMaskImageCache.m = make(map[string]*image.NRGBA)
	}
	webMaskImageCache.m[key] = nr
	webMaskImageCache.Unlock()
	return nr
}
