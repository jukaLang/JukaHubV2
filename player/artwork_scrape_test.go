package main

// artwork_scrape_test.go — box art scraping reliability: LaunchBox page
// parsing (full picture, not its preview; region from "Box - Front Image
// (Region)"), retries for a busy server, bad 200 pages and cut-short pictures
// not saved or filed as misses, and a console list retried after an empty
// answer instead of staying missing for the whole run.

import (
	"bytes"
	"context"
	"crypto/x509"
	"errors"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func testCoverPNG(t *testing.T) []byte {
	t.Helper()
	pic := image.NewRGBA(image.Rect(0, 0, 2, 2))
	pic.Set(0, 0, color.NRGBA{R: 220, G: 40, B: 40, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, pic); err != nil {
		t.Fatalf("encode test PNG: %v", err)
	}
	return buf.Bytes()
}

func TestParseLaunchBoxImagesPrefersFullBoxAndRegion(t *testing.T) {
	page := []byte(`
<div class="games-images-section"><div class="imageContainerGrid">
 <a style="text-decoration: none !important;"
    href="https://images.launchbox-app.com/full-na.jpg"
    data-gameimageid="12" data-toggle="lightbox"
    data-title="Halo: Combat Evolved - Box - Front Image (North America)"
    data-footer="800 x 1146 JPEG</br><a data-gameimageid='12' class='edit-image' href='javascript:'>Edit Image</a>">
    <div class="img-container">
      <img class="imageCard" src="https://images.launchbox-app.com/thumb-na.jpg" width="196" height="281" alt="Halo: Combat Evolved - Box - Front Image" />
      <div class="imgCardText"><p>Box - Front (North America) - 800 x 1146</p></div>
    </div>
 </a>
 <a style="text-decoration: none !important;"
    href="https://images.launchbox-app.com/full-eu.jpg"
    data-gameimageid="13" data-title="Halo: Combat Evolved - Box - Front Image (Europe)">
    <div class="img-container">
      <img class="imageCard" src="https://images.launchbox-app.com/thumb-eu.jpg" alt="Halo: Combat Evolved - Box - Front Image" />
      <div class="imgCardText"><p>Box - Front (Europe) - 758 x 1072</p></div>
    </div>
 </a>
 <a href="https://images.launchbox-app.com/fan.jpg" data-title="Halo: Combat Evolved - Fanart - Box - Front Image">
    <img src="https://images.launchbox-app.com/fan-thumb.jpg" alt="Halo: Combat Evolved - Fanart - Box - Front Image" />
    <p>Fanart - Box - Front (North America)</p>
 </a>
</div></div>`)
	imgs := parseLaunchBoxImages(page)
	if len(imgs) != 2 {
		t.Fatalf("parsed %d images, want 2 front boxes: %+v", len(imgs), imgs)
	}
	want := []launchBoxImage{
		{URL: "https://images.launchbox-app.com/full-na.jpg", Region: "North America"},
		{URL: "https://images.launchbox-app.com/full-eu.jpg", Region: "Europe"},
	}
	for i, w := range want {
		if imgs[i] != w {
			t.Errorf("image %d = %+v, want %+v", i, imgs[i], w)
		}
	}
	launchBoxSortRegions(imgs, []string{"europe"})
	if imgs[0].URL != "https://images.launchbox-app.com/full-eu.jpg" {
		t.Errorf("Europe ROM sorted first to %+v, want the Europe front box", imgs[0])
	}
}

func TestParseLaunchBoxImagesFallbackLayout(t *testing.T) {
	page := []byte(`<div><img src="https://images.launchbox-app.com/only.png"><p>Box - Front (Japan) - 500 x 700</p></div>`)
	imgs := parseLaunchBoxImages(page)
	if len(imgs) != 1 || imgs[0].URL != "https://images.launchbox-app.com/only.png" || imgs[0].Region != "Japan" {
		t.Fatalf("fallback parse = %+v, want only.png in Japan", imgs)
	}
}

func TestParseLaunchBoxResultsReadsPlatformFromCard(t *testing.T) {
	page := []byte(`
<div class="gameCardsContainer"><div class="row" id="cardsContainer">
 <div class="games-grid-card">
  <a class="list-item" href="/games/details/131-super-mario-world">
   <div class="gameCard">
    <div class="cardImgPart"><img src="https://images.launchbox-app.com/thumb-131.jpg" alt="Super Mario World" /></div>
    <div class="cardContent">
     <div class="cardTitle"><h3>Super Mario World</h3><p>Super Nintendo Entertainment System</p></div>
     <p>Also on the Nintendo Switch Online service in another release.</p>
    </div>
   </div>
  </a>
 </div>
 <div class="games-grid-card">
  <a class="list-item" href="/games/details/422003-super-mario-world">
   <div class="gameCard">
    <div class="cardContent">
     <div class="cardTitle"><h3>Super Mario World</h3><p>Windows</p></div>
    </div>
   </div>
  </a>
 </div>
</div></div>`)
	results := parseLaunchBoxResults(page)
	if len(results) != 2 {
		t.Fatalf("parsed %d results, want 2: %+v", len(results), results)
	}
	if results[0].Title != "Super Mario World" || results[0].Platform != "Super Nintendo Entertainment System" {
		t.Errorf("first result = %+v, want Super Mario World on SNES", results[0])
	}
	if results[1].Platform != "Windows" {
		t.Errorf("second result platform = %q, want Windows", results[1].Platform)
	}
	if results[0].Thumb != "https://images.launchbox-app.com/thumb-131.jpg" {
		t.Errorf("first result thumb = %q", results[0].Thumb)
	}
}

func TestLaunchBoxPageChecksTellRealPagesFromChallenges(t *testing.T) {
	realSearch := []byte(`<html><body><div id="cardsContainer"></div></body></html>`)
	emptySearch := []byte(`<html><body><div class="gameCardsContainer"><div id="cardsContainer"></div></div></body></html>`)
	challenge := []byte(`<html><head><title>Just a moment...</title></head><body>Checking your browser</body></html>`)
	if !launchBoxPageLooksLikeSearch(realSearch) || !launchBoxPageLooksLikeSearch(emptySearch) {
		t.Error("a real LaunchBox search page (including one with no results) was not recognized")
	}
	if launchBoxPageLooksLikeSearch(challenge) {
		t.Error("a challenge page was taken for a search page")
	}
	if !launchBoxPageLooksLikeImages([]byte(`<div class="games-images-section"><div class="imageContainerGrid"></div></div>`)) {
		t.Error("a real LaunchBox images page was not recognized")
	}
	if launchBoxPageLooksLikeImages(challenge) {
		t.Error("a challenge page was taken for an images page")
	}
}

func TestArtworkDownloadRejectsErrorPageAndShortPNG(t *testing.T) {
	good := testCoverPNG(t)
	short := good[:len(good)-12] // no closing IEND chunk
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "error.png"):
			_, _ = w.Write([]byte("<!DOCTYPE html><html><body>blocked by proxy</body></html>"))
		case strings.HasSuffix(r.URL.Path, "short.png"):
			_, _ = w.Write(short)
		case strings.HasSuffix(r.URL.Path, "ok.png"):
			_, _ = w.Write(good)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	ctx := context.Background()
	for _, name := range []string{"error", "short"} {
		_, err := artworkDownloadFrom(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts, name)
		if err == nil {
			t.Errorf("%s cover downloaded without error", name)
		} else if errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s cover error = %v, want a failed request that is not cached as a miss", name, err)
		}
	}
	data, err := artworkDownloadFrom(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts, "ok")
	if err != nil || !bytes.Equal(data, good) {
		t.Fatalf("ok cover = %d bytes, err %v; want the PNG", len(data), err)
	}
}

func TestArtworkGetRetriesServerError(t *testing.T) {
	good := testCoverPNG(t)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if hits.Add(1) < 3 {
			http.Error(w, "busy", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write(good)
	}))
	defer srv.Close()
	data, err := artworkDownloadFrom(context.Background(), srv.Client(), srv.URL, "Sys", artworkBoxarts, "Game")
	if err != nil {
		t.Fatalf("artworkDownloadFrom gave up after transient 503s: %v", err)
	}
	if !bytes.Equal(data, good) || hits.Load() != 3 {
		t.Fatalf("download = %d bytes, %d attempts; want the PNG on attempt 3", len(data), hits.Load())
	}
}

func TestScreenScraperPictureDoesNotLeakCredentials(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	base := srv.URL
	srv.Close() // connection refused: the request fails with a *url.Error
	_, err := screenScraperPicture(context.Background(),
		base+"/box.png?devid=dev&devpassword=supersecret&ssid=user&sspassword=secretpass")
	if err == nil {
		t.Fatal("closed server returned a picture")
	}
	var uerr *url.Error
	if errors.As(err, &uerr) {
		t.Fatalf("error still carries the credentialed address: %v", err)
	}
	if strings.Contains(err.Error(), "secret") || strings.Contains(err.Error(), "devpassword") {
		t.Fatalf("error text leaks ScreenScraper credentials: %v", err)
	}
}

func TestArtworkIndexRefreshesStaleCopy(t *testing.T) {
	oldDir := artworkIndexDir
	artworkIndexDir = func() string { return "" }
	defer func() {
		artworkIndexDir = oldDir
		artworkIndexes.Lock()
		artworkIndexes.byKey, artworkIndexes.order = nil, nil
		artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
		artworkIndexes.loading = nil
		artworkIndexes.Unlock()
	}()
	artworkIndexes.Lock()
	artworkIndexes.byKey, artworkIndexes.order = nil, nil
	artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
	artworkIndexes.loading = nil
	artworkIndexes.Unlock()

	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		_, _ = w.Write([]byte(`<html><body><a href="/Sys/Named_Boxarts/Fresh%20Game%20%28USA%29.png">Fresh Game (USA).png</a></body></html>`))
	}))
	defer srv.Close()
	ctx := context.Background()
	key := artworkIndexKey(srv.URL, "Sys", artworkBoxarts)
	stale := newArtworkIndex([]string{"Old Game (USA)"})
	artworkIndexes.Lock()
	artworkIndexes.byKey = map[string]*artworkIndex{key: stale}
	artworkIndexes.order = []string{key}
	artworkIndexes.stale = map[string]time.Time{key: time.Now()}
	artworkIndexes.Unlock()
	if _, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts); err != nil {
		t.Fatalf("held stale copy: %v", err)
	}
	if hits.Load() != 0 {
		t.Fatalf("held stale copy was refreshed %d times, want 0", hits.Load())
	}
	artworkIndexes.Lock()
	artworkIndexes.stale[key] = time.Now().Add(-2 * artworkIndexRetry)
	artworkIndexes.Unlock()
	idx, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts)
	if err != nil || idx == nil || idx == stale {
		t.Fatalf("expired stale copy = %v, %v; want a fresh list", idx, err)
	}
	if idx.fetched.IsZero() || hits.Load() != 1 {
		t.Fatalf("fresh list fetched=%v hits=%d, want a dated list after one request", !idx.fetched.IsZero(), hits.Load())
	}
	if got, ok := idx.match("Fresh Game"); !ok || got != "Fresh Game (USA)" {
		t.Errorf("match(Fresh Game) = %q, %v; want Fresh Game (USA)", got, ok)
	}
}

func TestLaunchBoxSearchTitleDropsPunctuation(t *testing.T) {
	cases := map[string]string{
		"Pokemon - Red Version":                    "Pokemon Red Version",
		"The Legend of Zelda - A Link to the Past": "The Legend of Zelda A Link to the Past",
		"Spider-Man":                          "Spider Man",
		"Sonic & Knuckles":                    "Sonic & Knuckles",
		"  Mega   Man - Dr. Wily's Revenge  ": "Mega Man Dr Wily s Revenge",
	}
	for in, want := range cases {
		if got := launchBoxSearchTitle(in); got != want {
			t.Errorf("launchBoxSearchTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestArtworkGitHubMirrorFallback covers the public thumbnail server being
// empty: the picture names come from one GitHub tree call, titles and snaps
// are cached beside box arts from the same call, the PNGs come from GitHub
// raw, and a failed mirror is not filed as a missing cover.
func TestArtworkGitHubMirrorFallback(t *testing.T) {
	oldDir := artworkIndexDir
	oldPublic, oldAPI, oldRaw := artworkPublicLibretroBase, artworkGitHubAPIBase, artworkGitHubRawBase
	dir := t.TempDir()
	artworkIndexDir = func() string { return dir }
	defer func() {
		artworkIndexDir = oldDir
		artworkPublicLibretroBase, artworkGitHubAPIBase, artworkGitHubRawBase = oldPublic, oldAPI, oldRaw
		artworkIndexes.Lock()
		artworkIndexes.byKey, artworkIndexes.order = nil, nil
		artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
		artworkIndexes.loading = nil
		artworkIndexes.Unlock()
	}()
	artworkIndexes.Lock()
	artworkIndexes.byKey, artworkIndexes.order = nil, nil
	artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
	artworkIndexes.loading = nil
	artworkIndexes.Unlock()

	good := testCoverPNG(t)
	var treeHits, rawHits atomic.Int32
	var failRaw atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/git/trees/master"):
			treeHits.Add(1)
			if r.URL.Query().Get("recursive") != "1" {
				t.Errorf("tree request missing recursive=1: %q", r.URL.RawQuery)
			}
			_, _ = w.Write([]byte(`{"truncated":false,"tree":[
				{"path":"Named_Boxarts/Advance Wars (USA).png"},
				{"path":"Named_Titles/Advance Wars (USA).png"},
				{"path":"Named_Boxarts/Other (Japan).png"},
				{"path":"README.md"}]}`))
		case strings.HasPrefix(r.URL.Path, "/libretro-thumbnails/Nintendo_-_Game_Boy/master/Named_Boxarts/"):
			rawHits.Add(1)
			if failRaw.Load() {
				http.Error(w, "busy", http.StatusServiceUnavailable)
				return
			}
			if r.URL.Path != "/libretro-thumbnails/Nintendo_-_Game_Boy/master/Named_Boxarts/Advance Wars (USA).png" {
				http.NotFound(w, r)
				return
			}
			_, _ = w.Write(good)
		default:
			http.NotFound(w, r) // the empty thumbnail server
		}
	}))
	defer srv.Close()
	artworkPublicLibretroBase, artworkGitHubAPIBase, artworkGitHubRawBase = srv.URL, srv.URL, srv.URL

	ctx := context.Background()
	idx, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Nintendo - Game Boy", artworkBoxarts)
	if err != nil || idx == nil {
		t.Fatalf("GitHub box-art list = %v, %v; want a list", idx, err)
	}
	if got, ok := idx.match("Advance Wars (USA)"); !ok || got != "Advance Wars (USA)" {
		t.Errorf("GitHub list match = %q, %v; want Advance Wars (USA)", got, ok)
	}
	if treeHits.Load() != 1 || rawHits.Load() != 0 {
		t.Errorf("after box-art list: tree=%d raw=%d, want tree=1 raw=0", treeHits.Load(), rawHits.Load())
	}
	// Its titles list came from the same tree call and is now on the card.
	if _, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Nintendo - Game Boy", artworkTitles); err != nil {
		t.Fatalf("titles list from GitHub cache: %v", err)
	}
	if treeHits.Load() != 1 {
		t.Errorf("titles list asked GitHub again: tree=%d, want 1", treeHits.Load())
	}
	data, err := artworkDownloadCover(ctx, srv.Client(), srv.URL, "Nintendo - Game Boy", "Advance Wars (USA)")
	if err != nil || !bytes.Equal(data, good) {
		t.Fatalf("GitHub cover = %d bytes, %v; want the PNG", len(data), err)
	}
	if rawHits.Load() != 1 {
		t.Errorf("cover download raw hits = %d, want 1", rawHits.Load())
	}
	if _, err := artworkDownloadCover(ctx, srv.Client(), srv.URL, "Nintendo - Game Boy", "Missing (USA)"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("missing cover error = %v, want os.ErrNotExist", err)
	}
	failRaw.Store(true)
	if _, err := artworkDownloadCover(ctx, srv.Client(), srv.URL, "Nintendo - Game Boy", "Advance Wars (USA)"); err == nil || errors.Is(err, os.ErrNotExist) {
		t.Errorf("failed mirror + missing server error = %v, want a non-miss failure", err)
	}
}

// TestArtworkDownloadFallsBackToPlainHTTP covers the certificate-error path for
// covers: the thumbnail server is still asked as base + relative path, so a
// certificate failure switches its picture downloads to plain http as lists are.
func TestArtworkDownloadFallsBackToPlainHTTP(t *testing.T) {
	oldPlain := artworkPlainHTTP.Load()
	oldHold := artworkGitHubHoldUntil.Load()
	artworkPlainHTTP.Store(false)
	artworkGitHubHoldUntil.Store(0)
	defer func() {
		artworkPlainHTTP.Store(oldPlain)
		artworkGitHubHoldUntil.Store(oldHold)
		artworkIndexes.Lock()
		artworkIndexes.byKey, artworkIndexes.order = nil, nil
		artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
		artworkIndexes.loading = nil
		artworkIndexes.Unlock()
	}()
	good := testCoverPNG(t)
	var httpsHits, plainHits, rawHits atomic.Int32
	client := &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
		var status int
		var body []byte
		switch {
		case r.URL.Host == "raw.githubusercontent.com":
			rawHits.Add(1)
			status = http.StatusNotFound
		case r.URL.Host == "thumbnails.libretro.com" && r.URL.Scheme == "https":
			httpsHits.Add(1)
			return nil, x509.UnknownAuthorityError{}
		case r.URL.Host == "thumbnails.libretro.com" && r.URL.Scheme == "http":
			plainHits.Add(1)
			status, body = http.StatusOK, good
		default:
			t.Errorf("unexpected request %s", r.URL)
			status = http.StatusNotFound
		}
		return &http.Response{
			StatusCode: status,
			Body:       io.NopCloser(bytes.NewReader(body)),
			Header:     make(http.Header),
			Request:    r,
		}, nil
	})}
	data, err := artworkDownloadCover(context.Background(), client, "https://thumbnails.libretro.com", "Nintendo - Game Boy", "Advance Wars (USA)")
	if err != nil || !bytes.Equal(data, good) {
		t.Fatalf("plain-http cover = %d bytes, %v; want the PNG", len(data), err)
	}
	if httpsHits.Load() != 1 || plainHits.Load() != 1 || rawHits.Load() != 1 {
		t.Errorf("hits https=%d plain=%d raw=%d, want 1 each", httpsHits.Load(), plainHits.Load(), rawHits.Load())
	}
	if !artworkPlainHTTP.Load() {
		t.Error("certificate failure did not switch the thumbnail server to plain http")
	}
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestArtworkGitHubRepoOverrides(t *testing.T) {
	if got := artworkGitHubRepo("Atari - 8-bit"); got != "Atari_-_8-bit_Family" {
		t.Errorf("Atari repo = %q", got)
	}
	if got := artworkGitHubRepo("Nintendo - Super Nintendo Entertainment System"); got != "Nintendo_-_Super_Nintendo_Entertainment_System" {
		t.Errorf("SNES repo = %q", got)
	}
}

func TestArtworkIndexRetriesEmptyList(t *testing.T) {
	oldDir := artworkIndexDir
	artworkIndexDir = func() string { return "" }
	defer func() {
		artworkIndexDir = oldDir
		artworkIndexes.Lock()
		artworkIndexes.byKey, artworkIndexes.order = nil, nil
		artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
		artworkIndexes.loading = nil
		artworkIndexes.Unlock()
	}()
	artworkIndexes.Lock()
	artworkIndexes.byKey, artworkIndexes.order = nil, nil
	artworkIndexes.failed, artworkIndexes.empty, artworkIndexes.stale = nil, nil, nil
	artworkIndexes.loading = nil
	artworkIndexes.Unlock()

	var hits atomic.Int32
	var serveList atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if !serveList.Load() {
			http.Error(w, "busy listing", http.StatusForbidden)
			return
		}
		_, _ = w.Write([]byte(`<html><body><a href="/Sys/Named_Boxarts/Game%20%28USA%29.png">Game (USA).png</a></body></html>`))
	}))
	defer srv.Close()

	ctx := context.Background()
	idx, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts)
	if err != nil || idx != nil {
		t.Fatalf("first listing = %v, %v; want no list and no error", idx, err)
	}
	if _, err := artworkIndexOf(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts); err != nil {
		t.Fatalf("held listing call: %v", err)
	}
	if hits.Load() != 1 {
		t.Fatalf("held empty list was asked %d times, want 1", hits.Load())
	}
	key := artworkIndexKey(srv.URL, "Sys", artworkBoxarts)
	artworkIndexes.Lock()
	artworkIndexes.empty[key] = time.Now().Add(-2 * artworkIndexRetry)
	artworkIndexes.Unlock()
	serveList.Store(true)
	idx, err = artworkIndexOf(ctx, srv.Client(), srv.URL, "Sys", artworkBoxarts)
	if err != nil || idx == nil {
		t.Fatalf("listing after hold = %v, %v; want the list", idx, err)
	}
	if got, ok := idx.match("Game"); !ok || got != "Game (USA)" {
		t.Errorf("match(Game) = %q, %v; want Game (USA)", got, ok)
	}
}
