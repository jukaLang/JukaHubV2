package main

import "testing"

// TestDownloadsRetryAllRow checks the one-press action row at the head of the
// failed group: it carries the FAILED count heading, sits before the failed
// rows without the heading repeating, appears once, and stays out when nothing
// failed.
func TestDownloadsRetryAllRow(t *testing.T) {
	items := []downloadItem{
		{ID: 1, Kind: downloadKindAudio, URL: "https://example.com/a", Status: downloadDone, Title: "Saved"},
		{ID: 2, Kind: downloadKindAudio, URL: "https://example.com/b", Status: downloadFailed, Title: "Broken A"},
		{ID: 3, Kind: downloadKindAudio, URL: "https://example.com/c", Status: downloadFailed, Title: "Broken B"},
		{ID: 4, Kind: downloadKindAudio, URL: "https://example.com/d", Status: downloadQueued, Title: "Waiting"},
	}
	rows := downloadRowsForItems(downloadTabAll, items)
	idx, count := -1, 0
	for i, r := range rows {
		if r.retryAll {
			count++
			if idx < 0 {
				idx = i
			}
		}
	}
	if count != 1 || idx < 0 {
		t.Fatalf("retry-all rows = %d, want one", count)
	}
	if rows[idx].section != "Failed · 2" {
		t.Fatalf("retry-all section = %q, want the failed heading", rows[idx].section)
	}
	if idx+2 >= len(rows) {
		t.Fatalf("failed rows are missing after the action row: %+v", rows)
	}
	if rows[idx+1].retryAll || rows[idx+1].item.Title != "Broken A" || rows[idx+1].section != "" {
		t.Fatalf("row after retry-all = %+v, want Broken A with no repeated heading", rows[idx+1])
	}
	if rows[idx+2].item.Title != "Broken B" {
		t.Fatalf("second failed row = %+v, want Broken B", rows[idx+2])
	}
	// Nothing failed: no action row.
	for _, r := range downloadRowsForItems(downloadTabAll, items[:1]) {
		if r.retryAll {
			t.Fatalf("retry-all row shown with no failures: %+v", r)
		}
	}
}

// TestDownloadRetryAllFailedRetriesEveryRow checks that one call requeues every
// failed row cleanly and leaves done and waiting rows alone.
func TestDownloadRetryAllFailedRetriesEveryRow(t *testing.T) {
	downloadsTestReset(t)
	browserDownloadsTestReset(t)
	downloadSetPaused(true) // keep the workers off: this test reads the queue only
	downloads.mu.Lock()
	downloads.nextID = 5
	downloads.items = []*downloadItem{
		{ID: 1, URL: "https://example.com/a", Kind: downloadKindAudio, Status: downloadFailed, Err: "no data for 60 s", Done: 10, Total: 20},
		{ID: 2, URL: "https://example.com/b", Kind: downloadKindAudio, Status: downloadFailed, Err: "timeout"},
		{ID: 3, URL: "https://example.com/c", Kind: downloadKindAudio, Status: downloadDone, Path: "/card/downloads/Saved.m4a"},
		{ID: 4, URL: "https://example.com/d", Kind: downloadKindAudio, Status: downloadQueued, Priority: true},
	}
	downloads.mu.Unlock()

	if got := downloadRetryAllFailed(); got != 2 {
		t.Fatalf("downloadRetryAllFailed = %d, want 2", got)
	}
	for _, id := range []int64{1, 2} {
		it := mustDownloadRow(t, id)
		if it.Status != downloadQueued || it.Err != "" || it.Done != 0 || it.Total != 0 {
			t.Fatalf("row %d = %+v, want a clean queued row", id, it)
		}
	}
	if it := mustDownloadRow(t, 3); it.Status != downloadDone {
		t.Fatalf("saved row = %+v, want it left alone", it)
	}
	if it := mustDownloadRow(t, 4); it.Status != downloadQueued || !it.Priority {
		t.Fatalf("waiting row = %+v, want it left queued with its priority", it)
	}
	// Nothing left to retry.
	if got := downloadRetryAllFailed(); got != 0 {
		t.Fatalf("second downloadRetryAllFailed = %d, want 0", got)
	}
}
