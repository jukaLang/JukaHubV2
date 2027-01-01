package main

import (
	"encoding/json"
	"fmt"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func TestZZWikiProbe(t *testing.T) {
	htmlPath := os.Getenv("ZZ_HTML")
	if htmlPath == "" {
		t.Skip("ZZ_HTML not set")
	}
	htmlBytes, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatal(err)
	}
	pageURL := os.Getenv("ZZ_URL")
	if pageURL == "" {
		pageURL = "https://www.wikipedia.org/"
	}
	var sheets []webFetchedSheet
	if dir := os.Getenv("ZZ_SHEETS"); dir != "" {
		raw, err := os.ReadFile(dir + "/sheets.json")
		if err != nil {
			t.Fatal(err)
		}
		var manifest bigSiteManifest
		if err := json.Unmarshal(raw, &manifest); err != nil {
			t.Fatal(err)
		}
		for _, ref := range manifest.Sheets {
			css, err := os.ReadFile(dir + "/" + ref.File)
			if err != nil {
				t.Fatal(err)
			}
			sheets = append(sheets, webFetchedSheet{start: ref.Start, css: string(css)})
		}
		if manifest.BaseURL != "" {
			pageURL = manifest.BaseURL
		}
	}

	pw, ph := 1280, 720
	if v := os.Getenv("ZZ_W"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			pw = n
		}
	}
	if v := os.Getenv("ZZ_H"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			ph = n
		}
	}
	sh := ph
	if v := os.Getenv("ZZ_SH"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			sh = n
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
	oldSW, oldSH := screenWidth, screenHeight
	screenWidth, screenHeight = int32(pw), int32(sh)
	defer func() {
		browserZoomIndex, browserCookieStripReserved = oldZoom, oldStrip
		screenWidth, screenHeight = oldSW, oldSH
		renderer.Destroy()
		surface.Free()
	}()
	h := &headlessBrowser{
		t: t, renderer: renderer, surface: surface, config: &Config{},
		elem:  Element{Font: "body", Width: StringOrInt(strconv.Itoa(pw)), Height: StringOrInt(strconv.Itoa(ph))},
		width: int32(pw),
	}
	var doc *webDocument
	if sheets != nil {
		doc = parseWebPageWithLinkedSheets(string(htmlBytes), webReaderCleanCSS(pageURL), pageURL, sheets)
	} else {
		doc = parseWebPage(string(htmlBytes), webReaderCleanCSS(pageURL), pageURL)
	}
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	if os.Getenv("ZZ_FETCH_IMAGES") == "1" {
		fetchWebImages(doc)
		t.Logf("fetched images=%d", len(doc.Images))
		for src := range doc.Images {
			if strings.Contains(src, "sprite") || strings.Contains(src, "logo") || strings.Contains(src, "search") || strings.Contains(src, "arrow") {
				t.Logf("IMGSRC %q bytes=%d", src, len(doc.Images[src]))
			}
		}
		for id, info := range doc.Boxes {
			st := info.style
			if strings.Contains(st.BackgroundImage, "sprite") || strings.Contains(st.BackgroundImage, "logo") || st.BackgroundLayerCount > 0 {
				for i := 0; i < st.BackgroundLayerCount; i++ {
					if strings.Contains(st.BackgroundLayers[i].Image, "sprite") || strings.Contains(st.BackgroundLayers[i].Image, "logo") || st.BackgroundLayers[i].Gradient != nil {
						t.Logf("BOXBG id=%d layer=%d image=%q gradient=%v pos=%q size=%q", id, i, st.BackgroundLayers[i].Image, st.BackgroundLayers[i].Gradient != nil, st.BackgroundLayers[i].Position, st.BackgroundLayers[i].Size)
					}
				}
			}
		}
	}
	if os.Getenv("ZZ_DBG") != "" {
	}
	variable := "zz_wiki_probe"
	h.elem.Variable = variable
	setBrowserDocument(variable, doc)
	t.Cleanup(func() { setBrowserDocument(variable, nil) })
	layout := browserPageLayout(h.config, h.elem)
	if layout == nil || len(layout.Rows) == 0 {
		t.Fatal("no layout rows")
	}
	h.paintPage(doc, layout, 0)
	if v := os.Getenv("ZZ_ROW"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			h.paintPage(doc, layout, n)
		}
	}
	t.Logf("blocks=%d rows=%d images=%d rects=%d bgs=%d floats=%d stickies=%d links=%d rowH=%d",
		len(doc.Blocks), len(layout.Rows), len(layout.Images), len(layout.Rects),
		len(layout.Backgrounds), len(layout.Floats), len(layout.Stickies), len(layout.Links), layout.RowH)
	for i, row := range layout.Rows {
		if i >= 70 {
			break
		}
		for _, run := range row.Runs {
			if run.Font != nil && len(run.Text) > 0 {
				t.Logf("ROW %d y=%d x=%d clip=%v text=%q", i, row.Y, run.X, run.HasClip, run.Text)
				break
			}
		}
	}
	for i, im := range layout.Images {
		if i >= 30 {
			break
		}
		t.Logf("IMG %d rect=%+v", i, im.Rect)
	}
	for i, bg := range layout.Backgrounds {
		if i >= 25 {
			break
		}
		t.Logf("BG %d id=%d rect=%+v", i, bg.BoxID, bg.Rect)
	}
	for i, f := range layout.Floats {
		if i >= 40 {
			break
		}
		rootTxt := ""
		if f.Root >= 0 && f.Root < len(doc.Blocks) {
			for _, rr := range doc.Blocks[f.Root].Runs {
				rootTxt += rr.Text
			}
			rootTxt = strings.TrimSpace(rootTxt)
			if len(rootTxt) > 20 {
				rootTxt = rootTxt[:20]
			}
		}
		t.Logf("FLT %d xy=%d,%d wh=%d,%d root=%d rootTxt=%q z=%d rows=%d imgs=%d clip=%v clipRect=%+v phase=%d", i, f.X, f.Y, f.W, f.H, f.Root, rootTxt, f.Z, len(f.Rows), len(f.Images), f.HasClip, f.Clip, f.Phase)
	}
	if os.Getenv("ZZ_DBG") != "" {
		for i := 32; i < len(doc.Blocks) && i < 40; i++ {
			b := doc.Blocks[i]
			t.Logf("DBGBLK %d boxes=%v bullet=%q runs=%d float=%v layer=%d fg=%d fi=%d fdir=%d w=%.1f h=%.1f", i, b.Boxes, b.Bullet, len(b.Runs), b.Float, b.Layer, b.FlexGroup, b.FlexItem, b.FlexDir, b.Style.Width, b.Style.Height)
			for _, r := range b.Runs {
				ctrlLabel := ""
				if r.Style.Control != nil {
					ctrlLabel = r.Style.Control.Kind + ":" + r.Style.Control.Label
				}
				t.Logf("  RUN text=%q w=%.1f h=%.1f hide=%v invis=%v ctrl=%q hasIcon=%v iconLayers=%d ctrlLayers=%d pos=%v font=%v lead=%.1f chipLead=%.1f opens=%v closes=%v trail=%.1f chipTrail=%.1f img=%q bgImg=%q", r.Text, r.Style.Width, r.Style.Height, r.Style.HideText, r.Style.Invisible, ctrlLabel, r.Style.Control != nil && r.Style.Control.HasButtonIcon, r.Style.BackgroundLayerCount, r.Style.BackgroundLayerCount, r.Style.Position, r.Style.FontPx, r.Lead, r.ChipLead, r.OpensChip, r.ClosesChip, r.Trail, r.ChipTrail, r.Image != nil, r.Style.BackgroundImage)
			}
		}
		for ri := 20; ri < len(layout.Rows) && ri < 26; ri++ {
			row := layout.Rows[ri]
			t.Logf("DBGROW row=%d y=%d runs=%d", ri, row.Y, len(row.Runs))
			for _, r := range row.Runs {
				t.Logf("  R x=%d text=%q invis=%v chip=%v w=%d h=%d ctrl=%v field=%v", r.X, r.Text, r.Invisible, r.Chip != nil, r.BoxW, r.BoxH, r.Control != nil, r.Field != nil)
			}
		}
		for gi, g := range webGroupFlexItems(doc.Blocks[34:39]) {
			t.Logf("GROUP %d blocks=%d first=%q fi=%d fg=%d", gi, len(g.blocks), g.blocks[0].Runs[0].Text, g.blocks[0].FlexItem, g.blocks[0].FlexGroup)
		}
		for id := 24; id <= 29; id++ {
			if info, ok := doc.Boxes[id]; ok {
				t.Logf("BOX %d w=%.1f h=%.1f pct=%.1f pos=%d disp=%d ib=%v bg=%v layers=%d parent=%d anchor=%v", id, info.style.Width, info.style.Height, info.style.WidthPct, info.style.Position, info.style.Display, info.style.DisplayInlineBlock, info.style.HasBg, info.style.BackgroundLayerCount, info.parent, info.anchor)
			}
		}
	}
	if os.Getenv("ZZ_BLK") != "" {
		limit := 60
		if os.Getenv("ZZ_BLK") == "2" {
			limit = 300
		}
		for i := 0; i < len(doc.Blocks) && i < limit; i++ {
			b := doc.Blocks[i]
			txt := ""
			for _, r := range b.Runs {
				txt += r.Text
			}
			t.Logf("BLK %d txt=%q font=%.1f lh=%.1f mt=%.1f mb=%.1f ind=%.1f w=%.1f h=%.1f align=%d disp=%d boxes=%v img=%v color=%+v hasColor=%v bg=%v layers=%d fg=%d fi=%d fd=%d fw=%v fs=%.1f mono=%v serif=%v", i, strings.TrimSpace(txt), b.Style.FontPx, b.Style.LineHeight, b.Style.MarginTop, b.Style.MarginBot, b.Style.Indent, b.Style.Width, b.Style.Height, b.Align, b.Style.Display, b.Boxes, b.Image, b.Style.Color, b.Style.HasColor, b.Style.HasBg, b.Style.BackgroundLayerCount, b.FlexGroup, b.FlexItem, b.FlexDir, b.Style.FlexWrap, b.Style.FlexShrink, b.Style.Mono, b.Style.Serif)
		}
		for i := 0; i < len(layout.Rows) && i < 12; i++ {
			t.Logf("ROWMETA %d y=%d runs=%d", i, layout.Rows[i].Y, len(layout.Rows[i].Runs))
		}
	}
	if os.Getenv("ZZ_ROWSUM") != "" {
		for ri := 60; ri < len(layout.Rows); ri++ {
			first := ""
			for _, run := range layout.Rows[ri].Runs {
				if run.Font != nil && strings.TrimSpace(run.Text) != "" {
					first = run.Text
					break
				}
			}
			if len(layout.Rows[ri].Runs) > 0 || ri%10 == 0 {
				t.Logf("ROWSUM row=%d y=%d runs=%d first=%q", ri, layout.Rows[ri].Y, len(layout.Rows[ri].Runs), first)
			}
		}
	}
	if os.Getenv("ZZ_RUNS") != "" {
		for ri := 18; ri < len(layout.Rows) && ri < 36; ri++ {
			for _, run := range layout.Rows[ri].Runs {
				if run.Font != nil && strings.TrimSpace(run.Text) != "" {
					t.Logf("RUN row=%d y=%d x=%d w=%d clip=%v clipRect=%+v text=%q box=%dx%d hbg=%v bg=%+v color=%+v invis=%v chip=%v chipLead=%d chipTrail=%d field=%v ctrl=%v", ri, layout.Rows[ri].Y, run.X, 0, run.HasClip, run.Clip, run.Text, run.BoxW, run.BoxH, run.HasBg, run.Bg, run.Color, run.Invisible, run.Chip != nil, run.ChipLead, run.ChipTrail, run.Field != nil, run.Control != nil)
				}
			}
		}
	}
	if os.Getenv("ZZ_FLT") != "" {
		for fi, f := range layout.Floats {
			for ri, row := range f.Rows {
				for _, run := range row.Runs {
					if run.Font != nil && strings.TrimSpace(run.Text) != "" {
						t.Logf("FLTROW %d row=%d y=%d x=%d h=%d faceH=%d clip=%v text=%q", fi, ri, row.Y, run.X, 0, int32(run.Font.Height()), run.HasClip, run.Text)
					}
				}
			}
		}
	}
	for i, row := range layout.Rows {
		for _, run := range row.Runs {
			if run.X < 0 && run.Font != nil {
				t.Logf("NEGX row=%d x=%d text=%q", i, run.X, run.Text)
			}
		}
	}
	if v := os.Getenv("ZZ_WORD"); v != "" {
		lw := strings.ToLower(v)
		for ri, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.Contains(strings.ToLower(run.Text), lw) {
					t.Logf("WORD row=%d y=%d x=%d clip=%v %+v text=%q", ri, row.Y, run.X, run.HasClip, run.Clip, run.Text)
				}
			}
		}
	}
	if os.Getenv("ZZ_RECTS") != "" {
		for i, r := range layout.Rects {
			if i >= 12 {
				break
			}
			t.Logf("RECT %d rect=%+v stroke=%v th=%d border=%v bgfill=%v style=%d box=%d color=%+v", i, r.Rect, r.Stroke, r.Thickness, r.IsBorder, r.BackgroundFill, r.BorderStyle, r.BoxID, r.Color)
		}
		for id := 1; id <= 52; id++ {
			if info, ok := doc.Boxes[id]; ok {
				st := info.style
				t.Logf("BOX %d outline=%v ost=%d bw=%.1f boxb=%v bs=%d hasBC=%v bcol=%+v borderL=%v borderR=%v borderT=%v borderB=%v ovx=%d ovy=%d bg=%v abs=%v parent=%d", id, st.Outline, st.OutlineStyle, st.BorderWidth, st.BoxBorder, st.BorderStyle, st.HasBorderColor, st.BorderColor, st.BorderLeft, st.BorderRight, st.BorderTop, st.BorderBottom, st.OverflowX, st.OverflowY, st.HasBg, st.Position == webPositionAbsolute, info.parent)
			}
		}
	}
	name := "zz_wiki_" + strconv.Itoa(pw)
	h.rasterize(name)
	fmt.Fprintf(os.Stderr, "saved %s\n", name)
}
