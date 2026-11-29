package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestSoundPackScore(t *testing.T) {
	score, err := soundPackScore("CHIME")
	if err != nil || score.Name != "Chime" {
		t.Fatalf("chime = %+v, %v", score, err)
	}
	soft, err := soundPackScore("chime-soft")
	if err != nil {
		t.Fatal(err)
	}
	if soft.Notes[0].Gain > score.Notes[0].Gain/2 || soft.Name != "Chime (soft)" {
		t.Fatalf("soft = %+v", soft)
	}
	if _, err := soundPackScore("no-such-sound"); err == nil {
		t.Fatal("an unknown sound was accepted")
	}
	names := soundPackNames()
	if len(names) != len(soundPackScores)*2 {
		t.Fatalf("names = %v", names)
	}
	for i := 1; i < len(names); i++ {
		if names[i-1] > names[i] {
			t.Fatalf("names are not sorted: %v", names)
		}
	}
}

func TestRenderSoundScore(t *testing.T) {
	score, err := soundPackScore("confirm")
	if err != nil {
		t.Fatal(err)
	}
	wav, err := renderSoundScore(score, 22050)
	if err != nil {
		t.Fatal(err)
	}
	if len(wav) < 44 || string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[36:40]) != "data" {
		t.Fatal("missing a WAV header")
	}
	if binary.LittleEndian.Uint16(wav[22:24]) != 1 || binary.LittleEndian.Uint16(wav[34:36]) != 16 {
		t.Fatal("not 16-bit mono")
	}
	wantFrames := (60 + 90) * 22050 / 1000
	if got := int(binary.LittleEndian.Uint32(wav[40:44])) / 2; got != wantFrames {
		t.Fatalf("%d frames, want %d", got, wantFrames)
	}
	// The first and last samples are faded, never a full-scale click.
	first := int16(binary.LittleEndian.Uint16(wav[44:46]))
	last := int16(binary.LittleEndian.Uint16(wav[len(wav)-2:]))
	if first != 0 || last != 0 {
		t.Fatalf("edge samples = %d, %d", first, last)
	}
	if _, err := renderSoundScore(soundScore{Notes: []soundNote{{Hz: 1, Ms: -1}}}, 22050); err == nil {
		t.Fatal("a negative note length was accepted")
	}
	if _, err := renderSoundScore(soundScore{}, 22050); err == nil {
		t.Fatal("an empty score was accepted")
	}
}

func TestSoundPackCommand(t *testing.T) {
	dir := t.TempDir()
	out := filepath.Join(dir, "chime.wav")
	if handled, code := handleSoundPackCommand([]string{"--sound-pack", "chime", out, "8000"}); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	data, err := os.ReadFile(out)
	if err != nil || len(data) < 44 || string(data[:4]) != "RIFF" {
		t.Fatalf("file = %d bytes, %v", len(data), err)
	}
	if handled, code := handleSoundPackCommand([]string{"--sound-pack", "list"}); !handled || code != 0 {
		t.Fatalf("list = %v, %d", handled, code)
	}
}
