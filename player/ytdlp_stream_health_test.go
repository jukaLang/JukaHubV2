package main

// ytdlp_stream_health_test.go — after yt-dlp is updated, the "download every
// YouTube video for a while" memory goes: the failures were measured with the
// old extractor, and keeping them would hide the fix.

import (
	"testing"
	"time"
)

func TestYtDlpUpdateForgetsPrefetchFailures(t *testing.T) {
	streamForgetFailures()
	defer streamForgetFailures()

	page := "https://www.youtube.com/watch?v=abc123"
	rememberStreamFailure(page)
	if !streamRecentlyFailed(page) {
		t.Fatal("the prefetch failure was not recorded")
	}

	streamForgetFailures()

	if streamRecentlyFailed(page) {
		t.Fatal("the failed card is still left out of preloading after an update")
	}
}

func TestYtDlpUpdateForgetsStreamSkips(t *testing.T) {
	mediaStreamHealthReset()
	defer mediaStreamHealthReset()

	page := "https://www.youtube.com/watch?v=abc123"
	now := time.Now()
	mediaStreamHealth.mu.Lock()
	mediaStreamHealth.skipAll = now.Add(time.Hour)
	mediaStreamHealth.skipPage[page] = now.Add(time.Hour)
	mediaStreamHealth.failures = 2
	mediaStreamHealth.mu.Unlock()
	if !mediaStreamSkipped(page, now) {
		t.Fatal("the setup did not mark the page as skipping")
	}

	mediaStreamHealthForgetSkips()

	if mediaStreamSkipped(page, now) {
		t.Fatal("the page still downloads first after an update")
	}
	mediaStreamHealth.mu.Lock()
	defer mediaStreamHealth.mu.Unlock()
	if !mediaStreamHealth.skipAll.IsZero() || len(mediaStreamHealth.skipPage) != 0 || mediaStreamHealth.failures != 0 {
		t.Fatalf("skip memory survived the update: skipAll=%v skipPage=%d failures=%d", mediaStreamHealth.skipAll, len(mediaStreamHealth.skipPage), mediaStreamHealth.failures)
	}
}
