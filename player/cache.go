package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"time"

	bolt "go.etcd.io/bbolt"
)

const cacheBucket = "cache"

// cacheEntry represents a cached value with an expiration timestamp. It is
// only read now: the compact binary format below replaced it on write, but
// entries written by older builds are still JSON and stay readable until they
// expire or are overwritten.
type cacheEntry struct {
	Value     []byte
	ExpiresAt int64
}

// cacheEntryMagic marks the compact binary entry format: the 4-byte magic, the
// expiry as 8 big-endian bytes, then the raw value. The JSON format encoded
// the value as base64, which cost a third more space and a full JSON
// encode/decode pass on every thumbnail read and write.
const (
	cacheEntryMagic     = "JHC1"
	cacheEntryHeaderLen = 12
)

func encodeCacheEntry(expiresAt int64, value []byte) []byte {
	buf := make([]byte, cacheEntryHeaderLen+len(value))
	copy(buf, cacheEntryMagic)
	binary.BigEndian.PutUint64(buf[4:12], uint64(expiresAt))
	copy(buf[cacheEntryHeaderLen:], value)
	return buf
}

// decodeCacheEntry splits a stored entry into its value and expiry. The value
// aliases raw; callers that return it outside the transaction copy it.
func decodeCacheEntry(raw []byte) (value []byte, expiresAt int64, ok bool) {
	if len(raw) >= cacheEntryHeaderLen && string(raw[:4]) == cacheEntryMagic {
		return raw[cacheEntryHeaderLen:], int64(binary.BigEndian.Uint64(raw[4:12])), true
	}
	var entry cacheEntry
	if err := json.Unmarshal(raw, &entry); err != nil {
		return nil, 0, false
	}
	return entry.Value, entry.ExpiresAt, true
}

var cacheExpiryField = []byte(`"ExpiresAt":`)

// cacheEntryExpiry reads only the expiry stamp, for the sweep: the value (often
// a whole thumbnail) is never decoded or copied.
func cacheEntryExpiry(raw []byte) (int64, bool) {
	if len(raw) >= cacheEntryHeaderLen && string(raw[:4]) == cacheEntryMagic {
		return int64(binary.BigEndian.Uint64(raw[4:12])), true
	}
	// Old JSON entries put ExpiresAt last, after the base64 value. Reading it
	// from the tail avoids scanning the whole thumbnail on every sweep.
	if i := bytes.LastIndex(raw, cacheExpiryField); i >= 0 {
		rest := bytes.TrimSpace(raw[i+len(cacheExpiryField):])
		if len(rest) > 0 && rest[len(rest)-1] == '}' {
			rest = bytes.TrimSpace(rest[:len(rest)-1])
		}
		if n, err := strconv.ParseInt(string(rest), 10, 64); err == nil {
			return n, true
		}
	}
	var meta struct{ ExpiresAt int64 }
	if json.Unmarshal(raw, &meta) != nil {
		return 0, false
	}
	return meta.ExpiresAt, true
}

// cacheOpen opens (or creates) the bbolt cache database.
//
// bbolt holds an exclusive lock on the file, so opening the database that
// openSharedCache already holds waits out the one-second timeout and then fails
// — silently turning a cache read into a network fetch. In-process callers that
// touch jukahub.cache must use openSharedCache; cacheOpen is for a path nothing
// else in the process has open (a copy, a test, a second database).
//
// Writes skip fsync: a cache entry is disposable, and on a handheld's card the
// per-commit fsync cost several milliseconds per thumbnail, which stalled the
// download workers and the UI. A power cut can leave the file unreadable, so a
// failed open (other than another process holding the lock) discards the
// damaged cache and starts over instead of disabling caching for the session.
func cacheOpen(path string) (*bolt.DB, error) {
	opts := &bolt.Options{
		Timeout:        time.Second,
		NoSync:         true,
		NoFreelistSync: true,
		FreelistType:   bolt.FreelistMapType,
	}
	db, err := bolt.Open(path, 0o600, opts)
	if err == nil || errors.Is(err, bolt.ErrTimeout) {
		return db, err
	}
	if removeErr := os.Remove(path); removeErr != nil && !os.IsNotExist(removeErr) {
		return nil, err
	}
	return bolt.Open(path, 0o600, opts)
}

var (
	sharedCacheMu   sync.RWMutex
	sharedCacheDB   *bolt.DB
	sharedCachePath string
)

// cacheAbsPath is filepath.Abs without the extra cleaning pass, which cost
// more than the database read on the hot thumbnail path. It still resolves the
// working directory each time so tests that chdir see a different database.
func cacheAbsPath(path string) (string, error) {
	if filepath.IsAbs(path) {
		return filepath.Clean(path), nil
	}
	wd, err := os.Getwd()
	if err != nil {
		return filepath.Abs(path)
	}
	return filepath.Join(wd, path), nil
}

// openSharedCache returns a process-wide handle for the cache database at
// path. Opening bbolt costs roughly 12 ms (file open plus mmap), which used to
// dominate every thumbnail fetch; reusing one handle makes cache reads cheap.
// A changed path (tests chdir between runs) closes the previous handle first.
func openSharedCache(path string) (*bolt.DB, error) {
	abs, err := cacheAbsPath(path)
	if err != nil {
		return cacheOpen(path)
	}
	sharedCacheMu.RLock()
	if sharedCacheDB != nil && sharedCachePath == abs {
		db := sharedCacheDB
		sharedCacheMu.RUnlock()
		return db, nil
	}
	sharedCacheMu.RUnlock()
	sharedCacheMu.Lock()
	defer sharedCacheMu.Unlock()
	if sharedCacheDB != nil && sharedCachePath == abs {
		return sharedCacheDB, nil
	}
	db, err := cacheOpen(path)
	if err != nil {
		return nil, err
	}
	if sharedCacheDB != nil {
		_ = sharedCacheDB.Close()
	}
	sharedCacheDB, sharedCachePath = db, abs
	return db, nil
}

// closeSharedCache releases the shared handle. Tests that switch working
// directories call it so a temp database file is not kept open across the
// cleanup; the app itself can leave it open for the whole run.
func closeSharedCache() {
	sharedCacheMu.Lock()
	defer sharedCacheMu.Unlock()
	if sharedCacheDB != nil {
		_ = sharedCacheDB.Close()
		sharedCacheDB = nil
		sharedCachePath = ""
	}
}

var cacheBucketName = []byte(cacheBucket)

// cacheGet retrieves a cached value by key. Returns nil if missing or expired.
func cacheGet(db *bolt.DB, key string) ([]byte, error) {
	var val []byte
	err := db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(cacheBucketName)
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(key))
		if raw == nil {
			return nil
		}
		value, expiresAt, ok := decodeCacheEntry(raw)
		if !ok || time.Now().Unix() > expiresAt {
			return nil
		}
		if len(value) > 0 {
			val = make([]byte, len(value))
			copy(val, value)
		}
		return nil
	})
	return val, err
}

// cacheGetStale returns a stored value whether or not its TTL has passed. A
// reader that can paint the value and refresh behind it (the media grids) uses
// this to show the last known list instead of an empty screen and a spinner;
// anything that needs current data keeps using cacheGet.
func cacheGetStale(db *bolt.DB, key string) ([]byte, bool) {
	var val []byte
	_ = db.View(func(tx *bolt.Tx) error {
		b := tx.Bucket(cacheBucketName)
		if b == nil {
			return nil
		}
		raw := b.Get([]byte(key))
		if raw == nil {
			return nil
		}
		value, _, ok := decodeCacheEntry(raw)
		if !ok || len(value) == 0 {
			return nil
		}
		val = make([]byte, len(value))
		copy(val, value)
		return nil
	})
	return val, val != nil
}

// cacheSet stores a value with a TTL duration.
func cacheSet(db *bolt.DB, key string, value []byte, ttl time.Duration) error {
	data := encodeCacheEntry(time.Now().Add(ttl).Unix(), value)
	return db.Update(func(tx *bolt.Tx) error {
		b, err := tx.CreateBucketIfNotExists(cacheBucketName)
		if err != nil {
			return err
		}
		return b.Put([]byte(key), data)
	})
}

// cacheExpiredGrace is how long past its TTL an entry is still kept. The media
// grids paint a stale list and refresh behind it (cacheGetStale), so an entry
// is not dropped the moment it expires, only once nothing would show it.
const cacheExpiredGrace = 14 * 24 * time.Hour

// cacheSweepExpired deletes the entries more than grace past their expiry, and
// unreadable ones, and reports how many went. Nothing removed them before:
// every thumbnail and feed answer stayed in jukahub.cache on the card for good.
func cacheSweepExpired(db *bolt.DB, grace time.Duration) (int, error) {
	cutoff := time.Now().Add(-grace).Unix()
	removed := 0
	err := db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(cacheBucketName)
		if b == nil {
			return nil
		}
		var stale [][]byte
		if err := b.ForEach(func(k, v []byte) error {
			expiresAt, ok := cacheEntryExpiry(v)
			if !ok || expiresAt < cutoff {
				stale = append(stale, append([]byte(nil), k...))
			}
			return nil
		}); err != nil {
			return err
		}
		for _, k := range stale {
			if err := b.Delete(k); err != nil {
				return err
			}
		}
		removed = len(stale)
		return nil
	})
	return removed, err
}

// sweepSharedCacheLater runs the expiry sweep on the shared cache a while after
// boot, off the startup path and away from the first thumbnail reads.
func sweepSharedCacheLater(delay time.Duration) {
	time.AfterFunc(delay, func() {
		db, err := openSharedCache("jukahub.cache")
		if err != nil {
			return
		}
		if n, err := cacheSweepExpired(db, cacheExpiredGrace); err != nil {
			logWarn("cache", "expiry sweep failed: %v", err)
		} else if n > 0 {
			logDebug("cache", "expiry sweep removed %d entries", n)
		}
	})
}

// cacheClear removes all cached entries.
func cacheClear(db *bolt.DB) error {
	return db.Update(func(tx *bolt.Tx) error {
		b := tx.Bucket(cacheBucketName)
		if b == nil {
			return nil
		}
		return tx.DeleteBucket(cacheBucketName)
	})
}
