package main

// Live TV playlist layout — the Live TV scene ships a custom playlist URL
// input above the channel list (so a playlist can be added by URL), the
// channel list moved down below that input, and the Load Playlist button
// keeps its place.

import (
	"testing"
)

// TestLiveTVSceneCarriesCustomPlaylistURLInput pins the LiveTV scene in the
// shipped configs (desktop and handheld): the iptv_url input first, the
// iptv_entries dynamic list below it, and the Load Playlist button.
func TestLiveTVSceneCarriesCustomPlaylistURLInput(t *testing.T) {
	configs := loadAuditConfigs(t)
	for name, cfg := range configs {
		var scene *SceneConfig
		for i := range cfg.Scenes {
			if cfg.Scenes[i].Name == "LiveTV" {
				scene = &cfg.Scenes[i]
			}
		}
		if scene == nil {
			t.Errorf("%s: no LiveTV scene", name)
			continue
		}
		if len(scene.Elements) == 0 || scene.Elements[0].Type != "input" || scene.Elements[0].Variable != "iptv_url" {
			t.Errorf("%s: LiveTV's first element is not the iptv_url input: %+v", name, scene.Elements)
			continue
		}
		if scene.Elements[0].Placeholder != "Custom playlist URL (optional)" {
			t.Errorf("%s: iptv_url placeholder = %q, want %q", name, scene.Elements[0].Placeholder, "Custom playlist URL (optional)")
		}
		var list *Element
		for i := range scene.Elements {
			if scene.Elements[i].Type == "dynamiclist" && scene.Elements[i].Variable == "iptv_entries" {
				list = &scene.Elements[i]
			}
		}
		if list == nil {
			t.Errorf("%s: LiveTV has no iptv_entries dynamiclist", name)
		} else if list.Y != 164 || list.Height != "424" {
			t.Errorf("%s: iptv_entries at y=%d height=%s, want y=164 height=424", name, list.Y, list.Height)
		}
		found := false
		for _, e := range scene.Elements {
			if e.Text == "Load Playlist" && e.Trigger == "iptv_load" && e.X == 24 && e.Y == 600 && e.Width == "220" && e.Height == "44" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: Load Playlist button missing or misplaced", name)
		}
	}
}
