package main

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"
)

func TestPkgExtractZipPreservesPermissions(t *testing.T) {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for _, c := range []struct {
		name string
		mode int
		data string
	}{
		{"exec.sh", 0o755, "#!/bin/sh\n"},
		{"private.txt", 0o600, "secret\n"},
		{"groupexec.bin", 0o710, "x\n"},
	} {
		h := &zip.FileHeader{Name: c.name, Method: zip.Store}
		h.SetMode(os.FileMode(c.mode))
		w, err := zw.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(w, c.data); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := filepath.Join(t.TempDir(), "a.zip")
	if err := os.WriteFile(archive, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(t.TempDir(), "stage")
	zr,_ := zip.OpenReader(archive)
	for _,f := range zr.File { t.Logf("zip entry %s mode=%o", f.Name, f.Mode()) }
	zr.Close()
	files, err := pkgExtractZip(t.Context(), archive, stage)
	if err != nil {
		t.Fatalf("extract: %v", err)
	}
	if len(files) != 3 {
		t.Fatalf("files=%v", files)
	}
	cases := map[string]int{
		"exec.sh":       0o755,
		"private.txt":   0o600,
		"groupexec.bin": 0o710,
	}
	for name, want := range cases {
		st, err := os.Stat(filepath.Join(stage, name))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if int(st.Mode().Perm()) != want {
			t.Errorf("%s mode=%o want=%o", name, st.Mode().Perm(), want)
		}
	}
}

