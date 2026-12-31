package main

// webpage_columns_test.go — CSS multi-column layout.
//
// Chrome flows a `column-count: 2` container's children into two balanced
// columns: the second column starts one column plus one gap to the right of
// the first, every column begins at the container's top, and the band is about
// half as tall as the same blocks laid out in one column. `column-width` alone
// asks for as many columns of that width as the container holds, and a
// container the reader cannot balance (one block) keeps the ordinary flow.
//
// The fixtures read that geometry from the reader's own layout: text runs carry
// their own X per column, so two runs at the same X are in one column and two
// at different X are in two.
//
// The rest of the surface is covered the same way: column-rule paints a
// divider in each gutter between two columns (and nowhere else), and
// column-span: all breaks a child across the container so the siblings around
// it form two separate balanced bands.

import (
	"image/color"
	"math"
	"strings"
	"testing"
)

const columnsHTML = `<style>
	body{margin:0;font-size:16px}
	.mc{column-count:2;column-gap:20px}
	.mc p{margin:0;height:40px}
</style>
<div class="mc"><p>alpha</p><p>bravo</p><p>charlie</p><p>delta</p></div>
<p>end</p>`

// columnsPage returns columnsHTML with its container rule replaced.
func columnsPage(rule string) string {
	return strings.Replace(columnsHTML, "column-count:2;column-gap:20px", rule, 1)
}

type columnPoint struct{ X, Y int32 }

// columnCount counts the distinct starting X values, i.e. the columns the
// blocks were placed in.
func columnCount(points []columnPoint) int {
	var xs []int32
	for _, p := range points {
		found := false
		for _, x := range xs {
			if x == p.X {
				found = true
				break
			}
		}
		if !found {
			xs = append(xs, p.X)
		}
	}
	return len(xs)
}

func TestWebMultiColumnCountTwo(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("columns-count-2", columnsHTML)

	alpha := h.textRect(layout, "alpha")
	bravo := h.textRect(layout, "bravo")
	charlie := h.textRect(layout, "charlie")
	delta := h.textRect(layout, "delta")

	// Two blocks per column: the first pair shares a column, the second pair
	// the next one, and the second column is to the right of the first.
	if alpha.X != bravo.X {
		t.Fatalf("alpha and bravo should share the first column: X %d vs %d", alpha.X, bravo.X)
	}
	if charlie.X != delta.X {
		t.Fatalf("charlie and delta should share the second column: X %d vs %d", charlie.X, delta.X)
	}
	if charlie.X <= alpha.X {
		t.Fatalf("second column (X %d) should start right of the first (X %d)", charlie.X, alpha.X)
	}
	// Both columns begin at the container's top, and the first column's
	// second block sits below its first.
	if alpha.Y != charlie.Y {
		t.Fatalf("columns do not start level: alpha Y %d, charlie Y %d", alpha.Y, charlie.Y)
	}
	if bravo.Y <= alpha.Y {
		t.Fatalf("bravo should be below alpha in column one: %d vs %d", bravo.Y, alpha.Y)
	}

	// The second column starts one column plus the 20px gap after the first:
	// ((contentW - gap) / 2) + gap. The page's content box is the browser
	// width less its 7px gutters and the 6px inset on each side, which is also
	// where the first column's text starts.
	scale := h.cssScale()
	contentW := float64(h.pageBounds().W) - 12*scale
	gap := 20 * scale
	wantOffset := (contentW-gap)/2 + gap
	gotOffset := float64(charlie.X - alpha.X)
	if diff := gotOffset - wantOffset; diff < -4 || diff > 4 {
		t.Fatalf("column offset = %.1f layout px, want %.1f (one %.1f column + %.0f gap)",
			gotOffset, wantOffset, (contentW-gap)/2, gap)
	}

	// The band is about half as tall as one column of the same blocks, so the
	// text after the container follows the shorter band.
	_, one := h.load("columns-count-1", columnsPage("column-count:1;column-gap:20px"))
	alphaOne := h.textRect(one, "alpha")
	endOne := h.textRect(one, "end").Y - alphaOne.Y
	endTwo := h.textRect(layout, "end").Y - alpha.Y
	if endTwo <= 0 {
		t.Fatalf("the text after the columns vanished (band height %d)", endTwo)
	}
	if endTwo*4 > endOne*3 {
		t.Fatalf("two columns took %d layout px and one column %d: the band was not balanced", endTwo, endOne)
	}
}

func TestWebMultiColumnShorthand(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("columns-shorthand", columnsPage("columns:2"))

	alpha := h.textRect(layout, "alpha")
	bravo := h.textRect(layout, "bravo")
	charlie := h.textRect(layout, "charlie")
	delta := h.textRect(layout, "delta")
	points := []columnPoint{
		{alpha.X, alpha.Y}, {bravo.X, bravo.Y}, {charlie.X, charlie.Y}, {delta.X, delta.Y},
	}
	if n := columnCount(points); n != 2 {
		t.Fatalf("`columns: 2` made %d columns (%v), want 2", n, points)
	}
	if alpha.Y != charlie.Y {
		t.Fatalf("`columns: 2` columns do not start level: %d vs %d", alpha.Y, charlie.Y)
	}
}

func TestWebMultiColumnWidth(t *testing.T) {
	h := newHeadlessBrowser(t)
	// A 150px column in a ~974px band asks for several narrow columns.
	html := `<style>
		body{margin:0;font-size:16px}
		.mc{column-width:150px;column-gap:20px}
		.mc p{margin:0;height:30px}
	</style>
	<div class="mc"><p>alpha</p><p>bravo</p><p>charlie</p><p>delta</p><p>echo</p><p>foxtrot</p></div>
	<p>end</p>`
	_, layout := h.load("columns-width", html)
	var points []columnPoint
	for _, word := range []string{"alpha", "bravo", "charlie", "delta", "echo", "foxtrot"} {
		r := h.textRect(layout, word)
		points = append(points, columnPoint{r.X, r.Y})
	}
	if n := columnCount(points); n < 3 {
		t.Fatalf("column-width:150px made %d columns (%v), want at least 3", n, points)
	}
	// Columns stay inside the page and every one of them starts level with
	// the first: the top of a column is the top of its first block.
	last := points[len(points)-1]
	if last.X >= h.width-14 {
		t.Fatalf("the last column starts at %d, past the page's right edge %d", last.X, h.width-14)
	}
	firstY := map[int32]int32{}
	for _, p := range points {
		if y, ok := firstY[p.X]; !ok || p.Y < y {
			firstY[p.X] = p.Y
		}
	}
	for x, y := range firstY {
		if y != points[0].Y {
			t.Fatalf("the column at X %d starts at Y %d, not level with the first at %d", x, y, points[0].Y)
		}
	}
}

// TestWebMultiColumnWidthOutOfRangeKeepsFlow covers column-width values that
// resolve to fewer than one track: a width wider than the whole measure (as
// on Wikipedia's desktop Vector styles on a wide screen) and a width too small
// to round to a layout pixel. Both keep the ordinary flow instead of dividing
// by zero.
func TestWebMultiColumnWidthOutOfRangeKeepsFlow(t *testing.T) {
	for _, tc := range []struct {
		name string
		rule string
	}{
		{"wider-than-measure", "column-width:5000px;column-gap:20px"},
		{"sub-pixel", "column-width:0.01px;column-gap:20px"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			_, layout := h.load("columns-width-"+tc.name, columnsPage(tc.rule))
			alpha := h.textRect(layout, "alpha")
			bravo := h.textRect(layout, "bravo")
			end := h.textRect(layout, "end")
			if alpha.X != bravo.X {
				t.Fatalf("\"%s\" split its blocks into columns: alpha X %d, bravo X %d", tc.rule, alpha.X, bravo.X)
			}
			if bravo.Y <= alpha.Y {
				t.Fatalf("\"%s\" stacked the blocks wrong: alpha Y %d, bravo Y %d", tc.rule, alpha.Y, bravo.Y)
			}
			if end.Y <= bravo.Y {
				t.Fatalf("the block after the flat container did not follow it: bravo Y %d, end Y %d", bravo.Y, end.Y)
			}
		})
	}
}

func TestWebMultiColumnGap(t *testing.T) {
	h := newHeadlessBrowser(t)
	offset := func(gap string) int32 {
		_, layout := h.load("columns-gap-"+gap, columnsPage("column-count:2;column-gap:"+gap))
		return h.textRect(layout, "charlie").X - h.textRect(layout, "alpha").X
	}
	small, large := offset("4px"), offset("60px")
	diff := int64(large - small)
	// A wider gap both moves the second column right and narrows the two
	// columns it is between, so the second start moves by half the gap
	// difference — the same arithmetic Chrome's column filling does.
	want := int64(h.cssPx(56)) / 2
	if diff < want-4 || diff > want+4 {
		t.Fatalf("a 60px gap started the second column %d layout px further right than a 4px gap, want about %d",
			diff, want)
	}
}

func TestWebMultiColumnSingleChildKeepsFlow(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
		body{margin:0;font-size:16px}
		.mc{column-count:2}
		.mc p{margin:0;height:40px}
	</style>
	<div class="mc"><p>alpha</p></div>
	<p>end</p>`
	_, layout := h.load("columns-single", html)
	alpha := h.textRect(layout, "alpha")
	end := h.textRect(layout, "end")
	if end.Y <= alpha.Y {
		t.Fatalf("the block after a one-child column container did not follow it: alpha Y %d, end Y %d", alpha.Y, end.Y)
	}
	if alpha.X != end.X {
		t.Fatalf("a one-child column container moved its block: alpha X %d, end X %d", alpha.X, end.X)
	}
}

// rectsOfColor returns the layout rects painted exactly in c: a column rule is
// a plain filled rect in its parsed colour, so the colour identifies it.
func rectsOfColor(layout *webLayout, c color.NRGBA) []webRect {
	var out []webRect
	for _, r := range layout.Rects {
		if r.Color.R == c.R && r.Color.G == c.G && r.Color.B == c.B && r.Color.A == c.A {
			out = append(out, r)
		}
	}
	return out
}

const columnRuleHTML = `<style>
	body{margin:0;font-size:16px}
	.mc{column-count:2;column-gap:40px;column-rule:3px solid #cc0000}
	.mc p{margin:0;height:40px}
</style>
<div class="mc"><p>alpha</p><p>bravo</p><p>charlie</p><p>delta</p></div>
<p>end</p>`

// TestWebMultiColumnRule proves the gutter divider Chrome draws for
// column-rule: one line, centred in the gap between the two columns, at the
// declared width and colour, spanning the band, and nothing at the band's
// outer edges.
func TestWebMultiColumnRule(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("columns-rule", columnRuleHTML)

	rule := rectsOfColor(layout, color.NRGBA{R: 0xcc, G: 0x00, B: 0x00, A: 255})
	if len(rule) != 1 {
		t.Fatalf("column-rule painted %d red rects, want exactly 1 (one gutter): %+v", len(rule), rule)
	}
	line := rule[0]

	// The rule takes the declared 3px (3 × the 1.5× reader scale, rounded).
	scale := h.cssScale()
	if want := int32(math.Round(3 * scale)); line.Rect.W != want {
		t.Fatalf("rule width = %d layout px, want %d (3 CSS px)", line.Rect.W, want)
	}

	// It is centred in the gutter: the gap starts one column after the first
	// column's text and is 40 CSS px wide.
	alpha := h.textRect(layout, "alpha")
	charlie := h.textRect(layout, "charlie")
	gap := int32(math.Round(40 * scale))
	colW := charlie.X - alpha.X - gap
	wantCentre := alpha.X + colW + gap/2
	gotCentre := line.Rect.X + line.Rect.W/2
	if diff := gotCentre - wantCentre; diff < -2 || diff > 2 {
		t.Fatalf("rule centre = %d, want %d (gutter runs %d..%d)", gotCentre, wantCentre, alpha.X+colW, alpha.X+colW+gap)
	}

	// It spans the band: from the columns' top to about where the text after
	// the container begins, and at least the two rows of blocks.
	end := h.textRect(layout, "end")
	if line.Rect.Y != alpha.Y {
		t.Fatalf("rule top = %d, want the band top %d", line.Rect.Y, alpha.Y)
	}
	if line.Rect.H < 2*h.cssPx(40) {
		t.Fatalf("rule height = %d, shorter than the two 40px blocks it divides", line.Rect.H)
	}
	if line.Rect.Y+line.Rect.H > end.Y+h.cssPx(8) {
		t.Fatalf("rule bottom = %d, past the text after the columns at %d", line.Rect.Y+line.Rect.H, end.Y)
	}
}

// TestWebMultiColumnRuleSuppressed covers the two cases Chrome draws nothing:
// a container that resolves to a single column, and column-rule-style: none.
func TestWebMultiColumnRuleSuppressed(t *testing.T) {
	for _, tc := range []struct {
		name string
		html string
	}{
		{"single-column", columnsPage("column-count:1;column-gap:40px;column-rule:3px solid #cc0000")},
		{"style-none", columnsPage("column-count:2;column-gap:40px;column-rule:3px solid #cc0000;column-rule-style:none")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHeadlessBrowser(t)
			_, layout := h.load("columns-rule-"+tc.name, tc.html)
			if rule := rectsOfColor(layout, color.NRGBA{R: 0xcc, G: 0x00, B: 0x00, A: 255}); len(rule) != 0 {
				t.Fatalf("%s: column-rule painted %d rects, want none: %+v", tc.name, len(rule), rule)
			}
		})
	}
}

// TestWebMultiColumnRuleLonghands proves the longhands are parsed on their own
// (width, dashed style and colour, with no shorthand) and that a dashed rule
// is broken into its dashes by the border painter rather than drawn solid.
func TestWebMultiColumnRuleLonghands(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := columnsPage("column-count:2;column-gap:40px;column-rule-width:6px;column-rule-style:dashed;column-rule-color:#00aa00")
	_, layout := h.load("columns-rule-longhands", html)

	green := rectsOfColor(layout, color.NRGBA{R: 0x00, G: 0xaa, B: 0x00, A: 255})
	if len(green) < 2 {
		t.Fatalf("dashed column-rule painted %d dashes, want several: %+v", len(green), green)
	}
	alpha := h.textRect(layout, "alpha")
	charlie := h.textRect(layout, "charlie")
	gap := int32(math.Round(40 * h.cssScale()))
	colW := charlie.X - alpha.X - gap
	wantCentre := alpha.X + colW + gap/2
	for _, dash := range green {
		if dash.Rect.W != int32(math.Round(6*h.cssScale())) {
			t.Fatalf("dash width = %d layout px, want 6 CSS px", dash.Rect.W)
		}
		if centre := dash.Rect.X + dash.Rect.W/2; centre < wantCentre-2 || centre > wantCentre+2 {
			t.Fatalf("dash centre = %d, want the gutter centre %d", centre, wantCentre)
		}
	}
}

const columnSpanHTML = `<style>
	body{margin:0;font-size:16px}
	.mc{column-count:2;column-gap:20px}
	.mc p{margin:0;height:40px}
	.mc .wide{background:#eeeeff;height:40px}
</style>
<div class="mc">
	<p>alpha</p><p>bravo</p><p>charlie</p><p>delta</p>
	<p class="wide" style="column-span:all">spanning</p>
	<p>echo</p><p>foxtrot</p><p>golf</p><p>hotel</p>
</div>
<p>end</p>`

// TestWebMultiColumnSpanAll proves a column-span: all child leaves the column
// flow: it takes the container's full measure at the band's foot, and the
// siblings after it are columnized again into a second band with the same
// column and gap arithmetic.
func TestWebMultiColumnSpanAll(t *testing.T) {
	h := newHeadlessBrowser(t)
	_, layout := h.load("columns-span-all", columnSpanHTML)

	alpha := h.textRect(layout, "alpha")
	bravo := h.textRect(layout, "bravo")
	charlie := h.textRect(layout, "charlie")
	delta := h.textRect(layout, "delta")
	span := h.textRect(layout, "spanning")
	echo := h.textRect(layout, "echo")
	foxtrot := h.textRect(layout, "foxtrot")
	golf := h.textRect(layout, "golf")
	hotel := h.textRect(layout, "hotel")
	end := h.textRect(layout, "end")

	// Band one: two columns, two blocks each.
	if alpha.X != bravo.X {
		t.Fatalf("band one: alpha and bravo should share a column: %d vs %d", alpha.X, bravo.X)
	}
	if charlie.X != delta.X {
		t.Fatalf("band one: charlie and delta should share a column: %d vs %d", charlie.X, delta.X)
	}
	if charlie.X <= alpha.X {
		t.Fatalf("band one is not two columns: X %d vs %d", alpha.X, charlie.X)
	}
	if alpha.Y != charlie.Y {
		t.Fatalf("band one columns do not start level: %d vs %d", alpha.Y, charlie.Y)
	}

	// The spanning child sits between the two bands, at the container's left
	// edge, across the container's whole content width.
	if span.Y <= bravo.Y {
		t.Fatalf("the spanning child (Y %d) did not follow band one (Y %d)", span.Y, bravo.Y)
	}
	if echo.Y <= span.Y {
		t.Fatalf("band two (Y %d) did not start below the spanning child (Y %d)", echo.Y, span.Y)
	}
	if span.X != alpha.X {
		t.Fatalf("the spanning child starts at X %d, not the container's content edge %d", span.X, alpha.X)
	}
	scale := h.cssScale()
	gap := int32(math.Round(20 * scale))
	colW := charlie.X - alpha.X - gap
	contentW := 2*colW + gap
	var widest int32
	for _, bg := range rectsOfColor(layout, color.NRGBA{R: 0xee, G: 0xee, B: 0xff, A: 255}) {
		widest = max(widest, bg.Rect.W)
	}
	if diff := widest - contentW; diff < -4 || diff > 4 {
		t.Fatalf("the spanning child painted %d layout px wide, want the container's content width %d", widest, contentW)
	}

	// Band two is columnized again, with the same tracks as band one.
	if echo.X != alpha.X {
		t.Fatalf("band two did not restart at the container's first column: X %d vs %d", echo.X, alpha.X)
	}
	if golf.X != charlie.X {
		t.Fatalf("band two's second column is at X %d, want band one's %d", golf.X, charlie.X)
	}
	if echo.Y != golf.Y {
		t.Fatalf("band two columns do not start level: %d vs %d", echo.Y, golf.Y)
	}
	if echo.X != foxtrot.X || golf.X != hotel.X {
		t.Fatalf("band two blocks are not paired per column: %d/%d and %d/%d", echo.X, foxtrot.X, golf.X, hotel.X)
	}
	if foxtrot.Y != hotel.Y {
		t.Fatalf("band two is not balanced: foxtrot (col 1, row 2) Y %d, hotel (col 2, row 2) Y %d", foxtrot.Y, hotel.Y)
	}
	if end.Y <= max(foxtrot.Y, hotel.Y) {
		t.Fatalf("the text after the container (Y %d) did not follow band two (Y %d)", end.Y, max(foxtrot.Y, hotel.Y))
	}
}

// TestWebMultiColumnSpanNone proves column-span: none keeps ordinary column
// flow: the same page without a spanning child keeps every block on the two
// column tracks, in reading order.
func TestWebMultiColumnSpanNone(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := strings.Replace(columnSpanHTML, ` style="column-span:all"`, ``, 1)
	html = strings.Replace(html, `.mc .wide{`, `.mc .wide{column-span:none;`, 1)
	_, layout := h.load("columns-span-none", html)

	alpha := h.textRect(layout, "alpha")
	bravo := h.textRect(layout, "bravo")
	charlie := h.textRect(layout, "charlie")
	delta := h.textRect(layout, "delta")
	echo := h.textRect(layout, "echo")
	if alpha.X != bravo.X || bravo.X != charlie.X || charlie.X != delta.X || delta.X != echo.X {
		t.Fatalf("column-span: none split the flow: %d %d %d %d %d", alpha.X, bravo.X, charlie.X, delta.X, echo.X)
	}
	if !(alpha.Y < bravo.Y && bravo.Y < charlie.Y && charlie.Y < delta.Y && delta.Y < echo.Y) {
		t.Fatalf("column-span: none did not keep reading order: %d %d %d %d %d",
			alpha.Y, bravo.Y, charlie.Y, delta.Y, echo.Y)
	}
}
