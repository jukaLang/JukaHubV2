package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ensure7zROMPath returns a path the emulator can open for archive, a .7z.
// The emulator's own extractor cannot open a .7z, so the archive is
// unpacked into a temporary folder and the path of its first file is
// returned together with a cleanup that removes the folder. On any error
// the original path and a no-op cleanup are returned so callers can fall
// back to the previous behaviour.
func ensure7zROMPath(archive string) (string, func(), error) {
	nop := func() {}
	if !strings.EqualFold(filepath.Ext(archive), ".7z") {
		return archive, nop, fmt.Errorf("not a .7z: %s", archive)
	}
	tmp, err := os.MkdirTemp("", "jukahub-rom-*")
	if err != nil {
		return archive, nop, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }
	job := feExtractJob{Archive: archive, Dest: tmp, Mode: feExtractSmart, Kind: feArchive7z}
	out := feExtractRun(context.Background(), job, nil)
	if out.Err != nil {
		cleanup()
		return archive, nop, out.Err
	}
	target := out.Target
	if out.IsDir {
		// Several items (or one folder): the first file in the folder.
		items, err := os.ReadDir(target)
		if err != nil {
			cleanup()
			return archive, nop, err
		}
		target = ""
		for _, it := range items {
			if !it.IsDir() {
				target = filepath.Join(out.Target, it.Name())
				break
			}
		}
		if target == "" {
			cleanup()
			return archive, nop, fmt.Errorf("no files in the 7z")
		}
	}
	if target == "" {
		cleanup()
		return archive, nop, fmt.Errorf("no files in the 7z")
	}
	return target, cleanup, nil
}
