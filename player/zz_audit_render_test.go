package main

import (
	"image"
	"image/png"
	"os"
	"strconv"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestAuditRender is a scratch harness for rendering an arbitrary HTML file
// through the browser's real page path. Not committed.
func TestAuditRender(t *testing.T) {
	htmlPath := os.Getenv("AUDIT_HTML")
	if htmlPath == "" {
		t.Skip("AUDIT_HTML not set")
	}
	outPath := os.Getenv("AUDIT_OUT")
	if outPath == "" {
		outPath = "testdata/headless-render/audit.png"
	}
	w := int32(1000)
	if v := os.Getenv("AUDIT_W"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			w = int32(n)
		}
	}
	hgt := int32(1600)
	if v := os.Getenv("AUDIT_H"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			hgt = int32(n)
		}
	}
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("sdl init: %v", err)
	}
	surface, err := sdl.CreateRGBSurface(0, w, hgt, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("surface: %v", err)
	}
	defer surface.Free()
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		t.Fatalf("renderer: %v", err)
	}
	defer renderer.Destroy()

	raw, err := os.ReadFile(htmlPath)
	if err != nil {
		t.Fatalf("read html: %v", err)
	}
	doc := parseWebPage(string(raw), "", "https://audit.jukahub.test/")
	if doc == nil {
		t.Fatal("parseWebPage returned nil")
	}
	fetchWebImages(doc)
	config := &Config{}
	elem := Element{
		Font:   "body",
		Width:  StringOrInt(strconv.Itoa(int(w))),
		Height: StringOrInt(strconv.Itoa(int(hgt))),
	}
	layout := browserPageLayout(config, elem)
	if layout == nil {
		// set document under the variable the browser reads
	}
	_ = layout
	variable := "audit_browser"
	elem.Variable = variable
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	layout = browserPageLayout(config, elem)
	if layout == nil || len(layout.Rows) == 0 {
		t.Fatalf("no layout (blocks=%d)", len(doc.Blocks))
	}
	t.Logf("layout rows=%d rowH=%d height=%d paintBottom=%d rects=%d", len(layout.Rows), layout.RowH, layout.Height, layout.PaintBottom, len(layout.Rects))

	GetTextCache().Clear()
	clearThumbnailCache()
	defer func() {
		GetTextCache().Clear()
		clearThumbnailCache()
	}()

	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	rect := sdl.Rect{X: 7, Y: 0, W: w - 14, H: hgt}
	drawWebDocument(renderer, config, doc, layout, rect, 0)
	renderer.Present()

	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil || conv == nil {
		t.Fatalf("convert: %v", err)
	}
	defer conv.Free()
	sw, sh, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, sw, sh))
	for y := 0; y < sh; y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+sw*4], src[y*pitch:y*pitch+sw*4])
	}
	f, err := os.Create(outPath)
	if err != nil {
		t.Fatalf("create out: %v", err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatalf("encode: %v", err)
	}
	f.Close()
	t.Logf("wrote %s (%dx%d)", outPath, sw, sh)
}
