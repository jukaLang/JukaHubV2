package main

// browser_progress_test.go covers the reader's two-stage first paint: the
// parsed page is published before images, and each image becomes visible as
// its bytes arrive. Both are what keep a TrimUI from showing an empty loading
// card while a hero photograph crawls over Wi-Fi.

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestBrowsePublishesPageBeforeImages(t *testing.T) {
	var imageRequests atomic.Int32
	picture := pngBytes(t, 2, 2)
	published := make(chan struct{})
	var publishOnce sync.Once
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><head><title>Progressive page</title></head><body>`+
				`<img src="/pic.png" alt="A picture"><p>Body copy</p></body></html>`)
		case "/pic.png":
			imageRequests.Add(1)
			// The picture is only answered once the page is published, so a
			// load that waited for its pictures would never publish. The
			// request itself may start earlier: the markup prefetch does.
			select {
			case <-published:
			case <-time.After(5 * time.Second):
				t.Error("page was not published while its picture was still loading")
			}
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	var partial browserPage
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/"}, webJSLoadGeneration(), func(p browserPage) {
		partial = p
		publishOnce.Do(func() { close(published) })
	})
	if partial.Doc == nil || len(partial.Doc.Blocks) == 0 {
		t.Fatalf("partial page had no document: %+v", partial)
	}
	if !strings.Contains(partial.Text, "Body copy") {
		t.Fatalf("partial page text lost its content: %q", partial.Text)
	}
	if page.Doc == nil || page.Doc != partial.Doc {
		t.Fatalf("final page did not keep the document the partial paint used")
	}
	// The page load returns once the page is on screen; its picture pass keeps
	// running on the load's own context, so the image arrives on the same
	// document a moment later.
	deadline := time.Now().Add(3 * time.Second)
	for {
		page.Doc.imageMu.Lock()
		_, haveImage := page.Doc.Images[srv.URL+"/pic.png"]
		page.Doc.imageMu.Unlock()
		if haveImage {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("final document did not receive the fetched image")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := imageRequests.Load(); got != 1 {
		t.Fatalf("image pass ran %d times, want one", got)
	}
}

// TestBrowsePicturePassOutlivesDownloadContext proves a page's pictures keep
// arriving after its download context is canceled when the page result is
// published. They run on the page-lifetime context carried beside the load
// context, and stop only when a new page or leaving the Browser cancels it.
func TestBrowsePicturePassOutlivesDownloadContext(t *testing.T) {
	started := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseImage := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseImage()
	picture := pngBytes(t, 2, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><head><title>Slow picture</title></head><body>`+
				`<img src="/slow.png" alt="A picture"><p>Body copy</p></body></html>`)
		case "/slow.png":
			close(started)
			<-release
			w.Header().Set("Content-Type", "image/png")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	parent := context.Background()
	loadCtx, loadCancel := context.WithCancel(parent)
	assetCtx, assetCancel := context.WithCancel(parent)
	defer assetCancel()
	navCtx := context.WithValue(loadCtx, browserAssetContextKey{}, assetCtx)
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/", Context: navCtx}, webJSLoadGeneration(), func(browserPage) {})
	if page.Doc == nil {
		t.Fatal("page had no document")
	}
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("picture pass never requested the slow picture")
	}
	// The download is over: this is what browserLoadNavigation does when the
	// page result returns. The picture request already on the wire must finish.
	loadCancel()
	releaseImage()
	key := srv.URL + "/slow.png"
	deadline := time.Now().Add(2 * time.Second)
	for {
		page.Doc.imageMu.Lock()
		_, have := page.Doc.Images[key]
		page.Doc.imageMu.Unlock()
		if have {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("picture was dropped when the page download context was canceled")
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestFetchWebImagesPublishesBeforePassCompletes(t *testing.T) {
	slowStarted := make(chan struct{})
	releaseSlow := make(chan struct{})
	picture := pngBytes(t, 2, 2)
	var releaseOnce sync.Once
	release := func() { releaseOnce.Do(func() { close(releaseSlow) }) }
	defer release()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		switch r.URL.Path {
		case "/slow.png":
			close(slowStarted)
			<-releaseSlow
			w.Write(picture)
		case "/fast.png":
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	doc := parseWebPage(`<img src="/fast.png"><img src="/slow.png">`, "", srv.URL+"/")
	done := make(chan struct{})
	go func() {
		fetchWebImages(doc)
		close(done)
	}()

	select {
	case <-slowStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("image pass never requested the slow image")
	}

	fastKey := srv.URL + "/fast.png"
	deadline := time.Now().Add(3 * time.Second)
	for {
		doc.imageMu.Lock()
		_, haveImage := doc.Images[fastKey]
		doc.imageMu.Unlock()
		if haveImage {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("fast image did not reach the document while the slow image was still in flight")
		}
		time.Sleep(10 * time.Millisecond)
	}

	release()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("image pass did not finish after the slow image was released")
	}
}

// TestBrowseEarlyPageSharesItsPictures proves the page drawn while scripts run
// and the finished page download a picture once between them.
func TestBrowseEarlyPageSharesItsPictures(t *testing.T) {
	picture := pngBytes(t, 2, 2)
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/":
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<html><head><title>Twice</title></head><body>`+
				`<img src="/once.png" alt="A picture"><p>Body copy</p>`+
				`<script>var p=document.createElement("p");p.textContent="Added by script";document.body.appendChild(p)</script></body></html>`)
		case "/once.png":
			hits.Add(1)
			time.Sleep(50 * time.Millisecond)
			w.Header().Set("Content-Type", "image/png")
			w.Header().Set("Cache-Control", "no-store")
			w.Write(picture)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	assetCtx, assetCancel := context.WithCancel(context.Background())
	defer assetCancel()
	navCtx := context.WithValue(context.Background(), browserAssetContextKey{}, assetCtx)
	var early *webDocument
	page := browseWebPageResult(browserNavigation{URL: srv.URL + "/", Context: navCtx}, webJSLoadGeneration(), func(p browserPage) {
		if early == nil {
			early = p.Doc
		}
	})
	if page.Doc == nil || early == nil {
		t.Fatal("expected an early page and a finished one")
	}
	key := srv.URL + "/once.png"
	deadline := time.Now().Add(3 * time.Second)
	for {
		idle := true
		have := false
		for _, doc := range []*webDocument{early, page.Doc} {
			doc.imageMu.Lock()
			idle = idle && doc.imagePasses == 0
			_, ok := doc.Images[key]
			have = have || ok
			doc.imageMu.Unlock()
		}
		if idle && have {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("picture never arrived")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if got := hits.Load(); got != 1 {
		t.Fatalf("picture downloaded %d times, want once", got)
	}
}
