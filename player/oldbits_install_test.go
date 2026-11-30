package main

// oldbits_install_test.go — the OldBits entry installs and starts as a port:
// its archive formats, the address in its URL, and the launcher its console
// resolves to (it used to fall through to "no emulator found").

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"os"
	"path/filepath"
	"testing"
)

func writeOldBitsTar(t *testing.T, path, script string, gzipped bool) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var w *tar.Writer
	if gzipped {
		gz := gzip.NewWriter(f)
		defer gz.Close()
		w = tar.NewWriter(gz)
	} else {
		w = tar.NewWriter(f)
	}
	defer w.Close()
	files := map[string]string{
		"OldBits Hub.sh":    script,
		"oldbits-hub/lbhub": "program",
		"oldbits-hub/lib/x": "lib",
	}
	for name, body := range files {
		if err := w.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

func writeOldBitsZip(t *testing.T, path, script string) {
	t.Helper()
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	w := zip.NewWriter(f)
	defer w.Close()
	files := map[string]string{
		"OldBits Hub.sh":    script,
		"oldbits-hub/lbhub": "program",
	}
	for name, body := range files {
		e, err := w.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.Write([]byte(body)); err != nil {
			t.Fatal(err)
		}
	}
}

func TestOldBitsUnpackReadsItsFormats(t *testing.T) {
	const script = "#!/bin/bash\nHUB=\"$HERE/oldbits-hub\"\n"
	for _, tc := range []struct {
		name string
		file string
		make func(t *testing.T, path, script string)
	}{
		{"tar.gz", "hub-archive.tar.gz", func(t *testing.T, path, script string) { writeOldBitsTar(t, path, script, true) }},
		{"plain tar with a .zip name", "hub-archive.zip", func(t *testing.T, path, script string) { writeOldBitsTar(t, path, script, false) }},
		{"zip", "hub-archive.zip", writeOldBitsZip},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			archive := filepath.Join(dir, tc.file)
			tc.make(t, archive, script)
			if err := oldBitsUnpack(archive, dir); err != nil {
				t.Fatalf("unpack: %v", err)
			}
			out := filepath.Join(dir, "unpacked")
			if raw, err := os.ReadFile(filepath.Join(out, "OldBits Hub.sh")); err != nil || string(raw) != script {
				t.Fatalf("launcher = %q, %v", raw, err)
			}
			if !regularFile(filepath.Join(out, "oldbits-hub", "lbhub")) {
				t.Fatal("the program folder was not unpacked")
			}
		})
	}
}

func TestOldBitsArchiveName(t *testing.T) {
	for url, want := range map[string]string{
		"https://oldbits.net/dl/_hub/OldBitsHub-2026.11.30-1807.tar.gz?m=1&w=1": "hub-archive.tar.gz",
		"https://example.com/hub.tgz":                                           "hub-archive.tar.gz",
		"https://example.com/hub.tar":                                           "hub-archive.tar",
		"https://example.com/hub.zip":                                           "hub-archive.zip",
	} {
		if got := oldBitsArchiveName(url); got != want {
			t.Errorf("oldBitsArchiveName(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestOldBitsHubProgramDir(t *testing.T) {
	dir := t.TempDir()
	script := filepath.Join(dir, "OldBits Hub.sh")
	if err := os.WriteFile(script, []byte("#!/bin/bash\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubProgramDir(script); got != "" {
		t.Fatalf("no program folder should be found yet, got %q", got)
	}
	hub := filepath.Join(dir, "oldbits-hub")
	if err := os.MkdirAll(filepath.Join(hub, "lib"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(hub, "lbhub"), []byte("x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := oldBitsHubProgramDir(script); got != hub {
		t.Fatalf("oldBitsHubProgramDir = %q, want %q", got, hub)
	}
	// The archive's own program and SDL library make the launch ready.
	if err := os.WriteFile(filepath.Join(hub, "lib", "libSDL2-2.0.so.0"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := oldBitsPreflight(script); err != nil {
		t.Fatalf("preflight: %v", err)
	}
}

func TestOldBitsConsoleStartsAsAPort(t *testing.T) {
	if got := resolveGameLauncher(oldBitsLibrarySystem); got != portsLibraryLauncher {
		t.Fatalf("resolveGameLauncher(%q) = %q, want the port launcher %q", oldBitsLibrarySystem, got, portsLibraryLauncher)
	}
}
