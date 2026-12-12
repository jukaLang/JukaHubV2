package main

// jukalinux_library_test.go — the All apps window and the apps JukaHub's
// scanner adds to it.

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

func jlxTestLibraryHas(w *jlxWindow, cfg *Config, name string) bool {
	for _, app := range jlxLibraryRows(w, cfg) {
		if app.Name == name {
			return true
		}
	}
	return false
}

func TestJukaLinuxLibrarySearchesEveryApp(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxOpenLibrary(g.cfg)
	w := jlxWinTop()
	if w == nil || w.kind != jlxWinLibrary {
		t.Fatal("All apps did not open a library window")
	}
	// What the scanner would have found. It is set after opening, because
	// opening a library rescans the device on purpose.
	jlx.external = []jlxApp{
		{Name: "Chrome", Path: `/apps/Chrome.exe`, Exec: `/apps/Chrome.exe`, External: true, Icon: "browser"},
		{Name: "Pixel Paint", Scene: paintSceneName, Builtin: true, Icon: "image"},
	}
	g.frame()
	if !jlxTestLibraryHas(w, g.cfg, "Chrome") {
		t.Fatal("the scanner's program is not in the library")
	}
	if w.rows == 0 {
		t.Fatal("the library drew no rows")
	}

	jlxWinText(w, "chro")
	rows := jlxLibraryRows(w, g.cfg)
	if len(rows) != 1 || rows[0].Name != "Chrome" {
		t.Fatalf("searching chro found %d app(s), want Chrome", len(rows))
	}
	jlxWinBackspace(w)
	if got := w.library.query; got != "chr" {
		t.Fatalf("backspace left %q, want chr", got)
	}
	if !jlxTestLibraryHas(w, g.cfg, "Chrome") {
		t.Fatal("Chrome fell out of the search after one backspace")
	}

	// A search for a word in the description or the source finds it too.
	w.library.query = ""
	jlxWinText(w, "device")
	if !jlxTestLibraryHas(w, g.cfg, "Chrome") {
		t.Fatal("This device in the source did not find the program")
	}
}

func TestJukaLinuxAllAppsDeduplicatesByName(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlx.external = []jlxApp{
		{Name: "Files", Path: `/apps/Files.exe`, Exec: `/apps/Files.exe`, External: true},
		{Name: "Only Here", Path: `/apps/OnlyHere.exe`, Exec: `/apps/OnlyHere.exe`, External: true},
	}
	seen := 0
	for _, app := range jlxAllApps(g.cfg) {
		if app.Name == "Files" {
			seen++
		}
	}
	if seen != 1 {
		t.Fatalf("the library lists Files %d times, want once", seen)
	}
	if !jlxTestLibraryHas(nil, g.cfg, "Only Here") {
		t.Fatal("a program with no built-in namesake is missing")
	}
}

func TestJukaLinuxLibraryNoMatchIsQuiet(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxOpenLibrary(g.cfg)
	w := jlxWinTop()
	if w == nil || w.library == nil {
		t.Fatal("All apps did not open")
	}
	jlxLibraryText(w, "zzzzz-no-such-app")
	if rows := jlxLibraryRows(w, g.cfg); len(rows) != 0 {
		t.Fatalf("a search for nonsense found %d app(s)", len(rows))
	}
	g.frame()
	if w.rows != 0 {
		t.Fatalf("the empty list kept %d rows", w.rows)
	}
}

func TestJukaLinuxLibraryEnterWithNoSearchDoesNothing(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxOpenLibrary(g.cfg)
	w := jlxWinTop()
	if w == nil || w.library == nil {
		t.Fatal("All apps did not open")
	}
	before := len(jlx.wins)
	jlxLibraryEnter(w, g.cfg)
	if len(jlx.wins) != before {
		t.Fatal("Enter with an empty search opened something")
	}
}

func TestJukaLinuxGlyphGuess(t *testing.T) {
	cases := map[string]string{
		"Google Chrome":  "browser",
		"Music Player":   "music",
		"Steam":          "games",
		"Photo Viewer":   "image",
		"Text Editor":    "edit",
		"Notepad":        "edit",
		"Command Prompt": "terminal",
		"Camera":         "camera",
		"Settings":       "settings",
		"Calculator":     "calculator",
		"Something Else": "apps",
	}
	for name, want := range cases {
		if got := jlxGlyphForName(name); got != want {
			t.Errorf("jlxGlyphForName(%q) = %q, want %q", name, got, want)
		}
	}
}

// TestJukaLinuxExternalAppsFindsPortableProgram puts one file in the portable
// "apps" folder next to the test binary (the same folder a user drops a
// program in) and checks that the scanner's list reaches the library.
func TestJukaLinuxExternalAppsFindsPortableProgram(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skip("no executable path to place a portable app beside")
	}
	dir := filepath.Join(filepath.Dir(exe), "apps")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Skipf("the portable folder cannot be made: %v", err)
	}
	program := filepath.Join(dir, "JukaLinux test only app.exe")
	if err := os.WriteFile(program, []byte("not a real program"), 0o600); err != nil {
		t.Skipf("the portable file cannot be written: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Remove(program)
	})
	apps := jlxExternalApps(&Config{})
	for _, app := range apps {
		if app.Path == program {
			if !app.External {
				t.Fatal("a portable program is not marked external")
			}
			return
		}
	}
	t.Fatalf("the portable program %q is not in the scanned list", program)
}

func TestJukaLinuxStartOpensAllApps(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxToggleStart(g.cfg)
	g.frame()
	if _, ok := jlxNavByID("start:library"); !ok {
		t.Fatal("Start has no All apps control")
	}
	g.walk("start:library")
	g.press(sdl.CONTROLLER_BUTTON_A)
	if w := jlxWinTop(); w == nil || w.kind != jlxWinLibrary {
		t.Fatal("A on All apps did not open the library")
	}
}
