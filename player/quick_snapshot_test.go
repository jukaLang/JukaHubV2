package main

// quick_snapshot_test.go — Quick Settings' Snapshot now row takes a Save
// Manager snapshot without opening the Save Manager.

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestQuickSnapshotNow(t *testing.T) {
	setSaveManagerTestDirs(t)
	clearToastAfterTest(t)
	root := t.TempDir()
	writeSaveTestFile(t, filepath.Join(root, "Mario.srm"), "save data")

	if !quickSnapshotRoots([]saveRoot{{Name: "RetroArch saves", Path: root}}) {
		t.Fatal("Snapshot now did not save a snapshot")
	}
	snaps := listSaveSnapshots()
	if len(snaps) != 1 || snaps[0].Manifest.Label != "manual" {
		t.Fatalf("snapshots after Snapshot now = %+v, want one manual snapshot", snaps)
	}
	if got := currentToast.Message; !strings.HasPrefix(got, "Snapshot ") || !strings.Contains(got, "saved") {
		t.Fatalf("Snapshot now toast = %q", got)
	}

	if quickSnapshotRoots(nil) {
		t.Fatal("Snapshot now with no save folders claimed success")
	}
	if got := currentToast.Message; !strings.Contains(got, "No save folders yet") {
		t.Fatalf("empty folders toast = %q", got)
	}
}

func TestQuickSettingsSnapshotRow(t *testing.T) {
	oldQS, oldApp := qs, appConfig
	t.Cleanup(func() { qs, appConfig = oldQS, oldApp })
	setSaveManagerTestDirs(t)
	qsInit()
	appConfig = &Config{}

	idx := -1
	for i := range qs.links {
		if qs.links[i].Action == qsLinkSnapshot {
			idx = i
		}
	}
	if idx < 0 {
		t.Fatal("Quick Settings has no Snapshot now row")
	}
	if !qs.links[idx].Available || qs.links[idx].Label != "Snapshot now" {
		t.Fatalf("row = %+v", qs.links[idx])
	}
	if spec, ok := qsSpecFor("snapshot"); !ok || spec.Kind != qsKindLink || spec.Link != qsLinkSnapshot {
		t.Fatalf("tile spec: %+v, %v", spec, ok)
	}
}
