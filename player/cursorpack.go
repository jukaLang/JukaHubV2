package main

// cursorpack.go — the pointer's artwork packs.
//
// Settings → Controls → Cursor pack picks one. Until this file existed the
// choice was stored and never read, so "Blossom" looked exactly like "Default"
// and neither changed the pointer; the arrow was the 12×13 bitmap in
// virtualcursor.go blown up two pixels at a time, which is why it looked
// pixellated next to the drawing it was over.
//
// A pack is vector artwork (the designer's SVGs, kept beside this file). Each
// frame is rasterised once, in process, by the reader's own SVG renderer
// (webpage_svg.go) at twice the size it is drawn at, uploaded as one texture
// and drawn with linear filtering — no bitmap pixels to see, and it stays
// crisp at any panel size.
//
// The frames are what a desktop pointer uses:
//
//	cursor.svg     the arrow, over nothing
//	point.svg      the pointing hand, over a control
//	pointClick.svg the hand with its click mark, while A is held over a control
//
// The click mark is part of the artwork, so the pointer does not change colour
// when it is pressed (it used to turn blue, which hid the sprite's own mark).
//
// grabOpenHand.svg and grabFullyClosed.svg are the designer's grab frames,
// shipped for the drag gesture the pointer does not draw yet; the hand above
// stands in until it does.

import (
	"bytes"
	"embed"
	"image"
	"image/png"
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

//go:embed cursorsprites/blossom/*.svg
var cursorSpriteFS embed.FS

const (
	// cursorPackDefaultName is the pack that draws the bitmap icons in
	// cursoricons.go. The stored value for it is "default".
	cursorPackDefaultName = "default"
	// cursorPackBlossom is the pack value Settings writes.
	cursorPackBlossom = "blossom"
	// cursorPackH is the height a pack frame is drawn at, in logical pixels:
	// 16 rows at vcursorScale, which is the artwork's own size (about 32 px
	// tall). Smaller lost the outlined fingers; larger covers what it points
	// at on the 720p panel.
	cursorPackH = 16 * vcursorScale
	// cursorPackAlpha is the alpha a frame's hot spot is looked for at: faint
	// anti-aliased edges are not the tip of anything.
	cursorPackAlpha = 128
	// cursorPackMaxSide bounds one rasterised frame (the artwork is ~30 px).
	cursorPackMaxSide = 256
)

// cursorPackArt is one pack's frames, as paths in cursorSpriteFS.
type cursorPackArt struct {
	Name  string
	Idle  string
	Hover string
	Press string
}

// cursorPacks is every pack the app ships, by the value stored in Settings.
var cursorPacks = map[string]cursorPackArt{
	cursorPackBlossom: {
		Name:  "Blossom",
		Idle:  "cursorsprites/blossom/cursor.svg",
		Hover: "cursorsprites/blossom/point.svg",
		Press: "cursorsprites/blossom/pointClick.svg",
	},
}

// cursorPackName is the pack choice, "" for the default bitmap icons.
func cursorPackName(c *Config) string {
	value := cursorStoredValue(c, cursorPackKey)
	if value == "" || value == cursorPackDefaultName {
		return ""
	}
	if _, ok := cursorPacks[value]; !ok {
		return ""
	}
	return value
}

// cursorPackFrame is the frame a pack draws for the pointer's state: the click
// frame while A is held over a control, the hand over a control, the arrow
// otherwise. The click mark belongs to the hand that is over something: over
// empty page A presses nothing, so the pointer keeps its arrow (the desktop
// pointer does the same, and a mark that appears wherever A lands reads as if
// the page were being clicked). A dot or crosshair picked in Settings is not
// part of any pack, so it keeps its own icon (ok is false and the caller draws
// the bitmap).
func cursorPackFrame(art cursorPackArt, shape cursorShape, pressed bool) (string, bool) {
	switch {
	case shape != cursorArrow && shape != cursorHand:
		return "", false
	case shape == cursorHand && pressed:
		return art.Press, true
	case shape == cursorHand:
		return art.Hover, true
	}
	return art.Idle, true
}

// cursorPackImage rasterises one frame to a PNG at twice the size it is drawn.
// ok is false when the artwork is missing or the renderer declined it, in
// which case the pointer falls back to the bitmap icon rather than vanishing.
func cursorPackImage(path string) (pngBytes []byte, w, h int32, ok bool) {
	data, err := cursorSpriteFS.ReadFile(path)
	if err != nil || len(data) == 0 {
		return nil, 0, 0, false
	}
	// The frame's shape decides its width; rasterise it at the drawn height
	// and let the document's own aspect answer.
	out, meta, ok := webRasterizeSVG(data, webSVGOptions{H: cursorPackH})
	if !ok || len(out) == 0 {
		return nil, 0, 0, false
	}
	// meta is the document's intrinsic size in CSS px; the frame is drawn at
	// the pointer's height and its own aspect, which is what the hot spot is
	// scaled to next.
	iw, ih := float64(meta.W), float64(meta.H)
	if iw <= 0 || ih <= 0 {
		cfg, err := png.DecodeConfig(bytes.NewReader(out))
		if err != nil || cfg.Width <= 0 || cfg.Height <= 0 {
			return nil, 0, 0, false
		}
		// A document without an intrinsic size is drawn at the raster's own,
		// which the renderer made at twice the requested height.
		w, h = int32(cfg.Width)/webSVGRasterScaleInt, int32(cfg.Height)/webSVGRasterScaleInt
	} else {
		w = int32(math.Max(1, math.Round(cursorPackH*iw/ih)))
		h = cursorPackH
	}
	if w > cursorPackMaxSide || h > cursorPackMaxSide || w <= 0 || h <= 0 {
		return nil, 0, 0, false
	}
	return out, w, h, true
}

// cursorPackHotspot finds where the pointer's position sits on a frame: the
// first opaque pixel from the top, which is the arrow's tip on the arrow and
// the fingertip on the hand. It is in the frame's own pixels, so the caller
// scales it to whatever size the frame is drawn at.
func cursorPackHotspot(frame image.Image) (x, y int32, ok bool) {
	if frame == nil {
		return 0, 0, false
	}
	b := frame.Bounds()
	for row := b.Min.Y; row < b.Max.Y; row++ {
		for col := b.Min.X; col < b.Max.X; col++ {
			_, _, _, a := frame.At(col, row).RGBA()
			if a>>8 >= cursorPackAlpha {
				return int32(col - b.Min.X), int32(row - b.Min.Y), true
			}
		}
	}
	return 0, 0, false
}

// cursorPackTex is one frame's texture, ready to draw: its size in logical
// pixels and the hot spot in the same units. renderer is the one that made the
// texture: a texture cannot be drawn by another, so an entry built for a
// renderer that has gone is rebuilt rather than drawn into nothing.
type cursorPackTex struct {
	renderer   *sdl.Renderer
	tex        *sdl.Texture
	w, h       int32
	hotX, hotY int32
}

// cursorPackTextures caches frames by pack and frame path; a frame that could
// not be built is remembered too, so a broken sprite is not rasterised every
// frame. Textures belong to the renderer that built them, and the app keeps one
// for its whole run (the entries are dropped with it, cursorPackClearCache).
var cursorPackTextures = map[string]cursorPackTex{}

// cursorPackTexture is the texture for one frame at the size it is drawn, with
// its hot spot. ok is false when the frame cannot be drawn (no artwork, no
// renderer, a rasteriser that declined it), and the caller keeps the bitmap.
func cursorPackTexture(renderer *sdl.Renderer, path string) (cursorPackTex, bool) {
	if renderer == nil || path == "" {
		return cursorPackTex{}, false
	}
	if tex, ok := cursorPackTextures[path]; ok && tex.renderer == renderer {
		return tex, tex.tex != nil
	}
	pngBytes, w, h, ok := cursorPackImage(path)
	if !ok {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	pic, err := png.Decode(bytes.NewReader(pngBytes))
	if err != nil {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	hotX, hotY, ok := cursorPackHotspot(pic)
	if !ok {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	// The hot spot is in the raster's pixels; the frame is drawn at w×h.
	tw, th := int32(pic.Bounds().Dx()), int32(pic.Bounds().Dy())
	if tw <= 0 || th <= 0 {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	surface := webGoSurface(pngBytes, int64(cursorPackMaxSide*cursorPackMaxSide))
	if surface == nil {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	defer surface.Free()
	// Linear filtering on the way up is what keeps the vector crisp: the
	// raster is twice the drawn size, so the sampler has real pixels to blend.
	prev := sdl.GetHint(sdl.HINT_RENDER_SCALE_QUALITY)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, "linear")
	tex, err := renderer.CreateTextureFromSurface(surface)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, prev)
	if err != nil || tex == nil {
		cursorPackTextures[path] = cursorPackTex{}
		return cursorPackTex{}, false
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	out := cursorPackTex{
		renderer: renderer,
		tex:      tex,
		w:        w,
		h:        h,
		hotX:     cursorPackScaleHot(hotX, tw, w),
		hotY:     cursorPackScaleHot(hotY, th, h),
	}
	cursorPackTextures[path] = out
	return out, true
}

// webSVGRasterScaleInt is webpage_svg.go's raster scale as an integer, for
// the frame size maths above.
const webSVGRasterScaleInt = 2

// cursorPackScaleHot maps a hot spot from the raster's pixels to the drawn
// size.
func cursorPackScaleHot(hot, raster, drawn int32) int32 {
	if raster <= 0 {
		return 0
	}
	return int32(math.Round(float64(hot) * float64(drawn) / float64(raster)))
}

// cursorPackClearCache drops the frames' textures. Textures belong to the
// renderer, so this runs when the renderer goes away (as appicons does).
func cursorPackClearCache() {
	for key, tex := range cursorPackTextures {
		if tex.tex != nil {
			_ = tex.tex.Destroy()
		}
		delete(cursorPackTextures, key)
	}
}

// cursorPackAnchor is the hot spot a frame is drawn at. The click frame uses
// the hover frame's tip, scaled to its own drawn size: the click pose bends the
// finger, so its topmost pixel is the knuckle, not the fingertip. Anchoring
// that knuckle would move the whole hand when A is pressed; the hand stays
// where it was and only the finger's pose changes.
func cursorPackAnchor(renderer *sdl.Renderer, art cursorPackArt, frame string, tex cursorPackTex) (int32, int32) {
	if frame != art.Press || tex.w <= 0 || tex.h <= 0 {
		return tex.hotX, tex.hotY
	}
	hover, ok := cursorPackTexture(renderer, art.Hover)
	if !ok || hover.w <= 0 || hover.h <= 0 {
		return tex.hotX, tex.hotY
	}
	if hover.w == tex.w && hover.h == tex.h {
		return hover.hotX, hover.hotY
	}
	return int32(math.Round(float64(hover.hotX) * float64(tex.w) / float64(hover.w))),
		int32(math.Round(float64(hover.hotY) * float64(tex.h) / float64(hover.h)))
}

// cursorPackDraw draws the pack's frame for this state at the pointer, with its
// hot spot on the pointer's position. ok is false when the state is not a
// pack's to draw (a dot or crosshair icon, no pack, or no artwork yet), and the
// caller draws its bitmap icon instead.
func cursorPackDraw(renderer *sdl.Renderer, c *Config, shape cursorShape) bool {
	// shape is the shape over the element under the pointer (cursorShownShape);
	// vcursor.pressed is A, wherever it is held, and cursorPackFrame keeps the
	// click mark for the hand alone.
	name := cursorPackName(c)
	if name == "" {
		return false
	}
	art, ok := cursorPacks[name]
	if !ok {
		return false
	}
	frame, ok := cursorPackFrame(art, shape, vcursor.pressed)
	if !ok || frame == "" {
		return false
	}
	tex, ok := cursorPackTexture(renderer, frame)
	if !ok {
		return false
	}
	hotX, hotY := cursorPackAnchor(renderer, art, frame, tex)
	x := int32(math.Round(vcursor.x)) - hotX
	y := int32(math.Round(vcursor.y)) - hotY
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = renderer.Copy(tex.tex, nil, &sdl.Rect{X: x, Y: y, W: tex.w, H: tex.h})
	_ = renderer.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	return true
}
