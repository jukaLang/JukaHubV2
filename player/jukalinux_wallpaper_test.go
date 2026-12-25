package main

import (
	"bytes"
	"image/jpeg"
	"testing"
)

// TestJukaLinuxStudioWallpaper pins JukaLinux's own backdrop: Dark's Auto
// choice, its place in the gallery, and an embedded 16:9 picture that decodes.
func TestJukaLinuxStudioWallpaper(t *testing.T) {
	const id = "jukalinux-studio"
	if got := jlxWallpaperForTheme("dark"); got != id {
		t.Errorf("Dark Auto wallpaper = %q, want %q", got, id)
	}
	if got := jlxNormalizeWallpaper("Juka Studio"); got != "" {
		// A display name is not a stored key; the id is.
		t.Errorf("display name normalized to %q, want empty", got)
	}
	if got := jlxNormalizeWallpaper(id); got != id {
		t.Errorf("normalize(%q) = %q", id, got)
	}
	listed := false
	for _, c := range jlxWallpaperChoices() {
		if c.key == id {
			listed = true
			if c.label != "Juka Studio" {
				t.Errorf("gallery label = %q, want Juka Studio", c.label)
			}
		}
	}
	if !listed {
		t.Fatalf("%q is missing from the wallpaper gallery", id)
	}
	data, err := builtinWallpapers.ReadFile("builtin_wallpapers/" + id + ".jpg")
	if err != nil {
		t.Fatalf("embedded wallpaper: %v", err)
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode wallpaper: %v", err)
	}
	if b := img.Bounds(); b.Dx() != 1280 || b.Dy() != 720 {
		t.Errorf("wallpaper size = %dx%d, want 1280x720", b.Dx(), b.Dy())
	}
}
