package main

// videodislikes.go — the crowd's dislike count for the YouTube video on
// screen, the way SmartTube shows it: the Return YouTube Dislike service's
// numbers in the player, under the title.
//
// YouTube stopped publishing dislikes; the service keeps a count from its own
// users and answers one small JSON document per video. The count is optional
// to playback: it is asked for once, cached for six hours, and a video the
// service has not indexed, an offline card or an error only leaves the line
// out. Nothing about the picture waits for it.
//
// The request runs on its own goroutine and hands its answer to the main
// thread with tbxPost, like every other fetch that feeds the player. The
// line's text is built once per answer, not per frame.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// videoDislikesAPI is Return YouTube Dislike's public vote endpoint.
	videoDislikesAPI = "https://returnyoutubedislikeapi.com/votes?videoId="
	// videoDislikesCacheFor is how long one video's counts are reused: votes
	// move slowly, and the service asks clients not to poll.
	videoDislikesCacheFor = 6 * time.Hour
	// videoDislikesMaxBody caps one answer; a real one is a few hundred bytes.
	videoDislikesMaxBody = 64 << 10
	// videoDislikesTimeout bounds one request.
	videoDislikesTimeout = 6 * time.Second
	// videoVotesMax refuses an absurd count rather than formatting a number
	// no video can have.
	videoVotesMax = int64(1) << 50

	// videoDislikesKey is the Custom value the switch lives in. Unset means on:
	// the count is what the feature is for, and the switch is there for a
	// viewer who does not want the video id sent to the service.
	videoDislikesKey = "video_show_dislikes"
)

// videoDislikesEnabledIn reads the switch out of a Custom map: unset or
// unreadable is on, like SponsorBlock's switch.
func videoDislikesEnabledIn(custom map[string]interface{}) bool {
	s, ok := customString(custom, videoDislikesKey)
	if !ok {
		return true
	}
	on, err := strconv.ParseBool(strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return true
	}
	return on
}

// videoDislikesEnabled reports the switch as the user set it.
func videoDislikesEnabled() bool {
	if appConfig == nil {
		return false
	}
	return videoDislikesEnabledIn(appConfig.Variables.Custom)
}

// videoDislikesSetEnabled saves the switch with the user config.
func videoDislikesSetEnabled(c *Config, on bool) {
	if c == nil {
		return
	}
	setStoreBool(c, videoDislikesKey, on)
}

// videoVotes is one video's counts. Zero of both means the service has no
// answer, which is not cached as a count.
type videoVotes struct {
	Likes    int64 `json:"likes"`
	Dislikes int64 `json:"dislikes"`
}

// videoVotesParse reads the endpoint's answer. A negative, missing or
// non-numeric count is refused, and a video nobody voted on is an error: the
// line is left out rather than showing "0 likes · 0 dislikes".
func videoVotesParse(body []byte) (videoVotes, error) {
	var reply struct {
		Likes    float64 `json:"likes"`
		Dislikes float64 `json:"dislikes"`
	}
	if err := json.Unmarshal(body, &reply); err != nil {
		return videoVotes{}, err
	}
	likes, ok := videoVotesClamp(reply.Likes)
	if !ok {
		return videoVotes{}, errors.New("no like count")
	}
	dislikes, ok := videoVotesClamp(reply.Dislikes)
	if !ok {
		return videoVotes{}, errors.New("no dislike count")
	}
	if likes == 0 && dislikes == 0 {
		return videoVotes{}, errors.New("no votes")
	}
	return videoVotes{Likes: likes, Dislikes: dislikes}, nil
}

// videoVotesClamp turns a JSON number into a count the line can show.
func videoVotesClamp(v float64) (int64, bool) {
	if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 {
		return 0, false
	}
	if v > float64(videoVotesMax) {
		return videoVotesMax, true
	}
	return int64(math.Round(v)), true
}

// videoVotesLoad returns a video's counts from the cache or the service.
func videoVotesLoad(id string) (videoVotes, error) {
	key := "ryd:" + id
	if cached := ytCacheRead(key); len(cached) > 0 {
		var v videoVotes
		if json.Unmarshal(cached, &v) == nil && (v.Likes > 0 || v.Dislikes > 0) {
			return v, nil
		}
	}
	if !IsOnline() {
		return videoVotes{}, errors.New("not connected")
	}
	ctx, cancel := context.WithTimeout(context.Background(), videoDislikesTimeout)
	defer cancel()
	data, status, err := ytTubeGet(ctx, videoDislikesAPI+url.QueryEscape(id), false, videoDislikesMaxBody)
	if err != nil {
		return videoVotes{}, err
	}
	if status != http.StatusOK {
		return videoVotes{}, fmt.Errorf("Return YouTube Dislike answered HTTP %d", status)
	}
	v, err := videoVotesParse(data)
	if err != nil {
		return videoVotes{}, err
	}
	if raw, mErr := json.Marshal(v); mErr == nil {
		ytCacheWrite(key, raw, videoDislikesCacheFor)
	}
	return v, nil
}

// ytRequestVotes asks for a video's counts under the same rules as the watch
// page (yttube.go): once, in the background, with a failed request waiting a
// couple of minutes before the next try.
func ytRequestVotes(id string) {
	e := ytExtrasFor(id)
	if e == nil || !ytRequestDue(e.votesState, e.votesAt) {
		return
	}
	e.votesState = ytLoading
	go func() {
		v, err := videoVotesLoad(id)
		tbxPost(func() {
			e := ytExtrasFor(id)
			if e == nil {
				return
			}
			e.votesAt = time.Now()
			if err != nil {
				e.votesState = ytFailed
				logDebug("youtube", "no dislike count for %s: %v", id, err)
			} else {
				e.votes, e.votesState = v, ytLoaded
			}
			ytTube.gen++
		})
	}()
}

// videoFactsTick asks for what the player shows about the video playing beside
// its stream: the watch page's facts (chapters, channel, up next) and the
// crowd's dislike count. It runs from videoAdvanceProgress; both requests
// throttle themselves and return at once.
func videoFactsTick() {
	id := videoPageID()
	if id == "" {
		return
	}
	ytRequestInfo(id)
	if videoDislikesEnabled() {
		ytRequestVotes(id)
	}
}

// videoVotesLine is the quiet line under the player's title. It stays empty
// until the count is here, so the title never carries a "Loading…" label.
func videoVotesLine() string {
	if !videoDislikesEnabled() {
		return ""
	}
	id := videoPageID()
	if id == "" {
		return ""
	}
	e := ytExtrasPeek(id)
	if e == nil || e.votesState != ytLoaded {
		return ""
	}
	c := &videoVotesTextCache
	if !c.ready || c.likes != e.votes.Likes || c.dislikes != e.votes.Dislikes {
		c.likes, c.dislikes = e.votes.Likes, e.votes.Dislikes
		c.text, c.ready = videoVotesText(c.likes, c.dislikes), true
	}
	return c.text
}

// videoVotesTextCache keeps the line built once per answer: the chrome is drawn
// every frame while it is up, and the text only changes with the counts.
var videoVotesTextCache struct {
	likes, dislikes int64
	text            string
	ready           bool
}

// videoVotesText formats the line: "1.2K likes · 340 dislikes". The two nouns
// are singular at one, as a count of one reads.
func videoVotesText(likes, dislikes int64) string {
	if likes <= 0 && dislikes <= 0 {
		return ""
	}
	return videoVotesCount(likes) + videoVotesNoun(likes, "like", "likes") +
		" · " + videoVotesCount(dislikes) + videoVotesNoun(dislikes, "dislike", "dislikes")
}

// videoVotesNoun is " like" or " likes".
func videoVotesNoun(n int64, one, many string) string {
	if n == 1 {
		return " " + one
	}
	return " " + many
}

// videoVotesCount is a count the way a player writes one: exact under a
// thousand, then K, M or B with one decimal at most.
func videoVotesCount(n int64) string {
	switch {
	case n < 0:
		return "0"
	case n < 1000:
		return strconv.FormatInt(n, 10)
	case n < 999_500:
		// Below 999.5K, so the rounding never prints "1000K".
		return videoVotesShort(float64(n)/1e3, "K")
	case n < 999_500_000:
		return videoVotesShort(float64(n)/1e6, "M")
	}
	return videoVotesShort(float64(n)/1e9, "B")
}

// videoVotesShort is a scaled count with at most one decimal: "1.2K", "12M",
// "1B".
func videoVotesShort(v float64, suffix string) string {
	return strconv.FormatFloat(math.Round(v*10)/10, 'f', -1, 64) + suffix
}
