package main

import "testing"

func TestGameVideoIsFile(t *testing.T) {
	for _, name := range []string{"clip.mp4", "Film.MKV", "movie.webm", "old.avi", `C:\Videos\Home.mov`, "show.m2ts"} {
		if !gameVideoIsFile(name) {
			t.Fatalf("gameVideoIsFile(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"song.mp3", "readme.txt", "clip.mp4.part", "pic.png", "..", ""} {
		if gameVideoIsFile(name) {
			t.Fatalf("gameVideoIsFile(%q) = true, want false", name)
		}
	}
}

func TestGmVideoFilterEntries(t *testing.T) {
	in := []FileEntry{
		{Name: "..", Path: "/card", IsDir: true},
		{Name: "Zelda", Path: "/card/Zelda", IsDir: true},
		{Name: "anime", Path: "/card/anime", IsDir: true},
		{Name: "song.mp3", Path: "/card/song.mp3"},
		{Name: "b.mp4", Path: "/card/b.mp4"},
		{Name: "A.MKV", Path: "/card/A.MKV"},
	}
	got := gmVideoFilterEntries(in)
	want := []string{"anime", "Zelda", "A.MKV", "b.mp4"}
	if len(got) != len(want) {
		t.Fatalf("filtered %d entries, want %d: %+v", len(got), len(want), got)
	}
	for i, name := range want {
		if got[i].Name != name {
			t.Fatalf("entry %d = %q, want %q", i, got[i].Name, name)
		}
	}
	if !got[0].IsDir || !got[1].IsDir {
		t.Fatalf("folders must come first: %+v", got)
	}
}
