package main

import (
	"archive/zip"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	// A ROM archive is never allowed to fill the card while being rewritten
	// for a launch. Anything over these limits keeps the original path and
	// lets the normal launch diagnostics report what happened.
	romASCIIMaxEntry = 512 << 20
	romASCIIMaxTotal = 4 << 30
)

// isASCII reports whether s contains only ASCII bytes.
func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] > 0x7f {
			return false
		}
	}
	return true
}

// romArgForLaunch is the launch path's one entry to the ASCII rewrite. Only
// ZIPs need it (RetroArch's own extractor cannot open a non-ASCII entry), and
// only when a different path came back. The returned cleanup is always safe
// to call: it removes the temporary folder if one was made, and is a no-op
// otherwise. Errors are logged, never swallowed, and keep the original path.
func romArgForLaunch(gamePath, system string, rec *launchRecord) (string, func()) {
	nop := func() {}
	// A game still inside an archive no core here can decode is unpacked once
	// into JukaHub's cache and that image is what starts (rompacked.go). The
	// record names the image, and its note says where it came from, so the
	// report and the card do too.
	if image, note, ok := romPackedImage(gamePath, system); ok {
		if rec != nil {
			rec.ROM = image
			rec.Notes = append(rec.Notes, note)
		}
		return image, nop
	}
	if !strings.EqualFold(filepath.Ext(gamePath), ".zip") {
		return gamePath, nop
	}
	path, cleanup, err := ensureASCIIROMPath(gamePath)
	if err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			logWarn("library", "ASCII ROM entry names for %s: %v (using the original path)", filepath.Base(gamePath), err)
		}
		return gamePath, nop
	}
	if path == gamePath {
		return path, nop
	}
	if rec != nil {
		rec.ROMCleanup = cleanup
	}
	return path, cleanup
}

// ensureASCIIROMPath returns a path RetroArch can open for zipPath. If every
// entry name in the archive is ASCII, zipPath is returned unchanged. Otherwise
// the archive is extracted into a temporary directory with ASCII-safe names and
// the path of the first extracted file is returned together with a cleanup
// function that removes the temporary directory. On any error the original
// path and a no-op cleanup are returned so callers can fall back to the
// previous behaviour.
func ensureASCIIROMPath(zipPath string) (string, func(), error) {
	nop := func() {}
	zr, err := zip.OpenReader(zipPath)
	if err != nil {
		return zipPath, nop, err
	}
	defer zr.Close()

	ascii := true
	for _, f := range zr.File {
		if !isASCII(f.Name) {
			ascii = false
			break
		}
	}
	if ascii {
		return zipPath, nop, nil
	}

	tmp, err := os.MkdirTemp("", "jukahub-rom-*")
	if err != nil {
		return zipPath, nop, err
	}
	cleanup := func() { _ = os.RemoveAll(tmp) }

	var first string
	var total int64
	for i, f := range zr.File {
		if f.FileInfo().IsDir() {
			continue
		}
		if f.UncompressedSize64 > romASCIIMaxEntry || total+int64(f.UncompressedSize64) > romASCIIMaxTotal {
			cleanup()
			return zipPath, nop, fmt.Errorf("archive entry %q is too large to extract", f.Name)
		}
		total += int64(f.UncompressedSize64)
		// Keep only a flat, ASCII, traversal-free name: a ZIP entry can
		// contain ../, a Windows path, or control bytes.
		base := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-+", r) {
				return r
			}
			return '_'
		}, strings.ReplaceAll(filepath.Base(strings.ReplaceAll(f.Name, "\\", "/")), ":", "_"))
		if base == "" || base == "." || base == ".." || !isASCII(base) {
			base = fmt.Sprintf("rom_%d", i)
		} else if !isASCII(filepath.Base(f.Name)) {
			base = fmt.Sprintf("rom_%d_%s", i, base)
		}
		dest := filepath.Join(tmp, base)
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			cleanup()
			return zipPath, nop, err
		}
		rc, err := f.Open()
		if err != nil {
			cleanup()
			return zipPath, nop, err
		}
		out, err := os.Create(dest)
		if err != nil {
			rc.Close()
			cleanup()
			return zipPath, nop, err
		}
		limit := f.UncompressedSize64 + 1
		if _, err := io.Copy(out, io.LimitReader(rc, int64(limit))); err != nil {
			out.Close()
			rc.Close()
			cleanup()
			return zipPath, nop, err
		}
		out.Close()
		rc.Close()
		if first == "" {
			first = dest
		}
	}
	if first == "" {
		cleanup()
		return zipPath, nop, fmt.Errorf("no files in archive")
	}
	return first, cleanup, nil
}
