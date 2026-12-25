package main

// qs_favorites.go — pinned Quick Settings rows.
//
// A small, ordered list of Quick Settings row ids the player wants at the top
// of the panel for one-press access. At most qsFavoritesMax rows are kept, and
// duplicates are refused, the way Play next keeps its queue (play_next.go).

import (
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
)

const (
	qsFavoritesMax        = 6
	qsFavoritesFileName   = "quick-settings-favorites.json"
	qsFavoritesFileFormat = 1
)

type qsFavoriteEntry struct {
	ID string `json:"id"`
}

type qsFavoritesFile struct {
	Version int                `json:"version"`
	Items   []qsFavoriteEntry `json:"items"`
}

// qsFavoritesPathOverride lets tests keep the favorites file in a temp folder.
var qsFavoritesPathOverride string

func qsFavoritesFilePath() string {
	if strings.TrimSpace(qsFavoritesPathOverride) != "" {
		return qsFavoritesPathOverride
	}
	return filepath.Join(bkupDataDir(), qsFavoritesFileName)
}

var qsFavoritesStore struct {
	mu     sync.Mutex
	loaded bool
	items  []string
}

func qsFavoritesCleanID(id string) string {
	return strings.TrimSpace(strings.ToLower(id))
}

func qsFavoritesLoadLocked() {
	if qsFavoritesStore.loaded {
		return
	}
	qsFavoritesStore.loaded = true
	var f qsFavoritesFile
	if _, err := readJSONWithBackup(qsFavoritesFilePath(), &f); err != nil {
		return
	}
	seen := map[string]bool{}
	for _, raw := range f.Items {
		id := qsFavoritesCleanID(raw.ID)
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		qsFavoritesStore.items = append(qsFavoritesStore.items, id)
		if len(qsFavoritesStore.items) >= qsFavoritesMax {
			break
		}
	}
}

func qsFavoritesSaveLocked() {
	f := qsFavoritesFile{Version: qsFavoritesFileFormat}
	for _, id := range qsFavoritesStore.items {
		f.Items = append(f.Items, qsFavoriteEntry{ID: id})
	}
	data, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		logWarn("qsfavorites", "could not encode favorites: %v", err)
		return
	}
	if err := AtomicWrite(qsFavoritesFilePath(), append(data, '\n'), 0o644); err != nil {
		logWarn("qsfavorites", "could not save favorites: %v", err)
	}
}

// qsFavorites returns a copy of the pinned row ids, in pin order.
func qsFavorites() []string {
	qsFavoritesStore.mu.Lock()
	defer qsFavoritesStore.mu.Unlock()
	qsFavoritesLoadLocked()
	return append([]string(nil), qsFavoritesStore.items...)
}

// qsFavoritesCount reports how many rows are pinned.
func qsFavoritesCount() int {
	qsFavoritesStore.mu.Lock()
	defer qsFavoritesStore.mu.Unlock()
	qsFavoritesLoadLocked()
	return len(qsFavoritesStore.items)
}

// qsIsFavorite reports whether id is pinned.
func qsIsFavorite(id string) bool {
	id = qsFavoritesCleanID(id)
	if id == "" {
		return false
	}
	qsFavoritesStore.mu.Lock()
	defer qsFavoritesStore.mu.Unlock()
	qsFavoritesLoadLocked()
	for _, v := range qsFavoritesStore.items {
		if v == id {
			return true
		}
	}
	return false
}

// qsFavoriteAdd pins id. It reports added (true when newly pinned) and full
// (true when the six-row limit was reached without adding).
func qsFavoriteAdd(id string) (added bool, full bool) {
	id = qsFavoritesCleanID(id)
	if id == "" {
		return false, false
	}
	qsFavoritesStore.mu.Lock()
	qsFavoritesLoadLocked()
	for _, v := range qsFavoritesStore.items {
		if v == id {
			qsFavoritesStore.mu.Unlock()
			return false, false
		}
	}
	if len(qsFavoritesStore.items) >= qsFavoritesMax {
		qsFavoritesStore.mu.Unlock()
		return false, true
	}
	qsFavoritesStore.items = append(qsFavoritesStore.items, id)
	qsFavoritesSaveLocked()
	qsFavoritesStore.mu.Unlock()
	return true, false
}

// qsFavoriteRemove unpins id. It reports whether it was pinned.
func qsFavoriteRemove(id string) bool {
	id = qsFavoritesCleanID(id)
	if id == "" {
		return false
	}
	qsFavoritesStore.mu.Lock()
	qsFavoritesLoadLocked()
	for i, v := range qsFavoritesStore.items {
		if v != id {
			continue
		}
		qsFavoritesStore.items = append(qsFavoritesStore.items[:i], qsFavoritesStore.items[i+1:]...)
		qsFavoritesSaveLocked()
		qsFavoritesStore.mu.Unlock()
		return true
	}
	qsFavoritesStore.mu.Unlock()
	return false
}

// qsFavoriteToggle pins id when it is not pinned and unpins it when it is.
// It reports the new pinned state.
func qsFavoriteToggle(id string) bool {
	if qsIsFavorite(id) {
		qsFavoriteRemove(id)
		return false
	}
	qsFavoriteAdd(id)
	return true
}

// qsFavoriteMove reorders a pinned row by delta (-1 up, +1 down). It reports
// whether the queue moved.
func qsFavoriteMove(id string, delta int) bool {
	if delta != -1 && delta != 1 {
		return false
	}
	id = qsFavoritesCleanID(id)
	if id == "" {
		return false
	}
	qsFavoritesStore.mu.Lock()
	qsFavoritesLoadLocked()
	i := -1
	for idx, v := range qsFavoritesStore.items {
		if v == id {
			i = idx
			break
		}
	}
	if i < 0 {
		qsFavoritesStore.mu.Unlock()
		return false
	}
	j := i + delta
	if j < 0 || j >= len(qsFavoritesStore.items) {
		qsFavoritesStore.mu.Unlock()
		return false
	}
	qsFavoritesStore.items[i], qsFavoritesStore.items[j] = qsFavoritesStore.items[j], qsFavoritesStore.items[i]
	qsFavoritesSaveLocked()
	qsFavoritesStore.mu.Unlock()
	return true
}

// qsFavoritesClear unpins every row.
func qsFavoritesClear() {
	qsFavoritesStore.mu.Lock()
	defer qsFavoritesStore.mu.Unlock()
	qsFavoritesLoadLocked()
	qsFavoritesStore.items = nil
	qsFavoritesSaveLocked()
}

// qsFavoriteLabel is a small helper for toasts and the panel.
func qsFavoriteLabel(id string) string {
	id = qsFavoritesCleanID(id)
	if id == "" {
		return ""
	}
	return fmt.Sprintf("Quick Settings favorite: %s", id)
}
