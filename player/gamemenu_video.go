package main

// gamemenu_video.go — the in-game menu's Video overlay picker.
//
// A opens this card from the Video overlay row of the Select + L2 menu. It
// browses the Files root for video files: folders open with A, a video starts
// with A, and B goes up one folder (or closes the card at the root). The
// chosen video plays in the existing floating window (videomini.go), which
// draws in the bottom-right corner over the paused game and the in-game menu.
// B on the main menu closes the floating video first; closing the in-game
// overlay stops it, so its sound never runs on under the live game.
//
// Only paths inside the Files root are accepted (existingDirWithin,
// regularFileWithin), the same rule the Files screen uses.

import (
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// gameVideoExts are the video file types the picker lists. They are the types
// the bundled ffmpeg/ffprobe play locally.
var gameVideoExts = map[string]bool{
	".mp4": true, ".m4v": true, ".mkv": true, ".webm": true, ".avi": true,
	".mov": true, ".wmv": true, ".flv": true, ".mpg": true, ".mpeg": true,
	".ts": true, ".m2ts": true, ".3gp": true,
}

// gameVideoIsFile reports whether name has a video extension. Pure.
func gameVideoIsFile(name string) bool {
	base := filepath.Base(strings.TrimSpace(name))
	if base == "" || base == "." || base == ".." {
		return false
	}
	return gameVideoExts[strings.ToLower(filepath.Ext(base))]
}

// gmVideoFilterEntries keeps folders and video files from a folder listing,
// leaves out the ".." row and sorts folders first, then names. Pure.
func gmVideoFilterEntries(entries []FileEntry) []FileEntry {
	out := make([]FileEntry, 0, len(entries))
	for _, e := range entries {
		if e.Name == ".." {
			continue
		}
		if e.IsDir || gameVideoIsFile(e.Name) {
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

// gmVideoRow is one line of the picker: the stop row, a parent/folder row, or
// a video file.
type gmVideoRow struct {
	Name  string
	Path  string
	IsDir bool
	Stop  bool
}

var gmv struct {
	open    bool
	at      time.Time
	root    string
	dir     string
	lastDir string
	rows    []gmVideoRow
	sel     int
	page    int
	err     string
}

// gmVideoPickActive reports whether the picker is open for this opening of
// the overlay; one left from an overlay that closed some other way is gone.
func gmVideoPickActive() bool {
	if gmv.open && (!gaOverlay.active || !gmv.at.Equal(gaOverlay.openedAt)) {
		gmv.open = false
		gmv.rows = nil
	}
	return gmv.open
}

func gmVideoPickCancel() {
	gmv.open = false
	gmv.rows = nil
	gmv.err = ""
}

// gmVideoOverlayCleanup closes the picker and stops a floating video when the
// in-game overlay goes away: JukaHub cannot draw over the live game, so its
// sound must not keep playing there. Main thread, from gaClose.
func gmVideoOverlayCleanup() {
	gmv.open = false
	gmv.rows = nil
	if videoMiniActive() && playerPhase() != "idle" {
		StopEmbeddedPlayback()
	}
}

// gmVideoMenuLabel is the Video overlay row's label and second line.
func gmVideoMenuLabel() (string, string) {
	if playerPhase() != "idle" {
		if title, ok := currentMediaTitle(); ok && strings.TrimSpace(title) != "" {
			return "Video overlay", "Playing: " + title + " · A choose another"
		}
		return "Video overlay", "Playing in the bottom-right corner · A choose another"
	}
	return "Video overlay", "Play a video in the bottom-right corner"
}

// gmVideoPickOpen opens the picker at the last folder browsed, else the Files
// root.
func gmVideoPickOpen(config *Config) {
	root := strings.TrimSpace(feRoot(config))
	if root == "" {
		root = "."
	}
	dir := root
	if gmv.lastDir != "" {
		if d, err := existingDirWithin(root, gmv.lastDir); err == nil {
			dir = d
		}
	}
	gmv.open, gmv.at = true, gaOverlay.openedAt
	gmv.root, gmv.dir = root, dir
	gmv.lastDir = dir
	gmv.sel, gmv.page, gmv.err = 0, 0, ""
	gmVideoPickLoad(config)
	PlayActivateSound()
}

// gmVideoPickLoad reads gmv.dir and fills the picker rows. Main thread.
func gmVideoPickLoad(config *Config) {
	rows := make([]gmVideoRow, 0, 16)
	if gmv.dir != gmv.root {
		if parent, err := existingDirWithin(gmv.root, filepath.Dir(gmv.dir)); err == nil {
			rows = append(rows, gmVideoRow{Name: "..", Path: parent, IsDir: true})
		}
	}
	list, _, err := filesReadFolder(config, gmv.dir)
	if err != nil {
		gmv.err = filesFriendlyError(err)
	} else {
		gmv.err = ""
	}
	for _, e := range gmVideoFilterEntries(list) {
		rows = append(rows, gmVideoRow{Name: e.Name, Path: e.Path, IsDir: e.IsDir})
	}
	if playerPhase() != "idle" {
		rows = append(rows, gmVideoRow{Name: "Stop video", Stop: true})
	}
	gmv.rows = rows
	if gmv.sel >= len(rows) {
		gmv.sel = len(rows) - 1
	}
	if gmv.sel < 0 {
		gmv.sel = 0
	}
}

// gmVideoPickPress acts on one press while the picker card is up.
func gmVideoPickPress(config *Config, b gaButton) {
	n := len(gmv.rows)
	page := gmv.page
	if page < 1 {
		page = 1
	}
	switch b {
	case gaBtnUp:
		if n > 0 {
			gmv.sel = (gmv.sel + n - 1) % n
			PlayNavSound()
		}
	case gaBtnDown:
		if n > 0 {
			gmv.sel = (gmv.sel + 1) % n
			PlayNavSound()
		}
	case gaBtnLeft, gaBtnRight:
		if n > 0 {
			step := page
			if b == gaBtnLeft {
				step = -page
			}
			next := gmv.sel + step
			if next < 0 {
				next = 0
			}
			if next >= n {
				next = n - 1
			}
			if next != gmv.sel {
				gmv.sel = next
				PlayNavSound()
			}
		}
	case gaBtnB:
		if gmv.dir != gmv.root {
			if parent, err := existingDirWithin(gmv.root, filepath.Dir(gmv.dir)); err == nil {
				gmv.dir, gmv.lastDir = parent, parent
				gmv.sel, gmv.page = 0, 0
				gmVideoPickLoad(config)
				PlayBackSound()
				return
			}
		}
		PlayBackSound()
		gmVideoPickCancel()
	case gaBtnMenu, gaBtnMenuChord:
		PlayBackSound()
		gmVideoPickCancel()
		gaClose("the player went back", true)
	case gaBtnA:
		if n == 0 {
			PlayErrorSound()
			return
		}
		row := gmv.rows[gmv.sel]
		switch {
		case row.Stop:
			StopEmbeddedPlayback()
			gmVideoPickCancel()
			ShowToast("Video overlay stopped", ToastKindInfo)
		case row.IsDir:
			dir, err := existingDirWithin(gmv.root, row.Path)
			if err != nil {
				PlayErrorSound()
				ShowToast("Cannot open that folder: "+filesFriendlyError(err), ToastKindInfo)
				return
			}
			gmv.dir, gmv.lastDir = dir, dir
			gmv.sel, gmv.page = 0, 0
			gmVideoPickLoad(config)
			PlayActivateSound()
		default:
			path, err := regularFileWithin(gmv.root, row.Path)
			if err != nil || !gameVideoIsFile(row.Name) {
				PlayErrorSound()
				msg := "Choose a video file"
				if err != nil {
					msg = "Cannot play that video: " + filesFriendlyError(err)
				}
				ShowToast(msg, ToastKindInfo)
				return
			}
			if !gmVideoStartOverlay(config, path) {
				PlayErrorSound()
				return
			}
			gmVideoPickCancel()
		}
	}
}

// gmVideoStartOverlay starts path in the floating mini window over the paused
// game. Main thread.
func gmVideoStartOverlay(config *Config, path string) bool {
	path = strings.TrimSpace(path)
	if path == "" || !regularFile(path) || !gameVideoIsFile(path) {
		return false
	}
	musicStopIfPlaying()
	setPlaybackPageURL(path)
	setPlaybackQueue(config, VideoInfo{})
	StartEmbeddedPlaybackAt(config, path, 0)
	videoMiniShow()
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.TrimSpace(title) == "" {
		title = "Video"
	}
	ShowToast("Video overlay: "+title, ToastKindInfo)
	return true
}

// ── Drawing ──────────────────────────────────────────────────────────────

// gmVideoPickDraw is the picker card: the game, the folder being browsed, a
// page of folders and videos, and the buttons that work it.
func gmVideoPickDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	pad := orbPad
	rowGap := int32(4)
	n := len(gmv.rows)
	if n > 0 && gmv.sel >= n {
		gmv.sel = n - 1
	}
	title := gaOverlay.title
	if title == "" {
		title = "Your game"
	}
	kicker := "VIDEO OVERLAY"
	if n > 0 {
		kicker += " · " + strconv.Itoa(gmv.sel+1) + " OF " + strconv.Itoa(n)
	}
	hint := "D-pad move · " + orbKeyName("A") + " play / open · " + orbKeyName("B") + " back"
	note := ""
	if gmv.err != "" {
		note = "Cannot read this folder: " + gmv.err
	} else if n == 0 {
		note = "No videos in this folder"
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
	rows := int((screenHeight - 4*pad - head - foot) / (rowH + rowGap))
	if rows > 8 {
		rows = 8
	}
	if rows < 1 {
		rows = 1
	}
	if n > 0 && rows > n {
		rows = n
	}
	gmv.page = rows
	shown := rows
	if n == 0 {
		shown = 0
	}
	h := head + int32(shown)*(rowH+rowGap) + foot

	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	fill := glassSheetFill()
	fill.A = 240
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())

	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, kicker, x, y, glassAccent(), textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, ellipsize(fonts.body, title, inner), x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + 2
	folder := gmv.dir
	if folder == "" {
		folder = "."
	}
	drawText(renderer, fonts.small, ellipsize(fonts.small, folder, inner), x, y, ColorTextSecondary(), textAlignLeft)
	y += fonts.smallH + pad

	accent := glassAccent()
	first := 0
	if rows > 0 && n > 0 {
		first = gmv.sel / rows * rows
	}
	stateW := int32(0)
	for _, s := range []string{"Folder", "Video", "Stop"} {
		if tw, _, err := measureUIText(fonts.small, s); err == nil && int32(tw) > stateW {
			stateW = int32(tw)
		}
	}
	for i := first; i < first+rows && i < n; i++ {
		row := gmv.rows[i]
		r := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: rowH}
		if i == gmv.sel {
			f := accent
			f.A = 56
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, orbBubbleRadius-4, f)
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, orbBubbleRadius-4, 2, accent)
		}
		ty := r.Y + (r.H-fonts.bodyH)/2
		label := row.Name
		kind := "Video"
		switch {
		case row.Stop:
			kind = "Stop"
		case row.IsDir:
			kind = "Folder"
			if row.Name != ".." {
				label += "/"
			}
		}
		drawText(renderer, fonts.body, ellipsize(fonts.body, label, r.W-3*pad-stateW), r.X+pad, ty, ColorTextPrimary(), textAlignLeft)
		drawText(renderer, fonts.small, kind, r.X+r.W-pad, ty+(fonts.bodyH-fonts.smallH)/2, ColorTextSecondary(), textAlignRight)
		y += rowH + rowGap
	}
	y += pad / 2
	if note != "" {
		drawText(renderer, fonts.small, ellipsize(fonts.small, note, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
		y += fonts.smallH + 2
	}
	drawText(renderer, fonts.small, ellipsize(fonts.small, hint, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
}
