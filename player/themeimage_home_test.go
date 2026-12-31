package main

import (
	"path/filepath"
	"testing"
)

func TestImageThemeID(t *testing.T) {
	a := imageThemeID(filepath.Join("Pictures", "My Wallpaper.png"))
	b := imageThemeID(filepath.Join("Downloads", "My Wallpaper.jpg"))
	if a == b {
		t.Fatalf("two pictures with the same name got the same id: %s", a)
	}
	if _, err := communityThemeSlug(a); err != nil {
		t.Fatalf("id %q is not a loadable theme slug: %v", a, err)
	}
	if got := imageThemeID("!!!.png"); len(got) < 10 {
		t.Fatalf("id for an unnamed picture = %q", got)
	}
	first, again := imageThemeID("a.png"), imageThemeID("a.png")
	if first != again {
		t.Fatal("the same path produced two ids")
	}
}

func TestMainHasThemeTiles(t *testing.T) {
	for _, path := range []string{"jukaconfig.json", filepath.Join("trimui", "jukaconfig.device.json")} {
		config, _, err := LoadXMLConfigWithFallback(path)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		main := sceneIndexExact(config, "Main")
		if main < 0 {
			t.Fatalf("%s: no Main scene", path)
		}
		want := map[string]string{"Themes": "community_themes", "From image": "theme_from_image"}
		for text, trigger := range want {
			found := false
			for _, el := range config.Scenes[main].Elements {
				if el.Text != text || el.Style != "tile" {
					continue
				}
				found = true
				if el.Trigger != trigger || el.Width != "138" || el.Height != "152" {
					t.Errorf("%s Main %q = trigger %q, size %sx%s", path, text, el.Trigger, el.Width, el.Height)
				}
			}
			if !found {
				t.Errorf("%s Main has no %q tile", path, text)
			}
		}
	}
}

func TestThemeTilesInHomeLayoutAndFocusGraph(t *testing.T) {
	h := NewHomeLayout(1280, 720)
	for _, id := range []HomeFocusID{HomeFocusThemeGallery, HomeFocusThemeFromImage} {
		item, ok := h.Items[id]
		if !ok || item.Title == "" {
			t.Fatalf("home layout has no card for %q", id)
		}
		neighbors, ok := homeFocusGraph[id]
		if !ok || neighbors.Left == "" {
			t.Fatalf("focus graph has no entry for %q", id)
		}
	}
	controller := NewHomeFocusController()
	if !controller.Set(HomeFocusFavorites) {
		t.Fatal("could not focus the bottom row")
	}
	for _, want := range []HomeFocusID{
		HomeFocusBrowser, HomeFocusChat, HomeFocusTools, HomeFocusFiles,
		HomeFocusSettings, HomeFocusThemeGallery, HomeFocusThemeFromImage,
	} {
		if got := controller.Move(FocusRight); got != want {
			t.Fatalf("Right from the bottom row reached %q, want %q", got, want)
		}
	}
	if got := controller.Move(FocusUp); got != HomeFocusApps {
		t.Fatalf("Up from From image reached %q, want Apps", got)
	}
}

func TestThemeImagePickRequiresFilesScene(t *testing.T) {
	config := &Config{Scenes: []SceneConfig{{Name: "Main"}}}
	if themeImagePickBegin(config) {
		t.Fatal("a picker started with no Files scene")
	}
	if themeImagePickActive() {
		t.Fatal("a failed picker stayed active")
	}
}
