package main

// webpage_svg_filter.go — SVG filter effects: SVG <filter> elements referenced
// by the SVG filter attribute/CSS property, and by CSS filter: url(#id) on
// HTML elements. The filter engine works on premultiplied RGBA images.
//
// Supported primitives: feGaussianBlur, feOffset, feDropShadow, feFlood,
// feColorMatrix, feComposite, feBlend and feMerge. Filter regions and
// primitiveUnits="objectBoundingBox" are not modelled (see CSS_SUPPORT.md).

import (
	"image"
	"math"
	"strings"
)

// webSVGFilterImage is one premultiplied RGBA image a filter primitive reads
// or writes, the same pixel layout as webSVGCanvas.img.
type webSVGFilterImage struct {
	w, h int
	pix  []uint8
}

func webSVGFilterNew(w, h int) *webSVGFilterImage {
	if w < 0 {
		w = 0
	}
	if h < 0 {
		h = 0
	}
	return &webSVGFilterImage{w: w, h: h, pix: make([]uint8, w*h*4)}
}

func (im *webSVGFilterImage) clone() *webSVGFilterImage {
	if im == nil {
		return nil
	}
	out := &webSVGFilterImage{w: im.w, h: im.h, pix: make([]uint8, len(im.pix))}
	copy(out.pix, im.pix)
	return out
}

func webSVGFilterClamp(v float64) float64 {
	if v < 0 {
		return 0
	}
	if v > 1 {
		return 1
	}
	return v
}

// webSVGFilterRefs returns the fragment ids named by url(#id) references in a
// filter property value, in order.
func webSVGFilterRefs(value string) []string {
	var out []string
	for i := 0; i < len(value); {
		j := webIndexFold(value[i:], "url(")
		if j < 0 {
			break
		}
		start := i + j + 4
		end := strings.IndexByte(value[start:], ')')
		if end < 0 {
			break
		}
		ref := strings.Trim(strings.TrimSpace(value[start:start+end]), `"'`)
		if hash := strings.LastIndexByte(ref, '#'); hash >= 0 {
			ref = ref[hash+1:]
		}
		ref = strings.TrimSpace(ref)
		if ref != "" {
			out = append(out, ref)
		}
		i = start + end + 1
	}
	return out
}

// filterNodes resolves the usable <filter> definitions a node's filter
// property names. Object-bounding-box primitive units are not modelled yet.
func (r *webSVGRenderer) filterNodes(doc *webSVGDoc, value string) []*webSVGNode {
	var out []*webSVGNode
	for _, id := range webSVGFilterRefs(value) {
		n := r.lookup(doc, id)
		if n == nil || n.name != "filter" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(n.attrs["primitiveunits"]), "objectBoundingBox") {
			continue
		}
		out = append(out, n)
	}
	return out
}

// renderFilteredContent paints a node into a temporary canvas, runs its SVG
// filters over that picture, then composites the result through the element's
// mask and clip path, as SVG applies filters before masking and clipping.
func (r *webSVGRenderer) renderFilteredContent(n *webSVGNode, st webSVGState, m webSVGMatrix, depth int, filters []*webSVGNode, mask []uint8, hasMask bool) {
	cw, ch := r.canvas.w, r.canvas.h
	if cw <= 0 || ch <= 0 || len(filters) == 0 {
		if hasMask {
			r.renderMaskedContent(n, st, m, depth, mask)
		} else {
			r.renderContent(n, st, m, depth)
		}
		return
	}
	tmp := &webSVGCanvas{w: cw, h: ch, img: image.NewRGBA(image.Rect(0, 0, cw, ch)), cov: make([]float32, cw+1)}
	prev := r.canvas
	r.canvas = tmp
	r.renderContent(n, st, m, depth)
	r.canvas = prev
	img := &webSVGFilterImage{w: cw, h: ch, pix: append([]uint8(nil), tmp.img.Pix...)}
	scale := m.scale()
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	budget := r.budget
	for _, f := range filters {
		img = webSVGFilterRunNode(f, img, scale, &budget)
		if img == nil {
			return
		}
	}
	r.budget = budget
	if img.w != cw || img.h != ch || len(img.pix) != cw*ch*4 {
		return
	}
	dst := prev.img.Pix
	src := img.pix
	clip := r.clip
	for y := 0; y < ch; y++ {
		row := y * cw
		for x := 0; x < cw; x++ {
			i := (row + x) * 4
			factor := 1.0
			if hasMask && len(mask) == cw*ch {
				factor *= float64(mask[row+x]) / 255
			}
			if clip != nil && len(clip) == cw*ch {
				factor *= float64(clip[row+x]) / 255
			}
			if factor <= 0 || src[i+3] == 0 {
				continue
			}
			sa := float64(src[i+3]) * factor / 255
			keep := 1 - sa
			dst[i] = webSVGByte(float64(src[i])*factor + float64(dst[i])*keep)
			dst[i+1] = webSVGByte(float64(src[i+1])*factor + float64(dst[i+1])*keep)
			dst[i+2] = webSVGByte(float64(src[i+2])*factor + float64(dst[i+2])*keep)
			dst[i+3] = webSVGByte(float64(src[i+3])*factor + float64(dst[i+3])*keep)
		}
	}
}

// webApplySVGFilterToBuffer applies one <filter> to a CSS compositor pixel
// buffer (premultiplied ARGB8888, as SDL stores it).
func webApplySVGFilterToBuffer(f *webSVGNode, buf []byte, w, h int32, scale float64) {
	if f == nil || w <= 0 || h <= 0 || len(buf) < int(w)*int(h)*4 {
		return
	}
	n := int(w) * int(h)
	img := &webSVGFilterImage{w: int(w), h: int(h), pix: make([]uint8, n*4)}
	for i := 0; i < n; i++ {
		b := i * 4
		img.pix[b] = buf[b+2]
		img.pix[b+1] = buf[b+1]
		img.pix[b+2] = buf[b]
		img.pix[b+3] = buf[b+3]
	}
	budget := 1 << 20
	out := webSVGFilterRunNode(f, img, scale, &budget)
	if out == nil || out.w != int(w) || out.h != int(h) || len(out.pix) != n*4 {
		return
	}
	for i := 0; i < n; i++ {
		b := i * 4
		buf[b] = out.pix[b+2]
		buf[b+1] = out.pix[b+1]
		buf[b+2] = out.pix[b]
		buf[b+3] = out.pix[b+3]
	}
}

// webDocumentSVGDefs returns the parsed inline-SVG definitions of a page,
// cached on the document. Filters and clip paths both search this list.
func webDocumentSVGDefs(doc *webDocument) []*webSVGDoc {
	if doc == nil {
		return nil
	}
	doc.svgFilterMu.Lock()
	defer doc.svgFilterMu.Unlock()
	if !doc.svgFilterParsed {
		doc.svgFilterParsed = true
		if len(doc.SVGDefs) > 0 {
			doc.svgFilterDocs = webSVGParseDefs(doc.SVGDefs)
		}
	}
	return doc.svgFilterDocs
}

// webDocumentSVGFilter finds a local inline-SVG <filter id=...> for a CSS
// filter: url(#id) on an HTML element. Parsed definitions are cached on the
// document.
func webDocumentSVGFilter(doc *webDocument, id string) *webSVGNode {
	if doc == nil || strings.TrimSpace(id) == "" {
		return nil
	}
	for _, d := range webDocumentSVGDefs(doc) {
		if n := d.ids[id]; n != nil && n.name == "filter" {
			return n
		}
	}
	return nil
}

func webSVGFilterNumber(s string) (float64, bool) {
	v := strings.TrimSpace(s)
	if v == "" {
		return 0, false
	}
	if f, ok := webSVGAttrLength(v, 16); ok {
		return f, true
	}
	return 0, false
}

func webSVGFilterNum(s string) float64 {
	v, _ := webSVGFilterNumber(s)
	return v
}

// webSVGFilterStdDeviation reads stdDeviation: one value applies to both axes,
// two values set x then y.
func webSVGFilterStdDeviation(s string) (sx, sy float64) {
	fields := strings.Fields(strings.ReplaceAll(s, ",", " "))
	if len(fields) == 0 {
		return 0, 0
	}
	if v, ok := webSVGFilterNumber(fields[0]); ok {
		sx, sy = math.Abs(v), math.Abs(v)
	}
	if len(fields) >= 2 {
		if v, ok := webSVGFilterNumber(fields[1]); ok {
			sy = math.Abs(v)
		}
	}
	return sx, sy
}

func webSVGFilterFloodColor(c *webSVGNode) (r, g, b, a float64) {
	r, g, b, a = 0, 0, 0, 1
	props := webSVGDeclared(c)
	if v := strings.TrimSpace(props["flood-color"]); v != "" {
		if strings.EqualFold(v, "transparent") {
			a = 0
		} else if col, ok := parseWebColor(v); ok {
			r = float64(col.R) / 255
			g = float64(col.G) / 255
			b = float64(col.B) / 255
			a = float64(col.A) / 255
		}
	}
	a *= webSVGOpacity(props["flood-opacity"], 1)
	return r, g, b, a
}

// --- Filter execution ------------------------------------------------------------------

type webSVGFilterState struct {
	source  *webSVGFilterImage
	alpha   *webSVGFilterImage
	results map[string]*webSVGFilterImage
	prev    *webSVGFilterImage
	scale   float64
}

func webSVGFilterSourceAlpha(im *webSVGFilterImage) *webSVGFilterImage {
	out := webSVGFilterNew(im.w, im.h)
	for i := 3; i < len(im.pix); i += 4 {
		out.pix[i] = im.pix[i]
	}
	return out
}

func (fc *webSVGFilterState) input(name string) *webSVGFilterImage {
	name = strings.TrimSpace(name)
	if name == "" {
		return fc.prev
	}
	switch strings.ToLower(name) {
	case "sourcegraphic":
		return fc.source
	case "sourcealpha":
		if fc.alpha == nil {
			fc.alpha = webSVGFilterSourceAlpha(fc.source)
		}
		return fc.alpha
	case "backgroundimage", "backgroundalpha", "fillpaint", "strokepaint":
		return webSVGFilterNew(fc.source.w, fc.source.h)
	}
	if im := fc.results[name]; im != nil {
		return im
	}
	return webSVGFilterNew(fc.source.w, fc.source.h)
}

// webSVGFilterRunNode runs one <filter> element's primitive chain over src.
func webSVGFilterRunNode(filter *webSVGNode, src *webSVGFilterImage, scale float64, budget *int) *webSVGFilterImage {
	if filter == nil || src == nil || len(src.pix) != src.w*src.h*4 {
		return src
	}
	if strings.EqualFold(strings.TrimSpace(filter.attrs["primitiveunits"]), "objectBoundingBox") {
		return src
	}
	fc := &webSVGFilterState{
		source:  src,
		results: map[string]*webSVGFilterImage{},
		prev:    src,
		scale:   scale,
	}
	if fc.scale <= 0 || math.IsNaN(fc.scale) || math.IsInf(fc.scale, 0) {
		fc.scale = 1
	}
	for _, c := range filter.children {
		if c == nil {
			continue
		}
		if budget != nil && *budget <= 0 {
			break
		}
		var out *webSVGFilterImage
		switch c.name {
		case "fegaussianblur":
			out = webSVGFilterPrimBlur(c, fc)
		case "feoffset":
			out = webSVGFilterPrimOffset(c, fc)
		case "feflood":
			out = webSVGFilterPrimFlood(c, fc)
		case "fedropshadow":
			out = webSVGFilterPrimDropShadow(c, fc)
		case "fecolormatrix":
			out = webSVGFilterPrimColorMatrix(c, fc)
		case "fecomposite":
			out = webSVGFilterPrimComposite(c, fc)
		case "feblend":
			out = webSVGFilterPrimBlend(c, fc)
		case "femergenode":
			// Handled as a child of <feMerge>.
			continue
		case "femerge":
			out = webSVGFilterPrimMerge(c, fc)
		default:
			// Unsupported primitives (feImage, feMorphology, feTurbulence …)
			// pass their input through so the rest of the chain still renders.
			out = fc.prev
		}
		if out == nil {
			out = fc.prev
		}
		fc.prev = out
		if res := strings.TrimSpace(c.attrs["result"]); res != "" {
			fc.results[res] = out
		}
		if budget != nil {
			*budget = *budget - 1
		}
	}
	return fc.prev
}

func webSVGFilterPrimBlur(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in := fc.input(c.attrs["in"])
	sx, sy := webSVGFilterStdDeviation(c.attrs["stddeviation"])
	return webSVGFilterBlur(in, sx*fc.scale, sy*fc.scale)
}

func webSVGFilterBlur(im *webSVGFilterImage, sx, sy float64) *webSVGFilterImage {
	if im == nil {
		return nil
	}
	if sx <= 0 && sy <= 0 {
		return im.clone()
	}
	cur := im
	if sx > 0 {
		cur = webSVGFilterBlurAxis(cur, sx, true)
	}
	if sy > 0 {
		cur = webSVGFilterBlurAxis(cur, sy, false)
	}
	return cur
}

// webSVGFilterBlurAxis applies a Gaussian blur with zero outside the image on
// one axis. sigma is in raster pixels.
func webSVGFilterBlurAxis(im *webSVGFilterImage, sigma float64, horizontal bool) *webSVGFilterImage {
	rad := int(math.Ceil(2 * sigma))
	if rad < 1 {
		return im.clone()
	}
	size := rad*2 + 1
	weights := make([]float64, size)
	var sum float64
	for i := 0; i < size; i++ {
		x := float64(i - rad)
		w := math.Exp(-(x * x) / (2 * sigma * sigma))
		weights[i] = w
		sum += w
	}
	for i := range weights {
		weights[i] /= sum
	}
	w, h := im.w, im.h
	out := webSVGFilterNew(w, h)
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			var r, g, b, a float64
			for k := 0; k < size; k++ {
				var sx, sy int
				if horizontal {
					sx, sy = x+k-rad, y
				} else {
					sx, sy = x, y+k-rad
				}
				if sx < 0 || sx >= w || sy < 0 || sy >= h {
					continue
				}
				idx := (sy*w + sx) * 4
				wt := weights[k]
				r += float64(im.pix[idx]) * wt
				g += float64(im.pix[idx+1]) * wt
				b += float64(im.pix[idx+2]) * wt
				a += float64(im.pix[idx+3]) * wt
			}
			idx := (y*w + x) * 4
			out.pix[idx] = webSVGByte(r)
			out.pix[idx+1] = webSVGByte(g)
			out.pix[idx+2] = webSVGByte(b)
			out.pix[idx+3] = webSVGByte(a)
		}
	}
	return out
}

func webSVGFilterPrimOffset(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in := fc.input(c.attrs["in"])
	dx := int(math.Round(webSVGFilterNum(c.attrs["dx"]) * fc.scale))
	dy := int(math.Round(webSVGFilterNum(c.attrs["dy"]) * fc.scale))
	if dx == 0 && dy == 0 {
		return in.clone()
	}
	out := webSVGFilterNew(in.w, in.h)
	for y := 0; y < in.h; y++ {
		ty := y + dy
		if ty < 0 || ty >= in.h {
			continue
		}
		for x := 0; x < in.w; x++ {
			tx := x + dx
			if tx < 0 || tx >= in.w {
				continue
			}
			si := (y*in.w + x) * 4
			di := (ty*in.w + tx) * 4
			copy(out.pix[di:di+4], in.pix[si:si+4])
		}
	}
	return out
}

func webSVGFilterPrimFlood(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	out := webSVGFilterNew(fc.source.w, fc.source.h)
	r, g, b, a := webSVGFilterFloodColor(c)
	if a <= 0 {
		return out
	}
	pr := webSVGByte(r * a * 255)
	pg := webSVGByte(g * a * 255)
	pb := webSVGByte(b * a * 255)
	pa := webSVGByte(a * 255)
	for i := 0; i+3 < len(out.pix); i += 4 {
		out.pix[i] = pr
		out.pix[i+1] = pg
		out.pix[i+2] = pb
		out.pix[i+3] = pa
	}
	return out
}

func webSVGFilterPrimDropShadow(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in := fc.input(c.attrs["in"])
	dx := int(math.Round(webSVGFilterNum(c.attrs["dx"]) * fc.scale))
	dy := int(math.Round(webSVGFilterNum(c.attrs["dy"]) * fc.scale))
	sx, sy := webSVGFilterStdDeviation(c.attrs["stddeviation"])
	r, g, b, a := webSVGFilterFloodColor(c)
	shadow := webSVGFilterNew(in.w, in.h)
	if a > 0 {
		for y := 0; y < in.h; y++ {
			ty := y + dy
			if ty < 0 || ty >= in.h {
				continue
			}
			for x := 0; x < in.w; x++ {
				tx := x + dx
				if tx < 0 || tx >= in.w {
					continue
				}
				si := (y*in.w + x) * 4
				sa := float64(in.pix[si+3]) / 255
				if sa <= 0 {
					continue
				}
				v := sa * a
				di := (ty*in.w + tx) * 4
				shadow.pix[di] = webSVGByte(r * v * 255)
				shadow.pix[di+1] = webSVGByte(g * v * 255)
				shadow.pix[di+2] = webSVGByte(b * v * 255)
				shadow.pix[di+3] = webSVGByte(v * 255)
			}
		}
		if sx > 0 || sy > 0 {
			shadow = webSVGFilterBlur(shadow, sx*fc.scale, sy*fc.scale)
		}
	}
	out := in.clone()
	for i := 0; i+3 < len(out.pix); i += 4 {
		da := float64(shadow.pix[i+3]) / 255
		if da <= 0 {
			continue
		}
		sa := float64(in.pix[i+3]) / 255
		keep := 1 - sa
		out.pix[i] = webSVGByte(float64(in.pix[i]) + float64(shadow.pix[i])*keep)
		out.pix[i+1] = webSVGByte(float64(in.pix[i+1]) + float64(shadow.pix[i+1])*keep)
		out.pix[i+2] = webSVGByte(float64(in.pix[i+2]) + float64(shadow.pix[i+2])*keep)
		out.pix[i+3] = webSVGByte(float64(in.pix[i+3]) + float64(shadow.pix[i+3])*keep)
	}
	return out
}

func webSVGFilterColorTransform(in *webSVGFilterImage, fn func(r, g, b, a float64) (float64, float64, float64, float64)) *webSVGFilterImage {
	out := webSVGFilterNew(in.w, in.h)
	for i := 0; i+3 < len(in.pix); i += 4 {
		a := float64(in.pix[i+3]) / 255
		var r, g, b float64
		if a > 0 {
			r = float64(in.pix[i]) / 255 / a
			g = float64(in.pix[i+1]) / 255 / a
			b = float64(in.pix[i+2]) / 255 / a
		}
		nr, ng, nb, na := fn(r, g, b, a)
		nr, ng, nb, na = webSVGFilterClamp(nr), webSVGFilterClamp(ng), webSVGFilterClamp(nb), webSVGFilterClamp(na)
		if na <= 0 {
			continue
		}
		out.pix[i] = webSVGByte(nr * na * 255)
		out.pix[i+1] = webSVGByte(ng * na * 255)
		out.pix[i+2] = webSVGByte(nb * na * 255)
		out.pix[i+3] = webSVGByte(na * 255)
	}
	return out
}

func webSVGFilterPrimColorMatrix(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in := fc.input(c.attrs["in"])
	typ := strings.ToLower(strings.TrimSpace(c.attrs["type"]))
	if typ == "" {
		typ = "matrix"
	}
	switch typ {
	case "saturate":
		s := webSVGFilterNum(c.attrs["values"])
		return webSVGFilterColorTransform(in, func(r, g, b, a float64) (float64, float64, float64, float64) {
			nr := (0.2126+0.7874*s)*r + (0.7152*(1-s))*g + (0.0722*(1-s))*b
			ng := (0.2126*(1-s))*r + (0.7152+0.2848*s)*g + (0.0722*(1-s))*b
			nb := (0.2126*(1-s))*r + (0.7152*(1-s))*g + (0.0722+0.9278*s)*b
			return nr, ng, nb, a
		})
	case "huerotate":
		deg, _ := webSVGFilterNumber(c.attrs["values"])
		rad := deg * math.Pi / 180
		cos, sin := math.Cos(rad), math.Sin(rad)
		return webSVGFilterColorTransform(in, func(r, g, b, a float64) (float64, float64, float64, float64) {
			nr := (0.213+0.787*cos-0.213*sin)*r + (0.715-0.715*cos-0.715*sin)*g + (0.072-0.072*cos+0.928*sin)*b
			ng := (0.213-0.213*cos+0.143*sin)*r + (0.715+0.285*cos+0.140*sin)*g + (0.072-0.072*cos-0.283*sin)*b
			nb := (0.213-0.213*cos-0.787*sin)*r + (0.715-0.715*cos+0.715*sin)*g + (0.072+0.928*cos+0.072*sin)*b
			return nr, ng, nb, a
		})
	case "luminancetoalpha":
		return webSVGFilterColorTransform(in, func(r, g, b, a float64) (float64, float64, float64, float64) {
			lum := 0.2125*r + 0.7154*g + 0.0721*b
			return 0, 0, 0, webSVGFilterClamp(lum) * a
		})
	default:
		nums := webSVGNumbers(c.attrs["values"])
		if len(nums) < 20 {
			return in.clone()
		}
		var m [20]float64
		copy(m[:], nums[:20])
		return webSVGFilterColorTransform(in, func(r, g, b, a float64) (float64, float64, float64, float64) {
			return m[0]*r + m[1]*g + m[2]*b + m[3]*a + m[4],
				m[5]*r + m[6]*g + m[7]*b + m[8]*a + m[9],
				m[10]*r + m[11]*g + m[12]*b + m[13]*a + m[14],
				m[15]*r + m[16]*g + m[17]*b + m[18]*a + m[19]
		})
	}
}

func webSVGFilterPrimComposite(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in1 := fc.input(c.attrs["in"])
	in2 := fc.input(c.attrs["in2"])
	op := strings.ToLower(strings.TrimSpace(c.attrs["operator"]))
	if op == "" {
		op = "over"
	}
	k1 := webSVGFilterNum(c.attrs["k1"])
	k2 := webSVGFilterNum(c.attrs["k2"])
	k3 := webSVGFilterNum(c.attrs["k3"])
	k4 := webSVGFilterNum(c.attrs["k4"])
	out := webSVGFilterNew(in1.w, in1.h)
	for i := 0; i+3 < len(out.pix); i += 4 {
		sr := float64(in1.pix[i]) / 255
		sg := float64(in1.pix[i+1]) / 255
		sb := float64(in1.pix[i+2]) / 255
		sa := float64(in1.pix[i+3]) / 255
		dr := float64(in2.pix[i]) / 255
		dg := float64(in2.pix[i+1]) / 255
		db := float64(in2.pix[i+2]) / 255
		da := float64(in2.pix[i+3]) / 255
		var or, og, ob, oa float64
		switch op {
		case "in":
			or, og, ob, oa = sr*da, sg*da, sb*da, sa*da
		case "out":
			keep := 1 - da
			or, og, ob, oa = sr*keep, sg*keep, sb*keep, sa*keep
		case "atop":
			k := 1 - sa
			or = sr*da + dr*k
			og = sg*da + dg*k
			ob = sb*da + db*k
			oa = sa*da + da*k
		case "xor":
			or = sr*(1-da) + dr*(1-sa)
			og = sg*(1-da) + dg*(1-sa)
			ob = sb*(1-da) + db*(1-sa)
			oa = sa*(1-da) + da*(1-sa)
		case "arithmetic":
			or = k1*sr*dr + k2*sr + k3*dr + k4
			og = k1*sg*dg + k2*sg + k3*dg + k4
			ob = k1*sb*db + k2*sb + k3*db + k4
			oa = k1*sa*da + k2*sa + k3*da + k4
		default: // over: in1 over in2
			keep := 1 - sa
			or = sr + dr*keep
			og = sg + dg*keep
			ob = sb + db*keep
			oa = sa + da*keep
		}
		out.pix[i] = webSVGByte(webSVGFilterClamp(or) * 255)
		out.pix[i+1] = webSVGByte(webSVGFilterClamp(og) * 255)
		out.pix[i+2] = webSVGByte(webSVGFilterClamp(ob) * 255)
		out.pix[i+3] = webSVGByte(webSVGFilterClamp(oa) * 255)
	}
	return out
}

func webSVGFilterPrimMerge(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	out := webSVGFilterNew(fc.source.w, fc.source.h)
	for _, child := range c.children {
		if child == nil || child.name != "femergenode" {
			continue
		}
		in := fc.input(child.attrs["in"])
		for i := 0; i+3 < len(out.pix); i += 4 {
			ia := float64(in.pix[i+3]) / 255
			if ia <= 0 {
				continue
			}
			keep := 1 - ia
			out.pix[i] = webSVGByte(float64(in.pix[i]) + float64(out.pix[i])*keep)
			out.pix[i+1] = webSVGByte(float64(in.pix[i+1]) + float64(out.pix[i+1])*keep)
			out.pix[i+2] = webSVGByte(float64(in.pix[i+2]) + float64(out.pix[i+2])*keep)
			out.pix[i+3] = webSVGByte(float64(in.pix[i+3]) + float64(out.pix[i+3])*keep)
		}
	}
	return out
}

func webSVGFilterPrimBlend(c *webSVGNode, fc *webSVGFilterState) *webSVGFilterImage {
	in1 := fc.input(c.attrs["in"])
	in2 := fc.input(c.attrs["in2"])
	mode := webSVGFilterBlendMode(strings.ToLower(strings.TrimSpace(c.attrs["mode"])))
	out := webSVGFilterNew(in1.w, in1.h)
	for i := 0; i+3 < len(out.pix); i += 4 {
		sa := float64(in1.pix[i+3]) / 255
		da := float64(in2.pix[i+3]) / 255
		if sa <= 0 && da <= 0 {
			continue
		}
		var sr, sg, sb, dr, dg, db float64
		if sa > 0 {
			sr = float64(in1.pix[i]) / 255 / sa
			sg = float64(in1.pix[i+1]) / 255 / sa
			sb = float64(in1.pix[i+2]) / 255 / sa
		}
		if da > 0 {
			dr = float64(in2.pix[i]) / 255 / da
			dg = float64(in2.pix[i+1]) / 255 / da
			db = float64(in2.pix[i+2]) / 255 / da
		}
		blended := webSVGFilterBlendRGB(mode, [3]float64{dr, dg, db}, [3]float64{sr, sg, sb})
		oa := sa + da - sa*da
		if oa <= 0 {
			continue
		}
		or := sa*(1-da)*sr + da*(1-sa)*dr + sa*da*blended[0]
		og := sa*(1-da)*sg + da*(1-sa)*dg + sa*da*blended[1]
		ob := sa*(1-da)*sb + da*(1-sa)*db + sa*da*blended[2]
		out.pix[i] = webSVGByte(webSVGFilterClamp(or) * 255)
		out.pix[i+1] = webSVGByte(webSVGFilterClamp(og) * 255)
		out.pix[i+2] = webSVGByte(webSVGFilterClamp(ob) * 255)
		out.pix[i+3] = webSVGByte(webSVGFilterClamp(oa) * 255)
	}
	return out
}

func webSVGFilterBlendMode(mode string) int {
	switch mode {
	case "multiply":
		return 1
	case "screen":
		return 2
	case "overlay":
		return 3
	case "darken":
		return 4
	case "lighten":
		return 5
	case "color-dodge":
		return 6
	case "color-burn":
		return 7
	case "hard-light":
		return 8
	case "soft-light":
		return 9
	case "difference":
		return 10
	case "exclusion":
		return 11
	case "hue":
		return 12
	case "saturation":
		return 13
	case "color":
		return 14
	case "luminosity":
		return 15
	}
	return 0
}

func webSVGFilterBlendRGB(mode int, cb, cs [3]float64) [3]float64 {
	switch mode {
	case 15: // luminosity: SetLum(Cb, Lum(Cs))
		return webSVGFilterSetLum(cb, webSVGFilterLum(cs))
	case 14: // color: SetLum(Cs, Lum(Cb))
		return webSVGFilterSetLum(cs, webSVGFilterLum(cb))
	case 13: // saturation: SetLum(SetSat(Cb, Sat(Cs)), Lum(Cb))
		return webSVGFilterSetLum(webSVGFilterSetSat(cb, webSVGFilterSat(cs)), webSVGFilterLum(cb))
	case 12: // hue: SetLum(SetSat(Cs, Sat(Cb)), Lum(Cb))
		return webSVGFilterSetLum(webSVGFilterSetSat(cs, webSVGFilterSat(cb)), webSVGFilterLum(cb))
	}
	var out [3]float64
	for i := 0; i < 3; i++ {
		b, s := cb[i], cs[i]
		switch mode {
		case 1: // multiply
			out[i] = b * s
		case 2: // screen
			out[i] = b + s - b*s
		case 3: // overlay: HardLight(Cs, Cb) with backdrop controlling
			if b <= 0.5 {
				out[i] = 2 * b * s
			} else {
				out[i] = 1 - 2*(1-b)*(1-s)
			}
		case 4:
			out[i] = math.Min(b, s)
		case 5:
			out[i] = math.Max(b, s)
		case 6: // color-dodge
			switch {
			case b <= 0:
				out[i] = 0
			case s >= 1:
				out[i] = 1
			default:
				out[i] = math.Min(1, b/(1-s))
			}
		case 7: // color-burn
			switch {
			case b >= 1:
				out[i] = 1
			case s <= 0:
				out[i] = 0
			default:
				out[i] = 1 - math.Min(1, (1-b)/s)
			}
		case 8: // hard-light
			if s <= 0.5 {
				out[i] = 2 * b * s
			} else {
				out[i] = 1 - 2*(1-b)*(1-s)
			}
		case 9: // soft-light
			if s <= 0.5 {
				out[i] = b - (1-2*s)*b*(1-b)
			} else {
				var d float64
				if b <= 0.25 {
					d = ((16*b-12)*b + 4) * b
				} else {
					d = math.Sqrt(b)
				}
				out[i] = b + (2*s-1)*(d-b)
			}
		case 10:
			out[i] = math.Abs(b - s)
		case 11:
			out[i] = b + s - 2*b*s
		default: // normal
			out[i] = s
		}
		out[i] = webSVGFilterClamp(out[i])
	}
	return out
}

func webSVGFilterLum(c [3]float64) float64 {
	return 0.3*c[0] + 0.59*c[1] + 0.11*c[2]
}

func webSVGFilterSat(c [3]float64) float64 {
	mx, mn := c[0], c[0]
	for i := 1; i < 3; i++ {
		if c[i] > mx {
			mx = c[i]
		}
		if c[i] < mn {
			mn = c[i]
		}
	}
	return mx - mn
}

func webSVGFilterClipColor(c [3]float64) [3]float64 {
	l := webSVGFilterLum(c)
	mn, mx := c[0], c[0]
	for i := 1; i < 3; i++ {
		if c[i] < mn {
			mn = c[i]
		}
		if c[i] > mx {
			mx = c[i]
		}
	}
	if mn < 0 {
		for i := range c {
			c[i] = l + ((c[i]-l)*l)/(l-mn)
		}
	}
	if mx > 1 {
		for i := range c {
			c[i] = l + ((c[i]-l)*(1-l))/(mx-l)
		}
	}
	for i := range c {
		c[i] = webSVGFilterClamp(c[i])
	}
	return c
}

func webSVGFilterSetLum(c [3]float64, l float64) [3]float64 {
	d := l - webSVGFilterLum(c)
	for i := range c {
		c[i] += d
	}
	return webSVGFilterClipColor(c)
}

func webSVGFilterSetSat(c [3]float64, s float64) [3]float64 {
	idx := [3]int{0, 1, 2}
	if c[idx[0]] > c[idx[1]] {
		idx[0], idx[1] = idx[1], idx[0]
	}
	if c[idx[1]] > c[idx[2]] {
		idx[1], idx[2] = idx[2], idx[1]
	}
	if c[idx[0]] > c[idx[1]] {
		idx[0], idx[1] = idx[1], idx[0]
	}
	mn, mid, mx := c[idx[0]], c[idx[1]], c[idx[2]]
	var out [3]float64
	if mx > mn {
		out[idx[1]] = (mid - mn) * s / (mx - mn)
		out[idx[2]] = s
	} else {
		out[idx[1]] = 0
		out[idx[2]] = 0
	}
	out[idx[0]] = 0
	return out
}

// --- Surface margins -------------------------------------------------------------------

// webSVGFilterNodeReach estimates how far a filter's primitives can paint past
// its input on each axis, in raster pixels.
func webSVGFilterNodeReach(filter *webSVGNode, scale float64) (rx, ry int32) {
	var dx, dy, bx, by int32
	for _, c := range filter.children {
		if c == nil {
			continue
		}
		switch c.name {
		case "fegaussianblur":
			sx, sy := webSVGFilterStdDeviation(c.attrs["stddeviation"])
			if sx > 0 {
				bx += int32(math.Ceil(2 * sx * scale))
			}
			if sy > 0 {
				by += int32(math.Ceil(2 * sy * scale))
			}
		case "feoffset":
			dx += int32(math.Abs(math.Round(webSVGFilterNum(c.attrs["dx"]) * scale)))
			dy += int32(math.Abs(math.Round(webSVGFilterNum(c.attrs["dy"]) * scale)))
		case "fedropshadow":
			sx, sy := webSVGFilterStdDeviation(c.attrs["stddeviation"])
			dx += int32(math.Abs(math.Round(webSVGFilterNum(c.attrs["dx"]) * scale)))
			dy += int32(math.Abs(math.Round(webSVGFilterNum(c.attrs["dy"]) * scale)))
			if sx > 0 {
				bx += int32(math.Ceil(2 * sx * scale))
			}
			if sy > 0 {
				by += int32(math.Ceil(2 * sy * scale))
			}
		}
	}
	return dx + bx, dy + by
}

// webFilterURLMargin returns the room CSS filter: url(#id) needs past the
// element box.
func webFilterURLMargin(doc *webDocument, filter string, scale float64) (ml, mt, mr, mb int32) {
	if doc == nil || scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return 0, 0, 0, 0
	}
	for _, call := range webFilterCalls(filter) {
		if call.name != "url" {
			continue
		}
		id := strings.Trim(strings.TrimSpace(call.args), `"'`)
		if hash := strings.LastIndexByte(id, '#'); hash >= 0 {
			id = id[hash+1:]
		}
		f := webDocumentSVGFilter(doc, strings.TrimSpace(id))
		if f == nil {
			continue
		}
		rx, ry := webSVGFilterNodeReach(f, scale)
		ml += rx
		mr += rx
		mt += ry
		mb += ry
	}
	return ml, mt, mr, mb
}

func webFilterSurfaceMargin(doc *webDocument, filter string, w, h int32, scale float64) (ml, mt, mr, mb int32) {
	ml, mt, mr, mb = webFilterDropShadowMargin(filter, w, h, scale)
	if doc == nil || strings.TrimSpace(filter) == "" {
		return ml, mt, mr, mb
	}
	l, t, r, b := webFilterURLMargin(doc, filter, scale)
	ml += l
	mt += t
	mr += r
	mb += b
	if room := int32(webMaxTransformTexPx) - w; ml+mr > room {
		if room <= 0 {
			ml, mr = 0, 0
		} else if total := ml + mr; total > 0 {
			k := float64(room) / float64(total)
			ml, mr = int32(math.Floor(float64(ml)*k)), int32(math.Floor(float64(mr)*k))
		}
	}
	if room := int32(webMaxTransformTexPx) - h; mt+mb > room {
		if room <= 0 {
			mt, mb = 0, 0
		} else if total := mt + mb; total > 0 {
			k := float64(room) / float64(total)
			mt, mb = int32(math.Floor(float64(mt)*k)), int32(math.Floor(float64(mb)*k))
		}
	}
	return ml, mt, mr, mb
}
