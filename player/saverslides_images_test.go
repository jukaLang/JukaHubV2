package main

import "testing"

func TestIdleScreenImagesOf(t *testing.T) {
	if got := idleScreenImagesOf(nil); got != saverImagesBoth {
		t.Fatalf("nil config: %q", got)
	}
	c := &Config{}
	c.Variables.Custom = map[string]interface{}{saverImagesKey: "Shots"}
	if got := idleScreenImagesOf(c); got != saverImagesShots {
		t.Fatalf("shots: %q", got)
	}
	c.Variables.Custom[saverImagesKey] = "junk"
	if got := idleScreenImagesOf(c); got != saverImagesBoth {
		t.Fatalf("junk: %q", got)
	}
	if idleImagesIndex(c) != 0 {
		t.Fatal("Both is the first stop")
	}
}

func TestSaverSlidePictures(t *testing.T) {
	dir := t.TempDir()
	cover := dir + "/cover.png"
	shot := dir + "/.gameplay/NES/x.png"
	writeTestFile(t, cover, []byte("x"))
	writeTestFile(t, shot, []byte("x"))
	g := libraryGame{Art: cover}
	if saverSlidePictures(g, dir, saverImagesBoth) != nil {
		t.Fatal("Both keeps the old mix")
	}
	if got := saverSlidePictures(g, dir, saverImagesBox); len(got) != 1 || got[0] != cover {
		t.Fatalf("box: %v", got)
	}
	if got := saverSlidePictures(libraryGame{Art: shot}, dir, saverImagesBox); len(got) != 0 {
		t.Fatalf("a gameplay cover is not box art: %v", got)
	}
}
