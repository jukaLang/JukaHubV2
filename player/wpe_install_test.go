package main

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// With GitHub's API unreachable, a first install takes the pinned release,
// carries on after a dropped download and lands in Apps/WPE.
func TestWPEInstallFallsBackAndResumes(t *testing.T) {
	sd := t.TempDir()
	src := filepath.Join(t.TempDir(), "wpe.zip")
	f, err := os.Create(src)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	for _, name := range []string{"WPE/launch.sh", "WPE/config.json", "WPE/bin/wpe-tsp"} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte("x"))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	data, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)

	root, fetch, dl, pinned, wait := trimuiSDRootFn, toolboxReleaseFetch, wpeDownloader, wpePinnedRelease, wpeRetryWait
	t.Cleanup(func() {
		trimuiSDRootFn, toolboxReleaseFetch, wpeDownloader, wpePinnedRelease, wpeRetryWait = root, fetch, dl, pinned, wait
	})
	trimuiSDRootFn = func() string { return sd }
	toolboxReleaseFetch = func(context.Context, string) (toolboxRelease, error) {
		return toolboxRelease{}, errToolboxRateLimited
	}
	wpePinnedRelease = toolboxRelease{Tag: "v9", Assets: []releaseAsset{{
		Name: "WPE-9.zip", URL: "https://example.invalid/WPE-9.zip",
		Size: int64(len(data)), Digest: "sha256:" + hex.EncodeToString(sum[:]),
	}}}
	wpeRetryWait = 0
	var dests []string
	wpeDownloader = func(_ context.Context, _, dest string, _ func(int64, int64)) error {
		dests = append(dests, dest)
		if len(dests) == 1 {
			return errors.New("connection reset")
		}
		return os.WriteFile(dest, data, 0o644)
	}

	if err := wpeInstall(nil, false); err != nil {
		t.Fatal(err)
	}
	if len(dests) != 2 || dests[0] != dests[1] {
		t.Fatalf("a retry must resume the same file, got %v", dests)
	}
	if !wpeBrowserInstalled() {
		t.Fatal("WPE is not in Apps/WPE")
	}
	left, _ := filepath.Glob(filepath.Join(sd, "Apps", ".wpe-*"))
	if len(left) != 0 {
		t.Fatalf("staging left behind: %v", left)
	}
}
