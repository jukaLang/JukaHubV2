package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestPhotoAlbumCollectsFolderImages(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"b.png", "a.jpg", "note.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{1}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	old := imageViewerFiles
	defer func() { imageViewerFiles = old }()
	imageViewerFiles = nil
	imageViewerIndex = -1

	openPhotoAlbum(nil, dir)

	if len(imageViewerFiles) != 2 {
		t.Fatalf("album has %d pictures, want 2: %v", len(imageViewerFiles), imageViewerFiles)
	}
	if filepath.Base(imageViewerFiles[0]) != "a.jpg" || filepath.Base(imageViewerFiles[1]) != "b.png" {
		t.Fatalf("album not sorted: %v", imageViewerFiles)
	}
	if imageViewerIndex != 0 {
		t.Fatalf("index = %d, want 0 for a folder", imageViewerIndex)
	}
}

func TestPhotoAlbumStartsOnGivenPicture(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"a.png", "b.png"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte{1}, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	pic := filepath.Join(dir, "b.png")
	old := imageViewerFiles
	defer func() { imageViewerFiles = old }()
	imageViewerFiles = nil
	imageViewerIndex = -1

	openPhotoAlbum(nil, pic)

	if imageViewerIndex != 1 {
		t.Fatalf("index = %d, want 1 for %s", imageViewerIndex, pic)
	}
}

func TestFilesDirHasViewableImages(t *testing.T) {
	dir := t.TempDir()
	if filesDirHasViewableImages(dir) {
		t.Fatal("empty folder reported images")
	}
	if err := os.WriteFile(filepath.Join(dir, "pic.png"), []byte{1}, 0o644); err != nil {
		t.Fatal(err)
	}
	if !filesDirHasViewableImages(dir) {
		t.Fatal("folder with a picture reported no images")
	}
}
