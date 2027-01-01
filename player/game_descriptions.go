package main

// game_descriptions.go — shared game descriptions across Jukahub users,
// stored in Supabase.
//
// Every user may edit a game's description. The edit is saved locally in
// gmetaRecord.Description (with its timestamp in DescriptionAt) and marked
// DescriptionDirty until Supabase has the same text. A dirty local edit is
// pushed when the user edits, when a game starts, when its page opens or is
// refreshed, while the page stays open, and when the connection returns, so
// an edit made offline still reaches everyone.
//
// When a game's shared copy is read, a device with no unsent local edit
// adopts it; a device with an unsent edit pushes its own text instead. The
// shared copy is therefore authoritative between edits, and any user's edit
// replaces the previous one for everybody, whatever their clocks say.
//
// The row lives in the existing game_stats table (game_stats.sql), whose
// description column and anonymous read/insert/update policies are already
// there: its game key is "description:" + the game_reviews game key (console
// and folded title), so every device agrees on the row and no SQL change is
// needed.

import (
	"context"
	"net/url"
	"strings"
	"testing"
	"time"
)

const gameDescriptionGamePrefix = "description:"

// gameDescriptionRow is the part of a shared description row Supabase returns.
type gameDescriptionRow struct {
	Description string `json:"description"`
	UpdatedAt   string `json:"updated_at"`
}

// gameDescriptionRowKey is the game_stats.game value that holds game's shared
// description.
func gameDescriptionRowKey(game libraryGame) string {
	key := gameReviewKey(game)
	if key == "" {
		return ""
	}
	return gameDescriptionGamePrefix + key
}

// gameDescriptionFetch reads the shared description of key. found is false
// when no one has shared one yet.
func gameDescriptionFetch(ctx context.Context, key string) (gameDescriptionRow, bool, error) {
	q := url.QueryEscape(gameDescriptionGamePrefix + key)
	var rows []gameDescriptionRow
	if err := gameReviewsRequest(ctx, "GET",
		"/rest/v1/game_stats?game=eq."+q+"&select=description,updated_at&limit=1", nil, &rows); err != nil {
		return gameDescriptionRow{}, false, err
	}
	if len(rows) == 0 {
		return gameDescriptionRow{}, false, nil
	}
	rows[0].Description = gmetaCutText(rows[0].Description)
	return rows[0], true, nil
}

// gameDescriptionStamp is the timestamp a local description edit is stored
// with.
func gameDescriptionStamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// gameDescriptionWrite is one queued shared description save.
type gameDescriptionWrite struct {
	game        libraryGame
	description string
	at          string
}

// gameDescriptionWrites serialises saves per game key and keeps only the
// newest waiting text, so rapid edits reach Supabase in order and the last
// one wins.
var gameDescriptionWrites = sharedWriteQueue[gameDescriptionWrite]{
	send: gameDescriptionSend,
	done: gameDescriptionWriteDone,
}

// gameDescriptionSubmit queues the game's description for Supabase.
func gameDescriptionSubmit(game libraryGame, description, at string) {
	if gameDescriptionRowKey(game) == "" {
		return
	}
	if strings.TrimSpace(at) == "" {
		at = gameDescriptionStamp()
	}
	gameDescriptionWrites.submit(gameDescriptionRowKey(game), gameDescriptionWrite{
		game:        game,
		description: gmetaCutText(description),
		at:          at,
	})
}

// gameDescriptionSend saves one queued description in Supabase (upsert on the
// game key). The shared copy is kept even when cleared, so clearing it
// reaches every device that has the older text.
func gameDescriptionSend(_ string, job gameDescriptionWrite) bool {
	if testing.Testing() {
		return true
	}
	row := map[string]any{
		"game":        gameDescriptionRowKey(job.game),
		"description": job.description,
		"updated_at":  job.at,
	}
	ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
	defer cancel()
	if err := gameReviewsRequest(ctx, "POST", "/rest/v1/game_stats", row, nil); err != nil {
		logWarn("gamestats", "description save failed: %v", err)
		return false
	}
	return true
}

// gameDescriptionWriteDone clears the dirty mark once the shared copy holds
// the text that was sent. An edit made while the request was in flight keeps
// its mark and the newer queued save sends it.
func gameDescriptionWriteDone(key string, job gameDescriptionWrite, ok bool) {
	if !ok {
		return
	}
	tbxPost(func() {
		local, found := gmetaGet(job.game.System, job.game.Title)
		if !found {
			return
		}
		if local.Description == job.description && (local.DescriptionDirty || local.DescriptionAt != job.at) {
			local = gmetaUpdate(job.game.System, job.game.Title, func(r *gmetaRecord) {
				if r.Description == job.description {
					r.DescriptionAt = job.at
					r.DescriptionDirty = false
				}
			})
		}
		gameDescriptionUpdateOpenPage(key, local)
	})
}

// gameDescriptionUpdateOpenPage shows a merged record on the open game page
// when it is the same game. The update is posted, so callers on a worker or
// the companion server never touch the page's state off the main thread.
func gameDescriptionUpdateOpenPage(key string, rec gmetaRecord) {
	tbxPost(func() {
		if gmetaUI.open && gameReviewKey(gmetaUI.game) == key {
			gmetaUI.rec = rec
		}
	})
}

// gameDescriptionsSync reads the shared description of game on a worker and
// merges it with the local record on the main thread.
func gameDescriptionsSync(game libraryGame) {
	key := gameReviewKey(game)
	if testing.Testing() || key == "" || !IsOnline() {
		return
	}
	base, _ := gmetaGet(game.System, game.Title)
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
		defer cancel()
		row, found, err := gameDescriptionFetch(ctx, key)
		if err != nil {
			logWarn("gamestats", "description fetch %s failed: %v", key, err)
			return
		}
		tbxPost(func() {
			gameDescriptionsMerge(game, key, row, found, base)
		})
	}()
}

// gameDescriptionsMerge applies a fetched shared description on the main
// thread: an unsent local edit is pushed, otherwise the shared copy wins so
// any user's edit reaches this device. With no shared copy yet, a local
// description written before sharing is pushed. base is the local record when
// the fetch began; if the description moved meanwhile (an edit or its save
// finished), this answer is stale and the next sync compares afresh.
func gameDescriptionsMerge(game libraryGame, key string, row gameDescriptionRow, found bool, base gmetaRecord) {
	local, _ := gmetaGet(game.System, game.Title)
	if local.DescriptionDirty {
		gameDescriptionSubmit(game, local.Description, local.DescriptionAt)
		return
	}
	if local.Description != base.Description || local.DescriptionAt != base.DescriptionAt || local.DescriptionDirty != base.DescriptionDirty {
		return
	}
	if found {
		if local.Description != row.Description || local.DescriptionAt != row.UpdatedAt {
			stored := gmetaUpdate(game.System, game.Title, func(r *gmetaRecord) {
				r.Description = row.Description
				r.DescriptionAt = row.UpdatedAt
				r.DescriptionDirty = false
			})
			gameDescriptionUpdateOpenPage(key, stored)
		}
		return
	}
	if strings.TrimSpace(local.Description) == "" {
		return
	}
	at := local.DescriptionAt
	if strings.TrimSpace(at) == "" {
		at = gameDescriptionStamp()
	}
	stored := gmetaUpdate(game.System, game.Title, func(r *gmetaRecord) {
		r.DescriptionAt = at
		r.DescriptionDirty = true
	})
	gameDescriptionUpdateOpenPage(key, stored)
	gameDescriptionSubmit(game, stored.Description, stored.DescriptionAt)
}

// gameDescriptionsRefresh reads the shared description of the open game page
// on a worker and merges it with the local copy on the main thread.
func gameDescriptionsRefresh() {
	if !gmetaUI.open || !IsOnline() {
		return
	}
	gameDescriptionsSync(gmetaUI.game)
}

func init() {
	gamePageRegisterOpened(func(game libraryGame) {
		if IsOnline() {
			gameDescriptionsSync(game)
		}
	})
}
