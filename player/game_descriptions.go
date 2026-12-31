package main

// game_descriptions.go — shared game descriptions across Jukahub users,
// stored in Supabase.
//
// Every user may edit a game's description. The edit is saved locally in
// gmetaRecord.Description (with its timestamp in DescriptionAt) and sent to
// Supabase. When a game page opens online the shared copy is read: whichever
// of the local and shared copies is newer wins, and a newer local copy (an
// edit made offline, or an older description written before sharing) is sent
// up. So a description another person edited shows up on this device too.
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

// gameDescriptionTime parses a local or Supabase RFC3339 timestamp; the zero
// time stands for none or an unreadable one.
func gameDescriptionTime(stamp string) time.Time {
	stamp = strings.TrimSpace(stamp)
	if stamp == "" {
		return time.Time{}
	}
	if t, err := time.Parse(time.RFC3339, stamp); err == nil {
		return t
	}
	if t, err := time.Parse(time.RFC3339Nano, stamp); err == nil {
		return t
	}
	return time.Time{}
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

// gameDescriptionSubmit saves the shared description in Supabase (upsert on
// the game key). The shared copy is kept even when cleared, so clearing it
// reaches every device that has the older text.
func gameDescriptionSubmit(game libraryGame, description, at string) {
	rowKey := gameDescriptionRowKey(game)
	if rowKey == "" {
		return
	}
	if strings.TrimSpace(at) == "" {
		at = time.Now().UTC().Format(time.RFC3339)
	}
	row := map[string]any{
		"game":        rowKey,
		"description": gmetaCutText(description),
		"updated_at":  at,
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
		defer cancel()
		if err := gameReviewsRequest(ctx, "POST", "/rest/v1/game_stats", row, nil); err != nil {
			logWarn("gamestats", "description save failed: %v", err)
		}
	}()
}

// gameDescriptionStamp is the timestamp a local description edit is stored
// with.
func gameDescriptionStamp() string {
	return time.Now().UTC().Format(time.RFC3339)
}

// gameDescriptionsRefresh reads the shared description of the open game page
// on a worker and merges it with the local copy on the main thread.
func gameDescriptionsRefresh() {
	if !gmetaUI.open || !IsOnline() {
		return
	}
	game := gmetaUI.game
	if game.System == html5LibrarySystem {
		return
	}
	key := gameReviewKey(game)
	if key == "" {
		return
	}
	gen := gmetaUI.gen
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), gameReviewRequestTimeout)
		defer cancel()
		row, found, err := gameDescriptionFetch(ctx, key)
		if err != nil {
			logWarn("gamestats", "description fetch %s failed: %v", key, err)
			return
		}
		tbxPost(func() {
			if !gmetaUI.open || gmetaUI.gen != gen || gameReviewKey(gmetaUI.game) != key {
				return
			}
			local := gmetaUI.rec
			localAt := gameDescriptionTime(local.DescriptionAt)
			remoteAt := gameDescriptionTime(row.UpdatedAt)
			if found && (local.DescriptionAt == "" || remoteAt.After(localAt)) {
				if local.Description != row.Description || local.DescriptionAt != row.UpdatedAt {
					stored := gmetaUpdate(game.System, game.Title, func(r *gmetaRecord) {
						r.Description = row.Description
						r.DescriptionAt = row.UpdatedAt
					})
					gmetaUI.rec = stored
				}
				return
			}
			if !found {
				if strings.TrimSpace(local.Description) == "" {
					return
				}
				if local.DescriptionAt == "" {
					stamp := gameDescriptionStamp()
					stored := gmetaUpdate(game.System, game.Title, func(r *gmetaRecord) {
						r.DescriptionAt = stamp
					})
					gmetaUI.rec = stored
					local = stored
				}
				gameDescriptionSubmit(game, local.Description, local.DescriptionAt)
				return
			}
			if localAt.After(remoteAt) && local.Description != row.Description {
				gameDescriptionSubmit(game, local.Description, local.DescriptionAt)
			}
		})
	}()
}

func init() {
	gamePageRegisterOpened(func(game libraryGame) {
		if game.System != html5LibrarySystem && IsOnline() {
			gameDescriptionsRefresh()
		}
	})
}
