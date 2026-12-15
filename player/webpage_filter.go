package main

import (
	"math"
	"strconv"
	"strings"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// webFilterCall is one function of a CSS `filter` list: its lower-cased name
// and its argument text.
type webFilterCall struct {
	name string
	args string
}

// webFilterCalls parses a CSS `filter` value into its functions. Parentheses
// are balanced, so a colour written inside drop-shadow() — rgb(0 0 0 / .35) —
// stays part of that function's arguments instead of ending them early.
func webFilterCalls(filter string) []webFilterCall {
	var out []webFilterCall
	i := 0
	for i < len(filter) {
		c := filter[i]
		if !webFilterNameByte(c) {
			i++
			continue
		}
		start := i
		for i < len(filter) && webFilterNameByte(filter[i]) {
			i++
		}
		name := strings.ToLower(filter[start:i])
		for i < len(filter) && (filter[i] == ' ' || filter[i] == '\t' || filter[i] == '\n' || filter[i] == '\r' || filter[i] == '\f') {
			i++
		}
		if i >= len(filter) || filter[i] != '(' {
			continue
		}
		depth := 0
		argStart := i + 1
		for ; i < len(filter); i++ {
			switch filter[i] {
			case '(':
				depth++
			case ')':
				depth--
			}
			if depth == 0 {
				break
			}
		}
		if depth != 0 {
			break // unbalanced: nothing more to read
		}
		out = append(out, webFilterCall{name: name, args: strings.TrimSpace(filter[argStart:i])})
		i++
	}
	return out
}

func webFilterNameByte(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-'
}

// webDropShadowSpec is one parsed drop-shadow(): how far the shadow is moved,
// its blur radius and its colour.
type webDropShadowSpec struct {
	dx, dy, blur float64
	color        webRGBA
	hasColor     bool
}

// webFilterParseDropShadow reads the arguments of one drop-shadow():
// `[ <color>? && <length>{2,3} ]`, with the colour before or after the
// lengths. The blur radius is the third length, or zero when there are two.
func webFilterParseDropShadow(args string) (webDropShadowSpec, bool) {
	sh := webDropShadowSpec{color: webRGBA{r: 0, g: 0, b: 0, a: 1}}
	var lengths []float64
	for _, field := range webCSSSpaceFields(args) {
		lower := strings.ToLower(field)
		if c, ok := webCSSColor(lower, 0); ok {
			sh.color = c
			sh.hasColor = true
			continue
		}
		if v, ok := webFilterLengthValue(lower); ok {
			lengths = append(lengths, v)
		}
	}
	if len(lengths) < 2 {
		return sh, false
	}
	sh.dx, sh.dy = lengths[0], lengths[1]
	if len(lengths) >= 3 && lengths[2] > 0 {
		sh.blur = lengths[2]
	}
	return sh, true
}

// webFilterLengthValue reads a length inside a filter function: a pixel value
// or a plain number.
func webFilterLengthValue(s string) (float64, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, false
	}
	if strings.HasSuffix(s, "px") {
		s = strings.TrimSuffix(s, "px")
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0, false
	}
	return v, true
}

// webFilterShadowExtent is the room, in pixels, a filter's drop-shadow() needs
// past the element's own box on each side: {left, top, right, bottom}. The
// shadow is the element's own silhouette moved by the offset and spread by the
// blur (the blur radius is two standard deviations, and the kernel reaches one
// radius), so it can land at most that far past the box.
func webFilterShadowExtent(filter string, scale float64) (left, top, right, bottom int32) {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	for _, call := range webFilterCalls(filter) {
		if call.name != "drop-shadow" {
			continue
		}
		sh, ok := webFilterParseDropShadow(call.args)
		if !ok {
			continue
		}
		// Filter lengths are CSS px, drawn at the page's pixel scale.
		spread := int32(math.Ceil(sh.blur*scale)) + 1
		dx, dy := int32(math.Round(sh.dx*scale)), int32(math.Round(sh.dy*scale))
		if l := spread - dx; l > left {
			left = l
		}
		if r := spread + dx; r > right {
			right = r
		}
		if t := spread - dy; t > top {
			top = t
		}
		if b := spread + dy; b > bottom {
			bottom = b
		}
	}
	return left, top, right, bottom
}

// webFilterDropShadowMargin is the room a w×h surface takes on each side so a
// filter's drop-shadow() is painted whole instead of cut at the box's edge.
// Margins are shrunk together when the grown surface would pass the renderer's
// texture limit.
func webFilterDropShadowMargin(filter string, w, h int32, scale float64) (ml, mt, mr, mb int32) {
	ml, mt, mr, mb = webFilterShadowExtent(filter, scale)
	if ml == 0 && mt == 0 && mr == 0 && mb == 0 {
		return 0, 0, 0, 0
	}
	if room := float64(webMaxTransformTexPx) - float64(w); room < float64(ml+mr) {
		if room <= 0 {
			ml, mr = 0, 0
		} else if total := float64(ml + mr); total > 0 {
			k := room / total
			ml, mr = int32(math.Floor(float64(ml)*k)), int32(math.Floor(float64(mr)*k))
		}
	}
	if room := float64(webMaxTransformTexPx) - float64(h); room < float64(mt+mb) {
		if room <= 0 {
			mt, mb = 0, 0
		} else if total := float64(mt + mb); total > 0 {
			k := room / total
			mt, mb = int32(math.Floor(float64(mt)*k)), int32(math.Floor(float64(mb)*k))
		}
	}
	return ml, mt, mr, mb
}

// webApplyFilterToTexture applies a CSS `filter` value to an already-painted
// render target by reading its pixels, filtering them and writing them back.
// `none` or an empty value leaves the target untouched. current is the
// element's text colour, which a drop-shadow() with no colour of its own takes.
func webApplyFilterToTexture(r *sdl.Renderer, tex *sdl.Texture, w, h int32, filter string, current sdl.Color, scale float64, doc *webDocument) {
	filter = strings.TrimSpace(filter)
	if filter == "" || strings.EqualFold(filter, "none") || w <= 0 || h <= 0 {
		return
	}
	buf := make([]byte, int(w)*int(h)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: w, H: h}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(w*4)); err != nil {
		return
	}
	webApplyCSSFilterColorDoc(buf, w, h, filter, current, scale, doc)
	_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(w*4))
}

// webApplyCSSFilter applies one or more CSS filter functions to an ARGB8888
// pixel buffer in place. Functions are applied left to right, as CSS does.
func webApplyCSSFilter(buf []byte, w, h int32, filter string) {
	webApplyCSSFilterColor(buf, w, h, filter, sdl.Color{R: 0, G: 0, B: 0, A: 255}, 1)
}

// webApplyCSSFilterColor is webApplyCSSFilter with the element's text colour
// for a drop-shadow() that names none, and the page's CSS px scale (the
// factor a CSS length is drawn with, as webCssPixelScale gives it).
func webApplyCSSFilterColor(buf []byte, w, h int32, filter string, current sdl.Color, scale float64) {
	webApplyCSSFilterColorDoc(buf, w, h, filter, current, scale, nil)
}

// webApplyCSSFilterColorDoc is webApplyCSSFilterColor with the page document,
// so a filter: url(#id) entry can resolve an inline SVG <filter>.
func webApplyCSSFilterColorDoc(buf []byte, w, h int32, filter string, current sdl.Color, scale float64, doc *webDocument) {
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	for _, call := range webFilterCalls(filter) {
		name, args := call.name, call.args
		switch name {
		case "url":
			if doc == nil {
				continue
			}
			id := strings.Trim(strings.TrimSpace(args), `"'`)
			if hash := strings.LastIndexByte(id, '#'); hash >= 0 {
				id = id[hash+1:]
			}
			if f := webDocumentSVGFilter(doc, strings.TrimSpace(id)); f != nil {
				webApplySVGFilterToBuffer(f, buf, w, h, scale)
			}
		case "grayscale":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				lum := 0.2126*r + 0.7152*g + 0.0722*b
				return lum*amt + r*(1-amt), lum*amt + g*(1-amt), lum*amt + b*(1-amt)
			})
		case "sepia":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				tr := 0.393*r + 0.769*g + 0.189*b
				tg := 0.349*r + 0.686*g + 0.168*b
				tb := 0.272*r + 0.534*g + 0.131*b
				return r*(1-amt) + tr*amt, g*(1-amt) + tg*amt, b*(1-amt) + tb*amt
			})
		case "saturate":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				lum := 0.2126*r + 0.7152*g + 0.0722*b
				return lum + (r-lum)*amt, lum + (g-lum)*amt, lum + (b-lum)*amt
			})
		case "hue-rotate":
			deg := webFilterAngle(args)
			rad := deg * math.Pi / 180
			cos, sin := math.Cos(rad), math.Sin(rad)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				rr := (0.213+0.787*cos-0.213*sin)*r + (0.715-0.715*cos-0.715*sin)*g + (0.072-0.072*cos+0.928*sin)*b
				gg := (0.213-0.213*cos+0.143*sin)*r + (0.715+0.285*cos+0.140*sin)*g + (0.072-0.072*cos-0.283*sin)*b
				bb := (0.213-0.213*cos-0.787*sin)*r + (0.715-0.715*cos+0.715*sin)*g + (0.072+0.928*cos+0.072*sin)*b
				return rr, gg, bb
			})
		case "invert":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				return r*(1-amt) + (1-r)*amt, g*(1-amt) + (1-g)*amt, b*(1-amt) + (1-b)*amt
			})
		case "brightness":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				return r * amt, g * amt, b * amt
			})
		case "contrast":
			amt := webFilterAmount(args, 1)
			webFilterColorMatrix(buf, func(r, g, b float64) (float64, float64, float64) {
				return (r-0.5)*amt + 0.5, (g-0.5)*amt + 0.5, (b-0.5)*amt + 0.5
			})
		case "opacity":
			amt := webFilterAmount(args, 1)
			for i := 0; i+3 < len(buf); i += 4 {
				a := float64(buf[i+3]) / 255
				buf[i+3] = webClampChannel(a * amt)
			}
		case "blur":
			radius := webFilterLength(args) * scale
			if radius > 0 {
				webFilterBlur(buf, w, h, radius)
			}
		case "drop-shadow":
			sh, ok := webFilterParseDropShadow(args)
			if !ok {
				continue
			}
			sh.dx *= scale
			sh.dy *= scale
			sh.blur *= scale
			if !sh.hasColor {
				sh.color = webRGBA{
					r: float64(current.R) / 255, g: float64(current.G) / 255,
					b: float64(current.B) / 255, a: float64(current.A) / 255,
				}
			}
			webFilterDropShadow(buf, w, h, sh)
		}
	}
}

// webFilterDropShadow composites a drop-shadow of the buffer's own silhouette
// under its content, in place, as CSS defines it: the shadow is the source's
// alpha mask in the shadow colour, moved by the offsets, softened by a Gaussian
// of the blur radius (σ = blur/2), and the source paints over it. Both buffers
// are premultiplied ARGB, so the softened edge has no dark fringe.
func webFilterDropShadow(buf []byte, w, h int32, sh webDropShadowSpec) {
	if w <= 0 || h <= 0 || len(buf) < int(w)*int(h)*4 {
		return
	}
	clamp := func(v float64) float64 {
		if v < 0 {
			return 0
		}
		if v > 1 {
			return 1
		}
		return v
	}
	ca := clamp(sh.color.a)
	cr := clamp(sh.color.r) * ca
	cg := clamp(sh.color.g) * ca
	cb := clamp(sh.color.b) * ca
	dx, dy := int(math.Round(sh.dx)), int(math.Round(sh.dy))
	shadow := make([]byte, len(buf))
	for y := int32(0); y < h; y++ {
		ty := int(y) + dy
		if ty < 0 || ty >= int(h) {
			continue
		}
		for x := int32(0); x < w; x++ {
			tx := int(x) + dx
			if tx < 0 || tx >= int(w) {
				continue
			}
			src := (int(y)*int(w) + int(x)) * 4
			a := float64(buf[src+3]) / 255
			if a <= 0 {
				continue
			}
			dst := (ty*int(w) + tx) * 4
			shadow[dst] = webClampChannel(cb * a)
			shadow[dst+1] = webClampChannel(cg * a)
			shadow[dst+2] = webClampChannel(cr * a)
			shadow[dst+3] = webClampChannel(ca * a)
		}
	}
	if sh.blur > 0 {
		webFilterBlurTransparent(shadow, w, h, sh.blur)
	}
	// Source over shadow, both premultiplied.
	for i := 0; i+3 < len(buf); i += 4 {
		sha := float64(shadow[i+3]) / 255
		if sha <= 0 {
			continue
		}
		sa := float64(buf[i+3]) / 255
		inv := 1 - sa
		buf[i] = webClampChannel(float64(buf[i])/255 + float64(shadow[i])/255*inv)
		buf[i+1] = webClampChannel(float64(buf[i+1])/255 + float64(shadow[i+1])/255*inv)
		buf[i+2] = webClampChannel(float64(buf[i+2])/255 + float64(shadow[i+2])/255*inv)
		buf[i+3] = webClampChannel(sa + sha*inv)
	}
}

func webFilterAmount(s string, def float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	if strings.HasSuffix(s, "%") {
		v, err := strconv.ParseFloat(strings.TrimSuffix(s, "%"), 64)
		if err == nil {
			return v / 100
		}
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return def
	}
	return v
}

func webFilterAngle(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	if strings.HasSuffix(s, "deg") {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(s, "deg"), 64)
		return v
	}
	if strings.HasSuffix(s, "rad") {
		v, _ := strconv.ParseFloat(strings.TrimSuffix(s, "rad"), 64)
		return v * 180 / math.Pi
	}
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func webFilterLength(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	s = strings.TrimSuffix(s, "px")
	v, _ := strconv.ParseFloat(s, 64)
	return v
}

func webFilterColorMatrix(buf []byte, fn func(float64, float64, float64) (float64, float64, float64)) {
	for i := 0; i+3 < len(buf); i += 4 {
		r := float64(buf[i+2]) / 255
		g := float64(buf[i+1]) / 255
		b := float64(buf[i]) / 255
		nr, ng, nb := fn(r, g, b)
		buf[i+2] = webClampChannel(nr)
		buf[i+1] = webClampChannel(ng)
		buf[i] = webClampChannel(nb)
	}
}

func webFilterBlur(buf []byte, w, h int32, radius float64) {
	webFilterBlurEdges(buf, w, h, radius, false)
}

// webFilterBlurTransparent is a Gaussian blur that treats the area outside the
// buffer as empty instead of repeating the edge pixels, which is what a shadow
// or a blurred surface's own edges need.
func webFilterBlurTransparent(buf []byte, w, h int32, radius float64) {
	webFilterBlurEdges(buf, w, h, radius, true)
}

func webFilterBlurEdges(buf []byte, w, h int32, radius float64, zero bool) {
	rad := int(math.Ceil(radius))
	if rad < 1 {
		return
	}
	size := rad*2 + 1
	weights := make([]float64, size)
	sigma := radius / 2
	if sigma < 0.5 {
		sigma = 0.5
	}
	var sum float64
	for i := 0; i < size; i++ {
		x := float64(i - rad)
		weights[i] = math.Exp(-(x * x) / (2 * sigma * sigma))
		sum += weights[i]
	}
	for i := range weights {
		weights[i] /= sum
	}
	// Horizontal pass.
	tmp := make([]byte, len(buf))
	for y := int32(0); y < h; y++ {
		for x := int32(0); x < w; x++ {
			var r, g, b, a float64
			for k := 0; k < size; k++ {
				xx := int(x) + k - rad
				if xx < 0 || xx >= int(w) {
					if zero {
						continue
					}
					if xx < 0 {
						xx = 0
					} else {
						xx = int(w) - 1
					}
				}
				idx := (int(y)*int(w) + xx) * 4
				wt := weights[k]
				b += float64(buf[idx]) * wt
				g += float64(buf[idx+1]) * wt
				r += float64(buf[idx+2]) * wt
				a += float64(buf[idx+3]) * wt
			}
			idx := (int(y)*int(w) + int(x)) * 4
			tmp[idx] = webClampChannel(b / 255)
			tmp[idx+1] = webClampChannel(g / 255)
			tmp[idx+2] = webClampChannel(r / 255)
			tmp[idx+3] = webClampChannel(a / 255)
		}
	}
	// Vertical pass.
	for x := int32(0); x < w; x++ {
		for y := int32(0); y < h; y++ {
			var r, g, b, a float64
			for k := 0; k < size; k++ {
				yy := int(y) + k - rad
				if yy < 0 || yy >= int(h) {
					if zero {
						continue
					}
					if yy < 0 {
						yy = 0
					} else {
						yy = int(h) - 1
					}
				}
				idx := (yy*int(w) + int(x)) * 4
				wt := weights[k]
				b += float64(tmp[idx]) * wt
				g += float64(tmp[idx+1]) * wt
				r += float64(tmp[idx+2]) * wt
				a += float64(tmp[idx+3]) * wt
			}
			idx := (int(y)*int(w) + int(x)) * 4
			buf[idx] = webClampChannel(b / 255)
			buf[idx+1] = webClampChannel(g / 255)
			buf[idx+2] = webClampChannel(r / 255)
			buf[idx+3] = webClampChannel(a / 255)
		}
	}
}

// webApplyBackdropFilter filters the pixels of the current render target inside
// rect with a CSS backdrop-filter value and writes them back, so the element
// that paints afterwards sees the filtered backdrop. `none` or an empty value
// leaves the target untouched.
func webApplyBackdropFilter(r *sdl.Renderer, rect sdl.Rect, filter string, scale float64) {
	filter = strings.TrimSpace(filter)
	if filter == "" || strings.EqualFold(filter, "none") || rect.W <= 0 || rect.H <= 0 {
		return
	}
	// Respect the current clip, so a filtered backdrop never leaks past an
	// ancestor that clips.
	if r.IsClipEnabled() {
		clip := r.GetClipRect()
		x0 := max(rect.X, clip.X)
		y0 := max(rect.Y, clip.Y)
		x1 := min(rect.X+rect.W, clip.X+clip.W)
		y1 := min(rect.Y+rect.H, clip.Y+clip.H)
		if x1 <= x0 || y1 <= y0 {
			return
		}
		rect = sdl.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
	}
	buf := make([]byte, int(rect.W)*int(rect.H)*4)
	if err := r.ReadPixels(&rect, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(rect.W*4)); err != nil {
		return
	}
	webApplyCSSFilterColor(buf, rect.W, rect.H, filter, sdl.Color{R: 0, G: 0, B: 0, A: 255}, scale)
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_STREAMING, rect.W, rect.H)
	if err != nil || tex == nil {
		return
	}
	defer tex.Destroy()
	if err := tex.Update(nil, unsafe.Pointer(&buf[0]), int(rect.W*4)); err != nil {
		return
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	_ = r.Copy(tex, nil, &rect)
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
}
