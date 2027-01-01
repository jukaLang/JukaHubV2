package main

// game_shared_sync.go — when shared game metadata syncs with Supabase.
//
// A game's description (game_descriptions.go) and this device's rating and
// review (game_reviews.go) are shared with every Jukahub user. Syncing them is
// not tied to one screen: a game's shared copy is read and any unsent local
// edit is pushed when the game starts (gmetaNoteLaunch), when its page opens
// or is refreshed, while the page stays open (gmetaSharedSyncTick), and when
// the connection comes back (gamestats_supabase.go, netmon.go). Offline edits
// and ratings keep their dirty marks until one of those passes succeeds.

import (
	"strings"
	"sync"
	"testing"
	"time"
)

// gameSharedSyncEvery bounds the background refresh while a game page stays
// open, so another user's description or rating shows up without reopening it.
const gameSharedSyncEvery = 15 * time.Second

// sharedWriteQueue serialises shared-metadata writes per game key and keeps
// only the newest waiting value, so rapid edits reach Supabase in order and
// the last one wins.
type sharedWriteQueue[T any] struct {
	mu      sync.Mutex
	latest  map[string]T
	running map[string]bool
	send    func(key string, job T) bool
	done    func(key string, job T, ok bool)
}

// submit queues job as the newest write for key, starting the worker when
// none is running for it.
func (q *sharedWriteQueue[T]) submit(key string, job T) {
	if key == "" {
		return
	}
	q.mu.Lock()
	if q.latest == nil {
		q.latest = map[string]T{}
	}
	if q.running == nil {
		q.running = map[string]bool{}
	}
	q.latest[key] = job
	if !q.running[key] {
		q.running[key] = true
		go q.drain(key)
	}
	q.mu.Unlock()
}

// drain sends the newest waiting job until none is left for key.
func (q *sharedWriteQueue[T]) drain(key string) {
	for {
		q.mu.Lock()
		job, ok := q.latest[key]
		if !ok {
			delete(q.running, key)
			q.mu.Unlock()
			return
		}
		delete(q.latest, key)
		q.mu.Unlock()
		ok = q.send(key, job)
		if q.done != nil {
			q.done(key, job, ok)
		}
	}
}

// gameSharedSyncOnStart runs when a game starts (gmetaNoteLaunch): it reads
// the shared description and rating, pushes any local edit or rating that has
// not reached Supabase, and prefetches the shared rating for the page.
func gameSharedSyncOnStart(game libraryGame) {
	if testing.Testing() || strings.TrimSpace(game.System) == "" || strings.TrimSpace(game.Title) == "" {
		return
	}
	gameDescriptionsSync(game)
	gameReviewsSyncFor(game)
	if !(gmetaUI.open && gameReviewKey(gmetaUI.game) == gameReviewKey(game)) {
		gameReviewsPrefetch(game)
	}
}

// gameSharedSyncPending pushes the local description and rating edits still
// waiting for Supabase. It runs when a connection is made (connect worker and
// network monitor), so offline edits share without waiting for another edit.
func gameSharedSyncPending() {
	if testing.Testing() {
		return
	}
	for _, rec := range gmetaPendingShared() {
		game := libraryGame{System: rec.System, Title: rec.Title}
		if rec.DescriptionDirty {
			gameDescriptionSubmit(game, rec.Description, rec.DescriptionAt)
		}
		if rec.ReviewDirty {
			gameReviewSubmit(game, gameReviewUserID(), rec.Rating, rec.Review)
		}
	}
}

// gmetaSharedSyncTick refreshes the open game page's shared description and
// rating every gameSharedSyncEvery seconds, so another user's edit appears
// while the page stays up. It also retries pending local edits on a slower
// cadence even with no page open, so a failed request recovers by itself.
// Called from gmetaTick on the main thread.
var gameSharedPendingAt time.Time

func gmetaSharedSyncTick() {
	if testing.Testing() || !IsOnline() {
		return
	}
	now := time.Now()
	if gameSharedPendingAt.IsZero() || now.Sub(gameSharedPendingAt) >= 30*time.Second {
		gameSharedPendingAt = now
		go gameSharedSyncPending()
	}
	if !gmetaUI.open {
		return
	}
	if !gmetaUI.sharedSyncAt.IsZero() && now.Sub(gmetaUI.sharedSyncAt) < gameSharedSyncEvery {
		return
	}
	gmetaUI.sharedSyncAt = now
	game := gmetaUI.game
	gameDescriptionsSync(game)
	gameReviewsRetryPending(game)
	gameReviewsRefresh()
}
