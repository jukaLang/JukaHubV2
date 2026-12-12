package main

// videopicture_test.go — Picture: Fit/Fill's pure parts: the saved choice and
// the geometry the player draws with. drawVideoFrameAreaSized calls
// videoFrameRects, so these cases are the rects a real frame is drawn at.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestVideoPictureFillFromCustom: only "fill" fills; unset, "fit" and anything
// else keep the picture letterboxed, which is what it always was.
func TestVideoPictureFillFromCustom(t *testing.T) {
	cases := []struct {
		name   string
		custom map[string]interface{}
		want   bool
	}{
		{"unset", nil, false},
		{"empty", map[string]interface{}{}, false},
		{"fill", map[string]interface{}{videoPictureKey: "fill"}, true},
		{"padded upper", map[string]interface{}{videoPictureKey: " FILL "}, true},
		{"fit", map[string]interface{}{videoPictureKey: "fit"}, false},
		{"junk", map[string]interface{}{videoPictureKey: "stretch"}, false},
	}
	for _, c := range cases {
		if got := videoPictureFillFromCustom(c.custom); got != c.want {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestVideoFrameRectsFitLetterboxes: a 4:3 picture in a 16:9 box keeps its
// shape with bars at both sides, and the whole texture is drawn.
func TestVideoFrameRectsFitLetterboxes(t *testing.T) {
	box := sdl.Rect{X: 100, Y: 50, W: 1920, H: 1080}
	dst, src := videoFrameRects(box, 640, 480, false)
	if src != nil {
		t.Fatalf("fit cropped the source: %+v", *src)
	}
	want := sdl.Rect{X: 340, Y: 50, W: 1440, H: 1080}
	if dst != want {
		t.Fatalf("fit dst = %+v, want %+v", dst, want)
	}
}

// TestVideoFrameRectsFillCropsTheMiddle: fill covers the box and takes the
// middle of a differently shaped picture, so faces stay round and nothing is
// squeezed.
func TestVideoFrameRectsFillCropsTheMiddle(t *testing.T) {
	box := sdl.Rect{X: 100, Y: 50, W: 1920, H: 1080}
	dst, src := videoFrameRects(box, 640, 480, true)
	if dst != box {
		t.Fatalf("fill dst = %+v, want the whole box %+v", dst, box)
	}
	if src == nil {
		t.Fatal("fill drew the whole texture instead of cropping it")
	}
	want := sdl.Rect{X: 0, Y: 60, W: 640, H: 360}
	if *src != want {
		t.Fatalf("fill src = %+v, want %+v", *src, want)
	}
}

// TestVideoFrameRectsFillOfAWidePicture: a 16:9 picture inside a square player
// keeps its middle band, and a picture that already matches its frame is drawn
// whole in either mode.
func TestVideoFrameRectsFillOfAWidePicture(t *testing.T) {
	box := sdl.Rect{X: 0, Y: 0, W: 800, H: 800}
	_, src := videoFrameRects(box, 1920, 1080, true)
	if src == nil {
		t.Fatal("fill drew the whole texture")
	}
	// A square frame takes a square piece of the picture: half its height is
	// cropped, 420 px from each side.
	want := sdl.Rect{X: 420, Y: 0, W: 1080, H: 1080}
	if *src != want {
		t.Fatalf("fill src = %+v, want %+v", *src, want)
	}
	same := sdl.Rect{X: 10, Y: 20, W: 800, H: 450}
	dst, src := videoFrameRects(same, 1600, 900, false)
	if src != nil || dst != same {
		t.Fatalf("a matching picture was changed: dst %+v src %v", dst, src)
	}
}

// TestVideoFrameRectsInTheThreePlayers: the same geometry feeds the player in
// its scene window, the floating mini window and full screen (one function,
// drawVideoFrameAreaSized). In every one, fit keeps the picture's shape inside
// the box and fill covers the box with the middle of the picture.
func TestVideoFrameRectsInTheThreePlayers(t *testing.T) {
	const vw, vh = int32(640), int32(480) // a 4:3 clip
	boxes := []struct {
		name string
		box  sdl.Rect
	}{
		{"window", sdl.Rect{X: 120, Y: 90, W: 900, H: 480}},
		{"mini window", sdl.Rect{X: 40, Y: 300, W: 300, H: 169}},
		{"full screen", sdl.Rect{X: 0, Y: 0, W: 1280, H: 720}},
	}
	for _, c := range boxes {
		dst, src := videoFrameRects(c.box, vw, vh, false)
		if src != nil {
			t.Errorf("%s: fit cropped the picture: %+v", c.name, *src)
		}
		if dst.X < c.box.X || dst.Y < c.box.Y ||
			dst.X+dst.W > c.box.X+c.box.W || dst.Y+dst.H > c.box.Y+c.box.H {
			t.Errorf("%s: fit drew outside its box: %+v in %+v", c.name, dst, c.box)
		}
		// Integer division rounds one edge to the pixel, so the shapes are
		// compared as scale factors rather than pixel products.
		scaleW := float64(dst.W) / float64(vw)
		scaleH := float64(dst.H) / float64(vh)
		if scaleW-scaleH > 0.01 || scaleH-scaleW > 0.01 {
			t.Errorf("%s: fit changed the picture's shape: %+v", c.name, dst)
		}
		fillDst, fillSrc := videoFrameRects(c.box, vw, vh, true)
		if fillDst != c.box {
			t.Errorf("%s: fill did not use the whole box: %+v", c.name, fillDst)
		}
		if fillSrc == nil {
			t.Errorf("%s: fill drew the whole texture, not its middle", c.name)
			continue
		}
		if fillSrc.X < 0 || fillSrc.Y < 0 || fillSrc.X+fillSrc.W > vw || fillSrc.Y+fillSrc.H > vh {
			t.Errorf("%s: fill cropped outside the picture: %+v", c.name, *fillSrc)
		}
	}
}

// TestVideoFrameRectsUnknownSize: a decoder that has not said its size yet
// keeps the whole box in both modes, so a missing size never hides the video.
func TestVideoFrameRectsUnknownSize(t *testing.T) {
	box := sdl.Rect{X: 4, Y: 8, W: 640, H: 360}
	for _, fill := range []bool{false, true} {
		dst, src := videoFrameRects(box, 0, 0, fill)
		if dst != box || src != nil {
			t.Errorf("fill=%v with no size = %+v, %v", fill, dst, src)
		}
	}
	if dst, src := videoFrameRects(sdl.Rect{}, 640, 480, true); dst.W != 0 || src != nil {
		t.Errorf("an empty box = %+v, %v", dst, src)
	}
}
