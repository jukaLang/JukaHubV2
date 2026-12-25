package main

// hidden_items.go — the Hidden items manager in the Games Library.
//
// The library can hide a game (Visibility in Game options), every game of a
// console (Console visibility) and empty consoles on their own. Until now the
// only way back was Show hidden and browsing to the item, finding it between
// everything it was hidden with. This sheet, opened from the library menu
// (Select / M → Hidden games and consoles…), lists every hidden console and
// every hidden game on the card in one place: A puts the highlighted one back,
// X puts them all back, and B closes the sheet.

import (
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// hiddenItem is one row of the manager: a hidden console or a hidden game.
type hiddenItem struct {
	console bool
	system  string
	key     string
	title   string
	detail  string
}

type hiddenItemsPanel struct {
	open    bool
	cursor  int
	scroll  int
	items   []hiddenItem
	panel   sdl.Rect
	rowHits []gameLibRowHit
}

var hiddenItemsUI hiddenItemsPanel

// buildHiddenItems lists the hidden consoles from the library view and the
// hidden games of the current scan. Consoles come first, then the games by
// console and title.
func buildHiddenItems() []hiddenItem {
	snap := libraryViewSnapshot()
	counts := map[string]int{}
	for _, system := range gameLib.lib.Systems {
		counts[strings.ToLower(libraryCleanConsoleName(system.Name))] += len(system.Games)
	}
	items := make([]hiddenItem, 0, len(snap.HiddenConsoles))
	for _, name := range snap.HiddenConsoles {
		detail := "Console"
		if n := counts[strings.ToLower(libraryCleanConsoleName(name))]; n > 0 {
			detail = "Console · " + pluralizeCount(n, "game", "games")
		}
		items = append(items, hiddenItem{console: true, system: name, title: name, detail: detail})
	}
	var games []hiddenItem
	for _, system := range gameLib.lib.Systems {
		if system.Name == continueSystemName {
			continue
		}
		for _, game := range system.Games {
			if !game.Hidden {
				continue
			}
			title := strings.TrimSpace(game.Label())
			if title == "" {
				title = game.Title
			}
			games = append(games, hiddenItem{
				system: system.Name,
				key:    game.ContentKey,
				title:  title,
				detail: system.Name + " · Game",
			})
		}
	}
	sort.SliceStable(games, func(i, j int) bool {
		if games[i].system != games[j].system {
			return games[i].system < games[j].system
		}
		return strings.ToLower(games[i].title) < strings.ToLower(games[j].title)
	})
	return append(items, games...)
}

// hiddenItemsCount is how many rows the manager would show; the library menu
// uses it to decide whether its row is offered.
func hiddenItemsCount() int {
	return len(buildHiddenItems())
}

// openHiddenItemsManager shows the sheet. It reports false when another sheet
// owns the library or nothing is hidden.
func openHiddenItemsManager() bool {
	if !gameLib.open || gameOptsUI.open || gameRandomUI.open || gmetaSheetOpen() || gameLibMenu.open || playNextUI.open {
		return false
	}
	items := buildHiddenItems()
	if len(items) == 0 {
		ShowToast("Nothing is hidden", ToastKindInfo)
		return false
	}
	hiddenItemsUI = hiddenItemsPanel{open: true, items: items}
	PlayActivateSound()
	return true
}

func resetHiddenItemsManager() {
	hiddenItemsUI = hiddenItemsPanel{}
}

func closeHiddenItemsManager() {
	if !hiddenItemsUI.open {
		return
	}
	resetHiddenItemsManager()
	PlayBackSound()
}

func hiddenItemsMove(delta int) {
	n := len(hiddenItemsUI.items)
	if n == 0 || delta == 0 {
		return
	}
	hiddenItemsUI.cursor = ((hiddenItemsUI.cursor+delta)%n + n) % n
	PlayNavSound()
}

// hiddenItemsClamp keeps the cursor on a row and the list from overshooting
// after an unhide shortened it.
func hiddenItemsClamp() {
	n := len(hiddenItemsUI.items)
	if n == 0 {
		hiddenItemsUI.cursor, hiddenItemsUI.scroll = 0, 0
		return
	}
	if hiddenItemsUI.cursor >= n {
		hiddenItemsUI.cursor = n - 1
	}
	if hiddenItemsUI.cursor < 0 {
		hiddenItemsUI.cursor = 0
	}
	if hiddenItemsUI.scroll > hiddenItemsUI.cursor {
		hiddenItemsUI.scroll = hiddenItemsUI.cursor
	}
	if hiddenItemsUI.scroll < 0 {
		hiddenItemsUI.scroll = 0
	}
}

// hiddenItemsUnhideSelected restores the highlighted console or game.
func hiddenItemsUnhideSelected() {
	if !hiddenItemsUI.open || hiddenItemsUI.cursor < 0 || hiddenItemsUI.cursor >= len(hiddenItemsUI.items) {
		return
	}
	item := hiddenItemsUI.items[hiddenItemsUI.cursor]
	if item.console {
		setLibraryConsoleHidden(item.system, false)
		ShowToast(item.system+" is visible again", ToastKindSuccess)
	} else {
		if strings.TrimSpace(item.key) == "" {
			return
		}
		setLibraryGameHidden(item.key, false)
		ShowToast(item.title+" is visible again", ToastKindSuccess)
	}
	refreshLibraryView()
	hiddenItemsUI.items = buildHiddenItems()
	hiddenItemsClamp()
	if len(hiddenItemsUI.items) == 0 {
		resetHiddenItemsManager()
	}
	PlayActivateSound()
}

// hiddenItemsUnhideAll restores every hidden console and hidden game at once.
func hiddenItemsUnhideAll() {
	if !hiddenItemsUI.open || len(hiddenItemsUI.items) == 0 {
		return
	}
	libraryUnhideAll()
	refreshLibraryView()
	resetHiddenItemsManager()
	ShowToast("All hidden games and consoles are visible again", ToastKindSuccess)
	PlayActivateSound()
}

// handleHiddenItemsKey consumes every key while the sheet is open, so the
// library behind it neither scrolls nor launches anything.
func handleHiddenItemsKey(e *sdl.KeyboardEvent) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !hiddenItemsUI.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		hiddenItemsMove(-1)
	case sdl.K_DOWN:
		hiddenItemsMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		hiddenItemsUnhideSelected()
	case sdl.K_x, sdl.K_u:
		hiddenItemsUnhideAll()
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		closeHiddenItemsManager()
	}
	return true
}

func ctrlHiddenItems(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN || !hiddenItemsUI.open {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		hiddenItemsMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		hiddenItemsMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		hiddenItemsUnhideSelected()
	case sdl.CONTROLLER_BUTTON_X:
		hiddenItemsUnhideAll()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		closeHiddenItemsManager()
	}
	return true
}

// handleHiddenItemsMouse unhides a clicked row or dismisses the sheet. A click
// on the card is consumed so the library does not launch the game behind it.
func handleHiddenItemsMouse(mx, my int32) bool {
	if !hiddenItemsUI.open {
		return false
	}
	for _, hit := range hiddenItemsUI.rowHits {
		if pointInRect(mx, my, hit.rect) {
			hiddenItemsUI.cursor = hit.index
			hiddenItemsUnhideSelected()
			return true
		}
	}
	if hiddenItemsUI.panel.W > 0 && pointInRect(mx, my, hiddenItemsUI.panel) {
		return true
	}
	closeHiddenItemsManager()
	return true
}

// renderHiddenItemsManager draws the manager sheet over the library.
func renderHiddenItemsManager(renderer *sdl.Renderer, config *Config) {
	if !hiddenItemsUI.open || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if medium == nil {
		medium = font
	}
	items := hiddenItemsUI.items
	if len(items) == 0 {
		resetHiddenItemsManager()
		return
	}
	hiddenItemsClamp()
	smallH := int32(font.Height())
	medH := int32(medium.Height())

	const pad = OverlayPadX
	rowH := max32(66, medH+smallH+26)
	header := UIPanelHeader("Hidden items", pluralizeCount(len(items), "hidden item", "hidden items"), "list")
	headerH := UIPanelHeaderBand(config, header, 14)
	footerH := int32(14) + smallH
	panelW := int32(640)
	if panelW > screenWidth-64 {
		panelW = screenWidth - 64
	}
	maxH := screenHeight - 24
	visible := int((maxH - headerH - footerH) / rowH)
	if visible < 1 {
		visible = 1
	}
	if visible > len(items) {
		visible = len(items)
	}
	if hiddenItemsUI.cursor < hiddenItemsUI.scroll {
		hiddenItemsUI.scroll = hiddenItemsUI.cursor
	}
	if hiddenItemsUI.cursor >= hiddenItemsUI.scroll+visible {
		hiddenItemsUI.scroll = hiddenItemsUI.cursor - visible + 1
	}
	if hiddenItemsUI.scroll > len(items)-visible {
		hiddenItemsUI.scroll = len(items) - visible
	}
	if hiddenItemsUI.scroll < 0 {
		hiddenItemsUI.scroll = 0
	}
	panelH := headerH + rowH*int32(visible) + footerH
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	hiddenItemsUI.panel = card

	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	bodyY := panelY + headerH
	innerW := panelW - 2*pad
	hiddenItemsUI.rowHits = hiddenItemsUI.rowHits[:0]
	focusColor := installHighlight()
	for i := hiddenItemsUI.scroll; i < len(items) && i < hiddenItemsUI.scroll+visible; i++ {
		item := items[i]
		rect := sdl.Rect{X: panelX + pad, Y: bodyY + int32(i-hiddenItemsUI.scroll)*rowH, W: innerW, H: rowH - 8}
		hiddenItemsUI.rowHits = append(hiddenItemsUI.rowHits, gameLibRowHit{index: i, rect: rect})
		selected := i == hiddenItemsUI.cursor
		bg := WithAlpha(ColorSurfaceRow, 165)
		if selected {
			bg = WithAlpha(focusColor, 46)
		}
		fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, bg)
		if selected {
			strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, themeFocusRingWidth(), focusColor)
		}
		renderText(renderer, config, medium, ellipsize(medium, item.title, rect.W-28), ColorTextPrimary(), rect.X+14, rect.Y+8)
		detailColor := ColorTextTertiary()
		if selected {
			detailColor = ColorTextSecondary()
		}
		renderText(renderer, config, font, ellipsize(font, item.detail, rect.W-28), detailColor, rect.X+14, rect.Y+8+medH+4)
	}

	hint := hintLine(FooterHint{"D-Pad", "Choose"}, FooterHint{"A", "Unhide"}, FooterHint{"X", "Unhide all"}, FooterHint{"B", "Close"})
	renderText(renderer, config, font, ellipsize(font, hint, innerW), ColorTextSecondary(),
		panelX+pad, panelY+panelH-footerH+2)
}
