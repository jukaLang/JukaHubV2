package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestXbox360PackageInfo(t *testing.T) {
	header := make([]byte, xbox360HeaderBytes)
	copy(header, []byte("LIVE"))
	copy(header[xbox360NameOffset:], []byte("A game\x00"))
	kind, title, ok := xbox360PackageInfo(header)
	if !ok || kind != "LIVE" || title != "A game" {
		t.Fatalf("header = %q, %q, %v", kind, title, ok)
	}

	// The title-name field is the fallback when the display name is empty.
	header = make([]byte, xbox360HeaderBytes)
	copy(header, []byte("CON "))
	copy(header[xbox360TitleOffset:], []byte("Saved game\x00"))
	kind, title, ok = xbox360PackageInfo(header)
	if !ok || kind != "CON" || title != "Saved game" {
		t.Fatalf("fallback = %q, %q, %v", kind, title, ok)
	}

	if _, _, ok := xbox360PackageInfo(make([]byte, 16)); ok {
		t.Fatal("a short file was accepted as a package")
	}
	if _, _, ok := xbox360PackageInfo(header[:4]); ok {
		t.Fatal("four magic bytes alone were accepted")
	}
}

func TestListXbox360(t *testing.T) {
	dir := t.TempDir()
	good := make([]byte, xbox360HeaderBytes)
	copy(good, []byte("LIVE"))
	copy(good[xbox360NameOffset:], []byte("Zelda-style game\x00"))
	if err := os.WriteFile(filepath.Join(dir, "no-extension"), good, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "not-a-package.rom"), good, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "small"), []byte("PIRS"), 0o644); err != nil {
		t.Fatal(err)
	}
	games := listXbox360(dir)
	if len(games) != 1 || games[0].Title != "Zelda-style game" || games[0].Kind != "LIVE" {
		t.Fatalf("games = %+v", games)
	}
}
