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
	"testing"
)

func androidWebViewTestWriteRequest(t *testing.T, dir string, w, h int, serial uint64, scroll int, url string, html string) {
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
	if err := os.WriteFile(filepath.Join(dir, androidWebViewReqFile), []byte(body), 0o644); err != nil {
		t.Fatalf("write req: %v", err)
	}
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

func TestAndroidWebViewReportsAFailedPage(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "nope", http.StatusInternalServerError)
	}))
	defer server.Close()

	dir := t.TempDir()
	androidWebViewTestWriteRequest(t, dir, 160, 120, 11, 0, server.URL+"/broken", "")
	if _, code := handleWebViewFrameCommand([]string{"--webview-frame", dir}); code != 0 {
		t.Fatalf("a failed page must still publish a frame, exited %d", code)
	}
	code, serial, title, _, _, _ := androidWebViewTestReadFrame(t, dir)
	if code != 1 {
		t.Fatalf("failed page code = %d, want 1", code)
	}
	if serial != 11 {
		t.Fatalf("failed page serial = %d, want 11", serial)
	}
	if strings.TrimSpace(title) == "" {
		t.Fatalf("failed page carries no reason")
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
