package main

// ports_libs_test.go — a port launches with its own libraries first on
// LD_LIBRARY_PATH (portLibEnv, ports_env.go): the folders PortMaster's scripts
// put there themselves, ahead of the firmware's, so a port that ships libSDL2,
// a codec or its engine's library loads its own copy.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// chdirTemp makes dir the working folder for the test, so a port's paths can
// be relative: an LD_LIBRARY_PATH is a colon-separated list, and a Windows
// absolute path in it would be split at its drive letter.
func chdirTemp(t *testing.T, dir string) {
	t.Helper()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chdir(old) })
	portMetaForget()
	t.Cleanup(portMetaForget)
}

// portLibDirs names only the folders the port has, in PortMaster's order, and
// only for the architecture this build runs as.
func TestPortLibDirsOrder(t *testing.T) {
	dir := t.TempDir()
	chdirTemp(t, dir)
	script := writePortScript(t, dir, "Game.sh", "#!/bin/bash\nexit 0\n")
	game := filepath.Join(dir, "Game")
	names := []string{"libs.aarch64", "libs", "lib", "libs.armhf"}
	if arch := portArchLibDirName(runtime.GOARCH); arch != "" {
		names = append(names, arch)
	}
	for _, name := range names {
		if err := os.MkdirAll(filepath.Join(game, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	got := portLibDirs(script)
	var want []string
	if arch := portArchLibDirName(runtime.GOARCH); arch != "" {
		want = append(want, filepath.Join(game, arch))
	}
	want = append(want, filepath.Join(game, "libs"), filepath.Join(game, "lib"))
	if strings.Join(got, "|") != strings.Join(want, "|") {
		t.Fatalf("portLibDirs = %q, want %q", got, want)
	}
	for _, d := range got {
		if strings.HasSuffix(d, "libs.armhf") {
			t.Fatalf("portLibDirs put 32-bit libraries on a %s port's path: %q", runtime.GOARCH, got)
		}
	}
	// A port with no library folder of its own gets nothing added.
	plain := writePortScript(t, dir, "Plain.sh", "#!/bin/bash\nexit 0\n")
	if got := portLibDirs(plain); len(got) != 0 {
		t.Fatalf("a port without library folders got %q", got)
	}
}

// portLibEnv puts those folders first, keeps the firmware's entries in order,
// drops an empty entry, adds nothing twice, and reports what it added so the
// launch log says which libraries the port used.
func TestPortLibEnvPrepends(t *testing.T) {
	dir := t.TempDir()
	chdirTemp(t, dir)
	script := writePortScript(t, ".", "Game.sh", "#!/bin/bash\nexit 0\n")
	if err := os.MkdirAll(filepath.Join("Game", "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	lib := filepath.Join("Game", "libs")
	env := []string{"HOME=/tmp", "LD_LIBRARY_PATH=/usr/trimui/lib::/usr/lib"}
	got, added := portLibEnv(env, script)
	if len(added) != 1 || added[0] != lib {
		t.Fatalf("added = %q, want just %q", added, lib)
	}
	value, _ := childEnvLookup(got, "LD_LIBRARY_PATH")
	if want := lib + ":/usr/trimui/lib:/usr/lib"; value != want {
		t.Fatalf("LD_LIBRARY_PATH = %q, want %q", value, want)
	}
	// HOME is untouched: only the library path changes.
	if home, _ := childEnvLookup(got, "HOME"); home != "/tmp" {
		t.Fatalf("HOME = %q, want /tmp", home)
	}
	// A second launch's environment (already carrying the folder) is left as
	// it is: nothing is added twice.
	again, addedAgain := portLibEnv(got, script)
	if addedAgain != nil {
		t.Fatalf("the port's folder was added twice: %q", addedAgain)
	}
	if v, _ := childEnvLookup(again, "LD_LIBRARY_PATH"); v != value {
		t.Fatalf("LD_LIBRARY_PATH changed on the second pass: %q", v)
	}
	// With no LD_LIBRARY_PATH at all the folder is still first.
	fresh, _ := portLibEnv([]string{"HOME=/tmp"}, script)
	if v, _ := childEnvLookup(fresh, "LD_LIBRARY_PATH"); v != lib {
		t.Fatalf("LD_LIBRARY_PATH with none inherited = %q, want %q", v, lib)
	}
}

// The launch plan itself carries them, logs which ones, and leaves a port with
// no library folder — and OldBits' firmware route — alone.
func TestPortLaunchPlanUsesOwnLibraries(t *testing.T) {
	card := t.TempDir()
	chdirTemp(t, card)
	old := portMasterSDRoot
	portMasterSDRoot = card
	defer func() { portMasterSDRoot = old }()

	ports := filepath.Join(card, "Roms", "Ports")
	game := filepath.Join(ports, "Sonic Robo Blast")
	if err := os.MkdirAll(filepath.Join(game, "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	script := writePortScript(t, ports, "Sonic Robo Blast.sh", "#!/bin/bash\ncd \"$(dirname \"$0\")/Sonic Robo Blast\"\n./game\n")
	t.Setenv("LD_LIBRARY_PATH", "/usr/trimui/lib:/usr/lib")
	plan := portBuildLaunchPlan(nil, script, false)
	value, _ := childEnvLookup(plan.Env, "LD_LIBRARY_PATH")
	if libs := filepath.Join(game, "libs"); !strings.HasPrefix(value, libs+":") ||
		!strings.HasSuffix(value, ":/usr/trimui/lib:/usr/lib") {
		t.Fatalf("LD_LIBRARY_PATH = %q, want the port's folder first and the firmware's after it", value)
	}
	named := false
	for _, note := range plan.Notes {
		if strings.Contains(note, "own libraries first on LD_LIBRARY_PATH") && strings.Contains(note, filepath.Join(game, "libs")) {
			named = true
		}
	}
	if !named {
		t.Fatalf("the launch log does not name the libraries: %q", plan.Notes)
	}
	// A port without library folders keeps the firmware's path as it was.
	plain := writePortScript(t, ports, "Plain.sh", "#!/bin/bash\nexit 0\n")
	if v, _ := childEnvLookup(portBuildLaunchPlan(nil, plain, false).Env, "LD_LIBRARY_PATH"); v != "/usr/trimui/lib:/usr/lib" {
		t.Fatalf("a port without libraries changed the path: %q", v)
	}
	// An OldBits launch is the firmware's own route: nothing of JukaHub's is
	// added to it, library folders included.
	oldBits := filepath.Join(card, "Ports", "OldBits")
	if err := os.MkdirAll(filepath.Join(oldBits, "libs"), 0o755); err != nil {
		t.Fatal(err)
	}
	obScript := writePortScript(t, oldBits, "OldBits - Futurama.sh", "#!/bin/bash\nLBHUB_ROOT='/mnt/SDCARD/Roms/oldbits' LBHUB_WRAP=1 bash '/mnt/SDCARD/Roms/oldbits/Futurama.sh'\n")
	if v, _ := childEnvLookup(portBuildLaunchPlan(nil, obScript, false).Env, "LD_LIBRARY_PATH"); strings.Contains(v, oldBits) {
		t.Fatalf("an OldBits launch got JukaHub's library path: %q", v)
	}
}
