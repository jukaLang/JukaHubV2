package main

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type consoleOrderPanel struct {
	open    bool
	cursor  int
	scroll  int
	items   []string
	panel   sdl.Rect
	rowHits []gameLibRowHit
	dirty   bool
}

var consoleOrderUI consoleOrderPanel

func buildConsoleOrder() []string {
	systems := []string{}
	for _, s := range gameLib.lib.Systems {
		if s.Name == continueSystemName {
			continue
		}
		systems = append(systems, libraryCleanConsoleName(s.Name))
	}
	// Apply saved order first.
	order := libraryConsoleOrder()
	if len(order) > 0 {
		rank := map[string]int{}
		for i, n := range order {
			rank[strings.ToLower(libraryCleanConsoleName(n))] = i
		}
		// stable: saved first, then rest in discovered order
		saved := []string{}
		rest := []string{}
		for _, s := range systems {
			if _, ok := rank[strings.ToLower(s)]; ok {
				saved = append(saved, s)
			} else {
				rest = append(rest, s)
			}
		}
		// sort saved by rank
		// simple insertion
		for i := 1; i < len(saved); i++ {
			for j := i; j > 0 && rank[strings.ToLower(saved[j-1])] > rank[strings.ToLower(saved[j])]; j-- {
				saved[j], saved[j-1] = saved[j-1], saved[j]
			}
		}
		systems = append(saved, rest...)
	}
	// dedup
	return libraryCleanConsoleOrder(systems)
}

func openConsoleOrder() bool {
	if !gameLib.open || gameOptsUI.open || gameRandomUI.open || hiddenItemsUI.open || consoleOrderUI.open || playNextUI.open || gmetaSheetOpen() {
		return false
	}
	items := buildConsoleOrder()
	if len(items) < 2 {
		ShowToast("Need at least two consoles", ToastKindInfo)
		return false
	}
	consoleOrderUI = consoleOrderPanel{open: true, items: items}
	PlayActivateSound()
	return true
}

func closeConsoleOrder(save bool) {
	if !consoleOrderUI.open {
		return
	}
	if save {
		setLibraryConsoleOrder(consoleOrderUI.items)
		refreshLibraryView()
		ShowToast("Console order saved", ToastKindSuccess)
	}
	consoleOrderUI = consoleOrderPanel{}
	PlayBackSound()
}

func consoleOrderMove(delta int) {
	n := len(consoleOrderUI.items)
	if n == 0 || delta == 0 {
		return
	}
	consoleOrderUI.cursor = ((consoleOrderUI.cursor+delta)%n + n) % n
	PlayNavSound()
}

func consoleOrderShift(delta int) {
	i := consoleOrderUI.cursor
	j := i + delta
	if i < 0 || i >= len(consoleOrderUI.items) || j < 0 || j >= len(consoleOrderUI.items) {
		return
	}
	consoleOrderUI.items[i], consoleOrderUI.items[j] = consoleOrderUI.items[j], consoleOrderUI.items[i]
	consoleOrderUI.cursor = j
	consoleOrderUI.dirty = true
	PlayNavSound()
}

func handleConsoleOrderKey(e *sdl.KeyboardEvent) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !consoleOrderUI.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		consoleOrderMove(-1)
	case sdl.K_DOWN:
		consoleOrderMove(1)
	case sdl.K_LEFT:
		consoleOrderShift(-1)
	case sdl.K_RIGHT:
		consoleOrderShift(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		closeConsoleOrder(true)
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		closeConsoleOrder(false)
	}
	return true
}

func ctrlConsoleOrder(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN || !consoleOrderUI.open {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		consoleOrderMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		consoleOrderMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		consoleOrderShift(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		consoleOrderShift(1)
	case sdl.CONTROLLER_BUTTON_A:
		closeConsoleOrder(true)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		closeConsoleOrder(false)
	}
	return true
}

func handleConsoleOrderMouse(mx, my int32) bool {
	if !consoleOrderUI.open {
		return false
	}
	for _, hit := range consoleOrderUI.rowHits {
		if pointInRect(mx, my, hit.rect) {
			consoleOrderUI.cursor = hit.index
			return true
		}
	}
	if consoleOrderUI.panel.W > 0 && pointInRect(mx, my, consoleOrderUI.panel) {
		return true
	}
	closeConsoleOrder(false)
	return true
}

func renderConsoleOrder(renderer *sdl.Renderer, config *Config) {
	if !consoleOrderUI.open || renderer == nil {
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
	items := consoleOrderUI.items
	if len(items) == 0 {
		closeConsoleOrder(false)
		return
	}
	if consoleOrderUI.cursor >= len(items) {
		consoleOrderUI.cursor = len(items) - 1
	}
	if consoleOrderUI.cursor < 0 {
		consoleOrderUI.cursor = 0
	}
	smallH := int32(font.Height())
	medH := int32(medium.Height())
	const pad = OverlayPadX
	rowH := max32(40, medH+12)
	header := UIPanelHeader("Console order", pluralizeCount(len(items), "console", "consoles"), "list")
	headerH := UIPanelHeaderBand(config, header, 14)
	footerH := int32(14) + smallH
	panelW := int32(420)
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
	if consoleOrderUI.cursor < consoleOrderUI.scroll {
		consoleOrderUI.scroll = consoleOrderUI.cursor
	}
	if consoleOrderUI.cursor >= consoleOrderUI.scroll+visible {
		consoleOrderUI.scroll = consoleOrderUI.cursor - visible + 1
	}
	if consoleOrderUI.scroll > len(items)-visible {
		consoleOrderUI.scroll = len(items) - visible
	}
	if consoleOrderUI.scroll < 0 {
		consoleOrderUI.scroll = 0
	}
	panelH := headerH + rowH*int32(visible) + footerH
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	consoleOrderUI.panel = card

	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	bodyY := panelY + headerH
	innerW := panelW - 2*pad
	consoleOrderUI.rowHits = consoleOrderUI.rowHits[:0]
	focusColor := installHighlight()
	for i := consoleOrderUI.scroll; i < len(items) && i < consoleOrderUI.scroll+visible; i++ {
		item := items[i]
		rect := sdl.Rect{X: panelX + pad, Y: bodyY + int32(i-consoleOrderUI.scroll)*rowH, W: innerW, H: rowH - 6}
		consoleOrderUI.rowHits = append(consoleOrderUI.rowHits, gameLibRowHit{index: i, rect: rect})
		selected := i == consoleOrderUI.cursor
		bg := WithAlpha(ColorSurfaceRow, 165)
		if selected {
			bg = WithAlpha(focusColor, 46)
		}
		fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 8, bg)
		if selected {
			strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 8, themeFocusRingWidth(), focusColor)
		}
		renderText(renderer, config, medium, ellipsize(medium, item, rect.W-40), ColorTextPrimary(), rect.X+14, rect.Y+6)
		if selected {
			renderText(renderer, config, font, "Left/Right move", ColorTextTertiary(), rect.X+14, rect.Y+6+medH+2)
		}
	}
	hint := hintLine(FooterHint{"D-Pad", "Choose"}, FooterHint{"Left/Right", "Move"}, FooterHint{"A", "Save"}, FooterHint{"B", "Cancel"})
	renderText(renderer, config, font, ellipsize(font, hint, innerW), ColorTextSecondary(),
		panelX+pad, panelY+panelH-footerH+2)
}
