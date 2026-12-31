package main

// The core and emulator archives are fetched over several Range requests at
// once (segmentedDownload). These pin what that transfer must do when a server
// does not play along: no archive may be written from bytes that are not the
// bytes at their offset, and a transfer that fails must end in the one stream
// the download used before it was split rather than in a failed update.

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

// downloadTestPayload is big enough for eight segments (the splitter uses one
// connection per MiB).
func downloadTestPayload() []byte {
	payload := make([]byte, 9<<20)
	for i := range payload {
		payload[i] = byte(i*7 + i/251)
	}
	return payload
}

// rangedServer serves payload the way the buildbot does: HEAD with a length and
// Accept-Ranges, GET with 206 for a Range and 200 for the whole file. It counts
// the partial responses so a test can tell the transfer really was split.
func rangedServer(payload []byte, partials *atomic.Int64) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Range") != "" {
			partials.Add(1)
		}
		http.ServeContent(w, r, "archive.zip", time.Unix(1764550800, 0).UTC(), bytes.NewReader(payload))
	}))
}

func openTestDownload(t *testing.T) (*os.File, int64) {
	t.Helper()
	f, err := os.CreateTemp(t.TempDir(), "archive-*.zip")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f, 64 << 20
}

func TestSegmentedDownloadFetchesAFullArchiveOverRanges(t *testing.T) {
	payload := downloadTestPayload()
	var partials atomic.Int64
	srv := rangedServer(payload, &partials)
	defer srv.Close()

	dst, maxBytes := openTestDownload(t)
	n, err := segmentedDownload(context.Background(), srv.Client(), srv.URL+"/archive.zip", maxBytes, dst)
	if err != nil {
		t.Fatalf("segmentedDownload: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("downloaded %d bytes, want %d", n, len(payload))
	}
	if partials.Load() < 2 {
		t.Fatalf("only %d Range requests were answered: the archive was not split", partials.Load())
	}
	got, err := os.ReadFile(dst.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatalf("the downloaded archive differs from the file the server holds (%d vs %d bytes)", len(got), len(payload))
	}
}

// TestSegmentedDownloadFallsBackWhenTheServerIgnoresRange is the CDN/proxy
// case: HEAD promises Accept-Ranges and a length, every GET answers 200 with the
// whole file. Taking those bodies at the segment offsets wrote the archive eight
// times at eight offsets, and the checksum then failed — which read as "the
// update is broken".
func TestSegmentedDownloadFallsBackWhenTheServerIgnoresRange(t *testing.T) {
	payload := downloadTestPayload()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Accept-Ranges", "bytes")
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusOK)
			return
		}
		// The Range header is ignored on purpose.
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dst, maxBytes := openTestDownload(t)
	n, err := segmentedDownload(context.Background(), srv.Client(), srv.URL+"/archive.zip", maxBytes, dst)
	if err != nil {
		t.Fatalf("segmentedDownload: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("downloaded %d bytes, want %d", n, len(payload))
	}
	got, err := os.ReadFile(dst.Name())
	if err != nil {
		t.Fatal(err)
	}
	if int64(len(got)) != int64(len(payload)) {
		t.Fatalf("the file on the card is %d bytes, want %d", len(got), len(payload))
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("the archive written from Range-ignoring responses is not the file the server holds")
	}
}

// TestSegmentedDownloadRetriesInOneStreamWhenARangeIsTruncated covers a link
// that drops one of the eight connections: the parallel attempt fails, and the
// archive must still arrive (the single stream re-reads it from the top).
func TestSegmentedDownloadRetriesInOneStreamWhenARangeIsTruncated(t *testing.T) {
	payload := downloadTestPayload()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.Header().Set("Accept-Ranges", "bytes")
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
			w.WriteHeader(http.StatusOK)
			return
		}
		w.Header().Set("Content-Type", "application/zip")
		if r.Header.Get("Range") != "" {
			// A 206 whose body stops halfway, with a length that disagrees with
			// the range: what a proxy cutting a connection leaves behind.
			w.Header().Set("Content-Length", strconv.Itoa(len(payload)/16))
			w.WriteHeader(http.StatusPartialContent)
			_, _ = w.Write(payload[:len(payload)/16])
			return
		}
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dst, maxBytes := openTestDownload(t)
	n, err := segmentedDownload(context.Background(), srv.Client(), srv.URL+"/archive.zip", maxBytes, dst)
	if err != nil {
		t.Fatalf("segmentedDownload: %v", err)
	}
	if n != int64(len(payload)) {
		t.Fatalf("downloaded %d bytes, want %d", n, len(payload))
	}
	got, err := os.ReadFile(dst.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, payload) {
		t.Fatal("the archive fetched after the failed parallel attempt is not the file the server holds")
	}
}

// TestSingleDownloadRejectsAShortBody pins that a stream ending before the
// length the server stated is an error, not a short archive handed to the unzip.
func TestSingleDownloadRejectsAShortBody(t *testing.T) {
	payload := []byte("the first half of an archive")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", strconv.Itoa(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload)
	}))
	defer srv.Close()

	dst, maxBytes := openTestDownload(t)
	_, err := singleDownload(context.Background(), srv.Client(), srv.URL+"/archive.zip", maxBytes, int64(len(payload))+1024, dst)
	if !errors.Is(err, errShortDownload) {
		t.Fatalf("a short download was accepted: %v", err)
	}
}

func TestProbeDownloadSizeFallsBackWhenHeadIsRefused(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Length", "4")
		_, _ = w.Write([]byte("data"))
	}))
	defer srv.Close()

	if total, ranged := probeDownloadSize(context.Background(), srv.Client(), srv.URL+"/archive.zip"); ranged || total != 0 {
		t.Fatalf("a refused HEAD read as %d bytes with Range support", total)
	}
	// The download still works: one stream, no length to verify against.
	dst, maxBytes := openTestDownload(t)
	n, err := segmentedDownload(context.Background(), srv.Client(), srv.URL+"/archive.zip", maxBytes, dst)
	if err != nil {
		t.Fatalf("segmentedDownload: %v", err)
	}
	if n != 4 {
		t.Fatalf("downloaded %d bytes, want 4", n)
	}
	got, err := os.ReadFile(dst.Name())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "data" {
		t.Fatalf("downloaded %q, want %q", got, "data")
	}
}
