package main

import (
	"os"
	"path/filepath"
	"testing"
)

func qsFavoritesTestReset(t *testing.T, path string) {
	t.Helper()
	prevPath := qsFavoritesPathOverride
	qsFavoritesStore.mu.Lock()
	prevLoaded, prevItems := qsFavoritesStore.loaded, qsFavoritesStore.items
	qsFavoritesStore.loaded, qsFavoritesStore.items = false, nil
	qsFavoritesStore.mu.Unlock()
	qsFavoritesPathOverride = path
	t.Cleanup(func() {
		qsFavoritesPathOverride = prevPath
		qsFavoritesStore.mu.Lock()
		qsFavoritesStore.loaded, qsFavoritesStore.items = prevLoaded, prevItems
		qsFavoritesStore.mu.Unlock()
	})
}

func TestQuickSettingsFavoritesStore(t *testing.T) {
	dir := t.TempDir()
	qsFavoritesTestReset(t, filepath.Join(dir, "qs-favorites.json"))

	if added, full := qsFavoriteAdd("wifi"); !added || full {
		t.Fatalf("add wifi: added=%v full=%v", added, full)
	}
	if added, full := qsFavoriteAdd("wifi"); added || full {
		t.Fatalf("duplicate add: added=%v full=%v", added, full)
	}
	if !qsIsFavorite("WIFI") {
		t.Fatal("favorite not found (case)")
	}
	if got := qsFavorites(); len(got) != 1 || got[0] != "wifi" {
		t.Fatalf("favorites = %v", got)
	}

	// Fill to the limit.
	for _, id := range []string{"bluetooth", "airplane", "vpn", "volume", "brightness"} {
		if added, full := qsFavoriteAdd(id); !added || full {
			t.Fatalf("add %s: added=%v full=%v", id, added, full)
		}
	}
	if added, full := qsFavoriteAdd("quiet"); !full || added {
		t.Fatalf("over limit: added=%v full=%v", added, full)
	}
	if qsFavoritesCount() != qsFavoritesMax {
		t.Fatalf("count = %d", qsFavoritesCount())
	}

	// Remove and re-add.
	if !qsFavoriteRemove("vpn") {
		t.Fatal("remove failed")
	}
	if qsIsFavorite("vpn") {
		t.Fatal("still favorite after remove")
	}
	if added, full := qsFavoriteAdd("quiet"); !added || full {
		t.Fatalf("add after remove: added=%v full=%v", added, full)
	}

	// Move.
	if !qsFavoriteMove("quiet", -1) {
		t.Fatal("move failed")
	}
	got := qsFavorites()
	_ = got
	// Persist/reload.
	qsFavoritesStore.mu.Lock()
	qsFavoritesStore.loaded, qsFavoritesStore.items = false, nil
	qsFavoritesStore.mu.Unlock()
	if len(qsFavorites()) != qsFavoritesMax {
		t.Fatalf("reloaded count = %d", qsFavoritesCount())
	}

	qsFavoritesClear()
	if qsFavoritesCount() != 0 {
		t.Fatal("clear failed")
	}

	_ = os.Remove(filepath.Join(dir, "qs-favorites.json"))
}
