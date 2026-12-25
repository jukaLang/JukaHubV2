package main

import (
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// Logical border colours and styles map onto the physical edges on this
// left-to-right page, and each edge is painted with its own colour and style.
func TestBrowserHeadlessLogicalAndPerSideBorders(t *testing.T) {
	h := newHeadlessBrowser(t)
	logical := `<style>
		body{margin:0;font-size:18px}
		.box{width:260px;height:36px;margin:10px 0;padding:6px;background:#fff}
		.logical{border-top-width:4px;border-bottom-width:4px;border-inline-start-width:6px;border-inline-end-width:6px;
			border-top-style:solid;border-bottom-style:solid;border-inline-start-style:solid;border-inline-end-style:solid;
			border-top-color:#cc3333;border-bottom-color:#cc3333;
			border-inline-start-color:#3366cc;border-inline-end-color:#33cc33}
	</style>
	<div class="box logical">Logical edges</div>`
	_, layout := h.load("ig-logical-borders", logical)
	red := sdl.Color{R: 0xcc, G: 0x33, B: 0x33, A: 255}
	blue := sdl.Color{R: 0x33, G: 0x66, B: 0xcc, A: 255}
	green := sdl.Color{R: 0x33, G: 0xcc, B: 0x33, A: 255}
	var edges []webRect
	for _, r := range layout.Rects {
		if r.IsBorder {
			edges = append(edges, r)
		}
	}
	if len(edges) != 4 {
		t.Fatalf("logical border edges = %d, want 4: %+v", len(edges), edges)
	}
	var leftMost, rightMost, topMost, bottomMost *webRect
	for i := range edges {
		e := &edges[i]
		vertical := e.Rect.H > e.Rect.W
		horizontal := e.Rect.W > e.Rect.H
		if vertical && (leftMost == nil || e.Rect.X < leftMost.Rect.X) {
			leftMost = e
		}
		if vertical && (rightMost == nil || e.Rect.X > rightMost.Rect.X) {
			rightMost = e
		}
		if horizontal && (topMost == nil || e.Rect.Y < topMost.Rect.Y) {
			topMost = e
		}
		if horizontal && (bottomMost == nil || e.Rect.Y > bottomMost.Rect.Y) {
			bottomMost = e
		}
	}
	if leftMost == nil || rightMost == nil || topMost == nil || bottomMost == nil {
		t.Fatalf("logical border edges do not have two vertical and two horizontal sides: %+v", edges)
	}
	if leftMost.Color != blue {
		t.Errorf("border-inline-start edge colour = %+v, want %+v", leftMost.Color, blue)
	}
	if rightMost.Color != green {
		t.Errorf("border-inline-end edge colour = %+v, want %+v", rightMost.Color, green)
	}
	if topMost.Color != red || bottomMost.Color != red {
		t.Errorf("block start/end edge colours = %+v / %+v, want %+v", topMost.Color, bottomMost.Color, red)
	}

	sideStyles := `<style>
		body{margin:0;font-size:18px}
		.box{width:260px;height:36px;margin:10px 0;padding:6px;background:#fff}
		.none{border-top:4px solid #cc3333;border-left:4px solid #cc3333;
			border-top-style:none;border-left-style:dashed}
	</style>
	<div class="box none">Side styles</div>`
	_, layout = h.load("ig-side-styles", sideStyles)
	edges = edges[:0]
	for _, r := range layout.Rects {
		if r.IsBorder {
			edges = append(edges, r)
		}
	}
	if len(edges) != 1 {
		t.Fatalf("border edges after border-top-style:none = %d, want 1 (the dashed left edge): %+v", len(edges), edges)
	}
	if edges[0].BorderStyle != webBorderDashed || edges[0].Color != red {
		t.Errorf("left edge style/colour = %d/%+v, want dashed/%+v", edges[0].BorderStyle, edges[0].Color, red)
	}
	if edges[0].Rect.H < 30 || edges[0].Rect.W > 12 {
		t.Errorf("remaining edge is not the left border: %+v", edges[0].Rect)
	}
}

// The Instagram clean sheet hides the mobile tab bar and empty loading bars,
// but not a fixed full-screen player that shares the position utility class.
func TestWebInstagramCleanCSSKeepsFixedPlayers(t *testing.T) {
	address := "https://www.instagram.com/reels/"
	html := `<style>` + webReaderCleanCSS(address) + `
		body{margin:0}
		.player{position:fixed;top:0;left:0;right:0;bottom:0}
		.bar{position:fixed;left:0;right:0;bottom:0;height:40px}
	</style>
	<div class="xixxii4 player">Reel caption text</div>
	<div class="xixxii4"><div class="xixxii4"><div></div></div></div>
		<div class="xixxii4"><div class="xstkc06 x178q6ik"><div class="_abpb bar"><a href="/">Home tab</a></div></div></div>
	<div class="xixxii4 x1355qak"><div role="dialog" aria-label="Watch this reel in the app">Watch this reel</div></div>`
	h := newHeadlessBrowser(t)
	_, layout := h.loadAt("ig-clean-fixed", html, address)
	var words []string
	addRows := func(rows []webRow) {
		for _, row := range rows {
			for _, run := range row.Runs {
				if s := strings.TrimSpace(run.Text); s != "" {
					words = append(words, s)
				}
			}
		}
	}
	addRows(layout.Rows)
	for _, f := range layout.Floats {
		addRows(f.Rows)
	}
	joined := strings.Join(words, " ")
	if !strings.Contains(joined, "Reel") || !strings.Contains(joined, "caption") || !strings.Contains(joined, "text") {
		t.Fatalf("fixed Reels player was hidden by the clean sheet: joined=%q runs=%v", joined, headlessRunTexts(layout))
	}
	for _, hidden := range []string{"Home", "Watch"} {
		if strings.Contains(joined, hidden) {
			t.Errorf("Instagram app chrome %q was not hidden: joined=%q runs=%v", hidden, joined, headlessRunTexts(layout))
		}
	} 
}
