package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// ytSub is one subscribed channel.
type ytSub struct {
	ID       string `json:"id"`
	Name     string `json:"name,omitempty"`
	LastSeen string `json:"last_seen,omitempty"`
}

// ytSubsStore holds the subscription list.
var ytSubsStore struct {
	mu     sync.Mutex
	loaded bool
	subs   []ytSub
}

var ytSubsPathVar = defaultYtSubsPath

func defaultYtSubsPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		dir = "."
	}
	return filepath.Join(dir, "ytsubs.json")
}

func ytSubsPath() string { return ytSubsPathVar() }

func loadYtSubs() {
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	if ytSubsStore.loaded {
		return
	}
	ytSubsStore.loaded = true
	var subs []ytSub
	if _, err := readJSONWithBackup(ytSubsPath(), &subs); err == nil {
		ytSubsStore.subs = sanitizeYtSubs(subs)
		return
	} else if !os.IsNotExist(err) {
		logWarn("ytsubs", "ignoring unreadable subscriptions: %v", err)
	}
	ytSubsStore.subs = nil
}

func sanitizeYtSubs(subs []ytSub) []ytSub {
	seen := map[string]bool{}
	out := make([]ytSub, 0, len(subs))
	for _, s := range subs {
		id := strings.TrimSpace(s.ID)
		if !ytChannelIDValid(id) || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, ytSub{ID: id, Name: strings.TrimSpace(s.Name), LastSeen: strings.TrimSpace(s.LastSeen)})
	}
	return out
}

func saveYtSubs() error {
	ytSubsStore.mu.Lock()
	subs := append([]ytSub(nil), ytSubsStore.subs...)
	ytSubsStore.mu.Unlock()
	data, err := json.MarshalIndent(subs, "", "  ")
	if err != nil {
		return err
	}
	return AtomicWrite(ytSubsPath(), data, 0o644)
}

func ytSubsList() []ytSub {
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	return append([]ytSub(nil), ytSubsStore.subs...)
}

// ytSubsSig fingerprints the subscribed channels for the For you feed's
// input signature, without copying the list.
func ytSubsSig() uint64 {
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	h := uint64(1469598103934665603)
	mix := func(s string) {
		for i := 0; i < len(s); i++ {
			h ^= uint64(s[i])
			h *= 1099511628211
		}
		h ^= 0xff
		h *= 1099511628211
	}
	for _, s := range ytSubsStore.subs {
		mix(s.ID)
		mix(strings.ToLower(strings.TrimSpace(s.Name)))
	}
	return h
}

func ytSubscribed(channelID string) bool {
	channelID = strings.TrimSpace(channelID)
	if !ytChannelIDValid(channelID) {
		return false
	}
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	for _, s := range ytSubsStore.subs {
		if s.ID == channelID {
			return true
		}
	}
	return false
}

// ytSubscribe adds a channel. It reports whether the list changed.
func ytSubscribe(channelID, name string) bool {
	channelID = strings.TrimSpace(channelID)
	if !ytChannelIDValid(channelID) {
		return false
	}
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	for _, s := range ytSubsStore.subs {
		if s.ID == channelID {
			if strings.TrimSpace(name) != "" && s.Name != strings.TrimSpace(name) {
				s.Name = strings.TrimSpace(name)
			}
			return false
		}
	}
	ytSubsStore.subs = append(ytSubsStore.subs, ytSub{ID: channelID, Name: strings.TrimSpace(name)})
	return true
}

// ytUnsubscribe removes a channel.
func ytUnsubscribe(channelID string) bool {
	channelID = strings.TrimSpace(channelID)
	if !ytChannelIDValid(channelID) {
		return false
	}
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	for i, s := range ytSubsStore.subs {
		if s.ID == channelID {
			ytSubsStore.subs = append(ytSubsStore.subs[:i], ytSubsStore.subs[i+1:]...)
			return true
		}
	}
	return false
}

// ytSubsRefresh fetches every subscribed channel's feed. It returns all recent
// videos and how many of them are new since the last check. New videos update
// LastSeen.
func ytSubsRefresh(ctx context.Context) ([]VideoInfo, int) {
	subs := ytSubsList()
	if len(subs) == 0 {
		return nil, 0
	}
	type result struct {
		id     string
		name   string
		videos []VideoInfo
		err    error
	}
	results := make([]result, len(subs))
	var wg sync.WaitGroup
	for i, sub := range subs {
		wg.Add(1)
		go func(i int, sub ytSub) {
			defer wg.Done()
			if ctx.Err() != nil {
				return
			}
			name, videos, err := ytFetchFeed(ctx, sub.ID)
			results[i] = result{id: sub.ID, name: name, videos: videos, err: err}
		}(i, sub)
	}
	wg.Wait()
	if ctx.Err() != nil {
		return nil, 0
	}

	// Update names and last seen.
	newCount := 0
	seenIDs := map[string]bool{}
	var all []VideoInfo
	for _, r := range results {
		if r.err != nil || len(r.videos) == 0 {
			continue
		}
		name := r.name
		if strings.TrimSpace(name) == "" {
			for _, s := range subs {
				if s.ID == r.id {
					name = s.Name
				}
			}
		}
		// find last seen
		lastSeen := ""
		for _, s := range subs {
			if s.ID == r.id {
				lastSeen = s.LastSeen
			}
		}
		for _, v := range r.videos {
			if v.ID == "" {
				continue
			}
			if !seenIDs[v.ID] {
				seenIDs[v.ID] = true
				all = append(all, v)
			}
		}
		// new detection: videos before lastSeen in feed (newest first)
		for _, v := range r.videos {
			if v.ID == "" {
				continue
			}
			if lastSeen != "" && v.ID == lastSeen {
				break
			}
			newCount++
		}
		// update last seen to newest
		if len(r.videos) > 0 {
			ytSubSetLastSeen(r.id, r.videos[0].ID, name)
		}
		_ = name
	}

	// newest first across channels by PublishedAt/UploadDate not available; sort by none, keep channel order.
	// Cap total
	if len(all) > 60 {
		all = all[:60]
	}
	// First run: don't spam huge new count
	if newCount > 20 {
		newCount = 20
	}
	_ = sort.Strings
	_ = fmt.Sprintf
	_ = time.Now
	return all, newCount
}

func ytSubSetLastSeen(id, videoID, name string) {
	loadYtSubs()
	ytSubsStore.mu.Lock()
	defer ytSubsStore.mu.Unlock()
	for i := range ytSubsStore.subs {
		if ytSubsStore.subs[i].ID == id {
			ytSubsStore.subs[i].LastSeen = videoID
			if strings.TrimSpace(name) != "" {
				ytSubsStore.subs[i].Name = strings.TrimSpace(name)
			}
			break
		}
	}
	// persist async
	go func() {
		_ = saveYtSubs()
	}()
}

// ytSubsCheckNew runs a refresh and toasts if new videos arrived.
func ytSubsCheckNew(config *Config) {
	if !IsOnline() {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), ytTubeTimeout*2)
	defer cancel()
	_, newCount := ytSubsRefresh(ctx)
	if newCount <= 0 {
		return
	}
	tbxPost(func() {
		if newCount == 1 {
			ShowToast("1 new video from your subscriptions", ToastKindInfo)
		} else {
			ShowToast(fmt.Sprintf("%d new videos from your subscriptions", newCount), ToastKindInfo)
		}
	})
}
