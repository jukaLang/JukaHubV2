package main

// artwork_wikipedia.go — box art from the lead picture of a game's Wikipedia
// article, for games the cover collections do not carry. Only an article whose
// title is the game's title (artworkIndex.match, never the closest guess) and
// whose description says it is a game is taken, so a film or a book of the
// same name is not.

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

var wikipediaAPI = "https://en.wikipedia.org/w/api.php"

const wikipediaMissTTL = 30 * 24 * time.Hour

var wikipediaMisses = &artworkSourceMisses{file: ".wikipedia-missing.json"}

// artworkWebUserAgent names the app and where to reach its authors, which
// Wikimedia asks of automated clients.
const artworkWebUserAgent = "JukaHub (https://github.com/jukaLang/JukaHubV2)"

// artworkWebGet reads one https address, at most limit bytes. 404 and 400 are
// os.ErrNotExist.
func artworkWebGet(ctx context.Context, client *http.Client, address string, limit int64) ([]byte, error) {
	if client == nil {
		client = artworkHTTPClient()
	}
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(rctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", artworkWebUserAgent)
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound || resp.StatusCode == http.StatusBadRequest:
		return nil, os.ErrNotExist
	case resp.StatusCode != http.StatusOK:
		return nil, errors.New("cover source answered " + resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, errors.New("cover source answer is too large")
	}
	return data, nil
}

// artworkWebPicture downloads a picture and returns it as a cover PNG.
func artworkWebPicture(ctx context.Context, client *http.Client, address string) ([]byte, error) {
	data, err := artworkWebGet(ctx, client, address, artworkImageMaxBytes)
	if err != nil {
		return nil, err
	}
	return artworkAsCoverPNG(ctx, data)
}

type wikipediaPage struct {
	Title       string `json:"title"`
	Index       int    `json:"index"`
	Description string `json:"description"`
	PageImage   string `json:"pageimage"`
	Thumbnail   struct {
		Source string `json:"source"`
	} `json:"thumbnail"`
}

// wikipediaPick is the picture of the article about title, "" when no result
// is that game.
func wikipediaPick(raw []byte, title string) (string, error) {
	var answer struct {
		Query struct {
			Pages map[string]wikipediaPage `json:"pages"`
		} `json:"query"`
	}
	if err := json.Unmarshal(raw, &answer); err != nil {
		return "", err
	}
	var pages []wikipediaPage
	for _, p := range answer.Query.Pages {
		// An .svg lead picture is a logo, not a box.
		if strings.Contains(strings.ToLower(p.Description), "game") && p.Thumbnail.Source != "" &&
			!strings.HasSuffix(strings.ToLower(p.PageImage), ".svg") {
			pages = append(pages, p)
		}
	}
	sort.Slice(pages, func(i, j int) bool { return pages[i].Index < pages[j].Index })
	names := make([]string, len(pages))
	for i, p := range pages {
		names[i] = p.Title
	}
	name, ok := newArtworkIndex(names).match(title)
	if !ok {
		return "", nil
	}
	for _, p := range pages {
		if p.Title == name {
			return p.Thumbnail.Source, nil
		}
	}
	return "", nil
}

// fetchWikipediaCover looks a game's title up on Wikipedia.
func fetchWikipediaCover(ctx context.Context, client *http.Client, rom scannedROM, stem string) ([]byte, error) {
	lookup := artworkLookupName(stem)
	if bare, numbered := artworkStripReleaseNumber(lookup); numbered {
		lookup = bare
	}
	title := strings.TrimSpace(artworkStripBareVersion(stripArtworkTagGroups(lookup)))
	if title == "" {
		return nil, os.ErrNotExist
	}
	search := title
	if alias, ok := artworkAliasFor(title); ok {
		search = alias
	}
	search = artworkExpandSeries(search)
	key := rom.Collection + "/" + title
	if wikipediaMisses.recent(key, wikipediaMissTTL) {
		return nil, os.ErrNotExist
	}
	query := url.Values{
		"action": {"query"}, "format": {"json"}, "generator": {"search"},
		"gsrsearch": {search + " video game"}, "gsrlimit": {"8"},
		"prop": {"pageimages|description"}, "piprop": {"thumbnail|name"},
		"pithumbsize": {"400"}, "pilicense": {"any"},
	}
	raw, err := artworkWebGet(ctx, client, wikipediaAPI+"?"+query.Encode(), 1<<20)
	if err != nil {
		return nil, err
	}
	picture, err := wikipediaPick(raw, title)
	if err != nil {
		return nil, err
	}
	if picture == "" {
		wikipediaMisses.note(key, true)
		return nil, os.ErrNotExist
	}
	data, err := artworkWebPicture(ctx, client, picture)
	if err == nil {
		logInfo("art", "%s: cover from Wikipedia", stem)
		wikipediaMisses.note(key, false)
	}
	return data, err
}
