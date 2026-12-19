package main

import (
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
	// After a paused video, the cap runs from the last playing frame.
	pausedCap := gaOverlayCapDeadline(capAt, now, false)
	if now.Before(pausedCap) {
		t.Fatalf("paused video should not extend the cap: %v", pausedCap)
	}
}
