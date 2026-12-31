package main

import (
	"strings"
	"testing"
)

// JH-6JMP8K: Stardew Valley printed nothing, while writes across the exFAT
// game card failed with EROFS. The mount itself supplies a concrete finding.
func TestGameDiagPortReadOnlyCardFinding(t *testing.T) {
	mounts := cardCheckParseMounts("/dev/root / ext4 ro 0 0\n" +
		"/dev/mmcblk1p1 /mnt/SDCARD exfat ro,relatime,errors=remount-ro 0 0\n")
	script := "/mnt/SDCARD/Data/ports/StardewValley.sh"
	dir := "/mnt/SDCARD/Data/ports/stardewvalley"
	issue := gameDiagPortReadOnlyIssueFromMounts(script, dir, mounts)
	if issue == nil || issue.Level != int(gameDiagSure) || issue.Title != "The port's storage is read-only" || issue.Where != "/mnt/SDCARD" {
		t.Fatalf("read-only card finding = %+v", issue)
	}
	if !strings.Contains(issue.Detail, "repair its file system") || !strings.Contains(issue.Detail, "Card check") ||
		!strings.Contains(issue.Detail, "read-write") {
		t.Fatalf("finding has no card repair and retry guidance: %q", issue.Detail)
	}
	report := gameDiagReport{Issues: []launchIssue{*issue}}
	gameDiagPortAddOutput(&report, nil, nil, script, dir)
	if len(report.Issues) == 0 || report.Issues[0].Title != issue.Title {
		t.Fatalf("the silent port's report lost the storage finding: %+v", report.Issues)
	}
}

func TestGameDiagPortReadOnlyCheckUsesGameMount(t *testing.T) {
	script := "/mnt/SDCARD/Data/ports/StardewValley.sh"
	dir := "/mnt/SDCARD/Data/ports/stardewvalley"
	readWrite := cardCheckParseMounts("/dev/root / ext4 ro 0 0\n" +
		"/dev/mmcblk1p1 /mnt/SDCARD exfat rw,relatime 0 0\n" +
		"/dev/sda1 /mnt/SDCARD-other exfat ro 0 0\n")
	if issue := gameDiagPortReadOnlyIssueFromMounts(script, dir, readWrite); issue != nil {
		t.Fatalf("a writable game card was called read-only: %+v", issue)
	}
	if issue := gameDiagPortReadOnlyIssueFromMounts("/opt/ports/StardewValley.sh", "", readWrite); issue != nil {
		t.Fatalf("the read-only system root was called game storage: %+v", issue)
	}

	nested := cardCheckParseMounts("/dev/mmcblk1p1 /mnt/SDCARD exfat rw 0 0\n" +
		"/dev/sda1 /mnt/SDCARD/Data/ports/stardewvalley exfat ro 0 0\n")
	if issue := gameDiagPortReadOnlyIssueFromMounts(script, dir, nested); issue == nil || issue.Where != dir {
		t.Fatalf("read-only game data mount was missed: %+v", issue)
	}
}
