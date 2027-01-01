package main

// brw_devtools.go — Dev tools for the page on screen.
//
// The reader fetches a page, its stylesheets, its pictures and its scripts,
// and runs the scripts against a DOM of its own. When a page renders wrong,
// the question is what those requests did and what the page's own scripts
// said while they ran. The answers are kept per page (browser_devlog.go);
// this sheet is how they are read: a Network tab of every request the reader
// put on the wire, answered from its cache or refused by the ad filter, and
// a Console tab of the page's own console output.
//
// It opens from the Select menu's Dev tools row (brw_menu.go), the way
// History and Site info do. D-pad Up and Down walk the entries; Left and
// Right switch tabs; A copies a network entry's address (the full one, not
// the clipped one the row shows); B closes. The rings reset at the next
// navigation, so the sheet always describes the page on screen.

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// brwDevTab indexes the sheet's two tabs.
type brwDevTab int

const (
	brwDevTabNetwork brwDevTab = iota
	brwDevTabConsole
	brwDevTabCount
)

func (t brwDevTab) name() string {
	if t == brwDevTabConsole {
		return "Console"
	}
	return "Network"
}

type brwDevPanelState struct {
	open   bool
	tab    brwDevTab
	cursor int
	scroll int
}

var brwDev brwDevPanelState

// brwDevRowHit is one row's clickable rect, and which entry it stands for.
type brwDevRowHit struct {
	tab   brwDevTab
	index int
	rect  sdl.Rect
}

var brwDevRowHits []brwDevRowHit
var brwDevTabRects [brwDevTabCount]sdl.Rect
var brwDevPanelRect sdl.Rect

// brwDevOpen opens the sheet on its first tab. The rings are kept whatever
// the page, so the sheet opens even while a load is still running.
func brwDevOpen() {
	brwDev = brwDevPanelState{open: true, tab: brwDevTabNetwork}
	brwDevRowHits = brwDevRowHits[:0]
	brwDevPanelRect = sdl.Rect{}
	PlayActivateSound()
}

func brwDevClose() {
	if !brwDev.open {
		return
	}
	brwDev = brwDevPanelState{}
	brwDevRowHits = brwDevRowHits[:0]
	brwDevPanelRect = sdl.Rect{}
	PlayBackSound()
}

// brwDevEntries counts the open tab's entries.
func brwDevEntries() int {
	if brwDev.tab == brwDevTabConsole {
		return brwDevLogConsoleCount()
	}
	return brwDevLogNetCount()
}

// brwDevMove steps the cursor around the open tab's entries.
func brwDevMove(delta int) {
	n := brwDevEntries()
	if n <= 0 {
		return
	}
	brwDev.cursor += delta
	if brwDev.cursor < 0 {
		brwDev.cursor = n - 1
	}
	if brwDev.cursor >= n {
		brwDev.cursor = 0
	}
	PlayNavSound()
}

// brwDevSwitchTab moves Left or Right between Network and Console.
func brwDevSwitchTab(delta int) {
	next := brwDev.tab + brwDevTab(delta)
	if next < 0 {
		next = brwDevTabCount - 1
	}
	if next >= brwDevTabCount {
		next = 0
	}
	if next == brwDev.tab {
		return
	}
	brwDev.tab = next
	brwDev.cursor, brwDev.scroll = 0, 0
	PlayNavSound()
}

// brwDevCopy copies the cursor row's address on the Network tab, so a
// clipped row still hands over the full request. The Console tab has
// nothing to copy that the rows do not already say.
func brwDevCopy() {
	if brwDev.tab != brwDevTabNetwork {
		return
	}
	net := brwDevLogNet()
	if brwDev.cursor < 0 || brwDev.cursor >= len(net) {
		return
	}
	address := net[brwDev.cursor].URL
	if address == "" {
		return
	}
	if err := copyTextToClipboard(address, "Browser"); err != nil {
		showToast("Could not copy: "+err.Error(), ToastError())
		return
	}
	showToast("Request address copied", ToastSuccess())
}

// brwDevController takes a pad press while the sheet is open.
func brwDevController(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		brwDevMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		brwDevMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		brwDevSwitchTab(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		brwDevSwitchTab(1)
	case sdl.CONTROLLER_BUTTON_A:
		brwDevCopy()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		brwDevClose()
	}
	return true
}

// brwDevKey takes a key while the sheet is open: the arrows walk and change
// tabs, Enter copies a network entry's address, Esc and Backspace close.
func brwDevKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !brwDev.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		brwDevMove(-1)
	case sdl.K_DOWN:
		brwDevMove(1)
	case sdl.K_LEFT:
		if e.Repeat == 0 {
			brwDevSwitchTab(-1)
		}
	case sdl.K_RIGHT:
		if e.Repeat == 0 {
			brwDevSwitchTab(1)
		}
	case sdl.K_RETURN, sdl.K_SPACE:
		if e.Repeat == 0 {
			brwDevCopy()
		}
	case sdl.K_ESCAPE, sdl.K_BACKSPACE:
		if e.Repeat == 0 {
			brwDevClose()
		}
	}
	return true
}

// brwDevMouse takes a click while the sheet is open: a tab picks that tab,
// a row moves the cursor there (and copies a network row's address).
func brwDevMouse(mx, my int32, config *Config) {
	for tab, rect := range brwDevTabRects {
		if pointInRect(mx, my, rect) {
			if brwDevTab(tab) != brwDev.tab {
				brwDev.tab = brwDevTab(tab)
				brwDev.cursor, brwDev.scroll = 0, 0
				PlayNavSound()
			}
			return
		}
	}
	for _, hit := range brwDevRowHits {
		if pointInRect(mx, my, hit.rect) {
			if hit.tab != brwDev.tab {
				continue
			}
			brwDev.cursor = hit.index
			brwDevCopy()
			return
		}
	}
	if brwDevPanelRect.W > 0 && !pointInRect(mx, my, brwDevPanelRect) {
		brwDevClose()
	}
}

// brwDevRows is the visible rows' shared geometry, from the sheet's height.
func brwDevRows(rowH int32) (maxRows int32) {
	maxRows = (screenHeight - 120 - 80 - 24) / rowH
	if maxRows < 3 {
		maxRows = 3
	}
	return maxRows
}

// brwDevStatusLabel is a network row's read-out: the status, or the one word
// that says why there is none.
func brwDevStatusLabel(e brwDevNetEntry) (string, int) {
	switch {
	case e.Blocked:
		return "blocked", brwToneBad
	case e.Error != "":
		return e.Error, brwToneBad
	case e.Cached:
		return "cache", brwToneNeutral
	case e.Status >= 500:
		return strconv.Itoa(e.Status), brwToneBad
	case e.Status >= 400:
		return strconv.Itoa(e.Status), brwToneWarn
	case e.Status >= 200:
		return strconv.Itoa(e.Status), brwToneGood
	}
	return strconv.Itoa(e.Status), brwToneNeutral
}

// renderBrwDev draws the sheet. Render thread.
func renderBrwDev(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !brwDev.open {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	smallH := int32(font.Height())
	rowH := smallH*2 + 12

	net := brwDevLogNet()
	console := brwDevLogConsoleAll()
	if brwDev.tab == brwDevTabNetwork {
		if len(net) == 0 {
			brwDev.cursor, brwDev.scroll = 0, 0
		}
	} else if len(console) == 0 {
		brwDev.cursor, brwDev.scroll = 0, 0
	}

	panelW := int32(820)
	if panelW > screenWidth-48 {
		panelW = screenWidth - 48
	}
	maxRows := brwDevRows(rowH)
	panelH := 80 + maxRows*rowH + 24
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	brwDevPanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}

	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)

	header := UIPanelHeader("Dev tools", "network and console of the page on screen", "terminal")
	headerH := UIPanelHeaderBand(config, header, 9)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	// The tabs sit under the header: Network with its count, Console with
	// its own. The open tab draws like a selected row.
	brwDevTabRects = [brwDevTabCount]sdl.Rect{}
	tabW := int32(150)
	y := panelY + headerH + 6
	for tab := brwDevTab(0); tab < brwDevTabCount; tab++ {
		rect := sdl.Rect{X: panelX + 12, Y: y, W: tabW, H: rowH - 6}
		label := tab.name()
		count := brwDevLogNetCount()
		if tab == brwDevTabConsole {
			count = brwDevLogConsoleCount()
		}
		text := label + " · " + strconv.Itoa(count)
		if tab == brwDev.tab {
			UIListRow(renderer, rect, 8, true, false)
		}
		renderTextRaw(renderer, config, font, ellipsizeRaw(font, text, rect.W-16), ColorTextPrimary(), rect.X+8, rect.Y+6)
		brwDevTabRects[tab] = rect
		y += rowH - 6
	}
	// The list starts below the tabs; it keeps the header's rounded band out
	// of the first row.
	y += 6

	brwDevRowHits = brwDevRowHits[:0]
	rows := maxRows - 2
	if rows < 3 {
		rows = 3
	}
	switch brwDev.tab {
	case brwDevTabNetwork:
		if brwDev.cursor >= len(net) {
			brwDev.cursor = len(net) - 1
		}
		if brwDev.cursor < 0 {
			brwDev.cursor = 0
		}
		if brwDev.cursor < brwDev.scroll {
			brwDev.scroll = brwDev.cursor
		}
		if brwDev.cursor >= brwDev.scroll+int(rows) {
			brwDev.scroll = brwDev.cursor - int(rows) + 1
		}
		if brwDev.scroll > len(net)-int(rows) {
			brwDev.scroll = len(net) - int(rows)
		}
		if brwDev.scroll < 0 {
			brwDev.scroll = 0
		}
		for i := brwDev.scroll; i < len(net) && i < brwDev.scroll+int(rows); i++ {
			entry := net[i]
			rect := sdl.Rect{X: panelX + 12, Y: y, W: panelW - 24, H: rowH - 4}
			if i == brwDev.cursor {
				UIListRow(renderer, rect, 8, true, false)
			}
			status, tone := brwDevStatusLabel(entry)
			line1 := entry.Kind + " " + status
			if entry.Millis > 0 {
				line1 += " · " + strconv.FormatInt(entry.Millis, 10) + " ms"
			}
			if entry.Bytes > 0 {
				line1 += " · " + brwDevBytesLabel(entry.Bytes)
			}
			line1 = strings.ToUpper(line1[:1]) + line1[1:]
			renderTextRaw(renderer, config, font, ellipsizeRaw(font, line1, rect.W-24), brwToneColor(tone), rect.X+12, rect.Y+4)
			renderTextRaw(renderer, config, font, ellipsizeRaw(font, entry.URL, rect.W-24), ColorTextTertiary(), rect.X+12, rect.Y+4+smallH)
			brwDevRowHits = append(brwDevRowHits, brwDevRowHit{tab: brwDevTabNetwork, index: i, rect: rect})
			y += rowH
		}
		if len(net) == 0 {
			renderTextRaw(renderer, config, font, "No requests yet — load a page with Dev tools open", ColorTextTertiary(), panelX+24, y+4)
			y += rowH
		}
	case brwDevTabConsole:
		if brwDev.cursor >= len(console) {
			brwDev.cursor = len(console) - 1
		}
		if brwDev.cursor < 0 {
			brwDev.cursor = 0
		}
		if brwDev.cursor < brwDev.scroll {
			brwDev.scroll = brwDev.cursor
		}
		if brwDev.cursor >= brwDev.scroll+int(rows) {
			brwDev.scroll = brwDev.cursor - int(rows) + 1
		}
		if brwDev.scroll > len(console)-int(rows) {
			brwDev.scroll = len(console) - int(rows)
		}
		if brwDev.scroll < 0 {
			brwDev.scroll = 0
		}
		for i := brwDev.scroll; i < len(console) && i < brwDev.scroll+int(rows); i++ {
			line := console[i]
			rect := sdl.Rect{X: panelX + 12, Y: y, W: panelW - 24, H: rowH - 4}
			if i == brwDev.cursor {
				UIListRow(renderer, rect, 8, true, false)
			}
			tone := brwToneNeutral
			if line.Level == "error" {
				tone = brwToneBad
			} else if line.Level == "warn" {
				tone = brwToneWarn
			}
			renderTextRaw(renderer, config, font, ellipsizeRaw(font, strings.ToUpper(line.Level[:1])+line.Level[1:], rect.W-24), brwToneColor(tone), rect.X+12, rect.Y+4)
			renderTextRaw(renderer, config, font, ellipsizeRaw(font, line.Text, rect.W-24), ColorTextPrimary(), rect.X+12, rect.Y+4+smallH)
			brwDevRowHits = append(brwDevRowHits, brwDevRowHit{tab: brwDevTabConsole, index: i, rect: rect})
			y += rowH
		}
		if len(console) == 0 {
			renderTextRaw(renderer, config, font, "The page's scripts have printed nothing yet", ColorTextTertiary(), panelX+24, y+4)
			y += rowH
		}
	}

	hint := hintLine(FooterHint{"D-Pad", "Choose"}, FooterHint{"◀ ▶", "Tab"}, FooterHint{"A", "Copy"}, FooterHint{"B", "Close"})
	renderText(renderer, config, font, hint, ColorTextSecondary(), panelX+22, panelY+panelH-16)
}

// brwDevBytesLabel is a request's size in the unit a row fits: bytes to 4 KB,
// then KiB, then MiB.
func brwDevBytesLabel(n int64) string {
	switch {
	case n < 4096:
		return fmt.Sprintf("%d B", n)
	case n < 1024*1024:
		return fmt.Sprintf("%.1f KiB", float64(n)/1024)
	default:
		return fmt.Sprintf("%.1f MiB", float64(n)/(1024*1024))
	}
}
