package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestAtomicWriteLatestKeepsTheNewestAndDrains(t *testing.T) {
	p := filepath.Join(t.TempDir(), "x.json")
	for _, v := range []string{"one", "two", "three"} {
		if err := atomicWriteLatest(p, []byte(v), false, nil); err != nil {
			t.Fatal(err)
		}
	}
	// A waiting write goes after every earlier one.
	if err := atomicWriteLatest(p, []byte("four"), true, nil); err != nil {
		t.Fatal(err)
	}
	atomicWritesDrain()
	b, err := os.ReadFile(p)
	if err != nil || string(b) != "four" {
		t.Fatalf("file = %q, %v; want the newest save", b, err)
	}
}

func TestLinuxPkgMkdirAllReplacesABrokenLink(t *testing.T) {
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Skip("no os.Root")
	}
	defer root.Close()
	if err := root.MkdirAll("usr/share/perl/5.38.2", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("../nowhere/pod", "usr/share/perl/5.38.2/pod"); err != nil {
		t.Skip("symlinks not supported here")
	}
	if err := linuxPkgMkdirAll(root, "usr/share/perl/5.38.2/pod"); err != nil {
		t.Fatalf("a broken link stopped the folder: %v", err)
	}
	if st, err := root.Lstat("usr/share/perl/5.38.2/pod"); err != nil || !st.IsDir() {
		t.Fatalf("pod is not a folder: %v %v", st, err)
	}
	// A working link to a folder is left alone.
	if err := root.MkdirAll("real", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := root.Symlink("real", "alias"); err != nil {
		t.Fatal(err)
	}
	if err := linuxPkgMkdirAll(root, "alias"); err != nil {
		t.Fatal(err)
	}
	if st, _ := root.Lstat("alias"); st == nil || st.Mode()&os.ModeSymlink == 0 {
		t.Fatal("a good link was replaced")
	}
}
