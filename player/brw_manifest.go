package main

// brw_manifest.go — the web app manifest a page declares.
//
// A PWA tells the browser what it is in a manifest: its name, its start
// address, its icon and its colours. The reader is not an app installer, so
// what it does with that is the small, honest part: it notices the manifest,
// fetches it once after the page lands, and keeps what it said beside the
// page. A page that declares one is a web app — its name is worth saying, and
// Save this page (the reader's own offline copy, browseroffline.go) is what
// "installing" means here.
//
// The fetch is bounded like every page-side fetch: one request, a five-second
// timeout, 1 MiB, and it never carries the cookie jar (a manifest is public
// metadata; the page's session must not ride along). A manifest that fails to
// fetch or read is simply absent — the page was already on screen, and a
// manifest is a label, not a load-bearing part of it.

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

// webAppManifest is what a page's manifest said, kept on the document.
type webAppManifest struct {
	Name       string
	ShortName  string
	StartURL   string
	Display    string
	ThemeColor string
	Background string
	IconURL    string
	IconSize   int
}

// webManifestMaxBytes is the manifest fetch's cap.
const webManifestMaxBytes = 1 << 20

// noteManifestLink records a <link rel="manifest"> during the parse walk: the
// first one wins, like the first <title> does. attrs is the tag's attributes.
// A manifest link outside the head is still accepted — some apps ship theirs
// from a script — but the head is where the overwhelming majority live.
func (p *webParser) noteManifestLink(attrs string) {
	if p.doc == nil || p.doc.ManifestURL != "" {
		return
	}
	rel := " " + strings.ToLower(strings.Join(strings.Fields(htmlAttrValue(htmlTagAttribute(attrs, "rel"))), " ")) + " "
	if !strings.Contains(rel, " manifest ") {
		return
	}
	href := strings.TrimSpace(htmlAttrValue(htmlTagAttribute(attrs, "href")))
	if href == "" {
		return
	}
	resolved := p.webImageURL(href)
	if resolved == "" {
		return
	}
	p.doc.ManifestURL = resolved
}

// brwManifestFetch fetches and reads the manifest the page declared, on a
// background goroutine, and fills the document's Manifest. It is called from
// the load-completion path, where the document is already registered.
func brwManifestFetch(variable, pageURL string, doc *webDocument) {
	if doc == nil {
		return
	}
	manifestURL := doc.ManifestURL
	if strings.TrimSpace(manifestURL) == "" {
		return
	}
	go func() {
		defer func() {
			if r := recover(); r != nil {
				logWarn("browser", "manifest fetch failed: %v", r)
			}
		}()
		req, err := http.NewRequest(http.MethodGet, manifestURL, nil)
		if err != nil {
			return
		}
		browserChromeIdentity(req.Header)
		req.Header.Set("Accept", "application/manifest+json,application/json,*/*")
		client := &http.Client{Timeout: 5 * time.Second}
		resp, err := client.Do(req)
		if err != nil {
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			return
		}
		body, err := io.ReadAll(io.LimitReader(resp.Body, webManifestMaxBytes+1))
		if err != nil || len(body) > webManifestMaxBytes {
			return
		}
		manifest := brwParseManifest(body, manifestURL)
		if manifest.Name == "" && manifest.ShortName == "" {
			return
		}
		first := brwManifestFirstTime(manifestURL)
		doc.mu.Lock()
		doc.Manifest = manifest
		doc.mu.Unlock()
		name := manifest.Name
		if name == "" {
			name = manifest.ShortName
		}
		if first {
			ShowToast("Web app: "+name+" — Save this page keeps an offline copy", ToastKindInfo)
		}
	}()
}

// brwManifestSeen remembers which manifests already announced themselves, so
// a page visited twice does not toast twice. Bounded: the oldest entry gives
// way past 32.
var brwManifestSeen = struct {
	sync.Mutex
	set map[string]bool
}{set: make(map[string]bool)}

// brwManifestFirstTime reports whether this app has not been announced yet,
// and remembers it.
func brwManifestFirstTime(manifestURL string) bool {
	brwManifestSeen.Lock()
	defer brwManifestSeen.Unlock()
	if brwManifestSeen.set == nil {
		brwManifestSeen.set = make(map[string]bool)
	}
	if brwManifestSeen.set[manifestURL] {
		return false
	}
	if len(brwManifestSeen.set) >= 32 {
		for key := range brwManifestSeen.set {
			delete(brwManifestSeen.set, key)
			break
		}
	}
	brwManifestSeen.set[manifestURL] = true
	return true
}

// brwManifestIcons is one manifest icon entry.
type brwManifestIcons struct {
	Src   string `json:"src"`
	Sizes string `json:"sizes"`
	Type  string `json:"type"`
}

// brwManifestRaw is the manifest's shape as JSON.
type brwManifestRaw struct {
	Name            string             `json:"name"`
	ShortName       string             `json:"short_name"`
	StartURL        string             `json:"start_url"`
	Display         string             `json:"display"`
	ThemeColor      string             `json:"theme_color"`
	BackgroundColor string             `json:"background_color"`
	Icons           []brwManifestIcons `json:"icons"`
}

// brwParseManifest reads a manifest's bytes into what the reader keeps. The
// icon is the declared one closest to 192 px square — big enough for a tile,
// small enough to matter.
func brwParseManifest(data []byte, manifestURL string) webAppManifest {
	var raw brwManifestRaw
	if err := json.Unmarshal(data, &raw); err != nil {
		return webAppManifest{}
	}
	base, err := url.Parse(manifestURL)
	if err != nil {
		return webAppManifest{}
	}
	manifest := webAppManifest{
		Name:       strings.TrimSpace(raw.Name),
		ShortName:  strings.TrimSpace(raw.ShortName),
		Display:    strings.TrimSpace(raw.Display),
		ThemeColor: strings.TrimSpace(raw.ThemeColor),
		Background: strings.TrimSpace(raw.BackgroundColor),
	}
	if raw.StartURL != "" {
		if start, err := base.Parse(strings.TrimSpace(raw.StartURL)); err == nil {
			manifest.StartURL = start.String()
		}
	}
	best, bestSize := "", 0
	for _, icon := range raw.Icons {
		src := strings.TrimSpace(icon.Src)
		if src == "" {
			continue
		}
		size := 0
		for _, field := range strings.Fields(icon.Sizes) {
			// "192x192" and "any" and "512x512 2x" all arrive; the first
			// number before x is the edge the tile cares about.
			for _, part := range strings.Split(strings.ToLower(field), " ") {
				if x := strings.IndexByte(part, 'x'); x > 0 {
					if n, err := strconv.Atoi(part[:x]); err == nil && n > size {
						size = n
					}
				}
			}
		}
		if best == "" || (size >= 192 && (bestSize < 192 || size < bestSize)) || (bestSize < 192 && size > bestSize) {
			if resolved, err := base.Parse(src); err == nil {
				best, bestSize = resolved.String(), size
			}
		}
	}
	manifest.IconURL, manifest.IconSize = best, bestSize
	return manifest
}

// brwManifestName is the app name a document's manifest carries, preferring
// the short one a tile would show.
func (d *webDocument) brwManifestName() string {
	if d == nil {
		return ""
	}
	if d.Manifest.ShortName != "" {
		return d.Manifest.ShortName
	}
	return d.Manifest.Name
}
