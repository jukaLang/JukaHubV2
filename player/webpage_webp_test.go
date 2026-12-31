package main

// webpage_webp_test.go — WebP pictures decode without SDL_image's libwebp and
// draw in the page instead of a placeholder.
//
// The fixture is a real 1280×720 WebP the repository already ships (a package
// cover), so the test proves a genuine VP8X file: the container's declared size,
// the decoded size, the surface the picture path uploads, and the page paint.

import (
	"encoding/base64"
	"image/color"
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

const webpTestFixture = "c1c07a05d82d1d70.webp"

func readWebPFixture(t *testing.T) []byte {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("packages", ".jukahub-art", webpTestFixture))
	if err != nil {
		t.Fatalf("read WebP fixture: %v", err)
	}
	if !webpBytes(raw) {
		t.Fatalf("fixture %s is not a RIFF/WEBP file", webpTestFixture)
	}
	return raw
}

func TestBuiltInWebPDecoderReadsRealPicture(t *testing.T) {
	raw := readWebPFixture(t)
	if w, h, ok := webpImageSize(raw); !ok || w != 1280 || h != 720 {
		t.Fatalf("fixture header = %dx%d (%v), want 1280x720", w, h, ok)
	}
	if !webBuiltinDecodes(raw) {
		t.Fatal("the built-in WebP decoder did not read a real WebP; pages would still show a placeholder")
	}
	pic, err := webGoImage(raw, 0)
	if err != nil {
		t.Fatalf("decode WebP: %v", err)
	}
	if b := pic.Bounds(); b.Dx() != 1280 || b.Dy() != 720 {
		t.Fatalf("decoded WebP is %dx%d, want 1280x720", b.Dx(), b.Dy())
	}
	if !webpDecodable() {
		t.Fatal("webpDecodable is false although the built-in decoder read the picture")
	}
	if got := webpCurrentDecoder(); got != webpDecoderGo {
		t.Fatalf("webpCurrentDecoder = %v, want the built-in Go decoder", got)
	}
	surface := webSurfaceFromImage(pic)
	if surface == nil {
		t.Fatal("the decoded picture made no surface")
	}
	defer surface.Free()
	if surface.W != 1280 || surface.H != 720 {
		t.Fatalf("surface = %dx%d, want 1280x720", surface.W, surface.H)
	}
	// The surface must carry the picture's pixels, not a cleared buffer.
	pixels, pitch, w, h := surface.Pixels(), int(surface.Pitch), int(surface.W), int(surface.H)
	seen := map[[3]byte]bool{}
	for y := 0; y < h; y += 7 {
		for x := 0; x < w; x += 7 {
			p := pixels[y*pitch+x*4:]
			seen[[3]byte{p[0], p[1], p[2]}] = true
		}
	}
	if len(seen) < 32 {
		t.Fatalf("the surface holds %d distinct colours; a real picture has many more", len(seen))
	}
}

// TestWebPPictureDrawsInPage lays a WebP out as a page picture and paints it:
// the box keeps the file's shape and what lands inside it is the picture, not
// the grey placeholder the reader draws for bytes it cannot decode.
func TestWebPPictureDrawsInPage(t *testing.T) {
	raw := readWebPFixture(t)
	src := "data:image/webp;base64," + base64.StdEncoding.EncodeToString(raw)
	html := `<html><body style="margin:0;padding:0">` +
		`<img id="hero" src="` + src + `" width="640" height="360" alt="cover">` +
		`</body></html>`
	h := newHeadlessBrowser(t)
	_, layout := h.load("webp-hero", html)

	var box sdl.Rect
	found := false
	for _, im := range layout.Images {
		if im.Key == src {
			box, found = im.Rect, true
			break
		}
	}
	if !found {
		t.Fatalf("the page laid out %d pictures, none of them the WebP", len(layout.Images))
	}
	if box.W < 100 || box.H < 100 {
		t.Fatalf("the WebP box collapsed to %dx%d", box.W, box.H)
	}
	// A 16:9 file must keep its shape, within a few pixels of rounding.
	if ratio := float64(box.H) / float64(box.W); ratio < 0.54 || ratio > 0.58 {
		t.Fatalf("the WebP box is %dx%d (ratio %.3f); the file is 16:9", box.W, box.H, ratio)
	}

	raster := h.rasterize("webp-hero")
	h.requireClearRightGutter(raster, "webp hero page")

	// The placeholder is a flat #ECEFF4 fill with a #C8CED8 border. The picture
	// is a photograph-like cover, so almost none of its box may be that grey.
	inner := headlessInset(box, 6)
	if inner.W <= 0 || inner.H <= 0 {
		t.Fatalf("WebP box is too small to inspect: %+v", box)
	}
	near := func(c color.NRGBA, r, g, b uint8) bool {
		return abs(int(c.R)-int(r)) <= 6 && abs(int(c.G)-int(g)) <= 6 && abs(int(c.B)-int(b)) <= 6
	}
	placeholder, total := 0, 0
	for y := inner.Y; y < inner.Y+inner.H; y++ {
		for x := inner.X; x < inner.X+inner.W; x++ {
			c := headlessPixelAt(raster, x, y)
			total++
			if near(c, 236, 239, 244) || near(c, 200, 206, 216) {
				placeholder++
			}
		}
	}
	if total == 0 {
		t.Fatal("WebP box has no pixels to inspect")
	}
	if share := float64(placeholder) / float64(total); share > 0.5 {
		t.Fatalf("%.0f%% of the WebP box is the placeholder grey: the picture was not drawn", share*100)
	}
}
