package main

// raach_game.go — a game's RetroAchievements, with the player's progress, on
// its JukaHub page (backlog LIB-12).
//
// The page already had one line from the completion cache ("12 of 50
// achievements · 24%"): gmeta_ui.go's gmetaRAProgress. This adds the list
// behind it. The More sheet gains an "Achievements" row whose second line says
// how many were earned, and it opens a card that names every achievement, its
// points and description, whether it was earned (and in hardcore) and in the
// game's own display order, scrolled with the d-pad and clickable.
//
// Where the list comes from: API_GetGameInfoAndUserProgress.php, one game per
// request, cached beside the completion cache in
// retroachievements-games.json (one entry per game, at most raGameCacheMax,
// 24 hours old before a refresh). The card opens from the cache, so it works
// offline and on a card with no network at all; a failed refresh leaves what
// was cached and says so in one warning. The Web API key is not touched here:
// it already lives in the device-bound secret store (secretstore.go), which
// secretstore_test.go checks.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// raGameCacheVersion is the schema version of retroachievements-games.json.
	raGameCacheVersion = 1
	// raGameCacheTTL is how old a game's list may be before the card refreshes
	// it; a failure keeps the older copy.
	raGameCacheTTL = 24 * time.Hour
	// raGameCacheMax bounds how many games' lists are kept.
	raGameCacheMax = 40
	// raGameListMax bounds one game's list as stored and drawn.
	raGameListMax = 500
)

// raGameAchievement is one achievement as the API states it, with the user's
// dates when earned. The API writes Type in lowercase ("type"); Go matches the
// key case-insensitively, so a capitalised Type in an older answer lands too.
type raGameAchievement struct {
	ID           int    `json:"ID"`
	Title        string `json:"Title"`
	Description  string `json:"Description"`
	Points       int    `json:"Points"`
	BadgeName    string `json:"BadgeName"`
	DisplayOrder int    `json:"DisplayOrder"`
	Kind         string `json:"type"`
	Earned       string `json:"DateEarned"`
	Hardcore     string `json:"DateEarnedHardcore"`
}

// raGameAchievements is one game's list and the player's progress in it.
// Awarded is counted from the per-achievement dates rather than trusted from
// the summary: the list shown is the progress shown.
type raGameAchievements struct {
	GameID       int                 `json:"gameId"`
	Title        string              `json:"title"`
	ConsoleName  string              `json:"consoleName"`
	Completion   string              `json:"completion"`
	Achievements []raGameAchievement `json:"achievements"`
	FetchedAt    int64               `json:"fetchedAt"`
}

// raAwarded is how many of the listed achievements the user has earned.
func (g raGameAchievements) awarded() int {
	n := 0
	for _, a := range g.Achievements {
		if a.Earned != "" {
			n++
		}
	}
	return n
}

// raAwardedHardcore is how many were earned in hardcore.
func (g raGameAchievements) awardedHardcore() int {
	n := 0
	for _, a := range g.Achievements {
		if a.Hardcore != "" {
			n++
		}
	}
	return n
}

// raGameInfoResponse is the parts of the API answer the list needs.
type raGameInfoResponse struct {
	ID                       int             `json:"ID"`
	Title                    string          `json:"Title"`
	ConsoleName              string          `json:"ConsoleName"`
	NumAchievements          int             `json:"NumAchievements"`
	NumAwardedToUser         int             `json:"NumAwardedToUser"`
	NumAwardedToUserHardcore int             `json:"NumAwardedToUserHardcore"`
	UserCompletion           string          `json:"UserCompletion"`
	Achievements             json.RawMessage `json:"Achievements"`
}

// raGameAchievementList reads the Achievements member in either shape the API
// has used: an object keyed by id (the documented one) or a plain array (the
// inconsistency RAWeb issue 484 reports).
func raGameAchievementList(raw json.RawMessage) ([]raGameAchievement, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return nil, nil
	}
	var list []raGameAchievement
	if json.Unmarshal(trimmed, &list) == nil {
		return list, nil
	}
	var byID map[string]raGameAchievement
	if err := json.Unmarshal(trimmed, &byID); err != nil {
		return nil, errors.New("achievements list is neither an object nor an array")
	}
	// JSON objects have no order and Go's map walk is deliberately random.
	// The API keys these by id, so walk the keys in order: a hand-edited
	// duplicate id then keeps its first (the real) entry in raGameCleanList
	// instead of whichever copy the map happened to visit last.
	keys := make([]string, 0, len(byID))
	for key := range byID {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	list = make([]raGameAchievement, 0, len(byID))
	for _, key := range keys {
		list = append(list, byID[key])
	}
	return list, nil
}

// raGameCleanList validates one list: ids and titles present, no duplicates,
// sane points, display order (the game's own) and a bound. It is the only
// route into raGameAchievements, so a cache edited on the card gets the same
// checks as an API answer.
func raGameCleanList(list []raGameAchievement) ([]raGameAchievement, error) {
	seen := make(map[int]bool, len(list))
	clean := make([]raGameAchievement, 0, len(list))
	for _, a := range list {
		if a.ID <= 0 {
			continue
		}
		a.Title = strings.TrimSpace(a.Title)
		if a.Title == "" || seen[a.ID] {
			continue
		}
		seen[a.ID] = true
		a.Description = strings.TrimSpace(a.Description)
		a.Kind = strings.TrimSpace(a.Kind)
		a.Earned = strings.TrimSpace(a.Earned)
		a.Hardcore = strings.TrimSpace(a.Hardcore)
		if a.Points < 0 {
			a.Points = 0
		}
		if a.Points > 10000 {
			a.Points = 10000
		}
		clean = append(clean, a)
	}
	if len(clean) == 0 {
		return nil, errors.New("the game lists no achievements")
	}
	sort.SliceStable(clean, func(i, j int) bool {
		if clean[i].DisplayOrder != clean[j].DisplayOrder {
			return clean[i].DisplayOrder < clean[j].DisplayOrder
		}
		return clean[i].ID < clean[j].ID
	})
	if len(clean) > raGameListMax {
		clean = clean[:raGameListMax]
	}
	return clean, nil
}

// raParseGameInfo turns one API answer into the card's data. gameID is the id
// that was asked for, used when the answer leaves ID out.
func raParseGameInfo(data []byte, gameID int, now time.Time) (raGameAchievements, error) {
	var resp raGameInfoResponse
	if err := json.Unmarshal(data, &resp); err != nil {
		return raGameAchievements{}, fmt.Errorf("retroachievements game answer unreadable: %w", err)
	}
	list, err := raGameAchievementList(resp.Achievements)
	if err != nil {
		return raGameAchievements{}, err
	}
	clean, err := raGameCleanList(list)
	if err != nil {
		return raGameAchievements{}, err
	}
	id := resp.ID
	if id <= 0 {
		id = gameID
	}
	return raGameAchievements{
		GameID:       id,
		Title:        strings.TrimSpace(resp.Title),
		ConsoleName:  strings.TrimSpace(resp.ConsoleName),
		Completion:   strings.TrimSpace(resp.UserCompletion),
		Achievements: clean,
		FetchedAt:    now.Unix(),
	}, nil
}

// raGameFetch asks the API for one game's list and progress.
func raGameFetch(ctx context.Context, client *http.Client, creds raCredentials, gameID int, now time.Time) (raGameAchievements, error) {
	if gameID <= 0 {
		return raGameAchievements{}, errors.New("no RetroAchievements game id")
	}
	q := url.Values{}
	q.Set("g", strconv.Itoa(gameID))
	var raw json.RawMessage
	if err := raAPIGet(ctx, client, "API_GetGameInfoAndUserProgress.php", creds, q, &raw); err != nil {
		return raGameAchievements{}, err
	}
	return raParseGameInfo(raw, gameID, now)
}

// ── Cache ────────────────────────────────────────────────────────────────

// raGameCachePathOverride points the cache at a test's own file.
var raGameCachePathOverride string

// raGameCachePath is retroachievements-games.json beside the completion cache.
func raGameCachePath() string {
	if raGameCachePathOverride != "" {
		return raGameCachePathOverride
	}
	dir := filepath.Dir(raCachePath())
	if dir == "." || dir == "" {
		return "retroachievements-games.json"
	}
	return filepath.Join(dir, "retroachievements-games.json")
}

// raGameCacheRead loads every cached list; an unreadable or older file is an
// empty cache, never an error the player sees.
func raGameCacheRead() map[int]raGameAchievements {
	games := map[int]raGameAchievements{}
	data, err := os.ReadFile(raGameCachePath())
	if err != nil {
		return games
	}
	var file struct {
		Version int                           `json:"version"`
		Games   map[string]raGameAchievements `json:"games"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		logDebug("achievements", "game achievements cache unreadable: %v", err)
		return games
	}
	if file.Version != raGameCacheVersion {
		return games
	}
	for key, info := range file.Games {
		id, err := strconv.Atoi(key)
		if err != nil || id <= 0 {
			continue
		}
		clean, err := raGameCleanList(info.Achievements)
		if err != nil {
			continue
		}
		info.GameID, info.Achievements = id, clean
		games[id] = info
	}
	return games
}

// raGameCachePut stores one game's list, keeping the newest raGameCacheMax.
func raGameCachePut(info raGameAchievements) {
	if info.GameID <= 0 || len(info.Achievements) == 0 {
		return
	}
	games := raGameCacheRead()
	games[info.GameID] = info
	if len(games) > raGameCacheMax {
		ids := make([]int, 0, len(games))
		for id := range games {
			ids = append(ids, id)
		}
		sort.Slice(ids, func(i, j int) bool {
			return games[ids[i]].FetchedAt > games[ids[j]].FetchedAt
		})
		for _, id := range ids[raGameCacheMax:] {
			delete(games, id)
		}
	}
	file := struct {
		Version int                           `json:"version"`
		Games   map[string]raGameAchievements `json:"games"`
	}{Version: raGameCacheVersion, Games: make(map[string]raGameAchievements, len(games))}
	for id, g := range games {
		file.Games[strconv.Itoa(id)] = g
	}
	data, err := json.MarshalIndent(file, "", "  ")
	if err != nil {
		return
	}
	data = append(data, '\n')
	if err := raWriteFileAtomic(raGameCachePath(), data, 0o600); err != nil {
		logDebug("achievements", "game achievements cache write failed: %v", err)
	}
}

// raGameCached returns the stored list for a game, fresh or not: the card
// shows the last known list while a refresh runs.
func raGameCached(gameID int) (raGameAchievements, bool) {
	info, ok := raGameCacheRead()[gameID]
	return info, ok
}

// raGameFresh reports whether a stored list is young enough to skip a fetch.
func raGameFresh(info raGameAchievements, now time.Time) bool {
	return info.FetchedAt > 0 && now.Sub(time.Unix(info.FetchedAt, 0)) < raGameCacheTTL
}

// ── Which game, and what the page says ───────────────────────────────────

// raGameProgressFor finds the completion-cache entry the page's own line uses:
// the game is matched by loose title, then its RetroAchievements id is the one
// the list is fetched by. Main thread.
func raGameProgressFor(game libraryGame) (raGameProgress, bool) {
	if !raSettingsReady() {
		return raGameProgress{}, false
	}
	raEnsureCacheLoaded()
	raState.mu.Lock()
	progress := append([]raGameProgress(nil), raState.cache.Progress...)
	raState.mu.Unlock()
	want := gmetaLooseTitle(game.Title)
	for _, p := range progress {
		if p.GameID > 0 && p.MaxPossible > 0 && gmetaLooseTitle(p.Title) == want {
			return p, true
		}
	}
	return raGameProgress{}, false
}

// raGameProgressLine is "12 of 50 achievements · 24%". Pure.
func raGameProgressLine(info raGameAchievements) string {
	total := len(info.Achievements)
	if total == 0 {
		return ""
	}
	awarded := info.awarded()
	return strconv.Itoa(awarded) + " of " + strconv.Itoa(total) + " achievements · " +
		strconv.Itoa(raAwardPercent(awarded, total)) + "%"
}

// raGameEarnedText is the achievement's own state line. Pure.
func raGameEarnedText(a raGameAchievement) string {
	if a.Hardcore != "" {
		return "Hardcore " + a.Hardcore
	}
	if a.Earned != "" {
		return "Earned " + a.Earned
	}
	return "Not earned"
}

// raGameMoreRow is the More sheet's row for the page's game. Called when the
// sheet opens, so it reads the completion cache and never the network.
func raGameMoreRow(game libraryGame) (string, string, bool) {
	p, ok := raGameProgressFor(game)
	if !ok {
		return "", "", false
	}
	detail := pluralizeCount(p.MaxPossible, "achievement", "achievements") +
		" · " + strconv.Itoa(p.NumAwarded) + " earned"
	return "Achievements", detail, true
}

// ── The card ─────────────────────────────────────────────────────────────

// raGameUI is the card's state. Main thread only; the fetch posts back with
// tbxPost, as every overlay does.
var raGameUI struct {
	open    bool
	loading bool
	err     string
	game    libraryGame
	info    raGameAchievements
	have    bool
	cursor  int
	first   int
	gen     int
	hits    []gameLibRowHit
	card    sdl.Rect
}

// raGameOpen is the More row's A (the sheet played the sound).
func raGameOpen(game libraryGame) {
	p, ok := raGameProgressFor(game)
	if !ok {
		ShowToast("RetroAchievements has no progress for this game yet", ToastKindInfo)
		return
	}
	ui := &raGameUI
	ui.gen++
	ui.open, ui.game = true, game
	ui.cursor, ui.first, ui.err, ui.loading = 0, 0, "", false
	ui.info, ui.have = raGameAchievements{}, false
	if cached, ok := raGameCached(p.GameID); ok {
		ui.info, ui.have = cached, true
	}
	if !ui.have || !raGameFresh(ui.info, time.Now()) {
		ui.loading = true
		go raGameLoad(ui.gen, p.GameID)
	}
}

// raGameLoad fetches one game's list and hands it back to the main thread.
func raGameLoad(gen, gameID int) {
	creds := raEffectiveCredentials()
	var info raGameAchievements
	var err error
	if !creds.complete() {
		err = errRAAuth
	} else {
		ctx, cancel := context.WithTimeout(context.Background(), raFetchTimeout)
		defer cancel()
		info, err = raGameFetch(ctx, raHTTPClient, creds, gameID, time.Now())
	}
	tbxPost(func() {
		ui := &raGameUI
		if !ui.open || ui.gen != gen {
			return
		}
		ui.loading = false
		if err != nil {
			ui.err = raFriendlyError(err)
			logRA("game %d achievements: %v", gameID, err)
			return
		}
		ui.info, ui.have, ui.err = info, true, ""
		raGameCachePut(info)
	})
}

// raGameKey is the card's keyboard input.
func raGameKey(e *sdl.KeyboardEvent) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	raGameAction(tbxKeyAction(e))
	return true
}

// raGamePad is the card's controller input.
func raGamePad(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	raGameAction(tbxPadAction(e))
	return true
}

// raGameAction is the card's cursor and closing.
func raGameAction(act tbxAction) {
	ui := &raGameUI
	n := len(ui.info.Achievements)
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
	case tbxActPageUp:
		if ui.cursor > 0 {
			ui.cursor = max(0, ui.cursor-5)
			PlayNavSound()
		}
	case tbxActPageDown:
		if ui.cursor < n-1 {
			ui.cursor = min(n-1, ui.cursor+5)
			PlayNavSound()
		}
	case tbxActHome:
		ui.cursor = 0
		PlayNavSound()
	case tbxActEnd:
		if n > 0 {
			ui.cursor = n - 1
			PlayNavSound()
		}
	case tbxActBack:
		ui.open = false
		PlayBackSound()
	}
}

// raGameMouse selects a row; a click outside the card closes it.
func raGameMouse(mx, my int32) bool {
	ui := &raGameUI
	for _, hit := range ui.hits {
		if pointInRect(mx, my, hit.rect) {
			ui.cursor = hit.index
			PlayNavSound()
			return true
		}
	}
	if ui.card.W == 0 || !pointInRect(mx, my, ui.card) {
		ui.open = false
		PlayBackSound()
	}
	return true
}

// raGameRender draws the card: the list, the player's progress and its state.
func raGameRender(renderer *sdl.Renderer, config *Config) {
	ui := &raGameUI
	if renderer == nil {
		return
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	header := UIPanelHeader("Achievements", ui.game.Label(), "trophy")
	bandH := UIPanelHeaderBand(config, header, 10)
	rowH := fonts.bodyH + fonts.tinyH + 22
	n := len(ui.info.Achievements)
	if n == 0 {
		n = 1
	}
	footerH := fonts.smallH + 20
	cardW := min(int32(680), screenWidth-64)
	maxH := screenHeight - 48
	cardH := min(bandH+int32(n)*rowH+footerH+8, maxH)
	card := sdl.Rect{X: (screenWidth - cardW) / 2, Y: (screenHeight - cardH) / 2, W: cardW, H: cardH}
	ui.card = card
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, card.X, card.Y, card.W)
	UIPageHeaderDraw(renderer, config, overlayHeaderOnCard(header, card))

	listY := card.Y + bandH
	visible := int((card.Y + card.H - footerH - 8 - listY) / rowH)
	if visible < 1 {
		visible = 1
	}
	ui.hits = ui.hits[:0]
	if n == 0 || !ui.have {
		msg := "Reading achievements…"
		if !ui.loading {
			msg = "Could not read this game's achievements"
		}
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, msg, card.W-2*OverlayPadX),
			ColorTextTertiary(), card.X+OverlayPadX, listY+10)
	} else {
		if ui.cursor < ui.first {
			ui.first = ui.cursor
		}
		if ui.cursor >= ui.first+visible {
			ui.first = ui.cursor - visible + 1
		}
		if ui.first > n-visible {
			ui.first = max(0, n-visible)
		}
		for i := ui.first; i < n && i < ui.first+visible; i++ {
			a := ui.info.Achievements[i]
			rect := sdl.Rect{X: card.X + OverlayPadX, Y: listY + int32(i-ui.first)*rowH,
				W: card.W - 2*OverlayPadX, H: rowH - 6}
			UIListRow(renderer, rect, glassRowRadius, i == ui.cursor, false)
			textX := rect.X + 16
			if a.Earned != "" {
				fillCircle(renderer, rect.X+15, rect.Y+rect.H/2, 4, glassAccent())
				textX += 12
			}
			points := "+" + strconv.Itoa(a.Points)
			pw, _ := measureText(fonts.tiny, points)
			textW := rect.X + rect.W - 14 - pw - 10 - textX
			top := rect.Y + (rect.H-fonts.bodyH-fonts.tinyH-2)/2
			titleInk := ColorTextPrimary()
			if a.Earned == "" {
				titleInk = ColorTextSecondary()
			}
			renderText(renderer, config, fonts.body, ellipsize(fonts.body, a.Title, textW), titleInk, textX, top)
			detail := raGameEarnedText(a)
			if a.Description != "" {
				detail += " · " + a.Description
			}
			renderText(renderer, config, fonts.tiny, ellipsize(fonts.tiny, detail, textW),
				ColorTextTertiary(), textX, top+fonts.bodyH+2)
			renderText(renderer, config, fonts.tiny, points, ColorTextSecondary(),
				rect.X+rect.W-14-pw, top+fonts.bodyH+2)
			ui.hits = append(ui.hits, gameLibRowHit{index: i, rect: rect})
		}
	}

	left := raGameProgressLine(ui.info)
	// Hardcore unlocks are a separate count RetroAchievements keeps; say how
	// many of the earned ones were under that ruleset.
	if hard := ui.info.awardedHardcore(); hard > 0 {
		left += " · " + strconv.Itoa(hard) + " hardcore"
	}
	if ui.loading {
		left = strings.TrimSpace(left + " · updating…")
	}
	if ui.err != "" {
		left = strings.TrimSpace(left + " · " + ui.err)
	}
	if left == "" {
		left = "No achievements cached yet"
	}
	hint := hintLine(FooterHint{"B", "Back"})
	_, hw := measureText(fonts.small, hint)
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, left, card.W-2*OverlayPadX-hw-16),
		ColorTextSecondary(), card.X+OverlayPadX, card.Y+card.H-footerH+4)
	renderText(renderer, config, fonts.small, hint, ColorTextTertiary(),
		card.X+card.W-OverlayPadX-hw, card.Y+card.H-footerH+4)
}

func init() {
	gamePageRegisterExtra(gamePageExtra{ID: "ra-achievements", Order: 22, Icon: "trophy",
		Row: raGameMoreRow, Open: raGameOpen})
	gamePageRegisterOverlay(gamePageOverlay{
		ID:     "ra-achievements",
		IsOpen: func() bool { return raGameUI.open },
		Key:    raGameKey,
		Pad:    raGamePad,
		Mouse:  raGameMouse,
		Render: raGameRender,
		Close:  func() { raGameUI.open = false },
	})
	gamePageRegisterClosed(func() {
		raGameUI.open = false
		raGameUI.gen++
	})
}
