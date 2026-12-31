package main

// gamemenu_video.go — the in-game menu's Video overlay picker.
//
// A opens this card from the Video overlay row of the Select + L2 menu. It
// browses the Files root for video files: folders open with A, a video starts
// with A, and B goes up one folder (or closes the card at the root). The
// chosen video plays in the existing floating window (videomini.go), which
// draws in the bottom-right corner over the paused game and the in-game menu.
// With "Video over games" on over a game whose hook draws video pictures
// (videopip.go), B on the main menu goes back to the game with the video
// staying in its corner, and closing the overlay keeps it playing; otherwise
// B closes the floating video first and closing the overlay stops it, so its
// sound never runs on under the live game.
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

// gmVideoAction is what a picker row does besides opening a folder or playing
// a file: the playback controls listed above the files while a video is up.
type gmVideoAction uint8

const (
	gmVideoActNone gmVideoAction = iota
	gmVideoActPlayPause
	gmVideoActSeekBack
	gmVideoActSeekForward
	gmVideoActStop
)

// gmVideoRow is one line of the picker: a playback control, a parent/folder
// row, or a video file.
type gmVideoRow struct {
	Name   string
	Path   string
	IsDir  bool
	Action gmVideoAction
}

// gmVideoActionLabel is a control row's words for the player state. Pure.
func gmVideoActionLabel(a gmVideoAction, paused bool) string {
	switch a {
	case gmVideoActPlayPause:
		if paused {
			return "Resume video"
		}
		return "Pause video"
	case gmVideoActSeekBack:
		return "Back 10 seconds"
	case gmVideoActSeekForward:
		return "Forward 10 seconds"
	case gmVideoActStop:
		return "Stop video"
	}
	return ""
}

// gmVideoActionRows are the playback controls shown at the top of the picker
// while a video is in the floating window. Pure.
func gmVideoActionRows(active, paused bool) []gmVideoRow {
	if !active {
		return nil
	}
	return []gmVideoRow{
		{Name: gmVideoActionLabel(gmVideoActPlayPause, paused), Action: gmVideoActPlayPause},
		{Name: gmVideoActionLabel(gmVideoActSeekBack, false), Action: gmVideoActSeekBack},
		{Name: gmVideoActionLabel(gmVideoActSeekForward, false), Action: gmVideoActSeekForward},
	}
}

// gmVideoRowLabel is the words drawn for a row: a pause control follows the
// video's current state, the other controls keep the names loaded for them.
func gmVideoRowLabel(row gmVideoRow) string {
	if row.Action == gmVideoActPlayPause {
		return gmVideoActionLabel(row.Action, playerPhase() == "paused")
	}
	if row.Action != gmVideoActNone {
		return gmVideoActionLabel(row.Action, false)
	}
	return row.Name
}

var gmv struct {
	open        bool
	at          time.Time
	root        string
	dir         string
	lastDir     string
	rows        []gmVideoRow
	sel         int
	page        int
	err         string
	videoActive bool   // rows include the Stop video row for a video
	controls    bool   // rows include Pause and seek, once the video can take them
	path        string // the overlay video's page URL/path, to stop it on close
}

// gmVideoPickActive reports whether the picker is open for this opening of
// the overlay; one left from an overlay that closed some other way is gone.
// When the video starts, ends or is closed while the picker was up, the control
// rows are reloaded so the list matches the player again.
func gmVideoPickActive() bool { return gmVideoPickActiveFor(appConfig) }

func gmVideoPickActiveFor(config *Config) bool {
	if gmv.open && (!gaOverlay.active || !gmv.at.Equal(gaOverlay.openedAt)) {
		gmv.open = false
		gmv.rows = nil
		gmv.videoActive, gmv.controls = false, false
		return false
	}
	phase := playerPhase()
	active := phase != "idle"
	controls := phase == "playing" || phase == "paused"
	if gmv.open && (gmv.videoActive != active || gmv.controls != controls) {
		gmVideoPickReload(config)
	}
	return gmv.open
}

func gmVideoPickCancel() {
	gmv.open = false
	gmv.rows = nil
	gmv.err = ""
	gmv.videoActive, gmv.controls = false, false
}

// gmVideoOverlayCleanup closes the picker when the in-game overlay goes away.
// A video the overlay started stays in the floating window when the game can
// show it over its own picture ("Video over games", videopip.go): the game
// draws it in its corner now, and it floats again in JukaHub once the game
// ends. Otherwise it is stopped, so its sound never runs on under the live
// game. Main thread, from gaClose.
func gmVideoOverlayCleanup() {
	gmv.open = false
	gmv.rows = nil
	gmv.videoActive, gmv.controls = false, false
	// Only the session this overlay started is handled: a different video
	// that happens to be playing is not ours to end. Ownership follows the
	// playback session's page URL, so a lost mini flag cannot leave the
	// overlay's sound running under the live game.
	if gmv.path != "" && playerPhase() != "idle" {
		if sess := playbackCurrentSession(); sess != nil && sess.pageURL == gmv.path {
			if videoPiPReady() {
				videoMiniShow()
				if !audioRouteGameMixActive() {
					logInfo("audio", "video over the game: the sound card is not shared; the video plays without sound under the game")
				}
			} else {
				StopEmbeddedPlayback()
			}
		}
	}
	gmv.path = ""
	gaLink.video.Store(0)
}

// gmVideoMenuLabel is the Video overlay row's label and second line.
func gmVideoMenuLabel() (string, string) {
	phase := playerPhase()
	if phase != "idle" {
		state := "Playing"
		switch phase {
		case "paused":
			state = "Paused"
		case "downloading":
			state = "Loading"
		}
		if title, ok := currentMediaTitle(); ok && strings.TrimSpace(title) != "" {
			return "Video overlay", state + ": " + title + " · A choose another"
		}
		return "Video overlay", state + " in the bottom-right corner · A choose another"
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
	phase := playerPhase()
	active := phase != "idle"
	controls := phase == "playing" || phase == "paused"
	rows := make([]gmVideoRow, 0, 20)
	rows = append(rows, gmVideoActionRows(controls, phase == "paused")...)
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
	if active {
		rows = append(rows, gmVideoRow{Name: gmVideoActionLabel(gmVideoActStop, false), Action: gmVideoActStop})
	}
	gmv.videoActive, gmv.controls = active, controls
	gmv.rows = rows
	if gmv.sel >= len(rows) {
		gmv.sel = len(rows) - 1
	}
	if gmv.sel < 0 {
		gmv.sel = 0
	}
}

// gmVideoPickReload reloads the rows and keeps the focused row when it is still
// listed: a seek or folder row stays put as the playback controls come and go.
func gmVideoPickReload(config *Config) {
	want := gmVideoRow{}
	keep := gmv.sel >= 0 && gmv.sel < len(gmv.rows)
	if keep {
		want = gmv.rows[gmv.sel]
	}
	gmVideoPickLoad(config)
	if !keep {
		return
	}
	for i, row := range gmv.rows {
		if want.Action != gmVideoActNone {
			if row.Action == want.Action {
				gmv.sel = i
				return
			}
			continue
		}
		if row.Action == gmVideoActNone && row.Path == want.Path && row.Name == want.Name && row.IsDir == want.IsDir {
			gmv.sel = i
			return
		}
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
	case gaBtnR2:
		// R2 works the video from the picker too, without closing the card.
		if gmv.videoActive && gmVideoTogglePause() {
			PlayActivateSound()
		}
	case gaBtnA:
		if n == 0 {
			PlayErrorSound()
			return
		}
		row := gmv.rows[gmv.sel]
		switch row.Action {
		case gmVideoActPlayPause:
			if gmVideoTogglePause() {
				PlayActivateSound()
			} else {
				PlayErrorSound()
			}
		case gmVideoActSeekBack:
			if gmVideoSeekSeconds(-10) {
				PlayActivateSound()
			} else {
				PlayErrorSound()
			}
		case gmVideoActSeekForward:
			if gmVideoSeekSeconds(10) {
				PlayActivateSound()
			} else {
				PlayErrorSound()
			}
		case gmVideoActStop:
			gmVideoStop()
			gmVideoPickCancel()
			ShowToast("Video overlay stopped", ToastKindInfo)
		default:
			switch {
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
}

// gmVideoPauseForListening pauses the floating video before the assistant
// listens: a playing video pauses now, and a loading one starts paused so its
// sound cannot begin over the microphone.
func gmVideoPauseForListening() {
	if !videoMiniVisible() {
		return
	}
	switch playerPhase() {
	case "downloading":
		PauseVideoWhenReady()
	case "playing":
		gmVideoTogglePause()
	}
}

// gmVideoTogglePause pauses or resumes the video in the floating window. It
// reports whether the player had a playing or paused video to act on.
func gmVideoTogglePause() bool {
	if !videoMiniVisible() {
		return false
	}
	state := snapshotVideoState()
	if state.phase != "playing" && state.phase != "paused" {
		return false
	}
	vcSeekFlush()
	ToggleVideoPlayback()
	return true
}

// gmVideoSeekSeconds seeks the floating video by seconds. The seek is gathered
// and committed by the player's normal tick (videoSyncPlaybackEnd). A paused
// video stays paused; a playing one carries on from the new place.
func gmVideoSeekSeconds(seconds float64) bool {
	if !videoMiniVisible() {
		return false
	}
	state := snapshotVideoState()
	if state.duration <= 0 || (state.phase != "playing" && state.phase != "paused") {
		return false
	}
	if state.phase == "paused" {
		vcSeekByKeepPaused(state, seconds)
	} else {
		seekVideoBySeconds(state, seconds)
	}
	return true
}

// gmVideoStop ends the overlay's video and forgets that the overlay owned it.
func gmVideoStop() {
	StopEmbeddedPlayback()
	gmv.path = ""
}

// gmVideoStartPlayback starts path at its start. It is a variable so tests can
// check the picker's start path without launching ffmpeg.
var gmVideoStartPlayback = func(config *Config, path string) {
	StartEmbeddedPlaybackAt(config, path, 0)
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
	// A feed or queue left armed on another screen must not start a video
	// behind the paused game when this one ends (videoEndPlan).
	shortsAutoplay = false
	upNextAdvancePending = false
	gmVideoStartPlayback(config, path)
	videoMiniShow()
	gmv.path = path
	gaLink.video.Store(time.Now().UnixNano())
	title := strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	if strings.TrimSpace(title) == "" {
		title = "Video"
	}
	msg := "Video overlay: " + title
	// The picture stays over the live game (videopip.go); without a shared
	// sound mix the game keeps the sound card to itself once the menu closes.
	if gaOverlay.active && videoPiPReady() && !audioRouteGameMixActive() {
		msg += " · sound off over the game (it keeps the sound card)"
	}
	ShowToast(msg, ToastKindInfo)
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
	if gmv.videoActive && playerPhase() != "downloading" {
		hint += " · " + orbKeyName("R2") + " pause/play"
	}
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

	cardX := (screenWidth - w) / 2
	if videoMiniVisible() {
		// Keep the picker's playback controls and type labels clear of the
		// floating video in the bottom-right corner.
		right := screenWidth - videoMiniMargin - videoMiniWidth() - pad
		if cardX+w > right {
			cardX = right - w
		}
		if cardX < pad {
			cardX = pad
		}
	}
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
	for _, s := range []string{"Folder", "Video", "Stop", "Seek", "Player"} {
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
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
		}
		ty := r.Y + (r.H-fonts.bodyH)/2
		label := gmVideoRowLabel(row)
		kind := "Video"
		switch {
		case row.Action == gmVideoActStop:
			kind = "Stop"
		case row.Action == gmVideoActPlayPause:
			kind = "Player"
		case row.Action == gmVideoActSeekBack || row.Action == gmVideoActSeekForward:
			kind = "Seek"
		case row.Action == gmVideoActNone && row.IsDir:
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
