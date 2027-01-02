package main

// gmeta_roms.go — the game page's ROM section: the actual file (or files)
// behind the game, visible as soon as the page opens, with a sheet for
// switching between regional variants and multi-disc ROMs of the same title.
//
// A game in the library is one playable file, but a title on a card often has
// several: "Pokemon Emerald (USA).gba" and "Pokemon Emerald (Europe).gba",
// or "Final Fantasy VII (Disc 1).chd" and "(Disc 2).chd". They share a display
// title because gameDisplayTitle strips trailing release tags. Before this
// section the only clue to which ROM a page would launch was a dimmed filename
// tucked into the header subtitle; picking another meant going back and
// scrolling the list. The ROM row puts the filename, folder and size in plain
// sight, and its sheet collects every ROM of that title in one place.
//
// Paths and regions come from the in-memory library; file sizes and the path
// relative to the ROMs root are read on the page's background load
// (gmeta_ui.go), never on the render thread.

import (
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// gmetaROM is one playable file behind a game.
type gmetaROM struct {
	path   string
	rel    string // path under Roms/, or the folder when outside a known root
	region string // short region tag from the file name, "" when unknown
	size   int64  // 0 until the background load has stat'd it
}

// gmetaROMUI is the ROM chooser sheet stacked on the game page.
var gmetaROMUI struct {
	open   bool
	cursor int
	hits   []gameLibRowHit
	card   sdl.Rect
}

// gmetaROMPaths returns every ROM file of the same console and display title
// as game, sorted by path with game's own path always first. The current game
// is included even when it is hidden or filtered out of the visible list, so
// the ROM row is never empty.
func gmetaROMPaths(game libraryGame) []string {
	if !gmetaShowEmulatorRow(game) || strings.TrimSpace(game.Path) == "" {
		return nil
	}
	seen := map[string]bool{filepath.Clean(game.Path): true}
	paths := []string{game.Path}
	for _, sys := range gameLib.lib.Systems {
		if !strings.EqualFold(sys.Name, game.System) {
			continue
		}
		for _, g := range sys.Games {
			if g.Hidden || !strings.EqualFold(g.System, game.System) || !strings.EqualFold(g.Title, game.Title) {
				continue
			}
			key := filepath.Clean(g.Path)
			if key == "" || seen[key] {
				continue
			}
			seen[key] = true
			paths = append(paths, g.Path)
		}
	}
	sort.SliceStable(paths[1:], func(i, j int) bool {
		return strings.ToLower(paths[1+i]) < strings.ToLower(paths[1+j])
	})
	return paths
}

// gmetaInitialROMs builds the ROM list from paths alone, so the ROM row shows
// the filenames on the page's very first frame, before any file is stat'd.
func gmetaInitialROMs(paths []string) []gmetaROM {
	if len(paths) == 0 {
		return nil
	}
	roms := make([]gmetaROM, 0, len(paths))
	for _, p := range paths {
		roms = append(roms, gmetaROM{path: p, region: romRegionTag(p)})
	}
	return roms
}

// gmetaInspectROMs adds sizes and a readable folder to each ROM. Called on the
// page's background load, where a stat on a card full of ROMs cannot stall a
// frame.
func gmetaInspectROMs(paths []string) []gmetaROM {
	roms := gmetaInitialROMs(paths)
	for i := range roms {
		if info, err := os.Stat(roms[i].path); err == nil && info.Mode().IsRegular() {
			roms[i].size = info.Size()
		}
		roms[i].rel = gmetaROMFolder(roms[i].path)
	}
	return roms
}

// gmetaROMFolder writes where a ROM lives relative to a ROMs root, falling
// back to its folder name when it sits outside one.
func gmetaROMFolder(path string) string {
	dir := filepath.Dir(path)
	for _, root := range romLibraryRoots() {
		if rel, err := filepath.Rel(root, dir); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if rel != "." {
				return filepath.ToSlash(rel)
			}
		}
	}
	return filepath.Base(dir)
}

// gmetaROMSummary is the second line of the ROM row: folder, size and region,
// in the order a player checks them ("is this the right file, and is it here?").
func gmetaROMSummary(rom gmetaROM) string {
	parts := make([]string, 0, 3)
	if rom.rel != "" {
		parts = append(parts, rom.rel)
	}
	if rom.size > 0 {
		parts = append(parts, formatSize(rom.size))
	}
	if rom.region != "" {
		parts = append(parts, rom.region)
	}
	return strings.Join(parts, " · ")
}

// gmetaROMRowHeight is the two-line ROM row's height; the compact variant
// keeps the filename visible when a short canvas has to give up the second
// line.
func gmetaROMRowHeight(fonts tbxFonts) int32 {
	return fonts.smallH + 6 + fonts.tinyH + 18
}

func gmetaROMCompactHeight(fonts tbxFonts) int32 {
	return fonts.smallH + 16
}

// gmetaDrawROM paints the ROM row above the emulator row. The filename is
// always drawn in primary ink so the player can tell at a glance which file
// Play will start; the right-hand affordance opens the full ROM list.
func gmetaDrawROM(renderer *sdl.Renderer, config *Config, fonts tbxFonts, x, y, w, h int32, compact bool) {
	if renderer == nil || fonts.small == nil || len(gmetaUI.roms) == 0 {
		gmetaUI.romRect = sdl.Rect{}
		return
	}
	rect := sdl.Rect{X: x, Y: y, W: w, H: h}
	gmetaUI.romRect = rect
	focused := gmetaUI.zone == gmetaZoneROM && !gmetaTagUI.open && !gmetaROMUI.open
	bg := WithAlpha(ColorSurfaceRow, 165)
	if focused {
		bg = WithAlpha(installHighlight(), 46)
	}
	fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, bg)
	if focused {
		strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, themeFocusRingWidth(), installHighlight())
	}

	label := "ROM"
	if n := len(gmetaUI.roms); n > 1 {
		label = "ROMS · " + itoa(n)
	}
	lw, lh := measureText(fonts.tiny, label)
	lx := rect.X + 14
	// The label sits in a small tinted well so the row reads as a section, not
	// as another sentence in the details column.
	fillRoundedRect(renderer, lx-6, rect.Y+(rect.H-lh)/2-4, lw+12, lh+8, 6, WithAlpha(glassAccent(), 28))
	renderText(renderer, config, fonts.tiny, label, ColorTextPrimary(), lx, rect.Y+(rect.H-lh)/2)

	current := gmetaUI.roms[0]
	for _, rom := range gmetaUI.roms {
		if strings.EqualFold(rom.path, gmetaUI.game.Path) {
			current = rom
			break
		}
	}
	name := filepath.Base(current.path)
	if compact {
		// One line: "ROM  name  ·  summary" with the summary only if it fits.
		vx := lx + lw + 24
		action, aw := gmetaROMAction(fonts)
		right := rect.X + rect.W - 14 - aw - 12
		avail := max32(60, right-vx)
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, name, avail), ColorTextPrimary(), vx, rect.Y+(rect.H-fonts.smallH)/2)
		if summary := gmetaROMSummary(current); summary != "" {
			sw, _ := measureText(fonts.tiny, summary)
			if sw < avail/3 {
				renderText(renderer, config, fonts.tiny, summary, ColorTextTertiary(), vx+avail-sw, rect.Y+(rect.H-fonts.tinyH)/2)
			}
		}
		ink := ColorTextTertiary()
		if focused {
			ink = installHighlight()
		}
		renderText(renderer, config, fonts.small, action, ink, rect.X+rect.W-14-aw, rect.Y+(rect.H-fonts.smallH)/2)
		return
	}
	vx := lx + lw + 24
	action, aw := gmetaROMAction(fonts)
	vw := rect.X + rect.W - 14 - aw - 14 - vx
	cy := rect.Y + 8
	if vw > 0 {
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, name, vw), ColorTextPrimary(), vx, cy)
	}
	if summary := gmetaROMSummary(current); summary != "" && vw > 0 {
		renderText(renderer, config, fonts.tiny, ellipsize(fonts.tiny, summary, vw), ColorTextTertiary(), vx, cy+fonts.smallH+6)
	}
	ink := ColorTextTertiary()
	if focused {
		ink = installHighlight()
	}
	renderText(renderer, config, fonts.small, action, ink, rect.X+rect.W-14-aw, rect.Y+(rect.H-fonts.smallH)/2)
}

// gmetaROMAction is the right-hand hint on the ROM row.
func gmetaROMAction(fonts tbxFonts) (string, int32) {
	action := "View ›"
	if len(gmetaUI.roms) > 1 {
		action = "Change ›"
	}
	w, _ := measureText(fonts.small, action)
	return action, w
}

// gmetaROMSOpen opens the ROM sheet for the page's game.
func gmetaROMSOpen() {
	if !gmetaUI.open || len(gmetaUI.roms) == 0 {
		return
	}
	ui := &gmetaROMUI
	ui.open = true
	ui.cursor = 0
	for i, rom := range gmetaUI.roms {
		if strings.EqualFold(rom.path, gmetaUI.game.Path) {
			ui.cursor = i
			break
		}
	}
	PlayActivateSound()
}

// gmetaROMsAction is the sheet's input.
func gmetaROMsAction(act tbxAction) {
	ui := &gmetaROMUI
	n := len(gmetaUI.roms)
	switch act {
	case tbxActUp:
		if ui.cursor > 0 {
			ui.cursor--
			PlayNavSound()
		}
	case tbxActDown:
		if ui.cursor < n-1 {
			ui.cursor++
			PlayNavSound()
		}
	case tbxActPageUp, tbxActHome:
		if ui.cursor != 0 {
			ui.cursor = 0
			PlayNavSound()
		}
	case tbxActPageDown, tbxActEnd:
		if last := n - 1; ui.cursor != last && last >= 0 {
			ui.cursor = last
			PlayNavSound()
		}
	case tbxActConfirm:
		if ui.cursor >= 0 && ui.cursor < n {
			path := gmetaUI.roms[ui.cursor].path
			ui.open = false
			PlayActivateSound()
			gmetaSelectROM(path)
		}
	case tbxActBack:
		ui.open = false
		PlayBackSound()
	}
}

// gmetaROMsMouse handles a click or tap while the ROM sheet is open.
func gmetaROMsMouse(mx, my int32) bool {
	ui := &gmetaROMUI
	if !ui.open {
		return false
	}
	for _, hit := range ui.hits {
		if pointInRect(mx, my, hit.rect) {
			ui.cursor = hit.index
			gmetaROMsAction(tbxActConfirm)
			return true
		}
	}
	if ui.card.W == 0 || !pointInRect(mx, my, ui.card) {
		ui.open = false
		PlayBackSound()
	}
	return true
}

// gmetaRenderROMs draws the ROM chooser over the game page.
func gmetaRenderROMs(renderer *sdl.Renderer, config *Config) {
	ui := &gmetaROMUI
	if !ui.open || len(gmetaUI.roms) == 0 {
		return
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	header := UIPanelHeader("ROMs", gmetaUI.game.Label(), "rom")
	headerH := UIPanelHeaderBand(config, header, 10)
	rowH := fonts.bodyH + fonts.tinyH + 22
	n := len(gmetaUI.roms)
	footerH := fonts.smallH + 20
	cardW := min(int32(720), screenWidth-64)
	cardH := min(headerH+int32(n)*rowH+footerH+8, screenHeight-48)
	card := sdl.Rect{X: (screenWidth - cardW) / 2, Y: (screenHeight - cardH) / 2, W: cardW, H: cardH}
	ui.card = card
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, card.X, card.Y, card.W)
	UIPageHeaderDraw(renderer, config, overlayHeaderOnCard(header, card))

	listY := card.Y + headerH
	visible := int((card.Y + card.H - footerH - 8 - listY) / rowH)
	if visible < 1 {
		visible = 1
	}
	first := 0
	if ui.cursor >= visible {
		first = ui.cursor - visible + 1
	}
	if first > n-visible {
		first = max(0, n-visible)
	}
	ui.hits = ui.hits[:0]
	for i := first; i < n && i < first+visible; i++ {
		rom := gmetaUI.roms[i]
		rect := sdl.Rect{X: card.X + OverlayPadX, Y: listY + int32(i-first)*rowH, W: card.W - 2*OverlayPadX, H: rowH - 6}
		UIListRow(renderer, rect, glassRowRadius, i == ui.cursor, false)
		selected := strings.EqualFold(rom.path, gmetaUI.game.Path)
		box := sdl.Rect{X: rect.X + 14, Y: rect.Y + (rect.H-22)/2, W: 22, H: 22}
		if selected {
			fillRoundedRect(renderer, box.X, box.Y, box.W, box.H, 6, glassAccent())
			drawHomeGlyphTinted(renderer, "check", insetRect(box, 4), ColorIconDark)
		} else {
			strokeRoundedRect(renderer, box.X, box.Y, box.W, box.H, 6, 2, glassA(90))
		}
		tx := box.X + box.W + 14
		_, th := measureText(fonts.body, rom.path)
		renderText(renderer, config, fonts.body, ellipsize(fonts.body, filepath.Base(rom.path), rect.X+rect.W-14-tx),
			ColorTextPrimary(), tx, rect.Y+8)
		detail := gmetaROMSummary(rom)
		if detail == "" {
			detail = "ROM file"
		}
		if selected {
			detail += " · playing this"
		}
		renderText(renderer, config, fonts.tiny, ellipsize(fonts.tiny, detail, rect.X+rect.W-14-tx),
			ColorTextTertiary(), tx, rect.Y+8+th+4)
		ui.hits = append(ui.hits, gameLibRowHit{index: i, rect: rect})
	}
	hint := hintLine(FooterHint{"A", "Use this ROM"}, FooterHint{"Up/Down", "Choose"},
		FooterHint{"B", "Back"})
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, hint, card.W-2*OverlayPadX), ColorTextSecondary(),
		card.X+OverlayPadX, card.Y+card.H-footerH+4)
}

// gmetaNextROM returns the ROM step away from the one this page is showing.
// It reports false when there is nothing to switch to.
func gmetaNextROM(step int) (string, bool) {
	roms := gmetaUI.roms
	if len(roms) < 2 {
		return "", false
	}
	cur := 0
	for i, rom := range roms {
		if strings.EqualFold(rom.path, gmetaUI.game.Path) {
			cur = i
			break
		}
	}
	next := cur + step
	if next < 0 || next >= len(roms) {
		return "", false
	}
	return roms[next].path, true
}

// gmetaSelectROM switches the open game page to path. The library's cursor
// follows when that ROM is in the visible console list, so going back leaves
// the highlight on the file the player just chose.
func gmetaSelectROM(path string) {
	if strings.EqualFold(path, gmetaUI.game.Path) {
		return
	}
	chosen := libraryGame{Path: path, System: gmetaUI.game.System, Title: gmetaUI.game.Title}
	for _, sys := range gameLib.lib.Systems {
		if !strings.EqualFold(sys.Name, chosen.System) {
			continue
		}
		for _, g := range sys.Games {
			if strings.EqualFold(g.Path, path) {
				chosen = g
				break
			}
		}
	}
	if sys, ok := selectedLibrarySystem(); ok {
		for i, g := range sys.Games {
			if strings.EqualFold(g.Path, path) {
				gameLib.cursor = i
				break
			}
		}
	}
	gmetaROMUI.open = false
	gmetaOpenDetails(chosen)
}
