package main

// bootlogoimage.go — the user's own boot logo (ROADMAP_LOG.md, TortOS).
//
// With an image file beside the app (boot-logo.png, .jpg, .jpeg, .webp or
// .gif), or a path in variables.Custom.bootLogoImage, the boot animation
// draws that picture in place of the JukaHub tile. The picture is fitted
// inside the logo's square, keeping its aspect ratio, and the wordmark,
// progress line and styles stay as they are. Without a file, or when the file
// cannot be read or is too large, the built-in mark shows as before. About and
// the top bar always keep the built-in mark.
//
// The file is read once per boot (bootLogoCustomLoad) and the textures built
// from it are owned by the boot's renderer and freed when the boot ends.

import (
	"image"
	"image/draw"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"

	_ "golang.org/x/image/webp" // WebP for image.Decode and image.DecodeConfig

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// bootLogoCustomKey is the Custom setting that names a picture to use.
	bootLogoCustomKey = "bootLogoImage"
	// bootLogoCustomMaxBytes bounds the picture file, like the boot logo
	// installer's own limit (bootLogoMaxBytes).
	bootLogoCustomMaxBytes = 8 << 20
	// bootLogoCustomMinSide and bootLogoCustomMaxSide bound each side of the
	// picture, so a broken file header cannot ask for an enormous decode.
	bootLogoCustomMinSide = 16
	bootLogoCustomMaxSide = 4096
	// bootLogoCustomMaxTexSide is the largest side of the texture kept for the
	// falling logo (the "big" artwork a style draws while zoomed in).
	bootLogoCustomMaxTexSide = 512
)

// bootLogoCustomNames are the file names looked for beside the app, in order.
var bootLogoCustomNames = [...]string{
	"boot-logo.png",
	"boot-logo.jpg",
	"boot-logo.jpeg",
	"boot-logo.webp",
	"boot-logo.gif",
}

// bootLogoCustomPath returns the picture file for config, or "" for the
// built-in mark. A path named in variables.Custom.bootLogoImage wins; without
// one, the first bootLogoCustomNames file beside the executable (or in the
// working folder) is used.
func bootLogoCustomPath(config *Config) string {
	configured := ""
	if config != nil {
		configured = strings.TrimSpace(customStringOr(config.Variables.Custom, bootLogoCustomKey, ""))
	}
	dirs := []string{exeDir()}
	if cwd, err := os.Getwd(); err == nil && cwd != "" {
		dirs = append(dirs, cwd)
	}
	return bootLogoCustomFind(configured, dirs)
}

// customStringOr reads a string Custom setting, or def when it is missing or
// another type.
func customStringOr(m map[string]any, key, def string) string {
	if v, ok := m[key].(string); ok {
		return v
	}
	return def
}

// bootLogoCustomFind picks the picture: configured (resolved against the
// working folder, then each dir) when set, else the first bootLogoCustomNames
// file in dirs. Only a regular readable file is returned. Pure file lookups,
// so a test can point it at a temporary folder.
func bootLogoCustomFind(configured string, dirs []string) string {
	isFile := func(p string) bool {
		fi, err := os.Stat(p)
		return err == nil && fi.Mode().IsRegular()
	}
	if configured != "" {
		if isFile(configured) {
			return configured
		}
		for _, d := range dirs {
			if d == "" {
				continue
			}
			if p := filepath.Join(d, configured); isFile(p) {
				return p
			}
		}
		return ""
	}
	for _, d := range dirs {
		if d == "" {
			continue
		}
		for _, name := range bootLogoCustomNames {
			if p := filepath.Join(d, name); isFile(p) {
				return p
			}
		}
	}
	return ""
}

// bootLogoCustomDecode reads and decodes path into an NRGBA whose bounds
// start at the origin. Nil when the file is missing, too large, not an image
// this build can read, or outside the side limits.
func bootLogoCustomDecode(path string) *image.NRGBA {
	if path == "" {
		return nil
	}
	fi, err := os.Stat(path)
	if err != nil || !fi.Mode().IsRegular() || fi.Size() <= 0 || fi.Size() > bootLogoCustomMaxBytes {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer f.Close()
	cfg, _, err := image.DecodeConfig(f)
	if err != nil {
		return nil
	}
	if cfg.Width < bootLogoCustomMinSide || cfg.Height < bootLogoCustomMinSide ||
		cfg.Width > bootLogoCustomMaxSide || cfg.Height > bootLogoCustomMaxSide {
		return nil
	}
	if _, err := f.Seek(0, 0); err != nil {
		return nil
	}
	img, _, err := image.Decode(f)
	if err != nil {
		return nil
	}
	b := img.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 {
		return nil
	}
	if n, ok := img.(*image.NRGBA); ok && n.Rect.Min == (image.Point{}) {
		return n
	}
	dst := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(dst, dst.Bounds(), img, b.Min, draw.Src)
	return dst
}

// bootLogoCustomLoad returns the decoded picture for config, or nil for the
// built-in mark. It logs which file is used so a report can tell why the
// boot looks one way or the other.
func bootLogoCustomLoad(config *Config) *image.NRGBA {
	path := bootLogoCustomPath(config)
	if path == "" {
		return nil
	}
	src := bootLogoCustomDecode(path)
	if src == nil {
		logInfo("startup", "boot logo: cannot read %s, using the built-in mark", path)
		return nil
	}
	logInfo("startup", "boot logo: using %s", path)
	return src
}

// bootLogoCustomResample scales src to w×h with the same alpha-weighted box
// filter brandResample uses (brandlogo.go), without forcing a square — so a
// picture that is not square keeps its aspect ratio when fitted.
func bootLogoCustomResample(src *image.NRGBA, w, h int) *image.NRGBA {
	dst := image.NewNRGBA(image.Rect(0, 0, w, h))
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if w <= 0 || h <= 0 || sw <= 0 || sh <= 0 {
		return dst
	}
	cols := make([]float64, sh*w*4)
	sx := float64(sw) / float64(w)
	for y := 0; y < sh; y++ {
		row := src.Pix[y*src.Stride:]
		for x := 0; x < w; x++ {
			x0, x1 := float64(x)*sx, float64(x+1)*sx
			acc := cols[(y*w+x)*4:][:4]
			for i := int(x0); i < sw && float64(i) < x1; i++ {
				wt := math.Min(x1, float64(i+1)) - math.Max(x0, float64(i))
				if wt <= 0 {
					continue
				}
				p := row[i*4:][:4]
				a := float64(p[3]) * wt
				acc[0] += float64(p[0]) * a
				acc[1] += float64(p[1]) * a
				acc[2] += float64(p[2]) * a
				acc[3] += a
			}
		}
	}
	sy := float64(sh) / float64(h)
	area := sx * sy
	for y := 0; y < h; y++ {
		y0, y1 := float64(y)*sy, float64(y+1)*sy
		out := dst.Pix[y*dst.Stride:]
		for x := 0; x < w; x++ {
			var r, g, b, a float64
			for j := int(y0); j < sh && float64(j) < y1; j++ {
				wt := math.Min(y1, float64(j+1)) - math.Max(y0, float64(j))
				if wt <= 0 {
					continue
				}
				c := cols[(j*w+x)*4:][:4]
				r += c[0] * wt
				g += c[1] * wt
				b += c[2] * wt
				a += c[3] * wt
			}
			o := x * 4
			if a > 0 {
				out[o] = uint8(math.Min(255, math.Round(r/a)))
				out[o+1] = uint8(math.Min(255, math.Round(g/a)))
				out[o+2] = uint8(math.Min(255, math.Round(b/a)))
			}
			out[o+3] = uint8(math.Min(255, math.Round(a/area)))
		}
	}
	return dst
}

// bootLogoCustomSquare fits src inside a side×side transparent square,
// centred, keeping its aspect ratio. The boot draws the artwork in a square
// rect, so this is what lets a wide or tall picture show without stretching.
func bootLogoCustomSquare(src *image.NRGBA, side int) *image.NRGBA {
	out := image.NewNRGBA(image.Rect(0, 0, side, side))
	if src == nil || side <= 0 {
		return out
	}
	sw, sh := src.Rect.Dx(), src.Rect.Dy()
	if sw <= 0 || sh <= 0 {
		return out
	}
	w, h := side, side
	if sw > sh {
		h = int(math.Round(float64(side) * float64(sh) / float64(sw)))
	} else if sh > sw {
		w = int(math.Round(float64(side) * float64(sw) / float64(sh)))
	}
	if w < 1 {
		w = 1
	}
	if h < 1 {
		h = 1
	}
	fit := src
	if w != sw || h != sh {
		fit = bootLogoCustomResample(src, w, h)
	}
	ox, oy := (side-w)/2, (side-h)/2
	for y := 0; y < h; y++ {
		copy(out.Pix[(oy+y)*out.Stride+ox*4:], fit.Pix[y*fit.Stride:y*fit.Stride+w*4])
	}
	return out
}

// bootLogoCustomMaxDim is the larger side of src, or 0 for nil.
func bootLogoCustomMaxDim(src *image.NRGBA) int {
	if src == nil {
		return 0
	}
	return max(src.Rect.Dx(), src.Rect.Dy())
}

// bootLogoCustomArt is the square artwork at up to bootLogoCustomMaxTexSide,
// the "big" texture a falling logo draws while zoomed in.
func bootLogoCustomArt(src *image.NRGBA) *image.NRGBA {
	side := bootLogoCustomMaxDim(src)
	if side > bootLogoCustomMaxTexSide {
		side = bootLogoCustomMaxTexSide
	}
	if side <= 0 {
		return nil
	}
	return bootLogoCustomSquare(src, side)
}

// bootLogoCustomCache holds the textures built from the user's picture, one
// per size, for the boot's renderer. It is touched on the render thread only
// and freed when the boot ends.
var bootLogoCustomCache struct {
	owner   *sdl.Renderer
	entries []brandLogoEntry
}

// bootLogoCustomTexture is the fitted picture at size×size for renderer, built
// on first use of that size. Nil when the picture is nil or the renderer
// refuses the texture.
func bootLogoCustomTexture(renderer *sdl.Renderer, src *image.NRGBA, size int32) *sdl.Texture {
	if renderer == nil || src == nil || size <= 0 {
		return nil
	}
	c := &bootLogoCustomCache
	if c.owner != renderer {
		// Textures built for another renderer were freed with it.
		c.owner = renderer
		c.entries = c.entries[:0]
	}
	for _, e := range c.entries {
		if e.size == size {
			return e.tex
		}
	}
	tex := brandLogoUpload(renderer, bootLogoCustomSquare(src, int(size)))
	if tex == nil {
		return nil
	}
	if len(c.entries) >= brandLogoMaxSizes {
		_ = c.entries[0].tex.Destroy()
		copy(c.entries, c.entries[1:])
		c.entries = c.entries[:len(c.entries)-1]
	}
	c.entries = append(c.entries, brandLogoEntry{size: size, tex: tex})
	return tex
}

// bootLogoCustomRelease frees the settled picture's textures. The boot calls
// it on the render thread before its renderer goes away.
func bootLogoCustomRelease() {
	c := &bootLogoCustomCache
	for _, e := range c.entries {
		if e.tex != nil {
			_ = e.tex.Destroy()
		}
	}
	c.owner = nil
	c.entries = c.entries[:0]
}
