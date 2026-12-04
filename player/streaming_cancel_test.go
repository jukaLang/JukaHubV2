package main

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestExtractorRunErrorDistinguishesCancelTimeoutAndCrash(t *testing.T) {
	killed := errors.New("signal: killed")
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := streamExtractorRunError(cancelled, killed, ""); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled extractor reported %v, want cancellation", err)
	}
	timedOut, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if err := streamExtractorRunError(timedOut, killed, ""); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("timed-out extractor reported %v, want deadline", err)
	}
	crash := errors.New("signal: segmentation fault")
	if err := streamExtractorRunError(context.Background(), crash, ""); !errors.Is(err, crash) || !strings.Contains(err.Error(), "segmentation fault") {
		t.Fatalf("live extractor crash was hidden: %v", err)
	}
}

func TestCancelledStreamStopsClientsAndDoesNotRecordFailure(t *testing.T) {
	source := "https://www.youtube.com/watch?v=CanCeL00001"
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	run := func(context.Context, []string) (string, error) {
		calls++
		cancel() // navigation or Play cancelled a background extraction
		return "", errors.New("signal: killed")
	}
	_, err := resolveWithRunner(ctx, source, 720, nil, false, run)
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("cancelled resolve: err=%v calls=%d, want one cancelled client", err, calls)
	}

	// The outer resolver must also leave this source unmarked: cancellation
	// says nothing about whether the video can play on the next request.
	ctx, cancel = context.WithCancel(context.Background())
	calls = 0
	run = func(context.Context, []string) (string, error) {
		calls++
		cancel()
		return "", errors.New("signal: killed")
	}
	ytStreamFailures.mu.Lock()
	delete(ytStreamFailures.m, source)
	ytStreamFailures.mu.Unlock()
	t.Cleanup(func() {
		ytStreamFailures.mu.Lock()
		delete(ytStreamFailures.m, source)
		ytStreamFailures.mu.Unlock()
	})
	direct, ok := resolveDirectStreamWithRunner(ctx, &Config{}, filepath.Join(t.TempDir(), "yt-dlp"), source, 720, run)
	if ok || direct != "" || calls != 1 || streamResolveFailure(source) != "" {
		t.Fatalf("cancelled stream was treated as a failure: direct=%q ok=%v calls=%d failure=%q", direct, ok, calls, streamResolveFailure(source))
	}
}
