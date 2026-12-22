package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestWebLayoutFixtureRoundTrip(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "fixture")
	sheets := []webFetchedSheet{{start: 5, css: "body{color:red}"}}
	if err := saveWebLayoutFixture(dir, "<html><body>hi</body></html>", "https://example.com/", sheets); err != nil {
		t.Fatal(err)
	}
	html, baseURL, got, err := loadWebLayoutFixture(dir)
	if err != nil {
		t.Fatal(err)
	}
	if html != "<html><body>hi</body></html>" || baseURL != "https://example.com/" {
		t.Fatalf("round-trip mismatch: %q %q", html, baseURL)
	}
	if len(got) != 1 || got[0].start != 5 || got[0].css != "body{color:red}" {
		t.Fatalf("sheet mismatch: %+v", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "sheets", "sheet-00.css")); err != nil {
		t.Fatal(err)
	}
}
