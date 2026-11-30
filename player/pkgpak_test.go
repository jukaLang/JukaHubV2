package main

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func writePak(t *testing.T, dir, script string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "bin", "tg5040"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(dir, "launch.sh"), []byte(script), 0o755)
	os.WriteFile(filepath.Join(dir, "bin", "tg5040", "tool"), []byte("elf"), 0o755)
}

func withPakEnv(t *testing.T, platform, device string) {
	t.Helper()
	old := pkgPakEnv
	pkgPakEnv = func() (string, string) { return platform, device }
	t.Cleanup(func() { pkgPakEnv = old })
}

func TestPkgAdaptPaksWrapsToolPak(t *testing.T) {
	withPakEnv(t, "tg5040", "brick")
	pkg := t.TempDir()
	pak := filepath.Join(pkg, "Tools", "tg5040", "Wifi Tool.pak")
	writePak(t, pak, "#!/bin/sh\necho hi\n")
	// Other platform, emulator and ROM folders are left alone.
	writePak(t, filepath.Join(pkg, "Tools", "tg5050", "Other.pak"), "#!/bin/sh\n")
	writePak(t, filepath.Join(pkg, "Emus", "tg5040", "GB.pak"), "#!/bin/sh\n")

	got := pkgAdaptPaks(pkg)
	if len(got) != 1 || filepath.ToSlash(got[0]) != "Tools/tg5040/Wifi Tool.pak" {
		t.Fatalf("adapted %v", got)
	}
	wrapper, _ := os.ReadFile(filepath.Join(pak, "launch.sh"))
	for _, want := range []string{pkgPakWrapperMark, `PLATFORM="${PLATFORM:-tg5040}"`, `DEVICE="${DEVICE:-brick}"`, "launch.pak.sh"} {
		if !strings.Contains(string(wrapper), want) {
			t.Errorf("wrapper lacks %q", want)
		}
	}
	orig, _ := os.ReadFile(filepath.Join(pak, pkgPakSource))
	if string(orig) != "#!/bin/sh\necho hi\n" {
		t.Errorf("original script changed: %q", orig)
	}
	cfg, _ := os.ReadFile(filepath.Join(pak, "config.json"))
	if !strings.Contains(string(cfg), `"label":"Wifi Tool"`) {
		t.Errorf("config.json = %s", cfg)
	}
	for _, f := range []string{"Tools/tg5050/Other.pak", "Emus/tg5040/GB.pak"} {
		if _, err := os.Stat(filepath.Join(pkg, filepath.FromSlash(f), "config.json")); err == nil {
			t.Errorf("%s was adapted", f)
		}
	}
	if runtime.GOOS != "windows" {
		if st, _ := os.Stat(filepath.Join(pak, "launch.sh")); st.Mode()&0o100 == 0 {
			t.Error("wrapper is not executable")
		}
	}

	// A second run changes nothing.
	if again := pkgAdaptPaks(pkg); len(again) != 0 {
		t.Errorf("second run adapted %v", again)
	}
	if w2, _ := os.ReadFile(filepath.Join(pak, "launch.sh")); string(w2) != string(wrapper) {
		t.Error("wrapper changed on the second run")
	}
}

func TestPkgPublishAppsPublishesPaks(t *testing.T) {
	withPakEnv(t, "tg5040", "smartpro")
	pkg, apps := t.TempDir(), t.TempDir()
	writePak(t, filepath.Join(pkg, "Tools", "tg5040", "Clock.pak"), "#!/bin/sh\n")

	done, err := pkgPublishApps(pkg, apps, "Clock")
	if err != nil {
		t.Fatal(err)
	}
	if len(done) != 1 || done[0] != "Clock.pak" {
		t.Fatalf("published %v", done)
	}
	for _, f := range []string{"launch.sh", "launch.pak.sh", "config.json", "bin/tg5040/tool", pkgAppMarker} {
		if _, err := os.Stat(filepath.Join(apps, "Clock.pak", filepath.FromSlash(f))); err != nil {
			t.Errorf("missing %s: %v", f, err)
		}
	}
	pkgUnpublishApps(apps, "Clock")
	if _, err := os.Stat(filepath.Join(apps, "Clock.pak")); err == nil {
		t.Error("pak app not removed with its package")
	}
}

func TestPkgAdaptPaksLeavesStockAppsAlone(t *testing.T) {
	withPakEnv(t, "tg5040", "")
	pkg := t.TempDir()
	app := filepath.Join(pkg, "Tool.pak")
	writeApp(t, app)
	if got := pkgAdaptPaks(pkg); len(got) != 0 {
		t.Fatalf("adapted a folder that already has config.json: %v", got)
	}
	if b, _ := os.ReadFile(filepath.Join(app, "launch.sh")); string(b) != "#!/bin/sh\n" {
		t.Error("launch.sh rewritten")
	}
}

func TestPkgAdaptPaksRootLevelPak(t *testing.T) {
	withPakEnv(t, "tg5040", "smartpro")
	pkg := t.TempDir()
	writePak(t, pkg, "#!/bin/sh\necho hi\n")
	os.WriteFile(filepath.Join(pkg, "pak.json"), []byte(`{"name":"HTTP Filebrowser","platforms":["h700","tg5040"]}`), 0o644)

	got := pkgAdaptPaks(pkg)
	if len(got) != 1 || got[0] != "." {
		t.Fatalf("adapted %v", got)
	}
	cfg, _ := os.ReadFile(filepath.Join(pkg, "config.json"))
	if !strings.Contains(string(cfg), `"label":"HTTP Filebrowser"`) {
		t.Errorf("config.json = %s", cfg)
	}
	if apps := pkgFindStockApps(pkg); len(apps) != 1 || apps[0] != "." {
		t.Errorf("found %v", apps)
	}
	apps := t.TempDir()
	done, err := pkgPublishApps(pkg, apps, "HTTP_Filebrowser")
	if err != nil || len(done) != 1 || done[0] != "HTTP_Filebrowser" {
		t.Fatalf("published %v, %v", done, err)
	}
}

func TestPkgAdaptPaksSkipsOtherPlatform(t *testing.T) {
	withPakEnv(t, "tg5040", "")
	pkg := t.TempDir()
	writePak(t, pkg, "#!/bin/sh\n")
	os.WriteFile(filepath.Join(pkg, "pak.json"), []byte(`{"name":"X","platforms":["miyoomini","tg5050"]}`), 0o644)
	if got := pkgAdaptPaks(pkg); len(got) != 0 {
		t.Fatalf("adapted a pak built for other platforms: %v", got)
	}
	if _, err := os.Stat(filepath.Join(pkg, "config.json")); err == nil {
		t.Error("config.json written")
	}
}
