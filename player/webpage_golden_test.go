package main

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
)

// compareGoldenImage compares img to the stored golden PNG for name. When
// UPDATE_GOLDEN=1 is set it writes (or overwrites) that golden instead of
// comparing, so a new baseline can be captured deliberately.
func compareGoldenImage(t *testing.T, name string, img *image.NRGBA) {
	t.Helper()
	path := filepath.Join("testdata", "golden", name+".png")
	if os.Getenv("UPDATE_GOLDEN") == "1" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatalf("create golden dir: %v", err)
		}
		f, err := os.Create(path)
		if err != nil {
			t.Fatalf("create golden: %v", err)
		}
		if err := png.Encode(f, img); err != nil {
			f.Close()
			t.Fatalf("encode golden: %v", err)
		}
		if err := f.Close(); err != nil {
			t.Fatalf("close golden: %v", err)
		}
		t.Logf("updated golden %s", path)
		return
	}
	f, err := os.Open(path)
	if err != nil {
		t.Skipf("missing golden %s (run with UPDATE_GOLDEN=1 to create)", path)
		return
	}
	defer f.Close()
	golden, err := png.Decode(f)
	if err != nil {
		t.Fatalf("decode golden %s: %v", path, err)
	}
	gb := golden.Bounds()
	ib := img.Bounds()
	if gb.Dx() != ib.Dx() || gb.Dy() != ib.Dy() {
		t.Fatalf("golden size %dx%d != rendered %dx%d", gb.Dx(), gb.Dy(), ib.Dx(), ib.Dy())
	}
	total := ib.Dx() * ib.Dy()
	diff := 0
	for y := 0; y < ib.Dy(); y++ {
		for x := 0; x < ib.Dx(); x++ {
			gr, gg, gb2, ga := golden.At(x, y).RGBA()
			ir, ig, ib3, ia := img.At(x, y).RGBA()
			if goldenAbsDiff(gr, ir)+goldenAbsDiff(gg, ig)+goldenAbsDiff(gb2, ib3)+goldenAbsDiff(ga, ia) > 4*256 {
				diff++
			}
		}
	}
	if pct := float64(diff) / float64(total); pct > 0.005 {
		t.Fatalf("golden diff %.2f%% (%d/%d pixels) for %s", pct*100, diff, total, name)
	}
}

func goldenAbsDiff(a, b uint32) int {
	if a > b {
		return int(a - b)
	}
	return int(b - a)
}

func TestGoldenHeadlessTinyPage(t *testing.T) {
	h := newHeadlessBrowser(t)
	h.load("golden-tiny", "<p>Hello golden</p>")
	img := h.rasterize("golden-tiny")
	compareGoldenImage(t, "golden-tiny", img)
}
