package main

// idleframe_fixture.go — populated screens for the idle-frame allocation probe.
//
// PERF-12's probe must measure the quiet cached path over real list state, not
// an empty screen: these fixtures give the Games library a non-empty game list,
// a user collection and view entries, and give Downloads one saved queue row.
// They seed the same in-memory stores the real screens read, so the probe runs
// headless in a fresh folder and never touches the card or the network.

import "time"

const (
	probeLibraryQuestPath = "ProbeRoms/GBA/Fixture Quest.gba"
	probeLibraryRallyPath = "ProbeRoms/GBA/Fixture Rally.gba"
	probeLibraryKartPath  = "ProbeRoms/SNES/Fixture Kart.sfc"

	probeLibraryQuestKey = "probe-fixture-quest"
	probeLibraryRallyKey = "probe-fixture-rally"
	probeLibraryKartKey  = "probe-fixture-kart"

	probeDownloadFixtureID = 990001
)

// installIdleProbeLibraryFixture seeds the Games library, its view store and
// Home's library/collection stores with stable fixture state. Main thread; it
// runs after the library's own empty scan has finished, so no later scan
// replaces the fixture.
func installIdleProbeLibraryFixture() {
	now := time.Now()
	lib := gameLibraryReport{
		Total: 3,
		Systems: []librarySystem{
			{
				Name: "Game Boy Advance",
				Games: []libraryGame{
					{
						Path:         probeLibraryQuestPath,
						System:       "Game Boy Advance",
						Title:        "Fixture Quest",
						DisplayTitle: "Fixture Quest HD",
						ContentKey:   probeLibraryQuestKey,
					},
					{
						Path:       probeLibraryRallyPath,
						System:     "Game Boy Advance",
						Title:      "Fixture Rally",
						ContentKey: probeLibraryRallyKey,
					},
				},
			},
			{
				Name: "SNES",
				Games: []libraryGame{
					{
						Path:       probeLibraryKartPath,
						System:     "SNES",
						Title:      "Fixture Kart",
						ContentKey: probeLibraryKartKey,
					},
				},
			},
		},
	}
	gameLib.lib = lib
	gameLib.scanning = false
	gameLib.recents = nil
	gameLib.focus, gameLib.system, gameLib.cursor, gameLib.scroll, gameLib.sysScroll = 0, 0, 0, 0, 0
	gameLib.query = ""
	invalidateGameLibrarySystemsCache()

	// A non-empty view store: layout, sort and per-game view entries.
	libraryViewStore.mu.Lock()
	libraryViewStore.loaded = true
	libraryViewStore.data = libraryViewFile{
		Version: libraryViewVersion,
		Sort:    librarySortTitle,
		Layout:  libraryLayoutList,
		Games: map[string]libraryGameView{
			probeLibraryQuestKey: {DisplayTitle: "Fixture Quest HD"},
			probeLibraryRallyKey: {},
			probeLibraryKartKey:  {},
		},
	}
	libraryViewStore.mu.Unlock()

	// A user collection row that resolves to the fixture's first game.
	homeTabsColStore.mu.Lock()
	homeTabsColStore.loaded = true
	homeTabsColStore.gen++
	homeTabsColStore.file = homeTabsColFile{
		Version: homeTabsColVersion,
		Collections: []homeTabsCollection{{
			ID:   "probe-picks",
			Name: "Probe Picks",
			Items: []homeTabsColItem{{
				Ref:   homeTabRefGame + probeLibraryQuestPath,
				Title: "Fixture Quest",
			}},
			Created: now,
		}},
	}
	homeTabsColStore.mu.Unlock()

	// Home's library snapshot, already adopted so homeTabsLibrary neither
	// rescans nor runs its launcher check while the probe measures.
	byPath := make(map[string]libraryGame, lib.Total)
	for _, system := range lib.Systems {
		for _, game := range system.Games {
			byPath[game.Path] = game
		}
	}
	homeTabsLib.report = lib
	homeTabsLib.byPath = byPath
	homeTabsLib.ready = true
	homeTabsLib.at = now
	homeTabsLib.launchAt = now
	homeTabsLib.gen++
	homeTabsLib.scanning = false
	homeTabsLib.adopted = &gameLib.lib.Systems[0]
	homeTabsLib.adoptedTotal = lib.Total
	invalidateGameLibrarySystemsCache()
}

// probeLibraryFixtureState checks what the Games library grid will draw from
// the fixture and reports its counts: rows, distinct fixture games, collection
// rows and view entries. problem is empty only when the fixture is the one
// installed above (the game list, the Probe Picks row, the view store's layout,
// sort and entries). It is checked once before measuring.
func probeLibraryFixtureState() (systems, games, collections, viewEntries int, problem string) {
	rows := currentGameSystems()
	seen := map[string]bool{}
	probePicks := false
	for _, system := range rows {
		systems++
		if system.Collection != "" {
			collections++
		}
		if system.Collection == "probe-picks" {
			probePicks = len(system.Games) == 1 && system.Games[0].Path == probeLibraryQuestPath
		}
		for _, g := range system.Games {
			switch g.Path {
			case probeLibraryQuestPath, probeLibraryRallyPath, probeLibraryKartPath:
				seen[g.Path] = true
			}
		}
	}
	games = len(seen)
	if gameLib.lib.Total != 3 || len(gameLib.lib.Systems) != 2 {
		problem = "the library report does not hold the three fixture games"
	} else if systems == 0 || games != 3 || collections == 0 {
		problem = "the grid does not list the fixture games and collections"
	} else if !probePicks {
		problem = "the Probe Picks collection row is missing"
	}
	libraryViewStore.mu.Lock()
	viewEntries = len(libraryViewStore.data.Games)
	viewLoaded := libraryViewStore.loaded
	viewLayout, viewSort := libraryViewStore.data.Layout, libraryViewStore.data.Sort
	quest := libraryViewStore.data.Games[probeLibraryQuestKey]
	libraryViewStore.mu.Unlock()
	if problem == "" && (!viewLoaded || viewEntries != 3 || viewLayout != libraryLayoutList || viewSort != librarySortTitle || quest.DisplayTitle != "Fixture Quest HD") {
		problem = "the library view store does not hold the fixture layout, sort and view entries"
	}
	return systems, games, collections, viewEntries, problem
}

// installIdleProbeDownloadFixture adds one saved queue row to Downloads. It
// is done (not active), so no worker runs and the headless probe stays quiet.
func installIdleProbeDownloadFixture() {
	now := time.Now()
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	for _, it := range downloads.items {
		if it != nil && it.ID == probeDownloadFixtureID {
			return
		}
	}
	downloads.items = append(downloads.items, &downloadItem{
		ID:       probeDownloadFixtureID,
		URL:      "https://example.invalid/probe-fixture-track",
		Kind:     downloadKindAudio,
		Title:    "Probe Fixture Track",
		Source:   "Probe Channel",
		Status:   downloadDone,
		Done:     1048576,
		Total:    1048576,
		added:    now,
		finished: now,
	})
	if downloads.nextID <= probeDownloadFixtureID {
		downloads.nextID = probeDownloadFixtureID + 1
	}
}

// probeDownloadFixtureState checks the fixture's saved queue row and the
// visible panel row built from it. problem is empty only when both carry the
// fixture's ID, title and finished state. It is checked once before measuring.
func probeDownloadFixtureState() (queueRows, panelRows int, problem string) {
	downloads.mu.Lock()
	fixture := false
	for _, it := range downloads.items {
		if it == nil {
			continue
		}
		queueRows++
		if it.ID == probeDownloadFixtureID {
			fixture = it.Title == "Probe Fixture Track" && it.Source == "Probe Channel" &&
				it.Status == downloadDone && it.Kind == downloadKindAudio &&
				it.Done == 1048576 && it.Total == 1048576
		}
	}
	downloads.mu.Unlock()
	if !fixture {
		problem = "the fixture queue row is missing or changed"
	}
	panelRows = downloadRowCount(dlPanel.rows)
	panelFixture := false
	for _, row := range dlPanel.rows {
		if row.add {
			continue
		}
		if row.item.ID == probeDownloadFixtureID && row.item.Title == "Probe Fixture Track" && row.item.Status == downloadDone {
			panelFixture = true
		}
	}
	if problem == "" && (panelRows == 0 || !panelFixture) {
		problem = "the panel row for the fixture download is missing"
	}
	return queueRows, panelRows, problem
}
