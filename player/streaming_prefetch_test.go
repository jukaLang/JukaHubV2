package main

import (
	"context"
	"sync"
	"testing"
	"time"
)

func resetPrefetchJobsForTest(t *testing.T) {
	t.Helper()
	prefetchMu.Lock()
	old := prefetchJobs
	prefetchJobs = map[string]*prefetchJob{}
	prefetchMu.Unlock()
	t.Cleanup(func() {
		prefetchMu.Lock()
		prefetchJobs = old
		prefetchMu.Unlock()
	})
}

// Play on a card whose prefetch extraction is still running waits for that
// extraction and uses its cached URL instead of starting a second yt-dlp.
func TestWaitPrefetchedStreamJoinsRunningJob(t *testing.T) {
	resetPrefetchJobsForTest(t)
	source := "https://example.test/watch?v=prefetch-join"
	job := registerPrefetchJob(source, func() {})
	defer unregisterPrefetchJob(job)

	result := make(chan string, 1)
	go func() {
		url, _ := waitPrefetchedStream(context.Background(), " "+source+" ", 720)
		result <- url
	}()

	select {
	case url := <-result:
		t.Fatalf("waitPrefetchedStream returned %q before the prefetch job finished", url)
	case <-time.After(30 * time.Millisecond):
	}

	const direct = "https://cdn.example.test/progressive.mp4"
	rememberDirectStream(source, direct, 720)
	defer forgetDirectStream(source)
	close(job.done)

	select {
	case url := <-result:
		if url != direct {
			t.Fatalf("waitPrefetchedStream returned %q, want %q", url, direct)
		}
	case <-time.After(time.Second):
		t.Fatal("waitPrefetchedStream did not return after the prefetch job finished")
	}
}

// Pressing Play cancels the other cards' background extractions but keeps the
// one running for the card that was opened, so the play can join it.
func TestCancelPrefetchWorkExceptKeepsThePressedCard(t *testing.T) {
	resetPrefetchJobsForTest(t)
	const keptSource = "https://example.test/watch?v=prefetch-keep"
	const otherSource = "https://example.test/watch?v=prefetch-other"
	keptCtx, keptCancel := context.WithCancel(context.Background())
	defer keptCancel()
	otherCtx, otherCancel := context.WithCancel(context.Background())
	defer otherCancel()

	kept := registerPrefetchJob(keptSource, keptCancel)
	defer unregisterPrefetchJob(kept)
	other := registerPrefetchJob(otherSource, otherCancel)
	defer unregisterPrefetchJob(other)

	windowCtx, windowCancel := context.WithCancel(context.Background())
	defer windowCancel()
	windowID := registerPrefetchWindow(windowCancel)
	defer unregisterPrefetchWindow(windowID)

	cancelPrefetchWorkExcept(" " + keptSource + " ")

	select {
	case <-keptCtx.Done():
		t.Fatal("the pressed card's prefetch job was cancelled")
	default:
	}
	select {
	case <-otherCtx.Done():
	default:
		t.Fatal("another card's prefetch job was not cancelled")
	}
	select {
	case <-windowCtx.Done():
	default:
		t.Fatal("the prefetch window was not cancelled")
	}
}

func TestBeginVideoPrepareSourceKeepsTheCardsPrefetch(t *testing.T) {
	resetPrefetchJobsForTest(t)
	const source = "https://example.test/watch?v=prefetch-prepare"
	jobCtx, jobCancel := context.WithCancel(context.Background())
	defer jobCancel()
	job := registerPrefetchJob(source, jobCancel)
	defer unregisterPrefetchJob(job)

	seq, prepareCtx := beginVideoPrepareSource("title", source)
	if prepareCtx.Err() != nil {
		finishVideoPrepare(seq)
		t.Fatal("the new prepare context starts cancelled")
	}
	finishVideoPrepare(seq)

	select {
	case <-jobCtx.Done():
		t.Fatal("beginVideoPrepareSource cancelled the pressed card's prefetch job")
	default:
	}
}

// Two overlapping windows must not start two extractors for the same card.
func TestPrefetchWindowSkipsACardAlreadyBeingResolved(t *testing.T) {
	resetPrefetchJobsForTest(t)
	const runningSource = "https://example.test/watch?v=prefetch-running"
	const freshSource = "https://example.test/watch?v=prefetch-fresh"
	running := registerPrefetchJob(runningSource, func() {})
	defer unregisterPrefetchJob(running)

	prefetchMu.Lock()
	gen := prefetchGen
	prefetchMu.Unlock()

	var mu sync.Mutex
	resolved := map[string]int{}
	prefetchResolveWindowWith(gen, []string{runningSource, freshSource}, func(ctx context.Context, source string) bool {
		mu.Lock()
		resolved[source]++
		mu.Unlock()
		return ctx.Err() == nil
	})

	mu.Lock()
	defer mu.Unlock()
	if resolved[runningSource] != 0 {
		t.Fatalf("the already-running card was resolved %d more times", resolved[runningSource])
	}
	if resolved[freshSource] != 1 {
		t.Fatalf("fresh card resolved %d times, want 1", resolved[freshSource])
	}
}
