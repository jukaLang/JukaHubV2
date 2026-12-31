package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestBrowserHeadlessCNNImagesAndDesktopLayout(t *testing.T) {
	b, err := os.ReadFile("C:/Users/Stepan/Desktop/scratchpad/cnn.html")
	if err != nil {
		t.Skip("cnn.html fixture not available")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// The snapshot names its icon pictures with relative .svg paths.
		// Serve a real picture for them instead of the HTML page, so those
		// images do not depend on an outside server to load.
		if strings.HasSuffix(strings.ToLower(r.URL.Path), ".svg") {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="160" height="90"><rect width="160" height="90" fill="#cc0000"/></svg>`))
			return
		}
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write(b)
	}))
	defer srv.Close()

	oldW, oldH := screenWidth, screenHeight
	screenWidth, screenHeight = 1920, 1080
	defer func() { screenWidth, screenHeight = oldW, oldH }()
	h := newHeadlessBrowser(t)
	doc, layout := h.loadAt("cnn-desktop", string(b), srv.URL+"/")
	if len(doc.Images) < 5 {
		t.Fatalf("expected real images to be fetched, got %d", len(doc.Images))
	}
	vw, _ := webMediaViewport()
	if vw < 1024 {
		t.Fatalf("expected desktop-width layout, got css viewport %.0f", vw)
	}
	if len(layout.Rows) < 100 {
		t.Fatalf("expected a full desktop page, got %d rows", len(layout.Rows))
	}
	h.rasterize("cnn")
	_ = srv
}
