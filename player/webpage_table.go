package main

import (
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// webpage_table.go — the table formatting pass.
//
// The HTML parser emits table cells as ordinary blocks tagged with a TableID,
// TableRow and table role. This pass turns those cells into a column grid:
// rowspans claim slots, colspans widen a cell across tracks, table-layout
// fixed/auto resolves the tracks, and border-collapse removes doubled interior
// edges before the ordinary row flex pass draws the cells.
//
// Keeping this out of the flex algorithm is deliberate. Flex is about the
// container's children; a table's columns are shared by rows that are separate
// flex containers, and a rowspan is a fact only the whole grid knows.

const (
	webTableMaxColumns = 32
	webTableMinCell    = 8
)

type webTablePlan struct {
	id       int
	table    webBlock
	rows     map[int][]webBlock
	rowOrder []int
	items    map[int][]webBlock
	target   int32
	cols     *webTableColumns
	rowCount int
	// parts holds, beside each cell of rows (same index), the cell's blocks in
	// document order when it has more than one — the paragraphs, list items or
	// nested table a <td> holds — and nil for a cell of one block, which rows
	// already holds whole.
	parts map[int][]webTableCellParts
}

// webTableCellParts is a cell of several blocks: all of them, in document
// order, and which one is the cell element's own (the head in plan.rows).
type webTableCellParts struct {
	blocks []webBlock
	own    int
}

// content is what a cell holds, for measuring: its blocks, or the head alone.
func (c webTableCellParts) content(head webBlock) []webBlock {
	if len(c.blocks) == 0 {
		return []webBlock{head}
	}
	return c.blocks
}

// cellParts is the blocks of the ci-th cell of row, empty for a cell of one
// block.
func (plan *webTablePlan) cellParts(row, ci int) webTableCellParts {
	if parts := plan.parts[row]; ci >= 0 && ci < len(parts) {
		return parts[ci]
	}
	return webTableCellParts{}
}

type webTableColumn struct {
	width    float64
	widthPct float64
	span     int
}

// webTableColumns is the parse-time table metadata shared by every cell: the
// left-to-right <col>/<colgroup> definitions plus table and row border styles.
// A pointer keeps webStyle comparable and avoids copying a column list onto
// every cell in a large table.
type webTableColumns struct {
	defs  []webTableColumn
	table webTableBorderSpec
	rows  map[int]webTableBorderSpec
}

type webTableBorderEdge struct {
	width    float64
	style    int
	color    sdl.Color
	hasColor bool
	valid    bool
	source   int
}

type webTableBorderSpec [4]webTableBorderEdge

// prepareWebTables rewrites the cells of every table this pass lays out into
// columns. It is a no-op for pages without table roles, so ordinary documents
// pay one scan.
//
// A cell is every block its row holds under one item number (a <tr> is a flex
// row, each <td> one of its items): the cell's own text, and the paragraphs,
// list items and tables inside it. Each block used to be a cell of its own, so
// a <td> of two paragraphs took two columns and pushed the rest of its row
// right — a Hacker News comment of three paragraphs was three columns.
//
// A table is laid out by the pass in which its cells' blocks carry their row's
// own flex group (webStyle.TableRowGroup): a table inside another table's cell,
// or inside a flex or grid item, waits for that cell's or item's pass and is
// measured at its width. At the page level its cells carried the outer row's
// group, so all its rows were drawn as one long row of the outer table, and a
// table in a flex item took the page's width.
func (l *webLayouter) prepareWebTables(blocks []webBlock, contentW int32) []webBlock {
	if len(blocks) == 0 || l.baseSize <= 0 {
		return blocks
	}
	rowOf := make(map[int][2]int)
	for i := range blocks {
		st := &blocks[i].Style
		if st.TableRole == webTableRoleCell && !st.TablePrepared && st.TableRowGroup != 0 &&
			blocks[i].FlexGroup == st.TableRowGroup {
			rowOf[st.TableRowGroup] = [2]int{st.TableID, st.TableRow}
		}
	}
	// The cells: a run of blocks of one row group and item number with a
	// block of that row's table in it (the head: the cell element's own block
	// when it has one). A CSS table cell with no row around it is one block, as
	// every cell used to be.
	type cellGroup struct{ start, end, own int }
	var groups []cellGroup
	cellOf := make([]int, len(blocks))
	for i := 0; i < len(blocks); {
		cellOf[i] = -1
		b := &blocks[i]
		ref, inRow := rowOf[b.FlexGroup]
		if !inRow || b.FlexGroup == 0 {
			if st := &b.Style; st.TableRole == webTableRoleCell && !st.TablePrepared && st.TableRowGroup == 0 {
				cellOf[i] = len(groups)
				groups = append(groups, cellGroup{start: i, end: i + 1, own: i})
			}
			i++
			continue
		}
		j := i + 1
		for j < len(blocks) && blocks[j].FlexGroup == b.FlexGroup && blocks[j].FlexItem == b.FlexItem {
			j++
		}
		own := -1
		for k := i; k < j; k++ {
			st := &blocks[k].Style
			if st.TableRole != webTableRoleCell || st.TablePrepared || st.TableID != ref[0] || st.TableRowGroup != b.FlexGroup {
				continue
			}
			if own < 0 || (st.CellOwn && !blocks[own].Style.CellOwn) {
				own = k
			}
		}
		for k := i; k < j; k++ {
			cellOf[k] = -1
			if own >= 0 {
				cellOf[k] = len(groups)
			}
		}
		if own >= 0 {
			groups = append(groups, cellGroup{start: i, end: j, own: own})
		}
		i = j
	}
	if len(groups) == 0 {
		return blocks
	}
	plans := make(map[int]*webTablePlan)
	newPlan := func(id int, table webBlock) *webTablePlan {
		return &webTablePlan{
			id: id, table: table, cols: table.Style.TableCols,
			rows: make(map[int][]webBlock), items: make(map[int][]webBlock),
			parts: make(map[int][]webTableCellParts),
		}
	}
	for i := range blocks {
		if st := &blocks[i].Style; st.TableRole == webTableRoleTable && st.TableID != 0 {
			plans[st.TableID] = newPlan(st.TableID, blocks[i])
		}
	}
	for _, g := range groups {
		head := blocks[g.own]
		plan := plans[head.Style.TableID]
		if plan == nil {
			// A table whose only content is cells never emitted a block of its
			// own (the parser has no empty table block). Its cells still carry
			// the table width and layout settings inherited from the context.
			plan = newPlan(head.Style.TableID, webBlock{Style: head.Style})
			plans[head.Style.TableID] = plan
		}
		if plan.cols == nil {
			plan.cols = head.Style.TableCols
		}
		row := head.Style.TableRow
		if _, ok := plan.rows[row]; !ok {
			plan.rowOrder = append(plan.rowOrder, row)
		}
		plan.rows[row] = append(plan.rows[row], head)
		var parts webTableCellParts
		if g.end-g.start > 1 {
			parts = webTableCellParts{blocks: blocks[g.start:g.end], own: g.own - g.start}
		}
		plan.parts[row] = append(plan.parts[row], parts)
		if row+1 > plan.rowCount {
			plan.rowCount = row + 1
		}
	}
	for i := range blocks {
		block := &blocks[i]
		if !block.TableEmptyRow || cellOf[i] >= 0 {
			continue
		}
		if plan := plans[block.Style.TableID]; plan != nil {
			if block.Style.TableRow+1 > plan.rowCount {
				plan.rowCount = block.Style.TableRow + 1
			}
			if plan.cols == nil && len(plan.rows) == 0 && block.Style.TableCols != nil {
				plan.cols = block.Style.TableCols
			}
		}
	}
	for _, plan := range plans {
		l.prepareWebTable(plan, contentW)
	}

	out := make([]webBlock, 0, len(blocks)+len(groups))
	emitted := make(map[[2]int]bool)
	for i := range blocks {
		block := &blocks[i]
		if g := cellOf[i]; g >= 0 {
			// The row's cells, every block of each, go where its first cell
			// starts.
			head := &blocks[groups[g].own]
			key := [2]int{head.Style.TableID, head.Style.TableRow}
			if !emitted[key] {
				emitted[key] = true
				if plan := plans[key[0]]; plan != nil {
					out = append(out, plan.items[key[1]]...)
				}
			}
			continue
		}
		if block.TableEmptyRow {
			if plan := plans[block.Style.TableID]; plan != nil && len(plan.rows[block.Style.TableRow]) > 0 {
				continue
			}
		}
		out = append(out, *block)
	}
	return out
}

// webTableCellBlocks is one sized cell as items of its row. A cell of one block
// is that block, as every cell used to be. A cell of several keeps them all,
// in their order, under one item number (item) so the row lays them out
// together, one under another, at the cell's width; the head goes first,
// since the row reads the cell's width, alignment and table settings from an
// item's first block. A head with nothing to draw (the block keepEmptyCell
// gives a cell whose content is all child blocks) is moved there; a head with
// text of its own after a child block stays where its text is, and an empty
// copy of it leads the cell.
func webTableCellBlocks(head webBlock, parts webTableCellParts, item int) []webBlock {
	if len(parts.blocks) == 0 {
		head.FlexItem = 0
		head.FlexDir = webFlexRow
		head.FlexTrail = nil
		return []webBlock{head}
	}
	head.FlexItem, head.FlexDir = item, webFlexRow
	if head.AlignSelf < 0 {
		// A paragraph inside the cell has no cell alignment of its own; the
		// cell's (a valign, or middle) is inherited as CellVAlign.
		head.AlignSelf = webCellAlignSelf(head.Style.CellVAlign)
		head.Style.AlignSelf = head.AlignSelf
	}
	// The cell's height floor belongs to the whole cell, and its bottom
	// padding below its last block, not under the head's first line (the box
	// the container pass paints round the cell keeps it).
	head.Style.Height, head.Style.MinHeight = 0, 0
	head.MarginBot = 0
	out := make([]webBlock, 0, len(parts.blocks)+1)
	own := parts.blocks[parts.own]
	empty := own.TableEmptyCell && len(own.Runs) == 0
	switch {
	case parts.own == 0, empty:
		out = append(out, head)
	default:
		lead := head
		lead.Runs = nil
		lead.TableEmptyCell, lead.CellBlankLine = true, false
		lead.Style.CellOwn = false
		webStripBlockPaint(&lead)
		lead.Boxes, lead.BoxOwner, lead.OwnsBox = nil, 0, false
		lead.Bullet = ""
		out = append(out, lead)
	}
	for k, b := range parts.blocks {
		if k == parts.own {
			if parts.own == 0 || empty {
				continue
			}
			// The head's own text, where the cell has it; the lead above
			// carries the cell's size and its top padding, and this block the
			// collapsed edges the table pass resolved for the cell.
			b.MarginTop, b.MarginBot = 0, 0
			b.Style.TableCol, b.Style.TablePrepared = head.Style.TableCol, true
			if head.HasCollapseEdges {
				b.HasCollapseEdges, b.CollapseEdges = true, head.CollapseEdges
				b.BoxBorder, b.Style.BoxBorder = false, false
				b.BorderLeft, b.BorderRight, b.BorderTop, b.BorderBottom = false, false, false, false
				b.Style.BorderLeft, b.Style.BorderRight = false, false
				b.Style.BorderTop, b.Style.BorderBottom = false, false
			}
		} else if b.Style.TableID == head.Style.TableID && b.Style.TableRole == webTableRoleCell {
			// Blocks of this cell (not of a table nested in it) know their
			// column, and are not prepared again by the cell's own pass.
			b.Style.TableCol, b.Style.TablePrepared = head.Style.TableCol, true
		}
		b.FlexItem = item
		b.FlexDir = webFlexRow
		out = append(out, b)
	}
	return out
}

// webStripBlockPaint clears everything a block would paint of its own surface:
// the empty block that leads a cell carries the cell's size, not a second copy
// of its background and borders.
func webStripBlockPaint(b *webBlock) {
	b.HasBg, b.HasGradient = false, false
	b.BorderLeft, b.BorderRight, b.BorderTop, b.BorderBottom = false, false, false, false
	b.BoxBorder, b.Outline = false, false
	b.HasCollapseEdges = false
	st := &b.Style
	st.HasBg, st.HasGradient, st.Gradient = false, false, nil
	st.BackgroundImage, st.BackgroundLayerCount = "", 0
	st.BoxBorder, st.Outline, st.HasBoxShadow = false, false, false
	st.BoxInsetShadowCount = 0
	st.BorderLeft, st.BorderRight, st.BorderTop, st.BorderBottom = false, false, false, false
}

// webTableCellBox is the box of the cell element whose blocks these are, when
// it paints a surface (a background, borders): with several blocks in the cell
// the container pass paints it around all of them. It also returns the
// collapsed borders the table pass resolved for the cell.
func (l *webLayouter) webTableCellBox(blocks []webBlock) (int, [4]webTableBorderEdge, bool) {
	if l.doc == nil {
		return 0, [4]webTableBorderEdge{}, false
	}
	for k := range blocks {
		b := &blocks[k]
		if !b.Style.CellOwn || !b.OwnsBox || b.BoxOwner == 0 {
			continue
		}
		if info, ok := l.doc.Boxes[b.BoxOwner]; ok && info.visual {
			return b.BoxOwner, b.CollapseEdges, b.HasCollapseEdges
		}
		break
	}
	return 0, [4]webTableBorderEdge{}, false
}

// webTableCellIndexAt is the index in a row's cells of the one that starts at
// column col, or -1.
func webTableCellIndexAt(cells []webBlock, col int) int {
	for i := range cells {
		if cells[i].Style.TableCol == col {
			return i
		}
	}
	return -1
}

func (l *webLayouter) prepareWebTable(plan *webTablePlan, contentW int32) {
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	sort.Ints(plan.rowOrder)
	if len(plan.rowOrder) == 0 {
		return
	}
	rows := plan.rowCount
	if rows < len(plan.rowOrder) {
		rows = len(plan.rowOrder)
	}
	if rows < 1 {
		rows = 1
	}
	cols := 0
	occ := make([][]bool, rows)
	for r := range occ {
		occ[r] = make([]bool, 0, 8)
	}
	// Place every source cell at the first free slot in its row. A rowspan
	// from above reserves slots here, which is why later rows do not shift a
	// cell left into the space the span still occupies.
	for _, r := range plan.rowOrder {
		if r < 0 || r >= rows {
			continue
		}
		row := r
		for ci := range plan.rows[row] {
			cell := &plan.rows[row][ci]
			if cell.Style.ColSpan < 1 {
				cell.Style.ColSpan = 1
			}
			if cell.Style.RowSpan < 1 {
				cell.Style.RowSpan = 1
			}
			if cell.Style.ColSpan > webTableMaxColumns {
				cell.Style.ColSpan = webTableMaxColumns
			}
			if cell.Style.RowSpan > rows-r {
				cell.Style.RowSpan = rows - r
			}
			c := 0
			for c < len(occ[r]) && occ[r][c] {
				c++
			}
			if c >= webTableMaxColumns {
				c = webTableMaxColumns - 1
			}
			span := cell.Style.ColSpan
			if c+span > webTableMaxColumns {
				span = webTableMaxColumns - c
				cell.Style.ColSpan = span
			}
			if c+span > cols {
				cols = c + span
			}
			cell.Style.TableCol = c
			for rr := r; rr < r+cell.Style.RowSpan && rr < rows; rr++ {
				for cc := c; cc < c+span; cc++ {
					for len(occ[rr]) <= cc {
						occ[rr] = append(occ[rr], false)
					}
					occ[rr][cc] = true
				}
			}
		}
	}
	if plan.cols != nil {
		colCount := 0
		for _, def := range plan.cols.defs {
			span := def.span
			if span < 1 {
				span = 1
			}
			if span > webTableMaxColumns {
				span = webTableMaxColumns
			}
			colCount += span
		}
		if colCount > cols {
			cols = colCount
		}
	}
	if cols < 1 {
		cols = 1
	}
	if cols > webTableMaxColumns {
		cols = webTableMaxColumns
	}
	track, target := l.webTableTracks(plan, cols, contentW, scale)
	plan.target = target
	if plan.table.Style.BorderCollapse == webBorderCollapseCollapse {
		webTableResolveCollapse(plan, rows, cols)
	}
	for _, r := range plan.rowOrder {
		row := r
		// That row paints a padding band below the row grid: keep it in the
		// flow so the block after the table starts under the paint
		// (layoutFlexRowItems).
		lastRow := row >= rows-1
		items := make([]webBlock, 0, cols)
		for c := 0; c < cols; c++ {
			if ci := webTableCellIndexAt(plan.rows[row], c); ci >= 0 {
				cell := webTableSizeCell(plan.rows[row][ci], track, scale)
				cell.FlexGapX = cell.Style.TableSpacingX
				cell.Style.CellLastRow = lastRow
				if r > 0 {
					// MarginTop carries the cell's own padding too, so the row
					// gap the flow reads (MarginTop - PadTop) is the spacing.
					cell.MarginTop = cell.Style.PadTop + cell.Style.TableSpacingY
				}
				cell.Style.TableColumnCount = cols
				cell.Style.TableWidthPx = float64(target) / scale
				cell.Style.TableWidthPct = 0
				// One item number per column: the cell's blocks stay together,
				// and the number is no element's, so the row's box depths
				// (FlexItemBoxDepth) apply to the cell as to a one-block cell.
				items = append(items, webTableCellBlocks(cell, plan.cellParts(row, ci), -(c+1))...)
				c += cell.Style.ColSpan - 1
				continue
			}
			// A rowspan from an earlier row leaves a hole here. An empty block
			// still has to be a flex item or the columns after it slide left.
			placeholder := webTablePlaceholder(plan.rows[row], r, c, track[c], scale)
			placeholder.FlexGapX = placeholder.Style.TableSpacingX
			placeholder.Style.CellLastRow = lastRow
			if r > 0 {
				placeholder.MarginTop = placeholder.Style.PadTop + placeholder.Style.TableSpacingY
			}
			items = append(items, placeholder)
		}
		plan.items[row] = items
	}
}

// --- Empty cells -------------------------------------------------------------------
//
// The parser drops a block that has no text, so a cell with nothing to draw —
// <td></td>, or <td>&nbsp;</td>, whose no-break spaces strings.Fields reads as
// white space — left no block at all, and the next cell of its row slid left
// into its column. DuckDuckGo Lite pads every search result with such cells:
// the snippet and the address landed under the number, the first column took
// the snippet's width and the title was squeezed into a narrow column on the
// right. Such a cell now keeps a block of its own (webBlock.TableEmptyCell),
// empty, or one blank line tall when its text was a no-break space or a <br>,
// as a browser draws it.

// keepEmptyCell runs when a table cell closes and gives it a block when it
// produced none. A cell of a row whose content was all child blocks — its
// paragraphs, a list, a table nested in it — gets an empty block of its own
// too: the cell element's width, spans and alignment are then on a block of
// the cell, which the table pass puts first among its blocks
// (webTableCellBlocks). It draws nothing.
func (p *webParser) keepEmptyCell(f *webFrame) {
	if len(p.blocks) > f.blockStart || (p.current != nil && webBlockKept(p.current)) {
		if f.style.TableRowGroup == 0 || p.cellHasOwnBlock(f) {
			return
		}
		// Only where the cell itself is the innermost open block: an element
		// left open inside it would lend the block its own style.
		if st := p.nearestBlockStyle(); !p.ownCellStyle(&st, f) {
			return
		}
		p.flush()
		p.ensureBlock().TableEmptyCell = true
		return
	}
	blank := f.blankLine || (p.current != nil && len(p.current.Runs) > 0)
	block := p.ensureBlock()
	block.TableEmptyCell = true
	block.CellBlankLine = blank
}

// tagRowMarker gives the marker a row leaves (webBlock.TableEmptyRow) the flex
// memberships open around its table — an outer table's cell, a flex or grid
// item — so it stays with that cell's or item's blocks until the pass that lays
// the table out (prepareWebTables). A row that is itself an item of the flex
// container around it (a CSS table row straight in a flex box) takes its item
// number only when it is pushed, so its marker keeps none, as every marker
// used to.
func (p *webParser) tagRowMarker(marker *webBlock) {
	n := len(p.flexStack)
	if n == 0 || p.flexDirectChild(&p.flexStack[n-1], len(p.stack)) {
		return
	}
	for i := range p.flexStack {
		if p.flexStack[i].item == 0 {
			return
		}
	}
	p.tagFlexBlock(marker, marker.Style)
}

// ownCellStyle reports whether st is the style of cell frame f's own element.
func (p *webParser) ownCellStyle(st *webStyle, f *webFrame) bool {
	return st.CellOwn && st.TableID == f.style.TableID && st.TableRow == f.style.TableRow &&
		st.TableRowGroup == f.style.TableRowGroup
}

// cellHasOwnBlock reports whether cell frame f produced a block of its own
// element's style: its own text, or an empty block that holds its column.
func (p *webParser) cellHasOwnBlock(f *webFrame) bool {
	if p.current != nil && webBlockKept(p.current) && p.ownCellStyle(&p.current.Style, f) {
		return true
	}
	for i := f.blockStart; i < len(p.blocks); i++ {
		if p.ownCellStyle(&p.blocks[i].Style, f) {
			return true
		}
	}
	return false
}

// keepSpacer runs when a block element outside any table closes having drawn
// nothing but no-break spaces. One the page gives a height, and no surface to
// paint, keeps that height (webBlock.Spacer): DuckDuckGo Lite parts its header,
// form and results with `<p class="extra">&nbsp;</p>` at 1.3em. Without a
// height it stays dropped, as such an element always was — the old clearfix
// `<div style="clear:both;height:0">&nbsp;</div>` must not open a gap.
func (p *webParser) keepSpacer(f *webFrame) {
	if f.style.Height <= 0 || f.flexItem || webStyleHasBox(f.style) || len(p.blocks) > f.blockStart {
		return
	}
	if p.current != nil && webBlockKept(p.current) {
		return
	}
	p.ensureBlock().Spacer = true
}

// markBlankLine notes on the element a no-break-space-only text belongs to
// that it holds text a browser draws as a blank line: the innermost open
// table cell, or outside tables the innermost block that is not a flex or
// grid item. Text between the cells of a row is in none.
func (p *webParser) markBlankLine() {
	for i := len(p.stack) - 1; i >= 0; i-- {
		f := &p.stack[i]
		if f.style.CellOwn {
			f.blankLine = true
			return
		}
		switch f.style.TableRole {
		case webTableRoleTable, webTableRoleRow, webTableRoleRowGroup, webTableRoleHeaderGroup, webTableRoleFooterGroup:
			return
		case webTableRoleNone:
			if f.kind == "block" || f.kind == "list" {
				if !f.flexItem {
					f.blankLine = true
				}
				return
			}
		}
	}
}

// --- Vertical alignment in rows ---------------------------------------------------
//
// A browser stretches every cell of a row to the row's height and places the
// cell's content in it by vertical-align: middle by default (the UA sheet's
// `tbody, tr { vertical-align: middle }`), or top or bottom from the page's CSS
// or a valign attribute. The reader used to leave each cell as tall as its own
// text, at the top: a bordered table whose cells wrap to different heights
// had a ragged bottom edge, and a short cell beside a long one sat at the top
// where a browser centres it.
//
// Now each cell's own surface — its background, borders and shadow, tagged
// when the cell is laid out (webTagCellSurface) — is given the row's height,
// and its content drops by the free rows for middle (half) and bottom (all)
// alignment (layoutFlexRowItems → webStretchTableCell).

// Table-cell vertical alignment (webStyle.CellVAlign).
const (
	webCellVAlignUnset = iota // nothing said: middle, as in a browser
	webCellVAlignTop
	webCellVAlignMiddle
	webCellVAlignBottom
)

// The parts of a table cell's surface webTagCellSurface marks.
const (
	webCellSpans  uint8 = 1 // fills the cell: grows with the row
	webCellBottom uint8 = 2 // the bottom edge: moves down with the row
)

// webCellVAlignFrom turns a vertical-align mode into a cell alignment;
// baseline (also what `inherit` reads as) and lengths say nothing.
func webCellVAlignFrom(mode int) int {
	switch mode {
	case webVerticalTop, webVerticalTextTop:
		return webCellVAlignTop
	case webVerticalMiddle:
		return webCellVAlignMiddle
	case webVerticalBottom, webVerticalTextBottom:
		return webCellVAlignBottom
	}
	return webCellVAlignUnset
}

// webHTMLTablePart reports whether tag is a real table element, which the
// browser's own sheet gives a vertical-align (a CSS `display: table-cell` box
// starts at baseline instead).
func webHTMLTablePart(tag string) bool {
	switch tag {
	case "table", "thead", "tbody", "tfoot", "tr", "td", "th":
		return true
	}
	return false
}

// webCellVAlignCascade is the cell alignment a table part hands its cells,
// as a browser's cascade gives it: value/declared are the part's own
// vertical-align, role its table role, html whether it is a real table
// element, parentRole the table role of the element around it and inherited
// what that element hands down. With nothing declared, the UA sheet's
// `thead, tbody, tfoot { vertical-align: middle }` applies — to a row
// straight in its table too, which sits in the tbody the HTML parser adds —
// and rows and cells inherit; CSS table boxes are at baseline. An explicit
// baseline (Eric Meyer's reset writes it on every table part) or length lines
// up first lines, which for one text size is the top; `inherit` (Bootstrap 5's
// `.table > tbody`) takes the table's.
func webCellVAlignCascade(role int, html bool, parentRole, inherited int, value string, declared bool) int {
	if declared {
		v := strings.ToLower(strings.TrimSpace(value))
		if v == "inherit" {
			return inherited
		}
		mode, _ := webVerticalAlignValue(v)
		if a := webCellVAlignFrom(mode); a != webCellVAlignUnset {
			return a
		}
		return webCellVAlignTop
	}
	switch role {
	case webTableRoleTable:
		return webCellVAlignUnset
	case webTableRoleHeaderGroup, webTableRoleRowGroup, webTableRoleFooterGroup:
		if html {
			return webCellVAlignMiddle
		}
		return webCellVAlignTop
	case webTableRoleRow:
		switch {
		case html && parentRole == webTableRoleTable:
			return webCellVAlignMiddle
		case html:
			return inherited
		}
		return webCellVAlignTop
	case webTableRoleCell:
		if html {
			return inherited
		}
		return webCellVAlignTop
	}
	return inherited
}

// webCellAlignSelf is the row-item alignment a cell's content takes.
func webCellAlignSelf(v int) int {
	switch v {
	case webCellVAlignTop:
		return webItemStart
	case webCellVAlignBottom:
		return webItemEnd
	}
	return webItemCenter
}

// webTableCellKey identifies one cell of one table: its table, row and first
// column. Never 0 for a real cell (table IDs start at 1).
func webTableCellKey(st webStyle) int64 {
	return int64(st.TableID)<<32 | int64(st.TableRow&0xffffff)<<8 | int64(st.TableCol&0xff)
}

// webTagCellSurface marks the paints a table cell's block just emitted that
// make up its surface: those covering the cell from its top to its bottom
// (background, side borders, the border box, a shadow) and its bottom border.
// top1/top2 are the two tops the block paints from (the padding box and the
// first row) and height the painted height.
func webTagCellSurface(layout *webLayout, block webBlock, rectStart, bgStart int, top1, top2, height int32) {
	if layout == nil || height <= 0 {
		return
	}
	if top2 < top1 {
		top1, top2 = top2, top1
	}
	key := webTableCellKey(block.Style)
	bottom := top1 + height
	part := func(r sdl.Rect) uint8 {
		switch {
		case r.Y >= top1-1 && r.Y <= top2+1 && r.Y+r.H >= bottom-1:
			return webCellSpans
		case r.Y > top2+1 && r.Y+r.H >= bottom-1 && r.H*2 < height:
			return webCellBottom
		}
		return 0
	}
	for i := rectStart; i < len(layout.Rects); i++ {
		if p := part(layout.Rects[i].Rect); p != 0 {
			layout.Rects[i].cellKey, layout.Rects[i].cellPart = key, p
		}
	}
	for i := bgStart; i < len(layout.Backgrounds); i++ {
		if p := part(layout.Backgrounds[i].Rect); p != 0 {
			layout.Backgrounds[i].cellKey, layout.Backgrounds[i].cellPart = key, p
		}
	}
}

// webStretchTableCell gives one cell's tagged surface in its measured
// sublayout the extra height of its row (in pixels), keeping it at the row's
// top although the cell's content is about to be merged drop pixels lower.
// Tags of that cell are cleared, so a table nested in a cell of an outer
// table is not stretched again by the outer row.
func webStretchTableCell(sub *webLayout, key int64, extra, drop int32) {
	if sub == nil || key == 0 {
		return
	}
	for i := range sub.Rects {
		r := &sub.Rects[i]
		if r.cellKey != key {
			continue
		}
		switch r.cellPart {
		case webCellSpans:
			r.Rect.Y -= drop
			r.Rect.H += extra
		case webCellBottom:
			r.Rect.Y += extra - drop
		}
		r.cellKey, r.cellPart = 0, 0
	}
	for i := range sub.Backgrounds {
		bg := &sub.Backgrounds[i]
		if bg.cellKey != key {
			continue
		}
		switch bg.cellPart {
		case webCellSpans:
			bg.Rect.Y -= drop
			bg.Rect.H += extra
		case webCellBottom:
			bg.Rect.Y += extra - drop
		}
		bg.cellKey, bg.cellPart = 0, 0
	}
}

func webTableSizeCell(cell webBlock, track []int32, scale float64) webBlock {
	span := cell.Style.ColSpan
	if span < 1 {
		span = 1
	}
	width := int32(0)
	for c := cell.Style.TableCol; c < cell.Style.TableCol+span && c < len(track); c++ {
		width += track[c]
	}
	// An empty column is 0 px wide; its cells keep 2 px, which the row reads
	// back as a width (1 px could round to 0, and a cell of no width takes the
	// row's spare room).
	if width < 2 {
		width = 2
	}
	cell.Width = float64(width) / scale
	cell.WidthPct = 0
	cell.Style.Width = cell.Width
	cell.Style.WidthPct = 0
	cell.Style.BasisPct = 0
	cell.Style.FlexBasis = -1
	cell.Style.FlexGrow = 0
	cell.Style.FlexShrink = 0
	cell.Style.TablePrepared = true
	return cell
}

func webTablePlaceholder(row []webBlock, rowIndex, col int, width int32, scale float64) webBlock {
	st := webStyle{
		Display: webDisplayTableCell, TableRole: webTableRoleCell,
		TableRow: rowIndex, TableCol: col, ColSpan: 1, RowSpan: 1,
	}
	if len(row) > 0 {
		st = row[0].Style
		st.TableRole = webTableRoleCell
		st.TableRow = rowIndex
		st.TableCol = col
		st.ColSpan, st.RowSpan = 1, 1
		st.Display = webDisplayTableCell
		st.HasBg, st.HasGradient = false, false
		st.BoxBorder = false
		st.BorderLeft, st.BorderRight = false, false
		st.BorderTop, st.BorderBottom = false, false
		st.BorderSideWidth = [4]float64{}
		st.BorderSideStyle = [4]int{}
		st.BorderSideStyleSet = [4]bool{}
		st.BorderSideColor = [4]sdl.Color{}
		st.BorderSideHasColor = [4]bool{}
		st.FlexGrow, st.FlexShrink, st.FlexBasis = 0, 0, -1
		st.BasisPct, st.WidthPct = 0, 0
		st.FontPx = 0
	}
	b := webBlock{Style: st}
	b.FlexGroup = 0
	if len(row) > 0 {
		b.FlexGroup = row[0].FlexGroup
	}
	b.FlexItem = 0
	b.FlexDir = webFlexRow
	width = max(width, 2) // a hole in an empty column (webTableSizeCell)
	b.Width = float64(width) / scale
	b.Style.Width = b.Width
	b.Style.WidthPct = 0
	b.Style.FlexBasis = -1
	b.Style.FlexGrow, b.Style.FlexShrink = 0, 0
	b.Style.TablePrepared = true
	return b
}

// webTableTracks resolves the column widths. Fixed reads only the first row's
// explicit widths (a cell without one shares the remaining width); auto takes
// the widest content demand per column and then distributes spare room.
func (l *webLayouter) webTableTracks(plan *webTablePlan, cols int, contentW int32, scale float64) ([]int32, int32) {
	track := make([]int32, cols)
	target := contentW
	if plan.table.Style.TableWidthPct > 0 {
		target = int32(float64(contentW) * plan.table.Style.TableWidthPct / 100)
	} else if plan.table.Style.TableWidthPx > 0 {
		target = int32(plan.table.Style.TableWidthPx * scale)
	} else if plan.table.Style.WidthPct > 0 {
		target = int32(float64(contentW) * plan.table.Style.WidthPct / 100)
	} else if plan.table.Style.Width > 0 {
		target = int32(plan.table.Style.Width * scale)
	}
	if target < 32 {
		target = 32
	}
	if target > contentW {
		target = contentW
	}
	if cols == 1 {
		// One column is the table's width whatever its cells ask for: a page
		// laid out in one big table (Hacker News's) is not measured word by
		// word for it.
		track[0] = target
		return track, target
	}
	fixed := plan.table.Style.TableLayout == webTableLayoutFixed
	colSpecified := make([]bool, cols)
	if plan.cols != nil {
		c := 0
		for _, def := range plan.cols.defs {
			if c >= cols {
				break
			}
			span := def.span
			if span < 1 {
				span = 1
			}
			if span > cols-c {
				span = cols - c
			}
			width := int32(0)
			if def.widthPct > 0 {
				width = int32(float64(target) * def.widthPct / 100)
			} else if def.width > 0 {
				width = int32(def.width * scale)
			}
			if width < 0 {
				width = 0
			}
			if width > target {
				width = target
			}
			for j := 0; j < span; j++ {
				if width > 0 {
					track[c+j] = width
					colSpecified[c+j] = true
				}
			}
			c += span
		}
	}
	explicit := make([]bool, cols)
	// empty marks an auto table's columns whose cells are all empty: they get
	// a 2 px sliver (webTableSizeCell's least) and none of the room left over.
	empty := make([]bool, cols)
	if fixed {
		first := plan.rowOrder[0]
		for _, cell := range plan.rows[first] {
			width := webTableExplicitWidth(cell, target, scale)
			if width <= 0 {
				continue
			}
			span := cell.Style.ColSpan
			if span < 1 {
				span = 1
			}
			each := width / int32(span)
			for c := cell.Style.TableCol; c < cell.Style.TableCol+span && c < cols; c++ {
				track[c] = each
				explicit[c] = true
			}
		}
		// Columns the first row did not size share what is left equally.
		remaining := target
		unsized := 0
		for c := 0; c < cols; c++ {
			if explicit[c] {
				remaining -= track[c]
			} else if colSpecified[c] {
				remaining -= track[c]
			} else {
				unsized++
			}
		}
		if unsized > 0 {
			if remaining < int32(unsized)*webTableMinCell {
				remaining = int32(unsized) * webTableMinCell
			}
			share := remaining / int32(unsized)
			for c := 0; c < cols; c++ {
				if !explicit[c] && !colSpecified[c] {
					track[c] = share
				}
			}
		}
	} else {
		for _, row := range plan.rowOrder {
			for ci, cell := range plan.rows[row] {
				parts := plan.cellParts(row, ci)
				// A cell with nothing to draw holds its column's place, not a
				// width (keepEmptyCell): a column of empty cells is as narrow
				// as in a browser, so the "Next Page" cell DuckDuckGo Lite sets
				// beside an empty one stays at the left edge.
				if len(parts.blocks) == 0 && cell.TableEmptyCell && webTableExplicitWidth(cell, target, scale) <= 0 {
					continue
				}
				// A cell of several blocks asks for its widest: a paragraph's
				// line, a list item, a table nested in it.
				content := parts.content(cell)
				demand := l.intrinsicContainerWidth(content)
				for k := range content {
					demand = max(demand, l.webTableLineWidth(content[k]))
				}
				if demand <= 0 {
					demand = webTableMinCell * int32(scale)
				}
				if width := webTableExplicitWidth(cell, target, scale); width > demand {
					demand = width
				}
				span := cell.Style.ColSpan
				if span < 1 {
					span = 1
				}
				have := int32(0)
				for c := cell.Style.TableCol; c < cell.Style.TableCol+span && c < cols; c++ {
					have += track[c]
				}
				if demand > have {
					add := (demand - have + int32(span) - 1) / int32(span)
					for c := cell.Style.TableCol; c < cell.Style.TableCol+span && c < cols; c++ {
						track[c] += add
					}
				}
			}
		}
		for c := 0; c < cols; c++ {
			switch {
			case track[c] <= 0:
				empty[c], track[c] = true, 2
			case track[c] < int32(webTableMinCell*scale):
				track[c] = int32(webTableMinCell * scale)
			}
		}
	}

	sum := int32(0)
	for _, w := range track {
		sum += w
	}
	if sum < target {
		// The room left goes to the columns that hold something; a column of
		// empty cells stays a sliver. A table of nothing but empty cells
		// shares it out evenly, as every table used to.
		share := make([]int, 0, cols)
		for c := 0; c < cols; c++ {
			if !empty[c] {
				share = append(share, c)
			}
		}
		if len(share) == 0 {
			for c := 0; c < cols; c++ {
				share = append(share, c)
			}
		}
		room := target - sum
		for k, c := range share {
			add := room / int32(len(share)-k)
			track[c] += add
			room -= add
		}
	} else if sum > target {
		// An auto table gives up the room above its columns' longest words
		// first (webTableShrinkToFloors). A fixed table, or one whose words
		// alone are too wide, shrinks proportionally so it never paints past
		// its column.
		if fixed || !webTableShrinkToFloors(track, l.webTableFloors(plan, cols, target, scale), target) {
			for c := 0; c < cols; c++ {
				track[c] = track[c] * target / sum
				if track[c] < 1 {
					track[c] = 1
				}
			}
		}
	}
	return track, target
}

// webTableLineWidth is what a cell's text asks for in an auto table: its
// runs side by side on one line up to each forced break, as a browser measures
// a column's max-content width, with the same insets and breathing room as
// intrinsicContainerWidth. That one takes the widest run alone, which read a
// search result's snippet split by its bold query words as a third of its
// length and handed the room it did not ask for to the number column beside
// it.
func (l *webLayouter) webTableLineWidth(b webBlock) int32 {
	if l.baseSize <= 0 || b.Image || len(b.Runs) < 2 {
		return 0
	}
	scale := l.baseSize / 16
	widest, line := int32(0), int32(0)
	for _, run := range b.Runs {
		if run.Image != nil {
			line += l.intrinsicImageWidth(run.Image)
			continue
		}
		font := l.styledFont(run.Style)
		if font == nil {
			continue
		}
		text := run.Text
		for {
			part, rest, broke := strings.Cut(text, "\n")
			if part != "" {
				if w, _, err := webTextSize(font, part); err == nil {
					line += int32(w)
				}
			}
			if !broke {
				break
			}
			// A <br> ends the line.
			widest, line, text = max(widest, line), 0, rest
		}
		line += webInlineInsets(&run, l.baseSize)
	}
	widest = max(widest, line)
	if widest <= 0 {
		return 0
	}
	return widest + int32((b.Indent+b.Style.IndentRight)*scale) + int32(24*scale)
}

// webTableFloors is each column's floor in an auto table (CSS 2.1 §17.5.2.2):
// the longest word of its cells, or a width a cell sets; a spanning cell
// shares its own across its columns. It is measured only for a table too wide
// for its column.
func (l *webLayouter) webTableFloors(plan *webTablePlan, cols int, target int32, scale float64) []int32 {
	floor := make([]int32, cols)
	for _, row := range plan.rowOrder {
		for ci, cell := range plan.rows[row] {
			// Two pixels of slack keep a word that exactly fits from wrapping
			// on a rounding of the cell's measure.
			least := l.intrinsicMinContentWidth(plan.cellParts(row, ci).content(cell)) + 2
			if width := webTableExplicitWidth(cell, target, scale); width > least {
				least = width
			}
			span := max(cell.Style.ColSpan, 1)
			first := cell.Style.TableCol
			if first < 0 || first >= cols {
				continue
			}
			have := int32(0)
			for c := first; c < first+span && c < cols; c++ {
				have += floor[c]
			}
			if least > have {
				add := (least - have + int32(span) - 1) / int32(span)
				for c := first; c < first+span && c < cols; c++ {
					floor[c] += add
				}
			}
		}
	}
	return floor
}

// webTableShrinkToFloors fits the tracks of an auto table that want more than
// target into it. Every column keeps its floor, and the room above the floors
// is shared in proportion to what each column wanted beyond its own, as a
// browser does: the number column beside a search result keeps "10." whole
// while the snippet beside it wraps. It reports false, changing nothing, when
// the floors alone do not fit.
func webTableShrinkToFloors(track, floor []int32, target int32) bool {
	if len(floor) != len(track) || len(track) == 0 {
		return false
	}
	sumFloor, sumOver := int64(0), int64(0)
	for c := range track {
		f := max(min(floor[c], track[c]), 0)
		sumFloor += int64(f)
		sumOver += int64(track[c] - f)
	}
	spare := int64(target) - sumFloor
	if spare < 0 || sumOver <= 0 {
		return false
	}
	for c := range track {
		f := max(min(floor[c], track[c]), 0)
		track[c] = f + int32(int64(track[c]-f)*spare/sumOver)
	}
	return true
}

func webTableExplicitWidth(cell webBlock, target int32, scale float64) int32 {
	if cell.Style.WidthPct > 0 {
		if w := int32(float64(target) * cell.Style.WidthPct / 100); w > 0 {
			return w
		}
	}
	if cell.Style.Width > 0 {
		return int32(cell.Style.Width * scale)
	}
	if cell.Width > 0 {
		return int32(cell.Width * scale)
	}
	return 0
}

func webTableBorderSpecFromStyle(style webStyle, source int) webTableBorderSpec {
	var spec webTableBorderSpec
	flags := [4]bool{
		style.BorderLeft || style.BoxBorder,
		style.BorderRight || style.BoxBorder,
		style.BorderTop || style.BoxBorder,
		style.BorderBottom || style.BoxBorder,
	}
	for i, present := range flags {
		if !present {
			continue
		}
		width := style.BorderSideWidth[i]
		if width <= 0 {
			width = style.BorderWidth
		}
		if width < 0 {
			width = 0
		}
		if width > 32 {
			width = 32
		}
		edge := webTableBorderEdge{width: width, style: style.BorderStyle, color: style.BorderColor,
			hasColor: style.HasBorderColor, valid: true, source: source}
		if style.BorderSideStyleSet[i] {
			edge.style = style.BorderSideStyle[i]
		}
		if style.BorderSideHasColor[i] {
			edge.color, edge.hasColor = style.BorderSideColor[i], true
		}
		spec[i] = edge
	}
	return spec
}

func webTableBorderSpecFromBlock(block webBlock, source int) webTableBorderSpec {
	var spec webTableBorderSpec
	flags := [4]bool{
		block.BorderLeft || block.BoxBorder,
		block.BorderRight || block.BoxBorder,
		block.BorderTop || block.BoxBorder,
		block.BorderBottom || block.BoxBorder,
	}
	for i, present := range flags {
		if !present {
			continue
		}
		width := block.BorderSideWidth[i]
		if width <= 0 {
			width = block.BorderWidth
		}
		if width < 0 {
			width = 0
		}
		if width > 32 {
			width = 32
		}
		edge := webTableBorderEdge{width: width, style: block.BorderStyle, color: block.BorderColor,
			hasColor: block.HasBorderColor, valid: true, source: source}
		if block.BorderSideStyleSet[i] {
			edge.style = block.BorderSideStyle[i]
		}
		if block.BorderSideHasColor[i] {
			edge.color, edge.hasColor = block.BorderSideColor[i], true
		}
		spec[i] = edge
	}
	return spec
}

func webTableBorderPriority(style int) int {
	switch style {
	case webBorderHidden:
		return 6
	case webBorderDouble:
		return 5
	case webBorderSolid:
		return 4
	case webBorderDashed:
		return 3
	case webBorderDotted:
		return 2
	case webBorderNone:
		return 1
	}
	return 0
}

func webTableBorderWinner(a, b webTableBorderEdge) webTableBorderEdge {
	if !a.valid {
		return b
	}
	if !b.valid {
		return a
	}
	if a.width != b.width {
		if a.width > b.width {
			return a
		}
		return b
	}
	if pa, pb := webTableBorderPriority(a.style), webTableBorderPriority(b.style); pa != pb {
		if pa > pb {
			return a
		}
		return b
	}
	if a.source >= b.source {
		return a
	}
	return b
}

// webTableResolveCollapse resolves each boundary once. A vertical boundary is
// owned by the cell on its left, a horizontal one by the cell above, so the
// winning edge is painted exactly once. Winners compare width, then style
// priority (hidden > double > solid > dashed > dotted > none), then cell over
// row over table, which is the CSS border-conflict order.
func webTableResolveCollapse(plan *webTablePlan, rows, cols int) {
	if plan == nil || rows < 1 || cols < 1 {
		return
	}
	grid := make([][]*webBlock, rows)
	for r := range grid {
		grid[r] = make([]*webBlock, cols)
	}
	for _, rowIndex := range plan.rowOrder {
		for i := range plan.rows[rowIndex] {
			cell := &plan.rows[rowIndex][i]
			span, rspan := cell.Style.ColSpan, cell.Style.RowSpan
			if span < 1 {
				span = 1
			}
			if rspan < 1 {
				rspan = 1
			}
			for rr := cell.Style.TableRow; rr < cell.Style.TableRow+rspan && rr < rows; rr++ {
				for cc := cell.Style.TableCol; cc < cell.Style.TableCol+span && cc < cols; cc++ {
					grid[rr][cc] = cell
				}
			}
		}
	}
	tableSpec := webTableBorderSpec{}
	if plan.cols != nil {
		tableSpec = plan.cols.table
	}
	for _, rowIndex := range plan.rowOrder {
		if rowIndex < 0 || rowIndex >= rows {
			continue
		}
		rowSpec := webTableBorderSpec{}
		if plan.cols != nil {
			rowSpec = plan.cols.rows[rowIndex]
		}
		for i := range plan.rows[rowIndex] {
			cell := &plan.rows[rowIndex][i]
			r, c := cell.Style.TableRow, cell.Style.TableCol
			if r < 0 || r >= rows || c < 0 || c >= cols {
				continue
			}
			span, rspan := cell.Style.ColSpan, cell.Style.RowSpan
			if span < 1 {
				span = 1
			}
			if rspan < 1 {
				rspan = 1
			}
			own := webTableBorderSpecFromBlock(*cell, 2)
			edges := [4]webTableBorderEdge{own[0], own[1], own[2], own[3]}
			// Left and right boundaries.
			for side := 0; side <= 1; side++ {
				if side == 0 && c > 0 {
					// The cell on the left owns the interior vertical edge.
					edges[side].valid = false
					continue
				}
				if side == 1 && c+span >= cols {
					edges[side] = webTableBorderWinner(edges[side], tableSpec[side])
					edges[side] = webTableBorderWinner(edges[side], rowSpec[side])
					continue
				}
				neighborCol := c - 1
				if side == 1 {
					neighborCol = c + span
				}
				if neighborCol < 0 || neighborCol >= cols {
					edges[side] = webTableBorderWinner(edges[side], tableSpec[side])
				} else if n := grid[r][neighborCol]; n != nil && n != cell {
					other := webTableBorderSpecFromBlock(*n, 2)
					opposite := 0
					if side == 0 {
						opposite = 1
					} else {
						opposite = 0
					}
					edges[side] = webTableBorderWinner(edges[side], other[opposite])
				}
				edges[side] = webTableBorderWinner(edges[side], rowSpec[side])
			}
			// Top and bottom boundaries.
			for side := 2; side <= 3; side++ {
				if side == 2 && r > 0 {
					// The cell above owns the interior horizontal edge.
					edges[side].valid = false
					continue
				}
				if side == 3 && r+rspan >= rows {
					edges[side] = webTableBorderWinner(edges[side], tableSpec[side])
					edges[side] = webTableBorderWinner(edges[side], rowSpec[side])
					continue
				}
				neighborRow := r - 1
				if side == 3 {
					neighborRow = r + rspan
				}
				if neighborRow < 0 || neighborRow >= rows {
					edges[side] = webTableBorderWinner(edges[side], tableSpec[side])
				} else if n := grid[neighborRow][c]; n != nil && n != cell {
					other := webTableBorderSpecFromBlock(*n, 2)
					opposite := 3
					if side == 3 {
						opposite = 2
					}
					edges[side] = webTableBorderWinner(edges[side], other[opposite])
				}
				edges[side] = webTableBorderWinner(edges[side], rowSpec[side])
			}
			cell.CollapseEdges = edges
			cell.HasCollapseEdges = true
			cell.BoxBorder, cell.Style.BoxBorder = false, false
			cell.BorderLeft, cell.BorderRight = false, false
			cell.BorderTop, cell.BorderBottom = false, false
			cell.Style.BorderLeft, cell.Style.BorderRight = false, false
			cell.Style.BorderTop, cell.Style.BorderBottom = false, false
		}
	}
}

// layoutPlaceholder reserves a box for a replaced element the reader cannot
// rasterize. The box carries the element's resolved background and border, so
// the rest of the page wraps around it instead of reading the fallback markup
// as prose.
func (l *webLayouter) layoutPlaceholder(b webBlock, padX, contentW int32) {
	layout, rowH := l.layout, l.rowH
	if layout == nil || rowH <= 0 || contentW <= 0 {
		return
	}
	scale := l.baseSize / 16
	if scale <= 0 {
		scale = 1
	}
	w := contentW
	if b.Style.WidthPct > 0 {
		w = int32(float64(contentW) * b.Style.WidthPct / 100)
	} else if b.Style.Width > 0 {
		w = int32(b.Style.Width * scale)
	}
	if w < 1 {
		w = int32(300 * scale)
	}
	if w > contentW {
		w = contentW
	}
	h := int32(150 * scale)
	if b.Style.Height > 0 {
		h = int32(b.Style.Height * scale)
	}
	if h < rowH {
		h = rowH
	}
	x := padX
	switch b.Align {
	case 1:
		x += (contentW - w) / 2
	case 2:
		x += contentW - w
	}
	if x < padX {
		x = padX
	}
	y := l.baseY + int32(len(layout.Rows))*rowH
	if !b.Style.Invisible {
		if b.HasBg {
			layout.Rects = append(layout.Rects, webRect{Rect: sdl.Rect{X: x, Y: y, W: w, H: h}, Color: b.Background, Z: b.ZIndex})
		}
		if b.BoxBorder || b.BorderLeft || b.BorderRight || b.BorderTop || b.BorderBottom {
			color := webCurrentColor(b.Style, l.doc)
			if b.HasBorderColor {
				color = b.BorderColor
			}
			thickness := int32(b.BorderWidth)
			if thickness <= 0 {
				thickness = 1
			}
			layout.Rects = append(layout.Rects, webRect{
				Rect: sdl.Rect{X: x, Y: y, W: w, H: h}, Color: color, Stroke: true,
				Thickness: thickness, Z: b.ZIndex, BorderStyle: b.BorderStyle, IsBorder: true,
			})
		}
	}
	slots := (h + rowH - 1) / rowH
	if slots < 1 {
		slots = 1
	}
	for i := int32(0); i < slots && len(layout.Rows) < webMaxRows; i++ {
		layout.Rows = append(layout.Rows, webRow{Y: y + i*rowH})
	}
}
