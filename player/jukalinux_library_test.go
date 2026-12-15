package main

// jukalinux_library_test.go — the All apps window and the apps JukaHub's
// scanner adds to it.

import (
	"image"
	"image/color"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxTestSolidPNG writes a small picture of one colour, for a test app's logo.
func jlxTestSolidPNG(path string, c color.RGBA) error {
	img := image.NewRGBA(image.Rect(0, 0, 8, 8))
	for y := 0; y < 8; y++ {
		for x := 0; x < 8; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	if err := png.Encode(f, img); err != nil {
		f.Close()
		return err
	}
	return f.Close()
}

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
	jlxExtMu().Lock()
	jlx.externalGen++
	jlx.external = []jlxApp{
		{Name: "Chrome", Path: `/apps/Chrome.exe`, Exec: `/apps/Chrome.exe`, External: true, Icon: "browser"},
		{Name: "Pixel Paint", Scene: paintSceneName, Builtin: true, Icon: "image"},
	}
	jlxExtMu().Unlock()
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
	jlxExtMu().Lock()
	jlx.externalGen++
	jlx.external = []jlxApp{
		{Name: "Files", Path: `/apps/Files.exe`, Exec: `/apps/Files.exe`, External: true},
		{Name: "Only Here", Path: `/apps/OnlyHere.exe`, Exec: `/apps/OnlyHere.exe`, External: true},
	}
	jlxExtMu().Unlock()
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

// TestJukaLinuxOpenBringsTheWindowForward presses the Files row in All apps
// while Files is open. The row says Open, so it must show the window Files has
// instead of leaving a second copy behind.
func TestJukaLinuxOpenBringsTheWindowForward(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxTestUser(t, "u1", "Test")
	jlxOpenFiles(g.cfg, "")
	files := jlxWinTop()
	if files == nil || files.kind != jlxWinFiles {
		t.Fatal("Files did not open")
	}

	jlxOpenLibrary(g.cfg)
	lib := jlxWinTop()
	if lib == nil || lib.kind != jlxWinLibrary {
		t.Fatal("All apps did not open")
	}
	g.frame()
	rows := jlxLibraryRows(lib, g.cfg)
	row := -1
	for i, app := range rows {
		if app.Name == "Files" {
			row = i
			break
		}
	}
	if row < 0 {
		t.Fatal("the library does not list Files")
	}
	id := jlxWinID(lib, "row:"+strconv.Itoa(row))
	if _, ok := jlxNavByID(id); !ok {
		t.Fatalf("the Files row is not reachable; controls are %v", jlxNavIDs())
	}
	jlxSetFocus(id)
	if !jlxActivateFocused(g.cfg) {
		t.Fatal("the Files row answered no press")
	}
	if n := len(jlxWinsOfApp("files")); n != 1 {
		t.Fatalf("opening Files from the list left %d Files windows, want the one", n)
	}
	if jlxActiveWindow() != files {
		t.Fatal("opening Files from the list did not bring its window forward")
	}
	if jlxWinByID(lib.id) == nil {
		t.Fatal("the library window was closed instead of left behind")
	}

	// Enter on the search takes the same road as a row press.
	jlxWinActivate(lib.id)
	lib.library.query = "Files"
	jlxLibraryEnter(lib, g.cfg)
	if n := len(jlxWinsOfApp("files")); n != 1 {
		t.Fatalf("Enter on the search left %d Files windows, want the one", n)
	}
	if jlxActiveWindow() != files {
		t.Fatal("Enter on the search did not bring the Files window forward")
	}

	// A row's menu still offers a new window: the list can activate and
	// start a second copy, as the shelf icon can.
	jlxWinActivate(lib.id)
	jlxClearSearch(lib)
	g.frame()
	jlxSetFocus(id)
	jlxPadMenuButton(g.cfg, lib)
	if !jlx.menu.open || jlx.menu.title != "Files" {
		t.Fatalf("X on a library row opened %q, want the app's menu", jlx.menu.title)
	}
	started := false
	for _, item := range jlx.menu.items {
		if item.label == "New window" && item.act != nil {
			item.act(g.cfg)
			started = true
			break
		}
	}
	if !started {
		t.Fatal("the Files row's menu has no New window")
	}
	if n := len(jlxWinsOfApp("files")); n != 2 {
		t.Fatalf("New window left %d Files windows, want 2", n)
	}
}

func TestJukaLinuxEmptySearchCanBeCleared(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	jlxOpenLibrary(g.cfg)
	w := jlxWinTop()
	if w == nil || w.library == nil {
		t.Fatal("All apps did not open")
	}
	jlxLibraryText(w, "zzzz-no-such-app")
	g.frame()
	id := jlxWinID(w, "search:none")
	if _, ok := jlxNavByID(id); !ok {
		t.Fatalf("an empty search has no clear button; controls are %v", jlxNavIDs())
	}
	jlxSetFocus(id)
	if !jlxActivateFocused(g.cfg) {
		t.Fatal("the clear button answered no press")
	}
	if w.library.query != "" {
		t.Fatalf("the clear button left the search at %q", w.library.query)
	}
	if jlx.focusID != jlxWinID(w, "search") {
		t.Fatalf("the clear button left the focus on %q, want the search field", jlx.focusID)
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

// TestJukaLinuxTrimUIAppFolderCarriesItsIcon is the handheld's real shape: an
// app folder with config.json, launch.sh and icon.png. The scanner's Icon must
// reach the JukaLinux app as its Logo.
func TestJukaLinuxTrimUIAppFolderCarriesItsIcon(t *testing.T) {
	exe, err := os.Executable()
	if err != nil || exe == "" {
		t.Skip("no executable path to place a portable app beside")
	}
	dir := filepath.Join(filepath.Dir(exe), "apps", "JukaLinux test folder app")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Skipf("the app folder cannot be made: %v", err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	config := `{"label":"JukaLinux Test Folder App","launch":"launch.sh"}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(config), 0o600); err != nil {
		t.Skipf("the config cannot be written: %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "launch.sh"), []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Skipf("the launch script cannot be written: %v", err)
	}
	icon := filepath.Join(dir, "icon.png")
	if err := jlxTestSolidPNG(icon, color.RGBA{R: 255, G: 0, B: 255, A: 255}); err != nil {
		t.Skipf("the icon cannot be written: %v", err)
	}
	for _, app := range jlxExternalApps(&Config{}) {
		if app.Name == "JukaLinux Test Folder App" {
			if app.Logo != icon {
				t.Fatalf("the folder app's logo is %q, want %q", app.Logo, icon)
			}
			return
		}
	}
	t.Fatal("the TrimUI-style app folder is not in the scanned list")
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
	icon := filepath.Join(dir, "JukaLinux test only app.png")
	if err := jlxTestSolidPNG(icon, color.RGBA{R: 255, G: 0, B: 255, A: 255}); err != nil {
		t.Skipf("the logo cannot be written: %v", err)
	}
	t.Cleanup(func() {
		_ = os.Remove(program)
		_ = os.Remove(icon)
	})
	apps := jlxExternalApps(&Config{})
	for _, app := range apps {
		if app.Path == program {
			if !app.External {
				t.Fatal("a portable program is not marked external")
			}
			if app.Logo != icon {
				t.Fatalf("the program's logo is %q, want %q", app.Logo, icon)
			}
			return
		}
	}
	t.Fatalf("the portable program %q is not in the scanned list", program)
}

// A scanned program's real icon is drawn on its tile. The glyph is only the
// fallback when the device has no picture for it.
func TestJukaLinuxAppTileDrawsItsLogo(t *testing.T) {
	g := newJlxTestRig(t, 1280, 720, 4.96, true, true)
	logo := filepath.Join(t.TempDir(), "logo.png")
	if err := jlxTestSolidPNG(logo, color.RGBA{R: 255, G: 0, B: 255, A: 255}); err != nil {
		t.Fatal(err)
	}
	jlxOpenLibrary(g.cfg)
	w := jlxWinTop()
	if w == nil || w.library == nil {
		t.Fatal("All apps did not open")
	}
	// Opening the library rescans the device; this is the app the scanner
	// would hand back with its TrimUI icon.
	jlxExtMu().Lock()
	jlx.externalGen++
	jlx.external = []jlxApp{{
		Name: "Logo Test App", Path: "/apps/logo-test", Exec: "/apps/logo-test",
		External: true, Icon: "apps", Logo: logo,
	}}
	jlxExtMu().Unlock()
	w.library.query = "Logo Test App"
	g.frame()

	frame := filepath.Join(t.TempDir(), "frame.png")
	g.png(frame)
	f, err := os.Open(frame)
	if err != nil {
		t.Fatal(err)
	}
	im, err := png.Decode(f)
	f.Close()
	if err != nil {
		t.Fatal(err)
	}
	// Magenta is not in the desktop's palette, so any pure magenta pixel is
	// the test logo.
	hits := 0
	bounds := im.Bounds()
	for y := bounds.Min.Y; y < bounds.Max.Y; y++ {
		for x := bounds.Min.X; x < bounds.Max.X; x++ {
			r, gg, bb, _ := im.At(x, y).RGBA()
			if r>>8 >= 245 && gg>>8 <= 10 && bb>>8 >= 245 {
				hits++
			}
		}
	}
	if hits < 16 {
		t.Fatalf("the app's logo was not drawn (%d magenta pixel(s)); the tile fell back to a glyph", hits)
	}
}

func TestJukaLinuxLogoFitsWithoutStretching(t *testing.T) {
	got := appFitArtwork(sdl.Rect{X: 10, Y: 20, W: 40, H: 40}, 200, 100)
	if want := (sdl.Rect{X: 10, Y: 30, W: 40, H: 20}); got != want {
		t.Fatalf("a wide logo fits %+v, want %+v", got, want)
	}
	got = appFitArtwork(sdl.Rect{X: 10, Y: 20, W: 40, H: 40}, 100, 200)
	if want := (sdl.Rect{X: 20, Y: 20, W: 20, H: 40}); got != want {
		t.Fatalf("a tall logo fits %+v, want %+v", got, want)
	}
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
