package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"testing"
)

func TestComicIsImage(t *testing.T) {
	for _, name := range []string{"page01.png", "Page.JPG", "dir/p.webp", "p.avif"} {
		if !comicIsImage(name) {
			t.Errorf("%q was rejected", name)
		}
	}
	for _, name := range []string{"notes.txt", ".hidden.png", "__MACOSX/._page.png", "Thumbs.db", "page.png.bak"} {
		if comicIsImage(name) {
			t.Errorf("%q was accepted", name)
		}
	}
}

func TestComicNaturalSort(t *testing.T) {
	names := []string{"page10.png", "page2.png", "page01.png", "cover.jpg", "page1.png"}
	comicSortPages(names)
	want := []string{"cover.jpg", "page01.png", "page1.png", "page2.png", "page10.png"}
	if !reflect.DeepEqual(names, want) {
		t.Fatalf("order = %q, want %q", names, want)
	}
	if !comicNaturalLess("a2b9", "a2b10") || comicNaturalLess("a2b10", "a2b9") {
		t.Fatal("a later digit run was not compared")
	}
	if !comicNaturalLess("page", "page1") {
		t.Fatal("a prefix should sort before the longer name")
	}
}

func TestComicSpreads(t *testing.T) {
	pages := []string{"cover", "1", "2", "3", "4"}
	ltr := comicSpreads(pages, false, true)
	want := [][]string{{"cover"}, {"1", "2"}, {"3", "4"}}
	if !reflect.DeepEqual(ltr, want) {
		t.Fatalf("ltr = %v, want %v", ltr, want)
	}
	rtl := comicSpreads(pages, true, true)
	want = [][]string{{"cover"}, {"2", "1"}, {"4", "3"}}
	if !reflect.DeepEqual(rtl, want) {
		t.Fatalf("rtl = %v, want %v", rtl, want)
	}
	if odd := comicSpreads(pages[:4], false, true); len(odd[2]) != 1 || odd[2][0] != "3" {
		t.Fatalf("odd last spread = %v", odd[2])
	}
	single := comicSpreads(pages, false, false)
	if len(single) != 5 || len(single[0]) != 1 {
		t.Fatalf("single pages = %v", single)
	}
	if len(comicSpreads(nil, false, true)) != 0 {
		t.Fatal("an empty comic produced spreads")
	}
}

func TestComicPagesFromZipAndDir(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "comic.cbz")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	for _, name := range []string{"page10.jpg", "page2.jpg", "notes.txt", "page1.jpg"} {
		entry, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write([]byte("x")); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	_ = f.Close()

	got, err := comicPages(archive)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"page1.jpg", "page2.jpg", "page10.jpg"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("zip pages = %q, want %q", got, want)
	}

	loose := filepath.Join(dir, "loose")
	if err := os.Mkdir(loose, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"page2.png", "page1.png", "cover.webp"} {
		if err := os.WriteFile(filepath.Join(loose, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	got, err = comicPages(loose)
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"cover.webp", "page1.png", "page2.png"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("folder pages = %q, want %q", got, want)
	}
}
