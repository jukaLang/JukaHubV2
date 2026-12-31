package main

// artwork_match_test.go — the reported GTA covers (2026-12-07): "Grand Theft
// Auto - Chinatown Wars" showed the "Grand Theft Auto - Sindaco Chronicles"
// cover, while "Grand Theft Auto - Sindaco Chronicles 2.0 EN" got none.
//
// Two rules these tests pin:
//
//   - a bare version suffix ("2.0 EN") is no part of a title, so the game still
//     matches its No-Intro/LaunchBox name exactly;
//   - the "some picture beats none" closest step never takes another game in
//     the same series just because they share its name: a title with another
//     subtitle (Chinatown Wars vs Sindaco Chronicles) is not that game.

import "testing"

// TestArtworkStripBareVersionLeavesRealNumbers: only a dotted version is a
// version; a game's own number and a word that looks like a language stay.
func TestArtworkStripBareVersionLeavesRealNumbers(t *testing.T) {
	for name, want := range map[string]string{
		"Grand Theft Auto - Sindaco Chronicles 2.0 EN": "Grand Theft Auto - Sindaco Chronicles",
		"Grand Theft Auto - Sindaco Chronicles v1.0.3": "Grand Theft Auto - Sindaco Chronicles",
		"Grand Theft Auto 2":                           "Grand Theft Auto 2",
		"Final Fantasy 7":                              "Final Fantasy 7",
		"Wipeout 2097":                                 "Wipeout 2097",
		"Do It":                                        "Do It",
		"2.0 EN":                                       "2.0 EN",
	} {
		if got := artworkStripBareVersion(name); got != want {
			t.Errorf("artworkStripBareVersion(%q) = %q; want %q", name, got, want)
		}
	}
}

// TestArtworkVersionSuffixStillFindsTheTitle: "2.0 EN" is a version and a
// language, not part of the game's name.
func TestArtworkVersionSuffixStillFindsTheTitle(t *testing.T) {
	idx := newArtworkIndex([]string{
		"Grand Theft Auto - Chinatown Wars (USA)",
		"Grand Theft Auto - Sindaco Chronicles (USA)",
	})
	for stem, want := range map[string]string{
		"Grand Theft Auto - Chinatown Wars":            "Grand Theft Auto - Chinatown Wars (USA)",
		"Grand Theft Auto - Chinatown Wars 2.0 EN":     "Grand Theft Auto - Chinatown Wars (USA)",
		"Grand Theft Auto - Sindaco Chronicles 2.0 EN": "Grand Theft Auto - Sindaco Chronicles (USA)",
		"Grand Theft Auto - Sindaco Chronicles v1.0.3": "Grand Theft Auto - Sindaco Chronicles (USA)",
	} {
		got, ok := idx.match(stem)
		if !ok || got != want {
			t.Errorf("match(%q) = %q, %v; want %q", stem, got, ok, want)
		}
	}
}

// TestScreenScraperLookupNameDropsBareVersion: the file name sent to
// ScreenScraper is the game's name, not its scene version, and the extension
// is kept.
func TestScreenScraperLookupNameDropsBareVersion(t *testing.T) {
	for path, want := range map[string]string{
		"Grand Theft Auto - Sindaco Chronicles 2.0 EN.cso":       "Grand Theft Auto - Sindaco Chronicles.cso",
		"Grand Theft Auto - Sindaco Chronicles 2.0 EN (USA).cso": "Grand Theft Auto - Sindaco Chronicles (USA).cso",
		"Grand Theft Auto - Sindaco Chronicles (USA).iso":        "Grand Theft Auto - Sindaco Chronicles (USA).iso",
		"Game.zip": "Game.zip",
	} {
		if got := screenScraperLookupName(path); got != want {
			t.Errorf("screenScraperLookupName(%q) = %q; want %q", path, got, want)
		}
	}
}

// TestArtworkTitleVariantsDropBareVersion: the server-list-less fallback asks
// for the title without its version too.
func TestArtworkTitleVariantsDropBareVersion(t *testing.T) {
	found := false
	for _, name := range artworkTitleVariants("Grand Theft Auto - Sindaco Chronicles 2.0 EN") {
		if name == "Grand Theft Auto - Sindaco Chronicles" {
			found = true
		}
	}
	if !found {
		t.Fatalf("artworkTitleVariants did not ask for the versionless title")
	}
	for _, name := range artworkTitleVariants("Grand Theft Auto - Sindaco Chronicles 2.0 EN") {
		if name == "Grand Theft Auto" {
			t.Errorf("artworkTitleVariants dropped the subtitle to ask for the whole series' base game")
		}
	}
}

// TestArtworkZeldaAliasSurvivesHeadRemoval: "Zelda II" still reaches its
// subtitle through the alias table, not through a blind head match.
func TestArtworkZeldaAliasSurvivesHeadRemoval(t *testing.T) {
	idx := newArtworkIndex([]string{"Zelda II - The Adventure of Link (USA)"})
	if got, ok := idx.match("Zelda II"); !ok || got != "Zelda II - The Adventure of Link (USA)" {
		t.Fatalf("match(Zelda II) = %q, %v; want The Adventure of Link", got, ok)
	}
}

// TestArtworkNumberedEditionIsAnotherGame: Remake/Deluxe are different
// products, not subtitles of the numbered base title.
func TestArtworkNumberedEditionIsAnotherGame(t *testing.T) {
	for title, rom := range map[string]string{
		"Final Fantasy 7 - Remake (USA)": "Final Fantasy 7",
		"Mario Kart 8 - Deluxe (USA)":    "Mario Kart 8",
	} {
		idx := newArtworkIndex([]string{title})
		if got, ok := idx.match(rom); ok {
			t.Errorf("match(%q) = %q, want no cover for %q", rom, got, title)
		}
		if got, ok := idx.closest(rom); ok {
			t.Errorf("closest(%q) = %q, want no cover for %q", rom, got, title)
		}
	}
}

// TestArtworkJoinedNumberedEditionIsAnotherGame: the no-spaces fallback has
// the same guard.
func TestArtworkJoinedNumberedEditionIsAnotherGame(t *testing.T) {
	for title, rom := range map[string]string{
		"Final Fantasy 7 - Remake (USA)":  "FinalFantasy7",
		"Final Fantasy 7 - Rebirth (USA)": "FinalFantasy7",
		"Mario Kart 8 - Deluxe (USA)":     "MarioKart8",
	} {
		idx := newArtworkIndex([]string{title})
		if got, ok := idx.closest(rom); ok {
			t.Errorf("closest(%q) = %q, want no cover for %q", rom, got, title)
		}
	}
}

// TestArtworkMiddleSpellingSlipIsTheSameGame: one letter in a middle word is
// still the same title.
func TestArtworkMiddleSpellingSlipIsTheSameGame(t *testing.T) {
	idx := newArtworkIndex([]string{"Castlevania - Symphony of the Night (USA)"})
	if got, ok := idx.closest("Castlevania - Symhony of the Night"); !ok || got != "Castlevania - Symphony of the Night (USA)" {
		t.Fatalf("closest(Symhony) = %q, %v; want Symphony of the Night", got, ok)
	}
}

// TestArtworkClosestKeepsAnotherSeriesGameOut: with only Sindaco Chronicles on
// the list, Chinatown Wars must get no cover, not the other game's picture.
func TestArtworkClosestKeepsAnotherSeriesGameOut(t *testing.T) {
	idx := newArtworkIndex([]string{"Grand Theft Auto - Sindaco Chronicles (USA)"})
	for _, stem := range []string{
		"Grand Theft Auto - Chinatown Wars",
		"Grand Theft Auto - Chinatown Wars 2.0 EN",
	} {
		if got, ok := idx.closest(stem); ok {
			t.Errorf("closest(%q) = %q, want no cover: another GTA game is not this one", stem, got)
		}
	}
}

// TestArtworkClosestKeepsAnotherGameWithTheSameEnding: sharing a last word
// ("City Stories") is not sharing a game when the middle differs.
func TestArtworkClosestKeepsAnotherGameWithTheSameEnding(t *testing.T) {
	idx := newArtworkIndex([]string{"Grand Theft Auto - Liberty City Stories (USA)"})
	if got, ok := idx.closest("Grand Theft Auto - Vice City Stories"); ok {
		t.Errorf("closest(Vice City Stories) = %q, want no cover: Liberty City Stories is another game", got)
	}
}

// TestArtworkClosestStillTakesItsOwnTitle: the versioned name is still the
// same game, so the closest step finds it even when the exact map did not.
func TestArtworkClosestStillTakesItsOwnTitle(t *testing.T) {
	idx := newArtworkIndex([]string{"Grand Theft Auto - Sindaco Chronicles (USA)"})
	if got, ok := idx.closest("Grand Theft Auto - Sindaco Chronicles 2.0 EN"); !ok || got != "Grand Theft Auto - Sindaco Chronicles (USA)" {
		t.Fatalf("closest(Sindaco 2.0 EN) = %q, %v; want the Sindaco cover", got, ok)
	}
}

// TestArtworkClosestJoinedDoesNotCompleteASeriesTitle: the no-spaces fallback
// must not turn a bare series name into another game in it.
func TestArtworkClosestJoinedDoesNotCompleteASeriesTitle(t *testing.T) {
	idx := newArtworkIndex([]string{"Sonic CD (USA)"})
	if got, ok := idx.closest("Sonic"); ok {
		t.Errorf("closest(Sonic) = %q, want no cover for a different Sonic game", got)
	}
}

// TestLaunchBoxMatchUsesTheSameRules: the LaunchBox search results go through
// the same matcher, so they cannot pick the other GTA game either.
func TestLaunchBoxMatchUsesTheSameRules(t *testing.T) {
	results := []launchBoxResult{
		{ID: "1", Title: "Grand Theft Auto - Chinatown Wars", Platform: "Sony PSP"},
		{ID: "2", Title: "Grand Theft Auto - Sindaco Chronicles", Platform: "Sony PSP"},
	}
	for title, want := range map[string]string{
		"Grand Theft Auto - Chinatown Wars":            "1",
		"Grand Theft Auto - Chinatown Wars 2.0 EN":     "1",
		"Grand Theft Auto - Sindaco Chronicles 2.0 EN": "2",
	} {
		pick, ok := launchBoxMatch(results, "Sony PSP", title)
		if !ok || pick.ID != want {
			t.Errorf("launchBoxMatch(%q) = %q, %v; want id %s", title, pick.ID, ok, want)
		}
	}
	// Only the other game on the list: no cover, not the wrong one.
	other := results[1:]
	if pick, ok := launchBoxMatch(other, "Sony PSP", "Grand Theft Auto - Chinatown Wars"); ok {
		t.Errorf("launchBoxMatch picked %q for Chinatown Wars from Sindaco's result", pick.Title)
	}
}
