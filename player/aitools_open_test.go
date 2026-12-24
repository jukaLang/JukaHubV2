package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestAiLiteFileArgs covers the offline command reader for opening files and
// media, without taking screen names or game titles away from their routes.
func TestAiLiteFileArgs(t *testing.T) {
	cases := []struct {
		q    string
		want string
		ok   bool
	}{
		{"open vacation.mp4", "vacation.mp4", true},
		{"play vacation.mp4", "vacation.mp4", true},
		{"open file resume.pdf", "resume.pdf", true},
		{"open my resume", "resume", true},
		{"watch the movie foo", "foo", true},
		{"open my video vacation", "vacation", true},
		{"open wifi", "", false},
		{"open the video player", "", false},
		{"open music", "", false},
		{"play music", "", false},
		{"play Tetris", "", false},
		{"how do I open vacation.mp4", "", false},
		{"open files", "", false},
	}
	for _, c := range cases {
		got, ok := aiLiteFileArgs(c.q)
		if got != c.want || ok != c.ok {
			t.Errorf("aiLiteFileArgs(%q) = %q %v, want %q %v", c.q, got, ok, c.want, c.ok)
		}
	}
}

// TestAiLiteOpenRoutes checks the routing for files, screens, games and media
// listings in offline mode.
func TestAiLiteOpenRoutes(t *testing.T) {
	hasRoute := func(q, tool, field, value string) bool {
		for _, p := range aiLiteRoute(q) {
			if p.name != tool {
				continue
			}
			if field == "" {
				return true
			}
			if field == "ext" {
				if list := p.args.list("ext"); len(list) > 0 {
					return true
				}
				continue
			}
			if p.args.str(field) == value {
				return true
			}
		}
		return false
	}
	if !hasRoute("open vacation.mp4", "open_file", "query", "vacation.mp4") {
		t.Error("open vacation.mp4 did not route to open_file")
	}
	if !hasRoute("play my video", "open_now", "screen", "video") {
		t.Error("play my video did not route to the video screen")
	}
	if !hasRoute("play music", "open_now", "screen", "music") {
		t.Error("play music did not route to the music screen")
	}
	if !hasRoute("open wifi", "open_now", "screen", "wifi") {
		t.Error("open wifi lost its open_now route")
	}
	if hasRoute("open vacation.mp4", "open_now", "screen", "vacation.mp4") {
		t.Error("a file command was also routed as a screen")
	}
	if !hasRoute("start Dino Game", "launch_game", "title", "dino game") {
		t.Error("start Dino Game lost its launch_game route")
	}
	if !hasRoute("what videos do I have", "find_files", "ext", "") {
		t.Error("a video listing question did not route to find_files")
	}
}

// TestAiOpenFileToolConfirm checks that open_file resolves a real media file,
// names its kind in the confirmation, and refuses a folder.
func TestAiOpenFileToolConfirm(t *testing.T) {
	old := appConfig
	t.Cleanup(func() { appConfig = old })
	dir := t.TempDir()
	appConfig = &Config{}
	appConfig.Variables.FileExplorerRoot = dir
	path := filepath.Join(dir, "clip.mp4")
	if err := os.WriteFile(path, []byte("not a real video"), 0o644); err != nil {
		t.Fatal(err)
	}
	step := aiOpenFileTool(context.Background(), aiArgs{"path": path})
	if step.Confirm != "Open video “clip.mp4”?" || step.Apply == nil {
		t.Fatalf("open file step = %+v", step)
	}
	folder := aiOpenFileTool(context.Background(), aiArgs{"path": dir})
	if !strings.HasPrefix(folder.Result, "Error:") || !strings.Contains(folder.Result, "folder") {
		t.Fatalf("opening a folder = %+v", folder)
	}
	missing := aiOpenFileTool(context.Background(), aiArgs{})
	if !strings.HasPrefix(missing.Result, "Error:") {
		t.Fatalf("missing arguments = %+v", missing)
	}
	// The tool is registered as a change tool so it asks on the card.
	tool, ok := aiToolByName("open_file")
	if !ok || tool.Risk != aiRiskChange {
		t.Fatalf("open_file tool = %+v ok=%v", tool, ok)
	}
}

func TestAiOpenFileKind(t *testing.T) {
	cases := map[string]string{
		"a.mp4":  "video",
		"a.mkv":  "video",
		"a.mp3":  "music file",
		"a.png":  "image",
		"a.pdf":  "document",
		"a.epub": "document",
		"a.txt":  "file",
	}
	for name, want := range cases {
		if got := aiOpenFileKind(name); got != want {
			t.Errorf("aiOpenFileKind(%q) = %q, want %q", name, got, want)
		}
	}
}
