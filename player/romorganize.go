package main

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// ROMEntry is a normalized ROM record.
type ROMEntry struct {
	Path   string `json:"path"`
	System string `json:"system"`
	Title  string `json:"title"`
	Disc   int    `json:"disc"`
	Hash   string `json:"hash"`
	DupeOf string `json:"dupeOf"`
}

var romOrganizeLast []ROMEntry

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

func romHash(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	// hash first 1MB for speed
	n := len(data)
	if n > 1<<20 {
		n = 1 << 20
	}
	h := sha256.Sum256(data[:n])
	return hex.EncodeToString(h[:])
}

func findROMDuplicates(entries []ROMEntry) []ROMEntry {
	byHash := map[string]string{}
	for i := range entries {
		if entries[i].Hash == "" {
			entries[i].Hash = romHash(entries[i].Path)
		}
		if prev, ok := byHash[entries[i].Hash]; ok && prev != entries[i].Path {
			entries[i].DupeOf = prev
		} else {
			byHash[entries[i].Hash] = entries[i].Path
		}
	}
	return entries
}
