package main

import (
	"bytes"
	"image"
	"image/color"
	"image/jpeg"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// jpegTestPlatform points JukaHub's data folder at a temp folder for the tests
// that install a theme or record theme state.
type jpegTestPlatform struct {
	trimuiLinuxPlatform
	dir string
}

func (p jpegTestPlatform) DataDir() (string, error) { return p.dir, nil }

// TestJPEGHTML5CoverPath checks an HTML5 game's own .jpeg cover beside its
// entry file resolves like the .jpg one.
func TestJPEGHTML5CoverPath(t *testing.T) {
	for _, tc := range []struct {
		name  string
		cover string
	}{
		{"cover.jpeg", "cover.jpeg"},
		{"stem.jpeg", "game.jpeg"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			entry := filepath.Join(dir, "game.html")
			if err := os.WriteFile(entry, []byte("<html></html>"), 0o644); err != nil {
				t.Fatal(err)
			}
			cover := filepath.Join(dir, tc.cover)
			if err := os.WriteFile(cover, []byte("jpeg"), 0o644); err != nil {
				t.Fatal(err)
			}
			if got := html5CoverPath(entry); got != cover {
				t.Fatalf("html5CoverPath = %q, want %q", got, cover)
			}
		})
	}
}

// TestJPEGIconPackPreview checks a look/icon pack's .jpeg preview is found.
func TestJPEGIconPackPreview(t *testing.T) {
	for _, name := range []string{"preview.jpeg", "Preview.jpeg"} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "JPEG Pack")
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			preview := filepath.Join(dir, name)
			if err := os.WriteFile(preview, []byte("jpeg"), 0o644); err != nil {
				t.Fatal(err)
			}
			info, _ := iconPackRead(dir, "JPEG Pack")
			if info.Preview != preview {
				t.Fatalf("iconPackRead preview = %q, want %q", info.Preview, preview)
			}
		})
	}
}

// TestJPEGGodotSideFile checks the Godot shelf treats .jpeg side pictures as
// outside data, not packs.
func TestJPEGGodotSideFile(t *testing.T) {
	for _, name := range []string{"engine.jpeg", "ENGINE.JPEG"} {
		if !godotSideFile(name) {
			t.Fatalf("godotSideFile(%q) = false, want true", name)
		}
	}
}

// TestJPEGNotPS2BIOS checks a .jpeg picture in a PS2 folder is skipped when
// looking for the BIOS, like .png and .jpg.
func TestJPEGNotPS2BIOS(t *testing.T) {
	if !ps2NotBIOSExts[".jpeg"] {
		t.Fatal(".jpeg is not skipped when looking for the PS2 BIOS")
	}
}

// TestJPEGPortStoreScreenshotNames checks the Ports Store asks for
// screenshot.jpeg after the usual .jpg and .png names, and never duplicates a
// name attr.image already gave.
func TestJPEGPortStoreScreenshotNames(t *testing.T) {
	usual := []string{"screenshot.jpg", "screenshot.png", "screenshot.jpeg"}
	got := pstoreShotNames("")
	if len(got) != len(usual) {
		t.Fatalf("pstoreShotNames(\"\") = %v, want %v", got, usual)
	}
	for i := range usual {
		if got[i] != usual[i] {
			t.Fatalf("pstoreShotNames(\"\") = %v, want %v", got, usual)
		}
	}
	for _, name := range usual {
		got := pstoreShotNames(name)
		if len(got) != len(usual) {
			t.Fatalf("pstoreShotNames(%q) = %v, want %d entries", name, got, len(usual))
		}
	}
	got = pstoreShotNames("custom.png")
	if len(got) != len(usual)+1 || got[0] != "custom.png" {
		t.Fatalf("pstoreShotNames(\"custom.png\") = %v, want custom.png first", got)
	}
}

// TestJPEGWallpaperPicker checks the wallpaper picker's extension filter
// lists a .jpeg picture beside a .jpg one and leaves other files out.
func TestJPEGWallpaperPicker(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"photo.jpg", "photo.jpeg", "notes.txt"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	entries, err := listPickerEntries(dir, wallpaperExts)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, entry := range entries {
		if !entry.folder {
			got[entry.name] = true
		}
	}
	if !got["photo.jpg"] || !got["photo.jpeg"] {
		t.Fatalf("wallpaper picker entries = %v, want photo.jpg and photo.jpeg", got)
	}
	if got["notes.txt"] {
		t.Fatal("wallpaper picker listed notes.txt")
	}
}

// TestJPEGThemeImagePicker chooses a .jpeg from Files with the theme picker:
// the custom theme is written, registered and applied, as it is for .jpg.
func TestJPEGThemeImagePicker(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "photo.jpeg")
	jlxTestWriteJPEG(t, path, 0)
	cfg := feTestConfig(root)
	cfg.Scenes = []SceneConfig{{Name: "Main"}}

	prevPlatform := platform
	platform = jpegTestPlatform{dir: t.TempDir()}
	prevThemeDir := themeDir
	themeDir = t.TempDir()
	prevPresets := themePresets
	themePresets = make(map[string]ThemePreset, len(prevPresets))
	for id, preset := range prevPresets {
		themePresets[id] = preset
	}
	prevOrder := append([]string(nil), themePresetOrder...)
	prevPalette := capturePalette()
	prevPick := themeImagePick
	prevScene := currentSceneIndex
	prevPhase := transitionPhase
	themeUpdateState.mu.Lock()
	prevLoaded := themeUpdateState.loaded
	prevFile := themeUpdateState.file
	prevThemes := make(map[string]themeUpdateRecord, len(prevFile.Themes))
	for id, rec := range prevFile.Themes {
		prevThemes[id] = rec
	}
	prevFile.Themes = prevThemes
	prevStatus := make(map[string]themeUpdateKind, len(themeUpdateState.status))
	for id, kind := range themeUpdateState.status {
		prevStatus[id] = kind
	}
	prevPending := themeUpdateState.pending
	prevLastFetch := themeUpdateState.lastFetch
	themeUpdateState.mu.Unlock()
	t.Cleanup(func() {
		// Let a theme-update save started by the install finish first.
		themeUpdateSaveMu.Lock()
		//lint:ignore SA2001 taking the lock is the wait
		themeUpdateSaveMu.Unlock()
		themeUpdateState.mu.Lock()
		themeUpdateState.loaded = prevLoaded
		themeUpdateState.file = prevFile
		themeUpdateState.file.Themes = prevThemes
		themeUpdateState.status = prevStatus
		themeUpdateState.pending = prevPending
		themeUpdateState.lastFetch = prevLastFetch
		themeUpdateState.mu.Unlock()
		platform = prevPlatform
		themeDir = prevThemeDir
		themePresets = prevPresets
		themePresetOrder = prevOrder
		restorePalette(prevPalette)
		themeImagePick = prevPick
		currentSceneIndex = prevScene
		transitionPhase = prevPhase
	})

	currentSceneIndex = 0
	transitionPhase = "none"
	themeImagePick.active = true
	themeImagePick.homeScene = 0
	themeImagePick.seenFiles = true
	themeImagePick.started = time.Now()
	if !themeImagePickChoose(cfg, path) {
		t.Fatal("the theme picker did not take a .jpeg from Files")
	}
	if themeImagePickActive() {
		t.Fatal("the theme picker stayed active after choosing the .jpeg")
	}
	id := imageThemeID(path)
	if _, ok := themePresets[id]; !ok {
		t.Fatalf("themePresets has no %q after choosing the .jpeg", id)
	}
	if _, err := os.Stat(filepath.Join(themeDir, id+".json")); err != nil {
		t.Fatalf("the theme file from the .jpeg was not written: %v", err)
	}
	if got, _ := cfg.Variables.Custom["theme_preset"].(string); got != id {
		t.Fatalf("theme_preset = %q, want %q", got, id)
	}
}

// TestJPEGPaintPendingImport hands a .jpeg larger than the Text Editor's limit
// to Paint the way the picture viewer's Mark up does: Paint opens it as a
// markup canvas and decodes it.
func TestJPEGPaintPendingImport(t *testing.T) {
	path := filepath.Join(t.TempDir(), "photo.jpeg")
	jlxTestWriteJPEG(t, path, jlxEditMaxBytes+1024)

	prevPaint := paint
	t.Cleanup(func() {
		tbxDrainUI()
		paint = prevPaint
	})
	paint.pendingOpen = path
	paint.loading = false
	paint.sheet = paintSheetNone
	paint.drawing, paint.shapeOn = false, false
	img := image.NewNRGBA(image.Rect(0, 0, 1, 1))
	paint.doc = newPaintDoc(img, nil, "", false)
	paint.doc.changed = false

	paintTakePendingOpen()
	deadline := time.Now().Add(5 * time.Second)
	for {
		tbxDrainUI()
		if !paint.loading && paint.doc != nil && paint.doc.source == path {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("Paint did not finish opening the pending .jpeg")
		}
		time.Sleep(time.Millisecond)
	}
	if paint.pendingOpen != "" {
		t.Fatalf("paint.pendingOpen = %q after taking it", paint.pendingOpen)
	}
	if paint.doc.orig == nil {
		t.Fatal("the pending .jpeg did not open as a markup canvas")
	}
	if paint.doc.w != 16 || paint.doc.h != 16 {
		t.Fatalf("Paint opened the .jpeg at %dx%d, want 16x16", paint.doc.w, paint.doc.h)
	}
}

// jlxTestWriteJPEG writes a decodable 16x16 JPEG to path, padded with zero
// bytes when minSize is larger than the encoded image so callers can build
// files that sit above the editor's size limit.
func jlxTestWriteJPEG(t *testing.T, path string, minSize int) {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: 100, G: 150, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 90}); err != nil {
		t.Fatal(err)
	}
	data := buf.Bytes()
	if minSize > len(data) {
		pad := make([]byte, minSize-len(data))
		data = append(data, pad...)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

// TestJPEGPaintOpenFilter checks Paint's Open list filter accepts .jpeg beside
// .jpg and still refuses files Paint cannot decode.
func TestJPEGPaintOpenFilter(t *testing.T) {
	for _, name := range []string{"shot.jpg", "shot.jpeg", "shot.png", "shot.bmp"} {
		if !paintOpenPictureExt(name) {
			t.Fatalf("paintOpenPictureExt(%q) = false, want true", name)
		}
	}
	for _, name := range []string{"shot.gif", "shot.webp", "shot.txt"} {
		if paintOpenPictureExt(name) {
			t.Fatalf("paintOpenPictureExt(%q) = true, want false", name)
		}
	}
}
