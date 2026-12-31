package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"
)

func TestM3uGuideURL(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"#EXTM3U url-tvg=\"https://guide.test/xmltv.xml\"\n#EXTINF:1,A\n", "https://guide.test/xmltv.xml"},
		{"#EXTM3U url-tvg=http://guide.test/e.xml\r\n", "http://guide.test/e.xml"},
		{"#EXTM3U\n#EXTINF:1,A\n", ""},
		{"#EXTINF:1,A\n", ""},
	} {
		if got := m3uGuideURL([]byte(tc.in)); got != tc.want {
			t.Fatalf("guide URL = %q, want %q", got, tc.want)
		}
	}
	for _, bad := range []string{"", "file:///etc/passwd", "ftp://guide.test/x"} {
		if _, err := tvgHTTPURL(bad); err == nil {
			t.Errorf("bad guide URL %q was accepted", bad)
		}
	}
	if got, err := tvgHTTPURL(" https://guide.test/x "); err != nil || got != "https://guide.test/x" {
		t.Fatalf("normalised URL = %q, %v", got, err)
	}
}

func TestGuideFromPlaylist(t *testing.T) {
	var requests atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		w.Header().Set("Content-Type", "application/xml")
		_, _ = fmt.Fprint(w, `<tv><channel id="news"><display-name>News</display-name></channel>`+
			`<programme start="20261127120000 +0000" stop="20261127130000 +0000" channel="news"><title>Noon</title></programme></tv>`)
	}))
	defer server.Close()

	dir := t.TempDir()
	playlist := filepath.Join(dir, "list.m3u")
	data := "#EXTM3U url-tvg=\"" + server.URL + "/guide.xml\"\n#EXTINF:1,News\nstream.ts\n"
	if err := os.WriteFile(playlist, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	guide, endpoint, err := guideFromPlaylist(context.Background(), server.Client(), playlist)
	if err != nil {
		t.Fatal(err)
	}
	if len(guide.Programmes) != 1 || endpoint != server.URL+"/guide.xml" {
		t.Fatalf("guide = %+v, endpoint = %q", guide, endpoint)
	}
	// A second read uses the cache and must not hit the server again.
	if _, _, err := guideFromPlaylist(context.Background(), server.Client(), playlist); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 1 {
		t.Fatalf("guide fetched %d times, want 1", requests.Load())
	}
	now, _ := xmltvNowNext(guide, "news", "", time.Date(2026, 11, 27, 12, 30, 0, 0, time.UTC))
	if now != "Noon" {
		t.Fatalf("now = %q", now)
	}

	none := filepath.Join(dir, "none.m3u")
	if err := os.WriteFile(none, []byte("#EXTM3U\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := guideFromPlaylist(context.Background(), server.Client(), none); err == nil {
		t.Fatal("a playlist without url-tvg fetched a guide")
	}
}

func TestTVGuideURLCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "guide.m3u")
	if err := os.WriteFile(out, []byte("#EXTM3U\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if handled, code := handleTVGuideURLCommand([]string{"--tvguide-url", out}); !handled || code != 1 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	if handled, code := handleTVGuideURLCommand([]string{"--tvguide-url"}); !handled || code != 2 {
		t.Fatalf("usage = %v, %d", handled, code)
	}
}
