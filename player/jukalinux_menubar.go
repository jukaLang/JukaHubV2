package main

// jukalinux_menubar.go — the macOS-style global top bar and its Control
// Center.
//
// The bar is always at the top of the desktop, also when the shelf is docked
// elsewhere. It shows the active window or app on the left, its menu, the
// notification bell, the Control Center button and the clock. It takes its own
// strip of the screen: windows and the desktop's widgets stay under it.
//
// Control Center is the quick-settings panel below the bar. It reuses the
// desktop's own switches: appearance or shelf visibility, Do Not Disturb,
// sound mute (volumectl.go), display dim (brightnessctl.go), the Wallpaper
// gallery, the notification center, Lock and Settings. The panel closes when
// anything else opens, and the bottom shelf keeps its own tray and clock.

import (
	"fmt"

	"github.com/veandco/go-sdl2/sdl"
)

// Seams for tests: the Control Center sound and display tiles call these.
var (
	jlxCCVolumeNow        = volumeCurrent
	jlxCCVolumeToggle     = volumeToggleMute
	jlxCCBrightnessNow    = brightnessCurrent
	jlxCCBrightnessToggle = brightnessToggleDim
)

// jlxTopBarH is the height of the global top bar. It holds one line of label
// text with room above and below, so the largest text size never cuts it.
func jlxTopBarH() int32 {
	m := jlxM()
	h := jlxS(30)
	if min := m.lineH[jlxRoleLabel] + 2*jlxS(6); h < min {
		h = min
	}
	return h
}

// jlxGlobalTitle is the app or window name shown at the left of the top bar.
func jlxGlobalTitle() (icon, title string) {
	if w := jlxActiveWindow(); w != nil {
		icon = w.icon
		if icon == "" {
			icon = "apps"
		}
		title = w.title
		if title == "" {
			title = "Window"
		}
		return icon, title
	}
	return "juka", jlxName()
}

// jlxOpenGlobalMenu opens the desktop's top-bar menu at x, y. It is the
// working menu of the bar when the bare desktop has the focus.
func jlxOpenGlobalMenu(x, y int32) {
	if jlx.screen != jlxScreenDesktop {
		return
	}
	items := []jlxMenuItem{
		{label: "Control Center", icon: "settings", key: "Super+Shift+C", act: func(*Config) { jlxControlCenterOpen() }},
		{label: "Wallpaper gallery", icon: "image", act: func(c *Config) { jlxOpenWallpapers(c) }},
		{label: "Next wallpaper", icon: "image", act: func(*Config) { jlxWallpaperCycle() }},
		{label: "Notifications", icon: "bell", key: "Super+N", act: func(*Config) { jlxNotifyPanelOpen() }},
		{label: "Mission Control", icon: "grid", key: "Super+Tab", act: func(*Config) { jlxTaskViewOpen() }},
		{label: "Show desktop", icon: "grid", key: "Super+D", act: func(*Config) { jlxShowDesktop() }},
		{label: "Settings", icon: "settings", act: func(c *Config) { jlxOpenSettings(c) }},
		{label: "Help", icon: "help", act: func(c *Config) { jlxOpenHelp(c) }},
		{label: "Lock", icon: "lock", act: func(c *Config) { jlxLock(c) }},
	}
	jlxMenuOpen(jlxName(), x, y, items)
}

// jlxDrawSlidersIcon draws the two slider lines of a Control Center glyph.
func jlxDrawSlidersIcon(r *sdl.Renderer, rect sdl.Rect, ink sdl.Color) {
	if r == nil || rect.W <= 0 || rect.H <= 0 || ink.A == 0 {
		return
	}
	lineH := rect.H / 8
	if lineH < 2 {
		lineH = 2
	}
	knob := lineH * 3
	if knob > rect.W/3 {
		knob = rect.W / 3
	}
	if knob < 4 {
		knob = 4
	}
	left := rect.X + rect.W/8
	right := rect.X + rect.W - rect.W/8
	jlxSetColor(r, ink)
	for i := int32(0); i < 2; i++ {
		y := rect.Y + rect.H*(2+i*3)/7
		_ = r.FillRect(&sdl.Rect{X: left, Y: y - lineH/2, W: right - left, H: lineH})
		kx := left + (right-left)/3
		if i == 1 {
			kx = left + (right-left)*2/3
		}
		fillRoundedRect(r, kx-knob/2, y-knob/2, knob, knob, knob/2, ink)
	}
}

func jlxDrawGlobalBar(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || jlx.screen != jlxScreenDesktop {
		return
	}
	m := jlxM()
	h := jlxTopBarH()
	bar := sdl.Rect{X: 0, Y: 0, W: screenWidth, H: h}
	_ = r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)

	// Glass over the wallpaper, with a single soft edge under it.
	fill := L.surface
	fill.A = 220
	if jlxThemeName() == "highcontrast" {
		fill = L.surface
		fill.A = 255
	}
	jlxSetColor(r, fill)
	_ = r.FillRect(&bar)
	edge := jlxMix(L.border, L.ink, 0.12)
	jlxSetColor(r, edge)
	lineH := jlxS(1)
	if lineH < 1 {
		lineH = 1
	}
	_ = r.FillRect(&sdl.Rect{X: 0, Y: bar.H - lineH, W: screenWidth, H: lineH})

	padX, padY := jlxS(8), jlxS(4)
	ctrlH := h - 2*padY
	if ctrlH < jlxS(18) {
		padY = 0
		ctrlH = h
	}
	iconS := m.icon
	if max := ctrlH - jlxS(2); iconS > max && max > 0 {
		iconS = max
	}
	if iconS < 1 {
		iconS = 1
	}
	gapX := jlxS(6)

	// Build the right controls first, from the right edge leftward: clock,
	// notification bell, Control Center. Their widths come from their text,
	// so the title on the left gets the exact room that is left.
	tray := jlxTrayNow(config)
	clockText := tray.clock
	if clockText == "" {
		clockText = "--:--"
	}
	clockText = jlxTruncateRaw(config, "label", clockText, screenWidth/3)
	clockW := jlxTextWidthRaw(config, "label", clockText) + 2*jlxS(8)
	if clockW < ctrlH {
		clockW = ctrlH
	}
	right := screenWidth - padX
	clockRect := sdl.Rect{X: right - clockW, Y: padY, W: clockW, H: ctrlH}
	right -= clockW + gapX

	bellRect := sdl.Rect{X: right - ctrlH, Y: padY, W: ctrlH, H: ctrlH}
	right -= ctrlH + gapX

	ccLabelW := jlxTextWidth(config, "label", "Control Center")
	ccW := 2*jlxS(8) + iconS + jlxS(6) + ccLabelW
	if max := screenWidth * 2 / 5; ccW > max {
		ccW = max
	}
	if ccW < ctrlH {
		ccW = ctrlH
	}
	if max := screenWidth - 2*padX; ccW > max {
		ccW = max
	}
	ccRect := sdl.Rect{X: right - ccW, Y: padY, W: ccW, H: ctrlH}
	right -= ccW + gapX

	brandRect := sdl.Rect{X: padX, Y: padY, W: ctrlH, H: ctrlH}
	titleX := brandRect.X + brandRect.W + gapX
	titleMax := right - gapX - titleX
	if titleMax < 0 {
		titleMax = 0
	}
	titleIcon, titleText := jlxGlobalTitle()
	titleW := 2*jlxS(8) + iconS + jlxS(6) + jlxTextWidthRaw(config, "label", titleText)
	if titleW > titleMax {
		titleW = titleMax
	}
	if titleW < ctrlH && titleMax >= ctrlH {
		titleW = ctrlH
	}
	if titleW < 1 {
		titleW = 0
	}
	titleRect := sdl.Rect{X: titleX, Y: padY, W: titleW, H: ctrlH}

	// Brand mark: the system menu.
	if jlx.focusID == "gmb:menu" {
		jlxPanel(r, brandRect, jlxS(8), L.raised, L.accent)
		inset := jlxS(3)
		jlxBrandMark(r, sdl.Rect{X: brandRect.X + inset, Y: brandRect.Y + inset, W: brandRect.W - 2*inset, H: brandRect.H - 2*inset}, L)
	} else {
		jlxBrandMark(r, brandRect, L)
	}
	jlxAddHit("gmb:menu", brandRect, true, func(*Config) {
		jlxOpenGlobalMenu(brandRect.X, bar.H+jlxS(4))
	})

	// Active app/window title: its menu.
	if titleRect.W > 0 {
		if jlx.focusID == "gmb:title" {
			jlxPanel(r, titleRect, jlxS(8), L.raised, L.accent)
		}
		tx := titleRect.X + jlxS(8)
		room := titleRect.X + titleRect.W - jlxS(8) - tx
		if titleRect.W >= 2*jlxS(8)+iconS+jlxS(4) && room > iconS+jlxS(4)+jlxS(16) {
			iconRect := sdl.Rect{X: tx, Y: padY + (ctrlH-iconS)/2, W: iconS, H: iconS}
			iconDraw(r, titleIcon, iconRect, L.ink)
			tx += iconS + jlxS(6)
			room = titleRect.X + titleRect.W - jlxS(8) - tx
		}
		if room > 0 {
			label := jlxTruncateRaw(config, "label", titleText, room)
			jlxTextRaw(r, config, "label", label, L.ink, tx, jlxMidY(titleRect.Y, titleRect.H, "label"))
		}
		jlxAddHit("gmb:title", titleRect, true, func(c *Config) {
			if w := jlxActiveWindow(); w != nil {
				jlxWinMenu(w, titleRect.X+jlxS(4), bar.H+jlxS(4))
				return
			}
			jlxOpenGlobalMenu(titleRect.X+jlxS(4), bar.H+jlxS(4))
		})
	}

	// Control Center button.
	if jlx.focusID == "gmb:control" || jlx.controlCenter {
		jlxPanel(r, ccRect, ccRect.H/2, L.raised, L.accent)
	}
	cx := ccRect.X + jlxS(8)
	room := ccRect.X + ccRect.W - jlxS(8) - cx
	if room > 0 {
		if room >= iconS+jlxS(4)+jlxS(20) {
			iconRect := sdl.Rect{X: cx, Y: padY + (ctrlH-iconS)/2, W: iconS, H: iconS}
			jlxDrawSlidersIcon(r, iconRect, L.ink)
			cx += iconS + jlxS(6)
			room = ccRect.X + ccRect.W - jlxS(8) - cx
		}
		if room > 0 {
			label := jlxTruncate(config, "label", "Control Center", room)
			jlxText(r, config, "label", label, L.ink, cx, jlxMidY(ccRect.Y, ccRect.H, "label"))
		}
	}
	jlxAddHit("gmb:control", ccRect, true, func(*Config) { jlxControlCenterToggle() })

	// Notification bell with its unread badge.
	jlxDrawNotifyBell(r, config, L, bellRect)
	jlxAddHit("gmb:notify", bellRect, true, func(*Config) { jlxNotifyPanelToggle() })

	// Clock: the same month card as the shelf's clock.
	if jlx.focusID == "gmb:clock" {
		jlxPanel(r, clockRect, jlxS(8), L.raised, L.accent)
	}
	clockDraw := jlxTruncateRaw(config, "label", clockText, clockRect.W-2*jlxS(8))
	cw := jlxTextWidthRaw(config, "label", clockDraw)
	jlxTextRaw(r, config, "label", clockDraw, L.ink, clockRect.X+(clockRect.W-cw)/2, jlxMidY(clockRect.Y, clockRect.H, "label"))
	jlxAddHit("gmb:clock", clockRect, true, func(*Config) { jlxClockOpenFrom("gmb:clock") })
}

// ── Control Center ───────────────────────────────────────────────────────

type jlxCCGeom struct {
	panel, header, close sdl.Rect
	tiles                [4]sdl.Rect
	wallpaper, notify    sdl.Rect
	lock, settings       sdl.Rect
	tileH, rowH          int32
}

func jlxControlCenterOpen() {
	if jlx.screen != jlxScreenDesktop || jlxPrivacyCurtainActive() || jlx.pendingApp != nil {
		return
	}
	jlxWinKeepFocus()
	jlxWinDropKeyboard()
	jlx.startOpen = false
	jlx.taskbarMenu = false
	jlx.menu.open = false
	jlx.clockOpen = false
	jlxQuickLookReset()
	jlx.taskView = false
	jlx.switcher.open = false
	jlx.adjust = jlxAdjust{}
	jlx.notifyPanel = false
	jlx.controlCenter = true
	jlx.focusID = "cc:tile:theme"
	if jlxFixedSkin() {
		jlx.focusID = "cc:tile:shelf"
	}
	jlx.navFocus = true
	PlayToggleSound()
	frameMarkDirty()
}

func jlxControlCenterClose() {
	if !jlx.controlCenter {
		return
	}
	jlx.controlCenter = false
	if w := jlxActiveWindow(); w != nil && w.focus != "" {
		jlx.focusID = w.focus
		jlx.navFocus = false
	} else {
		jlx.focusID = "gmb:control"
		jlx.navFocus = true
	}
	PlayBackSound()
	frameMarkDirty()
}

func jlxControlCenterToggle() {
	if jlx.controlCenter {
		jlxControlCenterClose()
		return
	}
	jlxControlCenterOpen()
}

func jlxCCGeomNow(config *Config) jlxCCGeom {
	m := jlxM()
	area := jlxWorkArea()
	var g jlxCCGeom
	labels := [4]string{"Appearance", "Do not disturb", "Sound", "Display"}
	if jlxFixedSkin() {
		labels[0] = "Show shelf"
	}
	var maxLabelW int32
	for _, label := range labels {
		if w := jlxTextWidth(config, "label", label); w > maxLabelW {
			maxLabelW = w
		}
	}
	closeS := m.lineH[jlxRoleLabel] + jlxS(8)
	if closeS < jlxS(24) {
		closeS = jlxS(24)
	}
	headerH := m.lineH[jlxRoleHeading]
	if closeS > headerH {
		headerH = closeS
	}
	rowH := m.rowH
	if min := m.lineH[jlxRoleBody] + 2*m.pad; rowH < min {
		rowH = min
	}
	btnH := m.btnH
	if min := m.lineH[jlxRoleLabel] + 2*m.pad; btnH < min {
		btnH = min
	}
	iconS := m.icon
	if max := rowH - 2*m.pad; iconS > max && max > 0 {
		iconS = max
	}
	// The panel is wide enough for two tiles with their labels readable, and
	// then prefers its own comfortable width.
	minTileW := 2*m.pad + iconS + m.gap + maxLabelW
	w := jlxS(420)
	if need := 2*minTileW + m.gap + 2*m.pad; w < need {
		w = need
	}
	maxW := area.W - 2*m.pad
	if w > maxW {
		w = maxW
	}
	if w < jlxS(280) && maxW >= jlxS(280) {
		w = jlxS(280)
	}
	rowTop := m.lineH[jlxRoleLabel]
	if iconS > rowTop {
		rowTop = iconS
	}
	tileH := 2*m.pad + rowTop + jlxS(2) + m.lineH[jlxRoleCaption]
	h := 2*m.pad + headerH + 2*tileH + 2*rowH + btnH + 5*m.gap
	maxH := area.H - 2*m.gap
	if h > maxH {
		h = maxH
	}
	x := screenWidth - m.pad - w
	if x < area.X+m.pad {
		x = area.X + m.pad
	}
	y := area.Y + m.gap
	g.panel = sdl.Rect{X: x, Y: y, W: w, H: h}
	g.header = sdl.Rect{X: g.panel.X + m.pad, Y: g.panel.Y + m.pad, W: g.panel.W - 2*m.pad, H: headerH}
	g.close = sdl.Rect{X: g.panel.X + g.panel.W - m.pad - closeS, Y: g.panel.Y + m.pad + (headerH-closeS)/2, W: closeS, H: closeS}
	tileY := g.header.Y + g.header.H + m.gap
	tileW := (g.header.W - m.gap) / 2
	g.tiles[0] = sdl.Rect{X: g.panel.X + m.pad, Y: tileY, W: tileW, H: tileH}
	g.tiles[1] = sdl.Rect{X: g.panel.X + m.pad + tileW + m.gap, Y: tileY, W: tileW, H: tileH}
	g.tiles[2] = sdl.Rect{X: g.panel.X + m.pad, Y: tileY + tileH + m.gap, W: tileW, H: tileH}
	g.tiles[3] = sdl.Rect{X: g.panel.X + m.pad + tileW + m.gap, Y: tileY + tileH + m.gap, W: tileW, H: tileH}
	rowsY := tileY + 2*tileH + 2*m.gap
	g.wallpaper = sdl.Rect{X: g.panel.X + m.pad, Y: rowsY, W: g.header.W, H: rowH}
	g.notify = sdl.Rect{X: g.panel.X + m.pad, Y: rowsY + rowH + m.gap, W: g.header.W, H: rowH}
	btnY := rowsY + 2*rowH + 2*m.gap
	btnW := (g.header.W - m.gap) / 2
	g.lock = sdl.Rect{X: g.panel.X + m.pad, Y: btnY, W: btnW, H: btnH}
	g.settings = sdl.Rect{X: g.panel.X + m.pad + btnW + m.gap, Y: btnY, W: btnW, H: btnH}
	g.tileH, g.rowH = tileH, rowH
	return g
}

func jlxCCBool(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

func jlxCCTile(r *sdl.Renderer, config *Config, L jlxPalette, id, label, value, icon string, on bool, rect sdl.Rect, act func(*Config)) {
	m := jlxM()
	border := L.border
	fill := L.surface2
	if on {
		fill = jlxMix(L.surface2, L.accent, 0.16)
		border = jlxMix(L.border, L.accent, 0.45)
	}
	if jlx.focusID == id {
		fill, border = L.raised, L.accent
	}
	jlxPanel(r, rect, jlxS(12), fill, border)
	iconS := m.icon
	if max := rect.H - 2*m.pad; iconS > max && max > 0 {
		iconS = max
	}
	rowTop := m.lineH[jlxRoleLabel]
	if iconS > rowTop {
		rowTop = iconS
	}
	iconRect := sdl.Rect{X: rect.X + m.pad, Y: rect.Y + m.pad + (rowTop-iconS)/2, W: iconS, H: iconS}
	ink := L.muted
	if on {
		ink = L.accent
	}
	iconDraw(r, icon, iconRect, ink)
	labelX := iconRect.X + iconS + m.gap
	labelRoom := rect.X + rect.W - m.pad - labelX
	if labelRoom > 0 {
		jlxText(r, config, "label", jlxTruncate(config, "label", label, labelRoom), L.ink, labelX, jlxMidY(rect.Y+m.pad, rowTop, "label"))
	}
	valY := rect.Y + m.pad + rowTop + jlxS(2)
	valRoom := rect.W - 2*m.pad
	if valRoom > 0 && valY+m.lineH[jlxRoleCaption] <= rect.Y+rect.H {
		jlxText(r, config, "caption", jlxTruncate(config, "caption", value, valRoom), L.muted, rect.X+m.pad, valY)
	}
	jlxAddHit(id, rect, true, act)
}

func jlxCCRow(r *sdl.Renderer, config *Config, L jlxPalette, id, icon, label, value string, rect sdl.Rect, act func(*Config)) {
	m := jlxM()
	border := L.border
	fill := L.surface2
	if jlx.focusID == id {
		fill, border = L.raised, L.accent
	}
	jlxPanel(r, rect, jlxS(10), fill, border)
	iconS := m.icon
	if max := rect.H - 2*m.pad; iconS > max && max > 0 {
		iconS = max
	}
	iconRect := sdl.Rect{X: rect.X + m.pad, Y: rect.Y + (rect.H-iconS)/2, W: iconS, H: iconS}
	iconDraw(r, icon, iconRect, L.muted)
	x := rect.X + m.pad + iconS + m.gap
	right := rect.X + rect.W - m.pad
	labelText := jlxTruncate(config, "body", label, right-x-m.gap)
	labelW := jlxTextWidth(config, "body", labelText)
	valRoom := right - x - labelW - m.gap
	if valRoom < 0 {
		valRoom = 0
	}
	valText := jlxTruncate(config, "caption", value, valRoom)
	valW := jlxTextWidth(config, "caption", valText)
	jlxText(r, config, "body", labelText, L.ink, x, jlxMidY(rect.Y, rect.H, "body"))
	if valW > 0 {
		jlxText(r, config, "caption", valText, L.muted, right-valW, jlxMidY(rect.Y, rect.H, "caption"))
	}
	jlxAddHit(id, rect, true, act)
}

func jlxDrawControlCenter(r *sdl.Renderer, config *Config, L jlxPalette) {
	if r == nil || !jlx.controlCenter {
		return
	}
	m := jlxM()
	g := jlxCCGeomNow(config)
	jlxAddHit("cc:bg", sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight}, false, func(*Config) {
		jlxControlCenterClose()
	})
	fill := L.surface
	fill.A = 250
	jlxPanel(r, sdl.Rect{X: g.panel.X + jlxS(6), Y: g.panel.Y + jlxS(8), W: g.panel.W, H: g.panel.H}, jlxS(18), sdl.Color{R: 0, G: 0, B: 0, A: 110}, sdl.Color{})
	jlxPanel(r, g.panel, jlxS(18), fill, L.border)
	jlxAddHit("cc:card", g.panel, false, nil)

	titleRoom := g.close.X - m.gap - g.header.X
	jlxText(r, config, "heading", jlxTruncate(config, "heading", "Control Center", titleRoom), L.ink,
		g.header.X, jlxMidY(g.header.Y, g.header.H, "heading"))
	closeFill := L.surface2
	closeBorder := L.border
	if jlx.focusID == "cc:close" {
		closeFill, closeBorder = L.raised, L.accent
	}
	jlxPanel(r, g.close, jlxS(9), closeFill, closeBorder)
	jlxCenterText(r, config, "label", "×", L.ink, g.close.X+g.close.W/2, jlxMidY(g.close.Y, g.close.H, "label"))
	jlxAddHit("cc:close", g.close, true, func(*Config) { jlxControlCenterClose() })

	dnd := jlxNc.dndOn()
	if jlxFixedSkin() {
		shown := !jlx.state.Collapsed
		jlxCCTile(r, config, L, "cc:tile:shelf", "Show shelf", jlxCCBool(shown), "monitor", shown, g.tiles[0], func(*Config) {
			jlxNotifyToggleShelf()
		})
	} else {
		theme := jlxThemeName()
		dark := theme != "light"
		icon := "moon"
		if !dark {
			icon = "sun"
		}
		jlxCCTile(r, config, L, "cc:tile:theme", "Appearance", jlxThemeLabel(theme), icon, dark, g.tiles[0], func(c *Config) {
			jlxNotifyToggleTheme(c)
		})
	}
	jlxCCTile(r, config, L, "cc:tile:dnd", "Do not disturb", jlxCCBool(dnd), "moon", dnd, g.tiles[1], func(*Config) {
		jlxNotifyToggleDND()
	})
	volPct, volKnown := jlxCCVolumeNow()
	soundOn := !(volKnown && volPct == 0)
	soundVal := "On"
	if volKnown {
		if volPct == 0 {
			soundVal = "Muted"
		} else {
			soundVal = fmt.Sprintf("%d%%", volPct)
		}
	}
	jlxCCTile(r, config, L, "cc:tile:sound", "Sound", soundVal, "volume", soundOn, g.tiles[2], func(c *Config) {
		jlxCCVolumeToggle(c)
		PlayToggleSound()
		frameMarkDirty()
	})
	briPct, briKnown := jlxCCBrightnessNow()
	dim := brightnessDimmed(briPct, briKnown)
	briVal := "On"
	if dim {
		briVal = "Dim"
	} else if briKnown {
		briVal = fmt.Sprintf("%d%%", briPct)
	}
	jlxCCTile(r, config, L, "cc:tile:display", "Display", briVal, "sun", !dim, g.tiles[3], func(c *Config) {
		jlxCCBrightnessToggle(c)
		PlayToggleSound()
		frameMarkDirty()
	})

	jlxCCRow(r, config, L, "cc:wallpaper", "image", "Wallpaper", jlxWallpaperLabel(), g.wallpaper, func(c *Config) {
		jlxControlCenterClose()
		jlxOpenWallpapers(c)
	})
	unread := jlxNc.unread()
	notifVal := "Open"
	if unread > 0 {
		notifVal = fmt.Sprintf("%d unread", unread)
	}
	jlxCCRow(r, config, L, "cc:notify", "bell", "Notifications", notifVal, g.notify, func(*Config) {
		jlxControlCenterClose()
		jlxNotifyPanelOpen()
	})
	jlxButton(r, config, L, "cc:lock", g.lock, "Lock", false, func(c *Config) {
		jlxControlCenterClose()
		jlxLock(c)
	})
	jlxButton(r, config, L, "cc:settings", g.settings, "Settings", false, func(c *Config) {
		jlxControlCenterClose()
		jlxOpenSettings(c)
	})
}
