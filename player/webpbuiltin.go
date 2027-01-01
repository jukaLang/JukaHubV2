package main

// webp_go.go — the picture formats Go decodes, in process.
//
// SDL_image reaches WebP through libwebp and libwebpdemux, loaded at run time:
// this project's Windows SDL2_image.dll looks for libwebpdemux-2.dll, which the
// release archive does not ship, and stock Smart Pro firmware has no libwebp at
// all. Neither is a reason for a page's pictures to stay blank, so the browser's
// picture path falls back to Go's own decoders (golang.org/x/image/webp adds
// WebP to image.Decode) whenever SDL_image refuses the bytes, and the same
// fallback serves the image viewer, chat pictures and covers that decode
// through image.Decode.
//
// The header is read first: a 2 KB WebP can declare a 20000×20000 canvas, and
// it must be refused before a pixel is allocated.

import (
	"bytes"
	"fmt"
	"image"
	"image/draw"

	_ "github.com/gen2brain/gav1d/avif" // AVIF for image.Decode and image.DecodeConfig
	"github.com/veandco/go-sdl2/sdl"
	_ "golang.org/x/image/webp" // WebP for image.Decode and image.DecodeConfig
)

// webGoImage decodes PNG, JPEG, GIF or WebP bytes with Go's decoders. maxPixels
// > 0 refuses a canvas larger than that before anything is allocated.
func webGoImage(data []byte, maxPixels int64) (image.Image, error) {
	if len(data) == 0 {
		return nil, fmt.Errorf("no picture data")
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	if cfg.Width <= 0 || cfg.Height <= 0 {
		return nil, fmt.Errorf("the picture declares no size")
	}
	if maxPixels > 0 && int64(cfg.Width)*int64(cfg.Height) > maxPixels {
		return nil, fmt.Errorf("the picture is %dx%d, over the %d-pixel decode limit", cfg.Width, cfg.Height, maxPixels)
	}
	picture, _, err := image.Decode(bytes.NewReader(data))
	return picture, err
}

// webBuiltinDecodes reports whether Go's decoders read these bytes as an image. It
// is how the WebP capability probe answers without SDL.
func webBuiltinDecodes(data []byte) bool {
	_, err := webGoImage(data, 0)
	return err == nil
}

// webSurfaceFromImage copies a decoded picture into an ABGR8888 surface, the
// format the reader's pictures, its box filter and its texture upload all use.
// ABGR8888 stores its bytes as R, G, B, A on a little-endian machine, which is
// exactly image.RGBA's layout, so the pixels are copied row by row.
func webSurfaceFromImage(pic image.Image) *sdl.Surface {
	if pic == nil {
		return nil
	}
	b := pic.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return nil
	}
	rgba, ok := pic.(*image.RGBA)
	if !ok {
		rgba = image.NewRGBA(image.Rect(0, 0, w, h))
		// draw.Src copies exactly what a per-pixel Set gives, through the
		// standard library's fast paths for a JPEG's YCbCr.
		draw.Draw(rgba, rgba.Bounds(), pic, b.Min, draw.Src)
	}
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, int32(w), int32(h), 32, uint32(sdl.PIXELFORMAT_ABGR8888))
	if err != nil || surface == nil {
		return nil
	}
	if surface.MustLock() {
		surface.Lock()
	}
	pixels := surface.Pixels()
	pitch := int(surface.Pitch)
	row := w * 4
	if len(pixels) < pitch*h {
		surface.Free()
		return nil
	}
	for y := 0; y < h; y++ {
		src := rgba.Pix[y*rgba.Stride : y*rgba.Stride+row]
		copy(pixels[y*pitch:y*pitch+row], src)
	}
	if surface.MustLock() {
		surface.Unlock()
	}
	return surface
}

// webGoSurface decodes bytes into an ABGR8888 surface, or nil when they are not
// a picture this build can read.
func webGoSurface(data []byte, maxPixels int64) *sdl.Surface {
	pic, err := webGoImage(data, maxPixels)
	if err != nil {
		return nil
	}
	return webSurfaceFromImage(pic)
}

// webGoTexture decodes bytes into a texture, for the render path SDL_image
// could not open (a WebP on a machine without libwebp).
func webGoTexture(r *sdl.Renderer, data []byte, maxPixels int64) *sdl.Texture {
	surface := webGoSurface(data, maxPixels)
	if surface == nil {
		return nil
	}
	defer surface.Free()
	tex, err := r.CreateTextureFromSurface(surface)
	if err != nil {
		return nil
	}
	return tex
}

// webPicturePixelLimit is the pixel cap a page's picture decodes against: the
// handset tune's when it has one, the shared image-decoder limit otherwise.
func webPicturePixelLimit() int64 {
	if n := webTuneNow().MaxPixels; n > 0 {
		return n
	}
	return imageDecodeMaxPixels()
}
