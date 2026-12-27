package main

import "testing"

func backlogAutoTestReport(system string, titles ...string) gameLibraryReport {
	rep := gameLibraryReport{Total: len(titles), Systems: []librarySystem{{Name: system}}}
	for _, title := range titles {
		rep.Systems[0].Games = append(rep.Systems[0].Games, libraryGame{
			Path:   "/roms/backlogtest/" + title + ".rom",
			System: system,
			Title:  title,
		})
	}
	return rep
}

func TestBacklogAutoTagNewGame(t *testing.T) {
	const system = "Backlog Auto Test"
	const title = "Fresh Cart"
	gmetaStore.mu.Lock()
	path, _ := gmetaFindLocked(system, title, "")
	gmetaEnsureLocked()
	delete(gmetaStore.games, path)
	gmetaStore.mu.Unlock()

	lib := backlogAutoTestReport(system, title)
	backlogAutoNoteLibrary(lib)

	rec, ok := gmetaGet(system, title)
	if !ok || !gmetaHasTag(rec, gmetaTagBacklog) || !rec.BacklogAuto {
		t.Fatalf("new game record = %+v (ok=%v), want an automatic Backlog tag", rec, ok)
	}

	// A second pass leaves the tag as it is.
	backlogAutoNoteLibrary(lib)
	rec, _ = gmetaGet(system, title)
	if !gmetaHasTag(rec, gmetaTagBacklog) {
		t.Fatalf("second pass dropped the tag: %+v", rec)
	}

	// A tag the player removes stays removed on the next pass.
	gmetaSetTag(system, title, gmetaTagBacklog, false)
	backlogAutoNoteLibrary(lib)
	rec, _ = gmetaGet(system, title)
	if gmetaHasTag(rec, gmetaTagBacklog) {
		t.Fatalf("removed tag came back: %+v", rec)
	}
}

func TestBacklogAutoClearsOnFirstLaunch(t *testing.T) {
	const system = "Backlog Auto Test"
	const title = "First Spin"
	gmetaStore.mu.Lock()
	key, _ := gmetaFindLocked(system, title, "")
	gmetaEnsureLocked()
	delete(gmetaStore.games, key)
	gmetaStore.mu.Unlock()

	backlogAutoNoteLibrary(backlogAutoTestReport(system, title))
	if rec, _ := gmetaGet(system, title); !rec.BacklogAuto || !gmetaHasTag(rec, gmetaTagBacklog) {
		t.Fatalf("setup: no automatic Backlog tag: %+v", rec)
	}

	gmetaNoteLaunch(libraryGame{Path: "/roms/backlogtest/First Spin.rom", System: system, Title: title})
	rec, _ := gmetaGet(system, title)
	if gmetaHasTag(rec, gmetaTagBacklog) || rec.BacklogAuto {
		t.Fatalf("the first launch kept the automatic tag: %+v", rec)
	}
	if rec.Milestones[gmetaMilestoneFirst] == "" {
		t.Fatalf("the first launch milestone was lost: %+v", rec.Milestones)
	}
}

func TestBacklogAutoKeepsManualTag(t *testing.T) {
	const system = "Backlog Auto Test"
	const title = "Picked By Hand"
	gmetaStore.mu.Lock()
	key, _ := gmetaFindLocked(system, title, "")
	gmetaEnsureLocked()
	delete(gmetaStore.games, key)
	gmetaStore.mu.Unlock()

	backlogAutoNoteLibrary(backlogAutoTestReport(system, title))
	gmetaSetTag(system, title, gmetaTagBacklog, true) // player confirms the tag
	gmetaNoteLaunch(libraryGame{Path: "/roms/backlogtest/Picked By Hand.rom", System: system, Title: title})
	rec, _ := gmetaGet(system, title)
	if !gmetaHasTag(rec, gmetaTagBacklog) || rec.BacklogAuto {
		t.Fatalf("a manual Backlog tag was treated as automatic: %+v", rec)
	}
}

func TestBacklogAutoSkipsPlayedAndTaggedGames(t *testing.T) {
	const system = "Backlog Auto Test"
	prevFile := gameRecentsFile
	prevItems, prevLoaded := gameRecents, gameRecentsLoaded
	gameRecents = []recentGame{{Path: "/roms/backlogtest/Already Played.rom", System: system, Title: "Already Played"}}
	gameRecentsLoaded = true
	gameRecentsFile = func() string { return "" }
	defer func() {
		gameRecentsFile = prevFile
		gameRecents, gameRecentsLoaded = prevItems, prevLoaded
	}()

	gmetaStore.mu.Lock()
	key, _ := gmetaFindLocked(system, "Already Played", "")
	gmetaEnsureLocked()
	delete(gmetaStore.games, key)
	gmetaStore.mu.Unlock()
	gmetaSetStatus(system, "On Hold", gmetaTagPlaying)

	backlogAutoNoteLibrary(backlogAutoTestReport(system, "Already Played", "On Hold"))
	rec, _ := gmetaGet(system, "Already Played")
	if gmetaHasTag(rec, gmetaTagBacklog) || rec.BacklogAuto {
		t.Fatalf("a played game got a Backlog tag: %+v", rec)
	}
	rec, _ = gmetaGet(system, "On Hold")
	if gmetaHasTag(rec, gmetaTagBacklog) || !gmetaHasTag(rec, gmetaTagPlaying) {
		t.Fatalf("a game with a status got a Backlog tag: %+v", rec)
	}
}
