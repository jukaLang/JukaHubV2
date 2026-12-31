package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

// webLayoutFixtureManifest is the on-disk description of a saved page: the
// address it came from and the linked stylesheets in document order. It
// matches the format already used under testdata/bigsites so a fixture saved
// here can be loaded by loadBigSiteFixtures without conversion.
type webLayoutFixtureManifest struct {
	BaseURL string                  `json:"baseURL"`
	Sheets  []webLayoutFixtureSheet `json:"sheets"`
}

type webLayoutFixtureSheet struct {
	Start int    `json:"start"`
	File  string `json:"file"`
}

// saveWebLayoutFixture writes html, its base URL and its linked stylesheets to
// dir in the offline fixture format, so layout can be replayed later without
// the network. Existing files are overwritten.
func saveWebLayoutFixture(dir, html, baseURL string, sheets []webFetchedSheet) error {
	if err := os.MkdirAll(filepath.Join(dir, "sheets"), 0o755); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "page.html"), []byte(html), 0o644); err != nil {
		return err
	}
	manifest := webLayoutFixtureManifest{BaseURL: baseURL}
	for i, sh := range sheets {
		name := fmt.Sprintf("sheets/sheet-%02d.css", i)
		if err := os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(sh.css), 0o644); err != nil {
			return err
		}
		manifest.Sheets = append(manifest.Sheets, webLayoutFixtureSheet{Start: sh.start, File: name})
	}
	raw, err := json.MarshalIndent(manifest, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, "sheets.json"), raw, 0o644)
}

// loadWebLayoutFixture reads a fixture written by saveWebLayoutFixture.
func loadWebLayoutFixture(dir string) (string, string, []webFetchedSheet, error) {
	htmlBytes, err := os.ReadFile(filepath.Join(dir, "page.html"))
	if err != nil {
		return "", "", nil, err
	}
	raw, err := os.ReadFile(filepath.Join(dir, "sheets.json"))
	if err != nil {
		return "", "", nil, err
	}
	var manifest webLayoutFixtureManifest
	if err := json.Unmarshal(raw, &manifest); err != nil {
		return "", "", nil, err
	}
	sheets := make([]webFetchedSheet, 0, len(manifest.Sheets))
	for _, ref := range manifest.Sheets {
		cssBytes, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(ref.File)))
		if err != nil {
			return "", "", nil, err
		}
		sheets = append(sheets, webFetchedSheet{start: ref.Start, css: string(cssBytes)})
	}
	return string(htmlBytes), manifest.BaseURL, sheets, nil
}
