package main

// videorepeat.go — Repeat: the video on screen starts again when it reaches its
// end, the way SmartTube's repeat button keeps a clip looping, instead of the
// player closing it or moving on to the next Short or Up Next entry.
//
// The choice is one setting with two values, saved in the user config like
// every other player setting (video_repeat: "off" or "one") and reached from the
// settings sheet's Repeat row. What an ended playback does next is one decision
// function (videoEndDecides) that the end handler uses, so the order repeat,
// the Shorts feed, Up Next, close is written once and can be tested without a
// decoder.
//
// A repeat is a restart of the same session at its beginning (videoRestartAt),
// not a new play: the speed, the audio track, the subtitles and the quality
// stay exactly as they are until the next press changes them.

import (
	"strings"
)

// videoRepeatKey is the Custom value the choice lives in.
const videoRepeatKey = "video_repeat"

// videoRepeatMode is what the player does at the end of a video.
type videoRepeatMode int

const (
	// videoRepeatOff closes the video (or moves on to the next one), as the
	// player always did.
	videoRepeatOff videoRepeatMode = iota
	// videoRepeatOne plays the same video again from its beginning.
	videoRepeatOne
)

// videoRepeatFromCustom reads the choice out of a Custom map. Anything that is
// not a form of "one" is off, so a config edited by hand cannot leave the
// player looping by accident.
func videoRepeatFromCustom(custom map[string]interface{}) videoRepeatMode {
	s, ok := customString(custom, videoRepeatKey)
	if !ok {
		return videoRepeatOff
	}
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "one", "1", "true", "repeat":
		return videoRepeatOne
	}
	return videoRepeatOff
}

// videoRepeatModeNow is the choice as the user saved it.
func videoRepeatModeNow() videoRepeatMode {
	if appConfig == nil {
		return videoRepeatOff
	}
	return videoRepeatFromCustom(appConfig.Variables.Custom)
}

// videoRepeatSet saves the choice with the user config, through the debounced
// writer the other settings use.
func videoRepeatSet(m videoRepeatMode) {
	if appConfig == nil {
		return
	}
	if appConfig.Variables.Custom == nil {
		appConfig.Variables.Custom = map[string]interface{}{}
	}
	value := "off"
	if m == videoRepeatOne {
		value = "one"
	}
	appConfig.Variables.Custom[videoRepeatKey] = value
	saveUserConfigDebounced(userConfigFromVariables(appConfig))
}

// videoRepeatRowLabel is the settings sheet's Repeat row.
func videoRepeatRowLabel() string {
	if videoRepeatModeNow() == videoRepeatOne {
		return "Repeat: This video"
	}
	return "Repeat: Off"
}

// videoEndAction is what an ended playback does next.
type videoEndAction int

const (
	// videoEndFinish closes the video and hands the screen back.
	videoEndFinish videoEndAction = iota
	// videoEndRepeat starts the same video again.
	videoEndRepeat
	// videoEndShortsNext lets the Shorts feed advance to the next short.
	videoEndShortsNext
	// videoEndUpNext plays the first entry of Up Next.
	videoEndUpNext
)

// videoEndDecides what follows the last frame: repeat wins over the feed and
// the queue (a loop the player walked out of would not be a loop), then the
// Shorts feed, then Up Next, then closing. The end handler
// (videoSyncPlaybackEnd) acts on this and nothing else decides it.
func videoEndDecides(repeat videoRepeatMode, shortsFeed, upNext bool) videoEndAction {
	switch {
	case repeat == videoRepeatOne:
		return videoEndRepeat
	case shortsFeed:
		return videoEndShortsNext
	case upNext:
		return videoEndUpNext
	}
	return videoEndFinish
}

// videoEndPlan is what the player does when the video on screen ends, read from
// the settings and the queues the player itself holds: the saved Repeat choice,
// the Shorts feed and Up Next. It is the one call videoSyncPlaybackEnd makes, so
// a test can drive the end of a video through the same decision, not a copy.
func videoEndPlan(config *Config) videoEndAction {
	repeat := videoRepeatOff
	if config != nil {
		repeat = videoRepeatFromCustom(config.Variables.Custom)
	}
	// A local video in the in-game mini-window never hands over to the Shorts
	// feed or the Up Next queue: those belong to the screen behind the paused
	// game, and starting one there would play sound with no picture. Repeat
	// still works for the video on screen.
	inGame := videoMiniOverGame()
	shorts := shortsAutoplay && !inGame
	upNext := false
	if repeat != videoRepeatOne && !shorts && !inGame {
		upNext = upNextAfterPlayback(shorts)
	}
	return videoEndDecides(repeat, shorts, upNext)
}

// videoRepeatRestart starts the video on screen again from its beginning, at
// the speed it plays at, and reports whether a new session started. The restart
// is the same one a seek uses, so the position, the clock, the subtitles and
// the resume point all start over together.
func videoRepeatRestart() bool {
	sess := playbackCurrentSession()
	if sess == nil {
		return false
	}
	if !videoRestartAt(sess, 0, 0, false) {
		return false
	}
	logInfo("video", "repeat: %s starts again", sess.pageURL)
	return true
}
