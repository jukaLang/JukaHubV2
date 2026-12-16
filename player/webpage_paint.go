package main

// webpage_paint.go — paint accuracy helpers for the styled web reader.
//
//   * box-shadow keeps its blur and spread and paints a soft falloff under the
//     element's own background, instead of a hard offset copy of the box that
//     read as a dark border on every card;
//   * a shadow list is read layer by layer, so the first visible outer layer
//     wins: an inset layer or Tailwind's transparent `0 0 #0000` ring
//     placeholders no longer hide the real shadow behind them;
//   * transform: translate()/translateX()/translateY()/translate3d() is read
//     for absolutely and fixed positioned boxes, whose `left: 50%;
//     transform(-50%, -50%)` centring otherwise lands half a box off. The rest
//     of a 2D transform list — rotate(), scale(), skew() and matrix() — is
//     parsed into the matrix a layer is composited through (webTransformMatrix,
//     drawWebAffineLayer), so a rotated or scaled box paints its true
//     footprint while its flow geometry stays where layout put it.

import (
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// webShadowMaxBlur bounds a shadow's blur radius in device pixels; a
	// 200px glow would otherwise tint half the screen for one card.
	webShadowMaxBlur = 96
	// webShadowMaxSteps bounds the translucent layers one soft shadow costs.
	webShadowMaxSteps = 6
	// webMaxBoxShadowLayers bounds the outer box-shadow layers one box keeps.
	// A browser paints the whole list; four covers the longest lists
	// frameworks ship (Tailwind's deepest is three), and a page cannot make a
	// frame cost more shadows than that.
	webMaxBoxShadowLayers = 4
)

// webShadow is one layer of a box-shadow or text-shadow list, in CSS px.
type webShadow struct {
	X, Y     float64
	Blur     float64
	Spread   float64
	Color    sdl.Color
	HasColor bool
	Inset    bool
}

// webShadowLayers splits a shadow list on its top-level commas (the commas of
// an rgba() colour stay inside its parentheses) and reads every layer.
func webShadowLayers(value string, fontPx float64) []webShadow {
	value = strings.TrimSpace(value)
	if value == "" || strings.EqualFold(value, "none") {
		return nil
	}
	var out []webShadow
	for _, part := range webSplitTopLevel(value, ',') {
		if s, ok := webShadowLayer(part, fontPx); ok {
			out = append(out, s)
		}
	}
	return out
}

// webShadowLayer reads `[inset] <x> <y> [<blur> [<spread>]] [<color>]` in any
// order of the colour and the inset keyword.
func webShadowLayer(value string, fontPx float64) (webShadow, bool) {
	var s webShadow
	var lengths []float64
	for _, field := range webCSSSpaceFields(strings.TrimSpace(value)) {
		if strings.EqualFold(field, "inset") {
			s.Inset = true
			continue
		}
		if c, valid := webColorInValue(field); valid {
			s.Color, s.HasColor = c, true
			continue
		}
		if webShadowLength(field) {
			lengths = append(lengths, webLength(field, fontPx))
		}
	}
	if len(lengths) < 2 {
		return webShadow{}, false
	}
	s.X, s.Y = lengths[0], lengths[1]
	if len(lengths) > 2 && lengths[2] > 0 {
		s.Blur = lengths[2]
	}
	if len(lengths) > 3 {
		s.Spread = lengths[3]
	}
	return s, true
}

// webShadowVisible reports whether a layer can put any ink outside its box.
// A transparent colour, or a shadow with no offset, blur or spread, paints
// nothing; frameworks emit such placeholders ahead of the real shadow.
func webShadowVisible(s webShadow) bool {
	if s.HasColor && s.Color.A == 0 {
		return false
	}
	return s.X != 0 || s.Y != 0 || s.Blur > 0 || s.Spread > 0
}

// webFirstTextShadow returns the first visible layer of a text-shadow list.
func webFirstTextShadow(value string, fontPx float64) (webShadow, bool) {
	for _, s := range webShadowLayers(value, fontPx) {
		if webShadowVisible(s) {
			return s, true
		}
	}
	return webShadow{}, false
}

// webTextShadowSoften scales a blurred text shadow's alpha. The reader draws
// one sharp copy of the glyphs; a blurred shadow spreads the same ink over
// blur pixels, so its peak is fainter. Without this a soft `0 2px 4px` heading
// shadow drew as a hard dark double of the text.
func webTextShadowSoften(c sdl.Color, blur float64) sdl.Color {
	if blur <= 0 {
		return c
	}
	f := 2 / (2 + blur)
	if f < 0.25 {
		f = 0.25
	}
	c.A = uint8(math.Round(float64(c.A) * f))
	return c
}

// emitBoxShadow records an element's box-shadow for box, its painted box in
// layout-local coordinates. The Backgrounds entry is what paints: it sits
// right before the element's own background in CSS order, so the shadow is
// under the box instead of tinting it. The matching Rects entry keeps the
// geometry every consumer of layout.Rects has always seen; the rect painters
// skip it, like a BackgroundFill entry.
func (l *webLayouter) emitBoxShadow(style webStyle, box sdl.Rect, radius int32, z int) {
	if l == nil || l.layout == nil || !style.HasBoxShadow || style.Invisible || box.W <= 0 || box.H <= 0 {
		return
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	paper := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	if l.doc != nil {
		paper = l.doc.Paper
	}
	count := style.BoxShadowCount
	if count <= 0 || count > webMaxBoxShadowLayers {
		// A synthesized style (a widget frame, a test fixture) carries only
		// the single layer in the scalar fields; a style from the cascade
		// carries its list.
		style.BoxShadows[0] = webShadow{
			X: style.BoxShadowX, Y: style.BoxShadowY, Blur: style.BoxShadowBlur,
			Spread: style.BoxShadowSpread, Color: style.BoxShadowColor, HasColor: style.HasBoxShadowColor,
		}
		count = 1
	}
	// CSS paints the first layer on top, and the Backgrounds pass draws in
	// the order entries were appended: emit the list back to front.
	for i := count - 1; i >= 0; i-- {
		s := style.BoxShadows[i]
		if s.Inset {
			continue
		}
		color := sdl.Color{R: 0, G: 0, B: 0, A: 70}
		if s.HasColor {
			color = s.Color
		}
		if color.A == 0 {
			continue
		}
		color = webFadeColor(color, paper, style)
		rect := sdl.Rect{
			X: box.X + int32(math.Round(s.X*scale)),
			Y: box.Y + int32(math.Round(s.Y*scale)),
			W: box.W, H: box.H,
		}
		blur := int32(math.Round(s.Blur * scale))
		if blur < 0 {
			blur = 0
		}
		if blur > webShadowMaxBlur {
			blur = webShadowMaxBlur
		}
		spread := int32(math.Round(s.Spread * scale))
		if spread > webShadowMaxBlur {
			spread = webShadowMaxBlur
		}
		l.layout.Rects = append(l.layout.Rects, webRect{
			Rect: rect, Color: color, Z: z - 1, Radius: radius,
			Shadow: true, Blur: blur, Spread: spread,
		})
		l.layout.Backgrounds = append(l.layout.Backgrounds, webBackgroundPaint{
			Rect: rect, Color: color, Radius: radius, Z: z,
			Shadow: true, Blur: blur, Spread: spread,
		})
	}
}

// drawWebShadowPaint paints a Backgrounds shadow entry whose layout rect now
// starts at (x, y) on screen. view is the visible page rect: a shadow whose
// blurred extent cannot reach it costs nothing.
func drawWebShadowPaint(r *sdl.Renderer, bg webBackgroundPaint, x, y int32, view sdl.Rect) {
	ext := bg.Blur + max32(bg.Spread, 0)
	if bg.Rect.W <= 0 || bg.Rect.H <= 0 {
		return
	}
	if bg.InsetShadow {
		// An inset shadow paints inside its box, so the box is all it can
		// cover and the page's own visibility test decides.
		if y+bg.Rect.H <= view.Y || y >= view.Y+view.H {
			return
		}
		drawWebInsetShadow(r, sdl.Rect{X: x, Y: y, W: bg.Rect.W, H: bg.Rect.H}, bg.Radius, bg.Blur, bg.Spread, bg.OffX, bg.OffY, bg.Color)
		return
	}
	if y+bg.Rect.H+ext <= view.Y || y-ext >= view.Y+view.H {
		return
	}
	drawWebBoxShadow(r, sdl.Rect{X: x, Y: y, W: bg.Rect.W, H: bg.Rect.H}, bg.Radius, bg.Blur, bg.Spread, bg.Color)
}

// emitInsetBoxShadows records an element's inset box-shadow layers for box, its
// painted box in layout-local coordinates. Every layer goes into
// layout.Backgrounds after the element's own surface, so the pass that paints
// backgrounds in append order draws the shadow over that colour and the text
// rows that follow draw over the shadow, as CSS orders them.
func (l *webLayouter) emitInsetBoxShadows(style webStyle, box sdl.Rect, radius int32, z int) {
	if l == nil || l.layout == nil || style.BoxInsetShadowCount <= 0 || style.Invisible || box.W <= 0 || box.H <= 0 {
		return
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	paper := sdl.Color{R: 255, G: 255, B: 255, A: 255}
	if l.doc != nil {
		paper = l.doc.Paper
	}
	count := min(style.BoxInsetShadowCount, webMaxBoxShadowLayers)
	// CSS paints the first layer on top and the pass draws in append order, so
	// the list goes in back to front.
	for i := count - 1; i >= 0; i-- {
		s := style.BoxInsetShadows[i]
		color := sdl.Color{R: 0, G: 0, B: 0, A: 70}
		if s.HasColor {
			color = s.Color
		}
		if color.A == 0 {
			continue
		}
		color = webFadeColor(color, paper, style)
		blur := int32(math.Round(s.Blur * scale))
		if blur < 0 {
			blur = 0
		}
		if blur > webShadowMaxBlur {
			blur = webShadowMaxBlur
		}
		spread := int32(math.Round(s.Spread * scale))
		if spread > webShadowMaxBlur {
			spread = webShadowMaxBlur
		}
		if spread < -webShadowMaxBlur {
			spread = -webShadowMaxBlur
		}
		l.layout.Backgrounds = append(l.layout.Backgrounds, webBackgroundPaint{
			Rect: box, Color: color, Radius: radius, Z: z,
			Shadow: true, InsetShadow: true,
			Blur: blur, Spread: spread,
			OffX: int32(math.Round(s.X * scale)),
			OffY: int32(math.Round(s.Y * scale)),
		})
	}
}

// drawWebInsetShadow paints one inset box shadow inside box. The hole the
// shadow falls from is the padding box shrunk by spread (grown by a negative
// one) and moved by the offset, so `inset 0 2px` is a dark strip under the top
// edge, `inset 0 0 0 3px` a 3px frame round all four, and `inset 0 0 20px` an
// even inner glow. Every side's reach is the depth its edge of the hole sits at:
// positive only where the hole left room. A blurred layer paints a solid band
// over that reach and then a few thinner bands further in, each fainter, so the
// shadow fades away from the edge the way a Gaussian does. When all four sides
// reach the same depth — the shape `inset 0 0 0 Npx` and `inset 0 0 Npx` take —
// the bands are rings of the box's own outline, so a rounded field keeps every
// corner; otherwise each side is its own band.
func drawWebInsetShadow(r *sdl.Renderer, box sdl.Rect, radius, blur, spread, offX, offY int32, color sdl.Color) {
	if r == nil || color.A == 0 || box.W <= 0 || box.H <= 0 {
		return
	}
	if half := min32(box.W, box.H) / 2; radius > half {
		radius = half
	}
	// Left, right, top, bottom: how far the shadow reaches in from each edge.
	depths := [4]int32{spread + offX, spread - offX, spread + offY, spread - offY}
	even, depth := true, depths[0]
	for _, d := range depths {
		if d != depth {
			even = false
			break
		}
	}
	steps, delta := int32(0), int32(0)
	if blur > 0 {
		steps = blur/3 + 2
		if steps > webShadowMaxSteps {
			steps = webShadowMaxSteps
		}
		delta = max32((blur+steps-1)/steps, 1)
	}
	band := func(k int32) sdl.Color {
		c := color
		if k >= 0 {
			// The solid part keeps the authored alpha; the fade adds half of it
			// over the first step, quarter over the next, and so on.
			c.A = uint8(math.Max(1, math.Round(float64(color.A)*float64(steps-k)/float64(2*steps))))
		}
		return c
	}
	if even {
		if depth > 0 {
			webPaintRing(r, box, radius, 0, depth, color)
		}
		for k := int32(0); k < steps; k++ {
			start := max32(depth, 0) + k*delta
			webPaintRing(r, box, radius, start, delta, band(k))
		}
		return
	}
	for side, d := range depths {
		if d <= 0 {
			continue
		}
		webPaintInsetBand(r, box, side, 0, d, color)
		for k := int32(0); k < steps; k++ {
			webPaintInsetBand(r, box, side, d+k*delta, delta, band(k))
		}
	}
}

// webPaintRing paints the frame of the given thickness inside a box's edge,
// `off` pixels in: one ring of the outline, so a rounded box keeps its radius
// at every depth. Render thread.
func webPaintRing(r *sdl.Renderer, box sdl.Rect, radius, off, thickness int32, c sdl.Color) {
	if thickness <= 0 {
		return
	}
	inner := sdl.Rect{X: box.X + off, Y: box.Y + off, W: box.W - 2*off, H: box.H - 2*off}
	if inner.W <= 0 || inner.H <= 0 {
		return
	}
	if thickness*2 >= inner.W || thickness*2 >= inner.H {
		webPaintFill(r, inner.X, inner.Y, inner.W, inner.H, max32(radius-off, 0), c)
		return
	}
	// webPaintStroke rings the rect from its edge inward, which is the side of
	// it an inset shadow darkens.
	webPaintStroke(r, inner.X, inner.Y, inner.W, inner.H, max32(radius-off, 0), thickness, c)
}

// webPaintInsetBand paints one side's band of an inset shadow: thickness
// pixels in from that edge, `off` pixels in from it. side is 0 left, 1 right,
// 2 top, 3 bottom. Render thread.
func webPaintInsetBand(r *sdl.Renderer, box sdl.Rect, side int, off, thickness int32, c sdl.Color) {
	if thickness <= 0 {
		return
	}
	var rect sdl.Rect
	switch side {
	case 0:
		rect = sdl.Rect{X: box.X + off, Y: box.Y, W: thickness, H: box.H}
	case 1:
		rect = sdl.Rect{X: box.X + box.W - off - thickness, Y: box.Y, W: thickness, H: box.H}
	case 2:
		rect = sdl.Rect{X: box.X, Y: box.Y + off, W: box.W, H: thickness}
	default:
		rect = sdl.Rect{X: box.X, Y: box.Y + box.H - off - thickness, W: box.W, H: thickness}
	}
	// Clip to the box: an offset deeper than the box fills it, as CSS paints.
	x0, y0 := max32(rect.X, box.X), max32(rect.Y, box.Y)
	x1 := min32(rect.X+rect.W, box.X+box.W)
	y1 := min32(rect.Y+rect.H, box.Y+box.H)
	if x1 <= x0 || y1 <= y0 {
		return
	}
	webPaintFill(r, x0, y0, x1-x0, y1-y0, 0, c)
}

// drawWebBoxShadow paints one box shadow. rect is the box already moved by the
// shadow offset; spread grows (or shrinks) it first. A hard shadow is one
// fill. A blurred one is a bounded stack of translucent rounded rects spread
// over ±blur around the edge, each faint enough that the whole stack reaches
// the authored alpha: dense under the box, about half strength at its edge
// and gone blur pixels outside it, which is the shape of the Gaussian a
// browser draws. Each layer is one geometry fan (webPaintFill); where SDL
// cannot draw geometry every layer reuses one cached shape scaled to its size,
// so a shadow costs a few blits rather than a texture per layer.
// drawWebShadowTexture renders one blurred box-shadow into a shape-cache
// texture once and copies that texture for every matching shadow. A blurred
// shadow is several large translucent rounded fans; redrawing them for every
// card and every frame was the dominant paint cost on a heavy page. The layers
// are painted into a transparent target with the same painters and order as
// the direct path, and the composited texture is then blended over the page
// once, which is the same source-over result with one pass per shadow instead
// of one pass per layer. It reports false when the target texture cannot be
// made, so the caller keeps the direct painter as a fallback.
func drawWebShadowTexture(r *sdl.Renderer, dst sdl.Rect, key shapeCacheKey, paint func(*sdl.Renderer)) bool {
	if r == nil || !shapeIsCacheable(key.w, key.h) {
		return false
	}
	shapeTargetUnsupportedMu.Lock()
	disabled := shapeTargetUnsupported[r]
	shapeTargetUnsupportedMu.Unlock()
	if disabled {
		return false
	}
	if tex := shapeTextures.Get(key); tex != nil {
		_ = tex.SetAlphaMod(255)
		d := dst
		if err := r.Copy(tex, nil, &d); err == nil {
			return true
		}
	}
	tex, err := r.CreateTexture(uint32(sdl.PIXELFORMAT_RGBA8888), sdl.TEXTUREACCESS_TARGET, key.w, key.h)
	if err != nil || tex == nil {
		shapeTargetUnsupportedMu.Lock()
		shapeTargetUnsupported[r] = true
		shapeTargetUnsupportedMu.Unlock()
		return false
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	oldTarget := r.GetRenderTarget()
	oldClip := r.GetClipRect()
	or, og, ob, oa, _ := r.GetDrawColor()
	oldColor := sdl.Color{R: or, G: og, B: ob, A: oa}
	hadClip := oldClip.W > 0 && oldClip.H > 0
	if err := r.SetRenderTarget(tex); err != nil {
		tex.Destroy()
		return false
	}
	_ = r.SetClipRect(nil)
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	paint(r)
	_ = r.SetRenderTarget(oldTarget)
	if hadClip {
		_ = r.SetClipRect(&oldClip)
	} else {
		_ = r.SetClipRect(nil)
	}
	_ = r.SetDrawColor(oldColor.R, oldColor.G, oldColor.B, oldColor.A)
	shapeTextures.Put(key, tex, key.w, key.h)
	_ = tex.SetAlphaMod(255)
	d := dst
	if err := r.Copy(tex, nil, &d); err != nil {
		shapeTextures.Clear()
		return false
	}
	return true
}

func drawWebBoxShadow(r *sdl.Renderer, rect sdl.Rect, radius, blur, spread int32, color sdl.Color) {
	if r == nil || color.A == 0 {
		return
	}
	rect = sdl.Rect{X: rect.X - spread, Y: rect.Y - spread, W: rect.W + 2*spread, H: rect.H + 2*spread}
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	if radius > 0 {
		radius = max32(radius+spread, 0)
	}
	if half := min32(rect.W, rect.H) / 2; radius > half {
		radius = half
	}
	if blur <= 0 {
		webPaintFill(r, rect.X, rect.Y, rect.W, rect.H, radius, color)
		return
	}
	steps := blur / 3
	if steps < 2 {
		steps = 2
	}
	if steps > webShadowMaxSteps {
		steps = webShadowMaxSteps
	}
	a := 1 - math.Pow(1-float64(color.A)/255, 1/float64(steps))
	layer := color
	layer.A = uint8(math.Max(1, math.Min(255, math.Round(a*255))))
	// A blurred corner is rounder than the box's own, and the outer layers
	// (the shape scaled up) round further still.
	shapeR := radius + blur/2
	if half := min32(rect.W, rect.H) / 2; shapeR > half {
		shapeR = half
	}
	drawLayers := func(rr *sdl.Renderer, originX, originY int32) {
		for i := int32(0); i < steps; i++ {
			// From the outermost layer (+blur) to the innermost one (-blur).
			e := int32(math.Round(float64(blur) * (1 - (2*float64(i)+1)/float64(steps))))
			dst := sdl.Rect{X: originX - e, Y: originY - e, W: rect.W + 2*e, H: rect.H + 2*e}
			if dst.W <= 0 || dst.H <= 0 {
				continue
			}
			if !webGeomFailed {
				// One fan per layer, its corner growing with the layer as a blur
				// rounds it (webpage_paintfast.go).
				webPaintFill(rr, dst.X, dst.Y, dst.W, dst.H, max32(shapeR+e, 0), layer)
				continue
			}
			fillRoundedRectAt(rr, sdl.Rect{X: originX, Y: originY, W: rect.W, H: rect.H}, dst, shapeR, layer)
		}
	}
	// A large blur or a box beyond the cache size still takes the direct path.
	tw, th := rect.W+2*blur, rect.H+2*blur
	if tw > 0 && th > 0 && tw <= shapeTextureMaxSize && th <= shapeTextureMaxSize {
		key := shapeCacheKey{
			kind:      shapeKindBoxShadow,
			renderer:  r,
			color:     color,
			w:         tw,
			h:         th,
			r:         radius,
			thickness: blur,
		}
		paint := func(rr *sdl.Renderer) {
			drawLayers(rr, blur, blur)
		}
		if drawWebShadowTexture(r, sdl.Rect{X: rect.X - blur, Y: rect.Y - blur, W: tw, H: th}, key, paint) {
			return
		}
	}
	drawLayers(r, rect.X, rect.Y)
}

// webTranslateValue reads the translation part of a CSS transform list.
// translate(), translateX(), translateY() and translate3d() add up in order;
// rotate, scale, skew and matrix are ignored so the box stays upright and
// readable. Lengths come back in CSS px and percentages (of the element's own
// border box) separately; ok is false when nothing in the list translates.
func webTranslateValue(value string, fontPx float64) (x, y, pctX, pctY float64, ok bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "none" {
		return 0, 0, 0, 0, false
	}
	for _, fn := range webCSSSpaceFields(v) {
		open := strings.IndexByte(fn, '(')
		if open <= 0 || !strings.HasSuffix(fn, ")") {
			continue
		}
		name := strings.TrimSpace(fn[:open])
		args := webSplitTopLevel(fn[open+1:len(fn)-1], ',')
		arg := func(i int) (float64, float64, bool) {
			if i >= len(args) {
				return 0, 0, false
			}
			return webTranslateLength(args[i], fontPx)
		}
		switch name {
		case "translate", "translate3d":
			if px, pct, valid := arg(0); valid {
				x, pctX, ok = x+px, pctX+pct, true
			}
			if px, pct, valid := arg(1); valid {
				y, pctY, ok = y+px, pctY+pct, true
			}
		case "translatex":
			if px, pct, valid := arg(0); valid {
				x, pctX, ok = x+px, pctX+pct, true
			}
		case "translatey":
			if px, pct, valid := arg(0); valid {
				y, pctY, ok = y+px, pctY+pct, true
			}
		}
	}
	return x, y, pctX, pctY, ok
}

// webTranslatePropertyValue reads the individual `translate` property: one
// length or percentage for the x axis, an optional second for the y axis
// (`translate: -50% -50%`, the centring idiom Tailwind 4 emits), and a third z
// value the reader has no use for. `none` is no translation.
func webTranslatePropertyValue(value string, fontPx float64) (x, y, pctX, pctY float64, ok bool) {
	fields := webCSSSpaceFields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 3 {
		return 0, 0, 0, 0, false
	}
	if len(fields) == 1 && (fields[0] == "none" || strings.Contains(fields[0], "(")) {
		return 0, 0, 0, 0, false
	}
	if x, pctX, ok = webTranslateLength(fields[0], fontPx); !ok {
		return 0, 0, 0, 0, false
	}
	if len(fields) > 1 {
		if y, pctY, ok = webTranslateLength(fields[1], fontPx); !ok {
			return 0, 0, 0, 0, false
		}
	}
	return x, y, pctX, pctY, true
}

// webTranslateLength reads one translate() argument: a length in CSS px or a
// signed percentage of the element's own box.
func webTranslateLength(value string, fontPx float64) (px, pct float64, ok bool) {
	a := strings.TrimSpace(value)
	if strings.HasSuffix(a, "%") {
		f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(a, "%")), 64)
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, 0, false
		}
		return 0, f, true
	}
	if !webShadowLength(a) {
		return 0, 0, false
	}
	px = webLength(a, fontPx)
	if math.IsNaN(px) || math.IsInf(px, 0) {
		return 0, 0, false
	}
	return px, 0, true
}

// webInsetPercent returns the percentage of a top/right/bottom/left value, or
// 0 when it is a length or auto. A positioned box resolves it against its
// containing block in layoutLayer; webLength alone would read `50%` as half
// the font size.
func webInsetPercent(value string) float64 {
	v := strings.TrimSpace(value)
	if !strings.HasSuffix(v, "%") {
		return 0
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(strings.TrimSuffix(v, "%")), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0
	}
	return f
}

// webInsetPx is one inset in layout pixels: its percentage of extent (the
// containing block's width or height) when it was written as one, else its
// CSS px length.
func webInsetPx(px, pct float64, extent int32, scale float64) int32 {
	if pct != 0 {
		return int32(math.Round(float64(extent) * pct / 100))
	}
	return int32(math.Round(px * scale))
}

// webInsetPercents expands the one-to-four values of an `inset` shorthand
// into top/right/bottom/left percentages, the same way webBoxShorthand
// expands its lengths.
func webInsetPercents(value string) [4]float64 {
	var out [4]float64
	fields := webCSSSpaceFields(value)
	switch len(fields) {
	case 0:
		return out
	case 1:
		p := webInsetPercent(fields[0])
		out = [4]float64{p, p, p, p}
	case 2:
		v, h := webInsetPercent(fields[0]), webInsetPercent(fields[1])
		out = [4]float64{v, h, v, h}
	case 3:
		h := webInsetPercent(fields[1])
		out = [4]float64{webInsetPercent(fields[0]), h, webInsetPercent(fields[2]), h}
	default:
		out = [4]float64{webInsetPercent(fields[0]), webInsetPercent(fields[1]), webInsetPercent(fields[2]), webInsetPercent(fields[3])}
	}
	return out
}

// webMaxTransformTexPx bounds the side of the offscreen surface a rotated or
// scaled layer is composited from: a transform that big covers the screen
// anyway, and the reader has a fixed memory budget.
const webMaxTransformTexPx = 2048

// webTransformIdentity is the matrix a transform list starts from.
var webTransformIdentity = [6]float64{1, 0, 0, 1, 0, 0}

// webMatrixMul composes two 2D affine matrices the way CSS composes a
// transform list: m·n means n is applied to the element first, then m.
func webMatrixMul(m, n [6]float64) [6]float64 {
	return [6]float64{
		m[0]*n[0] + m[2]*n[1],
		m[1]*n[0] + m[3]*n[1],
		m[0]*n[2] + m[2]*n[3],
		m[1]*n[2] + m[3]*n[3],
		m[0]*n[4] + m[2]*n[5] + m[4],
		m[1]*n[4] + m[3]*n[5] + m[5],
	}
}

// webMatrixLinear reports whether a matrix does more than move a box: it
// rotates, scales or skews it, which a translate() cannot express.
func webMatrixLinear(m [6]float64) bool {
	const eps = 1e-6
	return math.Abs(m[0]-1) > eps || math.Abs(m[3]-1) > eps ||
		math.Abs(m[1]) > eps || math.Abs(m[2]) > eps
}

// webTransformMatrix reads a CSS transform list — rotate(), scale(),
// skew()/skewX()/skewY(), matrix(), and the translate() family, which layout
// already moves the box by — into the 2D affine matrix of its linear part, in
// list order. ok is false when the list holds no usable function at all.
func webTransformMatrix(value string, fontPx float64) (m [6]float64, ok bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || v == "none" {
		return webTransformIdentity, false
	}
	m = webTransformIdentity
	seen := false
	for _, fn := range webCSSSpaceFields(v) {
		open := strings.IndexByte(fn, '(')
		if open <= 0 || !strings.HasSuffix(fn, ")") {
			continue
		}
		name := strings.TrimSpace(fn[:open])
		args := webSplitTopLevel(fn[open+1:len(fn)-1], ',')
		num := func(i int) (float64, bool) {
			if i >= len(args) {
				return 0, false
			}
			return webTransformAngleOrNumber(args[i], fontPx)
		}
		var step [6]float64
		valid := true
		switch name {
		case "translate", "translatex", "translatey", "translate3d", "translatez":
			// Layout moves the box for these (HasTranslate); the matrix keeps
			// only what a box cannot express. A translate written inside a
			// matrix() still lands in e and f below.
			continue
		case "rotate", "rotatez":
			ang, ok := num(0)
			if !ok {
				valid = false
				break
			}
			cos, sin := math.Cos(ang), math.Sin(ang)
			step = [6]float64{cos, sin, -sin, cos, 0, 0}
		case "scale":
			sx, okX := num(0)
			sy, okY := num(1)
			if !okX {
				valid = false
				break
			}
			if !okY {
				sy = sx
			}
			step = [6]float64{sx, 0, 0, sy, 0, 0}
		case "scalex", "scaley":
			s, okS := num(0)
			if !okS {
				valid = false
				break
			}
			step = [6]float64{s, 0, 0, 1, 0, 0}
			if name == "scaley" {
				step = [6]float64{1, 0, 0, s, 0, 0}
			}
		case "skew":
			ax, okX := num(0)
			ay, _ := num(1)
			if !okX {
				valid = false
				break
			}
			step = [6]float64{1, math.Tan(ay), math.Tan(ax), 1, 0, 0}
		case "skewx", "skewy":
			a, okA := num(0)
			if !okA {
				valid = false
				break
			}
			step = [6]float64{1, 0, math.Tan(a), 1, 0, 0}
			if name == "skewy" {
				step = [6]float64{1, math.Tan(a), 0, 1, 0, 0}
			}
		case "matrix":
			if len(args) < 6 {
				valid = false
				break
			}
			for i := 0; i < 6; i++ {
				f, okF := webTransformNumber(args[i])
				if !okF {
					valid = false
					break
				}
				step[i] = f
			}
		default:
			// perspective(), rotate3d(), translateZ() and the rest have no 2D
			// footprint here.
			continue
		}
		if !valid {
			continue
		}
		m = webMatrixMul(m, step)
		seen = true
	}
	return m, seen
}

// webTransformOriginValue reads transform-origin: one or two keywords, lengths
// or percentages, or the three/four-value keyword-plus-offset form
// (`left 10px top`, `right 20px bottom 5px`). It returns the origin as
// fractions of the element's border box plus CSS px offsets, which
// webLayerOrigin resolves against the box. ok is false for a value the reader
// cannot place, which leaves CSS's 50% 50% in effect.
func webTransformOriginValue(value string, fontPx float64) (xPct, yPct, xPx, yPx float64, ok bool) {
	fields := webCSSSpaceFields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 0 || len(fields) > 4 {
		return 0, 0, 0, 0, false
	}
	switch fields[0] {
	case "inherit", "initial", "unset", "revert", "revert-layer", "auto", "none":
		return 0, 0, 0, 0, false
	}
	// axis is 1 for a horizontal keyword, 2 for a vertical one and 0 for a
	// length, a percentage or `center`, which name either axis. sign is -1 for
	// `right` and `bottom`: an offset after one of those is measured inward
	// from that edge, so `right 20%` is 80%.
	type originPart struct {
		axis    int
		sign    float64
		pct, px float64
	}
	read := func(f string) (originPart, bool) {
		switch f {
		case "left":
			return originPart{axis: 1, sign: 1, pct: 0}, true
		case "right":
			return originPart{axis: 1, sign: -1, pct: 1}, true
		case "top":
			return originPart{axis: 2, sign: 1, pct: 0}, true
		case "bottom":
			return originPart{axis: 2, sign: -1, pct: 1}, true
		case "center":
			return originPart{sign: 1, pct: 0.5}, true
		}
		px, pct, valid := webTranslateLength(f, fontPx)
		if !valid {
			return originPart{}, false
		}
		return originPart{sign: 1, pct: pct / 100, px: px}, true
	}
	if len(fields) <= 2 {
		first, okFirst := read(fields[0])
		if !okFirst {
			return 0, 0, 0, 0, false
		}
		if len(fields) == 1 {
			// One value names x, or y when it is a vertical keyword; the other
			// axis stays at the middle.
			if first.axis == 2 {
				return 0.5, first.pct, 0, first.px, true
			}
			return first.pct, 0.5, first.px, 0, true
		}
		second, okSecond := read(fields[1])
		if !okSecond {
			return 0, 0, 0, 0, false
		}
		// A vertical keyword may come first (`top left`), and two keywords of
		// one axis (`left right`) name no point.
		if first.axis == 2 && second.axis != 2 {
			first, second = second, first
		}
		if first.axis != 0 && first.axis == second.axis {
			return 0, 0, 0, 0, false
		}
		return first.pct, second.pct, first.px, second.px, true
	}
	// Three or four values: a keyword and an offset per axis.
	var xPart, yPart originPart
	var haveX, haveY bool
	for i := 0; i < len(fields); {
		part, valid := read(fields[i])
		if !valid {
			return 0, 0, 0, 0, false
		}
		i++
		if i < len(fields) && part.axis != 0 {
			if offPct, offPx, valid := webTransformOriginOffset(fields[i], fontPx); valid {
				part.pct, part.px = part.pct+part.sign*offPct, part.px+part.sign*offPx
				i++
			}
		}
		if part.axis == 2 {
			if haveY {
				return 0, 0, 0, 0, false
			}
			yPart, haveY = part, true
			continue
		}
		if haveX {
			return 0, 0, 0, 0, false
		}
		xPart, haveX = part, true
	}
	if !haveX || !haveY {
		return 0, 0, 0, 0, false
	}
	return xPart.pct, yPart.pct, xPart.px, yPart.px, true
}

// webTransformOriginOffset reads one offset of the three/four-value
// transform-origin grammar: a length or percentage added to the keyword before
// it.
func webTransformOriginOffset(value string, fontPx float64) (pct, px float64, ok bool) {
	px, pct, valid := webTranslateLength(value, fontPx)
	if !valid {
		return 0, 0, false
	}
	return pct / 100, px, true
}

// webTransformNumber reads a bare number (a matrix() argument).
func webTransformNumber(value string) (float64, bool) {
	f, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, false
	}
	return f, true
}

// webTransformAngleOrNumber reads a rotate()/skew() angle or a scale() factor:
// `30deg`, `0.5turn`, `100grad`, `1.2rad`, or a plain number.
func webTransformAngleOrNumber(value string, fontPx float64) (float64, bool) {
	a := strings.TrimSpace(value)
	lower := strings.ToLower(a)
	switch {
	case strings.HasSuffix(lower, "deg"):
		f, ok := webTransformNumber(lower[:len(lower)-3])
		return f * math.Pi / 180, ok
	case strings.HasSuffix(lower, "grad"):
		f, ok := webTransformNumber(lower[:len(lower)-4])
		return f * math.Pi / 200, ok
	case strings.HasSuffix(lower, "turn"):
		f, ok := webTransformNumber(lower[:len(lower)-4])
		return f * 2 * math.Pi, ok
	case strings.HasSuffix(lower, "rad"):
		return webTransformNumber(lower[:len(lower)-3])
	}
	return webTransformNumber(a)
}
