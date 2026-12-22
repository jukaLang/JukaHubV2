// Package cardstamp lets a start skip a full walk of the SD card when nothing
// that could need it has changed.
//
// A Mac or PC leaves litter on a card by writing to it, and every write adds
// or touches a directory entry, which moves that directory's modification
// time. Compute fingerprints the card's top level and the first two levels of
// the named content folders (a few dozen stats, milliseconds), so a start can
// compare it with the fingerprint saved after the last complete walk and only
// walk again when a computer has been at the card, or after maxAge (litter
// dropped deeper than the fingerprint sees is still found within that time).
package cardstamp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
)

// MaxDirs bounds the directories looked at.
const MaxDirs = 4000

// Compute returns a fingerprint of root: its own time, its entries' names, and
// for every top-level folder isTree accepts, that folder and its sub-folders
// down to two levels (time and entry count). Files are never opened.
func Compute(root string, isTree func(name string) bool) (string, error) {
	var lines []string
	dirs := 0
	add := func(rel string, info os.FileInfo, n int) {
		lines = append(lines, fmt.Sprintf("%s|%d|%d", rel, info.ModTime().UnixNano(), n))
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return "", err
	}
	top, err := os.ReadDir(root)
	if err != nil {
		return "", err
	}
	add(".", rootInfo, len(top))
	var walk func(rel string, depth int)
	walk = func(rel string, depth int) {
		if dirs >= MaxDirs {
			return
		}
		dirs++
		full := filepath.Join(root, rel)
		info, err := os.Stat(full)
		if err != nil {
			return
		}
		entries, err := os.ReadDir(full)
		if err != nil {
			return
		}
		add(rel, info, len(entries))
		if depth >= 2 {
			return
		}
		for _, e := range entries {
			if e.IsDir() && e.Type()&os.ModeSymlink == 0 {
				walk(filepath.Join(rel, e.Name()), depth+1)
			}
		}
	}
	for _, e := range top {
		lines = append(lines, "name|"+e.Name())
		if e.IsDir() && e.Type()&os.ModeSymlink == 0 && isTree(e.Name()) {
			walk(e.Name(), 1)
		}
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:]), nil
}

// State is what a finished walk saves.
type State struct {
	Stamp string
	At    time.Time
}

// Load reads a saved state; a missing or damaged file is the zero State.
func Load(path string) State {
	data, err := os.ReadFile(path)
	if err != nil {
		return State{}
	}
	parts := strings.Fields(string(data))
	if len(parts) != 2 {
		return State{}
	}
	secs, err := strconv.ParseInt(parts[1], 10, 64)
	if err != nil {
		return State{}
	}
	return State{Stamp: parts[0], At: time.Unix(secs, 0)}
}

// Save writes the state atomically.
func Save(path string, s State) error {
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, []byte(s.Stamp+" "+strconv.FormatInt(s.At.Unix(), 10)+"\n"), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// ShouldWalk reports whether a full walk is needed: there is no saved state,
// the card's fingerprint moved, or the last walk is older than maxAge (or in
// the future, a clock that was set back).
func ShouldWalk(saved State, current string, now time.Time, maxAge time.Duration) bool {
	if saved.Stamp == "" || saved.Stamp != current {
		return true
	}
	age := now.Sub(saved.At)
	return age < 0 || age > maxAge
}
