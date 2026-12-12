package main

// videorepeat_test.go — Repeat's pure parts: the saved choice, and what an
// ended playback does next. The end handler (videoSyncPlaybackEnd) acts on
// videoEndDecides, so the order repeat, Shorts feed, Up Next, close is tested
// here without a decoder.

import "testing"

// TestVideoRepeatFromCustom reads the saved value: only a form of "one" loops,
// so a config edited by hand cannot leave the player repeating by accident.
func TestVideoRepeatFromCustom(t *testing.T) {
	cases := []struct {
		name   string
		custom map[string]interface{}
		want   videoRepeatMode
	}{
		{"unset", nil, videoRepeatOff},
		{"empty", map[string]interface{}{}, videoRepeatOff},
		{"one", map[string]interface{}{videoRepeatKey: "one"}, videoRepeatOne},
		{"padded", map[string]interface{}{videoRepeatKey: " One "}, videoRepeatOne},
		{"upper true", map[string]interface{}{videoRepeatKey: "TRUE"}, videoRepeatOne},
		{"numeric", map[string]interface{}{videoRepeatKey: "1"}, videoRepeatOne},
		{"off", map[string]interface{}{videoRepeatKey: "off"}, videoRepeatOff},
		{"junk", map[string]interface{}{videoRepeatKey: "loop"}, videoRepeatOff},
	}
	for _, c := range cases {
		if got := videoRepeatFromCustom(c.custom); got != c.want {
			t.Errorf("%s = %v, want %v", c.name, got, c.want)
		}
	}
}

// TestVideoEndPlanFollowsTheSavedChoice drives the function the end handler
// itself calls (videoSyncPlaybackEnd -> videoEndPlan) against the running
// config and the feed flag, so the saved value, not a copy of it, decides.
func TestVideoEndPlanFollowsTheSavedChoice(t *testing.T) {
	prevConfig, prevShorts := appConfig, shortsAutoplay
	defer func() { appConfig, shortsAutoplay = prevConfig, prevShorts }()
	upNextClear()
	shortsAutoplay = false
	appConfig = &Config{}
	if got := videoEndPlan(appConfig); got != videoEndFinish {
		t.Fatalf("nothing queued = %v, want videoEndFinish", got)
	}
	appConfig.Variables.Custom = map[string]interface{}{videoRepeatKey: "one"}
	if got := videoEndPlan(appConfig); got != videoEndRepeat {
		t.Fatalf("repeat saved = %v, want videoEndRepeat", got)
	}
	shortsAutoplay = true
	if got := videoEndPlan(appConfig); got != videoEndRepeat {
		t.Fatalf("repeat saved in the Shorts feed = %v, want videoEndRepeat", got)
	}
	delete(appConfig.Variables.Custom, videoRepeatKey)
	if got := videoEndPlan(appConfig); got != videoEndShortsNext {
		t.Fatalf("the Shorts feed without repeat = %v, want videoEndShortsNext", got)
	}
	if got := videoEndPlan(nil); got != videoEndShortsNext {
		t.Fatalf("no config = %v, want the feed to advance", got)
	}
}

// TestVideoEndDecides: repeat wins over the Shorts feed and Up Next, the feed
// wins over Up Next, and nothing queued closes the video.
func TestVideoEndDecides(t *testing.T) {
	cases := []struct {
		repeat     videoRepeatMode
		shortsFeed bool
		upNext     bool
		want       videoEndAction
	}{
		{videoRepeatOff, false, false, videoEndFinish},
		{videoRepeatOff, false, true, videoEndUpNext},
		{videoRepeatOff, true, false, videoEndShortsNext},
		{videoRepeatOff, true, true, videoEndShortsNext},
		{videoRepeatOne, false, false, videoEndRepeat},
		{videoRepeatOne, false, true, videoEndRepeat},
		{videoRepeatOne, true, false, videoEndRepeat},
		{videoRepeatOne, true, true, videoEndRepeat},
	}
	for _, c := range cases {
		if got := videoEndDecides(c.repeat, c.shortsFeed, c.upNext); got != c.want {
			t.Errorf("repeat=%v shorts=%v upNext=%v = %v, want %v",
				c.repeat, c.shortsFeed, c.upNext, got, c.want)
		}
	}
}
