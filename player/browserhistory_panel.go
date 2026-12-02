package main

// browserhistory_panel.go — the pages the reader has been to.
//
// Back and Forward step through this same list one entry at a time; the
// panel is the whole list at once, so a page from several visits ago can be
// reopened without pressing Back that many times. It is the browser's own
// navigation history, not the saved-page list.

import (
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type browserHistoryPanelState struct {
	open   bool
	cursor int
	scroll int
}

var browserHistoryPanel browserHistoryPanelState

var browserHistoryRowHits []struct {
	index int
	rect  sdl.Rect
}

var browserHistoryPanelRect sdl.Rect

// browserHistoryList returns the visited pages, newest first, without
// duplicates. The underlying history keeps every visit so Back and Forward
// behave; the panel shows one row per page.
func browserHistoryList() []string {
	browserState.mu.Lock()
	defer browserState.mu.Unlock()
	seen := map[string]bool{}
	out := make([]string, 0, len(browserState.history))
	for i := len(browserState.history) - 1; i >= 0; i-- {
		u := strings.TrimSpace(browserState.history[i])
		if u == "" {
			continue
		}
		key := browserBookmarkKey(u)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, u)
	}
	return out
}

func openBrowserHistoryPanel(config *Config) {
	if len(browserHistoryList()) == 0 {
		ShowToast("No pages visited yet", ToastKindInfo)
		return
	}
	browserHistoryPanel = browserHistoryPanelState{open: true}
	browserHistoryRowHits = nil
	browserHistoryPanelRect = sdl.Rect{}
	PlayActivateSound()
}

func closeBrowserHistoryPanel() {
	if !browserHistoryPanel.open {
		return
	}
	browserHistoryPanel = browserHistoryPanelState{}
	browserHistoryRowHits = nil
	browserHistoryPanelRect = sdl.Rect{}
	PlayBackSound()
}

func browserHistoryPanelMove(delta int) {
	history := browserHistoryList()
	if len(history) == 0 {
		closeBrowserHistoryPanel()
		return
	}
	browserHistoryPanel.cursor += delta
	if browserHistoryPanel.cursor < 0 {
		browserHistoryPanel.cursor = len(history) - 1
	}
	if browserHistoryPanel.cursor >= len(history) {
		browserHistoryPanel.cursor = 0
	}
	PlayNavSound()
}

func browserHistoryPanelActivate(config *Config) {
	history := browserHistoryList()
	if browserHistoryPanel.cursor < 0 || browserHistoryPanel.cursor >= len(history) {
		return
	}
	target := history[browserHistoryPanel.cursor]
	elem, ok := findBrowserElement(config)
	if !ok {
		showToast("The browser is not available on this screen", ToastError())
		return
	}
	// Move the in-memory cursor to this entry so Back and Forward keep
	// working from the page that was opened.
	browserState.mu.Lock()
	for i := len(browserState.history) - 1; i >= 0; i-- {
		if browserBookmarkKey(browserState.history[i]) == browserBookmarkKey(target) {
			browserState.index = i
			break
		}
	}
	browserState.mu.Unlock()
	closeBrowserHistoryPanel()
	PlayActivateSound()
	loadTextBrowserURLAt(config, elem, target, false)
}

func ctrlBrowserHistory(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil {
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		browserHistoryPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		browserHistoryPanelMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		browserHistoryPanelActivate(config)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		closeBrowserHistoryPanel()
	}
	return true
}

func handleBrowserHistoryKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !browserHistoryPanel.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		browserHistoryPanelMove(-1)
	case sdl.K_DOWN:
		browserHistoryPanelMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		if e.Repeat == 0 {
			browserHistoryPanelActivate(config)
		}
	case sdl.K_ESCAPE, sdl.K_BACKSPACE:
		closeBrowserHistoryPanel()
	}
	return true
}

func handleBrowserHistoryMouse(mx, my int32, config *Config) bool {
	if !browserHistoryPanel.open {
		return false
	}
	for _, hit := range browserHistoryRowHits {
		if pointInRect(mx, my, hit.rect) {
			browserHistoryPanel.cursor = hit.index
			browserHistoryPanelActivate(config)
			return true
		}
	}
	if browserHistoryPanelRect.W > 0 && pointInRect(mx, my, browserHistoryPanelRect) {
		return true
	}
	closeBrowserHistoryPanel()
	return true
}

func renderBrowserHistoryPanel(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !browserHistoryPanel.open {
		return
	}
	history := browserHistoryList()
	if len(history) == 0 {
		closeBrowserHistoryPanel()
		return
	}
	if browserHistoryPanel.cursor >= len(history) {
		browserHistoryPanel.cursor = len(history) - 1
	}
	if browserHistoryPanel.cursor < 0 {
		browserHistoryPanel.cursor = 0
	}

	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	smallH := int32(font.Height())
	rowH := smallH*2 + 12

	panelW := int32(760)
	if panelW > screenWidth-48 {
		panelW = screenWidth - 48
	}
	maxRows := (screenHeight - 120 - 80 - 24) / rowH
	if maxRows < 3 {
		maxRows = 3
	}
	if int32(len(history)) < maxRows {
		maxRows = int32(len(history))
	}
	panelH := 80 + maxRows*rowH + 24
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	browserHistoryPanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}

	if browserHistoryPanel.cursor < browserHistoryPanel.scroll {
		browserHistoryPanel.scroll = browserHistoryPanel.cursor
	}
	if browserHistoryPanel.cursor >= browserHistoryPanel.scroll+int(maxRows) {
		browserHistoryPanel.scroll = browserHistoryPanel.cursor - int(maxRows) + 1
	}
	if browserHistoryPanel.scroll > len(history)-int(maxRows) {
		browserHistoryPanel.scroll = len(history) - int(maxRows)
	}
	if browserHistoryPanel.scroll < 0 {
		browserHistoryPanel.scroll = 0
	}

	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)

	header := UIPanelHeader("History", pluralizeCount(len(history), "page", "pages")+" visited", "list")
	headerH := UIPanelHeaderBand(config, header, 9)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	browserHistoryRowHits = browserHistoryRowHits[:0]
	y := panelY + headerH
	for i := browserHistoryPanel.scroll; i < len(history) && i < browserHistoryPanel.scroll+int(maxRows); i++ {
		u := history[i]
		rect := sdl.Rect{X: panelX + 12, Y: y, W: panelW - 24, H: rowH - 4}
		if i == browserHistoryPanel.cursor {
			UIListRow(renderer, rect, 8, true, false)
		}
		host := browserLinkHost(u)
		renderTextRaw(renderer, config, font, ellipsizeRaw(font, host, rect.W-24), ColorTextPrimary(), rect.X+12, rect.Y+4)
		renderTextRaw(renderer, config, font, ellipsizeRaw(font, u, rect.W-24), ColorTextTertiary(), rect.X+12, rect.Y+4+smallH)
		browserHistoryRowHits = append(browserHistoryRowHits, struct {
			index int
			rect  sdl.Rect
		}{index: i, rect: rect})
		y += rowH
	}

	hint := hintLine(FooterHint{"D-Pad / Mouse", "Choose"}, FooterHint{"A / Enter", "Open"}, FooterHint{"B", "Close"})
	renderText(renderer, config, font, hint, ColorTextSecondary(), panelX+22, panelY+panelH-16)
}
