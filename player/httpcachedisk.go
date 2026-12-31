package main

import (
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

var httpCacheDiskDirOverride string

// httpCacheDiskMaxFiles bounds the on-disk cache. The in-memory cache evicts by
// bytes and entries, but the disk copy is only dropped on an explicit drop or
// reset, so without a cap a long session leaves one file per URL forever.
const httpCacheDiskMaxFiles = 256

// httpCacheDiskPruneEvery throttles the directory scan. Pruning walked every
// file in the folder (a stat per entry) on every cached response, which cost
// milliseconds once the cache held a few hundred files. Checking once a minute
// keeps the cap without making every write pay for the whole directory.
const httpCacheDiskPruneEvery = time.Minute

var httpCacheDiskPruneAt atomic.Int64

// httpCacheDiskMagic marks the compact binary file format: the 4-byte magic,
// the ETag and Last-Modified lengths (4 bytes each), the two headers, then the
// raw body. Older files are JSON with the body base64-encoded; they still load.
const (
	httpCacheDiskMagic     = "JHD1"
	httpCacheDiskHeadLen   = 12
	httpCacheDiskMaxHeader = 64 << 10
)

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

func encodeHTTPCacheDiskEntry(entry httpCacheDiskEntry) []byte {
	buf := make([]byte, httpCacheDiskHeadLen+len(entry.ETag)+len(entry.LastModified)+len(entry.Body))
	copy(buf, httpCacheDiskMagic)
	binary.BigEndian.PutUint32(buf[4:8], uint32(len(entry.ETag)))
	binary.BigEndian.PutUint32(buf[8:12], uint32(len(entry.LastModified)))
	off := httpCacheDiskHeadLen
	off += copy(buf[off:], entry.ETag)
	off += copy(buf[off:], entry.LastModified)
	copy(buf[off:], entry.Body)
	return buf
}

func decodeHTTPCacheDiskEntry(data []byte) (httpCacheDiskEntry, bool) {
	if len(data) >= httpCacheDiskHeadLen && string(data[:4]) == httpCacheDiskMagic {
		etagLen := int(binary.BigEndian.Uint32(data[4:8]))
		modLen := int(binary.BigEndian.Uint32(data[8:12]))
		rest := len(data) - httpCacheDiskHeadLen
		if etagLen > httpCacheDiskMaxHeader || modLen > httpCacheDiskMaxHeader || etagLen+modLen > rest {
			return httpCacheDiskEntry{}, false
		}
		off := httpCacheDiskHeadLen
		etag := string(data[off : off+etagLen])
		off += etagLen
		lastModified := string(data[off : off+modLen])
		off += modLen
		body := data[off:]
		if len(body) == 0 {
			return httpCacheDiskEntry{}, false
		}
		return httpCacheDiskEntry{ETag: etag, LastModified: lastModified, Body: body}, true
	}
	var d httpCacheDiskEntry
	if err := json.Unmarshal(data, &d); err != nil || len(d.Body) == 0 {
		return httpCacheDiskEntry{}, false
	}
	return d, true
}

func httpCacheDiskStore(url string, entry httpCacheEntry) {
	path := httpCacheDiskPath(url)
	if path == "" {
		return
	}
	dir := filepath.Dir(path)
	if err := ensureStoreDir(dir); err != nil {
		return
	}
	httpCacheDiskPruneThrottled(dir)
	data := encodeHTTPCacheDiskEntry(httpCacheDiskEntry{
		ETag:         entry.etag,
		LastModified: entry.lastModified,
		Body:         entry.body,
	})
	if err := os.WriteFile(path, data, 0o644); err != nil && os.IsNotExist(err) {
		storeDirCache.Delete(dir)
		if ensureStoreDir(dir) == nil {
			_ = os.WriteFile(path, data, 0o644)
		}
	}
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
	d, ok := decodeHTTPCacheDiskEntry(data)
	if !ok {
		return httpCacheEntry{}, false
	}
	return httpCacheEntry{etag: d.ETag, lastModified: d.LastModified, body: d.Body}, true
}

func httpCacheDiskPruneThrottled(dir string) {
	now := time.Now().UnixNano()
	last := httpCacheDiskPruneAt.Load()
	if last != 0 && now-last < int64(httpCacheDiskPruneEvery) {
		return
	}
	if !httpCacheDiskPruneAt.CompareAndSwap(last, now) {
		return
	}
	httpCacheDiskPrune(dir)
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
	httpCacheDiskPruneAt.Store(0)
}
