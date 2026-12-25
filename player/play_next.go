package main

// play_next.go — the "Play next" game queue.
//
// A short, ordered list of library games the player wants to play next. It is
// built from a game's page (More → Add to Play next) or removed the same way;
// the library menu (Select / M) opens the queue sheet, where Up/Down choose,
// Left/Right reorder, A starts the highlighted game, X removes it and B closes.
// Home's Continue card shows the first queued game (Play next · Play) while the
// queue is not empty, and the return from a game names the next queued game in
// the "While you were playing" banner. A queued game that starts from anywhere
// leaves the queue at launch, so the list advances by itself.
//
// The queue lives in data/play-next.json, its own file: no ROM, BIOS or save
// folder is touched. At most playNextMax entries are kept.

import (
	"encoding/json"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	playNextMax        = 8
	playNextFileName   = "play-next.json"
	playNextFileFormat = 1
)

// playNextEntry is one queued game: its stable content key and what the home
// card and launcher need.
type playNextEntry struct {
	Key    string `json:"key"`
	Path   string `json:"path"`
	System string `json:"system"`
	Title  string `json:"title"`
}

type playNextFile struct {
	Version int             `json:"version"`
	Items   []playNextEntry `json:"items"`
}

// playNextPathOverride lets tests keep the queue file in a temp folder.
var playNextPathOverride string

func playNextFilePath() string {
	if strings.TrimSpace(playNextPathOverride) != "" {
		return playNextPathOverride
	}
	return filepath.Join(bkupDataDir(), playNextFileName)
}

var playNextStore struct {
	mu     sync.Mutex
	loaded bool
	items  []playNextEntry
}

func playNextCleanEntry(e playNextEntry) playNextEntry {
	e.Key = strings.TrimSpace(e.Key)
	e.Path = strings.TrimSpace(e.Path)
	e.System = strings.TrimSpace(e.System)
	e.Title = strings.TrimSpace(e.Title)
	if e.Key == "" && e.Path != "" {
		e.Key = libraryContentKey(e.Path)
	}
	if e.Title == "" && e.Path != "" {
		e.Title = gameDisplayTitle(e.Path)
	}
	return e
}

func playNextLoadLocked() {
	if playNextStore.loaded {
		return
	}
	playNextStore.loaded = true
	var f playNextFile
	if _, err := readJSONWithBackup(playNextFilePath(), &f); err != nil {
		return
	}
	seen := map[string]bool{}
	for _, raw := range f.Items {
		e := playNextCleanEntry(raw)
		if e.Path == "" || e.Title == "" || seen[e.Key] || seen[strings.ToLower(e.Path)] {
			continue
		}
		seen[e.Key] = true
		seen[strings.ToLower(e.Path)] = true
		playNextStore.items = append(playNextStore.items, e)
		if len(playNextStore.items) >= playNextMax {
			break
		}
	}
}

func playNextSaveLocked() {
	f := playNextFile{Version: playNextFileFormat, Items: append([]playNextEntry(nil), playNextStore.items...)}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		logWarn("playnext", "could not encode the queue: %v", err)
		return
	}
	if err := AtomicWrite(playNextFilePath(), append(data, '\n'), 0o644); err != nil {
		logWarn("playnext", "could not save the queue: %v", err)
	}
}

// playNextList returns a copy of the queue, oldest first.
func playNextList() []playNextEntry {
	playNextStore.mu.Lock()
	defer playNextStore.mu.Unlock()
	playNextLoadLocked()
	return append([]playNextEntry(nil), playNextStore.items...)
}

// playNextCount reports how many games are queued.
func playNextCount() int {
	playNextStore.mu.Lock()
	defer playNextStore.mu.Unlock()
	playNextLoadLocked()
	return len(playNextStore.items)
}

// playNextNext is the head of the queue, the game shown on Home.
func playNextNext() (playNextEntry, bool) {
	playNextStore.mu.Lock()
	defer playNextStore.mu.Unlock()
	playNextLoadLocked()
	if len(playNextStore.items) == 0 {
		return playNextEntry{}, false
	}
	return playNextStore.items[0], true
}

// playNextEntryFor turns a library game into a queue entry. Built-in games and
// missing files are refused: the queue launches through the normal library
// launch path, which needs a file on the card.
func playNextEntryFor(g libraryGame) (playNextEntry, bool) {
	path := strings.TrimSpace(g.Path)
	if path == "" || isBuiltInLibraryGame(g) || !regularFile(path) {
		return playNextEntry{}, false
	}
	title := strings.TrimSpace(g.Label())
	if title == "" {
		title = strings.TrimSpace(g.Title)
	}
	if title == "" {
		title = gameDisplayTitle(path)
	}
	key := strings.TrimSpace(g.ContentKey)
	if key == "" {
		key = libraryContentKey(path)
	}
	return playNextEntry{Key: key, Path: path, System: strings.TrimSpace(g.System), Title: title}, true
}

// playNextFind reports the queue index of a game (by key or path), or -1.
func playNextFind(key, path string) int {
	playNextStore.mu.Lock()
	defer playNextStore.mu.Unlock()
	playNextLoadLocked()
	return playNextFindLocked(key, path)
}

func playNextFindLocked(key, path string) int {
	key, path = strings.TrimSpace(key), strings.TrimSpace(path)
	for i, e := range playNextStore.items {
		if key != "" && e.Key == key {
			return i
		}
		if path != "" && strings.EqualFold(e.Path, path) {
			return i
		}
	}
	return -1
}

// playNextAddEntry appends e unless the queue is full or already holds it.
func playNextAddEntry(e playNextEntry) (added bool, full bool) {
	e = playNextCleanEntry(e)
	if e.Path == "" || e.Title == "" {
		return false, false
	}
	playNextStore.mu.Lock()
	playNextLoadLocked()
	if playNextFindLocked(e.Key, e.Path) >= 0 {
		playNextStore.mu.Unlock()
		return false, false
	}
	if len(playNextStore.items) >= playNextMax {
		playNextStore.mu.Unlock()
		return false, true
	}
	playNextStore.items = append(playNextStore.items, e)
	playNextSaveLocked()
	playNextStore.mu.Unlock()
	homeContinueInvalidate()
	return true, false
}

// playNextRemoveAt removes row i; it reports the removed entry.
func playNextRemoveAt(i int) (playNextEntry, bool) {
	playNextStore.mu.Lock()
	playNextLoadLocked()
	if i < 0 || i >= len(playNextStore.items) {
		playNextStore.mu.Unlock()
		return playNextEntry{}, false
	}
	e := playNextStore.items[i]
	playNextStore.items = append(playNextStore.items[:i], playNextStore.items[i+1:]...)
	playNextSaveLocked()
	playNextStore.mu.Unlock()
	homeContinueInvalidate()
	return e, true
}

// playNextMove swaps row i with its neighbour in direction delta (-1 up,
// +1 down). It reports whether the queue moved.
func playNextMove(i, delta int) bool {
	if delta != -1 && delta != 1 {
		return false
	}
	playNextStore.mu.Lock()
	playNextLoadLocked()
	j := i + delta
	if i < 0 || i >= len(playNextStore.items) || j < 0 || j >= len(playNextStore.items) {
		playNextStore.mu.Unlock()
		return false
	}
	playNextStore.items[i], playNextStore.items[j] = playNextStore.items[j], playNextStore.items[i]
	playNextSaveLocked()
	playNextStore.mu.Unlock()
	homeContinueInvalidate()
	return true
}

// playNextRemoveGame removes a game by key or path (its launch, or the page's
// Remove row).
func playNextRemoveGame(g libraryGame) bool {
	key := strings.TrimSpace(g.ContentKey)
	if key == "" && strings.TrimSpace(g.Path) != "" {
		key = libraryContentKey(g.Path)
	}
	i := playNextFind(key, g.Path)
	if i < 0 {
		return false
	}
	_, ok := playNextRemoveAt(i)
	return ok
}

// playNextLaunch starts a queued entry through the recent-game launcher. The
// launch-started hook removes it from the queue when the game really starts.
func playNextLaunch(e playNextEntry) {
	playRecentGame(recentGame{Path: e.Path, System: e.System, Title: e.Title})
}

// playNextHomeState is the Home card's state while the queue is not empty.
func playNextHomeState() (HomeContinueState, bool) {
	e, ok := playNextNext()
	if !ok {
		return HomeContinueState{}, false
	}
	sub := "Play next"
	if e.System != "" {
		sub = e.System + " · Play next"
	}
	st := HomeContinueState{
		HasRecent: true,
		Kind:      "game",
		Title:     e.Title,
		Subtitle:  sub,
		Chip:      "Play next",
		Action:    "Play",
	}
	if strings.TrimSpace(e.Path) != "" {
		g := recentGame{Path: e.Path, System: e.System, Title: e.Title}
		st.Preview = homeDashContinueJob(g)
		gameWarmNoteRecent(g)
	}
	return st, true
}

// playNextTogglePage is the game page's More row action.
func playNextTogglePage(g libraryGame) {
	e, ok := playNextEntryFor(g)
	if !ok {
		ShowToast("That game cannot be added to Play next", ToastKindInfo)
		return
	}
	if idx := playNextFind(e.Key, e.Path); idx >= 0 {
		playNextRemoveAt(idx)
		ShowToast(e.Title+" removed from Play next", ToastKindInfo)
		PlayBackSound()
		return
	}
	added, full := playNextAddEntry(e)
	switch {
	case added:
		ShowToast("Added "+e.Title+" to Play next", ToastKindSuccess)
		PlayActivateSound()
	case full:
		ShowToast(fmt.Sprintf("Play next is full (%d) — remove a game first", playNextMax), ToastKindWarning)
	default:
		ShowToast("That game is already in Play next", ToastKindInfo)
	}
}

func playNextPageRow(g libraryGame) (string, string, bool) {
	e, ok := playNextEntryFor(g)
	if !ok {
		return "", "", false
	}
	if idx := playNextFind(e.Key, e.Path); idx >= 0 {
		return "Remove from Play next", fmt.Sprintf("Position %d of %d in the queue", idx+1, playNextCount()), true
	}
	return "Add to Play next", "Show it on Home as the next game to play", true
}

// ── The library sheet ───────────────────────────────────────────────────────

type playNextPanel struct {
	open    bool
	cursor  int
	scroll  int
	items   []playNextEntry
	panel   sdl.Rect
	rowHits []gameLibRowHit
}

var playNextUI playNextPanel

// openPlayNextManager shows the queue sheet over the library.
func openPlayNextManager() bool {
	if !gameLib.open || gameOptsUI.open || gameRandomUI.open || hiddenItemsUI.open || gmetaSheetOpen() || gameLibMenu.open {
		return false
	}
	playNextUI = playNextPanel{open: true, items: playNextList()}
	PlayActivateSound()
	return true
}

func resetPlayNextManager() {
	playNextUI = playNextPanel{}
}

func closePlayNextManager() {
	if !playNextUI.open {
		return
	}
	resetPlayNextManager()
	PlayBackSound()
}

func playNextClamp() {
	n := len(playNextUI.items)
	if n == 0 {
		playNextUI.cursor, playNextUI.scroll = 0, 0
		return
	}
	if playNextUI.cursor >= n {
		playNextUI.cursor = n - 1
	}
	if playNextUI.cursor < 0 {
		playNextUI.cursor = 0
	}
	if playNextUI.scroll > playNextUI.cursor {
		playNextUI.scroll = playNextUI.cursor
	}
	if playNextUI.scroll < 0 {
		playNextUI.scroll = 0
	}
}

func playNextRefresh() {
	playNextUI.items = playNextList()
	playNextClamp()
	if len(playNextUI.items) == 0 {
		resetPlayNextManager()
	}
}

func playNextCursorMove(delta int) {
	n := len(playNextUI.items)
	if n == 0 || delta == 0 {
		return
	}
	playNextUI.cursor = ((playNextUI.cursor+delta)%n + n) % n
	PlayNavSound()
}

func playNextMoveSelected(delta int) {
	if !playNextUI.open || playNextUI.cursor < 0 || playNextUI.cursor >= len(playNextUI.items) {
		return
	}
	old := playNextUI.cursor
	if !playNextMove(old, delta) {
		PlayBackSound()
		return
	}
	playNextUI.cursor = old + delta
	playNextRefresh()
	PlayNavSound()
}

func playNextRemoveSelected() {
	if !playNextUI.open || playNextUI.cursor < 0 || playNextUI.cursor >= len(playNextUI.items) {
		return
	}
	e, ok := playNextRemoveAt(playNextUI.cursor)
	if !ok {
		return
	}
	ShowToast(e.Title+" removed from Play next", ToastKindInfo)
	PlayBackSound()
	playNextRefresh()
}

func playNextPlaySelected() {
	if !playNextUI.open || playNextUI.cursor < 0 || playNextUI.cursor >= len(playNextUI.items) {
		return
	}
	e := playNextUI.items[playNextUI.cursor]
	resetPlayNextManager()
	PlayActivateSound()
	playNextLaunch(e)
}

func handlePlayNextKey(e *sdl.KeyboardEvent) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !playNextUI.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		playNextCursorMove(-1)
	case sdl.K_DOWN:
		playNextCursorMove(1)
	case sdl.K_LEFT:
		playNextMoveSelected(-1)
	case sdl.K_RIGHT:
		playNextMoveSelected(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		playNextPlaySelected()
	case sdl.K_x, sdl.K_DELETE, sdl.K_BACKSPACE:
		if e.Keysym.Sym == sdl.K_BACKSPACE {
			closePlayNextManager()
			return true
		}
		playNextRemoveSelected()
	case sdl.K_ESCAPE, sdl.K_b:
		closePlayNextManager()
	}
	return true
}

func ctrlPlayNext(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN || !playNextUI.open {
		return false
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		playNextCursorMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		playNextCursorMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		playNextMoveSelected(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		playNextMoveSelected(1)
	case sdl.CONTROLLER_BUTTON_A:
		playNextPlaySelected()
	case sdl.CONTROLLER_BUTTON_X:
		playNextRemoveSelected()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		closePlayNextManager()
	}
	return true
}

func handlePlayNextMouse(mx, my int32) bool {
	if !playNextUI.open {
		return false
	}
	for _, hit := range playNextUI.rowHits {
		if pointInRect(mx, my, hit.rect) {
			playNextUI.cursor = hit.index
			playNextPlaySelected()
			return true
		}
	}
	if playNextUI.panel.W > 0 && pointInRect(mx, my, playNextUI.panel) {
		return true
	}
	closePlayNextManager()
	return true
}

func renderPlayNextManager(renderer *sdl.Renderer, config *Config) {
	if !playNextUI.open || renderer == nil {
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
	items := playNextUI.items
	playNextClamp()
	smallH := int32(font.Height())
	medH := int32(medium.Height())
	const pad = OverlayPadX
	rowH := max32(66, medH+smallH+26)
	sub := "No games queued"
	if len(items) > 0 {
		sub = pluralizeCount(len(items), "game", "games") + " · next: " + items[0].Title
	}
	header := UIPanelHeader("Play next", sub, "list")
	headerH := UIPanelHeaderBand(config, header, 14)
	footerH := int32(14) + smallH
	panelW := int32(640)
	if panelW > screenWidth-64 {
		panelW = screenWidth - 64
	}
	maxH := screenHeight - 24
	visible := len(items)
	if visible == 0 {
		visible = 1
	}
	maxVisible := int((maxH - headerH - footerH) / rowH)
	if maxVisible < 1 {
		maxVisible = 1
	}
	if len(items) > maxVisible {
		visible = maxVisible
	}
	if visible < 1 {
		visible = 1
	}
	if playNextUI.cursor < playNextUI.scroll {
		playNextUI.scroll = playNextUI.cursor
	}
	if playNextUI.cursor >= playNextUI.scroll+visible {
		playNextUI.scroll = playNextUI.cursor - visible + 1
	}
	if len(items) > 0 && playNextUI.scroll > len(items)-visible {
		playNextUI.scroll = len(items) - visible
	}
	if playNextUI.scroll < 0 {
		playNextUI.scroll = 0
	}
	panelH := headerH + rowH*int32(visible) + footerH
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	card := sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	playNextUI.panel = card

	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)
	header = overlayHeaderOnCard(header, card)
	UIPageHeaderDraw(renderer, config, header)

	bodyY := panelY + headerH
	innerW := panelW - 2*pad
	playNextUI.rowHits = playNextUI.rowHits[:0]
	if len(items) == 0 {
		renderText(renderer, config, medium, "Play next is empty", ColorTextSecondary(), panelX+pad, bodyY+18)
		renderText(renderer, config, font, ellipsize(font, "Open a game's page → More → Add to Play next", innerW), ColorTextTertiary(), panelX+pad, bodyY+18+medH+8)
	} else {
		focusColor := installHighlight()
		for i := playNextUI.scroll; i < len(items) && i < playNextUI.scroll+visible; i++ {
			item := items[i]
			rect := sdl.Rect{X: panelX + pad, Y: bodyY + int32(i-playNextUI.scroll)*rowH, W: innerW, H: rowH - 8}
			playNextUI.rowHits = append(playNextUI.rowHits, gameLibRowHit{index: i, rect: rect})
			selected := i == playNextUI.cursor
			bg := WithAlpha(ColorSurfaceRow, 165)
			if selected {
				bg = WithAlpha(focusColor, 46)
			}
			fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, bg)
			if selected {
				strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, 10, themeFocusRingWidth(), focusColor)
			}
			title := fmt.Sprintf("%d. %s", i+1, item.Title)
			renderText(renderer, config, medium, ellipsize(medium, title, rect.W-28), ColorTextPrimary(), rect.X+14, rect.Y+8)
			detail := item.System
			if detail == "" {
				detail = filepath.Base(item.Path)
			}
			detailColor := ColorTextTertiary()
			if selected {
				detailColor = ColorTextSecondary()
			}
			renderText(renderer, config, font, ellipsize(font, detail, rect.W-28), detailColor, rect.X+14, rect.Y+8+medH+4)
		}
	}

	hint := hintLine(FooterHint{"D-Pad", "Choose"}, FooterHint{"◄ ►", "Move"}, FooterHint{"A", "Play"}, FooterHint{"X", "Remove"}, FooterHint{"B", "Close"})
	renderText(renderer, config, font, ellipsize(font, hint, innerW), ColorTextSecondary(), panelX+pad, panelY+panelH-footerH+2)
}

func init() {
	gamePageRegisterExtra(gamePageExtra{
		ID: "play-next", Order: 13, Icon: "apps",
		Row:  playNextPageRow,
		Open: func(g libraryGame) { playNextTogglePage(g) },
	})
	gameLaunchRegisterStarted(func(game libraryGame, _ string, _ *exec.Cmd) {
		if playNextRemoveGame(game) {
			homeContinueInvalidate()
		}
	})
}
