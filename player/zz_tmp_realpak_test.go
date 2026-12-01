package main

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

func copyReal(t *testing.T, src, dst string) {
	t.Helper()
	in, err := os.Open(src)
	if err != nil {
		t.Skip(err)
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		t.Fatal(err)
	}
	out.Close()
}

func TestTmpRealArchives(t *testing.T) {
	withPakEnv(t, "tg5040", "brick")
	dir := os.Getenv("JUKA_PROBE")
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Skip(err)
	}
	for _, e := range ents {
		f := e.Name()
		if e.IsDir() || (filepath.Ext(f) != ".zip" && filepath.Ext(f) != ".pakz") {
			continue
		}
		t.Run(f, func(t *testing.T) {
			stage := filepath.Join(t.TempDir(), "stage")
			dl := filepath.Join(t.TempDir(), "dl")
			copyReal(t, filepath.Join(dir, f), dl)
			if _, err := pkgExtractZip(t.Context(), dl, stage); err != nil {
				t.Fatalf("extract: %v", err)
			}
			adapted := pkgAdaptPaks(stage)
			apps := t.TempDir()
			done, perr := pkgPublishApps(stage, apps, packageDirName(f))
			t.Logf("adapted=%v published=%v err=%v", adapted, done, perr)
			if len(done) != 1 {
				t.Errorf("%s: published %d apps (%v), want exactly one", f, len(done), done)
			}
			for _, n := range done {
				for _, want := range []string{"launch.sh", "config.json", "launch.pak.sh"} {
					if _, err := os.Stat(filepath.Join(apps, n, want)); err != nil {
						t.Errorf("%s: %s lacks %s: %v", f, n, want, err)
					}
				}
			}
		})
	}
}
