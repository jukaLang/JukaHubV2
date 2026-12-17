package main

// streamstrategy.go — try every way of streaming a video before downloading it.
//
// Resolving a URL is not the same as being able to play it: YouTube answers the
// extraction and then refuses the media request. One refused URL used to end in
// a whole-file download with no other client ever asked. Now each URL is checked
// against the CDN, a refused or unopenable one benches the method that produced
// it for that video, and the next method is asked. Downloading is what is left
// when every method is benched.

import (
	"bufio"
	"context"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

const (
	// streamNativeMethod is the last method: JukaHub's own Android player call
	// (youtubenative.go), which needs no helper and no JavaScript.
	streamNativeMethod = "native android"
	// streamRejectTTL is how long a method stays benched for one video.
	streamRejectTTL = 20 * time.Minute
	// streamJSAttemptTimeout bounds the attempt that runs YouTube's JavaScript
	// challenge. QuickJS does not cache the prepared player between runs, and a
	// handheld CPU needs far longer than the ordinary attempt bound.
	streamJSAttemptTimeout = 90 * time.Second
	// streamCutOffset is where a URL is test-read. Some YouTube URLs serve the
	// first MiB and refuse the rest, so the first kilobyte proves nothing.
	streamCutOffset = "bytes=1100000-1101023"
)

var (
	streamMethodMu       sync.Mutex
	streamMethodUsed     = map[string]string{}               // page -> method of its current URL
	streamMethodRejected = map[string]map[string]time.Time{} // page -> method -> when
)

func noteStreamMethod(page, method string) {
	streamMethodMu.Lock()
	defer streamMethodMu.Unlock()
	if len(streamMethodUsed) >= 128 {
		streamMethodUsed = map[string]string{}
	}
	streamMethodUsed[streamResolutionKey(page)] = method
}

// rejectStreamMethod benches the method that produced page's current URL. It
// reports whether there was one, i.e. whether resolving again can do better.
func rejectStreamMethod(page string) bool {
	key := streamResolutionKey(page)
	streamMethodMu.Lock()
	defer streamMethodMu.Unlock()
	method, ok := streamMethodUsed[key]
	if !ok {
		return false
	}
	delete(streamMethodUsed, key)
	if len(streamMethodRejected) >= 128 {
		streamMethodRejected = map[string]map[string]time.Time{}
	}
	if streamMethodRejected[key] == nil {
		streamMethodRejected[key] = map[string]time.Time{}
	}
	streamMethodRejected[key][method] = time.Now()
	logWarn("stream", "%q gave a stream that would not play for %s; trying another way", method, sanitizeLogURL(page))
	return true
}

func streamMethodBenched(page, method string) bool {
	streamMethodMu.Lock()
	defer streamMethodMu.Unlock()
	at, ok := streamMethodRejected[streamResolutionKey(page)][method]
	return ok && time.Since(at) < streamRejectTTL
}

// forgetStreamMethods un-benches every method of page: once all have failed, a
// later play starts from the first again.
func forgetStreamMethods(page string) {
	streamMethodMu.Lock()
	defer streamMethodMu.Unlock()
	delete(streamMethodRejected, streamResolutionKey(page))
	delete(streamMethodUsed, streamResolutionKey(page))
}

// streamPrefetchKey marks a background resolution, which skips the JavaScript
// attempt: it is too heavy to run for cards nobody has pressed.
type streamPrefetchKey struct{}

func isStreamPrefetch(ctx context.Context) bool {
	v, _ := ctx.Value(streamPrefetchKey{}).(bool)
	return v
}

// streamURLRefused reports whether the CDN definitely refuses a resolved URL.
// Anything unclear (a network error, a server error) is not a refusal: the
// decoder gets its chance.
func streamURLRefused(ctx context.Context, raw string) bool {
	if !isHTTPMediaURL(raw) {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, ytNativeVerifyTimeout)
	defer cancel()
	client := &http.Client{Transport: ytTransport()}
	get := func(u, byteRange string) (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
		if err != nil {
			return nil, err
		}
		req.Header.Set("User-Agent", streamUserAgent)
		if byteRange != "" {
			req.Header.Set("Range", byteRange)
		}
		return client.Do(req)
	}
	refused := func(status int) bool {
		return status == http.StatusForbidden || status == http.StatusUnauthorized ||
			status == http.StatusGone || status == http.StatusNotFound
	}
	if !mediaIsHLS(raw) {
		resp, err := get(raw, streamCutOffset)
		if err != nil {
			return false
		}
		resp.Body.Close()
		// 416: the file is shorter than the offset, which is fine.
		return refused(resp.StatusCode)
	}
	// A playlist that loads says nothing about its segments: ask for one.
	resp, err := get(raw, "")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if refused(resp.StatusCode) {
		return true
	}
	segment := ""
	scanner := bufio.NewScanner(io.LimitReader(resp.Body, mediaRelayPlaylistMax))
	scanner.Buffer(make([]byte, 64<<10), 1<<20)
	for scanner.Scan() {
		if line := strings.TrimSpace(scanner.Text()); line != "" && !strings.HasPrefix(line, "#") {
			segment = line
		}
	}
	base, err := url.Parse(raw)
	if err != nil || segment == "" {
		return false
	}
	ref, err := base.Parse(segment)
	if err != nil {
		return false
	}
	part, err := get(ref.String(), "bytes=0-1023")
	if err != nil {
		return false
	}
	part.Body.Close()
	return refused(part.StatusCode)
}

// streamURLRefusedFor is the check as resolution calls it; a variable so tests
// can stand it down.
var streamURLRefusedFor = streamURLRefused
