package main

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/andybalholm/brotli"
)

// The browser offers Brotli beside gzip and decodes it in process, and the
// decoded response carries no Content-Encoding or Content-Length so the fetch,
// cache and size checks see the same shape net/http's own gzip answer has. A
// request that sets its own Accept-Encoding is left alone.
func TestBrowserCompressedResponsesDecode(t *testing.T) {
	body := []byte(strings.Repeat("<html><body><p>compressible page text</p></body></html>", 40))
	var brBuf bytes.Buffer
	bw := brotli.NewWriter(&brBuf)
	if _, err := bw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := bw.Close(); err != nil {
		t.Fatal(err)
	}
	var gzBuf bytes.Buffer
	zw := gzip.NewWriter(&gzBuf)
	if _, err := zw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		encoding := r.Header.Get("Accept-Encoding")
		seen = append(seen, encoding)
		switch encoding {
		case browserAcceptEncoding:
			w.Header().Set("Content-Encoding", "br")
			w.Header().Set("Content-Length", strconv.Itoa(brBuf.Len()))
			_, _ = w.Write(brBuf.Bytes())
		case "gzip":
			w.Header().Set("Content-Encoding", "gzip")
			_, _ = w.Write(gzBuf.Bytes())
		default:
			_, _ = w.Write(body)
		}
	}))
	defer srv.Close()
	client := browserHTTPClient(10 * time.Second)
	for _, wantEnc := range []string{browserAcceptEncoding, "gzip"} {
		req, err := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
		if err != nil {
			t.Fatal(err)
		}
		if wantEnc != browserAcceptEncoding {
			req.Header.Set("Accept-Encoding", wantEnc)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("request with %s: %v", wantEnc, err)
		}
		got, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			t.Fatalf("read %s response: %v", wantEnc, err)
		}
		if wantEnc == browserAcceptEncoding {
			if !bytes.Equal(got, body) {
				t.Fatalf("brotli response decoded to %d bytes, want %d", len(got), len(body))
			}
			if resp.Header.Get("Content-Encoding") != "" || resp.Header.Get("Content-Length") != "" || resp.ContentLength != -1 || !resp.Uncompressed {
				t.Errorf("decoded response kept encoding headers: encoding=%q length=%q ContentLength=%d Uncompressed=%v",
					resp.Header.Get("Content-Encoding"), resp.Header.Get("Content-Length"), resp.ContentLength, resp.Uncompressed)
			}
		} else if !bytes.Equal(got, gzBuf.Bytes()) {
			// A caller that set its own Accept-Encoding owns the decoding.
			t.Fatalf("caller-set Accept-Encoding was decoded by the transport: got %d bytes, want %d compressed", len(got), gzBuf.Len())
		}
	}
	if len(seen) != 2 || seen[0] != browserAcceptEncoding || seen[1] != "gzip" {
		t.Errorf("server saw Accept-Encoding %v, want [%q gzip]", seen, browserAcceptEncoding)
	}
}

func TestBrowserChromeNavigationHeaders(t *testing.T) {
	h := http.Header{}
	browserChromeNavigate(h)
	want := map[string]string{
		"User-Agent":                browserChromeUserAgent,
		"Accept":                    browserAcceptDocument,
		"Accept-Language":           "en-US,en;q=0.9",
		"Sec-Ch-Ua":                 browserChromeBrands,
		"Sec-Ch-Ua-Mobile":          "?0",
		"Sec-Ch-Ua-Platform":        `"Windows"`,
		"Sec-Fetch-Site":            "none",
		"Sec-Fetch-Mode":            "navigate",
		"Sec-Fetch-User":            "?1",
		"Sec-Fetch-Dest":            "document",
		"Upgrade-Insecure-Requests": "1",
		"Priority":                  "u=0, i",
	}
	for name, value := range want {
		if got := h.Get(name); got != value {
			t.Errorf("%s = %q, want %q", name, got, value)
		}
	}
	if wantUA := "Chrome/157.0.0.0"; !strings.Contains(browserChromeUserAgent, wantUA) {
		t.Errorf("User-Agent %q does not carry the reduced Chrome major %q", browserChromeUserAgent, wantUA)
	}
}

func TestBrowserWikipediaUsesMobileSkinIdentity(t *testing.T) {
	page, _ := url.Parse("https://en.m.wikipedia.org/")
	article, _ := url.Parse("https://en.wikipedia.org/wiki/Main_Page")
	for _, target := range []*url.URL{page, article} {
		h := http.Header{}
		browserChromeNavigateURL(h, target)
		if h.Get("User-Agent") != browserChromeMobileUserAgent || h.Get("Sec-CH-UA-Mobile") != "?1" || h.Get("Sec-CH-UA-Platform") != `"Android"` {
			t.Fatalf("Wikipedia navigation did not request its mobile skin: %v", h)
		}
	}
	h := http.Header{}
	browserChromeResource(h, "style", browserAcceptStyle, article, &url.URL{Scheme: "https", Host: "upload.wikimedia.org"})
	if h.Get("User-Agent") != browserChromeMobileUserAgent {
		t.Fatal("Wikipedia subresource changed browser identity")
	}
}

func TestBrowserChromeResourceHeadersUsePageOrigin(t *testing.T) {
	page := &url.URL{Scheme: "https", Host: "example.com", Path: "/watch"}
	same := &url.URL{Scheme: "https", Host: "example.com", Path: "/style.css"}
	h := http.Header{}
	browserChromeResource(h, "style", browserAcceptStyle, page, same)
	if got := h.Get("Sec-Fetch-Site"); got != "same-origin" {
		t.Errorf("same-origin Sec-Fetch-Site = %q", got)
	}
	if got := h.Get("Referer"); got != page.String() {
		t.Errorf("same-origin Referer = %q, want %q", got, page)
	}
	if got := h.Get("Sec-Fetch-Mode"); got != "no-cors" {
		t.Errorf("Sec-Fetch-Mode = %q", got)
	}
	if got := h.Get("Accept"); got != browserAcceptStyle {
		t.Errorf("Accept = %q", got)
	}

	cross := &url.URL{Scheme: "https", Host: "cdn.example.net", Path: "/pic.png"}
	h = http.Header{}
	browserChromeResource(h, "image", browserAcceptImage, page, cross)
	if got := h.Get("Sec-Fetch-Site"); got != "cross-site" {
		t.Errorf("cross-site Sec-Fetch-Site = %q", got)
	}
	if got := h.Get("Referer"); got != "https://example.com/" {
		t.Errorf("cross-site Referer = %q", got)
	}
	if got := h.Get("Sec-Fetch-Dest"); got != "image" {
		t.Errorf("Sec-Fetch-Dest = %q", got)
	}
}

func TestBrowserDocumentFetchSendsChromeHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("User-Agent"); got != browserChromeUserAgent {
			t.Errorf("document User-Agent = %q", got)
		}
		if got := r.Header.Get("Sec-Fetch-Dest"); got != "document" {
			t.Errorf("document Sec-Fetch-Dest = %q", got)
		}
		if got := r.Header.Get("Sec-CH-UA"); got != browserChromeBrands {
			t.Errorf("document Sec-CH-UA = %q", got)
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte("<html><body>ok</body></html>"))
	}))
	defer srv.Close()

	doc, err := fetchTextBrowserOnce(context.Background(), browserHTTPClient(2*time.Second), srv.URL)
	if err != nil {
		t.Fatalf("fetch document: %v", err)
	}
	if !strings.Contains(string(doc.Body), "ok") {
		t.Fatalf("document body = %q", doc.Body)
	}
}

func TestBrowserRejectsNonWebDocumentSchemes(t *testing.T) {
	if _, err := fetchTextBrowserOnce(context.Background(), nil, "ftp://example.com/file"); err == nil {
		t.Fatal("an FTP document was accepted as a web page")
	}
}

func TestBrowserTransportNegotiatesHTTP2(t *testing.T) {
	srv := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()

	pool := x509.NewCertPool()
	pool.AddCert(srv.Certificate())
	tr := browserTransport()
	tr.TLSClientConfig = &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}
	client := &http.Client{Transport: tr}
	resp, err := client.Get(srv.URL)
	if err != nil {
		t.Fatalf("HTTPS request: %v", err)
	}
	defer resp.Body.Close()
	if resp.ProtoMajor != 2 {
		t.Fatalf("negotiated %s, want HTTP/2", resp.Proto)
	}
}

func TestBrowserClientHintsFollowAcceptCH(t *testing.T) {
	origin := &url.URL{Scheme: "https", Host: "hints.example.test", Path: "/page"}
	other := &url.URL{Scheme: "https", Host: "other.example.test", Path: "/page"}
	// Keep the process-wide hint store from leaking into another test.
	browserClientHints.Lock()
	delete(browserClientHints.origins, browserClientHintOrigin(origin))
	delete(browserClientHints.origins, browserClientHintOrigin(other))
	browserClientHints.Unlock()
	defer func() {
		browserClientHints.Lock()
		delete(browserClientHints.origins, browserClientHintOrigin(origin))
		browserClientHints.Unlock()
	}()

	first := http.Header{}
	browserClientHintsApply(first, origin)
	if first.Get("Sec-CH-Viewport-Width") != "" || first.Get("Sec-CH-Viewport-Height") != "" {
		t.Fatal("viewport hints were sent before the origin opted in")
	}
	response := http.Header{}
	response.Set("Accept-CH", "Sec-CH-VIEWPORT-WIDTH, Sec-CH-Viewport-Height, Sec-CH-DPR, Sec-CH-UA-Arch")
	browserClientHintsNote(response, origin)

	next := http.Header{}
	browserClientHintsApply(next, origin)
	w, h := webMediaViewport()
	wantW, wantH := strconv.Itoa(int(math.Ceil(w))), strconv.Itoa(int(math.Ceil(h)))
	if got := next.Get("Sec-CH-Viewport-Width"); got != wantW {
		t.Errorf("Sec-CH-Viewport-Width = %q, want %q", got, wantW)
	}
	if got := next.Get("Sec-CH-Viewport-Height"); got != wantH {
		t.Errorf("Sec-CH-Viewport-Height = %q, want %q", got, wantH)
	}
	if got, want := next.Get("Sec-CH-DPR"), strconv.FormatFloat(webViewportPixelScale(), 'f', -1, 64); got != want {
		t.Errorf("Sec-CH-DPR = %q, want %q", got, want)
	}
	if got := next.Get("Sec-CH-UA-Arch"); got != "" {
		t.Errorf("unsupported Accept-CH hint was echoed: %q", got)
	}

	foreign := http.Header{}
	browserClientHintsApply(foreign, other)
	if foreign.Get("Sec-CH-Viewport-Width") != "" {
		t.Fatal("an origin inherited another origin's client hints")
	}
}
