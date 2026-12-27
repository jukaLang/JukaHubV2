package main

// imageaccent.go — a picture's dominant colour, shared by Settings → Theme &
// look → Match wallpaper (wallpaper_accent.go) and the Games library's box
// art accents (boxartaccent.go). Pure: it reads an already decoded image and
// draws nothing.

import (
	"image"
	"math"
	"sort"

	"github.com/veandco/go-sdl2/sdl"
)

// imageAccentSampleMax bounds the pixels read on each axis: a 4K picture is
// sampled about every 20th pixel, which is plenty for a dominant colour.
const imageAccentSampleMax = 160

type imageAccentBucket struct {
	score          float64
	count, r, g, b float64
}

// dominantImageColour picks the dominant colour of img. Pixels are grouped
// into coarse RGB buckets (four bits a channel) and weighted by how colourful
// they are, so a vivid subject wins over a large grey or black background; a
// picture with no colourful pixels falls back to its commonest colour.
// Transparent pixels are ignored. ok is false when the image has no opaque
// pixel.
func dominantImageColour(img image.Image) (sdl.Color, bool) {
	if img == nil {
		return sdl.Color{}, false
	}
	bounds := img.Bounds()
	w, h := bounds.Dx(), bounds.Dy()
	if w <= 0 || h <= 0 {
		return sdl.Color{}, false
	}
	stepX := 1
	if w > imageAccentSampleMax {
		stepX = (w + imageAccentSampleMax - 1) / imageAccentSampleMax
	}
	stepY := 1
	if h > imageAccentSampleMax {
		stepY = (h + imageAccentSampleMax - 1) / imageAccentSampleMax
	}
	buckets := map[uint16]*imageAccentBucket{}
	for y := bounds.Min.Y; y < bounds.Max.Y; y += stepY {
		for x := bounds.Min.X; x < bounds.Max.X; x += stepX {
			r, g, b, a := img.At(x, y).RGBA()
			if a>>8 < 128 {
				continue
			}
			r8, g8, b8 := uint8(r>>8), uint8(g>>8), uint8(b>>8)
			key := uint16(r8>>4)<<8 | uint16(g8>>4)<<4 | uint16(b8>>4)
			bk := buckets[key]
			if bk == nil {
				bk = &imageAccentBucket{}
				buckets[key] = bk
			}
			maxc := math.Max(float64(r8), math.Max(float64(g8), float64(b8)))
			minc := math.Min(float64(r8), math.Min(float64(g8), float64(b8)))
			sat := 0.0
			if maxc > 0 {
				sat = (maxc - minc) / maxc
			}
			// Colorful pixels count more; a grey pixel still counts a little
			// so a black-and-white picture gets its commonest tone.
			weight := 0.25 + 4*sat
			bk.score += weight
			bk.count++
			bk.r += float64(r8)
			bk.g += float64(g8)
			bk.b += float64(b8)
		}
	}
	if len(buckets) == 0 {
		return sdl.Color{}, false
	}
	// Sort the bucket keys so a near tie is deterministic.
	keys := make([]uint16, 0, len(buckets))
	for k := range buckets {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	bestKey, bestScore := keys[0], -1.0
	for _, k := range keys {
		if s := buckets[k].score; s > bestScore {
			bestScore = s
			bestKey = k
		}
	}
	best := buckets[bestKey]
	return sdl.Color{
		R: uint8(math.Round(best.r / best.count)),
		G: uint8(math.Round(best.g / best.count)),
		B: uint8(math.Round(best.b / best.count)),
		A: 255,
	}, true
}
