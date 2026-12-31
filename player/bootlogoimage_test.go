package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// testBootLogoPNG writes a solid w×h PNG to path and returns path.
func testBootLogoPNG(t *testing.T, path string, w, h int, c color.NRGBA) string {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetNRGBA(x, y, c)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode test png: %v", err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
		t.Fatalf("write test png: %v", err)
	}
	return path
}

func TestBootLogoCustomFind(t *testing.T) {
	dir := t.TempDir()
	empty := t.TempDir()
	red := color.NRGBA{R: 255, A: 255}

	// No file: the built-in mark.
	if got := bootLogoCustomFind("", []string{dir}); got != "" {
		t.Fatalf("empty folder: got %q, want no custom logo", got)
	}

	pngPath := testBootLogoPNG(t, filepath.Join(dir, "boot-logo.png"), 64, 64, red)
	// PNG wins over a JPEG with the same base name.
	testBootLogoPNG(t, filepath.Join(dir, "boot-logo.jpg"), 64, 64, red)
	if got := bootLogoCustomFind("", []string{dir}); got != pngPath {
		t.Fatalf("auto pick: got %q, want %q", got, pngPath)
	}

	// The first folder with a match wins, so the app folder beats the CWD.
	other := testBootLogoPNG(t, filepath.Join(empty, "boot-logo.jpg"), 64, 64, red)
	_ = os.Remove(pngPath)
	if got := bootLogoCustomFind("", []string{empty, dir}); got != other {
		t.Fatalf("folder order: got %q, want %q", got, other)
	}

	// A configured file wins, relative to one of the folders.
	if got := bootLogoCustomFind("boot-logo.jpg", []string{dir}); got != filepath.Join(dir, "boot-logo.jpg") {
		t.Fatalf("configured relative: got %q", got)
	}
	abs := testBootLogoPNG(t, filepath.Join(empty, "mine.png"), 64, 64, red)
	if got := bootLogoCustomFind(abs, []string{dir}); got != abs {
		t.Fatalf("configured absolute: got %q, want %q", got, abs)
	}
	// A configured file that is missing falls back to the built-in mark, not
	// to some other picture the user did not pick.
	if got := bootLogoCustomFind("missing.png", []string{dir}); got != "" {
		t.Fatalf("missing configured file: got %q, want built-in", got)
	}
}

func TestBootLogoCustomDecode(t *testing.T) {
	dir := t.TempDir()
	good := testBootLogoPNG(t, filepath.Join(dir, "good.png"), 128, 72, color.NRGBA{G: 200, A: 255})
	src := bootLogoCustomDecode(good)
	if src == nil || src.Rect.Dx() != 128 || src.Rect.Dy() != 72 {
		t.Fatalf("good png: got %v, want 128x72 NRGBA", src)
	}
	if src.Pix[0] != 0 || src.Pix[1] != 200 || src.Pix[2] != 0 || src.Pix[3] != 255 {
		t.Fatalf("good png pixel: got %v", src.Pix[:4])
	}

	if src := bootLogoCustomDecode(filepath.Join(dir, "absent.png")); src != nil {
		t.Fatal("missing file decoded")
	}
	notImage := filepath.Join(dir, "notes.png")
	if err := os.WriteFile(notImage, []byte("not an image"), 0o644); err != nil {
		t.Fatal(err)
	}
	if src := bootLogoCustomDecode(notImage); src != nil {
		t.Fatal("non-image decoded")
	}
	tiny := testBootLogoPNG(t, filepath.Join(dir, "tiny.png"), 8, 8, color.NRGBA{A: 255})
	if src := bootLogoCustomDecode(tiny); src != nil {
		t.Fatal("8x8 picture decoded, want nil under the side limit")
	}
}

func TestBootLogoCustomSquare(t *testing.T) {
	// Wide 4×2 picture: fitted into a 4×4 square, it fills the middle rows and
	// keeps its aspect ratio (no stretching into rows 0 and 3).
	wide := image.NewNRGBA(image.Rect(0, 0, 4, 2))
	for i := range wide.Pix {
		wide.Pix[i] = 255 // opaque white
	}
	sq := bootLogoCustomSquare(wide, 4)
	if sq.Rect.Dx() != 4 || sq.Rect.Dy() != 4 {
		t.Fatalf("square size: %v", sq.Rect)
	}
	if a := sq.NRGBAAt(0, 0).A; a != 0 {
		t.Fatalf("top row alpha = %d, want transparent", a)
	}
	if a := sq.NRGBAAt(0, 1).A; a != 255 {
		t.Fatalf("middle row alpha = %d, want opaque", a)
	}
	if a := sq.NRGBAAt(3, 2).A; a != 255 {
		t.Fatalf("middle row alpha = %d, want opaque", a)
	}
	if a := sq.NRGBAAt(0, 3).A; a != 0 {
		t.Fatalf("bottom row alpha = %d, want transparent", a)
	}

	// Tall 2×4 picture fills the middle columns.
	tall := image.NewNRGBA(image.Rect(0, 0, 2, 4))
	for i := range tall.Pix {
		tall.Pix[i] = 255
	}
	sq = bootLogoCustomSquare(tall, 4)
	if sq.NRGBAAt(1, 0).A != 255 || sq.NRGBAAt(0, 0).A != 0 || sq.NRGBAAt(3, 0).A != 0 {
		t.Fatal("tall picture was not fitted inside the square")
	}
}

func TestBootLogoCustomPathFromConfig(t *testing.T) {
	abs := testBootLogoPNG(t, filepath.Join(t.TempDir(), "logo.png"), 64, 64, color.NRGBA{B: 255, A: 255})
	cfg := &Config{}
	cfg.Variables.Custom = map[string]any{bootLogoCustomKey: abs}
	if got := bootLogoCustomPath(cfg); got != abs {
		t.Fatalf("configured path: got %q, want %q", got, abs)
	}
	missing := &Config{}
	missing.Variables.Custom = map[string]any{bootLogoCustomKey: filepath.Join(t.TempDir(), "nope.png")}
	if got := bootLogoCustomPath(missing); got != "" {
		t.Fatalf("missing configured path: got %q, want built-in", got)
	}
	// With no setting and no file in any folder the built-in mark is used.
	if p := bootLogoCustomPath(&Config{}); p != "" {
		// A developer may keep a real boot-logo.* beside the player binary;
		// only fail when the found file is not one of the known names.
		base := filepath.Base(p)
		ok := false
		for _, n := range bootLogoCustomNames {
			ok = ok || base == n
		}
		if !ok {
			t.Fatalf("unexpected path with no setting: %q", p)
		}
	}
}
