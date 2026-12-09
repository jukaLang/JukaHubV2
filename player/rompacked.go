package main

// rompacked.go — a game still inside an archive no core here can decode is
// unpacked once, into JukaHub's own cache, and the image is what starts.
//
// RetroArch opens .zip itself and Dolphin opens a plain disc image; a .7z is
// neither: the frontend hands the archive to a core that reads .iso/.rvz/.gcz,
// the core refuses it, and the launch ends after a second or two with exit
// status 1 and nothing in RetroArch's log but its own menu — the shape of
// JH-29TKQ4 (Animal Crossing - City Folk, a 53.3 MB .7z in Roms/N64). The
// archive was never the game's fault: it holds the image, and the image is what
// the emulator wants. A .zip is the same story for the consoles whose cores
// take a real image path and nothing else — Dolphin (GameCube, Wii), ARMSX2
// (PS2) and Azahar (3DS): RetroArch does not unpack a zip for them, so the
// shelves list an archive only because this file unpacks it. For every other
// console a .zip is left alone, because RetroArch opens it and a second copy
// in the cache would only cost card space.
//
// Both readers are in-process: .7z through sevenzip.go and .zip through Go's
// archive/zip, so nothing here starts a program on the handheld.
//
// So the launch path resolves a packed game once (romArgForLaunch): the archive
// is unpacked into <data>/romcache/<archive key>/ with the in-process 7-Zip
// reader (files_extract_7z.go — Copy, LZMA, LZMA2 and the ARM branch filters),
// the single image it holds is kept, and that image is what the launcher is
// given. The cache is keyed by the archive's path, size and modification time,
// so the second launch of the same game reuses the image without touching the
// archive again, and a new copy of the archive (a different size or time) is a
// new key and is unpacked once more.
//
// Nothing here guesses: an archive with two images (a multi-disc RPG), one
// whose image the console's cores do not read (a Wii .iso in Roms/N64), one
// larger than FAT32 can hold, or one the reader cannot decode (BCJ2, PPMd, AES)
// is left alone, and the launch card's packed-archive finding (gamediag.go) is
// what tells the player why — the extraction failing is not allowed to hide the
// reason, and the reason is not allowed to pretend extraction was tried.

import (
	"archive/zip"
	"context"
	"encoding/json"
	"fmt"
	"hash/crc32"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

const (
	// romPackedCacheDirName is the folder under JukaHub's data folder the
	// unpacked images live in.
	romPackedCacheDirName = "romcache"
	// romPackedMaxBytes is the largest image a launch unpacks: a file of 4 GB
	// cannot exist on the card's FAT32 at all, so anything at or above it is
	// left packed rather than filling the card with an image that cannot be
	// written whole.
	romPackedMaxBytes = uint64(4<<30) - (1 << 20)
	// romPackedCRCRecheckBytes bounds the cache's CRC check: an image this
	// size is verified against the CRC the archive carries (a copy that
	// stopped partway is unpacked again); a bigger one is trusted by size,
	// because reading it back would cost more than the launch saves.
	romPackedCRCRecheckBytes = 256 << 20
)

// romPackedCacheDir is the cache root. A variable so a test can point it at a
// temporary folder; the app uses JukaHub's own data folder, which survives the
// card being remounted (the archive's key follows the card's file).
var romPackedCacheDir = func() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		dir = os.TempDir()
	}
	return filepath.Join(dir, romPackedCacheDirName)
}

// romPackedImage returns the image inside a packed archive for a system whose
// cores read that kind of image, unpacking it into the cache the first time.
// ok is false when the archive is not one this can do that with, and the
// caller then leaves the game as it is (and the launch card's packed-archive
// finding explains it). note is what the launch report and card say.
func romPackedImage(gamePath, system string) (image, note string, ok bool) {
	ext := strings.ToLower(filepath.Ext(gamePath))
	if gamePath == "" || (ext != ".7z" && ext != ".zip") {
		// Only .7z and .zip have an in-process reader. A .rar, .tar or .xz
		// archive is left to the packed-archive finding, which says so.
		return "", "", false
	}
	if ext == ".zip" && !romPackedArchiveSystem(system) {
		// RetroArch unpacks a zip for the cores that need a file on disk, so
		// only the consoles whose cores refuse an archive are done here.
		return "", "", false
	}
	if info, err := os.Stat(gamePath); err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
		return "", "", false
	}
	exts, known := gameDiagSystemExts(system, gamePath)
	if !known {
		return "", "", false
	}
	dir := filepath.Join(romPackedCacheDir(), romPackedKey(gamePath))
	// The cache answers before the archive is opened: what was unpacked is
	// recorded beside the image (romPackedWriteMeta), so a second launch does
	// not read the archive at all — and still starts when the archive itself
	// has since become unreadable.
	if dst, ok := romPackedCached(dir, exts); ok {
		return dst, "Game unpacked earlier from " + filepath.Base(gamePath) + ": launched " + dst + " (the archive is unchanged, nothing was unpacked again)", true
	}
	var entry *sevenZipEntry
	var unpack func(dir string) error
	var err error
	if ext == ".zip" {
		entry, err = romZipSingleEntry(gamePath, exts)
		if entry != nil {
			name := entry.Name
			unpack = func(dir string) error { return romZipExtractEntry(gamePath, name, dir) }
		}
	} else {
		entry, err = romPackedSingleEntry(gamePath, exts)
		unpack = func(dir string) error {
			var st feExtractStats
			return feExtract7z(context.Background(), gamePath, dir, &st, nil)
		}
	}
	if err != nil || entry == nil {
		if err != nil {
			logInfo("library", "packed game %s: %v; leaving it packed", filepath.Base(gamePath), err)
		}
		return "", "", false
	}
	dst := filepath.Join(dir, filepath.Base(entry.Name))
	if info, err := os.Stat(dir); err == nil && info.IsDir() {
		// Half an image from a launch the system stopped, or an entry whose
		// CRC no longer matches: the folder is JukaHub's own, so it goes.
		if err := os.RemoveAll(dir); err != nil {
			logWarn("library", "packed game %s: cannot clear %s: %v", filepath.Base(gamePath), dir, err)
			return "", "", false
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		logWarn("library", "packed game %s: cannot make %s: %v", filepath.Base(gamePath), dir, err)
		return "", "", false
	}
	// feExtractBudget is the card's free space less the extractor's margin, and
	// feExtractMaxBytes when it cannot be read (a full card then stops the
	// write itself). An image that does not fit is left packed rather than
	// half-written.
	if budget, _ := feExtractBudget(dir); budget >= 0 && uint64(budget) < entry.Size+(64<<20) {
		logWarn("library", "packed game %s: needs %d MB free to unpack, %d MB there; leaving it packed",
			filepath.Base(gamePath), (entry.Size+(64<<20))>>20, uint64(budget)>>20)
		os.RemoveAll(dir)
		return "", "", false
	}
	if err := unpack(dir); err != nil {
		logWarn("library", "packed game %s: cannot unpack it (%v); leaving it packed", filepath.Base(gamePath), err)
		os.RemoveAll(dir)
		return "", "", false
	}
	if !romPackedImageUsable(dst, entry) {
		logWarn("library", "packed game %s: the unpacked image is not %s as the archive says", filepath.Base(gamePath), entry.Name)
		os.RemoveAll(dir)
		return "", "", false
	}
	if err := romPackedWriteMeta(dir, entry); err != nil {
		// Without the record the next launch unpacks again; the image itself
		// is usable, so this launch still starts.
		logWarn("library", "packed game %s: cannot record the unpacked image: %v", filepath.Base(gamePath), err)
	}
	return dst, "Game unpacked for this launch from " + filepath.Base(gamePath) + ": launched " + dst +
		" (once; the archive is left as it was, the next launch reuses it)", true
}

// romPackedKey names the cache folder of one archive: its file name, size and
// modification time, so a replaced archive is a different folder.
func romPackedKey(gamePath string) string {
	base := strings.TrimSuffix(filepath.Base(gamePath), filepath.Ext(gamePath))
	var b strings.Builder
	for _, r := range base {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			b.WriteRune(r)
		default:
			b.WriteByte('-')
		}
		if b.Len() >= 48 {
			break
		}
	}
	key := strings.Trim(b.String(), "-.")
	if key == "" {
		key = "game"
	}
	info, err := os.Stat(gamePath)
	if err != nil {
		return key
	}
	return key + "-" + strconv.FormatInt(info.Size(), 10) + "-" + strconv.FormatInt(info.ModTime().Unix(), 10)
}

// romPackedMetaName is the record of what was unpacked, kept beside the
// image: the archive's entry name, its size and its CRC, so the next launch
// knows the cache is whole without opening the archive again.
const romPackedMetaName = "entry.json"

type romPackedMeta struct {
	Name   string `json:"name"`
	Size   uint64 `json:"size"`
	CRC    uint32 `json:"crc"`
	HasCRC bool   `json:"has_crc"`
}

// romPackedCached is the image a previous launch unpacked into dir, when the
// record and the image agree. exts is the system's list, so a cache left by an
// earlier system guess is not handed over.
func romPackedCached(dir string, exts []string) (string, bool) {
	raw, err := os.ReadFile(filepath.Join(dir, romPackedMetaName))
	if err != nil {
		return "", false
	}
	var m romPackedMeta
	if err := json.Unmarshal(raw, &m); err != nil || m.Name == "" || m.Size == 0 {
		return "", false
	}
	base := filepath.Base(m.Name)
	if !gameDiagHasExt(exts, strings.ToLower(filepath.Ext(base))) {
		return "", false
	}
	entry := &sevenZipEntry{Name: base, Size: m.Size, CRC: m.CRC, HasCRC: m.HasCRC}
	dst := filepath.Join(dir, base)
	if !romPackedImageUsable(dst, entry) {
		return "", false
	}
	return dst, true
}

func romPackedWriteMeta(dir string, entry *sevenZipEntry) error {
	m := romPackedMeta{Name: filepath.Base(entry.Name), Size: entry.Size, CRC: entry.CRC, HasCRC: entry.HasCRC}
	raw, err := json.Marshal(m)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, romPackedMetaName), raw, 0o644)
}

// romPackedSingleEntry is the one image an archive holds that this system's
// cores read. nil (and no error) when the archive holds none, more than one (a
// multi-disc game, whose playlist JukaHub does not build here), or a bare .bin
// for a system that needs its sheet beside it.
func romPackedSingleEntry(gamePath string, exts []string) (*sevenZipEntry, error) {
	arc, err := sevenZipOpenFile(gamePath)
	if err != nil {
		return nil, err
	}
	var found []sevenZipEntry
	for _, e := range arc.Entries {
		if e.Dir || e.Size == 0 {
			continue
		}
		ext := strings.ToLower(filepath.Ext(e.Name))
		if !gameDiagHasExt(exts, ext) {
			continue
		}
		if e.Size > romPackedMaxBytes {
			return nil, nil
		}
		found = append(found, e)
	}
	if len(found) != 1 {
		return nil, nil
	}
	e := found[0]
	if strings.EqualFold(filepath.Ext(e.Name), ".bin") && gameDiagHasExt(exts, ".cue") {
		// A PlayStation or Saturn .bin with no .cue beside it is a disc no
		// core can start: the sheet is what names the track layout.
		return nil, nil
	}
	return &e, nil
}

// romPackedArchiveSystem reports a console whose shelf lists .zip and .7z
// because its core reads a real image path and refuses an archive: Dolphin
// (GameCube, Wii), ARMSX2 (PS2) and Azahar (3DS). For those, a zip is unpacked
// like a .7z; for every other console RetroArch's own zip support is the
// answer and nothing is copied. Pure.
func romPackedArchiveSystem(system string) bool {
	if azaharIsSystem(system) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(system)) {
	case "gamecube", "gc", "wii", "playstation 2", "ps2":
		return true
	}
	return false
}

// romZipSingleEntry is romPackedSingleEntry for a .zip: the one image the
// archive holds that this system's cores read, with the CRC its directory
// carries. nil (and no error) when it holds none, more than one (a multi-disc
// game), or a bare .bin for a system that needs its sheet beside it.
func romZipSingleEntry(archive string, exts []string) (*sevenZipEntry, error) {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return nil, err
	}
	defer zr.Close()
	var found []*zip.File
	for _, f := range zr.File {
		if f.FileInfo().IsDir() || f.UncompressedSize64 == 0 {
			continue
		}
		name := strings.ReplaceAll(f.Name, "\\", "/")
		if !gameDiagHasExt(exts, strings.ToLower(filepath.Ext(name))) {
			continue
		}
		if f.UncompressedSize64 > romPackedMaxBytes {
			return nil, nil
		}
		found = append(found, f)
	}
	if len(found) != 1 {
		return nil, nil
	}
	f := found[0]
	name := strings.ReplaceAll(f.Name, "\\", "/")
	if strings.EqualFold(filepath.Ext(name), ".bin") && gameDiagHasExt(exts, ".cue") {
		// A PlayStation or Saturn .bin with no .cue beside it is a disc no
		// core can start: the sheet is what names the track layout.
		return nil, nil
	}
	return &sevenZipEntry{Name: name, Size: f.UncompressedSize64, CRC: f.CRC32, HasCRC: true}, nil
}

// romZipExtractEntry writes the one entry called name from archive into dir,
// under its base name. The entry's declared size bounds the write: a stream
// that runs past it is a damaged archive, not a bigger file.
func romZipExtractEntry(archive, name, dir string) error {
	zr, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != name {
			continue
		}
		dst := filepath.Join(dir, filepath.Base(strings.ReplaceAll(f.Name, "\\", "/")))
		rc, err := f.Open()
		if err != nil {
			return err
		}
		defer rc.Close()
		out, err := os.OpenFile(dst, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
		if err != nil {
			return err
		}
		if _, err := io.Copy(out, io.LimitReader(rc, int64(f.UncompressedSize64)+1)); err != nil {
			out.Close()
			return err
		}
		return out.Close()
	}
	return fmt.Errorf("%s has no entry %q", filepath.Base(archive), name)
}

// romPackedImageUsable reports an unpacked image that is the one the archive
// describes: its size always, and its CRC when the archive carries one and the
// file is small enough to read back cheaply.
func romPackedImageUsable(path string, entry *sevenZipEntry) bool {
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || uint64(info.Size()) != entry.Size {
		return false
	}
	if !entry.HasCRC || entry.Size > romPackedCRCRecheckBytes {
		return true
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	h := crc32.NewIEEE()
	if _, err := io.Copy(h, f); err != nil {
		return false
	}
	return h.Sum32() == entry.CRC
}
