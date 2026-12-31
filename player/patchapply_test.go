package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestApplyIPS(t *testing.T) {
	rom := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	patch := []byte{'P', 'A', 'T', 'C', 'H',
		0, 0, 2, 0, 3, 9, 8, 7, // write three bytes at offset 2
		0, 0, 5, 0, 0, 0, 3, 0xAA, // an RLE run of three at offset 5
		'E', 'O', 'F'}
	got, err := applyIPS(rom, patch)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 2, 9, 8, 7, 0xAA, 0xAA, 0xAA}
	if !bytes.Equal(got, want) {
		t.Fatalf("patched ROM = %v, want %v", got, want)
	}
	if rom[2] != 3 {
		t.Fatal("the original ROM changed")
	}
	if _, err := applyIPS(rom, patch[:7]); err == nil {
		t.Fatal("a truncated IPS record was accepted")
	}
}

func TestApplyBPS(t *testing.T) {
	rom := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	// TargetRead(3): 11 22 33; SourceRead(2): ROM[3:5]; SourceCopy(2, -2):
	// ROM[3:5] again; TargetCopy(3, -1): three bytes from the output tail.
	patch := []byte{'B', 'P', 'S', '1',
		1, 0x82, 0x11, 0x22, 0x33,
		0, 0x81,
		2, 0x81, 0x83,
		3, 0x82, 0x81,
		0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0}
	got, err := applyBPS(rom, patch)
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{0x11, 0x22, 0x33, 4, 5, 4, 5, 5, 5, 5}
	if !bytes.Equal(got, want) {
		t.Fatalf("patched ROM = %v, want %v", got, want)
	}
	if _, err := applyBPS(rom, append([]byte(nil), patch[:9]...)); err == nil {
		t.Fatal("a truncated BPS command was accepted")
	}
}

func TestApplyPatchFile(t *testing.T) {
	dir := t.TempDir()
	patchPath := filepath.Join(dir, "test.ips")
	romPath := filepath.Join(dir, "game.rom")
	outPath := filepath.Join(dir, "patched.rom")
	patch := []byte{'P', 'A', 'T', 'C', 'H', 0, 0, 0, 0, 1, 0x2a, 'E', 'O', 'F'}
	if err := os.WriteFile(patchPath, patch, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(romPath, []byte{1, 2, 3}, 0o644); err != nil {
		t.Fatal(err)
	}
	kind, err := applyPatchFile(patchPath, romPath, outPath)
	if err != nil || kind != "IPS" {
		t.Fatalf("apply = %q, %v", kind, err)
	}
	data, err := os.ReadFile(outPath)
	if err != nil || !bytes.Equal(data, []byte{0x2a, 2, 3}) {
		t.Fatalf("output = %v, %v", data, err)
	}
}
