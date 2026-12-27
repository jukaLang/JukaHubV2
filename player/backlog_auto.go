package main

// backlog_auto.go — new games are tagged Backlog automatically until they
// are played for the first time (SpruceUI idea).
//
// The pass runs once per game, after a library build (libIndexSaveLibrary).
// It records that it looked at the game (BacklogSeen) so a tag the player
// removes stays removed, and marks a Backlog tag it added itself
// (BacklogAuto) so the first launch can take it away again. Nothing here
// touches a save file or a ROM.

import "strings"

// backlogAutoPlayed reports whether the game has been played before: it sits
// in the recents list or has time on the playtime ledger.
func backlogAutoPlayed(g libraryGame, seconds map[string]int64) bool {
	for _, it := range recentGames() {
		if it.Path == g.Path {
			return true
		}
	}
	return seconds[playtimeGameKey(g.System, g.Title)] > 0
}

// backlogAutoNoteLibrary tags each game the pass has not considered yet with
// Backlog when it was never played and has no status tag. All changes land in
// one save. Runs off the render thread (libIndexSaveLibrary).
func backlogAutoNoteLibrary(lib gameLibraryReport) {
	if lib.Total == 0 {
		return
	}
	seconds := libraryPlaytimeSnapshot()
	gmetaStore.mu.Lock()
	gmetaEnsureLocked()
	changed := false
	for _, system := range lib.Systems {
		if system.Name == continueSystemName {
			continue
		}
		for _, g := range system.Games {
			if strings.TrimSpace(g.System) == "" || strings.TrimSpace(g.Title) == "" {
				continue
			}
			key := gmetaKey(g.System, g.Title)
			rec := gmetaStore.games[key]
			if rec != nil && rec.BacklogSeen {
				continue
			}
			if rec == nil {
				rec = &gmetaRecord{System: g.System, Title: g.Title}
				gmetaStore.games[key] = rec
			}
			rec.BacklogSeen = true
			changed = true
			if gmetaStatus(*rec) == "" && !backlogAutoPlayed(g, seconds) {
				rec.Tags = append(rec.Tags, gmetaTagBacklog)
				rec.BacklogAuto = true
			}
			gmetaNormalize(rec)
		}
	}
	if !changed {
		gmetaStore.mu.Unlock()
		return
	}
	snapshot, seq := gmetaSnapshotLocked()
	gmetaStore.mu.Unlock()
	gmetaPersist(snapshot, seq)
}

// backlogAutoClearLocked removes a Backlog tag this feature added. The caller
// holds gmetaStore.mu.
func backlogAutoClearLocked(rec *gmetaRecord) {
	if rec == nil || !rec.BacklogAuto {
		return
	}
	kept := rec.Tags[:0]
	for _, t := range rec.Tags {
		if !strings.EqualFold(t, gmetaTagBacklog) {
			kept = append(kept, t)
		}
	}
	rec.Tags = kept
	rec.BacklogAuto = false
}
