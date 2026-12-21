package main

import (
	"context"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
	"unsafe"

	"github.com/veandco/go-sdl2/sdl"
)

func debugSaveRenderer(t *testing.T, renderer *sdl.Renderer, surface *sdl.Surface, name string) {
	t.Helper()
	renderer.Present()
	conv, err := surface.ConvertFormat(sdl.PIXELFORMAT_ABGR8888, 0)
	if err != nil || conv == nil {
		t.Fatalf("convert surface: %v", err)
	}
	defer conv.Free()
	w, h, pitch := int(conv.W), int(conv.H), int(conv.Pitch)
	src := conv.Pixels()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		copy(img.Pix[y*img.Stride:y*img.Stride+w*4], src[y*pitch:y*pitch+w*4])
	}
	dir := filepath.Join("tmp", "debugrender")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	f, err := os.Create(filepath.Join(dir, name+".png"))
	if err != nil {
		t.Fatal(err)
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		t.Fatal(err)
	}
	f.Close()
	t.Logf("wrote %s (%dx%d)", filepath.Join(dir, name+".png"), w, h)
	_ = unsafe.Pointer(nil)
}

func debugNewSurface(t *testing.T, w, h int32) (*sdl.Renderer, *sdl.Surface) {
	t.Helper()
	surface, err := sdl.CreateRGBSurface(0, w, h, 32, 0, 0, 0, 0)
	if err != nil {
		t.Fatalf("surface: %v", err)
	}
	renderer, err := sdl.CreateSoftwareRenderer(surface)
	if err != nil {
		surface.Free()
		t.Fatalf("renderer: %v", err)
	}
	return renderer, surface
}

func TestDebugTelegramRender(t *testing.T) {
	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("sdl: %v", err)
	}
	oldW, oldH := screenWidth, screenHeight
	oldTelegram := telegramUI
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		telegramUI = oldTelegram
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
	})
	screenWidth, screenHeight = 1280, 720
	renderer, surface := debugNewSurface(t, screenWidth, screenHeight)
	defer func() { renderer.Destroy(); surface.Free() }()
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()
	cfg := &Config{}
	telegramUI = telegramUIState{}
	renderer.SetDrawColor(11, 15, 23, 255)
	renderer.Clear()
	telegramRenderScreen(renderer, cfg)
	debugSaveRenderer(t, renderer, surface, "telegram-setup")

	// A signed-in chat list with a fake feed.
	telegramUI = telegramUIState{}
	telegramUI.stage = telegramStageReady
	telegramUI.username = "tester"
	telegramUI.chats = []telegramChat{
		{Key: "chat:1", Kind: "channel", Title: "JukaHub News", Sub: "New release is out", Unread: 2},
		{Key: "user:2", Kind: "user", Title: "Alex", Sub: "See you tomorrow"},
	}
	ClearTextCache()
	renderer.SetDrawColor(11, 15, 23, 255)
	renderer.Clear()
	telegramRenderScreen(renderer, cfg)
	debugSaveRenderer(t, renderer, surface, "telegram-ready")
	_ = color.NRGBA{}
}

func TestDebugFacebookRender(t *testing.T) {
	InitLogging()
	browserJavaScriptOff.Store(false)
	browserZoomIndex, browserCookieStripReserved = browserZoomDefault, 0
	t.Setenv("JUKAHUB_LOG_LEVEL", "info")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	t0 := time.Now()
	page := browseWebPageResult(browserNavigation{URL: "https://m.facebook.com/", Context: ctx}, webJSLoadGeneration())
	t.Logf("facebook load: final=%q fail=%v took=%v links=%d text=%q", page.FinalURL, page.Fail != nil, time.Since(t0).Round(time.Millisecond), len(page.Links), shortDebugText(page.Text, 500))
	if page.Fail != nil {
		t.Logf("failure: %+v", *page.Fail)
	}
	if page.Doc == nil {
		t.Fatalf("facebook page has no styled document")
	}
	blocks := len(page.Doc.Blocks)
	var styles, controls int
	for _, block := range page.Doc.Blocks {
		styles += len(block.Runs)
		for _, run := range block.Runs {
			if run.Style.Control != nil {
				controls++
			}
		}
	}
	t.Logf("facebook doc: blocks=%d runs=%d controls=%d title=%q", blocks, styles, controls, page.Doc.Title)

	legibleTestInitFonts(t)
	if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
		t.Fatalf("sdl: %v", err)
	}
	ClearTextCache()
	ClearShapeCache()
	ClearIconAtlas()
	defer func() {
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
	}()
	const w, h = 1280, 720
	renderer, surface := debugNewSurface(t, w, h)
	defer func() { renderer.Destroy(); surface.Free() }()
	doc := page.Doc
	fetchWebImages(doc)
	variable := "debug_facebook"
	setBrowserDocument(variable, doc)
	defer setBrowserDocument(variable, nil)
	elem := Element{Font: "body", Width: StringOrInt("1280"), Height: StringOrInt("720"), Variable: variable}
	cfg := &Config{}
	layout := browserPageLayout(cfg, elem)
	if layout == nil {
		t.Fatal("facebook layout is nil")
	}
	t.Logf("facebook layout: rows=%d links=%d rowH=%d", len(layout.Rows), len(layout.Links), layout.RowH)
	renderer.SetDrawColor(255, 255, 255, 255)
	renderer.Clear()
	drawWebDocument(renderer, cfg, doc, layout, sdl.Rect{X: 7, Y: 0, W: w - 14, H: h}, 0)
	debugSaveRenderer(t, renderer, surface, "facebook-home")
}

func shortDebugText(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > n {
		s = s[:n] + "…"
	}
	return s
}
