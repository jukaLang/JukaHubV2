package main

// allapps.go — the All apps screen.
//
// The Start menu files its rows under groups: Screens, Games, Tools, Plugins,
// Device. Finding one means opening a group and scrolling its list. All apps
// is the same menu flattened into one grid — every row the Start menu offers,
// in the menu's own group order, opened the same way startMenuActivateEntry
// opens a row. The Start menu's first Screens row opens it.
//
// The grid is built from startMenuGroups, so a row the menu filters out (a
// screen Kiosk mode keeps shut, a tool this device does not have) is not here
// either; the All apps row itself is left out, or it would open itself.

import (
	"fmt"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	allAppsSceneName = "All apps"
	allAppsEntryName = "All apps"

	allAppsMinTileW = int32(172)
	allAppsTileH    = int32(90)
	allAppsTileGap  = int32(10)
	allAppsTilePad  = int32(12)
	allAppsIconBox  = int32(30)
)

// allAppsItem is one row of the grid.
type allAppsItem struct {
	// id keeps the focus on the same app across entries: the group and the
	// name, which the menu already keeps unique.
	id      string
	entry   startMenuEntry
	group   string
	blocked string
}

// allAppsState is the screen's state: the list rebuilt on every entry, the
// focus and scroll, and the grid laid out on the last frame.
type allAppsState struct {
	visit tbxVisit
	nav   tbxNav
	items []allAppsItem
}

var allAppsScreen allAppsState

// allAppsOpen opens the flat view of the Start menu. Cross-area contract: the
// Start menu's All apps row calls it.
func allAppsOpen(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	startMenuDismiss()
	startMenuCloseOverlays()
	tbxOpenScene(config, allAppsSceneName)
}

// allAppsBuild lists every Start menu row once, in the menu's group order.
func allAppsBuild(config *Config) []allAppsItem {
	if config == nil {
		return nil
	}
	var out []allAppsItem
	seen := make(map[string]bool)
	for _, group := range startMenuGroups(config) {
		for _, entry := range group.items {
			if entry.name == "" || entry.name == allAppsEntryName || seen[entry.name] {
				continue
			}
			seen[entry.name] = true
			item := allAppsItem{
				id:    group.name + "\x00" + entry.name,
				entry: entry,
				group: group.name,
			}
			if entry.scene != "" {
				if reason, blocked := offlineSceneBlock(entry.scene); blocked {
					item.blocked = reason
				}
			}
			out = append(out, item)
		}
	}
	return out
}

// allAppsEnter rebuilds the grid. The focus is kept by id, so coming back from
// an app leaves the cursor on it.
func allAppsEnter(config *Config) {
	allAppsScreen.items = allAppsBuild(config)
}

type allAppsScene struct{ sceneBase }

func (allAppsScene) render(r *sdl.Renderer, c *Config) bool {
	if r == nil {
		return true
	}
	if allAppsScreen.visit.begin() {
		allAppsEnter(c)
	}
	fonts, ok := tbxLoadFonts(c)
	if !ok {
		return true
	}
	n := len(allAppsScreen.items)
	status := fmt.Sprintf("%d apps", n)
	if n == 1 {
		status = "1 app"
	}
	header := tbxHeader(allAppsEntryName, "Every row of the Start menu, in one grid", "apps", status, ColorTextTertiary())
	frame := tbxBeginFrame(r, c, header)
	body := frame.bodyRect()
	nav := &allAppsScreen.nav
	nav.begin(body.Y, body.H)
	tbxClip(r, body)

	if n == 0 {
		renderText(r, c, fonts.small, "The Start menu has no entries on this config.",
			ColorTextTertiary(), body.X, body.Y+8)
	} else {
		gap := scaleX(allAppsTileGap, screenWidth)
		cols := (body.W + gap) / (scaleX(allAppsMinTileW, screenWidth) + gap)
		if cols < 1 {
			cols = 1
		}
		tileW := (body.W - gap*(cols-1)) / cols
		tileH := scaleY(allAppsTileH, screenHeight)
		if need := fonts.smallH + fonts.tinyH + scaleY(34, screenHeight); tileH < need {
			tileH = need
		}
		top := body.Y - nav.scroll
		for i, item := range allAppsScreen.items {
			col, row := i%int(cols), i/int(cols)
			rect := sdl.Rect{
				X: body.X + int32(col)*(tileW+gap),
				Y: int32(row) * (tileH + gap),
				W: tileW,
				H: tileH,
			}
			// Every tile joins the focus list, drawn or not: paging and the
			// mouse hit test walk the whole grid.
			nav.add(item.id, rect, row, false)
			screen := rect
			screen.Y += top
			if screen.Y+screen.H < body.Y || screen.Y > body.Y+body.H {
				continue
			}
			focused := nav.focused(item.id)
			hovered := pointInRect(mouseX, mouseY, screen)
			allAppsDrawTile(r, c, fonts, screen, item, focused, hovered)
		}
	}
	tbxUnclip(r)
	nav.end()
	tbxDrawScrollbar(r, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(r, c)
	return true
}

// allAppsDrawTile draws one app: Home's glass card, the icon in a glass badge,
// the name, then the group it comes from (or why it cannot open now).
func allAppsDrawTile(r *sdl.Renderer, c *Config, fonts tbxFonts, cell sdl.Rect, item allAppsItem, focused, hovered bool) {
	if focused {
		drawGlassFocusGlow(r, cell)
	}
	drawGlassSurface(r, cell, 16, glassState{Focused: focused, Hovered: hovered && !focused})

	pad := scaleX(allAppsTilePad, screenWidth)
	box := sdl.Rect{
		X: cell.X + pad, Y: cell.Y + pad,
		W: scaleX(allAppsIconBox, screenWidth), H: scaleX(allAppsIconBox, screenWidth),
	}
	glyphBox := drawGlassBadge(r, box)
	ink := ColorTextSecondary()
	if focused {
		ink = ColorTextPrimary()
	}
	glyph := startMenuGlyph(item.entry)
	if glyph != "" {
		drawHomeGlyphTinted(r, glyph, glyphBox, ink)
	} else if fonts.title != nil {
		mark := item.entry.icon
		if mark == "" {
			mark = item.entry.name
		}
		tw, th := measureText(fonts.title, mark)
		renderText(r, c, fonts.title, ellipsize(fonts.title, mark, glyphBox.W),
			ink, glyphBox.X+(glyphBox.W-tw)/2, glyphBox.Y+(glyphBox.H-th)/2)
	}

	nameY := box.Y + box.H + scaleY(6, screenHeight)
	nameW := cell.W - 2*pad
	nameInk := ColorTextPrimary()
	if item.blocked != "" {
		nameInk = ColorTextTertiary()
	}
	renderText(r, c, fonts.small, ellipsize(fonts.small, item.entry.name, nameW),
		nameInk, cell.X+pad, nameY)

	// The group name, not its singular: in a flat grid "Screen" under every
	// app says nothing, while "Screens" / "Tools" / "Games" groups the grid.
	caption := item.group
	if item.entry.badge != "" {
		caption += " · " + item.entry.badge
	}
	if item.blocked != "" {
		caption = item.blocked
	}
	renderText(r, c, fonts.tiny, ellipsize(fonts.tiny, caption, nameW),
		ColorTextTertiary(), cell.X+pad, nameY+fonts.smallH+2)
}

func allAppsSceneAction(config *Config, act tbxAction) bool {
	nav := &allAppsScreen.nav
	switch act {
	case tbxActConfirm:
		if cur, ok := nav.current(); ok {
			allAppsActivate(config, cur.id)
		}
		return true
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

// allAppsActivate opens the app the id names, through the Start menu's own
// activation, so an action row, the Tools hub and the offline refusal behave
// exactly as they do in the menu.
func allAppsActivate(config *Config, id string) {
	for _, item := range allAppsScreen.items {
		if item.id != id {
			continue
		}
		if opened := startMenuActivateEntry(config, item.entry); opened {
			PlayActivateSound()
			return
		}
		return
	}
}

func allAppsSceneClick(mx, my int32, config *Config) bool {
	it, ok := allAppsScreen.nav.hit(mx, my)
	if !ok {
		return false
	}
	allAppsScreen.nav.focus = it.id
	allAppsActivate(config, it.id)
	return true
}

func allAppsSceneHints() []FooterHint {
	hints := []FooterHint{
		{Button: "D-Pad", Label: "Navigate"},
		{Button: "L1/R1", Label: "Page"},
		{Button: "A", Label: "Open"},
	}
	return append(hints, FooterHint{Button: "B", Label: "Back"})
}

func (allAppsScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), allAppsSceneAction)
}

func (allAppsScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), allAppsSceneAction)
}

func init() { registerScene(allAppsScene{sceneBase{name: allAppsSceneName}}) }
