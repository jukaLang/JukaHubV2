package main

import (
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestZZCNNProbe(t *testing.T) {
	pw, ph := 1280, 1600
	if os.Getenv("ZZ_W") == "1000" {
		pw, ph = 1000, 1600
	}
	if v := os.Getenv("ZZ_H"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			ph = n
		}
	}
	legibleTestInitFonts(t)
	headlessSDL.once.Do(func() { headlessSDL.err = sdl.Init(sdl.INIT_VIDEO) })
	if headlessSDL.err != nil {
		t.Fatal(headlessSDL.err)
	}
	surface, err := sdl.CreateRGBSurface(0, int32(pw), int32(ph), 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Fatal(err)
	}
	oldZoom, oldStrip := browserZoomIndex, browserCookieStripReserved
	browserZoomIndex, browserCookieStripReserved = browserZoomDefault, 0
	defer func() {
		browserZoomIndex, browserCookieStripReserved = oldZoom, oldStrip
		renderer.Destroy()
		surface.Free()
	}()
	sh := ph
	if v := os.Getenv("ZZ_SH"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			sh = n
		}
	}
	oldSW, oldSH := screenWidth, screenHeight
	screenWidth, screenHeight = int32(pw), int32(sh)
	defer func() { screenWidth, screenHeight = oldSW, oldSH }()
	h := &headlessBrowser{
		t: t, renderer: renderer, surface: surface, config: &Config{},
		elem:  Element{Font: "body", Width: StringOrInt(strconv.Itoa(pw)), Height: StringOrInt(strconv.Itoa(ph))},
		width: int32(pw),
	}
	html, baseURL, sheets := loadBigSiteFixtures(t, "cnn")
	doc := parseWebPageWithLinkedSheets(html, "", baseURL, sheets)
	if os.Getenv("ZZ_NOCLIP") != "" {
		doc.FlexClipRow = map[int]bool{}
	}
	variable := "zz_cnn"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	layout := browserPageLayout(h.config, h.elem)
	if layout == nil || len(layout.Rows) == 0 {
		t.Fatal("browserPageLayout returned no rows")
	}
	h.paintPage(doc, layout, 0)
	for g := range doc.FlexClipRow {
		count, wrap, dir, firstTxt, images := 0, false, 0, "", 0
		var boxes []int
		for i := range doc.Blocks {
			b := &doc.Blocks[i]
			member := b.FlexGroup == g
			for _, tr := range b.FlexTrail {
				if tr.group == g {
					member = true
					break
				}
			}
			if !member {
				continue
			}
			count++
			if b.FlexWrap {
				wrap = true
			}
			dir = b.FlexDir
			if webBlockHasMedia(b) {
				images++
			}
			if firstTxt == "" {
				for _, r := range b.Runs {
					if t := strings.TrimSpace(r.Text); t != "" {
						firstTxt = t
						break
					}
				}
			}
			if len(boxes) < 6 && len(b.Boxes) > 0 {
				boxes = append(boxes, b.Boxes[len(b.Boxes)-1])
			}
		}
		t.Logf("CLIPROW g=%d count=%d wrap=%v dir=%d media=%d first=%.30q boxes=%v", g, count, wrap, dir, images, firstTxt, boxes)
	}
	t.Logf("CLIPMAP n=%d", len(doc.FlexClipRow))
	if v := os.Getenv("ZZ_ROW"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil && n > 0 {
			h.paintPage(doc, layout, n)
		}
	}
	t.Logf("blocks=%d rows=%d images=%d rects=%d bgs=%d floats=%d stickies=%d", len(doc.Blocks), len(layout.Rows), len(layout.Images), len(layout.Rects), len(layout.Backgrounds), len(layout.Floats), len(layout.Stickies))
	for i := 0; i < len(doc.Blocks) && i < 30; i++ {
		b := &doc.Blocks[i]
		ttxt := ""
		for _, r := range b.Runs {
			if s := strings.TrimSpace(r.Text); s != "" {
				ttxt += s + " "
			}
		}
		if len(ttxt) > 60 {
			ttxt = ttxt[:60]
		}
		t.Logf("BLK %d txt=%q fg=%d fi=%d dir=%d wrap=%v grow=%.1f shrink=%.1f basis=%.0f w=%.0f w%%=%.0f gc=%d/%d/%d gr=%d/%d/%d disp=%d boxes=%v pos=%d layer=%d", i, ttxt, b.FlexGroup, b.FlexItem, b.FlexDir, b.FlexWrap, b.FlexGrow, b.FlexShrink, b.FlexBasis, b.Style.Width, b.Style.WidthPct, b.Style.GridColumnStart, b.Style.GridColumnEnd, b.Style.GridColumnSpan, b.Style.GridRowStart, b.Style.GridRowEnd, b.Style.GridRowSpan, b.Style.Display, b.Boxes, b.Style.Position, b.Layer)
	}
	for _, bi := range []int{5, 13, 20, 25} {
		if bi >= len(doc.Blocks) || len(doc.Blocks[bi].Runs) == 0 {
			continue
		}
		b := &doc.Blocks[bi]
		t.Logf("TRAIL blk=%d txt=%q", bi, strings.TrimSpace(b.Runs[0].Text))
		for j, m := range b.FlexTrail {
			t.Logf("  TR %d g=%d item=%d dir=%d wrap=%v gap=%.1f/%.1f grow=%.1f shrink=%.1f basis=%.1f w=%.0f w%%=%.0f scrollX=%v scrollWrap=%v", j, m.group, m.item, m.dir, m.wrap, m.gapX, m.gapY, m.grow, m.shrink, m.basis, m.width, m.widthPct, doc.FlexScrollX[m.group], doc.FlexScrollWrap[m.group])
		}
		for _, id := range b.Boxes {
			if id >= 18 && id <= 47 {
				info := doc.Boxes[id]
				st := info.style
				t.Logf("  BX %d disp=%d w=%.0f w%%=%.0f maxw=%.0f minw=%.0f basis=%.0f grow=%.1f shrink=%.1f ind=%.0f indR=%.0f padL=%.0f padR=%.0f scroll=%v geom=%+v", id, st.Display, st.Width, st.WidthPct, st.MaxWidth, st.MinWidth, st.FlexBasis, st.FlexGrow, st.FlexShrink, st.Indent, st.IndentRight, st.PadLeft, st.PadRight, st.ScrollX, func() webBoxGeom { g, _ := layout.boxGeom[id]; return g }())
			}
		}
	}
	for id := 26; id <= 47; id++ {
		if info, ok := doc.Boxes[id]; ok {
			st := info.style
			g, _ := layout.boxGeom[id]
			t.Logf("ALLBX %d gcols=%d gc=%d/%d/%d gr=%d/%d/%d specs=%v weights=%v bases=%v gdisp=%d w=%.0f", id, st.GridCols, st.GridColumnStart, st.GridColumnEnd, st.GridColumnSpan, st.GridRowStart, st.GridRowEnd, st.GridRowSpan, st.GridTrackSpecs, st.GridWeights, st.GridBases, st.Display, st.Width)
			t.Logf("ALLBX %d disp=%d w=%.0f w%%=%.0f maxw=%.0f minw=%.0f h=%.0f maxh=%.0f minh=%.0f ratio=%.2f flexb=%.0f grow=%.1f shrink=%.1f ind=%.0f indR=%.0f padL=%.0f padR=%.0f geom=%+v", id, st.Display, st.Width, st.WidthPct, st.MaxWidth, st.MinWidth, st.Height, st.MaxHeight, st.MinHeight, st.AspectRatio, st.FlexBasis, st.FlexGrow, st.FlexShrink, st.Indent, st.IndentRight, st.PadLeft, st.PadRight, g)
		}
	}
	for i, bg := range layout.Backgrounds {
		if i < 25 {
			t.Logf("BG %d id=%d rect=%+v", i, bg.BoxID, bg.Rect)
		}
	}
	for i, r := range layout.Rects {
		if i < 15 {
			t.Logf("RECT %d box=%d rect=%+v", i, r.BoxID, r.Rect)
		}
	}
	for i, f := range layout.Floats {
		if i < 16 {
			t.Logf("FLT %d xy=%d,%d wh=%d,%d root=%d z=%d rows=%d imgs=%d bgs=%d", i, f.X, f.Y, f.W, f.H, f.Root, f.Z, len(f.Rows), len(f.Images), len(f.Backgrounds))
		}
	}
	for i, f := range layout.Stickies {
		t.Logf("STK %d xy=%d,%d wh=%d,%d root=%d z=%d rows=%d", i, f.X, f.Y, f.W, f.H, f.Root, f.Z, len(f.Rows))
	}
	for i, row := range layout.Rows {
		if i > 45 {
			break
		}
		for _, run := range row.Runs {
			if run.Font != nil && len(run.Text) > 0 {
				t.Logf("ROW %d y=%d x=%d text=%q", i, row.Y, run.X, run.Text)
				break
			}
		}
	}
	if v := os.Getenv("ZZ_SCAN"); v != "" {
		var n int
		if _, err := fmt.Sscanf(v, "%d", &n); err == nil {
			for ri := n; ri < n+45 && ri < len(layout.Rows); ri++ {
				for _, run := range layout.Rows[ri].Runs {
					if len(run.Text) > 0 {
						t.Logf("SCAN row=%d y=%d x=%d clip=%v %+v text=%q", ri, layout.Rows[ri].Y, run.X, run.HasClip, run.Clip, run.Text)
						break
					}
				}
			}
		}
	}
	for i, im := range layout.Images {
		if i < 30 {
			t.Logf("IMG %d rect=%+v inv=%v key=%.70s", i, im.Rect, im.Invisible, im.Key)
		}
	}
	for i, bg := range layout.Backgrounds {
		if bg.Rect.H > 80 || bg.Rect.W > 500 {
			t.Logf("BIGBG %d id=%d rect=%+v img=%v z=%d", i, bg.BoxID, bg.Rect, bg.Image != "", bg.Z)
		}
	}
	for i, r := range layout.Rects {
		if r.Rect.H > 80 || r.Rect.W > 500 {
			t.Logf("BIGRECT %d box=%d rect=%+v fill=%v stroke=%v", i, r.BoxID, r.Rect, r.BackgroundFill, r.Stroke)
		}
	}
	{
		// Report vertical bands in the first 1900 px with no text, image,
		// background or rect at all: a true blank gap.
		const band = 10
		covered := make([]bool, 190)
		mark := func(y, h int32) {
			for yy := int(y) / band; yy <= int(y+h-1)/band; yy++ {
				if yy >= 0 && yy < len(covered) {
					covered[yy] = true
				}
			}
		}
		for _, row := range layout.Rows {
			if len(row.Runs) > 0 {
				mark(row.Y, layout.RowH)
			}
		}
		for _, im := range layout.Images {
			if !im.Invisible {
				mark(im.Rect.Y, im.Rect.H)
			}
		}
		for _, bg := range layout.Backgrounds {
			mark(bg.Rect.Y, bg.Rect.H)
		}
		for _, r := range layout.Rects {
			mark(r.Rect.Y, r.Rect.H)
		}
		for _, f := range layout.Floats {
			mark(f.Y, f.H)
		}
		start := -1
		for y := 0; y <= len(covered); y++ {
			empty := y < len(covered) && !covered[y]
			if empty && start < 0 {
				start = y
			}
			if !empty && start >= 0 {
				if y-start >= 3 {
					t.Logf("GAP y=%d..%d (%d px) empty", start*band, y*band, (y-start)*band)
				}
				start = -1
			}
		}
		for i, row := range layout.Rows {
			if i > 120 || row.Y > 1900 {
				break
			}
			txt := ""
			for _, r := range row.Runs {
				if strings.TrimSpace(r.Text) != "" {
					txt += strings.TrimSpace(r.Text) + " "
					break
				}
			}
			t.Logf("TROW %d y=%d h=%d %q", i, row.Y, layout.RowH, txt)
		}
	}
	if w := os.Getenv("ZZ_WORD"); w != "" {
		lw := strings.ToLower(w)
		for bi := range doc.Blocks {
			b := &doc.Blocks[bi]
			text := ""
			for _, r := range b.Runs {
				text += r.Text + " "
			}
			if strings.Contains(strings.ToLower(text), lw) {
				t.Logf("BLKWORD %d text=%q disp=%d ind=%.0f indR=%.0f padL=%.0f padR=%.0f ovx=%d ovy=%d contain=%v", bi, text, b.Style.Display, b.Style.Indent, b.Style.IndentRight, b.Style.PadLeft, b.Style.PadRight, b.Style.OverflowX, b.Style.OverflowY, b.Style.ContainPaint)
				for _, id := range b.Boxes {
					info, ok := doc.Boxes[id]
					if !ok {
						continue
					}
					st := info.style
					g, _ := layout.boxGeom[id]
					t.Logf("BLKBOX id=%d g=%+v ovx=%d ovy=%d contain=%v disp=%d pos=%d ind=%.0f indR=%.0f padL=%.0f padR=%.0f w=%.0f w%%=%.0f h=%.0f mh=%.0f anchor=%v visual=%v", id, g, st.OverflowX, st.OverflowY, st.ContainPaint, st.Display, st.Position, st.Indent, st.IndentRight, st.PadLeft, st.PadRight, st.Width, st.WidthPct, st.Height, st.MaxHeight, info.anchor, info.visual)
				}
			}
		}
		for ri, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.Contains(strings.ToLower(run.Text), lw) {
					t.Logf("ROWWORD row=%d y=%d x=%d text=%q", ri, row.Y, run.X, run.Text)
				}
			}
		}
	}
	for i, hit := range layout.Links {
		if i > 20 {
			break
		}
		t.Logf("HIT %d row=%d box=%+v text=%q href=%q", i, hit.Row, hit.Box, hit.Text, hit.Href)
	}
	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer conv.Free()
	w, hgt, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, w, hgt))
	for y := 0; y < hgt; y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+w*4], src[y*pitch:y*pitch+w*4])
	}
	path := filepath.Join(headlessRenderDir, "zz_cnn_"+strconv.Itoa(pw)+".png")
	if err := os.MkdirAll(headlessRenderDir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
	f.Close()
	t.Logf("wrote %s", path)
}
