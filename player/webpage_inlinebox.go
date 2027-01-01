package main

// webpage_inlinebox.go — inline boxes: the padding, border and margin of an
// inline element, and the background chip drawn around its text.
//
// A button written as `<a class="btn">` (or a badge, a tag, a pill, an inline
// <code> on GitHub) is an inline element with padding, a background, a border
// and a radius. The reader used to draw it as its bare text on a tight
// rectangle with fixed 3px corners: the padding took no room (a single space
// stood in for it), the background did not reach over it, the border and the
// author's radius were not drawn, and a padded inline-block button squeezed
// into a text row. Now:
//
//   - the left edge of an inline box — its margin, border and padding — is
//     room before its first word, and its right edge room after its last
//     (webRun.Lead/Trail, set by the parser as the element opens and closes),
//     so the line measures and wraps the box as a browser does;
//   - an inline-block box (display: inline-block / inline-flex, as buttons
//     and badges usually are) is atomic: the line may break at its edges even
//     with no space there, and it moves to the next line whole rather than
//     leave its first word behind (CSS Text 3 §5.1);
//   - the chip covers the padding and border on all four sides, takes the
//     element's border-radius (a pill stays a pill) and its border, and runs
//     on unbroken under the elements and generated content inside the box;
//   - an inline-block box makes its line tall enough for its vertical padding
//     and border once they no longer fit the row's own spacing, while a plain
//     inline box's padding overlaps the lines around it, as in CSS.
//
// A submit button (<button>, <input type=submit>) is the same box: its padding
// and border are the button's, and an unstyled one gets the browser's own.

import (
	"math"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// webInlineChip is how an inline box paints around its text, in layout
// pixels: the padding and border over and under the glyphs, the corner
// radius, each border edge (left, right, top, bottom) and their colour, and
// whether it is an inline-block that makes its line taller. The words of a
// run share their run's chip.
type webInlineChip struct {
	padT, padB  int32
	radius      int32
	border      [4]int32
	borderColor sdl.Color
	block       bool
	// opacity is the group fade the box's fill and border paint at, so a chip
	// inside a translucent group is translucent over what is behind it.
	opacity float64
	// bgLayers are the element's background-image layers (sprite icons, the
	// Wikipedia wordmark); they paint inside the chip's box, below its text.
	bgLayers [webMaxBackgroundLayers]webBackgroundLayerStyle
	bgCount  int
}

// hasBorder reports a chip with at least one visible border edge.
func (c *webInlineChip) hasBorder() bool {
	return c.border != [4]int32{}
}

// webInlineBorderSide is the width of one visible border edge of an inline
// box in CSS px (0 = left, 1 = right, 2 = top, 3 = bottom).
func webInlineBorderSide(st *webStyle, side int) float64 {
	if st.BorderStyle == webBorderNone || st.BorderStyle == webBorderHidden {
		return 0
	}
	visible := st.BoxBorder
	switch side {
	case 0:
		visible = visible || st.BorderLeft
	case 1:
		visible = visible || st.BorderRight
	case 2:
		visible = visible || st.BorderTop
	case 3:
		visible = visible || st.BorderBottom
	}
	if !visible {
		return 0
	}
	if w := st.BorderSideWidth[side]; w > 0 {
		return w
	}
	if st.BorderWidth > 0 {
		return st.BorderWidth
	}
	// `border: solid` with no width is `medium`.
	return 3
}

// webInlineOwnChip reports an inline element that paints a surface of its own:
// a background, or a border.
func webInlineOwnChip(st *webStyle) bool {
	if st.HasBg || st.HasGradient || st.BackgroundLayerCount > 0 || st.BackgroundImage != "" {
		return true
	}
	for side := 0; side < 4; side++ {
		if webInlineBorderSide(st, side) > 0 {
			return true
		}
	}
	return false
}

// webInlineEdge is the room one edge of an inline box takes in the line, in
// CSS px (margin, border and padding), and the part of it its background chip
// covers: the border and padding of a box with a surface of its own, all of
// it inside a parent's chip (inChip), none otherwise.
func webInlineEdge(st *webStyle, ownChip, inChip, left bool) (room, chip float64) {
	indent, pad, side := st.IndentRight, st.PadRight, 1
	if left {
		indent, pad, side = st.Indent, st.PadLeft, 0
	}
	pad = math.Max(0, pad)
	margin := math.Max(0, indent-pad)
	border := webInlineBorderSide(st, side)
	room = margin + pad + border
	switch {
	case ownChip:
		chip = pad + border
	case inChip:
		chip = room
	}
	return room, chip
}

// webInheritInlineChip puts an inline element, or generated content, with no
// surface of its own inside the chip of the inline box around it: it paints
// with that box's background, vertical padding, radius and border, so the
// chip runs on under it unbroken. Its own horizontal edges are measured from
// its own style before this (webInlineEdge).
func webInheritInlineChip(st, box *webStyle) {
	if !st.HasBg && box.HasBg {
		st.HasBg, st.Background = true, box.Background
	}
	st.PadTop, st.PadBot, st.Radius = box.PadTop, box.PadBot, box.Radius
	st.BoxBorder, st.BorderTop, st.BorderBottom = box.BoxBorder, box.BorderTop, box.BorderBottom
	st.BorderLeft, st.BorderRight = box.BorderLeft, box.BorderRight
	st.BorderWidth, st.BorderSideWidth, st.BorderStyle = box.BorderWidth, box.BorderSideWidth, box.BorderStyle
	st.BorderColor, st.HasBorderColor = box.BorderColor, box.HasBorderColor
	st.DisplayInlineBlock = box.DisplayInlineBlock
	st.InlineChip = true
}

// openInlineBox notes the left edge of an inline element about to open: room
// is what it takes before the first word that follows, chip the part of it
// the chip covers (webInlineEdge). The chip of the outermost box starts where
// its own chip room begins. started reports that this box is the one whose
// left edge the next word opens with (webFrame.startedChip).
func (p *webParser) openInlineBox(room, chip float64, ownChip bool) (started bool) {
	if chip > 0 && !p.pendingChip {
		p.pendingChip = true
		p.pendingChipStart = p.pendingLead + room - chip
	}
	if ownChip && !p.pendingOpens {
		p.pendingOpens, started = true, true
	}
	p.pendingLead += room
	return started
}

// takeInlineLead hands the pending left edges to the run about to be added:
// the room before its first word, the part of it the chip covers, and whether
// a box with a surface of its own opens there.
func (p *webParser) takeInlineLead() (lead, chip float64, opens bool) {
	lead, opens = p.pendingLead, p.pendingOpens
	if p.pendingChip {
		chip = math.Max(0, lead-p.pendingChipStart)
	}
	p.clearInlineLead()
	return lead, chip, opens
}

// clearInlineLead drops the pending left edges: a block boundary ends the line
// they were waiting for.
func (p *webParser) clearInlineLead() {
	p.pendingLead, p.pendingChipStart = 0, 0
	p.pendingChip, p.pendingOpens = false, false
}

// closeInlineBox puts the right edge of an inline element that just closed
// after the last run it added. An element with no text of its own (an icon
// whose glyph was dropped, an empty spacer) still takes its room before the
// text that follows, but paints no chip.
func (p *webParser) closeInlineBox(f *webFrame) {
	room, chip := f.inlineTrail, f.inlineTrailChip
	if p.current != nil && p.lineFlushes == f.inlineFlushes && len(p.current.Runs) > f.inlineRuns {
		last := &p.current.Runs[len(p.current.Runs)-1]
		last.Trail += room
		last.ChipTrail += chip
		if f.ownChip {
			last.ClosesChip = true
		}
		return
	}
	if f.startedChip && p.pendingOpens {
		// Its own chip has nothing to go round.
		p.pendingOpens, p.pendingChip, p.pendingChipStart = false, false, 0
	}
	p.pendingLead += room
}

// webButtonBox gives a submit button the box a browser draws it in: an
// unstyled one the UA padding (1px 6px) and rounded corners, a styled one its
// own padding, border and radius. It is an inline-block with a surface.
func webButtonBox(st *webStyle, authorBg bool) {
	if !authorBg && st.PadLeft <= 0 && st.PadRight <= 0 {
		st.PadLeft, st.PadRight = 6, 6
		st.Indent, st.IndentRight = st.Indent+6, st.IndentRight+6
		st.PadTop, st.PadBot = math.Max(st.PadTop, 1), math.Max(st.PadBot, 1)
		if st.Radius <= 0 {
			st.Radius = 3
		}
	}
	st.DisplayInlineBlock = true
	st.InlineChip = true
}

// webShiftBackgroundPosition moves a background-position by CSS pixels on
// each axis. Length positions (sprite sheets use `0 -747px`) shift directly;
// keywords and percentages are left alone.
func webShiftBackgroundPosition(pos string, dx, dy float64) string {
	if dx == 0 && dy == 0 {
		return pos
	}
	fields := strings.Fields(pos)
	parse := func(s string) (float64, bool) {
		s = strings.TrimSpace(strings.ToLower(s))
		if s == "" || s == "0" {
			return 0, true
		}
		s = strings.TrimSuffix(s, "px")
		v, err := strconv.ParseFloat(strings.TrimSpace(s), 64)
		return v, err == nil
	}
	if len(fields) == 0 {
		fields = []string{"0", "0"}
	}
	if len(fields) == 1 {
		fields = append(fields, "0")
	}
	x, okX := parse(fields[0])
	y, okY := parse(fields[1])
	if !okX || !okY {
		return pos
	}
	return strconv.FormatFloat(x+dx, 'f', -1, 64) + "px " + strconv.FormatFloat(y+dy, 'f', -1, 64) + "px"
}

// webButtonIconStyle folds a button's sprite-icon child into the button's own
// box: the button takes the icon's content size, and the sprite layer is moved
// into the padded content area. The returned label is blank so no hidden
// label text shows over the icon.
func webButtonIconStyle(st *webStyle, icon *webStyle) bool {
	if st == nil || icon == nil || st.Width > 0 || st.WidthPct > 0 {
		return false
	}
	iconW, iconH := icon.Width, icon.Height
	if iconW <= 0 {
		iconW = icon.MinWidth
	}
	if iconH <= 0 {
		iconH = icon.MinHeight
	}
	if iconW <= 0 || iconH <= 0 {
		return false
	}
	borderL := webInlineBorderSide(st, 0)
	borderR := webInlineBorderSide(st, 1)
	borderT := webInlineBorderSide(st, 2)
	borderB := webInlineBorderSide(st, 3)
	outerW := iconW + st.PadLeft + st.PadRight + borderL + borderR
	outerH := iconH + st.PadTop + st.PadBot + borderT + borderB
	if st.MinHeight > outerH {
		outerH = st.MinHeight
	}
	if st.Height > outerH {
		outerH = st.Height
	}
	if st.BoxSizing == 1 {
		st.Width = outerW
		st.Height = outerH
	} else {
		st.Width = iconW
		st.Height = math.Max(iconH, st.MinHeight)
	}
	dx := st.PadLeft + borderL
	dy := (outerH - iconH) / 2
	copied := 0
	for i := 0; i < icon.BackgroundLayerCount && i < webMaxBackgroundLayers; i++ {
		layer := icon.BackgroundLayers[i]
		if layer.Image == "" {
			continue
		}
		if st.BackgroundLayerCount >= webMaxBackgroundLayers {
			break
		}
		layer.Position = webShiftBackgroundPosition(layer.Position, dx, dy)
		st.BackgroundLayers[st.BackgroundLayerCount] = layer
		st.BackgroundLayerCount++
		copied++
	}
	if copied == 0 && icon.BackgroundImage != "" && st.BackgroundLayerCount < webMaxBackgroundLayers {
		layer := webBackgroundLayerStyle{
			Image: icon.BackgroundImage, Size: icon.BackgroundSize,
			Position: webShiftBackgroundPosition(icon.BackgroundPosition, dx, dy),
			Repeat:   icon.BackgroundRepeat,
		}
		st.BackgroundLayers[st.BackgroundLayerCount] = layer
		st.BackgroundLayerCount++
		copied++
	}
	if copied == 0 {
		return false
	}
	st.BackgroundImage = ""
	return true
}

// webRunChip is the chip a run's inline box paints with, in layout pixels.
// The border edges are the box's own; their colour defaults to the text's.
func webRunChip(st *webStyle, baseSize float64, doc *webDocument) webInlineChip {
	scale := baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	px := func(css float64) int32 { return int32(math.Round(math.Max(0, css) * scale)) }
	c := webInlineChip{radius: px(st.Radius), block: st.DisplayInlineBlock, opacity: webPaintOpacity(*st)}
	for i := 0; i < st.BackgroundLayerCount && i < webMaxBackgroundLayers; i++ {
		layer := st.BackgroundLayers[i]
		if layer.Image == "" {
			continue
		}
		c.bgLayers[c.bgCount] = layer
		c.bgCount++
	}
	if c.bgCount == 0 && st.BackgroundImage != "" {
		c.bgLayers[0] = webBackgroundLayerStyle{
			Image: st.BackgroundImage, Size: st.BackgroundSize,
			Position: st.BackgroundPosition, Repeat: st.BackgroundRepeat,
		}
		c.bgCount = 1
	}
	for side := 0; side < 4; side++ {
		if w := webInlineBorderSide(st, side); w > 0 {
			c.border[side] = max(px(w), 1)
		}
	}
	c.padT = px(st.PadTop) + c.border[2]
	c.padB = px(st.PadBot) + c.border[3]
	if c.hasBorder() {
		c.borderColor = st.BorderColor
		if !st.HasBorderColor {
			c.borderColor = webCurrentColor(*st, doc)
		}
	}
	return c
}

// webChipHeight pads a button's chip out to the height its page sets — the
// border box under box-sizing: border-box — with the label in the middle, as
// DuckDuckGo Lite draws its 40px Search and Next Page pills. fontH is the
// label's face height; the chip never grows past three rows.
func webChipHeight(c *webInlineChip, st *webStyle, fontH int32, baseSize float64, rowH int32) {
	if st.Height <= 0 || fontH <= 0 {
		return
	}
	total := int32(math.Round(st.Height * baseSize / 16))
	if st.BoxSizing != 1 {
		total += c.padT + c.padB
	}
	if rowH > 0 {
		total = min(total, rowH*3)
	}
	// A declared height smaller than the face's line box shrinks the chip
	// symmetrically too, so an 8px sprite arrow or a 32px logo box keeps its
	// CSS height instead of growing to the label's font metrics.
	if extra := (total - fontH - c.padT - c.padB) / 2; extra != 0 {
		c.padT += extra
		c.padB += extra
	}
}

// webInlineInsets is the width a run's own inline edges add to its line, in
// layout pixels: what an intrinsic measure of the line has to count.
func webInlineInsets(run *webRun, baseSize float64) int32 {
	return int32(math.Round((run.Lead + run.Trail) * baseSize / 16))
}

// webInlineBoxWidth is an inline-block box's declared width in layout pixels,
// and whether it is a border-box width (padding and border inside it). `width`
// wins over `min-width`, which raises it, and `max-width` caps both; a
// percentage is of the containing block's width — which for a box on a line is
// the block's content width, exactly as CSS resolves it; contentW is that width
// in layout pixels, so it is taken back to CSS px before a percentage is
// resolved. haveOuter is the box's measured width with its padding and border:
// a box with no width of its own is still capped by `max-width` once its
// content grows past it, as a browser caps it. 0 means the box is as wide as its
// content.
func webInlineBoxWidth(st *webStyle, baseSize, contentW float64, haveOuter int32) (int32, bool) {
	if st == nil || baseSize <= 0 {
		return 0, false
	}
	scale := baseSize / 16
	length := func(px, pct float64) float64 {
		if pct > 0 && contentW > 0 {
			return contentW / scale * pct / 100
		}
		if px > 0 {
			return px
		}
		return 0
	}
	w := length(st.Width, st.WidthPct)
	floor := length(st.MinWidth, st.MinWidthPct)
	if w > 0 {
		if floor > w {
			w = floor
		}
		if cap := length(st.MaxWidth, st.MaxWidthPct); cap > 0 && w > cap {
			w = cap
		}
	} else if floor > 0 {
		// `min-width` is a floor for an auto-width box, not a declared width:
		// a button whose content (an icon or a label) is wider than the floor
		// keeps its content width, as a browser does.
		floorPx := int32(math.Round(floor * scale))
		if haveOuter <= 0 || floorPx > haveOuter {
			if cap := length(st.MaxWidth, st.MaxWidthPct); cap > 0 && cap < floor {
				floorPx = int32(math.Round(cap * scale))
			}
			if floorPx > 0 {
				return floorPx, st.BoxSizing == 1
			}
		}
		if cap := length(st.MaxWidth, st.MaxWidthPct); cap > 0 && haveOuter > int32(math.Round(cap*scale)) {
			w = cap
		}
	}
	if w <= 0 && haveOuter > 0 {
		if cap := length(st.MaxWidth, st.MaxWidthPct); cap > 0 && haveOuter > int32(math.Round(cap*scale)) {
			w = cap
		}
	}
	if w <= 0 {
		return 0, false
	}
	px := int32(math.Round(w * scale))
	if px < 0 {
		px = 0
	}
	return px, st.BoxSizing == 1
}

// webInlineCloseRun is how many runs the inline-block box that opens at runs[0]
// spans, counting the boxes nested in it: the run where its own open is closed
// by nesting depth, so a badge inside a button closes the badge first. 0 when
// its end is not among the next limit runs.
func webInlineCloseRun(runs []webRun, limit int) int {
	depth := 0
	for i := range runs {
		if i >= limit {
			return 0
		}
		if runs[i].OpensChip {
			depth++
		}
		if runs[i].ClosesChip {
			depth--
			if depth <= 0 {
				return i + 1
			}
		}
	}
	return 0
}

// inlineBlockSpan measures the inline-block box that opens at runs[0], in
// layout pixels: outer is its padding and border with the words of every run up
// to the one that closes it, one space apart, and inner is those words alone.
// n is how many runs it spans, the boxes nested in it included; 0 when its end
// is not among the next limit runs (a box that is not short enough to keep
// whole).
func (l *webLayouter) inlineBlockSpan(runs []webRun, limit int) (outer, inner int32, n int) {
	closeRun := webInlineCloseRun(runs, limit)
	if closeRun == 0 {
		return 0, 0, 0
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	for i := 0; i < closeRun; i++ {
		run := &runs[i]
		if run.Image != nil {
			return 0, 0, 0
		}
		font := l.styledFont(run.Style)
		if font == nil {
			return 0, 0, 0
		}
		text := webTransformWord(strings.Join(strings.Fields(run.Text), " "), run.Style.Transform)
		if text != "" {
			if strings.HasPrefix(run.Text, " ") && i > 0 {
				text = " " + text
			}
			w, _, err := webTextSize(font, text)
			if err != nil {
				return 0, 0, 0
			}
			outer += int32(w)
			inner += int32(w)
			if ls := int32(math.Round(run.Style.LetterSpacing * scale)); ls != 0 {
				lsW := ls * int32(max(utf8.RuneCountInString(text)-1, 0))
				outer += lsW
				inner += lsW
			}
		}
		outer += webInlineInsets(run, l.baseSize)
	}
	return outer, inner, closeRun
}

// webSizedInline is an inline-level box on the line whose CSS gives it a width:
// the box is that wide whatever its label measures, so its room is filled — or
// its label trimmed — once the run that closes it is placed
// (webInlineBoxWidth, webSizeInlineBox). The line keeps one for every sized box
// it has open, so a box nested in a box is sized on its own.
type webSizedInline struct {
	Target int32    // border-box width in layout px
	Open   int      // index in line of the box's first run; len(line) at its open
	Close  int      // block run index of the run that closes it
	Align  int      // text-align inside the box
	Lead   int32    // left chip room of its first run
	Border int32    // right border alone
	Style  webStyle // overflow and text-overflow of the box
}

// webInlineTrim shortens a run's text to room pixels at the box's edge: at a
// word boundary with an ellipsis where the page asks for text-overflow:
// ellipsis, otherwise the longest prefix of glyphs that fits (text-overflow:
// clip, which is also the reader's fallback).
func webInlineTrim(font *ttf.Font, text string, room int32, textOverflow int) string {
	if font == nil || room <= 0 {
		return ""
	}
	if textOverflow == 2 {
		// ellipsizeRaw keeps a page's own words as written: no interface
		// catalogue lookup, which would translate a label that happens to be a
		// catalogue key and then clip the translation.
		return ellipsizeRaw(font, text, room)
	}
	return webClipWordToWidth(text, room, func(s string) int32 {
		w, _, err := webTextSize(font, s)
		if err != nil {
			return 0
		}
		return int32(w)
	})
}

// webInlineRunWidth is a run's painted text width in layout pixels.
func webInlineRunWidth(r webRunPos) int32 {
	if r.Font == nil {
		return 0
	}
	w, _, err := webTextSize(r.Font, r.Text)
	if err != nil {
		return 0
	}
	return int32(w)
}

// webSizeInlineBox fills a sized inline box once its label is placed: line's
// runs from box.Open on are the box's own, x is the pen before the closing
// word's glyphs, lead its left room, text and wordW the word as placed and
// trail the closing run's right chip room. The box's content edge comes from
// its declared width, so the room the label did not use stands after it — and
// when the label is wider than the box, the box still ends where its width says
// and the label either hangs past it (overflow: visible) or is trimmed at the
// box's padding edge as its text-overflow asks. It returns the text to place,
// its width, how far the closing word moves right to centre or end the label,
// and the room the box's edge takes after the label, negative when the label
// runs past the content edge.
func webSizeInlineBox(line []webRunPos, box webSizedInline, x, lead int32, text string, wordW, trail int32, font *ttf.Font, measure func(string) int32) (string, int32, int32, int32) {
	left := x + lead - box.Lead
	if box.Open >= 0 && box.Open < len(line) {
		left = line[box.Open].X - line[box.Open].ChipLead
	}
	contentRight := left + box.Target - trail
	// overflow: auto and scroll clip their content as hidden does, with a bar
	// the reader does not draw (the box is one line on a page, not a scroller).
	if box.Style.OverflowX != 0 || box.Style.ScrollX {
		// Overflow other than visible clips its label at the padding edge: the
		// runs already placed inside the box go first, then this word.
		padRight := left + box.Target - box.Border
		for i := max(box.Open, 0); i < len(line); i++ {
			r := &line[i]
			if r.Font == nil || r.Text == "" {
				continue
			}
			if r.X >= padRight {
				r.Text = ""
				continue
			}
			if r.X+webInlineRunWidth(*r) > padRight {
				r.Text = webInlineTrim(r.Font, r.Text, padRight-r.X, box.Style.TextOverflow)
			}
		}
		if room := padRight - (x + lead); wordW > room {
			text = webInlineTrim(font, text, room, box.Style.TextOverflow)
			wordW = measure(text)
		}
	}
	slack := contentRight - (x + lead + wordW)
	shift := int32(0)
	if slack > 0 {
		switch box.Align {
		case 1:
			shift = slack / 2
		case 2:
			shift = slack
		}
		if shift > 0 {
			// The label moves in by shift while the box stays where it starts:
			// the first run's own room grows rather than the box moving with it.
			if box.Open >= 0 && box.Open < len(line) {
				line[box.Open].ChipLead += shift
				for i := box.Open + 1; i < len(line); i++ {
					line[i].X += shift
				}
			}
			slack -= shift
		}
	}
	return text, wordW, shift, slack
}

// webPaintChipBackgrounds paints an inline box's background-image layers
// inside its chip rectangle: the same size, position, repeat and sprite-crop
// geometry a block's background uses. Render thread.
func webPaintChipBackgrounds(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, box sdl.Rect, c *webInlineChip) {
	if r == nil || c == nil || box.W <= 0 || box.H <= 0 {
		return
	}
	scale := 1.0
	if layout != nil && layout.BaseSize > 0 {
		scale = layout.BaseSize / 16
	}
	for li := c.bgCount - 1; li >= 0; li-- {
		layer := c.bgLayers[li]
		if layer.Image == "" {
			continue
		}
		layerRect, fit := webBackgroundLayerGeometry(box, layer, doc, scale)
		tiles := webBackgroundTiles(box, layerRect, layer.Repeat)
		for _, tile := range tiles {
			cx0, cy0, cx1, cy1 := webBackgroundTileCrop(tile, layerRect)
			drawWebImage(r, config, doc, webImagePos{
				Key: layer.Image, Rect: tile, ObjectFit: fit,
				ObjectPosition: layer.Position, Opacity: c.opacity,
				CropX0: cx0, CropY0: cy0, CropX1: cx1, CropY1: cy1,
			}, tile.X, tile.Y)
		}
	}
}

// --- Paint ---------------------------------------------------------------------

// webPaintChipSpan paints the chip of the inline box fragment that starts at
// runs[i]: the stretches after it with the same chip and background join it
// up to the box's right edge or the start of another box. A fragment the
// line broke has no side border at the break, as with box-decoration-break:
// slice, and a middle piece square corners. It returns the index of the last
// stretch it covered. Render thread.
func webPaintChipSpan(r *sdl.Renderer, config *Config, doc *webDocument, layout *webLayout, runs []webPaintRun, i int, x0, y int32) int {
	first := &runs[i].run
	c := first.Chip
	last, h := i, runs[i].h
	for j := i + 1; j < len(runs); j++ {
		prev, next := &runs[last].run, &runs[j].run
		if prev.ChipRight || next.ChipLeft || next.Chip == nil || *next.Chip != *c ||
			next.HasBg != first.HasBg || next.Bg != first.Bg || next.Font == nil || next.BoxW > 0 {
			break
		}
		last, h = j, max(h, runs[j].h)
	}
	end := &runs[last]
	left := x0 + first.X - first.ChipLead
	right := x0 + end.run.X + end.w + end.run.ChipTrail
	if next := last + 1; !end.run.ChipRight && next < len(runs) && runs[next].run.Chip != nil {
		// A box nested in this one (a badge inside a button) paints its own
		// chip next; this one still runs on up to it.
		right = max(right, x0+runs[next].run.X-runs[next].run.ChipLead)
	}
	top := y + first.VerticalOffset - c.padT
	w, boxH := right-left, h+c.padT+c.padB
	if w <= 0 || boxH <= 0 {
		return last
	}
	whole := first.ChipLeft && end.run.ChipRight
	radius := c.radius
	if !first.ChipLeft && !end.run.ChipRight {
		// A middle piece of a box broken over three lines or more.
		radius = 0
	}
	if first.HasBg {
		webPaintFill(r, left, top, w, boxH, radius, webAlphaColor(first.Bg, c.opacity))
	}
	if c.bgCount > 0 {
		webPaintChipBackgrounds(r, config, doc, layout, sdl.Rect{X: left, Y: top, W: w, H: boxH}, c)
	}
	if !c.hasBorder() {
		return last
	}
	b := c.border
	if whole && b[0] == b[1] && b[1] == b[2] && b[2] == b[3] {
		webPaintStroke(r, left, top, w, boxH, radius, b[0], webAlphaColor(c.borderColor, c.opacity))
		return last
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = r.SetDrawColor(c.borderColor.R, c.borderColor.G, c.borderColor.B, c.borderColor.A)
	var sides [4]sdl.Rect
	n := 0
	if b[2] > 0 {
		sides[n] = sdl.Rect{X: left, Y: top, W: w, H: b[2]}
		n++
	}
	if b[3] > 0 {
		sides[n] = sdl.Rect{X: left, Y: top + boxH - b[3], W: w, H: b[3]}
		n++
	}
	if b[0] > 0 && first.ChipLeft {
		sides[n] = sdl.Rect{X: left, Y: top, W: b[0], H: boxH}
		n++
	}
	if b[1] > 0 && end.run.ChipRight {
		sides[n] = sdl.Rect{X: right - b[1], Y: top, W: b[1], H: boxH}
		n++
	}
	if n > 0 {
		_ = r.FillRects(sides[:n])
	}
	return last
}
