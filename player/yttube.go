package main

// yttube.go — asking for what the player and the Media screen show around a
// YouTube video: the videos beside it, its chapters, its channel, the
// stretches SponsorBlock lists for it, and a channel's uploads.
//
// The stream path (youtubenative.go, yt-dlp) answers "what do I play". This
// file answers what SmartTube made people expect next to that: what to watch
// afterwards, where the sponsor read ends, who made the video and what else
// they made. None of it needs an account: the watch page's "next" answer and a
// channel's Videos tab are what the site sends any visitor, a channel's feed
// is public Atom, and SponsorBlock is asked by hash prefix (sponsorblock.go).
//
// Everything here is optional to playback. A request that fails leaves a
// video without chapters or suggestions, never without a picture; it is
// logged, remembered for a couple of minutes so a bad network is not asked on
// every frame, and tried again later. Answers are kept in the shared cache —
// a video's suggestions for hours, its segments for a day — so resuming a
// video, or opening Media again, costs no request.
//
// Threading: the ytTube table is the main thread's. A request runs on its own
// goroutine and hands its answer over with tbxPost, like every other fetch
// that feeds a screen.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// ytTubeMaxBody caps a page answer. A "next" answer is 300–900 KB; a
	// broken one must not become a multi-megabyte allocation.
	ytTubeMaxBody = int64(6 << 20)
	// ytTubeSmallBody caps a feed, a segment list and a suggestion list.
	ytTubeSmallBody = int64(1 << 20)
	// ytTubeTimeout bounds one request of this file.
	ytTubeTimeout = 15 * time.Second
	// ytExtrasKeep is how many videos' facts stay in memory.
	ytExtrasKeep = 12
	// ytExtrasRetryAfter is how long a failed request waits before the next
	// frame may ask again.
	ytExtrasRetryAfter = 2 * time.Minute
	// ytInfoCacheFor and sbCacheFor are how long an answer is reused from the
	// shared cache: suggestions move slowly, and a video's marked stretches
	// almost never do.
	ytInfoCacheFor = 6 * time.Hour
	sbCacheFor     = 24 * time.Hour

	// sbEndpoint is SponsorBlock's hash-prefix lookup.
	sbEndpoint = "https://sponsor.ajay.app/api/skipSegments/"
	// sbHashPrefix is how much of the id's hash is sent: four hex characters,
	// the shortest the service accepts, so the answer covers the most videos.
	sbHashPrefix = 4

	// ytChannelVideosParams opens a channel on its Videos tab (the value the
	// site's own tab link carries).
	ytChannelVideosParams = "EgZ2aWRlb3PyBgQKAjoA"
)

// ytLoadState is where one request for a video's facts stands.
type ytLoadState int

const (
	ytNotAsked ytLoadState = iota
	ytLoading
	ytLoaded
	ytFailed
)

// ytExtras is what is known about one video besides its stream.
type ytExtras struct {
	id string

	info      ytWatchInfo
	infoState ytLoadState
	infoAt    time.Time // when its last request ended

	// segs are SponsorBlock's stretches, ordered by start; segDone marks the
	// ones already jumped (or chosen to be watched) in this viewing.
	segs     []sbSegment
	segDone  []bool
	segState ytLoadState
	segAt    time.Time

	// votes is Return YouTube Dislike's count for the video (videodislikes.go),
	// kept beside the watch page's facts so the player shows both from one
	// table.
	votes      videoVotes
	votesState ytLoadState
	votesAt    time.Time
}

// ytTube is the table of videos' facts. Main thread only.
var ytTube struct {
	extras map[string]*ytExtras
	order  []string // ids, least recently used first
	// gen moves whenever an answer lands, so a list built from one (a row of
	// suggestions) knows to be built again.
	gen uint64
}

// ytExtrasPeek is a video's entry when there is one.
func ytExtrasPeek(id string) *ytExtras {
	if id == "" {
		return nil
	}
	return ytTube.extras[id]
}

// ytExtrasFor is a video's entry, made when it is new. The table keeps the
// ytExtrasKeep most recently used videos. nil for an id that is not one.
func ytExtrasFor(id string) *ytExtras {
	if !ytVideoIDValid(id) {
		return nil
	}
	if e := ytTube.extras[id]; e != nil {
		if n := len(ytTube.order); n > 0 && ytTube.order[n-1] != id {
			for i, other := range ytTube.order {
				if other == id {
					copy(ytTube.order[i:], ytTube.order[i+1:])
					ytTube.order[n-1] = id
					break
				}
			}
		}
		return e
	}
	if ytTube.extras == nil {
		ytTube.extras = map[string]*ytExtras{}
	}
	e := &ytExtras{id: id}
	ytTube.extras[id] = e
	ytTube.order = append(ytTube.order, id)
	for len(ytTube.order) > ytExtrasKeep {
		delete(ytTube.extras, ytTube.order[0])
		ytTube.order = ytTube.order[1:]
	}
	return e
}

// ytRequestDue reports whether a request in state may start now.
func ytRequestDue(state ytLoadState, endedAt time.Time) bool {
	switch state {
	case ytNotAsked:
		return true
	case ytFailed:
		return time.Since(endedAt) >= ytExtrasRetryAfter
	}
	return false
}

// ytRequestInfo asks for a video's watch-page facts unless they are here, on
// their way, or failed a moment ago. Main thread; it returns at once.
func ytRequestInfo(id string) {
	e := ytExtrasFor(id)
	if e == nil || !ytRequestDue(e.infoState, e.infoAt) {
		return
	}
	e.infoState = ytLoading
	go func() {
		info, err := ytLoadWatchInfo(id)
		tbxPost(func() {
			e := ytExtrasFor(id)
			if e == nil {
				return
			}
			e.infoAt = time.Now()
			if err != nil {
				e.infoState = ytFailed
				logDebug("youtube", "nothing to show beside %s: %v", id, err)
			} else {
				e.info, e.infoState = info, ytLoaded
			}
			ytTube.gen++
		})
	}()
}

// ytRequestSegments asks SponsorBlock for a video's stretches, under the same
// rules as ytRequestInfo.
func ytRequestSegments(id string) {
	e := ytExtrasFor(id)
	if e == nil || !ytRequestDue(e.segState, e.segAt) {
		return
	}
	e.segState = ytLoading
	go func() {
		segs, err := sbLoadSegments(id)
		tbxPost(func() {
			e := ytExtrasFor(id)
			if e == nil {
				return
			}
			e.segAt = time.Now()
			if err != nil {
				e.segState = ytFailed
				logDebug("youtube", "no SponsorBlock answer for %s: %v", id, err)
				return
			}
			e.segs, e.segDone, e.segState = segs, make([]bool, len(segs)), ytLoaded
			ytTube.gen++
		})
	}()
}

// ytRelatedFor is the list of videos shown beside id, when it is known. It
// asks for it otherwise (ok false: the list is on its way, or cannot be had
// right now).
func ytRelatedFor(id string) ([]VideoInfo, bool) {
	if e := ytExtrasPeek(id); e != nil && e.infoState == ytLoaded {
		return e.info.Related, true
	}
	ytRequestInfo(id)
	return nil, false
}

// ── Workers ──────────────────────────────────────────────────────────────

// ytCacheRead returns a cached answer, nil when there is none (or no cache).
func ytCacheRead(key string) []byte {
	db, err := openSharedCache("jukahub.cache")
	if err != nil {
		return nil
	}
	data, err := cacheGet(db, key)
	if err != nil {
		return nil
	}
	return data
}

// ytCacheWrite keeps an answer for ttl. A cache that cannot be written only
// costs the next request.
func ytCacheWrite(key string, data []byte, ttl time.Duration) {
	if db, err := openSharedCache("jukahub.cache"); err == nil {
		_ = cacheSet(db, key, data, ttl)
	}
}

// ytLoadWatchInfo returns a video's watch-page facts: from the cache when it
// has them, else from the site. A page with no suggestions (the site sends
// none to some visitors) gets a search for the video's own title instead, so
// "what next" always has an answer.
func ytLoadWatchInfo(id string) (ytWatchInfo, error) {
	key := "ytnext:" + id
	if cached := ytCacheRead(key); len(cached) > 0 {
		var info ytWatchInfo
		if json.Unmarshal(cached, &info) == nil && (info.Title != "" || len(info.Related) > 0) {
			return info, nil
		}
	}
	if !IsOnline() {
		return ytWatchInfo{}, errors.New("not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), ytTubeTimeout)
	defer cancel()
	data, err := ytWebPost(ctx, "next", map[string]interface{}{
		"context":        nativeSearchClientContext(),
		"videoId":        id,
		"contentCheckOk": true,
		"racyCheckOk":    true,
	})
	if err != nil {
		return ytWatchInfo{}, err
	}
	info := ytParseWatchNext(data, time.Now())
	if info.Title == "" && len(info.Related) == 0 && len(info.Chapters) == 0 {
		return ytWatchInfo{}, errors.New("the watch page had none of the parts this reader knows")
	}
	info.Related = ytDropVideo(info.Related, id)
	if len(info.Related) == 0 && info.Title != "" {
		query := info.Title
		if info.Channel != "" {
			query = info.Channel + " " + info.Title
		}
		if page, searchErr := postNativeSearch(ctx, nativeSearchRequestBody(query), false); searchErr == nil {
			info.Related = ytDropVideo(page.videos, id)
		}
	}
	if raw, err := json.Marshal(info); err == nil {
		ytCacheWrite(key, raw, ytInfoCacheFor)
	}
	return info, nil
}

// ytDropVideo returns list without the video id: a video is not its own
// suggestion.
func ytDropVideo(list []VideoInfo, id string) []VideoInfo {
	out := make([]VideoInfo, 0, len(list))
	for _, v := range list {
		if v.ID != id {
			out = append(out, v)
		}
	}
	return out
}

// sbLoadSegments returns the stretches SponsorBlock lists for a video, from
// the cache or the service. A video nobody marked is an empty list, not an
// error, and is cached like any other answer.
func sbLoadSegments(id string) ([]sbSegment, error) {
	key := "sponsorblock:" + id
	if cached := ytCacheRead(key); len(cached) > 0 {
		var segs []sbSegment
		if json.Unmarshal(cached, &segs) == nil {
			return segs, nil
		}
	}
	if !IsOnline() {
		return nil, errors.New("not connected")
	}
	sum := sha256.Sum256([]byte(id))
	query := url.Values{}
	for _, c := range sbCategories {
		query.Add("category", c.id)
	}
	address := sbEndpoint + hex.EncodeToString(sum[:])[:sbHashPrefix] + "?" + query.Encode()
	ctx, cancel := context.WithTimeout(context.Background(), ytTubeTimeout)
	defer cancel()
	data, status, err := ytTubeGet(ctx, address, false, ytTubeSmallBody)
	if err != nil {
		return nil, err
	}
	segs := []sbSegment{}
	switch status {
	case http.StatusOK:
		segs = append(segs, sbParseSegments(data, id)...)
	case http.StatusNotFound:
		// No video with this prefix has a stretch marked.
	default:
		return nil, fmt.Errorf("SponsorBlock answered HTTP %d", status)
	}
	if raw, err := json.Marshal(segs); err == nil {
		ytCacheWrite(key, raw, sbCacheFor)
	}
	return segs, nil
}

// ytWebPost sends one request to a page endpoint of the site ("next",
// "browse") as its web client — the same identity the native search announces
// — and returns the body.
func ytWebPost(ctx context.Context, endpoint string, body map[string]interface{}) ([]byte, error) {
	raw, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	address := fmt.Sprintf("https://www.youtube.com/youtubei/v1/%s?key=%s&prettyPrint=false", endpoint, youtubeWebAPIKey)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, address, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	setWebBrowserHeaders(req, "same-origin", "cors", "empty")
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Origin", "https://www.youtube.com")
	req.Header.Set("X-Youtube-Client-Name", "1")
	req.Header.Set("X-Youtube-Client-Version", nativeSearchClientVersion())
	resp, err := nativeSearchHTTPClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s answered %s", endpoint, resp.Status)
	}
	return io.ReadAll(io.LimitReader(resp.Body, ytTubeMaxBody))
}

// ytTubeGet fetches a small document and returns its body and status. browser
// dresses the request as the mobile browser the site's own pages are fetched
// as; otherwise the request names the app, which is what a public API asks of
// its clients.
func ytTubeGet(ctx context.Context, address string, browser bool, limit int64) ([]byte, int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	if browser {
		setWebBrowserHeaders(req, "none", "navigate", "document")
	} else {
		req.Header.Set("User-Agent", "JukaHub/"+versionString(nil))
	}
	resp, err := nativeSearchHTTPClient().Do(req)
	if err != nil {
		return nil, 0, err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit))
	if err != nil {
		return nil, resp.StatusCode, err
	}
	return data, resp.StatusCode, nil
}

// ── Channels ─────────────────────────────────────────────────────────────

// ytFetchFeed returns a channel's name and latest uploads from its feed: the
// videos-only feed first (no Shorts, no streams), then the channel's whole
// feed — a channel that only streams has no videos-only feed at all.
func ytFetchFeed(ctx context.Context, channelID string) (string, []VideoInfo, error) {
	if !ytChannelIDValid(channelID) {
		return "", nil, errors.New("not a channel id")
	}
	addresses := [2]string{
		"https://www.youtube.com/feeds/videos.xml?playlist_id=UULF" + channelID[2:],
		"https://www.youtube.com/feeds/videos.xml?channel_id=" + channelID,
	}
	name := ""
	var lastErr error
	for _, address := range addresses {
		data, status, err := ytTubeGet(ctx, address, true, ytTubeSmallBody)
		if err != nil {
			if ctx.Err() != nil {
				return "", nil, err
			}
			lastErr = err
			continue
		}
		if status != http.StatusOK {
			lastErr = fmt.Errorf("the channel's feed answered HTTP %d", status)
			continue
		}
		feedName, videos := ytParseFeed(data, channelID)
		if feedName != "" {
			name = feedName
		}
		if len(videos) > 0 {
			return name, videos, nil
		}
	}
	if name != "" {
		// A feed that names the channel and lists nothing is a channel with
		// no uploads to show, which is an answer.
		return name, nil, nil
	}
	if lastErr == nil {
		lastErr = errors.New("the channel's feed listed nothing")
	}
	return "", nil, lastErr
}

// ytFetchChannelVideos returns a channel's Videos tab — about thirty cards,
// with the lengths and view counts a feed does not carry — and falls back to
// the feed when the tab cannot be read.
func ytFetchChannelVideos(ctx context.Context, channelID string) (string, []VideoInfo, error) {
	if !ytChannelIDValid(channelID) {
		return "", nil, errors.New("not a channel id")
	}
	data, err := ytWebPost(ctx, "browse", map[string]interface{}{
		"context":  nativeSearchClientContext(),
		"browseId": channelID,
		"params":   ytChannelVideosParams,
	})
	if err == nil {
		if name, videos := ytParseChannelVideos(data, channelID, time.Now()); len(videos) > 0 {
			return name, videos, nil
		}
		err = errors.New("no video on the channel's Videos tab")
	}
	if ctx.Err() != nil {
		return "", nil, ctx.Err()
	}
	logDebug("youtube", "channel %s: Videos tab not read (%v); using its feed", channelID, err)
	return ytFetchFeed(ctx, channelID)
}

// ytChannelOfVideo finds the channel a video belongs to when its card did not
// say (a card saved before cards carried it): the watch page names it.
func ytChannelOfVideo(videoID string) (id, name string, err error) {
	info, err := ytLoadWatchInfo(videoID)
	if err != nil {
		return "", "", err
	}
	if !ytChannelIDValid(info.ChannelID) {
		return "", "", errors.New("the watch page did not name the channel")
	}
	return info.ChannelID, strings.TrimSpace(info.Channel), nil
}
