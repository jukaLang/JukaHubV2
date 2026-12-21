package main

import (
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGameVideoIsFile(t *testing.T) {
	for _, name := range []string{"clip.mp4", "Film.MKV", "movie.webm", "old.avi", `C:\Videos\Home.mov`, "show.m2ts"} {
		if !gameVideoIsFile(name) {
			t.Fatalf("gameVideoIsFile(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"song.mp3", "readme.txt", "clip.mp4.part", "pic.png", "..", ""} {
		if gameVideoIsFile(name) {
			t.Fatalf("gameVideoIsFile(%q) = true, want false", name)
		}
	}
}

func TestGmVideoFilterEntries(t *testing.T) {
	in := []FileEntry{
		{Name: "..", Path: "/card", IsDir: true},
		{Name: "Zelda", Path: "/card/Zelda", IsDir: true},
		{Name: "anime", Path: "/card/anime", IsDir: true},
		{Name: "song.mp3", Path: "/card/song.mp3"},
		{Name: "b.mp4", Path: "/card/b.mp4"},
		{Name: "A.MKV", Path: "/card/A.MKV"},
	}
	got := gmVideoFilterEntries(in)
	want := []string{"anime", "Zelda", "A.MKV", "b.mp4"}
	if len(got) != len(want) {
		t.Fatalf("filtered %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("entry %d = %q, want %q", i, got[i].Name, name)
		}
	}
	if !got[0].IsDir || !got[1].IsDir {
		t.Fatalf("folders must come first: %+v", got)
	}
}

func TestGmVideoActionRows(t *testing.T) {
	if rows := gmVideoActionRows(false, false); len(rows) != 0 {
		t.Fatalf("no controls without a video, got %+v", rows)
	}
	rows := gmVideoActionRows(true, false)
	want := []struct {
		action gmVideoAction
		name   string
	}{
		{gmVideoActPlayPause, "Pause video"},
		{gmVideoActSeekBack, "Back 10 seconds"},
		{gmVideoActSeekForward, "Forward 10 seconds"},
	}
	if len(rows) != len(want) {
		t.Fatalf("got %d control rows, want %d: %+v", len(rows), len(want), rows)
	}
	for i, w := range want {
		if rows[i].Action != w.action || rows[i].Name != w.name {
			t.Fatalf("row %d = %+v, want action %d name %q", i, rows[i], w.action, w.name)
		}
	}
	paused := gmVideoActionRows(true, true)
	if len(paused) == 0 || paused[0].Name != "Resume video" {
		t.Fatalf("paused video first control = %+v, want Resume video", paused)
	}
	if got := gmVideoActionLabel(gmVideoActStop, false); got != "Stop video" {
		t.Fatalf("stop label = %q", got)
	}
}

func TestVideoMiniTapFor(t *testing.T) {
	if got := videoMiniTapFor(true, false); got != videoMiniTapClose {
		t.Fatalf("close over a scene = %v, want close", got)
	}
	if got := videoMiniTapFor(true, true); got != videoMiniTapClose {
		t.Fatalf("close over a game = %v, want close", got)
	}
	if got := videoMiniTapFor(false, true); got != videoMiniTapTogglePause {
		t.Fatalf("body over a game = %v, want toggle pause (must not expand behind the overlay)", got)
	}
	if got := videoMiniTapFor(false, false); got != videoMiniTapExpand {
		t.Fatalf("body over a scene = %v, want expand", got)
	}
}

func TestVideoEndPlanInGameDoesNotAdvanceQueue(t *testing.T) {
	prevConfig, prevShorts, prevActive := appConfig, shortsAutoplay, gaOverlay.active
	defer func() {
		appConfig, shortsAutoplay, gaOverlay.active = prevConfig, prevShorts, prevActive
		upNextClear()
	}()
	upNextClear()
	if _, _, err := upNextAdd(VideoInfo{Title: "Next", URL: "https://www.youtube.com/watch?v=dQw4w9WgXcQ"}); err != nil {
		t.Fatalf("could not queue the next video: %v", err)
	}
	if upNextLen() == 0 {
		t.Fatal("queue is empty after adding a video")
	}
	appConfig = &Config{}
	shortsAutoplay = true
	gaOverlay.active = true
	if got := videoEndPlan(appConfig); got != videoEndFinish {
		t.Fatalf("in-game video end in the Shorts feed = %v, want videoEndFinish", got)
	}
	shortsAutoplay = false
	if got := videoEndPlan(appConfig); got != videoEndFinish {
		t.Fatalf("in-game video end with Up Next queued = %v, want videoEndFinish", got)
	}
	appConfig.Variables.Custom = map[string]interface{}{videoRepeatKey: "one"}
	if got := videoEndPlan(appConfig); got != videoEndRepeat {
		t.Fatalf("in-game video end with repeat saved = %v, want videoEndRepeat", got)
	}
}

func TestGaVideoHoldFreshness(t *testing.T) {
	now := time.Now()
	if !gaLinkVideoFresh(now.UnixNano(), now) {
		t.Fatal("a heartbeat from now must be fresh")
	}
	if gaLinkVideoFresh(0, now) {
		t.Fatal("no heartbeat must not be fresh")
	}
	stale := now.Add(-gaVideoHoldFresh - time.Second)
	if gaLinkVideoFresh(stale.UnixNano(), now) {
		t.Fatal("a stale heartbeat must let the pad watcher's safety cap run")
	}
}

func TestGaOverlayCapWaitsForVideo(t *testing.T) {
	opened := time.Unix(1000, 0)
	capAt := opened.Add(gaOverlayCap)
	now := capAt.Add(time.Minute)
	if got := gaOverlayCapDeadline(capAt, now, true); !got.Equal(now.Add(gaOverlayCap)) {
		t.Fatalf("playing video deadline = %v, want %v", got, now.Add(gaOverlayCap))
	}
	if got := gaOverlayCapDeadline(capAt, now, false); !got.Equal(capAt) {
		t.Fatalf("without a playing video deadline = %v, want %v", got, capAt)
	}
	// Once the video is paused the deadline stops moving and the game comes
	// back when it is reached.
	pausedAt := now.Add(20 * time.Second)
	pausedCap := gaOverlayCapDeadline(now.Add(gaOverlayCap), pausedAt, false)
	if !pausedCap.Equal(now.Add(gaOverlayCap)) {
		t.Fatalf("paused video moved the deadline to %v; it must stay at the last playing frame's %v", pausedCap, now.Add(gaOverlayCap))
	}
	if got := gaOverlayCapDeadline(pausedCap, pausedCap.Add(time.Second), false); !got.Equal(pausedCap) {
		t.Fatalf("deadline after the cap = %v, want %v (the game must be given back)", got, pausedCap)
	}
}

// gmVideoPickerState mirrors the picker globals so each test can save and put
// them back without touching the other tests' state.
type gmVideoPickerState = struct {
	open        bool
	at          time.Time
	root        string
	dir         string
	lastDir     string
	rows        []gmVideoRow
	sel         int
	page        int
	err         string
	videoActive bool
	controls    bool
	path        string
}

type gmVideoGlobals struct {
	config           *Config
	picker           gmVideoPickerState
	overlayActive    bool
	overlayOpenedAt  time.Time
	overlayMode      gaMode
	overlaySel       int
	overlayTitle     string
	overlayFromMenu  bool
	filesLocation    string
	phase            string
	progress         float64
	progressBase     float64
	duration         float64
	pauseStartTime   time.Time
	pauseOnOpen      bool
	videoMiniOn      bool
	videoMiniScene   int
	mediaMiniOnOwner bool
	videoMiniHits    videoMiniHitRects
	linkVideo        int64
	pageURL          string
	queue            playbackQueueState
	shortsAutoplay   bool
	upNextPending    bool
	vcSeek           vcSeekPending
	playback         *playbackSession
}

func saveGmVideoGlobals() gmVideoGlobals {
	s := gmVideoGlobals{
		config:          appConfig,
		picker:          gmv,
		overlayActive:   gaOverlay.active,
		overlayOpenedAt: gaOverlay.openedAt,
		overlayMode:     gaOverlay.mode,
		overlaySel:      gaOverlay.sel,
		overlayTitle:    gaOverlay.title,
		overlayFromMenu: gaOverlay.fromMenu,
		filesLocation:   filesNav.location,
		linkVideo:       gaLink.video.Load(),
		pageURL:         playbackPageURL(),
		queue:           playbackQueue,
		shortsAutoplay:  shortsAutoplay,
		upNextPending:   upNextAdvancePending,
		vcSeek:          vcSeekPend,
	}
	embeddedPlayer.mu.Lock()
	s.phase, s.progress, s.progressBase = embeddedPlayer.phase, embeddedPlayer.progress, embeddedPlayer.progressBase
	s.duration, s.pauseStartTime, s.pauseOnOpen = embeddedPlayer.duration, embeddedPlayer.pauseStartTime, embeddedPlayer.pauseOnOpen
	embeddedPlayer.mu.Unlock()
	videoMiniMu.Lock()
	s.videoMiniOn, s.videoMiniScene, s.mediaMiniOnOwner = videoMiniOn, videoMiniScene, mediaMiniOnOwner
	videoMiniMu.Unlock()
	s.videoMiniHits = videoMiniHits
	playbackMu.Lock()
	s.playback = playbackCurrent
	playbackMu.Unlock()
	return s
}

func (s gmVideoGlobals) restore() {
	appConfig = s.config
	gmv = s.picker
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode = s.overlayActive, s.overlayOpenedAt, s.overlayMode
	gaOverlay.sel, gaOverlay.title, gaOverlay.fromMenu = s.overlaySel, s.overlayTitle, s.overlayFromMenu
	filesNav.location = s.filesLocation
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase, embeddedPlayer.progress, embeddedPlayer.progressBase = s.phase, s.progress, s.progressBase
	embeddedPlayer.duration, embeddedPlayer.pauseStartTime, embeddedPlayer.pauseOnOpen = s.duration, s.pauseStartTime, s.pauseOnOpen
	embeddedPlayer.mu.Unlock()
	videoMiniMu.Lock()
	videoMiniOn, videoMiniScene, mediaMiniOnOwner = s.videoMiniOn, s.videoMiniScene, s.mediaMiniOnOwner
	videoMiniMu.Unlock()
	videoMiniHits = s.videoMiniHits
	playbackMu.Lock()
	playbackCurrent = s.playback
	playbackMu.Unlock()
	gaLink.video.Store(s.linkVideo)
	setPlaybackPageURL(s.pageURL)
	playbackQueue = s.queue
	shortsAutoplay, upNextAdvancePending = s.shortsAutoplay, s.upNextPending
	vcSeekPend = s.vcSeek
}

func gmVideoTestConfig(t *testing.T) (*Config, string) {
	t.Helper()
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "Shows"), 0o755); err != nil {
		t.Fatalf("could not make the folder: %v", err)
	}
	for _, name := range []string{"clip.mp4", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("x"), 0o644); err != nil {
			t.Fatalf("could not write %s: %v", name, err)
		}
	}
	return &Config{Variables: Variables{FileExplorerRoot: root, Custom: map[string]interface{}{}}}, root
}

func gmVideoSetPhase(phase string) {
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = phase
	embeddedPlayer.mu.Unlock()
}

// TestGmVideoMenuRowOpensPicker checks the Video overlay row is in the in-game
// menu (Select + L2), is listed as a hideable row, and its A opens the folder
// browser with only folders and video files.
func TestGmVideoMenuRowOpensPicker(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	cfg, _ := gmVideoTestConfig(t)
	appConfig = cfg
	filesNav.location = ""
	gmv = gmVideoPickerState{}
	gmVideoSetPhase("idle")
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"

	if i := gmEntryIndex("video"); i < 0 || gmEntries[i].item != gmVideo {
		t.Fatalf("Video overlay is not listed in the hideable menu rows: index=%d", i)
	}
	items := gmItems(cfg)
	videoIdx := -1
	for i, it := range items {
		if it == gmVideo {
			videoIdx = i
			break
		}
	}
	if videoIdx < 0 {
		t.Fatal("in-game menu has no Video overlay row")
	}
	if label, sub := gmLabel(gmVideo); label != "Video overlay" || sub == "" {
		t.Fatalf("Video overlay row label = %q / %q", label, sub)
	}

	gaOverlay.sel = videoIdx
	gmPress(cfg, gaBtnA)
	if !gmv.open {
		t.Fatal("A on the Video overlay row did not open the picker")
	}
	want := []string{"Shows", "clip.mp4"}
	if len(gmv.rows) != len(want) {
		t.Fatalf("picker rows = %+v, want %v", gmv.rows, want)
	}
	for i, name := range want {
		if gmv.rows[i].Name != name {
			t.Fatalf("picker row %d = %q, want %q", i, gmv.rows[i].Name, name)
		}
	}
	// A opens a folder, B goes back up, then B at the root closes the card.
	gmPress(cfg, gaBtnA)
	if gmv.dir == gmv.root || filepath.Base(gmv.dir) != "Shows" {
		t.Fatalf("picker did not enter Shows: dir=%q root=%q", gmv.dir, gmv.root)
	}
	if len(gmv.rows) == 0 || gmv.rows[0].Name != ".." {
		t.Fatalf("folder browser has no parent row: %+v", gmv.rows)
	}
	gmPress(cfg, gaBtnB)
	if gmv.dir != gmv.root {
		t.Fatalf("B did not go back to the root: dir=%q root=%q", gmv.dir, gmv.root)
	}
	gmPress(cfg, gaBtnB)
	if gmv.open {
		t.Fatal("B at the root did not close the picker")
	}
	if !gaOverlay.active {
		t.Fatal("closing the picker closed the in-game menu too")
	}
}

// TestGmVideoPickerReloadsControls checks the picker adds the Pause and seek
// rows when a loading video starts playing, keeps the focused row, and takes
// the controls away when the video ends.
func TestGmVideoPickerReloadsControls(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	cfg, _ := gmVideoTestConfig(t)
	appConfig = cfg
	filesNav.location = ""
	gmv = gmVideoPickerState{}
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, time.Now(), gaModeMenu, "Test Game"
	gmVideoSetPhase("downloading")

	gmVideoPickOpen(cfg)
	if len(gmv.rows) != 3 {
		t.Fatalf("loading picker rows = %+v, want Shows, clip.mp4, Stop video", gmv.rows)
	}
	if gmv.rows[2].Action != gmVideoActStop || gmv.controls {
		t.Fatalf("loading picker controls = %+v (controls=%v), want only Stop video", gmv.rows, gmv.controls)
	}
	// Put the highlight on the folder; after the reload it must still be there.
	gmv.sel = 0

	gmVideoSetPhase("playing")
	if !gmVideoPickActive() {
		t.Fatal("picker closed when the video started")
	}
	wantActions := []gmVideoAction{gmVideoActPlayPause, gmVideoActSeekBack, gmVideoActSeekForward}
	if len(gmv.rows) != 6 {
		t.Fatalf("playing picker rows = %+v, want 3 controls, Shows, clip.mp4, Stop video", gmv.rows)
	}
	for i, action := range wantActions {
		if gmv.rows[i].Action != action {
			t.Fatalf("playing picker row %d = %+v, want action %d", i, gmv.rows[i], action)
		}
	}
	if gmv.rows[5].Action != gmVideoActStop {
		t.Fatalf("last playing picker row = %+v, want Stop video", gmv.rows[5])
	}
	if !gmv.controls || gmv.sel != 3 || gmv.rows[gmv.sel].Name != "Shows" {
		t.Fatalf("focused row after controls appeared = %d (%+v), want Shows at 3", gmv.sel, gmv.rows[gmv.sel])
	}
	if got := gmVideoRowLabel(gmv.rows[0]); got != "Pause video" {
		t.Fatalf("play/pause row while playing = %q", got)
	}

	gmVideoSetPhase("paused")
	if !gmVideoPickActive() {
		t.Fatal("picker closed when the video paused")
	}
	if got := gmVideoRowLabel(gmv.rows[0]); got != "Resume video" {
		t.Fatalf("play/pause row while paused = %q", got)
	}

	gmVideoSetPhase("idle")
	if !gmVideoPickActive() {
		t.Fatal("picker closed when the video ended")
	}
	if len(gmv.rows) != 2 || gmv.rows[0].Name != "Shows" || gmv.rows[1].Name != "clip.mp4" {
		t.Fatalf("ended picker rows = %+v, want Shows and clip.mp4", gmv.rows)
	}
	if gmv.videoActive || gmv.controls {
		t.Fatalf("ended picker still has controls: videoActive=%v controls=%v", gmv.videoActive, gmv.controls)
	}
	if gmv.sel != 0 || gmv.rows[gmv.sel].Name != "Shows" {
		t.Fatalf("focused row after controls left = %d (%+v), want Shows at 0", gmv.sel, gmv.rows[gmv.sel])
	}
}

// TestGmVideoPickerPlaysChosenVideo checks A on a video in the picker starts
// it in the floating mini-window over the paused game, updates the row's
// status line, and refuses files that are not videos.
func TestGmVideoPickerPlaysChosenVideo(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	prevStart := gmVideoStartPlayback
	t.Cleanup(func() { gmVideoStartPlayback = prevStart })
	cfg, root := gmVideoTestConfig(t)
	appConfig = cfg
	filesNav.location = ""
	gmv = gmVideoPickerState{}
	videoMiniClear()
	gmVideoSetPhase("idle")
	now := time.Now()
	gaOverlay.active, gaOverlay.openedAt, gaOverlay.mode, gaOverlay.title = true, now, gaModeMenu, "Test Game"
	started := ""
	gmVideoStartPlayback = func(_ *Config, path string) {
		started = path
		embeddedPlayer.mu.Lock()
		embeddedPlayer.phase = "downloading"
		embeddedPlayer.progress, embeddedPlayer.duration = 0, 120
		embeddedPlayer.mu.Unlock()
	}

	gmVideoPickOpen(cfg)
	if len(gmv.rows) != 2 || gmv.rows[1].Name != "clip.mp4" {
		t.Fatalf("picker rows = %+v, want Shows and clip.mp4", gmv.rows)
	}
	clip := gmv.rows[1].Path
	gmv.sel = 1
	gmVideoPickPress(cfg, gaBtnA)
	if started == "" || !filesSamePath(started, filepath.Join(root, "clip.mp4")) {
		t.Fatalf("picker started %q, want %q", started, filepath.Join(root, "clip.mp4"))
	}
	if gmv.open {
		t.Fatal("picker stayed open after the video started")
	}
	if !videoMiniActive() || !videoMiniVisible() {
		t.Fatal("the started video is not in the visible floating mini-window over the game")
	}
	if gmv.path == "" || !filesSamePath(gmv.path, clip) {
		t.Fatalf("overlay video path = %q, want %q", gmv.path, clip)
	}
	if gaLink.video.Load() == 0 {
		t.Fatal("the overlay video heartbeat was not set")
	}
	if !filesSamePath(playbackPageURL(), clip) {
		t.Fatalf("playback page = %q, want %q", playbackPageURL(), clip)
	}
	if _, sub := gmVideoMenuLabel(); !strings.HasPrefix(sub, "Loading") {
		t.Fatalf("menu status while loading = %q, want a Loading line", sub)
	}
	gmVideoSetPhase("playing")
	if _, sub := gmVideoMenuLabel(); !strings.HasPrefix(sub, "Playing") {
		t.Fatalf("menu status while playing = %q, want a Playing line", sub)
	}

	started = ""
	if gmVideoStartOverlay(cfg, filepath.Join(root, "notes.txt")) {
		t.Fatal("a text file was accepted as a video")
	}
	if started != "" {
		t.Fatalf("a refused file was started: %q", started)
	}
}

// TestGmVideoSeekWhilePausedKeepsPause checks seeks from the mini-window while
// paused stay paused when they land, and a playing video still carries on.
func TestGmVideoSeekWhilePausedKeepsPause(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	sess := &playbackSession{pageURL: "/card/clip.mp4"}
	playbackMu.Lock()
	playbackCurrent = sess
	playbackMu.Unlock()
	videoMiniMu.Lock()
	videoMiniOn = true
	videoMiniMu.Unlock()
	gaOverlay.active = true
	gmv.path = sess.pageURL
	vcSeekPend = vcSeekPending{}
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = "paused"
	embeddedPlayer.duration = 100
	embeddedPlayer.progress = 0.5
	embeddedPlayer.mu.Unlock()

	if !gmVideoSeekSeconds(-10) {
		t.Fatal("a paused video refused a seek")
	}
	if !vcSeekPend.active || !vcSeekPend.keepPaused || vcSeekPend.sess != sess {
		t.Fatalf("paused seek pending = %+v, want active keepPaused for the session", vcSeekPend)
	}
	if math.Abs(vcSeekPend.target-0.4) > 1e-9 || math.Abs(vcSeekPend.total+10) > 1e-9 {
		t.Fatalf("paused seek target=%v total=%v, want 0.4 and -10", vcSeekPend.target, vcSeekPend.total)
	}
	// A second press adds up and still keeps the pause.
	if !gmVideoSeekSeconds(-10) {
		t.Fatal("a paused video refused the second seek")
	}
	if !vcSeekPend.keepPaused || math.Abs(vcSeekPend.target-0.3) > 1e-9 || math.Abs(vcSeekPend.total+20) > 1e-9 {
		t.Fatalf("second paused seek pending = %+v, want target 0.3 total -20 keepPaused", vcSeekPend)
	}
	// The commit must pass keepPaused through to the restart that starts the
	// decoders at the new place.
	prevRestart := videoSeekRestart
	t.Cleanup(func() { videoSeekRestart = prevRestart })
	var gotSess *playbackSession
	var gotFraction, gotSpeed float64
	var gotKeepPaused bool
	calls := 0
	videoSeekRestart = func(prev *playbackSession, fraction, speed float64, keepPaused bool) bool {
		calls++
		gotSess, gotFraction, gotSpeed, gotKeepPaused = prev, fraction, speed, keepPaused
		return true
	}
	vcSeekCommit()
	if calls != 1 || gotSess != sess || !gotKeepPaused || gotSpeed != 0 || math.Abs(gotFraction-0.3) > 1e-9 {
		t.Fatalf("committed paused seek = calls %d sess %p fraction %v speed %v keepPaused %v, want one restart at 0.3 keepPaused",
			calls, gotSess, gotFraction, gotSpeed, gotKeepPaused)
	}
	if vcSeekPend.active {
		t.Fatalf("pending seek was not cleared by the commit: %+v", vcSeekPend)
	}
	// While playing the same controls gather a normal seek that plays on.
	embeddedPlayer.mu.Lock()
	embeddedPlayer.progress = 0.3
	embeddedPlayer.mu.Unlock()
	gmVideoSetPhase("playing")
	if !gmVideoSeekSeconds(10) {
		t.Fatal("a playing video refused a seek")
	}
	if vcSeekPend.keepPaused || math.Abs(vcSeekPend.target-0.4) > 1e-9 || math.Abs(vcSeekPend.total-10) > 1e-9 {
		t.Fatalf("playing seek pending = %+v, want target 0.4 total 10 and no keepPaused", vcSeekPend)
	}
}

// TestGmVideoPauseForAssistantWhileLoading checks a loading mini-window video
// starts paused when Ask Juka begins listening, and the mini-window hint says
// B goes back rather than closes the video in assistant mode.
func TestGmVideoPauseForAssistantWhileLoading(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	videoMiniMu.Lock()
	videoMiniOn = true
	videoMiniMu.Unlock()
	gaOverlay.active, gaOverlay.mode, gaOverlay.fromMenu = true, gaModeAsk, true
	gaOverlay.openedAt = time.Now()
	gmv.path = "/card/clip.mp4"
	embeddedPlayer.mu.Lock()
	embeddedPlayer.phase = "downloading"
	embeddedPlayer.pauseOnOpen = false
	embeddedPlayer.mu.Unlock()

	gmVideoPauseForListening()
	embeddedPlayer.mu.Lock()
	pausedOnOpen := embeddedPlayer.pauseOnOpen
	phase := embeddedPlayer.phase
	embeddedPlayer.mu.Unlock()
	if !pausedOnOpen || phase != "downloading" {
		t.Fatalf("pause for assistant: pauseOnOpen=%v phase=%q, want a loading video set to start paused", pausedOnOpen, phase)
	}
	hints := videoMiniHints()
	if len(hints) != 2 || !strings.Contains(hints[1], "Back") || strings.Contains(hints[1], "Close") {
		t.Fatalf("assistant-mode mini hints = %q, want B Back and not B Close", hints)
	}
	gaOverlay.mode = gaModeMenu
	hints = videoMiniHints()
	if len(hints) != 2 || !strings.Contains(hints[1], "Close") || !strings.Contains(hints[1], "Video overlay row: change") {
		t.Fatalf("menu-mode mini hints = %q, want B Close and the Video overlay row hint", hints)
	}

	// An already paused video must stay paused (not resume), and an idle one
	// must not be marked to pause on open.
	embeddedPlayer.mu.Lock()
	embeddedPlayer.pauseOnOpen = false
	embeddedPlayer.mu.Unlock()
	gmVideoSetPhase("paused")
	gmVideoPauseForListening()
	embeddedPlayer.mu.Lock()
	pausedOnOpen = embeddedPlayer.pauseOnOpen
	phase = embeddedPlayer.phase
	embeddedPlayer.mu.Unlock()
	if pausedOnOpen || phase != "paused" {
		t.Fatalf("pause for assistant on a paused video: pauseOnOpen=%v phase=%q, want unchanged paused", pausedOnOpen, phase)
	}
	gmVideoSetPhase("idle")
	gmVideoPauseForListening()
	embeddedPlayer.mu.Lock()
	pausedOnOpen = embeddedPlayer.pauseOnOpen
	embeddedPlayer.mu.Unlock()
	if pausedOnOpen {
		t.Fatal("an idle video was marked to pause on open")
	}
}

// TestGmVideoOverlayCleanupLeavesOtherSession checks leaving the overlay stops
// only the session it started, and always clears its path and heartbeat.
func TestGmVideoOverlayCleanupLeavesOtherSession(t *testing.T) {
	prev := saveGmVideoGlobals()
	t.Cleanup(prev.restore)
	sess := &playbackSession{pageURL: "/card/other.mp4"}
	playbackMu.Lock()
	playbackCurrent = sess
	playbackMu.Unlock()
	videoMiniMu.Lock()
	videoMiniOn = true
	videoMiniMu.Unlock()
	gmVideoSetPhase("playing")
	gmv.open = true
	gmv.path = "/card/clip.mp4"
	gaOverlay.active = true
	gaLink.video.Store(99)

	gmVideoOverlayCleanup()
	if got := playbackCurrentSession(); got != sess {
		t.Fatalf("cleanup stopped another session: current=%p want=%p", got, sess)
	}
	if gmv.open || gmv.path != "" {
		t.Fatalf("cleanup left picker state: open=%v path=%q", gmv.open, gmv.path)
	}
	if gaLink.video.Load() != 0 {
		t.Fatalf("cleanup left the video heartbeat at %d", gaLink.video.Load())
	}
}
