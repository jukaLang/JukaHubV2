package main

// videosponsor.go — SponsorBlock: the sponsor segments of the YouTube video on
// screen are skipped without a press, the way SmartTube's SponsorBlock does it.
//
// The list is the crowd's, not YouTube's: SponsorBlock publishes the seconds
// its users marked as a sponsor read, a self-promotion, an intro or an outro,
// and the player asks for the list once per video, in the background, over the
// same transport the native YouTube client uses (so a firmware with an empty
// certificate store still reaches it). The request is made only while a video
// is really playing, and a page whose list could not be fetched waits
// videoSponsorRetry before it is asked again, so an offline card dials nothing
// and a blocked network costs one attempt, not one per frame.
//
// A segment is skipped once: the position jumps to its end, a toast names what
// was skipped, and the same segment is not skipped again if the user seeks back
// into it. The gathered seek machinery is not used — a skip is not a press, so
// it must not flash "−10 s" or wait for a settle — and a skip is not started
// while the user's own seek is still gathering, so the two never fight over the
// position.
//
// The switch is the "Skip sponsors" row of the player's settings sheet
// (videosheet.go) and is saved with the user config like every other setting.
// The segments also mark the seek bar (videochrome.go), so a sponsor is visible
// before it arrives.

import (
	"context"
	"encoding/json"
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
	// videoSponsorAPI is SponsorBlock's public skip endpoint.
	videoSponsorAPI = "https://sponsor.ajay.app/api/skipSegments"
	// videoSponsorCategories is what is skipped: SponsorBlock's own default
	// set, without "poi_highlight" (a highlight, not a cut) and without
	// "music_offtopic" (it would cut the music out of a music video).
	videoSponsorCategories = "sponsor,selfpromo,interaction,intro,outro,preview,recap,filler"
	// videoSponsorMaxBody bounds one answer.
	videoSponsorMaxBody = 1 << 20
	// videoSponsorTimeout bounds one request.
	videoSponsorTimeout = 8 * time.Second
	// videoSponsorRetry is how long a page whose list could not be fetched
	// waits before it is asked again.
	videoSponsorRetry = 2 * time.Minute
	// videoSponsorMaxSegments bounds one list; a long podcast has a dozen.
	videoSponsorMaxSegments = 200
	// videoSponsorSkippedMax bounds the "already skipped" set.
	videoSponsorSkippedMax = 512
	// videoSponsorLead starts a skip this far before the segment, so the cut
	// lands before the sponsor's first word rather than a frame after it.
	videoSponsorLead = 0.25
	// videoSponsorMarksMost bounds the ticks drawn on one seek bar.
	videoSponsorMarksMost = 60
)

// videoSegment is one stretch of a video the crowd marked, in seconds of it.
type videoSegment struct {
	Start    float64
	End      float64
	Category string
}

// videoSponsorReply is the shape of the endpoint's answer: an array of videos,
// each with its segments. The request names one video, so the first entry is
// the one asked about.
type videoSponsorReply []struct {
	Segments []struct {
		Category string    `json:"category"`
		Segment  []float64 `json:"segment"`
	} `json:"segments"`
}

// videoSponsorEntry is one page's list, or the empty list that says the crowd
// has not marked that video.
type videoSponsorEntry struct {
	segments []videoSegment
	at       time.Time
}

// videoSponsor is the session's cache of segment lists, plus the segments
// already skipped. Only this file touches it, under its lock, because the
// fetches run on their own goroutines.
var videoSponsor struct {
	mu      sync.Mutex
	pages   map[string]videoSponsorEntry // page URL → its list
	asking  map[string]bool              // pages with a fetch in flight
	retry   map[string]time.Time         // pages whose fetch failed, until when
	skipped map[string]bool              // "page|start" already skipped
}

// videoSponsorParse reads the endpoint's answer. A body that is not that
// answer (an error page, an empty list) is no segments, never a panic; a
// segment with no length, a negative start or a non-numeric time is dropped
// rather than trusted, and the list comes back in playing order.
func videoSponsorParse(body []byte) []videoSegment {
	var reply videoSponsorReply
	if err := json.Unmarshal(body, &reply); err != nil {
		return nil
	}
	out := make([]videoSegment, 0, 8)
	for _, video := range reply {
		for _, s := range video.Segments {
			if len(s.Segment) < 2 {
				continue
			}
			start, end := s.Segment[0], s.Segment[1]
			if math.IsNaN(start) || math.IsNaN(end) || math.IsInf(start, 0) || math.IsInf(end, 0) {
				continue
			}
			if start < 0 || end <= start {
				continue
			}
			out = append(out, videoSegment{
				Start:    start,
				End:      end,
				Category: strings.ToLower(strings.TrimSpace(s.Category)),
			})
			if len(out) >= videoSponsorMaxSegments {
				break
			}
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Start < out[j].Start })
	return out
}

// videoSponsorAt is the segment playing at seconds, if any. The lead is taken
// into account, so a segment is entered a moment before it starts; the end of
// a segment is not in it (the skip lands past it).
func videoSponsorAt(segments []videoSegment, seconds float64) (videoSegment, bool) {
	for _, seg := range segments {
		if seconds >= seg.Start-videoSponsorLead && seconds < seg.End {
			return seg, true
		}
	}
	return videoSegment{}, false
}

// videoSponsorLabel is what a skip is called in its toast.
func videoSponsorLabel(category string) string {
	switch category {
	case "sponsor", "selfpromo", "interaction":
		return "sponsor"
	case "intro":
		return "intro"
	case "outro":
		return "outro"
	case "preview", "recap":
		return "preview"
	case "filler":
		return "filler"
	}
	return "segment"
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

// videoSponsorSegments returns page's list, nil while it is on its way or when
// the video has none.
func videoSponsorSegments(page string) []videoSegment {
	page = strings.TrimSpace(page)
	if page == "" {
		return nil
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	return videoSponsor.pages[page].segments
}

// videoSponsorRemember puts a fetched list in the cache.
func videoSponsorRemember(page string, segments []videoSegment) {
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	if videoSponsor.pages == nil {
		videoSponsor.pages = map[string]videoSponsorEntry{}
	}
	videoSponsor.pages[page] = videoSponsorEntry{segments: segments, at: time.Now()}
}

// videoSponsorAsk starts the one fetch for page, unless it already has an
// answer or one is on its way, or its last attempt failed a moment ago.
func videoSponsorAsk(page, id string) {
	page, id = strings.TrimSpace(page), strings.TrimSpace(id)
	if page == "" || id == "" {
		return
	}
	videoSponsor.mu.Lock()
	if _, ok := videoSponsor.pages[page]; ok {
		videoSponsor.mu.Unlock()
		return
	}
	if videoSponsor.asking[page] {
		videoSponsor.mu.Unlock()
		return
	}
	if until, ok := videoSponsor.retry[page]; ok && time.Now().Before(until) {
		videoSponsor.mu.Unlock()
		return
	}
	if videoSponsor.asking == nil {
		videoSponsor.asking = map[string]bool{}
	}
	videoSponsor.asking[page] = true
	videoSponsor.mu.Unlock()

	go func() {
		segments, err := videoSponsorFetch(id)
		videoSponsor.mu.Lock()
		delete(videoSponsor.asking, page)
		if err != nil {
			if videoSponsor.retry == nil {
				videoSponsor.retry = map[string]time.Time{}
			}
			videoSponsor.retry[page] = time.Now().Add(videoSponsorRetry)
			videoSponsor.mu.Unlock()
			logDebug("video", "sponsor list for %s: %v", id, err)
			return
		}
		videoSponsor.mu.Unlock()
		videoSponsorRemember(page, segments)
		if len(segments) > 0 {
			logInfo("video", "sponsor list for %s: %s", id, pluralizeCount(len(segments), "segment", "segments"))
		}
	}()
}

// videoSponsorFetch asks SponsorBlock for one video's skip list. A video nobody
// has marked is an empty list, not an error (the endpoint answers 404 for it).
func videoSponsorFetch(id string) ([]videoSegment, error) {
	ctx, cancel := context.WithTimeout(context.Background(), videoSponsorTimeout)
	defer cancel()
	endpoint := videoSponsorAPI + "?videoID=" + url.QueryEscape(id) +
		"&categories=" + url.QueryEscape(videoSponsorCategories) + "&action=skip"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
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
	switch resp.StatusCode {
	case http.StatusOK:
	case http.StatusNoContent, http.StatusNotFound:
		return nil, nil
	default:
		return nil, fmt.Errorf("HTTP %d from SponsorBlock", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, videoSponsorMaxBody))
	if err != nil {
		return nil, err
	}
	return videoSponsorParse(body), nil
}

// videoSponsorSkipKey names one skipped segment of one page.
func videoSponsorSkipKey(page string, seg videoSegment) string {
	return page + "|" + strconv.FormatFloat(seg.Start, 'f', 3, 64)
}

// videoSponsorAlreadySkipped reports a segment this session already jumped.
func videoSponsorAlreadySkipped(page string, seg videoSegment) bool {
	key := videoSponsorSkipKey(page, seg)
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	return videoSponsor.skipped[key]
}

// videoSponsorNoteSkipped records a skipped segment.
func videoSponsorNoteSkipped(page string, seg videoSegment) {
	key := videoSponsorSkipKey(page, seg)
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	if videoSponsor.skipped == nil || len(videoSponsor.skipped) >= videoSponsorSkippedMax {
		videoSponsor.skipped = map[string]bool{}
	}
	videoSponsor.skipped[key] = true
}

// videoSponsorForgetPage drops a page's list, so pressing the switch or
// playing the video again asks afresh.
func videoSponsorForgetPage(page string) {
	page = strings.TrimSpace(page)
	if page == "" {
		return
	}
	videoSponsor.mu.Lock()
	defer videoSponsor.mu.Unlock()
	delete(videoSponsor.pages, page)
	delete(videoSponsor.retry, page)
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
	page := videoCurrentPageURL()
	id := webYouTubeVideoID(page)
	if id == "" {
		return
	}
	videoSponsorAsk(page, id)
	segments := videoSponsorSegments(page)
	if len(segments) == 0 {
		return
	}
	seg, ok := videoSponsorAt(segments, state.progress*state.duration)
	if !ok || videoSponsorAlreadySkipped(page, seg) {
		return
	}
	// Recorded before the seek: the position does not move until the restarted
	// decoders show their first frame, so the next frame must not skip again.
	videoSponsorNoteSkipped(page, seg)
	target := seg.End / state.duration
	if target > 1 {
		target = 1
	}
	SeekVideo(target)
	ShowToast("Skipped "+videoSponsorLabel(seg.Category), ToastKindInfo)
	logInfo("video", "sponsor: skipped %s at %.1f-%.1f s", seg.Category, seg.Start, seg.End)
}

// videoSponsorDrawMarks ticks the seek track where a segment starts, so a
// sponsor read is visible before it arrives. Segments already played are not
// marked (the played part of the track covers them).
func videoSponsorDrawMarks(renderer *sdl.Renderer, track sdl.Rect, page string, duration, played float64) {
	if renderer == nil || track.W <= 0 || track.H <= 0 || duration <= 0 || !videoSponsorEnabled() {
		return
	}
	segments := videoSponsorSegments(page)
	if len(segments) == 0 {
		return
	}
	acc := vcAccent()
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
		fillRoundedRect(renderer, x-1, track.Y, 3, track.H, 2, WithAlpha(acc, 210))
		drawn++
		if drawn >= videoSponsorMarksMost {
			return
		}
	}
}
