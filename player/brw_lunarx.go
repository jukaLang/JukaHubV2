package main

// brw_lunarx.go — Lunar episode pages and their video in the reader and player.
//
// Lunar (lunarx.cz) is a Next.js streaming site whose episode page is an app
// shell: the server HTML only says "Loading Episode", and the player is built
// by scripts around a third-party embed (FlixCloud) the reader cannot run.
// This file gives the episode page a reader page of its own — title, poster,
// description, episode links and a play card — and resolves the episode's
// stream through Lunar's own API so the play card, Select → Play video on this
// page, and a pasted episode link all play in JukaHub's video player.

import (
	"context"
	"encoding/json"
	"fmt"
	htmlstd "html"
	"net/http"
	"net/url"
	"regexp"
	"sort"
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

// ── Reader page for a Lunar episode ────────────────────────────────────────

var (
	lunarxMetaTagRe = regexp.MustCompile(`(?is)<meta\b[^>]*>`)
	lunarxTitleRe   = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
)

func lunarxMetaContent(source, want string) string {
	want = strings.ToLower(strings.TrimSpace(want))
	for _, tag := range lunarxMetaTagRe.FindAllString(source, -1) {
		body := strings.TrimPrefix(strings.TrimSuffix(tag, ">"), "<")
		name := strings.ToLower(htmlAttrValue(htmlTagAttribute(body, "property")))
		if name == "" {
			name = strings.ToLower(htmlAttrValue(htmlTagAttribute(body, "name")))
		}
		if name == want {
			return htmlAttrValue(htmlTagAttribute(body, "content"))
		}
	}
	return ""
}

func lunarxDocumentTitle(source string) string {
	m := lunarxTitleRe.FindStringSubmatch(source)
	if len(m) < 2 {
		return ""
	}
	return strings.Join(strings.Fields(htmlstd.UnescapeString(m[1])), " ")
}

type lunarxEpisodeLink struct {
	Number int
	Title  string
	Img    string
}

// lunarxEpisodes lists the season's episodes for navigation on the reader
// page. A failure leaves the page without the list, never without the video.
func lunarxEpisodes(ctx context.Context, slug string) []lunarxEpisodeLink {
	apiCtx, cancel := context.WithTimeout(ctx, lunarxMetaTimeout)
	defer cancel()
	endpoint := fmt.Sprintf("%s/api/animes/v2/episodes?id=%s", lunarxAPIBase, url.QueryEscape(slug))
	body, status, err := lunarxHTTPGet(apiCtx, endpoint, map[string]string{"Accept": "application/json"}, 2<<20)
	if err != nil || status != http.StatusOK {
		return nil
	}
	var resp struct {
		Data []struct {
			Number float64 `json:"number"`
			Title  string  `json:"title"`
			Img    string  `json:"img"`
		} `json:"data"`
	}
	if json.Unmarshal(body, &resp) != nil {
		return nil
	}
	seen := map[int]bool{}
	var out []lunarxEpisodeLink
	for _, e := range resp.Data {
		number := int(e.Number)
		if number <= 0 || seen[number] {
			continue
		}
		seen[number] = true
		out = append(out, lunarxEpisodeLink{Number: number, Title: strings.TrimSpace(e.Title), Img: strings.TrimSpace(e.Img)})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Number < out[j].Number })
	if len(out) > 300 {
		out = out[:300]
	}
	return out
}

// lunarxReaderPage builds the readable episode page for a Lunar episode
// address: the server shell is only a loading screen, so the reader gets the
// episode's own metadata and a play card instead. The card's address is the
// page itself; playSmartURL's resolver (streaming.go) turns it into the
// episode's stream when it is played.
func lunarxReaderPage(ctx context.Context, pageURL *url.URL, rawHTML string) (string, bool) {
	if pageURL == nil {
		return "", false
	}
	ep, ok := lunarxIsEpisodeURL(pageURL.String())
	if !ok {
		return "", false
	}
	series := strings.TrimSpace(lunarxMetaContent(rawHTML, "video:series"))
	ogTitle := strings.TrimSpace(lunarxMetaContent(rawHTML, "og:title"))
	title := ogTitle
	if title == "" {
		title = lunarxDocumentTitle(rawHTML)
	}
	if series == "" {
		series = title
	}
	if series == "" {
		series = fmt.Sprintf("Episode %d", ep.Episode)
	}
	episodeTitle := title
	if episodeTitle == "" {
		episodeTitle = fmt.Sprintf("%s — Episode %d", series, ep.Episode)
	}
	description := strings.TrimSpace(lunarxMetaContent(rawHTML, "og:description"))
	if description == "" {
		description = strings.TrimSpace(lunarxMetaContent(rawHTML, "description"))
	}
	poster := strings.TrimSpace(lunarxMetaContent(rawHTML, "og:image"))
	episodes := lunarxEpisodes(ctx, ep.Slug)
	if poster == "" {
		for _, e := range episodes {
			if e.Number == ep.Episode && e.Img != "" {
				poster = e.Img
				break
			}
		}
	}
	var b strings.Builder
	esc := htmlstd.EscapeString
	b.WriteString("<!doctype html><html><head><meta charset=\"utf-8\"><title>")
	b.WriteString(esc(episodeTitle))
	b.WriteString("</title></head><body><div style=\"max-width:820px;margin:0 auto;padding:18px 18px 36px;\">")
	b.WriteString("<p style=\"margin:0 0 6px;font-size:13px;font-weight:700;letter-spacing:0.08em;text-transform:uppercase;color:#7c3aed;\">Lunar · Season ")
	b.WriteString(strconv.Itoa(ep.Season))
	b.WriteString(" · Episode ")
	b.WriteString(strconv.Itoa(ep.Episode))
	b.WriteString("</p><h1 style=\"margin:0 0 8px;font-size:28px;line-height:1.2;\">")
	b.WriteString(esc(series))
	b.WriteString("</h1><p style=\"margin:0 0 16px;font-size:15px;color:#666;\">")
	b.WriteString(esc(fmt.Sprintf("Episode %d", ep.Episode)))
	b.WriteString("</p><video controls src=\"")
	b.WriteString(esc(ep.PageURL))
	b.WriteString("\" title=\"")
	b.WriteString(esc(episodeTitle))
	b.WriteString("\"")
	if poster != "" {
		b.WriteString(" poster=\"")
		b.WriteString(esc(poster))
		b.WriteString("\"")
	}
	b.WriteString("></video>")
	if description != "" {
		b.WriteString("<p style=\"margin:16px 0 0;line-height:1.6;\">")
		b.WriteString(esc(description))
		b.WriteString("</p>")
	}
	if len(episodes) > 0 {
		b.WriteString("<h2 style=\"margin:28px 0 10px;font-size:20px;\">Episodes</h2><div>")
		for _, e := range episodes {
			href := fmt.Sprintf("%s/anime/%s/%d/%d", lunarxSiteOrigin, url.PathEscape(ep.Slug), ep.Season, e.Number)
			style := "display:inline-block;margin:0 8px 8px 0;padding:8px 14px;border-radius:10px;background:#eee;color:#111;text-decoration:none;"
			if e.Number == ep.Episode {
				style = "display:inline-block;margin:0 8px 8px 0;padding:8px 14px;border-radius:10px;background:#7c3aed;color:#fff;text-decoration:none;font-weight:700;"
			}
			b.WriteString("<a href=\"")
			b.WriteString(esc(href))
			b.WriteString("\" style=\"")
			b.WriteString(style)
			b.WriteString("\">Episode ")
			b.WriteString(strconv.Itoa(e.Number))
			b.WriteString("</a>")
		}
		b.WriteString("</div>")
	}
	b.WriteString("<p style=\"margin:22px 0 0;font-size:14px;\"><a href=\"")
	b.WriteString(esc(fmt.Sprintf("%s/anime/%s", lunarxSiteOrigin, url.PathEscape(ep.Slug))))
	b.WriteString("\">Series page on Lunar</a></p></div></body></html>")
	return b.String(), true
}

// lunarxReaderHTMLForPage returns the generated reader page when pageURL is a
// Lunar episode, leaving every other page's HTML as it was.
func lunarxReaderHTMLForPage(ctx context.Context, pageURL *url.URL, rawHTML, fallback string) (string, bool) {
	if generated, ok := lunarxReaderPage(ctx, pageURL, rawHTML); ok {
		return generated, true
	}
	return fallback, false
}
