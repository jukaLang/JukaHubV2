package main

// streaming_pair_test.go — YouTube's separate picture and sound.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// TestStreamURLsFromOutput reads what `yt-dlp -g` prints: one URL for a file
// that carries both, two for a DASH stream, and an error that names the count
// for anything else.
func TestStreamURLsFromOutput(t *testing.T) {
	video, audio, err := streamURLsFromOutput("https://rr1.googlevideo.com/videoplayback?v=1\n", "")
	if err != nil || video != "https://rr1.googlevideo.com/videoplayback?v=1" || audio != video {
		t.Fatalf("one URL: %q, %q, %v", video, audio, err)
	}
	video, audio, err = streamURLsFromOutput(
		"https://rr1.googlevideo.com/videoplayback?v=1\nhttps://rr2.googlevideo.com/videoplayback?a=2\n", "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(video, "?v=1") || !strings.Contains(audio, "?a=2") {
		t.Fatalf("two URLs: video %q, audio %q", video, audio)
	}
	if _, _, err = streamURLsFromOutput("", "ERROR: [youtube] x: Requested format is not available"); err == nil || !strings.Contains(err.Error(), "0 media URLs") {
		t.Fatalf("no URL: %v", err)
	}
	if _, _, err = streamURLsFromOutput("https://a/1\nhttps://a/2\nhttps://a/3\n", ""); err == nil {
		t.Fatal("three URLs were accepted")
	}
}

// TestStreamAudioForFollowsThePair checks that the sound URL is remembered for
// the picture and the page, is dropped with the picture, and is not invented for
// a stream that carries both.
func TestStreamAudioForFollowsThePair(t *testing.T) {
	page := "https://www.youtube.com/watch?v=pairtest"
	picture := "https://rr1.googlevideo.com/videoplayback?v=1"
	sound := "https://rr1.googlevideo.com/videoplayback?a=1"
	defer forgetStreamAudio(page, picture)

	if got := streamAudioFor(picture); got != "" {
		t.Fatalf("a sound URL before any resolve: %q", got)
	}
	rememberStreamAudio(page, picture, sound)
	if got := streamAudioFor(picture); got != sound {
		t.Fatalf("sound for the picture = %q, want %q", got, sound)
	}
	if got := streamAudioFor(page); got != sound {
		t.Fatalf("sound for the page = %q, want %q", got, sound)
	}
	// A muxed stream is one URL for both, so an older pair must not survive
	// it: the sound would be read from a file the picture no longer uses.
	rememberStreamAudio(page, picture, picture)
	if got := streamAudioFor(picture); got != "" {
		t.Fatalf("a muxed resolve kept the old sound: %q", got)
	}
	rememberStreamAudio(page, picture, sound)
	forgetStreamAudio(page, picture)
	if got := streamAudioFor(picture); got != "" {
		t.Fatalf("the sound survived the forget: %q", got)
	}
}

// TestStreamReadyAt holds a printed URL back until yt-dlp says it may be read.
func TestStreamReadyAt(t *testing.T) {
	url := "https://rr1.googlevideo.com/videoplayback?v=ready"
	rememberStreamReadyAt(url, "available_at=NA\n")
	if wait := streamReadyWait(url); wait != 0 {
		t.Fatalf("no time given, wait = %v", wait)
	}
	at := time.Now().Add(8 * time.Second).Unix()
	rememberStreamReadyAt(url, fmt.Sprintf("%s\navailable_at=[%d, %d]\n", url, at-5, at))
	if wait := streamReadyWait(url); wait < 7*time.Second || wait > 10*time.Second {
		t.Fatalf("wait = %v, want about 9s", wait)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if waitStreamReady(ctx, url) {
		t.Fatal("a cancelled wait reported ready")
	}
}

// TestProbeWaitsOnlyAfterARefusal: a URL that opens at once is not held back
// by the available_at wait; only a refusal inside the window is.
func TestProbeWaitsOnlyAfterARefusal(t *testing.T) {
	url := "https://rr1.googlevideo.com/videoplayback?v=lazy"
	at := time.Now().Add(20 * time.Second).Unix()
	rememberStreamReadyAt(url, fmt.Sprintf("available_at=%d\n", at))
	rememberProbe(url, probeFields{width: 1280, height: 720})
	start := time.Now()
	if !probePlayableStream(context.Background(), "ffprobe", url) {
		t.Fatal("a cached good probe was refused")
	}
	if took := time.Since(start); took > time.Second {
		t.Fatalf("probe waited %v for available_at although the URL opened", took)
	}
}

// TestProbeStreamReachableAcceptsHLSPlaylist: an HLS manifest is a playable
// stream even when ffprobe cannot describe it; the reachability fallback used
// to reject its Apple playlist media type and sent the video to a download.
func TestProbeStreamReachableAcceptsHLSPlaylist(t *testing.T) {
	cases := []struct {
		name string
		ct   string
		body string
		want bool
	}{
		{"apple mpegurl", "application/vnd.apple.mpegurl", "#EXTM3U\n#EXT-X-VERSION:3\n", true},
		{"mpegurl legacy", "application/x-mpegURL", "#EXTM3U\n", true},
		{"bare signature", "text/plain", "#EXTM3U\n#EXTINF:4.0,\nseg.ts\n", true},
		{"html error page", "text/html", "<html>no</html>", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", tc.ct)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			if got := probeStreamReachable(context.Background(), srv.URL); got != tc.want {
				t.Fatalf("probeStreamReachable(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}
