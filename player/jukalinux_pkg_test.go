package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// TestJukaLinuxWindowsCentered checks that floating windows open centered in
// the work area with a natural margin, with no cascading offset.
func TestJukaLinuxWindowsCentered(t *testing.T) {
	jlxTestDesktop(t)
	area := jlxWorkArea()
	kinds := []struct {
		kind             jlxWinKind
		app, title       string
		w, h, minW, minH int32
	}{
		{jlxWinSettings, "settings", "Settings", 600, 520, 420, 240},
		{jlxWinTerm, "terminal", "Terminal", 720, 430, 380, 220},
		{jlxWinBrowser, "browser", "Browser", 980, 660, 460, 320},
	}
	for _, k := range kinds {
		w := jlxWinOpen(k.kind, k.app, k.title, "apps", k.w, k.h, k.minW, k.minH)
		if w == nil {
			t.Fatalf("%s did not open", k.title)
		}
		frame := jlxWinFrame(w)
		wantX := area.X + (area.W-frame.W)/2
		wantY := area.Y + (area.H-frame.H)/2
		if abs32(frame.X-wantX) > 1 || abs32(frame.Y-wantY) > 1 {
			t.Errorf("%s is not centered: got (%d,%d) want (%d,%d)", k.title, frame.X, frame.Y, wantX, wantY)
		}
		if frame.X < area.X || frame.Y < area.Y || frame.X+frame.W > area.X+area.W || frame.Y+frame.H > area.Y+area.H {
			t.Errorf("%s leaves the work area: %+v (area %+v)", k.title, frame, area)
		}
		jlxWinClose(w, appConfig)
	}
}

func abs32(v int32) int32 {
	if v < 0 {
		return -v
	}
	return v
}

// TestJukaLinuxHalfWindowsOnHandheld keeps the handheld's documented side-by-
// side layout while Auto is on.
func TestJukaLinuxHalfWindowsOnHandheld(t *testing.T) {
	jlxTestPanel(t, 1024, 768, 3.2, true, false)
	oldUI := jlx
	jlx = jlxUI{active: true, screen: jlxScreenDesktop, state: jlxState{Taskbar: "bottom"}, paths: jlxPathsFor(t.TempDir())}
	t.Cleanup(func() { jlxWinCloseAll(); jlx = oldUI })
	area := jlxWorkArea()
	w1 := jlxWinOpen(jlxWinSettings, "settings", "Settings", "settings", 600, 520, 420, 240)
	w2 := jlxWinOpen(jlxWinTerm, "terminal", "Terminal", "terminal", 720, 430, 380, 220)
	if w1 == nil || w2 == nil {
		t.Fatal("windows did not open")
	}
	f1, f2 := jlxWinFrame(w1), jlxWinFrame(w2)
	if f1.X != area.X || f1.W != area.W/2 {
		t.Errorf("first window is not on the left half: %+v", f1)
	}
	if f2.X != area.X+area.W/2 || f2.W != area.W-area.W/2 {
		t.Errorf("second window is not on the right half: %+v", f2)
	}
}

// TestJukaLinuxPackageCatalog checks the shape of the curated catalog and that
// the two flagship desktop programs have complete install and launch metadata.
func TestJukaLinuxPackageCatalog(t *testing.T) {
	seen := map[string]bool{}
	for _, item := range jlxPkgCatalog {
		if item.ID == "" || item.Name == "" || item.Category == "" {
			t.Fatalf("incomplete catalog entry: %+v", item)
		}
		if seen[item.ID] {
			t.Fatalf("duplicate package id %q", item.ID)
		}
		seen[item.ID] = true
		if item.FlatpakID == "" && len(item.AptPkgs) == 0 && len(item.LinuxPkgs) == 0 && item.Wine == nil {
			t.Fatalf("%s has no install source", item.ID)
		}
		if !item.Console && item.FlatpakID == "" && item.Wine == nil && len(item.Launch) == 0 {
			t.Fatalf("%s has no graphical launch command", item.ID)
		}
	}
	lo := jlxPkgByID("libreoffice")
	if lo == nil || lo.FlatpakID != "org.libreoffice.LibreOffice" || len(lo.AptPkgs) < 3 {
		t.Fatal("LibreOffice is missing its Flatpak and apt definitions")
	}
	npp := jlxPkgByID("notepadpp")
	if npp == nil || npp.Wine == nil || npp.Wine.ResolveURL == nil || len(npp.Wine.ExePaths) == 0 {
		t.Fatal("Notepad++ is missing its Wine installer definition")
	}
	rows := jlxPkgRows(jlxPkgCatEditors, "notepad")
	if len(rows) != 1 || rows[0].ID != "notepadpp" {
		t.Fatalf("search/filter did not find Notepad++: %+v", rows)
	}
}

// TestJukaLinuxPackageBackendSelection checks that the manager picks the best
// available backend for each program.
func TestJukaLinuxPackageBackendSelection(t *testing.T) {
	oldFlatpak, oldApt, oldWine, oldLinux := jlxPkgFlatpakOK, jlxPkgAptOK, jlxPkgWineOK, jlxPkgHandheldOK
	t.Cleanup(func() {
		jlxPkgFlatpakOK, jlxPkgAptOK, jlxPkgWineOK, jlxPkgHandheldOK = oldFlatpak, oldApt, oldWine, oldLinux
	})
	jlxPkgHandheldOK = func() bool { return false }

	jlxPkgFlatpakOK = func() bool { return true }
	jlxPkgAptOK = func() bool { return true }
	jlxPkgWineOK = func() bool { return true }
	if got := jlxPkgBackend(*jlxPkgByID("libreoffice")); got != "flatpak" {
		t.Fatalf("LibreOffice backend: got %q want flatpak", got)
	}
	if got := jlxPkgBackend(*jlxPkgByID("notepadpp")); got != "wine" {
		t.Fatalf("Notepad++ backend: got %q want wine", got)
	}
	jlxPkgFlatpakOK = func() bool { return false }
	if got := jlxPkgBackend(*jlxPkgByID("libreoffice")); got != "apt" {
		t.Fatalf("LibreOffice fallback backend: got %q want apt", got)
	}
	jlxPkgAptOK = func() bool { return false }
	jlxPkgWineOK = func() bool { return false }
	jlxPkgHandheldOK = func() bool { return true }
	if got := jlxPkgBackend(*jlxPkgByID("python3")); got != "linuxpkg" {
		t.Fatalf("Python 3 handheld backend: got %q want linuxpkg", got)
	}
}

// TestJukaLinuxEmbedVisibility checks that an embedded native window is shown
// in step with its JukaLinux frame and hidden under shell overlays.
func TestJukaLinuxEmbedVisibility(t *testing.T) {
	jlxTestDesktop(t)
	oldEmbed := jlxEmbed
	t.Cleanup(func() { jlxEmbed = oldEmbed })
	var shown, hidden, attached, placed, focused int
	jlxEmbed = jlxEmbedDriver{
		supported: func() bool { return true },
		parent:    func() (uintptr, uintptr, bool) { return 100, 200, true },
		find:      func(int) (uintptr, bool) { return 0, false },
		attach:    func(uintptr, uintptr, sdl.Rect) bool { attached++; return true },
		place:     func(uintptr, uintptr, sdl.Rect) { placed++ },
		show: func(_ uintptr, visible bool) {
			if visible {
				shown++
			} else {
				hidden++
			}
		},
		focus: func(uintptr, uintptr) { focused++ },
		close: func(uintptr) {},
	}
	w := jlxWinOpen(jlxWinForeign, "notepadpp", "Notepad++", "edit", 980, 660, 460, 320)
	if w == nil {
		t.Fatal("foreign window did not open")
	}
	f := &jlxForeign{handle: 42, attached: true, app: jlxApp{Name: "Notepad++"}}
	w.foreign = f
	jlxWinActivate(w.id)
	jlxEmbedSync()
	if attached == 0 || focused == 0 {
		t.Fatalf("embedded window was not attached or focused: attached=%d focused=%d", attached, focused)
	}
	// A second frame keeps the same attachment without reparenting again.
	jlxEmbedSync()
	if attached != 1 {
		t.Fatalf("embedded window was reparented more than once: attached=%d", attached)
	}
	before := hidden
	jlx.startOpen = true
	jlxEmbedSync()
	if hidden <= before {
		t.Fatal("embedded window stayed visible under Start")
	}
	jlx.startOpen = false
	jlxWinMinimize(w)
	before = hidden
	jlxEmbedSync()
	if hidden <= before {
		t.Fatal("embedded window stayed visible when minimized")
	}
}

// TestJukaLinuxPkgSizesLogAndVersions checks size estimates, the persistent
// log and the recorded versions used for update detection.
func TestJukaLinuxPkgSizesLogAndVersions(t *testing.T) {
	oldDir := jlxPkgDataDir
	dir := t.TempDir()
	jlxPkgDataDir = func() jlxPaths { return jlxPathsFor(dir) }
	t.Cleanup(func() { jlxPkgDataDir = oldDir })

	if got := jlxPkgEstimateBytes("~350 MB"); got != 350*1024*1024 {
		t.Fatalf("size estimate: got %d", got)
	}
	if got := jlxPkgEstimateBytes("1.5 GB"); got != int64(1.5*1024*1024*1024) {
		t.Fatalf("GB size estimate: got %d", got)
	}
	if got := jlxPkgEstimateBytes("unknown"); got != 0 {
		t.Fatalf("bad size estimate: got %d", got)
	}
	jlxPkgAppendLog("Install notepadpp: started")
	data, err := os.ReadFile(jlxPkgLogPath())
	if err != nil || !strings.Contains(string(data), "Install notepadpp: started") {
		t.Fatalf("package log did not record the line: %q %v", data, err)
	}
	jlxPkgRecordVersion("notepadpp", "8.6.8")
	if got := jlxPkgReadVersions()["notepadpp"]; got != "8.6.8" {
		t.Fatalf("recorded version: got %q", got)
	}
	jlxPkgForgetVersion("notepadpp")
	if got := jlxPkgReadVersions()["notepadpp"]; got != "" {
		t.Fatalf("version was not removed: got %q", got)
	}
}

// TestJukaLinuxPkgWineLaunchScript checks that a Notepad++ launcher carries the
// Box64/Wine runtime environment and starts the right Windows executable.
func TestJukaLinuxPkgWineLaunchScript(t *testing.T) {
	oldDir := jlxPkgDataDir
	dir := t.TempDir()
	jlxPkgDataDir = func() jlxPaths { return jlxPathsFor(dir) }
	t.Cleanup(func() { jlxPkgDataDir = oldDir })

	item := *jlxPkgByID("notepadpp")
	rt := wineRT{Command: "/bin/sh", Lead: []string{"/opt/jukahub/wine/bin/wine"}}
	env := map[string]string{"WINEPREFIX": "/mnt/SDCARD/Windows", "BOX64_DYNACACHE": "0"}
	if err := jlxPkgWineLaunchScript(item, rt, env, `C:\Program Files\Notepad++\notepad++.exe`); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(jlxPkgWineScriptPath(item.ID))
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"export BOX64_DYNACACHE='0'", "export WINEPREFIX='/mnt/SDCARD/Windows'",
		"exec '/bin/sh' '/opt/jukahub/wine/bin/wine'", `C:\Program Files\Notepad++\notepad++.exe`} {
		if !strings.Contains(text, want) {
			t.Errorf("launcher missing %q:\n%s", want, text)
		}
	}
}

// TestJukaLinuxPkgUnregister checks that uninstalling a program removes its
// .jlx shortcut from Start and All apps.
func TestJukaLinuxPkgUnregister(t *testing.T) {
	oldDir := jlxPkgDataDir
	dir := t.TempDir()
	jlxPkgDataDir = func() jlxPaths { return jlxPathsFor(dir) }
	t.Cleanup(func() { jlxPkgDataDir = oldDir })
	p := jlxPathsFor(dir)
	if err := p.ensure(); err != nil {
		t.Fatal(err)
	}
	appFile := filepath.Join(p.Apps, "notepadpp"+jlxAppExt)
	if err := os.WriteFile(appFile, []byte(`{"name":"Notepad++","exec":"wine","package":"notepadpp"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := jlxWriteInstalledPaths(p, []string{appFile}); err != nil {
		t.Fatal(err)
	}
	jlxPkgUnregisterPkgApp("notepadpp")
	if _, err := os.Stat(appFile); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("installed .jlx app still exists after removal")
	}
	if paths := jlxReadInstalledPaths(p); len(paths) != 0 {
		t.Fatalf("apps.txt still lists removed app: %v", paths)
	}
}
