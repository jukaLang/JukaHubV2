package main

// webpage_transform3d.go — the reader's 3D compositor: a full 4x4 CSS
// transform pipeline for layers (perspective(), rotateX()/rotateY()/
// rotate3d(), translateZ(), scaleZ()/scale3d(), matrix3d() and the individual
// translate/rotate/scale properties), the CSS `perspective` and
// `perspective-origin` properties that project transformed child layers,
// `transform-style: preserve-3d` chains, `transform-box`, a third
// transform-origin value and `backface-visibility: hidden`.
//
// A 3D-transformed layer paints into the same offscreen surface the 2D
// transform path uses. That surface is then composited through the element's
// 4x4 matrix: a grid of surface points is projected with the perspective
// divide (x/w, y/w) and drawn as a textured triangle mesh through
// SDL_RenderGeometry, so a rotateY() or a perspective() really draws a
// trapezoid and a translateZ() really grows toward the viewer. The layer's
// place in the page flow never moves, exactly as CSS says.

import (
	"math"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// webMat4 is a 4x4 matrix in CSS's column-major order: the element at row r,
// column c is m[c*4+r]. The translation column is m[12..14], and the
// perspective row (which produces the w component) is m[3], m[7], m[11],
// m[15].
type webMat4 [16]float64

func webMat4Identity() webMat4 {
	return webMat4{1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
}

// webMat4Mul composes a·b: b is applied to a point first, then a. CSS
// multiplies a transform list left to right, so the last function in the list
// is applied first.
func webMat4Mul(a, b webMat4) webMat4 {
	var out webMat4
	for c := 0; c < 4; c++ {
		for r := 0; r < 4; r++ {
			out[c*4+r] = a[r]*b[c*4] + a[4+r]*b[c*4+1] + a[8+r]*b[c*4+2] + a[12+r]*b[c*4+3]
		}
	}
	return out
}

func webMat4Translate(x, y, z float64) webMat4 {
	m := webMat4Identity()
	m[12], m[13], m[14] = x, y, z
	return m
}

func webMat4Scale(x, y, z float64) webMat4 {
	m := webMat4Identity()
	m[0], m[5], m[10] = x, y, z
	return m
}

// webMat4Perspective is CSS perspective(d): points at depth z are scaled by
// 1/(1 - z/d), with d in the same unit as the coordinates.
func webMat4Perspective(d float64) webMat4 {
	m := webMat4Identity()
	if d > 0 {
		m[11] = -1 / d
	}
	return m
}

// webMat4Rotate is the axis-angle rotation matrix (Rodrigues). CSS rotates
// about (x, y, z) by angle radians; y points down and z points at the viewer.
func webMat4Rotate(ax, ay, az, angle float64) webMat4 {
	l := math.Sqrt(ax*ax + ay*ay + az*az)
	if l < 1e-12 {
		return webMat4Identity()
	}
	ax, ay, az = ax/l, ay/l, az/l
	s, c := math.Sin(angle), math.Cos(angle)
	t := 1 - c
	m := webMat4Identity()
	m[0] = t*ax*ax + c
	m[1] = t*ax*ay + s*az
	m[2] = t*ax*az - s*ay
	m[4] = t*ax*ay - s*az
	m[5] = t*ay*ay + c
	m[6] = t*ay*az + s*ax
	m[8] = t*ax*az + s*ay
	m[9] = t*ay*az - s*ax
	m[10] = t*az*az + c
	return m
}

func webMat4From2D(m [6]float64) webMat4 {
	return webMat4{m[0], m[1], 0, 0, m[2], m[3], 0, 0, 0, 0, 1, 0, m[4], m[5], 0, 1}
}

// webMat4Linear2D extracts the 2D affine linear part of a matrix that is known
// to lie in the xy plane.
func webMat4Linear2D(m webMat4) [6]float64 {
	return [6]float64{m[0], m[1], m[4], m[5], 0, 0}
}

// webMat4Is2DLinear reports whether m does nothing a 2D affine matrix cannot
// express: no z contribution, no perspective row and no w scaling.
func webMat4Is2DLinear(m webMat4) bool {
	const eps = 1e-9
	return math.Abs(m[2]) < eps && math.Abs(m[6]) < eps && math.Abs(m[8]) < eps &&
		math.Abs(m[9]) < eps && math.Abs(m[10]-1) < eps &&
		math.Abs(m[3]) < eps && math.Abs(m[7]) < eps && math.Abs(m[11]) < eps &&
		math.Abs(m[14]) < eps && math.Abs(m[15]-1) < eps
}

func webMat4IsIdentity(m webMat4) bool {
	const eps = 1e-9
	id := webMat4Identity()
	for i := range m {
		if math.Abs(m[i]-id[i]) > eps {
			return false
		}
	}
	return true
}

// webMat4DeviceScale converts a matrix in CSS px to the layout's device pixel
// scale s: S·M·S⁻¹ with S = diag(s, s, s, 1). Translations grow by s and the
// perspective term (-1/d) divides by s, which is what page zoom does to a 3D
// transform.
func webMat4DeviceScale(m webMat4, s float64) webMat4 {
	if s == 1 || s <= 0 || math.IsNaN(s) || math.IsInf(s, 0) {
		return m
	}
	m[12] *= s
	m[13] *= s
	m[14] *= s
	m[3] /= s
	m[7] /= s
	m[11] /= s
	return m
}

// webMat4About applies m around the point (cx, cy, cz): T(c)·M·T(-c).
func webMat4About(m webMat4, cx, cy, cz float64) webMat4 {
	return webMat4Mul(webMat4Translate(cx, cy, cz), webMat4Mul(m, webMat4Translate(-cx, -cy, -cz)))
}

// webMat4Project maps (x, y, z) through m and divides by w.
func webMat4Project(m webMat4, x, y, z float64) (sx, sy, w float64) {
	px := m[0]*x + m[4]*y + m[8]*z + m[12]
	py := m[1]*x + m[5]*y + m[9]*z + m[13]
	pw := m[3]*x + m[7]*y + m[11]*z + m[15]
	if pw == 0 {
		pw = 1e-9
	}
	return px / pw, py / pw, pw
}

// webMat4LengthArg reads a length argument of a 3D transform function (a z
// translation or a perspective distance): no percentages, since z has no box
// to resolve against.
func webMat4LengthArg(value string, fontPx float64) (float64, bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	if v == "" || strings.Contains(v, "%") || !webShadowLength(v) {
		return 0, false
	}
	px := webLength(v, fontPx)
	if math.IsNaN(px) || math.IsInf(px, 0) {
		return 0, false
	}
	return px, true
}

// webMat4ParseTransform reads a CSS transform list into the full 4x4 matrix
// of its functions, in list order. Translation in x and y stays in layout
// (HasTranslate), exactly as the 2D parser leaves it; translateZ() keeps its
// z part here. ok is false when the list holds no usable function, and
// spatial is true when at least one function leaves the 2D plane (a
// perspective, a rotation about x or y, a z scale, a non-zero z translation
// or a matrix3d()).
func webMat4ParseTransform(value string, fontPx float64) (m webMat4, ok bool, spatial bool) {
	v := strings.ToLower(strings.TrimSpace(value))
	m = webMat4Identity()
	if v == "" || v == "none" {
		return m, false, false
	}
	for _, fn := range webCSSSpaceFields(v) {
		open := strings.IndexByte(fn, '(')
		if open <= 0 || !strings.HasSuffix(fn, ")") {
			continue
		}
		name := strings.TrimSpace(fn[:open])
		args := webSplitTopLevel(fn[open+1:len(fn)-1], ',')
		ang := func(i int) (float64, bool) {
			if i >= len(args) {
				return 0, false
			}
			return webTransformAngleOrNumber(args[i], fontPx)
		}
		num := func(i int) (float64, bool) {
			if i >= len(args) {
				return 0, false
			}
			return webTransformNumber(args[i])
		}
		lng := func(i int) (float64, bool) {
			if i >= len(args) {
				return 0, false
			}
			return webMat4LengthArg(args[i], fontPx)
		}
		step := webMat4Identity()
		stepSpatial := false
		valid := true
		switch name {
		case "translate", "translatex", "translatey":
			// Layout already moves the box by these (webStyle.HasTranslate).
			continue
		case "translatez":
			z, okZ := lng(0)
			if !okZ || z == 0 {
				continue
			}
			step = webMat4Translate(0, 0, z)
			stepSpatial = true
		case "translate3d":
			// x and y are in HasTranslate; keep only the z part here.
			z, okZ := lng(2)
			if !okZ || z == 0 {
				continue
			}
			step = webMat4Translate(0, 0, z)
			stepSpatial = true
		case "rotate", "rotatez":
			a, okA := ang(0)
			if !okA {
				valid = false
				break
			}
			step = webMat4Rotate(0, 0, 1, a)
		case "rotatex", "rotatey":
			a, okA := ang(0)
			if !okA {
				valid = false
				break
			}
			if name == "rotatex" {
				step = webMat4Rotate(1, 0, 0, a)
			} else {
				step = webMat4Rotate(0, 1, 0, a)
			}
			stepSpatial = !webMat4Is2DLinear(step)
		case "rotate3d":
			x, ok1 := num(0)
			y, ok2 := num(1)
			z, ok3 := num(2)
			a, ok4 := ang(3)
			if !ok1 || !ok2 || !ok3 || !ok4 {
				valid = false
				break
			}
			step = webMat4Rotate(x, y, z, a)
			stepSpatial = !webMat4Is2DLinear(step)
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
			step = webMat4Scale(sx, sy, 1)
		case "scalex", "scaley":
			s, okS := num(0)
			if !okS {
				valid = false
				break
			}
			step = webMat4Scale(s, 1, 1)
			if name == "scaley" {
				step = webMat4Scale(1, s, 1)
			}
		case "scalez":
			sz, okS := num(0)
			if !okS {
				valid = false
				break
			}
			step = webMat4Scale(1, 1, sz)
			if sz != 1 {
				stepSpatial = true
			}
		case "scale3d":
			sx, okX := num(0)
			sy, okY := num(1)
			sz, okZ := num(2)
			if !okX || !okY || !okZ {
				valid = false
				break
			}
			step = webMat4Scale(sx, sy, sz)
			if sz != 1 {
				stepSpatial = true
			}
		case "skew":
			ax, okX := ang(0)
			ay, _ := ang(1)
			if !okX {
				valid = false
				break
			}
			step = webMat4{1, math.Tan(ay), 0, 0, math.Tan(ax), 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
		case "skewx", "skewy":
			a, okA := ang(0)
			if !okA {
				valid = false
				break
			}
			t := math.Tan(a)
			step = webMat4{1, 0, 0, 0, t, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
			if name == "skewy" {
				step = webMat4{1, t, 0, 0, 0, 1, 0, 0, 0, 0, 1, 0, 0, 0, 0, 1}
			}
		case "matrix":
			if len(args) < 6 {
				valid = false
				break
			}
			var f [6]float64
			for i := 0; i < 6; i++ {
				v, okV := webTransformNumber(args[i])
				if !okV {
					valid = false
					break
				}
				f[i] = v
			}
			if !valid {
				break
			}
			step = webMat4From2D(f)
		case "matrix3d":
			if len(args) < 16 {
				valid = false
				break
			}
			for i := 0; i < 16; i++ {
				v, okV := webTransformNumber(args[i])
				if !okV {
					valid = false
					break
				}
				step[i] = v
			}
			if !valid {
				break
			}
			stepSpatial = !webMat4Is2DLinear(step)
		case "perspective":
			d, okD := lng(0)
			if !okD || d <= 0 {
				continue
			}
			step = webMat4Perspective(d)
			stepSpatial = true
		default:
			continue
		}
		if !valid {
			continue
		}
		m = webMat4Mul(m, step)
		ok = true
		if stepSpatial {
			spatial = true
		}
	}
	return m, ok, spatial
}

// webRotateProperty3D reads the individual `rotate` property in all its CSS
// Transforms Level 2 forms: an angle about z (`45deg`), an axis keyword and
// an angle (`x 30deg`, `y 0.5turn`) or an axis vector and an angle
// (`1 1 0 45deg`). spatial is true when the rotation leaves the 2D plane.
func webRotateProperty3D(fields []string, fontPx float64) (m webMat4, ok bool, spatial bool) {
	if len(fields) == 0 || fields[0] == "none" {
		return webMat4Identity(), false, false
	}
	var ax, ay, az, angle float64
	var valid bool
	switch len(fields) {
	case 1:
		angle, valid = webTransformAngleOrNumber(fields[0], fontPx)
		az = 1
	case 2:
		switch fields[0] {
		case "x":
			ax = 1
		case "y":
			ay = 1
		case "z":
			az = 1
		default:
			return webMat4Identity(), false, false
		}
		angle, valid = webTransformAngleOrNumber(fields[1], fontPx)
	case 4:
		var okX, okY, okZ bool
		ax, okX = webTransformNumber(fields[0])
		ay, okY = webTransformNumber(fields[1])
		az, okZ = webTransformNumber(fields[2])
		angle, valid = webTransformAngleOrNumber(fields[3], fontPx)
		valid = valid && okX && okY && okZ
	}
	if !valid {
		return webMat4Identity(), false, false
	}
	m = webMat4Rotate(ax, ay, az, angle)
	return m, true, !webMat4Is2DLinear(m)
}

// webTransformOrigin3DValue reads transform-origin including CSS's optional
// third (z) length: `50% 50% 30px`. A value without a z length is the same
// 2-value grammar webTransformOriginValue already reads.
func webTransformOrigin3DValue(value string, fontPx float64) (xPct, yPct, xPx, yPx, zPx float64, ok bool) {
	fields := webCSSSpaceFields(strings.ToLower(strings.TrimSpace(value)))
	if len(fields) == 3 {
		if z, validZ := webMat4LengthArg(fields[2], fontPx); validZ {
			if xp, yp, xpx, ypx, validXY := webTransformOriginValue(fields[0]+" "+fields[1], fontPx); validXY {
				return xp, yp, xpx, ypx, z, true
			}
		}
	}
	xp, yp, xpx, ypx, valid := webTransformOriginValue(value, fontPx)
	return xp, yp, xpx, ypx, 0, valid
}

// webStyleCarriesTransform reports whether st is the element that declares the
// transform, perspective or backface data a layer reads.
func webStyleCarriesTransform(st webStyle) bool {
	return st.HasTransform2D || st.HasTransform3D || st.HasTranslateZ || st.HasPerspective || st.BackfaceHidden ||
		st.PerspectiveOriginSet || st.Preserve3D
}

// webLayerOrigin3D is webLayerOrigin with the optional z origin and
// `transform-box: content-box`/`fill-box`: the point a 3D transform turns
// about, in the layer's own coordinates and device pixels.
func webLayerOrigin3D(doc *webDocument, layout *webLayout, f *webFloat, w, h int32) (ox, oy, oz float64) {
	rect := f.Box
	if rect.W <= 0 || rect.H <= 0 {
		rect = webFloatBorderBox(f, webLayerRootBox(doc, f), w, h)
	}
	xPct, yPct := 0.5, 0.5
	var xPx, yPx, zPx float64
	st := webLayerTransformStyle(doc, f)
	if st.TransformOriginSet {
		xPct, yPct = st.TransformOriginXPct, st.TransformOriginYPct
		xPx, yPx, zPx = st.TransformOriginX, st.TransformOriginY, st.TransformOriginZ
	}
	scale := webCssPixelScale(layout)
	bx, by := float64(rect.X), float64(rect.Y)
	bw, bh := float64(rect.W), float64(rect.H)
	if st.TransformBox == 1 || st.TransformBox == 2 {
		// content-box / fill-box: percentages resolve against the content
		// box inside the padding.
		pl, pr := st.PadLeft*scale, st.PadRight*scale
		pt, pb := st.PadTop*scale, st.PadBot*scale
		if pl+pr < bw && pt+pb < bh {
			bx, by, bw, bh = bx+pl, by+pt, bw-pl-pr, bh-pt-pb
		}
	}
	return bx + xPct*bw + xPx*scale, by + yPct*bh + yPx*scale, zPx * scale
}

// webPerspectiveOriginLocal is the `perspective-origin` point of a layer's
// element in the layer's own coordinates and device pixels (CSS's 50% 50%
// when the page sets none).
func webPerspectiveOriginLocal(doc *webDocument, layout *webLayout, f *webFloat, w, h int32) (float64, float64) {
	rect := f.Box
	if rect.W <= 0 || rect.H <= 0 {
		rect = webFloatBorderBox(f, webLayerRootBox(doc, f), w, h)
	}
	xPct, yPct := 0.5, 0.5
	var xPx, yPx float64
	if st := webLayerTransformStyle(doc, f); st.PerspectiveOriginSet {
		xPct, yPct = st.PerspectiveOriginXPct, st.PerspectiveOriginYPct
		xPx, yPx = st.PerspectiveOriginX, st.PerspectiveOriginY
	}
	scale := webCssPixelScale(layout)
	return float64(rect.X) + xPct*float64(rect.W) + xPx*scale,
		float64(rect.Y) + yPct*float64(rect.H) + yPx*scale
}

// webPerspectiveOriginPoint is the `perspective-origin` point in page
// coordinates: the point a perspective on this element projects children
// toward.
func webPerspectiveOriginPoint(doc *webDocument, layout *webLayout, f *webFloat, w, h int32) (float64, float64) {
	ox, oy := webPerspectiveOriginLocal(doc, layout, f, w, h)
	return float64(f.X) + ox, float64(f.Y) + oy
}

// webOwnMatrix3D builds a layer's own 4x4 transform about its transform-origin
// in layer-local coordinates, scaled to device pixels. A 2D transform under a
// 3D ancestor comes through as its 4x4 form so it can be projected too.
func webOwnMatrix3D(doc *webDocument, layout *webLayout, f *webFloat) (webMat4, bool) {
	st := webLayerTransformStyle(doc, f)
	if !st.HasTransform3D && !(st.HasTransform2D && webMatrixLinear(st.Transform2D)) {
		return webMat4Identity(), false
	}
	m := st.Transform3D
	if !st.HasTransform3D {
		m = webMat4From2D(st.Transform2D)
	}
	w, h := f.W, f.H
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	ox, oy, oz := webLayerOrigin3D(doc, layout, f, w, h)
	return webMat4About(webMat4DeviceScale(m, webCssPixelScale(layout)), ox, oy, oz), true
}

// webLayerHas3D reports whether a layer's own element uses the 3D pipeline.
func webLayerHas3D(doc *webDocument, f *webFloat) bool {
	return webLayerTransformStyle(doc, f).HasTransform3D
}

// webFloatHas3DAncestor reports whether a layer painted at page level has an
// ancestor layer that carries a 3D transform or a `perspective` property, so
// the 3D compositor (not the flat 2D one) must place it.
func webFloatHas3DAncestor(doc *webDocument, layout *webLayout, f *webFloat) bool {
	if doc == nil || layout == nil || f == nil || f.Layer <= 0 || f.Layer > len(doc.Layers) {
		return false
	}
	if f.Nested || f.GroupOf > 0 || f.Pin != webPinNone {
		return false
	}
	idx := f.Layer
	for depth := 0; depth < 32; depth++ {
		parent := doc.Layers[idx-1].parent
		if parent <= 0 || parent > len(doc.Layers) {
			break
		}
		info := &doc.Layers[parent-1]
		idx = parent
		if info.style.HasTransform3D || (info.style.HasPerspective && info.style.Perspective > 0) {
			return true
		}
	}
	return false
}

// webLayerMatrix3D returns the 4x4 matrix a layer is composited through in
// layer-local coordinates (about its transform-origin), or false when the 2D
// pipeline owns the layer. A 2D-transformed layer below a 3D or perspective
// ancestor also comes through here, so its ancestor's projection reaches it.
func webLayerMatrix3D(doc *webDocument, layout *webLayout, f *webFloat) (webMat4, bool) {
	if doc == nil || layout == nil || f == nil {
		return webMat4Identity(), false
	}
	st := webLayerTransformStyle(doc, f)
	if !st.HasTransform3D {
		if !(st.HasTransform2D && webMatrixLinear(st.Transform2D)) || !webFloatHas3DAncestor(doc, layout, f) {
			return webMat4Identity(), false
		}
	}
	return webOwnMatrix3D(doc, layout, f)
}

// webComposeAncestorTransforms3D maps a layer's own 4x4 matrix through every
// transformed or perspective-carrying ancestor layer, each about its own
// origin (or perspective-origin), outermost applied last — the 3D counterpart
// of webComposeAncestorTransforms. A nested layer is already painted inside its
// ancestor's surface and a pinned layer has its own place, so both keep their
// own matrix only.
func webComposeAncestorTransforms3D(doc *webDocument, layout *webLayout, f *webFloat, a webMat4) (webMat4, bool) {
	if doc == nil || layout == nil || f == nil || f.Layer <= 0 || f.Layer > len(doc.Layers) {
		return a, true
	}
	if f.Nested || f.GroupOf > 0 || f.Pin != webPinNone {
		return a, true
	}
	scale := webCssPixelScale(layout)
	idx := f.Layer
	for depth := 0; depth < 32; depth++ {
		parent := doc.Layers[idx-1].parent
		if parent <= 0 || parent > len(doc.Layers) {
			break
		}
		info := &doc.Layers[parent-1]
		idx = parent
		hasXf := info.style.HasTransform3D || (info.style.HasTransform2D && webMatrixLinear(info.style.Transform2D))
		hasPersp := info.style.HasPerspective && info.style.Perspective > 0
		if !hasXf && !hasPersp {
			continue
		}
		pf := webFloatForLayer(layout, parent)
		if pf == nil {
			return a, false
		}
		ph := pf.H
		if ph <= 0 {
			ph = int32(len(pf.Rows)) * layout.RowH
		}
		if hasPersp {
			pox, poy := webPerspectiveOriginPoint(doc, layout, pf, pf.W, ph)
			p := webMat4DeviceScale(webMat4Perspective(info.style.Perspective), scale)
			a = webMat4Mul(webMat4About(p, pox, poy, 0), a)
		}
		if hasXf {
			bcx, bcy, bcz := webLayerOrigin3D(doc, layout, pf, pf.W, ph)
			px, py, pz := float64(pf.X)+bcx, float64(pf.Y)+bcy, float64(pf.ZOffset())+bcz
			var am webMat4
			if info.style.HasTransform3D {
				am = webMat4DeviceScale(info.style.Transform3D, scale)
			} else {
				am = webMat4DeviceScale(webMat4From2D(info.style.Transform2D), scale)
			}
			a = webMat4Mul(webMat4About(am, px, py, pz), a)
		}
	}
	return a, true
}

// ZOffset is always zero for a layer's own plane; it exists so the ancestor
// composition above reads the ancestor's origin z symmetrically with the
// element's own origin.
func (f *webFloat) ZOffset() int32 { return 0 }

// webQuadBackface reports whether a projected quad's winding is reversed (its
// visible side turned away). ok is false when a corner sits behind the eye,
// where the sign of the winding cannot be trusted.
func webQuadBackface(m webMat4, x0, y0, x1, y1 float64) (back, ok bool) {
	p0x, p0y, w0 := webMat4Project(m, x0, y0, 0)
	p1x, p1y, w1 := webMat4Project(m, x1, y0, 0)
	p3x, p3y, w3 := webMat4Project(m, x0, y1, 0)
	if w0 <= 0.01 || w1 <= 0.01 || w3 <= 0.01 {
		return false, false
	}
	area := (p1x-p0x)*(p3y-p0y) - (p1y-p0y)*(p3x-p0x)
	return area < 0, true
}

// webQuadBehindEye reports whether every corner of the quad has w <= 0: the
// whole layer sits behind the perspective plane and paints nothing.
func webQuadBehindEye(m webMat4, x0, y0, x1, y1 float64) bool {
	for _, c := range [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}} {
		if _, _, w := webMat4Project(m, c[0], c[1], 0); w > 0.01 {
			return false
		}
	}
	return true
}

// webDrawSurfaceQuad3D composites a w×h surface through the 4x4 matrix m as a
// textured triangle mesh. An affine projection needs only two triangles; a
// projective one subdivides the surface so the per-triangle interpolation of
// the renderer follows the perspective divide closely (up to 16×16 cells).
// Cells with a corner behind the eye are skipped.
func webDrawSurfaceQuad3D(r *sdl.Renderer, tex *sdl.Texture, w, h int32, m webMat4, alpha uint8) bool {
	if r == nil || tex == nil || w <= 0 || h <= 0 {
		return false
	}
	n := 1
	persp := math.Abs(m[3]) > 1e-9 || math.Abs(m[7]) > 1e-9 || math.Abs(m[11]) > 1e-9
	if persp {
		minX, minY := math.Inf(1), math.Inf(1)
		maxX, maxY := math.Inf(-1), math.Inf(-1)
		for _, c := range [4][2]float64{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}} {
			px, py, pw := webMat4Project(m, c[0], c[1], 0)
			if pw <= 0.01 || math.IsNaN(px) || math.IsNaN(py) {
				continue
			}
			minX, minY = math.Min(minX, px), math.Min(minY, py)
			maxX, maxY = math.Max(maxX, px), math.Max(maxY, py)
		}
		span := math.Max(maxX-minX, maxY-minY)
		if span > 0 && !math.IsInf(span, 0) && !math.IsNaN(span) {
			n = int(math.Ceil(span / 48))
		}
		if n < 4 {
			n = 4
		}
		if n > 16 {
			n = 16
		}
	}
	stride := n + 1
	verts := make([]sdl.Vertex, 0, stride*stride)
	valid := make([]bool, stride*stride)
	for j := 0; j <= n; j++ {
		fy := float64(j) * float64(h) / float64(n)
		tv := float32(j) / float32(n)
		for i := 0; i <= n; i++ {
			fx := float64(i) * float64(w) / float64(n)
			px, py, pw := webMat4Project(m, fx, fy, 0)
			if pw <= 0.02 || math.IsNaN(px) || math.IsNaN(py) || math.IsInf(px, 0) || math.IsInf(py, 0) {
				verts = append(verts, sdl.Vertex{})
				continue
			}
			verts = append(verts, sdl.Vertex{
				Position: sdl.FPoint{X: float32(px), Y: float32(py)},
				Color:    sdl.Color{R: 255, G: 255, B: 255, A: alpha},
				TexCoord: sdl.FPoint{X: float32(i) / float32(n), Y: tv},
			})
			valid[j*stride+i] = true
		}
	}
	idx := make([]int32, 0, n*n*6)
	for j := 0; j < n; j++ {
		for i := 0; i < n; i++ {
			a := j*stride + i
			b := a + 1
			c := a + stride
			d := c + 1
			if !valid[a] || !valid[b] || !valid[c] || !valid[d] {
				continue
			}
			idx = append(idx, int32(a), int32(b), int32(d), int32(a), int32(d), int32(c))
		}
	}
	if len(idx) == 0 {
		return true
	}
	return r.RenderGeometry(tex, verts, idx) == nil
}

// drawWebPerspectiveLayer paints a 3D-transformed layer into its offscreen
// surface and composites that surface through the layer's 4x4 matrix. It is
// the 3D counterpart of drawWebAffineLayer and applies the same surface
// effects (group opacity, filter, clip-path, mask) before compositing.
func drawWebPerspectiveLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, offset int32, m webMat4) bool {
	if r == nil || f == nil || layout == nil || !r.RenderTargetSupported() {
		return false
	}
	w, h := f.W, f.H
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	if w <= 0 || h <= 0 {
		return false
	}
	top := webLayerTop(f, rect, offset)
	// Box-local matrix placed on the page, then carried by every ancestor's
	// own transform and perspective.
	full := webMat4Mul(webMat4Translate(float64(rect.X)+float64(f.X), float64(top), 0), m)
	if composed, ok := webComposeAncestorTransforms3D(doc, layout, f, full); ok {
		full = composed
	}
	if webLayerBackfaceHidden(doc, f) {
		if back, ok := webQuadBackface(full, 0, 0, float64(w), float64(h)); ok && back {
			return true
		}
	}
	if webQuadBehindEye(full, 0, 0, float64(w), float64(h)) {
		return true
	}
	surf, ok := webLayerSurface(r, config, doc, layout, f, w, h)
	if !ok {
		return false
	}
	defer surf.tex.Destroy()
	alpha := uint8(255)
	if f.HasGroupOpacity && f.GroupOpacity < 0.999 {
		if f.GroupOpacity <= 0 {
			return true
		}
		alpha = uint8(math.Round(255 * f.GroupOpacity))
	}
	scale := webCssPixelScale(layout)
	if fi := webFloatFilter(doc, f); fi != "" {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyFilterToTexture(r, surf.tex, surf.w, surf.h, fi, webFloatCurrentColor(doc, f), scale, doc)
			_ = r.SetRenderTarget(prev)
		}
	}
	if cp := webFloatClipPath(doc, f); cp != "" {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyClipPathToTexture(r, surf.tex, surf.w, surf.h, cp)
			_ = r.SetRenderTarget(prev)
		}
	}
	if mask, hasMask := webFloatMask(doc, f); hasMask {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyMaskToTexture(r, surf.tex, surf.w, surf.h, int32(surf.pad[0]), int32(surf.pad[1]), w, h, doc, layout, mask)
			_ = r.SetRenderTarget(prev)
		}
	}
	aff := webMat4Mul(full, webMat4Translate(-surf.pad[0], -surf.pad[1], 0))
	restore := webClipPaint(r, rect, f.Clip, f.HasClip, rect.X, rect.Y-offset)
	defer restore()
	return webDrawSurfaceQuad3D(r, surf.tex, surf.w, surf.h, aff, alpha)
}

// webLayerBackfaceHidden reports `backface-visibility: hidden` for the
// element a layer was made from.
func webLayerBackfaceHidden(doc *webDocument, f *webFloat) bool {
	if doc == nil || f == nil {
		return false
	}
	return webLayerTransformStyle(doc, f).BackfaceHidden
}

// drawWebPerspectiveNestedLayer paints a 3D-transformed child layer inside its
// parent layer's surface: the parent surface already carries the parent's own
// transform, so the child's matrix is applied in that surface's coordinates
// and the parent's `perspective` property, when set, projects the child.
func drawWebPerspectiveNestedLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f, c *webFloat, top int32) bool {
	if r == nil || f == nil || c == nil || layout == nil || !r.RenderTargetSupported() {
		return false
	}
	m, ok := webOwnMatrix3D(doc, layout, c)
	if !ok {
		return false
	}
	cw, ch := c.W, c.H
	if ch <= 0 {
		ch = int32(len(c.Rows)) * layout.RowH
	}
	if cw <= 0 || ch <= 0 {
		return false
	}
	surf, ok := webLayerSurface(r, config, doc, layout, c, cw, ch)
	if !ok {
		return false
	}
	defer surf.tex.Destroy()
	// A projected nested child carries the same surface effects as any other
	// layer: group opacity, filter, clip-path and mask apply before the mesh
	// is composited.
	alpha := uint8(255)
	if c.HasGroupOpacity && c.GroupOpacity < 0.999 {
		if c.GroupOpacity <= 0 {
			return true
		}
		alpha = uint8(math.Round(255 * c.GroupOpacity))
	}
	scale := webCssPixelScale(layout)
	if fi := webFloatFilter(doc, c); fi != "" {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyFilterToTexture(r, surf.tex, surf.w, surf.h, fi, webFloatCurrentColor(doc, c), scale, doc)
			_ = r.SetRenderTarget(prev)
		}
	}
	if cp := webFloatClipPath(doc, c); cp != "" {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyClipPathToTexture(r, surf.tex, surf.w, surf.h, cp)
			_ = r.SetRenderTarget(prev)
		}
	}
	if mask, hasMask := webFloatMask(doc, c); hasMask {
		prev := r.GetRenderTarget()
		if r.SetRenderTarget(surf.tex) == nil {
			webApplyMaskToTexture(r, surf.tex, surf.w, surf.h, int32(surf.pad[0]), int32(surf.pad[1]), cw, ch, doc, layout, mask)
			_ = r.SetRenderTarget(prev)
		}
	}
	px, py := f.X, f.Y
	if pf := webFloatForLayer(layout, f.Layer); pf != nil {
		px, py = pf.X, pf.Y
	}
	offX, offY := float64(rect.X)+float64(f.X)+float64(c.X-px), float64(c.Y-py)+float64(top)
	aff := webMat4Mul(webMat4Translate(offX, offY, 0), m)
	if pst := webLayerTransformStyle(doc, f); pst.HasPerspective && pst.Perspective > 0 {
		fh := f.H
		if fh <= 0 {
			fh = int32(len(f.Rows)) * layout.RowH
		}
		pox, poy := webPerspectiveOriginLocal(doc, layout, f, f.W, fh)
		// The origin is measured in the parent's own box; the surface (or the
		// page) places that box at rect.X/top, shifted by f.X when f is the
		// parent's page float itself (a local copy carries X=0).
		pox += float64(rect.X) + float64(f.X)
		poy += float64(top)
		p := webMat4DeviceScale(webMat4Perspective(pst.Perspective), webCssPixelScale(layout))
		aff = webMat4Mul(webMat4About(p, pox, poy, 0), aff)
	}
	if webLayerBackfaceHidden(doc, c) {
		if back, ok := webQuadBackface(aff, 0, 0, float64(cw), float64(ch)); ok && back {
			return true
		}
	}
	aff = webMat4Mul(aff, webMat4Translate(-surf.pad[0], -surf.pad[1], 0))
	return webDrawSurfaceQuad3D(r, surf.tex, surf.w, surf.h, aff, alpha)
}
