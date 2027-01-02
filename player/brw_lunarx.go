package main

// brw_lunarx.go — Lunar episode pages and their video in the player.
//
// Lunar (lunarx.cz) is a Next.js streaming site: the browser's DOM pass runs
// the app and draws the real episode page, and the video itself sits behind a
// third-party FlixCloud embed. This file resolves an episode page or embed
// through Lunar's own API to playable HLS relay addresses, so the page's
// embed card, Select → Play video on this page, and a pasted episode link all
// play in JukaHub's video player.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	lunarxAPIBase     = "https://api.lunarx.cz"
	lunarxSiteOrigin  = "https://lunarx.cz"
	lunarxMetaTimeout = 6 * time.Second
)

// lunarxEpisode is one episode page address: /anime/<slug>/<season>/<episode>.
type lunarxEpisode struct {
	PageURL   string
	Slug      string
	Season    int
	Episode   int
	AniListID int
}

// lunarxHost reports a Lunar site host (lunarx.cz, lunarx.lol and their
// subdomains).
func lunarxHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	for _, base := range []string{"lunarx.cz", "lunarx.lol"} {
		if host == base || strings.HasSuffix(host, "."+base) {
			return true
		}
	}
	return false
}

// lunarxIsEpisodeURL parses a Lunar episode page address.
func lunarxIsEpisodeURL(raw string) (lunarxEpisode, bool) {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !lunarxHost(u.Hostname()) {
		return lunarxEpisode{}, false
	}
	parts := strings.Split(strings.Trim(u.Path, "/"), "/")
	if len(parts) < 4 || !strings.EqualFold(parts[0], "anime") || parts[1] == "" {
		return lunarxEpisode{}, false
	}
	season, err1 := strconv.Atoi(parts[2])
	episode, err2 := strconv.Atoi(parts[3])
	if err1 != nil || err2 != nil || season <= 0 || episode <= 0 {
		return lunarxEpisode{}, false
	}
	ep := lunarxEpisode{PageURL: u.String(), Slug: parts[1], Season: season, Episode: episode}
	if id, err := strconv.Atoi(parts[1]); err == nil && id > 0 {
		ep.AniListID = id
	}
	return ep, true
}

// lunarxSourceURL reports an address the Lunar/FlixCloud resolver knows how to
// turn into a stream: a Lunar episode page or a FlixCloud embed.
func lunarxSourceURL(raw string) bool {
	if _, ok := lunarxIsEpisodeURL(raw); ok {
		return true
	}
	if _, ok := lunarxFlixCloudEmbed(raw); ok {
		return true
	}
	return false
}

// lunarxResolvePlayable resolves a Lunar episode page or FlixCloud embed to
// playable HLS addresses. The picture and sound are separate playlists on
// FlixCloud; audioURL is empty when one playlist carries both.
func lunarxResolvePlayable(ctx context.Context, source string, maxHeight int) (videoURL, audioURL, title string, ok bool) {
	source = strings.TrimSpace(source)
	if source == "" {
		return "", "", "", false
	}
	if ep, isEpisode := lunarxIsEpisodeURL(source); isEpisode {
		video, audio, name, err := lunarxResolveEpisode(ctx, ep, maxHeight)
		if err != nil {
			logWarn("lunarx", "could not resolve %s: %v", sanitizeLogURL(source), err)
			return "", "", "", false
		}
		return video, audio, name, true
	}
	if embed, isEmbed := lunarxFlixCloudEmbed(source); isEmbed {
		video, audio, name, err := lunarxResolveFlixCloud(ctx, embed, maxHeight)
		if err != nil {
			logWarn("lunarx", "could not resolve %s: %v", sanitizeLogURL(source), err)
			return "", "", "", false
		}
		return video, audio, name, true
	}
	return "", "", "", false
}

// lunarxResolveEpisode asks Lunar's API for an episode's provider: the
// third-party embed first (what this site's own default player uses), then
// Lunar's own HLS manifest when it has one.
func lunarxResolveEpisode(ctx context.Context, ep lunarxEpisode, maxHeight int) (videoURL, audioURL, title string, err error) {
	anilist := ep.AniListID
	if anilist <= 0 {
		anilist, _ = lunarxAniListForSlug(ctx, ep.Slug)
	}
	if anilist > 0 {
		endpoint := fmt.Sprintf("%s/api/3rdprovider?anilist=%d&episode=%d", lunarxAPIBase, anilist, ep.Episode)
		body, status, reqErr := lunarxHTTPGet(ctx, endpoint, map[string]string{"Accept": "application/json"}, 2<<20)
		if reqErr == nil && status == http.StatusOK {
			var resp struct {
				Data []struct {
					PlayerURL string `json:"player_url"`
					Server    string `json:"server"`
					Audio     string `json:"audio"`
				} `json:"data"`
			}
			if json.Unmarshal(body, &resp) == nil && len(resp.Data) > 0 {
				best := -1
				for i := range resp.Data {
					if strings.TrimSpace(resp.Data[i].PlayerURL) == "" {
						continue
					}
					if best < 0 || resp.Data[i].Server == "sv-2" {
						best = i
					}
				}
				if best >= 0 {
					if embed, ok := lunarxFlixCloudEmbed(resp.Data[best].PlayerURL); ok {
						video, audio, name, flixErr := lunarxResolveFlixCloud(ctx, embed, maxHeight)
						if flixErr == nil {
							return video, audio, name, nil
						}
						logDebug("lunarx", "third-party embed did not resolve for %s: %v", sanitizeLogURL(ep.PageURL), flixErr)
					}
				}
			}
		}
	}
	endpoint := fmt.Sprintf("%s/api/hls?slug=%s&season=%d&episode=%d", lunarxAPIBase, url.QueryEscape(ep.Slug), ep.Season, ep.Episode)
	body, status, reqErr := lunarxHTTPGet(ctx, endpoint, map[string]string{"Accept": "application/json"}, 1<<20)
	if reqErr == nil && status == http.StatusOK {
		var resp struct {
			ManifestURL string `json:"manifest_url"`
			Title       string `json:"title"`
		}
		if json.Unmarshal(body, &resp) == nil && strings.TrimSpace(resp.ManifestURL) != "" {
			manifest := lunarxAbsoluteURL(lunarxSiteOrigin+"/", strings.TrimSpace(resp.ManifestURL))
			if manifest != "" {
				if relay, relayErr := mediaRelay(); relayErr == nil {
					videoURL = relay.urlForWithOptions(manifest, mediaRelayRouteOptions{referer: lunarxSiteOrigin + "/"})
				} else {
					videoURL = manifest
				}
				return videoURL, "", strings.TrimSpace(resp.Title), nil
			}
		}
	}
	if reqErr != nil {
		return "", "", "", fmt.Errorf("no playable Lunar source: %w", reqErr)
	}
	return "", "", "", fmt.Errorf("no playable Lunar source for episode %d", ep.Episode)
}

// lunarxAniListForSlug maps a non-numeric Lunar slug to its AniList id through
// the episode list's lunamapper metadata.
func lunarxAniListForSlug(ctx context.Context, slug string) (int, error) {
	slug = strings.TrimSpace(slug)
	if id, err := strconv.Atoi(slug); err == nil && id > 0 {
		return id, nil
	}
	apiCtx, cancel := context.WithTimeout(ctx, lunarxMetaTimeout)
	defer cancel()
	endpoint := fmt.Sprintf("%s/api/animes/v2/episodes?id=%s", lunarxAPIBase, url.QueryEscape(slug))
	body, status, err := lunarxHTTPGet(apiCtx, endpoint, map[string]string{"Accept": "application/json"}, 2<<20)
	if err != nil {
		return 0, err
	}
	if status != http.StatusOK {
		return 0, fmt.Errorf("episodes API HTTP %d", status)
	}
	var resp struct {
		Lunamapper struct {
			Mappings map[string]any `json:"mappings"`
		} `json:"lunamapper"`
	}
	if err := json.Unmarshal(body, &resp); err != nil {
		return 0, err
	}
	switch v := resp.Lunamapper.Mappings["anilist_id"].(type) {
	case float64:
		if v > 0 {
			return int(v), nil
		}
	case string:
		if id, err := strconv.Atoi(v); err == nil && id > 0 {
			return id, nil
		}
	}
	return 0, fmt.Errorf("no AniList id for %q", slug)
}

func lunarxAbsoluteURL(baseRaw, ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	u, err := url.Parse(ref)
	if err != nil {
		return ""
	}
	if !u.IsAbs() {
		base, err := url.Parse(baseRaw)
		if err != nil {
			return ""
		}
		u = base.ResolveReference(u)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return ""
	}
	return u.String()
}
