package main

// saveforensics.go — "save forensics": compare two Save Manager snapshots by
// their manifests, without restoring either one. The diff is pure so the
// rules are testable; the CLI form prints it for a phone or a terminal.

import (
	"fmt"
	"os"
	"sort"
	"strings"
)

type saveFileDiff struct {
	Added   []string
	Removed []string
	Changed []string
}

// saveManifestFiles indexes a manifest by root slug and slash-separated path.
// The slug keeps two games' "save1.sav" apart.
func saveManifestFiles(manifest saveSnapshotManifest) map[string]saveSnapshotFile {
	out := make(map[string]saveSnapshotFile)
	for _, root := range manifest.Roots {
		for _, f := range root.Files {
			key := root.Slug + "/" + strings.TrimPrefix(f.Path, "/")
			out[key] = f
		}
	}
	return out
}

// diffSaveManifests compares two snapshots' file inventories. A file with a
// different size or hash is changed; same bytes under a new name is still an
// add and a remove, which is what a person restoring a save needs to know.
func diffSaveManifests(a, b saveSnapshotManifest) saveFileDiff {
	old, next := saveManifestFiles(a), saveManifestFiles(b)
	var out saveFileDiff
	for key, f := range next {
		previous, exists := old[key]
		switch {
		case !exists:
			out.Added = append(out.Added, key)
		case previous.Size != f.Size || !strings.EqualFold(previous.SHA256, f.SHA256):
			out.Changed = append(out.Changed, key)
		}
	}
	for key := range old {
		if _, exists := next[key]; !exists {
			out.Removed = append(out.Removed, key)
		}
	}
	sort.Strings(out.Added)
	sort.Strings(out.Removed)
	sort.Strings(out.Changed)
	return out
}

func (d saveFileDiff) lines() []string {
	var out []string
	for _, name := range d.Added {
		out = append(out, "+ "+name)
	}
	for _, name := range d.Removed {
		out = append(out, "- "+name)
	}
	for _, name := range d.Changed {
		out = append(out, "~ "+name)
	}
	return out
}

// handleSaveDiffCommand handles `JukaHub --diff-saves <a> <b>`: two snapshot
// directories, printed oldest → newest. It needs no display or config.
func handleSaveDiffCommand(args []string) (bool, int) {
	if len(args) == 0 || args[0] != "--diff-saves" {
		return false, 0
	}
	if len(args) != 3 {
		fmt.Fprintln(os.Stderr, "usage: JukaHub --diff-saves <older snapshot dir> <newer snapshot dir>")
		return true, 2
	}
	a, errA := loadSaveSnapshot(args[1])
	b, errB := loadSaveSnapshot(args[2])
	if errA != nil || errB != nil {
		if errA != nil {
			fmt.Fprintln(os.Stderr, "older snapshot:", errA)
		}
		if errB != nil {
			fmt.Fprintln(os.Stderr, "newer snapshot:", errB)
		}
		return true, 1
	}
	fmt.Printf("%s -> %s\n", a.Manifest.Created.Format("2006-01-02 15:04"), b.Manifest.Created.Format("2006-01-02 15:04"))
	lines := diffSaveManifests(a.Manifest, b.Manifest).lines()
	if len(lines) == 0 {
		fmt.Println("no file changes")
	}
	for _, line := range lines {
		fmt.Println(line)
	}
	return true, 0
}
