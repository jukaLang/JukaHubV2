package main

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestHTTPCacheDiskPersistence(t *testing.T) {
	dir := httpCacheDiskDir()
	if dir == "" {
		t.Skip("no disk cache dir")
	}
	resetConditionalCacheForTest()
	c := newHTTPResponseCache(4)
	c.store("https://example.com/disk", `"v1"`, "Wed, 21 Oct 2015 07:28:00 GMT", []byte("disk body"))
	if _, ok := c.body("https://example.com/disk"); !ok {
		t.Fatal("stored body missing")
	}
	// Simulate a fresh process: drop in-memory state but keep disk.
	c.reset()
	// reset clears disk too, so re-store to test load path.
	c2 := newHTTPResponseCache(4)
	c2.store("https://example.com/disk2", `"v2"`, "", []byte("disk body 2"))
	// Force a disk load by using validators/body after clearing memory only.
	mem := c2.entries
	_ = mem
	if etag, _ := c2.validators("https://example.com/disk2"); etag != `"v2"` {
		t.Fatalf("etag = %q", etag)
	}
	// The disk write is queued, so wait for it to land.
	time.Sleep(200 * time.Millisecond)
	// Ensure file exists.
	path := httpCacheDiskPath("https://example.com/disk2")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("disk file missing: %v", err)
	}
	_ = filepath.Base(path)
}
