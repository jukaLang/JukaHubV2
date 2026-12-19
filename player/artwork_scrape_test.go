package main

// artwork_scrape_test.go — box art scraping reliability: LaunchBox page
// parsing (full picture, not its preview; region from "Box - Front Image
// (Region)"), retries for a busy server, bad 200 pages and cut-short pictures
// not saved or filed as misses, and a console list retried after an empty
// answer instead of staying missing for the whole run.

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/color"
	"image/png"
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
