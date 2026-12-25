package main

// gamemenu_text.go — the in-game menu's text file picker.
//
// A opens this card from the Text file row of the Select + L2 menu. It
// browses the Files root for text files: folders open with A, a text file
// opens with A, and B goes up one folder (or closes the card at the root).
// The chosen file is read into a small overlay over the paused game. B on
// the main menu closes it; closing the in-game overlay drops it, so no file
// stays open over the live game.
//
// Only paths inside the Files root are accepted (existingDirWithin,
// regularFileWithin), the same rule the Files screen uses.

import (
	"os"
	"path/filepath"
	"strconv"
	"sort"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// gameTextExts are the file types the picker lists.
var gameTextExts = map[string]bool{
	".txt": true, ".md": true, ".markdown": true, ".log": true,
	".json": true, ".xml": true, ".yaml": true, ".yml": true,
	".csv": true, ".ini": true, ".cfg": true, ".conf": true,
	".sh": true, ".py": true, ".go": true, ".js": true,
	".html": true, ".htm": true, ".css": true, ".toml": true,
}

// gameTextIsFile reports whether name has a text extension. Pure.
func gameTextIsFile(name string) bool {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return false
	}
	return gameTextExts[strings.ToLower(filepath.Ext(base))]
}

// gmTextFilterEntries keeps folders and text files from a folder listing,
// leaves out the ".." row and sorts folders first, then names. Pure.
func gmTextFilterEntries(entries []FileEntry) []FileEntry {
	out := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if e.Name == ".." {
			continue
		}
		if e.IsDir || gameTextIsFile(e.Name) {
			out = append(out, e)
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.IsDir != b.IsDir {
			return a.IsDir
		}
		an, bn := strings.ToLower(a.Name), strings.ToLower(b.Name)
		if an != bn {
			return an < bn
		}
		return a.Name < b.Name
	})
	return out
}

var gmt struct {
	open    bool
	at      time.Time
	root    string
	dir     string
	lastDir string
	rows    []FileEntry
	sel     int
	page    int
	err     string
	path    string
	text    string
}

// gmTextPickActive reports whether the picker is open for this opening of
// the overlay; one left from an overlay that closed some other way is gone.
func gmTextPickActive() bool { return gmTextPickActiveFor(appConfig) }

func gmTextPickActiveFor(config *Config) bool {
	if gmt.open && (!gaOverlay.active || !gmt.at.Equal(gaOverlay.openedAt)) {
		gmt.open = false
		gmt.rows = nil
		gmt.err = ""
		return false
	}
	return gmt.open
}

func gmTextOverlayActive() bool { return gmt.path != "" && gmt.text != "" }

func gmTextOverlayCancel() {
	gmt.path = ""
	gmt.text = ""
}

func gmTextPickCancel() {
	gmt.open = false
	gmt.rows = nil
	gmt.err = ""
	gmt.path = ""
	gmt.text = ""
}

// gmTextOverlayCleanup closes the picker and forgets the open file when the
// in-game overlay goes away.
func gmTextOverlayCleanup() {
	gmTextPickCancel()
	gmTextOverlayCancel()
}

// gmTextPickOpen opens the picker at the last folder browsed, else the Files
// root.
func gmTextPickOpen(config *Config) {
	root := strings.TrimSpace(feRoot(config))
	if root == "" {
		root = "."
	}
	dir := root
	if gmt.lastDir != "" {
		if d, err := existingDirWithin(root, gmt.lastDir); err == nil {
			dir = d
		}
	}
	gmt.open, gmt.at = true, gaOverlay.openedAt
	gmt.root, gmt.dir = root, dir
	gmt.lastDir = dir
	gmt.sel, gmt.page, gmt.err = 0, 0, ""
	gmTextPickLoad(config)
	PlayActivateSound()
}

// gmTextPickLoad reads gmt.dir and fills the picker rows.
func gmTextPickLoad(config *Config) {
	list, _, err := filesReadFolder(config, gmt.dir)
	if err != nil {
		gmt.err = filesFriendlyError(err)
	} else {
		gmt.err = ""
	}
	rows := gmTextFilterEntries(list)
	gmt.rows = rows
	if gmt.sel >= len(rows) {
		gmt.sel = len(rows) - 1
	}
	if gmt.sel < 0 {
		gmt.sel = 0
	}
}

// gmTextPickPress acts on one press while the picker card is up.
func gmTextPickPress(config *Config, b gaButton) {
	n := len(gmt.rows)
	page := gmt.page
	if page < 1 {
		page = 1
	}
	switch b {
	case gaBtnUp:
		if n > 0 {
			gmt.sel = (gmt.sel + n - 1) % n
			PlayNavSound()
		}
	case gaBtnDown:
		if n > 0 {
			gmt.sel = (gmt.sel + 1) % n
			PlayNavSound()
		}
	case gaBtnLeft, gaBtnRight:
		if n > 0 {
			step := page
			if b == gaBtnLeft {
				step = -page
			}
			next := gmt.sel + step
			if next < 0 {
				next = 0
			}
			if next >= n {
				next = n - 1
			}
			if next != gmt.sel {
				gmt.sel = next
				PlayNavSound()
			}
		}
	case gaBtnB, gaBtnMenu, gaBtnMenuChord:
		PlayBackSound()
		gmTextPickCancel()
	case gaBtnA:
		if n == 0 {
			PlayErrorSound()
			return
		}
		row := gmt.rows[gmt.sel]
		if row.IsDir {
			dir, err := existingDirWithin(gmt.root, row.Path)
			if err != nil {
				PlayErrorSound()
				ShowToast("Cannot open that folder: "+filesFriendlyError(err), ToastKindInfo)
				return
			}
			gmt.dir, gmt.lastDir = dir, dir
			gmt.sel, gmt.page = 0, 0
			gmTextPickLoad(config)
			PlayActivateSound()
			return
		}
		path, err := regularFileWithin(gmt.root, row.Path)
		if err != nil || !gameTextIsFile(row.Name) {
			PlayErrorSound()
			msg := "Choose a text file"
			if err != nil {
				msg = "Cannot open that file: " + filesFriendlyError(err)
			}
			ShowToast(msg, ToastKindInfo)
			return
		}
		data, rerr := os.ReadFile(path)
		if rerr != nil {
			PlayErrorSound()
			ShowToast("Cannot read "+filepath.Base(path)+": "+filesFriendlyError(rerr), ToastKindInfo)
			return
		}
		gmt.path = path
		gmt.text = string(data)
		gmTextPickCancel()
		gmt.open = false
		// keep the text for overlay display
		gmt.text = string(data)
		gmt.path = path
		PlayActivateSound()
	}
}

// gmTextOverlayDraw draws the opened text file.
func gmTextOverlayDraw(renderer *sdl.Renderer, fonts tbxFonts) {
	pad := orbPad
	lines := strings.Split(gmt.text, "\n")
	if len(lines) > 24 {
		lines = lines[:24]
	}
	w := screenWidth * 70 / 100
	if w > screenWidth-4*pad {
		w = screenWidth - 4*pad
	}
	inner := w - 2*pad
	rowH := fonts.smallH + 2
	head := pad + fonts.tinyH + 2 + fonts.bodyH + pad
	foot := pad/2 + fonts.smallH + pad
	h := head + int32(len(lines))*rowH + foot
	if h > screenHeight-2*pad {
		h = screenHeight - 2*pad
	}
	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	fill := glassSheetFill()
	fill.A = 245
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())
	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, "TEXT FILE", x, y, glassAccent(), textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, ellipsize(fonts.body, filepath.Base(gmt.path), inner), x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + pad
	for _, l := range lines {
		drawText(renderer, fonts.small, ellipsize(fonts.small, l, inner), x, y, ColorTextPrimary(), textAlignLeft)
		y += rowH
	}
	y = card.Y + card.H - pad - fonts.smallH
	drawText(renderer, fonts.small, orbKeyName("B")+" close", card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
}

// gmTextPickDraw is the picker card.
func gmTextPickDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	pad := orbPad
	n := len(gmt.rows)
	if n > 0 && gmt.sel >= n {
		gmt.sel = n - 1
	}
	title := gaOverlay.title
	if title == "" {
		title = "Your game"
	}
	kicker := "TEXT FILE"
	if n > 0 {
		kicker += " · " + strconv.Itoa(gmt.sel+1) + " OF " + strconv.Itoa(n)
	}
	hint := "D-pad move · " + orbKeyName("A") + " open / open folder · " + orbKeyName("B") + " back"
	note := ""
	if gmt.err != "" {
		note = "Cannot read this folder: " + gmt.err
	} else if n == 0 {
		note = "No text files in this folder"
	}

	w := screenWidth * 54 / 100
	if minW := scaleX(520, screenWidth); w < minW {
		w = minW
	}
	if w > screenWidth-4*pad {
		w = screenWidth - 4*pad
	}
	inner := w - 2*pad
	rowH := fonts.bodyH + pad
	head := pad + fonts.tinyH + 2 + fonts.bodyH + 2 + fonts.smallH + pad
	foot := pad/2 + fonts.smallH + pad
	if note != "" {
		foot += 2 + fonts.smallH
	}
	rows := int((screenHeight - 4*pad - head - foot) / (rowH + 4))
	if rows > 8 {
		rows = 8
	}
	if rows < 1 {
		rows = 1
	}
	if n > 0 && rows > n {
		rows = n
	}
	gmt.page = rows
	shown := rows
	if n == 0 {
		shown = 0
	}
	h := head + int32(shown)*(rowH+4) + foot

	cardX := (screenWidth - w) / 2
	card := sdl.Rect{X: cardX, Y: (screenHeight - h) / 2, W: w, H: h}
	fill := glassSheetFill()
	fill.A = 240
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())

	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, kicker, x, y, glassAccent(), textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, ellipsize(fonts.body, title, inner), x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + 2
	folder := gmt.dir
	if folder == "" {
		folder = "."
	}
	drawText(renderer, fonts.small, ellipsize(fonts.small, folder, inner), x, y, ColorTextSecondary(), textAlignLeft)
	y += fonts.smallH + pad

	accent := glassAccent()
	first := 0
	if rows > 0 && n > 0 {
		first = gmt.sel / rows * rows
	}
	for i := first; i < first+rows && i < n; i++ {
		e := gmt.rows[i]
		r := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: rowH}
		if i == gmt.sel {
			f := accent
			f.A = 56
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, orbBubbleRadius-4, f)
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
		}
		ty := r.Y + (r.H-fonts.bodyH)/2
		label := e.Name
		kind := "Text"
		if e.IsDir {
			kind = "Folder"
			label += "/"
		}
		drawText(renderer, fonts.body, ellipsize(fonts.body, label, r.W-3*pad-40), r.X+pad, ty, ColorTextPrimary(), textAlignLeft)
		drawText(renderer, fonts.small, kind, r.X+r.W-pad, ty+(fonts.bodyH-fonts.smallH)/2, ColorTextSecondary(), textAlignRight)
		y += rowH + 4
	}
	y += pad / 2
	if note != "" {
		drawText(renderer, fonts.small, ellipsize(fonts.small, note, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
		y += fonts.smallH + 2
	}
	drawText(renderer, fonts.small, ellipsize(fonts.small, hint, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
}


