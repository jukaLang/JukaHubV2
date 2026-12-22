package main

import (
	"container/list"
	"context"
	"errors"
	"fmt"
	"io"
	"math/rand"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Thumbnail byte store — disk-backed, bounded memory, retry-on-failure
// ──────────────────────────────────────────────────────────────────────

// thumbnailTTL is how long downloaded thumbnails stay valid on disk.
// YouTube thumbnails are stable for months, so a 7-day TTL saves a huge
// amount of re-downloading on TSP's slow WiFi without going stale.
const thumbnailTTL = 7 * 24 * time.Hour

// thumbnailDiskPrefix separates disk-cache keys from other cache users.
const thumbnailDiskPrefix = "thumb:"

// thumbnailMemMaxEntries caps the in-memory thumbnail byte cache so a long
// browsing session on a 1GB device can't grow it without bound.
const thumbnailMemMaxEntries = 512

// fetchThumbnailBytes returns the raw bytes for a thumbnail URL, checking
// (in order): the in-memory cache, the bbolt disk cache, then the network.
// Successful downloads are stored in both caches. Safe for concurrent use.
func fetchThumbnailBytes(url string) ([]byte, error) {
	return fetchThumbnailBytesCtx(context.Background(), url)
}

// fetchThumbnailBytesCtx is fetchThumbnailBytes whose download ends when ctx
// is cancelled. The prefetch worker passes the active screen's context
// (scenetasks.go), so leaving the list that wanted the pictures closes their
// requests; a picture the next screen wants is asked for again by its render
// path.
func fetchThumbnailBytesCtx(ctx context.Context, url string) ([]byte, error) {
	if url == "" {
		return nil, io.EOF
	}
	// Strip query params and normalize webp→jpg like the texture loader.
	url = normalizeThumbnailURL(url)

	// 1. In-memory cache (fastest path).
	if data := thumbnailDataGet(url); data != nil {
		return data, nil
	}

	// 2. Disk cache (survives restarts). The shared handle avoids a per-image
	// open/mmap, which cost more than the download on a local network.
	if db, err := openSharedCache("jukahub.cache"); err == nil {
		if data, cErr := cacheGet(db, thumbnailDiskPrefix+url); cErr == nil && len(data) > 0 {
			thumbnailDataSet(url, data)
			return data, nil
		}
	}

	// 3. Network with retry + backoff.
	data, err := httpGetWithRetry(ctx, url, 3, 2*time.Second)
	if err != nil {
		return nil, err
	}

	// Persist to both caches. The disk half is skipped on a nearly full card:
	// the picture is still shown, and the next request fetches it again
	// (cardspace.go).
	thumbnailDataSet(url, data)
	if db, err := openSharedCache("jukahub.cache"); err == nil && !cardWritersStopped() {
		_ = cacheSet(db, thumbnailDiskPrefix+url, data, thumbnailTTL)
	}
	return data, nil
}

// normalizeThumbnailURL strips query strings and rewrites .webp to .jpg,
// mirroring the logic in loadThumbnailFromURLs so cache keys are stable.
func normalizeThumbnailURL(raw string) string {
	url := raw
	if i := strings.Index(url, "?"); i >= 0 {
		url = url[:i]
	}
	lower := strings.ToLower(url)
	if !strings.HasSuffix(lower, ".jpg") && !strings.HasSuffix(lower, ".jpeg") &&
		!strings.HasSuffix(lower, ".png") && !strings.HasSuffix(lower, ".bmp") {
		url = strings.TrimSuffix(url, ".webp") + ".jpg"
	}
	return url
}

// httpGetWithRetry performs an HTTP GET with exponential backoff + jitter on
// transient failures (connection errors, 5xx, 429). Non-transient responses
// (4xx) fail immediately. A cancelled ctx closes the request and ends the
// back-off at once, with ctx's error.
func httpGetWithRetry(ctx context.Context, url string, maxAttempts int, baseDelay time.Duration) ([]byte, error) {
	var lastErr error
	for attempt := 1; attempt <= maxAttempts; attempt++ {
		if cerr := ctx.Err(); cerr != nil {
			return nil, cerr
		}
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return nil, err
		}
		resp, err := httpClientLong.Do(req)
		if err == nil {
			if resp.StatusCode >= 200 && resp.StatusCode < 300 {
				data, rErr := io.ReadAll(io.LimitReader(resp.Body, 8<<20)) // 8MB cap
				resp.Body.Close()
				if rErr != nil {
					lastErr = rErr
				} else {
					return data, nil
				}
			} else if resp.StatusCode >= 400 && resp.StatusCode < 500 {
				// Client error — retrying won't help.
				resp.Body.Close()
				return nil, &httpError{Code: resp.StatusCode, URL: url}
			} else {
				lastErr = &httpError{Code: resp.StatusCode, URL: url}
				resp.Body.Close()
			}
		} else {
			lastErr = err
		}
		if attempt < maxAttempts {
			// Exponential backoff with full jitter: delay ∈ [0, base*2^attempt).
			cap := baseDelay * time.Duration(1<<uint(attempt-1))
			delay := time.Duration(rand.Int63n(int64(cap)))
			wait := time.NewTimer(delay)
			select {
			case <-ctx.Done():
				wait.Stop()
				return nil, ctx.Err()
			case <-wait.C:
			}
		}
	}
	return nil, lastErr
}

// httpError is a typed error for HTTP non-2xx responses.
type httpError struct {
	Code int
	URL  string
	Body []byte // response body if available (may contain error details)
}

func (e *httpError) Error() string {
	status := http.StatusText(e.Code)
	if len(e.Body) > 0 {
		// Include a snippet of the response body for debugging
		snippet := string(e.Body)
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		return fmt.Sprintf("HTTP %d %s: %s", e.Code, status, snippet)
	}
	return fmt.Sprintf("HTTP %d %s", e.Code, status)
}

// Unwrap returns the underlying error if any.
func (e *httpError) Unwrap() error {
	return nil
}

// ──────────────────────────────────────────────────────────────────────
// Bounded in-memory thumbnail byte cache
// ──────────────────────────────────────────────────────────────────────

// thumbnailDataGet returns cached bytes for a URL (nil if absent).
func thumbnailDataGet(url string) []byte {
	thumbnailCacheMutex.Lock()
	defer thumbnailCacheMutex.Unlock()
	data, _ := thumbnailDataCache.get(url)
	return data
}

// thumbnailDataSet stores bytes in the memory cache. The store evicts the
// oldest entries until both the entry cap and the byte budget hold, so a batch
// of large payloads cannot sit under a count that only ever counted them.
func thumbnailDataSet(url string, data []byte) {
	thumbnailCacheMutex.Lock()
	defer thumbnailCacheMutex.Unlock()
	thumbnailDataCache.put(url, data)
}

// clearThumbnailDataCache drops every downloaded payload (memory pressure and
// shutdown). The renderer re-fetches what it needs; the disk cache still holds
// the pixels it already decoded once.
func clearThumbnailDataCache() {
	thumbnailCacheMutex.Lock()
	defer thumbnailCacheMutex.Unlock()
	thumbnailDataCache.clear()
}

// clearThumbnailDataKeys drops payloads a scene used without emptying the
// shared thumbnail cache for every other screen.
func clearThumbnailDataKeys(keys map[string]struct{}) {
	thumbnailCacheMutex.Lock()
	defer thumbnailCacheMutex.Unlock()
	for key := range keys {
		thumbnailDataCache.drop(key)
	}
}

// PrefetchThumbnail enqueues a URL for background download so the disk cache
// warms up before the user scrolls to it. Non-blocking; drops when full.
func PrefetchThumbnail(url string) {
	if url == "" || cardWritersStopped() {
		// A nearly full card takes no background pictures; the render path
		// still fetches one it needs (cardspace.go).
		return
	}
	url = normalizeThumbnailURL(url)
	// Already have it? Skip enqueueing.
	if thumbnailDataGet(url) != nil {
		return
	}
	// A URL that just failed is not asked for again for a minute: the render
	// path re-enqueues every visible row each frame.
	if at, ok := thumbnailFailedAt.Load(url); ok {
		if t, _ := at.(time.Time); time.Since(t) < thumbnailRetryAfter {
			return
		}
	}
	select {
	case thumbnailDownloadCh <- url:
	default:
		// Channel full — skip; the render path will fetch on demand.
	}
}

// thumbnailInFlight dedupes concurrent prefetches of the same URL, which is
// common when a grid re-enqueues its visible rows every frame.
var thumbnailInFlight sync.Map

// thumbnailFailedAt remembers when a prefetch of a URL last failed (url ->
// time.Time), so a dead link is retried once a minute, not every frame.
var thumbnailFailedAt sync.Map

const thumbnailRetryAfter = time.Minute

// thumbnailWorkerCount picks prefetch concurrency. A single worker serialized
// every thumbnail behind the slowest request, so a grid of YouTube results
// filled one image per round trip. Two workers overlap the Wi-Fi latency
// without competing for the handheld's 1GB of RAM; desktop gets three.
func thumbnailWorkerCount() int {
	if IsTrimuiDevice() || P().IsHandheld() {
		return 2
	}
	return 3
}

// thumbnailPrefetchWorker is one of the background goroutines that drains
// thumbnailDownloadCh, downloading to memory + disk caches without blocking
// the render loop.
// ──────────────────────────────────────────────────────────────────────
// Bounded thumbnail texture cache
// ──────────────────────────────────────────────────────────────────────

// The thumbnail texture ceilings. The old cache was an unbounded map: a long
// YouTube session kept every image ever scrolled past, and on a 1 GB device that
// is what pushed the renderer into evicting and re-uploading textures
// mid-transition. 64 MB holds roughly 250 320×180 thumbnails, far more than a
// screenful, while leaving RAM for video; desktops get a larger budget.
const (
	thumbnailTextureHandheldBudget = int64(64 << 20)
	thumbnailTextureDesktopBudget  = int64(192 << 20)
	// Tiny images can use little accounted pixel memory while each still owns
	// a GPU object and a map/list entry. Bound those costs as well as bytes.
	thumbnailTextureHandheldEntries = 512
	thumbnailTextureDesktopEntries  = 1024
)

func thumbnailTextureBudgetBytes() int64 {
	if IsTrimuiDevice() || P().IsHandheld() {
		return thumbnailTextureHandheldBudget
	}
	return thumbnailTextureDesktopBudget
}

// thumbnailTextureEntry is one cached texture with its approximate footprint.
type thumbnailTextureEntry struct {
	texture *sdl.Texture
	bytes   int64
	w, h    int32 // measured once at decode; a render frame must not call Query
	elem    *list.Element
}

// thumbnailTextureCache is an LRU cache of decoded thumbnail textures. Lookups
// are O(1); eviction happens on insert, never while a texture is being drawn.
type thumbnailTextureCache struct {
	mu         sync.Mutex
	entries    map[string]*thumbnailTextureEntry
	lru        *list.List // front = most recently used; values are keys
	bytes      int64
	maxBytes   int64
	maxEntries int
	destroy    func(*sdl.Texture) // injectable for tests
}

func newThumbnailTextureCache(maxBytes int64) *thumbnailTextureCache {
	if maxBytes <= 0 {
		maxBytes = 64 << 20
	}
	return &thumbnailTextureCache{
		entries:    make(map[string]*thumbnailTextureEntry),
		lru:        list.New(),
		maxBytes:   maxBytes,
		maxEntries: thumbnailTextureDesktopEntries,
		destroy: func(t *sdl.Texture) {
			if t != nil {
				t.Destroy()
			}
		},
	}
}

var (
	thumbnailTexturesOnce sync.Once
	thumbnailTextures     *thumbnailTextureCache
)

// getThumbnailTextures returns the process-wide thumbnail texture cache,
// created on first use so the device-specific budget is evaluated after the
// environment (TrimUI detection) is available.
func getThumbnailTextures() *thumbnailTextureCache {
	thumbnailTexturesOnce.Do(func() {
		thumbnailTextures = newThumbnailTextureCache(thumbnailTextureBudgetBytes())
		if IsTrimuiDevice() || P().IsHandheld() {
			thumbnailTextures.maxEntries = thumbnailTextureHandheldEntries
		}
	})
	return thumbnailTextures
}

// Get returns a cached texture and marks it most recently used.
func (c *thumbnailTextureCache) Get(key string) *sdl.Texture {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil
	}
	c.lru.MoveToFront(entry.elem)
	return entry.texture
}

// GetSize returns a cached texture with the dimensions measured at decode time.
// Callers that crop a picture need both; asking SDL again per visible card per
// frame was a cgo call for a number the cache already had.
func (c *thumbnailTextureCache) GetSize(key string) (*sdl.Texture, int32, int32) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[key]
	if !ok {
		return nil, 0, 0
	}
	c.lru.MoveToFront(entry.elem)
	return entry.texture, entry.w, entry.h
}

// Has reports whether key has a texture, without marking it used: a look-ahead
// that only asks must not keep a picture off screen warmer than the ones in
// view.
func (c *thumbnailTextureCache) Has(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.entries[key]
	return ok
}

// Put stores a texture, evicting least-recently-used entries over the budget.
// w/h are the texture dimensions; they determine the accounted footprint.
func (c *thumbnailTextureCache) Put(key string, texture *sdl.Texture, w, h int32) {
	bytes := int64(w) * int64(h) * 4
	if bytes <= 0 {
		// Query can fail on an unusual driver format. Account a conservative
		// floor so such entries still age out of the budget instead of
		// accumulating for free.
		bytes = 64 * 64 * 4
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if old, ok := c.entries[key]; ok {
		c.bytes -= old.bytes
		c.lru.Remove(old.elem)
		c.destroy(old.texture)
		delete(c.entries, key)
	}
	entry := &thumbnailTextureEntry{texture: texture, bytes: bytes, w: w, h: h}
	entry.elem = c.lru.PushFront(key)
	c.entries[key] = entry
	c.bytes += bytes
	// Keep at least the newest entry even if a single texture exceeds the
	// budget; destroying it would return a dangling pointer to the caller.
	for (c.bytes > c.maxBytes || len(c.entries) > c.maxEntries) && c.lru.Len() > 1 {
		back := c.lru.Back()
		if back == nil {
			break
		}
		key := back.Value.(string)
		if evicted, ok := c.entries[key]; ok {
			c.bytes -= evicted.bytes
			c.destroy(evicted.texture)
			delete(c.entries, key)
		}
		c.lru.Remove(back)
	}
}

// Clear destroys every cached texture. Runs on the render thread / shutdown.
func (c *thumbnailTextureCache) Clear() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, entry := range c.entries {
		c.destroy(entry.texture)
		delete(c.entries, key)
	}
	c.lru.Init()
	c.bytes = 0
}

// ClearPrefix releases one client's textures without evicting media and file
// thumbnails that another scene may still be using.
func (c *thumbnailTextureCache) ClearPrefix(prefix string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, entry := range c.entries {
		if !strings.HasPrefix(key, prefix) {
			continue
		}
		c.destroy(entry.texture)
		c.lru.Remove(entry.elem)
		c.bytes -= entry.bytes
		delete(c.entries, key)
	}
}

// ClearKeys releases decoded textures a closed scene used. All callers run on
// the render thread, after that scene's last draw.
func (c *thumbnailTextureCache) ClearKeys(keys map[string]struct{}) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for key := range keys {
		entry, ok := c.entries[key]
		if !ok {
			continue
		}
		c.destroy(entry.texture)
		c.lru.Remove(entry.elem)
		c.bytes -= entry.bytes
		delete(c.entries, key)
	}
}

// Len returns the number of cached textures.
func (c *thumbnailTextureCache) Len() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.entries)
}

// Bytes returns the approximated texture memory held by the cache.
// budget reports the byte ceiling in force, for the diagnostics line and the
// session probe that pins it.
func (c *thumbnailTextureCache) budget() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.maxBytes
}

func (c *thumbnailTextureCache) Bytes() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.bytes
}

func thumbnailPrefetchWorker() {
	for url := range thumbnailDownloadCh {
		if url == "" {
			continue
		}
		thumbnailCacheMutex.Lock()
		memHit := thumbnailDataCache.has(url)
		thumbnailCacheMutex.Unlock()
		if memHit {
			continue
		}
		if _, busy := thumbnailInFlight.LoadOrStore(url, struct{}{}); busy {
			continue
		}
		err := func() error {
			defer thumbnailInFlight.Delete(url)
			_, err := fetchThumbnailBytesCtx(sceneWorkContext(), url)
			return err
		}()
		if errors.Is(err, context.Canceled) {
			// The screen that wanted it was left: not a dead link, so the
			// next screen may ask for it at once.
			continue
		}
		if err == nil {
			thumbnailFailedAt.Delete(url)
		} else {
			thumbnailFailedAt.Store(url, time.Now())
		}
		if err != nil {
			// Silent failure — the render path retries on demand. The URL goes
			// through the log sanitizer like every other one: thumbnail links
			// can carry a per-session signed parameter.
			logWarn("thumb", "prefetch failed for %s: %v", sanitizeLogURL(url), err)
		}
	}
}

// ──────────────────────────────────────────────────────────────────────
// Render-path decode budget — the checklist's "2 decodes per frame"
// ──────────────────────────────────────────────────────────────────────

// thumbnailDecodeBudgetFor is how many cold thumbnail loads one presented
// frame may take from the render path. Each cold load is a JPEG/PNG decode
// plus a texture upload, and a freshly scrolled grid calls loadThumbnail for
// every row in one pass: before the budget, 24 rows stacked all of their
// decode-upload cost onto the frame the user scrolled into, on a device whose
// frame allowance is ~16 ms. A frame that spends its budget defers the surplus
// through the prefetch queue, and each later frame drains two more — a
// screenful fills in over staggered frames instead of one frame stalling.
// Desktop keeps a larger budget because its frames and CPU are not the
// constraint the item targets.
func thumbnailDecodeBudgetFor(handheld bool) int {
	if handheld {
		return 2
	}
	return 8
}

// thumbnailDecodeBudgetPerFrame evaluates the budget for this device.
func thumbnailDecodeBudgetPerFrame() int {
	return thumbnailDecodeBudgetFor(IsTrimuiDevice() || P().IsHandheld())
}

// thumbnailDecodeGate is the tally the render path shares. All callers sit on
// the render thread, so contention here is nil; the mutex just keeps it honest
// about being read from any goroutine a future refactor might reach.
type thumbnailDecodeGate struct {
	mu        sync.Mutex
	lastFrame uint64
	used      int
}

var thumbnailDecodes thumbnailDecodeGate

// allowThumbnailDecode spends one budget slot against frame and reports
// whether the load may proceed. A frame number this process has not seen yet
// opens a fresh tally, so the budget is genuinely per frame and not per
// second. Callers that are declined queue the URL through PrefetchThumbnail
// so the bytes keep warming while the frame keeps its code budget.
func allowThumbnailDecode(frame uint64, budget int) bool {
	thumbnailDecodes.mu.Lock()
	defer thumbnailDecodes.mu.Unlock()
	if frame != thumbnailDecodes.lastFrame {
		thumbnailDecodes.lastFrame = frame
		thumbnailDecodes.used = 0
	}
	if thumbnailDecodes.used >= budget {
		return false
	}
	thumbnailDecodes.used++
	return true
}
