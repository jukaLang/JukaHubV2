package main

// webpage_layers.go — the reader's layering engine: which boxes leave the

// flow, how they stack, and the order a page is painted in.

//

// A browser paints a page as a stack (CSS 2.1 Appendix E): the canvas, then

// positioned boxes with a negative z-index, then the backgrounds and borders

// of the flow in tree order, then floats, then the flow's text and pictures,

// then positioned boxes and sticky bars in z-index order — each positioned

// subtree as one unit, inside the stacking context it belongs to. The reader

// follows that model:

//

//   - An absolutely positioned block is one layer together with everything

//     inside it (webLayerInfo). Its heading, paragraphs and buttons used to

//     stay in the flow while only its own text moved, and the box painted

//     around both halves spanned half the page. The subtree is measured at

//     the layer's width (shrink-to-fit when it has none), painted with its own

//     surfaces and placed at its insets in the nearest positioned ancestor —

//     or, without insets, at its static position: where it would have started

//     in the flow, which a marker block records (layerMarker). Positioned

//     elements inside a layer stay in that layer's flow.

//   - A position: fixed block is a layer pinned to the screen (webFloat.Pin):

//     a site's header bar, bottom navigation or chat button stays where the

//     page put it in the view while the page scrolls under it, and its links

//     are tapped where they are drawn. Only a box too big to pin (taller than

//     the view, or most of it across the whole width) scrolls with the page,

//     and a box covering the whole screen (a modal backdrop, a cookie wall)

//     keeps its content in the flow, where the reader can still read past it.

//   - Every positioned element has a box (webBoxInfo.anchor when it has no

//     surface of its own), so it can be a containing block; a positioned

//     container whose children all left the flow keeps a line of its own

//     (layerSpacer) so it still has a place and a height. A box that

//     establishes containment without positioning — a transform, a filter,

//     contain: paint, and the rest of webContainingBlockProperty — is an

//     anchor too, and a fixed box inside one is held by it instead of the

//     screen (webStyle.ContainsBlock).

//   - An absolutely positioned inline element (a badge, a ribbon, a label over

//     a photo) leaves its line and is a layer too (detachInlineLayer); the

//     line around it goes on as if it were not there.

//   - Layers are ordered by a stacking key: the stacking contexts around them

//     (a positioned ancestor with a z-index, a fixed or sticky one, a

//     translucent or transformed one, one isolated by isolation, a filter, a

//     blend mode, will-change, contain, a clip path or a mask, a flex item

//     with a z-index), then their own z-index, then document order. A

//     z-index: 9999 badge inside a z-index: 1 card no longer covers a

//     z-index: 2 header.

//   - A relatively positioned element of the flow that comes after a layer

//     in that order and overlaps it is painted over it (webLiftPositioned):

//     a hero's `relative z-10` heading over its `absolute inset-0` picture.

//     The element's floats and play cards are lifted with it, as CSS paints

//     them inside its stacking context, and lifted elements that tie paint in

//     document order, so a page paints the same way every load.

//   - Surfaces in the flow paint in tree order (webSortPaintOrder): a

//     section's background goes under the code block inside it, not over it.

//   - CSS floats paint under positioned content, and sticky bars and

//     positioned layers share one z-ordered pass. A sticky element is pinned

//     with everything inside it (a header of logo, menu and buttons, a table's

//     header cells, its positioned and floated children), copied from the

//     laid-out page by box membership (webCollectStickies); it leaves with its

//     containing block, and a bottom-sticky bar sticks to the bottom edge.

//   - Screen-reader-only and off-screen positioned blocks are not painted over

//     the page, and an overflow: hidden containing block — or a box around it

//     — clips its layers (carousels, rounded cards).

//   - Links and form controls inside layers and floats are cursor stops, and a

//     tap goes to the topmost one.

import (
	"math"

	"sort"
	"strings"

	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

// The mix-blend-mode values the layer compositor paints (webStyle.BlendMode).
// Any other value parses as normal, which is how it composited before there was
// a blend at all.
const (
	webBlendNormal = iota
	webBlendMultiply
	webBlendScreen
	webBlendOverlay
	webBlendDarken
	webBlendLighten
	webBlendColorDodge
	webBlendColorBurn
	webBlendHardLight
	webBlendSoftLight
	webBlendDifference
	webBlendExclusion
	webBlendHue
	webBlendSaturation
	webBlendColor
	webBlendLuminosity
)

// webBlendSuppressed is set while a layer is painted into its own surface for a
// mix-blend-mode: the fills inside it keep their own colour, and the blend is
// applied once, to the whole layer, against the backdrop (webBlendLayerPaint).
var webBlendSuppressed bool

// Where a layer goes in the paint order (webFloat.Phase).

const (

	// webLayerAbove is a positioned layer over the flow (z-index 0 or more).

	webLayerAbove uint8 = iota

	// webLayerUnder has a negative z-index in the page's own stacking

	// context: it is painted before the flow's backgrounds.

	webLayerUnder

	// webLayerUnderText has a negative z-index inside a stacking context:

	// over the flow's backgrounds, under its text.

	webLayerUnderText

	// webLayerFloat is a CSS float: over the flow's backgrounds and borders,

	// under its text, its pictures and every positioned layer.

	webLayerFloat
)

// How a position: fixed layer holds to the screen (webFloat.Pin).

const (

	// webPinNone: the layer scrolls with the page.

	webPinNone uint8 = iota

	// webPinTop: Y below the view's top edge.

	webPinTop

	// webPinBottom: Bottom above the view's bottom edge.

	webPinBottom

	// webPinCenter: centred in the view's height (inset: 0; margin: auto).

	webPinCenter
)

const (

	// webMaxLayers bounds the positioned subtrees one page opens. Past it a

	// positioned element's own text is a layer and its children stay in the

	// flow, as they always did.

	webMaxLayers = 400

	// webMaxStickyShare caps a pinned sticky box that spans most of the width

	// at two fifths of the page view: a taller one (a whole column) would

	// cover the page it heads, so it scrolls with the page instead. A narrow

	// one (a side column beside the text) may be taller.

	webMaxStickyShare = 0.4

	// webMaxStickies bounds the sticky elements one page records.

	webMaxStickies = 200

	// webMaxPositioned bounds the relatively positioned elements one page

	// records for lifting (webLiftPositioned); past it they paint with the

	// flow, as they used to.

	webMaxPositioned = 2000
)

// webStaticPos is a layer's static position in page coordinates: where its

// root would have started in the flow, and that flow column's left edge.

type webStaticPos struct {
	X, Y int32
}

// webStickyInfo is one position: sticky element as the parser saw it: its

// style (insets, z-index), its own box and the last box opened inside it

// (its subtree is every box between), the box it may not leave, and its

// place in the document.

type webStickyInfo struct {
	style webStyle

	rootBox int

	lastBox int

	limitBox int

	seq int

	// key is the bar's stacking key: the stacking contexts around it, then

	// its own z-index and place in the document. A sticky bar inside a

	// z-index: 1 card is ordered inside that card's context, so its

	// z-index: 50 does not lift it over a z-index: 2 panel beside the card.

	key webStackKey
}

// webPositionedInfo is one relatively positioned element of the flow: its

// box, the last box opened inside it (its subtree is every box between) and

// its stacking key. CSS paints such an element, everything in it

// included, in the positioned pass in stacking order — over an earlier layer

// it overlaps — which is where layout lifts it (webLiftPositioned).

type webPositionedInfo struct {
	rootBox int

	lastBox int

	key webStackKey
}

// webSuspendedLine is the paragraph an absolutely positioned inline element

// (a badge, a ribbon) interrupted: the element is laid out as a layer of its

// own and the line around it goes on after it as if it were not there

// (webParser.detachInlineLayer). The pending inline edges and list marker are

// the line's, not the layer's.

type webSuspendedLine struct {
	current *webBlock

	space bool

	inlineGroup int

	pendingLead float64

	pendingChipStart float64

	pendingChip bool

	pendingOpens bool

	pendingB string

	pendingBStyle webStyle

	hasPendingBStyle bool

	flushes int
}

// webStackLevel is one participant in a stacking order: a z-index and a
// place in the document (the element's parser sequence). box names the
// element's box when it has one, so a negative child layer can find the flow
// surface of the context that paints it (webLinkNestedLayers).
type webStackLevel struct {
	z     int
	order int
	box   int
}

// webMaxStackLevels bounds the context chain a stacking key records: the

// outermost seven stacking contexts and the element itself. A page nests

// contexts a handful deep, and an outer context decides before an inner one,

// so past this depth the deepest contexts are dropped rather than the chain

// being compressed (which used to reorder layers).

const webMaxStackLevels = 8

// webStackKey orders layers the way nested stacking contexts do. Level 0 is

// what competes at page level: the outermost stacking context around the

// layer, or the layer itself when there is none. A deeper level only orders

// layers inside the same context. The whole chain of contexts is kept,

// outermost first, then the layer itself, so two layers that share an outer

// context are decided by the innermost context they differ in instead of by

// one several levels apart (webStackKey.less).

type webStackKey struct {
	levels [webMaxStackLevels]webStackLevel

	n int
}

// webFreeStackKey is the key of a box outside every stacking context.

func webFreeStackKey(z, order int) webStackKey {

	k := webStackKey{n: 1}

	k.levels[0] = webStackLevel{z: z, order: order}

	return k

}

// less reports whether a is painted before (under) b.

func (a webStackKey) less(b webStackKey) bool {

	i := 0

	for i < a.n && i < b.n {

		if a.levels[i].z != b.levels[i].z {

			return a.levels[i].z < b.levels[i].z

		}

		if a.levels[i].order != b.levels[i].order {

			return a.levels[i].order < b.levels[i].order

		}

		i++

	}

	switch {

	case a.n == b.n:

		return false

	case a.n < b.n:

		// b sits inside a's last element, which is a stacking context: a

		// negative z-index child paints before that context, anything else

		// after it.

		return b.levels[a.n].z >= 0

	default:

		return a.levels[b.n].z < 0

	}

}

// hasPrefix reports whether k's context chain starts with prefix's levels: the

// element of prefix is a stacking context that holds k's element, so k paints

// inside it as one of its descendants. A key never prefixes itself.

func (k webStackKey) hasPrefix(prefix webStackKey) bool {

	if prefix.n == 0 || prefix.n >= k.n {

		return false

	}

	for i := 0; i < prefix.n; i++ {
		// The box names the context for painting; the order it is stacked
		// in is the key itself.
		if k.levels[i].z != prefix.levels[i].z || k.levels[i].order != prefix.levels[i].order {
			return false
		}
	}

	return true

}

// webLayerTranslate is the offset a layer's transform moves it by.

func webLayerTranslate(st webStyle, scale float64, w, h int32) (int32, int32) {

	if !st.HasTranslate {

		return 0, 0

	}

	dx := int32(math.Round(st.TranslateX*scale + st.TranslatePctX*float64(w)/100))

	dy := int32(math.Round(st.TranslateY*scale + st.TranslatePctY*float64(h)/100))

	return dx, dy

}

// webShiftFlowGroupRoot moves the root box's own surface back by the transform

// a flow group is painted with: its text rows are already in the layer's own

// coordinates, and the surface has to start with them.

func webShiftFlowGroupPaints(bgs []webBackgroundPaint, rects []webRect, rootBox int, dx, dy int32) {

	if dx == 0 && dy == 0 {

		return

	}

	for i := range bgs {

		if bgs[i].BoxID == rootBox {

			bgs[i].Rect.X -= dx

			bgs[i].Rect.Y -= dy

		}

	}

	for i := range rects {

		if rects[i].BoxID == rootBox {

			rects[i].Rect.X -= dx

			rects[i].Rect.Y -= dy

		}

	}

}

// webLayerPhaseFor picks a positioned layer's paint pass from its key and its

// own z-index.

func webLayerPhaseFor(key webStackKey, z int, flow bool) uint8 {

	switch {

	case key.n > 0 && key.levels[0].z < 0:

		return webLayerUnder

	case z < 0:

		return webLayerUnderText

	}

	// A stacking context made by a property rather than positioning — a

	// transform, a filter, isolation, will-change, contain, a translucent

	// group — is painted whole, as CSS paints a z-index: 0 layer: after the

	// flow's backgrounds, floats and every line of text, and before the

	// positioned layers with a positive z-index.

	return webLayerAbove

}

// webLayerInfo is what the parser knows about one positioned subtree when

// its root opens: the root's style (insets, width, z-index, translate), how

// many ancestor boxes and flex levels lie outside it, the root's own box and

// its stacking key. Blocks inside carry the layer's number (webBlock.Layer).

type webLayerInfo struct {
	style webStyle

	outerBoxes int

	outerFlex int

	rootBox int

	key webStackKey

	// flexGroup is the flex or grid container the root itself opens (0 when

	// it is a plain block): a layer stretched between its top and bottom

	// insets hands that container its height (layoutLayer).

	flexGroup int

	// parent is the layer this one sits in (0 for one in the page's flow): a

	// close button at the corner of a positioned dialog, a dropdown under a

	// fixed header's menu. It is laid out in its parent's pass, against the

	// boxes that layer measured, and painted with it.

	parent int

	depth int

	// flow marks a layer that is not positioned at all: a stacking context

	// the page created with a transform, a filter, isolation, will-change,

	// contain or opacity. It is laid out where the flow put it and painted

	// whole in the flow's pass, as CSS paints a z-index: 0 layer.

	flow bool

	// inlineDetached marks a flow layer whose subtree held an absolutely or
	// fixed positioned inline element (a badge written as a span). The
	// group's own sub-layout lays such an element out as flow content, so the
	// group is not made at all: webGroupFlowOnly puts its blocks back in the
	// page's flow, which places them the way the page always did.

	inlineDetached bool
}

// noteInlineInGroup marks a group layer that is about to lay out an absolutely
// or fixed positioned inline element as an ordinary run: the group's own
// sub-layout would turn it into flow content and drag the words after it down,
// so webGroupFlowOnly leaves that subtree in the page's flow instead.

func (p *webParser) noteInlineInGroup(st *webStyle) {

	if p == nil || st == nil {

		return

	}

	if st.Position != webPositionAbsolute && st.Position != webPositionFixed {

		return

	}

	if open := p.openLayerIn(len(p.stack)); open > 0 && open <= len(p.doc.Layers) {

		if info := &p.doc.Layers[open-1]; info.flow {

			info.inlineDetached = true

		}

	}

}

// webGroupFlowOnly undoes a group layer whose subtree holds an absolutely or
// fixed positioned inline element (webLayerInfo.inlineDetached). The layer's own
// blocks go back to the page's flow, so that subtree keeps the layout it has
// always had — the inline badge on its line, the text after it unmoved — instead
// of the group's sub-layout turning the badge into flow content.

func webGroupFlowOnly(doc *webDocument) {

	if doc == nil {

		return

	}

	for i := range doc.Layers {

		info := &doc.Layers[i]

		if !info.flow || !info.inlineDetached {

			continue

		}

		info.flow = false

		layer := i + 1

		for bi := range doc.Blocks {

			if doc.Blocks[bi].Layer == layer {

				doc.Blocks[bi].Layer = 0

			}

		}

	}

}

// webLayerGroup is the blocks of one layer, in document order. layer is 0 for

// a lone positioned block that opened no layer (see webMaxLayers).

type webLayerGroup struct {
	layer int

	blocks []webBlock

	// nested are the layers inside this one (webLayerInfo.parent).

	nested []webLayerGroup
}

// webMaxLayerDepth bounds how deep positioned boxes nest as layers of their

// own; deeper ones are laid out in their parent's flow, as every nested one

// used to be.

const webMaxLayerDepth = 4

// --- Parser ------------------------------------------------------------------

// webStyleIsAnchor reports an element the absolutely positioned boxes inside

// it are placed against: a positioned one, or one that establishes a

// containing block through containment — a transform, a filter, contain:

// paint, and the rest of webContainingBlockProperty — even though it is not

// positioned (CSS Position 3 §2, CSS Transforms §3). Such an element always

// gets a box, so layout can find its rectangle.

func webStyleIsAnchor(st *webStyle) bool {

	return st.Position != webPositionStatic || st.Sticky || st.ContainsBlock

}

// webStackingContext reports an element whose box starts a stacking context

// the reader can tell: a positioned box with an integer z-index, any fixed or

// sticky box, a transformed one, one isolated by isolation, a filter, a blend

// mode, will-change, contain, a clip path or a mask (webStyle.Isolate), and a

// translucent one. Opacity is inherited here as the fade a group applies, so

// only the element that set it (its parent's differs) starts the context;

// parent may be nil.

func webStackingContext(st, parent *webStyle) bool {

	switch {

	case st.Position == webPositionFixed || st.Sticky:

		return true

	case st.ZSet && st.Position != webPositionStatic:

		return true

	case st.HasTranslate || st.Isolate:

		return true

	}

	if !st.HasOpacity || st.Opacity >= 0.999 {

		return false

	}

	return parent == nil || !parent.HasOpacity || parent.Opacity != st.Opacity

}

// webLayerBlockLevel mirrors startTag's choice of a block push.

func webLayerBlockLevel(name string, st *webStyle) bool {

	if st.DisplayContents {

		return false

	}

	switch name {

	case "ul", "ol":

		return true

	case "li":

		return !st.DisplayInline

	}

	return (webBlockElement(name) && !st.DisplayInline) || st.DisplayBlock || st.Display >= webDisplayTable

}

// webLayerHiddenBlock reports a positioned block a browser shows nothing of:

// fully transparent, or the visually-hidden idiom — a 1×1 px box (sr-only,

// visually-hidden, screen-reader-text) whose text is for screen readers only.

// The reader used to paint such a heading at its containing block's corner,

// over the page. An inline one stays in its line: it is often the only label

// an icon link has.

func webLayerHiddenBlock(name string, st *webStyle) bool {

	if st.Position != webPositionAbsolute && st.Position != webPositionFixed {

		return false

	}

	if !webLayerBlockLevel(name, st) {

		return false

	}

	if st.HasOpacity && st.Opacity <= 0.01 {

		return true

	}

	if webOffCanvas(st) {

		return true

	}

	// 1×1 px, or 1 px in one direction with overflow hidden (older

	// `.element-invisible` rules set only the height).

	tiny := func(px float64) bool { return px > 0 && px <= 2 }

	clipped := st.OverflowX != 0 || st.OverflowY != 0

	return (tiny(st.Width) && tiny(st.Height)) || (clipped && (tiny(st.Width) || tiny(st.Height)))

}

// webOffCanvas reports a positioned box parked wholly off the screen until a

// script slides it in: a fixed one past the left or top edge — html5test's

// index menu is `position: fixed; left: -240px; width: 220px` with 10px of

// padding — or any one thousands of pixels out (a skip link at -9999px). A

// browser shows nothing of it. Nested inside another positioned box the

// reader lays it out in that box's flow, where its inset is lost, and the

// menu covered a quarter of the page. A translate may bring it back, so a

// box with one is left to layout.

func webOffCanvas(st *webStyle) bool {

	if st.HasTranslate {

		return false

	}

	left := st.HasLeft && st.InsetPct[3] == 0

	top := st.HasTop && st.InsetPct[0] == 0

	if (left && st.Left <= -999) || (top && st.Top <= -999) {

		return true

	}

	if st.Position != webPositionFixed {

		// An absolute box hangs off its containing block, which is rarely

		// at the screen's edge: a badge at left: -30px stays in view.

		return false

	}

	// A drawer slid out by a percentage of its own width: `left: -100%;

	// width: 80%`.

	if st.HasLeft && st.InsetPct[3] < 0 && st.WidthPct > 0 && st.InsetPct[3]+st.WidthPct <= 0 {

		return true

	}

	w, h := st.Width, st.Height

	if st.BoxSizing != 1 {

		w += st.PadLeft + st.PadRight

		h += st.PadTop + st.PadBot

	}

	right := st.HasRight && st.InsetPct[1] == 0 && !st.HasLeft

	return (left && st.Width > 0 && st.Left < 0 && st.Left+w <= 0) ||

		(right && st.Width > 0 && st.Right < 0 && st.Right+w <= 0) ||

		(top && st.Height > 0 && st.Top < 0 && st.Top+h <= 0)

}

// webLayerCoversScreen reports a box that would cover most of the screen: a

// modal backdrop, a cookie wall, an app shell (inset: 0, or most of the

// viewport in both directions).

func webLayerCoversScreen(st *webStyle) bool {

	vw, vh := webMediaViewport()

	tall := (st.HasTop && st.HasBottom) || (vh > 0 && math.Max(st.Height, st.MinHeight) >= vh*0.5)

	wide := (st.HasLeft && st.HasRight) || st.WidthPct >= 80 || (vw > 0 && st.Width >= vw*0.8)

	return tall && wide

}

// wantsLayer decides whether an absolutely or fixed positioned block opens a

// layer for its whole subtree. It does, unless the box covers the screen (a

// modal backdrop, a cookie wall, an app shell: inset: 0 or most of the

// viewport both ways) and is placed against the screen or the page itself —

// a fixed one, or an absolute one with no positioned ancestor (a positioned

// <html> or <body>, a common reset, is the page for this). Such a box has no

// close button the reader can press, so its content stays in the flow where

// it can be read past. Inside a positioned ancestor a covering box is that

// ancestor's overlay and is a layer like any other.

func (p *webParser) wantsLayer(style *webStyle) bool {

	if style.Position != webPositionAbsolute && style.Position != webPositionFixed {

		return false

	}

	if style.Position == webPositionFixed {

		// A fixed box is placed against the screen unless a containment

		// ancestor holds it; only such an ancestor counts here, and then even

		// a screen-sized box is that ancestor's overlay and a layer.

		for i := range p.stack {

			f := &p.stack[i]

			if (f.kind == "block" || f.kind == "list") && f.style.ContainsBlock {

				return true

			}

		}

		return !webLayerCoversScreen(style)

	}

	for i := range p.stack {

		f := &p.stack[i]

		if f.el.tag == "html" || f.el.tag == "body" {

			continue

		}

		if (f.kind == "block" || f.kind == "list") && webStyleIsAnchor(&f.style) {

			return true

		}

	}

	return !webLayerCoversScreen(style)

}

// wantsGroupLayer reports a flow element that starts a stacking context the

// reader paints as one unit: a transform, a filter, isolation, will-change,

// contain or a translucent group. Kind and depth are the frame being pushed.

// The element keeps its place in the flow; what changes is that everything in

// it — its own text, its negative layers, its badges — paints together.

func (p *webParser) wantsGroupLayer(style *webStyle, kind string, depth int) bool {

	if style == nil || kind != "block" && kind != "list" {

		return false

	}

	if style.Position == webPositionAbsolute || style.Position == webPositionFixed || style.Sticky {

		return false

	}

	// A relatively positioned element is lifted into the positioned pass by

	// webLiftPositioned, which owns its words and pictures; taking it as a

	// group as well would move its content out of the flow twice.

	// A relatively positioned element that carries `perspective` is the 3D
	// stage of the layers inside it (`position: relative; perspective:
	// 800px` is the common card-flip pattern): it must be a layer of its own
	// so its perspective projects the positioned children instead of the
	// positioned pass lifting it flat. A perspective box with no height is
	// still rejected below like any other group.
	if style.Position != webPositionStatic && !(style.HasPerspective && style.Perspective > 0) {
		return false
	}

	// An element with opacity < 1 is now a compositing group: its background,
	// border, text and whole subtree paint at full opacity into one offscreen
	// surface, which is then composited once with the element's alpha (the way
	// CSS/Chrome paint an opacity group). Previously it was faded element by
	// element, which double-fades overlapping descendants. A transform already
	// forced a surface, so an opacity+transform element reuses that path.
	// (No early return here: opacity alone qualifies, provided the other
	// conditions below hold.)

	if style.BlendMode != 0 {

		return false

	}

	if style.DisplayContents || style.FloatSide != 0 || style.Invisible {

		return false

	}

	if !webStyleHasBox(*style) && !webStyleHasLayoutBox(*style) {

		return false

	}

	// The group's blocks leave the flow for its layer, so the element's own

	// height is what still holds its place on the page (a group without one

	// would close the gap behind it, unlike CSS).

	if style.Height <= 0 {

		return false

	}

	if p.inHead || p.buttonCtrl != nil || p.textarea != nil || p.selectCtrl != nil {

		return false

	}

	// A flex or grid item is laid out by its container's own pass, which a

	// layer of its own would take it out of.

	if len(p.flexStack) > 0 && p.flexDirectChild(&p.flexStack[len(p.flexStack)-1], depth) {

		return false

	}

	var parent *webStyle

	for i := len(p.stack) - 1; i >= 0; i-- {

		if p.stack[i].kind != "skip" {

			parent = &p.stack[i].style

			break

		}

	}

	if !webStackingContext(style, parent) {

		return false

	}

	// A context as big as the screen is the page's own wrapper (a fade-in

	// `opacity` on <main>, a transform on the scrolling column): the flow

	// already paints it as one run of text, and moving a whole page into a

	// layer would cost every scroll its tiles.

	return !webLayerCoversScreen(style)

}

// openLayerIn returns the layer the first n open elements put new blocks in:

// the innermost positioned subtree among them, or 0 for the flow.

func (p *webParser) openLayerIn(n int) int {

	for i := min(n, len(p.stack)) - 1; i >= 0; i-- {

		if p.stack[i].layer != 0 {

			return p.stack[i].layer

		}

	}

	return 0

}

// layerDepthIn is how many layers nest at the first n open elements.

func (p *webParser) layerDepthIn(n int) int {

	if layer := p.openLayerIn(n); layer > 0 && layer <= len(p.doc.Layers) {

		return p.doc.Layers[layer-1].depth

	}

	return 0

}

// blockFrameSeq is the parser sequence of the element a new block takes its

// style from (nearestBlockStyle's element): its place in document order.

func (p *webParser) blockFrameSeq() int {

	for i := len(p.stack) - 1; i >= 0; i-- {

		if p.stack[i].kind == "block" {

			return p.stack[i].seq

		}

	}

	return 0

}

// newLayer records a positioned subtree whose root is about to be pushed with

// box boxID and sequence seq. The root is not on the stack yet, so the stack

// is exactly its ancestors.

func (p *webParser) newLayer(style webStyle, boxID, seq int) int {

	info := webLayerInfo{style: style, outerBoxes: len(p.boxPath()), outerFlex: len(p.flexStack), rootBox: boxID}

	info.key = p.stackKey(style, seq)

	info.parent = p.openLayerIn(len(p.stack))

	info.depth = p.layerDepthIn(len(p.stack)) + 1

	p.doc.Layers = append(p.doc.Layers, info)

	return len(p.doc.Layers)

}

// newGroupLayer records a stacking context that stays in the flow — a

// transformed, filtered, isolated, contained, will-changed or translucent

// block — as a layer of its own, so Chrome's "paint the context as one unit"

// holds: its layers sort among themselves and nothing of the page slips

// between them. Its place on the page is its static one (webLayerInfo.flow).

func (p *webParser) newGroupLayer(style webStyle, boxID, seq int) int {

	info := webLayerInfo{style: style, outerBoxes: len(p.boxPath()), outerFlex: len(p.flexStack), rootBox: boxID, flow: true}

	info.key = p.stackKey(style, seq)

	info.parent = p.openLayerIn(len(p.stack))

	info.depth = p.layerDepthIn(len(p.stack)) + 1

	p.doc.Layers = append(p.doc.Layers, info)

	return len(p.doc.Layers)

}

// stackKey is the stacking key of an element about to be pushed with

// sequence seq (the stack is exactly its ancestors): the stacking contexts

// around it, in order outermost first, then its own z-index and place in the

// document. A flex or grid item with a z-index is a stacking context too,

// positioned or not, as in CSS.

func (p *webParser) stackKey(style webStyle, seq int) webStackKey {

	var ctx []webStackLevel

	for i := range p.stack {

		f := &p.stack[i]

		var parent *webStyle

		if i > 0 {

			parent = &p.stack[i-1].style

		}

		if f.kind != "skip" && (webStackingContext(&f.style, parent) || (f.flexItem && f.style.ZSet)) {
			ctx = append(ctx, webStackLevel{z: f.style.ZIndex, order: f.seq, box: f.boxID})
		}

	}

	if len(ctx) > webMaxStackLevels-1 {

		// Keep the outermost contexts, which decide the order of every layer

		// beneath them, rather than a sample of the chain.

		ctx = ctx[:webMaxStackLevels-1]

	}

	var key webStackKey

	for _, level := range ctx {

		key.levels[key.n] = level

		key.n++

	}

	key.levels[key.n] = webStackLevel{z: style.ZIndex, order: seq}

	key.n++

	return key

}

// detachesInlineLayer reports an absolutely or fixed positioned inline element

// that CSS takes out of its line (it is blockified, CSS 2.1 §9.7): a "Sale"

// badge on a product card, a ribbon, a duration over a video thumbnail, a

// label over a photo. The reader kept such a span in the text, so the badge

// read as a word before the card. It becomes a layer at its insets in its

// containing block, unless the reader could not place it there or would lose

// something by moving it:

//

//   - a link, a label or a form control keeps its place (a stretched card link

//     is the card's way to its page; its text is often all the link has);

//   - a visually hidden one (1–2 px: sr-only, visually-hidden; or parked

//     far off the page) keeps its place too — it is often the only name an

//     icon link has;

//   - one whose containing block is a positioned inline element (an icon link

//     with position: relative) has no box the reader measures, and would land

//     at some outer box's corner, so it stays in its line;

//   - inside a layer, a form control or a button it stays where it is, as

//     positioned elements inside a layer do.

func (p *webParser) detachesInlineLayer(name string, st *webStyle) bool {

	if st.Position != webPositionAbsolute && st.Position != webPositionFixed {

		return false

	}

	switch name {

	case "a", "label", "button", "input", "select", "textarea", "option", "img", "picture", "svg",

		"video", "audio", "iframe", "object", "embed", "canvas", "br", "wbr", "area", "map":

		return false

	}

	if tiny := func(px float64) bool { return px > 0 && px <= 2 }; tiny(st.Width) || tiny(st.Height) {

		return false

	}

	// The older visually-hidden idiom parks the text far off the page

	// (left: -9999px); it stays a label in its line as well.

	if (st.HasLeft && st.Left <= -500) || (st.HasTop && st.Top <= -500) || (st.HasRight && st.Right <= -500) {

		return false

	}

	if st.HasOpacity && st.Opacity <= 0.01 {

		return false

	}

	if p.buttonCtrl != nil || p.textarea != nil || p.selectCtrl != nil || p.inHead ||
		len(p.doc.Layers) >= webMaxLayers || !p.wantsLayer(st) {
		return false
	}
	// A badge written as an inline element stays in the block of the layer it
	// sits in — unless that layer is a group (a transform, a filter,
	// isolation, contain). A group re-lays its whole subtree from the element
	// stream, where the badge would become an ordinary run and drag the words
	// after it down; keeping its own layer inside the group is both what CSS
	// paints and what holds the card together.
	if open := p.openLayerIn(len(p.stack)); open != 0 &&
		!(open <= len(p.doc.Layers) && p.doc.Layers[open-1].flow) {
		return false
	}

	if st.Position == webPositionAbsolute {

		for i := len(p.stack) - 1; i >= 0; i-- {

			f := &p.stack[i]

			if f.kind == "skip" || f.kind == "contents" || !webStyleIsAnchor(&f.style) {

				continue

			}

			if f.kind != "block" && f.kind != "list" {

				return false

			}

			break

		}

	}

	return true

}

// detachInlineLayer opens a detachesInlineLayer element as a layer without

// ending the line it sits in: the paragraph is set aside, the element's own

// blocks go to its layer, and the paragraph resumes when the element closes

// (resumeLine), so "Only 3 left" around a badge stays one line.

func (p *webParser) detachInlineLayer(el webElement, style webStyle, attrs string, selfClose bool, name string) {

	s := &webSuspendedLine{

		current: p.current, space: p.space, inlineGroup: p.inlineGroup,

		pendingLead: p.pendingLead, pendingChipStart: p.pendingChipStart,

		pendingChip: p.pendingChip, pendingOpens: p.pendingOpens,

		pendingB: p.pendingB, pendingBStyle: p.pendingBStyle, hasPendingBStyle: p.hasPendingBStyle,

		flushes: p.lineFlushes,
	}

	p.current, p.space, p.inlineGroup = nil, false, 0

	p.clearInlineLead()

	p.pendingB, p.pendingBStyle, p.hasPendingBStyle = "", webStyle{}, false

	p.push(el, style, "block", attrs)

	p.stack[len(p.stack)-1].suspended = s

	if selfClose {

		p.endTag(name)

	}

}

// resumeDetachedAbove finishes the detached layers open above stack index i

// (unclosed inside an element that is closing, or at the end of the page):

// each one's last block goes to its layer and its line resumes.

func (p *webParser) resumeDetachedAbove(i int) {

	for k := len(p.stack) - 1; k > i && k >= 0; k-- {

		if s := p.stack[k].suspended; s != nil {

			p.flush()

			p.resumeLine(s)

			p.stack[k].suspended = nil

		}

	}

}

// resumeLine puts back the paragraph a detached layer set aside. The layer's

// own last block has been flushed already.

func (p *webParser) resumeLine(s *webSuspendedLine) {

	if s == nil {

		return

	}

	p.current, p.space, p.inlineGroup = s.current, s.space, s.inlineGroup

	p.pendingLead, p.pendingChipStart = s.pendingLead, s.pendingChipStart

	p.pendingChip, p.pendingOpens = s.pendingChip, s.pendingOpens

	p.pendingB, p.pendingBStyle, p.hasPendingBStyle = s.pendingB, s.pendingBStyle, s.hasPendingBStyle

	p.lineFlushes = s.flushes

}

// webStackingProperty reports a declaration that makes its element a stacking

// context although the reader draws none of its effect (webStyle.Isolate):

// isolation: isolate (Tailwind's `isolate`), a filter or backdrop filter, a

// blend mode, will-change naming such a property, contain: paint/layout,

// perspective, a clip path or a mask. A z-index inside such an element orders

// only what is inside it: a `-z-10` picture in an isolated hero stays over

// the hero's own background instead of going under the page.

func webStackingProperty(name, value string) bool {

	v := strings.ToLower(strings.TrimSpace(value))

	switch v {

	case "", "none", "auto", "normal", "initial", "unset", "inherit", "revert", "revert-layer":

		return false

	}

	switch name {

	case "isolation":

		return v == "isolate"

	case "will-change":

		for _, part := range strings.Split(v, ",") {

			switch strings.TrimSpace(part) {

			case "transform", "opacity", "filter", "backdrop-filter", "perspective", "isolation",

				"mix-blend-mode", "clip-path", "mask", "mask-image", "contain", "translate", "rotate", "scale",

				"backface-visibility", "transform-style", "content-visibility":

				return true

			}

		}

		return false

	case "contain":

		// Only contain: paint (and strict/content, which include paint)

		// establish a stacking context; contain: layout alone does not

		// (CSS Containment §4).

		for _, part := range webCSSSpaceFields(v) {

			switch part {

			case "paint", "strict", "content":

				return true

			}

		}

		return false

	case "content-visibility":

		// content-visibility: auto/hidden implies contain: paint, which

		// establishes a stacking context (CSS Containment §4).

		return v == "auto" || v == "hidden"

	case "backface-visibility":

		// backface-visibility: hidden establishes a stacking context

		// (CSS Transforms §3).

		return v == "hidden"

	case "transform-style":

		// transform-style: preserve-3d establishes a stacking context

		// (CSS Transforms §3).

		return v == "preserve-3d"

	}

	return true

}

// webContainingBlockProperty reports a declaration that makes its element the

// containing block of the absolutely and fixed positioned boxes inside it,

// as CSS does without the element being positioned (CSS Position 3 §2, CSS

// Transforms §3, CSS Containment §2): any transform or individual

// translate/rotate/scale, a filter or backdrop filter, perspective,

// contain: layout/paint/strict/content, will-change naming one of those, and

// content-visibility/container-type (which establish layout containment).

// Opacity, isolation, a blend mode, a clip path and a mask do not: they only

// start a stacking context (webStackingProperty).

func webContainingBlockProperty(name, value string) bool {

	v := strings.ToLower(strings.TrimSpace(value))

	// These two name `auto`/`normal` as a real value, not as "no effect".

	switch name {

	case "content-visibility":

		return v == "auto" || v == "hidden"

	case "container-type":

		return v == "size" || v == "inline-size"

	}

	switch v {

	case "", "none", "auto", "normal", "initial", "unset", "inherit", "revert", "revert-layer", "visible":

		return false

	}

	switch name {

	case "transform", "-webkit-transform", "translate", "rotate", "scale",

		"filter", "-webkit-filter", "backdrop-filter", "-webkit-backdrop-filter", "perspective":

		return true

	case "contain":

		for _, part := range webCSSSpaceFields(v) {

			switch part {

			case "layout", "paint", "strict", "content":

				return true

			}

		}

		return false

	case "will-change":

		for _, part := range strings.Split(v, ",") {

			switch strings.TrimSpace(part) {

			case "transform", "translate", "rotate", "scale", "filter", "backdrop-filter", "perspective", "contain":

				return true

			}

		}

		return false

	}

	return false

}

// layerMarker leaves an empty block in the flow where a layer's root is about

// to open: layout records its place as the layer's static position, which a

// box without insets keeps (CSS's "static position"), so a dropdown or a

// caption without top/left sits where its markup is instead of jumping to its

// containing block's corner. A direct flex or grid item gets none: the

// container drops an empty item, and the layer falls back to that corner.

// layerMarkerSized leaves the marker a layer needs in the flow, and gives it
// the height a group layer still occupies: a group's blocks move into its
// layer, and CSS keeps the element's box in the flow, so without this the text
// after a transformed section would close up behind it.
func (p *webParser) layerMarkerSized(layer, seq int, height float64) {

	if len(p.blocks) >= webMaxBlocks {

		return

	}

	st := p.topStyle()

	if st.TableRole != webTableRoleNone {

		// Inside a table an empty block could read as a cell of its own.

		return

	}

	webResetElementStyle(&st)

	st.Invisible = true

	st.Href, st.Control = "", nil

	if height > 0 {

		st.Height = height

	}

	marker := webBlock{Style: st, LayerMarker: layer, TreeSeq: seq}

	// A layer inside another keeps its static place in that layer's flow.

	marker.Layer = p.openLayerIn(len(p.stack))

	marker.Float = marker.Layer != 0

	marker.ContainerIDs = p.containerPath()

	marker.Boxes = p.boxPath()

	p.tagFlexBlock(&marker, st)

	marker.Details, marker.DetailsShown = p.detailsTag()

	// Inside a floated subtree the place is in the float (webpage_floats.go).

	marker.FloatGroup = p.openFloatIn(len(p.stack))

	p.blocks = append(p.blocks, marker)

}

// newStickyRoot records a position: sticky element about to be pushed with

// box boxID: its subtree is pinned as one bar once laid out. The box it may

// not leave is its nearest enclosing box, or its table for a table cell (none

// found: not recorded, or a header row would stay pinned over whatever

// follows the table).

func (p *webParser) newStickyRoot(style webStyle, boxID, seq int) int {

	if len(p.doc.Stickies) >= webMaxStickies || p.openLayerIn(len(p.stack)) != 0 {

		return 0

	}

	limit := 0

	for i := len(p.stack) - 1; i >= 0; i-- {

		f := &p.stack[i]

		if f.boxID == 0 {

			continue

		}

		if style.TableRole == webTableRoleCell && f.style.TableRole != webTableRoleTable {

			continue

		}

		limit = f.boxID

		break

	}

	if style.TableRole == webTableRoleCell && limit == 0 {

		return 0

	}

	p.doc.Stickies = append(p.doc.Stickies, webStickyInfo{

		style: style, rootBox: boxID, limitBox: limit, seq: seq,

		key: p.stackKey(style, seq),
	})

	return len(p.doc.Stickies)

}

// layerRootIsFrameBox reports whether a layer's paint belongs to the frame at
// stack depth i, which is the case layerSpacer leaves alone. A layer whose root
// is another box (the frame's content all left the flow) needs the frame's own
// line, so its surface reaches the page.
func (p *webParser) layerRootIsFrameBox(layer, i int) bool {
	if p == nil || layer <= 0 || layer > len(p.doc.Layers) || i < 0 || i >= len(p.stack) {
		return true
	}
	root := p.doc.Layers[layer-1].rootBox
	own := p.stack[i].boxID
	if root == 0 {
		return true
	}
	// Without a box of its own the frame is not the box the layer paints, and
	// it needs the line: its surface has no other block to ride on.
	if own == 0 {
		return false
	}
	return root == own
}

// layerSpacer gives a positioned container whose every child left the flow a

// line of its own. CSS still sizes it (its height and min-height) and it is

// the containing block its layers sit in; without a block it took no rows,

// had no rectangle, and its layers fell back to the page's corner. The line is

// one invisible character: it reserves the row and measures the box, and it

// paints nothing — the box's own surface comes from the container pass.

func (p *webParser) layerSpacer(i int) {
	if i < 0 || i >= len(p.stack) || len(p.blocks) >= webMaxBlocks {
		return
	}
	frame := &p.stack[i]
	if frame.style.Position != webPositionRelative && !frame.style.Sticky {
		return
	}
	// A layer opened under this frame is normally the frame's own, and the
	// frame's block paints its box. A layer rooted in a descendant's box is the
	// other shape: the frame's content all left the flow, so it emitted no
	// block and its own background or border would never be painted (a
	// `position:relative` card that holds only an absolutely positioned child).
	// The line below is what gives that box back to the flow.
	if layer := p.openLayerIn(i + 1); layer != 0 && p.layerRootIsFrameBox(layer, i) {
		return
	}

	// A frame that emitted no block at all starts at the end of the list: its
	// content all left the flow, which is the shape this line exists for. Only
	// a frame with its own paint needs it then (a plain wrapper draws nothing).
	start := frame.blockStart
	if start < 0 {
		start = 0
	}
	if start > len(p.blocks) {
		start = len(p.blocks)
	}
	if start == len(p.blocks) && !webStyleHasOwnPaint(&frame.style) {

		return

	}

	layers := 0

	for k := start; k < len(p.blocks); k++ {

		b := &p.blocks[k]

		switch {

		case b.Layer > 0 && b.Layer <= len(p.doc.Layers):

			// A fixed layer holds to the screen, not to this container.

			if p.doc.Layers[b.Layer-1].style.Position != webPositionFixed {

				layers++

			}

		case b.LayerMarker != 0:

			// A marker reserves the place a layer would have had; it paints
			// nothing and it is not content either.

		case b.Layer == 0:

			// A lone positioned block that opened no layer of its own — an

			// absolutely positioned picture (`picture img{position:absolute;

			// inset:0}`, a news card's cover) — left the flow as well. It used

			// to read as content, so a frame holding nothing but its picture

			// measured no box at all: the picture then anchored to the page,

			// drew as wide as the column and covered the card's own headline.

			if !webBlockOutsideFlow(b) {

				return

			}

			if b.Style.Position != webPositionFixed {

				layers++

			}

		}

	}

	// No block below the frame at all is the shape this line exists for: its
	// content left the flow, so nothing else paints its box. Only a box that is
	// sized on its own gets the line then: with no height of its own an empty
	// container is nothing but its padding in CSS, and a line would move the
	// page it sits in.
	if layers == 0 {
		st := frame.style
		sized := st.Height > 0 || st.MinHeight > 0 || st.AspectRatio > 0
		if !sized || !webStyleHasOwnPaint(&st) {

			return

		}
	}

	st := frame.style
	webResetElementStyle(&st)
	// The line carries the container's own surface, so its paint fields stay:
	// only the character is invisible. Before this, a positioned box whose
	// content all left the flow had no block of its own, so it never painted
	// its background or border - the page showed through it.
	st.Invisible = false
	st.Href, st.Control = "", nil

	// The container's own ratio still sizes the line: a frame that holds

	// nothing but its cover picture reserves the 16:9 box it is on the page

	// (`aspect-ratio` on a media wrapper), and its picture fills that.

	if frame.style.AspectRatio > 0 && frame.style.Height <= 0 && frame.style.MinHeight <= 0 {

		st.AspectRatio = frame.style.AspectRatio

	}

	textStyle := frame.style
	webResetElementStyle(&textStyle)
	textStyle.Invisible = true
	textStyle.Color = sdl.Color{}
	spacer := webBlock{Style: st, Runs: []webRun{{Text: ".", Style: textStyle}}, TreeSeq: frame.seq}
	spacer.HasBg, spacer.Background = st.HasBg, st.Background
	if frame.style.HasGradient && frame.style.Gradient != nil {
		spacer.HasGradient, spacer.Gradient = true, *frame.style.Gradient
	}
	spacer.BorderLeft, spacer.BorderRight = st.BorderLeft, st.BorderRight
	spacer.BorderTop, spacer.BorderBottom = st.BorderTop, st.BorderBottom
	spacer.BoxBorder, spacer.BorderStyle = st.BoxBorder, st.BorderStyle
	spacer.BorderWidth, spacer.BorderSideWidth = st.BorderWidth, st.BorderSideWidth
	spacer.BorderSideStyle, spacer.BorderSideStyleSet = st.BorderSideStyle, st.BorderSideStyleSet
	spacer.BorderColor, spacer.HasBorderColor = st.BorderColor, st.HasBorderColor
	spacer.BorderSideColor, spacer.BorderSideHasColor = st.BorderSideColor, st.BorderSideHasColor

	for k := 0; k <= i; k++ {

		if id := p.stack[k].containerID; id != 0 {

			spacer.ContainerIDs = append(spacer.ContainerIDs, id)

		}

		if id := p.stack[k].boxID; id != 0 {

			spacer.Boxes = append(spacer.Boxes, id)

		}

	}

	if n := len(spacer.Boxes); n > 0 {

		spacer.BoxOwner = spacer.Boxes[n-1]

	}

	p.tagFlexBlock(&spacer, st)

	spacer.Details, spacer.DetailsShown = p.detailsTag()

	spacer.FloatGroup = p.openFloatIn(i + 1)
	p.blocks = append(p.blocks, spacer)

}

// webBlockOutsideFlow reports a block that takes no line of its container's

// flow although it opened no layer: a positioned block whose own text stayed

// in the page (a covering overlay), or a lone positioned picture. Such a

// block still leaves the box around it empty, so a positioned container whose

// only children are these still needs its own line (layerSpacer).

func webBlockOutsideFlow(b *webBlock) bool {

	if b == nil || !b.Float || len(b.Runs) > 0 && !b.Image {

		return false

	}

	return b.Style.Position == webPositionAbsolute || b.Style.Position == webPositionFixed

}

// --- Layout ------------------------------------------------------------------

// layoutLayers lays out every positioned subtree and parks it in the layer

// list, then puts all layers (CSS floats included) in paint order. Layers

// take no room in the flow; the page only grows when one reaches past its

// last line.

func (l *webLayouter) layoutLayers(blocks []webBlock, padX, contentW int32) {

	if l == nil || l.layout == nil {

		return

	}

	// The flow rows are final now: layer positioning can use the page-wide
	// boxFlow scan instead of rescanning the rows for every containing block.
	l.boxFlowReady = true

	if l.rowH > 0 {

		pageH := int32(len(l.layout.Rows)) * l.rowH

		// Count each layer's float blocks first, so every group's block slice
		// is allocated at its exact size once. Appending a large webBlock one
		// at a time made append grow and re-copy the slice, which spent both
		// allocation and GC time on a heavy page.
		counts := make(map[int]int, 16)
		lone := 0
		for i := range blocks {
			b := &blocks[i]
			if b.Hidden() || !b.Float {
				continue
			}
			if b.Layer == 0 {
				lone++
				continue
			}
			counts[b.Layer]++
		}
		var groups []webLayerGroup
		groups = make([]webLayerGroup, 0, len(counts)+lone)
		index := make(map[int]int, len(counts)+8)
		for i := range blocks {
			b := &blocks[i]
			if b.Hidden() || !b.Float {
				continue
			}
			if b.Layer == 0 {
				g := webLayerGroup{blocks: make([]webBlock, 1)}
				g.blocks[0] = *b
				groups = append(groups, g)
				continue
			}
			if gi, ok := index[b.Layer]; ok {
				groups[gi].blocks = append(groups[gi].blocks, *b)
				continue
			}
			index[b.Layer] = len(groups)
			g := webLayerGroup{layer: b.Layer, blocks: make([]webBlock, 0, counts[b.Layer])}
			g.blocks = append(g.blocks, *b)
			groups = append(groups, g)
		}

		// A layer whose box emits no paint blocks at all — an isolating ancestor
		// whose only paint is its own background or border, with nothing inside
		// it — forms no group above, so it was never laid out and painted
		// nothing. It still owns a surface, so give it a group of its own;
		// layoutLayer builds a root paint block for it (syntheticLayerBlocks).
		if l.doc != nil {
			for li := range l.doc.Layers {
				idx := li + 1
				if _, ok := index[idx]; ok {
					continue
				}
				index[idx] = len(groups)
				groups = append(groups, webLayerGroup{layer: idx})
			}
		}
		bottom, parked := int32(0), pageH
		for _, g := range l.nestLayerGroups(groups, index) {
			bottom = max(bottom, l.layoutLayer(g, padX, contentW, pageH, &parked, nil))
		}

		// The page grows by two screens at most: a dropdown or caption that

		// hangs past the last line stays reachable, a decoration parked far

		// below does not add a blank tail.

		if _, vh := webMediaViewport(); vh > 0 {

			bottom = min(bottom, pageH+int32(2*vh*l.baseSize/16))

		}

		for int32(len(l.layout.Rows))*l.rowH < bottom && len(l.layout.Rows) < webMaxRows {

			idx := int32(len(l.layout.Rows))

			l.layout.Rows = append(l.layout.Rows, webRow{Y: idx * l.rowH})

		}

		l.layout.Height = int32(len(l.layout.Rows)) * l.rowH

	}

	// The pass first, then the stacking key: z-index at each level of the
	// context chain, and — for entries that tie on z-index, which is where a
	// positioned sibling meets a group — the pre-order document position of
	// the element the layer was made from (webStackKey.less). Insertion order
	// never decides a tie, so a group is never moved by where the flow
	// happens to reach it.
	sort.SliceStable(l.layout.Floats, func(i, j int) bool {
		a, b := &l.layout.Floats[i], &l.layout.Floats[j]
		if a.Phase != b.Phase {
			return a.Phase < b.Phase
		}
		return a.Key.less(b.Key)
	})
}

// adoptChildKey puts a float inside the layer into the layer's paint pass. A

// CSS float is part of the layer's stacking context. A pinned bar paints as

// one unit with everything in it, because its whole subtree moves with it, and
// each child keeps its own key, so its z-index still orders it inside the bar. A

// negative z-index layer inside a stacking context paints with it: the reader

// paints a context as one unit — its surface and its text are one float — so

// the child is painted inside that float (webFloat.Nested), over the surface

// and under the text, which is where CSS stacks it.

// A positive layer inside a negative one joins that pass too, but keeps its

// own key, so its z-index still orders it against its siblings (the chain

// already sorts it after the layer's surface). Inside a positioned box that

// starts no stacking context a negative child keeps its pass and paints

// before the box, as CSS puts a negative-z layer under the flow's content.

func (f *webFloat) adoptChildKey(sf *webFloat) {

	if sf.Phase == webLayerFloat {

		sf.Phase, sf.Key = f.Phase, f.Key

		return

	}

	if f.Pin != webPinNone {

		// A pinned bar paints as one unit with everything in it, but a child

		// that names the bar in its key keeps that key: the bar's own float is

		// its shortest prefix, so webStackKey.less still paints the child after

		// the bar, and its z-index orders it inside the bar. A negative child

		// keeps it too, and the link pass finds the bar from that key and

		// paints the child in its surface pass. Flattening the key onto the

		// bar's gave a z-index:2 badge inside a z-index:-1 layer the bar's own

		// place, so it painted over the bar's words whatever its z-index said

		// (TestBrowserHeadlessPositiveLayerKeepsTheBarsTextOnTop). The child

		// keeps its place on screen as well: its insets were resolved against

		// the pinned bar above.

		if sf.Key.hasPrefix(f.Key) {

			return

		}

		sf.Phase, sf.Key = f.Phase, f.Key

		return

	}

	if !sf.Key.hasPrefix(f.Key) {

		return

	}

	switch {

	case sf.Phase != webLayerAbove:

		// A negative child is painted with its context: inside the context's

		// own layer, after its background and before its content (CSS). Its

		// key stays the child's, so the link pass finds the layer and two

		// such children still order by their z-index.

		sf.Phase = f.Phase

	case f.Phase != webLayerAbove:

		// A positive child of a negative layer stays in that layer's pass

		// but keeps its key: two children still order by their z-index.

		sf.Phase = f.Phase

	}

}

// nestLayerGroups puts each layer's group inside the group of the layer it

// sits in (webLayerInfo.parent), so it is laid out in that layer's pass; a

// group whose parent laid nothing out is placed on the page like any other.

// index maps a layer to its group.

func (l *webLayouter) nestLayerGroups(groups []webLayerGroup, index map[int]int) []webLayerGroup {

	if l.doc == nil {

		return groups

	}

	children := make(map[int][]int)

	roots := make([]int, 0, len(groups))

	for i := range groups {

		parent := 0

		if layer := groups[i].layer; layer > 0 && layer <= len(l.doc.Layers) {

			parent = l.doc.Layers[layer-1].parent

		}

		if pi, ok := index[parent]; parent != 0 && ok && pi != i {

			children[pi] = append(children[pi], i)

			continue

		}

		roots = append(roots, i)

	}

	if len(children) == 0 {

		return groups

	}

	var build func(i, depth int) webLayerGroup

	build = func(i, depth int) webLayerGroup {

		g := groups[i]

		if depth <= webMaxLayerDepth {

			for _, c := range children[i] {

				g.nested = append(g.nested, build(c, depth+1))

			}

		}

		return g

	}

	out := make([]webLayerGroup, 0, len(roots))

	for _, i := range roots {

		out = append(out, build(i, 0))

	}

	return out

}

// layoutLayer measures one positioned subtree (or one lone positioned block),

// places it against its containing block and adds it to the layer list. It

// returns the page y of the layer's bottom edge, or 0 when nothing was placed.

// parked is where the next box placed against the page's bottom goes: after

// the last line, one below the other, so a cookie bar covers no text.

// contain is the box of the layer that holds this one when it is a group's
// nested layer, and nil otherwise: a position:fixed layer inside a transformed,
// filtered or contained ancestor is held by that ancestor, and the ancestor may
// hold no text, so no run measures a rect for it.
func (l *webLayouter) layoutLayer(g webLayerGroup, padX, contentW, pageH int32, parked *int32, contain *sdl.Rect) int32 {
	if len(g.blocks) == 0 {
		// A layer whose box emitted no paint blocks of its own (an isolating
		// ancestor whose only paint is its own background or border): build
		// the one block that carries its root box, so it is placed and its own
		// paint is built exactly as a non-isolating box's would be.
		g.blocks = l.syntheticLayerBlocks(g.layer)
		if len(g.blocks) == 0 {
			return 0
		}
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	first := &g.blocks[0]

	var info webLayerInfo

	layered := g.layer > 0 && l.doc != nil && g.layer <= len(l.doc.Layers)

	if layered {

		info = l.doc.Layers[g.layer-1]

	} else {

		info = webLayerInfo{style: first.Style, outerBoxes: len(first.Boxes), key: webFreeStackKey(first.ZIndex, first.TreeSeq)}

		// A positioned picture's block owns the box of the element around it

		// (ensureBlock built it there), not a box of its own: keep that wrapper

		// in the anchor chain. This is the second half of addImageElement's

		// positioned-image case (webpage_inline.go), which turns the picture

		// into this lone layer; dropping the wrapper here placed Wikipedia's

		// absolutely positioned globe against the page, not the wordmark block.

		if first.OwnsBox && !first.Image && info.outerBoxes > 0 {

			info.outerBoxes--

		}

		if first.Image {

			// An image block's style is the picture's; its own fields hold

			// the positioned element's insets and z-index.

			s := &info.style

			s.Top, s.Right, s.Bottom, s.Left = first.PosTop, first.PosRight, first.PosBottom, first.PosLeft

			s.HasTop, s.HasRight, s.HasBottom, s.HasLeft = first.HasTop, first.HasRight, first.HasBottom, first.HasLeft

			s.ZIndex = first.ZIndex

		}

	}

	st := info.style

	pageW := contentW + 2*padX

	// The containing block is found from a block that carries the root's

	// whole box chain (a table's row marker or a rule carries none).

	for i := range g.blocks {

		if len(g.blocks[i].Boxes) >= info.outerBoxes {

			first = &g.blocks[i]

			break

		}

	}

	anchor, onPage, clip, hasClip, contained := l.layerAnchor(first, info, padX, contentW, pageH, contain)

	if layered && info.parent != 0 {

		// Inside another layer the containing block is that layer's box, never

		// the page: a caption at `bottom: 0` sits at its card's foot, not after

		// it.

		onPage = false

	}

	// The layer's width: authored, stretched between two insets, or shrunk

	// to its widest line within the room its inset leaves.

	insetL := webInsetPx(st.Left, st.InsetPct[3], anchor.W, scale)

	insetR := webInsetPx(st.Right, st.InsetPct[1], anchor.W, scale)

	stretch := st.Width <= 0 && st.WidthPct <= 0 && st.HasLeft && st.HasRight

	var w int32

	switch {

	case st.WidthPct > 0:

		w = int32(math.Round(float64(anchor.W) * st.WidthPct / 100))

	case st.Width > 0:

		w = int32(math.Round(st.Width * scale))

	case stretch:

		w = anchor.W - insetL - insetR

	default:

		room := anchor.W

		switch {

		case st.HasLeft:

			room -= insetL

		case st.HasRight:

			room -= insetR

		}

		if room < 60 {

			room = min32(60, pageW)

		}

		w = l.intrinsicContainerWidth(g.blocks)

		if w > 0 && !(first.OwnsBox && info.rootBox != 0 && first.BoxOwner == info.rootBox) {

			// The text sits in the root's children, so the root's own

			// padding is not in their measure yet.

			w += int32(math.Round((st.Indent + st.IndentRight) * scale))

		}

		if w <= 0 || w > room {

			w = room

		}

	}

	if maxW := webConstraintLength(st.MaxWidth, st.MaxWidthPct, anchor.W, scale); maxW > 0 && float64(w)/scale > maxW {

		w = int32(math.Round(maxW * scale))

	}

	if minW := webConstraintLength(st.MinWidth, st.MinWidthPct, anchor.W, scale); minW > 0 && float64(w)/scale < minW {

		w = int32(math.Round(minW * scale))

	}

	if !stretch {

		// A box narrower than its longest word would set a letter a line.

		if floor := min32(60, l.intrinsicMinContentWidth(g.blocks)); w < floor {

			w = floor

		}

	}

	w = min32(max32(w, 1), pageW)

	// The subtree is laid out at that width, as ordinary flow inside the

	// layer. The root's width was spent above, so its own box keeps only its

	// padding; the flex containers outside the layer are not its parents.

	// g.blocks is this layer's own copy of its blocks (layoutLayers built it
	// for this group, and no other group shares the backing array), so the
	// per-layer style adjustments below can edit it in place instead of
	// copying every block again. A webBlock is large, and copying all of a
	// heavy page's blocks once per layer spent a lot of allocation and GC time.
	blocks := g.blocks

	for i := range blocks {

		b := &blocks[i]

		// An image block's style is the picture's own, never the root's.

		if !b.Image && (!layered || (b.OwnsBox && b.BoxOwner == info.rootBox)) {

			b.Width, b.WidthPct = 0, 0

			b.Style.Width, b.Style.WidthPct = 0, 0

			b.Style.MinWidth, b.Style.MaxWidth = 0, 0

			b.Style.MinWidthPct, b.Style.MaxWidthPct = 0, 0

			b.Style.MarginLeftAuto, b.Style.MarginRightAuto = false, false

		}

		if !layered {

			continue

		}

		if info.flow {

			// A flow group's transform moves the layer as a whole (below); its

			// content must not be shifted a second time.

			for _, id := range b.Boxes {

				if id == info.rootBox {

					b.Style.HasTranslate = false

					b.Style.TranslateX, b.Style.TranslateY = 0, 0

					b.Style.TranslatePctX, b.Style.TranslatePctY = 0, 0

					break

				}

			}

		}

		b.Float = false

		l.reanchorLayerFlex(b, info)

	}

	// An absolute box held by both its top and its bottom inset, with no

	// height of its own, is as tall as the room between them (inset: 0): an

	// overlay over its photo card, a scrim, a side rail. Its own flex or grid

	// container is given that height, so its content sits where the box puts

	// it — the caption at the foot of the photo, the play button in the middle

	// (it used to hang at the top) — and its surface fills the room below.

	roomH := int32(0)
	// A fixed box held by a containment ancestor is sized by that ancestor,
	// exactly as an absolute box is by its containing block. A screen-fixed
	// box's insets measure the viewport, which roomH does not model.
	heldByContainingBlock := st.Position == webPositionAbsolute ||
		(st.Position == webPositionFixed && contained)
	if layered && heldByContainingBlock && st.HasTop && st.HasBottom && st.Height <= 0 &&
		!(st.MarginTopAuto && st.MarginBotAuto) {

		roomH = anchor.H - webInsetPx(st.Top, st.InsetPct[0], anchor.H, scale) - webInsetPx(st.Bottom, st.InsetPct[2], anchor.H, scale)

		if css := float64(roomH)/scale - st.PadTop - st.PadBot; css > 0 && info.flexGroup != 0 {

			for i := range blocks {

				if blocks[i].FlexGroup == info.flexGroup && css > blocks[i].FlexHeight {

					blocks[i].FlexHeight = css

				}

			}

		}

		// A box that is only a picture (`absolute inset-0` around an `h-full

		// w-full object-cover` image: a hero's or a card's backdrop) fills its

		// room with it, cropped as its object-fit says. The picture's own

		// height: 100% was lost on the way (the box had no definite height

		// while the page was read), so it used to keep its natural height and

		// end above the hero's foot or hang past it. A room of a line or two

		// (a box only a spacer measures) keeps the natural size.

		if css := float64(roomH)/scale - st.PadTop - st.PadBot; css > 0 && roomH >= 3*l.rowH {

			picture := -1

			for i := range blocks {

				b := &blocks[i]

				switch {

				case b.Image && picture < 0 && b.Style.Height <= 0:

					picture = i

				case b.Image || webBlockHasText(b):

					picture = -2

				}

				if picture == -2 {

					break

				}

			}

			if picture >= 0 {

				im := &blocks[picture].Style

				im.Height = css

				if im.Width <= 0 && im.WidthPct <= 0 {

					im.WidthPct = 100

				}

			}

		}

	}

	sub := &webLayout{RowH: l.rowH, BaseSize: l.baseSize}

	sl := &webLayouter{

		doc: l.doc, layout: sub, rowH: l.rowH, baseSize: l.baseSize, fontAt: l.fontAt, fontAtStyle: l.fontAtStyle,

		spaceWidths: l.spaceWidths, sanitized: l.sanitized,

		containerSizes: l.containerSizes, containerRows: make(map[int]webContainerRowSpan),
		boxTopReserved: l.boxTopReserved,
	}

	if layered {

		sl.constraintSkip = info.outerBoxes

		sl.boxFloor = info.rootBox

		if root, ok := l.doc.Boxes[info.rootBox]; ok && info.rootBox != 0 {

			root.style.Width, root.style.WidthPct = 0, 0

			root.style.MinWidth, root.style.MaxWidth = 0, 0

			root.style.MinWidthPct, root.style.MaxWidthPct = 0, 0

			root.style.MarginLeftAuto, root.style.MarginRightAuto = false, false

			if info.flow {

				// A flow group's transform moves the whole layer (below); the

				// sub-layout must not move its content a second time.

				root.style.HasTranslate = false

				root.style.TranslateX, root.style.TranslateY = 0, 0

				root.style.TranslatePctX, root.style.TranslatePctY = 0, 0

			}

			sl.boxOverride = map[int]webBoxInfo{info.rootBox: root}

		}

		sl.layoutBlocks(blocks, 0, w)

		if info.rootBox != 0 {

			// The layer's own cards and its root's surface, painted inside

			// the layer; the page's container pass leaves layers alone.

			sl.paintContainerBoxes()

		}

	} else {

		sl.constraintSkip = l.constraintSkip

		sl.layoutBlocksFlat(blocks, 0, w)

	}

	l.absorbContainerRows(sl.containerRows)

	if info.rootBox != 0 && l.doc != nil {
		if b, ok := l.doc.Boxes[info.rootBox]; ok && (!webPaintHasBoxBackgrounds(sub, info.rootBox) || !webPaintHasBoxEdges(sub, info.rootBox)) {
			// A box stretched between opposite insets takes its size from the
			// containing block: `inset: 0` over a hero card, a scrim, an overlay
			// with no width or height of its own. The layout already resolved
			// that size (w, roomH) — pass it, or the surface had nothing to
			// paint and the whole overlay vanished.
			ownW, ownH := int32(0), int32(0)
			if stretch {
				ownW = w
			}
			if roomH > 0 && st.Height <= 0 {
				ownH = roomH
			}
			webLayerOwnPaint(l.doc, b.style, l.layout, sub, info.rootBox, ownW, ownH)
		}
	}
	if len(sub.Rows) == 0 && len(sub.Rects) == 0 && len(sub.Images) == 0 && len(sub.Backgrounds) == 0 && len(sub.Videos) == 0 &&
		len(g.nested) == 0 {
		return 0
	}

	webSortPaintOrder(sub)

	h := webLayerExtent(sub)

	if h <= 0 {

		h = l.rowH

	}

	if roomH > h {

		webStretchLayerSurface(sub, info.rootBox, h, roomH)

		h = roomH

	}

	// The layers inside this one: placed against the boxes this layer just

	// measured (its root, a positioned card in it), they become floats of its

	// sub-layout, which follow it below — moved with it, painted over it.

	if len(g.nested) > 0 {

		parkedIn := h

		// A transformed, filtered or contained ancestor is the containing
		// block of the fixed layers inside it; an opacity or isolation group
		// is not, so only a group with ContainsBlock hands its box over. The
		// ancestor's text may measure no rect (a wrapper that holds only a
		// covering overlay), and the child starts at the padding edge of the
		// box, not its border edge.
		var contain *sdl.Rect
		if st.ContainsBlock {
			padL := int32(math.Round(st.Indent * scale))
			padR := int32(math.Round(st.IndentRight * scale))
			padT := int32(math.Round(st.PadTop * scale))
			padB := int32(math.Round(st.PadBot * scale))
			boxH := h
			if st.Height > 0 {
				boxH = int32(math.Round(st.Height * scale))
			} else if st.MinHeight > 0 {
				boxH = int32(math.Round(st.MinHeight * scale))
			}
			box := sdl.Rect{X: padL, Y: padT, W: w - padL - padR, H: boxH - padT - padB}
			if box.W < 1 {
				box.W = w
			}
			if box.H < 1 {
				box.H = boxH
			}
			contain = &box
		}

		sl.boxFlowReady = true

		for _, child := range g.nested {

			sl.layoutLayer(child, 0, w, h, &parkedIn, contain)

		}

	}

	// Percentage insets resolve against the containing block (a fixed box's

	// vertical ones against the screen), and translate() moves the box by

	// lengths and by percentages of its own size: the `left: 50%; transform:

	// translate(-50%, -50%)` centring idiom.

	// A fixed box inside another layer stays with that layer, and one held by

	// a containment ancestor (a filtered wrapper, a transformed card) is

	// fixed to that ancestor, not pinned to the screen.

	fixed := st.Position == webPositionFixed && info.parent == 0 && !contained

	vertical := anchor.H

	if fixed {

		vertical = webViewHeightPx(scale, pageH)

	}

	insetT := webInsetPx(st.Top, st.InsetPct[0], vertical, scale)

	insetB := webInsetPx(st.Bottom, st.InsetPct[2], vertical, scale)

	if fixed && st.HasBottom && !st.HasTop && insetB < 0 && -insetB >= h {

		// Parked wholly below the screen's bottom edge until a script lifts it

		// (Wikipedia's donation bar is `position: fixed; bottom: -500px` until

		// it opens): a browser shows nothing of it. Too tall to pin, it used to

		// be laid in after the page's text instead.

		return 0

	}

	static, hasStatic := l.layout.statics[g.layer]

	if g.layer == 0 {

		hasStatic = false

	}

	// A fixed layer holds to the screen: at its top or bottom inset, centred

	// by auto margins, or (without insets) at its static place at scroll 0.

	// One too big to pin — taller than the view, or most of it across most

	// of the width (a drawer, a consent panel) — would hide the page for good

	// and scrolls with it instead.

	pin := webPinNone

	if fixed && layered {

		switch {

		case st.HasTop && st.HasBottom && st.MarginTopAuto && st.MarginBotAuto:

			pin = webPinCenter

		case st.HasTop || !st.HasBottom:

			pin = webPinTop

		default:

			pin = webPinBottom

		}

		if h > vertical || (h*2 > vertical && w*5 > pageW*4) {

			pin = webPinNone

		}

	}

	x := anchor.X

	switch {

	case st.HasLeft && st.HasRight && !stretch && st.MarginLeftAuto && st.MarginRightAuto:

		// Both insets, a width and auto margins: the centred dialog idiom.

		x = anchor.X + insetL + (anchor.W-insetL-insetR-w)/2

	case st.HasLeft:

		x = anchor.X + insetL

	case st.HasRight:

		x = anchor.X + anchor.W - w - insetR

	case hasStatic:

		// No horizontal inset: the box stays where its markup put it.

		x = static.X

	}

	y, bottom := anchor.Y, int32(0)

	switch {

	case pin == webPinBottom:

		bottom = insetB

	case pin == webPinCenter:

		y = (insetT - insetB) / 2

	case st.HasTop && st.HasBottom && st.MarginTopAuto && st.MarginBotAuto:

		y = anchor.Y + insetT + (vertical-insetT-insetB-h)/2

	case st.HasTop:

		y = anchor.Y + insetT

	case st.HasBottom && onPage:

		// Against the bottom of a screen the reader is not pinning it to:

		// after the page's last line instead of over it.

		y = *parked

	case st.HasBottom:

		y = anchor.Y + anchor.H - h - insetB

	case hasStatic:

		// No vertical inset: its static position (CSS keeps it there).

		y = static.Y

	}

	if st.HasTranslate {

		dx := int32(math.Round(st.TranslateX*scale + st.TranslatePctX*float64(w)/100))

		dy := int32(math.Round(st.TranslateY*scale + st.TranslatePctY*float64(h)/100))

		if st.HasBottom && !st.HasTop && (onPage || pin == webPinBottom) && dy >= h {

			// Slid below the screen's bottom edge until a script brings it

			// up: a cookie bar or a toast waiting to slide in.

			return 0

		}

		x += dx

		if pin == webPinBottom {

			bottom -= dy

		} else {

			y += dy

		}

	}

	if x+w <= 0 || x >= pageW || (pin != webPinBottom && y+h <= 0) {

		// Wholly off the page or the screen: a skip link parked above it, an

		// off-canvas drawer slid out of view. A browser shows nothing of it.

		return 0

	}

	if y < 0 && pin == webPinNone {

		y = 0

	}

	f := webFloat{
		Z: st.ZIndex, X: x, Y: y, H: h, W: w, Pin: pin, Bottom: bottom, Layer: g.layer,
		ParentLayer: info.parent,
		Phase:       webLayerPhaseFor(info.key, st.ZIndex, info.flow), Key: info.key, Root: info.rootBox, Group: info.flow,

		Rows: sub.Rows, Rects: sub.Rects, Backgrounds: sub.Backgrounds,

		Images: sub.Images, Videos: sub.Videos,
	}

	// Record the element's own border box once, here, instead of re-inferring
	// it from paint records every time transform-origin is resolved.
	f.Box = webFloatBorderBox(&f, info.rootBox, w, h)

	if info.flow && st.HasTranslate {

		// The transform moves the layer as a whole (above); the root's own

		// surface must not carry it a second time, or it lands off its words.

		dx, dy := webLayerTranslate(st, scale, w, h)

		webShiftFlowGroupPaints(f.Backgrounds, f.Rects, info.rootBox, dx, dy)

	}

	if hasClip && pin == webPinNone {

		// An overflow: hidden containing block, or a box around it, cuts its

		// layers to its box (layerClip); a layer wholly outside it (a

		// carousel's next slide) is dropped.

		if !webRectsOverlap(sdl.Rect{X: x, Y: y, W: w, H: h}, clip) {

			return 0

		}

		f.Clip, f.HasClip = clip, true

	}

	l.layout.Floats = append(l.layout.Floats, f)

	if st.HasBottom && !st.HasTop && onPage && pin == webPinNone && y == *parked {

		*parked = y + h

	}

	// A CSS float inside the layer paints with the layer, at its place in the

	// stack (and on the screen when the layer is pinned), not with the page's

	// floats under the text (adoptChildKey), and so does a layer inside a

	// context or a negative one. A positioned box that opened a layer of its

	// own otherwise keeps its own stacking key: a `z-index: 10` badge inside a

	// positioned card at `z-index: auto` goes over a `z-index: 5` panel beside

	// the card, because the card is no stacking context.

	for _, sf := range sub.Floats {

		local := sf.Y

		sfH := sf.H

		if sfH <= 0 {

			sfH = int32(len(sf.Rows)) * l.rowH

		}

		sf.X += x
		sf.Y = local + y
		sf.Pin, sf.Root = f.Pin, f.Root
		if sf.Layer == 0 {
			sf.Layer = f.Layer
		}

		f.adoptChildKey(&sf)

		switch f.Pin {

		case webPinBottom:

			sf.Bottom = bottom + h - (local + sfH)

		case webPinCenter:

			sf.Y = y + local + (sfH-h)/2

		}

		if f.HasClip {

			sf.Clip, sf.HasClip = f.Clip, true

		}

		l.layout.Floats = append(l.layout.Floats, sf)

	}

	if pin != webPinNone {

		// On the screen, not on the page: it does not lengthen the page.

		return 0

	}

	return y + h

}

// webViewHeightPx is the height of the screen the page is read on, in layout

// pixels: what a fixed box's percentages and vh units resolve against.

func webViewHeightPx(scale float64, fallback int32) int32 {

	if _, vh := webMediaViewport(); vh > 0 {

		return int32(vh * scale)

	}

	return fallback

}

// layerAnchor finds a layer's containing block: the laid-out rectangle of

// the nearest positioned ancestor that has one, the page column when there is

// none, and the whole page width for a fixed box (its containing block is the

// viewport). onPage reports the page; clip is the overflow clip the layer is

// cut to, when hasClip (layerClip).

func (l *webLayouter) layerAnchor(first *webBlock, info webLayerInfo, padX, contentW, pageH int32, contain *sdl.Rect) (anchor sdl.Rect, onPage bool, clip sdl.Rect, hasClip, contained bool) {

	if info.style.Position == webPositionFixed {

		// A fixed box is placed against the screen unless a containment

		// ancestor holds it (webContainingBlockProperty). A merely positioned

		// ancestor does not: CSS keeps a fixed box on the screen.

		if rect, id, found := l.containmentAnchor(first, info); found {

			clip, hasClip := l.layerClip(first.Boxes[:min(info.outerBoxes, len(first.Boxes))], id, rect)

			return rect, false, clip, hasClip, true

		}

		if contain != nil {

			// A fixed layer inside a containment ancestor: that ancestor's box

			// holds it. It can be measured no other way when the ancestor has

			// no text (containmentAnchor finds no rect for it).

			return *contain, false, sdl.Rect{}, false, true

		}

		return sdl.Rect{X: 0, Y: 0, W: contentW + 2*padX, H: pageH}, true, sdl.Rect{}, false, false

	}

	page := sdl.Rect{X: padX, Y: 0, W: contentW, H: pageH}

	if l.doc == nil {

		return page, true, sdl.Rect{}, false, false

	}

	for i := min(info.outerBoxes, len(first.Boxes)) - 1; i >= 0; i-- {

		id := first.Boxes[i]

		box, ok := l.doc.Boxes[id]

		if !ok || !webStyleIsAnchor(&box.style) {

			continue

		}

		// An ancestor with nothing laid out to measure hands over to the

		// next one out, which contains it.

		if rect, found := l.boxFlowRect(id); found {

			// A wrapper that spans the whole page (a positioned <body>, a

			// theme's #page) is the page itself.

			onPage := rect.Y <= l.rowH && rect.Y+rect.H >= pageH-2*l.rowH

			clip, hasClip := l.layerClip(first.Boxes[:i+1], id, rect)

			return rect, onPage, clip, hasClip, box.style.ContainsBlock

		}

	}

	return page, true, sdl.Rect{}, false, false

}

// containmentAnchor is the innermost ancestor box that holds a fixed layer

// through containment (webStyle.ContainsBlock): the transformed, filtered or

// contained wrapper the page fixed the box to, with its rectangle.

func (l *webLayouter) containmentAnchor(first *webBlock, info webLayerInfo) (sdl.Rect, int, bool) {

	if l.doc == nil {

		return sdl.Rect{}, 0, false

	}

	for i := min(info.outerBoxes, len(first.Boxes)) - 1; i >= 0; i-- {

		id := first.Boxes[i]

		box, ok := l.doc.Boxes[id]

		if !ok || !box.style.ContainsBlock {

			continue

		}

		if rect, found := l.boxFlowRect(id); found {

			return rect, id, true

		}

	}

	return sdl.Rect{}, 0, false

}

// layerClip is the overflow clip of a layer whose containing block is the

// last of boxes (anchor, laid out at anchorRect): the containing block itself

// and every box around it with overflow hidden or clip cut the layer on that

// axis. A carousel's frame clips the captions of the slides inside its moving

// track, which is their containing block; a box between the containing block

// and the layer does not clip it, as in CSS.

func (l *webLayouter) layerClip(boxes []int, anchor int, anchorRect sdl.Rect) (sdl.Rect, bool) {

	const far = 1 << 20

	left, top, right, bottom := int32(-far), int32(-far), int32(far), int32(far)

	has := false

	for _, id := range boxes {

		box, ok := l.doc.Boxes[id]

		if !ok || (box.style.OverflowX == 0 && box.style.OverflowY == 0 && !box.style.ContainPaint) {

			continue

		}

		rect, found := anchorRect, true

		if id != anchor {

			rect, found = l.boxFlowRect(id)

		}

		if !found {

			continue

		}

		if box.style.OverflowX != 0 || box.style.ContainPaint {

			left, right = max(left, rect.X), min(right, rect.X+rect.W)

		}

		if box.style.OverflowY != 0 || box.style.ContainPaint {

			top, bottom = max(top, rect.Y), min(bottom, rect.Y+rect.H)

		}

		has = true

	}

	if !has {

		return sdl.Rect{}, false

	}

	return sdl.Rect{X: left, Y: top, W: max(right-left, 0), H: max(bottom-top, 0)}, true

}

// webLayerExtent is how far a measured layer reaches below its top: its rows,

// and any surface, picture or play card past them.

func webLayerExtent(sub *webLayout) int32 {

	h := int32(len(sub.Rows)) * sub.RowH

	for _, bg := range sub.Backgrounds {

		if !bg.Shadow {

			h = max(h, bg.Rect.Y+bg.Rect.H)

		}

	}

	for _, r := range sub.Rects {

		if !r.Shadow {

			h = max(h, r.Rect.Y+r.Rect.H)

		}

	}

	for _, im := range sub.Images {

		h = max(h, im.Rect.Y+im.Rect.H)

	}

	for _, v := range sub.Videos {

		h = max(h, v.Rect.Y+v.Rect.H)

	}

	return h

}

// webStretchLayerSurface grows a layer measured `from` pixels tall to `to`:

// its root's own surface — the fill, the background layers, the border box,

// the side bars, the shadow — reaches the new bottom, and a bottom border bar

// moves down to it. The content stays where the layout put it.

func webStretchLayerSurface(sub *webLayout, rootBox int, from, to int32) {

	if sub == nil || rootBox == 0 || to <= from {

		return

	}

	extra := to - from

	grow := func(r *sdl.Rect) {

		if r.Y+r.H < from-2 {

			// It ends above the old bottom: not a surface of the whole box.

			return

		}

		if r.Y <= sub.RowH {

			r.H += extra

		} else {

			r.Y += extra

		}

	}

	for i := range sub.Rects {

		if r := &sub.Rects[i]; r.BoxID == rootBox && !r.Inner {

			grow(&r.Rect)

		}

	}

	for i := range sub.Backgrounds {

		if bg := &sub.Backgrounds[i]; bg.BoxID == rootBox && !bg.Inner {

			grow(&bg.Rect)

		}

	}

}

// webRectsOverlap reports whether two rectangles share any area.

func webRectsOverlap(a, b sdl.Rect) bool {

	return a.X < b.X+b.W && b.X < a.X+a.W && a.Y < b.Y+b.H && b.Y < a.Y+a.H

}

// webBoxesHave reports whether a chain of box IDs contains id.

func webBoxesHave(boxes []int, id int) bool {

	for _, box := range boxes {

		if box == id {

			return true

		}

	}

	return false

}

// webSortPaintOrder puts a layout's surfaces in CSS paint order: by z-index,

// then in tree order — a box's own surface first, then what the content

// inside it paints (an image's frame), then the boxes nested in it. Box IDs

// are handed out in document order, which is tree order, so an ancestor's

// background no longer covers a descendant's.

func webSortPaintOrder(layout *webLayout) {

	if layout == nil {

		return

	}

	sort.SliceStable(layout.Rects, func(i, j int) bool {

		a, b := &layout.Rects[i], &layout.Rects[j]

		if a.Z != b.Z {

			return a.Z < b.Z

		}

		return webPaintTree(a.BoxID, a.Inner) < webPaintTree(b.BoxID, b.Inner)

	})

	sort.SliceStable(layout.Backgrounds, func(i, j int) bool {

		a, b := &layout.Backgrounds[i], &layout.Backgrounds[j]

		if a.Z != b.Z {

			return a.Z < b.Z

		}

		return webPaintTree(a.BoxID, a.Inner) < webPaintTree(b.BoxID, b.Inner)

	})

}

// webPaintTree is a paint's place in tree order: its box's own surface, or

// the content painted inside that box.

func webPaintTree(box int, inner bool) int {

	if inner {

		return box*2 + 1

	}

	return box * 2

}

// webBoxInNegativeLayer reports whether box is painted by a negative layer's
// own surface pass. A sticky copy must not also collect that box flat: the
// page background then paints again below the bar when the copy pins.
func webBoxInNegativeLayer(layout *webLayout, box int) bool {
	if layout == nil || box == 0 {
		return false
	}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Z >= 0 {
			continue
		}
		for _, bg := range f.Backgrounds {
			if bg.BoxID == box {
				return true
			}
		}
		for _, r := range f.Rects {
			if r.BoxID == box {
				return true
			}
		}
		for _, im := range f.Images {
			if webIntsHave(im.Boxes, box) {
				return true
			}
		}
	}
	return false
}

// webCollectStickies builds the pinned copy of every sticky element once the

// page is laid out and its boxes are painted: the runs, surfaces and pictures

// of the element's whole subtree, found by box membership (the element's box

// and every box opened inside it), in the copy's own coordinates with Y its

// place in the flow. A header made of a logo, a menu and buttons is pinned as

// the bar it is — the reader used to pin only an element whose own text was

// the bar — and so is a table's header cell. Each bar stays inside its limit

// box (its parent, or its table), and the bars are put in stacking order.

func webCollectStickies(d *webDocument, layout *webLayout, l *webLayouter) {

	if layout == nil {

		return

	}

	layout.Stickies = nil

	if d == nil || len(d.Stickies) == 0 || layout.RowH <= 0 {

		return

	}

	n := len(d.Stickies)

	roots := make(map[int]int, n)

	for i := range d.Stickies {

		roots[d.Stickies[i].rootBox] = i

	}

	// The outermost sticky a chain of boxes runs through (a root's box is in

	// every chain under it), or -1.

	ownerOfChain := func(boxes []int) int {

		for _, id := range boxes {

			if i, ok := roots[id]; ok {

				return i

			}

		}

		return -1

	}

	// The outermost sticky whose subtree holds box id, or -1. Stickies are in

	// document order, which is the order of their root boxes.

	ownerOfBox := func(id int) int {

		if id == 0 {

			return -1

		}

		for i := range d.Stickies {

			s := &d.Stickies[i]

			if s.rootBox > id {

				break

			}

			if id <= s.lastBox {

				return i

			}

		}

		return -1

	}

	type stickyAcc struct {
		rows []webRow

		rects []webRect

		bgs []webBackgroundPaint

		images []webImagePos

		videos []webVideoPos

		minX, minY int32

		maxX, maxY int32

		seen bool
	}

	accs := make([]stickyAcc, n)

	extend := func(a *stickyAcc, r sdl.Rect) {

		if r.W <= 0 && r.H <= 0 {

			return

		}

		if !a.seen {

			a.minX, a.minY, a.maxX, a.maxY, a.seen = r.X, r.Y, r.X+r.W, r.Y+r.H, true

			return

		}

		a.minX, a.minY = min(a.minX, r.X), min(a.minY, r.Y)

		a.maxX, a.maxY = max(a.maxX, r.X+r.W), max(a.maxY, r.Y+r.H)

	}

	var touched []int

	for ri := range layout.Rows {

		row := &layout.Rows[ri]

		touched = touched[:0]

		for _, run := range row.Runs {

			owner := ownerOfChain(run.Boxes)

			if owner < 0 {

				continue

			}

			a := &accs[owner]

			if k := len(a.rows); k == 0 || a.rows[k-1].Y != row.Y || !webIntsHave(touched, owner) {

				a.rows = append(a.rows, webRow{Y: row.Y})

				touched = append(touched, owner)

			}

			last := &a.rows[len(a.rows)-1]

			last.Runs = append(last.Runs, run)

			w, h := run.ImageW, run.ImageH

			if run.Image == nil && run.Font != nil {

				if tw, th, err := webTextSize(run.Font, run.Text); err == nil {

					w, h = int32(tw), int32(th)

				}

			}

			extend(a, sdl.Rect{X: run.X, Y: row.Y + run.VerticalOffset, W: max(w, 1), H: max(h, 1)})

		}

	}

	for _, r := range layout.Rects {

		if webBoxInNegativeLayer(layout, r.BoxID) {

			// The copy paints this box from its negative layer's surface

			// pass; a flat page copy would paint it twice, below the bar.

			continue

		}

		if owner := ownerOfBox(r.BoxID); owner >= 0 {

			accs[owner].rects = append(accs[owner].rects, r)

			if !r.Shadow {

				extend(&accs[owner], r.Rect)

			}

		}

	}

	for _, bg := range layout.Backgrounds {

		if webBoxInNegativeLayer(layout, bg.BoxID) {

			continue

		}

		if owner := ownerOfBox(bg.BoxID); owner >= 0 {

			accs[owner].bgs = append(accs[owner].bgs, bg)

			if !bg.Shadow {

				extend(&accs[owner], bg.Rect)

			}

		}

	}

	for _, im := range layout.Images {

		if len(im.Boxes) > 0 && webBoxInNegativeLayer(layout, im.Boxes[len(im.Boxes)-1]) {

			continue

		}

		if owner := ownerOfChain(im.Boxes); owner >= 0 {

			accs[owner].images = append(accs[owner].images, im)

			extend(&accs[owner], im.Rect)

		}

	}

	// A play card in a sticky bar is content of the bar too: a sticky video
	// header, a mini-player parked at the top. Without this the pinned copy
	// lost the card the bar had in the flow.
	for _, v := range layout.Videos {

		if len(v.Boxes) > 0 && webBoxInNegativeLayer(layout, v.Boxes[len(v.Boxes)-1]) {

			continue

		}

		if owner := ownerOfChain(v.Boxes); owner >= 0 {

			accs[owner].videos = append(accs[owner].videos, v)

			extend(&accs[owner], v.Rect)

		}

	}

	// The layers and floats inside a sticky element are part of its bar: a

	// header's absolutely positioned logo, cart badge or menu button, a

	// floated search box. They are copied in at their place on the page (the

	// bar used to pin without them), and a layer is not painted a second time

	// at its page place while its bar is pinned (webFloat.StickyIndex).

	type stickyLayer struct{ float, owner int }

	var attached []stickyLayer

	ownSeen := make([]bool, n)

	for i := range accs {

		ownSeen[i] = accs[i].seen

	}

	for fi := range layout.Floats {

		lf := &layout.Floats[fi]

		if lf.Root == 0 || lf.Pin != webPinNone || lf.Lift {

			continue

		}

		owner := ownerOfBox(lf.Root)

		if owner < 0 {

			continue

		}

		a := &accs[owner]

		// A negative layer paints from the bar's surface pass once the link

		// pass runs, so its paints must not be copied flat: the bar's border

		// and words would then order around a second copy of it. A positive

		// child of a negative layer goes with that layer.

		negative := lf.Z < 0

		p := webDirectParentLayer(layout, lf, fi)

		if p == nil && lf.Z >= 0 {

			// A positive descendant through a flow context inside a negative

			// layer is painted by that layer; copying it flat would paint a

			// second one at the bar's place.

			if q := webNearestLayerAncestor(layout, lf, fi); q != nil && q.Z < 0 {

				p = q

			}

		}

		if p != nil && p.Z < 0 {

			negative = true

		}

		if !negative {

			for _, row := range lf.Rows {

				copied := webRow{Y: lf.Y + row.Y, Runs: make([]webRunPos, len(row.Runs))}

				for k, run := range row.Runs {

					run.X += lf.X

					copied.Runs[k] = run

				}

				a.rows = append(a.rows, copied)

			}

			for _, r := range lf.Rects {

				r.Rect.X, r.Rect.Y = r.Rect.X+lf.X, r.Rect.Y+lf.Y

				a.rects = append(a.rects, r)

			}

			for _, bg := range lf.Backgrounds {

				bg.Rect.X, bg.Rect.Y = bg.Rect.X+lf.X, bg.Rect.Y+lf.Y

				a.bgs = append(a.bgs, bg)

			}

			for _, im := range lf.Images {

				im.Rect.X, im.Rect.Y = im.Rect.X+lf.X, im.Rect.Y+lf.Y

				im.HasClip = false

				a.images = append(a.images, im)

			}

			for _, v := range lf.Videos {

				v.Rect.X, v.Rect.Y = v.Rect.X+lf.X, v.Rect.Y+lf.Y

				v.HasClip = false

				a.videos = append(a.videos, v)

			}

		}

		if !ownSeen[owner] {

			// A bar made only of layers is as big as they are. Otherwise the

			// bar keeps its own size, so a dropdown hanging below a header

			// does not stop it pinning; it hangs below the pinned bar too.

			h := lf.H

			if h <= 0 {

				h = int32(len(lf.Rows)) * layout.RowH

			}

			extend(a, sdl.Rect{X: lf.X, Y: lf.Y, W: max(lf.W, 1), H: max(h, 1)})

		}

		attached = append(attached, stickyLayer{float: fi, owner: owner})

	}

	scale := 1.0

	if l != nil && l.baseSize > 0 {

		scale = l.baseSize / 16

	}

	limits := make(map[int]sdl.Rect, 4)

	for i := range accs {

		a := &accs[i]

		if !a.seen || len(a.rows) == 0 && len(a.bgs) == 0 && len(a.videos) == 0 {

			continue

		}

		s := &d.Stickies[i]

		// A bar at the very top of the page can start above it (its border

		// or padding over the first line); it pins only once scrolled.

		top := max(a.minY, 0)

		f := webFloat{

			Z: s.style.ZIndex, Y: top, H: a.maxY - top, W: a.maxX - a.minX,

			Phase: webLayerPhaseFor(s.key, s.style.ZIndex, false), Key: s.key, LimitBox: s.limitBox, Root: s.rootBox,
		}

		// Rows from the bar's layers came after its own: the painter walks

		// them top to bottom.

		sort.SliceStable(a.rows, func(i, j int) bool { return a.rows[i].Y < a.rows[j].Y })

		if s.style.HasTop {

			f.Top = max(0, int32(math.Round(s.style.Top*scale)))

		}

		if s.style.HasBottom && !s.style.HasTop {

			// bottom alone sticks the bar to the bottom edge instead.

			f.HasBottom = true

			f.Bottom = max(0, int32(math.Round(s.style.Bottom*scale)))

		}

		for _, row := range a.rows {

			row.Y -= f.Y

			f.Rows = append(f.Rows, row)

		}

		for _, r := range a.rects {

			r.Rect.Y -= f.Y

			f.Rects = append(f.Rects, r)

		}

		for _, bg := range a.bgs {

			bg.Rect.Y -= f.Y

			f.Backgrounds = append(f.Backgrounds, bg)

		}

		for _, im := range a.images {

			im.Rect.Y -= f.Y

			f.Images = append(f.Images, im)

		}

		for _, v := range a.videos {

			v.Rect.Y -= f.Y

			f.Videos = append(f.Videos, v)

		}

		if f.LimitBox != 0 && l != nil {

			rect, ok := limits[f.LimitBox]

			if !ok {

				if found, measured := l.boxFlowRect(f.LimitBox); measured {

					rect = found

				}

				limits[f.LimitBox] = rect

			}

			// A limit box measured shorter than the bar would pin it nowhere;

			// such a bar keeps the page as its limit.

			if rect.H > 0 && rect.Y+rect.H >= f.Y+f.H {

				f.LimitTop, f.Limit = rect.Y, rect.Y+rect.H

			}

		}

		layout.Stickies = append(layout.Stickies, f)

	}

	sort.SliceStable(layout.Stickies, func(i, j int) bool {

		return layout.Stickies[i].Key.less(layout.Stickies[j].Key)

	})

	for _, at := range attached {

		root := d.Stickies[at.owner].rootBox

		for si := range layout.Stickies {

			if layout.Stickies[si].Root == root {

				layout.Floats[at.float].StickyIndex = si + 1

				break

			}

		}

	}

}

// webLiftPositioned paints the relatively positioned elements of the flow

// where CSS stacks them. A browser paints a positioned element with

// everything in it in the positioned pass, in stacking order with the

// absolutely positioned layers; the reader painted the whole flow first and

// every layer over it. So the hero idiom — a picture or a scrim in an

// `absolute inset-0` box, then the heading and buttons in a `relative z-10`

// box — showed the picture over the heading. An element that comes after a

// layer in stacking order (a higher z-index, or the same and later in the

// page) and overlaps it is lifted: its words, surfaces and pictures are

// painted as a layer of their own at their place in that order (webFloat.

// Lift), and the flow's paint skips them (Lifted). The page's rows keep its

// words, so links, find and the cursor work as before. An element inside a

// lifted one goes with it; one that overlaps no such layer is left alone.

func webLiftPositioned(d *webDocument, layout *webLayout) {

	if d == nil || layout == nil || layout.RowH <= 0 || len(d.Positioned) == 0 {

		return

	}

	type over struct {
		rect sdl.Rect

		key webStackKey

		idx int
	}

	var layers []over

	for i := range layout.Floats {

		f := &layout.Floats[i]

		if f.Phase != webLayerAbove || f.Pin != webPinNone || f.Lift {

			continue

		}

		h := f.H

		if h <= 0 {

			h = int32(len(f.Rows)) * layout.RowH

		}

		r := sdl.Rect{X: f.X, Y: f.Y, W: max(f.W, 1), H: max(h, 1)}

		if f.HasClip {

			left, top := max(r.X, f.Clip.X), max(r.Y, f.Clip.Y)

			right, bottom := min(r.X+r.W, f.Clip.X+f.Clip.W), min(r.Y+r.H, f.Clip.Y+f.Clip.H)

			if right <= left || bottom <= top {

				continue

			}

			r = sdl.Rect{X: left, Y: top, W: right - left, H: bottom - top}

		}

		layers = append(layers, over{rect: r, key: f.Key})

	}

	// Sort the over-layers by top edge so each positioned element checks
	// only the layers that can overlap its vertical band. The heavy page has
	// hundreds of layers spread down a long document; testing every layer
	// against every positioned element was the hot loop of this pass. The
	// order only decides which layer is found first, and the caller marks
	// the element as lifted whichever it is.
	sort.Slice(layers, func(i, j int) bool {

		return layers[i].rect.Y < layers[j].rect.Y

	})

	maxLayerH := int32(1)

	for i := range layers {

		maxLayerH = max(maxLayerH, layers[i].rect.H)

	}

	n := len(d.Positioned)

	maxRoot := 0

	for i := range d.Positioned {

		if b := d.Positioned[i].rootBox; b > maxRoot {

			maxRoot = b

		}

	}

	// rootOwner maps a box ID to the positioned element whose root it is.

	// A slice indexed by box ID is the hot lookup in the row scan below.

	rootOwner := make([]int, maxRoot+1)

	for i := range rootOwner {

		rootOwner[i] = -1

	}

	parent := make([]int, n)

	var open []int

	for i := range d.Positioned {

		e := &d.Positioned[i]

		if e.rootBox >= 0 && e.rootBox <= maxRoot {

			rootOwner[e.rootBox] = i

		}

		for len(open) > 0 && d.Positioned[open[len(open)-1]].lastBox < e.rootBox {

			open = open[:len(open)-1]

		}

		parent[i] = -1

		if len(open) > 0 {

			parent[i] = open[len(open)-1]

		}

		open = append(open, i)

	}

	// The innermost positioned element a chain of boxes runs through, or

	// one whose subtree holds box id; -1 when there is none.

	ownerOfChain := func(boxes []int) int {

		for k := len(boxes) - 1; k >= 0; k-- {

			if b := boxes[k]; b >= 0 && b <= maxRoot {

				if i := rootOwner[b]; i >= 0 {

					return i

				}

			}

		}

		return -1

	}

	ownerOfBox := func(id int) int {

		if id == 0 {

			return -1

		}

		i := sort.Search(n, func(k int) bool { return d.Positioned[k].rootBox > id }) - 1

		for i >= 0 && d.Positioned[i].lastBox < id {

			i = parent[i]

		}

		return i

	}

	// Each element's extent on the page, its nested elements' included.

	type extent struct {
		minX, minY, maxX, maxY int32

		seen bool
	}

	ext := make([]extent, n)

	grow := func(i int, r sdl.Rect) {

		for ; i >= 0; i = parent[i] {

			e := &ext[i]

			if !e.seen {

				*e = extent{minX: r.X, minY: r.Y, maxX: r.X + r.W, maxY: r.Y + r.H, seen: true}

				continue

			}

			e.minX, e.minY = min(e.minX, r.X), min(e.minY, r.Y)

			e.maxX, e.maxY = max(e.maxX, r.X+r.W), max(e.maxY, r.Y+r.H)

		}

	}

	for ri := range layout.Rows {

		row := &layout.Rows[ri]

		for k := 0; k < len(row.Runs); {

			// A stretch of runs with one owner is measured once, at its

			// rightmost run.

			o := ownerOfChain(row.Runs[k].Boxes)

			j := k + 1

			for j < len(row.Runs) {

				if ownerOfChain(row.Runs[j].Boxes) != o {

					break

				}

				j++

			}

			if o >= 0 {

				last := &row.Runs[j-1]

				w, h := last.ImageW, last.ImageH

				if last.Image == nil && last.Font != nil {

					if tw, th, err := webTextSize(last.Font, last.Text); err == nil {

						w, h = int32(tw), int32(th)

					}

				}

				h = max(h+last.VerticalOffset, layout.RowH)

				grow(o, sdl.Rect{X: row.Runs[k].X, Y: row.Y, W: max(last.X+w-row.Runs[k].X, 1), H: h})

			}

			k = j

		}

	}

	for _, r := range layout.Rects {

		if o := ownerOfBox(r.BoxID); o >= 0 && !r.Shadow {

			grow(o, r.Rect)

		}

	}

	for _, bg := range layout.Backgrounds {

		if o := ownerOfBox(bg.BoxID); o >= 0 && !bg.Shadow {

			grow(o, bg.Rect)

		}

	}

	for _, im := range layout.Images {

		if o := ownerOfChain(im.Boxes); o >= 0 {

			grow(o, im.Rect)

		}

	}

	// Which elements are lifted: the outermost ones that come after a layer
	// they overlap, or before a later relatively positioned sibling whose
	// stacking key is lower (so CSS paints the earlier one over it). liftRoot
	// maps every element to the lifted one it is painted with, or -1;
	// liftOverSibling marks roots raised over a later sibling, whose surfaces
	// must be allowed to cover that sibling's text.
	liftRoot := make([]int, n)
	liftOverSibling := make([]bool, n)
	lifted := 0
	posOver := make([]over, 0, n)
	maxPosH := int32(1)
	for i := range d.Positioned {
		if !ext[i].seen {
			continue
		}
		e := &ext[i]
		r := sdl.Rect{X: e.minX, Y: e.minY, W: max(e.maxX-e.minX, 1), H: max(e.maxY-e.minY, 1)}
		posOver = append(posOver, over{rect: r, key: d.Positioned[i].key, idx: i})
		maxPosH = max(maxPosH, r.H)
	}
	sort.Slice(posOver, func(i, j int) bool {
		return posOver[i].rect.Y < posOver[j].rect.Y
	})

	for i := 0; i < n; i++ {

		liftRoot[i] = -1

		if parent[i] >= 0 {

			liftRoot[i] = liftRoot[parent[i]]

		}

		e := &ext[i]

		if liftRoot[i] >= 0 || !e.seen {

			continue

		}

		box := sdl.Rect{X: e.minX, Y: e.minY, W: max(e.maxX-e.minX, 1), H: max(e.maxY-e.minY, 1)}

		start := sort.Search(len(layers), func(k int) bool {

			return layers[k].rect.Y+maxLayerH > box.Y

		})

		for k := start; k < len(layers) && layers[k].rect.Y < box.Y+box.H; k++ {

			layer := &layers[k]

			if layer.key.less(d.Positioned[i].key) && webRectsOverlap(layer.rect, box) {

				liftRoot[i] = i

				lifted++

				break

			}

		}

		if liftRoot[i] >= 0 {

			continue

		}

		key := d.Positioned[i].key
		z := key.levels[key.n-1].z
		if z < 0 || key.levels[0].z < 0 {
			continue
		}
		pstart := sort.Search(len(posOver), func(k int) bool {
			return posOver[k].rect.Y+maxPosH > box.Y
		})
		for k := pstart; k < len(posOver) && posOver[k].rect.Y < box.Y+box.H; k++ {
			cand := &posOver[k]
			j := cand.idx
			if j == i || j < 0 || d.Positioned[j].rootBox <= d.Positioned[i].lastBox {
				continue
			}
			if cand.key.less(key) && webRectsOverlap(cand.rect, box) {
				liftRoot[i] = i
				liftOverSibling[i] = true
				lifted++
				break
			}
		}

	}

	if lifted == 0 {
		return
	}
	floats := make(map[int]*webFloat, lifted)

	floatOf := func(o int) *webFloat {

		if o < 0 || liftRoot[o] < 0 {

			return nil

		}

		root := liftRoot[o]

		if f, ok := floats[root]; ok {

			return f

		}

		e := &ext[root]

		key := d.Positioned[root].key

		f := &webFloat{

			Y: e.minY, H: max(e.maxY-e.minY, 1), W: max(e.maxX, 1),

			Phase: webLayerAbove, Key: key, Z: key.levels[key.n-1].z, Lift: true,

			Root: d.Positioned[root].rootBox,
		}

		f.Box = webFloatBorderBox(f, d.Positioned[root].rootBox, max(e.maxX, 1), max(e.maxY-e.minY, 1))

		floats[root] = f

		return f

	}

	for ri := range layout.Rows {

		row := &layout.Rows[ri]

		for k := range row.Runs {

			run := &row.Runs[k]

			f := floatOf(ownerOfChain(run.Boxes))
			if f == nil {
				continue
			}

			if len(f.Rows) == 0 || f.Rows[len(f.Rows)-1].Y != row.Y-f.Y {

				f.Rows = append(f.Rows, webRow{Y: row.Y - f.Y})

			}

			cp := *run

			if cp.HasClip {

				cp.Clip.Y -= f.Y

			}

			last := &f.Rows[len(f.Rows)-1]

			last.Runs = append(last.Runs, cp)

			run.Lifted = true

		}

	}

	for i := range layout.Rects {

		r := &layout.Rects[i]

		if f := floatOf(ownerOfBox(r.BoxID)); f != nil {

			cp := *r

			cp.Rect.Y -= f.Y

			if cp.HasClip {

				cp.Clip.Y -= f.Y

			}

			f.Rects = append(f.Rects, cp)

			r.Lifted = true

		}

	}

	// Text that stays in the flow and comes after the element in document
	// order paints after the element's own subtree in Chrome's order, so the
	// element's background must not be raised above it. Lifting is what makes
	// a Yahoo story card's page-wide surface cover its own feed: the wrapper
	// is raised for a later layer, and its surface lands on top of the cards
	// that follow it.
	shadesLater := func(r sdl.Rect, lastBox int) bool {
		for ri := range layout.Rows {
			row := &layout.Rows[ri]
			if row.Y+layout.RowH <= r.Y || row.Y >= r.Y+r.H {
				continue
			}
			for k := range row.Runs {
				run := &row.Runs[k]
				if run.Lifted || len(strings.TrimSpace(run.Text)) == 0 {
					continue
				}
				if len(run.Boxes) == 0 || run.Boxes[len(run.Boxes)-1] <= lastBox {
					continue
				}
				// Only text the surface would really cover counts: the
				// run's own ink has to meet the background sideways.
				tw := int32(0)
				if run.Font != nil {
					tw, _ = measureText(run.Font, run.Text)
				}
				if tw > 0 && (run.X >= r.X+r.W || r.X >= run.X+tw) {
					continue
				}
				return true
			}
		}
		return false
	}
	for i := range layout.Backgrounds {
		bg := &layout.Backgrounds[i]
		o := ownerOfBox(bg.BoxID)
		f := floatOf(o)
		if f == nil {
			continue
		}
		if shadesLater(bg.Rect, d.Positioned[o].lastBox) && (liftRoot[o] < 0 || !liftOverSibling[liftRoot[o]]) {
			continue
		}
		cp := *bg
		cp.Rect.Y -= f.Y
		f.Backgrounds = append(f.Backgrounds, cp)
		bg.Lifted = true
	}

	for i := range layout.Images {

		im := &layout.Images[i]

		if f := floatOf(ownerOfChain(im.Boxes)); f != nil {

			cp := *im

			cp.Rect.Y -= f.Y

			if cp.HasClip {

				cp.Clip.Y -= f.Y

			}

			f.Images = append(f.Images, cp)

			im.Lifted = true

		}

	}

	// Every lifted element gets its layer before the floats are collected: a

	// lifted element whose only paint is a float still needs the layer that

	// float belongs to, and one made later would never be added below.

	for i := 0; i < n; i++ {

		floatOf(i)

	}

	// A float inside a lifted element (a hero's floated badge, figure or

	// search box) is that element's own: CSS paints an element's floats inside

	// its stacking context, so they belong over the layer the element cleared,

	// not under it with the page's other floats. Its rows keep their page

	// coordinates, so it is painted, and tapped, exactly where the flow drew

	// it — only its place in the stack changes. It is collected before the

	// layers are added so the layer's extent can grow to cover it, and put

	// back after them so that, on an equal key, it paints after the element it

	// belongs to: a layer is one unit, so the element's own surface paints

	// with it, and a float ordered ahead of it would be hidden under it. Its

	// text wraps around the float, so nothing of the element's own gets

	// covered.

	origLen := len(layout.Floats)

	promoted := make([]bool, origLen)

	var promotedInner []webFloat

	for i := 0; i < origLen; i++ {

		inner := &layout.Floats[i]

		if inner.Phase != webLayerFloat || inner.Lift || inner.Pin != webPinNone || inner.Root == 0 {

			continue

		}

		f := floatOf(ownerOfBox(inner.Root))

		if f == nil {

			continue

		}

		inner.Phase, inner.Key = f.Phase, f.Key

		// The lifted element's extent was measured from its own flow: a

		// float reaching past it must reach past the layer too, or the layer

		// is dropped as off-screen while the float is still on it.

		bottom := inner.Y

		switch {

		case inner.H > 0:

			bottom += inner.H

		default:

			bottom += int32(len(inner.Rows)) * layout.RowH

		}

		for _, r := range inner.Rects {

			bottom = max(bottom, inner.Y+r.Rect.Y+r.Rect.H)

		}

		for _, bg := range inner.Backgrounds {

			bottom = max(bottom, inner.Y+bg.Rect.Y+bg.Rect.H)

		}

		for _, im := range inner.Images {

			bottom = max(bottom, inner.Y+im.Rect.Y+im.Rect.H)

		}

		f.H = max(f.H, bottom-f.Y)

		f.W = max(f.W, inner.X+inner.W)

		promoted[i] = true

		promotedInner = append(promotedInner, *inner)

	}

	// A video is the element's inline content as much as its pictures are: a

	// clip inside a lifted hero belongs over the layer the element cleared,

	// not under it with the page's other play cards. It is copied into the

	// element's layer — before the layer is added below, since the copy is a

	// field of it — at the same page place, and the page entry, which keeps

	// the card's rectangle for its hit and its thumbnail decode, is marked so

	// the flow's video pass does not paint it a second time underneath. The

	// layer's extent grows to cover it, or a card still on screen is culled

	// with the layer.

	for i := range layout.Videos {

		v := &layout.Videos[i]

		if v.Lifted || v.Invisible {

			continue

		}

		f := floatOf(ownerOfChain(v.Boxes))

		if f == nil {

			continue

		}

		cp := *v

		cp.Rect.Y -= f.Y

		if cp.HasClip {

			cp.Clip.Y -= f.Y

		}

		cp.Lifted = true

		f.Videos = append(f.Videos, cp)

		v.Lifted = true

		f.H = max(f.H, v.Rect.Y+v.Rect.H-f.Y)

		f.W = max(f.W, v.Rect.X+v.Rect.W)

	}

	// The lifted layers go in with every other float, in document order, so

	// two of them that tie on stacking order paint the same way every time.

	for i := 0; i < n; i++ {

		if f, ok := floats[i]; ok {

			layout.Floats = append(layout.Floats, *f)

		}

	}

	// The floats of the page come first, then the lifted layers in document

	// order, then the floats promoted out of them: on an equal key the stable

	// sort keeps a float after the layer it was lifted for.

	kept := layout.Floats[:0]

	for i := 0; i < origLen; i++ {

		if !promoted[i] {

			kept = append(kept, layout.Floats[i])

		}

	}

	liftedLayers := append([]webFloat(nil), layout.Floats[origLen:]...)

	layout.Floats = append(append(kept, liftedLayers...), promotedInner...)

	sort.SliceStable(layout.Floats, func(i, j int) bool {

		a, b := &layout.Floats[i], &layout.Floats[j]

		if a.Phase != b.Phase {

			return a.Phase < b.Phase

		}

		return a.Key.less(b.Key)
	})
}

// webLinkNestedLayers points each negative child layer at the layer of the

// context that paints it (webFloat.Nested), now that the list is in paint

// order: the child's key is its context's key with the child's own level last,

// so the context is the float whose key is that key one level shorter. No

// earlier pass marks a child: the key finds its parent, whether that parent is

// a plain layer, a fixed bar or a sticky copy. A child of a sticky copy is

// also attached to the copy's own surface pass, so its border paints before

// the child and its words after it.

// A child whose context paints nothing of its own stays where it was, in its

// own pass. A context that stays in the flow has no layer to nest in, so its
// negative child is marked FlowNegative and placed in the flow's surface pass
// (layout.FlowBefore, FlowAfter and FlowEnd): after the context's own
// background and border when it has them, otherwise before the next surface
// that follows it. The context's border joins the same insertion and paints
// before the child, so one context never splits around another. CSS 2.1
// Appendix E paints negative contexts and their context's background and
// border before in-flow block backgrounds, not after them.
func webLinkNestedLayers(layout *webLayout) {
	if layout == nil {
		return
	}
	layout.FlowBefore, layout.FlowAfter, layout.FlowEnd = nil, nil, nil
	for i := range layout.Rects {
		layout.Rects[i].FlowBorder = false
	}
	for i := range layout.Floats {

		f := &layout.Floats[i]

		f.FlowBefore, f.FlowAfter, f.FlowEnd = nil, nil, nil

		f.Nested, f.FlowNegative, f.ContextBox = false, false, 0

	}

	for i := range layout.Stickies {

		layout.Stickies[i].FlowBefore, layout.Stickies[i].FlowAfter, layout.Stickies[i].FlowEnd = nil, nil, nil

	}

	// The negative children of each sticky copy, by the box of the context

	// that paints them: the copy's own surface pass is built from this, so

	// its border paints before the child and its words after it.

	stickyOrder := map[int][]int{}

	stickyContexts := map[int]map[int][]int{}

	addSticky := func(i, box int) {
		f := &layout.Floats[i]

		if box == 0 || f.StickyIndex <= 0 || f.StickyIndex > len(layout.Stickies) {

			return

		}

		if stickyContexts[f.StickyIndex] == nil {

			stickyContexts[f.StickyIndex] = map[int][]int{}

		}

		if _, seen := stickyContexts[f.StickyIndex][box]; !seen {

			stickyOrder[f.StickyIndex] = append(stickyOrder[f.StickyIndex], box)

		}

		stickyContexts[f.StickyIndex][box] = append(stickyContexts[f.StickyIndex][box], i)

	}

	// Resolve every child from its key alone: the parent layer is the float

	// one key level shorter, and a context without a layer places the child

	// in the flow's surface pass. No earlier pass marks the child.

	for i := range layout.Floats {

		f := &layout.Floats[i]

		if f.GroupOf != 0 || f.Key.n < 2 {

			continue

		}

		p := webDirectParentLayer(layout, f, i)

		if p == nil && f.Z >= 0 {

			// A flow context without a float of its own can sit between a

			// positive layer and the negative layer that owns its unit. Its

			// key still names that layer, so nest it there. A negative child

			// keeps its flow-context path below.

			if q := webNearestLayerAncestor(layout, f, i); q != nil && q.Z < 0 {

				p = q

			}

		}

		box := f.Key.levels[f.Key.n-2].box

		switch {

		case p != nil && (f.Z < 0 || p.Z < 0 || p.Phase != webLayerAbove):

			f.Nested = true

		case p == nil && f.Z < 0 && box != 0:

			f.FlowNegative, f.ContextBox = true, box

		default:

			continue

		}

		if f.Nested {

			// A child whose parent is a negative layer is painted by that

			// layer's own nested pass; only a child of a flat-copied layer

			// (or of the bar's context) needs its own sticky insertion.

			if p != nil && p.StickyIndex > 0 && p.Z >= 0 && !p.Nested {

				addSticky(i, box)

			}

			continue

		}

		addSticky(i, box)

	}
	// Insert the marked layers in paint order. A page context with its own
	// surface takes them right after it; one without a surface takes them
	// before the next flow surface that follows its box, or after every
	// surface. A context inside a positioned layer is placed in that layer's
	// own paint lists, so its surface and border are the ones just above it.
	var order []int
	byContext := map[int][]int{}
	var layerOwners []int
	layerOrder := map[int][]int{}
	layerContexts := map[int]map[int][]int{}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if !f.FlowNegative {
			continue
		}
		if owner := webFlowNegativeOwner(layout, i); owner >= 0 {
			if _, seen := layerContexts[owner]; !seen {
				layerOwners = append(layerOwners, owner)
				layerContexts[owner] = map[int][]int{}
			}
			if _, seen := layerContexts[owner][f.ContextBox]; !seen {
				layerOrder[owner] = append(layerOrder[owner], f.ContextBox)
			}
			layerContexts[owner][f.ContextBox] = append(layerContexts[owner][f.ContextBox], i)
			continue
		}
		if _, seen := byContext[f.ContextBox]; !seen {
			order = append(order, f.ContextBox)
		}
		byContext[f.ContextBox] = append(byContext[f.ContextBox], i)
	}
	layout.FlowBefore, layout.FlowAfter, layout.FlowEnd = webFlowInsertions(layout.Backgrounds, layout.Rects, order, byContext)
	for _, owner := range layerOwners {
		f := &layout.Floats[owner]
		f.FlowBefore, f.FlowAfter, f.FlowEnd = webFlowInsertions(f.Backgrounds, f.Rects, layerOrder[owner], layerContexts[owner])

		webMoveHostRootBorder(f)

		// The layer paints these boxes itself. Their page copies must not
		// paint again under it (a transparent layer would show a ghost
		// border and background at the flow's coordinates).
		boxes := map[int]bool{}
		for i := range f.Backgrounds {
			if f.Backgrounds[i].BoxID != 0 {
				boxes[f.Backgrounds[i].BoxID] = true
			}
		}
		for i := range layout.Backgrounds {
			if boxes[layout.Backgrounds[i].BoxID] {
				layout.Backgrounds[i].InLayer = true
			}
		}
		for i := range layout.Rects {

			if boxes[layout.Rects[i].BoxID] && layout.Rects[i].IsBorder {

				layout.Rects[i].FlowBorder = true

			}

		}

	}

	for si, order := range stickyOrder {

		if si <= 0 || si > len(layout.Stickies) {

			continue

		}

		f := &layout.Stickies[si-1]

		f.FlowBefore, f.FlowAfter, f.FlowEnd = webFlowInsertions(f.Backgrounds, f.Rects, order, stickyContexts[si])

		webMoveHostRootBorder(f)

	}
}

// webNearestLayerAncestor is the float whose key is the longest prefix of f's:
// the closest layer ancestor, even when a flow context without a float sits
// between them. A direct parent layer is the one-level case. The link pass uses
// it for a positive layer under a negative one through such a context.
func webNearestLayerAncestor(layout *webLayout, f *webFloat, self int) *webFloat {

	if layout == nil || f == nil || f.Key.n < 2 {

		return nil

	}

	var best *webFloat

	for j := range layout.Floats {

		if j == self {

			continue

		}

		p := &layout.Floats[j]

		if p.Key.n >= f.Key.n || !f.Key.hasPrefix(p.Key) {

			continue

		}

		if best == nil || p.Key.n > best.Key.n {

			best = p

		}

	}

	return best

}

// webDirectParentLayer is the float one stacking-key level above f: its key is

// a prefix of f's key and exactly one level shorter. That float is the layer

// whose surface paints f, so the link pass can find it from the key alone.

func webDirectParentLayer(layout *webLayout, f *webFloat, self int) *webFloat {

	if layout == nil || f == nil || f.Key.n < 2 {

		return nil

	}

	for j := range layout.Floats {

		if j == self {

			continue

		}

		p := &layout.Floats[j]

		if p.Key.n == f.Key.n-1 && f.Key.hasPrefix(p.Key) {

			return p

		}

	}

	return nil

}

// webMoveHostRootBorder paints the host's own border with its background,

// before any negative child and before the content that follows (CSS 2.1

// Appendix E, step 2). A child whose context is not the host itself would

// otherwise leave the border in the later rect pass, which then covered it.

func webMoveHostRootBorder(f *webFloat) {
	if f == nil || f.Root == 0 {
		return
	}

	var borders []int

	for i := range f.Rects {

		r := &f.Rects[i]

		if r.BoxID == f.Root && r.IsBorder && !r.FlowBorder {

			r.FlowBorder = true

			borders = append(borders, i)

		}

	}

	if len(borders) == 0 {

		return

	}

	at := -1

	for i := range f.Backgrounds {

		bg := &f.Backgrounds[i]

		if bg.BoxID == f.Root && !bg.Lifted && !bg.Inner {

			at = i

		}

	}

	if at < 0 {

		if len(f.Backgrounds) == 0 {

			f.FlowEnd = append([]webFlowInsertion{{Borders: borders}}, f.FlowEnd...)

			return

		}

		if f.FlowBefore == nil {

			f.FlowBefore = map[int][]webFlowInsertion{}

		}

		f.FlowBefore[0] = append(f.FlowBefore[0], webFlowInsertion{Borders: borders})

		return

	}

	if f.FlowAfter == nil {

		f.FlowAfter = map[int][]webFlowInsertion{}

	}

	f.FlowAfter[at] = append(f.FlowAfter[at], webFlowInsertion{Borders: borders})

}

// webFlowInsertions builds the surface pass for the given contexts: each
// context's border and negative layers sit after its own last background, or
// before the next flow surface when it has no background, or at the end. The
// page pass and a layer's own pass share this rule; only the lists differ.
func webFlowInsertions(bgs []webBackgroundPaint, rects []webRect, order []int, byContext map[int][]int) (map[int][]webFlowInsertion, map[int][]webFlowInsertion, []webFlowInsertion) {
	lastOwn := map[int]int{}
	for i := range bgs {
		if bgs[i].Lifted || bgs[i].Inner || bgs[i].BoxID == 0 {
			continue
		}
		lastOwn[bgs[i].BoxID] = i
	}
	var before, after map[int][]webFlowInsertion
	var end []webFlowInsertion
	for _, box := range order {
		// The context's own border is painted with its surface, after the
		// background and before the negative child (CSS 2.1 Appendix E,
		// step 4). The main rect pass skips it once FlowBorder is set.
		ins := webFlowInsertion{Layers: byContext[box]}
		for i := range rects {
			if rects[i].IsBorder && rects[i].BoxID == box {
				rects[i].FlowBorder = true
				ins.Borders = append(ins.Borders, i)
			}
		}
		if at, ok := lastOwn[box]; ok {
			after = webAddFlowInsertion(after, at, ins)
			continue
		}
		at := webFirstSurfaceAfter(bgs, box)
		if at >= len(bgs) {
			end = append(end, ins)
			continue
		}
		before = webAddFlowInsertion(before, at, ins)
	}
	return before, after, end
}

// webFlowNegativeOwner is the float of the positioned layer around a flow
// context's negative child, when that context lives inside one. Its paint
// lists, not the page's, hold the context's background and border. A page-level
// context has no such float and returns -1.
func webFlowNegativeOwner(layout *webLayout, i int) int {
	if layout == nil || i < 0 || i >= len(layout.Floats) {
		return -1
	}
	f := &layout.Floats[i]
	if f.ParentLayer <= 0 {
		return -1
	}
	for j := range layout.Floats {
		p := &layout.Floats[j]
		if j != i && p.Layer == f.ParentLayer && p.StickyIndex == 0 {
			return j
		}
	}
	return -1
}

// webAddFlowInsertion adds one context's border and negative layers at a
// surface point, keeping the map lazy.
func webAddFlowInsertion(m map[int][]webFlowInsertion, at int, ins webFlowInsertion) map[int][]webFlowInsertion {
	if m == nil {
		m = map[int][]webFlowInsertion{}
	}
	m[at] = append(m[at], ins)
	return m
}

// webFirstFlowSurfaceAfter is the first background in paint order that comes
// after the context box in tree order, or the list's length when none does.
// A context with no surface of its own paints its negative child before that
// surface, as CSS paints the context's content.
func webFirstSurfaceAfter(bgs []webBackgroundPaint, box int) int {
	key := webPaintTree(box, false)
	for i := range bgs {
		bg := &bgs[i]
		if bg.BoxID != 0 && webPaintTree(bg.BoxID, bg.Inner) > key {
			return i
		}
	}
	return len(bgs)
}

// webIntsHave reports whether a short list of ints contains v.

func webIntsHave(list []int, v int) bool {

	for _, x := range list {

		if x == v {

			return true

		}

	}

	return false

}

// --- Paint -------------------------------------------------------------------

// paintRuns is webLayout.paintRuns for a layer's own rows. strip drops the

// runs' clips, which for a pinned sticky copy were measured at its place in

// the flow. Render thread.

func (f *webFloat) paintRuns(i int, strip bool) []webPaintRun {

	if f == nil || i < 0 || i >= len(f.Rows) {

		return nil

	}

	if len(f.paint) != len(f.Rows) {

		f.paint = make([]webPaintRow, len(f.Rows))

	}

	p := &f.paint[i]

	if !p.built {

		p.runs = webBuildPaintRuns(f.Rows[i].Runs)

		if strip {

			for j := range p.runs {

				p.runs[j].run.HasClip = false

			}

		}

		p.built = true

	}

	return p.runs

}

// webPaintNestedLayers paints the layers a layer holds inside itself: the
// negative z-index children of the context it paints for. CSS stacks them
// after the context's background and borders and before its content, so a
// `z-index: -1` glow behind a card's words shows over the card's colour and
// under the words — not under the whole page's text, where a page-level
// negative pass would put it.
func webPaintNestedLayers(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, top int32) {

	webPaintNestedLayersSelect(r, config, doc, layout, rect, f, top, false)

}

// webPaintNestedLayersAfter paints the positive children of a negative layer

// after its content, where CSS puts a stacking context's positive children.

// They are nested so they stay inside the unit the layer paints (a pinned

// bar's surface), not in the page's own layers pass.

func webPaintNestedLayersAfter(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, top int32) {

	webPaintNestedLayersSelect(r, config, doc, layout, rect, f, top, true)

}

// webPaintNestedLayersSelect paints the nested children on one side of the

// layer's content: above=false before it (negative layers), above=true after

// it (positive layers).

func webPaintNestedLayersSelect(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, top int32, above bool) {

	if r == nil || f == nil || layout == nil {

		return

	}

	for i := range layout.Floats {

		c := &layout.Floats[i]

		if c == f || !c.Nested || c.GroupOf != 0 {

			continue

		}

		if above == (c.Z < 0) {

			continue

		}

		// This layer's children: a flow context without a float can sit

		// between them, so a deep child belongs to its nearest float, not

		// to the layer group. ParentLayer names the group, which is also

		// the bar's, so it cannot pick the painter for a deep child.

		if c.Key.n <= f.Key.n || !c.Key.hasPrefix(f.Key) {

			continue

		}

		if c.Key.n == f.Key.n+1 {

			if c.ParentLayer != f.Layer {

				continue

			}

		} else if webNearestLayerAncestor(layout, c, i) != f {

			continue

		}

		webPaintNestedLayer(r, config, doc, layout, rect, f, c, top)

	}

}

// webPaintNestedLayer paints one child layer inside its parent's surface, with
// its clip, blend or transform. The nested pass and a flow context's negative
// child in a layer share it, so both kinds of child paint the same way.
func webPaintNestedLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f, c *webFloat, top int32) {
	offset := rect.Y + f.Y - top
	restore := webClipPaint(r, rect, c.Clip, c.HasClip, rect.X, rect.Y-offset)
	// A nested layer with a 3D transform is projected inside this surface: the
	// parent surface already carries the parent's transform, and the parent's
	// `perspective` property projects the child. A 2D-transformed child of a
	// perspective parent takes the same path so it is foreshortened too.
	if webLayerHas3D(doc, c) || (webLayerTransformStyle(doc, f).HasPerspective && webLayerTransformStyle(doc, c).HasTransform2D) {
		if drawWebPerspectiveNestedLayer(r, config, doc, layout, rect, f, c, top) {
			restore()
			return
		}
	}
	// A nested layer with a mix-blend-mode blends with what its ancestor's
	// surface already holds — that surface is the isolation boundary CSS
	// gives the ancestor, so nothing painted outside it can be blended.
	if mode := webLayerBlend(doc, c); mode != webBlendNormal {
		cw, ch := c.W, c.H
		if ch <= 0 {
			ch = int32(len(c.Rows)) * layout.RowH
		}
		aff := webTransformIdentity
		if m, ok := webLayerMatrix(doc, layout, c); ok {
			ccx, ccy := webLayerOrigin(doc, layout, c, cw, ch)
			aff = webAffineAbout(m, ccx, ccy)
		}
		px, py := f.X, f.Y
		if pf := webFloatForLayer(layout, f.Layer); pf != nil {
			px, py = pf.X, pf.Y
		}
		aff[4] += float64(c.X-px) + float64(rect.X)
		aff[5] += float64(c.Y-py) + float64(top)
		if webBlendLayerPaint(r, config, doc, layout, c, cw, ch, aff, mode, 255, c.Clip, c.HasClip, rect.X+c.X, top+(c.Y-f.Y)) {
			restore()
			return
		}
	}
	// A nested layer with its own rotation or scale is composited through
	// that matrix inside this surface: the surface's composite already
	// carries the ancestor's transform, so only the child's own is left to
	// apply, about its own box's centre and in this surface's coordinates.
	if m, ok := webLayerMatrix(doc, layout, c); ok {
		cw, ch := c.W, c.H
		if ch <= 0 {
			ch = int32(len(c.Rows)) * layout.RowH
		}
		if surf, ok := webLayerSurface(r, config, doc, layout, c, cw, ch); ok {
			ocx, ocy := webLayerOrigin(doc, layout, c, cw, ch)
			aff := webAffineAbout(m, ocx, ocy)
			// The surface's origin is the layer's own place on the page (the
			// float being painted may be a local copy at 0,0, so take the page
			// place from the layer's own float).
			px, py := f.X, f.Y
			if pf := webFloatForLayer(layout, f.Layer); pf != nil {
				px, py = pf.X, pf.Y
			}
			aff[4] += float64(c.X-px) + float64(rect.X)
			aff[5] += float64(c.Y-py) + float64(top)
			// The surface starts a margin before the layer's own corner.
			aff = webAffineShift(aff, -surf.pad[0], -surf.pad[1])
			webDrawSurfaceQuad(r, surf.tex, surf.w, surf.h, aff, 255)
			surf.tex.Destroy()
			restore()
			return
		}
	}
	drawWebLayer(r, config, doc, layout, rect, c, top+(c.Y-f.Y), false)
	restore()
}

// drawWebFlowSurfaces paints the flow's backgrounds in paint order, with each
// flow stacking context's border and negative layers at the place its context
// gives them (layout.FlowBefore, FlowAfter and FlowEnd). CSS 2.1 Appendix E
// paints those negative contexts after the context's own surface and before
// the in-flow surfaces that follow it. One insertion holds the whole context,
// so its border and layers never split around another context.
func drawWebFlowSurfaces(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, offset int32) {
	if layout == nil {
		return
	}
	drawLayer := func(i int) {
		if i >= 0 && i < len(layout.Floats) {
			drawWebFloatLayer(r, config, doc, layout, rect, &layout.Floats[i], offset)
		}
	}
	drawBorder := func(i int) {
		if i >= 0 && i < len(layout.Rects) {
			drawWebFlowBorder(r, doc, &layout.Rects[i], rect, offset)
		}
	}
	drawInsertion := func(in webFlowInsertion) {
		for _, n := range in.Borders {
			drawBorder(n)
		}
		for _, n := range in.Layers {
			drawLayer(n)
		}
	}
	for i := range layout.Backgrounds {
		for _, in := range layout.FlowBefore[i] {
			drawInsertion(in)
		}
		drawWebFlowBackground(r, config, doc, layout, &layout.Backgrounds[i], rect, offset)
		for _, in := range layout.FlowAfter[i] {
			drawInsertion(in)
		}
	}
	for _, in := range layout.FlowEnd {
		drawInsertion(in)
	}
}

// drawWebFlowBorder paints one border that webLinkNestedLayers moved into the
// flow's surface pass, so its stacking context paints the border before the
// context's negative child. It shares the main rect painter's geometry.
func drawWebFlowBorder(r *sdl.Renderer, doc *webDocument, bg *webRect, rect sdl.Rect, offset int32) {
	if r == nil || bg == nil || !bg.FlowBorder {
		return
	}
	drawWebRectPaint(r, doc, bg, rect, offset)
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
}

// webBoxInPinnedSticky reports whether box belongs to a sticky bar that is
// pinned at this scroll. Its page surface must not paint then: the pinned copy
// paints the bar's whole subtree, so a page background left a second block at
// the bar's flow place.
func webBoxInPinnedSticky(doc *webDocument, layout *webLayout, rect sdl.Rect, offset int32, box int) bool {
	if doc == nil || layout == nil || box == 0 {
		return false
	}
	for i := range layout.Stickies {
		f := &layout.Stickies[i]
		if f.Root == 0 {
			continue
		}
		if _, pinned := webStickyPinnedTop(f, rect, offset); !pinned {
			continue
		}
		for j := range doc.Stickies {
			s := &doc.Stickies[j]
			if s.rootBox == f.Root && box >= s.rootBox && box <= s.lastBox {
				return true
			}
		}
	}
	return false
}

// drawWebFlowBackground paints one background of the flow: a shadow, a picture,
// a gradient or a colour, with the blend mode of the box that owns it.
func drawWebFlowBackground(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, bg *webBackgroundPaint, rect sdl.Rect, offset int32) {
	if bg.BoxID != 0 && webBoxInPinnedSticky(doc, layout, rect, offset, bg.BoxID) {
		// The pinned copy paints the whole bar; its page background would be
		// a second block at the bar's flow place.
		return
	}
	if bg.Lifted {
		// Painted with its positioned element (webLiftPositioned).
		return
	}
	if bg.InLayer {
		// Its box is inside a positioned layer, which paints it in that
		// layer's own surface pass (drawWebLayer).
		return
	}
	_ = r.SetDrawBlendMode(webBlendModeForBoxID(doc, bg.BoxID))
	y := rect.Y + bg.Rect.Y - offset
	if bg.Shadow {
		// A soft shadow reaches past its box by the blur, so it has
		// its own visibility test.
		drawWebShadowPaint(r, *bg, rect.X+bg.Rect.X, y, rect)
		return
	}
	if y+bg.Rect.H <= rect.Y || y >= rect.Y+rect.H || bg.Rect.W <= 0 || bg.Rect.H <= 0 {
		return
	}
	if bg.Image != "" {
		drawWebImage(r, config, doc, webImagePos{
			Key: bg.Image, Rect: bg.Rect, ObjectFit: bg.ObjectFit,
			ObjectPosition: bg.ObjectPosition, Opacity: bg.Opacity,
			CropX0: bg.CropX0, CropY0: bg.CropY0, CropX1: bg.CropX1, CropY1: bg.CropY1,
			Radius: bg.Radius,
		}, rect.X+bg.Rect.X, y)
		return
	}
	if bg.HasGradient {
		drawWebGradient(r, sdl.Rect{X: rect.X + bg.Rect.X, Y: y, W: bg.Rect.W, H: bg.Rect.H}, bg.Radius, bg.Gradient)
		return
	}
	boxBlend := webBlendNormal
	if bg.BoxID != 0 {
		if b, ok := doc.Boxes[bg.BoxID]; ok {
			boxBlend = b.style.BlendMode
		}
	}
	if boxBlend != webBlendNormal && boxBlend != webBlendMultiply && boxBlend != webBlendScreen {
		backdrop := webReadBackdropColor(r, rect.X+bg.Rect.X, y, bg.Rect.W, bg.Rect.H)
		blended := webSoftwareBlendColor(boxBlend, bg.Color, backdrop)
		_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		webPaintFill(r, rect.X+bg.Rect.X, y, bg.Rect.W, bg.Rect.H, bg.Radius, blended)
		return
	}
	webPaintFill(r, rect.X+bg.Rect.X, y, bg.Rect.W, bg.Rect.H, bg.Radius, bg.Color)
}

// drawWebLayerPhase paints the layers of one pass (negative z-index layers,

// or the floats) at the page's current scroll.

func drawWebLayerPhase(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, offset int32, phase uint8) {

	for i := range layout.Floats {

		if layout.Floats[i].Phase != phase || layout.Floats[i].Nested || layout.Floats[i].FlowNegative {
			// A nested layer is painted by the one that holds it, and a flow
			// context's negative child by the surface pass that owns its
			// place in the flow (drawWebPageContent).
			continue
		}

		drawWebFloatLayer(r, config, doc, layout, rect, &layout.Floats[i], offset)

	}

}

// drawWebTopLayers paints what sits over the flow — positioned layers and

// pinned sticky bars — as one stack in stacking-key order, so a z-index: 5

// header covers a z-index: 1 badge scrolling under it and a z-index: 10

// dropdown covers the header.

func drawWebTopLayers(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, offset int32) {

	floats, stickies := layout.Floats, layout.Stickies

	i, j := 0, 0

	for {

		for i < len(floats) && floats[i].Phase != webLayerAbove {

			i++

		}

		haveF, haveS := i < len(floats), j < len(stickies)

		if !haveF && !haveS {

			return

		}

		if haveS && (!haveF || stickies[j].Key.less(floats[i].Key)) {

			drawWebStickyLayer(r, config, doc, layout, rect, &stickies[j], offset)

			j++

			continue

		}

		// A layer inside a sticky bar is drawn with the bar while it is

		// pinned (webCollectStickies), not again at its page place.

		if s := floats[i].StickyIndex; s > 0 && s <= len(stickies) {

			if _, pinned := webStickyPinnedTop(&stickies[s-1], rect, offset); pinned {

				i++

				continue

			}

		}

		if floats[i].Nested {
			// A nested layer is painted by the layer that holds it (its own
			// stacking context), including into a group surface, so painting it
			// here as well would draw it twice.
			i++
			continue
		}
		drawWebFloatLayer(r, config, doc, layout, rect, &floats[i], offset)

		i++

	}

}

// webLayerTop is where a layer's top edge is on screen: at its page place

// moved by the scroll, or — pinned to the screen — at its place in the view

// whatever the scroll. view is the page's rectangle on screen.

func webLayerTop(f *webFloat, view sdl.Rect, offset int32) int32 {

	switch f.Pin {

	case webPinTop:

		return view.Y + f.Y

	case webPinBottom:

		return view.Y + view.H - f.H - f.Bottom

	case webPinCenter:

		return view.Y + (view.H-f.H)/2 + f.Y

	}

	return view.Y + f.Y - offset

}

// webPinnedHitRect is a pinned layer's hit (webLinkHit.Pinned) on screen:

// view is the page's rectangle there. ok is false for any other hit.

func webPinnedHitRect(layout *webLayout, hit webLinkHit, view sdl.Rect) (sdl.Rect, bool) {

	if layout == nil || hit.Pinned <= 0 || hit.Pinned > len(layout.Floats) {

		return sdl.Rect{}, false

	}

	top := webLayerTop(&layout.Floats[hit.Pinned-1], view, 0)

	return sdl.Rect{X: view.X + hit.Box.X, Y: top + hit.Box.Y, W: hit.Box.W, H: hit.Box.H}, true

}

// drawWebFloatLayer paints one positioned layer or float at its page place

// (or its place on the screen when pinned), inside its containing block's

// clip when it has one.

func drawWebFloatLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, offset int32) {

	if f.GroupOf > 0 {

		// Painted into its opacity group's target, which composites once.

		return

	}

	top := webLayerTop(f, rect, offset)

	h := f.H

	if h <= 0 {

		h = int32(len(f.Rows)) * layout.RowH

	}

	if top+h <= rect.Y || top >= rect.Y+rect.H {

		return

	}

	// CSS `backdrop-filter` filters the pixels behind this element's box
	// before the element paints, the way a browser does. It runs on the
	// current render target (the page, or an ancestor group surface), so an
	// element painted inside a group filters that group's ink.
	if bf := webFloatBackdropFilter(doc, f); bf != "" && bf != "none" {
		webApplyBackdropFilter(r, sdl.Rect{X: rect.X + f.X, Y: top, W: f.W, H: h}, bf, webCssPixelScale(layout))
	}
	// A 3D transform (or a 2D one under a perspective or 3D ancestor) is
	// composited through the element's 4x4 matrix: the layer paints into its
	// surface and that surface is projected as a textured mesh
	// (webpage_transform3d.go).
	if m3, ok := webLayerMatrix3D(doc, layout, f); ok {
		if drawWebPerspectiveLayer(r, config, doc, layout, rect, f, offset, m3) {
			return
		}
	}

	// An isolating group with a blended descendant paints into a surface of its
	// own first (webLiftGroupBackgrounds put the element's own background in
	// it), so its descendants blend with the group's ink and not with the page.
	// A layer with a matrix or an opacity group already has such a surface.
	if f.HasGroupSurface {
		if _, hasMatrix := webLayerMatrix(doc, layout, f); !hasMatrix {
			fade := uint8(255)
			if f.HasGroupOpacity {
				if f.GroupOpacity <= 0 {
					return
				}
				if f.GroupOpacity < 0.999 {
					fade = uint8(math.Round(255 * f.GroupOpacity))
				}
			}
			if drawWebGroupSurface(r, config, doc, layout, rect, f, offset, fade) {
				return
			}
		}
	}
	// A fade is composited once, by the outermost group: a layer painted inside a
	// group that already composites the fade carries it at full alpha, so a
	// nested child is not faded twice (the group's own target does the fading).
	faded := f.HasGroupOpacity && f.GroupOpacity < 0.999 && !webGroupAncestorFades(doc, layout, f)
	// A mix-blend-mode layer blends with the pixels already painted beneath it
	// (webBlendLayerPaint): its own surface is composited through the same
	// affine the transform path uses, then blended through the mode.
	if mode := webLayerBlend(doc, f); mode != webBlendNormal && !webLayerHas3D(doc, f) {
		w := f.W
		h := f.H
		if h <= 0 {
			h = int32(len(f.Rows)) * layout.RowH
		}
		aff := webTransformIdentity
		if m, ok := webLayerMatrix(doc, layout, f); ok {
			ocx, ocy := webLayerOrigin(doc, layout, f, w, h)
			aff = webAffineAbout(m, ocx, ocy)
		}
		aff[4] += float64(rect.X) + float64(f.X)
		aff[5] += float64(top)
		if composed, ok := webComposeAncestorTransforms(doc, layout, f, aff); ok {
			aff = composed
		}
		alpha := uint8(255)
		if faded {
			if f.GroupOpacity <= 0 {
				return
			}
			alpha = uint8(math.Round(255 * f.GroupOpacity))
		}
		if webBlendLayerPaint(r, config, doc, layout, f, w, h, aff, mode, alpha, f.Clip, f.HasClip, rect.X+f.X, top) {
			return
		}
	}
	// A rotation, scale or skew is composited through the element's 2D matrix:
	// the layer paints into an offscreen surface the size of its box and that
	// surface is drawn through the transform, so the element occupies the
	// footprint a browser gives it while its flow geometry stays put. A
	// translate-only or identity transform returns false here and keeps the
	// axis-aligned pass below, byte for byte.
	if m, ok := webLayerMatrix(doc, layout, f); ok {
		if drawWebAffineLayer(r, config, doc, layout, rect, f, offset, m) {
			return
		}
	} else if webFloatHasTransformedAncestor(doc, layout, f) {
		// A layer with no transform of its own still rides every transformed
		// ancestor: CSS applies the ancestor's transform to the whole subtree,
		// so a positioned child inside a rotated card is rotated with it.
		// Compose the ancestor matrices through an identity own matrix.
		if drawWebAffineLayer(r, config, doc, layout, rect, f, offset, webTransformIdentity) {
			return
		}
	}
	// An `opacity` below 1 fades the element as one group: its whole subtree is
	// painted at full opacity into a render target and that target composited
	// once at the group's alpha, so two overlapping children do not fade twice
	// (webpage.go unbakes the group alpha from their colours for this).
	if faded {

		self := 0

		for i := range layout.Floats {

			if &layout.Floats[i] == f {

				self = i

				break

			}

		}

		if drawWebLayerGroup(r, config, doc, layout, rect, f, top, self) {

			return

		}

	}
	restore := webClipPaint(r, rect, f.Clip, f.HasClip, rect.X, rect.Y-offset)
	drawWebLayer(r, config, doc, layout, rect, f, top, false)
	restore()
}

// webLayerOwnPaint gives a layer the paint its own root box declares — its
// background (a colour, a gradient or a background image) and its border edges —
// in the layer's own coordinates, when the layer's paint list has none of it.
//
// The flow paint pass builds these for a box that lays out rows of its own, so a
// positioned box whose only content is layers (or nothing at all) never gets a
// record: its background and border were then dropped entirely — an isolating
// ancestor like that had no own paint to put inside its group surface, and a
// transformed empty box painted nothing at all. The records are the same shapes
// the flow pass emits, from the same style fields, so colours, radii, gradients,
// background images and border widths/styles match what a non-isolating box
// paints.
// usedW and usedH are the layer's used border-box size in layout pixels when
// the layout resolved them from the containing block (an inset-stretched box),
// or 0 to read the size from the style. A box with no width or height of its own
// is sized only by its insets — `position:absolute; inset:0` over a hero card, a
// scrim, an overlay — and the surface had no size to paint, so it vanished.
func webLayerOwnPaint(doc *webDocument, st webStyle, layout *webLayout, sub *webLayout, boxID int, usedW, usedH int32) {
	if sub == nil || st.Invisible {
		return
	}
	scale := webCssPixelScale(layout)
	if scale <= 0 {
		scale = 1
	}
	w := usedW
	if w <= 0 && st.Width > 0 {
		w = int32(math.Round(st.Width * scale))
	}
	h := usedH
	if h <= 0 && st.Height > 0 {
		h = int32(math.Round(webHeightContentTarget(st, st.Height) * scale))
	}
	if w <= 0 || h <= 0 {
		return
	}
	box := sdl.Rect{X: 0, Y: 0, W: w, H: h}
	radius := int32(math.Round(st.Radius * scale))
	if half := min32(w, h) / 2; radius > half {
		radius = half
	}
	// The surface the block paint built already carries the box's background
	// layers with the flow pass's own tile geometry. Painting the fill again
	// there would either cover those tiles (they go in behind a later lift) or
	// duplicate every one of them, so the fill is only the surface's own when
	// the box has no background layers at all.
	done := false
	for _, bg := range sub.Backgrounds {
		if bg.HasGradient || bg.Image != "" {
			done = true
			break
		}
	}
	if st.HasBg && !done && !webPaintHasBoxBackgrounds(sub, boxID) {
		color := webOpacityColor(st.Background, st)
		sub.Backgrounds = append(sub.Backgrounds, webBackgroundPaint{
			BoxID: boxID, Rect: box, Color: color, Radius: radius,
		})
		sub.Rects = append(sub.Rects, webRect{
			BoxID: boxID, Rect: box, Color: color, Radius: radius, BackgroundFill: true,
		})
		// Background layers (a gradient, an image) paint where their own size,
		// position and repeat put them, through the same geometry the flow pass
		// uses (webBackgroundLayerGeometry, webBackgroundTiles), so an isolating
		// box and a plain one with the same style tile identically.
		layers := make([]webBackgroundLayerStyle, 0, webMaxBackgroundLayers)
		for i := 0; !done && i < st.BackgroundLayerCount && i < webMaxBackgroundLayers; i++ {
			layers = append(layers, st.BackgroundLayers[i])
		}
		if !done && len(layers) == 0 && (st.HasGradient || st.BackgroundImage != "") {
			layer := webBackgroundLayerStyle{
				Image: st.BackgroundImage, Size: st.BackgroundSize,
				Position: st.BackgroundPosition, Repeat: st.BackgroundRepeat,
			}
			if st.HasGradient && st.Gradient != nil {
				layer.Gradient, layer.HasGradient = st.Gradient, true
			}
			layers = append(layers, layer)
		}
		remaining := webMaxBackgroundTiles
		for i := len(layers) - 1; i >= 0 && remaining > 0; i-- {
			layer := layers[i]
			if layer.Image == "" && !layer.HasGradient {
				continue
			}
			layerRect, fit := webBackgroundLayerGeometry(box, layer, doc, scale)
			tiles := webBackgroundTiles(box, layerRect, layer.Repeat)
			if len(tiles) > remaining {
				tiles = tiles[:remaining]
			}
			remaining -= len(tiles)
			if layer.HasGradient && layer.Gradient != nil {
				layerColor := webGradientAverage(*layer.Gradient)
				for _, tile := range tiles {
					sub.Backgrounds = append(sub.Backgrounds, webBackgroundPaint{
						BoxID: boxID, Rect: tile,
						Color:       webFadeColor(layerColor, doc.Paper, st),
						Gradient:    webFadeGradient(*layer.Gradient, doc.Paper, st),
						HasGradient: true, Radius: radius,
					})
				}
			}
			if layer.Image != "" {
				for _, tile := range tiles {
					cx0, cy0, cx1, cy1 := webBackgroundTileCrop(tile, layerRect)
					sub.Backgrounds = append(sub.Backgrounds, webBackgroundPaint{
						BoxID: boxID, Rect: tile, Image: layer.Image,
						ObjectFit: fit, ObjectPosition: layer.Position,
						CropX0: cx0, CropY0: cy0, CropX1: cx1, CropY1: cy1,
						Opacity: webPaintOpacity(st),
					})
				}
			}
		}
	}
	if webPaintHasBoxEdges(sub, boxID) {
		// The paint already carries this box's edges (the flow pass drew them
		// with the box's own geometry); the surface does not draw them again.
		return
	}
	if !(st.BorderLeft || st.BorderRight || st.BorderTop || st.BorderBottom || st.BoxBorder) {
		return
	}
	// An edge without a colour of its own is currentColor: the element's own
	// computed colour, resolved the way the flow pass resolves it
	// (webCurrentColor), not the colour of any text that happens to be in the
	// layer.
	color := webCurrentColor(st, doc)
	if st.HasBorderColor {
		color = st.BorderColor
	}
	color = webOpacityColor(color, st)
	for side, want := range []bool{st.BorderLeft, st.BorderRight, st.BorderTop, st.BorderBottom} {
		if !want && !st.BoxBorder {
			continue
		}
		thickness := int32(math.Round(st.BorderSideWidth[side] * scale))
		if thickness <= 0 {
			thickness = int32(math.Round(st.BorderWidth * scale))
		}
		if thickness < 1 {
			thickness = 1
		}
		style := webBorderSideStyle(&st, side)
		if style == webBorderNone || style == webBorderHidden {
			continue
		}
		edge := color
		if st.BorderSideHasColor[side] {
			edge = webOpacityColor(st.BorderSideColor[side], st)
		}
		var edgeRect sdl.Rect
		switch side {
		case 0: // left
			edgeRect = sdl.Rect{X: 0, Y: 0, W: thickness, H: h}
		case 1: // right
			edgeRect = sdl.Rect{X: w - thickness, Y: 0, W: thickness, H: h}
		case 2: // top
			edgeRect = sdl.Rect{X: 0, Y: 0, W: w, H: thickness}
		case 3: // bottom
			edgeRect = sdl.Rect{X: 0, Y: h - thickness, W: w, H: thickness}
		}
		sub.Rects = append(sub.Rects, webRect{
			BoxID: boxID, Rect: edgeRect, Color: edge, Thickness: thickness, BorderStyle: style,
		})
	}
}

// webGroupAncestorFades reports whether a layer above this one in its own layer
// chain already composites an opacity group, which fades everything nested in
// it once. The nested layer then paints at full alpha and the outer group's
// composite carries the fade.
func webGroupAncestorFades(doc *webDocument, layout *webLayout, f *webFloat) bool {
	if doc == nil || layout == nil || f == nil || f.Layer <= 0 || f.Layer > len(doc.Layers) {
		return false
	}
	idx := doc.Layers[f.Layer-1].parent
	for depth := 0; depth < 32 && idx > 0 && idx <= len(doc.Layers) && idx != f.Layer; depth++ {
		for i := range layout.Floats {
			g := &layout.Floats[i]
			if g.Layer == idx && g.Layer != f.Layer && g.HasGroupOpacity && g.GroupOpacity < 0.999 {
				return true
			}
		}
		idx = doc.Layers[idx-1].parent
	}
	return false
}

// drawWebGroupSurface paints an isolating layer — its own background and
// borders, which webLiftGroupBackgrounds moved off the page, and the layers
// nested in it — into a render target of its own, then composites that target
// once, at full alpha, where the layer sits. That target is the group's
// backdrop: a `mix-blend-mode` descendant painted inside it blends with the
// element's own ink and with nothing painted behind the group on the page, which
// is the isolation CSS gives a transform, a filter, `will-change` or
// `isolation: isolate`. It reports whether it drew.
func drawWebGroupSurface(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, offset int32, alpha uint8) bool {
	if r == nil || f == nil || layout == nil || !r.RenderTargetSupported() {
		return false
	}
	w, h := f.W, f.H
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	if w <= 0 || h <= 0 || w > webMaxTransformTexPx || h > webMaxTransformTexPx {
		return false
	}
	fi := webFloatFilter(doc, f)
	cp := webFloatClipPath(doc, f)
	// CSS `filter`'s drop-shadow() paints outside the element's box, so the
	// surface grows by its reach on each side (webFilterDropShadowMargin) and
	// the layer is painted inside that margin. A clip-path keeps the surface
	// at the box's size, because its shape is measured against the box.
	scale := webCssPixelScale(layout)
	ml, mt, mr, mb := int32(0), int32(0), int32(0), int32(0)
	if fi != "" && cp == "" {
		ml, mt, mr, mb = webFilterSurfaceMargin(doc, fi, w, h, scale)
	}
	tw, th := w+ml+mr, h+mt+mb
	if tw <= 0 || th <= 0 || tw > webMaxTransformTexPx || th > webMaxTransformTexPx {
		return false
	}
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, tw, th)
	if err != nil || tex == nil {
		return false
	}
	defer tex.Destroy()
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	local := *f
	local.X, local.Y = 0, 0
	local.Clip, local.HasClip = sdl.Rect{}, false
	local.HasGroupOpacity, local.GroupOpacity = false, 0
	prev := r.GetRenderTarget()
	hadClip := r.IsClipEnabled()
	clip := r.GetClipRect()
	if err := r.SetRenderTarget(tex); err != nil {
		return false
	}
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	view := sdl.Rect{X: ml, Y: 0, W: tw, H: th}
	renderWithClip(r, 0, 0, tw, th, func(rr *sdl.Renderer) {
		drawWebLayer(rr, config, doc, layout, view, &local, mt, false)
	})
	// CSS `filter` applies to the whole group surface, as opacity does.
	if fi != "" {
		webApplyFilterToTexture(r, tex, tw, th, fi, webFloatCurrentColor(doc, f), scale, doc)
	}
	// CSS `clip-path` clips the whole group surface.
	if cp != "" {
		webApplyClipPathToTexture(r, tex, tw, th, cp)
	}
	// CSS `mask-image` fades the whole group surface.
	if mask, ok := webFloatMask(doc, f); ok {
		webApplyMaskToTexture(r, tex, tw, th, ml, mt, w, h, doc, layout, mask)
	}
	_ = r.SetRenderTarget(prev)
	if hadClip {
		_ = r.SetClipRect(&clip)
	} else {
		_ = r.SetClipRect(nil)
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	top := webLayerTop(f, rect, offset)
	restore := webClipPaint(r, rect, f.Clip, f.HasClip, rect.X+f.X-ml, top-mt)
	defer restore()
	aff := webTransformIdentity
	aff[4] += float64(rect.X + f.X - ml)
	aff[5] += float64(top - mt)
	// A group surface also rides any transformed ancestor.
	if composed, ok := webComposeAncestorTransforms(doc, layout, f, aff); ok {
		aff = composed
	}
	webDrawSurfaceQuad(r, tex, tw, th, aff, alpha)
	return true
}

// drawWebLayerGroup paints a layer's subtree at full opacity into a render
// target the size of the layer, then composites that target once at the
// group's alpha, at the layer's place on the page. It reports whether it could:
// without a render target (or when one cannot be made) the caller paints the
// layer directly, faded per primitive — the old behaviour, which double-fades
// overlaps but draws everything.
func drawWebLayerGroup(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, top int32, self int) bool {
	if r == nil || !r.RenderTargetSupported() {
		return false
	}
	w, h := f.W, f.H
	if w <= 0 {
		w = rect.W
	}
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	if w <= 0 || h <= 0 {
		return false
	}
	rootW, rootH := w, h
	// The layers nested in the group paint into the same target, so the
	// target covers the group and everything it holds.
	x0, y0, x1, y1 := int32(0), int32(0), w, h
	for i := range layout.Floats {
		c := &layout.Floats[i]
		if c.GroupOf != self+1 {
			continue
		}
		x0 = min(x0, c.X-f.X)
		y0 = min(y0, c.Y-f.Y)
		x1 = max(x1, c.X-f.X+c.W)
		y1 = max(y1, c.Y-f.Y+c.H)
	}
	w, h = x1-x0, y1-y0
	fi := webFloatFilter(doc, f)
	cp := webFloatClipPath(doc, f)
	// A drop-shadow() filter reaches past the group's box; the surface takes
	// that room on each side so the shadow is painted whole. A clip-path keeps
	// the surface at the box's size, because its shape is measured on the box.
	scale := webCssPixelScale(layout)
	ml, mt, mr, mb := int32(0), int32(0), int32(0), int32(0)
	if fi != "" && cp == "" {
		ml, mt, mr, mb = webFilterSurfaceMargin(doc, fi, w, h, scale)
	}
	tw, th := w+ml+mr, h+mt+mb
	if tw <= 0 || th <= 0 || tw > webMaxTransformTexPx || th > webMaxTransformTexPx {
		return false
	}
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, tw, th)
	if err != nil || tex == nil {
		return false
	}
	defer tex.Destroy()
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	// The layer paints in its own coordinates: the target's origin is the
	// layer's top-left corner, whatever its place on the page.
	local := *f
	local.X = -x0
	local.Clip, local.HasClip = sdl.Rect{}, false
	prev := r.GetRenderTarget()
	hadClip := r.IsClipEnabled()
	clip := r.GetClipRect()
	if err := r.SetRenderTarget(tex); err != nil {
		return false
	}
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	view := sdl.Rect{X: ml, Y: 0, W: tw, H: th}
	renderWithClip(r, 0, 0, tw, th, func(rr *sdl.Renderer) {
		drawWebLayer(rr, config, doc, layout, view, &local, -y0+mt, false)
		for i := range layout.Floats {
			c := &layout.Floats[i]
			if c.GroupOf != self+1 {
				continue
			}
			child := *c
			child.X = c.X - f.X - x0
			if child.HasClip {
				child.Clip.X -= f.X + x0 - ml
				child.Clip.Y -= f.Y + y0 - mt
			}
			// CSS `backdrop-filter` on a child painted inside this opacity group
			// filters the pixels already in the group target behind that child
			// (the group's own background and any sibling painted before it),
			// before the child paints, as it does on the page.
			if bf := webFloatBackdropFilter(doc, &child); bf != "" && bf != "none" {
				ch := child.H
				if ch <= 0 {
					ch = int32(len(child.Rows)) * layout.RowH
				}
				if ch <= 0 {
					ch = 1
				}
				webApplyBackdropFilter(rr, sdl.Rect{X: child.X + ml, Y: c.Y - f.Y - y0 + mt, W: child.W, H: ch}, bf, scale)
			}
			restore := webClipPaint(rr, view, child.Clip, child.HasClip, 0, 0)
			drawWebLayer(rr, config, doc, layout, view, &child, c.Y-f.Y-y0+mt, false)
			restore()
		}
	})
	// CSS `filter` applies to the whole group surface, as opacity does.
	if fi != "" {
		webApplyFilterToTexture(r, tex, tw, th, fi, webFloatCurrentColor(doc, f), scale, doc)
	}
	// CSS `clip-path` clips the whole group surface.
	if cp != "" {
		webApplyClipPathToTexture(r, tex, tw, th, cp)
	}
	// CSS `mask-image` fades the whole group surface (the element's own box,
	// not the union of its painted children).
	if mask, ok := webFloatMask(doc, f); ok {
		webApplyMaskToTexture(r, tex, tw, th, ml-x0, mt-y0, rootW, rootH, doc, layout, mask)
	}
	// The screen gets the renderer back whatever happened while it painted.
	_ = r.SetRenderTarget(prev)
	if hadClip {
		_ = r.SetClipRect(&clip)
	} else {
		_ = r.SetClipRect(nil)
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// Composite the group once, at the layer's place on the page.
	restore := webClipPaint(r, rect, f.Clip, f.HasClip, rect.X+f.X+x0-ml, top+y0-mt)
	defer restore()
	_ = tex.SetAlphaMod(uint8(math.Round(f.GroupOpacity * 255)))
	dst := sdl.Rect{X: rect.X + f.X + x0 - ml, Y: top + y0 - mt, W: tw, H: th}
	return r.Copy(tex, nil, &dst) == nil
}

// drawWebStickyLayer paints a sticky bar's pinned copy once its place in the

// flow has scrolled past the edge it sticks to. A sticky bar keeps its flow

// rows (so it reserves space); this is the other half of CSS sticky. It

// stays inside its containing block: the bar leaves with the section, the

// table or the article it heads.

func drawWebStickyLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, offset int32) {

	top, pinned := webStickyPinnedTop(f, rect, offset)

	if !pinned {

		return

	}

	drawWebLayer(r, config, doc, layout, rect, f, top, true)

}

// webStickyPinnedTop is where a sticky bar's pinned copy goes on screen at

// this scroll, and whether it is pinned at all: once its place in the flow has

// scrolled past the edge it sticks to, inside its containing block, and on

// screen. A bar taller than the view never pins, nor does one taller than two

// fifths of it across most of the width (a whole column of the page); a narrow

// side column may be taller.

func webStickyPinnedTop(f *webFloat, rect sdl.Rect, offset int32) (int32, bool) {

	if f.H <= 0 || f.H > rect.H || (float64(f.H) > float64(rect.H)*webMaxStickyShare && f.W*20 > rect.W*9) {

		return 0, false

	}

	var top int32

	if f.HasBottom {

		top = rect.Y + rect.H - f.H - f.Bottom

		if f.Limit > 0 {

			top = max(top, rect.Y+f.LimitTop-offset)

		}

		if rect.Y+f.Y-offset <= top {

			// Its own place is on screen above the bottom edge.

			return 0, false

		}

	} else {

		if offset <= f.Y {

			// Still at or below its flow place, which the page draws.

			return 0, false

		}

		top = rect.Y + f.Top

		if f.Limit > 0 {

			top = min(top, rect.Y+f.Limit-offset-f.H)

		}

	}

	if top+f.H <= rect.Y || top >= rect.Y+rect.H {

		return 0, false

	}

	return top, true

}

// --- Hit testing -------------------------------------------------------------

// collectWebLayerHits turns the links and form controls inside layers and

// floats (a positioned card's button, a floated infobox's links) into cursor

// stops. A layer's rows are not page rows, so each hit carries its painted

// box and the page row it sits on, and is marked Layer so a tap prefers it to

// whatever flows underneath. A pinned layer's hit is Pinned: its box is in

// the layer's own coordinates and goes where the layer is drawn

// (webPinnedHitRect), and it is kept even when the page repeats the link —

// it is the copy that is always on screen. seen holds the destinations

// already reachable.

func collectWebLayerHits(layout *webLayout, seen map[string]bool) []webLinkHit {

	if layout == nil || layout.RowH <= 0 || len(layout.Rows) == 0 || len(layout.Floats) == 0 || seen == nil {

		return nil

	}

	lastRow := len(layout.Rows) - 1

	var hits []webLinkHit

	for fi := range layout.Floats {

		f := &layout.Floats[fi]

		if f.Lift {

			// A lifted part of the flow: the page's rows hold its links.

			continue

		}

		pinned := 0

		if f.Pin != webPinNone {

			pinned = fi + 1

		}

		for _, row := range f.Rows {

			for i := 0; i < len(row.Runs); {

				run := row.Runs[i]

				link := run.Control == nil && !run.PointerEventsNone && webHrefFollowable(run.Href)

				if run.Font == nil || run.Invisible || run.PointerEventsNone || (!link && run.Control == nil) {

					i++

					continue

				}

				startX, endX, h := run.X, run.X, int32(0)

				label := ""

				j := i

				for ; j < len(row.Runs); j++ {

					cur := row.Runs[j]

					if cur.Font == nil || cur.Control != run.Control || (link && cur.Href != run.Href) {

						break

					}

					w, ch := cur.ImageW, cur.ImageH

					if cur.Image == nil {

						tw, th, err := webTextSize(cur.Font, cur.Text)

						if err != nil {

							break

						}

						w, ch = int32(tw), int32(th)

						label += " " + cur.Text

					} else if cur.Image.ImageAlt != "" {

						label += " " + cur.Image.ImageAlt

					}

					endX = max(endX, cur.X+w)

					h = max(h, ch+cur.VerticalOffset)

				}

				if j == i {

					j = i + 1

				}

				i = j

				if endX <= startX {

					continue

				}

				pageY := f.Y + row.Y

				boxY := pageY

				if pinned > 0 {

					boxY = row.Y

				}

				box := sdl.Rect{X: f.X + startX, Y: boxY, W: endX - startX, H: max(h, layout.RowH-4)}

				if !link && run.BoxW > 0 && run.BoxH > 0 {

					box = sdl.Rect{X: f.X + run.X, Y: boxY, W: run.BoxW, H: run.BoxH}

				}

				if f.HasClip && !webRectsOverlap(box, f.Clip) {

					continue

				}

				if link && pinned == 0 {

					if seen[run.Href] {

						continue

					}

					seen[run.Href] = true

				}

				// A pinned bar's stops sort with the top of the page, or the

				// end of it for a bar on the bottom edge.

				rowIdx := min(max(int(pageY/layout.RowH), 0), lastRow)

				if f.Pin == webPinBottom {

					rowIdx = lastRow

				}

				hit := webLinkHit{

					Row: rowIdx,

					X: box.X, W: box.W, Box: box,

					Text: strings.Join(strings.Fields(label), " "),

					Layer: true, Pinned: pinned,
				}

				if link {

					hit.Href = run.Href

				} else {

					hit.Control = run.Control

				}

				hits = append(hits, hit)

			}

		}

		// Play cards inside a layer are cursor and tap stops too, like the
		// page's own: a video hero, a card's clip or a player in a fixed bar.
		// A lifted layer's card already has its page hit (collectWebVideoLinks).
		if f.Lift {

			continue

		}

		for _, v := range f.Videos {

			if v.Invisible || v.PointerEventsNone || v.Rect.W <= 0 || v.Rect.H <= 0 {

				continue

			}

			boxY := f.Y + v.Rect.Y

			if pinned > 0 {

				boxY = v.Rect.Y

			}

			box := sdl.Rect{X: f.X + v.Rect.X, Y: boxY, W: v.Rect.W, H: v.Rect.H}

			if f.HasClip && pinned == 0 && !webRectsOverlap(box, f.Clip) {

				continue

			}

			pageY := f.Y + v.Rect.Y

			rowIdx := min(max(int(pageY/layout.RowH), 0), lastRow)

			if f.Pin == webPinBottom {

				rowIdx = lastRow

			}

			title := strings.TrimSpace(v.Title)

			if title == "" {

				title = "Play video"

			}

			hits = append(hits, webLinkHit{

				Row: rowIdx, X: f.X + v.Rect.X, W: v.Rect.W, Box: box,

				Href: v.Src, Text: "▶ " + title, Video: true, Layer: true, Pinned: pinned,
			})

		}

	}

	return hits

}

// webAffineIndices draws a quad as two triangles.
var webAffineIndices = []int32{0, 1, 2, 0, 2, 3}

// webLayerMatrix returns the 2D matrix the layer made from f must be
// composited through: the parsed transform of the element the layer belongs to
// (webStyle.Transform2D), scaled from CSS px to device pixels. It reports
// false for a layer with no rotation, scale or skew, which keeps translate-only
// and identity output byte for byte as it was.
func webLayerMatrix(doc *webDocument, layout *webLayout, f *webFloat) ([6]float64, bool) {
	if doc == nil || layout == nil || f == nil {
		return webTransformIdentity, false
	}
	st := webLayerTransformStyle(doc, f)
	if st.HasTransform3D || !st.HasTransform2D || !webMatrixLinear(st.Transform2D) {
		return webTransformIdentity, false
	}
	scale := layout.BaseSize / 16
	if scale <= 0 || math.IsNaN(scale) || math.IsInf(scale, 0) {
		scale = 1
	}
	m := st.Transform2D
	return [6]float64{m[0], m[1], m[2], m[3], m[4] * scale, m[5] * scale}, true
}

// webAffineAbout moves an affine's origin to (cx, cy): the same rotation,
// scale or skew, applied around that point instead of the coordinate origin.
// CSS turns an element about its transform-origin, so that is the point
// webLayerOrigin resolves (the middle of the box unless the page sets one).
func webAffineAbout(m [6]float64, cx, cy float64) [6]float64 {
	return [6]float64{
		m[0], m[1], m[2], m[3],
		cx + m[4] - m[0]*cx - m[2]*cy,
		cy + m[5] - m[1]*cx - m[3]*cy,
	}
}

// webLayerRootBox is the box the layer is made of: the element whose transform
// its surface carries. A float's own Root may name an ancestor's box (a
// positioned child inside a group), so the layer's record wins.
func webLayerRootBox(doc *webDocument, f *webFloat) int {
	if doc != nil && f.Layer > 0 && f.Layer <= len(doc.Layers) {
		if box := doc.Layers[f.Layer-1].rootBox; box != 0 {
			return box
		}
	}
	return f.Root
}

// webFloatJoinsGroup reports whether a float inside an opacity group can be
// painted by the group's own child pass: flat, in the group surface's
// coordinates. A float that carries a rotation, scale or skew, a mix-blend-mode
// or a group surface of its own (a filter, a clip-path) is drawn by its own
// float pass at its page place, through its composed ancestor matrices, and
// collecting it into the group painted it flat and lost that matrix (a rotated
// badge inside a translucent card landed unturned). A float that is an opacity
// group itself composites at its own alpha, as it did before groups nested.
func webFloatJoinsGroup(doc *webDocument, layout *webLayout, f *webFloat) bool {
	if f == nil || f.HasGroupSurface {
		return false
	}
	if webLayerHas3D(doc, f) {
		return false
	}
	// A float whose own element is the translucent one is the group itself and
	// composites at its own alpha. HasGroupOpacity is no test here: the group
	// pass sets it on a child too, from the Root the child adopted.
	if box := webLayerRootBox(doc, f); doc != nil && box != 0 {
		if b, ok := doc.Boxes[box]; ok && b.group == 0 && b.style.HasOpacity && b.style.Opacity < 0.999 {
			return false
		}
	}
	if webLayerBlend(doc, f) != webBlendNormal {
		return false
	}
	if _, ok := webLayerMatrix(doc, layout, f); ok {
		return false
	}
	return true
}

// webLayerTransformStyle is the computed style of the element a layer is made
// of, for its transform and transform-origin: the float's own layer carries it,
// and a float laid out from an opacity group or a sticky copy (which carries no
// style) falls back to the box it came from.
func webLayerTransformStyle(doc *webDocument, f *webFloat) webStyle {
	var st webStyle
	found := false
	if doc == nil || f == nil {
		return st
	}
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		st, found = doc.Layers[f.Layer-1].style, true
	}
	// Only borrow the fallback style when the float's Root is the element its
	// own layer describes, so a positioned child inside a transformed ancestor
	// does not inherit that ancestor's transform through this path.
	if (!found || !webStyleCarriesTransform(st)) && f.Root != 0 && f.Root == webLayerRootBox(doc, f) {
		if box, ok := doc.Boxes[f.Root]; ok {
			st = box.style
		}
	}
	return st
}

// webFloatBorderBox is the element's own painted box inside its layer, in layer
// coordinates, and the whole layer when the box paints no surface of its own.
//
// It is the union of every background, gradient, image tile and border edge the
// element's box emitted, not the first one: a box whose background is a sized
// or repeated tile (a 40px pattern, an icon) has no single box-sized entry, and
// reading the first tile made transform-origin resolve against the tile rather
// than the box. Shadows are not part of the box's own surface.
func webFloatBorderBox(f *webFloat, box int, w, h int32) sdl.Rect {
	// The box's own paint is the paint tagged with its box id. A layer lifted
	// for a shadow (or another beside-the-box effect) keeps its records but
	// drops that id, so the records left untagged on a float are the same
	// element's; look for them before giving up. Shadows and inset shadows are
	// not part of the box's surface.
	collect := func(want int) (sdl.Rect, bool) {
		var out sdl.Rect
		have := false
		add := func(r sdl.Rect) {
			if r.W <= 0 || r.H <= 0 {
				return
			}
			if !have {
				out, have = r, true
				return
			}
			x0, y0 := min(out.X, r.X), min(out.Y, r.Y)
			x1, y1 := max(out.X+out.W, r.X+r.W), max(out.Y+out.H, r.Y+r.H)
			out = sdl.Rect{X: x0, Y: y0, W: x1 - x0, H: y1 - y0}
		}
		for _, bg := range f.Backgrounds {
			if bg.BoxID == want && !bg.Shadow && !bg.Inner {
				add(bg.Rect)
			}
		}
		for _, r := range f.Rects {
			if r.BoxID == want && !r.Stroke && !r.Shadow && !r.Inner {
				add(r.Rect)
			}
		}
		return out, have
	}
	if out, ok := collect(box); ok {
		return out
	}
	if box != 0 {
		if out, ok := collect(0); ok {
			return out
		}
	}
	return sdl.Rect{X: 0, Y: 0, W: w, H: h}
}

// webLayerOrigin is the point a rotation, scale or skew turns about, in the
// layer's own coordinates: CSS's transform-origin resolved against the
// element's border box, and the box's middle (CSS's 50% 50%) when the page
// sets none. The individual rotate and scale properties turn about the same
// point, as they do in a browser.
func webLayerOrigin(doc *webDocument, layout *webLayout, f *webFloat, w, h int32) (float64, float64) {
	// The element's own border box was recorded when the layer was created; fall
	// back to inferring it from the layer's paint only when that is missing.
	rect := f.Box
	if rect.W <= 0 || rect.H <= 0 {
		rect = webFloatBorderBox(f, webLayerRootBox(doc, f), w, h)
	}
	xPct, yPct := 0.5, 0.5
	var xPx, yPx float64
	st := webLayerTransformStyle(doc, f)
	if st.TransformOriginSet {
		xPct, yPct = st.TransformOriginXPct, st.TransformOriginYPct
		xPx, yPx = st.TransformOriginX, st.TransformOriginY
	}
	scale := webCssPixelScale(layout)
	return float64(rect.X) + xPct*float64(rect.W) + xPx*scale,
		float64(rect.Y) + yPct*float64(rect.H) + yPx*scale
}

// webFloatForLayer returns the float that paints layer idx (1-based), skipping
// the copies that live in another target or on the screen.
func webFloatForLayer(layout *webLayout, idx int) *webFloat {
	var fallback *webFloat
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Layer != idx || f.GroupOf > 0 || f.Pin != webPinNone {
			continue
		}
		if !f.Nested {
			return f
		}
		fallback = f
	}
	return fallback
}

// webComposeAncestorTransforms maps a into the transformed space of every
// ancestor layer that carries a 2D transform — CSS nests transforms, so a
// rotated box's own matrix composes under its rotated ancestor's, each about
// its own box's centre. a is the layer's own local-to-page affine when it is
// called. It reports false when an ancestor is not painted as a layer of its
// own (inside another target, or pinned), in which case the caller keeps the
// own-matrix-only behaviour for that layer rather than guessing a chain.
// webMatrixEqual reports whether two 2D matrices are identical.
func webMatrixEqual(a, b [6]float64) bool {
	for i := 0; i < 6; i++ {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// webFloatHasTransformedAncestor reports whether composing this float's
// transformed ancestors changes the identity, i.e. an ancestor applies a
// rotation, scale or skew that must reach this layer.
func webFloatHasTransformedAncestor(doc *webDocument, layout *webLayout, f *webFloat) bool {
	if doc == nil || layout == nil || f == nil {
		return false
	}
	composed, ok := webComposeAncestorTransforms(doc, layout, f, webTransformIdentity)
	if !ok {
		return false
	}
	return !webMatrixEqual(composed, webTransformIdentity)
}

func webComposeAncestorTransforms(doc *webDocument, layout *webLayout, f *webFloat, a [6]float64) ([6]float64, bool) {
	if doc == nil || layout == nil || f == nil || f.Layer <= 0 || f.Layer > len(doc.Layers) {
		return a, true
	}
	// A layer painted inside another layer's surface is already in that
	// surface's space; its transform is applied by the composite that draws
	// the surface (webPaintNestedLayers), not a second time here.
	if f.Nested || f.GroupOf > 0 || f.Pin != webPinNone {
		return a, true
	}
	idx := f.Layer
	for depth := 0; depth < 32; depth++ {
		parent := doc.Layers[idx-1].parent
		if parent <= 0 || parent > len(doc.Layers) {
			break
		}
		info := &doc.Layers[parent-1]
		idx = parent
		if info.style.HasTransform3D || !info.style.HasTransform2D || !webMatrixLinear(info.style.Transform2D) {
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
		bcx, bcy := webLayerOrigin(doc, layout, pf, pf.W, ph)
		px, py := float64(pf.X)+bcx, float64(pf.Y)+bcy
		// The ancestor's own matrix is applied to its whole surface about the
		// centre of its own box, so the child rides the same motion.
		am := info.style.Transform2D
		if s := webCssPixelScale(layout); s != 1 {
			am[4], am[5] = am[4]*s, am[5]*s
		}
		a = webMatrixMul(webAffineAbout(am, float64(px), float64(py)), a)
	}
	return a, true
}

// webLiftGroupBackgrounds moves the paint of an isolating element that holds a
// `mix-blend-mode` descendant off the page and into the element's own layer.
//
// CSS composites such a group as one: the element, its background and borders
// included, is painted first inside the group, and the group's descendants blend
// with that — never with what the page painted behind the group. The reader
// paints an element's background with the flow, so the group's surface (the
// transform surface, the opacity group's target, or the isolation surface below)
// would start empty and a blended child would blend with nothing. Lifting the
// element's own backgrounds, borders and images into its layer puts them inside
// that surface (the page skips them, `Lifted`), so the group's own ink is the
// backdrop its blended descendants see, at the layer's own coordinates.
func webLiftGroupBackgrounds(doc *webDocument, layout *webLayout) {
	if doc == nil || layout == nil || len(layout.Floats) == 0 || len(doc.Layers) == 0 {
		return
	}
	// The layers that isolate a blended layer: every ancestor of a layer that
	// carries a mix-blend-mode of its own.
	isolated := make(map[int]bool, len(doc.Layers))
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if webLayerBlend(doc, f) == webBlendNormal {
			continue
		}
		idx := f.Layer
		for depth := 0; depth < 32 && idx > 0 && idx <= len(doc.Layers); depth++ {
			parent := doc.Layers[idx-1].parent
			if parent <= 0 || parent > len(doc.Layers) {
				break
			}
			isolated[parent] = true
			idx = parent
		}
	}
	if len(isolated) == 0 {
		return
	}
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if f.Layer <= 0 || f.Pin != webPinNone || !isolated[f.Layer] {
			continue
		}
		box := webLayerRootBox(doc, f)
		if box == 0 {
			continue
		}
		// Only the layer that owns the element's box paints it; a copy of the
		// layer elsewhere must not paint it again.
		own := true
		for j := range layout.Floats {
			g := &layout.Floats[j]
			if g == f || g.Pin != webPinNone || g.Layer != f.Layer {
				continue
			}
			if webLayerRootBox(doc, g) == box {
				own = false
				break
			}
		}
		if !own {
			continue
		}
		f.HasGroupSurface = true
		var haveBg, haveRect map[int]bool
		if len(f.Backgrounds) > 0 {
			haveBg = make(map[int]bool, len(f.Backgrounds))
			for _, bg := range f.Backgrounds {
				haveBg[bg.BoxID] = true
			}
		}
		if len(f.Rects) > 0 {
			haveRect = make(map[int]bool, len(f.Rects))
			for _, r := range f.Rects {
				haveRect[r.BoxID] = true
			}
		}
		for j := range layout.Backgrounds {
			bg := &layout.Backgrounds[j]
			if bg.BoxID != box || bg.Inner || bg.Shadow || bg.Lifted || haveBg[bg.BoxID] {
				continue
			}
			cp := *bg
			cp.Rect.X -= f.X
			cp.Rect.Y -= f.Y
			// The group fades once, at its own alpha, so the paint it holds is
			// carried at full strength — the same unbake the group's other
			// paints get.
			if f.HasGroupOpacity && f.GroupOpacity < 0.999 {
				cp.Color = webUnbakeOpacityColor(cp.Color, f.GroupOpacity)
				if cp.HasGradient {
					for k := range cp.Gradient.Stops {
						cp.Gradient.Stops[k].Color = webUnbakeOpacityColor(cp.Gradient.Stops[k].Color, f.GroupOpacity)
					}
				}
				if cp.Opacity > 0 && cp.Opacity < 1 {
					cp.Opacity = math.Min(1, cp.Opacity/f.GroupOpacity)
				}
			}
			f.Backgrounds = append(f.Backgrounds, cp)
			bg.Lifted = true
		}
		for j := range layout.Rects {
			r := &layout.Rects[j]
			if r.BoxID != box || r.Inner || r.Shadow || r.Lifted || haveRect[r.BoxID] {
				continue
			}
			cp := *r
			cp.Rect.X -= f.X
			cp.Rect.Y -= f.Y
			if cp.HasClip {
				cp.Clip.X -= f.X
				cp.Clip.Y -= f.Y
			}
			if f.HasGroupOpacity && f.GroupOpacity < 0.999 {
				cp.Color = webUnbakeOpacityColor(cp.Color, f.GroupOpacity)
			}
			f.Rects = append(f.Rects, cp)
			r.Lifted = true
		}
		if len(haveBg) == 0 && len(haveRect) == 0 && len(f.Backgrounds) == 0 && len(f.Rects) == 0 {
			// The element's own background may have no paint record at all: a
			// positioned box with no content of its own that holds only layers
			// never reaches the flow paint pass, so nothing was emitted to lift.
			// The group still needs that background as its backdrop, so it is
			// built here from the element's own box style, in the layer's
			// coordinates, and the group surface paints it before any descendant.
			if st := doc.Boxes[box].style; st.HasBg && !st.Invisible {
				boxRect := sdl.Rect{X: 0, Y: 0, W: f.W, H: f.H}
				scale := webCssPixelScale(layout)
				if st.Width > 0 {
					if w := int32(math.Round(st.Width * scale)); w > 0 {
						boxRect.W = w
					}
				}
				if st.Height > 0 {
					if h := int32(math.Round(webHeightContentTarget(st, st.Height) * scale)); h > 0 {
						boxRect.H = h
					}
				}
				bg := webBackgroundPaint{
					Rect:   boxRect,
					Color:  webOpacityColor(st.Background, st),
					Radius: int32(math.Round(st.Radius * scale)),
				}
				if f.HasGroupOpacity && f.GroupOpacity < 0.999 {
					bg.Color = webUnbakeOpacityColor(bg.Color, f.GroupOpacity)
				}
				f.Backgrounds = append(f.Backgrounds, bg)
			}
		}
	}
}

// webAffineShift moves an affine's origin by (dx, dy) in its own input space,
// which is how a surface that carries a margin around its content maps back
// onto the coordinates of the box it holds.
func webAffineShift(aff [6]float64, dx, dy float64) [6]float64 {
	aff[4] += aff[0]*dx + aff[2]*dy
	aff[5] += aff[1]*dx + aff[3]*dy
	return aff
}

// webMatrixBoxExtent maps a box through a matrix applied about (cx, cy) and
// returns the enclosing axis-aligned box: what a browser's compositor allocates
// for a transformed layer.
func webMatrixBoxExtent(m [6]float64, cx, cy, x0, y0, x1, y1 float64) (float64, float64, float64, float64) {
	corners := [4][2]float64{{x0, y0}, {x1, y0}, {x1, y1}, {x0, y1}}
	nx0, ny0 := math.Inf(1), math.Inf(1)
	nx1, ny1 := math.Inf(-1), math.Inf(-1)
	for _, c := range corners {
		x := cx + m[0]*(c[0]-cx) + m[2]*(c[1]-cy)
		y := cy + m[1]*(c[0]-cx) + m[3]*(c[1]-cy)
		nx0, ny0 = math.Min(nx0, x), math.Min(ny0, y)
		nx1, ny1 = math.Max(nx1, x), math.Max(ny1, y)
	}
	return nx0, ny0, nx1, ny1
}

// webLayerSurfacePad is the room a layer's surface needs past its own box on
// each side, in layer pixels: {left, top, right, bottom}. A transformed box that
// lives inside a surface is unclipped unless something clips it, so a surface
// exactly the box's size would cut a nested layer's rotated or scaled footprint
// off at the ancestor's edge, where Chrome paints it whole. The pad covers the
// box's own transformed extent plus the extents of the layers painted inside
// it, each through its own matrix — the content that can land outside.
func webLayerSurfacePad(doc *webDocument, layout *webLayout, f *webFloat, w, h int32) [4]float64 {
	pad := [4]float64{}
	if layout == nil || f == nil || w <= 0 || h <= 0 {
		return pad
	}
	minX, minY := 0.0, 0.0
	maxX, maxY := float64(w), float64(h)
	union := func(x0, y0, x1, y1 float64) {
		minX, minY = math.Min(minX, x0), math.Min(minY, y0)
		maxX, maxY = math.Max(maxX, x1), math.Max(maxY, y1)
	}
	px, py := f.X, f.Y
	if pf := webFloatForLayer(layout, f.Layer); pf != nil {
		px, py = pf.X, pf.Y
	}
	for i := range layout.Floats {
		c := &layout.Floats[i]
		if c == f || !c.Nested || c.GroupOf != 0 {
			continue
		}
		// Only the direct children of this layer's context are painted here.
		if c.Key.n != f.Key.n+1 || !c.Key.hasPrefix(f.Key) {
			continue
		}
		cw, ch := c.W, c.H
		if ch <= 0 {
			ch = int32(len(c.Rows)) * layout.RowH
		}
		if cw <= 0 || ch <= 0 {
			continue
		}
		x0, y0 := float64(c.X-px), float64(c.Y-py)
		x1, y1 := x0+float64(cw), y0+float64(ch)
		if m, ok := webLayerMatrix(doc, layout, c); ok {
			// The child's own matrix turns about its own box's centre, which in
			// this surface's coordinates sits where the child's corner is.
			ccx, ccy := webLayerOrigin(doc, layout, c, cw, ch)
			union(webMatrixBoxExtent(m, ccx+x0, ccy+y0, x0, y0, x1, y1))
			continue
		}
		union(x0, y0, x1, y1)
	}
	// The whole of it rides this layer's own matrix about its own centre.
	if m, ok := webLayerMatrix(doc, layout, f); ok {
		cx, cy := webLayerOrigin(doc, layout, f, w, h)
		minX, minY, maxX, maxY = webMatrixBoxExtent(m, cx, cy, minX, minY, maxX, maxY)
	}
	pad[0] = math.Max(0, math.Ceil(-minX))
	pad[1] = math.Max(0, math.Ceil(-minY))
	pad[2] = math.Max(0, math.Ceil(maxX-float64(w)))
	pad[3] = math.Max(0, math.Ceil(maxY-float64(h)))
	// A drop-shadow() filter reaches past the box on each side; the surface
	// takes that room too so the shadow is not cut off at the box's edge.
	if fi := webFloatFilter(doc, f); fi != "" {
		sl, st, sr, sb := webFilterSurfaceMargin(doc, fi, w, h, webCssPixelScale(layout))
		pad[0] = math.Max(pad[0], float64(sl))
		pad[1] = math.Max(pad[1], float64(st))
		pad[2] = math.Max(pad[2], float64(sr))
		pad[3] = math.Max(pad[3], float64(sb))
	}
	// Keep the target inside the renderer's limit: shrink the margins together
	// rather than give up the whole surface.
	if float64(w)+pad[0]+pad[2] > webMaxTransformTexPx {
		if k := (webMaxTransformTexPx - float64(w)) / (pad[0] + pad[2]); k > 0 {
			pad[0], pad[2] = math.Floor(pad[0]*k), math.Floor(pad[2]*k)
		}
	}
	if float64(h)+pad[1]+pad[3] > webMaxTransformTexPx {
		if k := (webMaxTransformTexPx - float64(h)) / (pad[1] + pad[3]); k > 0 {
			pad[1], pad[3] = math.Floor(pad[1]*k), math.Floor(pad[3]*k)
		}
	}
	return pad
}

// webLayerBlend returns the mix-blend-mode the layer made from f asks for, read
// the way webLayerMatrix reads the transform: from the float's own layer, and
// from the box it was laid out from when the float is a copy.
// webFloatCurrentColor is the text colour of the element a layer was made
// from, which a drop-shadow() with no colour of its own takes, as CSS's
// currentColor default asks.
func webFloatCurrentColor(doc *webDocument, f *webFloat) sdl.Color {
	if doc == nil || f == nil {
		return sdl.Color{R: 0, G: 0, B: 0, A: 255}
	}
	return webCurrentColor(webLayerTransformStyle(doc, f), doc)
}

func webFloatFilter(doc *webDocument, f *webFloat) string {
	if doc == nil || f == nil {
		return ""
	}
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		if fi := doc.Layers[f.Layer-1].style.Filter; fi != "" {
			return fi
		}
	}
	if f.Root != 0 {
		if box, ok := doc.Boxes[f.Root]; ok && box.style.Filter != "" {
			return box.style.Filter
		}
	}
	return ""
}

func webFloatClipPath(doc *webDocument, f *webFloat) string {
	if doc == nil || f == nil {
		return ""
	}
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		if cp := doc.Layers[f.Layer-1].style.ClipPath; cp != "" {
			return cp
		}
	}
	if f.Root != 0 {
		if box, ok := doc.Boxes[f.Root]; ok && box.style.ClipPath != "" {
			return box.style.ClipPath
		}
	}
	return ""
}

func webFloatBackdropFilter(doc *webDocument, f *webFloat) string {
	if doc == nil || f == nil {
		return ""
	}
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		if bf := doc.Layers[f.Layer-1].style.BackdropFilter; bf != "" {
			return bf
		}
	}
	if f.Root != 0 {
		if box, ok := doc.Boxes[f.Root]; ok && box.style.BackdropFilter != "" {
			return box.style.BackdropFilter
		}
	}
	return ""
}

func webLayerBlend(doc *webDocument, f *webFloat) int {
	if doc == nil || f == nil {
		return webBlendNormal
	}
	if f.Layer > 0 && f.Layer <= len(doc.Layers) {
		if m := doc.Layers[f.Layer-1].style.BlendMode; m != webBlendNormal {
			return m
		}
	}
	if f.Root != 0 {
		if box, ok := doc.Boxes[f.Root]; ok && box.style.BlendMode != webBlendNormal {
			return box.style.BlendMode
		}
	}
	return webBlendNormal
}

// webBlendChannel is B(Cb, Cs), the blend colour of one channel of the CSS
// compositing and blending spec: multiply is the product, screen is the
// inverted product of the inverses, difference is the absolute difference, and
// every other mode is normal, whose blend colour is the source.
func webBlendChannel(mode int, cb, cs float64) float64 {
	switch mode {
	case webBlendMultiply:
		return cb * cs
	case webBlendScreen:
		return cb + cs - cb*cs
	case webBlendOverlay:
		return webOverlayChannel(cs, cb)
	case webBlendDarken:
		return webMin(cs, cb)
	case webBlendLighten:
		return webMax(cs, cb)
	case webBlendColorDodge:
		return webColorDodge(cs, cb)
	case webBlendColorBurn:
		return webColorBurn(cs, cb)
	case webBlendHardLight:
		return webOverlayChannel(cb, cs)
	case webBlendSoftLight:
		return webSoftLight(cs, cb)
	case webBlendDifference:
		return math.Abs(cb - cs)
	case webBlendExclusion:
		return cs + cb - 2*cs*cb
	}
	return cs
}

// webBlendPixels composites src — a layer's own surface, ARGB8888 — onto dst,
// the pixels already painted beneath it, with the spec's blend-then-source-over
// formula for each channel:
//
//	Co = (1-αb)·Cs + αb·B(Cb,Cs)          weighted by αs
//	Co = αs·((1-αb)·Cs + αb·B) + (1-αs)·αb·Cb,  αo = αs + αb·(1-αs)
//
// so a layer over transparent backdrop paints its own colour and a layer over
// an opaque one blends with it. opacity scales the source's alpha, which is how
// CSS `opacity` and `mix-blend-mode` combine on one element.
func webBlendPixels(dst, src []byte, mode int, opacity float64) {
	if opacity <= 0 || len(dst) < len(src) {
		return
	}
	if opacity > 1 {
		opacity = 1
	}
	for i := 0; i+3 < len(src); i += 4 {
		// ARGB8888 in memory is B, G, R, A on a little-endian host, and both
		// buffers come from the renderer in the same order.
		as := float64(src[i+3]) / 255 * opacity
		if as <= 0 {
			continue
		}
		ab := float64(dst[i+3]) / 255
		// source channels (B,G,R)
		cs := [3]float64{float64(src[i]) / 255, float64(src[i+1]) / 255, float64(src[i+2]) / 255}
		cb := [3]float64{float64(dst[i]) / 255, float64(dst[i+1]) / 255, float64(dst[i+2]) / 255}
		var b [3]float64
		switch mode {
		case webBlendHue:
			b[0], b[1], b[2] = webHueBlend(cs[2], cs[1], cs[0], cb[2], cb[1], cb[0])
			// webHueBlend returns r,g,b; reorder below
		case webBlendSaturation:
			b[0], b[1], b[2] = webSaturationBlend(cs[2], cs[1], cs[0], cb[2], cb[1], cb[0])
		case webBlendColor:
			b[0], b[1], b[2] = webColorBlend(cs[2], cs[1], cs[0], cb[2], cb[1], cb[0])
		case webBlendLuminosity:
			b[0], b[1], b[2] = webLuminosityBlend(cs[2], cs[1], cs[0], cb[2], cb[1], cb[0])
		default:
			for c := 0; c < 3; c++ {
				b[c] = webBlendChannel(mode, cb[c], cs[c])
			}
		}
		// HSL helpers return r,g,b order; store into b as r,g,b then map to B,G,R.
		if mode == webBlendHue || mode == webBlendSaturation || mode == webBlendColor || mode == webBlendLuminosity {
			// b currently holds r,g,b in b[0],b[1],b[2]? We assigned b[0],b[1],b[2] from helper's r,g,b.
			// Need map r,g,b -> B,G,R: dst[i]=B, dst[i+1]=G, dst[i+2]=R.
			rr, gg, bb := b[0], b[1], b[2]
			b[2], b[1], b[0] = rr, gg, bb
		}
		for c := 0; c < 3; c++ {
			co := as*((1-ab)*cs[c]+ab*b[c]) + (1-as)*ab*cb[c]
			dst[i+c] = webClampChannel(co)
		}
		ao := as + ab*(1-as)
		dst[i+3] = webClampChannel(ao)
	}
}

// webClampChannel turns a spec channel value in 0..1 into a byte.
func webClampChannel(v float64) uint8 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 255
	}
	return uint8(math.Round(v * 255))
}

// webBlendLayerPaint paints a layer's own surface through aff into a staging
// texture, blends those pixels with the pixels already in the current render
// target through mode, and composites the result back where the layer lands.
//
// The backdrop is the current target, which is what makes the isolation rule
// fall out of the paint path: a layer painted inside an ancestor's surface
// (drawWebAffineLayer's target, or a transformed/translucent ancestor's group
// surface) blends with that surface only, because the surface holds nothing
// painted outside it — exactly the isolation CSS gives a transformed, faded,
// filtered or `isolation: isolate` ancestor. A layer painted on the page blends
// with the page that has been painted *before* it, never with anything a later
// stacking context paints over it.
func webBlendLayerPaint(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, f *webFloat, w, h int32, aff [6]float64, mode int, alpha uint8, clip sdl.Rect, hasClip bool, pageX, pageY int32) bool {
	if r == nil || f == nil || layout == nil || mode == webBlendNormal || !r.RenderTargetSupported() {
		return false
	}
	if w <= 0 || h <= 0 {
		return false
	}
	// The layer's own surface, in its own coordinates and without the overflow
	// margins: the quad below carries them for the affine paths.
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, w, h)
	if err != nil || tex == nil {
		return false
	}
	defer tex.Destroy()
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	local := *f
	local.X, local.Y = 0, 0
	local.Clip, local.HasClip = sdl.Rect{}, false
	prev := r.GetRenderTarget()
	hadClip := r.IsClipEnabled()
	clipRect := r.GetClipRect()
	if err := r.SetRenderTarget(tex); err != nil {
		return false
	}
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	view := sdl.Rect{X: 0, Y: 0, W: w, H: h}
	webBlendSuppressed = true
	renderWithClip(r, 0, 0, w, h, func(rr *sdl.Renderer) {
		drawWebLayer(rr, config, doc, layout, view, &local, 0, false)
	})
	webBlendSuppressed = false
	// CSS `filter` applies to the blended layer's own surface.
	if fi := webFloatFilter(doc, f); fi != "" {
		webApplyFilterToTexture(r, tex, w, h, fi, webFloatCurrentColor(doc, f), webCssPixelScale(layout), doc)
	}
	// CSS `clip-path` clips the blended layer's own surface.
	if cp := webFloatClipPath(doc, f); cp != "" {
		webApplyClipPathToTexture(r, tex, w, h, cp)
	}
	// CSS `mask-image` fades the blended layer's own surface.
	if mask, ok := webFloatMask(doc, f); ok {
		webApplyMaskToTexture(r, tex, w, h, 0, 0, w, h, doc, layout, mask)
	}
	if r.SetRenderTarget(prev) != nil {
		_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		return false
	}
	if hadClip {
		_ = r.SetClipRect(&clipRect)
	} else {
		_ = r.SetClipRect(nil)
	}
	// Where the layer lands: the quad's enclosing box on the target.
	minX, minY := math.Inf(1), math.Inf(1)
	maxX, maxY := math.Inf(-1), math.Inf(-1)
	for _, c := range [4][2]float64{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}} {
		px := aff[0]*c[0] + aff[2]*c[1] + aff[4]
		py := aff[1]*c[0] + aff[3]*c[1] + aff[5]
		minX, minY = math.Min(minX, px), math.Min(minY, py)
		maxX, maxY = math.Max(maxX, px), math.Max(maxY, py)
	}
	dx, dy := int32(math.Floor(minX)), int32(math.Floor(minY))
	dw, dh := int32(math.Ceil(maxX))-dx+1, int32(math.Ceil(maxY))-dy+1
	if dw <= 0 || dh <= 0 || dw > webMaxTransformTexPx || dh > webMaxTransformTexPx {
		return false
	}
	// The blended result, drawn through the quad into a staging target so the
	// transform's coverage is the text-antialiased coverage the paint gives.
	stage, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, dw, dh)
	if err != nil || stage == nil {
		return false
	}
	defer stage.Destroy()
	_ = stage.SetBlendMode(sdl.BLENDMODE_BLEND)
	if err := r.SetRenderTarget(stage); err != nil {
		return false
	}
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	shifted := aff
	shifted[4] -= float64(dx)
	shifted[5] -= float64(dy)
	webDrawSurfaceQuad(r, tex, w, h, shifted, 255)
	src := make([]byte, int(dw)*int(dh)*4)
	if err := r.ReadPixels(&sdl.Rect{X: 0, Y: 0, W: dw, H: dh}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&src[0]), int(dw*4)); err != nil {
		_ = r.SetRenderTarget(prev)
		return false
	}
	if err := r.SetRenderTarget(prev); err != nil {
		return false
	}
	dst := make([]byte, len(src))
	if err := r.ReadPixels(&sdl.Rect{X: dx, Y: dy, W: dw, H: dh}, sdl.PIXELFORMAT_ARGB8888, unsafe.Pointer(&dst[0]), int(dw*4)); err != nil {
		return false
	}
	webBlendPixels(dst, src, mode, float64(alpha)/255)
	out, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_STATIC, dw, dh)
	if err != nil || out == nil {
		return false
	}
	defer out.Destroy()
	if err := out.Update(nil, unsafe.Pointer(&dst[0]), int(dw*4)); err != nil {
		return false
	}
	_ = out.SetBlendMode(sdl.BLENDMODE_BLEND)
	restore := webClipPaint(r, sdl.Rect{X: pageX, Y: pageY, W: 1, H: 1}, clip, hasClip, pageX, pageY)
	defer restore()
	return r.Copy(out, nil, &sdl.Rect{X: dx, Y: dy, W: dw, H: dh}) == nil
}

// webLayerTex is a layer's offscreen surface: its target, the layer pixels it
// covers (the box plus the margins that hold overflow), and where the box's own
// corner sits inside it.
type webLayerTex struct {
	tex *sdl.Texture
	pad [4]float64
	w   int32
	h   int32
}

// drawWebAffineLayer paints a layer into an offscreen surface of its box (plus
// the margins that hold unclipped overflow) and composites that surface through
// m, its element's 2D transform, so a rotated or scaled element occupies the
// footprint a browser gives it. The
// layer's place on the page, its flow geometry and its clip are untouched: the
// matrix moves pixels only. It reports whether it drew; a renderer without
// geometry support or a target that cannot be made leaves the layer to the
// axis-aligned pass.
func drawWebAffineLayer(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, rect sdl.Rect, f *webFloat, offset int32, m [6]float64) bool {
	if r == nil || f == nil || !r.RenderTargetSupported() {
		return false
	}
	w, h := f.W, f.H
	if h <= 0 {
		h = int32(len(f.Rows)) * layout.RowH
	}
	surf, ok := webLayerSurface(r, config, doc, layout, f, w, h)
	if !ok {
		return false
	}
	defer surf.tex.Destroy()
	top := webLayerTop(f, rect, offset)
	// The quad's corners in the layer's own space, mapped through the matrix
	// about the box's centre, then placed on the page where the layer sits.
	// The layer's own local-to-page affine: its matrix about the centre of the
	// element's own box, then its place on the page.
	ocx, ocy := webLayerOrigin(doc, layout, f, w, h)
	aff := webAffineAbout(m, ocx, ocy)
	aff[4] += float64(rect.X) + float64(f.X)
	aff[5] += float64(top)
	// CSS nests transforms: every transformed ancestor moves this layer with
	// it, in the order the chain applies them.
	if composed, ok := webComposeAncestorTransforms(doc, layout, f, aff); ok {
		aff = composed
	}
	// The surface carries a margin before the box's own corner: put the quad back
	// on the box's coordinates so the paint lands where the layout put it.
	aff = webAffineShift(aff, -surf.pad[0], -surf.pad[1])
	// A group `opacity` fades the whole surface once, as the axis-aligned
	// group path does: a rotated element with opacity keeps both properties.
	alpha := uint8(255)
	if f.HasGroupOpacity && f.GroupOpacity < 0.999 {
		if f.GroupOpacity <= 0 {
			return true
		}
		alpha = uint8(math.Round(255 * f.GroupOpacity))
	}
	// CSS `filter` applies to the whole transformed surface.
	if fi := webFloatFilter(doc, f); fi != "" {
		prev := r.GetRenderTarget()
		_ = r.SetRenderTarget(surf.tex)
		webApplyFilterToTexture(r, surf.tex, surf.w, surf.h, fi, webFloatCurrentColor(doc, f), webCssPixelScale(layout), doc)
		_ = r.SetRenderTarget(prev)
	}
	// CSS `clip-path` clips the whole transformed surface.
	if cp := webFloatClipPath(doc, f); cp != "" {
		prev := r.GetRenderTarget()
		_ = r.SetRenderTarget(surf.tex)
		webApplyClipPathToTexture(r, surf.tex, surf.w, surf.h, cp)
		_ = r.SetRenderTarget(prev)
	}
	// CSS `mask-image` fades the whole transformed surface.
	if mask, ok := webFloatMask(doc, f); ok {
		prev := r.GetRenderTarget()
		_ = r.SetRenderTarget(surf.tex)
		webApplyMaskToTexture(r, surf.tex, surf.w, surf.h, int32(surf.pad[0]), int32(surf.pad[1]), w, h, doc, layout, mask)
		_ = r.SetRenderTarget(prev)
	}
	restore := webClipPaint(r, rect, f.Clip, f.HasClip, rect.X, rect.Y-offset)
	defer restore()
	return webDrawSurfaceQuad(r, surf.tex, surf.w, surf.h, aff, alpha)
}

// webLayerSurface paints a layer into a render target of its own, in its own
// coordinates: the texture's origin is the layer's top-left corner moved out by
// the surface's margins, whatever its place on the page — the caller composites
// it (webDrawSurfaceQuad) shifted by the same margins.
func webLayerSurface(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, f *webFloat, w, h int32) (webLayerTex, bool) {
	none := webLayerTex{}
	if r == nil || f == nil || layout == nil || !r.RenderTargetSupported() {
		return none, false
	}
	if w <= 0 || h <= 0 || w > webMaxTransformTexPx || h > webMaxTransformTexPx {
		return none, false
	}
	pad := webLayerSurfacePad(doc, layout, f, w, h)
	tw, th := w+int32(pad[0])+int32(pad[2]), h+int32(pad[1])+int32(pad[3])
	if tw <= 0 || th <= 0 || tw > webMaxTransformTexPx || th > webMaxTransformTexPx {
		return none, false
	}
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, tw, th)
	if err != nil || tex == nil {
		return none, false
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	local := *f
	local.X, local.Y = 0, 0
	local.Clip, local.HasClip = sdl.Rect{}, false
	prev := r.GetRenderTarget()
	hadClip := r.IsClipEnabled()
	clip := r.GetClipRect()
	if err := r.SetRenderTarget(tex); err != nil {
		tex.Destroy()
		return none, false
	}
	_ = r.SetDrawColor(0, 0, 0, 0)
	_ = r.Clear()
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	// The layer's own corner sits pad[0], pad[1] into the surface: a viewport
	// moved out by the margins puts all of its painting — its own content and
	// the layers it holds — there in its own coordinates, so the margins hold
	// overflow instead of the box's edge cutting it.
	view := sdl.Rect{X: int32(pad[0]), Y: 0, W: tw, H: th}
	renderWithClip(r, 0, 0, tw, th, func(rr *sdl.Renderer) {
		drawWebLayer(rr, config, doc, layout, view, &local, int32(pad[1]), false)
	})
	_ = r.SetRenderTarget(prev)
	if hadClip {
		_ = r.SetClipRect(&clip)
	} else {
		_ = r.SetClipRect(nil)
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	return webLayerTex{tex: tex, pad: pad, w: tw, h: th}, true
}

// webDrawSurfaceQuad draws a w×h surface through the affine aff, the two
// triangles a transformed layer is composited as.
func webDrawSurfaceQuad(r *sdl.Renderer, tex *sdl.Texture, w, h int32, aff [6]float64, alpha uint8) bool {
	if r == nil || tex == nil || w <= 0 || h <= 0 {
		return false
	}
	corners := [4][2]float64{{0, 0}, {float64(w), 0}, {float64(w), float64(h)}, {0, float64(h)}}
	verts := make([]sdl.Vertex, 4)
	for i, c := range corners {
		px := aff[0]*c[0] + aff[2]*c[1] + aff[4]
		py := aff[1]*c[0] + aff[3]*c[1] + aff[5]
		verts[i] = sdl.Vertex{
			Position: sdl.FPoint{X: float32(px), Y: float32(py)},
			Color:    sdl.Color{R: 255, G: 255, B: 255, A: alpha},
			TexCoord: sdl.FPoint{X: float32(c[0] / float64(w)), Y: float32(c[1] / float64(h))},
		}
	}
	return r.RenderGeometry(tex, verts, webAffineIndices) == nil
}

// webCssPixelScale is the factor a CSS length is drawn with: the page's body
// font size over the 16 px it stands for.
func webCssPixelScale(layout *webLayout) float64 {
	if layout == nil || layout.BaseSize <= 0 || math.IsNaN(layout.BaseSize) || math.IsInf(layout.BaseSize, 0) {
		return 1
	}
	return layout.BaseSize / 16
}

// webStyleHasOwnPaint reports whether an element declares paint of its own — a
// background (colour, gradient or image) or a border edge — that a layer has to
// carry even when the element, or everything in it, lays out no rows.
func webStyleHasOwnPaint(st *webStyle) bool {
	if st == nil || st.Invisible {
		return false
	}
	if st.HasBg && (st.Background.A > 0 || st.HasGradient || st.BackgroundImage != "") {
		return true
	}
	if st.BoxBorder && st.BorderStyle != webBorderNone && st.BorderStyle != webBorderHidden {
		return true
	}
	for side, drawn := range []bool{st.BorderLeft, st.BorderRight, st.BorderTop, st.BorderBottom} {
		if drawn && webBorderSidePaints(st, side) {
			return true
		}
	}
	return false
}

// syntheticLayerBlocks builds the paint block a layer needs when its own box
// emits none — an isolating ancestor with no descendants, or one whose content
// is only layers. It mirrors what the parser builds for a positioned element: the
// box carries the element's own style, and its enclosing boxes (walked back
// through webBoxInfo.parent, outermost first) give layerAnchor the containing
// block to place it against.
func (l *webLayouter) syntheticLayerBlocks(layer int) []webBlock {
	if l == nil || l.doc == nil || layer <= 0 || layer > len(l.doc.Layers) {
		return nil
	}
	info := &l.doc.Layers[layer-1]
	root := info.rootBox
	if root == 0 {
		return nil
	}
	box, ok := l.doc.Boxes[root]
	if !ok || !webStyleHasOwnPaint(&box.style) {
		return nil
	}
	var parents []int
	for id, depth := box.parent, 0; id != 0 && depth < 32; depth++ {
		b, ok := l.doc.Boxes[id]
		if !ok {
			break
		}
		parents = append(parents, id)
		id = b.parent
	}
	boxes := make([]int, 0, len(parents)+1)
	for i := len(parents) - 1; i >= 0; i-- {
		boxes = append(boxes, parents[i])
	}
	boxes = append(boxes, root)
	return []webBlock{{Layer: layer, Boxes: boxes, Style: box.style, ZIndex: box.style.ZIndex}}
}

// webPaintHasBoxBackgrounds reports whether the paint already carries the
// box's own backgrounds (its fill and its background layers), attributed by the
// BoxID the emitter stamped, so the group surface adds none of its own.
func webPaintHasBoxBackgrounds(layout *webLayout, boxID int) bool {
	if layout == nil || boxID == 0 {
		return false
	}
	for _, bg := range layout.Backgrounds {
		if bg.BoxID == boxID && !bg.Inner {
			return true
		}
	}
	return false
}

// webPaintHasBoxEdges reports whether the paint already carries an edge the box
// declared itself. The border of an isolating ancestor is not among them: the
// flow paint leaves that edge to the surface (l.surfaceOwnsEdges).
func webPaintHasBoxEdges(layout *webLayout, boxID int) bool {
	if layout == nil || boxID == 0 {
		return false
	}
	for _, r := range layout.Rects {
		// The box's background fill carries the same BoxID but it is not an
		// edge. Counting it left a layer whose paint came only from
		// webLayerOwnPaint with a surface and no border: the fill is appended
		// first, so the edge check always found it and skipped the edges.
		if r.BoxID == boxID && !r.Inner && !r.Shadow && !r.BackgroundFill {
			return true
		}
	}
	return false
}

func (l *webLayouter) reanchorLayerFlex(b *webBlock, info webLayerInfo) {
	// Keep the chain before peeling: a streamed chunk's rebase can leave
	// outerFlex off by a frame, so the peel alone may land before or past
	// the layer's own flex container (rootBox). Re-anchor onto that
	// container from the full chain so a layered flex box (an overlay
	// with justify-between) keeps its alignment instead of falling back
	// to plain flow at the top.
	var fullTrail []webFlexMembership
	if info.flexGroup != 0 {
		if b.FlexGroup != 0 {
			fullTrail = append(fullTrail, b.flexMembership())
		}
		fullTrail = append(fullTrail, b.FlexTrail...)
	}
	for k := 0; k < info.outerFlex; k++ {
		if len(b.FlexTrail) == 0 {
			b.FlexGroup, b.FlexItem = 0, 0
			break
		}
		b.setFlexMembership(b.FlexTrail[0])
		b.FlexTrail = b.FlexTrail[1:]
	}
	if info.flexGroup != 0 && b.FlexGroup != info.flexGroup {
		for k := range fullTrail {
			if fullTrail[k].group == info.flexGroup {
				b.setFlexMembership(fullTrail[k])
				b.FlexTrail = fullTrail[k+1:]
				break
			}
		}
	}
}
