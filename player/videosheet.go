package main

// videosheet.go — the player's settings sheet: its rows, its two pages and
// what each row does.
//
// The sheet was a fixed array of six rows. It now has a second page: "Save
// offline" opens the choices for the video on screen — download a stream as an
// MP4 or keep its sound as an M4A; extract the sound of a file on the card, or
// fetch its subtitles from the page it was downloaded from — inside the same
// sheet, so the sheet never grows over the picture. One list of rows per frame
// feeds the drawing (vcDrawSettingsSheet), the taps (vcSheetRow), the D-pad
// (moveVideoSettingsItem) and the presses (videoSettingsActivate), so the four
// always agree on how many rows there are.
//
// Each page's rows are fixed for the video on screen: whether a row can do
// anything right now (a live stream, subtitles already loaded, a file whose
// page is unknown) is said in its value and again when it is pressed, so a row
// never appears or vanishes under the D-pad and the ring cannot slide onto a
// different action between two presses.

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// videoSheetRowID names one row of the settings sheet.
type videoSheetRowID int

const (
	vsRowSubtitles videoSheetRowID = iota
	vsRowFullscreen
	vsRowSpeed
	vsRowQuality
	vsRowPicture
	vsRowRepeat
	vsRowChapter
	vsRowSponsor
	vsRowBlockChannel
	vsRowContinue
	vsRowUpNext
	vsRowSave
	vsRowClose
	vsRowSaveVideo
	vsRowSaveAudio
	vsRowExtractAudio
	vsRowGetSubtitles
	vsRowBack
	vsRowAudioTrack // a file's audio streams (videotracks.go)
)

// The sheet's pages: the settings, and the Save offline choices.
const (
	videoSheetMain = iota
	videoSheetSave
)

// videoSettingsPage is the page on screen. Opening the sheet starts on the
// settings (videoSettingsToggle).
var videoSettingsPage int

// videoSheetSubs is what "Get subtitles" can do for the file on screen.
type videoSheetSubs int

const (
	// vsSubsFetchable: the page the file came from is known and nothing is
	// loaded, so a press fetches.
	vsSubsFetchable videoSheetSubs = iota
	// vsSubsLoaded: subtitles are loaded for the file already.
	vsSubsLoaded
	// vsSubsBusy: the file is being searched for subtitles of its own, or a
	// fetch is on its way.
	vsSubsBusy
	// vsSubsNoSource: the Downloads library does not know a web page for the
	// file, so there is nowhere to fetch from.
	vsSubsNoSource
	// vsSubsNone: the page is known, but this session already learned that it
	// has no subtitles in the language.
	vsSubsNone
	// vsSubsBadLanguage: the subtitle language setting is not a code.
	vsSubsBadLanguage
)

// videoSheetContext is what the rows say: whether the video is a file on the
// card, whether it is live, and — on the Save offline page of a file — what
// "Get subtitles" can do.
type videoSheetContext struct {
	local bool
	live  bool
	// youtube says the page on screen is a YouTube video, so its channel can
	// be blocked from here (contentblock.go).
	youtube bool
	subs    videoSheetSubs
	// page is the video on screen and resume its saved place, read once per
	// row list: Continue watching's row and its hint both come from it.
	page   string
	resume float64
}

// videoSheetRowIDsFor lists a page's rows. They depend only on whether the
// video is a file on the card: every stream offers the same two downloads and
// every file the same two actions, whatever they can do at the moment.
func videoSheetRowIDsFor(page int, c videoSheetContext) []videoSheetRowID {
	if page != videoSheetSave {
		// A YouTube video offers Block channel after Skip sponsors; a file on
		// the card also picks its audio track (videotracks.go).
		switch {
		case c.local && c.youtube:
			return []videoSheetRowID{vsRowSubtitles, vsRowAudioTrack, vsRowFullscreen, vsRowSpeed, vsRowQuality, vsRowPicture, vsRowRepeat, vsRowChapter, vsRowSponsor, vsRowBlockChannel, vsRowContinue, vsRowUpNext, vsRowSave, vsRowClose}
		case c.local:
			return []videoSheetRowID{vsRowSubtitles, vsRowAudioTrack, vsRowFullscreen, vsRowSpeed, vsRowQuality, vsRowPicture, vsRowRepeat, vsRowSponsor, vsRowContinue, vsRowUpNext, vsRowSave, vsRowClose}
		case c.youtube:
			return []videoSheetRowID{vsRowSubtitles, vsRowFullscreen, vsRowSpeed, vsRowQuality, vsRowPicture, vsRowRepeat, vsRowChapter, vsRowSponsor, vsRowBlockChannel, vsRowContinue, vsRowUpNext, vsRowSave, vsRowClose}
		}
		return []videoSheetRowID{vsRowSubtitles, vsRowFullscreen, vsRowSpeed, vsRowQuality, vsRowPicture, vsRowRepeat, vsRowSponsor, vsRowContinue, vsRowUpNext, vsRowSave, vsRowClose}
	}
	if c.local {
		return []videoSheetRowID{vsRowExtractAudio, vsRowGetSubtitles, vsRowBack}
	}
	return []videoSheetRowID{vsRowSaveVideo, vsRowSaveAudio, vsRowBack}
}

// videoSheetContextNow reads the context of the video on screen. The
// subtitle state is only looked up for the page that shows it.
func videoSheetContextNow() videoSheetContext {
	sess := playbackCurrentSession()
	page := videoCurrentPageURL()
	c := videoSheetContext{
		local:   sess != nil && sess.local,
		live:    snapshotVideoState().duration <= 0,
		page:    page,
		youtube: youtubeVideoID(page) != "",
	}
	if c.page != "" && videoSettingsPage != videoSheetSave {
		c.resume = recentResumePositionFor(c.page)
	}
	if c.local && videoSettingsPage == videoSheetSave {
		c.subs = videoSheetSubsFor(sess)
	}
	return c
}

// videoSheetSubsFor works out what "Get subtitles" can do for a local session.
func videoSheetSubsFor(sess *playbackSession) videoSheetSubs {
	if _, err := subtitleLanguage(appConfig); err != nil {
		return vsSubsBadLanguage
	}
	loaded, busy := videoSheetSubsState()
	switch {
	case loaded:
		return vsSubsLoaded
	case subtitlesSourceFetchable():
		return vsSubsFetchable
	case busy:
		return vsSubsBusy
	case sess == nil:
		return vsSubsNoSource
	}
	if e, ok := dlLibraryFindPath(sess.source); !ok || !isNetworkSource(e.Source) {
		return vsSubsNoSource
	}
	// The page is known, nothing is loaded or running, and a press may not
	// fetch: the session already asked and the page has none.
	return vsSubsNone
}

// videoSheetSubsState reads what videosubs.go knows about the video on
// screen: subtitles loaded, and the file's own search or a fetch running.
func videoSheetSubsState() (loaded, busy bool) {
	videoSubs.mu.Lock()
	defer videoSubs.mu.Unlock()
	return len(videoSubs.cues) > 0, videoSubs.fetching || videoSubs.preparing
}

// videoSettingsRowIDs is the rows of the page on screen.
func videoSettingsRowIDs() []videoSheetRowID {
	return videoSheetRowIDsFor(videoSettingsPage, videoSheetContextNow())
}

// videoChapterRowSelected reports the Chapter row holding the selection on a
// page, so Left/Right can step chapters there and keep their usual job
// elsewhere.
func videoChapterRowSelected(page, item int, rows []videoSheetRowID) bool {
	return page == videoSheetMain && item >= 0 && item < len(rows) && rows[item] == vsRowChapter
}

// videoSettingsChapterSelected is videoChapterRowSelected for the page and
// selection on screen.
func videoSettingsChapterSelected() bool {
	return videoChapterRowSelected(videoSettingsPage, videoSettingsItem, videoSettingsRowIDs())
}

// videoSettingsToggle opens the sheet on its first page and first row, or
// closes it.
func videoSettingsToggle() {
	videoSettingsOpen = !videoSettingsOpen
	videoSettingsItem = 0
	videoSettingsPage = videoSheetMain
}

// videoSettingsBack steps from the Save offline page back to the settings, on
// the row that opened it; on the settings page it closes the sheet.
func videoSettingsBack() {
	if videoSettingsPage == videoSheetMain {
		videoSettingsOpen = false
		return
	}
	videoSettingsPage = videoSheetMain
	// The video's own context: a file's page has the Audio track row too.
	videoSettingsItem = videoSheetRowIndex(videoSheetRowIDsFor(videoSheetMain, videoSheetContextNow()), vsRowSave)
}

// videoSheetRowIndex is a row's position in a list, 0 when it is not there.
func videoSheetRowIndex(rows []videoSheetRowID, id videoSheetRowID) int {
	for i, r := range rows {
		if r == id {
			return i
		}
	}
	return 0
}

// moveVideoSettingsItem steps the selection, wrapping. The selection is
// clamped first: the page may have changed under it (a session that ended and
// one of the other kind that started while the sheet stayed open).
func moveVideoSettingsItem(delta int) {
	n := len(videoSettingsRowIDs())
	if n <= 0 {
		videoSettingsItem = 0
		return
	}
	if videoSettingsItem >= n {
		videoSettingsItem = n - 1
	}
	if videoSettingsItem < 0 {
		videoSettingsItem = 0
	}
	videoSettingsItem = ((videoSettingsItem+delta)%n + n) % n
}

// videoSheetRowIcon is the glyph drawn beside a row's name: the same icon the
// bar's own button wears, so a row is found at a glance down the list.
func videoSheetRowIcon(id videoSheetRowID) string {
	switch id {
	case vsRowSubtitles, vsRowGetSubtitles:
		return "subtitles"
	case vsRowAudioTrack, vsRowSaveAudio, vsRowExtractAudio:
		return "music"
	case vsRowFullscreen:
		return "fullscreen"
	case vsRowSpeed:
		return "speed"
	case vsRowQuality:
		return "video"
	case vsRowPicture:
		return "image"
	case vsRowRepeat:
		return "refresh"
	case vsRowChapter:
		return "list"
	case vsRowSponsor:
		return "skip-forward"
	case vsRowBlockChannel:
		return "block"
	case vsRowContinue:
		return "continue"
	case vsRowUpNext:
		return "rows"
	case vsRowSave, vsRowSaveVideo:
		return "download"
	case vsRowClose:
		return "close"
	case vsRowBack:
		return "back"
	}
	return ""
}

// vsOnOff is a switch row's value.
func vsOnOff(on bool) string {
	if on {
		return "On"
	}
	return "Off"
}

// videoSheetRowLabel is one row's text: "Name: value" where it has a value
// (the sheet draws the value at the right).
func videoSheetRowLabel(id videoSheetRowID, c videoSheetContext) string {
	switch id {
	case vsRowSubtitles:
		// A file with several subtitle sources names the one on screen.
		if label, ok := videoTracksSubsRowLabel(); ok {
			return label
		}
		return "Subtitles: " + vsOnOff(subtitlesEnabled())
	case vsRowAudioTrack:
		return videoTracksAudioRowLabel()
	case vsRowFullscreen:
		return "Full screen: " + vsOnOff(videoFullscreen)
	case vsRowSpeed:
		// The speed the decoders play at; a live stream's stays 1× (the press
		// says why, SetPlaybackSpeed).
		return "Speed: " + vcSpeedLabelCached(snapshotVideoState().speed)
	case vsRowQuality:
		if appConfig == nil {
			return "Quality: Auto"
		}
		return "Quality: " + videoQualityRowLabel(appConfig)
	case vsRowPicture:
		return videoPictureRowLabel()
	case vsRowRepeat:
		return videoRepeatRowLabel()
	case vsRowChapter:
		return videoChapterRowLabel()
	case vsRowSponsor:
		return "Skip sponsors: " + vsOnOff(videoSponsorEnabled())
	case vsRowBlockChannel:
		return videoBlockChannelRowLabel()
	case vsRowContinue:
		return videoContinueRowLabel(c.resume)
	case vsRowUpNext:
		return upNextSheetRowLabel()
	case vsRowSave:
		switch {
		case c.local:
			return "Save offline: Audio"
		case c.live:
			return "Save offline: Not for live streams"
		}
		return "Save offline: Video or audio"
	case vsRowClose:
		return "Close"
	case vsRowSaveVideo:
		return "Download video: " + videoSaveRowValue(downloadKindVideo, c, "MP4")
	case vsRowSaveAudio:
		return "Audio only: " + videoSaveRowValue(downloadKindAudio, c, "M4A")
	case vsRowExtractAudio:
		if mediaExtracting.Load() {
			return "Extract audio: Working…"
		}
		return "Extract audio: M4A"
	case vsRowGetSubtitles:
		return "Get subtitles: " + videoSheetSubsValue(c.subs)
	case vsRowBack:
		return "Back"
	}
	return ""
}

// videoSheetRowDefaultValue is a row's value when its setting is untouched,
// and whether the row has one. The sheet draws a value that is not this one in
// a quiet accent (vcDrawSettingsSheet), so a setting that was changed stands
// out from the defaults.
func videoSheetRowDefaultValue(id videoSheetRowID) (string, bool) {
	switch id {
	case vsRowSubtitles:
		return "Off", true
	case vsRowFullscreen:
		return "Off", true
	case vsRowSpeed:
		return "1×", true
	case vsRowQuality:
		return "Auto", true
	case vsRowPicture:
		return "Fit", true
	case vsRowRepeat:
		return "Off", true
	case vsRowSponsor:
		return "On", true
	case vsRowContinue:
		return "Not in list", true
	}
	return "", false
}

// videoSheetRowIsSet reports a row whose value differs from its default.
func videoSheetRowIsSet(id videoSheetRowID, value string) bool {
	if id == vsRowQuality {
		// The Quality row names the global Auto ceiling (and the height a
		// stream really got), or the file's own size on the card; neither
		// is a setting the user changed.
		if strings.HasPrefix(value, "Auto") || value == "File" || strings.HasSuffix(value, "(file)") {
			return false
		}
	}
	def, ok := videoSheetRowDefaultValue(id)
	return ok && value != "" && value != def
}

// videoSheetStatusLine is the quiet line under the sheet's rows: what the
// selected row does, or the subtitle source when that row says nothing of its
// own. One function, so the line can never disagree with the row above it.
func videoSheetStatusLine(ids []videoSheetRowID, item int) string {
	if videoSettingsPage == videoSheetSave {
		return "Saved videos and tracks are in Media → Downloads"
	}
	if item < 0 || item >= len(ids) {
		return subtitleStatusLine()
	}
	switch ids[item] {
	case vsRowSponsor:
		return videoSponsorStatusLine()
	case vsRowBlockChannel:
		return videoBlockChannelRowSummary()
	case vsRowRepeat:
		return "Repeat plays this video again from the beginning when it ends"
	case vsRowChapter:
		return videoChapterStatusLine()
	case vsRowPicture:
		return videoPictureSummary()
	case vsRowContinue:
		return videoContinueRowSummary(recentResumePositionFor(videoCurrentPageURL()))
	case vsRowQuality:
		if mediaSessionIsLocal() {
			return "A file on the card plays at its own resolution"
		}
		return "Auto follows Settings → Playback resolution"
	}
	return subtitleStatusLine()
}

// videoSaveRowValue is a stream download row's value: what pressing it would
// save, or why it would not.
func videoSaveRowValue(kind downloadKind, c videoSheetContext, format string) string {
	if c.live {
		return "Live"
	}
	saved, queued := videoSaveState(strings.TrimSpace(playbackPageURL()), kind)
	switch {
	case saved:
		return "In Downloads"
	case queued:
		return "Downloading"
	}
	return format
}

// videoSaveStateCache keeps the stream rows' answers for a moment. Each one is
// a pass over the Downloads library and the queue (matching YouTube ids with
// regular expressions), and the sheet is drawn every frame. Render thread only.
var videoSaveStateCache struct {
	page   string
	at     time.Time
	saved  [2]bool // [audio, video]
	queued [2]bool
}

// videoSaveStateFresh is how long the cached answers stand.
const videoSaveStateFresh = 300 * time.Millisecond

// videoSaveState reports whether the page's video (or track) is in the
// Downloads library, or waiting or downloading in the queue.
func videoSaveState(page string, kind downloadKind) (saved, queued bool) {
	i := 0
	if kind == downloadKindVideo {
		i = 1
	}
	c := &videoSaveStateCache
	if c.page != page || c.at.IsZero() || time.Since(c.at) > videoSaveStateFresh {
		c.page, c.at = page, time.Now()
		c.saved, c.queued = [2]bool{}, [2]bool{}
		if page != "" && isNetworkSource(page) {
			_, c.saved[0] = dlLibraryFindSource(page, false)
			_, c.saved[1] = dlLibraryFindSource(page, true)
			c.queued[0] = downloadsHas(page, downloadKindAudio)
			c.queued[1] = downloadsHas(page, downloadKindVideo)
		}
	}
	return c.saved[i], c.queued[i]
}

// videoSheetSubsValue is the "Get subtitles" row's value.
func videoSheetSubsValue(s videoSheetSubs) string {
	switch s {
	case vsSubsLoaded:
		return "Loaded"
	case vsSubsBusy:
		return "Looking…"
	case vsSubsNoSource:
		return "Source unknown"
	case vsSubsNone:
		return "None found"
	case vsSubsBadLanguage:
		return "Check subtitle language"
	}
	lang, err := subtitleLanguage(appConfig)
	if err != nil {
		return "Check subtitle language"
	}
	return subtitleLanguageName(lang)
}

// videoSettingsActivate runs the row at idx of the page on screen.
func videoSettingsActivate(idx int) {
	rows := videoSettingsRowIDs()
	if idx < 0 || idx >= len(rows) {
		return
	}
	switch rows[idx] {
	case vsRowSubtitles:
		// Several sources step Off → each one (videotracks_subs.go); else CC.
		if !videoTracksSubsRowPress() {
			toggleSubtitlesWithFeedback()
		}
	case vsRowAudioTrack:
		videoTracksCycleAudio()
	case vsRowFullscreen:
		toggleVideoFullscreen()
		videoSettingsOpen = !videoSettingsOpen
		if videoSettingsOpen {
			revealVideoChrome()
		}
	case vsRowSpeed:
		cyclePlaybackSpeed()
	case vsRowQuality:
		cycleVideoQuality(appConfig)
	case vsRowPicture:
		videoPictureToggle()
	case vsRowRepeat:
		next := videoRepeatOne
		if videoRepeatModeNow() == videoRepeatOne {
			next = videoRepeatOff
		}
		videoRepeatSet(next)
		if next == videoRepeatOne {
			ShowToast("This video repeats when it ends", ToastKindInfo)
			return
		}
		ShowToast("Repeat off", ToastKindInfo)
	case vsRowChapter:
		videoChapterNext()
	case vsRowContinue:
		if videoClearContinueWatching() {
			ShowToast("Removed from Continue watching", ToastKindSuccess)
			return
		}
		ShowToast("This video is not in Continue watching", ToastKindInfo)
	case vsRowSponsor:
		on := !videoSponsorEnabled()
		videoSponsorSetEnabled(on)
		if on {
			// A video whose earlier fetch failed asks again now instead of
			// waiting out the retry; a cached list is already in memory.
			videoSponsorRetryNow(videoSponsorPageID(videoCurrentPageURL()))
			ShowToast("Sponsor segments are skipped (SponsorBlock)", ToastKindInfo)
			return
		}
		ShowToast("Sponsor skipping off", ToastKindInfo)
	case vsRowBlockChannel:
		videoBlockChannelToggle()
	case vsRowUpNext:
		// The queue outlives the results screen it was filled from, so this is
		// the one place it can be emptied once those rows are gone.
		if n := upNextClear(); n > 0 {
			PlayBackSound()
			ShowToast(fmt.Sprintf("Up Next cleared (%d)", n), ToastKindInfo)
		} else {
			ShowToast("Up Next is empty", ToastKindInfo)
		}
	case vsRowSave:
		videoSettingsPage = videoSheetSave
		videoSettingsItem = 0
	case vsRowClose:
		videoSettingsOpen = false
	case vsRowSaveVideo:
		videoSaveCurrent(downloadKindVideo)
	case vsRowSaveAudio:
		videoSaveCurrent(downloadKindAudio)
	case vsRowExtractAudio:
		videoExtractCurrent()
	case vsRowGetSubtitles:
		videoGetSubtitlesCurrent()
	case vsRowBack:
		videoSettingsBack()
	}
}

// videoSessionWillBeKept reports a stream that had to be downloaded whole
// before it could play and that the Downloads library keeps when it closes
// ("Keep watched videos", dl_library.go): downloading it again would fetch the
// same file twice.
func videoSessionWillBeKept() bool {
	sess := playbackCurrentSession()
	return sess != nil && sess.tempFile && dlKeepWatchedEnabled() && dlTempLooksComplete(sess.source)
}

// videoSaveCurrent queues the stream on screen for offline play, or its sound
// as a track for the music player. A refusal (a file, a live stream, no
// connection) is said and leaves the sheet open; a queued download — or one
// that is saved or on its way already — closes it.
func videoSaveCurrent(kind downloadKind) {
	page := strings.TrimSpace(playbackPageURL())
	lower := strings.ToLower(page)
	if page == "" || !(strings.HasPrefix(lower, "http://") || strings.HasPrefix(lower, "https://")) {
		ShowToast("This video cannot be downloaded", ToastKindWarning)
		return
	}
	if snapshotVideoState().duration <= 0 {
		ShowToast("Live streams cannot be saved", ToastKindWarning)
		return
	}
	if _, ok := dlLibraryFindSource(page, kind == downloadKindVideo); ok {
		videoSettingsOpen = false
		ShowToast(dlAlreadySavedNotice, ToastKindInfo)
		return
	}
	if kind == downloadKindVideo && videoSessionWillBeKept() {
		videoSettingsOpen = false
		ShowToast("Already downloaded — it moves to Media → Downloads when the video closes", ToastKindInfo)
		return
	}
	if !IsOnline() {
		ShowToast(offlinePlainNotice, ToastKindWarning)
		return
	}
	dlRememberMeta(page, dlWatchedMeta(page))
	if _, err := downloadEnqueueKind(page, kind); err != nil {
		if errors.Is(err, errDownloadAlreadyQueued) {
			videoSettingsOpen = false
			ShowToast(dlAlreadyQueuedNotice, ToastKindInfo)
			return
		}
		ShowToast(plainNetworkError(err), ToastKindWarning)
		return
	}
	videoSettingsOpen = false
	if kind == downloadKindVideo {
		ShowToast("Downloading the video — it will be in Media → Downloads, with subtitles when there are any", ToastKindSuccess)
		return
	}
	ShowToast("Saving the audio — it will be in Downloads and the music player", ToastKindSuccess)
}

// videoExtractCurrent saves the sound of the file on screen as a track. The
// sheet closes only when the extraction started; a refusal leaves it open
// with the reason in a toast.
func videoExtractCurrent() {
	sess := playbackCurrentSession()
	if sess == nil || !sess.local {
		ShowToast("Only a video on the card can be extracted — download it first", ToastKindWarning)
		return
	}
	title, _ := currentMediaTitle()
	if mediaExtractAudio(appConfig, sess.source, title, "") {
		videoSettingsOpen = false
	}
}

// videoGetSubtitlesCurrent is "Get subtitles": fetch the file's subtitles from
// the page it was downloaded from, or say why that is not possible now. A
// fetch closes the sheet; a refusal leaves it open.
func videoGetSubtitlesCurrent() {
	sess := playbackCurrentSession()
	if sess == nil || !sess.local {
		return
	}
	switch videoSheetSubsFor(sess) {
	case vsSubsBadLanguage:
		ShowToast("Check the subtitle language in Settings — it is not a language code", ToastKindWarning)
	case vsSubsLoaded:
		if subtitlesEnabled() {
			ShowToast("This video's subtitles are on already", ToastKindInfo)
			return
		}
		videoSettingsOpen = false
		toggleSubtitlesWithFeedback()
	case vsSubsBusy:
		ShowToast("Still looking for subtitles…", ToastKindInfo)
	case vsSubsNoSource:
		ShowToast("Only a video saved from the web can fetch subtitles — this file has no page to ask", ToastKindInfo)
	case vsSubsNone:
		lang, _ := subtitleLanguage(appConfig)
		ShowToast("No "+subtitleLanguageName(lang)+" subtitles for this video", ToastKindInfo)
	default:
		videoSettingsOpen = false
		result, msg := subtitlesFetchFromSource(appConfig)
		subtitleToggleFeedback(result, msg)
	}
}
