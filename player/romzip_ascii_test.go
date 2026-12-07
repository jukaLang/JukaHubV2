package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnsureASCIIROMPath_ASCII(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	e, _ := w.Create("game.sfc")
	_, _ = e.Write([]byte("x"))
	w.Close()
	f.Close()
	got, cleanup, err := ensureASCIIROMPath(p)
	if err != nil {
		t.Fatal(err)
	}
	cleanup()
	if got != p {
		t.Fatalf("expected original path, got %s", got)
	}
}

func TestEnsureASCIIROMPath_NonASCII(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "a.zip")
	f, _ := os.Create(p)
	w := zip.NewWriter(f)
	e, _ := w.Create("魔法.sfc")
	_, _ = e.Write([]byte("x"))
	w.Close()
	f.Close()
	got, cleanup, err := ensureASCIIROMPath(p)
	if err != nil {
		t.Fatal(err)
	}
	defer cleanup()
	if got == p {
		t.Fatal("expected extracted path")
	}
	if _, err := os.Stat(got); err != nil {
		t.Fatal(err)
	}
	base := filepath.Base(got)
	if !strings.HasPrefix(base, "rom_0") || !strings.HasSuffix(base, ".sfc") {
		t.Fatalf("extracted name = %q, want rom_0*.sfc", base)
	}
	parent := filepath.Dir(got)
	cleanup()
	if _, err := os.Stat(parent); !os.IsNotExist(err) {
		t.Fatalf("cleanup left %s behind: %v", parent, err)
	}
}

func TestRomArgForLaunch(t *testing.T) {
	dir := t.TempDir()
	plain := filepath.Join(dir, "game.gb")
	if err := os.WriteFile(plain, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got, cleanup := romArgForLaunch(plain, "Game Boy", nil)
	cleanup()
	if got != plain {
		t.Fatalf("a non-zip path changed: %q", got)
	}

	archive := filepath.Join(dir, "game.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	w := zip.NewWriter(f)
	e, _ := w.Create("../魔法.sfc")
	_, _ = e.Write([]byte("x"))
	_ = w.Close()
	_ = f.Close()

	rec := &launchRecord{}
	got, cleanup = romArgForLaunch(archive, "Super Nintendo", rec)
	if got == archive || rec.ROMCleanup == nil {
		t.Fatalf("ASCII rewrite = %q, cleanup set = %v", got, rec.ROMCleanup != nil)
	}
	if strings.Contains(filepath.Base(got), "..") || !isASCII(got) {
		t.Fatalf("unsafe extracted path %q", got)
	}
	cleanup()
	if _, err := os.Stat(filepath.Dir(got)); !os.IsNotExist(err) {
		t.Fatalf("cleanup left the temp folder: %v", err)
	}
}
