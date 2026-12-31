package main

// soundmusic_test.go covers the "My music" stop of the notification and
// trophy sound settings, and the track list behind it.

import (
	"path/filepath"
	"testing"
)

func TestSoundChoiceSheetOffersMusicLast(t *testing.T) {
	opts := soundChoiceSheetOptions("By event")
	if len(opts) < 2 || opts[len(opts)-1].Value != soundMusicPickID {
		t.Fatalf("the music stop is not last: %v", opts)
	}
	if opts[len(opts)-1].Label != "My music…" {
		t.Fatalf("music stop label = %q", opts[len(opts)-1].Label)
	}
	// The presets are all still there.
	seen := map[string]bool{}
	for _, o := range opts {
		seen[o.Value] = true
	}
	for _, name := range soundPackNames() {
		if !seen[name] {
			t.Fatalf("preset %q is missing from the list", name)
		}
	}
	// The notification row can be put back to its by-event tocks, and the
	// trophy row to its tier chime.
	if opts[0].Label != "By event" || opts[0].Value != "" {
		t.Fatalf("first option = %+v", opts[0])
	}
	if tier := soundChoiceSheetOptions("Tier chime"); tier[0].Label != "Tier chime" {
		t.Fatalf("trophy list first option = %+v", tier[0])
	}
	if bare := soundChoiceSheetOptions(""); bare[0].Value == "" {
		t.Fatalf("a row with no empty answer got one: %+v", bare[0])
	}
}

func TestSoundChoiceSheetMarksTheTrackAsMusic(t *testing.T) {
	if got := soundChoiceSheetValue("chime-soft"); got != "chime-soft" {
		t.Fatalf("a preset became %q", got)
	}
	if got := soundChoiceSheetValue(""); got != "" {
		t.Fatalf("by event became %q", got)
	}
	track := alarmMusicPrefix + filepath.Join("Music", "Sunrise Theme.mp3")
	if got := soundChoiceSheetValue(track); got != soundMusicPickID {
		t.Fatalf("a track marks %q, want the music stop", got)
	}
	// The row shows the track's own name, not the preset fallback.
	if got := notifSoundOptionLabel(track, "By event"); got != "Sunrise Theme" {
		t.Fatalf("row label = %q", got)
	}
	if got := soundMusicLabel("chime"); got != "" {
		t.Fatalf("a preset is not a track: %q", got)
	}
}

func TestSoundMusicChoices(t *testing.T) {
	files := []alarmMusicFile{
		{Path: filepath.Join("Music", "a.mp3"), Name: "a"},
		{Path: filepath.Join("Music", "b.ogg"), Name: "b"},
	}
	opts := soundMusicChoices(files, true)
	if len(opts) != 2 {
		t.Fatalf("got %d options", len(opts))
	}
	if opts[0].Value != alarmMusicPrefix+files[0].Path || opts[0].Label != "a" {
		t.Fatalf("first option = %+v", opts[0])
	}
	if opts[1].Note == "" {
		t.Fatalf("a track has no folder shown")
	}

	scanning := soundMusicChoices(nil, false)
	if len(scanning) != 1 || scanning[0].Label != "Looking for music…" || scanning[0].Value != "" {
		t.Fatalf("while scanning: %+v", scanning)
	}
	empty := soundMusicChoices(nil, true)
	if len(empty) != 1 || empty[0].Label != "No music found" || empty[0].Value != "" {
		t.Fatalf("with no music: %+v", empty)
	}
}

// A decoded track is answered from the cache at the device rate it was
// decoded for; a different rate must not hand the wrong samples over.
func TestMusicSoundCacheIsKeptPerRate(t *testing.T) {
	track := alarmMusicPrefix + filepath.Join("Music", "cached-test-track.wav")
	key := musicSoundKey{path: soundMusicPath(track), rate: 44100}
	want := []byte{1, 0, 2, 0, 3, 0}
	musicSoundCache.mu.Lock()
	musicSoundCache.pcm[key] = want
	musicSoundCache.mu.Unlock()
	t.Cleanup(func() {
		musicSoundCache.mu.Lock()
		delete(musicSoundCache.pcm, key)
		musicSoundCache.mu.Unlock()
	})

	if got := musicSoundPCM(track, 44100); len(got) != len(want) || got[4] != 3 {
		t.Fatalf("cached track = %v", got)
	}
	// Not decoded at this rate: a background decode starts and the play is
	// skipped rather than played late.
	if got := musicSoundPCM(track, 48000); got != nil {
		t.Fatalf("answered with samples decoded for another rate: %v", got)
	}
	if got := musicSoundPCM("chime", 44100); got != nil {
		t.Fatalf("a preset is not a track: %v", got)
	}
	if got := soundMusicPath("chime"); got != "" {
		t.Fatalf("a preset has a path: %q", got)
	}
}
