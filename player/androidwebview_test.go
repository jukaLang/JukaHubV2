package main

// androidwebview_test.go exercises the renderer side of the WebView bridge the
// way AndroidRT does: write a request file, run `--webview-frame`, then read
// the frame file back and check the header the C client parses, the pixels
// the page produced and the reason a failure carries.

import (
	"encoding/binary"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func androidWebViewTestWriteRequest(t *testing.T, dir string, w, h int, serial uint64, scroll int, url string, html string) {
	t.Helper()
	androidWebViewTestWriteRequestFresh(t, dir, w, h, serial, scroll, url, html, true)
}

func androidWebViewTestWriteRequestFresh(t *testing.T, dir string, w, h int, serial uint64, scroll int, url string, html string, fresh bool) {
	t.Helper()
	body := "ANDROIDRTWV1\n"
	body += fmt.Sprintf("%d %d\n", w, h)
	body += fmt.Sprintf("%d\n", serial)
	body += fmt.Sprintf("%d\n", scroll)
	body += url + "\n"
	if html == "" {
		body += "0\n\n"
	} else {
		body += "1\n\n"
		if err := os.WriteFile(filepath.Join(dir, androidWebViewHtmlFile), []byte(html), 0o644); err != nil {
			t.Fatalf("write req.html: %v", err)
		}
	}
	if fresh {
		body += "1\n"
	} else {
		body += "0\n"
	}
	if err := os.WriteFile(filepath.Join(dir, androidWebViewReqFile), []byte(body), 0o644); err != nil {
		t.Fatalf("write req: %v", err)
	}
}

// androidWebViewTestWaitFrame waits for the frame the given request's serial
// asked for: the watching renderer answers asynchronously.
func androidWebViewTestWaitFrame(t *testing.T, dir string, want uint64) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		data, err := os.ReadFile(filepath.Join(dir, androidWebViewFrameFile))
		if err == nil {
			if nl := strings.IndexByte(string(data), '\n'); nl > 0 {
				var w, h, code, titleLen int
				var serial uint64
				if _, err := fmt.Sscanf(string(data[:nl]), "ANDROIDRTWV1 %d %d %d %d %d", &w, &h, &code, &serial, &titleLen); err == nil && serial == want {
					return
				}
			}
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("no frame for serial %d arrived", want)
}

// androidWebViewTestReadFrame parses the frame exactly as webview.c does.
func androidWebViewTestReadFrame(t *testing.T, dir string) (code int, serial uint64, title string, px []byte, w, h int) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(dir, androidWebViewFrameFile))
	if err != nil {
		t.Fatalf("read frame: %v", err)
	}
	nl := strings.IndexByte(string(data), '\n')
	if nl < 0 {
		t.Fatalf("frame has no header line")
	}
	var titleLen int
	if _, err := fmt.Sscanf(string(data[:nl]), "ANDROIDRTWV1 %d %d %d %d %d", &w, &h, &code, &serial, &titleLen); err != nil {
		t.Fatalf("frame header %q: %v", data[:nl], err)
	}
	rest := data[nl+1:]
	if titleLen < 0 || titleLen > len(rest) {
		t.Fatalf("frame title length %d does not fit %d bytes", titleLen, len(rest))
	}
	title = string(rest[:titleLen])
	px = rest[titleLen:]
	return code, serial, title, px, w, h
}

func TestAndroidWebViewRendersAPageForTheRuntime(t *testing.T) {
	page := `<!doctype html><html><head><title>Hub Test Page</title></head>
<body><h1>JukaHub WebView</h1><p>This paragraph is drawn by the Browser's painter.</p></body></html>`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}))
	defer server.Close()

	dir := t.TempDir()
	androidWebViewTestWriteRequest(t, dir, 320, 240, 7, 0, server.URL+"/page", "")
	if handled, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); !handled || code != 0 {
		t.Fatalf("handleWebViewFrameCommand = handled %v, code %d", handled, code)
	}
	code, serial, title, px, w, h := androidWebViewTestReadFrame(t, dir)
	if code != 0 {
		t.Fatalf("render failed: code %d (%s)", code, title)
	}
	if serial != 7 {
		t.Fatalf("frame serial = %d, want the request's 7", serial)
	}
	if w != 320 || h != 240 {
		t.Fatalf("frame is %dx%d, want the request's 320x240", w, h)
	}
	if len(px) != w*h*4 {
		t.Fatalf("frame holds %d pixel bytes, want %d", len(px), w*h*4)
	}
	if !strings.Contains(title, "Hub Test Page") {
		t.Fatalf("frame title = %q, want the page's <title>", title)
	}
	// The page is white paper with dark text: a blank frame would be one
	// colour everywhere, so find a pixel that is not the paper.
	paper := binary.LittleEndian.Uint32(px[0:4])
	distinct := 0
	for i := 0; i+4 <= len(px); i += 4 {
		if binary.LittleEndian.Uint32(px[i:i+4]) != paper {
			distinct++
		}
	}
	if distinct < 20 {
		t.Fatalf("frame has %d pixels that differ from the paper: the page did not draw", distinct)
	}
}

func TestAndroidWebViewRendersInlineMarkup(t *testing.T) {
	dir := t.TempDir()
	androidWebViewTestWriteRequest(t, dir, 200, 160, 3, 0, "", "<html><body><p>Inline markup from loadData</p></body></html>")
	if _, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); code != 0 {
		t.Fatalf("inline render exited %d", code)
	}
	code, serial, _, px, w, h := androidWebViewTestReadFrame(t, dir)
	if code != 0 || serial != 3 || w != 200 || h != 160 {
		t.Fatalf("inline frame = code %d, serial %d, %dx%d", code, serial, w, h)
	}
	if len(px) != w*h*4 {
		t.Fatalf("inline frame holds %d pixel bytes", len(px))
	}
}

// A page that cannot be reached comes back as the Browser's own card: the
// frame says code 1 with the Browser's sentence, and the card is drawn rather
// than left as a blank rectangle. The title is what the runtime hands an app's
// WebViewClient.onReceivedError as its description (webview.c copies it into
// the callback alongside code 1 and the page's address; the C bridge test
// pins the callback itself), so it must be the Browser's reason, one line.
func TestAndroidWebViewReportsAFailedPage(t *testing.T) {
	dir := t.TempDir()
	androidWebViewTestWriteRequest(t, dir, 160, 120, 11, 0, "ftp://example.com/page", "")
	if _, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); code != 0 {
		t.Fatalf("a failed page must still publish a frame, exited %d", code)
	}
	code, serial, title, px, w, h := androidWebViewTestReadFrame(t, dir)
	if code != 1 {
		t.Fatalf("failed page code = %d, want 1", code)
	}
	if serial != 11 {
		t.Fatalf("failed page serial = %d, want 11", serial)
	}
	if strings.TrimSpace(title) == "" {
		t.Fatalf("failed page carries no reason")
	}
	if strings.ContainsAny(title, "\n\r") {
		t.Fatalf("failed page's reason is %q, want one line (it becomes onReceivedError's description)", title)
	}
	if !strings.Contains(title, "only http and https pages are supported") {
		t.Fatalf("failed page's reason is %q, want the Browser's sentence for a refused scheme", title)
	}
	paper := binary.LittleEndian.Uint32(px[0:4])
	distinct := 0
	for i := 0; i+4 <= len(px); i += 4 {
		if binary.LittleEndian.Uint32(px[i:i+4]) != paper {
			distinct++
		}
	}
	if distinct < 20 {
		t.Fatalf("the failure frame is blank (%d pixels differ from %dx%d paper): the card did not draw", distinct, w, h)
	}
}

// Scrolling a page inside an app must not download it again: the watching
// renderer keeps the page it loaded and re-lays it out at the new offset, while
// an explicit reload still goes to the server. This is the regression for the
// per-request renderer, where every scroll step re-fetched the page.
func TestAndroidWebViewScrollReusesTheLoadedPage(t *testing.T) {
	page := `<!doctype html><html><head><title>A Long Page</title></head><body>`
	for i := 0; i < 60; i++ {
		page += fmt.Sprintf("<p>Paragraph %d of a long page the view scrolls through.</p>", i)
	}
	page += `</body></html>`
	var fetches int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/long" {
			http.NotFound(w, r)
			return
		}
		atomic.AddInt32(&fetches, 1)
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		fmt.Fprint(w, page)
	}))
	defer server.Close()

	dir := t.TempDir()
	stop := make(chan struct{})
	served := make(chan struct{})
	go func() {
		defer close(served)
		androidWebViewWatchRequests(dir, stop)
	}()
	defer func() {
		close(stop)
		<-served
	}()

	androidWebViewTestWriteRequest(t, dir, 320, 200, 1, 0, server.URL+"/long", "")
	androidWebViewTestWaitFrame(t, dir, 1)
	if got := atomic.LoadInt32(&fetches); got != 1 {
		t.Fatalf("loading the page fetched it %d times, want 1", got)
	}

	for _, serial := range []uint64{2, 3} {
		androidWebViewTestWriteRequestFresh(t, dir, 320, 200, serial, int(serial)*4, server.URL+"/long", "", false)
		androidWebViewTestWaitFrame(t, dir, serial)
	}
	if got := atomic.LoadInt32(&fetches); got != 1 {
		t.Fatalf("two scroll steps fetched the page %d times in total, want the 1 load that already happened", got)
	}

	androidWebViewTestWriteRequest(t, dir, 320, 200, 4, 0, server.URL+"/long", "")
	androidWebViewTestWaitFrame(t, dir, 4)
	if got := atomic.LoadInt32(&fetches); got != 2 {
		t.Fatalf("an explicit reload left %d fetches in total, want 2 (the load and the reload)", got)
	}
}

// A page's <link rel=stylesheet> is fetched through the Browser's own loader:
// the WebView does not parse the markup on its own any more, so an app's page
// carries the site's CSS exactly as the Browser's does.
func TestAndroidWebViewLoadsPagesThroughTheBrowser(t *testing.T) {
	var sheets int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/style.css":
			atomic.AddInt32(&sheets, 1)
			w.Header().Set("Content-Type", "text/css")
			fmt.Fprint(w, "h1 { color: #b00b00; }")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			fmt.Fprint(w, `<!doctype html><html><head><title>Styled</title>`+
				`<link rel="stylesheet" href="/style.css"></head>`+
				`<body><h1>With the site's own CSS</h1></body></html>`)
		}
	}))
	defer server.Close()

	dir := t.TempDir()
	androidWebViewTestWriteRequest(t, dir, 320, 200, 5, 0, server.URL+"/styled", "")
	if _, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); code != 0 {
		t.Fatalf("styled render exited %d", code)
	}
	code, _, title, px, w, h := androidWebViewTestReadFrame(t, dir)
	if code != 0 {
		t.Fatalf("styled page code = %d (%s)", code, title)
	}
	if got := atomic.LoadInt32(&sheets); got == 0 {
		t.Fatalf("the page's linked style sheet was never requested: the WebView is not loading through the Browser")
	}
	// The sheet's red heading has to be on the frame for the fetch to matter.
	red := uint32(0)
	for i := 0; i+4 <= len(px); i += 4 {
		// The frame is ARGB8888 bytes, so on a little-endian read the red byte
		// is the third one (blue, green, red, alpha).
		p := binary.LittleEndian.Uint32(px[i : i+4])
		r8, g8, b8 := (p>>16)&0xff, (p>>8)&0xff, p&0xff
		if r8 > 0x80 && g8 < 0x60 && b8 < 0x60 {
			red++
		}
	}
	if red == 0 {
		t.Fatalf("no red heading pixels in a %dx%d frame: the linked style sheet was fetched but not applied", w, h)
	}
}

func TestAndroidWebViewRequestMustBeTheRuntimesFormat(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, androidWebViewReqFile), []byte("not a request\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); code == 0 {
		t.Fatalf("a malformed request was accepted")
	}
	if _, err := os.Stat(filepath.Join(dir, androidWebViewFrameFile)); !os.IsNotExist(err) {
		t.Fatalf("a malformed request published a frame")
	}
}
