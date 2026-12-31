package main

// webpage_svg_foreign.go — HTML inside SVG <foreignObject>.
//
// A foreignObject is the one SVG element whose children are HTML, not SVG.
// The SVG parser keeps its original inner markup; this file lays that markup
// out with the reader's page parser and painter, paints it into an offscreen
// software surface, and composites the surface into the SVG canvas under the
// foreignObject's transform and clip. Inline SVG, SVG files, CSS background
// SVGs and external sprite symbols all reach it through the shared renderer.

import (
	"html"
	"math"
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// webSVGForeignObjectHTML is set in init. The indirection keeps the SVG
// rasteriser out of the page loader's package-initialisation cycle: the HTML
// painter reaches the browser's page fetcher through the font and layout
// helpers, and a direct call from render would make that cycle static.
var webSVGForeignObjectHTML func(*webSVGRenderer, *webSVGNode, webSVGState, webSVGMatrix, int)

func init() {
	webSVGForeignObjectHTML = (*webSVGRenderer).foreignObjectHTML
}

// foreignObject paints the HTML children of n into the SVG canvas.
func (r *webSVGRenderer) foreignObject(n *webSVGNode, st webSVGState, m webSVGMatrix, depth int) {
	if webSVGForeignObjectHTML != nil {
		webSVGForeignObjectHTML(r, n, st, m, depth)
	}
}

// foreignObjectHTML lays out and paints the HTML children of n.
func (r *webSVGRenderer) foreignObjectHTML(n *webSVGNode, st webSVGState, m webSVGMatrix, depth int) {
	if n == nil || !st.visible || st.opacity <= 0 || depth > webSVGMaxDepth {
		return
	}
	x, _ := webSVGLength(n.attrs["x"], st.vw)
	y, _ := webSVGLength(n.attrs["y"], st.vh)
	w, okW := webSVGLength(n.attrs["width"], st.vw)
	h, okH := webSVGLength(n.attrs["height"], st.vh)
	if !okW || !okH || w <= 0 || h <= 0 {
		// width and height are required on foreignObject; without them there
		// is no box to lay HTML into.
		return
	}
	raw := n.raw
	if strings.TrimSpace(raw) == "" {
		raw = webSVGNodeHTML(n)
	}
	if strings.TrimSpace(raw) == "" {
		return
	}
	base := r.base
	if n.doc != nil && n.doc.source != "" {
		base = n.doc.source
	}
	doc := parseWebPage(raw, "", base)
	if doc == nil || len(doc.Blocks) == 0 {
		return
	}
	webSVGFetchDataImages(doc)

	// Lay the HTML out at the scale the SVG transform gives it. A 16px label
	// in a 2x viewBox is laid out at 32 device pixels, not stretched from 16.
	scale := m.scale()
	if !(scale > 0) || math.IsNaN(scale) || math.IsInf(scale, 0) {
		return
	}
	if scale < 1 {
		scale = 1
	}
	if scale > 4 {
		scale = 4
	}
	if long := math.Max(w, h) * scale; long > webSVGMaxRaster {
		scale = webSVGMaxRaster / math.Max(w, h)
		if scale < 0.5 {
			return
		}
	}
	lw := int(math.Ceil(w * scale))
	lh := int(math.Ceil(h * scale))
	if lw < 80 {
		// computeLayoutAt keeps the reader's 80px minimum; a narrow object is
		// laid out at 80 device pixels and mapped back into its own box.
		lw = 80
	}
	if lw > webSVGMaxRaster {
		lw = webSVGMaxRaster
	}
	if lh < 1 {
		lh = 1
	}
	if lh > webSVGMaxRaster {
		lh = webSVGMaxRaster
	}
	sx := float64(lw) / w
	sy := float64(lh) / h
	if sx <= 0 || sy <= 0 {
		return
	}
	layout := doc.computeLayoutAt(&Config{}, Element{Font: "body"}, int32(lw), 16*sx)
	if layout == nil {
		return
	}
	doc.TransparentPaper = true
	doc.paintSync = true
	doc.paintImageCache = newThumbnailTextureCache(64 << 20)
	layout.textCache = NewTextCacheWithBudget(2048, 0)
	defer layout.textCache.Clear()
	defer doc.paintImageCache.Clear()

	if sdl.WasInit(sdl.INIT_VIDEO) == 0 {
		if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
			return
		}
	}
	if !ttf.WasInit() {
		if err := ttf.Init(); err != nil {
			return
		}
	}
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, int32(lw), int32(lh), 32, sdl.PIXELFORMAT_ABGR8888)
	if err != nil || surface == nil {
		return
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil || renderer == nil {
		return
	}
	defer renderer.Destroy()
	_ = renderer.SetDrawColor(0, 0, 0, 0)
	_ = renderer.Clear()
	webPaintOffscreen.Add(1)
	defer webPaintOffscreen.Add(-1)
	drawWebPageContent(renderer, &Config{}, doc, layout, sdl.Rect{X: 0, Y: 0, W: int32(lw), H: int32(lh)}, 0, webPaintAll)
	renderer.Present()

	sw, sh, pitch := int(surface.W), int(surface.H), int(surface.Pitch)
	if sw <= 0 || sh <= 0 || pitch < sw*4 {
		return
	}
	r.compositeForeignObject(surface.Pixels(), pitch, sw, sh, x, y, w, h, sx, sy, m, st.opacity)
}

// compositeForeignObject samples the offscreen HTML surface into the SVG
// canvas. Surface pixel (0,0) is the foreignObject's top-left corner, so the
// full matrix is the SVG transform after the box translation and the surface
// scale.
func (r *webSVGRenderer) compositeForeignObject(pix []byte, pitch, sw, sh int, x, y, w, h, sx, sy float64, m webSVGMatrix, opacity float64) {
	if r == nil || r.canvas == nil || len(pix) == 0 || sw <= 0 || sh <= 0 || sx <= 0 || sy <= 0 {
		return
	}
	if opacity <= 0 {
		return
	}
	if opacity > 1 {
		opacity = 1
	}
	full := m.mul(webSVGTranslate(x, y)).mul(webSVGScale(1/sx, 1/sy))
	inv, ok := full.invert()
	if !ok {
		return
	}
	corners := [4]webSVGPt{{x, y}, {x + w, y}, {x, y + h}, {x + w, y + h}}
	minX, minY := float64(r.canvas.w), float64(r.canvas.h)
	maxX, maxY := 0.0, 0.0
	for _, c := range corners {
		dx, dy := m.apply(c.x, c.y)
		minX, maxX = math.Min(minX, dx), math.Max(maxX, dx)
		minY, maxY = math.Min(minY, dy), math.Max(maxY, dy)
	}
	px0, py0 := int(math.Floor(minX)), int(math.Floor(minY))
	px1, py1 := int(math.Ceil(maxX)), int(math.Ceil(maxY))
	if px0 < 0 {
		px0 = 0
	}
	if py0 < 0 {
		py0 = 0
	}
	if px1 > r.canvas.w {
		px1 = r.canvas.w
	}
	if py1 > r.canvas.h {
		py1 = r.canvas.h
	}
	clipOK := r.clip != nil && len(r.clip) == r.canvas.w*r.canvas.h
	for py := py0; py < py1; py++ {
		row := r.canvas.img.Pix[py*r.canvas.img.Stride:]
		for px := px0; px < px1; px++ {
			u, v := inv.apply(float64(px)+0.5, float64(py)+0.5)
			if u < 0 || v < 0 || u >= float64(sw) || v >= float64(sh) {
				continue
			}
			si := int(v)*pitch + int(u)*4
			if si < 0 || si+3 >= len(pix) {
				continue
			}
			a := float64(pix[si+3]) / 255 * opacity
			if clipOK {
				a *= float64(r.clip[py*r.canvas.w+px]) / 255
			}
			if a <= 0 {
				continue
			}
			if a > 1 {
				a = 1
			}
			di := px * 4
			keep := 1 - a
			row[di] = webSVGByte(float64(pix[si])*a + float64(row[di])*keep)
			row[di+1] = webSVGByte(float64(pix[si+1])*a + float64(row[di+1])*keep)
			row[di+2] = webSVGByte(float64(pix[si+2])*a + float64(row[di+2])*keep)
			row[di+3] = webSVGByte(a*255 + float64(row[di+3])*keep)
		}
	}
}

// webSVGFetchDataImages decodes the data: pictures a foreignObject's HTML
// names, so they paint without a network pass. Remote pictures stay a
// placeholder: the SVG image pass has no page image queue to wait on.
func webSVGFetchDataImages(doc *webDocument) {
	if doc == nil {
		return
	}
	if doc.Images == nil {
		doc.Images = make(map[string][]byte)
	}
	if doc.ImageMeta == nil {
		doc.ImageMeta = make(map[string]webImageMeta)
	}
	seen := make(map[string]bool)
	add := func(src string) {
		if src == "" || seen[src] {
			return
		}
		seen[src] = true
		if data, meta, ok := decodeWebImageDataURI(src); ok && len(data) > 0 {
			doc.Images[src] = data
			doc.ImageMeta[src] = meta
		}
	}
	addStyle := func(st webStyle) {
		add(st.BackgroundImage)
		for i := 0; i < st.BackgroundLayerCount && i < webMaxBackgroundLayers; i++ {
			add(st.BackgroundLayers[i].Image)
		}
		if st.HasMask {
			for i := 0; i < st.MaskLayerCount && i < webMaxMaskLayers; i++ {
				add(st.MaskLayers[i].Image)
			}
			if st.MaskLayerCount == 0 {
				add(st.MaskLayer.Image)
			}
		}
	}
	for _, b := range doc.Blocks {
		if b.Image {
			add(b.ImageSrc)
		}
		addStyle(b.Style)
	}
	for _, box := range doc.Boxes {
		addStyle(box.style)
	}
}

// webSVGNodeHTML serialises a foreignObject's parsed children when the raw
// markup was not available (a malformed document). It is a fallback; normal
// documents keep their original HTML bytes.
func webSVGNodeHTML(n *webSVGNode) string {
	if n == nil {
		return ""
	}
	var b strings.Builder
	var walk func(*webSVGNode)
	walk = func(node *webSVGNode) {
		if node == nil {
			return
		}
		if node.name == "#text" {
			b.WriteString(html.EscapeString(node.text))
			return
		}
		if node.name == "" {
			for _, c := range node.children {
				walk(c)
			}
			return
		}
		b.WriteByte('<')
		b.WriteString(node.name)
		keys := make([]string, 0, len(node.attrs))
		for k := range node.attrs {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			b.WriteByte(' ')
			b.WriteString(k)
			b.WriteString(`="`)
			b.WriteString(html.EscapeString(node.attrs[k]))
			b.WriteByte('"')
		}
		b.WriteByte('>')
		if node.text != "" {
			b.WriteString(html.EscapeString(node.text))
		}
		for _, c := range node.children {
			walk(c)
		}
		b.WriteString("</")
		b.WriteString(node.name)
		b.WriteByte('>')
	}
	for _, c := range n.children {
		walk(c)
	}
	return b.String()
}
