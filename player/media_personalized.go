package main

// media_personalized.go — the taste model behind For you.
//
// Nothing here needs a YouTube account. The feed learns from what the user
// already does on this device: the videos they played (Favorites' Recent
// timeline), the videos they saved, the channels they subscribed to and the
// words they searched for. A profile of terms, channels and seed videos is
// built from those signals; related videos, channel uploads and topic searches
// are fetched in the background, then ranked locally with a channel-diversity
// penalty. The result is rows: Picked for you, Because you watched <seed>,
// More from <channel> and More about <topic>.
//
// "Not interested" hides one video from the picks and "Don't recommend this
// channel" hides that channel from them and from the signals the profile
// learns from. Both lists live in the user config (media_hidden_videos and
// media_hidden_channels) beside the recent searches.
//
// Threading: mediaPersonal is only touched on the main thread. A fetch copies
// the profile, runs on its own goroutine, and hands its raw candidates back
// with tbxPost; a newer request (req mismatch) is dropped. Ranking and row
// building stay pure functions so they can be tested without SDL or network.

import (
	"context"
	"math"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
)

const (
	// The feed's own chip labels on the "Tune your feed" row.
	mediaTuneRefresh = "Refresh picks"
	mediaTuneReset   = "Reset hidden picks"
	// mediaHiddenVideosKey stores the videos marked "Not interested" and
	// mediaHiddenChannelsKey the channels marked "Don't recommend this
	// channel".
	mediaHiddenVideosKey   = "media_hidden_videos"
	mediaHiddenChannelsKey = "media_hidden_channels"
	// mediaHiddenMax bounds each hidden list; the oldest entry leaves first.
	mediaHiddenMax = 60
	// mediaPersonalRefreshAfter is how long a fetched feed stays fresh.
	mediaPersonalRefreshAfter = 20 * time.Minute
	// mediaPersonalFailedRetry is how long a failed fetch waits before retrying.
	mediaPersonalFailedRetry = 2 * time.Minute
	// mediaPersonalTimeout bounds one feed fetch.
	mediaPersonalTimeout = 30 * time.Second
	// Taste profile bounds.
	mediaTasteMaxTerms      = 24
	mediaTasteMaxChannels   = 8
	mediaTasteMaxSeeds      = 4
	mediaTasteFetchSeeds    = 2
	mediaTasteFetchQueries  = 2
	mediaTasteFetchChannels = 2
	// Ranking constants: a channel match matters more than one title word,
	// and every already-picked video from a channel makes the next one from
	// that channel less attractive.
	mediaTasteTermScale      = 2.0
	mediaTasteChannelScale   = 3.0
	mediaTasteChannelPenalty = 0.8
)

// mediaTasteTerm is one interest word with its accumulated weight.
type mediaTasteTerm struct {
	Term   string
	Weight float64
}

// mediaTasteChannel is a channel the user watches, saves or subscribes to.
type mediaTasteChannel struct {
	ID     string
	Name   string
	Weight float64
}

// mediaTasteSeed is a video the user watched or saved: the seed for "Because
// you watched" and the source of the topic search queries.
type mediaTasteSeed struct {
	ID     string
	Title  string
	Weight float64
}

// mediaTasteProfile is everything the feed knows about one user's taste.
type mediaTasteProfile struct {
	Terms    []mediaTasteTerm
	Channels []mediaTasteChannel
	Seeds    []mediaTasteSeed
	Queries  []string
	Active   bool
	sig      uint64
}

// mediaPersonalFeed is the raw material of one fetch, grouped by its source.
type mediaPersonalFeed struct {
	Candidates       []VideoInfo
	BecauseSeedID    string
	BecauseSeedTitle string
	Because          []VideoInfo
	ChannelID        string
	ChannelName      string
	Channel          []VideoInfo
	TopicQuery       string
	Topic            []VideoInfo
}

// mediaPersonalSections is the final deduped selection for the rows.
type mediaPersonalSections struct {
	Picks            []VideoInfo
	BecauseSeedID    string
	BecauseSeedTitle string
	Because          []VideoInfo
	ChannelID        string
	ChannelName      string
	Channel          []VideoInfo
	TopicQuery       string
	Topic            []VideoInfo
}

// mediaPersonalFilter identifies candidates the feed must not show again:
// watched/recent videos, saved videos, hidden videos, downloads, the
// content-block rules and the channels marked "Don't recommend this
// channel".
type mediaPersonalFilter struct {
	Consumed       map[string]bool
	Downloaded     map[string]bool
	Rules          contentBlockRules
	Watched        map[string]bool
	HiddenChannels []contentBlockChannel
}

// The watch-page, channel and search fetches the background feed uses. They
// are variables so a test can answer them without the network.
var (
	mediaPersonalLoadWatch    = ytLoadWatchInfo
	mediaPersonalFetchChannel = ytFetchChannelVideos
	mediaPersonalSearch       = fetchNativeSearchAttempt
)

// mediaPersonal is the For you feed's state. Main thread only.
var mediaPersonal struct {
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
}

// mediaTasteStopwords are title words that say nothing about the topic.
var mediaTasteStopwords = map[string]bool{
	"the": true, "and": true, "for": true, "with": true, "from": true,
	"this": true, "that": true, "these": true, "those": true, "you": true,
	"your": true, "yours": true, "our": true, "ours": true, "its": true,
	"are": true, "was": true, "were": true, "been": true, "being": true,
	"have": true, "has": true, "had": true, "will": true, "would": true,
	"can": true, "could": true, "should": true, "about": true, "into": true,
	"over": true, "under": true, "after": true, "before": true, "more": true,
	"most": true, "very": true, "just": true, "like": true, "what": true,
	"when": true, "where": true, "which": true, "who": true, "why": true,
	"how": true, "all": true, "any": true, "but": true, "not": true,
	"new": true, "best": true, "top": true, "full": true, "official": true,
	"video": true, "videos": true, "watch": true, "youtube": true,
	"shorts": true, "short": true, "live": true, "episode": true, "part": true,
	"feat": true, "ft": true, "hd": true, "4k": true, "vs": true,
	"review": true, "reviews": true, "trailer": true,
	"making": true, "made": true, "make": true, "does": true, "did": true,
	"his": true, "her": true, "their": true, "them": true, "they": true,
	"she": true, "him": true, "out": true, "off": true, "too": true,
	"get": true, "got": true, "one": true, "two": true,
}

// mediaTasteTokens lower-cases a title or query into the meaningful words
// the taste profile keeps.
func mediaTasteTokens(text string) []string {
	var out []string
	var b strings.Builder
	flush := func() {
		if b.Len() == 0 {
			return
		}
		tok := b.String()
		b.Reset()
		if len(tok) < 3 || mediaTasteStopwords[tok] || mediaTasteAllDigits(tok) {
			return
		}
		out = append(out, tok)
	}
	for _, r := range strings.ToLower(text) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
			continue
		}
		flush()
	}
	flush()
	return out
}

func mediaTasteAllDigits(s string) bool {
	for _, r := range s {
		if !unicode.IsDigit(r) {
			return false
		}
	}
	return s != ""
}

// mediaTasteQueryFromTitle makes a short topic query from a seed title.
func mediaTasteQueryFromTitle(title string) string {
	toks := mediaTasteTokens(title)
	if len(toks) > 2 {
		toks = toks[:2]
	}
	return strings.Join(toks, " ")
}

// mediaTasteBuild derives a profile from the local signals. It never touches
// the network and ignores non-YouTube videos (local files do not describe a
// YouTube taste).
func mediaTasteBuild(saved FavoritesStore, subs []ytSub, searches []string, hidden map[string]bool) mediaTasteProfile {
	termW := map[string]float64{}
	termOrder := []string{}
	addTerm := func(tok string, w float64) {
		if w <= 0 {
			return
		}
		if _, ok := termW[tok]; !ok {
			termOrder = append(termOrder, tok)
		}
		termW[tok] += w
	}
	channels := make([]mediaTasteChannel, 0, 8)
	seeds := map[string]mediaTasteSeed{}
	seedOrder := []string{}

	addVideo := func(v VideoInfo, w float64) {
		id := mediaYouTubeID(v)
		if id == "" || hidden[id] {
			return
		}
		title := strings.TrimSpace(v.Title)
		channel := dlFirstNonEmpty(v.Channel, v.Uploader)
		channelID := strings.TrimSpace(v.ChannelID)
		if !ytChannelIDValid(channelID) {
			channelID = ""
		}
		if old, ok := seeds[id]; ok {
			old.Weight += w
			if old.Title == "" {
				old.Title = title
			}
			seeds[id] = old
		} else {
			seeds[id] = mediaTasteSeed{ID: id, Title: title, Weight: w}
			seedOrder = append(seedOrder, id)
		}
		channels = mediaTasteAddChannel(channels, channelID, channel, w)
		for _, tok := range mediaTasteTokens(title) {
			addTerm(tok, w)
		}
	}

	for i, it := range saved.Recent {
		if i >= 20 {
			break
		}
		v, ok := it.Data.(VideoInfo)
		if !ok || it.Type != "video" {
			continue
		}
		w := 1.0 - float64(i)*0.04
		if w < 0.4 {
			w = 0.4
		}
		addVideo(v, w)
	}
	for i, it := range saved.Videos {
		if i >= 20 {
			break
		}
		v, ok := it.Data.(VideoInfo)
		if !ok || it.Type != "video" {
			continue
		}
		w := 1.35 - float64(i)*0.03
		if w < 0.6 {
			w = 0.6
		}
		addVideo(v, w)
	}
	for _, sub := range subs {
		id := strings.TrimSpace(sub.ID)
		name := strings.TrimSpace(sub.Name)
		if !ytChannelIDValid(id) {
			id = ""
		}
		if id == "" && name == "" {
			continue
		}
		channels = mediaTasteAddChannel(channels, id, name, 0.9)
	}
	var recentQueries []string
	for i, q := range searches {
		q = strings.TrimSpace(q)
		if q == "" || looksLikeStreamURL(q) {
			continue
		}
		w := 0.55 - float64(i)*0.04
		if w < 0.22 {
			w = 0.22
		}
		for _, tok := range mediaTasteTokens(q) {
			addTerm(tok, w)
		}
		if len(recentQueries) < mediaTasteFetchQueries {
			recentQueries = append(recentQueries, q)
		}
	}

	prof := mediaTasteProfile{}
	for _, tok := range termOrder {
		prof.Terms = append(prof.Terms, mediaTasteTerm{Term: tok, Weight: termW[tok]})
	}
	sort.Slice(prof.Terms, func(i, j int) bool {
		if prof.Terms[i].Weight != prof.Terms[j].Weight {
			return prof.Terms[i].Weight > prof.Terms[j].Weight
		}
		return prof.Terms[i].Term < prof.Terms[j].Term
	})
	if len(prof.Terms) > mediaTasteMaxTerms {
		prof.Terms = prof.Terms[:mediaTasteMaxTerms]
	}
	sort.Slice(channels, func(i, j int) bool {
		if channels[i].Weight != channels[j].Weight {
			return channels[i].Weight > channels[j].Weight
		}
		if channels[i].ID != channels[j].ID {
			return channels[i].ID < channels[j].ID
		}
		return channels[i].Name < channels[j].Name
	})
	if len(channels) > mediaTasteMaxChannels {
		channels = channels[:mediaTasteMaxChannels]
	}
	prof.Channels = channels
	for _, id := range seedOrder {
		prof.Seeds = append(prof.Seeds, seeds[id])
	}
	sort.Slice(prof.Seeds, func(i, j int) bool {
		if prof.Seeds[i].Weight != prof.Seeds[j].Weight {
			return prof.Seeds[i].Weight > prof.Seeds[j].Weight
		}
		return prof.Seeds[i].ID < prof.Seeds[j].ID
	})
	if len(prof.Seeds) > mediaTasteMaxSeeds {
		prof.Seeds = prof.Seeds[:mediaTasteMaxSeeds]
	}
	addQuery := func(q string) {
		q = strings.TrimSpace(q)
		if q == "" || len(q) > 80 || looksLikeStreamURL(q) || len(prof.Queries) >= mediaTasteFetchQueries {
			return
		}
		for _, old := range prof.Queries {
			if strings.EqualFold(old, q) {
				return
			}
		}
		prof.Queries = append(prof.Queries, q)
	}
	// Recent searches come first: they are the user's own words, while a
	// query made from a seed title only guesses the topic. Seed topics fill
	// the remaining slots.
	for _, q := range recentQueries {
		addQuery(q)
	}
	for _, seed := range prof.Seeds {
		addQuery(mediaTasteQueryFromTitle(seed.Title))
	}
	prof.Active = len(prof.Seeds) > 0 || len(prof.Channels) > 0 || len(prof.Queries) > 0
	prof.sig = mediaTasteSignature(prof)
	return prof
}

// mediaTasteAddChannel merges a channel by id first and by name when an
// earlier entry did not carry an id yet.
func mediaTasteAddChannel(chs []mediaTasteChannel, id, name string, w float64) []mediaTasteChannel {
	id = strings.TrimSpace(id)
	if !ytChannelIDValid(id) {
		id = ""
	}
	name = strings.TrimSpace(name)
	if id == "" && name == "" {
		return chs
	}
	for i := range chs {
		if id != "" && chs[i].ID != "" && strings.EqualFold(chs[i].ID, id) {
			chs[i].Weight += w
			if chs[i].Name == "" {
				chs[i].Name = name
			}
			return chs
		}
	}
	if name != "" {
		for i := range chs {
			if chs[i].ID == "" && strings.EqualFold(chs[i].Name, name) {
				chs[i].Weight += w
				chs[i].ID = id
				return chs
			}
		}
	}
	return append(chs, mediaTasteChannel{ID: id, Name: name, Weight: w})
}

// mediaTasteSignature is a stable fingerprint of a profile: a change means
// the fetched feed no longer matches what the user is interested in.
func mediaTasteSignature(prof mediaTasteProfile) uint64 {
	h := uint64(1469598103934665603)
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	mixString := func(s string) {
		for i := 0; i < len(s); i++ {
			mix(uint64(s[i]))
		}
		mix(0xff)
	}
	mixWeight := func(w float64) {
		mix(uint64(int64(w*1000 + 0.5)))
	}
	for _, t := range prof.Terms {
		mixString(t.Term)
		mixWeight(t.Weight)
	}
	mix(0xaa)
	for _, c := range prof.Channels {
		mixString(c.ID)
		mixString(strings.ToLower(c.Name))
		mixWeight(c.Weight)
	}
	mix(0xbb)
	for _, s := range prof.Seeds {
		mixString(s.ID)
		mixWeight(s.Weight)
	}
	mix(0xcc)
	for _, q := range prof.Queries {
		mixString(strings.ToLower(q))
	}
	return h
}

// mediaTasteInputSig fingerprints the cheap local inputs the profile is built
// from, so the screen notices a new play, favorite, subscription or search
// without re-tokenizing every frame.
func mediaTasteInputSig(config *Config) uint64 {
	h := uint64(1469598103934665603)
	mix := func(v uint64) {
		h ^= v
		h *= 1099511628211
	}
	mixString := func(s string) {
		for i := 0; i < len(s); i++ {
			mix(uint64(s[i]))
		}
		mix(0xff)
	}
	fav := mediaFavSignature()
	for _, n := range fav {
		mix(uint64(n))
	}
	mix(ytSubsSig())
	for _, q := range mediaHub.recent {
		mixString(q)
	}
	for _, id := range mediaHiddenVideosFromConfig(config) {
		mixString(id)
	}
	for _, ch := range mediaHiddenChannelsFromConfig(config) {
		mixString(ch.stored())
	}
	return h
}

// mediaYouTubeID returns the 11-character YouTube id of a video card, from
// its ID field or its address.
func mediaYouTubeID(v VideoInfo) string {
	if id := strings.TrimSpace(v.ID); ytVideoIDValid(id) {
		return id
	}
	return webYouTubeVideoID(v.GetURL())
}

// mediaCardYouTubeID is mediaYouTubeID for a card the sheet holds.
func mediaCardYouTubeID(card mediaCard) string { return mediaYouTubeID(card.video) }

// mediaTasteExcluded builds the set of YouTube ids the feed should not
// recommend again: recent plays, saved videos and hidden videos.
func mediaTasteExcluded(saved FavoritesStore, hidden map[string]bool) map[string]bool {
	out := make(map[string]bool, len(saved.Recent)+len(saved.Videos)+len(hidden))
	add := func(v VideoInfo) {
		if id := mediaYouTubeID(v); id != "" {
			out[id] = true
		}
	}
	for _, it := range saved.Recent {
		if v, ok := it.Data.(VideoInfo); ok && it.Type == "video" {
			add(v)
		}
	}
	for _, it := range saved.Videos {
		if v, ok := it.Data.(VideoInfo); ok && it.Type == "video" {
			add(v)
		}
	}
	for id := range hidden {
		out[id] = true
	}
	return out
}

// mediaPersonalFilterFor reads the current card context, hidden set and
// content-block rules into the filter used by ranking.
func mediaPersonalFilterFor(ctx mediaCardContext, hidden map[string]bool, hiddenChannels []contentBlockChannel, rules contentBlockRules) mediaPersonalFilter {
	f := mediaPersonalFilter{
		Consumed:       mediaTasteExcluded(ctx.saved, hidden),
		Downloaded:     ctx.downloaded,
		Rules:          rules,
		HiddenChannels: hiddenChannels,
	}
	if rules.watched {
		f.Watched = contentBlockWatchedIDs()
	}
	return f
}

// mediaHiddenChannelMatches reports whether v belongs to a hidden channel:
// by id when both sides carry a valid one (a different id never matches by
// name alone), else by channel name.
func mediaHiddenChannelMatches(ch contentBlockChannel, v VideoInfo) bool {
	if !ch.valid() {
		return false
	}
	hiddenID, videoID := strings.TrimSpace(ch.ID), strings.TrimSpace(v.ChannelID)
	if hiddenID != "" && videoID != "" {
		return strings.EqualFold(hiddenID, videoID)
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

// mediaChannelHidden reports whether v belongs to a channel the user marked
// "Don't recommend this channel".
func mediaChannelHidden(hidden []contentBlockChannel, v VideoInfo) bool {
	for _, ch := range hidden {
		if mediaHiddenChannelMatches(ch, v) {
			return true
		}
	}
	return false
}

// mediaTasteFilterSavedChannels removes videos from channels marked "Don't
// recommend this channel" from the history and favorites the taste profile is
// built from, so a channel the user rejected stops steering the picks through
// an old watch or save.
func mediaTasteFilterSavedChannels(saved FavoritesStore, hidden []contentBlockChannel) FavoritesStore {
	if len(hidden) == 0 {
		return saved
	}
	filter := func(items []FavoriteItem) []FavoriteItem {
		out := make([]FavoriteItem, 0, len(items))
		for _, it := range items {
			v, ok := it.Data.(VideoInfo)
			if ok && it.Type == "video" && mediaChannelHidden(hidden, v) {
				continue
			}
			out = append(out, it)
		}
		return out
	}
	saved.Recent = filter(saved.Recent)
	saved.Videos = filter(saved.Videos)
	return saved
}

// mediaTasteFilterSubsChannels drops subscribed channels marked "Don't
// recommend this channel", so they do not seed \"More from\" or the taste
// profile either.
func mediaTasteFilterSubsChannels(subs []ytSub, hidden []contentBlockChannel) []ytSub {
	if len(hidden) == 0 || len(subs) == 0 {
		return subs
	}
	out := make([]ytSub, 0, len(subs))
	for _, sub := range subs {
		v := VideoInfo{ChannelID: sub.ID, Channel: sub.Name, Uploader: sub.Name}
		if mediaChannelHidden(hidden, v) {
			continue
		}
		out = append(out, sub)
	}
	return out
}

// mediaTasteContentAllowed reports whether a video survives the user's
// content-block rules. watched is loaded once per build when Hide watched is on.
func mediaTasteContentAllowed(v VideoInfo, rules contentBlockRules, watched map[string]bool) bool {
	return rules.empty() || contentBlockWhy(v, rules, false, watched) == ""
}

// mediaTasteFilterSaved removes blocked videos from the history and favorites
// the taste profile is built from, so a blocked channel or word does not keep
// steering the picks through an old watch.
func mediaTasteFilterSaved(saved FavoritesStore, rules contentBlockRules) FavoritesStore {
	if rules.empty() {
		return saved
	}
	var watched map[string]bool
	if rules.watched {
		watched = contentBlockWatchedIDs()
	}
	filter := func(items []FavoriteItem) []FavoriteItem {
		out := make([]FavoriteItem, 0, len(items))
		for _, it := range items {
			v, ok := it.Data.(VideoInfo)
			if ok && it.Type == "video" && !mediaTasteContentAllowed(v, rules, watched) {
				continue
			}
			out = append(out, it)
		}
		return out
	}
	saved.Recent = filter(saved.Recent)
	saved.Videos = filter(saved.Videos)
	return saved
}

// mediaTasteFilterSubs drops subscribed channels the content-block rules
// hide, so they do not seed "More from" or the taste profile.
func mediaTasteFilterSubs(subs []ytSub, rules contentBlockRules) []ytSub {
	if rules.empty() || len(subs) == 0 {
		return subs
	}
	out := make([]ytSub, 0, len(subs))
	for _, sub := range subs {
		v := VideoInfo{ChannelID: sub.ID, Channel: sub.Name, Uploader: sub.Name}
		if !mediaTasteContentAllowed(v, rules, nil) {
			continue
		}
		out = append(out, sub)
	}
	return out
}

// mediaTasteTermMap indexes a profile's terms for scoring.
func mediaTasteTermMap(prof mediaTasteProfile) map[string]float64 {
	m := make(map[string]float64, len(prof.Terms))
	for _, t := range prof.Terms {
		m[t.Term] = t.Weight
	}
	return m
}

// mediaTasteChannelWeight is the affinity the profile has for a video's
// channel: by channel id first, by normalized name as the fallback.
func mediaTasteChannelWeight(prof mediaTasteProfile, v VideoInfo) float64 {
	vid := strings.TrimSpace(v.ChannelID)
	if !ytChannelIDValid(vid) {
		vid = ""
	}
	name := strings.TrimSpace(dlFirstNonEmpty(v.Channel, v.Uploader))
	for _, ch := range prof.Channels {
		if vid != "" && ch.ID != "" && strings.EqualFold(ch.ID, vid) {
			return ch.Weight
		}
		if name != "" && ch.Name != "" && strings.EqualFold(ch.Name, name) {
			return ch.Weight
		}
	}
	return 0
}

// mediaChannelKey identifies a video's channel for the diversity penalty.
func mediaChannelKey(v VideoInfo) string {
	if id := strings.TrimSpace(v.ChannelID); ytChannelIDValid(id) {
		return "id:" + strings.ToLower(id)
	}
	name := strings.ToLower(strings.TrimSpace(dlFirstNonEmpty(v.Channel, v.Uploader)))
	if name != "" {
		return "name:" + name
	}
	return ""
}

// mediaTasteScoreWith scores one candidate against the profile. Title words
// the profile knows and videos from channels it knows rank highest; a recent
// upload and a healthy view count break ties gently.
func mediaTasteScoreWith(prof mediaTasteProfile, terms map[string]float64, v VideoInfo, nowUnix int64) float64 {
	score := 0.0
	seen := map[string]bool{}
	for _, tok := range mediaTasteTokens(v.Title) {
		if seen[tok] {
			continue
		}
		seen[tok] = true
		score += terms[tok] * mediaTasteTermScale
	}
	score += mediaTasteChannelWeight(prof, v) * mediaTasteChannelScale
	if v.ViewCount > 0 {
		bonus := math.Log10(float64(v.ViewCount)) * 0.04
		if bonus > 0.25 {
			bonus = 0.25
		}
		score += bonus
	}
	if v.PublishedAt > 0 {
		age := nowUnix - v.PublishedAt
		if age < 0 {
			age = 0
		}
		switch {
		case age <= 14*86400:
			score += 0.35
		case age <= 90*86400:
			score += 0.2
		case age <= 365*86400:
			score += 0.08
		}
	}
	return score
}

// mediaPersonalUsable reports whether a candidate can be shown and returns
// its id. Shorts stay out of the horizontal feed rows, and the content-block
// rules (channels, words, live, watched) apply here as everywhere else.
func mediaPersonalUsable(v VideoInfo, filter mediaPersonalFilter, used map[string]bool) (string, bool) {
	if v.IsChannel || v.Short || contentBlockIsShort(v, false) {
		return "", false
	}
	if !mediaTasteContentAllowed(v, filter.Rules, filter.Watched) || mediaChannelHidden(filter.HiddenChannels, v) {
		return "", false
	}
	id := mediaYouTubeID(v)
	if id == "" || used[id] || filter.Consumed[id] {
		return "", false
	}
	if filter.Downloaded != nil && filter.Downloaded[dlLibraryKey(v.GetURL())] {
		return "", false
	}
	return id, true
}

// mediaPersonalPick ranks candidates, removes duplicates and already-used
// videos, and greedily spreads the result across channels (the penalty stops
// growing after two earlier picks from one channel). The chosen ids are added
// to used so the next row never repeats a card.
func mediaPersonalPick(prof mediaTasteProfile, vids []VideoInfo, filter mediaPersonalFilter, used map[string]bool, limit int) []VideoInfo {
	if limit <= 0 {
		limit = mediaRowCards
	}
	if used == nil {
		used = map[string]bool{}
	}
	type candidate struct {
		v     VideoInfo
		score float64
		id    string
		ch    string
		order int
	}
	terms := mediaTasteTermMap(prof)
	now := time.Now().Unix()
	seen := map[string]bool{}
	cands := make([]candidate, 0, len(vids))
	for _, v := range vids {
		if id := mediaYouTubeID(v); id == "" || used[id] || seen[id] {
			continue
		}
		id, ok := mediaPersonalUsable(v, filter, seen)
		if !ok {
			continue
		}
		seen[id] = true
		cands = append(cands, candidate{
			v:     v,
			score: mediaTasteScoreWith(prof, terms, v, now),
			id:    id,
			ch:    mediaChannelKey(v),
			order: len(cands),
		})
	}
	sort.SliceStable(cands, func(i, j int) bool {
		if cands[i].score != cands[j].score {
			return cands[i].score > cands[j].score
		}
		return cands[i].order < cands[j].order
	})
	out := make([]VideoInfo, 0, limit)
	chCount := map[string]int{}
	for len(out) < limit && len(cands) > 0 {
		best, bestAdj := -1, math.Inf(-1)
		for i := range cands {
			adj := cands[i].score
			if cands[i].ch != "" {
				// Cap the penalty at two earlier picks from the same channel:
				// spread the row, but let a strong channel still fill it.
				n := chCount[cands[i].ch]
				if n > 2 {
					n = 2
				}
				adj -= mediaTasteChannelPenalty * float64(n)
			}
			if adj > bestAdj+1e-9 {
				best, bestAdj = i, adj
			}
		}
		c := cands[best]
		cands = append(cands[:best], cands[best+1:]...)
		out = append(out, c.v)
		used[c.id] = true
		if c.ch != "" {
			chCount[c.ch]++
		}
	}
	return out
}

// mediaPersonalSelect builds the deduped rows from one feed. Picked for you
// takes the best blended candidates first; the seeded, channel and topic rows
// then fill from what is left.
func mediaPersonalSelect(prof mediaTasteProfile, feed mediaPersonalFeed, filter mediaPersonalFilter) mediaPersonalSections {
	var out mediaPersonalSections
	if !prof.Active {
		return out
	}
	used := map[string]bool{}
	out.Picks = mediaPersonalPick(prof, feed.Candidates, filter, used, mediaRowCards)
	if feed.BecauseSeedID != "" {
		vids := mediaPersonalPick(prof, feed.Because, filter, used, mediaRowCards)
		if len(vids) > 0 {
			out.Because = vids
			out.BecauseSeedID = feed.BecauseSeedID
			out.BecauseSeedTitle = feed.BecauseSeedTitle
		}
	}
	if feed.ChannelID != "" || feed.ChannelName != "" {
		vids := mediaPersonalPick(prof, feed.Channel, filter, used, mediaRowCards)
		if len(vids) > 0 {
			out.Channel = vids
			out.ChannelID = feed.ChannelID
			out.ChannelName = feed.ChannelName
		}
	}
	if feed.TopicQuery != "" {
		vids := mediaPersonalPick(prof, feed.Topic, filter, used, mediaRowCards)
		if len(vids) > 0 {
			out.Topic = vids
			out.TopicQuery = feed.TopicQuery
		}
	}
	return out
}

// mediaPersonalFetch gathers raw candidates for a profile: related videos for
// the top seeds, the top channel's latest uploads and a search for each topic
// query. Every request is optional; a failed source just contributes nothing.
func mediaPersonalFetch(ctx context.Context, prof mediaTasteProfile) mediaPersonalFeed {
	var feed mediaPersonalFeed
	if !prof.Active {
		return feed
	}
	ctx, cancel := context.WithTimeout(ctx, mediaPersonalTimeout)
	defer cancel()
	seeds := prof.Seeds
	if len(seeds) > mediaTasteFetchSeeds {
		seeds = seeds[:mediaTasteFetchSeeds]
	}
	queries := prof.Queries
	if len(queries) > mediaTasteFetchQueries {
		queries = queries[:mediaTasteFetchQueries]
	}
	var channels []mediaTasteChannel
	for _, ch := range prof.Channels {
		if !ytChannelIDValid(ch.ID) {
			continue
		}
		channels = append(channels, ch)
		if len(channels) >= mediaTasteFetchChannels {
			break
		}
	}
	related := make([][]VideoInfo, len(seeds))
	seedTitles := make([]string, len(seeds))
	type channelResult struct {
		id     string
		name   string
		videos []VideoInfo
	}
	chResults := make([]channelResult, len(channels))
	qResults := make([][]VideoInfo, len(queries))
	var wg sync.WaitGroup
	for i, seed := range seeds {
		wg.Add(1)
		go func(i int, id string) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			info, err := mediaPersonalLoadWatch(id)
			if err == nil {
				related[i] = info.Related
				seedTitles[i] = info.Title
			}
		}(i, seed.ID)
	}
	for i, ch := range channels {
		wg.Add(1)
		go func(i int, ch mediaTasteChannel) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			name, vids, err := mediaPersonalFetchChannel(ctx, ch.ID)
			if err == nil && len(vids) > 0 {
				chResults[i] = channelResult{id: ch.ID, name: dlFirstNonEmpty(name, ch.Name, ch.ID), videos: vids}
			}
		}(i, ch)
	}
	for i, q := range queries {
		wg.Add(1)
		go func(i int, query string) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			vids, err := mediaPersonalSearch(ctx, nativeSearchRequest{query: query, start: 1, end: mediaHubPageSize})
			if err == nil {
				qResults[i] = vids
			}
		}(i, q)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return mediaPersonalFeed{}
	}
	for i := range related {
		if len(related[i]) == 0 {
			continue
		}
		feed.Candidates = append(feed.Candidates, related[i]...)
		if feed.BecauseSeedID == "" && seeds[i].ID != "" {
			feed.BecauseSeedID = seeds[i].ID
			feed.BecauseSeedTitle = dlFirstNonEmpty(seeds[i].Title, seedTitles[i])
			feed.Because = related[i]
		}
	}
	for _, res := range chResults {
		if len(res.videos) == 0 {
			continue
		}
		feed.Candidates = append(feed.Candidates, res.videos...)
		if feed.ChannelID == "" {
			feed.ChannelID = res.id
			feed.ChannelName = res.name
			feed.Channel = res.videos
		}
	}
	for i, vids := range qResults {
		if len(vids) == 0 {
			continue
		}
		feed.Candidates = append(feed.Candidates, vids...)
		if feed.TopicQuery == "" {
			feed.TopicQuery = queries[i]
			feed.Topic = vids
		}
	}
	if len(feed.Candidates) > 120 {
		feed.Candidates = feed.Candidates[:120]
	}
	return feed
}

// mediaPersonalApplyFeed stores one fetch's answer. An empty answer marks the
// fetch failed but keeps the previous picks on screen; a feed that never had
// anything records the signature so the failure cooldown applies.
func mediaPersonalApplyFeed(feed mediaPersonalFeed, sig uint64) {
	mediaPersonal.loading = false
	mediaPersonal.at = time.Now()
	mediaPersonal.gen++
	empty := len(feed.Candidates) == 0 && len(feed.Because) == 0 && len(feed.Channel) == 0 && len(feed.Topic) == 0
	if empty {
		mediaPersonal.failed = true
		if len(mediaPersonal.feed.Candidates) == 0 && len(mediaPersonal.feed.Because) == 0 &&
			len(mediaPersonal.feed.Channel) == 0 && len(mediaPersonal.feed.Topic) == 0 {
			mediaPersonal.feedSig = sig
		}
	} else {
		mediaPersonal.feed = feed
		mediaPersonal.feedSig = sig
		mediaPersonal.failed = false
	}
	mediaHub.builtAt = 0
}

// mediaPersonalLaunch starts one fetch unless the same profile is already in
// flight. A result from an older request is ignored.
func mediaPersonalLaunch(prof mediaTasteProfile) {
	if mediaPersonal.loading || !prof.Active || !IsOnline() {
		return
	}
	mediaPersonal.req++
	req := mediaPersonal.req
	sig := prof.sig
	mediaPersonal.loading = true
	mediaPersonal.failed = false
	mediaPersonal.gen++
	go func(prof mediaTasteProfile) {
		ctx, cancel := context.WithTimeout(context.Background(), mediaPersonalTimeout)
		defer cancel()
		feed := mediaPersonalFetch(ctx, prof)
		tbxPost(func() {
			if req != mediaPersonal.req {
				return
			}
			mediaPersonalApplyFeed(feed, sig)
		})
	}(prof)
}

// mediaPersonalMaybeRefresh keeps the For you feed in step with the user's
// signals. It is cheap when nothing changed; a changed profile or a stale
// feed starts one background fetch.
func mediaPersonalMaybeRefresh(config *Config) {
	if config == nil || !IsOnline() {
		return
	}
	inSig := mediaTasteInputSig(config)
	if !mediaPersonal.haveInput || inSig != mediaPersonal.inputSig {
		hidden := mediaHiddenVideoSet(config)
		hiddenChannels := mediaHiddenChannelsFromConfig(config)
		rules := contentBlockRulesFor(config)
		saved := mediaTasteFilterSaved(favoritesSnapshot(), rules)
		saved = mediaTasteFilterSavedChannels(saved, hiddenChannels)
		subs := mediaTasteFilterSubs(ytSubsList(), rules)
		subs = mediaTasteFilterSubsChannels(subs, hiddenChannels)
		prof := mediaTasteBuild(saved, subs, append([]string(nil), mediaHub.recent...), hidden)
		mediaPersonal.haveInput = true
		mediaPersonal.inputSig = inSig
		mediaPersonal.profile = prof
		if !prof.Active {
			mediaPersonal.req++
			mediaPersonal.loading = false
			mediaPersonal.failed = false
			if mediaPersonal.feedSig != 0 || mediaPersonal.gen == 0 {
				mediaPersonal.feed = mediaPersonalFeed{}
				mediaPersonal.feedSig = 0
				mediaPersonal.gen++
			}
			return
		}
		if mediaPersonal.loading {
			return
		}
		if mediaPersonal.feedSig == prof.sig && !mediaPersonal.failed &&
			!mediaPersonal.at.IsZero() && time.Since(mediaPersonal.at) < mediaPersonalRefreshAfter {
			return
		}
		if mediaPersonal.failed && time.Since(mediaPersonal.at) < mediaPersonalFailedRetry {
			return
		}
		mediaPersonalLaunch(prof)
		return
	}
	if mediaPersonal.loading || !mediaPersonal.profile.Active {
		return
	}
	if mediaPersonal.feedSig != mediaPersonal.profile.sig || mediaPersonal.failed ||
		mediaPersonal.at.IsZero() || time.Since(mediaPersonal.at) >= mediaPersonalRefreshAfter {
		if mediaPersonal.failed && time.Since(mediaPersonal.at) < mediaPersonalFailedRetry {
			return
		}
		mediaPersonalLaunch(mediaPersonal.profile)
	}
}

// mediaHiddenVideosFromConfig returns the stored hidden video ids, cleaned.
func mediaHiddenVideosFromConfig(config *Config) []string {
	if config == nil || config.Variables.Custom == nil {
		return nil
	}
	raw := contentBlockList(config.Variables.Custom[mediaHiddenVideosKey])
	out := make([]string, 0, len(raw))
	seen := map[string]bool{}
	for _, s := range raw {
		id := strings.TrimSpace(s)
		if !ytVideoIDValid(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	if len(out) > mediaHiddenMax {
		out = out[len(out)-mediaHiddenMax:]
	}
	return out
}

// mediaHiddenVideoSet is the set form used by ranking.
func mediaHiddenVideoSet(config *Config) map[string]bool {
	ids := mediaHiddenVideosFromConfig(config)
	out := make(map[string]bool, len(ids))
	for _, id := range ids {
		out[id] = true
	}
	return out
}

// mediaHiddenAdd appends an id, dropping the oldest entry at the cap.
func mediaHiddenAdd(list []string, id string) []string {
	id = strings.TrimSpace(id)
	if !ytVideoIDValid(id) {
		return list
	}
	kept := make([]string, 0, len(list)+1)
	for _, old := range list {
		if old != id {
			kept = append(kept, old)
		}
	}
	kept = append(kept, id)
	if len(kept) > mediaHiddenMax {
		kept = kept[len(kept)-mediaHiddenMax:]
	}
	return kept
}

// mediaHiddenChannelsFromConfig returns the stored channels marked "Don't
// recommend this channel", cleaned and capped. The format is
// contentBlockChannel's: "id|name", with either side empty when unknown.
func mediaHiddenChannelsFromConfig(config *Config) []contentBlockChannel {
	if config == nil || config.Variables.Custom == nil {
		return nil
	}
	raw := contentBlockList(config.Variables.Custom[mediaHiddenChannelsKey])
	out := make([]contentBlockChannel, 0, len(raw))
	for _, s := range raw {
		ch := contentBlockParseChannel(s)
		ch.ID = strings.TrimSpace(ch.ID)
		if !ytChannelIDValid(ch.ID) {
			ch.ID = ""
		}
		ch.Name = strings.TrimSpace(ch.Name)
		if !ch.valid() {
			continue
		}
		dup := false
		for _, old := range out {
			if mediaHiddenChannelSame(old, ch) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		out = append(out, ch)
		if len(out) > mediaHiddenMax {
			out = out[len(out)-mediaHiddenMax:]
		}
	}
	return out
}

// mediaHiddenChannelSame reports whether two stored channels are the same
// channel: by id when both carry one, otherwise by name.
func mediaHiddenChannelSame(a, b contentBlockChannel) bool {
	ida, idb := strings.TrimSpace(a.ID), strings.TrimSpace(b.ID)
	if ida != "" && idb != "" {
		return strings.EqualFold(ida, idb)
	}
	na, nb := strings.TrimSpace(a.Name), strings.TrimSpace(b.Name)
	return na != "" && nb != "" && strings.EqualFold(na, nb)
}

// mediaHiddenChannelAdd adds the channel of v unless it is already in the
// list, dropping the oldest entry at the cap.
func mediaHiddenChannelAdd(list []contentBlockChannel, v VideoInfo) []contentBlockChannel {
	ch := contentBlockChannelFromVideo(v)
	if !ch.valid() {
		return list
	}
	for _, old := range list {
		if mediaHiddenChannelSame(old, ch) {
			return list
		}
	}
	list = append(list, ch)
	if len(list) > mediaHiddenMax {
		list = list[len(list)-mediaHiddenMax:]
	}
	return list
}

// mediaHubHideChannel records "Don't recommend this channel" for the channel
// of one card. The channel leaves the picks and the signals the taste profile
// learns from.
func mediaHubHideChannel(config *Config, card mediaCard) bool {
	if config == nil {
		return false
	}
	current := mediaHiddenChannelsFromConfig(config)
	next := mediaHiddenChannelAdd(current, card.video)
	if len(next) == len(current) {
		return false
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	entries := make([]string, 0, len(next))
	for _, ch := range next {
		entries = append(entries, ch.stored())
	}
	config.Variables.Custom[mediaHiddenChannelsKey] = entries
	syncVariableOverrides(config)
	mediaPersonal.haveInput = false // rebuild the profile without the hidden channel
	mediaHub.builtAt = 0
	return true
}

// mediaHubHideVideo records "Not interested" for one video and rebuilds the
// feed without it.
func mediaHubHideVideo(config *Config, card mediaCard) bool {
	id := mediaCardYouTubeID(card)
	if config == nil || id == "" {
		return false
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	list := mediaHiddenAdd(mediaHiddenVideosFromConfig(config), id)
	config.Variables.Custom[mediaHiddenVideosKey] = list
	syncVariableOverrides(config)
	mediaPersonal.haveInput = false // rebuild the profile without a newly hidden seed
	mediaHub.builtAt = 0
	return true
}

// mediaHubResetHidden clears "Not interested" and "Don't recommend this
// channel" marks, so the picks can show those videos and channels again on the
// next fetch or immediately if they are still in the current candidates.
func mediaHubResetHidden(config *Config) {
	if config == nil || config.Variables.Custom == nil {
		return
	}
	delete(config.Variables.Custom, mediaHiddenVideosKey)
	delete(config.Variables.Custom, mediaHiddenChannelsKey)
	syncVariableOverrides(config)
	mediaPersonal.haveInput = false
	mediaHub.builtAt = 0
}

// mediaPersonalRows builds the personalized For you rows. Without any taste
// signals the Picked row stays as a short hint so the screen teaches how the
// feed learns.
func mediaPersonalRows(config *Config, ctx mediaCardContext) []mediaRow {
	hidden := mediaHiddenVideoSet(config)
	hiddenChannels := mediaHiddenChannelsFromConfig(config)
	prof := mediaPersonal.profile
	rows := make([]mediaRow, 0, 5)
	cardFor := func(v VideoInfo) mediaCard {
		c := mediaCardFromVideo(v, ctx)
		if mediaPageIsLocalPath(v.GetURL()) {
			mediaMarkLocal(&c, ctx)
		}
		return c
	}
	if !prof.Active {
		rows = append(rows, mediaRow{kind: mediaRowPicked, key: "picked", title: "Picked for you",
			empty: "Watch, save or subscribe to train your picks"})
		if len(hidden) > 0 || len(hiddenChannels) > 0 {
			// Without a Tune row a hidden channel that was the only signal
			// could never be reset from the screen.
			rows = append(rows, mediaRow{kind: mediaRowTune, key: "tune", title: "Tune your feed",
				chips: []string{mediaTuneReset}})
		}
		return rows
	}
	filter := mediaPersonalFilterFor(ctx, hidden, hiddenChannels, contentBlockRulesFor(config))
	sections := mediaPersonalSelect(prof, mediaPersonal.feed, filter)
	picked := mediaRow{kind: mediaRowPicked, key: "picked", title: "Picked for you"}
	for _, v := range sections.Picks {
		picked.cards = append(picked.cards, cardFor(v))
	}
	if len(picked.cards) == 0 {
		switch {
		case mediaPersonal.loading:
			picked.empty = "Finding videos for you…"
		case mediaPersonal.failed:
			picked.empty = "Picks did not load — check back in a moment"
		case len(hidden) > 0 || len(hiddenChannels) > 0:
			picked.empty = "Nothing new right now — Reset hidden picks in Tune your feed"
		default:
			picked.empty = "You are all caught up — new picks appear as you watch"
		}
	}
	rows = append(rows, picked)
	if len(sections.Because) > 0 {
		title := "Because you watched"
		if seed := mediaShortTitle(sections.BecauseSeedTitle, 42); seed != "" {
			title += " " + seed
		}
		row := mediaRow{kind: mediaRowBecause, key: "because:" + sections.BecauseSeedID, title: title}
		for _, v := range sections.Because {
			row.cards = append(row.cards, cardFor(v))
		}
		rows = append(rows, row)
	}
	if len(sections.Channel) > 0 {
		name := dlFirstNonEmpty(sections.ChannelName, sections.ChannelID)
		row := mediaRow{kind: mediaRowChannel, key: "channel:" + sections.ChannelID,
			title: "More from " + mediaShortTitle(name, 42)}
		for _, v := range sections.Channel {
			row.cards = append(row.cards, cardFor(v))
		}
		rows = append(rows, row)
	}
	if len(sections.Topic) > 0 {
		row := mediaRow{kind: mediaRowTopic, key: "topic:" + strings.ToLower(sections.TopicQuery),
			title: "More about " + mediaShortTitle(sections.TopicQuery, 42)}
		for _, v := range sections.Topic {
			row.cards = append(row.cards, cardFor(v))
		}
		rows = append(rows, row)
	}
	tune := mediaRow{kind: mediaRowTune, key: "tune", title: "Tune your feed",
		chips: []string{mediaTuneRefresh}}
	if len(hidden) > 0 || len(hiddenChannels) > 0 {
		tune.chips = append(tune.chips, mediaTuneReset)
	}
	rows = append(rows, tune)
	return rows
}

// mediaPersonalForceRefresh clears the current feed and starts a fresh fetch
// for the same profile. The old candidates are dropped at once, so the row
// shows its loading text rather than stale cards.
func mediaPersonalForceRefresh(config *Config) bool {
	if config == nil || !IsOnline() {
		return false
	}
	if mediaPersonal.loading {
		return true
	}
	mediaPersonal.feed = mediaPersonalFeed{}
	mediaPersonal.feedSig = 0
	mediaPersonal.failed = false
	mediaPersonal.at = time.Time{}
	mediaPersonal.haveInput = false
	mediaPersonal.gen++
	mediaPersonalMaybeRefresh(config)
	mediaHub.builtAt = 0
	return true
}

// mediaPersonalTune runs one chip of the Tune your feed row.
func mediaPersonalTune(config *Config, label string) {
	switch label {
	case mediaTuneRefresh:
		if !mediaPersonal.profile.Active {
			ShowToast("Watch, save or subscribe to train your picks", ToastKindInfo)
			return
		}
		if !IsOnline() {
			ShowToast(offlinePlainNotice, ToastKindWarning)
			return
		}
		if mediaPersonalForceRefresh(config) {
			ShowToast("Refreshing your picks", ToastKindInfo)
		}
	case mediaTuneReset:
		mediaHubResetHidden(config)
		ShowToast("Hidden picks cleared", ToastKindInfo)
	}
}

// mediaShortTitle cuts a seed or channel name to fit a row heading.
func mediaShortTitle(s string, max int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if max <= 0 {
		return ""
	}
	if len(r) <= max {
		return s
	}
	if max == 1 {
		return string(r[:1])
	}
	return strings.TrimSpace(string(r[:max-1])) + "…"
}
