package main

// files_audio_convert_test.go — the four conversions the Files sheet offers:
// which rows appear, what ffmpeg is asked to do, safe output naming, and (when
// the bundled ffmpeg can be used) a real file converted in every direction.

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFEAudioConvertActions(t *testing.T) {
	cases := []struct {
		name  string
		entry FileEntry
		want  []string
	}{
		{name: "wav", entry: FileEntry{Name: "song.wav", Path: `C:\music\song.wav`}, want: []string{"Convert to MP3", "Convert to OGG"}},
		{name: "mp3", entry: FileEntry{Name: "song.mp3", Path: `C:\music\song.mp3`}, want: []string{"Convert to OGG", "Convert to WAV"}},
		{name: "ogg source", entry: FileEntry{Name: "song.ogg", Path: `C:\music\song.ogg`}},
		{name: "folder", entry: FileEntry{Name: "songs.wav", Path: `C:\music\songs.wav`, IsDir: true}},
		{name: "parent row", entry: FileEntry{Name: "..", Path: `C:\music\..`}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := feAudioConvertActions([]FileEntry{c.entry})
			if len(got) != len(c.want) {
				t.Fatalf("rows = %d (%+v), want %d", len(got), got, len(c.want))
			}
			for i, want := range c.want {
				if got[i].Label != want {
					t.Errorf("row %d = %q, want %q", i, got[i].Label, want)
				}
				if !got[i].Enabled {
					t.Errorf("row %d is disabled", i)
				}
			}
		})
	}
	if got := feAudioConvertActions([]FileEntry{{Name: "a.wav"}, {Name: "b.wav"}}); len(got) != 0 {
		t.Errorf("a two-file selection offered %+v, want no rows", got)
	}
}

func TestFEAudioTargetPath(t *testing.T) {
	dir := t.TempDir()
	source := filepath.Join(dir, "song.wav")
	if err := os.WriteFile(source, []byte("RIFF"), 0o644); err != nil {
		t.Fatal(err)
	}
	first := filepath.Join(dir, "song.mp3")
	if err := os.WriteFile(first, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, err := feAudioTargetPath(source, feAudioMP3)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(dir, "song (2).mp3"); got != want {
		t.Errorf("target = %q, want %q", got, want)
	}
}

func TestFEAudioConvertArgs(t *testing.T) {
	cases := []struct {
		format    feAudioFormat
		codec     string
		muxer     string
		extraPair string
	}{
		{format: feAudioMP3, codec: "libmp3lame", muxer: "mp3", extraPair: "-q:a"},
		{format: feAudioOGG, codec: "libvorbis", muxer: "ogg", extraPair: "-q:a"},
		{format: feAudioWAV, codec: "pcm_s16le", muxer: "wav"},
	}
	for _, c := range cases {
		t.Run(string(c.format), func(t *testing.T) {
			args := feAudioConvertArgs("in.wav", c.format, "out.part")
			joined := strings.Join(args, "\x00")
			for _, want := range []string{"-i", "in.wav", "-vn", "-c:a", c.codec, "-f", c.muxer, "out.part"} {
				if !strings.Contains(joined, "\x00"+want+"\x00") && args[len(args)-1] != want {
					t.Errorf("args %q do not contain %q", joined, want)
				}
			}
			if c.extraPair != "" && !strings.Contains(joined, "\x00"+c.extraPair+"\x00") {
				t.Errorf("args %q do not contain %q", joined, c.extraPair)
			}
		})
	}
}

// TestFEAudioConvertRun converts a real WAV in every direction. It uses the
// bundled copy in required/ when the development machine has no system ffmpeg;
// the app finds that same copy. Without either, the test skips: the command
// line and naming tests above cover this package, and CI images have no media
// tools.
func TestFEAudioConvertRun(t *testing.T) {
	required := filepath.Join("required", "ffmpeg.exe")
	if abs, err := filepath.Abs(required); err == nil {
		if _, err := os.Stat(abs); err == nil {
			t.Setenv("PATH", filepath.Dir(abs)+string(os.PathListSeparator)+os.Getenv("PATH"))
		}
	}
	if _, ok := checkToolPresence("ffmpeg"); !ok {
		t.Skip("ffmpeg is not available")
	}

	dir := t.TempDir()
	source := filepath.Join(dir, "tone.wav")
	// One second of mono 8 kHz silence is enough for every encoder to produce
	// a valid header and a non-empty file.
	if err := os.WriteFile(source, vkEncodeWAV(make([]byte, 16000), 8000), 0o644); err != nil {
		t.Fatal(err)
	}
	convert := func(from string, format feAudioFormat, magic string) string {
		t.Helper()
		target := filepath.Join(dir, "out-"+string(format)+"-"+filepath.Base(from)+"."+string(format))
		out := feAudioConvertRun(context.Background(), feAudioJob{Source: from, Target: target, Format: format})
		if out.Err != nil {
			t.Fatalf("%s → %s: %v", filepath.Base(from), format, out.Err)
		}
		data, err := os.ReadFile(target)
		if err != nil {
			t.Fatal(err)
		}
		if len(data) < 16 {
			t.Fatalf("%s is only %d bytes", target, len(data))
		}
		if magic != "" && !strings.HasPrefix(string(data), magic) {
			t.Errorf("%s does not start with %q: % x", target, magic, data[:min(12, len(data))])
		}
		return target
	}

	mp3 := convert(source, feAudioMP3, "")
	convert(source, feAudioOGG, "OggS")
	convert(mp3, feAudioOGG, "OggS")
	convert(mp3, feAudioWAV, "RIFF")
}
