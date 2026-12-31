package main

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"
)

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
