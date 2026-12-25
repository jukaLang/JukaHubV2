package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestMedianCutPalette(t *testing.T) {
	colors := []themeColor{
		{R: 10, G: 10, B: 10}, {R: 12, G: 11, B: 10},
		{R: 240, G: 10, B: 10}, {R: 242, G: 12, B: 11},
		{R: 10, G: 240, B: 10}, {R: 12, G: 242, B: 11},
		{R: 10, G: 10, B: 240}, {R: 12, G: 11, B: 242},
	}
	palette := medianCutPalette(colors, 4)
	if len(palette) != 4 {
		t.Fatalf("got %d colours, want 4: %+v", len(palette), palette)
	}
	for i := 1; i < len(palette); i++ {
		if palette[i-1].luma() > palette[i].luma() {
			t.Fatalf("palette is not sorted by brightness: %+v", palette)
		}
	}
	if got := medianCutPalette(nil, 8); len(got) != 0 {
		t.Fatalf("empty input produced %v", got)
	}
}

func TestThemeFromImage(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.Set(x, y, color.RGBA{R: uint8(x * 30), G: uint8(y * 30), B: uint8((x + y) * 15), A: 255})
		}
	}
	theme := themeFromImage(img, "Sample")
	if theme.Name != "Sample" {
		t.Fatalf("name = %q", theme.Name)
	}
	roles := imageThemeRoles(theme)
	if len(roles) != 18 {
		t.Fatalf("%d roles", len(roles))
	}
	for name, value := range roles {
		if len(value) != 7 || !strings.HasPrefix(value, "#") {
			t.Errorf("role %s = %q", name, value)
		}
		for _, c := range value[1:] {
			if !strings.ContainsRune("0123456789abcdef", c) {
				t.Errorf("role %s is not hex: %q", name, value)
				break
			}
		}
	}
	if theme.Background != theme.Overlay && theme.Background == theme.TextPrimary {
		t.Fatal("background and text are the same colour")
	}
	if again := themeFromImage(img, "Sample"); !reflect.DeepEqual(again, theme) {
		t.Fatal("the same image produced two different themes")
	}

	// A flat image still yields a readable theme.
	flat := image.NewUniform(color.RGBA{R: 128, G: 128, B: 128, A: 255})
	flatTheme := themeFromImage(flat, "Flat")
	if flatTheme.Background != "#0f1115" || flatTheme.TextPrimary != "#e8eefc" {
		t.Fatalf("flat theme = %+v", flatTheme)
	}
}

func TestThemeFromImageCommand(t *testing.T) {
	dir := t.TempDir()
	input := filepath.Join(dir, "picture.png")
	output := filepath.Join(dir, "theme.json")
	var buf bytes.Buffer
	source := image.NewRGBA(image.Rect(0, 0, 2, 2))
	for y := 0; y < 2; y++ {
		for x := 0; x < 2; x++ {
			source.Set(x, y, color.RGBA{R: 30, G: 90, B: 160, A: 255})
		}
	}
	if err := png.Encode(&buf, source); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(input, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	if handled, code := handleThemeFromImageCommand([]string{"--theme-from-image", input, output, "Ocean"}); !handled || code != 0 {
		t.Fatalf("command = %v, %d", handled, code)
	}
	data, err := os.ReadFile(output)
	if err != nil {
		t.Fatal(err)
	}
	var theme themeFile
	if err := json.Unmarshal(data, &theme); err != nil {
		t.Fatal(err)
	}
	if theme.Name != "Ocean" || theme.Background == "" || theme.TextPrimary == "" {
		t.Fatalf("theme = %+v", theme)
	}
	fromFile, err := themeFromImageFile(input, "Ocean")
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(fromFile, theme) {
		t.Fatalf("file route = %+v, CLI route = %+v", fromFile, theme)
	}
	if _, err := themeFromImageFile(filepath.Join(dir, "missing.png"), "x"); err == nil {
		t.Fatal("a missing image was accepted")
	}
}
