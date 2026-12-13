package main

import (
	"testing"
	"time"
)

// A mid-play break reconnects on a fresh stream instead of downloading; the
// next break inside the cooldown falls back to the download, and a stream that
// never opened is never retried.
func TestMediaRecoverStreamReconnectsBeforeDownloading(t *testing.T) {
	mediaStreamHealthReset()
	prevResume, prevDownload := mediaResumeStream, mediaDownloadInstead
	t.Cleanup(func() {
		mediaResumeStream, mediaDownloadInstead = prevResume, prevDownload
		mediaStreamHealthReset()
	})
	resumes, downloads := 0, 0
	mediaResumeStream = func(*Config, string, float64) { resumes++ }
	mediaDownloadInstead = func(*Config, string, float64) { downloads++ }
	page := "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	cutOut := mediaStreamFailure{
		source:   "https://rr1---sn-a.googlevideo.com/videoplayback?expire=1",
		pageURL:  page,
		duration: 120,
		frames:   900,
		position: 45,
		reason:   "HTTP error 403",
	}
	mediaRecoverStream(&Config{}, &cutOut)
	if resumes != 1 || downloads != 0 {
		t.Fatalf("a mid-play break resumed %d times and downloaded %d times, want 1 and 0", resumes, downloads)
	}
	mediaRecoverStream(&Config{}, &cutOut)
	if resumes != 1 || downloads != 1 {
		t.Fatalf("a second break resumed %d times and downloaded %d times, want 1 and 1", resumes, downloads)
	}
	mediaStreamHealthReset()
	neverOpened := cutOut
	neverOpened.frames, neverOpened.position = 0, 0
	mediaRecoverStream(&Config{}, &neverOpened)
	if resumes != 1 || downloads != 2 {
		t.Fatalf("a stream that never opened resumed %d times and downloaded %d times, want no resume and one more download", resumes, downloads)
	}
}

// A page gets one fresh-stream resume per cooldown; a second break inside it
// falls back to the download, and after the cooldown a resume is allowed
// again. A page that is not a page is never retried.
func TestMediaClaimStreamRetryIsOneFreshStreamPerPage(t *testing.T) {
	mediaStreamHealthReset()
	t.Cleanup(mediaStreamHealthReset)
	const page = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"
	now := time.Now()
	if !mediaClaimStreamRetry(page, now) {
		t.Fatal("the first mid-play break was not allowed a fresh stream")
	}
	if mediaClaimStreamRetry(page, now.Add(time.Minute)) {
		t.Fatal("a second break inside the cooldown was allowed a fresh stream")
	}
	if !mediaClaimStreamRetry(page, now.Add(mediaStreamRetryCooldown)) {
		t.Fatal("a break after the cooldown was not allowed a fresh stream")
	}
	if mediaClaimStreamRetry("", now) {
		t.Fatal("an empty page was allowed a fresh stream")
	}
}
