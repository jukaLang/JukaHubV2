package main

// tvgurl.go — follow the `url-tvg` attribute an M3U playlist puts on its
// #EXTM3U line, then read that XMLTV guide. Fetching is bounded and cached in
// memory for a short while, so refreshing an IPTV card cannot hammer a guide
// server. No guide is fetched unless the playlist explicitly names one.

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"
)

const (
	tvgMaxGuide = 8 << 20
	tvgCacheFor = 30 * time.Minute
	tvgHTTPWait = 6 * time.Second
)

// m3uGuideURL reads url-tvg from the first #EXTM3U line. Both quoted and
// bare values occur in the wild; the first one wins. A missing attribute is
// simply an empty string, so a playlist without a guide stays offline.
func m3uGuideURL(data []byte) string {
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(strings.TrimSuffix(line, "\r"))
		if !strings.HasPrefix(strings.ToUpper(line), "#EXTM3U") {
			continue
		}
		for _, field := range strings.Fields(line) {
			if !strings.HasPrefix(strings.ToLower(field), "url-tvg=") {
				continue
			}
			value := strings.TrimSpace(field[len("url-tvg="):])
			value = strings.Trim(value, `"'`)
			return value
		}
	}
	return ""
}

// tvgHTTPURL accepts only http and https: a playlist must not turn a guide
// lookup into a file read or a local socket connection.
func tvgHTTPURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("the playlist names no TV guide")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", fmt.Errorf("bad TV guide address %q", raw)
	}
	return raw, nil
}

type tvgCacheEntry struct {
	data []byte
	at   time.Time
}

var tvgCache struct {
	mu      sync.Mutex
	entries map[string]tvgCacheEntry
}

// fetchXMLTV reads one guide, reusing a fresh cached copy when there is one.
func fetchXMLTV(ctx context.Context, client *http.Client, raw string) ([]byte, error) {
	endpoint, err := tvgHTTPURL(raw)
	if err != nil {
		return nil, err
	}
	tvgCache.mu.Lock()
	cached, ok := tvgCache.entries[endpoint]
	if ok && time.Since(cached.at) < tvgCacheFor {
		tvgCache.mu.Unlock()
		return cached.data, nil
	}
	tvgCache.mu.Unlock()

	if client == nil {
		client = &http.Client{Timeout: tvgHTTPWait}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if err != nil {
		return nil, err
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("TV guide replied with HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, tvgMaxGuide+1))
	if err != nil {
		return nil, err
	}
	if len(data) > tvgMaxGuide {
		return nil, errors.New("TV guide is too large")
	}
	tvgCache.mu.Lock()
	if tvgCache.entries == nil {
		tvgCache.entries = map[string]tvgCacheEntry{}
	}
	tvgCache.entries[endpoint] = tvgCacheEntry{data: data, at: time.Now()}
	tvgCache.mu.Unlock()
	return data, nil
}

// guideFromPlaylist reads an M3U file, fetches the guide it names and parses
// it. The caller supplies the HTTP client so tests can use a local server.
func guideFromPlaylist(ctx context.Context, client *http.Client, path string) (xmltvGuide, string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return xmltvGuide{}, "", err
	}
	endpoint := m3uGuideURL(data)
	if endpoint == "" {
		return xmltvGuide{}, "", errors.New("the playlist has no url-tvg guide")
	}
	guideData, err := fetchXMLTV(ctx, client, endpoint)
	if err != nil {
		return xmltvGuide{}, "", err
	}
	guide, err := parseXMLTV(guideData)
	return guide, endpoint, err
}

// handleTVGuideURLCommand handles
// `JukaHub --tvguide-url <playlist.m3u> [channel]`.
func handleTVGuideURLCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--tvguide-url" {
		return false, 0
	}
	if len(args) < 2 || len(args) > 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --tvguide-url <playlist.m3u> [channel]")
		return true, 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), tvgHTTPWait*2)
	defer cancel()
	guide, endpoint, err := guideFromPlaylist(ctx, nil, args[1])
	if err != nil {
		fmt.Fprintln(os.Stderr, "JukaHub: TV guide:", err)
		return true, 1
	}
	channel := ""
	if len(args) == 3 {
		channel = args[2]
	}
	now, next := xmltvNowNext(guide, channel, "", time.Now())
	if now == "" {
		fmt.Printf("nothing scheduled now (guide: %s)\n", endpoint)
		return true, 0
	}
	fmt.Printf("Now: %s\n", now)
	if next != "" {
		fmt.Printf("Next: %s\n", next)
	}
	return true, 0
}
