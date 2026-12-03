package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// CacheEntry records a cached metadata/artwork item.
type CacheEntry struct {
	Key      string    `json:"key"`
	Path     string    `json:"path"`
	CachedAt time.Time `json:"cachedAt"`
	Synced   bool      `json:"synced"`
	LastSync time.Time `json:"lastSync"`
}

type offlineCache struct {
	mu      sync.Mutex
	entries map[string]CacheEntry
	path    string
}

var offlineArtworkCache = &offlineCache{entries: map[string]CacheEntry{}}

func offlineCacheInit() {
	dir, err := P().DataDir()
	if err != nil || strings.TrimSpace(dir) == "" {
		return
	}
	offlineArtworkCache.path = filepath.Join(dir, "offline-cache.json")
	if data, err := os.ReadFile(offlineArtworkCache.path); err == nil {
		var list []CacheEntry
		if json.Unmarshal(data, &list) == nil {
			offlineArtworkCache.mu.Lock()
			for _, e := range list {
				offlineArtworkCache.entries[e.Key] = e
			}
			offlineArtworkCache.mu.Unlock()
		}
	}
}

func (c *offlineCache) markCached(key, path string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.entries[key] = CacheEntry{Key: key, Path: path, CachedAt: time.Now(), Synced: false}
	c.persist()
}

func (c *offlineCache) isCached(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	_, ok := c.entries[key]
	return ok
}

func (c *offlineCache) pendingSync() []CacheEntry {
	c.mu.Lock()
	defer c.mu.Unlock()
	var out []CacheEntry
	for _, e := range c.entries {
		if !e.Synced {
			out = append(out, e)
		}
	}
	return out
}

func (c *offlineCache) persist() {
	if c.path == "" {
		return
	}
	list := make([]CacheEntry, 0, len(c.entries))
	for _, e := range c.entries {
		list = append(list, e)
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return
	}
	_ = os.WriteFile(c.path, data, 0o644)
}
