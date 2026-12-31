package main

// jukalinux_view.go — JukaHub itself, in a window of the JukaLinux desktop.
//
// JukaHub has one screen at a time and draws it across the whole panel. To
// put it in a window, the main loop draws that frame into a picture instead
// (jlxViewBegin … jlxViewEnd bracket the whole frame in main.go), and the
// window shows the picture scaled to its body. Nothing in JukaHub knows: its
// canvas is still screenWidth × screenHeight.
//
// Input reaches it the same way round. While the window has the focus, pad
// buttons, keys and text are simply not taken by the desktop, so JukaHub
// handles them as it always does. A pointer over the picture is carried into
// the picture's coordinates (jlxViewPoint, behind physicalToLogical), so a
// click lands on the button it is drawn over.
//
// Every JukaHub screen — Browser, Notes, Music, Games — shares this one
// window, because JukaHub shows one screen at a time. Music keeps playing and
// downloads keep running whatever the window shows.

import (
	"github.com/veandco/go-sdl2/sdl"
)

type jlxView struct {
	tex  *sdl.Texture
	texW int32
	texH int32
	// prev is the render target to give back after the frame; capturing says
	// the frame in progress is being drawn into tex, fresh that tex holds a
	// frame, failed that this renderer cannot make the picture at all.
	prev      *sdl.Texture
	capturing bool
	fresh     bool
	failed    bool
	// dst is where the picture was drawn on screen last frame.
	dst sdl.Rect
	// trig: L2/R2 went down over the picture and was sent on as a mouse
	// button. pressed: a mouse button went down over the picture; its
	// release belongs to JukaHub too.
	trig    [2]bool
	pressed [2]bool
}

// jlxViewWindow is the JukaHub window, or nil.
func jlxViewWindow() *jlxWindow {
	for _, w := range jlx.wins {
		if w.kind == jlxWinView {
			return w
		}
	}
	return nil
}

// jlxOpenView opens the JukaHub window, or brings it forward, showing the
// named screen (or whatever JukaHub is on when scene is "").
func jlxOpenView(config *Config, scene string) {
	if config == nil {
		return
	}
	if scene != "" {
		idx := sceneIndexExact(config, scene)
		if idx < 0 {
			jlxNotice("This build of JukaHub has no "+scene+" screen.", true)
			return
		}
		if idx != currentSceneIndex {
			changeSceneTo(config, idx)
		}
	}
	if v := jlxViewWindow(); v != nil {
		jlxWinActivate(v.id)
		return
	}
	// The body has the panel's own shape, three quarters of the work area
	// high, so the picture fills it edge to edge.
	area := jlxWorkArea()
	bodyH := area.H * 3 / 4
	bodyW := bodyH
	if screenHeight > 0 {
		bodyW = bodyH * screenWidth / screenHeight
	}
	if margin := jlxS(40); bodyW > area.W-margin && screenWidth > 0 {
		bodyW = area.W - margin
		bodyH = bodyW * screenHeight / screenWidth
	}
	// jlxWinOpen scales a size given for the reference panel; this one is
	// already in this panel's pixels, so it is given back unscaled.
	m := jlxM()
	jlxWinOpen(jlxWinView, "view", "JukaHub", "juka", jlxUnscale(bodyW+2*m.border), jlxUnscale(bodyH+m.titleH+m.border), 360, 240)
}

// jlxViewFullScreen gives JukaHub the whole panel back. The desktop is only
// hidden: its windows are there again from Start → Tools → JukaLinux.
func jlxViewFullScreen(config *Config) {
	jlxClose(config)
	showToast(jlxName()+" is still running · Start → Tools → "+jlxName()+" to return", sdl.Color{R: 85, G: 214, B: 255, A: 255})
}

// ── The picture ──────────────────────────────────────────────────────────

func jlxViewEnsureTexture(r *sdl.Renderer) bool {
	if jlx.view.tex != nil && jlx.view.texW == screenWidth && jlx.view.texH == screenHeight {
		return true
	}
	if jlx.view.failed || screenWidth <= 0 || screenHeight <= 0 {
		return false
	}
	if jlx.view.tex != nil {
		_ = jlx.view.tex.Destroy()
		jlx.view.tex = nil
	}
	jlx.view.fresh = false
	// The picture is drawn smaller than it is made: smooth scaling keeps its
	// text readable.
	hint := sdl.GetHint(sdl.HINT_RENDER_SCALE_QUALITY)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, "linear")
	tex, err := r.CreateTexture(uint32(sdl.PIXELFORMAT_ARGB8888), sdl.TEXTUREACCESS_TARGET, screenWidth, screenHeight)
	sdl.SetHint(sdl.HINT_RENDER_SCALE_QUALITY, hint)
	if err != nil || tex == nil {
		jlx.view.failed = true
		logInfo("jukalinux", "no picture for the JukaHub window: %v", err)
		return false
	}
	_ = tex.SetBlendMode(sdl.BLENDMODE_NONE)
	jlx.view.tex, jlx.view.texW, jlx.view.texH = tex, screenWidth, screenHeight
	return true
}

// jlxViewBegin starts a frame. It reports whether JukaHub's drawing now goes
// into the window's picture; if so jlxViewEnd must follow, before the
// desktop is drawn.
func jlxViewBegin(r *sdl.Renderer) bool {
	jlx.view.capturing = false
	if r == nil || !jlx.active || jlx.screen != jlxScreenDesktop || jlxStoodDown() {
		return false
	}
	// A JukaHub window nobody can see takes no frame: JukaHub is not drawn
	// into a picture that is behind a maximized window.
	if v := jlxViewWindow(); v == nil || v.workspace != jlx.workspace || v.minimized || jlxWinCovered(v) {
		return false
	}
	if !jlxViewEnsureTexture(r) {
		return false
	}
	prev := r.GetRenderTarget()
	if err := r.SetRenderTarget(jlx.view.tex); err != nil {
		return false
	}
	jlx.view.prev = prev
	jlx.view.capturing = true
	_ = r.SetClipRect(nil)
	_ = r.SetDrawColor(0, 0, 0, 255)
	_ = r.Clear()
	return true
}

// jlxViewEnd gives the panel back as the render target.
func jlxViewEnd(r *sdl.Renderer) {
	if !jlx.view.capturing || r == nil {
		return
	}
	jlx.view.capturing = false
	_ = r.SetRenderTarget(jlx.view.prev)
	jlx.view.prev = nil
	_ = r.SetClipRect(nil)
	jlx.view.fresh = true
}

// jlxViewRelease frees the picture: the JukaHub window was closed.
func jlxViewRelease() {
	if jlx.view.tex != nil {
		_ = jlx.view.tex.Destroy()
	}
	jlx.view = jlxView{}
}

// jlxViewForget is the desktop going away with the window still open: the
// picture is kept, but it is stale until the desktop is back and a frame has
// been drawn into it again.
func jlxViewForget() {
	jlx.view.fresh = false
	jlx.view.capturing = false
	jlx.view.trig = [2]bool{}
	jlx.view.pressed = [2]bool{}
}

func jlxDrawView(r *sdl.Renderer, config *Config, L jlxPalette, w *jlxWindow, body sdl.Rect) {
	jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 255})
	_ = r.FillRect(&body)
	if config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) {
		w.title = "JukaHub · " + config.Scenes[currentSceneIndex].Name
	}
	// The picture keeps the panel's shape inside whatever shape the window
	// has been given, with black beside or above it.
	dst := body
	if screenWidth > 0 && screenHeight > 0 {
		if int64(body.W)*int64(screenHeight) > int64(body.H)*int64(screenWidth) {
			dst.W = body.H * screenWidth / screenHeight
			dst.X = body.X + (body.W-dst.W)/2
		} else {
			dst.H = body.W * screenHeight / screenWidth
			dst.Y = body.Y + (body.H-dst.H)/2
		}
	}
	jlx.view.dst = dst
	pale := sdl.Color{R: 180, G: 193, B: 212, A: 255}
	switch {
	case jlx.view.tex != nil && jlx.view.fresh:
		_ = r.Copy(jlx.view.tex, nil, &dst)
	case jlx.view.failed:
		room := body.W - 2*jlxM().pad
		jlxCenterText(r, config, "body", jlxTruncate(config, "body", "This screen cannot draw JukaHub in a window.", room), pale, body.X+body.W/2, body.Y+body.H/2-jlxLineH(config, "body"))
		jlxCenterText(r, config, "label", jlxTruncate(config, "label", "Use the full screen button in the title bar.", room), pale, body.X+body.W/2, body.Y+body.H/2+jlxM().gap)
	default:
		jlxCenterText(r, config, "body", "Starting JukaHub…", pale, body.X+body.W/2, jlxMidY(body.Y, body.H, "body"))
	}
	jlxAddHit(jlxWinID(w, "jukaview"), dst, false, nil)
	if jlx.activeWin != w.id {
		// Behind another window it keeps running, a little dimmed.
		jlxSetColor(r, sdl.Color{R: 0, G: 0, B: 0, A: 70})
		_ = r.FillRect(&dst)
	}
}

// ── Input ────────────────────────────────────────────────────────────────

// jlxViewLive reports whether the JukaHub window is on screen with a frame
// in it.
func jlxViewLive() bool {
	if !jlx.active || jlx.screen != jlxScreenDesktop || !jlx.view.fresh || jlx.view.dst.W <= 0 || jlx.view.dst.H <= 0 {
		return false
	}
	// An alarm, the lock or the screensaver is on the panel itself: a click
	// on it is not a click in the window.
	if jlxStoodDown() {
		return false
	}
	v := jlxViewWindow()
	return v != nil && v.workspace == jlx.workspace && !v.minimized
}

// jlxViewPoint carries a point on the panel into JukaHub's canvas while
// JukaHub is drawn in its window; otherwise the two are the same. A point
// outside the picture lands outside the canvas, where JukaHub has nothing.
func jlxViewPoint(x, y int32) (int32, int32) {
	if !jlxViewLive() {
		return x, y
	}
	d := jlx.view.dst
	return (x - d.X) * screenWidth / d.W, (y - d.Y) * screenHeight / d.H
}

// jlxPointInView reports whether the topmost thing at a point on the panel
// is the JukaHub window's picture: not another window over it, not the
// shelf, not a menu.
func jlxPointInView(x, y int32) bool {
	if !jlxViewLive() || jlx.drag.win != 0 {
		return false
	}
	h := jlxHitAt(x, y)
	return h != nil && jlxHitName(h.id) == "jukaview"
}

// jlxViewHasInput reports whether keys, text and pad buttons belong to
// JukaHub right now: its window has the focus and nothing of the desktop's
// is in front of it.
func jlxViewHasInput() bool {
	if !jlx.active || jlx.screen != jlxScreenDesktop || jlx.kb.active || jlxModalOpen() || !jlx.view.fresh {
		return false
	}
	w := jlxActiveWindow()
	return w != nil && w.kind == jlxWinView
}

// jlxViewPushButton sends a press or release of L2 (left) or R2 (right) to
// JukaHub as a mouse button at the pointer. It goes through SDL's queue like
// a real one, so the main loop gives it the same treatment (jlxMouseButton).
func jlxViewPushButton(right, down bool) {
	px, py := vcursorWindowPos()
	button := uint8(sdl.BUTTON_LEFT)
	if right {
		button = sdl.BUTTON_RIGHT
	}
	state := uint8(sdl.RELEASED)
	if down {
		state = sdl.PRESSED
		_ = pushSyntheticMouseMotion(px, py)
	}
	_ = pushSyntheticMouseButton(button, state, px, py)
}
