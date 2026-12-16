package main

// jukalinux_wallpaper.go — the desktop's backdrop pictures.
//
// JukaLinux used to paint the backdrop from its palette alone: two blooms and
// a gradient. The project already ships eight wallpapers for JukaHub's themes
// (builtin_wallpapers/, embedded in themewallpapers.go), so the desktop now
// draws one of them behind its windows. Auto follows the theme (Midnight
// Aurora on Dark, Arctic Light on Light, Misty Forest on Evergreen, and so on);
// Settings → Wallpaper walks Auto, Plain and the eight pictures.
//
// The picture is decoded once per renderer and kept as one texture; the scrim
// drawn over it keeps desktop icons and window shadows readable on a busy
// photograph. High Contrast never draws a picture: its job is the sharpest
// possible edge on a flat black field.

import (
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

// jlxWallpaperTheme is the theme the backdrop follows: Evergreen keeps its
// fixed green skin, everything else uses the signed-in user's theme.
func jlxWallpaperTheme() string {
	if jlxIsEvergreen() {
		return jlxThemeEvergreen
	}
	return jlxThemeName()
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
		jlxWallpaperCache = struct {
			renderer *sdl.Renderer
			id       string
			tex      *sdl.Texture
			failed   string
		}{renderer: r}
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
	jlxWallpaperCache.tex = nil
	jlxWallpaperCache.id = ""
	jlxWallpaperCache.failed = ""
	jlxWallpaperCache.renderer = nil
}

// jlxDrawWallpaperPicture paints tex over the panel with object-fit: cover,
// then lays a soft scrim in the theme's own ground colour over it so icons and
// window shadows stay readable.
func jlxDrawWallpaperPicture(r *sdl.Renderer, tex *sdl.Texture, L jlxPalette) bool {
	if r == nil || tex == nil || screenWidth <= 0 || screenHeight <= 0 {
		return false
	}
	_, _, tw, th, err := tex.Query()
	if err != nil || tw <= 0 || th <= 0 {
		return false
	}
	src := sdl.Rect{X: 0, Y: 0, W: tw, H: th}
	target := float64(screenWidth) / float64(screenHeight)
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
	dst := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 255})
	_ = r.FillRect(&dst)
	if err := r.Copy(tex, &src, &dst); err != nil {
		return false
	}
	// Scrim: stronger toward the bottom where the dock floats, lighter at the
	// top so the picture still reads as a photograph. Light themes wash with
	// their own pale ground, dark themes deepen with the palette's ground.
	light := L.bg.R > 150 && L.bg.G > 150 && L.bg.B > 150
	const bands = 20
	for i := int32(0); i < bands; i++ {
		f := float64(i) / float64(bands-1)
		var c sdl.Color
		if light {
			a := uint8(20 + 70*f)
			c = sdl.Color{R: 245, G: 248, B: 252, A: a}
		} else {
			a := uint8(28 + 86*f)
			c = sdl.Color{R: 0, G: 0, B: 0, A: a}
		}
		jlxSetColor(r, c)
		h := screenHeight/bands + 1
		_ = r.FillRect(&sdl.Rect{X: 0, Y: i * (screenHeight / bands), W: screenWidth, H: h})
	}
	// A quiet top edge keeps the picture inside the panel.
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 70})
	_ = r.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: 1})
	return true
}
