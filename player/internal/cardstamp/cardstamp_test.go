package cardstamp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func isTree(n string) bool { return strings.EqualFold(n, "Roms") }

func mk(t *testing.T) string {
	root := t.TempDir()
	for _, d := range []string{"Roms/NES", "Roms/SNES/sub/deep", "System/lib"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func stamp(t *testing.T, root string) string {
	t.Helper()
	s, err := Compute(root, isTree)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestStableWhenNothingChanges(t *testing.T) {
	root := mk(t)
	before := stamp(t, root)
	if after := stamp(t, root); after != before {
		t.Fatalf("stamp must be deterministic: %q then %q", before, after)
	}
}

func TestChangesWhenAComputerWritesToTheCard(t *testing.T) {
	cases := map[string]func(root string){
		"file in a system folder": func(r string) { os.WriteFile(filepath.Join(r, "Roms/NES/._Game.nes"), []byte("x"), 0o644) },
		"file at the top":         func(r string) { os.WriteFile(filepath.Join(r, ".DS_Store"), []byte("x"), 0o644) },
		"mac folder at the top":   func(r string) { os.Mkdir(filepath.Join(r, ".Trashes"), 0o755) },
		"new system folder":       func(r string) { os.Mkdir(filepath.Join(r, "Roms/GBA"), 0o755) },
		"file two levels down":    func(r string) { os.WriteFile(filepath.Join(r, "Roms/SNES/sub/x"), []byte("x"), 0o644) },
	}
	for name, change := range cases {
		root := mk(t)
		before := stamp(t, root)
		change(root)
		// Set a clearly different time: a coarse-clock file system may give the
		// same mtime to two writes in one tick, the entry count still differs
		// but a rename-only change would not.
		os.Chtimes(filepath.Join(root, "Roms"), time.Now().Add(time.Hour), time.Now().Add(time.Hour))
		if stamp(t, root) == before {
			t.Errorf("%s: stamp did not change", name)
		}
	}
}

func TestIgnoresFolderOutsideContentTrees(t *testing.T) {
	root := mk(t)
	before := stamp(t, root)
	os.WriteFile(filepath.Join(root, "System/lib/new.so"), []byte("x"), 0o644) // a program folder, not tidied
	if stamp(t, root) != before {
		t.Fatal("writes inside program folders must not trigger a walk")
	}
}

func TestMissingRootErrors(t *testing.T) {
	if _, err := Compute(filepath.Join(t.TempDir(), "nope"), isTree); err == nil {
		t.Fatal("want error")
	}
}

func TestShouldWalk(t *testing.T) {
	now := time.Unix(2_000_000, 0)
	week := 7 * 24 * time.Hour
	ok := State{Stamp: "a", At: now.Add(-time.Hour)}
	cases := []struct {
		name string
		s    State
		cur  string
		want bool
	}{
		{"no saved state", State{}, "a", true},
		{"unchanged and recent", ok, "a", false},
		{"card changed", ok, "b", true},
		{"unchanged but old", State{Stamp: "a", At: now.Add(-8 * 24 * time.Hour)}, "a", true},
		{"clock set back", State{Stamp: "a", At: now.Add(time.Hour)}, "a", true},
	}
	for _, c := range cases {
		if got := ShouldWalk(c.s, c.cur, now, week); got != c.want {
			t.Errorf("%s: got %v want %v", c.name, got, c.want)
		}
	}
}

func TestSaveLoadRoundTripAndDamage(t *testing.T) {
	p := filepath.Join(t.TempDir(), "s")
	want := State{Stamp: "abc123", At: time.Unix(1_700_000_000, 0)}
	if err := Save(p, want); err != nil {
		t.Fatal(err)
	}
	if got := Load(p); got.Stamp != want.Stamp || !got.At.Equal(want.At) {
		t.Fatalf("%+v", got)
	}
	os.WriteFile(p, []byte("garbage"), 0o644)
	if got := Load(p); got.Stamp != "" {
		t.Fatal("damaged file must read as empty")
	}
	if got := Load(filepath.Join(t.TempDir(), "none")); got.Stamp != "" {
		t.Fatal("missing file must read as empty")
	}
}
