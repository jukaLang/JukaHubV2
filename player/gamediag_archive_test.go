package main

// gamediag_archive_test.go — a game RetroArch could not unpack from its zip.
//
// RetroArch's log for a core that wants the game uncompressed, on a zip it
// cannot extract, is one line: "[ERROR] [Content]: 無法從壓縮檔中提取檔案:"
// and then the archive and the member as one quoted path, with a member name
// that is not UTF-8. JukaHub read that as the core's build failing, put the
// new bsnes back and told the player so (JH-2NGU95), though the core never saw
// a game.

import (
	"path/filepath"
	"strings"
	"testing"
)

const gameDiagArchiveTestLog = `[INFO] [Environ]: GET_VFS_INTERFACE. Core requested version >= V3, providing V3.
[INFO] [Content]: Core requires uncompressed content - extracting archive to temporary directory.
[ERROR] [Content]: 無法從壓縮檔中提取檔案: "/mnt/SDCARD/Roms/SFC/[日]魔法騎士雷亞斯.zip#J ħ` + "\xff\xfd" + `ʿ����˹.sfc".
[INFO] [Core]: Content ran for a total of: 00 hours, 00 minutes, 00 seconds.`

func TestGameDiagArchiveUnpackFailure(t *testing.T) {
	lines := strings.Split(gameDiagArchiveTestLog, "\n")
	archive := "/mnt/SDCARD/Roms/SFC/[日]魔法騎士雷亞斯.zip"
	issues, _, _ := gameDiagLogFindings(lines, archive, "/mnt/SDCARD/RetroArch/.retroarch/system")
	var found *launchIssue
	for i := range issues {
		if strings.Contains(issues[i].Title, "unpacked") {
			found = &issues[i]
		}
	}
	if found == nil {
		t.Fatalf("issues = %+v, want the unpack finding", issues)
	}
	if found.Level != int(gameDiagSure) {
		t.Errorf("level = %v, want certain", found.Level)
	}
	if len(found.Files) != 1 || found.Files[0] != "[日]魔法騎士雷亞斯.zip" {
		t.Errorf("files = %v, want the archive", found.Files)
	}
	if found.Where != filepath.Dir(archive) {
		t.Errorf("where = %q, want the archive's folder", found.Where)
	}
	if !strings.Contains(found.Detail, "not UTF-8") {
		t.Errorf("detail = %q, want the member's encoding named", found.Detail)
	}
	if !strings.Contains(found.Detail, "core build is not at fault") {
		t.Errorf("detail = %q, want the core cleared", found.Detail)
	}

	// The finding is not the core's: a core build on probation stays.
	outcome, _ := gameDiagCoreOutcome(gameDiagReport{Issues: issues}, false, 1, 0)
	if outcome != coreRunUnclear {
		t.Fatalf("outcome = %v, want the launch left unclear so the core is not rolled back", outcome)
	}
}
