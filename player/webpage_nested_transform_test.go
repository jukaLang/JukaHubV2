package main

// webpage_nested_transform_test.go pins that a positioned child inside a
// transformed ancestor rides that ancestor's transform — including a
// non-default transform-origin — instead of painting in its own place on the
// page. Chrome composites the ancestor's whole subtree through its matrix, so a
// badge pinned to a rotated card turns with the card; the reader used to leave
// the child where it was laid out.
//
// Chrome's geometry for the fixture (a 120x60 outer at (200,100) carrying a
// 20x20 inner at (30,10) inside it, rotated 90deg): with transform-origin 0 0
// the inner's top-left lands at (170,130) CSS = (262,195) raster; with the
// default origin it lands at (280,100) CSS = (427,150) raster. The engine's
// child background is currently painted at its CSS pixel size, so the exact
// box extents are not asserted here; the points below are inside the
// transformed footprint and outside the untransformed one, which is what proves
// the transform reaches the child.

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func nestedTransformPage(outerTransform string) string {
	return `<style>
		body{margin:0;background:#ffffff}
		.outer{position:absolute;left:200px;top:100px;width:120px;height:60px;background:rgb(220,40,40);` + outerTransform + `}
		.inner{position:absolute;left:30px;top:10px;width:20px;height:20px;background:rgb(40,40,220)}
		p{margin:0;font:20px/30px sans-serif;color:#111111}
	</style>
	<p>Lead line</p>
	<div class="outer"><div class="inner"></div></div>
	<p>Tail line</p>`
}

func TestBrowserHeadlessNestedTransformRidesAncestor(t *testing.T) {
	// A point inside the transformed inner's footprint and outside its
	// untransformed one (raster coordinates, gutter included).
	type sample struct {
		transformed [2]int32
		plain       [2]int32
	}
	cases := []struct {
		name    string
		outer   string
		shifted sample
	}{
		{
			name:    "rotate-90-origin-0-0",
			outer:   "transform:rotate(90deg);transform-origin:0 0",
			shifted: sample{transformed: [2]int32{280, 212}, plain: [2]int32{365, 175}},
		},
		{
			name:    "rotate-90-default-origin",
			outer:   "transform:rotate(90deg)",
			shifted: sample{transformed: [2]int32{415, 167}, plain: [2]int32{365, 175}},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// Transformed ancestor: the inner must paint at the shifted point.
			tr := newHeadlessBrowser(t)
			tr.load("nested-"+tc.name, nestedTransformPage(tc.outer))
			trImg := tr.rasterize("nested-" + tc.name)
			if !headlessNear(headlessPixelAt(trImg, tc.shifted.transformed[0], tc.shifted.transformed[1]),
				sdl.Color{R: 40, G: 40, B: 220, A: 255}, 8) {
				t.Fatalf("%s: the inner did not paint at the transformed point %v (%v)",
					tc.name, tc.shifted.transformed,
					headlessPixelAt(trImg, tc.shifted.transformed[0], tc.shifted.transformed[1]))
			}
			// The child must not stay at its untransformed point under the
			// transform: that point is either paper white or covered by the
			// ancestor's own paint, never the child's blue.
			if headlessNear(headlessPixelAt(trImg, tc.shifted.plain[0], tc.shifted.plain[1]),
				sdl.Color{R: 40, G: 40, B: 220, A: 255}, 8) {
				t.Fatalf("%s: the transformed inner still painted at its untransformed point %v (%v)",
					tc.name, tc.shifted.plain,
					headlessPixelAt(trImg, tc.shifted.plain[0], tc.shifted.plain[1]))
			}

			// Untransformed ancestor: the inner paints in its own place, so the
			// transformed-only point is paper white.
			pl := newHeadlessBrowser(t)
			pl.load("nested-"+tc.name+"-plain", nestedTransformPage(""))
			plImg := pl.rasterize("nested-" + tc.name + "-plain")
			if !headlessNear(headlessPixelAt(plImg, tc.shifted.plain[0], tc.shifted.plain[1]),
				sdl.Color{R: 40, G: 40, B: 220, A: 255}, 8) {
				t.Fatalf("%s: the untransformed inner did not paint at %v (%v)",
					tc.name, tc.shifted.plain,
					headlessPixelAt(plImg, tc.shifted.plain[0], tc.shifted.plain[1]))
			}
			if headlessNear(headlessPixelAt(plImg, tc.shifted.transformed[0], tc.shifted.transformed[1]),
				sdl.Color{R: 40, G: 40, B: 220, A: 255}, 8) {
				t.Fatalf("%s: the untransformed inner painted at the transformed-only point %v (%v)",
					tc.name, tc.shifted.transformed,
					headlessPixelAt(plImg, tc.shifted.transformed[0], tc.shifted.transformed[1]))
			}
		})
	}
}
