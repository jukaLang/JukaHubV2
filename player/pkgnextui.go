package main

// pkgnextui.go — the NextUI Pak Store as a second catalogue source for the
// Packages screen.
//
// The registry (packages.go) only lists a few paks. The community's own
// catalogue is the Pak Store's storefront.json (LoveRetro/nextui-pak-store,
// also used by NX Redux, which shares the pak format and the store). Every pak
// there names the GitHub repository it releases from, the asset it ships and
// the platform folders ("tg5040", "tg5050", …) it supports, which is all the
// store needs to offer an install: the pak archive unpacks and installs like
// any package, and pkgAdaptPaks (pkgpak.go) turns it into an app on the stock
// OS.
//
// What is offered: paks that are not disabled and not experimental, that
// support the platform in hand and that are tools (type TOOL). Emulator paks
// are left out: they install into Emus/ for a firmware that boots systems from
// it, which the stock OS never does.
//
// The entries are merged into the registry list before it is parsed and
// cached, so they appear on the "NextUI paks" shelf, in search, and offline
// like every other package.

import (
	"context"
	"encoding/json"
	"strings"
	"time"
)

// pkgNextUIStorefrontURL is the Pak Store's catalogue. It is the same file the
// Pak Store on the device reads.
const pkgNextUIStorefrontURL = "https://raw.githubusercontent.com/LoveRetro/nextui-pak-store/refs/heads/gh-pages/storefront.json"

// pkgNextUIShelf names the store shelf the paks are listed on. It is not one of
// the static pkgShelves, so pkgCategoryFor makes a shelf of it.
const pkgNextUIShelf = "NextUI paks"

// pkgNextUIStorefront is the part of storefront.json the store reads.
type pkgNextUIStorefront struct {
	Paks []pkgNextUIPak `json:"paks"`
}

// pkgNextUIPak is one pak in the storefront.
type pkgNextUIPak struct {
	Name            string            `json:"name"`
	StorefrontName  string            `json:"storefront_name"`
	Version         string            `json:"version"`
	Type            string            `json:"type"`
	Description     string            `json:"description"`
	Author          string            `json:"author"`
	RepoURL         string            `json:"repo_url"`
	ReleaseFilename string            `json:"release_filename"`
	Platforms       []string          `json:"platforms"`
	Disabled        bool              `json:"disabled"`
	Experimental    bool              `json:"experimental"`
	Changelog       map[string]string `json:"changelog"`
}

// pkgNextUIPakEntry is a pak written as a registry entry, so the store's usual
// parser (pkgParseCatalog) reads it with no special case.
type pkgNextUIPakEntry struct {
	Name        string `json:"name"`
	Author      string `json:"author,omitempty"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Download    string `json:"download"`
	Category    string `json:"category"`
	Homepage    string `json:"homepage,omitempty"`
	Changelog   string `json:"changelog,omitempty"`
}

// pkgNextUIStoreFetcher downloads the storefront. A variable so a test can
// answer without a network.
var pkgNextUIStoreFetcher = func(ctx context.Context) (string, error) {
	return fetchURLContext(ctx, pkgNextUIStorefrontURL, 15*time.Second)
}

// pkgNextUIPakDisplayName is the name a pak is listed under.
func pkgNextUIPakDisplayName(p pkgNextUIPak) string {
	if name := strings.TrimSpace(p.StorefrontName); name != "" {
		return name
	}
	return strings.TrimSpace(p.Name)
}

// pkgNextUIPakSupports reports whether a pak says it supports platform. Unlike
// a pak folder's own pak.json, a storefront entry always states its platforms;
// one that states none is not offered, because nothing says it runs here.
func pkgNextUIPakSupports(p pkgNextUIPak, platform string) bool {
	for _, x := range p.Platforms {
		x = strings.ToLower(strings.TrimSpace(x))
		if x == platform || (x == "tg3040" && platform == "tg5040") {
			return true
		}
	}
	return false
}

// pkgNextUIPakDownload builds the release asset's URL from the repository, the
// version (which is the release tag) and the asset's file name. A repository
// written without a scheme, with a trailing slash or with ".git" still gives
// the right URL; anything missing gives "".
func pkgNextUIPakDownload(repo, version, filename string) string {
	repo = strings.TrimSpace(repo)
	version = strings.TrimSpace(version)
	filename = strings.TrimSpace(filename)
	if repo == "" || version == "" || filename == "" {
		return ""
	}
	if !strings.HasPrefix(repo, "https://") && !strings.HasPrefix(repo, "http://") {
		repo = "https://" + repo
	}
	repo = strings.TrimSuffix(repo, "/")
	repo = strings.TrimSuffix(repo, ".git")
	repo = strings.TrimSuffix(repo, "/")
	return repo + "/releases/download/" + version + "/" + filename
}

// pkgNextUIPakItems reads the storefront and turns the paks for platform into
// registry entries, skipping what the store cannot offer here (see the file
// comment) and duplicate names. The entries keep the storefront's order.
func pkgNextUIPakItems(raw []byte, platform string) ([]json.RawMessage, error) {
	var sf pkgNextUIStorefront
	if err := json.Unmarshal(raw, &sf); err != nil {
		return nil, err
	}
	seen := make(map[string]bool, len(sf.Paks))
	out := make([]json.RawMessage, 0, len(sf.Paks))
	for _, p := range sf.Paks {
		if p.Disabled || p.Experimental {
			continue
		}
		if !strings.EqualFold(strings.TrimSpace(p.Type), "TOOL") {
			continue
		}
		if !pkgNextUIPakSupports(p, platform) {
			continue
		}
		name := pkgNextUIPakDisplayName(p)
		if name == "" {
			continue
		}
		download := pkgNextUIPakDownload(p.RepoURL, p.Version, p.ReleaseFilename)
		if download == "" {
			continue
		}
		key := packageDirName(name)
		if seen[key] {
			continue
		}
		seen[key] = true
		entry := pkgNextUIPakEntry{
			Name:        name,
			Author:      strings.TrimSpace(p.Author),
			Description: strings.TrimSpace(p.Description),
			Version:     strings.TrimSpace(p.Version),
			Download:    download,
			Category:    pkgNextUIShelf,
			Homepage:    strings.TrimSpace(p.RepoURL),
		}
		if notes := strings.TrimSpace(p.Changelog[strings.TrimSpace(p.Version)]); notes != "" {
			entry.Changelog = notes
		}
		b, err := json.Marshal(entry)
		if err != nil {
			continue
		}
		out = append(out, b)
	}
	return out, nil
}

// pkgMergeCatalog appends entries to a registry list, giving the list the
// store parses and caches in one place.
func pkgMergeCatalog(registry []byte, extra []json.RawMessage) ([]byte, error) {
	var items []json.RawMessage
	if err := json.Unmarshal(registry, &items); err != nil {
		return nil, err
	}
	items = append(items, extra...)
	return json.Marshal(items)
}
