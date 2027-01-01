package main

// game_reviews.go — shared game reviews and star ratings across Jukahub
// users, stored in Supabase (game_reviews table, game_stats.sql).
//
// Each game has one review row per user: the stars (1–5) and an optional
// review text. The device makes an anonymous id once (data/game-reviews/
// user_id) and sends it as user_id, so the same device updates its own row
// instead of adding another rating. The page's rating is the average of every
// user's stars (the game_rating_summary view), shown beside the user's own
// stars and in the Reviews & ratings sheet from the More menu.
//
// The local record (gmetaRecord.Rating and .Review) stays the source for this
// device's own review. A change is marked ReviewDirty and queued for Supabase;
// offline or failed saves keep the mark and are retried on game start, page
// open, while the page is open and when the connection returns
// (game_shared_sync.go).

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// gameReviewsListLimit bounds how many written reviews one game sends.
	gameReviewsListLimit = 30
	// gameReviewRequestTimeout bounds one Supabase request.
	gameReviewRequestTimeout = 12 * time.Second
)

// gameReviewSummary is one row of game_rating_summary: the average stars and
// how many users gave stars or wrote a review.
type gameReviewSummary struct {
	AvgRating   float64 `json:"avg_rating"`
	RatingCount int     `json:"rating_count"`
	ReviewCount int     `json:"review_count"`
}

// gameReview is one user's row of game_reviews. Rating is null when the user
// wrote text but gave no stars.
type gameReview struct {
	UserID    string `json:"user_id,omitempty"`
	Rating    *int   `json:"rating"`
	Review    string `json:"review"`
	UpdatedAt string `json:"updated_at,omitempty"`
}

// ── The anonymous user id ───────────────────────────────────────────────────

var (
	gameReviewIDMu     sync.Mutex
	gameReviewIDCached string
	// gameReviewIDPath is a variable so tests point it at a temporary file.
	gameReviewIDPath = func() string {
		dir, err := P().DataDir()
		if err != nil || strings.TrimSpace(dir) == "" {
			return ""
		}
		return filepath.Join(dir, "game-reviews", "user_id")
	}
)

// gameReviewIDValid accepts the hex ids this file makes.
func gameReviewIDValid(id string) bool {
	if len(id) < 8 || len(id) > 64 {
		return false
	}
	for i := 0; i < len(id); i++ {
		c := id[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' || c == '-') {
			return false
		}
	}
	return true
}

// gameReviewUserID returns this device's anonymous review id, making and
// saving one on first use. "" when there is no data folder or no random
// source.
func gameReviewUserID() string {
	gameReviewIDMu.Lock()
	defer gameReviewIDMu.Unlock()
	if gameReviewIDCached != "" {
		return gameReviewIDCached
	}
	path := gameReviewIDPath()
	if strings.TrimSpace(path) == "" {
		return ""
	}
	if data, err := os.ReadFile(path); err == nil {
		if id := strings.TrimSpace(string(data)); gameReviewIDValid(id) {
			gameReviewIDCached = id
			return id
		}
	}
	var raw [16]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return ""
	}
	id := hex.EncodeToString(raw[:])
	if err := AtomicWrite(path, []byte(id+"\n"), 0o600); err != nil {
		logWarn("gamestats", "cannot save the review user id: %v", err)
		return ""
	}
	gameReviewIDCached = id
	return id
}

// ── Supabase requests ───────────────────────────────────────────────────────

// gameReviewKey is the game's shared key: the same console and folded title
// the local metadata uses, so every device agrees on the row.
func gameReviewKey(game libraryGame) string {
	return gmetaKey(game.System, game.Title)
}

// gameReviewsRequest sends one Supabase REST request and decodes the answer
// into out when it is not nil.
func gameReviewsRequest(ctx context.Context, method, path string, body any, out any) error {
	var reader io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		reader = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, gameStatsSupabaseBase+path, reader)
	if err != nil {
		return err
	}
	gameStatsSupabaseHeaders(req)
	if method == "POST" {
		req.Header.Set("Prefer", "resolution=merge-duplicates,return=minimal")
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode >= 400 {
		return fmt.Errorf("%s %s: status %d: %s", method, path, resp.StatusCode, strings.TrimSpace(string(data)))
	}
	gameStatsSupabaseEnabled.Store(true)
	if out != nil && len(bytes.TrimSpace(data)) > 0 {
		if err := json.Unmarshal(data, out); err != nil {
			return err
		}
	}
	return nil
}

// gameReviewsSnapshot is what one fetch returns for a game.
type gameReviewsSnapshot struct {
	Summary gameReviewSummary
	Reviews []gameReview
}

// gameReviewsFetch reads the average stars and the written reviews of key.
func gameReviewsFetch(ctx context.Context, key string) (gameReviewsSnapshot, error) {
	var snap gameReviewsSnapshot
	if strings.TrimSpace(key) == "" {
		return snap, errors.New("no game key")
	}
	q := url.QueryEscape(key)
	var sums []gameReviewSummary
	if err := gameReviewsRequest(ctx, "GET",
		"/rest/v1/game_rating_summary?game_key=eq."+q+"&select=avg_rating,rating_count,review_count", nil, &sums); err != nil {
		return snap, err
	}
	if len(sums) > 0 {
		snap.Summary = sums[0]
		if snap.Summary.AvgRating < 0 {
			snap.Summary.AvgRating = 0
		}
		if snap.Summary.AvgRating > 5 {
			snap.Summary.AvgRating = 5
		}
	}
	var rows []gameReview
	if err := gameReviewsRequest(ctx, "GET",
		"/rest/v1/game_reviews?game_key=eq."+q+"&review=neq.&select=rating,review,updated_at&order=updated_at.desc&limit="+
			strconv.Itoa(gameReviewsListLimit), nil, &rows); err != nil {
		return snap, err
	}
	clean := rows[:0]
	for _, r := range rows {
		r.Review = strings.TrimSpace(r.Review)
		if r.Review == "" {
			continue
		}
		if r.Rating != nil && (*r.Rating < 1 || *r.Rating > 5) {
			r.Rating = nil
		}
		clean = append(clean, r)
	}
	snap.Reviews = clean
	return snap, nil
}

// gameReviewWrite is one queued save or delete of this device's shared review.
type gameReviewWrite struct {
	game   libraryGame
	userID string
	rating int
	review string
}

// gameReviewWrites serialises this device's review writes per game and keeps
// only the newest waiting value, so fast rating presses reach Supabase in
// order and the last one wins.
var gameReviewWrites = sharedWriteQueue[gameReviewWrite]{
	send: gameReviewSend,
	done: gameReviewWriteDone,
}

// gameReviewSubmit queues this device's stars and review text for Supabase.
// Both empty deletes the row, so clearing them takes the review off Jukahub.
func gameReviewSubmit(game libraryGame, userID string, rating int, review string) {
	if userID == "" {
		return
	}
	key := gameReviewKey(game)
	if key == "" {
		return
	}
	review = gmetaCutText(review)
	if rating < 0 {
		rating = 0
	}
	if rating > 5 {
		rating = 5
	}
	gameReviewWrites.submit(key, gameReviewWrite{
		game:   game,
		userID: userID,
		rating: rating,
		review: review,
	})
}

// gameReviewSend writes one queued review to Supabase: a delete when both
// stars and text are empty, otherwise an upsert on (game_key, user_id).
func gameReviewSend(key string, job gameReviewWrite) bool {
	if testing.Testing() {
		return true
	}
	ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
	defer cancel()
	if job.rating == 0 && job.review == "" {
		path := "/rest/v1/game_reviews?game_key=eq." + url.QueryEscape(key) + "&user_id=eq." + url.QueryEscape(job.userID)
		if err := gameReviewsRequest(ctx, "DELETE", path, nil, nil); err != nil {
			logWarn("gamestats", "review delete failed: %v", err)
			return false
		}
		return true
	}
	row := map[string]any{
		"game_key":   key,
		"user_id":    job.userID,
		"system":     job.game.System,
		"game":       job.game.Label(),
		"review":     job.review,
		"updated_at": time.Now().UTC().Format(time.RFC3339),
	}
	if job.rating > 0 {
		row["rating"] = job.rating
	} else {
		row["rating"] = nil
	}
	if err := gameReviewsRequest(ctx, "POST", "/rest/v1/game_reviews", row, nil); err != nil {
		logWarn("gamestats", "review save failed: %v", err)
		return false
	}
	return true
}

// gameReviewWriteDone clears the dirty mark when the local rating and review
// still match what was sent, updates the open page and reads the new average.
// A newer rating made while the request was in flight stays dirty for the
// next queued save.
func gameReviewWriteDone(key string, job gameReviewWrite, ok bool) {
	if !ok {
		return
	}
	tbxPost(func() {
		local, found := gmetaGet(job.game.System, job.game.Title)
		if !found {
			return
		}
		if local.Rating == job.rating && local.Review == job.review && local.ReviewDirty {
			local = gmetaUpdate(job.game.System, job.game.Title, func(r *gmetaRecord) {
				if r.Rating == job.rating && r.Review == job.review {
					r.ReviewDirty = false
				}
			})
		}
		gameReviewsUpdateOpenPage(key, local)
		gameReviewsSubmitted(key)
	})
}

// gameReviewsUpdateOpenPage shows a merged record on the open game page when
// it is the same game. The update is posted, so callers on a worker or the
// companion server never touch the page's state off the main thread.
func gameReviewsUpdateOpenPage(key string, rec gmetaRecord) {
	tbxPost(func() {
		if gmetaUI.open && gameReviewKey(gmetaUI.game) == key {
			gmetaUI.rec = rec
		}
	})
}

// gameReviewsSubmitted runs on the main thread once a review write succeeded:
// the open page for that game reads its average and list again.
func gameReviewsSubmitted(key string) {
	tbxPost(func() {
		ui := &gameReviewsUI
		if ui.key == key && (gmetaUI.open || ui.open) {
			gameReviewsRefresh()
		}
	})
}

// ── The page's and sheet's state ────────────────────────────────────────────

// gameReviewsUI holds what the open game page and its Reviews & ratings sheet
// show. Main thread only.
var gameReviewsUI struct {
	open    bool
	gen     int
	game    libraryGame
	key     string
	loading bool
	loaded  bool
	// refreshAgain asks for another fetch when the one in flight finishes, so
	// a rating submitted mid-load still updates the average on screen.
	refreshAgain bool
	err          string
	summary      gameReviewSummary
	reviews      []gameReview
	first        int
	visible      int
	card         sdl.Rect
	wrap         tbxWrapCache
}

// gameReviewsCache holds the last shared snapshot fetched for recent games, so
// a prefetch at game start makes the rating show at once when the page opens.
const gameReviewsCacheMax = 24

var gameReviewsCache struct {
	mu        sync.Mutex
	snapshots map[string]gameReviewsSnapshot
}

func gameReviewsCachePut(key string, snap gameReviewsSnapshot) {
	if key == "" {
		return
	}
	gameReviewsCache.mu.Lock()
	if gameReviewsCache.snapshots == nil {
		gameReviewsCache.snapshots = map[string]gameReviewsSnapshot{}
	}
	if _, exists := gameReviewsCache.snapshots[key]; !exists && len(gameReviewsCache.snapshots) >= gameReviewsCacheMax {
		for old := range gameReviewsCache.snapshots {
			delete(gameReviewsCache.snapshots, old)
			break
		}
	}
	out := snap
	out.Reviews = append([]gameReview(nil), snap.Reviews...)
	gameReviewsCache.snapshots[key] = out
	gameReviewsCache.mu.Unlock()
}

func gameReviewsCacheGet(key string) (gameReviewsSnapshot, bool) {
	gameReviewsCache.mu.Lock()
	defer gameReviewsCache.mu.Unlock()
	snap, ok := gameReviewsCache.snapshots[key]
	if !ok {
		return gameReviewsSnapshot{}, false
	}
	snap.Reviews = append([]gameReview(nil), snap.Reviews...)
	return snap, true
}

// gameReviewsSync sends the game's local stars and review text as this
// device's shared review, marking them dirty first so a failed request (or
// one made offline) is retried by the next sync pass.
func gameReviewsSync(game libraryGame, rec gmetaRecord) {
	if gameReviewKey(game) == "" {
		return
	}
	if !rec.ReviewDirty {
		rec = gmetaUpdate(game.System, game.Title, func(r *gmetaRecord) {
			r.ReviewDirty = true
		})
		gameReviewsUpdateOpenPage(gameReviewKey(game), rec)
	}
	if !IsOnline() {
		return
	}
	gameReviewSubmit(game, gameReviewUserID(), rec.Rating, rec.Review)
}

// gameReviewsSyncFor pushes this device's local rating and review when there
// is one to share, or when a clear still has to delete the shared row. Called
// on game start, page open and refresh. Offline it still marks a legacy
// rating as pending so the connection pass sends it.
func gameReviewsSyncFor(game libraryGame) {
	rec, ok := gmetaGet(game.System, game.Title)
	if !ok {
		return
	}
	if !rec.ReviewDirty && rec.Rating == 0 && strings.TrimSpace(rec.Review) == "" {
		return
	}
	gameReviewsSync(game, rec)
}

// gameReviewsRetryPending pushes a local rating or review that is still
// waiting for Supabase, without resending one already shared.
func gameReviewsRetryPending(game libraryGame) {
	if !IsOnline() {
		return
	}
	rec, ok := gmetaGet(game.System, game.Title)
	if !ok || !rec.ReviewDirty {
		return
	}
	gameReviewSubmit(game, gameReviewUserID(), rec.Rating, rec.Review)
}

// gameReviewsPrefetch reads a game's shared rating and reviews ahead of its
// page opening (on game start), so the rating shows at once when it does; the
// page still refreshes in the background.
func gameReviewsPrefetch(game libraryGame) {
	if testing.Testing() || !IsOnline() {
		return
	}
	key := gameReviewKey(game)
	if key == "" {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
		defer cancel()
		snap, err := gameReviewsFetch(ctx, key)
		if err != nil {
			logWarn("gamestats", "reviews fetch %s failed: %v", key, err)
			return
		}
		gameReviewsCachePut(key, snap)
		tbxPost(func() {
			ui := &gameReviewsUI
			if ui.key == key && (gmetaUI.open || ui.open) && !ui.loading {
				ui.loaded = true
				ui.err = ""
				ui.summary = snap.Summary
				ui.reviews = snap.Reviews
			}
		})
	}()
}

// gameReviewsOnPageOpen resets the sheet's data for a newly opened game page
// and starts reading the shared reviews when online.
func gameReviewsOnPageOpen(game libraryGame) {
	ui := &gameReviewsUI
	ui.open = false
	ui.gen = gmetaUI.gen
	ui.game = game
	ui.key = gameReviewKey(game)
	ui.loading = false
	ui.loaded = false
	ui.refreshAgain = false
	ui.err = ""
	ui.summary = gameReviewSummary{}
	ui.reviews = nil
	ui.first, ui.visible = 0, 0
	if snap, ok := gameReviewsCacheGet(ui.key); ok {
		ui.summary = snap.Summary
		ui.reviews = snap.Reviews
		ui.loaded = true
	}
	gameReviewsSyncFor(game)
	if IsOnline() {
		gameReviewsRefresh()
		return
	}
	ui.err = "Offline — Jukahub reviews load when you are connected"
}

// gameReviewsRefresh reads the game's average and reviews on a worker and
// posts them back to the main thread.
func gameReviewsRefresh() {
	ui := &gameReviewsUI
	if testing.Testing() || ui.key == "" {
		return
	}
	if ui.loading {
		ui.refreshAgain = true
		return
	}
	key, gen := ui.key, ui.gen
	ui.loading = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
		defer cancel()
		snap, err := gameReviewsFetch(ctx, key)
		if err == nil {
			gameReviewsCachePut(key, snap)
		}
		tbxPost(func() {
			ui := &gameReviewsUI
			if ui.gen != gen || ui.key != key {
				return
			}
			ui.loading = false
			ui.loaded = true
			if err != nil {
				ui.err = "Jukahub reviews could not load — check the connection"
				logWarn("gamestats", "reviews fetch %s failed: %v", key, err)
			} else {
				ui.err = ""
				ui.summary = snap.Summary
				ui.reviews = snap.Reviews
			}
			if ui.refreshAgain {
				ui.refreshAgain = false
				gameReviewsRefresh()
			}
		})
	}()
}

func gameReviewsPlural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// gameReviewsAverageText is the average as a sentence, "4.2 ★ average from 17 Jukahub users".
func gameReviewsAverageText(s gameReviewSummary) string {
	if s.RatingCount == 0 {
		return "No ratings yet"
	}
	return fmt.Sprintf("%.1f ★ average from %d %s", s.AvgRating, s.RatingCount,
		gameReviewsPlural(s.RatingCount, "Jukahub user", "Jukahub users"))
}

// gameReviewsDrawAverage draws the shared average under the page's own stars
// and returns the height it used (0 when there is nothing to say yet).
func gameReviewsDrawAverage(renderer *sdl.Renderer, config *Config, fonts tbxFonts, x, y, w int32) int32 {
	ui := &gameReviewsUI
	if !gmetaUI.open || !ui.loaded || ui.key != gameReviewKey(gmetaUI.game) {
		return 0
	}
	var text string
	ink := ColorTextSecondary()
	switch {
	case ui.summary.RatingCount > 0:
		text = "Jukahub rating: " + gameReviewsAverageText(ui.summary)
		if ui.summary.ReviewCount > 0 {
			text += " · " + strconv.Itoa(ui.summary.ReviewCount) + " " +
				gameReviewsPlural(ui.summary.ReviewCount, "review", "reviews")
		}
	case ui.err != "":
		return 0
	default:
		text = "No Jukahub ratings yet — press M, then Reviews & ratings to rate it"
		ink = ColorTextTertiary()
	}
	renderText(renderer, config, fonts.tiny, ellipsize(fonts.tiny, text, w), ink, x, y)
	return fonts.tinyH + 8
}

// gameReviewsMoreRow is the More sheet's row.
func gameReviewsMoreRow(game libraryGame) (string, string, bool) {
	detail := "Rate this game and read Jukahub reviews"
	ui := &gameReviewsUI
	if ui.key == gameReviewKey(game) {
		switch {
		case ui.loading && !ui.loaded:
			detail = "Loading Jukahub ratings…"
		case ui.loaded:
			detail = gameReviewsAverageText(ui.summary)
			if ui.summary.RatingCount > 0 && ui.summary.ReviewCount > 0 {
				detail += " · " + strconv.Itoa(ui.summary.ReviewCount) + " " +
					gameReviewsPlural(ui.summary.ReviewCount, "review", "reviews")
			}
		case ui.err != "":
			detail = ui.err
		}
	}
	return "Reviews & ratings", detail, true
}

// gameReviewsOpen opens the Reviews & ratings sheet from the More row.
func gameReviewsOpen(game libraryGame) {
	ui := &gameReviewsUI
	if ui.key != gameReviewKey(game) {
		// No page hook saw this game (should not happen): start fresh.
		ui.gen = gmetaUI.gen
		ui.game = game
		ui.key = gameReviewKey(game)
		ui.loading = false
		ui.loaded = false
		ui.refreshAgain = false
		ui.err = ""
		ui.summary = gameReviewSummary{}
		ui.reviews = nil
		if snap, ok := gameReviewsCacheGet(ui.key); ok {
			ui.summary = snap.Summary
			ui.reviews = snap.Reviews
			ui.loaded = true
		}
	}
	ui.open = true
	ui.first = 0
	if IsOnline() {
		gameReviewsSyncFor(game)
		if (!ui.loaded && !ui.loading) || (ui.err != "" && !ui.loading) {
			gameReviewsRefresh()
		}
	} else if !ui.loaded {
		ui.err = "Offline — Jukahub reviews load when you are connected"
	}
}

// gameReviewsEditReview opens the keyboard for this device's review text and
// saves it locally and to Jukahub.
func gameReviewsEditReview() {
	if !gmetaUI.open {
		return
	}
	g := gmetaUI.game
	gen := gmetaUI.gen
	PlayActivateSound()
	tbxOpenPrompt("Review", "What do you think of this game?", gmetaUI.rec.Review, func(text string) {
		text = gmetaCutText(text)
		stored := gmetaUpdate(g.System, g.Title, func(r *gmetaRecord) {
			r.Review = text
			r.ReviewDirty = true
		})
		if gmetaUI.open && gmetaUI.gen == gen {
			gmetaUI.rec = stored
		}
		gameReviewsSync(g, stored)
		if text == "" {
			ShowToast("Review cleared", ToastKindInfo)
			return
		}
		if IsOnline() {
			ShowToast("Review saved · shared on Jukahub", ToastKindSuccess)
			return
		}
		ShowToast("Review saved · will share when online", ToastKindInfo)
	})
}

// ── The sheet's input ───────────────────────────────────────────────────────

func gameReviewsKey(e *sdl.KeyboardEvent) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	gameReviewsAction(tbxKeyAction(e))
	return true
}

func gameReviewsPad(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	gameReviewsAction(tbxPadAction(e))
	return true
}

func gameReviewsMaxFirst() int {
	ui := &gameReviewsUI
	return max(0, len(ui.reviews)-max(1, ui.visible))
}

func gameReviewsAction(act tbxAction) {
	ui := &gameReviewsUI
	switch act {
	case tbxActBack:
		ui.open = false
		PlayBackSound()
	case tbxActUp:
		if ui.first > 0 {
			ui.first--
			PlayNavSound()
		}
	case tbxActDown:
		if ui.first < gameReviewsMaxFirst() {
			ui.first++
			PlayNavSound()
		}
	case tbxActPageUp, tbxActHome:
		if ui.first != 0 {
			ui.first = 0
			PlayNavSound()
		}
	case tbxActPageDown, tbxActEnd:
		if last := gameReviewsMaxFirst(); ui.first != last {
			ui.first = last
			PlayNavSound()
		}
	case tbxActConfirm:
		gmetaCycleRating()
	case tbxActY:
		gameReviewsEditReview()
	}
}

func gameReviewsMouse(mx, my int32) bool {
	ui := &gameReviewsUI
	if ui.card.W == 0 || !pointInRect(mx, my, ui.card) {
		ui.open = false
		PlayBackSound()
	}
	return true
}

// ── Drawing ─────────────────────────────────────────────────────────────────

// gameReviewsDrawStars draws five stars with the first `filled` lit.
func gameReviewsDrawStars(renderer *sdl.Renderer, x, cy, r int32, avg float64) int32 {
	for i := 1; i <= 5; i++ {
		ink := glassA(55)
		if avg >= float64(i)-0.5 {
			ink = glassAccent()
		}
		fillStar(renderer, x+r, cy, r, ink)
		x += 2*r + 4
	}
	return x
}

func gameReviewsRender(renderer *sdl.Renderer, config *Config) {
	ui := &gameReviewsUI
	if renderer == nil {
		return
	}
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	header := UIPanelHeader("Reviews & ratings", ui.game.Label(), "star")
	headerH := UIPanelHeaderBand(config, header, 10)
	footerH := fonts.smallH + 20
	cardW := min(int32(680), screenWidth-64)
	cardH := min(int32(560), screenHeight-48)
	card := sdl.Rect{X: (screenWidth - cardW) / 2, Y: (screenHeight - cardH) / 2, W: cardW, H: cardH}
	ui.card = card
	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, card)
	drawOverlayCardAccent(renderer, card.X, card.Y, card.W)
	UIPageHeaderDraw(renderer, config, overlayHeaderOnCard(header, card))

	x := card.X + OverlayPadX
	w := card.W - 2*OverlayPadX
	y := card.Y + headerH + 10
	bottom := card.Y + card.H - footerH - 6

	// The shared average of every user's stars.
	s := ui.summary
	if s.RatingCount > 0 {
		cy := y + fonts.smallH/2
		const starR = int32(9)
		end := gameReviewsDrawStars(renderer, x, cy, starR, s.AvgRating)
		label := fmt.Sprintf("%.1f average · %d %s", s.AvgRating, s.RatingCount,
			gameReviewsPlural(s.RatingCount, "Jukahub user", "Jukahub users"))
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, label, x+w-(end-x)-10),
			ColorTextPrimary(), end+6, y)
		y += fonts.smallH + 8
	} else {
		msg := hintSentence("No Jukahub ratings yet — press %s to give this game stars", "A", "Rate")
		if ui.loading {
			msg = "Loading Jukahub ratings…"
		} else if ui.err != "" {
			msg = ui.err
		}
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, msg, w), ColorTextTertiary(), x, y)
		y += fonts.smallH + 8
	}

	// This device's own stars and review.
	rec := gmetaUI.rec
	yourStars := "Your rating: none · A gives stars"
	if rec.Rating > 0 {
		yourStars = "Your rating: " + strings.Repeat("★", rec.Rating) +
			strings.Repeat("☆", 5-rec.Rating) + " · A changes it"
	}
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, yourStars, w), ColorTextSecondary(), x, y)
	y += fonts.smallH + 6
	if yours := strings.TrimSpace(rec.Review); yours != "" {
		lines := ui.wrap.get(fonts.small, "Your review: "+yours, w)
		for i := 0; i < 3 && i < len(lines); i++ {
			line := lines[i]
			if i == 2 && len(lines) > 3 {
				line = ellipsize(fonts.small, line+" …", w)
			}
			renderText(renderer, config, fonts.small, line, ColorTextSecondary(), x, y)
			y += fonts.smallH + 2
		}
		y += 4
	} else {
		renderText(renderer, config, fonts.tiny, "No review from you yet — Y writes one", ColorTextTertiary(), x, y)
		y += fonts.tinyH + 8
	}

	// Other users' written reviews, newest first.
	renderText(renderer, config, fonts.tiny, "JUKAHUB REVIEWS", ColorTextTertiary(), x, y)
	y += fonts.tinyH + 6
	rowH := fonts.tinyH + 6 + 3*(fonts.smallH+2) + 8
	avail := bottom - y
	visible := int(avail / rowH)
	if visible < 1 {
		visible = 1
	}
	ui.visible = visible
	if ui.first > gameReviewsMaxFirst() {
		ui.first = gameReviewsMaxFirst()
	}
	if ui.first < 0 {
		ui.first = 0
	}
	switch {
	case len(ui.reviews) == 0 && ui.loading:
		renderText(renderer, config, fonts.small, "Loading reviews…", ColorTextTertiary(), x, y)
	case len(ui.reviews) == 0 && ui.err != "":
		renderText(renderer, config, fonts.small, ellipsize(fonts.small, ui.err, w), ColorTextTertiary(), x, y)
	case len(ui.reviews) == 0:
		renderText(renderer, config, fonts.small,
			ellipsize(fonts.small, "No written reviews yet — press Y to write the first one", w),
			ColorTextTertiary(), x, y)
	default:
		now := time.Now()
		for i := 0; i < visible && ui.first+i < len(ui.reviews); i++ {
			rv := ui.reviews[ui.first+i]
			rect := sdl.Rect{X: x, Y: y + int32(i)*rowH, W: w, H: rowH - 6}
			UIListRow(renderer, rect, glassRowRadius, false, false)
			tx := rect.X + 12
			top := rect.Y + 8
			if rv.Rating != nil && *rv.Rating > 0 {
				cy := top + fonts.tinyH/2
				for st := 1; st <= 5; st++ {
					ink := glassA(50)
					if st <= *rv.Rating {
						ink = glassAccent()
					}
					fillStar(renderer, tx+5, cy, 5, ink)
					tx += 15
				}
				tx += 6
			} else {
				renderText(renderer, config, fonts.tiny, "Review only", ColorTextTertiary(), tx, top)
				tw, _ := measureText(fonts.tiny, "Review only")
				tx += tw + 10
			}
			if when := gameReviewWhen(rv.UpdatedAt, now); when != "" {
				ww, _ := measureText(fonts.tiny, when)
				renderText(renderer, config, fonts.tiny, when, ColorTextTertiary(), rect.X+rect.W-12-ww, top)
			}
			ty := top + fonts.tinyH + 4
			lines := ui.wrap.get(fonts.small, rv.Review, rect.W-24)
			for li := 0; li < 3 && li < len(lines); li++ {
				line := lines[li]
				if li == 2 && len(lines) > 3 {
					line = ellipsize(fonts.small, line+" …", rect.W-24)
				}
				renderText(renderer, config, fonts.small, line, ColorTextSecondary(), rect.X+12, ty)
				ty += fonts.smallH + 2
			}
		}
	}

	hint := hintLine(FooterHint{"A", "Rate"}, FooterHint{"Y", "Write review"},
		FooterHint{"Up/Down", "Scroll"}, FooterHint{"B", "Back"})
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, hint, w), ColorTextSecondary(),
		x, card.Y+card.H-footerH+4)
}

// gameReviewWhen formats a Supabase timestamp for a review row.
func gameReviewWhen(stamp string, now time.Time) string {
	t, err := time.Parse(time.RFC3339, strings.TrimSpace(stamp))
	if err != nil {
		return ""
	}
	return gmetaWhen(t, now)
}

func init() {
	gamePageRegisterExtra(gamePageExtra{
		ID:    "reviews",
		Order: 26,
		Icon:  "star",
		Row:   gameReviewsMoreRow,
		Open:  gameReviewsOpen,
	})
	gamePageRegisterOverlay(gamePageOverlay{
		ID:     "reviews",
		IsOpen: func() bool { return gameReviewsUI.open },
		Key:    gameReviewsKey,
		Pad:    gameReviewsPad,
		Mouse:  gameReviewsMouse,
		Render: gameReviewsRender,
		Close:  func() { gameReviewsUI.open = false },
	})
	gamePageRegisterOpened(gameReviewsOnPageOpen)
	gamePageRegisterClosed(func() {
		gameReviewsUI.open = false
		gameReviewsUI.gen++
	})
}
