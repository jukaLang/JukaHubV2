package main

// hakux_test.go — the hakuX install's promises, without a network: only the
// TG5040 package is ever picked from a release, a package merges under Data/
// and Emus/ and nowhere else, a merge keeps every file the package does not
// ship (and the ones it replaces), a failed merge leaves the card as it was, a
// rollback puts the replaced files back (and the unchanged ones a newer package
// dropped), and each model gets the offer or the reason it should.

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestHakuxPickAsset(t *testing.T) {
	assets := []emuGitHubAsset{
		{Name: "xbox-trimui-smart-pro-v0.1.3.zip.sha256", BrowserDownloadURL: "u/sum"},
		{Name: "xbox-trimui-smart-pro-s-v0.1.3.zip", BrowserDownloadURL: "u/pro-s"},
		{Name: "xbox-trimui-smart-pro-v0.1.2.zip", BrowserDownloadURL: "u/old"},
		{Name: "XBOX-TRIMUI-SMART-PRO-V0.1.3.ZIP", BrowserDownloadURL: "u/new"},
		{Name: "xbox-trimui-smart-pro-v0.1.4.zip"},
	}
	if a, ok := hakuxPickAsset(assets, "v0.1.3"); !ok || a.BrowserDownloadURL != "u/new" {
		t.Fatalf("tag v0.1.3 picked %+v (%v), want the v0.1.3 package", a, ok)
	}
	// A tag that names no asset falls back to the newest package that can be
	// downloaded; the v0.1.4 entry has no URL.
	if a, ok := hakuxPickAsset(assets, "halo-fix"); !ok || a.BrowserDownloadURL != "u/new" {
		t.Fatalf("untagged pick = %+v (%v), want the newest downloadable package", a, ok)
	}
	if a, ok := hakuxPickAsset(assets[:2], "v0.1.3"); ok {
		t.Fatalf("picked %q: a checksum side-car or the Smart Pro S package is not the TG5040 package", a.Name)
	}
	if got := hakuxAssetVersion("xbox-trimui-smart-pro-v0.1.3-rc1.zip"); got != "0.1.3-rc1" {
		t.Fatalf("version = %q, want 0.1.3-rc1", got)
	}
	// On equal numbers the final release beats its release candidate, even
	// listed after it (a plain numeric compare read rc1 as 0.1.4.1).
	rc := []emuGitHubAsset{
		{Name: "xbox-trimui-smart-pro-v0.1.4-rc1.zip", BrowserDownloadURL: "u/rc"},
		{Name: "xbox-trimui-smart-pro-v0.1.4.zip", BrowserDownloadURL: "u/final"},
	}
	if a, ok := hakuxPickAsset(rc, "nightly"); !ok || a.BrowserDownloadURL != "u/final" {
		t.Fatalf("picked %+v (%v), want the final v0.1.4 over its rc1", a, ok)
	}
}

// TestHakuxSetAsideDropped: a file the previous version laid down and the new
// package no longer ships moves into the kept copy when it is unchanged and
// stays when it was changed; a rollback puts the moved one back.
func TestHakuxSetAsideDropped(t *testing.T) {
	p, write, read := hakuxTestCard(t)
	write("Emus/XBOX/launch.sh", "v2 launcher")
	write("Data/XBOX/lib/libold.so", "old lib")
	write("Data/XBOX/hakux.cfg", "edited by the user")
	sum := func(s string) string {
		h := sha256.Sum256([]byte(s))
		return hex.EncodeToString(h[:])
	}
	previous := hakuxManifest{Tag: "v0.1.2", Files: []hakuxFileRecord{
		{Path: "Emus/XBOX/launch.sh", SHA256: sum("v1 launcher")},
		{Path: "Data/XBOX/lib/libold.so", SHA256: sum("old lib")},
		{Path: "Data/XBOX/hakux.cfg", SHA256: sum("as shipped")},
	}}
	plan := hakuxMergePlan{
		Launcher: "Emus/XBOX/launch.sh",
		Files:    []hakuxPlanFile{{From: "Emus/XBOX/launch.sh", To: "Emus/XBOX/launch.sh"}},
	}
	root, err := os.OpenRoot(p.SDRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	moved := hakuxSetAsideDropped(root, previous, plan, p.pending())
	if !reflect.DeepEqual(moved, []string{"Data/XBOX/lib/libold.so"}) {
		t.Fatalf("moved = %v, want only the unchanged file the new package dropped", moved)
	}
	if read("Data/XBOX/lib/libold.so") != "<missing>" || read(p.pending()+"/Data/XBOX/lib/libold.so") != "old lib" {
		t.Fatal("the dropped file did not move into the kept copy")
	}
	if read("Data/XBOX/hakux.cfg") != "edited by the user" {
		t.Fatal("a changed file the package dropped must stay where it is")
	}
	if err := hakuxKeepBackup(root, p, hakuxBackupInfo{Tag: "v0.1.2", Launcher: plan.Launcher, Dropped: moved}); err != nil {
		t.Fatalf("keep: %v", err)
	}
	if _, err := hakuxRollback(root, p); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if read("Data/XBOX/lib/libold.so") != "old lib" {
		t.Fatal("the rollback did not put the dropped file back")
	}
}

func TestHakuxPlanMerge(t *testing.T) {
	plan, err := hakuxPlanMerge(
		[]string{"README.md", "emus/XBOX/launch.sh", "Emus/XBOX/config.json", "Data/XBOX/bin/hakux", "Emus/Other/launch.sh"},
		[]string{"Data", "Data/XBOX", "Data/XBOX/saves", "emus", "emus/XBOX", "docs"},
	)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	if plan.Launcher != "Emus/XBOX/launch.sh" {
		t.Fatalf("launcher = %q, want Emus/XBOX/launch.sh", plan.Launcher)
	}
	want := []hakuxPlanFile{
		{From: "Data/XBOX/bin/hakux", To: "Data/XBOX/bin/hakux"},
		{From: "Emus/Other/launch.sh", To: "Emus/Other/launch.sh"},
		{From: "Emus/XBOX/config.json", To: "Emus/XBOX/config.json"},
		{From: "emus/XBOX/launch.sh", To: "Emus/XBOX/launch.sh"},
	}
	if !reflect.DeepEqual(plan.Files, want) {
		t.Fatalf("files = %+v, want %+v", plan.Files, want)
	}
	if !reflect.DeepEqual(plan.Dirs, []string{"Data/XBOX", "Data/XBOX/saves", "Emus/XBOX"}) {
		t.Fatalf("dirs = %v", plan.Dirs)
	}
	if !reflect.DeepEqual(plan.Skipped, []string{"README.md", "docs"}) {
		t.Fatalf("skipped = %v, want README.md and docs", plan.Skipped)
	}

	for _, bad := range [][]string{
		{"Emus/XBOX/launch.sh", "../evil.sh"},
		{"Emus/XBOX/launch.sh", "Data/../../etc/passwd"},
		{"Emus/XBOX/launch.sh", "/etc/passwd"},
		{"Emus/XBOX/launch.sh", `Data\..\..\x`},
		{"Emus/XBOX/launch.sh", "C:/Windows/x"},
		{"Emus/XBOX/launch.sh", "Emus/XBOX/LAUNCH.SH"},
		{"Emus/XBOX/launch.sh", "Data"},
		{"Data/XBOX/only.bin"},
	} {
		if _, err := hakuxPlanMerge(bad, nil); err == nil {
			t.Errorf("hakuxPlanMerge(%q) accepted a package it must refuse", bad)
		}
	}
}

// hakuxTestCard is a temporary SD card with JukaHub's hakuX folder on it.
func hakuxTestCard(t *testing.T) (hakuxPaths, func(rel, body string), func(rel string) string) {
	t.Helper()
	p := hakuxPaths{SDRoot: t.TempDir(), State: "Apps/JukaHub/data/hakux"}
	write := func(rel, body string) {
		t.Helper()
		full := filepath.Join(p.SDRoot, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func(rel string) string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(p.SDRoot, filepath.FromSlash(rel)))
		if err != nil {
			return "<missing>"
		}
		return string(data)
	}
	return p, write, read
}

// hakuxTestPlan plans the package unpacked at stage (relative to the card).
func hakuxTestPlan(t *testing.T, p hakuxPaths, stage string) hakuxMergePlan {
	t.Helper()
	files, dirs, err := hakuxListTree(filepath.Join(p.SDRoot, filepath.FromSlash(stage)))
	if err != nil {
		t.Fatalf("list %s: %v", stage, err)
	}
	plan, err := hakuxPlanMerge(files, dirs)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return plan
}

func TestHakuxMergeKeepsUserFilesAndRollsBack(t *testing.T) {
	p, write, read := hakuxTestCard(t)
	// The card: v1 of the package, plus a setting and a save it never ships.
	write("Emus/XBOX/launch.sh", "v1 launcher")
	write("Emus/XBOX/config.json", "same")
	write("Emus/XBOX/hakux.ini", "user settings")
	write("Data/XBOX/saves/halo.sav", "user save")
	// The unpacked v2: a new launcher, an unchanged file, a new library.
	stage := path.Join(p.stage(), "tree")
	write(stage+"/Emus/XBOX/launch.sh", "v2 launcher")
	write(stage+"/Emus/XBOX/config.json", "same")
	write(stage+"/Data/XBOX/lib/libnew.so", "new lib")
	plan := hakuxTestPlan(t, p, stage)

	root, err := os.OpenRoot(p.SDRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	// What v1's install recorded for its launcher: not what is on the card now,
	// so the user edited it.
	sum := sha256.Sum256([]byte("v1 launcher as installed"))
	known := map[string]string{"Emus/XBOX/launch.sh": hex.EncodeToString(sum[:])}
	res, err := hakuxApplyMerge(root, stage, plan, p.pending(), known)
	if err != nil {
		t.Fatalf("merge: %v", err)
	}
	if read("Emus/XBOX/launch.sh") != "v2 launcher" || read("Data/XBOX/lib/libnew.so") != "new lib" {
		t.Fatal("the merge did not lay the new package down")
	}
	if read("Emus/XBOX/hakux.ini") != "user settings" || read("Data/XBOX/saves/halo.sav") != "user save" {
		t.Fatal("the merge touched files the package does not ship")
	}
	if len(res.Replaced) != 1 || len(res.Added) != 1 || len(res.Unchanged) != 1 || len(res.Records) != 3 {
		t.Fatalf("result = %+v, want 1 replaced, 1 added, 1 unchanged, 3 records", res)
	}
	if !reflect.DeepEqual(res.Edited, []string{"Emus/XBOX/launch.sh"}) {
		t.Fatalf("edited = %v, want the launcher the user changed", res.Edited)
	}
	if !reflect.DeepEqual(res.Created, []string{"Data/XBOX/lib"}) {
		t.Fatalf("created = %v, want the one folder the package added", res.Created)
	}

	info := hakuxBackupInfo{Tag: "v0.1.2", Launcher: plan.Launcher, Replaced: res.Replaced, Added: res.Added, Created: res.Created}
	if err := hakuxKeepBackup(root, p, info); err != nil {
		t.Fatalf("keep: %v", err)
	}
	if got := hakuxKeptTag(p); got != "v0.1.2" {
		t.Fatalf("kept tag = %q, want v0.1.2", got)
	}
	if _, err := hakuxRollback(root, p); err != nil {
		t.Fatalf("rollback: %v", err)
	}
	if read("Emus/XBOX/launch.sh") != "v1 launcher" || read("Data/XBOX/lib/libnew.so") != "<missing>" {
		t.Fatal("the rollback did not restore v1")
	}
	if _, err := os.Stat(filepath.Join(p.SDRoot, "Data", "XBOX", "lib")); !os.IsNotExist(err) {
		t.Fatalf("the rollback left the folder the update made (%v)", err)
	}
	if read("Emus/XBOX/hakux.ini") != "user settings" || read("Data/XBOX/saves/halo.sav") != "user save" {
		t.Fatal("the rollback touched the user's files")
	}
	if hakuxKeptTag(p) != "" {
		t.Fatal("the kept copy should be used up by the rollback")
	}
}

func TestHakuxMergeFailureLeavesCardAsItWas(t *testing.T) {
	p, write, read := hakuxTestCard(t)
	write("Emus/XBOX/launch.sh", "v1 launcher")
	// A folder of the user's sits where the package puts a file. The merge
	// meets it last (files go in name order), after it has already replaced
	// the launcher and added a file in a folder of its own.
	write("Emus/XBOX/zz.bin/keep.txt", "user folder")
	stage := path.Join(p.stage(), "tree")
	write(stage+"/Emus/XBOX/launch.sh", "v2 launcher")
	write(stage+"/Emus/XBOX/new/added.bin", "added")
	write(stage+"/Emus/XBOX/zz.bin", "blocked")
	plan := hakuxTestPlan(t, p, stage)

	root, err := os.OpenRoot(p.SDRoot)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	if _, err := hakuxApplyMerge(root, stage, plan, p.pending(), nil); err == nil {
		t.Fatal("a folder in the way of a package file must stop the merge")
	}
	if read("Emus/XBOX/launch.sh") != "v1 launcher" || read("Emus/XBOX/zz.bin/keep.txt") != "user folder" {
		t.Fatal("a failed merge changed the card")
	}
	for _, left := range []string{"Emus/XBOX/new", p.pending()} {
		if _, err := os.Stat(filepath.Join(p.SDRoot, filepath.FromSlash(left))); !os.IsNotExist(err) {
			t.Errorf("a failed merge left %s behind (%v)", left, err)
		}
	}
}

func TestHakuxSupportFor(t *testing.T) {
	if s := hakuxSupportFor(DeviceTrimuiSmartPro); !s.Offer || s.Untested != "" {
		t.Fatalf("Smart Pro = %+v, want a plain offer", s)
	}
	// Every other TrimUI is offered it, marked untested and never installed by
	// itself; they get spruceUI's build (hakux_fit.go).
	for _, d := range []DeviceModel{DeviceTrimuiBrickPro, DeviceTrimuiBrick, DeviceTrimuiHammer, DeviceTrimuiSmartProS} {
		if s := hakuxSupportFor(d); !s.Offer || s.Untested == "" {
			t.Fatalf("%s = %+v, want an offer marked untested", d, s)
		}
		if !hakuxNeedsFit(d) {
			t.Errorf("%s should get the screen-fit build", d)
		}
	}
	if hakuxNeedsFit(DeviceTrimuiSmartPro) {
		t.Error("the Smart Pro keeps the package's own build")
	}
	for _, d := range []DeviceModel{DeviceUnknown, DeviceDevBuild} {
		if s := hakuxSupportFor(d); s.Offer || s.Reason == "" {
			t.Errorf("%s = %+v, want no offer and a reason", d, s)
		}
	}
}

// The emulator spruceUI's build replaces (hakux_fit.go) is found among the
// files the install recorded, outside the launcher folder too, and only ever a
// 64-bit ARM program named for hakuX: not a library, not a text file, not a
// recorded path that leaves the card's Data/ and Emus/ folders.
func TestHakuxFitTargetFindsRecordedEmulator(t *testing.T) {
	p, write, _ := hakuxTestCard(t)
	elfHead := func(size int) string {
		b := make([]byte, size)
		copy(b, "\x7fELF")
		b[4], b[5], b[16], b[18] = 2, 1, 2, 183 // 64-bit, little-endian, ET_EXEC, EM_AARCH64
		return string(b)
	}
	write("Emus/XBOX/launch.sh", "#!/bin/sh\n")
	write("Emus/XBOX/hakux-helper", elfHead(64))
	write("Emus/XBOX/libhakux.so", elfHead(10000))
	write("Emus/XBOX/hakux.txt", strings.Repeat("x", 9000))
	write("Data/XBOX/bin/hakux.aarch64", elfHead(4096))
	write("escape/hakux", elfHead(20000))
	folder := filepath.Join(p.SDRoot, "Emus", "XBOX")
	m := hakuxManifest{Tag: "v0.1.3", Files: []hakuxFileRecord{{Path: "Data/XBOX/bin/hakux.aarch64"}, {Path: "Data/../escape/hakux"}}}
	got, err := hakuxFitTarget(p.SDRoot, folder, m)
	if want := filepath.Join(p.SDRoot, "Data", "XBOX", "bin", "hakux.aarch64"); err != nil || got != want {
		t.Fatalf("target = %q, %v; want the recorded emulator %q", got, err, want)
	}
	got, err = hakuxFitTarget(p.SDRoot, folder, hakuxManifest{})
	if want := filepath.Join(folder, "hakux-helper"); err != nil || got != want {
		t.Fatalf("target without records = %q, %v; want %q", got, err, want)
	}
	if got, err := hakuxFitTarget(p.SDRoot, filepath.Join(p.SDRoot, "Data"), hakuxManifest{Files: []hakuxFileRecord{{Path: "escape/hakux"}}}); err != nil {
		t.Fatalf("Data/ walk = %q, %v; want the emulator under it", got, err)
	}
}

// The once-per-card record lives in hakuX's state folder on the card and is
// written once: what first showed an Xbox launcher stays, so a later removal
// of hakuX is never answered by installing it again by itself. A failed first
// install noted there holds the pass for a day without ending it.
func TestHakuxAutoMarkerOncePerCard(t *testing.T) {
	p, _, read := hakuxTestCard(t)
	if hakuxAutoMarked(p) {
		t.Fatal("a new card reads as having had an Xbox launcher")
	}
	now := time.Now()
	hakuxAutoNoteFailure(p, os.ErrInvalid)
	if hakuxAutoMarked(p) || !hakuxAutoHeld(p, now) || hakuxAutoHeld(p, now.Add(25*time.Hour)) {
		t.Fatal("a failed first install must hold the pass for a day, not end it")
	}
	hakuxAutoRemember(p, "hakuX v0.1.3 installed")
	hakuxAutoRemember(p, "Xbox launcher folder found")
	if !hakuxAutoMarked(p) {
		t.Fatal("the record was not written")
	}
	got := read(p.State + "/" + hakuxAutoMarkerName)
	if !strings.Contains(got, "v0.1.3 installed") || strings.Contains(got, "folder found") {
		t.Fatalf("record = %q, want the first sighting kept", got)
	}
}

func TestHakuxConfigFirmware(t *testing.T) {
	toml := "[general]\nshow_welcome = false\n\n[sys.files]\nbootrom_path = 'bios/mcpx_1.0.bin'\n" +
		"flashrom_path = \"/mnt/SDCARD/Bios/XBOX/Complex_4627.bin\"\nhdd_path = ''\n"
	got := hakuxConfigFirmware("xemu.toml", toml)
	want := map[string]string{"bootrom": "bios/mcpx_1.0.bin", "flashrom": "/mnt/SDCARD/Bios/XBOX/Complex_4627.bin"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("toml = %v, want %v", got, want)
	}
	ini := "[System]\nhdd = 1\nbios = Bios/XBOX/Complex_4627.bin\n; mcpx = commented.bin\n"
	got = hakuxConfigFirmware("hakux.ini", ini)
	if !reflect.DeepEqual(got, map[string]string{"flashrom": "Bios/XBOX/Complex_4627.bin"}) {
		t.Fatalf("ini = %v, want only the flash ROM (a switch and a comment are not files)", got)
	}
}

// The hand-off script (hakux_handoff.go) runs as root with names from the
// card: every one is a single quoted word, and the status it leaves is read
// back the way the next start judges the game.
func TestHakuxHandoffScriptAndStatus(t *testing.T) {
	script := hakuxHandoffScript(hakuxHandoffSpec{
		PID:     42,
		Dir:     "/mnt/SDCARD/Emus/XBOX",
		Command: []string{"sh", "/mnt/SDCARD/Emus/XBOX/launch.sh", "/mnt/SDCARD/Emus/XBOX/../../Roms/XBOX/Halo 'CE' $(x).iso"},
		Status:  "/tmp/s",
		Title:   "Halo\nrc=9",
		Boost:   true,
		// An OldBits game's hand-off (oldbits_handoff.go): the servers' restore
		// script is run by path, so it is one quoted word too.
		FreeCaches: true,
		Restore:    "/tmp/x 'y' $(z).sh",
	})
	for _, want := range []string{
		"JUKAHUB_PID=42\n",
		"LOG='/dev/null'\n",
		"BOOST=1\n",
		"TITLE='Halo rc=9'\n",
		"LOG_KEEP=0\nFREE_CACHES=1\nKERNEL_TUNE=0\n",
		`RESTORE='/tmp/x '\''y'\'' $(z).sh'` + "\n",
		`set -- 'sh' '/mnt/SDCARD/Emus/XBOX/launch.sh' '/mnt/SDCARD/Emus/XBOX/../../Roms/XBOX/Halo '\''CE'\'' $(x).iso'` + "\n",
	} {
		if !strings.Contains(script, want) {
			t.Errorf("script lacks %q", want)
		}
	}
	run := hakuxHandoffParseStatus([]byte("version=1\nstep=waiting\nstarted=100.5\nended=160.25\nrc=0\nstep=Halo ended\nnoise\n"))
	if run.ran() != 59750*time.Millisecond || run.RC != 0 || !run.HasRC || run.lastStep() != "Halo ended" || len(run.Steps) != 2 {
		t.Fatalf("status = %+v (ran %s)", run, run.ran())
	}
	// What the script saw of the screen is kept whole, its own "=" included.
	seen := hakuxHandoffParseStatus([]byte("started=1\ndisplay=8 s in, held by hakux(321); layers: screen 0: de_rate=297000000\n"))
	if seen.Display != "8 s in, held by hakux(321); layers: screen 0: de_rate=297000000" {
		t.Errorf("the script's note about the screen reads %q", seen.Display)
	}
	for _, c := range []struct {
		status string
		failed bool
		why    string
	}{
		{"step=JukaHub did not close", true, "never started"},
		{"started=10\nended=12\nrc=0", true, "over within gameDiagBriefRun"},
		{"started=10\nended=15\nrc=1", true, "an error within gameDiagQuickExit"},
		{"started=10\nended=15\nrc=0", false, "a quit"},
		{"started=10\nended=40\nrc=1", false, "played"},
		{"started=10\nended=11\nrc=143", false, "the power key"},
		{"started=10", false, "its end not recorded"},
	} {
		if got := hakuxHandoffFailed(hakuxHandoffParseStatus([]byte(c.status))); got != c.failed {
			t.Errorf("%s: failed(%q) = %v, want %v", c.why, c.status, got, c.failed)
		}
	}
}
