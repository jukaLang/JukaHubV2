package main

// contentblock.go — Content blocking for the YouTube screens, the way
// SmartTube's content blocking works: hide Shorts, live streams and videos
// that were already finished, and block whole channels or words so their
// videos never appear in a list again.
//
// The rules are settings, not a session: they live in the user config under
// Custom keys, beside Skip sponsors, and a fresh install blocks nothing. A
// blocked channel is stored by its id when the card named one and by its name
// otherwise, so a card that carries only the uploader's name still matches.
// A word matches the lower-cased title or channel name, anywhere in it.
//
// Filtering happens once, when a list arrives (core.go, after the native
// search or yt-dlp answered), so a blocked video never becomes a card, is
// never queued and costs no thumbnail fetch. A rule that changes while a list
// is on screen re-filters every video list already held (contentBlockApplyNow),
// which is why blocking a channel from the player makes its other videos leave
// the grid at once.
//
// "Hide watched" reads the same recent list Continue watching is built from:
// a video counts as watched when 90% of it played, or when the end is within
// a minute. Finishing also leaves a mark of its own: playback clears the resume
// offset at 95% (favorites.go), so a finished video would otherwise look like
// one that never started, and the Recent list holds only twenty entries. A
// capped list of finished ids is kept in watched-videos.json and hidden
// together with those entries.
//
// What is on screen to block: the player's settings sheet asks this file for
// the channel of the video playing (contentBlockVideoOnScreen). It reads the
// queue entry or the recent list first, and the watch page's own answer —
// fetched in the background and cached — when neither named the channel.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// The Custom keys the rules live in, and what the lists may hold.
const (
	contentBlockChannelsKey = "contentBlockChannels"
	contentBlockKeywordsKey = "contentBlockKeywords"
	contentBlockShortsKey   = "contentBlockHideShorts"
	contentBlockLiveKey     = "contentBlockHideLive"
	contentBlockWatchedKey  = "contentBlockHideWatched"

	// contentBlockMaxChannels and contentBlockMaxKeywords bound the stored
	// lists: a hand-edited config must not make every list scan thousands of
	// entries.
	contentBlockMaxChannels = 200
	contentBlockMaxKeywords = 200
	// contentBlockWordMax is the longest blocked word, in characters.
	contentBlockWordMax = 60
	// contentBlockShortsFeedMax is the length past which an entry of the
	// Shorts feed is not a Short: Shorts run up to three minutes.
	contentBlockShortsFeedMax = 180.0
)

// contentBlockChannel is one blocked channel: the id when a card carried it,
// the name always when one was known.
type contentBlockChannel struct {
	ID   string
	Name string
}

// stored is the string kept in the config: "id|name", with either side empty
// when it was not known. The separator is the first "|", so a name that holds
// one keeps it.
func (ch contentBlockChannel) stored() string {
	id := strings.TrimSpace(ch.ID)
	name := strings.TrimSpace(ch.Name)
	if id == "" && name == "" {
		return ""
	}
	return id + "|" + name
}

// display names the channel to the user: its name, else its id.
func (ch contentBlockChannel) display() string {
	if name := strings.TrimSpace(ch.Name); name != "" {
		return name
	}
	return strings.TrimSpace(ch.ID)
}

// valid reports a channel that can be stored and matched.
func (ch contentBlockChannel) valid() bool {
	return strings.TrimSpace(ch.ID) != "" || strings.TrimSpace(ch.Name) != ""
}

// matches reports whether a card belongs to this channel. An id match wins;
// the name is the fallback for a card whose channel id the list did not carry.
func (ch contentBlockChannel) matches(v VideoInfo) bool {
	if !ch.valid() {
		return false
	}
	if id := strings.TrimSpace(ch.ID); id != "" && strings.EqualFold(strings.TrimSpace(v.ChannelID), id) {
		return true
	}
	name := strings.TrimSpace(ch.Name)
	if name == "" {
		return false
	}
	got := strings.TrimSpace(v.Channel)
	if got == "" {
		got = strings.TrimSpace(v.Uploader)
	}
	return got != "" && strings.EqualFold(got, name)
}

// contentBlockChannelFromVideo is the channel a card names, by id when it is
// a real channel id and by name in every case it has one.
func contentBlockChannelFromVideo(v VideoInfo) contentBlockChannel {
	name := strings.TrimSpace(v.Channel)
	if name == "" {
		name = strings.TrimSpace(v.Uploader)
	}
	id := strings.TrimSpace(v.ChannelID)
	if !ytChannelIDValid(id) {
		id = ""
	}
	return contentBlockChannel{ID: id, Name: name}
}

// contentBlockParseChannel reads one stored entry. A bare channel id (a config
// hand-edited to the short form) is an id; anything else is "id|name".
func contentBlockParseChannel(raw string) contentBlockChannel {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return contentBlockChannel{}
	}
	if at := strings.IndexByte(raw, '|'); at >= 0 {
		return contentBlockChannel{ID: strings.TrimSpace(raw[:at]), Name: strings.TrimSpace(raw[at+1:])}
	}
	if ytChannelIDValid(raw) {
		return contentBlockChannel{ID: raw}
	}
	return contentBlockChannel{Name: raw}
}

// contentBlockRules is one reading of the settings.
type contentBlockRules struct {
	channels []contentBlockChannel
	words    []string
	shorts   bool
	live     bool
	watched  bool
}

// empty reports settings that hide nothing, so a list can skip the work.
func (r contentBlockRules) empty() bool {
	return len(r.channels) == 0 && len(r.words) == 0 && !r.shorts && !r.live && !r.watched
}

// contentBlockChannelCount and contentBlockWordCount are the settings rows'
// readings.
func (r contentBlockRules) channelCount() int { return len(r.channels) }
func (r contentBlockRules) wordCount() int    { return len(r.words) }

// contentBlockList reads a stored list in either shape a config produces: the
// []string this session wrote, or the []interface{} a reload leaves.
func contentBlockList(value interface{}) []string {
	switch list := value.(type) {
	case []string:
		return list
	case []interface{}:
		out := make([]string, 0, len(list))
		for _, item := range list {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// contentBlockWord normalises a blocked word: trimmed, lower-cased, its runs
// of spaces collapsed, and capped. "" is not a word.
func contentBlockWord(raw string) string {
	word := strings.ToLower(strings.Join(strings.Fields(raw), " "))
	if word == "" {
		return ""
	}
	runes := []rune(word)
	if len(runes) > contentBlockWordMax {
		word = strings.TrimSpace(string(runes[:contentBlockWordMax]))
	}
	return word
}

// contentBlockRulesFromVars reads the rules from a Custom map: the live one on
// the main thread, or the snapshot a search worker was handed.
func contentBlockRulesFromVars(vars map[string]interface{}) contentBlockRules {
	r := contentBlockRules{
		shorts:  coerceBool(vars[contentBlockShortsKey]),
		live:    coerceBool(vars[contentBlockLiveKey]),
		watched: coerceBool(vars[contentBlockWatchedKey]),
	}
	seenChannels := map[string]bool{}
	for _, raw := range contentBlockList(vars[contentBlockChannelsKey]) {
		ch := contentBlockParseChannel(raw)
		key := strings.ToLower(ch.stored())
		if !ch.valid() || seenChannels[key] {
			continue
		}
		seenChannels[key] = true
		r.channels = append(r.channels, ch)
		if len(r.channels) >= contentBlockMaxChannels {
			break
		}
	}
	seenWords := map[string]bool{}
	for _, raw := range contentBlockList(vars[contentBlockKeywordsKey]) {
		word := contentBlockWord(raw)
		if word == "" || seenWords[word] {
			continue
		}
		seenWords[word] = true
		r.words = append(r.words, word)
		if len(r.words) >= contentBlockMaxKeywords {
			break
		}
	}
	return r
}

// contentBlockRulesFor is the rules a config sets. Main thread: it reads the
// live Custom map. Workers take a snapshot and use contentBlockRulesFromVars.
func contentBlockRulesFor(c *Config) contentBlockRules {
	if c == nil {
		return contentBlockRules{}
	}
	return contentBlockRulesFromVars(c.Variables.Custom)
}

// contentBlockShortsHidden is the Shorts switch alone, for draw paths that run
// every frame (the tab strip) and must not build the whole rule set.
func contentBlockShortsHidden() bool {
	if appConfig == nil {
		return false
	}
	return coerceBool(appConfig.Variables.Custom[contentBlockShortsKey])
}

// contentBlockWriteRules stores the rules and saves them with the config. The
// caller decides what to say and when to re-filter.
func contentBlockWriteRules(c *Config, r contentBlockRules) {
	if c == nil {
		return
	}
	if c.Variables.Custom == nil {
		c.Variables.Custom = map[string]interface{}{}
	}
	channels := make([]string, 0, len(r.channels))
	for _, ch := range r.channels {
		if stored := ch.stored(); stored != "" {
			channels = append(channels, stored)
		}
	}
	words := make([]string, 0, len(r.words))
	for _, word := range r.words {
		if w := contentBlockWord(word); w != "" {
			words = append(words, w)
		}
	}
	c.Variables.Custom[contentBlockChannelsKey] = channels
	c.Variables.Custom[contentBlockKeywordsKey] = words
	c.Variables.Custom[contentBlockShortsKey] = boolString(r.shorts)
	c.Variables.Custom[contentBlockLiveKey] = boolString(r.live)
	c.Variables.Custom[contentBlockWatchedKey] = boolString(r.watched)
	syncVariableOverrides(c)
}

// ── Filtering ────────────────────────────────────────────────────────────

// contentBlockFilterVideos returns videos without the ones the rules hide.
// shortsFeed says the list is the Shorts feed itself, where a length is the
// signal for an entry the site did not label. The same slice comes back when
// nothing was removed, so the common case allocates nothing.
func contentBlockFilterVideos(videos []VideoInfo, r contentBlockRules, shortsFeed bool) []VideoInfo {
	if len(videos) == 0 || r.empty() {
		return videos
	}
	var watched map[string]bool
	if r.watched {
		watched = contentBlockWatchedIDs()
	}
	out := make([]VideoInfo, 0, len(videos))
	for _, v := range videos {
		if contentBlockWhy(v, r, shortsFeed, watched) != "" {
			continue
		}
		out = append(out, v)
	}
	if len(out) == len(videos) {
		return videos
	}
	return out
}

// contentBlockWhy says which rule hides a card, "" when none does. The word is
// for the log and the tests; the list only needs truth.
func contentBlockWhy(v VideoInfo, r contentBlockRules, shortsFeed bool, watched map[string]bool) string {
	switch {
	case r.live && contentBlockIsLive(v):
		return "live"
	case r.shorts && contentBlockIsShort(v, shortsFeed):
		return "short"
	}
	if r.watched && watched != nil {
		if key := contentBlockVideoKey(v); key != "" && watched[key] {
			return "watched"
		}
	}
	for _, ch := range r.channels {
		if ch.matches(v) {
			return "channel"
		}
	}
	if len(r.words) > 0 {
		text := contentBlockHaystack(v)
		for _, word := range r.words {
			if word != "" && strings.Contains(text, word) {
				return "word"
			}
		}
	}
	return ""
}

// contentBlockHaystack is what a blocked word is looked for in: the title and
// the channel's name, lower-cased and space-collapsed.
func contentBlockHaystack(v VideoInfo) string {
	channel := strings.TrimSpace(v.Channel)
	if channel == "" {
		channel = strings.TrimSpace(v.Uploader)
	}
	return strings.ToLower(strings.Join(strings.Fields(v.Title+" "+channel), " "))
}

// contentBlockIsLive reports a stream that is on the air now.
func contentBlockIsLive(v VideoInfo) bool {
	if v.Live {
		return true
	}
	return strings.Contains(strings.ToLower(v.GetURL()), "youtube.com/live/")
}

// contentBlockIsShort reports a Short: the site's own label first, the address
// second, and — only inside the Shorts feed, where every entry is one — a
// length. A short clip in a normal search is not a Short.
func contentBlockIsShort(v VideoInfo, shortsFeed bool) bool {
	if v.Short {
		return true
	}
	if strings.Contains(strings.ToLower(v.GetURL()), "/shorts/") {
		return true
	}
	return shortsFeed && v.Duration > 0 && v.Duration <= contentBlockShortsFeedMax
}

// contentBlockVideoKey is the id a watched video is remembered by.
func contentBlockVideoKey(v VideoInfo) string {
	if id := strings.TrimSpace(v.ID); id != "" {
		return id
	}
	return youtubeVideoID(v.GetURL())
}

// contentBlockWatchedDone reports a recent entry that finished: most of it
// played, or its last minute is all that is left.
func contentBlockWatchedDone(v VideoInfo) bool {
	if v.Duration <= 0 || v.Position <= 0 {
		return false
	}
	return v.Position >= v.Duration*0.9 || v.Position >= v.Duration-60
}

// Finished videos are remembered beyond the Recent list. The list keeps twenty
// entries and playback zeroes the offset at 95%, so neither can answer "was
// this finished?" a week later; the mark below is written once per video at
// that same 95% line.
const (
	// contentBlockWatchedFile sits in the data directory beside the other
	// small stores. A backup copies the data directory, so the list travels
	// with the card.
	contentBlockWatchedFile = "watched-videos.json"
	// contentBlockWatchedMax bounds the list: the newest 500 finished videos
	// answer the watched question, and an old one is simply not hidden.
	contentBlockWatchedMax = 500
	// contentBlockWatchedFileMax is the largest list the app will read back.
	contentBlockWatchedFileMax = 64 << 10
)

// contentBlockWatchedPath is a variable so the suite can keep its playback out
// of the developer's real data directory (testmain_test.go).
var contentBlockWatchedPath = func() string {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return ""
	}
	return filepath.Join(dir, contentBlockWatchedFile)
}

var contentBlockWatchedStore struct {
	mu     sync.Mutex
	loaded bool
	ids    []string // newest first
	set    map[string]bool
}

// contentBlockWatchedLoadLocked reads the file once. A missing or damaged
// file is an empty list, never an error the list has to wait for.
func contentBlockWatchedLoadLocked() {
	if contentBlockWatchedStore.loaded {
		return
	}
	contentBlockWatchedStore.loaded = true
	contentBlockWatchedStore.set = map[string]bool{}
	path := contentBlockWatchedPath()
	if path == "" {
		return
	}
	data, err := os.ReadFile(path)
	if err != nil || len(data) == 0 || len(data) > contentBlockWatchedFileMax {
		return
	}
	var ids []string
	if json.Unmarshal(data, &ids) != nil {
		return
	}
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || len(id) > 32 || contentBlockWatchedStore.set[id] {
			continue
		}
		contentBlockWatchedStore.set[id] = true
		contentBlockWatchedStore.ids = append(contentBlockWatchedStore.ids, id)
		if len(contentBlockWatchedStore.ids) >= contentBlockWatchedMax {
			break
		}
	}
}

// contentBlockNoteWatched marks a video finished. updateRecentPosition calls it
// when playback crosses 95%, so the file is written at most once per video; a
// title played to its end a second time is already in the set.
func contentBlockNoteWatched(url string) {
	id := youtubeVideoID(url)
	if id == "" {
		return
	}
	contentBlockWatchedStore.mu.Lock()
	contentBlockWatchedLoadLocked()
	if contentBlockWatchedStore.set[id] {
		contentBlockWatchedStore.mu.Unlock()
		return
	}
	ids := append([]string{id}, contentBlockWatchedStore.ids...)
	if len(ids) > contentBlockWatchedMax {
		ids = ids[:contentBlockWatchedMax]
	}
	contentBlockWatchedStore.ids = ids
	contentBlockWatchedStore.set[id] = true
	path := contentBlockWatchedPath()
	data, _ := json.Marshal(ids)
	contentBlockWatchedStore.mu.Unlock()
	if path == "" {
		return
	}
	if err := AtomicWrite(path, data, 0644); err != nil {
		logWarn("contentblock", "saving watched videos: %v", err)
	}
}

// contentBlockWatchedIDs is the set of video ids that finished: the marks
// written at the end of playback plus the recent entries whose offset says
// most of the video played (which covers a video finished by an older build).
func contentBlockWatchedIDs() map[string]bool {
	set := map[string]bool{}
	contentBlockWatchedStore.mu.Lock()
	contentBlockWatchedLoadLocked()
	for id := range contentBlockWatchedStore.set {
		set[id] = true
	}
	contentBlockWatchedStore.mu.Unlock()
	favoritesMutex.Lock()
	defer favoritesMutex.Unlock()
	for _, item := range favoritesStore.Recent {
		if item.Type != "video" {
			continue
		}
		v, ok := item.Data.(VideoInfo)
		if !ok || !contentBlockWatchedDone(v) {
			continue
		}
		if id := contentBlockVideoKey(v); id != "" {
			set[id] = true
		}
	}
	return set
}

// ── Changing the rules ───────────────────────────────────────────────────

// contentBlockChannelBlocked reports whether the video's channel is blocked.
func contentBlockChannelBlocked(c *Config, v VideoInfo) bool {
	if !contentBlockChannelFromVideo(v).valid() {
		return false
	}
	for _, ch := range contentBlockRulesFor(c).channels {
		if ch.matches(v) {
			return true
		}
	}
	return false
}

// contentBlockBlockChannel blocks the channel of v and re-filters the lists on
// screen. It answers the channel's name and whether a new block was stored: a
// channel already blocked answers false, so the press can say so.
func contentBlockBlockChannel(c *Config, v VideoInfo) (string, bool) {
	ch := contentBlockChannelFromVideo(v)
	if c == nil || !ch.valid() {
		return ch.display(), false
	}
	r := contentBlockRulesFor(c)
	for _, other := range r.channels {
		if other.matches(v) {
			return ch.display(), false
		}
	}
	r.channels = append([]contentBlockChannel{ch}, r.channels...)
	if len(r.channels) > contentBlockMaxChannels {
		r.channels = r.channels[:contentBlockMaxChannels]
	}
	contentBlockWriteRules(c, r)
	contentBlockApplyNow(c)
	return ch.display(), true
}

// contentBlockAllowChannel unblocks the channel v belongs to, and re-filters
// nothing: a hidden video comes back with the next fetch of its list.
func contentBlockAllowChannel(c *Config, v VideoInfo) bool {
	if c == nil {
		return false
	}
	r := contentBlockRulesFor(c)
	keep := make([]contentBlockChannel, 0, len(r.channels))
	removed := false
	for _, ch := range r.channels {
		if ch.matches(v) {
			removed = true
			continue
		}
		keep = append(keep, ch)
	}
	if !removed {
		return false
	}
	r.channels = keep
	contentBlockWriteRules(c, r)
	return true
}

// contentBlockRemoveChannelKey removes one stored entry, which is what the
// settings sheet's list hands back.
func contentBlockRemoveChannelKey(c *Config, stored string) bool {
	if c == nil || strings.TrimSpace(stored) == "" {
		return false
	}
	r := contentBlockRulesFor(c)
	key := strings.ToLower(strings.TrimSpace(stored))
	keep := make([]contentBlockChannel, 0, len(r.channels))
	removed := false
	for _, ch := range r.channels {
		if strings.ToLower(ch.stored()) == key {
			removed = true
			continue
		}
		keep = append(keep, ch)
	}
	if !removed {
		return false
	}
	r.channels = keep
	contentBlockWriteRules(c, r)
	return true
}

// contentBlockAddWord blocks a word, answering the stored form and whether it
// was new.
func contentBlockAddWord(c *Config, raw string) (string, bool) {
	word := contentBlockWord(raw)
	if c == nil || word == "" {
		return word, false
	}
	r := contentBlockRulesFor(c)
	for _, have := range r.words {
		if have == word {
			return word, false
		}
	}
	r.words = append([]string{word}, r.words...)
	if len(r.words) > contentBlockMaxKeywords {
		r.words = r.words[:contentBlockMaxKeywords]
	}
	contentBlockWriteRules(c, r)
	contentBlockApplyNow(c)
	return word, true
}

// contentBlockRemoveWord unblocks one word.
func contentBlockRemoveWord(c *Config, raw string) bool {
	word := contentBlockWord(raw)
	if c == nil || word == "" {
		return false
	}
	r := contentBlockRulesFor(c)
	keep := make([]string, 0, len(r.words))
	removed := false
	for _, have := range r.words {
		if have == word {
			removed = true
			continue
		}
		keep = append(keep, have)
	}
	if !removed {
		return false
	}
	r.words = keep
	contentBlockWriteRules(c, r)
	return true
}

// contentBlockApplyNow filters every video list the config already holds, so a
// rule that just changed takes effect on the screen it is on. Main thread.
func contentBlockApplyNow(c *Config) {
	if c == nil {
		return
	}
	r := contentBlockRulesFor(c)
	if r.empty() {
		return
	}
	for key, value := range c.Variables.Custom {
		if videos, ok := value.([]VideoInfo); ok {
			c.Variables.Custom[key] = contentBlockFilterVideos(videos, r, key == mediaShortsVar)
		}
	}
	if currentSceneIndex >= 0 && currentSceneIndex < len(c.Scenes) {
		if videos, ok := getSceneVideos(c, c.Scenes[currentSceneIndex]); ok && focusedResultIndex >= len(videos) {
			focusedResultIndex = len(videos) - 1
			resetResultActions()
		}
	}
	// The Shorts tab is the one list that has no reason to exist while Shorts
	// are hidden; the other screens stay and say nothing, as they should.
	if r.shorts && mediaHub.tab == mediaTabShorts {
		mediaHubSelectTab(c, mediaTabForYou, false)
	}
}

// ── Settings rows (setmodel.go, Media & playback) ────────────────────────

// contentBlockSettingsRows are the Content blocking rows. They are placed
// under their own heading by setplan.go.
func contentBlockSettingsRows() []setRow {
	return []setRow{
		{
			ID: "cbShorts", Label: "Hide Shorts", Kind: setKindToggle,
			Detail: func(c *Config) string {
				if contentBlockRulesFor(c).shorts {
					return "Short videos stay out of every list, and the Shorts tab is gone"
				}
				return "Take the short vertical videos out of search, Trending and feeds"
			},
			Get: func(c *Config) bool { return contentBlockRulesFor(c).shorts },
			Set: func(c *Config, on bool) {
				r := contentBlockRulesFor(c)
				r.shorts = on
				contentBlockWriteRules(c, r)
				contentBlockApplyNow(c)
				setToast("Hide Shorts: " + setOnOff(on))
			},
		},
		{
			ID: "cbLive", Label: "Hide live streams", Kind: setKindToggle,
			Detail: func(c *Config) string {
				if contentBlockRulesFor(c).live {
					return "Streams on the air now are hidden; their replays still show"
				}
				return "Take streamed videos out of search, Trending and feeds"
			},
			Get: func(c *Config) bool { return contentBlockRulesFor(c).live },
			Set: func(c *Config, on bool) {
				r := contentBlockRulesFor(c)
				r.live = on
				contentBlockWriteRules(c, r)
				contentBlockApplyNow(c)
				setToast("Hide live streams: " + setOnOff(on))
			},
		},
		{
			ID: "cbWatched", Label: "Hide watched videos", Kind: setKindToggle,
			Detail: func(c *Config) string {
				if contentBlockRulesFor(c).watched {
					return "Videos you finished stay out of lists; Continue watching keeps your place"
				}
				return "Take videos you finished out of search, Trending and feeds"
			},
			Get: func(c *Config) bool { return contentBlockRulesFor(c).watched },
			Set: func(c *Config, on bool) {
				r := contentBlockRulesFor(c)
				r.watched = on
				contentBlockWriteRules(c, r)
				contentBlockApplyNow(c)
				setToast("Hide watched videos: " + setOnOff(on))
			},
		},
		{
			ID: "cbChannels", Label: "Blocked channels", Kind: setKindChoice,
			Detail: func(c *Config) string {
				if contentBlockRulesFor(c).channelCount() == 0 {
					return "None yet — block one from a video: Settings sheet → Block channel"
				}
				return "A on the list; A on a channel allows it again"
			},
			Options: func(c *Config) []setOption { return contentBlockChannelOptions(c) },
			Current: func(*Config) int { return -1 },
			Value: func(c *Config) string {
				return fmt.Sprintf("%d blocked", contentBlockRulesFor(c).channelCount())
			},
			Disabled: func(c *Config) bool { return contentBlockRulesFor(c).channelCount() == 0 },
			Sheet:    func(c *Config) []setOption { return contentBlockChannelOptions(c) },
			SheetChecked: func(c *Config) map[string]bool {
				checked := map[string]bool{}
				for _, ch := range contentBlockRulesFor(c).channels {
					checked[ch.stored()] = true
				}
				return checked
			},
			SheetToggle: func(c *Config, value string) {
				ch := contentBlockParseChannel(value)
				if contentBlockRemoveChannelKey(c, value) {
					setToast("Videos from " + setOr(ch.display(), "that channel") + " are back")
				}
			},
			SheetTitle: "Blocked channels",
			SheetNote:  "A allows a channel again · the list stays open",
		},
		{
			ID: "cbWords", Label: "Blocked words", Kind: setKindChoice,
			Detail: func(c *Config) string {
				if contentBlockRulesFor(c).wordCount() == 0 {
					return "None yet — block one with the row below"
				}
				return "A on the list; A on a word allows it again"
			},
			Options: func(c *Config) []setOption { return contentBlockWordOptions(c) },
			Current: func(*Config) int { return -1 },
			Value: func(c *Config) string {
				return fmt.Sprintf("%d blocked", contentBlockRulesFor(c).wordCount())
			},
			Disabled: func(c *Config) bool { return contentBlockRulesFor(c).wordCount() == 0 },
			Sheet:    func(c *Config) []setOption { return contentBlockWordOptions(c) },
			SheetChecked: func(c *Config) map[string]bool {
				checked := map[string]bool{}
				for _, word := range contentBlockRulesFor(c).words {
					checked[word] = true
				}
				return checked
			},
			SheetToggle: func(c *Config, value string) {
				if contentBlockRemoveWord(c, value) {
					setToast("“" + value + "” no longer hides videos")
				}
			},
			SheetTitle: "Blocked words",
			SheetNote:  "A allows a word again · the list stays open",
		},
		{
			ID: "cbWordAdd", Label: "Block a word", Kind: setKindAction,
			Detail: setStatic("A video whose title or channel contains it is hidden"),
			Value:  setStatic("Add"),
			Open: func(c *Config) {
				osPromptOpen("Block a word", "e.g. spoilers, clickbait", "Block", "", contentBlockWordMax, func(typed string) {
					word, added := contentBlockAddWord(c, typed)
					if word == "" {
						ShowToast("Type a word to block", ToastKindWarning)
						return
					}
					if !added {
						setToast("“" + word + "” is blocked already")
						return
					}
					ShowToast("Blocked “"+word+"” — matching videos are hidden", ToastKindSuccess)
				})
			},
		},
	}
}

// contentBlockChannelOptions is the settings sheet's list of blocked channels.
func contentBlockChannelOptions(c *Config) []setOption {
	rules := contentBlockRulesFor(c)
	out := make([]setOption, 0, len(rules.channels))
	for _, ch := range rules.channels {
		note := "A allows this channel again"
		if id := strings.TrimSpace(ch.ID); id != "" && ch.Name != "" {
			note = id + " · " + note
		}
		out = append(out, setOption{Value: ch.stored(), Label: ch.display(), Note: note})
	}
	return out
}

// contentBlockWordOptions is the settings sheet's list of blocked words.
func contentBlockWordOptions(c *Config) []setOption {
	rules := contentBlockRulesFor(c)
	out := make([]setOption, 0, len(rules.words))
	for _, word := range rules.words {
		out = append(out, setOption{Value: word, Label: word, Note: "Matches the title or channel · A allows it again"})
	}
	return out
}

// ── The player's sheet ───────────────────────────────────────────────────

// contentBlockVideoOnScreen is the video the player is showing, with its
// channel when anything knows it. The queue entry and the recent list are
// asked first; the watch page's cached answer fills in the rest, and a page
// that was never read is asked for in the background so the row can name the
// channel a moment later. Main thread.
func contentBlockVideoOnScreen() (VideoInfo, bool) {
	page := strings.TrimSpace(videoCurrentPageURL())
	id := youtubeVideoID(page)
	if page == "" || id == "" {
		return VideoInfo{}, false
	}
	v := VideoInfo{ID: id, URL: page, WebpageURL: page}
	if playbackQueue.index >= 0 && playbackQueue.index < len(playbackQueue.videos) {
		if entry := playbackQueue.videos[playbackQueue.index]; sameMediaPage(entry.GetURL(), page) {
			v = entry
		}
	}
	if strings.TrimSpace(v.Channel) == "" {
		favoritesMutex.Lock()
		for _, item := range favoritesStore.Recent {
			if item.Type != "video" {
				continue
			}
			entry, ok := item.Data.(VideoInfo)
			if !ok || !sameMediaPage(entry.GetURL(), page) {
				continue
			}
			if strings.TrimSpace(entry.Channel) != "" || strings.TrimSpace(entry.ChannelID) != "" {
				v.Channel, v.ChannelID = entry.Channel, entry.ChannelID
			}
			if strings.TrimSpace(v.Uploader) == "" {
				v.Uploader = entry.Uploader
			}
			break
		}
		favoritesMutex.Unlock()
	}
	if contentBlockChannelFromVideo(v).valid() {
		return v, true
	}
	if extras := ytExtrasPeek(id); extras != nil && extras.infoState == ytLoaded {
		if v.Channel == "" {
			v.Channel = extras.info.Channel
		}
		if v.ChannelID == "" {
			v.ChannelID = extras.info.ChannelID
		}
		return v, true
	}
	// The page was never read: ask for it once. The answer names the channel,
	// and the sheet's row shows the name on its next frame.
	ytRequestInfo(id)
	return v, true
}

// videoBlockChannelRowLabel is the sheet's row for the video playing.
func videoBlockChannelRowLabel() string {
	v, ok := contentBlockVideoOnScreen()
	if !ok {
		return "Block channel: Not a YouTube video"
	}
	name := contentBlockChannelFromVideo(v).display()
	if name == "" {
		return "Block channel: Reading the channel…"
	}
	if contentBlockChannelBlocked(appConfig, v) {
		return "Allow channel: " + name
	}
	return "Block channel: " + name
}

// videoBlockChannelRowSummary is the quiet line under the sheet while the row
// is selected.
func videoBlockChannelRowSummary() string {
	v, ok := contentBlockVideoOnScreen()
	if !ok {
		return "Only a YouTube video has a channel to block"
	}
	if contentBlockChannelBlocked(appConfig, v) {
		return "The channel is blocked; its videos come back with the next list"
	}
	return "Hides every video from this channel in search, Trending and Shorts"
}

// videoBlockChannelToggle blocks the video's channel, or allows it again when
// it is blocked already.
func videoBlockChannelToggle() {
	v, ok := contentBlockVideoOnScreen()
	if !ok {
		ShowToast("Only a YouTube video has a channel to block", ToastKindInfo)
		return
	}
	if contentBlockChannelBlocked(appConfig, v) {
		name := contentBlockChannelFromVideo(v).display()
		if contentBlockAllowChannel(appConfig, v) {
			ShowToast("Videos from "+setOr(name, "this channel")+" are back", ToastKindSuccess)
			return
		}
	}
	name, blocked := contentBlockBlockChannel(appConfig, v)
	if !blocked {
		ShowToast("The channel is not named yet — try again in a moment", ToastKindInfo)
		return
	}
	ShowToast("Blocked "+setOr(name, "this channel")+" — its videos are hidden from your YouTube lists", ToastKindSuccess)
}
