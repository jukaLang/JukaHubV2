package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

var httpCacheDiskDirOverride string

// httpCacheDiskMaxFiles bounds the on-disk cache. The in-memory cache evicts by
// bytes and entries, but the disk copy is only dropped on an explicit drop or
// reset, so without a cap a long session leaves one file per URL forever.
const httpCacheDiskMaxFiles = 256

func httpCacheDiskDir() string {
	if dir := strings.TrimSpace(httpCacheDiskDirOverride); dir != "" {
		return dir
	}
	base, err := os.UserCacheDir()
	if err != nil {
		return ""
	}
	return filepath.Join(base, "JukaHub", "httpcache")
}

type httpCacheDiskEntry struct {
	ETag         string `json:"etag"`
	LastModified string `json:"lastModified"`
	Body         []byte `json:"body"`
}

func httpCacheDiskPath(url string) string {
	dir := httpCacheDiskDir()
	if dir == "" {
		return ""
	}
	sum := sha256.Sum256([]byte(url))
	return filepath.Join(dir, hex.EncodeToString(sum[:])+".json")
}

func httpCacheDiskStore(url string, entry httpCacheEntry) {
	path := httpCacheDiskPath(url)
	if path == "" {
		return
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return
	}
	httpCacheDiskPrune(filepath.Dir(path))
	data, err := json.Marshal(httpCacheDiskEntry{
		ETag:         entry.etag,
		LastModified: entry.lastModified,
		Body:         entry.body,
	})
	if err != nil {
		return
	}
	_ = os.WriteFile(path, data, 0o644)
}

func httpCacheDiskLoad(url string) (httpCacheEntry, bool) {
	path := httpCacheDiskPath(url)
	if path == "" {
		return httpCacheEntry{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return httpCacheEntry{}, false
	}
	var d httpCacheDiskEntry
	if err := json.Unmarshal(data, &d); err != nil {
		return httpCacheEntry{}, false
	}
	if len(d.Body) == 0 {
		return httpCacheEntry{}, false
	}
	return httpCacheEntry{etag: d.ETag, lastModified: d.LastModified, body: d.Body}, true
}

func httpCacheDiskPrune(dir string) {
	entries, err := os.ReadDir(dir)
	if err != nil || len(entries) < httpCacheDiskMaxFiles {
		return
	}
	type fileInfo struct {
		name    string
		modTime int64
	}
	infos := make([]fileInfo, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		fi, err := e.Info()
		if err != nil {
			continue
		}
		infos = append(infos, fileInfo{name: e.Name(), modTime: fi.ModTime().UnixNano()})
	}
	if len(infos) < httpCacheDiskMaxFiles {
		return
	}
	sort.Slice(infos, func(i, j int) bool { return infos[i].modTime < infos[j].modTime })
	// Remove the oldest until under the cap.
	toRemove := len(infos) - httpCacheDiskMaxFiles + 1
	for i := 0; i < toRemove && i < len(infos); i++ {
		_ = os.Remove(filepath.Join(dir, infos[i].name))
	}
}

func httpCacheDiskDrop(url string) {
	path := httpCacheDiskPath(url)
	if path == "" {
		return
	}
	_ = os.Remove(path)
}

func httpCacheDiskReset() {
	dir := httpCacheDiskDir()
	if dir == "" {
		return
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, e := range entries {
		_ = os.Remove(filepath.Join(dir, e.Name()))
	}
}
