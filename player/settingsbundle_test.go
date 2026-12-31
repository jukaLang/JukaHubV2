package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestBundlePathsAndSafety(t *testing.T) {
	for _, path := range []string{"jukauser.json", "themes/neon.json", "notes.json"} {
		if !bundleSafePath(path) {
			t.Errorf("%q was refused", path)
		}
	}
	for _, path := range []string{
		"", "../jukauser.json", "/etc/passwd", "themes/../jukauser.json",
		"themes/sub/deep.json", "themes/notes.txt", "secrets.txt", "manifest.json",
		`themes\evil.json`,
	} {
		if bundleSafePath(path) {
			t.Errorf("%q was accepted", path)
		}
	}
}

func TestBundleRoundTripAndTamper(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	if err := os.MkdirAll("themes", 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("jukauser.json", []byte(`{"variables":{}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join("themes", "neon.json"), []byte(`{"name":"Neon"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	// An unrelated file must not travel.
	if err := os.WriteFile("roms.txt", []byte("secret"), 0o644); err != nil {
		t.Fatal(err)
	}

	data, err := bundleExport(".")
	if err != nil {
		t.Fatal(err)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, file := range reader.File {
		names[file.Name] = true
	}
	if !names["jukauser.json"] || !names["themes/neon.json"] || !names[bundleManifest] || names["roms.txt"] {
		t.Fatalf("entries = %v", names)
	}

	// Import into a clean directory with the same settings file name.
	out := t.TempDir()
	if err := bundleImport(data, out); err != nil {
		t.Fatal(err)
	}
	restored, err := os.ReadFile(filepath.Join(out, "jukauser.json"))
	if err != nil || string(restored) != `{"variables":{}}` {
		t.Fatalf("restored = %q, %v", restored, err)
	}
	if _, err := os.Stat(filepath.Join(out, "roms.txt")); !os.IsNotExist(err) {
		t.Fatal("an unlisted file was imported")
	}

	// Change a byte inside a listed file: the checksum must catch it.
	var tampered bytes.Buffer
	writer := zip.NewWriter(&tampered)
	for _, file := range reader.File {
		stream, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := io.ReadAll(stream)
		_ = stream.Close()
		if file.Name == "jukauser.json" {
			raw = []byte(`{"variables":{"evil":true}}`)
		}
		entry, err := writer.Create(file.Name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := entry.Write(raw); err != nil {
			t.Fatal(err)
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	badOut := t.TempDir()
	if err := bundleImport(tampered.Bytes(), badOut); err == nil || !strings.Contains(err.Error(), "checksum") {
		t.Fatalf("tampered bundle = %v", err)
	}
	if _, err := os.Stat(filepath.Join(badOut, "jukauser.json")); !os.IsNotExist(err) {
		t.Fatal("a failed import wrote a file")
	}
}

func TestSettingsBundleCommand(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chdir(dir); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chdir(old) }()

	archive := filepath.Join(dir, "bundle.zip")
	if handled, code := handleSettingsBundleCommand([]string{"--bundle", "export", archive}); !handled || code != 0 {
		t.Fatalf("export = %v, %d", handled, code)
	}
	if handled, code := handleSettingsBundleCommand([]string{"--bundle", "import", archive}); !handled || code != 0 {
		t.Fatalf("import = %v, %d", handled, code)
	}
	if handled, code := handleSettingsBundleCommand([]string{"--bundle", "nope", archive}); !handled || code != 2 {
		t.Fatalf("bad command = %v, %d", handled, code)
	}
}
