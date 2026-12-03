package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ROMEntry is a normalized ROM record.
type ROMEntry struct {
	Path   string `json:"path"`
	System string `json:"system"`
	Title  string `json:"title"`
	Disc   int    `json:"disc"`
	Hash   string `json:"hash"`
	DupeOf string `json:"dupeOf"`
	// What the duplicate check read of the file (findROMDuplicates): the
	// SHA-256 of its first romDupHeadBytes, and the size and time the file
	// had then. Hash is the whole file's SHA-256, made only for a file whose
	// size and first bytes another file shares.
	head      string
	size, mod int64
}

// romOrganizeLast is the ROM organizer's list: the games of the latest
// library build and what the last duplicate check found among them. Render
// thread only: a build hands its list over through tbxPost
// (romOrganizeNoteScan), and the check works on a copy.
var romOrganizeLast []ROMEntry

// romOrganizeState is the duplicate check's state (render thread).
var romOrganizeState struct {
	checking bool // a check is running
	checked  bool // a check has finished since JukaHub started
}

// romDiscSuffix matches the usual ways a multi-disc dump names its discs:
// "(Disc 1)", "[Disk 2]", " - CD3", "_cd4" or a bare trailing "disc 1".
var romDiscSuffix = regexp.MustCompile(`(?i)(?:[\s._-]*)(?:\(|\[)?(?:disc|disk|cd)[\s._-]*([0-9]+)(?:\)|\])?\s*$`)

// romDiscTitle returns the title without its disc marker and the disc number.
// A title with no marker is returned unchanged with disc 0.
func romDiscTitle(title, path string) (string, int) {
	base := strings.TrimSpace(title)
	if base == "" {
		base = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	loc := romDiscSuffix.FindStringSubmatchIndex(base)
	if loc == nil {
		return strings.TrimSpace(base), 0
	}
	disc, _ := strconv.Atoi(base[loc[2]:loc[3]])
	return strings.TrimSpace(base[:loc[0]]), disc
}

// detectSystem guesses the system from path/extension.
func detectSystem(path string) string {
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".nes":
		return "NES"
	case ".snes", ".smc":
		return "SNES"
	case ".gba":
		return "GBA"
	case ".gb", ".gbc":
		return "GameBoy"
	case ".nds":
		return "NDS"
	case ".md", ".gen":
		return "Genesis"
	case ".iso", ".bin", ".cue":
		return "PSX"
	case ".zip":
		return "Archive"
	}
	// Folder-name heuristic. Longer names come first: "snes" contains
	// "nes", so the short name must not win the substring match.
	lower := strings.ToLower(path)
	for _, s := range []string{"snes", "gba", "gbc", "genesis", "psx", "psp", "nes"} {
		if strings.Contains(lower, s) {
			return strings.ToUpper(s)
		}
	}
	return "Unknown"
}

// ── The scan's list ──────────────────────────────────────────────────────

// romOrganizeNoteScan gives the organizer the games of a library build
// (buildGameLibraryWith, on any thread). It reads no file: builds run on
// every look at the card, several at once, and the duplicate check reads
// files only when it is asked for (romOrganizeStartDetect). Hashing every
// game here read each one into memory whole, and a 774 MiB game file ended
// JukaHub on a 1 GB handheld (JH-8V5CP8).
func romOrganizeNoteScan(games []scannedROM) {
	entries := make([]ROMEntry, 0, len(games))
	for _, rom := range games {
		entries = append(entries, ROMEntry{Path: rom.Path, System: rom.System, Title: gameDisplayTitle(rom.Path)})
	}
	tbxPost(func() { romOrganizeLast = romOrganizeMerge(entries, romOrganizeLast) })
}

// romOrganizeMerge gives list what from knows about the same files, by
// path: the duplicate check's hashes with the size and time they were made
// at, and the copy each file duplicates while that copy is on list too. A
// build that lands keeps the last check's answers this way, and a check that
// ends after a newer build puts its answers on that build's list.
func romOrganizeMerge(list, from []ROMEntry) []ROMEntry {
	known := map[string]ROMEntry{}
	for _, e := range from {
		// A path listed twice: the first is the one the check looked at.
		if _, seen := known[e.Path]; !seen && (e.Hash != "" || e.head != "" || e.DupeOf != "") {
			known[e.Path] = e
		}
	}
	var listed map[string]bool
	for i := range list {
		e := known[list[i].Path]
		list[i].Hash, list[i].head, list[i].size, list[i].mod, list[i].DupeOf = e.Hash, e.head, e.size, e.mod, ""
		if e.DupeOf == "" {
			continue
		}
		if listed == nil {
			listed = make(map[string]bool, len(list))
			for _, l := range list {
				listed[l.Path] = true
			}
		}
		if listed[e.DupeOf] {
			list[i].DupeOf = e.DupeOf
		}
	}
	return list
}

// ── The duplicate check ──────────────────────────────────────────────────

// romDupHeadBytes is how much of each file the check compares before it
// reads one whole: files of one size that differ there are not copies.
const romDupHeadBytes = 64 << 10

// romDupSkipExts are files whose bytes say nothing about the game: a .cue or
// .m3u names its tracks, often in the same words for different games, and a
// launcher script is the same for every game it starts.
var romDupSkipExts = map[string]bool{
	".cue": true, ".gdi": true, ".ccd": true, ".toc": true, ".m3u": true, ".m3u8": true,
	".sh": true, ".bat": true, ".cmd": true,
}

// romOrganizeStartDetect is the organizer's Detect duplicates. The check can
// read a good part of the card, so it runs on a thread of its own at the
// lowest CPU and I/O priority, as the library's fingerprint pass does
// (libindex_crc.go), and the screen and a toast say when it is done.
func romOrganizeStartDetect(config *Config) {
	if len(romOrganizeLast) == 0 {
		showToast("Scan the games library first", ToastInfo())
		return
	}
	if romOrganizeState.checking {
		showToast("Still checking for duplicates…", ToastInfo())
		return
	}
	romOrganizeState.checking = true
	entries := append([]ROMEntry(nil), romOrganizeLast...)
	ensureROMOrganizerScene(config)
	showToast("Checking "+strconv.Itoa(len(entries))+" games for duplicates…", ToastInfo())
	go func() {
		var found []ROMEntry
		defer func() {
			if r := recover(); r != nil {
				logWarn("library", "the duplicate check stopped: %v", r)
				found = nil
			}
			result := found
			tbxPost(func() { romOrganizeDetectDone(result) })
		}()
		libIndexLowPriority()
		started := time.Now()
		found = findROMDuplicates(entries)
		dupes := 0
		for _, e := range found {
			if e.DupeOf != "" {
				dupes++
			}
		}
		logInfo("library", "duplicate check: %d of %d games are copies of another (%s)", dupes, len(found), time.Since(started).Round(time.Millisecond))
	}()
}

// romOrganizeDetectDone puts a finished check on the organizer's list as it
// is now (render thread): a build that landed meanwhile replaced the list the
// check started from.
func romOrganizeDetectDone(found []ROMEntry) {
	romOrganizeState.checking = false
	if found == nil {
		showToast("The duplicate check stopped", ToastWarn())
	} else {
		romOrganizeState.checked = true
		romOrganizeLast = romOrganizeMerge(romOrganizeLast, found)
		switch n := countROMDuplicates(); n {
		case 0:
			showToast("No duplicate games found", ToastSuccess())
		case 1:
			showToast("1 game is a copy of another", ToastSuccess())
		default:
			showToast(strconv.Itoa(n)+" games are copies of others", ToastSuccess())
		}
	}
	if appConfig != nil {
		ensureROMOrganizerScene(appConfig)
	}
}

// romOrganizeDupesText is the organizer's Duplicates figure (render thread).
func romOrganizeDupesText() string {
	switch {
	case romOrganizeState.checking:
		return "checking…"
	case !romOrganizeState.checked:
		return "not checked yet"
	}
	return strconv.Itoa(countROMDuplicates())
}

// findROMDuplicates marks each file whose bytes are exactly an earlier listed
// file's: DupeOf names the first copy. It runs off the render thread and
// never holds a file in memory. A file whose size no other file has is not
// opened, files of one size are told apart by their first 64 KiB, and only
// files still alike after that are hashed whole, streamed. What an earlier
// check read is used again while the file's size and time are the same.
func findROMDuplicates(entries []ROMEntry) []ROMEntry {
	bySize := map[int64][]int{}
	listed := make(map[string]bool, len(entries))
	for i := range entries {
		e := &entries[i]
		e.DupeOf = ""
		// One file listed twice is not two copies.
		if listed[e.Path] || romDupSkipExts[strings.ToLower(filepath.Ext(e.Path))] {
			continue
		}
		listed[e.Path] = true
		info, err := os.Stat(e.Path)
		if err != nil || !info.Mode().IsRegular() || info.Size() == 0 {
			e.Hash, e.head = "", ""
			continue
		}
		if size, mod := info.Size(), info.ModTime().UnixNano(); size != e.size || mod != e.mod {
			e.Hash, e.head, e.size, e.mod = "", "", size, mod
		}
		bySize[e.size] = append(bySize[e.size], i)
	}
	buf := make([]byte, romDupHeadBytes)
	for _, same := range bySize {
		if len(same) < 2 {
			continue
		}
		// Each group keeps the list's order, so the first copy is the
		// earliest listed one.
		byHead := map[string][]int{}
		for _, i := range same {
			e := &entries[i]
			if e.head == "" {
				sum, err := romDupSHA256(e.Path, romDupHeadBytes, buf)
				if err != nil {
					continue
				}
				e.head = sum
				if e.size <= romDupHeadBytes {
					e.Hash = sum // that was the whole file
				}
			}
			byHead[e.head] = append(byHead[e.head], i)
		}
		for _, alike := range byHead {
			if len(alike) < 2 {
				continue
			}
			first := map[string]int{}
			for _, i := range alike {
				e := &entries[i]
				if e.Hash == "" {
					sum, err := romDupSHA256(e.Path, -1, buf)
					if err != nil {
						continue
					}
					e.Hash = sum
				}
				if j, ok := first[e.Hash]; ok {
					e.DupeOf = entries[j].Path
				} else {
					first[e.Hash] = i
				}
			}
		}
	}
	return entries
}

// romDupSHA256 is the SHA-256 of a file's first limit bytes (all of it when
// limit < 0), streamed through buf. It waits while a game runs: the check's
// reads would compete with the game's for the card.
func romDupSHA256(path string, limit int64, buf []byte) (string, error) {
	for libIndexGameRunning() {
		time.Sleep(libIndexCRCWait)
	}
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	var r io.Reader = f
	if limit >= 0 {
		r = io.LimitReader(f, limit)
	}
	h := sha256.New()
	if _, err := io.CopyBuffer(h, r, buf); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}
