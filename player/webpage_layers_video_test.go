package main

// webpage_layers_video_test.go covers play cards inside layers: a card in an
// overflow: hidden frame stays in the frame, a card after a blended picture
// keeps its own blend mode, a sticky bar's pinned copy keeps its card, and a
// layer's card is a play stop like a flow card.

import (
	"image/color"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func layerVideoFloat(t *testing.T, layout *webLayout) (*webFloat, webVideoPos) {
	t.Helper()
	for i := range layout.Floats {
		f := &layout.Floats[i]
		if len(f.Videos) > 0 {
			return f, f.Videos[0]
		}
	}
	t.Fatalf("no layer holds a video (floats=%d)", len(layout.Floats))
	return nil, webVideoPos{}
}

func nearVideoCard(c color.NRGBA) bool {
	return headlessNear(c, sdl.Color{R: 16, G: 18, B: 24, A: 255}, 12)
}

func nearWhite(c color.NRGBA) bool {
	return c.R > 235 && c.G > 235 && c.B > 235
}

// TestBrowserHeadlessLayerVideoStaysInItsFrame puts a wide video in a narrow
// overflow: hidden clip inside a positioned layer. The card must stop at the
// clip, not run to the layer's edge: the layer's own overflow: hidden used to
// be the only cut, so the card painted over the frame beside the clip.
func TestBrowserHeadlessLayerVideoStaysInItsFrame(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0;background:#fff}
.frame{position:absolute;left:0;top:0;width:240px;height:140px;overflow:hidden;background:#fff}
.clip{width:120px;height:80px;overflow:hidden}
video{display:block;width:360px;height:160px}
</style>
<div class="frame"><div class="clip"><video src="https://example.com/nested-clip.mp4"></video></div></div>`
	_, layout := h.load("layer-video-clip", html)
	img := h.rasterize("layer-video-clip")
	f, v := layerVideoFloat(t, layout)
	if !v.HasClip {
		t.Fatalf("the video in the overflow: hidden clip has no clip (rect=%+v boxes=%v layer=%d)", v.Rect, v.Boxes, f.Layer)
	}
	cardY := f.Y + v.Rect.Y
	clipLeft := int32(7) + f.X + v.Clip.X
	clipRight := clipLeft + v.Clip.W
	frameRight := int32(7) + f.X + f.W
	inside := sdl.Rect{X: clipLeft + 4, Y: cardY + 4, W: min(v.Clip.W, v.Rect.W) - 8, H: min(v.Clip.H, v.Rect.H) - 8}
	if dark := headlessPixelsInRect(img, inside, nearVideoCard); dark*2 < int(inside.W*inside.H) {
		t.Fatalf("the card does not paint inside its clip: %d of %d pixels are card fill (rect %+v)", dark, inside.W*inside.H, inside)
	}
	outside := sdl.Rect{X: clipRight + 10, Y: cardY + 6, W: frameRight - clipRight - 20, H: 60}
	if outside.W > 0 {
		if white := headlessPixelsInRect(img, outside, nearWhite); white*2 < int(outside.W*outside.H) {
			t.Fatalf("the card paints past its clip: only %d of %d pixels beside it are the frame's white (rect %+v)", white, outside.W*outside.H, outside)
		}
	}
}

// TestBrowserHeadlessLayerVideoKeepsItsOwnBlend paints a multiply-blended
// picture before a video card in the same layer. The card is not blended, so
// its dark chrome must keep its green channel; a stale multiply mode over the
// red page turns the card (16, 0, 0).
func TestBrowserHeadlessLayerVideoKeepsItsOwnBlend(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0;background:#ff0000}
.layer{position:absolute;left:0;top:0;width:400px;height:300px}
.blend{mix-blend-mode:multiply}
.blend img{display:block;width:40px;height:40px}
video{display:block;width:120px;height:80px}
</style>
<div class="layer"><div class="blend"><img src="` + headlessPhoto + `" alt=""></div><video src="https://example.com/blend.mp4"></video></div>`
	_, layout := h.load("layer-video-blend", html)
	img := h.rasterize("layer-video-blend")
	f, v := layerVideoFloat(t, layout)
	c := headlessPixelAt(img, int32(7)+f.X+v.Rect.X+12, f.Y+v.Rect.Y+12)
	if c.G < 10 || c.R > 40 {
		t.Fatalf("the video card took the blended picture's mode: pixel %+v", c)
	}
}

// TestBrowserHeadlessStickyBarKeepsItsVideo pins a sticky bar that holds only a
// video. The pinned copy must carry the card; it used to copy rows, surfaces
// and pictures but no play cards, so the bar pinned empty.
func TestBrowserHeadlessStickyBarKeepsItsVideo(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.sticky{position:sticky;top:0;z-index:5;background:#fff;height:120px;padding:8px}
.sticky video{display:block;width:120px;height:80px}
.spacer{height:900px}
</style>
<div class="sticky"><video src="https://example.com/sticky.mp4"></video></div>
<div class="spacer"></div>`
	doc, layout := h.load("sticky-video", html)
	if len(layout.Stickies) != 1 {
		t.Fatalf("the sticky bar is not one pinned copy (stickies=%d)", len(layout.Stickies))
	}
	if len(layout.Stickies[0].Videos) != 1 {
		t.Fatalf("the pinned copy lost the bar's video (videos=%d)", len(layout.Stickies[0].Videos))
	}
	h.paintPage(doc, layout, 6)
	img := h.rasterize("sticky-video")
	band := sdl.Rect{X: 0, Y: 0, W: 1000, H: 200}
	if dark := headlessPixelsInRect(img, band, nearVideoCard); dark < 500 {
		t.Fatalf("the pinned bar does not paint its video card (%d card pixels in %+v)", dark, band)
	}
}

// TestBrowserHeadlessLayerVideoIsAPlayStop makes a positioned layer's video a
// cursor and tap stop. The page's own cards are collected from layout.Videos,
// but a layer's cards live in its float, so the layer hit pass must add them.
func TestBrowserHeadlessLayerVideoIsAPlayStop(t *testing.T) {
	h := newHeadlessBrowser(t)
	html := `<style>
body{margin:0}
.layer{position:absolute;left:0;top:0;width:300px;height:200px}
video{display:block;width:160px;height:90px}
</style>
<p>Probe line</p>
<div class="layer"><video src="https://example.com/layer-hit.mp4"></video></div>`
	_, layout := h.load("layer-video-hit", html)
	hits := 0
	for _, hit := range layout.Links {
		if !hit.Video || !strings.Contains(hit.Href, "layer-hit.mp4") {
			continue
		}
		hits++
		if !hit.Layer {
			t.Fatalf("the layer's video hit is not marked as a layer hit: %+v", hit)
		}
	}
	if hits != 1 {
		t.Fatalf("the layer's video is not one play stop (hits=%d, links=%d)", hits, len(layout.Links))
	}
}
