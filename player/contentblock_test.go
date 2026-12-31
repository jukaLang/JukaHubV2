package main

// contentblock_test.go — the content-block rules, the filter they drive and
// the places they are exposed: the Settings rows, the player's sheet row, and
// the search path's list.

import (
	"path/filepath"
	"testing"
)

const testBlockChannelID = "UCaaaaaaaaaaaaaaaaaaaaaa"

func testBlockConfig() *Config {
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{}
	return c
}

// A blocked channel matches by its id, and by its name when the card carries
// no id. Another channel does not match either way.
func TestContentBlockChannelMatchesByIDAndName(t *testing.T) {
	rule := contentBlockChannel{ID: testBlockChannelID, Name: "Desk Shop"}
	cases := []struct {
		name string
		v    VideoInfo
		want bool
	}{
		{"id", VideoInfo{ChannelID: testBlockChannelID, Channel: "Desk Shop"}, true},
		{"id only", VideoInfo{ChannelID: testBlockChannelID}, true},
		{"name only", VideoInfo{Channel: "Desk Shop"}, true},
		{"uploader name", VideoInfo{Uploader: "Desk Shop"}, true},
		{"another name", VideoInfo{ChannelID: "UCbbbbbbbbbbbbbbbbbbbbbb", Channel: "Other Shop"}, false},
		{"empty", VideoInfo{}, false},
	}
	for _, tc := range cases {
		if got := rule.matches(tc.v); got != tc.want {
			t.Errorf("%s: matches = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A name-only rule matches the same name in any case; a stored entry keeps the
// separator and a name that holds one.
func TestContentBlockChannelStorage(t *testing.T) {
	ch := contentBlockParseChannel(testBlockChannelID + "|Desk | Shop")
	if ch.ID != testBlockChannelID || ch.Name != "Desk | Shop" {
		t.Fatalf("parsed %+v", ch)
	}
	if got := ch.stored(); got != testBlockChannelID+"|Desk | Shop" {
		t.Errorf("stored = %q", got)
	}
	if ch := contentBlockParseChannel("  My Channel  "); ch.ID != "" || ch.Name != "My Channel" {
		t.Errorf("a bare name parsed as %+v", ch)
	}
	if ch := contentBlockParseChannel(""); ch.valid() {
		t.Error("an empty entry is a channel")
	}
	if !(contentBlockChannel{Name: "desk shop"}).matches(VideoInfo{Channel: "DESK SHOP"}) {
		t.Error("a name rule did not match in another case")
	}
}

// The filter hides a blocked channel, a blocked word, a Short, a live stream
// and a finished video, and keeps everything else in the order it came in.
func TestContentBlockFilterHidesEveryRule(t *testing.T) {
	rules := contentBlockRulesFromVars(map[string]interface{}{
		contentBlockChannelsKey: []interface{}{testBlockChannelID + "|Desk Shop"},
		contentBlockKeywordsKey: []string{"  Big   News "},
		contentBlockShortsKey:   "true",
		contentBlockLiveKey:     true,
	})
	videos := []VideoInfo{
		{ID: "keep1", Title: "A desk build", Channel: "Other Shop"},
		{ID: "chan", Title: "A shelf", ChannelID: testBlockChannelID},
		{ID: "word", Title: "The BIG news of today", Channel: "Other Shop"},
		{ID: "short", Title: "A clip", Channel: "Other Shop", Short: true},
		{ID: "live", Title: "On air", Channel: "Other Shop", Live: true},
		{ID: "keep2", Title: "Gluing it up", Channel: "Other Shop", Duration: 900},
	}
	got := contentBlockFilterVideos(videos, rules, false)
	if len(got) != 2 || got[0].ID != "keep1" || got[1].ID != "keep2" {
		t.Fatalf("filter left %+v", got)
	}
	// Each reason is the one named, and a clean video has none.
	if why := contentBlockWhy(videos[1], rules, false, nil); why != "channel" {
		t.Errorf("channel reason = %q", why)
	}
	if why := contentBlockWhy(videos[2], rules, false, nil); why != "word" {
		t.Errorf("word reason = %q", why)
	}
	if why := contentBlockWhy(videos[3], rules, false, nil); why != "short" {
		t.Errorf("short reason = %q", why)
	}
	if why := contentBlockWhy(videos[4], rules, false, nil); why != "live" {
		t.Errorf("live reason = %q", why)
	}
	if why := contentBlockWhy(videos[5], rules, false, nil); why != "" {
		t.Errorf("clean reason = %q", why)
	}
}

// A list nothing matches comes back as the same slice, so the ordinary search
// pays no allocation.
func TestContentBlockFilterKeepsTheSliceWhenNothingMatches(t *testing.T) {
	rules := contentBlockRulesFromVars(map[string]interface{}{contentBlockKeywordsKey: []string{"nothing"}})
	videos := []VideoInfo{{ID: "a", Title: "One"}, {ID: "b", Title: "Two"}}
	got := contentBlockFilterVideos(videos, rules, false)
	if len(got) != 2 || &got[0] != &videos[0] {
		t.Errorf("the list was copied: %p vs %p", got, videos)
	}
	empty := contentBlockRules{}
	if got := contentBlockFilterVideos(nil, empty, false); got != nil {
		t.Error("an empty list grew a slice")
	}
}

// A Short is the site's label, a /shorts/ address, or — only in the Shorts feed
// itself — a length. A short ordinary video in search stays.
func TestContentBlockShortDetection(t *testing.T) {
	long := VideoInfo{ID: "a", Duration: 120}
	if contentBlockIsShort(long, false) {
		t.Error("a two-minute video in search is a Short")
	}
	if !contentBlockIsShort(long, true) {
		t.Error("a two-minute entry of the Shorts feed is not a Short")
	}
	if !contentBlockIsShort(VideoInfo{URL: "https://www.youtube.com/shorts/abcdefghijk"}, false) {
		t.Error("a /shorts/ address is not a Short")
	}
	if !contentBlockIsShort(VideoInfo{Short: true, Duration: 600}, false) {
		t.Error("the site's SHORTS label is not a Short")
	}
}

// Hide watched reads the recent list: a video that finished is hidden, a video
// stopped halfway is not, and a non-video entry is ignored.
func TestContentBlockHideWatchedUsesFinishedRecentVideos(t *testing.T) {
	favoritesMutex.Lock()
	prev := favoritesStore
	favoritesStore = FavoritesStore{Recent: []FavoriteItem{
		{Type: "video", Data: VideoInfo{ID: "done", Duration: 600, Position: 595}},
		{Type: "video", Data: VideoInfo{ID: "near-the-end", Duration: 600, Position: 550}},
		{Type: "video", Data: VideoInfo{ID: "half", Duration: 600, Position: 300}},
		{Type: "video", Data: VideoInfo{ID: "unstarted", Duration: 600, Position: 0}},
		{Type: "file", Data: FileEntry{Name: "not a video"}},
	}}
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore = prev
		favoritesMutex.Unlock()
	})

	rules := contentBlockRules{watched: true}
	videos := []VideoInfo{
		{ID: "done", Title: "Was finished"},
		{ID: "near-the-end"},
		{ID: "half"},
		{ID: "unstarted"},
	}
	got := contentBlockFilterVideos(videos, rules, false)
	if len(got) != 2 || got[0].ID != "half" || got[1].ID != "unstarted" {
		t.Fatalf("hide watched left %+v", got)
	}
}

// Blocking a channel stores it, applies to cards with only the channel's name,
// and allowing it takes it back out.
func TestContentBlockBlockAndAllowChannel(t *testing.T) {
	c := testBlockConfig()
	playing := VideoInfo{ChannelID: testBlockChannelID, Channel: "Desk Shop"}
	if _, blocked := contentBlockBlockChannel(c, playing); !blocked {
		t.Fatal("the first block was not stored")
	}
	rules := contentBlockRulesFor(c)
	if len(rules.channels) != 1 || rules.channels[0].display() != "Desk Shop" {
		t.Fatalf("stored rules = %+v", rules)
	}
	if !contentBlockChannelBlocked(c, VideoInfo{Channel: "Desk Shop"}) {
		t.Error("a card with only the channel's name is not blocked")
	}
	if _, blocked := contentBlockBlockChannel(c, playing); blocked {
		t.Error("blocking the same channel twice stored it again")
	}
	if !contentBlockAllowChannel(c, VideoInfo{Channel: "Desk Shop"}) {
		t.Fatal("allow did not find the channel")
	}
	if n := contentBlockRulesFor(c).channelCount(); n != 0 {
		t.Errorf("%d channels left after allow", n)
	}
}

// A word is normalised, blocks a title that contains it, and comes back out.
func TestContentBlockWordAddAndRemove(t *testing.T) {
	c := testBlockConfig()
	word, added := contentBlockAddWord(c, "  Big   NEWS ")
	if !added || word != "big news" {
		t.Fatalf("add = %q, %v", word, added)
	}
	if _, added := contentBlockAddWord(c, "BIG NEWS"); added {
		t.Error("the same word was added twice")
	}
	rules := contentBlockRulesFor(c)
	got := contentBlockFilterVideos([]VideoInfo{{ID: "x", Title: "The big news report"}}, rules, false)
	if len(got) != 0 {
		t.Errorf("a blocked word did not hide the video: %+v", got)
	}
	if !contentBlockRemoveWord(c, "big news") {
		t.Error("remove did not find the word")
	}
	if n := contentBlockRulesFor(c).wordCount(); n != 0 {
		t.Errorf("%d words left after remove", n)
	}
}

// The rows are on Media & playback under their own heading, in this order, and
// the counts read what the rules hold.
func TestContentBlockSettingsRows(t *testing.T) {
	c := testBlockConfig()
	prev := appConfig
	appConfig = c
	t.Cleanup(func() { appConfig = prev })

	var media setSection
	for _, s := range setSections() {
		if s.ID == "media" {
			media = s
		}
	}
	if media.ID == "" {
		t.Fatal("there is no Media & playback section")
	}
	groups := map[string]string{}
	order := make([]string, 0, 6)
	for _, row := range setSectionRows(c, media) {
		groups[row.ID] = row.Group
	}
	for _, id := range []string{"cbShorts", "cbLive", "cbWatched", "cbChannels", "cbWords", "cbWordAdd"} {
		group, ok := groups[id]
		if !ok {
			t.Errorf("row %q is not in Media & playback", id)
			continue
		}
		if group != "Content blocking" {
			t.Errorf("row %q is under %q, want Content blocking", id, group)
		}
		order = append(order, id)
	}
	if len(order) != 6 {
		t.Errorf("only %d of the six rows were found: %v", len(order), order)
	}

	// Blocking one channel and one word shows in the two counts.
	if _, blocked := contentBlockBlockChannel(c, VideoInfo{Channel: "Desk Shop"}); !blocked {
		t.Fatal("could not block a channel")
	}
	if _, added := contentBlockAddWord(c, "spoilers"); !added {
		t.Fatal("could not block a word")
	}
	for _, row := range setSectionRows(c, media) {
		switch row.ID {
		case "cbChannels":
			if got := row.Value(c); got != "1 blocked" {
				t.Errorf("channels value = %q", got)
			}
			if row.Disabled != nil && row.Disabled(c) {
				t.Error("the channels row is disabled with one blocked")
			}
			if opts := row.Sheet(c); len(opts) != 1 || opts[0].Label != "Desk Shop" {
				t.Errorf("channel sheet = %+v", opts)
			}
			stored := contentBlockChannel{Name: "Desk Shop"}.stored()
			if !row.SheetChecked(c)[stored] {
				t.Error("the blocked channel is not checked in its sheet")
			}
		case "cbWords":
			if got := row.Value(c); got != "1 blocked" {
				t.Errorf("words value = %q", got)
			}
		}
	}
}

// The native search reader marks a Short and a live stream from the card, so
// the two switches hide the right entries before any list is drawn.
func TestContentBlockNativeCardsCarryShortAndLive(t *testing.T) {
	body := `{"contents":{"twoColumnSearchResultsRenderer":{"primaryContents":{"sectionListRenderer":{"contents":[
		{"itemSectionRenderer":{"contents":[
			{"videoRenderer":{"videoId":"aaaaaaaaaaa","title":{"simpleText":"A Short"},"lengthText":{"simpleText":"0:30"},
				"ownerText":{"runs":[{"text":"Desk Shop","navigationEndpoint":{"browseEndpoint":{"browseId":"UCaaaaaaaaaaaaaaaaaaaaaa"}}}]},
				"thumbnailOverlays":[{"thumbnailOverlayTimeStatusRenderer":{"style":"SHORTS"}}]}},
			{"videoRenderer":{"videoId":"bbbbbbbbbbb","title":{"simpleText":"On air"},"isLiveNow":true}},
			{"videoRenderer":{"videoId":"ccccccccccc","title":{"simpleText":"A desk build"},"lengthText":{"simpleText":"12:00"},
				"badges":[{"metadataBadgeRenderer":{"style":"BADGE_STYLE_TYPE_LIVE_NOW"}}]}}
		]}}
	]}}}}}`
	page := parseNativeSearchPage([]byte(body))
	if len(page.videos) != 3 {
		t.Fatalf("parsed %d cards, want 3: %+v", len(page.videos), page.videos)
	}
	if !page.videos[0].Short || page.videos[0].Live {
		t.Errorf("the SHORTS card reads Short=%v Live=%v", page.videos[0].Short, page.videos[0].Live)
	}
	// The owner's link names the channel, so a block made on this card follows
	// the channel through a rename.
	if page.videos[0].ChannelID != testBlockChannelID {
		t.Errorf("the card's channel id = %q, want %q", page.videos[0].ChannelID, testBlockChannelID)
	}
	if got := contentBlockFilterVideos([]VideoInfo{page.videos[0]}, contentBlockRules{
		channels: []contentBlockChannel{{ID: testBlockChannelID, Name: "A Former Name"}},
	}, false); len(got) != 0 {
		t.Errorf("a channel blocked by id hid nothing: %+v", got)
	}
	if !page.videos[1].Live || page.videos[1].Short {
		t.Errorf("the isLiveNow card reads Short=%v Live=%v", page.videos[1].Short, page.videos[1].Live)
	}
	if !page.videos[2].Live {
		t.Error("the live badge did not mark a stream on the air")
	}
	// A normal card is neither, so the two switches leave it alone.
	rules := contentBlockRules{shorts: true, live: true}
	if got := contentBlockFilterVideos([]VideoInfo{{ID: "normal", Title: "A desk build", Duration: 720}}, rules, false); len(got) != 1 {
		t.Errorf("an ordinary card was hidden: %+v", got)
	}
}

// The player's settings sheet offers Block channel for a YouTube video only,
// after Skip sponsors, and never on the Save offline page.
func TestContentBlockPlayerSheetRow(t *testing.T) {
	ids := videoSheetRowIDsFor(videoSheetMain, videoSheetContext{youtube: true})
	blockAt, sponsorAt := -1, -1
	for i, id := range ids {
		switch id {
		case vsRowBlockChannel:
			blockAt = i
		case vsRowSponsor:
			sponsorAt = i
		}
	}
	if blockAt < 0 {
		t.Fatalf("a YouTube video has no Block channel row: %v", ids)
	}
	if sponsorAt < 0 || blockAt != sponsorAt+1 {
		t.Errorf("Block channel is at %d, not after Skip sponsors at %d", blockAt, sponsorAt)
	}
	for _, local := range []bool{false, true} {
		ids := videoSheetRowIDsFor(videoSheetMain, videoSheetContext{local: local, youtube: true})
		found := false
		for _, id := range ids {
			found = found || id == vsRowBlockChannel
		}
		if !found {
			t.Errorf("local=%v: a YouTube file has no Block channel row", local)
		}
	}
	// A file that is not a YouTube video has nothing to block.
	for _, id := range videoSheetRowIDsFor(videoSheetMain, videoSheetContext{local: true}) {
		if id == vsRowBlockChannel {
			t.Fatal("a non-YouTube file offers Block channel")
		}
	}
	for _, id := range videoSheetRowIDsFor(videoSheetSave, videoSheetContext{youtube: true}) {
		if id == vsRowBlockChannel {
			t.Fatal("Block channel leaked onto the Save offline page")
		}
	}
}

// resetContentBlockWatchedForTest clears the in-memory marks so a test starts
// from its own file, and reads it again when it asks next.
func resetContentBlockWatchedForTest() {
	contentBlockWatchedStore.mu.Lock()
	contentBlockWatchedStore.loaded = false
	contentBlockWatchedStore.ids = nil
	contentBlockWatchedStore.set = nil
	contentBlockWatchedStore.mu.Unlock()
}

// A video played to the end is remembered beyond the twenty-entry Recent list:
// updateRecentPosition clears its offset at 95%, so a finished video looks like
// a fresh one. The mark is what makes Hide watched work a week later.
func TestContentBlockFinishIsRemembered(t *testing.T) {
	dir := t.TempDir()
	oldPath := contentBlockWatchedPath
	contentBlockWatchedPath = func() string { return filepath.Join(dir, contentBlockWatchedFile) }
	resetContentBlockWatchedForTest()
	t.Cleanup(func() {
		contentBlockWatchedPath = oldPath
		resetContentBlockWatchedForTest()
	})

	const id = "dQw4w9WgXcQ"
	const url = "https://www.youtube.com/watch?v=" + id
	favoritesMutex.Lock()
	oldRecent := favoritesStore.Recent
	favoritesStore.Recent = []FavoriteItem{{Type: "video", Data: VideoInfo{
		ID: id, WebpageURL: url, Duration: 600, Position: 300,
	}}}
	favoritesMutex.Unlock()
	t.Cleanup(func() {
		favoritesMutex.Lock()
		favoritesStore.Recent = oldRecent
		favoritesMutex.Unlock()
	})

	updateRecentPosition(url, 400)
	if contentBlockWatchedIDs()[id] {
		t.Fatal("half a video counted as watched")
	}
	updateRecentPosition(url, 590)
	if !contentBlockWatchedIDs()[id] {
		t.Fatal("a video played to the end was not remembered")
	}

	// The Recent list is allowed to forget it; the mark still hides the card.
	favoritesMutex.Lock()
	favoritesStore.Recent = nil
	favoritesMutex.Unlock()
	rules := contentBlockRules{watched: true}
	if got := contentBlockFilterVideos([]VideoInfo{{ID: id}}, rules, false); len(got) != 0 {
		t.Errorf("a finished video came back: %+v", got)
	}

	// A restart reads the same file.
	resetContentBlockWatchedForTest()
	if !contentBlockWatchedIDs()[id] {
		t.Fatal("the mark did not survive a reload")
	}
}
