package main

// videochapters.go â€” YouTube's chapters in the player, the way SmartTube shows
// them: notches on the seek bar where a chapter starts, and a settings sheet
// row that names the chapter playing and jumps between them.
//
// The chapters are the watch page's own list, read by yttube.go into
// ytWatchInfo.Chapters â€” the site's markers list, or the time list written in
// the description. Nothing new is requested for them: the row and the notches
// read that cached answer, and the first frames of a video ask for it once
// (videoFactsTick, videodislikes.go). Drawing never starts a request: only the
// tick and a press do (videoChapterEnsure), so a frame cannot wait on a watch
// page. A video without chapters says so in the row and has no notches; an
// offline card says the list is unavailable and plays on, because chapters are
// never needed for a picture.

import (
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// videoChapterMarksMost bounds the notches drawn on one seek bar: a real
// video has a dozen, and a hand-edited answer must not draw thousands.
const videoChapterMarksMost = 120

// videoPageIDCache keeps the YouTube id of the page on screen: the chrome and
// the sheet ask for it several times a frame, and the regex behind
// youtubeVideoID is not free.
var videoPageIDCache struct {
	page string
	id   string
}

// videoPageIDFor is the YouTube id of page, "" for anything else. It is
// cached for the page on screen; main thread only.
func videoPageIDFor(page string) string {
	if page == "" {
		return ""
	}
	c := &videoPageIDCache
	if c.page != page {
		c.page, c.id = page, youtubeVideoID(page)
	}
	return c.id
}

// videoPageID is the YouTube id of the video on screen, "" for anything else.
func videoPageID() string {
	return videoPageIDFor(videoCurrentPageURL())
}

// videoChapterRead is the chapter list for a video id and where its request
// stands, without starting anything: drawing and the row's text use this.
func videoChapterRead(id string) ([]ytChapter, ytLoadState) {
	if id == "" {
		return nil, ytNotAsked
	}
	e := ytExtrasPeek(id)
	if e == nil {
		// The player's tick has not made the entry yet; the answer is on its
		// way, not missing.
		return nil, ytLoading
	}
	if e.infoState == ytLoaded {
		return e.info.Chapters, ytLoaded
	}
	return nil, e.infoState
}

// videoChapterEnsure reads the list and asks for the watch page when it is not
// here yet. Only a press and the playing tick call it.
func videoChapterEnsure(id string) ([]ytChapter, ytLoadState) {
	if id == "" {
		return nil, ytNotAsked
	}
	if e := ytExtrasPeek(id); e == nil || ytRequestDue(e.infoState, e.infoAt) {
		ytRequestInfo(id)
	}
	return videoChapterRead(id)
}

// videoChapterAt is the chapter playing at seconds and its index. -1 means
// seconds is before the first chapter (a list that starts after the video
// does), so a row does not name a chapter that has not begun. Past the last
// start the last chapter is current.
func videoChapterAt(chapters []ytChapter, seconds float64) (ytChapter, int) {
	if len(chapters) == 0 {
		return ytChapter{}, -1
	}
	if math.IsNaN(seconds) || math.IsInf(seconds, 0) || seconds < 0 {
		seconds = 0
	}
	idx := -1
	for i, ch := range chapters {
		if ch.Start <= seconds+0.25 {
			idx = i
			continue
		}
		break
	}
	if idx < 0 {
		return ytChapter{}, -1
	}
	return chapters[idx], idx
}

// videoChapterNextStart is the index of the first chapter that starts after
// seconds. A start at the video's end is not a target. ok is false when
// seconds is in the last chapter.
func videoChapterNextStart(chapters []ytChapter, seconds, duration float64) (int, bool) {
	if math.IsNaN(seconds) || seconds < 0 {
		seconds = 0
	}
	for i, ch := range chapters {
		if duration > 0 && ch.Start >= duration-0.5 {
			continue
		}
		if ch.Start > seconds+0.25 {
			return i, true
		}
	}
	return 0, false
}

// videoChapterLabel is the settings row's text for a known list: the chapter
// playing, or why there is none. The sheet draws the part after ": " on the
// right, so the row reads "Chapter: Intro" and "Chapters: None".
func videoChapterLabel(chapters []ytChapter, state ytLoadState, seconds, duration float64) string {
	switch state {
	case ytNotAsked:
		return "Chapters: Not a YouTube video"
	case ytLoading:
		return "Chapters: Loadingâ€¦"
	case ytFailed:
		return "Chapters: Unavailable"
	}
	if len(chapters) == 0 {
		return "Chapters: None"
	}
	if duration <= 0 {
		return "Chapters: Live"
	}
	ch, idx := videoChapterAt(chapters, seconds)
	if idx < 0 {
		return "Chapters: " + strconv.Itoa(len(chapters))
	}
	title := strings.TrimSpace(ch.Title)
	if title == "" {
		// A marker with no name still says where it is; the row's own
		// "Chapter: " prefix would read twice on "Chapter 3".
		return fmt.Sprintf("Chapters: %d of %d", idx+1, len(chapters))
	}
	return "Chapter: " + title
}

// videoChapterOverlayText is the chapter line drawn above the seek bar:
// "Chapter 2 · Build", or "Chapter 2" for an unnamed marker.
func videoChapterOverlayText(idx int, title string) string {
	title = strings.TrimSpace(title)
	if title == "" {
		return fmt.Sprintf("Chapter %d", idx+1)
	}
	return fmt.Sprintf("Chapter %d · %s", idx+1, title)
}

// videoChapterOverlayCache keeps the chapter line built once per change: the
// chrome is drawn every frame while it is up.
var videoChapterOverlayCache struct {
	id, title, text string
	idx             int
	ready           bool
}

// videoChapterOverlayLine is the chapter playing, drawn above the left end of
// the seek bar while the controls are up. It is empty when the video has no
// loaded chapter list, is live, or is still in its opening seconds before a
// late first chapter.
func videoChapterOverlayLine(seconds, duration float64) string {
	if duration <= 0 {
		return ""
	}
	id := videoPageID()
	chapters, state := videoChapterRead(id)
	if id == "" || state != ytLoaded || len(chapters) == 0 {
		return ""
	}
	ch, idx := videoChapterAt(chapters, seconds)
	if idx < 0 {
		return ""
	}
	title := strings.TrimSpace(ch.Title)
	c := &videoChapterOverlayCache
	if !c.ready || c.id != id || c.idx != idx || c.title != title {
		c.id, c.idx, c.title = id, idx, title
		c.text, c.ready = videoChapterOverlayText(idx, title), true
	}
	return c.text
}

// videoChapterNote is the quiet line under the sheet: what the row's presses
// do, or why they cannot do it.
func videoChapterNote(chapters []ytChapter, state ytLoadState, seconds, duration float64) string {
	switch state {
	case ytNotAsked:
		return "Chapters are read from a YouTube watch page"
	case ytLoading:
		return "Reading this video's chaptersâ€¦"
	case ytFailed:
		return "The chapters could not be read â€” the video still plays"
	}
	if len(chapters) == 0 {
		return "This video has no chapters"
	}
	if duration <= 0 {
		return "Live streams have no chapters"
	}
	_, idx := videoChapterAt(chapters, seconds)
	if idx < 0 {
		return "The first chapter starts at " + formatDuration(chapters[0].Start) + " Â· A jumps to it"
	}
	return fmt.Sprintf("Chapter %d of %d Â· Left/Right change chapter, A jumps to the next", idx+1, len(chapters))
}

// videoChapterRowLabel is the sheet's row for the video on screen.
func videoChapterRowLabel() string {
	s := snapshotVideoState()
	chapters, state := videoChapterRead(videoPageID())
	return videoChapterLabel(chapters, state, s.progress*s.duration, s.duration)
}

// videoChapterStatusLine is the note under the row for the video on screen.
func videoChapterStatusLine() string {
	s := snapshotVideoState()
	chapters, state := videoChapterRead(videoPageID())
	return videoChapterNote(chapters, state, s.progress*s.duration, s.duration)
}

// videoChapterNext jumps to the start of the next chapter, and says which one
// it was. The last chapter is a toast, not a seek: wrapping to the intro from
// a video's end would hide that the press did nothing new.
func videoChapterNext() {
	videoChapterJump(1)
}

// videoChapterJump moves one chapter forward or back. Forward is A's press;
// back is Left (or the previous-chapter key), and from the first chapter it
// goes to the video's start, as a track's previous button does.
func videoChapterJump(dir int) {
	id := videoPageID()
	if id == "" {
		ShowToast("Chapters work on YouTube videos", ToastKindInfo)
		return
	}
	chapters, state := videoChapterEnsure(id)
	switch state {
	case ytLoading:
		ShowToast("Chapters are still loadingâ€¦", ToastKindInfo)
		return
	case ytFailed:
		ShowToast("The chapters could not be read", ToastKindWarning)
		return
	case ytNotAsked:
		ShowToast("Chapters work on YouTube videos", ToastKindInfo)
		return
	}
	if len(chapters) == 0 {
		ShowToast("This video has no chapters", ToastKindInfo)
		return
	}
	s := snapshotVideoState()
	if s.duration <= 0 {
		ShowToast("Live streams have no chapters", ToastKindInfo)
		return
	}
	seconds := s.progress * s.duration
	if dir > 0 {
		idx, ok := videoChapterNextStart(chapters, seconds, s.duration)
		if !ok {
			ShowToast("Last chapter", ToastKindInfo)
			return
		}
		SeekVideo(chapters[idx].Start / s.duration)
		ShowToast(videoChapterToast(chapters, idx), ToastKindInfo)
		return
	}
	ch, idx := videoChapterAt(chapters, seconds)
	target, at := 0.0, -1
	switch {
	case idx < 0:
		// Before the first chapter: back is the start of the video.
	case seconds-ch.Start > 2:
		// Back restarts the chapter playing before it moves to the previous
		// one, as a track's previous button does.
		target, at = ch.Start, idx
	case idx > 0:
		target, at = chapters[idx-1].Start, idx-1
	}
	SeekVideo(target / s.duration)
	if at < 0 {
		ShowToast("Start of the video", ToastKindInfo)
		return
	}
	ShowToast(videoChapterToast(chapters, at), ToastKindInfo)
}

// videoChapterToast names one chapter: "Chapter 2: Build".
func videoChapterToast(chapters []ytChapter, idx int) string {
	if idx < 0 || idx >= len(chapters) {
		return "Chapter"
	}
	title := strings.TrimSpace(chapters[idx].Title)
	if title == "" {
		return fmt.Sprintf("Chapter %d", idx+1)
	}
	return fmt.Sprintf("Chapter %d: %s", idx+1, title)
}

// videoChapterMarkVisible is where one chapter notch sits on the track, and
// whether it is drawn. The first chapter is left out (the track's own start
// says where the video begins), and so is anything the played part already
// covers or a start at the very end.
func videoChapterMarkVisible(ch ytChapter, duration, played float64) (float64, bool) {
	if duration <= 0 || math.IsNaN(duration) || math.IsInf(duration, 0) {
		return 0, false
	}
	if ch.Start <= 0.25 || ch.Start >= duration-0.5 {
		return 0, false
	}
	f := ch.Start / duration
	if f <= uiClamp01(played)+0.004 || f >= 1 {
		return 0, false
	}
	return f, true
}

// videoChapterDrawMarks ticks the track where a chapter starts. The notches
// sit above the track and are quieter than SponsorBlock's coloured ticks, so the
// two are told apart at a glance (videosponsor.go draws the sponsors). The loop
// draws without building a list: this runs every frame the chrome is up.
func videoChapterDrawMarks(renderer *sdl.Renderer, track sdl.Rect, duration, played float64) {
	if renderer == nil || track.W <= 0 || track.H <= 0 {
		return
	}
	chapters, state := videoChapterRead(videoPageID())
	if state != ytLoaded || len(chapters) == 0 {
		return
	}
	ink := WithAlpha(vcInk2(), 190)
	drawn := 0
	for _, ch := range chapters {
		f, ok := videoChapterMarkVisible(ch, duration, played)
		if !ok {
			continue
		}
		x := track.X + int32(float64(track.W)*f)
		fillRoundedRect(renderer, x-1, track.Y-4, 2, 4, 1, ink)
		drawn++
		if drawn >= videoChapterMarksMost {
			return
		}
	}
}
