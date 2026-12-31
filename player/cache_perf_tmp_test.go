package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	bolt "go.etcd.io/bbolt"
)

func TestCacheBinaryAndLegacyTmp(t *testing.T) {
	db, err := cacheOpen(filepath.Join(t.TempDir(), "c.cache"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := cacheSet(db, "bin", []byte("hello"), time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, err := cacheGet(db, "bin"); err != nil || string(got) != "hello" {
		t.Fatalf("get bin = %q, %v", got, err)
	}
	if got, ok := cacheGetStale(db, "bin"); !ok || string(got) != "hello" {
		t.Fatalf("stale bin = %q, %v", got, ok)
	}
	if err := cacheSet(db, "short", []byte("x"), -time.Hour); err != nil {
		t.Fatal(err)
	}
	if got, err := cacheGet(db, "short"); err != nil || got != nil {
		t.Fatalf("expired get = %q, %v", got, err)
	}
	if got, ok := cacheGetStale(db, "short"); !ok || string(got) != "x" {
		t.Fatalf("expired stale = %q, %v", got, ok)
	}
	legacy, _ := json.Marshal(cacheEntry{Value: []byte("legacy body"), ExpiresAt: time.Now().Add(time.Hour).Unix()})
	if err := db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists([]byte(cacheBucket))
		if err != nil {
			return err
		}
		return b.Put([]byte("old"), legacy)
	}); err != nil {
		t.Fatal(err)
	}
	if got, err := cacheGet(db, "old"); err != nil || string(got) != "legacy body" {
		t.Fatalf("legacy get = %q, %v", got, err)
	}
	if exp, ok := cacheEntryExpiry(legacy); !ok || exp <= time.Now().Unix() {
		t.Fatalf("legacy expiry = %d, %v", exp, ok)
	}
	// Corrupt file heals on open.
	path := filepath.Join(t.TempDir(), "bad.cache")
	if err := os.WriteFile(path, []byte("not a bolt database"), 0o600); err != nil {
		t.Fatal(err)
	}
	if db2, err := cacheOpen(path); err != nil {
		t.Fatalf("corrupt cache did not heal: %v", err)
	} else {
		_ = db2.Close()
	}
}

func TestHTTPCacheDiskBinaryAndLegacyTmp(t *testing.T) {
	dir := t.TempDir()
	old := httpCacheDiskDirOverride
	httpCacheDiskDirOverride = dir
	defer func() { httpCacheDiskDirOverride = old }()
	httpCacheDiskStore("https://example.com/bin", httpCacheEntry{etag: `"e1"`, lastModified: "lm", body: []byte("body bytes")})
	got, ok := httpCacheDiskLoad("https://example.com/bin")
	if !ok || got.etag != `"e1"` || got.lastModified != "lm" || string(got.body) != "body bytes" {
		t.Fatalf("binary disk load = %+v, %v", got, ok)
	}
	legacyPath := httpCacheDiskPath("https://example.com/old")
	legacy, _ := json.Marshal(httpCacheDiskEntry{ETag: `"e0"`, Body: []byte("old body")})
	if err := os.WriteFile(legacyPath, legacy, 0o644); err != nil {
		t.Fatal(err)
	}
	got, ok = httpCacheDiskLoad("https://example.com/old")
	if !ok || got.etag != `"e0"` || string(got.body) != "old body" {
		t.Fatalf("legacy disk load = %+v, %v", got, ok)
	}
}

func benchPayload(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

func BenchmarkCacheGetLarge(b *testing.B) {
	db, err := cacheOpen(filepath.Join(b.TempDir(), "bench.cache"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	body := benchPayload(32 << 10)
	if err := cacheSet(db, "thumb:bench", body, time.Hour); err != nil {
		b.Fatal(err)
	}
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, err := cacheGet(db, "thumb:bench")
		if err != nil || len(got) != len(body) {
			b.Fatalf("get: %v len=%d", err, len(got))
		}
	}
}

func BenchmarkCacheSetLarge(b *testing.B) {
	db, err := cacheOpen(filepath.Join(b.TempDir(), "bench.cache"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	body := benchPayload(32 << 10)
	b.SetBytes(int64(len(body)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := cacheSet(db, "thumb:bench", body, time.Hour); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkCacheSetSmall(b *testing.B) {
	db, err := cacheOpen(filepath.Join(b.TempDir(), "bench.cache"))
	if err != nil {
		b.Fatal(err)
	}
	defer db.Close()
	body := []byte(`{"version":"1.2.3","items":["a","b","c"]}`)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := cacheSet(db, "feed:bench", body, time.Hour); err != nil {
			b.Fatal(err)
		}
	}
}

func BenchmarkHTTPCacheDiskStoreFullDir(b *testing.B) {
	dir := b.TempDir()
	old := httpCacheDiskDirOverride
	httpCacheDiskDirOverride = dir
	defer func() { httpCacheDiskDirOverride = old }()
	for i := 0; i < httpCacheDiskMaxFiles; i++ {
		name := filepath.Join(dir, fmt.Sprintf("old-%03d.json", i))
		if err := os.WriteFile(name, []byte(`{}`), 0o644); err != nil {
			b.Fatal(err)
		}
	}
	entry := httpCacheEntry{etag: `"v1"`, body: benchPayload(64 << 10)}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		httpCacheDiskStore(fmt.Sprintf("https://example.com/feed/%d", i), entry)
	}
}

func BenchmarkHTTPCacheDiskLoad(b *testing.B) {
	dir := b.TempDir()
	old := httpCacheDiskDirOverride
	httpCacheDiskDirOverride = dir
	defer func() { httpCacheDiskDirOverride = old }()
	entry := httpCacheEntry{etag: `"v1"`, body: benchPayload(64 << 10)}
	httpCacheDiskStore("https://example.com/feed", entry)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		got, ok := httpCacheDiskLoad("https://example.com/feed")
		if !ok || len(got.body) != len(entry.body) {
			b.Fatal("load failed")
		}
	}
}
