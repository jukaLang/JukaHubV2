package main

// jukalinux_wallpaper.go — the desktop's backdrop pictures.
//
// JukaLinux used to paint the backdrop from its palette alone: two blooms and
// a gradient. The project already ships nine wallpapers for JukaHub's themes
// (builtin_wallpapers/, embedded in themewallpapers.go), so the desktop now
// draws one of them behind its windows. Auto follows the theme (Midnight
// Aurora on Dark, Arctic Light on Light, Misty Forest on Evergreen, and so on);
// Settings → Wallpaper walks Auto, Plain and the nine pictures.
//
// The picture is decoded once per renderer and kept as one texture; the scrim
// drawn over it keeps desktop icons and window shadows readable on a busy
// photograph. High Contrast never draws a picture: its job is the sharpest
// possible edge on a flat black field.

import (
	"strconv"
	"strings"

	sdl_img "github.com/veandco/go-sdl2/img"
	"github.com/veandco/go-sdl2/sdl"
)

// jlxWallpaperCache holds the one decoded backdrop the desktop is using.
// Render thread only. A new renderer (a test rig, a display reset) replaces
// the entry without destroying the old texture: its renderer is already gone.
var jlxWallpaperCache struct {
	renderer *sdl.Renderer
	id       string
	tex      *sdl.Texture
	failed   string
	// scrimTex is the baked scrim (jukalinux.go's jlxDrawWallpaperPicture)
	// for a picture of scrimW x scrimH rows, dark or light.
	scrimTex      *sdl.Texture
	scrimW        int32
	scrimH        int32
	scrimLight    bool
	scrimRenderer *sdl.Renderer
}

// jlxWallpaperChoice is one entry Settings walks: the stored key and the word
// shown for it.
type jlxWallpaperChoice struct {
	key   string
	label string
}

// jlxWallpaperChoices is Auto, Plain, then every shipped wallpaper.
func jlxWallpaperChoices() []jlxWallpaperChoice {
	out := []jlxWallpaperChoice{
		{key: "", label: "Auto"},
		{key: "none", label: "Plain"},
	}
	for _, w := range themeWallpaperList {
		out = append(out, jlxWallpaperChoice{key: w.id, label: w.name})
	}
	return out
}

// jlxNormalizeWallpaper maps a saved or requested value to a stored key:
// "" for Auto, "none" for Plain, a shipped picture's id, else "".
func jlxNormalizeWallpaper(value string) string {
	value = strings.ToLower(strings.TrimSpace(value))
	switch value {
	case "", "auto", "default", "theme":
		return ""
	case "none", "plain", "off":
		return "none"
	}
	for _, w := range themeWallpaperList {
		if w.id == value {
			return w.id
		}
	}
	return ""
}

// jlxWallpaperForTheme is the picture Auto draws under a theme.
func jlxWallpaperForTheme(theme string) string {
	switch jlxNormalizeTheme(theme) {
	case "light":
		return "arctic-light"
	case "midnight":
		return "midnight-aurora"
	case "sunset":
		return "ember-glow"
	case "evergreen":
		return "misty-forest"
	case "highcontrast":
		return ""
	case "oled":
		return "deep-ocean"
	}
	return "midnight-aurora"
}

// jlxWallpaperID is the shipped picture the desktop draws now, or "" for the
// palette's own gradient (Plain, and High Contrast's flat black).
func jlxWallpaperID() string {
	if jlxIsEvergreen() {
		// Evergreen has no theme picker, but a picture picked in Settings is
		// still the user's wallpaper; Auto is its forest.
		choice := jlxNormalizeWallpaper(jlx.state.Wallpaper)
		if choice == "none" {
			return ""
		}
		if choice != "" {
			return choice
		}
		return "misty-forest"
	}
	choice := jlxNormalizeWallpaper(jlx.state.Wallpaper)
	if choice == "none" {
		return ""
	}
	if choice != "" {
		return choice
	}
	return jlxWallpaperForTheme(jlxThemeName())
}

// jlxWallpaperName is the name of a shipped picture, or "" when none has it.
func jlxWallpaperName(id string) string {
	for _, w := range themeWallpaperList {
		if w.id == id {
			return w.name
		}
	}
	return ""
}

// jlxWallpaperLabel is Settings' value for the Wallpaper row.
func jlxWallpaperLabel() string {
	choice := jlxNormalizeWallpaper(jlx.state.Wallpaper)
	if choice == "none" {
		return "Plain"
	}
	if choice != "" {
		if name := jlxWallpaperName(choice); name != "" {
			return name
		}
	}
	if id := jlxWallpaperID(); id != "" {
		if name := jlxWallpaperName(id); name != "" {
			return "Auto · " + name
		}
	}
	return "Plain"
}

// jlxWallpaperCycle moves to the next wallpaper and saves the choice.
func jlxWallpaperCycle() {
	choices := jlxWallpaperChoices()
	current := jlxNormalizeWallpaper(jlx.state.Wallpaper)
	next := choices[0].key
	for i, c := range choices {
		if c.key == current {
			next = choices[(i+1)%len(choices)].key
			break
		}
	}
	jlx.state.Wallpaper = next
	jlxSaveState()
	PlayToggleSound()
	frameMarkDirty()
}

// jlxWallpaperTexture returns the decoded picture for id, loading it on first
// use. A load that fails is remembered so a broken file is not retried every
// frame.
func jlxWallpaperTexture(r *sdl.Renderer, id string) *sdl.Texture {
	if r == nil || id == "" {
		return nil
	}
	if jlxWallpaperCache.renderer != r {
		jlxWallpaperCache.renderer = r
		jlxWallpaperCache.id = ""
		jlxWallpaperCache.tex = nil
		jlxWallpaperCache.failed = ""
		jlxWallpaperCache.scrimTex = nil
		jlxWallpaperCache.scrimW, jlxWallpaperCache.scrimH = 0, 0
		jlxWallpaperCache.scrimLight = false
		jlxWallpaperCache.scrimRenderer = nil
	}
	if jlxWallpaperCache.id == id && jlxWallpaperCache.tex != nil {
		return jlxWallpaperCache.tex
	}
	if jlxWallpaperCache.id == id && jlxWallpaperCache.failed == id {
		return nil
	}
	if jlxWallpaperCache.tex != nil {
		_ = jlxWallpaperCache.tex.Destroy()
		jlxWallpaperCache.tex = nil
	}
	jlxWallpaperCache.id = id
	jlxWallpaperCache.failed = ""
	data, err := builtinWallpapers.ReadFile("builtin_wallpapers/" + id + ".jpg")
	if err != nil {
		jlxWallpaperCache.failed = id
		return nil
	}
	rwops, err := sdl.RWFromMem(data)
	if err != nil || rwops == nil {
		jlxWallpaperCache.failed = id
		return nil
	}
	tex, err := sdl_img.LoadTextureRW(r, rwops, false)
	rwops.Close()
	if err != nil || tex == nil {
		jlxWallpaperCache.failed = id
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	jlxWallpaperCache.tex = tex
	return tex
}

// jlxWallpaperRelease frees the backdrop texture when the desktop closes.
func jlxWallpaperRelease() {
	if jlxWallpaperCache.tex != nil {
		_ = jlxWallpaperCache.tex.Destroy()
	}
	if jlxWallpaperCache.scrimTex != nil {
		_ = jlxWallpaperCache.scrimTex.Destroy()
	}
	jlxWallpaperCache.tex = nil
	jlxWallpaperCache.id = ""
	jlxWallpaperCache.failed = ""
	jlxWallpaperCache.scrimTex = nil
	jlxWallpaperCache.scrimW, jlxWallpaperCache.scrimH = 0, 0
	jlxWallpaperCache.scrimLight = false
	jlxWallpaperCache.scrimRenderer = nil
	jlxWallpaperCache.renderer = nil
	jlxWallpaperGalleryRelease()
}

// jlxWallpaperScrimTexture returns a 1 x h texture holding the wallpaper
// picture's translucent scrim, one straight-alpha colour per row. The scrim
// used to be 20 full-width blend fills every frame; now it is baked once per
// picture size and theme brightness and copied as one blended texture. The
// fade is smooth from top to bottom, like natural light falling across a room.
func jlxWallpaperScrimTexture(r *sdl.Renderer, w, h int32, light bool) *sdl.Texture {
	if r == nil || w <= 0 || h <= 0 {
		return nil
	}
	c := &jlxWallpaperCache
	if c.scrimRenderer != r {
		// The old texture belonged to a dead renderer; SDL freed it with it.
		c.scrimTex, c.scrimW, c.scrimH, c.scrimLight, c.scrimRenderer = nil, 0, 0, false, nil
	}
	if c.scrimTex != nil && c.scrimW == w && c.scrimH == h && c.scrimLight == light {
		return c.scrimTex
	}
	if c.scrimTex != nil {
		_ = c.scrimTex.Destroy()
		c.scrimTex = nil
	}
	surface, err := sdl.CreateRGBSurfaceWithFormat(0, 1, h, 32, sdl.PIXELFORMAT_ABGR8888)
	if err != nil || surface == nil {
		return nil
	}
	defer surface.Free()
	if err := surface.Lock(); err != nil {
		return nil
	}
	pitch := int(surface.Pitch)
	pixels := surface.Pixels()
	for i := range pixels {
		pixels[i] = 0
	}
	for y := int32(0); y < h; y++ {
		f := float64(y) / float64(h-1)
		// Smoothstep gives a gentle top and a deeper bottom where the dock
		// floats, without the band seams 20 stacked rectangles left behind.
		smooth := f * f * (3 - 2*f)
		a := uint8(18 + 96*smooth)
		if light {
			a = uint8(12 + 78*smooth)
		}
		var red, green, blue uint8
		if light {
			red, green, blue = 245, 248, 252
		}
		off := int(y) * pitch
		pixels[off+0] = red
		pixels[off+1] = green
		pixels[off+2] = blue
		pixels[off+3] = a
	}
	surface.Unlock()
	tex, err := r.CreateTextureFromSurface(surface)
	if err != nil || tex == nil {
		if tex != nil {
			tex.Destroy()
		}
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_BLEND)
	c.scrimTex, c.scrimW, c.scrimH, c.scrimLight, c.scrimRenderer = tex, w, h, light, r
	return tex
}

// jlxDrawTextureCover paints tex into dst with object-fit: cover. It keeps
// the middle of the picture when the shapes differ.
func jlxDrawTextureCover(r *sdl.Renderer, tex *sdl.Texture, dst sdl.Rect) bool {
	if r == nil || tex == nil || dst.W <= 0 || dst.H <= 0 {
		return false
	}
	_, _, tw, th, err := tex.Query()
	if err != nil || tw <= 0 || th <= 0 {
		return false
	}
	src := sdl.Rect{X: 0, Y: 0, W: tw, H: th}
	target := float64(dst.W) / float64(dst.H)
	source := float64(tw) / float64(th)
	if source > target {
		span := int32(float64(th) * target)
		if span < 1 {
			span = 1
		}
		src.W = span
		src.X = (tw - span) / 2
	} else if source < target {
		span := int32(float64(tw) / target)
		if span < 1 {
			span = 1
		}
		src.H = span
		src.Y = (th - span) / 2
	}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	return r.Copy(tex, &src, &dst) == nil
}

// jlxDrawWallpaperPicture paints tex over the panel with object-fit: cover,
// then lays a soft scrim in the theme's own ground colour over it so icons and
// window shadows stay readable.
func jlxDrawWallpaperPicture(r *sdl.Renderer, tex *sdl.Texture, L jlxPalette) bool {
	if r == nil || tex == nil || screenWidth <= 0 || screenHeight <= 0 {
		return false
	}
	dst := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 255})
	_ = r.FillRect(&dst)
	if !jlxDrawTextureCover(r, tex, dst) {
		return false
	}
	// Scrim: stronger toward the bottom where the dock floats, lighter at the
	// top so the picture still reads as a photograph. Light themes wash with
	// their own pale ground, dark themes deepen with the palette's ground.
	light := L.bg.R > 150 && L.bg.G > 150 && L.bg.B > 150
	if scrim := jlxWallpaperScrimTexture(r, screenWidth, screenHeight, light); scrim != nil {
		_ = r.Copy(scrim, nil, &dst)
	} else {
		jlxDrawWallpaperScrimBands(r, screenWidth, screenHeight, light)
	}
	// A soft vignette around the panel frames the picture naturally instead
	// of cutting it off with a hard line.
	jlxDrawWallpaperVignette(r, screenWidth, screenHeight, light)
	return true
}

// jlxDrawWallpaperScrimBands is the per-frame fallback for the scrim when the
// baked texture cannot be made. It paints the same smooth fade the texture has.
func jlxDrawWallpaperScrimBands(r *sdl.Renderer, w, h int32, light bool) {
	if r == nil || w <= 0 || h <= 0 {
		return
	}
	const bands = 24
	bandH := h / bands + 1
	for i := int32(0); i < bands; i++ {
		f := float64(i) / float64(bands-1)
		smooth := f * f * (3 - 2*f)
		var c sdl.Color
		if light {
			c = sdl.Color{R: 245, G: 248, B: 252, A: uint8(12 + 78*smooth)}
		} else {
			c = sdl.Color{R: 0, G: 0, B: 0, A: uint8(18 + 96*smooth)}
		}
		jlxSetColor(r, c)
		_ = r.FillRect(&sdl.Rect{X: 0, Y: i * (h / bands), W: w, H: bandH})
	}
}

// jlxDrawWallpaperVignette shades the outer edges of a picture with a few
// overlapping translucent bands, falling off quadratically toward the center.
func jlxDrawWallpaperVignette(r *sdl.Renderer, w, h int32, light bool) {
	if r == nil || w <= 0 || h <= 0 {
		return
	}
	const steps = 5
	edge := w / 6
	if edge > h/5 {
		edge = h / 5
	}
	if edge < 8 {
		return
	}
	bandW := edge / steps
	if bandW < 1 {
		bandW = 1
	}
	var c sdl.Color
	if light {
		c = sdl.Color{R: 235, G: 242, B: 250}
	} else {
		c = sdl.Color{R: 0, G: 0, B: 0}
	}
	for i := int32(0); i < steps; i++ {
		f := float64(steps-i) / float64(steps)
		c.A = uint8(10 * f * f)
		jlxSetColor(r, c)
		off := i * bandW
		_ = r.FillRect(&sdl.Rect{X: off, Y: 0, W: bandW, H: h})
		_ = r.FillRect(&sdl.Rect{X: w - off - bandW, Y: 0, W: bandW, H: h})
	}
}

// ── Wallpaper gallery ────────────────────────────────────────────────────

// jlxGalleryCache keeps a thumbnail texture for every shipped picture while
// the gallery is open. Render thread only. A new renderer replaces the map
// without destroying textures that belonged to the renderer before it.
var jlxGalleryCache struct {
	renderer *sdl.Renderer
	tex      map[string]*sdl.Texture
	failed   map[string]bool
}

// jlxWallpaperAutoID is the shipped picture Auto shows in the current mode
// and theme, or "" when Plain would show instead.
func jlxWallpaperAutoID() string {
	if jlxIsEvergreen() {
		return "misty-forest"
	}
	return jlxWallpaperForTheme(jlxThemeName())
}

// jlxGalleryTexture returns the cached texture for a shipped picture, loading
// it on first use.
func jlxGalleryTexture(r *sdl.Renderer, id string) *sdl.Texture {
	if r == nil || id == "" {
		return nil
	}
	if jlxGalleryCache.renderer != r {
		jlxGalleryCache.renderer = r
		jlxGalleryCache.tex = map[string]*sdl.Texture{}
		jlxGalleryCache.failed = map[string]bool{}
	}
	if tex := jlxGalleryCache.tex[id]; tex != nil {
		return tex
	}
	if jlxGalleryCache.failed[id] {
		return nil
	}
	data, err := builtinWallpapers.ReadFile("builtin_wallpapers/" + id + ".jpg")
	if err != nil {
		jlxGalleryCache.failed[id] = true
		return nil
	}
	rwops, err := sdl.RWFromMem(data)
	if err != nil || rwops == nil {
		jlxGalleryCache.failed[id] = true
		return nil
	}
	tex, err := sdl_img.LoadTextureRW(r, rwops, false)
	rwops.Close()
	if err != nil || tex == nil {
		jlxGalleryCache.failed[id] = true
		return nil
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	jlxGalleryCache.tex[id] = tex
	return tex
}

// jlxWallpaperGalleryRelease frees the gallery's thumbnail textures.
func jlxWallpaperGalleryRelease() {
	for _, tex := range jlxGalleryCache.tex {
		if tex != nil {
			_ = tex.Destroy()
		}
	}
	jlxGalleryCache.renderer = nil
	jlxGalleryCache.tex = nil
	jlxGalleryCache.failed = nil
}

// jlxOpenWallpapers opens the Wallpapers gallery window, or brings the open
// one forward with the highlight on the picture in use.
func jlxOpenWallpapers(config *Config) {
	w := jlxWinOpenSingle(jlxWinWallpapers, "wallpapers", "Wallpapers", "photo", 820, 620, 420, 280)
	if w == nil {
		return
	}
	if w.focus == "" {
		choices := jlxWallpaperChoices()
		current := jlxNormalizeWallpaper(jlx.state.Wallpaper)
		idx := 0
		for i, c := range choices {
			if c.key == current {
				idx = i
				break
			}
		}
		w.focus = jlxWinID(w, "row:"+strconv.Itoa(idx))
		if jlxActiveWindow() == w {
			jlx.focusID = w.focus
			jlx.navFocus = true
		}
	}
	frameMarkDirty()
}

// jlxWallpaperApply makes one gallery picture the desktop background.
func jlxWallpaperApply(config *Config, key string) {
	jlx.state.Wallpaper = jlxNormalizeWallpaper(key)
	jlxSaveState()
	PlayToggleSound()
	frameMarkDirty()
}

// jlxDrawPlainThumb paints the gallery preview for the plain gradient.
func jlxDrawPlainThumb(r *sdl.Renderer, rect sdl.Rect, L jlxPalette) {
	if r == nil || rect.W <= 0 || rect.H <= 0 {
		return
	}
	const bands = 10
	for i := int32(0); i < bands; i++ {
		c := jlxMix(L.bg, L.bg2, float64(i)/float64(bands-1))
		jlxSetColor(r, c)
		h := rect.H/bands + 1
		_ = r.FillRect(&sdl.Rect{X: rect.X, Y: rect.Y + i*(rect.H/bands), W: rect.W, H: h})
	}
	fillRoundedRect(r, rect.X+rect.W/6, rect.Y+rect.H/5, rect.W/4, rect.H/4, rect.W/8, jlxMix(L.bg, L.accent, 0.35))
	fillRoundedRect(r, rect.X+rect.W*3/5, rect.Y+rect.H/2, rect.W/3, rect.H/3, rect.W/8, jlxMix(L.bg2, L.accent2, 0.32))
}

// jlxDrawWallpapers draws the shipped wallpapers as a grid of live previews.
// A press applies one at once to the desktop, the shelf and every window.
func jlxDrawWallpapers(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	m := jlxM()
	note := uiT("Pick a background. Auto follows the theme.")
	current := jlxWallpaperLabel()
	curW := jlxTextWidthRaw(config, "caption", current)
	noteW := body.W - 2*m.pad - curW - m.gap
	if noteW < body.W/2 {
		noteW = body.W / 2
	}
	top := body.Y + m.pad
	jlxWrappedText(r, config, "caption", note, L.muted, body.X+m.pad, top, noteW, 1)
	if curW < body.W-2*m.pad {
		jlxRightText(r, config, "caption", jlxTruncateRaw(config, "caption", current, body.W/2), L.ink, body.X+body.W-m.pad, top)
	}
	top += m.lineH[jlxRoleCaption] + m.gap
	list := sdl.Rect{X: body.X + m.pad, Y: top, W: body.W - 2*m.pad, H: body.Y + body.H - m.pad - top}
	choices := jlxWallpaperChoices()
	if list.W <= 0 || list.H <= 0 || len(choices) == 0 {
		return
	}
	cols := int32(4)
	if list.W < jlxS(560) {
		cols = 3
	}
	if list.W < jlxS(360) {
		cols = 2
	}
	if cols > int32(len(choices)) {
		cols = int32(len(choices))
	}
	gap := m.gap
	cardW := (list.W - (cols-1)*gap) / cols
	if cardW < jlxS(48) {
		return
	}
	rows := int32((len(choices) + int(cols) - 1) / int(cols))
	pad := m.pad
	labelH := m.lineH[jlxRoleLabel]
	thumbH := cardW * 9 / 16
	maxThumb := list.H/rows - gap - jlxS(6) - labelH - 2*pad
	if maxThumb < jlxS(36) {
		maxThumb = jlxS(36)
	}
	if thumbH > maxThumb {
		thumbH = maxThumb
	}
	cardH := thumbH + jlxS(6) + labelH + 2*pad
	currentKey := jlxNormalizeWallpaper(jlx.state.Wallpaper)
	for i, c := range choices {
		row, col := int32(i)/cols, int32(i)%cols
		if row >= rows {
			break
		}
		card := sdl.Rect{X: list.X + col*(cardW+gap), Y: list.Y + row*(cardH+gap), W: cardW, H: cardH}
		id := jlxWinID(w, "row:"+strconv.Itoa(i))
		selected := c.key == currentKey
		fill, border := L.surface2, L.border
		if selected {
			fill = jlxMix(L.raised, L.accent, 0.12)
			border = L.accent
		}
		if jlx.focusID == id {
			border = L.ink
		}
		jlxPanel(r, card, jlxS(12), fill, border)
		thumb := sdl.Rect{X: card.X + pad, Y: card.Y + pad, W: card.W - 2*pad, H: thumbH}
		_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
		jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 255})
		_ = r.FillRect(&thumb)
		shown := c.key
		switch c.key {
		case "":
			shown = jlxWallpaperAutoID()
		case "none":
			shown = ""
		}
		if shown != "" {
			if tex := jlxGalleryTexture(r, shown); tex != nil {
				jlxDrawTextureCover(r, tex, thumb)
			}
		} else {
			jlxDrawPlainThumb(r, thumb, L)
		}
		jlxSetColor(r, L.border)
		_ = r.DrawRect(&thumb)
		if selected {
			badge := jlxS(22)
			if thumbH > 0 && badge > thumbH*2/3 {
				badge = thumbH * 2 / 3
			}
			if badge < jlxS(12) {
				badge = jlxS(12)
			}
			bx, by := thumb.X+thumb.W-badge-jlxS(4), thumb.Y+jlxS(4)
			fillRoundedRect(r, bx, by, badge, badge, badge/2, L.accent)
			iconDraw(r, "check", sdl.Rect{X: bx + badge/4, Y: by + badge/4, W: badge / 2, H: badge / 2}, jlxDarkInk)
		}
		label := jlxTruncate(config, "label", c.label, card.W-2*pad)
		jlxCenterText(r, config, "label", label, L.ink, card.X+card.W/2, thumb.Y+thumbH+jlxS(6))
		key := c.key
		jlxAddHit(id, card, true, func(cfg *Config) { jlxWallpaperApply(cfg, key) })
	}
}
