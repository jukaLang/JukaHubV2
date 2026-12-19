package main

// videosponsor.go — SponsorBlock: the sponsor segments of the YouTube video on
// screen are skipped without a press, the way SmartTube's SponsorBlock does it.
//
// The list is the crowd's, not YouTube's: SponsorBlock publishes the seconds
// its users marked as a sponsor read, a self-promotion, an intro or an outro,
// and the player asks for the list once per video, in the background, over the
// same transport the native YouTube client uses (so a firmware with an empty
// certificate store still reaches it). The request carries only a short prefix
// of the SHA-256 of the video id, never the id itself, so the service cannot
// tell which of the videos under that prefix is playing. The answer is kept
// in memory for the session and in the shared cache for a day, so a replay or
// the next start costs no request. The request is made only while a video is
// really playing, and a video whose list could not be fetched waits
// videoSponsorRetry before it is asked again, so an offline card dials nothing
// and a blocked network costs one attempt, not one per frame.
//
// A segment is skipped once per viewing: the position jumps to its end, a
// toast names what was skipped, and the same segment is not skipped again if
// the user seeks back into it. Touching or overlapping segments are joined
// into one jump (one decoder restart, not several), and a jump that would
// save less than videoSponsorMinLeft is left alone. Starting playback afresh (a
// new video, opening this one again from its start, or Repeat) or letting it
// reach its end clears the skipped set, so a rewatch skips again. The gathered
// seek machinery is not used — a skip is not a press, so
// it must not flash "−10 s" or wait for a settle — and a skip is not started
// while the user's own seek is still gathering, so the two never fight over
// the position.
//
// The switch is the "Skip sponsors" row of the player's settings sheet
// (videosheet.go) and is saved with the user config like every other setting.
// The segments also mark the seek bar in their category colours
// (videochrome.go), so a sponsor is visible before it arrives.

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// videoSponsorKey is the Custom value the switch lives in. Unset means on:
	// skipping a sponsor read is what the feature is for.
	videoSponsorKey = "video_skip_sponsors"
	// videoSponsorHashPrefix is how much of the video id's SHA-256 is sent.
	// Five hex characters is what SponsorBlock recommends: short enough that
	// the service only sees a group of videos, long enough to keep the answer
	// small.
	videoSponsorHashPrefix = 5
	// videoSponsorCacheKey prefixes the shared-cache entry for one video's
	// list, apart from the keys of the media caches around it.
	videoSponsorCacheKey = "videosponsor:"
	// videoSponsorCacheFor is how long a video's list is reused: the crowd's
	// marks almost never move.
	videoSponsorCacheFor = 24 * time.Hour
	// videoSponsorMaxBody bounds one answer.
	videoSponsorMaxBody = 1 << 20
	// videoSponsorTimeout bounds one request.
	videoSponsorTimeout = 8 * time.Second
	// videoSponsorRetry is how long a video whose list could not be fetched
	// waits before it is asked again.
	videoSponsorRetry = 2 * time.Minute
	// videoSponsorMaxSegments bounds one list; a long podcast has a dozen.
	videoSponsorMaxSegments = 200
	// videoSponsorMinSegment is the shortest segment worth a jump: restarting
	// the decoders takes about as long as a shorter stretch plays.
	videoSponsorMinSegment = 1.0
	// videoSponsorMinLeft is how much of a segment must be left for a jump to
	// be made: with less, the jump saves less than it costs to restart.
	videoSponsorMinLeft = 1.0
	// videoSponsorJoinGap is how close the next segment may start for it to go
	// in the same jump: a sponsor read that runs into the self-promotion after
	// it is one restart of the decoders, not two.
	videoSponsorJoinGap = 0.5
	// videoSponsorLead starts a skip this far before the segment, so the cut
	// lands before the sponsor's first word rather than a frame after it.
	videoSponsorLead = 0.25
	// videoSponsorMarksMost bounds the ticks drawn on one seek bar.
	videoSponsorMarksMost = 60
)

// Package variables so tests can point the fetch at a local server, an offline
// check, an in-memory cache or a fake fetch.
var (
	videoSponsorAPI        = "https://sponsor.ajay.app/api/skipSegments"
	videoSponsorOnline     = IsOnline
	videoSponsorCacheRead  = ytCacheRead
	videoSponsorCacheWrite = ytCacheWrite
	videoSponsorFetchFunc  = videoSponsorFetch
)

// videoSponsorKind is one SponsorBlock category the player knows: the id the
// service uses, the word the skip toast shows, and SponsorBlock's own colour
// for the seek bar (the end credits' navy is lightened to show on a dark bar).
type videoSponsorKind struct {
	id    string
	label string
	r     uint8
	g     uint8
	b     uint8
}

// videoSponsorKinds is what is asked for and skipped, in the order the request
// names them. "poi_highlight" (a point, not a cut) and "music_offtopic" (it
// would cut the music out of a music video) are left out on purpose.
var videoSponsorKinds = [...]videoSponsorKind{
	{"sponsor", "sponsor", 0, 212, 0},
	{"selfpromo", "self-promotion", 255, 255, 0},
	{"interaction", "subscribe reminder", 204, 0, 255},
	{"intro", "intro", 0, 255, 255},
	{"outro", "outro", 60, 90, 255},
	{"preview", "preview/recap", 0, 143, 214},
	{"hook", "hook/greetings", 57, 86, 153},
	{"filler", "filler", 115, 0, 255},
}

// videoSegment is one stretch of a video the crowd marked, in seconds of it.
type videoSegment struct {
	Start    float64
	End      float64
	Category string
}

// videoSponsorReply is the shape of the hash-prefix endpoint's answer: an
// array of videos, each with its segments. The prefix matches several videos
// on purpose, so the entry for the id asked about is picked out locally.
type videoSponsorReply []struct {
	VideoID  string            `json:"videoID"`
	Segments []json.RawMessage `json:"segments"`
}

// videoSponsorRawSegment is one entry of a reply's segments array. It is read
// one entry at a time so a single bad entry is dropped on its own.
type videoSponsorRawSegment struct {
	Category   string    `json:"category"`
	ActionType string    `json:"actionType"`
	Segment    []float64 `json:"segment"`
}

// videoSponsorEntry is one video's list, or the empty list that says the crowd
// has not marked that video.
type videoSponsorEntry struct {
	segments []videoSegment
}

// videoSponsor is the session's cache of segment lists, plus the segments
// already skipped in this viewing. Only this file touches it, under its lock,
// because the fetches run on their own goroutines.
var videoSponsor struct {
	mu      sync.Mutex
	lists   map[string]videoSponsorEntry // video id → its list
	asking  map[string]bool              // ids with a fetch in flight
	retry   map[string]time.Time         // ids whose fetch failed, until when
	skipped map[string]map[string]bool   // video id → "start-end" already skipped
}

// videoSponsorCategoriesJSON is the category filter the request carries, as
// the JSON array SponsorBlock expects.
func videoSponsorCategoriesJSON() string {
	ids := make([]string, len(videoSponsorKinds))
	for i, kind := range videoSponsorKinds {
		ids[i] = kind.id
	}
	raw, _ := json.Marshal(ids)
	return string(raw)
}

// videoSponsorKnown reports whether category is one this player applies.
func videoSponsorKnown(category string) bool {
	for _, kind := range videoSponsorKinds {
		if kind.id == category {
			return true
		}
	}
	return false
}

// videoSponsorLabel is what a skip is called in its toast.
func videoSponsorLabel(category string) string {
	for _, kind := range videoSponsorKinds {
		if kind.id == category {
			return kind.label
		}
	}
	return "segment"
}

// videoSponsorColor is the seek-bar tick colour for a category, SponsorBlock's
// own. An unknown category gets the sponsor green rather than vanishing.
func videoSponsorColor(category string) sdl.Color {
	for _, kind := range videoSponsorKinds {
		if kind.id == category {
			return sdl.Color{R: kind.r, G: kind.g, B: kind.b, A: 255}
		}
	}
	return sdl.Color{R: 0, G: 212, B: 0, A: 255}
}

// videoSponsorDecodeReply reads the endpoint's answer, which must be a JSON
// array. Anything else (an error page, an object, null) is refused, never
// guessed at.
func videoSponsorDecodeReply(body []byte) (videoSponsorReply, bool) {
	body = bytes.TrimSpace(body)
	if len(body) == 0 || body[0] != '[' {
		return nil, false
	}
	var reply videoSponsorReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil, false
	}
	return reply, true
}

// videoSponsorReplySegments picks videoID out of a reply and returns its list
// in playing order. A segment with no length, a negative, non-finite or
// non-numeric time, a short stretch, an unknown category or a non-skip action
// is dropped on its own; the rest of the list stays.
func videoSponsorReplySegments(reply videoSponsorReply, videoID string) []videoSegment {
	out := make([]videoSegment, 0, 8)
	for _, video := range reply {
		if video.VideoID != videoID {
			continue
		}
		for _, rawSegment := range video.Segments {
			var s videoSponsorRawSegment
			if err := json.Unmarshal(rawSegment, &s); err != nil {
				continue
			}
			action := strings.ToLower(strings.TrimSpace(s.ActionType))
			if action != "" && action != "skip" {
				continue
			}
			if len(s.Segment) < 2 {
				continue
			}
			start, end := s.Segment[0], s.Segment[1]
			if math.IsNaN(start) || math.IsNaN(end) || math.IsInf(start, 0) || math.IsInf(end, 0) {
				continue
			}
			if start < 0 || end-start < videoSponsorMinSegment {
				continue
			}
			category := strings.ToLower(strings.TrimSpace(s.Category))
			if !videoSponsorKnown(category) {
				continue
			}
			if len(out) >= videoSponsorMaxSegments {
				break
			}
			out = append(out, videoSegment{
				Start:    start,
				End:      end,
				Category: category,
			})
		}
		if len(out) >= videoSponsorMaxSegments {
			break
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// videoSponsorParse reads the endpoint's answer for videoID. A body that is
// not a JSON array is no segments, never a panic.
func videoSponsorParse(body []byte, videoID string) []videoSegment {
	reply, ok := videoSponsorDecodeReply(body)
	if !ok {
		return nil
	}
	return videoSponsorReplySegments(reply, videoID)
}

// videoSponsorAt is the segment playing at seconds, if any. The lead is taken
// into account, so a segment is entered a moment before it starts; the end of
// a segment is not in it (the skip lands past it).
func videoSponsorAt(segments []videoSegment, seconds float64) (videoSegment, bool) {
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) {
		return videoSegment{}, false
	}
	for _, seg := range segments {
		if seconds >= seg.Start-videoSponsorLead && seconds < seg.End {
			return seg, true
		}
	}
	return videoSegment{}, false
}

// videoSponsorTarget is the jump for the moment seconds: the segment at that
// moment and every segment that overlaps or starts within videoSponsorJoinGap
// of its end. Those go in one jump, so touching segments do not restart the
// decoders twice. A jump that would save less than videoSponsorMinLeft is not
// made: the restart would cost more than the stretch left.
func videoSponsorTarget(segments []videoSegment, seconds float64) (float64, []videoSegment, bool) {
	primary, ok := videoSponsorAt(segments, seconds)
	if !ok {
		return 0, nil, false
	}
	primaryIdx := -1
	for i, seg := range segments {
		if seg == primary {
			primaryIdx = i
			break
		}
	}
	if primaryIdx < 0 {
		return 0, nil, false
	}
	used := make([]bool, len(segments))
	used[primaryIdx] = true
	covered := make([]videoSegment, 0, 2)
	covered = append(covered, primary)
	target := primary.End
	for moved := true; moved; {
		moved = false
		for i, seg := range segments {
			if used[i] {
				continue
			}
			if seg.Start <= target+videoSponsorJoinGap && seg.End > target {
				used[i] = true
				covered = append(covered, seg)
				target = seg.End
				moved = true
			}
		}
	}
	if target-seconds < videoSponsorMinLeft {
		return 0, nil, false
	}
	return target, covered, true
}

// videoSponsorEnabledIn reads the switch out of a Custom map: unset or
// unreadable is on, because a switch that was never touched must not turn the
// feature off by accident.
func videoSponsorEnabledIn(custom map[string]interface{}) bool {
	s, ok := customString(custom, videoSponsorKey)
	if !ok {
		return true
	}
	on, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return true
	}
	return on
}

// videoSponsorEnabled reports the switch as the user set it.
func videoSponsorEnabled() bool {
	if appConfig == nil {
		return true
	}
	return videoSponsorEnabledIn(appConfig.Variables.Custom)
}

// videoSponsorSetEnabled saves the switch with the user config, through the
// debounced writer the other settings use.
func videoSponsorSetEnabled(on bool) {
	if appConfig == nil {
		return
	}
	if appConfig.Variables.Custom == nil {
		appConfig.Variables.Custom = map[string]interface{}{}
	}
	appConfig.Variables.Custom[videoSponsorKey] = strconv.FormatBool(on)
	saveUserConfigDebounced(userConfigFromVariables(appConfig))
}

// videoCurrentPageURL is the page of the video on screen, "" when there is
// none. It is the session's own page, not the list's next video. SponsorBlock,
// Repeat and Continue watching all work on this one answer.
func videoCurrentPageURL() string {
	sess := playbackCurrentSession()
	if sess == nil {
		return ""
	}
	return strings.TrimSpace(sess.pageURL)
}

// videoSponsorPageID is the shared cached page lookup (videochapters.go), so
// the sheet, the ticks and the skip agree with the rest of the player.
func videoSponsorPageID(page string) string {
	return videoPageIDFor(page)
}

// videoSponsorSegments returns id's list once it is here, nil while it is on
// its way or when the video has none.
func videoSponsorSegments(id string) []videoSegment {
	if id == "" {
		return nil
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	return videoSponsor.lists[id].segments
}

// videoSponsorStateFor reports what is known about id's list: its segments,
// whether an answer is here, whether a fetch is on its way, and whether the
// last attempt failed and is waiting to retry.
func videoSponsorStateFor(id string) (segments []videoSegment, known, asking, failed bool) {
	if id == "" {
		return nil, false, false, false
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	entry, known := videoSponsor.lists[id]
	asking = videoSponsor.asking[id]
	if until, ok := videoSponsor.retry[id]; ok && time.Now().Before(until) {
		failed = true
	}
	return entry.segments, known, asking, failed
}

// videoSponsorAsk starts the one fetch for id, unless it already has an
// answer or one is on its way, or its last attempt failed a moment ago.
func videoSponsorAsk(id string) {
	id = strings.TrimSpace(id)
	if id == "" {
		return
	}
	videoSponsor.mu.Lock()
	if _, ok := videoSponsor.lists[id]; ok {
		videoSponsor.mu.Unlock()
		return
	}
	if videoSponsor.asking[id] {
		videoSponsor.mu.Unlock()
		return
	}
	if until, ok := videoSponsor.retry[id]; ok && time.Now().Before(until) {
		videoSponsor.mu.Unlock()
		return
	}
	if videoSponsor.asking == nil {
		videoSponsor.asking = map[string]bool{}
	}
	videoSponsor.asking[id] = true
	videoSponsor.mu.Unlock()

	go func() {
		segments, err := videoSponsorFetchFunc(id)
		videoSponsor.mu.Lock()
		delete(videoSponsor.asking, id)
		if err != nil {
			if videoSponsor.retry == nil {
				videoSponsor.retry = map[string]time.Time{}
			}
			videoSponsor.retry[id] = time.Now().Add(videoSponsorRetry)
			videoSponsor.mu.Unlock()
			logDebug("video", "sponsor list for %s: %v", id, err)
			return
		}
		if videoSponsor.lists == nil {
			videoSponsor.lists = map[string]videoSponsorEntry{}
		}
		videoSponsor.lists[id] = videoSponsorEntry{segments: segments}
		delete(videoSponsor.retry, id)
		videoSponsor.mu.Unlock()
		if len(segments) > 0 {
			logInfo("video", "sponsor list for %s: %s", id, pluralizeCount(len(segments), "segment", "segments"))
		}
	}()
}

// videoSponsorEndpoint is the hash-prefix request for id: the last path
// segment is the first five hex characters of SHA-256(id), never the id, and
// the query asks only for skip actions in the categories the player knows.
func videoSponsorEndpoint(id string) string {
	sum := sha256.Sum256([]byte(id))
	endpoint := videoSponsorAPI + "/" + hex.EncodeToString(sum[:])[:videoSponsorHashPrefix]
	query := url.Values{}
	query.Set("categories", videoSponsorCategoriesJSON())
	query.Set("actionTypes", `["skip"]`)
	return endpoint + "?" + query.Encode()
}

// videoSponsorFetch asks SponsorBlock for one video's skip list, from the
// shared cache or the hash-prefix service. A video nobody has marked is an
// empty list, not an error (the endpoint answers 404 for it).
func videoSponsorFetch(id string) ([]videoSegment, error) {
	key := videoSponsorCacheKey + id
	if cached := videoSponsorCacheRead(key); len(cached) > 0 {
		var segs []videoSegment
		if json.Unmarshal(cached, &segs) == nil {
			return segs, nil
		}
	}
	if !videoSponsorOnline() {
		return nil, errors.New("not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), videoSponsorTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, videoSponsorEndpoint(id), nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "JukaHub/"+versionString(nil))
	req.Header.Set("Accept", "application/json")
	client := &http.Client{Timeout: videoSponsorTimeout, Transport: ytTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	segs := []videoSegment{}
	switch resp.StatusCode {
	case http.StatusOK:
		body, err := io.ReadAll(io.LimitReader(resp.Body, videoSponsorMaxBody+1))
		if err != nil {
			return nil, err
		}
		if len(body) > videoSponsorMaxBody {
			return nil, errors.New("SponsorBlock answer is too large")
		}
		// A 200 that is not a JSON array (a captive portal or a maintenance
		// page) is a failed fetch, not an empty list to remember for a day.
		reply, ok := videoSponsorDecodeReply(body)
		if !ok {
			return nil, errors.New("SponsorBlock sent an unreadable answer")
		}
		segs = videoSponsorReplySegments(reply, id)
	case http.StatusNoContent, http.StatusNotFound:
		// Nobody has marked a video under this prefix.
	default:
		return nil, fmt.Errorf("HTTP %d from SponsorBlock", resp.StatusCode)
	}
	if segs == nil {
		segs = []videoSegment{}
	}
	if raw, err := json.Marshal(segs); err == nil {
		videoSponsorCacheWrite(key, raw, videoSponsorCacheFor)
	}
	return segs, nil
}

// videoSponsorSkipKey names one skipped segment within a video.
func videoSponsorSkipKey(seg videoSegment) string {
	return strconv.FormatFloat(seg.Start, 'f', -1, 64) + "-" + strconv.FormatFloat(seg.End, 'f', -1, 64)
}

// videoSponsorAlreadySkipped reports a segment this viewing already jumped.
func videoSponsorAlreadySkipped(id string, seg videoSegment) bool {
	key := videoSponsorSkipKey(seg)
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	return videoSponsor.skipped[id][key]
}

// videoSponsorNoteSkipped records a skipped segment.
func videoSponsorNoteSkipped(id string, seg videoSegment) {
	key := videoSponsorSkipKey(seg)
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	if videoSponsor.skipped == nil {
		videoSponsor.skipped = map[string]map[string]bool{}
	}
	if videoSponsor.skipped[id] == nil {
		videoSponsor.skipped[id] = map[string]bool{}
	}
	videoSponsor.skipped[id][key] = true
}

// videoSponsorResetViewing forgets which segments id already skipped, so a
// fresh play, a repeat or a rewatch skips them again. The fetched list stays.
func videoSponsorResetViewing(id string) {
	if id == "" {
		return
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	delete(videoSponsor.skipped, id)
}

// videoSponsorResetPage is videoSponsorResetViewing for a page URL.
func videoSponsorResetPage(page string) {
	videoSponsorResetViewing(youtubeVideoID(strings.TrimSpace(page)))
}

// videoSponsorStartViewing clears id's skipped set when startEmbeddedPlayback
// opens a fresh viewing: a different video, this one opened again from its
// start, or a Repeat. A quality switch or download fallback resumes the same
// viewing away from the start and keeps that memory.
func videoSponsorStartViewing(prevPage, page string, startSec float64) {
	id := youtubeVideoID(strings.TrimSpace(page))
	if id == "" {
		return
	}
	if youtubeVideoID(strings.TrimSpace(prevPage)) != id || startSec <= 0.5 {
		videoSponsorResetViewing(id)
	}
}

// videoSponsorRetryNow lets the next tick ask again at once, so turning the
// switch back on does not sit out the retry wait of an earlier failure.
func videoSponsorRetryNow(id string) {
	if id == "" {
		return
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	delete(videoSponsor.retry, id)
}

// videoSponsorAllWords names every category the player applies, built from
// videoSponsorKinds so the note cannot drift from what is actually skipped.
func videoSponsorAllWords() string {
	words := make([]string, len(videoSponsorKinds))
	for i, kind := range videoSponsorKinds {
		words[i] = kind.label
	}
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// videoSponsorStatusLine is the quiet note under the settings sheet while the
// Skip sponsors row is selected: the switch, what is known about this video's
// list, and why nothing is marked when a request failed.
func videoSponsorStatusLine() string {
	all := videoSponsorAllWords()
	if !videoSponsorEnabled() {
		return "Off — SponsorBlock skips " + all + " segments when on"
	}
	id := videoSponsorPageID(videoCurrentPageURL())
	if id == "" {
		return "SponsorBlock skips " + all + " segments on YouTube videos"
	}
	segments, known, asking, failed := videoSponsorStateFor(id)
	switch {
	case known && len(segments) > 0:
		return fmt.Sprintf("SponsorBlock marked %s — skipped automatically", pluralizeCount(len(segments), "segment", "segments"))
	case known:
		return "SponsorBlock has no segments marked for this video"
	case asking:
		return "Checking SponsorBlock for segments…"
	case failed:
		return "SponsorBlock could not be reached — the video still plays"
	}
	return "SponsorBlock skips " + all + " segments while the video plays"
}

// videoSponsorTick skips the segment the video is in. It runs from
// videoAdvanceProgress, on the frame that moved the clock, so the position it
// reads is the one the bar shows. A skip is a seek, so it is not started while
// the user's own seek is still gathering, nor on a paused or live video.
func videoSponsorTick(state videoStateSnapshot) {
	if state.duration <= 0 || state.phase != "playing" || vcSeeking() {
		return
	}
	if !videoSponsorEnabled() {
		return
	}
	id := videoSponsorPageID(videoCurrentPageURL())
	if id == "" {
		return
	}
	videoSponsorAsk(id)
	segments := videoSponsorSegments(id)
	if len(segments) == 0 {
		return
	}
	seconds := state.progress * state.duration
	target, covered, ok := videoSponsorTarget(segments, seconds)
	if !ok || videoSponsorAlreadySkipped(id, covered[0]) {
		return
	}
	targetFraction := target / state.duration
	if targetFraction > 1 {
		targetFraction = 1
	}
	if !seekVideo(targetFraction) {
		logDebug("video", "sponsor: could not start the skip from %.1f to %.1f s", seconds, target)
		return
	}
	// Recorded only after the seek started: a successful switch sets the
	// player's position to the target at once, so the next frame cannot skip
	// again, while a failed seek leaves the segment eligible for a retry.
	for _, seg := range covered {
		videoSponsorNoteSkipped(id, seg)
	}
	ShowToast("Skipped "+videoSponsorLabel(covered[0].Category), ToastKindInfo)
	if len(covered) > 1 {
		logInfo("video", "sponsor: skipped %s from %.1f to %.1f s", pluralizeCount(len(covered), "segment", "segments"), seconds, target)
	} else {
		logInfo("video", "sponsor: skipped %s at %.1f-%.1f s", covered[0].Category, covered[0].Start, covered[0].End)
	}
}

// videoSponsorDrawMarks ticks the seek track where a segment starts, in its
// SponsorBlock category colour, so a sponsor read is visible before it arrives.
// Segments already played or skipped are not marked.
func videoSponsorDrawMarks(renderer *sdl.Renderer, track sdl.Rect, page string, duration, played float64) {
	if renderer == nil || track.W <= 0 || track.H <= 0 || duration <= 0 || !videoSponsorEnabled() {
		return
	}
	id := videoSponsorPageID(page)
	segments := videoSponsorSegments(id)
	if len(segments) == 0 {
		return
	}
	handle := track.X + int32(float64(track.W)*uiClamp01(played))
	drawn := 0
	for _, seg := range segments {
		if seg.Start >= duration {
			return
		}
		x := track.X + int32(float64(track.W)*(seg.Start/duration))
		if x <= handle+2 || x >= track.X+track.W {
			continue
		}
		if videoSponsorAlreadySkipped(id, seg) {
			continue
		}
		fillRoundedRect(renderer, x-1, track.Y, 3, track.H, 2, WithAlpha(videoSponsorColor(seg.Category), 235))
		drawn++
		if drawn >= videoSponsorMarksMost {
			return
		}
	}
}
