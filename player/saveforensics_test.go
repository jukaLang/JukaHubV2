package main

import (
	"reflect"
	"testing"
)

func TestDiffSaveManifests(t *testing.T) {
	a := saveSnapshotManifest{Roots: []saveSnapshotRoot{
		{
			Slug: "gba",
			Files: []saveSnapshotFile{
				{Path: "save1.sav", Size: 10, SHA256: "aa"},
				{Path: "gone.sav", Size: 5, SHA256: "bb"},
			},
		},
		{
			Slug:  "psp",
			Files: []saveSnapshotFile{{Path: "same.sav", Size: 8, SHA256: "cc"}},
		},
	}}
	b := saveSnapshotManifest{Roots: []saveSnapshotRoot{
		{
			Slug: "gba",
			Files: []saveSnapshotFile{
				{Path: "save1.sav", Size: 11, SHA256: "aa"}, // changed size
				{Path: "new.sav", Size: 4, SHA256: "dd"},
			},
		},
		{
			Slug:  "psp",
			Files: []saveSnapshotFile{{Path: "same.sav", Size: 8, SHA256: "cc"}},
		},
	}}
	got := diffSaveManifests(a, b)
	want := saveFileDiff{
		Added:   []string{"gba/new.sav"},
		Removed: []string{"gba/gone.sav"},
		Changed: []string{"gba/save1.sav"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("diff = %+v, want %+v", got, want)
	}
	if lines := got.lines(); len(lines) != 3 || lines[0] != "+ gba/new.sav" || lines[1] != "- gba/gone.sav" || lines[2] != "~ gba/save1.sav" {
		t.Fatalf("lines = %q", lines)
	}
	if other := diffSaveManifests(b, b); len(other.lines()) != 0 {
		t.Fatalf("a snapshot compared with itself changed: %q", other.lines())
	}
}
