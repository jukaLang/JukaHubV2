package main

// home_continue_refresh_test.go — a game exit drops the Continue card's
// cached save-state preview and ignores an older lookup still in flight.

import (
	"testing"
	"time"
)

func TestHomeContinueGameExitedForgetsPreview(t *testing.T) {
	path := "/tmp/jukahub-continue-refresh-test.gba"
	oldValid, oldDirty := homeContinueCache.valid, homeContinueCache.dirty.Load()
	oldNext := homeDashShots.next
	homeDashShots.mu.Lock()
	oldShot, hadShot := homeDashShots.m[path]
	homeDashShots.next++
	seq := homeDashShots.next
	homeDashShots.m[path] = homeDashShot{file: "old-state.png", busy: true, seq: seq}
	homeDashShots.mu.Unlock()
	homeContinueCache.valid = true
	homeContinueCache.dirty.Store(false)
	defer func() {
		homeDashShots.mu.Lock()
		if hadShot {
			homeDashShots.m[path] = oldShot
		} else {
			delete(homeDashShots.m, path)
		}
		homeDashShots.next = oldNext
		homeDashShots.mu.Unlock()
		homeContinueCache.valid = oldValid
		homeContinueCache.dirty.Store(oldDirty)
	}()

	homeContinueGameExited(path)

	if !homeContinueCache.dirty.Load() {
		t.Fatal("a game exit did not ask the Continue card to rebuild")
	}
	homeDashShots.mu.Lock()
	_, cached := homeDashShots.m[path]
	homeDashShots.mu.Unlock()
	if cached {
		t.Fatal("the old save-state picture stayed in the cache")
	}

	// The old worker finishing after the exit must not put its stale picture
	// back into the cache.
	homeDashShotLook(path, time.Unix(1_800_000_000, 0), seq)
	homeDashShots.mu.Lock()
	_, resurrected := homeDashShots.m[path]
	homeDashShots.mu.Unlock()
	if resurrected {
		t.Fatal("an in-flight lookup from before the exit overwrote the cleared cache")
	}
}
