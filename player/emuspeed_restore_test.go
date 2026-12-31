package main

// emuspeed_restore_test.go — the restore path for what the Saturn and 3DO
// levels write (2026-12-01).
//
// There is no retry of its own for these levels: emuSpeedPrepare hands the
// values to raScopeApply, which records every edit (key, whether the file had
// it, the value it had, the value written) in the journal before writing a
// byte — racfgscope.go, raScopePlanFormat and raScopeApplyFormat — and
// raScopeRestoreLocked puts each record back, for any key, when RetroArch
// exits, when the failsafe fires, and at the next start. So a key added to a
// table (opera_cel_speed) and a key whose recorded default changed
// (yabasanshiro_frameskip) are restored without touching the restore code.
// These tests pin that down: a level's real values are applied to a real file
// through the same call the launch makes, and the journal's restore must bring
// the file back byte for byte.

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestSpeedLevelWritesComeBackAfterTheLaunch: apply what the level writes, then
// run the restore the crash/exit path runs, and the player's file returns.
func TestSpeedLevelWritesComeBackAfterTheLaunch(t *testing.T) {
	for _, tc := range []struct {
		name  string
		core  string
		level string
		pre   string
		want  string
	}{
		{
			// The file holds the key with an empty value — RetroArch treats that
			// as unset, so the level is allowed to write the core's default in.
			name:  "saturn frameskip",
			core:  "yabasanshiro",
			level: emuSpeedFastest,
			pre:   "yabasanshiro_frameskip = \"\"\n",
			want:  `yabasanshiro_frameskip = "enabled"`,
		},
		{
			name:  "3do dsp thread at fast",
			core:  "opera",
			level: emuSpeedFast,
			pre:   "opera_dsp_threaded = \"disabled\"\nopera_cel_speed = \"1x\"\n",
			want:  `opera_dsp_threaded = "enabled"`,
		},
		{
			name:  "3do cel speed at fastest",
			core:  "opera",
			level: emuSpeedFastest,
			pre:   "opera_dsp_threaded = \"disabled\"\nopera_cel_speed = \"1x\"\n",
			want:  `opera_cel_speed = "unlimited"`,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := raScopeTestSetup(t)
			path := filepath.Join(dir, "cores", "opt")
			raScopeWrite(t, path, tc.pre)

			values, _ := emuSpeedValues(tc.pre, emuSpeedTableFor(tc.core, tc.level))
			if len(values) == 0 {
				t.Fatalf("%s at %s writes nothing for %q", tc.core, tc.level, tc.pre)
			}
			changed, err := raScopeApply(path, values)
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			if !changed {
				t.Fatalf("apply reported no change for %v", values)
			}
			applied := raScopeRead(t, path)
			if !strings.Contains(applied, tc.want) {
				t.Fatalf("the file after apply has no %s:\n%s", tc.want, applied)
			}
			if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err != nil {
				t.Fatalf("no journal to restore from: %v", err)
			}

			if n := raScopeRestoreNow(t); n == 0 {
				t.Fatalf("the restore restored nothing")
			}
			if got := raScopeRead(t, path); got != tc.pre {
				t.Fatalf("after the restore the file is\n%q\nwant\n%q", got, tc.pre)
			}
			if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err == nil {
				t.Errorf("the journal was not cleared after the restore")
			}
		})
	}
}

// TestSaturnAtItsOwnDefaultIsLeftEntirelyAlone: the core's default is
// "enabled", and a player's "disabled" is theirs — neither is written, so there
// is nothing for the restore to put back.
func TestSaturnAtItsOwnDefaultIsLeftEntirelyAlone(t *testing.T) {
	for _, pre := range []string{
		"yabasanshiro_frameskip = \"enabled\"\n",
		"yabasanshiro_frameskip = \"disabled\"\n",
	} {
		t.Run(strings.TrimSpace(pre), func(t *testing.T) {
			dir := raScopeTestSetup(t)
			path := filepath.Join(dir, "cores", "opt")
			raScopeWrite(t, path, pre)
			values, _ := emuSpeedValues(pre, emuSpeedTableFor("yabasanshiro", emuSpeedFastest))
			if len(values) != 0 {
				t.Fatalf("the level wants to write %v over %q", values, pre)
			}
			if changed, err := raScopeApply(path, values); err != nil || changed {
				t.Fatalf("apply changed=%t err=%v with nothing to write", changed, err)
			}
			if got := raScopeRead(t, path); got != pre {
				t.Fatalf("the file changed to %q", got)
			}
			if _, err := os.Stat(filepath.Join(dir, raScopeJournalName)); err == nil {
				t.Errorf("a journal was written for a launch that changed nothing")
			}
		})
	}
}
