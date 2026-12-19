package main

// media_personalized_test.go — the For you taste model, ranking, row selection
// and hidden-pick store, without SDL or the network.

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func mediaTestVidID(n int) string { return fmt.Sprintf("%011d", n) }

const (
	mediaTestChannelA = "UCaaaaaaaaaaaaaaaaaaaaaa"
	mediaTestChannelB = "UCbbbbbbbbbbbbbbbbbbbbbb"
	mediaTestChannelS = "UCssssssssssssssssssssss"
)

func mediaTestFavItem(v VideoInfo) FavoriteItem {
	return FavoriteItem{Type: "video", Data: v}
}

func mediaTestYouTubeVideo(id, title, channel, channelID string) VideoInfo {
	return VideoInfo{
		ID:         id,
		Title:      title,
		Channel:    channel,
		Uploader:   channel,
		ChannelID:  channelID,
		WebpageURL: "https://www.youtube.com/watch?v=" + id,
		URL:        "https://www.youtube.com/watch?v=" + id,
	}
}

func TestMediaTasteProfileLearnsAndIgnoresNonYouTube(t *testing.T) {
	watched := mediaTestYouTubeVideo("vidA1234567", "Rust programming tutorial", "Codecraft", mediaTestChannelA)
	saved := mediaTestYouTubeVideo("vidB1234567", "Rust async runtime", "Other Channel", mediaTestChannelB)
	local := VideoInfo{Title: "Local holiday film", WebpageURL: "C:/Videos/holiday.mp4"}
	savedStore := FavoritesStore{
		Recent: []FavoriteItem{mediaTestFavItem(watched), mediaTestFavItem(local)},
		Videos: []FavoriteItem{mediaTestFavItem(saved)},
	}
	subs := []ytSub{{ID: mediaTestChannelS, Name: "Rust Channel"}}
	searches := []string{"rust ownership", "https://www.youtube.com/watch?v=vidA1234567"}
	hidden := map[string]bool{"vidB1234567": true}

	prof := mediaTasteBuild(savedStore, subs, searches, hidden)
	if !prof.Active {
		t.Fatal("a profile with a watched video, subscription and search is not active")
	}
	if len(prof.Seeds) != 1 || prof.Seeds[0].ID != "vidA1234567" {
		t.Fatalf("seeds = %+v, want only the non-hidden watched video", prof.Seeds)
	}
	foundTerm := false
	for _, term := range prof.Terms {
		if term.Term == "rust" {
			foundTerm = true
			break
		}
	}
	if !foundTerm {
		t.Fatalf("terms = %+v, want rust from watched video and search", prof.Terms)
	}
	chans := map[string]bool{}
	for _, ch := range prof.Channels {
		chans[ch.ID] = true
		if strings.EqualFold(ch.Name, "other channel") {
			t.Fatalf("hidden favorite's channel leaked into profile: %+v", prof.Channels)
		}
	}
	if !chans[mediaTestChannelA] || !chans[mediaTestChannelS] {
		t.Fatalf("channels = %+v, want watched channel and subscribed channel", prof.Channels)
	}
	if len(prof.Queries) == 0 || !strings.Contains(strings.ToLower(prof.Queries[0]), "rust") {
		t.Fatalf("queries = %v, want a rust topic query", prof.Queries)
	}
	for _, q := range prof.Queries {
		if strings.Contains(q, "watch?v=") {
			t.Fatalf("a URL became a feed query: %q", q)
		}
	}
	if prof.sig == 0 {
		t.Fatal("profile signature is zero")
	}
	if got := mediaTasteSignature(prof); got != prof.sig {
		t.Fatalf("signature is not stable: %d vs %d", got, prof.sig)
	}
}

func TestMediaTasteSignatureTracksInputChanges(t *testing.T) {
	a := mediaTasteBuild(FavoritesStore{
		Recent: []FavoriteItem{mediaTestFavItem(mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler", "Code", mediaTestChannelA))},
	}, nil, nil, nil)
	b := mediaTasteBuild(FavoritesStore{
		Recent: []FavoriteItem{mediaTestFavItem(mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler", "Code", mediaTestChannelA))},
	}, nil, []string{"cooking"}, nil)
	if a.sig == b.sig {
		t.Fatal("a new search did not change the profile signature")
	}
	c := mediaTasteBuild(FavoritesStore{
		Recent: []FavoriteItem{mediaTestFavItem(mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler", "Code", mediaTestChannelA))},
	}, nil, nil, nil)
	if a.sig != c.sig {
		t.Fatal("same inputs gave different profile signatures")
	}
}

func TestMediaPersonalRankFiltersAndDedupes(t *testing.T) {
	prof := mediaTasteProfile{
		Terms:    []mediaTasteTerm{{Term: "rust", Weight: 2.0}, {Term: "compiler", Weight: 1.0}},
		Channels: []mediaTasteChannel{{ID: mediaTestChannelA, Name: "Codecraft", Weight: 2.0}},
		Active:   true,
	}
	watchedID := mediaTestVidID(4)
	hiddenID := mediaTestVidID(5)
	shortID := mediaTestVidID(6)
	downloadedID := mediaTestVidID(7)
	downloadedURL := "https://www.youtube.com/watch?v=" + downloadedID

	candidates := []VideoInfo{
		mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler deep dive", "Codecraft", mediaTestChannelA),
		mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler deep dive", "Codecraft", mediaTestChannelA), // duplicate
		mediaTestYouTubeVideo(mediaTestVidID(2), "Cooking pasta at home", "Chef", mediaTestChannelB),
		mediaTestYouTubeVideo(mediaTestVidID(3), "Rust compiler news", "Daily", mediaTestChannelB),
		mediaTestYouTubeVideo(watchedID, "Rust tutorial", "Codecraft", mediaTestChannelA),
		mediaTestYouTubeVideo(hiddenID, "Rust secrets", "Codecraft", mediaTestChannelA),
		mediaTestYouTubeVideo(shortID, "Rust in 30 seconds", "Codecraft", mediaTestChannelA),
		mediaTestYouTubeVideo(downloadedID, "Rust offline copy", "Codecraft", mediaTestChannelA),
	}
	candidates[6].Short = true
	filter := mediaPersonalFilter{
		Consumed:   map[string]bool{watchedID: true, hiddenID: true},
		Downloaded: map[string]bool{dlLibraryKey(downloadedURL): true},
	}
	used := map[string]bool{}
	picked := mediaPersonalPick(prof, candidates, filter, used, 12)
	if len(picked) != 3 {
		t.Fatalf("picked %d videos, want 3 usable: %+v", len(picked), picked)
	}
	if mediaYouTubeID(picked[0]) != mediaTestVidID(1) {
		t.Fatalf("first pick = %q, want the channel and topic match", picked[0].Title)
	}
	seen := map[string]bool{}
	for _, v := range picked {
		id := mediaYouTubeID(v)
		if seen[id] {
			t.Fatalf("duplicate id %s in picks", id)
		}
		seen[id] = true
		if id == watchedID || id == hiddenID || id == shortID || id == downloadedID {
			t.Fatalf("filtered video %s leaked into picks", id)
		}
		if !used[id] {
			t.Fatalf("picked id %s was not marked used", id)
		}
	}
	if mediaYouTubeID(picked[len(picked)-1]) != mediaTestVidID(2) {
		t.Fatalf("unrelated video ranked above a topic match: %+v", picked)
	}
}

func TestMediaPersonalFilterHonoursContentBlocks(t *testing.T) {
	rules := contentBlockRules{
		channels: []contentBlockChannel{{ID: mediaTestChannelA, Name: "Alpha"}},
		words:    []string{"spoiler"},
		live:     true,
	}
	blockedChannel := mediaTestYouTubeVideo(mediaTestVidID(1), "Weekly update", "Alpha", mediaTestChannelA)
	blockedWord := mediaTestYouTubeVideo(mediaTestVidID(2), "Film spoiler talk", "Other", mediaTestChannelB)
	blockedLive := mediaTestYouTubeVideo(mediaTestVidID(3), "Launch day", "Other", mediaTestChannelB)
	blockedLive.Live = true
	good := mediaTestYouTubeVideo(mediaTestVidID(4), "Workshop tour", "Other", mediaTestChannelB)
	prof := mediaTasteProfile{Active: true}
	filter := mediaPersonalFilterFor(mediaCardContext{}, nil, rules)
	picked := mediaPersonalPick(prof, []VideoInfo{blockedChannel, blockedWord, blockedLive, good}, filter, nil, 12)
	if len(picked) != 1 || mediaYouTubeID(picked[0]) != mediaTestVidID(4) {
		t.Fatalf("picks = %+v, want only the unblocked video", picked)
	}

	// The profile itself must not keep learning from blocked history or
	// favorites (a blocked channel still steering the feed through old plays).
	saved := FavoritesStore{
		Recent: []FavoriteItem{mediaTestFavItem(blockedChannel)},
		Videos: []FavoriteItem{mediaTestFavItem(blockedWord), mediaTestFavItem(good)},
	}
	filtered := mediaTasteFilterSaved(saved, rules)
	if len(filtered.Recent) != 0 {
		t.Fatalf("blocked recent video stayed in profile input: %+v", filtered.Recent)
	}
	if len(filtered.Videos) != 1 || mediaYouTubeID(filtered.Videos[0].Data.(VideoInfo)) != mediaTestVidID(4) {
		t.Fatalf("blocked favorite stayed in profile input: %+v", filtered.Videos)
	}
	subs := mediaTasteFilterSubs([]ytSub{{ID: mediaTestChannelA, Name: "Alpha"}, {ID: mediaTestChannelB, Name: "Other"}}, rules)
	if len(subs) != 1 || subs[0].ID != mediaTestChannelB {
		t.Fatalf("blocked subscription stayed in profile input: %+v", subs)
	}
}

func TestMediaPersonalApplyFeedKeepsPreviousPicksOnFailure(t *testing.T) {
	oldPersonal, oldBuiltAt := mediaPersonal, mediaHub.builtAt
	t.Cleanup(func() {
		mediaPersonal = oldPersonal
		mediaHub.builtAt = oldBuiltAt
	})
	oldFeed := mediaPersonalFeed{Candidates: []VideoInfo{mediaTestYouTubeVideo(mediaTestVidID(1), "Keep me", "Alpha", mediaTestChannelA)}}
	mediaPersonal = struct {
		haveInput bool
		inputSig  uint64
		profile   mediaTasteProfile
		feed      mediaPersonalFeed
		feedSig   uint64
		loading   bool
		failed    bool
		at        time.Time
		req       uint64
		gen       uint64
	}{feed: oldFeed, feedSig: 111, loading: true, gen: 5}
	mediaPersonalApplyFeed(mediaPersonalFeed{}, 222)
	if !mediaPersonal.failed || mediaPersonal.loading {
		t.Fatalf("empty answer: failed=%v loading=%v, want failed and not loading", mediaPersonal.failed, mediaPersonal.loading)
	}
	if len(mediaPersonal.feed.Candidates) != 1 || mediaPersonal.feedSig != 111 {
		t.Fatalf("failed refresh dropped the previous picks: feed=%+v sig=%d", mediaPersonal.feed, mediaPersonal.feedSig)
	}
	if mediaPersonal.gen == 5 {
		t.Fatal("feed generation did not advance")
	}
	newFeed := mediaPersonalFeed{Candidates: []VideoInfo{mediaTestYouTubeVideo(mediaTestVidID(2), "Fresh", "Alpha", mediaTestChannelA)}}
	mediaPersonalApplyFeed(newFeed, 222)
	if mediaPersonal.failed || mediaPersonal.feedSig != 222 || len(mediaPersonal.feed.Candidates) != 1 ||
		mediaPersonal.feed.Candidates[0].Title != "Fresh" {
		t.Fatalf("successful refresh not applied: failed=%v sig=%d feed=%+v", mediaPersonal.failed, mediaPersonal.feedSig, mediaPersonal.feed)
	}
}

func TestMediaPersonalPickSpreadsChannels(t *testing.T) {
	prof := mediaTasteProfile{
		Terms:    []mediaTasteTerm{{Term: "rust", Weight: 2.0}, {Term: "compiler", Weight: 1.0}},
		Channels: []mediaTasteChannel{{ID: mediaTestChannelA, Name: "Alpha", Weight: 2.0}},
		Active:   true,
	}
	a1 := mediaTestYouTubeVideo(mediaTestVidID(1), "Alpha weekly", "Alpha", mediaTestChannelA)
	a2 := mediaTestYouTubeVideo(mediaTestVidID(2), "Beta weekly", "Alpha", mediaTestChannelA)
	b := mediaTestYouTubeVideo(mediaTestVidID(3), "Rust compiler guide", "Beta", mediaTestChannelB)
	picked := mediaPersonalPick(prof, []VideoInfo{a1, a2, b}, mediaPersonalFilter{}, nil, 3)
	if len(picked) != 3 {
		t.Fatalf("picked %d, want 3", len(picked))
	}
	if mediaYouTubeID(picked[0]) != mediaTestVidID(1) {
		t.Fatalf("first = %q, want first Alpha video", picked[0].Title)
	}
	if mediaYouTubeID(picked[1]) != mediaTestVidID(3) {
		t.Fatalf("second = %q, want the other channel before a second Alpha video", picked[1].Title)
	}
	if mediaYouTubeID(picked[2]) != mediaTestVidID(2) {
		t.Fatalf("third = %q, want the second Alpha video", picked[2].Title)
	}
}

func TestMediaPersonalSelectDedupesAcrossRows(t *testing.T) {
	prof := mediaTasteProfile{
		Terms:    []mediaTasteTerm{{Term: "rust", Weight: 1.0}},
		Channels: []mediaTasteChannel{{ID: mediaTestChannelA, Name: "Alpha", Weight: 2.0}},
		Active:   true,
	}
	var candidates []VideoInfo
	// Twelve strong channel matches fill Picked for you.
	for i := 1; i <= 12; i++ {
		candidates = append(candidates, mediaTestYouTubeVideo(mediaTestVidID(i), "Weekly update", "Alpha", mediaTestChannelA))
	}
	// Three related videos that do not match the channel or topic remain for
	// the Because row.
	var because []VideoInfo
	for i := 13; i <= 15; i++ {
		v := mediaTestYouTubeVideo(mediaTestVidID(i), "Holiday diary", "Other", mediaTestChannelB)
		because = append(because, v)
		candidates = append(candidates, v)
	}
	// The channel row repeats one Because video and adds one fresh upload.
	channel := []VideoInfo{
		mediaTestYouTubeVideo(mediaTestVidID(15), "Holiday diary", "Other", mediaTestChannelB),
		mediaTestYouTubeVideo(mediaTestVidID(16), "Fresh upload", "Alpha", mediaTestChannelA),
	}
	feed := mediaPersonalFeed{
		Candidates:       candidates,
		BecauseSeedID:    mediaTestVidID(99),
		BecauseSeedTitle: "A seed",
		Because:          because,
		ChannelID:        mediaTestChannelA,
		ChannelName:      "Alpha",
		Channel:          channel,
	}
	sec := mediaPersonalSelect(prof, feed, mediaPersonalFilter{})
	if len(sec.Picks) != 12 {
		t.Fatalf("picks = %d, want 12", len(sec.Picks))
	}
	if len(sec.Because) != 3 {
		t.Fatalf("because = %d, want 3: %+v", len(sec.Because), sec.Because)
	}
	if len(sec.Channel) != 1 || mediaYouTubeID(sec.Channel[0]) != mediaTestVidID(16) {
		t.Fatalf("channel row = %+v, want the one non-duplicate upload", sec.Channel)
	}
	seen := map[string]string{}
	check := func(row string, vids []VideoInfo) {
		for _, v := range vids {
			id := mediaYouTubeID(v)
			if prev, ok := seen[id]; ok {
				t.Fatalf("id %s appears in both %s and %s", id, prev, row)
			}
			seen[id] = row
		}
	}
	check("picked", sec.Picks)
	check("because", sec.Because)
	check("channel", sec.Channel)
	if sec.BecauseSeedID != feed.BecauseSeedID || sec.BecauseSeedTitle != feed.BecauseSeedTitle {
		t.Fatalf("because seed = %q/%q, want %q/%q", sec.BecauseSeedID, sec.BecauseSeedTitle, feed.BecauseSeedID, feed.BecauseSeedTitle)
	}
}

func TestMediaPersonalRowsStates(t *testing.T) {
	old := mediaPersonal
	t.Cleanup(func() { mediaPersonal = old })
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{}
	ctx := mediaCardContext{}

	mediaPersonal = struct {
		haveInput bool
		inputSig  uint64
		profile   mediaTasteProfile
		feed      mediaPersonalFeed
		feedSig   uint64
		loading   bool
		failed    bool
		at        time.Time
		req       uint64
		gen       uint64
	}{}
	rows := mediaPersonalRows(cfg, ctx)
	if len(rows) != 1 || rows[0].kind != mediaRowPicked || !strings.Contains(rows[0].empty, "train your picks") {
		t.Fatalf("no-signal rows = %+v, want Picked hint", rows)
	}

	mediaPersonal.profile = mediaTasteProfile{Terms: []mediaTasteTerm{{Term: "rust", Weight: 1}}, Active: true}
	mediaPersonal.loading = true
	rows = mediaPersonalRows(cfg, ctx)
	if len(rows) == 0 || rows[0].kind != mediaRowPicked || !strings.Contains(rows[0].empty, "Finding videos") {
		t.Fatalf("loading rows = %+v, want loading text", rows)
	}

	mediaPersonal.loading = false
	mediaPersonal.failed = true
	rows = mediaPersonalRows(cfg, ctx)
	if len(rows) == 0 || !strings.Contains(rows[0].empty, "did not load") {
		t.Fatalf("failed rows = %+v, want failure text", rows)
	}

	mediaPersonal.failed = false
	mediaPersonal.feed = mediaPersonalFeed{
		Candidates:       []VideoInfo{mediaTestYouTubeVideo(mediaTestVidID(1), "Rust compiler", "Alpha", mediaTestChannelA)},
		BecauseSeedID:    mediaTestVidID(90),
		BecauseSeedTitle: "Rust basics",
		Because:          []VideoInfo{mediaTestYouTubeVideo(mediaTestVidID(2), "Rust patterns", "Alpha", mediaTestChannelA)},
		ChannelID:        mediaTestChannelA,
		ChannelName:      "Alpha",
		Channel:          []VideoInfo{mediaTestYouTubeVideo(mediaTestVidID(3), "Rust news", "Alpha", mediaTestChannelA)},
	}
	mediaPersonal.profile = mediaTasteProfile{
		Terms:    []mediaTasteTerm{{Term: "rust", Weight: 1.0}},
		Channels: []mediaTasteChannel{{ID: mediaTestChannelA, Name: "Alpha", Weight: 1.0}},
		Active:   true,
	}
	rows = mediaPersonalRows(cfg, ctx)
	if len(rows) != 4 {
		t.Fatalf("rows = %d, want Picked + Because + More from + Tune: %+v", len(rows), rows)
	}
	if rows[0].kind != mediaRowPicked || len(rows[0].cards) != 1 {
		t.Fatalf("picked row = %+v", rows[0])
	}
	if rows[1].kind != mediaRowBecause || !strings.HasPrefix(rows[1].title, "Because you watched ") || rows[1].key != "because:"+mediaTestVidID(90) {
		t.Fatalf("because row = %+v", rows[1])
	}
	if rows[2].kind != mediaRowChannel || rows[2].title != "More from Alpha" || rows[2].key != "channel:"+mediaTestChannelA {
		t.Fatalf("channel row = %+v", rows[2])
	}
	if rows[1].cards[0].title == "" || rows[2].cards[0].title == "" {
		t.Fatal("personal cards lost their titles")
	}
	if rows[3].kind != mediaRowTune || len(rows[3].chips) != 1 || rows[3].chips[0] != mediaTuneRefresh {
		t.Fatalf("tune row = %+v, want only Refresh picks without hidden videos", rows[3])
	}
	cfg.Variables.Custom[mediaHiddenVideosKey] = []string{mediaTestVidID(5)}
	rows = mediaPersonalRows(cfg, ctx)
	if len(rows) != 4 || len(rows[3].chips) != 2 || rows[3].chips[1] != mediaTuneReset {
		t.Fatalf("tune row with hidden = %+v, want Refresh picks and Reset hidden picks", rows)
	}
	// Hiding every candidate explains how to bring picks back instead of
	// claiming the user is caught up.
	cfg.Variables.Custom[mediaHiddenVideosKey] = []string{mediaTestVidID(1), mediaTestVidID(2), mediaTestVidID(3), mediaTestVidID(4)}
	mediaPersonal.feed.Candidates = append(mediaPersonal.feed.Candidates,
		mediaTestYouTubeVideo(mediaTestVidID(4), "Rust tips", "Alpha", mediaTestChannelA))
	rows = mediaPersonalRows(cfg, ctx)
	if len(rows) == 0 || rows[0].kind != mediaRowPicked || !strings.Contains(rows[0].empty, "Reset hidden picks") {
		t.Fatalf("all-hidden rows = %+v, want a hint naming Reset hidden picks", rows)
	}
}

func TestMediaHiddenListParsingAndCap(t *testing.T) {
	cfg := &Config{}
	cfg.Variables.Custom = map[string]interface{}{
		mediaHiddenVideosKey: []interface{}{mediaTestVidID(1), "not-an-id", mediaTestVidID(1), mediaTestVidID(2)},
	}
	got := mediaHiddenVideosFromConfig(cfg)
	if len(got) != 2 || got[0] != mediaTestVidID(1) || got[1] != mediaTestVidID(2) {
		t.Fatalf("parsed hidden ids = %v", got)
	}
	set := mediaHiddenVideoSet(cfg)
	if !set[mediaTestVidID(1)] || !set[mediaTestVidID(2)] {
		t.Fatalf("hidden set = %v", set)
	}
	var list []string
	for i := 1; i <= mediaHiddenMax+5; i++ {
		list = mediaHiddenAdd(list, mediaTestVidID(i))
	}
	if len(list) != mediaHiddenMax {
		t.Fatalf("hidden list length = %d, want cap %d", len(list), mediaHiddenMax)
	}
	if list[len(list)-1] != mediaTestVidID(mediaHiddenMax+5) {
		t.Fatalf("newest hidden id = %s, want the last added", list[len(list)-1])
	}
	if list[0] != mediaTestVidID(6) {
		t.Fatalf("oldest hidden id = %s, want the sixth", list[0])
	}
	if got := mediaHiddenAdd(list, list[len(list)-1]); len(got) != len(list) {
		t.Fatal("adding an already hidden id grew the list")
	}
}

func TestMediaTasteQueryAndShortTitle(t *testing.T) {
	if got := mediaTasteQueryFromTitle("How the Transistor Really Works"); got != "transistor really" {
		t.Fatalf("query = %q, want first two meaningful words", got)
	}
	if got := mediaShortTitle("A very long title that should be cut here", 16); got != "A very long tit…" {
		t.Fatalf("short title = %q", got)
	}
	if got := mediaShortTitle("Short", 16); got != "Short" {
		t.Fatalf("short title changed = %q", got)
	}
}

func TestMediaRowCountLabelPicked(t *testing.T) {
	if got := mediaRowCountLabel(mediaRowPicked, 3); got != "3 picks" {
		t.Fatalf("picked count = %q, want 3 picks", got)
	}
	if got := mediaRowCountLabel(mediaRowPicked, 1); got != "1 pick" {
		t.Fatalf("picked count = %q, want 1 pick", got)
	}
}
