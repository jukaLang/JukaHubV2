package main

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

const strategyPage = "https://www.youtube.com/watch?v=dQw4w9WgXcQ"

// A method whose stream would not play is skipped the next time, and the one
// after it is asked; prefetch never runs the JavaScript attempt.
func TestRejectedStreamMethodMovesToTheNext(t *testing.T) {
	forgetStreamMethods(strategyPage)
	t.Cleanup(func() { forgetStreamMethods(strategyPage) })
	resolve := func(ctx context.Context) (selectors []string) {
		_, _ = resolveWithRunner(ctx, strategyPage, 720, nil, []string{"--js-runtimes", "quickjs:/q"},
			func(_ context.Context, args []string) (string, error) {
				selectors = append(selectors, strings.Join(args, " "))
				return "https://cdn.example/v", nil
			})
		return selectors
	}
	first := resolve(context.Background())
	if !rejectStreamMethod(strategyPage) {
		t.Fatal("the method that resolved was not recorded")
	}
	second := resolve(context.Background())
	if len(second) != 1 || second[0] == first[0] || !strings.Contains(second[0], "protocol^=m3u8") {
		t.Fatalf("after a rejection asked %q, want HLS", second)
	}
	forgetStreamMethods(strategyPage)

	calls := 0
	_, _ = resolveWithRunner(context.WithValue(context.Background(), streamPrefetchKey{}, true), strategyPage, 720, nil,
		[]string{"--js-runtimes", "quickjs:/q"}, func(context.Context, []string) (string, error) {
			calls++
			return "", errors.New("no")
		})
	if calls != 3 {
		t.Fatalf("prefetch ran %d attempts, want 3 (no JavaScript)", calls)
	}
}

// The CDN check catches URLs that serve the start and refuse the rest, and
// playlists whose segments are refused; an unclear answer is not a refusal.
func TestStreamURLRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/cut" && r.Header.Get("Range") == streamCutOffset,
			strings.HasSuffix(r.URL.Path, "/dead.ts"):
			w.WriteHeader(http.StatusForbidden)
		case r.URL.Path == "/short":
			w.WriteHeader(http.StatusRequestedRangeNotSatisfiable)
		case r.URL.Path == "/busy":
			w.WriteHeader(http.StatusServiceUnavailable)
		case r.URL.Path == "/bad.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:5,\nseg/dead.ts\n#EXT-X-ENDLIST\n"))
		case r.URL.Path == "/good.m3u8":
			_, _ = w.Write([]byte("#EXTM3U\n#EXTINF:5,\nseg/live.ts\n#EXT-X-ENDLIST\n"))
		default:
			w.WriteHeader(http.StatusPartialContent)
		}
	}))
	defer srv.Close()
	for path, want := range map[string]bool{
		"/ok": false, "/cut": true, "/short": false, "/busy": false,
		"/good.m3u8": false, "/bad.m3u8": true,
	} {
		if got := streamURLRefused(context.Background(), srv.URL+path); got != want {
			t.Errorf("%s: refused = %v, want %v", path, got, want)
		}
	}
}

// A YouTube stream that never opens is retried another way, not downloaded.
func TestMediaRecoverStreamSwitchesMethodBeforeDownloading(t *testing.T) {
	mediaStreamHealthReset()
	forgetStreamMethods(strategyPage)
	prevResume, prevDownload := mediaResumeStream, mediaDownloadInstead
	t.Cleanup(func() {
		mediaResumeStream, mediaDownloadInstead = prevResume, prevDownload
		mediaStreamHealthReset()
		forgetStreamMethods(strategyPage)
	})
	resumes, downloads := 0, 0
	mediaResumeStream = func(*Config, string, float64) { resumes++ }
	mediaDownloadInstead = func(*Config, string, float64) { downloads++ }
	failed := mediaStreamFailure{source: "https://cdn.example/videoplayback?x=1", pageURL: strategyPage, duration: 60}
	noteStreamMethod(strategyPage, "separate picture and sound")
	mediaRecoverStream(&Config{}, &failed)
	if resumes != 1 || downloads != 0 {
		t.Fatalf("resumed %d, downloaded %d; want 1 and 0", resumes, downloads)
	}
	if mediaStreamSkipped(strategyPage, time.Now()) {
		t.Fatal("the page was marked download-first while methods remain")
	}
}

// The native call is the fastest method and leads; a picked quality or a
// benched method sends the play to yt-dlp instead.
func TestNativeStreamLeadsUnlessQualityPicked(t *testing.T) {
	prevNative, prevCheck, prevOff := ytNativeStreamFor, streamURLRefusedFor, ytNativeOff
	forgetStreamMethods(strategyPage)
	t.Cleanup(func() {
		ytNativeStreamFor, streamURLRefusedFor, ytNativeOff = prevNative, prevCheck, prevOff
		forgetStreamMethods(strategyPage)
		setVideoQualityOverride("", 0)
	})
	ytNativeOff = false
	calls := 0
	ytNativeStreamFor = func(context.Context, string, int) (string, bool) {
		calls++
		return "https://cdn.example/18", true
	}
	streamURLRefusedFor = func(context.Context, string) bool { return false }
	if !ytNativeAllowed() {
		t.Skip("the native client is cooling down on this machine")
	}
	direct, ok := resolveStreamSource(context.Background(), &Config{}, "", strategyPage, 720)
	if !ok || direct != "https://cdn.example/18" || calls != 1 {
		t.Fatalf("got %q %v after %d native calls", direct, ok, calls)
	}
	setVideoQualityOverride(strategyPage, 720)
	// No yt-dlp here: it fails, and native still runs as the last method.
	if _, ok := resolveNativeStream(context.Background(), strategyPage, 720); !ok {
		t.Fatal("native is gone as a last method")
	}
	rejectStreamMethod(strategyPage)
	if _, ok := resolveNativeStream(context.Background(), strategyPage, 720); ok {
		t.Fatal("a method that would not play was asked again")
	}
}
