package main

import (
	"reflect"
	"strings"
	"testing"
)

// TestHomeTabsMainMenuFixedOrder pins the Main tab's fixed first five slots:
// Settings, All Apps, Companion App (only while its pairing code is up), Chat,
// Trophies. It also pins that Chat is the only item that opens the chat scene;
// the old Discord tile was a second route to it.
func TestHomeTabsMainMenuFixedOrder(t *testing.T) {
	oldScene, oldLayout, oldQR := currentSceneIndex, homeLayout, companion.qr
	currentSceneIndex, homeLayout = -1, nil
	defer func() {
		currentSceneIndex, homeLayout, companion.qr = oldScene, oldLayout, oldQR
	}()

	config := &Config{Scenes: []SceneConfig{
		{Name: "Settings", Icon: "S"},
		{Name: "Chat", Icon: "C"},
		{Name: playtimeSceneName, Icon: "T"},
		{Name: "FileExplorer", Icon: "F"},
	}}

	labels := func(items []homeTabItem, n int) []string {
		if len(items) < n {
			n = len(items)
		}
		out := make([]string, 0, n)
		for _, it := range items[:n] {
			out = append(out, it.Title)
		}
		return out
	}
	chatRoutes := func(items []homeTabItem) int {
		chatRef := homeTileScenePrefix + chatSceneName
		n := 0
		for _, it := range items {
			if it.Key == string(HomeFocusChat) || it.Ref == string(HomeFocusChat) ||
				strings.EqualFold(it.Key, chatRef) || strings.EqualFold(it.Ref, chatRef) {
				n++
			}
		}
		return n
	}
	noDiscord := func(items []homeTabItem) {
		t.Helper()
		for _, it := range items {
			if strings.Contains(strings.ToLower(it.Title), "discord") {
				t.Fatalf("Main menu still labels an item %q; only the Chat button may open chat", it.Title)
			}
		}
	}

	companion.qr = [][]bool{{true}}
	items := homeTabsMainItems(config)
	if got, want := labels(items, 5), []string{"Settings", "All Apps", "Companion App", "Chat", "Trophies"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Main first five labels = %q, want %q", got, want)
	}
	if got := chatRoutes(items); got != 1 {
		t.Fatalf("Main items that open the chat scene = %d, want exactly 1 (Chat)", got)
	}
	noDiscord(items)

	companion.qr = nil
	items = homeTabsMainItems(config)
	if got, want := labels(items, 4), []string{"Settings", "All Apps", "Chat", "Trophies"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Main without a pairing code = %q, want %q (no Companion App slot)", got, want)
	}
	if got := chatRoutes(items); got != 1 {
		t.Fatalf("Main items that open the chat scene without a pairing code = %d, want exactly 1 (Chat)", got)
	}
	noDiscord(items)

	// A pinned game must not take a slot in the fixed five; it follows them.
	companion.qr = [][]bool{{true}}
	config.Variables.Custom = map[string]interface{}{homeTilesKey: "game:/tmp/pinned.rom"}
	items = homeTabsMainItems(config)
	if got, want := labels(items, 5), []string{"Settings", "All Apps", "Companion App", "Chat", "Trophies"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("Main first five with a pinned game = %q, want %q", got, want)
	}
	if len(items) < 6 || items[5].Key != gamePinRef("/tmp/pinned.rom") {
		t.Fatalf("pinned game did not follow the fixed five: %+v", items)
	}
}
