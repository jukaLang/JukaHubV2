package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestVideoWallpaperExt(t *testing.T) {
	cases := map[string]bool{
		".mp4":  true,
		".MP4":  true,
		".mkv":  true,
		".mov":  true,
		".webm": true,
		".avi":  true,
		".gif":  false,
		".jpg":  false,
		"":      false,
	}
	for ext, want := range cases {
		if got := isVideoWallpaperExt(ext); got != want {
			t.Errorf("isVideoWallpaperExt(%q) = %v, want %v", ext, got, want)
		}
	}
}

func TestVideoWallpaperPath(t *testing.T) {
	if !videoWallpaperPath("/tmp/clip.MP4") {
		t.Fatal("expected video path")
	}
	if videoWallpaperPath("/tmp/pic.gif") {
		t.Fatal("unexpected video path")
	}
}

func TestFileSHA256(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.txt")
	if err := os.WriteFile(p, []byte("hello"), 0644); err != nil {
		t.Fatal(err)
	}
	h, err := fileSHA256(p)
	if err != nil {
		t.Fatal(err)
	}
	if len(h) != 64 {
		t.Fatalf("bad hash length: %d", len(h))
	}
}
