package main

// imagetheme.go — build a JukaHub theme from an image. A median cut reduces
// the picture to sixteen colours; they are then sorted by brightness and
// assigned to the roles themeloader.go understands. The maths is pure and the
// CLI writes a theme file that the gallery can load directly.

import (
	"encoding/json"
	"errors"
	"fmt"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const themeSampleMax = 16000

type themeColor struct{ R, G, B int }

func (c themeColor) hex() string {
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		if v > 255 {
			return 255
		}
		return v
	}
	return fmt.Sprintf("#%02x%02x%02x", clamp(c.R), clamp(c.G), clamp(c.B))
}

func (c themeColor) luma() float64 {
	return 0.2126*float64(c.R) + 0.7152*float64(c.G) + 0.0722*float64(c.B)
}

// sampleThemeColors walks a regular grid over the image, so a huge wallpaper
// costs the same as a small thumbnail and each pixel has equal weight.
func sampleThemeColors(img image.Image, max int) []themeColor {
	bounds := img.Bounds()
	if bounds.Empty() {
		return nil
	}
	if max <= 0 {
		max = themeSampleMax
	}
	w, h := int64(bounds.Dx()), int64(bounds.Dy())
	n := int64(max)
	if w*h < n {
		n = w * h
	}
	if n <= 0 {
		return nil
	}
	// A stratified grid over the bounds, rather than stepping through every
	// pixel: image.Uniform reports bounds of ±1e9, which would otherwise take
	// effectively forever. Keep the grid close to square so both axes are
	// sampled, and use int64 maths for very large canvases.
	cols := int64(math.Sqrt(float64(n) * float64(w) / float64(h)))
	if cols < 1 {
		cols = 1
	}
	if cols > n {
		cols = n
	}
	rows := (n + cols - 1) / cols
	out := make([]themeColor, 0, n)
	for r := int64(0); r < rows; r++ {
		y := bounds.Min.Y + int(r*h/rows)
		for c := int64(0); c < cols; c++ {
			x := bounds.Min.X + int(c*w/cols)
			red, green, blue, _ := img.At(x, y).RGBA()
			out = append(out, themeColor{R: int(red >> 8), G: int(green >> 8), B: int(blue >> 8)})
		}
	}
	return out
}

type themeBox struct{ colors []themeColor }

// widestChannel returns the channel with the largest spread and that spread.
func (b themeBox) widestChannel() (int, int) {
	if len(b.colors) == 0 {
		return 0, 0
	}
	min, max := [3]int{256, 256, 256}, [3]int{-1, -1, -1}
	for _, c := range b.colors {
		values := [3]int{c.R, c.G, c.B}
		for ch := 0; ch < 3; ch++ {
			if values[ch] < min[ch] {
				min[ch] = values[ch]
			}
			if values[ch] > max[ch] {
				max[ch] = values[ch]
			}
		}
	}
	best, span := 0, max[0]-min[0]
	for ch := 1; ch < 3; ch++ {
		if s := max[ch] - min[ch]; s > span {
			best, span = ch, s
		}
	}
	return best, span
}

func (b themeBox) average() themeColor {
	if len(b.colors) == 0 {
		return themeColor{}
	}
	sum := themeColor{}
	for _, c := range b.colors {
		sum.R += c.R
		sum.G += c.G
		sum.B += c.B
	}
	n := len(b.colors)
	return themeColor{R: sum.R / n, G: sum.G / n, B: sum.B / n}
}

// medianCutPalette repeatedly splits the box with the widest colour spread
// at its median. It returns at most count colours, sorted dark to light.
func medianCutPalette(colors []themeColor, count int) []themeColor {
	if len(colors) == 0 || count <= 0 {
		return nil
	}
	boxes := []themeBox{{colors: append([]themeColor(nil), colors...)}}
	for len(boxes) < count {
		best, span, widest := -1, -1, 0
		for i, box := range boxes {
			if len(box.colors) < 2 {
				continue
			}
			ch, s := box.widestChannel()
			if s > span {
				best, span, widest = i, s, ch
			}
		}
		if best < 0 || span <= 0 {
			break
		}
		box := boxes[best]
		sort.SliceStable(box.colors, func(i, j int) bool {
			values := [2][3]int{{box.colors[i].R, box.colors[i].G, box.colors[i].B}, {box.colors[j].R, box.colors[j].G, box.colors[j].B}}
			return values[0][widest] < values[1][widest]
		})
		mid := len(box.colors) / 2
		boxes = append(boxes[:best], boxes[best+1:]...)
		boxes = append(boxes, themeBox{box.colors[:mid]}, themeBox{box.colors[mid:]})
	}
	palette := make([]themeColor, 0, len(boxes))
	for _, box := range boxes {
		palette = append(palette, box.average())
	}
	sort.SliceStable(palette, func(i, j int) bool {
		li, lj := palette[i].luma(), palette[j].luma()
		if li != lj {
			return li < lj
		}
		if palette[i].R != palette[j].R {
			return palette[i].R < palette[j].R
		}
		if palette[i].G != palette[j].G {
			return palette[i].G < palette[j].G
		}
		return palette[i].B < palette[j].B
	})
	return palette
}

// themeHue returns a colour's hue in degrees and its saturation in 0..1.
func themeHue(c themeColor) (float64, float64) {
	r, g, b := float64(c.R)/255, float64(c.G)/255, float64(c.B)/255
	max, min := math.Max(r, math.Max(g, b)), math.Min(r, math.Min(g, b))
	delta := max - min
	if delta == 0 {
		return 0, 0
	}
	var hue float64
	switch max {
	case r:
		hue = math.Mod((g-b)/delta, 6)
	case g:
		hue = (b-r)/delta + 2
	default:
		hue = (r-g)/delta + 4
	}
	hue *= 60
	if hue < 0 {
		hue += 360
	}
	return hue, delta / max
}

// themeHueDistance is the shorter way around the colour wheel.
func themeHueDistance(a, b float64) float64 {
	d := math.Abs(a - b)
	if d > 180 {
		d = 360 - d
	}
	return d
}

// pickHue finds the most saturated colour near a hue, falling back to a
// neutral when an image has no colour to give.
func pickHue(palette []themeColor, target float64, fallback themeColor) themeColor {
	best, score := fallback, -1.0
	for _, c := range palette {
		hue, sat := themeHue(c)
		if sat < 0.18 {
			continue
		}
		s := sat * (1 - themeHueDistance(hue, target)/180)
		if s > score {
			best, score = c, s
		}
	}
	return best
}

// themeFromImage assigns sixteen median-cut colours to the theme roles. Text
// and background are clamped to readable extremes when the source image is
// all one tone, so a plain screenshot still produces a usable theme.
func themeFromImage(img image.Image, name string) themeFile {
	palette := medianCutPalette(sampleThemeColors(img, themeSampleMax), 16)
	if len(palette) == 0 {
		palette = []themeColor{{R: 15, G: 17, B: 21}, {R: 232, G: 238, B: 252}}
	}
	for len(palette) < 16 {
		palette = append(palette, palette[len(palette)-1])
	}
	light := palette[len(palette)-1]
	if light.luma() < 150 {
		light = themeColor{R: 232, G: 238, B: 252}
	}
	dark := palette[0]
	if dark.luma() > 90 {
		dark = themeColor{R: 15, G: 17, B: 21}
	}
	return themeFile{
		Name:          strings.TrimSpace(name),
		Background:    dark.hex(),
		Overlay:       palette[1].hex(),
		Surface:       palette[2].hex(),
		SurfaceAlt:    palette[3].hex(),
		SurfaceRaised: palette[4].hex(),
		ButtonColor:   palette[5].hex(),
		InputColor:    palette[6].hex(),
		BorderSubtle:  palette[7].hex(),
		BorderDefault: palette[8].hex(),
		BorderFocus:   pickHue(palette, 270, palette[9]).hex(),
		TextPrimary:   light.hex(),
		TextSecondary: palette[len(palette)-2].hex(),
		TextTertiary:  palette[len(palette)-3].hex(),
		LabelColor:    palette[len(palette)-4].hex(),
		Success:       pickHue(palette, 120, palette[10]).hex(),
		Warning:       pickHue(palette, 45, palette[11]).hex(),
		Danger:        pickHue(palette, 0, palette[12]).hex(),
		Info:          pickHue(palette, 210, palette[13]).hex(),
	}
}

// imageThemeRoles lists the colour roles, for a CLI sanity check and for the
// builder to show what an import will change.
func imageThemeRoles(theme themeFile) map[string]string {
	return map[string]string{
		"background": theme.Background, "buttonColor": theme.ButtonColor,
		"labelColor": theme.LabelColor, "inputColor": theme.InputColor,
		"surface": theme.Surface, "surfaceAlt": theme.SurfaceAlt,
		"surfaceRaised": theme.SurfaceRaised, "textPrimary": theme.TextPrimary,
		"textSecondary": theme.TextSecondary, "textTertiary": theme.TextTertiary,
		"borderSubtle": theme.BorderSubtle, "borderDefault": theme.BorderDefault,
		"borderFocus": theme.BorderFocus, "success": theme.Success,
		"warning": theme.Warning, "danger": theme.Danger,
		"info": theme.Info, "overlay": theme.Overlay,
	}
}

// themeFromImageFile decodes a picture and builds a theme from it. The UI
// file picker hands us a path; the CLI and the button share this one route so
// they cannot disagree about what a theme looks like.
func themeFromImageFile(path, name string) (themeFile, error) {
	f, err := os.Open(path)
	if err != nil {
		return themeFile{}, err
	}
	img, _, err := image.Decode(f)
	_ = f.Close()
	if err != nil {
		return themeFile{}, fmt.Errorf("not a supported image: %w", err)
	}
	theme := themeFromImage(img, name)
	if !imageThemeValid(theme) {
		return themeFile{}, errors.New("the image produced an invalid theme")
	}
	return theme, nil
}

// imageThemeValid checks every role is a six-digit hex colour before a theme
// is written, so a bad input image cannot produce a file the loader rejects.
func imageThemeValid(theme themeFile) bool {
	for _, value := range imageThemeRoles(theme) {
		if len(value) != 7 || value[0] != '#' {
			return false
		}
		for _, c := range value[1:] {
			if !strings.ContainsRune("0123456789abcdef", c) {
				return false
			}
		}
	}
	return true
}

// handleThemeFromImageCommand handles
// `JukaHub --theme-from-image <image> <out.json> [name]`.
func handleThemeFromImageCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--theme-from-image" {
		return false, 0
	}
	if len(args) < 3 || len(args) > 4 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --theme-from-image <image> <out.json> [name]")
		return true, 2
	}
	name := filepath.Base(args[1])
	if len(args) == 4 {
		name = args[3]
	}
	theme, err := themeFromImageFile(args[1], name)
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: theme from image:", err)
		return true, 1
	}
	data, err := json.MarshalIndent(theme, "", "  ")
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: theme from image:", err)
		return true, 1
	}
	if err := AtomicWrite(args[2], data, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: theme from image:", err)
		return true, 1
	}
	return true, 0
}
