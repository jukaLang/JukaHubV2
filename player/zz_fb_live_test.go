package main

import (
	"context"
	"image"
	"image/png"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

func pngEncodeFile(f *os.File, img image.Image) error {
	return png.Encode(f, img)
}

func zzfbClip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

func TestZZFBLive(t *testing.T) {
	cases := []struct {
		name string
		file string
		url  string
	}{
		{"old_home", "../tmp/fbc_home.html", "https://m.facebook.com/"},
		{"old_login", "../tmp/fbc_login.html", "https://m.facebook.com/login"},
		{"old_watch", "../tmp/fbc_watch.html", "https://m.facebook.com/watch/"},
		{"new_home", "../tmp/fb_home.html", "https://m.facebook.com/unified/login_via/app/"},
		{"new_watch", "../tmp/fb_watch.html", "https://m.facebook.com/watch/"},
		{"new_page", "../tmp/fbm_page.html", "https://m.facebook.com/@instagram/"},
		{"new_meta", "../tmp/fbm_meta.html", "https://m.facebook.com/@Meta/"},
	}
	for _, tc := range cases {
		raw, err := os.ReadFile(tc.file)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		base, _ := url.Parse(tc.url)
		gen := webJSLoadGeneration()
		start := time.Now()
		res := webJSRunPageFor(string(raw), base, gen, time.Now().Add(75*time.Second))
		t.Logf("[%s] script ran=%v ser=%v reason=%q htmlLen=%d dur=%v", tc.name, res.Ran, res.Serialized, res.Reason, len(res.HTML), time.Since(start))
		src := res.HTML
		if !res.Serialized {
			src = webDOMRendererMarkup(src)
		}
		if !browserAdBlockOff(base.String()) {
			cleaned, removed := webRemoveAds(src, base.String())
			src = cleaned
			if removed > 0 {
				t.Logf("[%s] ads removed=%d", tc.name, removed)
			}
		}
		title, text := extractTextBrowserHTML(src)
		flat := strings.Join(strings.Fields(text), " ")
		t.Logf("[%s] title=%q textlen=%d text=%q", tc.name, title, len(text), zzfbClip(flat, 700))
		sctx, scancel := context.WithTimeout(context.Background(), 25*time.Second)
		sheets := fetchWebStylesheetBlocksContext(sctx, src, base)
		scancel()
		totalSheet := 0
		for _, s := range sheets {
			totalSheet += len(s.css)
		}
		t.Logf("[%s] sheets=%d totalCSS=%d", tc.name, len(sheets), totalSheet)
		_ = os.WriteFile("../tmp/fb_"+tc.name+"_after.html", []byte(src), 0o644)
		h := newHeadlessBrowser(t)
		doc := parseWebPageWithLinkedSheets(src, webReaderCleanCSS(base.String()), base.String(), sheets)
		if doc == nil {
			t.Fatalf("[%s] parse nil", tc.name)
		}
		varName := "fblive_" + tc.name
		h.elem.Variable = varName
		setBrowserDocument(varName, doc)
		layout := browserPageLayout(h.config, h.elem)
		t.Cleanup(func() { setBrowserDocument(varName, nil) })
		if layout == nil {
			t.Logf("[%s] layout nil (page has no blocks)", tc.name)
			continue
		}
		h.paintPage(doc, layout, 0)
		img := h.rasterize("fb_" + tc.name)
		if f, err := os.Create("../tmp/fb_" + tc.name + ".png"); err == nil {
			pngEncodeFile(f, img)
			f.Close()
		}
		clicks := 0
		for _, l := range layout.Links {
			if l.ClickNode > 0 {
				clicks++
			}
		}
		var words []string
		for _, row := range layout.Rows {
			for _, run := range row.Runs {
				if strings.TrimSpace(run.Text) != "" {
					words = append(words, run.Text)
				}
			}
		}
		for _, f := range layout.Floats {
			for _, row := range f.Rows {
				for _, run := range row.Runs {
					if strings.TrimSpace(run.Text) != "" {
						words = append(words, run.Text)
					}
				}
			}
		}
		t.Logf("[%s] blocks=%d boxes=%d layers=%d rows=%d height=%d rects=%d bgs=%d floats=%d images=%d links=%d clicks=%d", tc.name, len(doc.Blocks), len(doc.Boxes), len(doc.Layers), len(layout.Rows), layout.Height, len(layout.Rects), len(layout.Backgrounds), len(layout.Floats), len(layout.Images), len(layout.Links), clicks)
		t.Logf("[%s] laidout text=%q", tc.name, zzfbClip(strings.Join(words, " "), 700))
	}
}
