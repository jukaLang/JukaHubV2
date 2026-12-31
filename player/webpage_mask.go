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
//     with up to webMaxMaskLayers comma-separated layers combined through the
//     Porter-Duff operators of mask-composite (add, subtract, intersect,
//     exclude);
//   - mask-size, mask-position, mask-repeat (repeat, repeat-x, repeat-y and
//     no-repeat) on gradients and url() images, one value per layer;
//   - mask-mode: alpha (default, match-source) and luminance, per layer;
//   - linear-gradient(), radial-gradient() and conic-gradient(), including the
//     repeating forms.
//
// Not modelled: mask-origin/mask-clip other than border-box and `mask-border`.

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

// webMaxMaskLayers bounds the mask layers one element can stack.
const webMaxMaskLayers = 4

// The mask-composite operators (CSS Masking Level 1 §7.3), each the
// Porter-Duff operator applied between the accumulated mask (destination) and
// the next mask layer (source).
const (
	webMaskCompositeAdd = iota
	webMaskCompositeSubtract
	webMaskCompositeIntersect
	webMaskCompositeExclude
)

// webMaskSpec is the resolved mask stack of one layer's element: the layers in
// CSS order (first on top), each layer's mask-mode and composite operator.
type webMaskSpec struct {
	layers     [webMaxMaskLayers]webBackgroundLayerStyle
	modes      [webMaxMaskLayers]string
	composites [webMaxMaskLayers]int
	count      int
}

func webMaskCompositeValue(value string) int {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "subtract":
		return webMaskCompositeSubtract
	case "intersect":
		return webMaskCompositeIntersect
	case "exclude":
		return webMaskCompositeExclude
	}
	return webMaskCompositeAdd
}

// webParseMaskDecls reads the mask properties from one element's cascaded
// declarations into st: the mask-image list (or the mask shorthand), then the
// per-layer longhands mask-size, mask-position, mask-repeat, mask-mode and
// mask-composite, applied to each layer in turn.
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
	st.HasMask = false
	st.MaskLayer = webBackgroundLayerStyle{}
	st.MaskMode = ""
	st.MaskLayerCount = 0
	st.MaskLayers = [webMaxMaskLayers]webBackgroundLayerStyle{}
	st.MaskModes = [webMaxMaskLayers]string{}
	st.MaskComposites = [webMaxMaskLayers]int{}
	var layers []webBackgroundLayerStyle
	var modes []string
	var comps []int
	if hasImage {
		for _, part := range webSplitSelectorList(maskImage) {
			if len(layers) >= webMaxMaskLayers {
				break
			}
			seg := strings.TrimSpace(part)
			lower := strings.ToLower(seg)
			if seg == "" || lower == "none" {
				continue
			}
			layer := webBackgroundLayerStyle{Repeat: "repeat"}
			if src := webBackgroundURL(seg); src != "" {
				layer.Image = src
			} else if g, ok := webParseGradient(seg); ok {
				ramp := g
				layer.Gradient, layer.HasGradient = &ramp, true
			} else {
				continue
			}
			layers = append(layers, layer)
			modes = append(modes, "alpha")
			comps = append(comps, webMaskCompositeAdd)
		}
	} else {
		for _, part := range webSplitSelectorList(maskShort) {
			if len(layers) >= webMaxMaskLayers {
				break
			}
			seg := strings.TrimSpace(part)
			lower := strings.ToLower(seg)
			if seg == "" || lower == "none" {
				continue
			}
			layer := webBackgroundShorthandLayer(seg)
			mode := "alpha"
			comp := webMaskCompositeAdd
			for _, field := range webCSSSpaceFields(seg) {
				switch strings.ToLower(strings.TrimSpace(field)) {
				case "luminance":
					mode = "luminance"
				case "alpha":
					mode = "alpha"
				case "add", "subtract", "intersect", "exclude":
					comp = webMaskCompositeValue(field)
				}
			}
			if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
				continue
			}
			layers = append(layers, layer)
			modes = append(modes, mode)
			comps = append(comps, comp)
		}
	}
	if len(layers) == 0 {
		return
	}
	// The longhands are comma-separated lists matched to the layers by index.
	// A shorter list repeats its last value, as CSS does.
	listLonghand := func(keys ...string) []string {
		for _, key := range keys {
			if v, ok := decls[key]; ok {
				return webSplitSelectorList(v)
			}
		}
		return nil
	}
	sizes := listLonghand("mask-size", "-webkit-mask-size")
	positions := listLonghand("mask-position", "-webkit-mask-position")
	repeats := listLonghand("mask-repeat", "-webkit-mask-repeat")
	modeList := listLonghand("mask-mode")
	compList := listLonghand("mask-composite")
	for i := range layers {
		if sizes != nil {
			layers[i].Size = webMaskCleanSize(webLayerListValue(sizes, i))
		}
		if positions != nil {
			layers[i].Position = webLayerListValue(positions, i)
		}
		if repeats != nil {
			layers[i].Repeat = webLayerListValue(repeats, i)
		}
		if modeList != nil {
			switch strings.ToLower(strings.TrimSpace(webLayerListValue(modeList, i))) {
			case "luminance":
				modes[i] = "luminance"
			case "alpha":
				modes[i] = "alpha"
			}
		}
		if compList != nil {
			comps[i] = webMaskCompositeValue(webLayerListValue(compList, i))
		}
		layers[i].Size = webMaskCleanSize(layers[i].Size)
	}
	st.MaskLayerCount = len(layers)
	for i := range layers {
		st.MaskLayers[i] = layers[i]
		st.MaskModes[i] = modes[i]
		st.MaskComposites[i] = comps[i]
	}
	st.MaskLayer = layers[0]
	st.MaskMode = modes[0]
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

// webFloatMask returns the mask stack of a layer's element, if any.
func webFloatMask(doc *webDocument, f *webFloat) (webMaskSpec, bool) {
	var spec webMaskSpec
	if doc == nil || f == nil {
		return spec, false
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
		return spec, false
	}
	add := func(layer webBackgroundLayerStyle, mode string, comp int) {
		if spec.count >= webMaxMaskLayers {
			return
		}
		if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
			return
		}
		if mode == "" {
			mode = "alpha"
		}
		spec.layers[spec.count] = layer
		spec.modes[spec.count] = mode
		spec.composites[spec.count] = comp
		spec.count++
	}
	if st.MaskLayerCount > 0 {
		for i := 0; i < st.MaskLayerCount && i < webMaxMaskLayers; i++ {
			add(st.MaskLayers[i], st.MaskModes[i], st.MaskComposites[i])
		}
	} else {
		add(st.MaskLayer, st.MaskMode, webMaskCompositeAdd)
	}
	if spec.count == 0 {
		return spec, false
	}
	return spec, true
}

// webMaskSampler is one mask layer resolved for a surface: its picture or
// gradient, the tile rectangle and a cached linear gradient evaluation.
type webMaskSampler struct {
	layer     webBackgroundLayerStyle
	lum       bool
	composite int
	src       *image.NRGBA
	sw, sh    int
	layerRect sdl.Rect
	repX      webRepeatMode
	repY      webRepeatMode
	lin       webGradient
	linUX     float64
	linUY     float64
	linLen    float64
	linReady  bool
	col       []float64
	row       []float64
	pxScale   float64
}

func (s *webMaskSampler) factor(c sdl.Color) float64 {
	f := float64(c.A) / 255
	if s.lum {
		f *= (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
	}
	return f
}

// factorAt samples this mask layer at surface point (x, y), in texture
// coordinates. Points outside the mask clip (the element's border box) are
// zero; points outside a no-repeat tile too.
func (s *webMaskSampler) factorAt(x, y, boxX, boxY, boxW, boxH int32) float64 {
	if x < boxX || x >= boxX+boxW || y < boxY || y >= boxY+boxH {
		return 0
	}
	if s.col != nil {
		return s.col[x-boxX]
	}
	if s.row != nil {
		return s.row[y-boxY]
	}
	lx, ly := int64(s.layerRect.X), int64(s.layerRect.Y)
	lw, lh := int64(s.layerRect.W), int64(s.layerRect.H)
	fw, fh := float64(lw), float64(lh)
	dx := int64(x) - lx
	dy := int64(y) - ly
	if s.repX == webRepeatNone {
		if dx < 0 || dx >= lw {
			return 0
		}
	} else {
		dx = webMaskMod(dx, lw)
	}
	if s.repY == webRepeatNone {
		if dy < 0 || dy >= lh {
			return 0
		}
	} else {
		dy = webMaskMod(dy, lh)
	}
	if s.layer.HasGradient && s.layer.Gradient != nil {
		if s.linReady {
			t := ((float64(dx)-fw/2)*s.linUX+(float64(dy)-fh/2)*s.linUY)/s.linLen + 0.5
			return s.factor(webGradColorIn(s.lin, t, math.Inf(-1), math.Inf(1)))
		}
		return s.factor(webMaskGradientSample(*s.layer.Gradient, float64(dx), float64(dy), fw, fh, s.scale()))
	}
	if s.src != nil && s.sw > 0 && s.sh > 0 {
		sx := int(float64(dx) / fw * float64(s.sw))
		if sx >= s.sw {
			sx = s.sw - 1
		}
		if sx < 0 {
			sx = 0
		}
		sy := int(float64(dy) / fh * float64(s.sh))
		if sy >= s.sh {
			sy = s.sh - 1
		}
		if sy < 0 {
			sy = 0
		}
		c := s.src.NRGBAAt(sx, sy)
		f := float64(c.A) / 255
		if s.lum {
			f *= (0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)) / 255
		}
		return f
	}
	return 1
}

// scale is the CSS-pixel scale a gradient with px stops needs; the sampler
// stores it beside the layer so factorAt needs no extra parameter.
func (s *webMaskSampler) scale() float64 {
	if s.pxScale <= 0 || math.IsNaN(s.pxScale) || math.IsInf(s.pxScale, 0) {
		return 1
	}
	return s.pxScale
}

// webMaskCombine applies one mask-composite operator between the accumulated
// mask (destination, fd) and the next layer (source, fs).
func webMaskCombine(composite int, fd, fs float64) float64 {
	switch composite {
	case webMaskCompositeSubtract:
		return fs * (1 - fd)
	case webMaskCompositeIntersect:
		return fs * fd
	case webMaskCompositeExclude:
		return fs*(1-fd) + fd*(1-fs)
	default: // add: source over destination
		return fs + fd*(1-fs)
	}
}

// webFloatMaskApply applies a layer's full mask stack to a rendered surface.
// The surface's element box sits at (boxX, boxY) with size boxW×boxH inside
// the texture; pixels outside the box are masked away, as mask-clip:
// border-box does.
// webApplyMaskToTextureScaled is webApplyMaskToTexture for a caller that has
// the CSS-to-layout scale but no layout, such as an icon box (webpage_icons.go).
func webApplyMaskToTextureScaled(r *sdl.Renderer, tex *sdl.Texture, tw, th, boxX, boxY, boxW, boxH int32, doc *webDocument, scale float64, spec webMaskSpec) {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	webApplyMaskToTexture(r, tex, tw, th, boxX, boxY, boxW, boxH, doc, &webLayout{BaseSize: scale * 16}, spec)
}

func webApplyMaskToTexture(r *sdl.Renderer, tex *sdl.Texture, tw, th, boxX, boxY, boxW, boxH int32, doc *webDocument, layout *webLayout, spec webMaskSpec) {
	if r == nil || tex == nil || tw <= 0 || th <= 0 || boxW <= 0 || boxH <= 0 || spec.count <= 0 {
		return
	}
	scale := webCssPixelScale(layout)
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	box := sdl.Rect{X: boxX, Y: boxY, W: boxW, H: boxH}
	samplers := make([]webMaskSampler, 0, spec.count)
	for i := 0; i < spec.count && i < webMaxMaskLayers; i++ {
		layer := spec.layers[i]
		if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
			continue
		}
		s := webMaskSampler{
			layer:     layer,
			lum:       spec.modes[i] == "luminance",
			composite: spec.composites[i],
			pxScale:   scale,
		}
		if layer.Image != "" && !layer.HasGradient {
			s.src = webMaskImageSource(doc, layer.Image)
			if s.src == nil {
				// A mask image that has not arrived (or failed to decode)
				// leaves its layer neutral rather than making the element
				// vanish.
				continue
			}
		}
		s.layerRect = webMaskLayerRect(box, layer, doc, scale, s.src)
		if s.layerRect.W <= 0 || s.layerRect.H <= 0 {
			continue
		}
		s.repX, s.repY = webBackgroundRepeatModes(layer.Repeat)
		if s.src != nil {
			s.sw, s.sh = s.src.Bounds().Dx(), s.src.Bounds().Dy()
		}
		// Resolve an axis-aligned linear gradient once into a column or row
		// table: the usual fade mask varies along only one axis.
		if layer.HasGradient && layer.Gradient != nil && !layer.Gradient.Conic && !layer.Gradient.Radial {
			g := *layer.Gradient
			fw, fh := float64(s.layerRect.W), float64(s.layerRect.H)
			s.linUX, s.linUY = webGradDirection(g, fw, fh)
			s.linLen = math.Abs(fw*s.linUX) + math.Abs(fh*s.linUY)
			if s.linLen > 0 {
				pxLen := s.linLen / scale
				if pxLen <= 0 {
					pxLen = 1
				}
				s.lin = webGradientResolve(g, pxLen)
				s.linReady = true
				if !s.lin.Angled {
					if s.lin.Vertical {
						s.row = make([]float64, max(boxH, 0))
						for yi := int32(0); yi < boxH; yi++ {
							dy := int64(boxY+yi) - int64(s.layerRect.Y)
							ok := true
							if s.repY == webRepeatNone {
								if dy < 0 || dy >= int64(s.layerRect.H) {
									ok = false
								}
							} else {
								dy = webMaskMod(dy, int64(s.layerRect.H))
							}
							if ok {
								t := ((float64(dy)-fh/2)*s.linUY)/s.linLen + 0.5
								s.row[yi] = s.factor(webGradColorIn(s.lin, t, math.Inf(-1), math.Inf(1)))
							}
						}
						s.col = nil
					} else {
						s.col = make([]float64, max(boxW, 0))
						for xi := int32(0); xi < boxW; xi++ {
							dx := int64(boxX+xi) - int64(s.layerRect.X)
							ok := true
							if s.repX == webRepeatNone {
								if dx < 0 || dx >= int64(s.layerRect.W) {
									ok = false
								}
							} else {
								dx = webMaskMod(dx, int64(s.layerRect.W))
							}
							if ok {
								t := ((float64(dx)-fw/2)*s.linUX)/s.linLen + 0.5
								s.col[xi] = s.factor(webGradColorIn(s.lin, t, math.Inf(-1), math.Inf(1)))
							}
						}
					}
				}
			}
		}
		samplers = append(samplers, s)
	}
	if len(samplers) == 0 {
		return
	}
	buf := make([]byte, int(tw)*int(th)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: tw, H: th}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(tw*4)); err != nil {
		return
	}
	single := len(samplers) == 1
	for y := int32(0); y < th; y++ {
		for x := int32(0); x < tw; x++ {
			idx := (int(y)*int(tw) + int(x)) * 4
			factor := 0.0
			if x >= boxX && x < boxX+boxW && y >= boxY && y < boxY+boxH {
				// Mask layers composite bottom-up: the last layer is the base,
				// then each layer above it combines with what lies below it
				// using that layer's mask-composite operator (source is the
				// current layer, destination is the accumulated stack below).
				factor = samplers[len(samplers)-1].factorAt(x, y, boxX, boxY, boxW, boxH)
				if !single {
					for si := len(samplers) - 2; si >= 0; si-- {
						fs := samplers[si].factorAt(x, y, boxX, boxY, boxW, boxH)
						factor = webMaskCombine(samplers[si].composite, factor, fs)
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
