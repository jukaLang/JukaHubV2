package main

// game_library_view.go — the library's view state: how games are ordered, which
// ones are hidden, and the display names the user gave them.
//
// This is deliberately separate from gmeta_store.go and gameoptions.go. A
// gmeta record is keyed by console and title because tags and ratings belong to
// a game; launch options are keyed by path because they belong to one file.
// Hidden/display state belongs to the cartridge itself, so it is keyed by a
// content hash: renaming Kart.gba to Kart (USA).gba keeps both. Existing files
// are untouched and no saved data is migrated.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	libraryViewVersion = 1
	libraryViewMaxName = 80

	librarySortTitle        = "title"
	librarySortLast         = "last_played"
	librarySortAdded        = "recently_added"
	librarySortTime         = "playtime"
	librarySortRate         = "rating"
	librarySortYear         = "year"
	libraryLayoutList       = "list"
	libraryLayoutHorizontal = "covers_horizontal"
	libraryLayoutVertical   = "covers_vertical"
	libraryLayoutFlow       = "covers_flow" // game_library_flow.go
	libraryLayoutCube       = "cube"        // game_library_cube.go
)

// libraryLayoutChoices is the order the options sheet cycles the console
// page's layouts through, with the names it shows.
var libraryLayoutChoices = []struct {
	Value string
	Label string
}{
	{libraryLayoutList, "List"},
	{libraryLayoutHorizontal, "3D shelf"},
	{libraryLayoutVertical, "Cover column"},
	{libraryLayoutFlow, "Cover Flow"},
	{libraryLayoutCube, "Cube"},
}

// librarySortChoices is the order the options sheet cycles through.
var librarySortChoices = []struct {
	Value string
	Label string
}{
	{librarySortTitle, "Title"},
	{librarySortLast, "Last played"},
	{librarySortAdded, "Recently added"},
	{librarySortTime, "Playtime"},
	{librarySortRate, "Rating"},
	{librarySortYear, "Year"},
}

// libraryGameView is what the user changed about one cartridge.
type libraryGameView struct {
	Hidden       bool   `json:"hidden,omitempty"`
	DisplayTitle string `json:"display_title,omitempty"`
	// CoverOverride is a player-chosen image used as this game's cover in
	// place of the discovered box art; empty means "use discovered art".
	CoverOverride string `json:"cover_override,omitempty"`
	// Note is a personal note the player wrote about this game.
	Note string `json:"note,omitempty"`
	// Rating is the player's 1-5 star rating (0 = unrated).
	Rating int `json:"rating,omitempty"`
	// Finished marks a game the player has completed.
	Finished bool `json:"finished,omitempty"`
	// Pinned marks a game the user pinned to a Home row.
	Pinned bool `json:"pinned,omitempty"`
}

type libraryViewFile struct {
	Version    int                        `json:"version"`
	Sort       string                     `json:"sort,omitempty"`
	Layout     string                     `json:"layout,omitempty"`
	ShowHidden bool                       `json:"show_hidden,omitempty"`
	Games      map[string]libraryGameView `json:"games,omitempty"`

	// HiddenConsoles lists the consoles the user hid from the library. Empty
	// consoles are hidden on their own (filterHiddenLibrarySystems).
	HiddenConsoles []string `json:"hidden_consoles,omitempty"`

	// ConsoleOrder is the user's preferred order of consoles in the library
	// grid. Empty means "use the discovered order".
	ConsoleOrder []string `json:"console_order,omitempty"`

	// ConsoleLook is how the consoles grid draws a console: covers,
	// pixel_names or pixel_cards (game_library_pixel_look.go).
	ConsoleLook string `json:"console_look,omitempty"`
}

var libraryViewStore struct {
	mu     sync.Mutex
	loaded bool
	data   libraryViewFile
}

// libraryViewPath is a variable so tests can use a temporary file.
var libraryViewPath = func() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, "game-library.json")
}

func libraryViewEmpty() libraryViewFile {
	return libraryViewFile{Version: libraryViewVersion, Sort: librarySortTitle, Layout: libraryLayoutList, Games: map[string]libraryGameView{}}
}

func libraryViewNormalize(data *libraryViewFile) {
	if data == nil {
		return
	}
	data.Version = libraryViewVersion
	data.Sort = librarySortValue(data.Sort)
	data.Layout = libraryLayoutValue(data.Layout)
	if data.Games == nil {
		data.Games = map[string]libraryGameView{}
	}
	data.HiddenConsoles = libraryCleanConsoleList(data.HiddenConsoles)
	data.ConsoleOrder = libraryCleanConsoleOrder(data.ConsoleOrder)
	for key, view := range data.Games {
		if strings.TrimSpace(key) == "" {
			delete(data.Games, key)
			continue
		}
		view.DisplayTitle = libraryCleanDisplayTitle(view.DisplayTitle)
		if !view.Hidden && view.DisplayTitle == "" && view.Note == "" &&
			view.Rating == 0 && view.CoverOverride == "" && !view.Finished &&
			!view.Pinned {
			delete(data.Games, key)
			continue
		}
		data.Games[key] = view
	}
}

func librarySortValue(mode string) string {
	mode = strings.TrimSpace(strings.ToLower(mode))
	for _, choice := range librarySortChoices {
		if choice.Value == mode {
			return mode
		}
	}
	return librarySortTitle
}

func libraryLayoutValue(layout string) string {
	for _, choice := range libraryLayoutChoices {
		if choice.Value == layout {
			return layout
		}
	}
	return libraryLayoutList
}

func libraryLayoutMode() string {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryLayoutValue(libraryViewStore.data.Layout)
}

func libraryLayoutLabel() string {
	mode := libraryLayoutMode()
	for _, choice := range libraryLayoutChoices {
		if choice.Value == mode {
			return choice.Label
		}
	}
	return "List"
}

func cycleLibraryLayout(delta int) string {
	n := len(libraryLayoutChoices)
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	idx := 0
	for i, choice := range libraryLayoutChoices {
		if choice.Value == libraryViewStore.data.Layout {
			idx = i
			break
		}
	}
	idx = ((idx+delta)%n + n) % n
	libraryViewStore.data.Layout = libraryLayoutChoices[idx].Value
	libraryViewSaveLocked()
	return libraryLayoutChoices[idx].Value
}

// libraryLayoutWide reports whether a layout takes the whole console page:
// Cover Flow and the Cube draw the highlighted cover large themselves (and
// its video snap on it), so the preview column beside them is left out.
func libraryLayoutWide(layout string) bool {
	return layout == libraryLayoutFlow || layout == libraryLayoutCube
}

func libraryCleanDisplayTitle(title string) string {
	title = strings.Join(strings.Fields(strings.TrimSpace(title)), " ")
	if runes := []rune(title); len(runes) > libraryViewMaxName {
		title = strings.TrimSpace(string(runes[:libraryViewMaxName]))
	}
	return title
}

func libraryViewEnsureLocked() {
	if libraryViewStore.loaded {
		return
	}
	libraryViewStore.loaded = true
	libraryViewStore.data = libraryViewEmpty()
	path := libraryViewPath()
	if strings.TrimSpace(path) == "" {
		return
	}
	var file libraryViewFile
	if _, err := readJSONWithBackup(path, &file); err != nil {
		if !os.IsNotExist(err) {
			logWarn("library", "ignoring %s: %v", path, err)
		}
		return
	}
	libraryViewStore.data = file
	libraryViewNormalize(&libraryViewStore.data)
}

func libraryViewSnapshot() libraryViewFile {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewCopy(libraryViewStore.data)
}

func libraryViewCopy(data libraryViewFile) libraryViewFile {
	out := data
	out.Games = make(map[string]libraryGameView, len(data.Games))
	for key, view := range data.Games {
		out.Games[key] = view
	}
	out.HiddenConsoles = append([]string(nil), data.HiddenConsoles...)
	return out
}

// libraryViewSaveLocked writes the current document. The caller holds the
// store lock; a view edit is a deliberate button press, so a synchronous atomic
// write is the right trade here (the file is a few hundred bytes).
func libraryViewSaveLocked() {
	path := libraryViewPath()
	if strings.TrimSpace(path) == "" {
		return
	}
	data, err := json.MarshalIndent(libraryViewStore.data, "", "  ")
	if err != nil {
		logWarn("library", "cannot encode the library view: %v", err)
		return
	}
	if err := AtomicWrite(path, append(data, '\n'), 0o644); err != nil {
		logWarn("library", "cannot save the library view: %v", err)
	}
}

func libraryViewGame(key string) libraryGameView {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key]
}

func setLibraryGameHidden(key string, hidden bool) {
	if strings.TrimSpace(key) == "" {
		return
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.Hidden = hidden
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

func setLibraryGameDisplayTitle(key, title string) {
	if strings.TrimSpace(key) == "" {
		return
	}
	title = libraryCleanDisplayTitle(title)
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.DisplayTitle = title
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// setLibraryGameCoverOverride stores a player-chosen image path as this game's
// cover in game-library.json. An empty path clears the override so discovered
// box art is used again. It never touches Roms/ or the game files.
func setLibraryGameCoverOverride(key, path string) {
	if strings.TrimSpace(key) == "" {
		return
	}
	path = strings.TrimSpace(path)
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.CoverOverride = path
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryGameCoverOverride returns the player-chosen cover path for a game, or
// "" when none is set.
func libraryGameCoverOverride(key string) string {
	if strings.TrimSpace(key) == "" {
		return ""
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key].CoverOverride
}

// setLibraryGameNote stores a personal note for a game in game-library.json.
// An empty note clears it. It never touches Roms/ or the game files.
func setLibraryGameNote(key, note string) {
	if strings.TrimSpace(key) == "" {
		return
	}
	note = strings.TrimSpace(note)
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.Note = note
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryGameNote returns the personal note for a game, or "" when none.
func libraryGameNote(key string) string {
	if strings.TrimSpace(key) == "" {
		return ""
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key].Note
}

// setLibraryGameRating stores a 1-5 star rating for a game (0 = unrated).
func setLibraryGameRating(key string, rating int) {
	if strings.TrimSpace(key) == "" {
		return
	}
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.Rating = rating
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryGameRating returns the player's rating for a game (0 = unrated).
func libraryGameRating(key string) int {
	if strings.TrimSpace(key) == "" {
		return 0
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key].Rating
}

// setLibraryGameFinished marks a game finished (or not).
func setLibraryGameFinished(key string, finished bool) {
	if strings.TrimSpace(key) == "" {
		return
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.Finished = finished
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryGameFinished reports whether a game is marked finished.
func libraryGameFinished(key string) bool {
	if strings.TrimSpace(key) == "" {
		return false
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key].Finished
}

// setLibraryGamePinned pins or unpins a game to a Home row.
func setLibraryGamePinned(key string, pinned bool) {
	if strings.TrimSpace(key) == "" {
		return
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	view := libraryViewStore.data.Games[key]
	view.Pinned = pinned
	libraryViewStore.data.Games[key] = view
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryGamePinned reports whether a game is pinned.
func libraryGamePinned(key string) bool {
	if strings.TrimSpace(key) == "" {
		return false
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.Games[key].Pinned
}

// libraryPinnedGames returns the keys of all pinned games, sorted for a
// deterministic order (callers re-sort by title where they have it).
func libraryPinnedGames() []string {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	out := []string{}
	for key, view := range libraryViewStore.data.Games {
		if view.Pinned {
			out = append(out, key)
		}
	}
	sort.Strings(out)
	return out
}

func librarySortMode() string {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return librarySortValue(libraryViewStore.data.Sort)
}

func librarySortLabel() string {
	mode := librarySortMode()
	for _, choice := range librarySortChoices {
		if choice.Value == mode {
			return choice.Label
		}
	}
	return "Title"
}

// cycleLibrarySort steps through the modes and wraps, so both ends are
// reachable with one direction.
func cycleLibrarySort(delta int) string {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	cur := librarySortValue(libraryViewStore.data.Sort)
	idx := 0
	for i, choice := range librarySortChoices {
		if choice.Value == cur {
			idx = i
			break
		}
	}
	idx = (idx + delta) % len(librarySortChoices)
	if idx < 0 {
		idx += len(librarySortChoices)
	}
	libraryViewStore.data.Sort = librarySortChoices[idx].Value
	libraryViewSaveLocked()
	return librarySortChoices[idx].Value
}

func libraryShowHidden() bool {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return libraryViewStore.data.ShowHidden
}

func setLibraryShowHidden(show bool) {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	libraryViewStore.data.ShowHidden = show
	libraryViewSaveLocked()
}

// libraryUnhideAll shows every hidden console and hidden game again in one
// pass, for the Hidden items manager (hidden_items.go).
func libraryUnhideAll() {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	for key, view := range libraryViewStore.data.Games {
		if view.Hidden {
			view.Hidden = false
			libraryViewStore.data.Games[key] = view
		}
	}
	libraryViewStore.data.HiddenConsoles = nil
	libraryViewNormalize(&libraryViewStore.data)
	libraryViewSaveLocked()
}

// libraryCleanConsoleName is a console name with its outer blanks gone and
// runs of blanks folded to one space.
func libraryCleanConsoleName(name string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(name)), " ")
}

// libraryCleanConsoleList keeps each console once, without blanks or
// duplicates, in a stable order.
func libraryCleanConsoleList(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		clean := libraryCleanConsoleName(name)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	if len(out) == 0 {
		return nil
	}
	sort.Strings(out)
	return out
}

// libraryCleanConsoleOrder keeps each console once, without blanks or
// duplicates, preserving the given order (no sort).
func libraryCleanConsoleOrder(names []string) []string {
	if len(names) == 0 {
		return nil
	}
	seen := map[string]bool{}
	out := make([]string, 0, len(names))
	for _, name := range names {
		clean := libraryCleanConsoleName(name)
		if clean == "" {
			continue
		}
		key := strings.ToLower(clean)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, clean)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// libraryConsoleHidden reports whether the library hides a console.
func libraryConsoleHidden(name string) bool {
	name = libraryCleanConsoleName(name)
	if name == "" {
		return false
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	for _, hidden := range libraryViewStore.data.HiddenConsoles {
		if strings.EqualFold(hidden, name) {
			return true
		}
	}
	return false
}

// libraryConsoleHiddenCount is how many consoles the view hides.
func libraryConsoleHiddenCount() int {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	return len(libraryViewStore.data.HiddenConsoles)
}

// setLibraryConsoleHidden hides or shows a console without touching the card.
func setLibraryConsoleHidden(name string, hidden bool) {
	name = libraryCleanConsoleName(name)
	if name == "" {
		return
	}
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	kept := make([]string, 0, len(libraryViewStore.data.HiddenConsoles)+1)
	found := false
	for _, existing := range libraryViewStore.data.HiddenConsoles {
		if strings.EqualFold(existing, name) {
			found = true
			if !hidden {
				continue
			}
		}
		kept = append(kept, existing)
	}
	if hidden && !found {
		kept = append(kept, name)
	}
	libraryViewStore.data.HiddenConsoles = libraryCleanConsoleList(kept)
	libraryViewSaveLocked()
}

// libraryConsoleOrder returns the user's preferred console order, or nil when
// none is saved (the discovered order is used).
func libraryConsoleOrder() []string {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	if len(libraryViewStore.data.ConsoleOrder) == 0 {
		return nil
	}
	out := make([]string, len(libraryViewStore.data.ConsoleOrder))
	copy(out, libraryViewStore.data.ConsoleOrder)
	return out
}

// libraryApplyConsoleOrder reorders a system list in place to follow the saved
// console order; consoles not in the saved list keep their sorted position
// after the saved ones.
func libraryApplyConsoleOrder(systems []librarySystem) {
	order := libraryConsoleOrder()
	if len(order) == 0 {
		return
	}
	rank := map[string]int{}
	for i, name := range order {
		rank[strings.ToLower(libraryCleanConsoleName(name))] = i
	}
	sort.SliceStable(systems, func(i, j int) bool {
		ri, iok := rank[strings.ToLower(libraryCleanConsoleName(systems[i].Name))]
		rj, jok := rank[strings.ToLower(libraryCleanConsoleName(systems[j].Name))]
		if iok && jok {
			return ri < rj
		}
		return iok && !jok
	})
}

// setLibraryConsoleOrder stores the user's preferred console order.
func setLibraryConsoleOrder(order []string) {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	libraryViewEnsureLocked()
	libraryViewStore.data.ConsoleOrder = libraryCleanConsoleOrder(order)
	libraryViewSaveLocked()
}

// ── Content identity ───────────────────────────────────────────────────────

const libraryContentViewBytes = 256 << 10

var libraryContentCache struct {
	mu   sync.Mutex
	keys map[string]string
}

// libraryContentKey hashes the cartridge's bytes. Reading a whole 4 GB ISO on
// every library open is not acceptable on a handheld, so files larger than two
// windows hash their size and first/last 256 KiB. The key is still the same
// after a move or rename, which is what preserving view state needs.
func libraryContentKey(path string) string {
	path = filepath.Clean(strings.TrimSpace(path))
	if path == "" || path == "." {
		return ""
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return "path:" + path
	}
	stamp := fmt.Sprintf("%s|%d|%d", path, info.Size(), info.ModTime().UnixNano())
	libraryContentCache.mu.Lock()
	if libraryContentCache.keys == nil {
		libraryContentCache.keys = map[string]string{}
	}
	if key, ok := libraryContentCache.keys[stamp]; ok {
		libraryContentCache.mu.Unlock()
		return key
	}
	libraryContentCache.mu.Unlock()

	h := sha256.New()
	fmt.Fprintf(h, "%d\n", info.Size())
	f, err := os.Open(path)
	if err != nil {
		return "path:" + path
	}
	defer f.Close()
	sample := int64(libraryContentViewBytes)
	if info.Size() <= 2*sample {
		_, _ = io.Copy(h, f)
	} else {
		if _, err := io.CopyN(h, f, sample); err != nil {
			return "path:" + path
		}
		if _, err := f.Seek(-sample, io.SeekEnd); err != nil {
			return "path:" + path
		}
		if _, err := io.CopyN(h, f, sample); err != nil {
			return "path:" + path
		}
	}
	key := hex.EncodeToString(h.Sum(nil))
	libraryContentCache.mu.Lock()
	libraryContentCache.keys[stamp] = key
	libraryContentCache.mu.Unlock()
	return key
}

// libraryDecorateGame applies the content-keyed view to one game.
func libraryDecorateGame(game *libraryGame) {
	if game == nil {
		return
	}
	game.ContentKey = libraryContentKey(game.Path)
	view := libraryViewGame(game.ContentKey)
	game.Hidden = view.Hidden
	game.DisplayTitle = view.DisplayTitle
}

// libraryDecorateGames adds recents, playtime, rating and year to a console's
// games, then sorts that console. The metadata stores keep their own keys; this
// only copies the fields the view needs.
func libraryDecorateGames(games []libraryGame, seconds map[string]int64) {
	played := map[string]time.Time{}
	for _, it := range recentGames() {
		if it.PlayedAt.After(played[it.Path]) {
			played[it.Path] = it.PlayedAt
		}
	}
	if seconds == nil {
		// Render-thread callers only: a background build is always handed a
		// snapshot (startGameLibraryScan), never reads the ledger itself.
		seconds = libraryPlaytimeSnapshot()
	}
	for i := range games {
		game := &games[i]
		libraryDecorateGame(game)
		game.LastPlayed = played[game.Path]
		// By console and title, plus a bare-title figure still left in the
		// map: libraryPlaytimeForTitles has moved or dropped every bare title
		// the decorated library holds on one console or more, so what is left
		// reaches at most one console (libraryPlaytimeSnapshot).
		key := playtimeGameKey(game.System, game.Title)
		game.Playtime = seconds[key]
		if _, title := playtimeGameKeyParts(key); title != key {
			game.Playtime += seconds[title]
		}
		if rec, ok := gmetaGet(game.System, game.Title); ok {
			game.Rating = rec.Rating
			game.Year = libraryParseYear(rec.Year)
			game.JournalStatus = gmetaStatus(rec)
		}
	}
	sortLibraryGames(games, librarySortMode())
}

func libraryParseYear(text string) int {
	text = strings.TrimSpace(text)
	if len(text) >= 4 {
		text = text[:4]
	}
	year, err := strconv.Atoi(text)
	if err != nil || year < 0 {
		return 0
	}
	return year
}

// sortLibraryGames orders one console. Missing values always sort last, so an
// unrated or never-played game does not push the user's rated games off the
// first screen. The title is the stable tie-breaker in every mode, compared
// by its sort key (a leading "The" ignored, libsort_articles.go).
func sortLibraryGames(games []libraryGame, mode string) {
	mode = librarySortValue(mode)
	librarySortStable(games, func(a, b *libraryGame, left, right string) bool {
		switch mode {
		case librarySortLast:
			if !a.LastPlayed.Equal(b.LastPlayed) {
				if a.LastPlayed.IsZero() {
					return false
				}
				if b.LastPlayed.IsZero() {
					return true
				}
				return a.LastPlayed.After(b.LastPlayed)
			}
		case librarySortAdded:
			if !a.AddedAt.Equal(b.AddedAt) {
				if a.AddedAt.IsZero() {
					return false
				}
				if b.AddedAt.IsZero() {
					return true
				}
				return a.AddedAt.After(b.AddedAt)
			}
		case librarySortTime:
			if a.Playtime != b.Playtime {
				return a.Playtime > b.Playtime
			}
		case librarySortRate:
			if a.Rating != b.Rating {
				return a.Rating > b.Rating
			}
		case librarySortYear:
			if a.Year != b.Year {
				return a.Year > b.Year
			}
		}
		if left == right {
			return a.Path < b.Path
		}
		return left < right
	})
}

// libraryHiddenCount is how many games the view hides.
func libraryHiddenCount(lib gameLibraryReport) int {
	n := 0
	for _, system := range lib.Systems {
		for _, game := range system.Games {
			if game.Hidden {
				n++
			}
		}
	}
	return n
}

// libraryPlaytimeSnapshot copies the game playtime ledger on the render
// thread, so a background scan can read it without racing the playtime ticker.
// Keys are "System|Title" (playtimeGameKey). A bare-title entry from an older
// save is resolved here for display: under its console when only one console
// is known for the title, kept bare when none is, and left out when two are,
// so a figure two consoles may share is shown for neither.
// It is never nil, so a background build handed it never falls back to
// reading the ledger off the render thread.
func libraryPlaytimeSnapshot() map[string]int64 {
	if !playtime.loaded || len(playtime.data.Games) == 0 {
		return map[string]int64{}
	}
	games := playtime.data.Games
	out := make(map[string]int64, len(games))
	var consoles map[string]map[string]bool
	for key, secs := range games {
		system, title := playtimeGameKeyParts(key)
		if system != "" {
			out[key] += secs
			continue
		}
		if consoles == nil {
			consoles = playtimeTitleConsoles(games, recentGames(), gameLib.lib.Systems)
		}
		switch known := consoles[title]; len(known) {
		case 0:
			out[key] += secs
		case 1:
			out[playtimeGameKey(playtimeOnlyConsole(known), title)] += secs
		}
	}
	return out
}

// libraryScanTitleConsoles maps each title of a scan to the consoles it is on,
// with the titles the library build gives the games (gameDisplayTitle).
func libraryScanTitleConsoles(games []scannedROM) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	for _, rom := range games {
		system, title := playtimeGameKeyParts(playtimeGameKey(rom.System, gameDisplayTitle(rom.Path)))
		if system == "" || title == "" {
			continue
		}
		if out[title] == nil {
			out[title] = map[string]bool{}
		}
		out[title][system] = true
	}
	return out
}

// libraryPlaytimeForTitles resolves the bare-title entries a snapshot kept
// against the consoles of the library about to be decorated: a title there on
// exactly one console gets the figure under that console, a title on two or
// more shows it on none (Tetris on Game Boy and NES must not both claim it),
// and a title on none stays bare. Keyed entries pass through. The input is
// not changed. nil means "no snapshot yet" and takes one: render thread only.
func libraryPlaytimeForTitles(seconds map[string]int64, consoles map[string]map[string]bool) map[string]int64 {
	if seconds == nil {
		seconds = libraryPlaytimeSnapshot()
	}
	bare := false
	for key := range seconds {
		if system, _ := playtimeGameKeyParts(key); system == "" {
			bare = true
			break
		}
	}
	if !bare {
		return seconds
	}
	out := make(map[string]int64, len(seconds))
	for key, secs := range seconds {
		system, title := playtimeGameKeyParts(key)
		if system != "" {
			out[key] += secs
			continue
		}
		switch known := consoles[title]; len(known) {
		case 0:
			out[key] += secs
		case 1:
			out[playtimeGameKey(playtimeOnlyConsole(known), title)] += secs
		}
	}
	return out
}

// refreshLibraryView re-applies the saved view to the open panel without
// walking the card: sort, display titles and the hidden filter all change
// immediately after an options press.
func refreshLibraryView() {
	defer invalidateGameLibrarySystemsCache()
	librarySortArticlesSync(appConfig) // libsort_articles.go
	if len(gameLib.lib.Systems) == 0 {
		return
	}
	// One snapshot for every console, resolved against the whole library.
	seconds := libraryPlaytimeForTitles(libraryPlaytimeSnapshot(),
		playtimeTitleConsoles(nil, nil, gameLib.lib.Systems))
	for i := range gameLib.lib.Systems {
		system := &gameLib.lib.Systems[i]
		libraryDecorateGames(system.Games, seconds)
		system.WithArt = countCoveredGames(system.Games)
	}
	systems := currentGameSystems()
	if len(systems) == 0 {
		gameLib.system, gameLib.cursor, gameLib.scroll = 0, 0, 0
		return
	}
	if gameLib.system >= len(systems) {
		gameLib.system = len(systems) - 1
	}
	if gameLib.system < 0 {
		gameLib.system = 0
	}
	if system, ok := selectedLibrarySystem(); ok && gameLib.cursor >= len(system.Games) {
		gameLib.cursor = len(system.Games) - 1
	}
	if gameLib.cursor < 0 {
		gameLib.cursor = 0
	}
}

// toggleGameHidden hides or restores the game the options sheet is for. The
// sheet closes when the last visible game disappears from under it; otherwise
// it stays up so the same A press can undo the change.
func toggleGameHidden() {
	if !gameOptsUI.open {
		return
	}
	game := gameOptsUI.game
	if game.ContentKey == "" {
		libraryDecorateGame(&game)
		gameOptsUI.game.ContentKey = game.ContentKey
	}
	next := !game.Hidden
	setLibraryGameHidden(game.ContentKey, next)
	gameOptsUI.game.Hidden = next
	refreshLibraryView()
	if next && !libraryShowHidden() {
		closeGameOptions()
		ShowToast("Hidden "+game.Label()+" — Game options → Show hidden brings it back", ToastKindInfo)
		return
	}
	if next {
		ShowToast("Hidden "+game.Label(), ToastKindInfo)
	} else {
		ShowToast(game.Label()+" is visible again", ToastKindSuccess)
	}
}

// toggleGameFinished flips the finished mark for the options sheet's game.
func toggleGameFinished() {
	if !gameOptsUI.open {
		return
	}
	game := gameOptsUI.game
	if game.ContentKey == "" {
		libraryDecorateGame(&game)
		gameOptsUI.game.ContentKey = game.ContentKey
	}
	next := !libraryGameFinished(game.ContentKey)
	setLibraryGameFinished(game.ContentKey, next)
	if next {
		ShowToast("Finished", ToastKindSuccess)
	} else {
		ShowToast("Not finished", ToastKindInfo)
	}
}

// consoleHiddenChange applies one console visibility choice for the options
// sheet, closing the sheet when the console disappears from under it.
func consoleHiddenChange(system string, hidden bool) {
	system = libraryCleanConsoleName(system)
	if system == "" || libraryConsoleHidden(system) == hidden {
		return
	}
	setLibraryConsoleHidden(system, hidden)
	refreshLibraryView()
	if hidden && !libraryShowHidden() {
		closeGameOptions()
		ShowToast("Hidden "+system+" — Game options → Show hidden brings it back", ToastKindInfo)
		return
	}
	if hidden {
		ShowToast("Hidden "+system, ToastKindInfo)
	} else {
		ShowToast(system+" is visible again", ToastKindSuccess)
	}
}

// toggleConsoleHidden hides or shows every game of the options sheet's console.
func toggleConsoleHidden() {
	if !gameOptsUI.open {
		return
	}
	system := libraryCleanConsoleName(gameOptsUI.game.System)
	consoleHiddenChange(system, !libraryConsoleHidden(system))
}

// applyGameDisplayTitle commits the keyboard's title for the options sheet's
// game. An empty field, or the file-derived title itself, clears the override;
// the ROM on disk is never renamed.
func applyGameDisplayTitle(text string) {
	if !gameOptsUI.open {
		return
	}
	game := gameOptsUI.game
	if game.ContentKey == "" {
		libraryDecorateGame(&game)
	}
	title := libraryCleanDisplayTitle(text)
	if strings.EqualFold(title, strings.TrimSpace(game.Title)) {
		title = ""
	}
	setLibraryGameDisplayTitle(game.ContentKey, title)
	game.DisplayTitle = title
	gameOptsUI.game.DisplayTitle = title
	refreshLibraryView()
	if title == "" {
		ShowToast("Display title reset for "+game.Title, ToastKindInfo)
		return
	}
	ShowToast("Display title set to "+title, ToastKindSuccess)
}

// filterHiddenLibrarySystems drops hidden games (and consoles left empty) when
// the user has not asked to see them. The Continue row is a view over the same
// games, so it is filtered too.
// libraryHiddenFilteredSystems is the hidden-aware view filter used by the
// library and its search. With no query it hides hidden games and consoles
// (unless showHidden is set); with a query it keeps them so a search can find
// and unhide them.
func libraryHiddenFilteredSystems(systems []librarySystem, query string, showHidden bool) []librarySystem {
	if showHidden {
		return systems
	}
	if strings.TrimSpace(query) == "" {
		return filterHiddenLibrarySystems(systems, false)
	}
	out := make([]librarySystem, len(systems))
	copy(out, systems)
	return out
}

// libraryGameHiddenTag reports whether a game is hidden on its own or lives in
// a hidden console, so search results can mark it "(hidden)".
func libraryGameHiddenTag(game libraryGame) bool {
	if game.Hidden {
		return true
	}
	return libraryConsoleHidden(game.System)
}

// libraryUnhideSearchGame restores a game found through search: the game
// itself if it was hidden, otherwise its console. It reports whether anything
// was restored.
func libraryUnhideSearchGame(game libraryGame) (string, bool) {
	if game.Hidden && strings.TrimSpace(game.ContentKey) != "" {
		setLibraryGameHidden(game.ContentKey, false)
		title := strings.TrimSpace(game.Label())
		if title == "" {
			title = game.Title
		}
		return title + " is visible again", true
	}
	if libraryConsoleHidden(game.System) {
		setLibraryConsoleHidden(game.System, false)
		return strings.TrimSpace(game.System) + " is visible again", true
	}
	return "", false
}

func filterHiddenLibrarySystems(systems []librarySystem, showHidden bool) []librarySystem {
	if showHidden {
		return systems
	}
	out := make([]librarySystem, 0, len(systems))
	for _, system := range systems {
		if len(system.Games) == 0 {
			continue
		}
		if libraryConsoleHidden(system.Name) {
			continue
		}
		games := make([]libraryGame, 0, len(system.Games))
		for _, game := range system.Games {
			if !game.Hidden {
				games = append(games, game)
			}
		}
		if len(games) == 0 {
			continue
		}
		out = append(out, librarySystem{Name: system.Name, Games: games, WithArt: countCoveredGames(games)})
	}
	return out
}
