package main

// webpage_icons.go — mask-image icon boxes (Wikipedia's Minerva skin and the
// icon-only buttons built the same way).
//
// An icon-only button often has no text of its own: an empty
// `<span class="icon">` with `display: inline-block`, a declared width and
// height, a background colour and a `mask-image` whose shape cuts the colour
// into the icon. The parser only made runs from text and pictures, so such a
// span laid out nothing: its box collapsed and the button showed a blank or
// its screen-reader label instead of the icon. The span now becomes an inline
// image box (or a sized block when it is a flex item) whose paint fills the
// box with the background colour and masks it with the element's mask stack
// through the same mask engine layers use.

import (
	"crypto/sha1"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// webIconPaint is one mask-image icon: the mask stack, the colour that fills
// it, the element's opacity and the CSS-to-layout scale. It is prepared at
// layout time (emitImageBox) and painted by webDrawIcon.
type webIconPaint struct {
	Mask    webMaskSpec
	Fill    sdl.Color
	Opacity float64
	Scale   float64
	// Key is the texture-cache key of the painted icon, computed once per
	// box: the mask image addresses, geometry, mode and fill colour all take
	// part in it.
	Key string
}

// webIconStyle reports an empty inline-block box that paints a masked icon:
// inline-block display, a definite box, a mask-image and a paint to fill it.
func webIconStyle(st *webStyle) bool {
	if st == nil || st.Hidden || st.Invisible || st.DisplayContents {
		return false
	}
	if !st.DisplayInlineBlock || !st.HasMask {
		return false
	}
	if st.Width <= 0 && st.WidthPct <= 0 && st.MinWidth <= 0 {
		return false
	}
	if st.Height <= 0 && st.MinHeight <= 0 {
		return false
	}
	return st.MaskLayerCount > 0 || st.MaskLayer.Image != "" || st.MaskLayer.HasGradient
}

// webIconFill is the colour an icon's mask cuts out: the element's background
// colour, its gradient's average, or its text colour (currentColor).
func webIconFill(st webStyle, doc *webDocument) sdl.Color {
	if st.HasBg && st.Background.A > 0 {
		return st.Background
	}
	if st.HasGradient && st.Gradient != nil {
		return webGradientAverage(*st.Gradient)
	}
	fill := webCurrentColor(st, doc)
	if fill.A == 0 {
		fill.A = 255
	}
	return fill
}

// webIconBlock builds the image block a masked icon paints through.
func webIconBlock(st webStyle, doc *webDocument) *webBlock {
	if !webIconStyle(&st) {
		return nil
	}
	spec, ok := webMaskSpecFor(&st)
	if !ok {
		return nil
	}
	icon := &webIconPaint{Mask: spec, Fill: webIconFill(st, doc), Opacity: webPaintOpacity(st), Scale: 1}
	// The style's width, height, vertical-align and link reach the image
	// layout; its background is the icon's ink, not a box fill, so
	// emitImageBox skips the surface paint for an icon block.
	return &webBlock{Image: true, Style: st, Icon: icon}
}

// webFloatMask returns the mask stack of a layer's element, if any.
func webMaskSpecFor(st *webStyle) (webMaskSpec, bool) {
	var spec webMaskSpec
	if st == nil || !st.HasMask {
		return spec, false
	}
	add := func(layer webBackgroundLayerStyle, mode string, comp int) {
		if spec.count >= webMaxMaskLayers {
			return
		}
		if layer.Image == "" && (!layer.HasGradient || layer.Gradient == nil) {
			return
		}
		if mode == "" {
			mode = "alpha"
		}
		spec.layers[spec.count] = layer
		spec.modes[spec.count] = mode
		spec.composites[spec.count] = comp
		spec.count++
	}
	if st.MaskLayerCount > 0 {
		for i := 0; i < st.MaskLayerCount && i < webMaxMaskLayers; i++ {
			add(st.MaskLayers[i], st.MaskModes[i], st.MaskComposites[i])
		}
	} else {
		add(st.MaskLayer, st.MaskMode, webMaskCompositeAdd)
	}
	if spec.count == 0 {
		return spec, false
	}
	return spec, true
}

// webIconCacheKey names the painted texture of one icon box.
func webIconCacheKey(icon *webIconPaint, w, h int32) string {
	var b strings.Builder
	fmt.Fprintf(&b, "icon:%dx%d:%.4f:%d,%d,%d,%d", w, h, icon.Scale, icon.Fill.R, icon.Fill.G, icon.Fill.B, icon.Fill.A)
	for i := 0; i < icon.Mask.count && i < webMaxMaskLayers; i++ {
		layer := icon.Mask.layers[i]
		fmt.Fprintf(&b, "|%s|%s|%s|%s|%s|%d", layer.Image, layer.Size, layer.Position, layer.Repeat, icon.Mask.modes[i], icon.Mask.composites[i])
		if layer.HasGradient && layer.Gradient != nil {
			fmt.Fprintf(&b, "|%+v", *layer.Gradient)
		}
	}
	sum := sha1.Sum([]byte(b.String()))
	return "jhicon:" + hex.EncodeToString(sum[:])
}

// webMaskSourcesReady reports whether every image mask layer of spec has its
// bytes decoded. A mask that has not arrived yet leaves the icon unpainted
// rather than filling its whole box.
func webMaskSourcesReady(doc *webDocument, spec webMaskSpec) bool {
	for i := 0; i < spec.count && i < webMaxMaskLayers; i++ {
		layer := spec.layers[i]
		if layer.Image == "" || layer.HasGradient {
			continue
		}
		if webMaskImageSource(doc, layer.Image) == nil {
			return false
		}
	}
	return true
}

// webDrawIcon paints one mask-image icon box: the background colour fills the
// box and the mask stack cuts it to the icon's shape. The painted texture is
// cached in the picture texture cache, so each icon is rasterised once per
// size and colour. Render thread.
func webDrawIcon(r *sdl.Renderer, config *Config, doc *webDocument, im webImagePos, x, y int32) {
	if r == nil || im.Icon == nil || im.Invisible {
		return
	}
	icon := im.Icon
	rect := sdl.Rect{X: x, Y: y, W: im.Rect.W, H: im.Rect.H}
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	cache := getThumbnailTextures()
	if doc != nil && doc.paintImageCache != nil {
		cache = doc.paintImageCache
	}
	if tex := cache.Get(icon.Key); tex != nil {
		webDrawIconTexture(r, tex, rect, im.Opacity)
		return
	}
	if !webMaskSourcesReady(doc, icon.Mask) {
		// The mask image is still being fetched: ask for another paint when
		// it lands, and leave the box clear until then.
		webPaintPartial = true
		return
	}
	fill := icon.Fill
	if fill.A == 0 {
		fill.A = 255
	}
	if !r.RenderTargetSupported() {
		webPaintFill(r, rect.X, rect.Y, rect.W, rect.H, 0, fill)
		return
	}
	tex, err := r.CreateTexture(sdl.PIXELFORMAT_ARGB8888, sdl.TEXTUREACCESS_TARGET, rect.W, rect.H)
	if err != nil || tex == nil {
		return
	}
	prev := r.GetRenderTarget()
	hadClip := r.IsClipEnabled()
	clip := r.GetClipRect()
	if err := r.SetRenderTarget(tex); err != nil {
		tex.Destroy()
		return
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_NONE)
	_ = r.SetDrawColor(fill.R, fill.G, fill.B, 255)
	_ = r.Clear()
	webApplyMaskToTextureScaled(r, tex, rect.W, rect.H, 0, 0, rect.W, rect.H, doc, icon.Scale, icon.Mask)
	_ = r.SetRenderTarget(prev)
	if hadClip {
		_ = r.SetClipRect(&clip)
	} else {
		_ = r.SetClipRect(nil)
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	webDrawIconTexture(r, tex, rect, im.Opacity)
	cache.Put(icon.Key, tex, rect.W, rect.H)
}

// webDrawIconTexture copies a painted icon into its page box at the element's
// opacity. Render thread.
func webDrawIconTexture(r *sdl.Renderer, tex *sdl.Texture, rect sdl.Rect, opacity float64) {
	if r == nil || tex == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	alpha := uint8(255)
	if opacity < 0.999 {
		if opacity <= 0 {
			return
		}
		alpha = uint8(opacity*255 + 0.5)
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	_ = tex.SetAlphaMod(alpha)
	_ = r.Copy(tex, nil, &rect)
	_ = tex.SetAlphaMod(255)
}
