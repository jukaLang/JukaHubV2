package main

// cast_watch_test.go — watching a Screen Share link on the handheld. The link
// is the share's own address, so its parsing and the frame request are pinned
// here, and the whole viewer is run against a small test share that serves
// pictures like companion_cast.go's /frame.jpg does.

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCastWatchParseLink(t *testing.T) {
	cases := []struct {
		name, link, base, token, errPart string
	}{
		{"the share's own link", "http://192.168.1.42:8317/watch?c=abc123", "http://192.168.1.42:8317", "abc123", ""},
		{"no scheme", "192.168.1.42:8317/watch?c=abc123", "http://192.168.1.42:8317", "abc123", ""},
		{"spaces around it", "  http://10.0.0.5:8317/watch?c=tok  ", "http://10.0.0.5:8317", "tok", ""},
		{"the public link", "https://jukahub.tail1234.ts.net/watch?c=tok", "https://jukahub.tail1234.ts.net", "tok", ""},
		{"a public link with a port", "https://jukahub.tail1234.ts.net:8443/watch?c=tok", "https://jukahub.tail1234.ts.net:8443", "tok", ""},
		{"a local https link still names its port", "https://10.0.0.5:8317/watch?c=tok", "https://10.0.0.5:8317", "tok", ""},
		{"empty", "", "", "", "no link"},
		{"no code", "http://10.0.0.5:8317/watch", "", "", "no share code"},
		{"no code on the public link", "https://jukahub.tail1234.ts.net/watch", "", "", "no share code"},
		{"no address", "http:///watch?c=x", "", "", "no address"},
		{"no port", "http://10.0.0.5/watch?c=x", "", "", "needs its port"},
		{"not a link", "ftp://10.0.0.5", "", "", "must start with http"},
	}
	for _, c := range cases {
		base, token, err := castWatchParseLink(c.link)
		if c.errPart != "" {
			if err == nil || !strings.Contains(err.Error(), c.errPart) {
				t.Errorf("%s: error = %v, want one saying %q", c.name, err, c.errPart)
			}
			continue
		}
		if err != nil || base != c.base || token != c.token {
			t.Errorf("%s: got %q %q (%v), want %q %q", c.name, base, token, err, c.base, c.token)
		}
	}
}

// The browser hands a share link to the viewer and loads every other address
// as a page (browser.go's browserOpenURL).
func TestCastWatchShareLinkIsRecognized(t *testing.T) {
	for _, link := range []string{
		"http://10.0.0.5:8317/watch?c=tok",
		"10.0.0.5:8317/watch?c=tok",
		"  http://10.0.0.5:8317/watch?c=tok  ",
		"https://jukahub.tail1234.ts.net/watch?c=tok", // the public internet link
	} {
		if !castWatchIsShareLink(link) {
			t.Errorf("%q is a share link the viewer should take", link)
		}
	}
	for _, link := range []string{
		"",
		"http://10.0.0.5:8317/",
		"http://10.0.0.5:8317/watch",
		"https://example.com/watch?c=",
		"http://10.0.0.5/watch?c=x", // no port: the viewer would refuse it
		"not a link",
	} {
		if castWatchIsShareLink(link) {
			t.Errorf("%q is not a share link, but the browser would hand it to the viewer", link)
		}
	}
}

func TestCastWatchFrameURL(t *testing.T) {
	got := castWatchFrameURL("http://10.0.0.5:8317", "a b&c", 7)
	want := "http://10.0.0.5:8317/frame.jpg?c=a+b%26c&t=7"
	if got != want {
		t.Fatalf("frame address = %q, want %q", got, want)
	}
}

// castWatchTestFrame is a picture of one colour, encoded the way a share sends
// it.
func castWatchTestFrame(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.Set(x, y, color.RGBA{R: 12, G: 200, B: 40, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, nil); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestCastWatchShowsFramesFromAShare(t *testing.T) {
	frame := castWatchTestFrame(t, 64, 36)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/frame.jpg" || r.URL.Query().Get("c") != "tok" {
			http.Error(w, "no", http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "image/jpeg")
		_, _ = w.Write(frame)
	}))
	defer srv.Close()
	castWatchReset()
	t.Cleanup(castWatchReset)

	link := srv.URL + "/watch?c=tok"
	if err := castWatchStart(link); err != nil {
		t.Fatalf("starting the viewer: %v", err)
	}
	deadline := time.Now().Add(4 * time.Second)
	for {
		open, pic, errText, _ := castWatchSnapshot()
		if !open {
			t.Fatal("the viewer closed itself")
		}
		if pic != nil {
			if b := pic.Bounds(); b.Dx() != 64 || b.Dy() != 36 {
				t.Fatalf("picture is %dx%d, want 64x36", b.Dx(), b.Dy())
			}
			break
		}
		if errText != "" {
			t.Fatalf("the viewer gave up: %s", errText)
		}
		if time.Now().After(deadline) {
			t.Fatal("no picture arrived from the test share")
		}
		time.Sleep(20 * time.Millisecond)
	}
	// B closes it.
	castWatchStop()
	if open, _, _, _ := castWatchSnapshot(); open {
		t.Fatal("the viewer stayed open after it was stopped")
	}
}

func TestCastWatchRefusesAnotherShareCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "this Screen Share link no longer works", http.StatusForbidden)
	}))
	defer srv.Close()
	_, err := castWatchFrame(srv.Client(), castWatchFrameURL(srv.URL, "stale", 1))
	if err == nil || !strings.Contains(err.Error(), "turned this link away") {
		t.Fatalf("a refused link gave %v, want a note to ask for a fresh one", err)
	}
}

func TestCastWatchRefusesAPictureItCannotRead(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("<html>not a picture</html>"))
	}))
	defer srv.Close()
	_, err := castWatchFrame(srv.Client(), castWatchFrameURL(srv.URL, "tok", 1))
	if err == nil || !strings.Contains(err.Error(), "cannot read") {
		t.Fatalf("a non-picture gave %v, want a note that it cannot be read", err)
	}
}
