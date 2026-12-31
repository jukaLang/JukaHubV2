package main

// A staged update is two things that can part ways: the tag in patch state and
// the staged tree on the card. When the tree went (a cleaned data folder, a
// full card's cleanup) the state kept the tag, the Updates page kept offering
// "Apply staged update", and the install that would download the release again
// was only offered in the else branch — so the update could not be pressed at
// all. reconcileStagedUpdate, at startup, drops a marker whose tree is gone.

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// stagedTestBinaryName is the file name findStagedBinary looks for on this
// host, so the tests stage what a real release archive holds.
func stagedTestBinaryName() string {
	if runtime.GOOS == "windows" {
		return "JukaHub.exe"
	}
	return "JukaHub"
}

// withStagedPatchState points the patch state at a temporary folder, puts tag
// in it as the staged release, and restores both afterwards.
func withStagedPatchState(t *testing.T, tag string, stagedAt string) string {
	t.Helper()
	dir := withTempPatchState(t)
	patchStateMu.Lock()
	prev := *patchState
	patchState = &PatchState{Schema: 1}
	patchState.LastUpdateVer = tag
	patchState.LastUpdateAt = stagedAt
	patchState.LastUpdatePublishedAt = "2026-10-17T21:15:14Z"
	patchState.LastUpdateAsset = "JukaHub-Windows.zip"
	patchStateMu.Unlock()
	t.Cleanup(func() {
		patchStateMu.Lock()
		patchState = &prev
		patchStateMu.Unlock()
	})
	if err := savePatchState(); err != nil {
		t.Fatalf("save state: %v", err)
	}
	return dir
}

// stageTestTree writes the files finishStagedRelease leaves behind for tag:
// the binary inside staging/app-<tag>/ and the ready marker beside it.
func stageTestTree(t *testing.T, dir, tag string) {
	t.Helper()
	staging := filepath.Join(dir, "staging", "app-"+sanitizeFileName(tag))
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, stagedTestBinaryName()), []byte("staged build"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedReadyMarker(staging), []byte(tag+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}

func stagedTag(t *testing.T) string {
	t.Helper()
	patchStateMu.Lock()
	defer patchStateMu.Unlock()
	return patchState.LastUpdateVer
}

func TestReconcileStagedUpdateDropsAMarkerWhoseTreeIsGone(t *testing.T) {
	withStagedPatchState(t, "JukaHub-20261017211513", "2026-10-17T21:52:52Z")

	if stagedUpdateOnDisk("JukaHub-20261017211513") {
		t.Fatal("nothing was staged, yet the release reads as staged")
	}
	reconcileStagedUpdate()
	if got := stagedTag(t); got != "" {
		t.Fatalf("the stale staged tag survived: %q", got)
	}
	loadPatchState()
	if got := stagedTag(t); got != "" {
		t.Fatalf("the stale staged tag is still on disk: %q", got)
	}
	patchStateMu.Lock()
	defer patchStateMu.Unlock()
	if patchState.LastUpdateAt != "" || patchState.LastUpdatePublishedAt != "" || patchState.LastUpdateAsset != "" {
		t.Fatalf("the staged release's other fields were kept: %+v", patchState)
	}
}

func TestReconcileStagedUpdateKeepsAStagedTreeOnTheCard(t *testing.T) {
	dir := withStagedPatchState(t, "JukaHub-20261201020112", "2026-12-01T02:05:00Z")
	stageTestTree(t, dir, "JukaHub-20261201020112")

	if !stagedUpdateOnDisk("JukaHub-20261201020112") {
		t.Fatal("a complete staged tree does not read as staged")
	}
	reconcileStagedUpdate()
	if got := stagedTag(t); got != "JukaHub-20261201020112" {
		t.Fatalf("a staged release the card still holds was dropped: %q", got)
	}
}

func TestReconcileStagedUpdateKeepsAStagedTreeWithoutTheReadyMarker(t *testing.T) {
	// finishStagedRelease only logs a ready marker it could not write, so a
	// complete tree can lack one (a card that filled up). The binary is what
	// OpApplyStagedSwap needs, and dropping this staging would cost the download.
	dir := withStagedPatchState(t, "JukaHub-20261201020112", "2026-12-01T02:05:00Z")
	staging := filepath.Join(dir, "staging", "app-"+sanitizeFileName("JukaHub-20261201020112"))
	if err := os.MkdirAll(staging, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(staging, stagedTestBinaryName()), []byte("a staged build"), 0o700); err != nil {
		t.Fatal(err)
	}

	reconcileStagedUpdate()
	if got := stagedTag(t); got != "JukaHub-20261201020112" {
		t.Fatalf("a staged tree the card still holds was dropped: %q", got)
	}
}

func TestDropStaleStagedUpdateLeavesANewerStagingAlone(t *testing.T) {
	withStagedPatchState(t, "JukaHub-20261201020112", "2026-12-01T02:05:00Z")

	dropStaleStagedUpdate("JukaHub-20261017211513")
	if got := stagedTag(t); got != "JukaHub-20261201020112" {
		t.Fatalf("a different release's staging was cleared: %q", got)
	}
}
