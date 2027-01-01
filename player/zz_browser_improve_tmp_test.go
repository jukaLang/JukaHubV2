package main

import (
	"fmt"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestTmpBrowserWidgets(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0;font-size:16px} progress,meter{width:200px;display:block}</style>
<progress value="50" max="100" style="accent-color:#cc0000"></progress>
<meter min="0" max="100" low="20" high="80" optimum="90" value="50"></meter>
<meter min="0" max="100" low="20" high="80" optimum="90" value="95"></meter>
<meter min="0" max="100" low="20" high="80" optimum="50" value="5"></meter>
<meter min="0" max="100" low="20" high="80" optimum="50" value="95"></meter>
<input type="checkbox" checked style="accent-color:#00aa00">`
	_, layout := h.load("tmp_widgets", html)
	type barInfo struct {
		run  *webRunPos
		rowY int32
	}
	var bars []barInfo
	var checkRun *webRunPos
	seen := map[*webControl]bool{}
	for ri := range layout.Rows {
		row := &layout.Rows[ri]
		for i := range row.Runs {
			run := &row.Runs[i]
			if run.Control != nil && run.Control.IsBar() && run.BoxW > 0 && !seen[run.Control] {
				seen[run.Control] = true
				bars = append(bars, barInfo{run: run, rowY: row.Y})
			}
			if run.Control != nil && run.Control.Kind == "check" && run.Text != "" && checkRun == nil {
				checkRun = run
			}
		}
	}
	if len(bars) != 5 {
		t.Fatalf("bars=%d want 5", len(bars))
	}
	green := sdl.Color{R: 22, G: 163, B: 74, A: 255}
	amber := sdl.Color{R: 217, G: 119, B: 6, A: 255}
	red := sdl.Color{R: 220, G: 38, B: 38, A: 255}
	blue := sdl.Color{R: 59, G: 130, B: 246, A: 255}
	want := []sdl.Color{blue, amber, green, amber, red}
	fracs := []float64{0.5, 0.5, 0.95, 0.05, 0.95}
	for i, b := range bars {
		if got := b.run.Control.BarFillColor(); got != want[i] {
			t.Errorf("bar %d fill=%v want %v", i, got, want[i])
		}
		if f := b.run.Control.BarFraction(); f < fracs[i]-0.01 || f > fracs[i]+0.01 {
			t.Errorf("bar %d frac=%v want %v", i, f, fracs[i])
		}
	}
	if !bars[0].run.HasAccent || bars[0].run.Accent != (sdl.Color{R: 0xcc, A: 255}) {
		t.Errorf("progress accent = %+v has=%v", bars[0].run.Accent, bars[0].run.HasAccent)
	}
	if bars[1].run.HasAccent {
		t.Errorf("meter should have no accent")
	}
	img := h.rasterize("tmp_widgets")
	bg := bars[0]
	x := int32(7) + bg.run.X
	y := bg.rowY + bg.run.VerticalOffset
	h.requireFill(img, sdl.Rect{X: x + 2, Y: y + 2, W: 70, H: bg.run.BoxH - 4}, sdl.Color{R: 0xcc, A: 255}, 0.85, "progress accent fill")
	h.requireFill(img, sdl.Rect{X: x + bg.run.BoxW/2 + 6, Y: y + 2, W: bg.run.BoxW/2 - 16, H: bg.run.BoxH - 4}, sdl.Color{R: 219, G: 226, B: 238, A: 255}, 0.80, "progress track")
	for _, i := range []int{1, 2, 4} {
		bg := bars[i]
		x := int32(7) + bg.run.X
		y := bg.rowY + bg.run.VerticalOffset
		h.requireFill(img, sdl.Rect{X: x + 3, Y: y + 2, W: 60, H: bg.run.BoxH - 4}, want[i], 0.75, fmt.Sprintf("meter %d fill", i))
	}
	if checkRun == nil {
		t.Fatal("no check run")
	}
	if checkRun.Color != (sdl.Color{R: 0, G: 0xaa, B: 0, A: 255}) {
		t.Errorf("checked accent color = %+v", checkRun.Color)
	}
}

func TestTmpBrowserDetailsSummaryAndDialog(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>body{margin:0;font-size:16px}</style>
<details><summary>Toggle words</summary><p>Hidden body text</p></details>
<dialog><p>Closed dialog words</p></dialog>
<dialog open><p>Open dialog words</p></dialog>`
	_, layout := h.load("tmp_details", html)
	if headlessHasTextContaining(layout, "Hidden body text") {
		t.Fatal("closed details body was laid out")
	}
	if headlessHasTextContaining(layout, "Closed dialog words") {
		t.Fatal("closed dialog was laid out")
	}
	if !headlessHasTextContaining(layout, "Open dialog words") {
		t.Fatal("open dialog was not laid out")
	}
	var detailsCtrl *webControl
	for ri := range layout.Rows {
		for i := range layout.Rows[ri].Runs {
			run := &layout.Rows[ri].Runs[i]
			if run.Control != nil && run.Control.Kind == "details" && detailsCtrl == nil {
				detailsCtrl = run.Control
			}
		}
	}
	if detailsCtrl == nil {
		t.Fatal("no details control")
	}
	var summaryRuns []*webRunPos
	for ri := range layout.Rows {
		for i := range layout.Rows[ri].Runs {
			run := &layout.Rows[ri].Runs[i]
			if strings.Contains(run.Text, "Toggle words") {
				summaryRuns = append(summaryRuns, run)
			}
		}
	}
	if len(summaryRuns) == 0 {
		t.Fatal("summary words missing")
	}
	for _, r := range summaryRuns {
		if r.TapControl != detailsCtrl {
			t.Errorf("summary run %q tap=%v want details ctrl", r.Text, r.TapControl)
		}
	}
	foundHit := false
	for _, hit := range layout.Links {
		if hit.Control == detailsCtrl && strings.Contains(hit.Text, "Toggle words") {
			foundHit = true
		}
	}
	if !foundHit {
		t.Fatal("no hit with summary words")
	}
	browserActivatePageControl(h.renderer, h.config, h.elem, detailsCtrl)
	layout2 := browserPageLayout(h.config, h.elem)
	if layout2 == nil || !headlessHasTextContaining(layout2, "Hidden body text") {
		t.Fatal("open details body missing after toggle")
	}
	browserActivatePageControl(h.renderer, h.config, h.elem, detailsCtrl)
	layout3 := browserPageLayout(h.config, h.elem)
	if layout3 == nil || headlessHasTextContaining(layout3, "Hidden body text") {
		t.Fatal("details body did not close on second toggle")
	}
}
