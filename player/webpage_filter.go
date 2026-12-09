package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

var cssFilterFuncRe = regexp.MustCompile(`([a-zA-Z-]+)\s*\(([^)]*)\)`)

// webApplyFilterToTexture applies a CSS `filter` value to an already-painted
// render target by reading its pixels, filtering them and writing them back.
// `none` or an empty value leaves the target untouched.
func webApplyFilterToTexture(r *sdl.Renderer, tex *sdl.Texture, w, h int32, filter string) {
	filter = strings.TrimSpace(filter)
	if filter == "" || strings.EqualFold(filter, "none") || w <= 0 || h <= 0 {
		return
	}
	buf := make([]byte, int(w)*int(h)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: w, H: h}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&buf[0]), int(w*4)); err != nil {
		return
	}
	webApplyCSSFilter(buf, w, h, filter)
	_ = tex.Update(nil, unsafe.Pointer(&buf[0]), int(w*4))
}

// webApplyCSSFilter applies one or more CSS filter functions to an ARGB8888
// pixel buffer in place. Functions are applied left to right, as CSS does.
func webApplyCSSFilter(buf []byte, w, h int32, filter string) {
	matches := cssFilterFuncRe.FindAllStringSubmatch(filter, -1)
	if len(matches) == 0 {
		return
	}
	for _, m := range matches {
		name := strings.ToLower(strings.TrimSpace(m[1]))
		args := strings.TrimSpace(m[2])
		switch name {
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
			radius := webFilterLength(args)
			if radius > 0 {
				webFilterBlur(buf, w, h, radius)
			}
		case "drop-shadow":
			// Drop shadows are not composited in this pass.
		}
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
				if xx < 0 {
					xx = 0
				}
				if xx >= int(w) {
					xx = int(w) - 1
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
				if yy < 0 {
					yy = 0
				}
				if yy >= int(h) {
					yy = int(h) - 1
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
func webApplyBackdropFilter(r *sdl.Renderer, rect sdl.Rect, filter string) {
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
	webApplyCSSFilter(buf, rect.W, rect.H, filter)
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
