package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestColorMatrixPresets(t *testing.T) {
	red := color.RGBA{R: 255, G: 0, B: 0, A: 255}
	identity, err := colorFilterMatrix("")
	if err != nil {
		t.Fatal(err)
	}
	if got := applyColorMatrix(red, identity); got != (color.RGBA64{R: 0xffff, A: 0xffff}) {
		t.Fatalf("identity = %v", got)
	}

	gray, err := colorFilterMatrix("grayscale")
	if err != nil {
		t.Fatal(err)
	}
	out := applyColorMatrix(red, gray).(color.RGBA64)
	if out.R != out.G || out.G != out.B || out.A != 0xffff {
		t.Fatalf("grayscale = %v", out)
	}
	if out.R > 0x4000 {
		t.Fatalf("red should darken in grayscale: %v", out.R)
	}

	sepia, err := colorFilterMatrix("SEPIA")
	if err != nil {
		t.Fatal(err)
	}
	sep := applyColorMatrix(red, sepia).(color.RGBA64)
	if sep.G <= out.G || sep.B >= sep.G {
		t.Fatalf("sepia = %v", sep)
	}
}

func TestParseColorMatrix(t *testing.T) {
	if _, err := colorFilterMatrix("1,0,0,0,0"); err == nil {
		t.Fatal("a short matrix was accepted")
	}
	if _, err := colorFilterMatrix(strings.Repeat("1 ", 19) + "bogus"); err == nil {
		t.Fatal("a non-numeric term was accepted")
	}
	custom := strings.Repeat("0 ", 19) + "1"
	m, err := colorFilterMatrix(custom)
	if err != nil {
		t.Fatal(err)
	}
	// Twenty terms make four rows of five: the last one is the alpha constant.
	out := applyColorMatrix(color.RGBA{R: 255, A: 128}, m).(color.RGBA64)
	if out.R != 0 || out.A != 0xffff {
		t.Fatalf("custom = %v", out)
	}
}

func TestGameColorFilterConfig(t *testing.T) {
	config := &Config{Variables: Variables{Custom: map[string]interface{}{}}}
	setGameColorFilter(config, "game-1", "sepia")
	setGameColorFilter(config, "game-2", "deuteranopia")
	if got := gameColorFilter(config, "game-1"); got != "sepia" {
		t.Fatalf("filter = %q", got)
	}
	// A JSON round trip turns map[string]string into map[string]interface{}.
	config.Variables.Custom[gameFilterConfigKey] = map[string]interface{}{
		"game-1": "sepia", "game-2": "deuteranopia",
	}
	setGameColorFilter(config, "game-1", "none")
	if got := gameColorFilter(config, "game-1"); got != "" {
		t.Fatalf("cleared filter = %q", got)
	}
	if got := gameColorFilter(config, "game-2"); got != "deuteranopia" {
		t.Fatalf("the other game's filter changed: %q", got)
	}
}

func TestGameFilterImage(t *testing.T) {
	dir := t.TempDir()
	in := filepath.Join(dir, "in.png")
	out := filepath.Join(dir, "out.png")
	src := image.NewRGBA(image.Rect(0, 0, 2, 1))
	src.Set(0, 0, color.RGBA{R: 255, A: 255})
	src.Set(1, 0, color.RGBA{G: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, src); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(in, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := gameFilterImage(in, out, "grayscale"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatal(err)
	}
	fr, fg, fb, fa := img.At(0, 0).RGBA()
	if fr != fg || fg != fb {
		t.Fatalf("saved pixel = %d %d %d %d", fr, fg, fb, fa)
	}
	original, _ := os.ReadFile(in)
	if bytes.Equal(original, data) {
		t.Fatal("the input image was overwritten")
	}
	if err := gameFilterImage(in, out, "not-a-filter"); err == nil {
		t.Fatal("an unknown filter was accepted")
	}
}
