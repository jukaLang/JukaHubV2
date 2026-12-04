package main

// temporary diagnostics; deleted after use.

import "testing"

func TestZZDiagFloatBorderFill(t *testing.T) {
	h := newHeadlessBrowser(t)
	for _, tc := range []struct{ name, css string }{
		{"plainfill", "float:left;width:110px;height:50px;background:#4a5568"},
		{"bordered", "float:left;width:110px;height:50px;background:#4a5568;border:3px solid #1a202c"},
		{"radius", "float:left;width:110px;height:50px;background:#4a5568;border-radius:8px"},
	} {
		html := `<style>.fl{` + tc.css + `}</style><div class="fl">F</div>`
		doc, layout := h.load("zz-"+tc.name, html)
		for _, b := range doc.Blocks {
			if b.HasBg || b.BoxBorder {
				t.Logf("%s: block hasBg=%v boxBorder=%v borderPaint=%v heightStyle=%v", tc.name, b.HasBg, b.BoxBorder, b.Style.BoxBorder, b.Style.Height)
			}
		}
		for i, f := range layout.Floats {
			t.Logf("%s: float %d x=%d w=%d h=%d bgs=%d rects=%d", tc.name, i, f.X, f.W, f.H, len(f.Backgrounds), len(f.Rects))
			for _, bg := range f.Backgrounds {
				t.Logf("  bg %+v lifted=%v color=%v", bg.Rect, bg.Lifted, bg.Color)
			}
		}
	}
}
