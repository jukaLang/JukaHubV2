package main

// yttube_parse.go — reading what the site and its neighbours send about a
// video, apart from the stream itself.
//
// Four answers are read here, each written by someone else and each free to
// change without notice, so every reader takes what it recognises and leaves
// the rest:
//
//   - the watch page's "next" answer: the videos shown beside the one playing,
//     its chapters, the channel that made it and the counts under its title;
//   - a channel's Videos tab (the same card renderers as the watch page);
//   - a channel's Atom feed, which is what the Subscriptions list is built
//     from: fifteen entries, a few kilobytes, no account;
//   - SponsorBlock's segment list for a video.
//
// Nothing here touches the network or SDL: the fetchers are in yttube.go.

import (
	"encoding/json"
	"html"
	"sort"
	"strconv"
	"strings"
	"time"
)

// ytChapter is one chapter of a video: where it starts and what it is called.
type ytChapter struct {
	Start float64 `json:"start"` // seconds
	Title string  `json:"title"`
}

// ytWatchInfo is what the watch page says about a video beyond its stream. The
// counts are kept as the site words them ("1,234,567 views", "12K"): they are
// shown, never calculated with.
type ytWatchInfo struct {
	Title       string      `json:"title,omitempty"`
	Channel     string      `json:"channel,omitempty"`
	ChannelID   string      `json:"channelId,omitempty"`
	Subscribers string      `json:"subscribers,omitempty"`
	Views       string      `json:"views,omitempty"`
	Date        string      `json:"date,omitempty"`
	Likes       string      `json:"likes,omitempty"`
	Live        bool        `json:"live,omitempty"`
	Description string      `json:"description,omitempty"`
	Chapters    []ytChapter `json:"chapters,omitempty"`
	Related     []VideoInfo `json:"related,omitempty"`
}

// ytText is a string the site sends as simpleText, as a list of runs, or — in
// the newer view models — as content. A run can carry the page it links to: a
// channel's name links to the channel.
type ytText struct {
	SimpleText string `json:"simpleText"`
	Content    string `json:"content"`
	Runs       []struct {
		Text               string `json:"text"`
		NavigationEndpoint struct {
			BrowseEndpoint struct {
				BrowseID string `json:"browseId"`
			} `json:"browseEndpoint"`
		} `json:"navigationEndpoint"`
	} `json:"runs"`
}

func (t ytText) String() string {
	if len(t.Runs) > 0 {
		var b strings.Builder
		for _, run := range t.Runs {
			b.WriteString(run.Text)
		}
		return strings.TrimSpace(b.String())
	}
	if t.SimpleText != "" {
		return strings.TrimSpace(t.SimpleText)
	}
	return strings.TrimSpace(t.Content)
}

// channelID is the channel a run of the text links to, "" when none does.
func (t ytText) channelID() string {
	for _, run := range t.Runs {
		if id := run.NavigationEndpoint.BrowseEndpoint.BrowseID; ytChannelIDValid(id) {
			return id
		}
	}
	return ""
}

// ytIDChars reports whether s is made of the characters the site's ids use.
func ytIDChars(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < 'A' || c > 'Z') && (c < 'a' || c > 'z') && (c < '0' || c > '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// ytVideoIDValid reports an 11-character video id.
func ytVideoIDValid(id string) bool { return len(id) == 11 && ytIDChars(id) }

// ytChannelIDValid reports a channel id: "UC" and 22 more characters. Ids are
// written into addresses and into the subscriptions file, so anything else is
// refused where it is read.
func ytChannelIDValid(id string) bool {
	return len(id) == 24 && strings.HasPrefix(id, "UC") && ytIDChars(id)
}

// ytCountOf reads a count the way the site writes one: "1,234,567 views",
// "1.2M views", "12K watching". Text without a number ("No views") is 0.
func ytCountOf(text string) int64 {
	i := 0
	for i < len(text) && (text[i] < '0' || text[i] > '9') {
		i++
	}
	j := i
	for j < len(text) && ((text[j] >= '0' && text[j] <= '9') || text[j] == ',' || text[j] == '.') {
		j++
	}
	if j == i {
		return 0
	}
	number := text[i:j]
	scale := 0.0
	if j < len(text) {
		switch text[j] {
		case 'K', 'k':
			scale = 1e3
		case 'M':
			scale = 1e6
		case 'B':
			scale = 1e9
		}
	}
	if scale == 0 {
		// A count written out: the separators only group its digits.
		digits := strings.ReplaceAll(strings.ReplaceAll(number, ",", ""), ".", "")
		n, err := strconv.ParseInt(digits, 10, 64)
		if err != nil {
			return 0
		}
		return n
	}
	value, err := strconv.ParseFloat(strings.ReplaceAll(number, ",", "."), 64)
	if err != nil {
		return 0
	}
	return int64(value*scale + 0.5)
}

// ytAgoUnits are the words the site counts an age in, with their length in
// seconds. A month and a year are averages: the text is already rounded to a
// whole number of them.
var ytAgoUnits = [...]struct {
	word    string
	seconds int64
}{
	{"second", 1}, {"minute", 60}, {"hour", 3600}, {"day", 86400},
	{"week", 7 * 86400}, {"month", 2629800}, {"year", 31557600},
}

// ytAgoUnix turns "3 days ago" (or "Streamed 2 weeks ago") into the time it
// names, as Unix seconds; 0 when the text is not an age. The age is kept as a
// time so a card saved today does not still say "3 days ago" next month.
func ytAgoUnix(text string, now time.Time) int64 {
	lower := strings.ToLower(text)
	if !strings.Contains(lower, "ago") {
		return 0
	}
	fields := strings.Fields(lower)
	for i := 0; i+1 < len(fields); i++ {
		n, err := strconv.Atoi(fields[i])
		if err != nil || n < 0 || n > 1000 {
			continue
		}
		for _, unit := range ytAgoUnits {
			if strings.HasPrefix(fields[i+1], unit.word) {
				return now.Unix() - int64(n)*unit.seconds
			}
		}
	}
	return 0
}

// ytAgeText words a publication time the way the site does, from the time
// itself: "just now", "5 hours ago", "3 days ago", "2 years ago". "" for no time
// and for one in the future (a premiere not started, or a wrong clock — a
// handheld boots before it has the time).
func ytAgeText(published int64, now time.Time) string {
	if published <= 0 {
		return ""
	}
	age := now.Unix() - published
	if age < 0 {
		return ""
	}
	if age < 60 {
		return "just now"
	}
	word, count := "minute", age/60
	for i := len(ytAgoUnits) - 1; i >= 1; i-- {
		if age >= ytAgoUnits[i].seconds {
			word, count = ytAgoUnits[i].word, age/ytAgoUnits[i].seconds
			break
		}
	}
	if count == 1 {
		return "1 " + word + " ago"
	}
	return strconv.FormatInt(count, 10) + " " + word + "s ago"
}

// ytVideoFrom starts a card for a video id with the fields every source has.
func ytVideoFrom(id, title, owner, channelID string) VideoInfo {
	address := "https://www.youtube.com/watch?v=" + id
	return VideoInfo{
		ID:         id,
		Title:      title,
		Uploader:   owner,
		Channel:    owner,
		ChannelID:  channelID,
		WebpageURL: address,
		URL:        address,
	}
}

// ── Cards ────────────────────────────────────────────────────────────────

// ytVideoKeys are the renderers that describe one video as a card: the view
// model the site moved to in 2025-26, and the three renderers before it.
var ytVideoKeys = map[string]bool{
	"lockupViewModel": true, "compactVideoRenderer": true, "videoRenderer": true, "gridVideoRenderer": true,
}

// ytVideosIn lists the videos an answer describes, in document order, each one
// once.
func ytVideosIn(data []byte, now time.Time) []VideoInfo {
	var out []VideoInfo
	seen := map[string]bool{}
	jsonEachKey(data, ytVideoKeys, func(key string, value []byte) {
		var v VideoInfo
		ok := false
		if key == "lockupViewModel" {
			v, ok = ytLockupVideo(value, now)
		} else {
			v, ok = ytRenderedVideo(value, now)
		}
		if ok && !seen[v.ID] {
			seen[v.ID] = true
			out = append(out, v)
		}
	})
	return out
}

// ytRenderedVideoJSON is the part of a video, compact-video or grid-video
// renderer the card needs. The three name the channel differently and a grid
// card has no length of its own (its badge carries it), so every field is
// optional.
type ytRenderedVideoJSON struct {
	VideoID            string `json:"videoId"`
	Title              ytText `json:"title"`
	OwnerText          ytText `json:"ownerText"`
	LongBylineText     ytText `json:"longBylineText"`
	ShortBylineText    ytText `json:"shortBylineText"`
	LengthText         ytText `json:"lengthText"`
	ViewCountText      ytText `json:"viewCountText"`
	ShortViewCountText ytText `json:"shortViewCountText"`
	PublishedTimeText  ytText `json:"publishedTimeText"`
}

// ytRenderedVideo reads one of the older card renderers.
func ytRenderedVideo(value []byte, now time.Time) (VideoInfo, bool) {
	var r ytRenderedVideoJSON
	if err := json.Unmarshal(value, &r); err != nil {
		return VideoInfo{}, false
	}
	id := strings.TrimSpace(r.VideoID)
	title := r.Title.String()
	if !ytVideoIDValid(id) || title == "" {
		return VideoInfo{}, false
	}
	owner := r.OwnerText
	if owner.String() == "" {
		owner = r.LongBylineText
	}
	if owner.String() == "" {
		owner = r.ShortBylineText
	}
	v := ytVideoFrom(id, title, owner.String(), owner.channelID())
	v.Duration = nativeDurationSeconds(r.LengthText.String())
	views := r.ViewCountText.String()
	if views == "" {
		views = r.ShortViewCountText.String()
	}
	v.ViewCount = ytCountOf(views)
	v.Live = strings.Contains(strings.ToLower(views), "watching")
	v.PublishedAt = ytAgoUnix(r.PublishedTimeText.String(), now)
	if v.Duration <= 0 && !v.Live {
		// A grid card's length is the badge over its picture.
		if badge := jsonFirst(value, "thumbnailOverlayTimeStatusRenderer"); badge != nil {
			var b struct {
				Text  ytText `json:"text"`
				Style string `json:"style"`
			}
			if json.Unmarshal(badge, &b) == nil {
				v.Duration = nativeDurationSeconds(b.Text.String())
				v.Live = b.Style == "LIVE"
			}
		}
	}
	return v, true
}

// ytLockupJSON is the part of a lockup view model the card needs. Its rows of
// metadata are plain strings in an order that depends on the page (a channel's
// own page leaves the channel's name out), so they are told apart by what they
// say (ytApplyMetaPart) rather than by where they are.
type ytLockupJSON struct {
	ContentID   string `json:"contentId"`
	ContentType string `json:"contentType"`
	Metadata    struct {
		LockupMetadataViewModel struct {
			Title    ytText `json:"title"`
			Metadata struct {
				ContentMetadataViewModel struct {
					MetadataRows []struct {
						MetadataParts []struct {
							Text ytText `json:"text"`
						} `json:"metadataParts"`
					} `json:"metadataRows"`
				} `json:"contentMetadataViewModel"`
			} `json:"metadata"`
		} `json:"lockupMetadataViewModel"`
	} `json:"metadata"`
}

// ytLockupInner are the two things read from inside a lockup wherever they
// sit: the badges over its picture (the length, or LIVE) and the channel its
// avatar or name links to.
var ytLockupInner = map[string]bool{"thumbnailBadgeViewModel": true, "browseEndpoint": true}

// ytLockupVideo reads a lockup view model that stands for a video. A lockup is
// also how a playlist, a mix and a podcast are shown; those have no video to
// play and are left out.
func ytLockupVideo(value []byte, now time.Time) (VideoInfo, bool) {
	var l ytLockupJSON
	if err := json.Unmarshal(value, &l); err != nil {
		return VideoInfo{}, false
	}
	id := strings.TrimSpace(l.ContentID)
	meta := l.Metadata.LockupMetadataViewModel
	title := meta.Title.String()
	if (l.ContentType != "" && l.ContentType != "LOCKUP_CONTENT_TYPE_VIDEO") || !ytVideoIDValid(id) || title == "" {
		return VideoInfo{}, false
	}
	v := ytVideoFrom(id, title, "", "")
	for _, row := range meta.Metadata.ContentMetadataViewModel.MetadataRows {
		for _, part := range row.MetadataParts {
			ytApplyMetaPart(&v, part.Text.String(), now)
		}
	}
	jsonEachKey(value, ytLockupInner, func(key string, raw []byte) {
		if key == "browseEndpoint" {
			var e struct {
				BrowseID string `json:"browseId"`
			}
			if v.ChannelID == "" && json.Unmarshal(raw, &e) == nil && ytChannelIDValid(e.BrowseID) {
				v.ChannelID = e.BrowseID
			}
			return
		}
		var badge struct {
			Text       string `json:"text"`
			BadgeStyle string `json:"badgeStyle"`
		}
		if json.Unmarshal(raw, &badge) != nil {
			return
		}
		if d := nativeDurationSeconds(badge.Text); d > 0 {
			v.Duration = d
		}
		if strings.EqualFold(strings.TrimSpace(badge.Text), "live") || strings.Contains(badge.BadgeStyle, "LIVE") {
			v.Live = true
		}
	})
	return v, true
}

// ytApplyMetaPart files one string of a lockup's metadata where it belongs: a
// view count, an age, or — whatever is left first — the channel's name.
func ytApplyMetaPart(v *VideoInfo, text string, now time.Time) {
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	lower := strings.ToLower(text)
	switch {
	case strings.Contains(lower, "watching"):
		v.Live = true
		v.ViewCount = ytCountOf(text)
	case strings.Contains(lower, "view"):
		v.ViewCount = ytCountOf(text)
	case strings.HasSuffix(lower, " ago"):
		v.PublishedAt = ytAgoUnix(text, now)
	case strings.HasPrefix(lower, "scheduled") || strings.HasPrefix(lower, "premieres"):
		// An upcoming video: nothing to file, and not a channel's name.
	default:
		if v.Uploader == "" {
			v.Uploader, v.Channel = text, text
		}
	}
}

// ── The watch page ───────────────────────────────────────────────────────

// ytWatchKeys are the parts of a "next" answer that are read: the two blocks
// under the player, the column beside it, and the player bar's markers.
var ytWatchKeys = map[string]bool{
	"videoPrimaryInfoRenderer": true, "videoSecondaryInfoRenderer": true,
	"secondaryResults": true, "markersMap": true,
}

// ytParseWatchNext reads a "next" answer. An answer with none of the parts it
// knows gives an empty ytWatchInfo, which is not an error: every part is
// optional to the player.
func ytParseWatchNext(data []byte, now time.Time) ytWatchInfo {
	var info ytWatchInfo
	jsonEachKey(data, ytWatchKeys, func(key string, value []byte) {
		switch key {
		case "videoPrimaryInfoRenderer":
			ytReadPrimaryInfo(value, &info)
		case "videoSecondaryInfoRenderer":
			ytReadSecondaryInfo(value, &info)
		case "secondaryResults":
			if len(info.Related) == 0 {
				info.Related = ytVideosIn(value, now)
			}
		case "markersMap":
			if len(info.Chapters) == 0 {
				info.Chapters = ytReadChapterMarkers(value)
			}
		}
	})
	if len(info.Chapters) == 0 {
		// A video too new (or too small) for the site to have built its
		// markers still lists its chapters in the description.
		info.Chapters = ytChaptersFromDescription(info.Description)
	}
	return info
}

// ytReadPrimaryInfo reads the block under the player: title, views, date and
// the like count on its button.
func ytReadPrimaryInfo(value []byte, info *ytWatchInfo) {
	var p struct {
		Title     ytText `json:"title"`
		ViewCount struct {
			VideoViewCountRenderer struct {
				ViewCount ytText `json:"viewCount"`
				IsLive    bool   `json:"isLive"`
			} `json:"videoViewCountRenderer"`
		} `json:"viewCount"`
		DateText ytText `json:"dateText"`
	}
	if json.Unmarshal(value, &p) != nil {
		return
	}
	info.Title = p.Title.String()
	info.Views = p.ViewCount.VideoViewCountRenderer.ViewCount.String()
	info.Live = p.ViewCount.VideoViewCountRenderer.IsLive
	info.Date = p.DateText.String()
	like := jsonFirst(value, "likeButtonViewModel")
	if like == nil {
		return
	}
	button := jsonFirst(like, "defaultButtonViewModel")
	if button == nil {
		return
	}
	var b struct {
		ButtonViewModel struct {
			Title string `json:"title"`
		} `json:"buttonViewModel"`
	}
	if json.Unmarshal(button, &b) != nil {
		return
	}
	// A video with its count hidden words the button "Like".
	if likes := strings.TrimSpace(b.ButtonViewModel.Title); strings.ContainsAny(likes, "0123456789") {
		info.Likes = likes
	}
}

// ytReadSecondaryInfo reads the block with the channel and the description.
func ytReadSecondaryInfo(value []byte, info *ytWatchInfo) {
	var s struct {
		Owner struct {
			VideoOwnerRenderer struct {
				Title               ytText `json:"title"`
				SubscriberCountText ytText `json:"subscriberCountText"`
			} `json:"videoOwnerRenderer"`
		} `json:"owner"`
		AttributedDescription struct {
			Content string `json:"content"`
		} `json:"attributedDescription"`
	}
	if json.Unmarshal(value, &s) != nil {
		return
	}
	owner := s.Owner.VideoOwnerRenderer
	info.Channel = owner.Title.String()
	info.ChannelID = owner.Title.channelID()
	info.Subscribers = owner.SubscriberCountText.String()
	info.Description = s.AttributedDescription.Content
}

// ytMarkersJSON is one entry of the player bar's markers map: a kind
// ("DESCRIPTION_CHAPTERS", "AUTO_CHAPTERS", the replay heat map) and, for the
// chapter kinds, the chapters.
type ytMarkersJSON struct {
	Key   string `json:"key"`
	Value struct {
		Chapters []struct {
			ChapterRenderer struct {
				Title                ytText  `json:"title"`
				TimeRangeStartMillis float64 `json:"timeRangeStartMillis"`
			} `json:"chapterRenderer"`
		} `json:"chapters"`
	} `json:"value"`
}

// ytReadChapterMarkers reads the chapters out of the markers map. The ones
// the uploader wrote win over the ones the site worked out.
func ytReadChapterMarkers(value []byte) []ytChapter {
	var maps []ytMarkersJSON
	if json.Unmarshal(value, &maps) != nil {
		return nil
	}
	var first []ytChapter
	for _, m := range maps {
		list := make([]ytChapter, 0, len(m.Value.Chapters))
		for _, c := range m.Value.Chapters {
			if title := c.ChapterRenderer.Title.String(); title != "" {
				list = append(list, ytChapter{Start: c.ChapterRenderer.TimeRangeStartMillis / 1000, Title: title})
			}
		}
		list = ytCleanChapters(list)
		if len(list) == 0 {
			continue
		}
		if m.Key == "DESCRIPTION_CHAPTERS" {
			return list
		}
		if first == nil {
			first = list
		}
	}
	return first
}

// ytCleanChapters orders chapters by their start and drops any that do not
// move forward. One chapter is not a list: fewer than two gives none.
func ytCleanChapters(list []ytChapter) []ytChapter {
	sort.SliceStable(list, func(i, j int) bool { return list[i].Start < list[j].Start })
	out := list[:0]
	for _, c := range list {
		if c.Start < 0 || (len(out) > 0 && c.Start <= out[len(out)-1].Start) {
			continue
		}
		out = append(out, c)
	}
	if len(out) < 2 {
		return nil
	}
	return out
}

// ytChaptersFromDescription reads a chapter list written into a description,
// by the site's own rule: at least three stamped lines in rising order, the
// first at 0:00. Stamps that do not start such a run (a "see 12:40" in the
// middle of a sentence's line) are not chapters.
func ytChaptersFromDescription(description string) []ytChapter {
	var run []ytChapter
	for _, line := range strings.Split(description, "\n") {
		start, title, ok := ytChapterLine(line)
		if !ok {
			continue
		}
		switch {
		case start == 0:
			if len(run) >= 3 {
				return run
			}
			run = []ytChapter{{Start: 0, Title: title}}
		case len(run) > 0 && start > run[len(run)-1].Start:
			run = append(run, ytChapter{Start: start, Title: title})
		default:
			if len(run) >= 3 {
				return run
			}
			run = nil
		}
	}
	if len(run) >= 3 {
		return run
	}
	return nil
}

// ytChapterLine reads "0:00 Intro", "[1:02:03] The end" or "- 4:10 – Setup": a
// stamp at the start of the line, after any bullet or bracket, and a title
// after it.
func ytChapterLine(line string) (float64, string, bool) {
	s := strings.TrimLeft(strings.TrimSpace(line), "-–—•*·#▶►[( \t")
	i := 0
	for i < len(s) && ((s[i] >= '0' && s[i] <= '9') || s[i] == ':') {
		i++
	}
	start, ok := ytStampSeconds(s[:i])
	if !ok {
		return 0, "", false
	}
	title := strings.TrimSpace(strings.TrimLeft(s[i:], "])-–—:|. \t"))
	if title == "" {
		return 0, "", false
	}
	return start, title, true
}

// ytStampSeconds reads "4:10" or "1:02:03". The minutes and seconds after the
// first part stay under sixty, so "10:75" is not a time.
func ytStampSeconds(stamp string) (float64, bool) {
	parts := strings.Split(stamp, ":")
	if len(parts) < 2 || len(parts) > 3 {
		return 0, false
	}
	total := 0
	for i, part := range parts {
		if part == "" || len(part) > 3 {
			return 0, false
		}
		n, err := strconv.Atoi(part)
		if err != nil || (i > 0 && (n >= 60 || len(part) != 2)) {
			return 0, false
		}
		total = total*60 + n
	}
	return float64(total), true
}

// ytChapterAt is the index of the chapter that holds pos (seconds), -1 before
// the first one or with no chapters.
func ytChapterAt(chapters []ytChapter, pos float64) int {
	at := -1
	for i, c := range chapters {
		if c.Start > pos+0.001 {
			break
		}
		at = i
	}
	return at
}

// ── A channel ────────────────────────────────────────────────────────────

// ytParseChannelVideos reads a channel's Videos tab: the channel's name as
// the page states it, and the videos, newest first as the tab lists them.
// The cards of a channel's own page do not repeat its name or id, so both are
// filled in from the page's own facts (id is the channel that was asked for).
func ytParseChannelVideos(data []byte, id string, now time.Time) (string, []VideoInfo) {
	name := ""
	if meta := jsonFirst(data, "channelMetadataRenderer"); meta != nil {
		var m struct {
			Title string `json:"title"`
		}
		if json.Unmarshal(meta, &m) == nil {
			name = strings.TrimSpace(m.Title)
		}
	}
	videos := ytVideosIn(data, now)
	for i := range videos {
		if videos[i].ChannelID == "" {
			videos[i].ChannelID = id
		}
		if videos[i].Uploader == "" {
			videos[i].Uploader, videos[i].Channel = name, name
		}
	}
	return name, videos
}

// ytParseFeed reads a channel's Atom feed (feeds/videos.xml): the channel's
// name and its latest uploads. The feed is written by a machine in one fixed
// shape, so the handful of tags are read where they stand rather than through
// a general XML reader. Shorts (linked as /shorts/) are left out: the feed of
// a subscription is the channel's videos. id is the channel that was asked
// for; the feed's own entries name it too, but not always in full.
func ytParseFeed(data []byte, id string) (string, []VideoInfo) {
	doc := string(data)
	head := doc
	if at := strings.Index(doc, "<entry>"); at >= 0 {
		head = doc[:at]
	}
	channel := ytXMLText(ytXMLTag(head, "name"))
	var videos []VideoInfo
	rest := doc
	for {
		start := strings.Index(rest, "<entry>")
		if start < 0 {
			break
		}
		length := strings.Index(rest[start:], "</entry>")
		if length < 0 {
			break
		}
		entry := rest[start : start+length]
		rest = rest[start+length+len("</entry>"):]

		videoID := strings.TrimSpace(ytXMLTag(entry, "yt:videoId"))
		title := ytXMLText(ytXMLTag(entry, "title"))
		if !ytVideoIDValid(videoID) || title == "" {
			continue
		}
		if strings.Contains(ytXMLAttr(entry, "link", "href"), "/shorts/") {
			continue
		}
		owner := ytXMLText(ytXMLTag(entry, "name"))
		if owner == "" {
			owner = channel
		}
		channelID := strings.TrimSpace(ytXMLTag(entry, "yt:channelId"))
		if !ytChannelIDValid(channelID) {
			channelID = id
		}
		v := ytVideoFrom(videoID, title, owner, channelID)
		if at, err := time.Parse(time.RFC3339, strings.TrimSpace(ytXMLTag(entry, "published"))); err == nil {
			v.PublishedAt = at.Unix()
		}
		if views, err := strconv.ParseInt(ytXMLAttr(entry, "media:statistics", "views"), 10, 64); err == nil && views > 0 {
			v.ViewCount = views
		}
		videos = append(videos, v)
	}
	return channel, videos
}

// ytXMLTag is the text inside the first <name> element of s, "" when there is
// none. The tag may carry attributes; a longer tag that merely starts with the
// same letters ("<name" in "<namespace>") is not it.
func ytXMLTag(s, name string) string {
	open := "<" + name
	from := 0
	for {
		at := strings.Index(s[from:], open)
		if at < 0 {
			return ""
		}
		at += from
		after := at + len(open)
		if after >= len(s) {
			return ""
		}
		if s[after] != '>' && s[after] != ' ' {
			from = after
			continue
		}
		gt := strings.IndexByte(s[after:], '>')
		if gt < 0 {
			return ""
		}
		body := s[after+gt+1:]
		end := strings.Index(body, "</"+name+">")
		if end < 0 {
			return ""
		}
		return body[:end]
	}
}

// ytXMLAttr is the value of attr on the first <name …> tag of s, "" when the
// tag or the attribute is missing.
func ytXMLAttr(s, name, attr string) string {
	at := strings.Index(s, "<"+name+" ")
	if at < 0 {
		return ""
	}
	end := strings.IndexByte(s[at:], '>')
	if end < 0 {
		return ""
	}
	tag := s[at : at+end]
	key := " " + attr + `="`
	k := strings.Index(tag, key)
	if k < 0 {
		return ""
	}
	value := tag[k+len(key):]
	quote := strings.IndexByte(value, '"')
	if quote < 0 {
		return ""
	}
	return html.UnescapeString(value[:quote])
}

// ytXMLText is an element's text as the reader sees it: entities decoded,
// ends trimmed.
func ytXMLText(s string) string {
	return strings.TrimSpace(html.UnescapeString(s))
}

// ── SponsorBlock ─────────────────────────────────────────────────────────

// sbParseSegments reads a hash-prefix answer: the stretches to skip in
// videoID, ordered by their start. The answer lists every video whose hash
// starts with the prefix that was asked for — that is what keeps the question
// private — so the other videos in it are passed over.
func sbParseSegments(data []byte, videoID string) []sbSegment {
	var doc []struct {
		VideoID  string `json:"videoID"`
		Segments []struct {
			Category   string    `json:"category"`
			ActionType string    `json:"actionType"`
			Segment    []float64 `json:"segment"`
		} `json:"segments"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		return nil
	}
	var out []sbSegment
	for _, entry := range doc {
		if entry.VideoID != videoID {
			continue
		}
		for _, s := range entry.Segments {
			// "mute", "poi" and "full" stretches are not ones to jump over.
			if s.ActionType != "" && s.ActionType != "skip" {
				continue
			}
			if len(s.Segment) != 2 || sbCategoryLabel(s.Category) == "" {
				continue
			}
			start, end := s.Segment[0], s.Segment[1]
			if start < 0 || end-start < sbMinSegment {
				continue
			}
			out = append(out, sbSegment{Start: start, End: end, Category: s.Category})
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}
