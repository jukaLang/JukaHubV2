package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func writeStorageTestFile(t *testing.T, path string, size int) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestStorageKindTotalsCountsEachRootOnce(t *testing.T) {
	dir := t.TempDir()
	games := filepath.Join(dir, "Roms")
	writeStorageTestFile(t, filepath.Join(games, "gba", "one.gba"), 300)
	writeStorageTestFile(t, filepath.Join(games, "nes", "two.nes"), 200)
	media := filepath.Join(dir, "Music")
	writeStorageTestFile(t, filepath.Join(media, "track.mp3"), 700)

	uses := storageKindTotals([]storageKindRoot{
		{Kind: storageKindGames, Path: games},
		{Kind: storageKindGames, Path: filepath.Join(dir, "Videos")}, // missing
		{Kind: storageKindGames, Path: games},                        // named twice
		{Kind: storageKindMedia, Path: media},
		{Kind: storageKindTrash, Path: filepath.Join(dir, ".trash")}, // missing
	})
	if len(uses) != len(storageKindDefs) {
		t.Fatalf("every kind should be a row, got %d", len(uses))
	}
	byID := make(map[string]storageKindUse, len(uses))
	for _, use := range uses {
		byID[use.ID] = use
	}
	if got := byID[storageKindGames].Bytes; got != 500 {
		t.Errorf("games counted %d bytes, want 500 (a repeated root counted once)", got)
	}
	if got := byID[storageKindMedia].Bytes; got != 700 {
		t.Errorf("media counted %d bytes, want 700", got)
	}
	if got := byID[storageKindTrash].Bytes; got != 0 {
		t.Errorf("a missing folder should count nothing, got %d", got)
	}
	if !byID[storageKindCaches].Cleanable || !byID[storageKindOldVersions].Cleanable || !byID[storageKindTrash].Cleanable {
		t.Error("the app-owned kinds should be cleanable")
	}
	if byID[storageKindGames].Cleanable || byID[storageKindSaves].Cleanable || byID[storageKindBackups].Cleanable {
		t.Error("the player's files should not be cleanable")
	}
	if uses[0].ID != storageKindGames || uses[len(uses)-1].ID != storageKindTrash {
		t.Errorf("the rows are not in the backlog's order: %+v", uses)
	}
}

func TestStorageDirUsageStopsAtTheLimit(t *testing.T) {
	dir := t.TempDir()
	for i := 0; i < 6; i++ {
		writeStorageTestFile(t, filepath.Join(dir, "f"+strconv.Itoa(i)+".bin"), 10)
	}
	bytes, files, capped := storageDirUsage(dir, 3)
	if !capped || files != 3 || bytes != 30 {
		t.Fatalf("the bound did not end the walk: %d bytes, %d files, capped %v", bytes, files, capped)
	}
	bytes, files, capped = storageDirUsage(dir, 0)
	if capped || files != 6 || bytes != 60 {
		t.Fatalf("without a bound every file counts: %d bytes, %d files, capped %v", bytes, files, capped)
	}
	if bytes, files, _ := storageDirUsage(filepath.Join(dir, "absent"), 0); bytes != 0 || files != 0 {
		t.Fatalf("a missing folder counted %d bytes in %d files", bytes, files)
	}
}

func TestStorageCleanRunEmptiesOnlyItsOwnFolders(t *testing.T) {
	dir := t.TempDir()
	trash := filepath.Join(dir, ".trash")
	writeStorageTestFile(t, filepath.Join(trash, "a.bin"), 100)
	writeStorageTestFile(t, filepath.Join(trash, "sub", "b.bin"), 50)
	cache := filepath.Join(dir, "music-cache")
	writeStorageTestFile(t, filepath.Join(cache, "song.mp3"), 400)
	games := filepath.Join(dir, "Roms")
	writeStorageTestFile(t, filepath.Join(games, "keep.gba"), 999)
	versions := filepath.Join(dir, "versions")
	writeStorageTestFile(t, filepath.Join(versions, "old", "build"), 10)
	writeStorageTestFile(t, filepath.Join(versions, "new", "build"), 20)
	older := time.Now().Add(-2 * time.Hour)
	if err := os.Chtimes(filepath.Join(versions, "old"), older, older); err != nil {
		t.Fatal(err)
	}

	res := storageCleanRun(storageCleanPlan{
		Empty:        []string{trash, cache, games},
		VersionsDir:  versions,
		KeepVersions: 1,
	})
	if res.Bytes != 100+50+400+10 {
		t.Fatalf("counted %d bytes freed, want 560", res.Bytes)
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != games {
		t.Fatalf("the game folder should have been refused, skipped %v", res.Skipped)
	}
	for _, keep := range []string{trash, cache} {
		entries, err := os.ReadDir(keep)
		if err != nil || len(entries) != 0 {
			t.Errorf("%s should be empty but stay a folder: %v, %v", keep, entries, err)
		}
	}
	if _, err := os.Stat(filepath.Join(games, "keep.gba")); err != nil {
		t.Error("a game was removed by the clean-up")
	}
	if _, err := os.Stat(filepath.Join(versions, "old")); !os.IsNotExist(err) {
		t.Error("the older kept version should have gone")
	}
	if _, err := os.Stat(filepath.Join(versions, "new", "build")); err != nil {
		t.Error("the newest kept version should have stayed")
	}
}

func TestStorageCleanPathSafe(t *testing.T) {
	for _, path := range []string{
		"/mnt/SDCARD/.trash",
		"/data/music-cache",
		"/data/subtitles",
		"/data/update-cache",
		"/data/versions",
	} {
		if !storageCleanPathSafe(path) {
			t.Errorf("%s is one of the app's own folders but was refused", path)
		}
	}
	for _, path := range []string{
		"",
		".",
		"/",
		"/mnt/SDCARD/Roms",
		"/mnt/SDCARD/Saves",
		"/mnt/SDCARD/Music",
	} {
		if storageCleanPathSafe(path) {
			t.Errorf("%s is not a cleanable folder but was allowed", path)
		}
	}
}

func TestStorageFullWarningAtNinetyPercent(t *testing.T) {
	cases := []struct {
		total, free uint64
		percent     int
		warn        bool
	}{
		{1000, 200, 80, false},
		{1000, 110, 89, false},
		{1000, 100, 90, true},
		{1000, 0, 100, true},
		{1000, 5000, 0, false},
		{0, 0, 0, false},
	}
	for _, tc := range cases {
		if got := storagePercentUsed(tc.total, tc.free); got != tc.percent {
			t.Errorf("%d/%d used read %d%%, want %d%%", tc.total, tc.free, got, tc.percent)
		}
		warn := storageFullWarning(tc.total, tc.free) != ""
		if warn != tc.warn {
			t.Errorf("%d/%d: warning %v, want %v", tc.total, tc.free, warn, tc.warn)
		}
	}
	if storageDiskWarning([]sysToolDiskRow{{vol: sysToolVolume{Name: "SD card", Total: 1000, Free: 100}}}) == "" {
		t.Error("a full primary volume should produce a warning line")
	}
}

func TestFATDirtyFlag(t *testing.T) {
	cases := []struct {
		entry        uint32
		dirty, known bool
	}{
		{0x08000000, true, true},  // dirty bit
		{0x04000000, false, true}, // clean-shutdown bit only
		{0x0C000000, true, true},  // both: still dirty
		{0x0FFFFFFF, true, true},  // a mounted volume's FAT[1]
		{0, false, false},         // neither bit: unknown
	}
	for _, tc := range cases {
		dirty, known := fatDirtyFromEntry(tc.entry)
		if dirty != tc.dirty || known != tc.known {
			t.Errorf("entry %#x read dirty=%v known=%v, want %v/%v", tc.entry, dirty, known, tc.dirty, tc.known)
		}
	}
	fat := make([]byte, 8)
	binary.LittleEndian.PutUint32(fat[0:4], 0x0FFFFFF8)
	binary.LittleEndian.PutUint32(fat[4:8], 0x04000000)
	if dirty, known := fatDirtyFromFAT(fat); !known || dirty {
		t.Errorf("a cleanly unmounted FAT read dirty=%v known=%v", dirty, known)
	}
	if dirty, known := fatDirtyFromFAT(fat[:4]); known || dirty {
		t.Error("half a FAT should be unknown")
	}

	boot := make([]byte, 512)
	binary.LittleEndian.PutUint16(boot[11:13], 512)
	binary.LittleEndian.PutUint16(boot[14:16], 32)
	bps, reserved, ok := fatGeometry(boot)
	if !ok || bps != 512 || reserved != 32 {
		t.Fatalf("a valid FAT boot sector read %d/%d ok=%v", bps, reserved, ok)
	}
	binary.LittleEndian.PutUint16(boot[11:13], 1000) // not a power of two
	if _, _, ok := fatGeometry(boot); ok {
		t.Error("an impossible sector size was accepted")
	}

	mounts := parseMounts("/dev/mmcblk0p1 /mnt/SDCARD vfat rw,relatime 0 0\n" +
		"/dev/mmcblk0p2 /mnt/SDCARD/Emus ext4 rw 0 0\n")
	if len(mounts) != 2 || mounts[0].Device != "/dev/mmcblk0p1" || mounts[0].Type != "vfat" {
		t.Fatalf("the mount table was not read: %+v", mounts)
	}
	if m, ok := storageMountFor(mounts, "/mnt/SDCARD/Roms/game.gba"); !ok || m.Device != "/dev/mmcblk0p1" {
		t.Fatalf("the card's mount was not found: %+v %v", m, ok)
	}
	if m, ok := storageMountFor(mounts, "/mnt/SDCARD/Emus/GBA/game.gba"); !ok || m.Type != "ext4" {
		t.Fatalf("a nested mount should win: %+v %v", m, ok)
	}
}
