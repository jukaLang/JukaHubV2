package main

import (
	"archive/zip"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func withFastBootFiles(t *testing.T) func(phase, bootID, uptime string) {
	t.Helper()
	dir := t.TempDir()
	oldP, oldB, oldU := fastBootPhaseFile, fastBootBootIDFile, fastBootUptimeFile
	oldC, oldR := fastBootCmdline, fastBootRemovedFlag
	t.Cleanup(func() { fastBootCmdline, fastBootRemovedFlag = oldC, oldR })
	t.Cleanup(func() { fastBootPhaseFile, fastBootBootIDFile, fastBootUptimeFile = oldP, oldB, oldU })
	fastBootPhaseFile = filepath.Join(dir, "phase")
	fastBootBootIDFile = filepath.Join(dir, "boot_id")
	fastBootUptimeFile = filepath.Join(dir, "uptime")
	fastBootCmdline = filepath.Join(dir, "cmdline")
	fastBootRemovedFlag = filepath.Join(dir, "removed")
	return func(phase, bootID, uptime string) {
		for path, body := range map[string]string{fastBootPhaseFile: phase, fastBootBootIDFile: bootID, fastBootUptimeFile: uptime} {
			if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestFastBootStatusReadsSpeederState(t *testing.T) {
	set := withFastBootFiles(t)
	for _, c := range []struct {
		phase, bootID string
		want          fastBootStatus
	}{
		{"", "b", fastBootOff},
		{"phase=trial\nboot=a\n", "a", fastBootRestart},
		{"phase=trial\nboot=a\n", "b", fastBootTrial},
		{"phase=kept\n", "b", fastBootOn},
		{"phase=undo\n", "b", fastBootBroken},
	} {
		set(c.phase, c.bootID, "30.5 1")
		if got := fastBootCurrent(); got != c.want {
			t.Errorf("phase %q boot %q: got %d, want %d", c.phase, c.bootID, got, c.want)
		}
	}
	if left := fastBootTrialLeft(); left != 90 {
		t.Errorf("trial seconds left = %d, want 90", left)
	}
}

func TestFastBootKitRefusesUnpinnedFiles(t *testing.T) {
	dir := t.TempDir()
	archive := filepath.Join(dir, "a.zip")
	f, err := os.Create(archive)
	if err != nil {
		t.Fatal(err)
	}
	z := zip.NewWriter(f)
	for _, name := range []string{"speeder.sh", "../escape", "extra.sh"} {
		w, _ := z.Create(fastBootKitPrefix + name)
		_, _ = w.Write([]byte("tampered"))
	}
	if err := z.Close(); err != nil {
		t.Fatal(err)
	}
	f.Close()
	kit := filepath.Join(dir, "kit")
	if err := fastBootUnpack(archive, kit); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{filepath.Join(dir, "escape"), filepath.Join(kit, "extra.sh")} {
		if _, err := os.Stat(name); err == nil {
			t.Errorf("%s should not have been written", name)
		}
	}
	if _, err := fastBootReadKit(kit); err == nil {
		t.Error("a tampered kit was accepted")
	}
}

func TestFastBootBackupNeverReplacesACopy(t *testing.T) {
	dir := t.TempDir()
	oldD, oldP := fastBootDisk, fastBootP8
	t.Cleanup(func() { fastBootDisk, fastBootP8 = oldD, oldP })
	fastBootDisk, fastBootP8 = filepath.Join(dir, "disk"), filepath.Join(dir, "p8")
	if err := os.WriteFile(fastBootDisk, make([]byte, (32800+4096)*512), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, fill := range []string{"a", "b", "a"} {
		if err := os.WriteFile(fastBootP8, []byte(strings.Repeat(fill, 4096*512)), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := fastBootBackup(dir, "stock"); err != nil {
			t.Fatal(err)
		}
	}
	copies, err := filepath.Glob(filepath.Join(dir, "backup", "stock-*", "recovery-p8.bin"))
	if err != nil || len(copies) != 2 {
		t.Fatalf("copies = %v (%v), want one per content", copies, err)
	}
}

// speeder.sh's own remove resets anything that is not stock, and its keep does
// not ask which way the handheld started.
func TestFastBootGuardsRemoveAndKeep(t *testing.T) {
	set := withFastBootFiles(t)
	set("", "b", "30 1")
	oldRun, oldStage, oldSup, oldData := fastBootRunFn, fastBootStageFn, fastBootSupportedFn, fastBootDataDirFn
	t.Cleanup(func() {
		fastBootRunFn, fastBootStageFn, fastBootSupportedFn, fastBootDataDirFn = oldRun, oldStage, oldSup, oldData
	})
	fastBootStageFn = func(context.Context) error { return nil }
	fastBootSupportedFn = func() bool { return true }
	dir := t.TempDir()
	fastBootDataDirFn = func() (string, error) { return dir, nil }
	var ran []string
	answer := ""
	fastBootRunFn = func(args ...string) (string, error) {
		ran = append(ran, args[0])
		return answer, nil
	}
	for _, state := range []string{"stock", "partial", "unknown pkg"} {
		answer, ran = state, nil
		if err := fastBootRemove(context.Background()); err == nil || len(ran) != 1 {
			t.Errorf("state %q with no record: err %v, ran %v", state, err, ran)
		}
	}
	answer, ran = "fast", nil
	if err := fastBootRemove(context.Background()); err != nil || len(ran) != 2 {
		t.Errorf("a recognised install was not removed: %v, ran %v", err, ran)
	}
	ran = nil
	if err := fastBootKeep(context.Background()); err == nil || len(ran) != 0 {
		t.Errorf("kept from a normal start: err %v, ran %v", err, ran)
	}
	if err := os.WriteFile(fastBootCmdline, []byte("root=/dev/mmcblk0p8 ro"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := fastBootCurrent(); got != fastBootOff {
		t.Errorf("after a removal, before the restart: %d, want off", got)
	}
	if err := os.Remove(fastBootRemovedFlag); err != nil {
		t.Fatal(err)
	}
	if got := fastBootCurrent(); got != fastBootOn {
		t.Errorf("a fast start with no record: %d, want on", got)
	}
}

func TestBootEnvLeavesFastBootAlone(t *testing.T) {
	if !bootEnvFastBootManaged([]bootEnvEntry{{Name: "bo_baseos", Value: "setenv bootargs x"}}) {
		t.Error("fast boot's settings were not recognised")
	}
	if bootEnvFastBootManaged([]bootEnvEntry{{Name: "loglevel", Value: "8"}}) {
		t.Error("stock settings were taken for fast boot's")
	}
	if bootEnvSlowArg("slub_debug=-") || !bootEnvSlowArg("slub_debug=FZ") {
		t.Error("slub_debug=- switches debugging off and must be kept")
	}
}

// The order matters: nothing is installed unless the firmware is recognised
// and the boot areas are on the card.
func TestFastBootInstallStopsOnUnknownFirmware(t *testing.T) {
	set := withFastBootFiles(t)
	set("", "b", "30 1")
	oldRun, oldStage := fastBootRunFn, fastBootStageFn
	t.Cleanup(func() { fastBootRunFn, fastBootStageFn = oldRun, oldStage })
	fastBootStageFn = func(context.Context) error { return nil }
	var ran []string
	fastBootRunFn = func(args ...string) (string, error) {
		ran = append(ran, args[0])
		return "unknown boot package", nil
	}
	oldPre, oldData := fastBootPreflightFn, fastBootDataDirFn
	t.Cleanup(func() { fastBootPreflightFn, fastBootDataDirFn = oldPre, oldData })
	fastBootPreflightFn = func() error { return nil }
	dir := t.TempDir()
	fastBootDataDirFn = func() (string, error) { return dir, nil }
	if err := fastBootInstall(context.Background()); err == nil {
		t.Fatal("installed on unknown firmware")
	}
	if len(ran) != 1 || ran[0] != "state" {
		t.Fatalf("ran %v, want only state", ran)
	}
}

func TestFastBootHoldsPowerWhileWriting(t *testing.T) {
	old := fastBootWritingFile
	t.Cleanup(func() { fastBootWritingFile = old })
	fastBootWritingFile = filepath.Join(t.TempDir(), "writing")
	if fastBootBusyWriting() {
		t.Fatal("busy with nothing writing")
	}
	done := fastBootMarkWriting()
	if !fastBootBusyWriting() {
		t.Error("not busy during a write")
	}
	done()
	if fastBootBusyWriting() {
		t.Error("still busy after the write")
	}
}

func TestFastBootTrialCardStartsOnNotNow(t *testing.T) {
	set := withFastBootFiles(t)
	set("phase=trial\nboot=old\n", "new", "30.0 1.0")
	oldSupported, oldCmdline := fastBootSupportedFn, fastBootCmdline
	t.Cleanup(func() { fastBootSupportedFn, fastBootCmdline = oldSupported, oldCmdline; recoveryCardClose() })
	fastBootSupportedFn = func() bool { return true }
	fastBootCmdline = filepath.Join(t.TempDir(), "cmdline")

	// A trial that took the normal path cannot be kept, so no card.
	recoveryCardClose()
	if err := os.WriteFile(fastBootCmdline, []byte("root=/dev/mmcblk0p5\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fastBootTrialCardOpen()
	if recoveryCard.open {
		t.Fatal("card opened after a normal-path start")
	}

	if err := os.WriteFile(fastBootCmdline, []byte("root=/dev/mmcblk0p8\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	fastBootTrialCardOpen()
	if !recoveryCard.open {
		t.Fatal("no card during a trial")
	}
	if got := recoveryCard.options[recoveryCard.focus].title; got != "Not now" {
		t.Errorf("card starts on %q", got)
	}

	// Too late to keep: no card.
	recoveryCardClose()
	set("phase=trial\nboot=old\n", "new", "130.0 1.0")
	fastBootTrialCardOpen()
	if recoveryCard.open {
		t.Error("card opened after the trial's time was up")
	}
}

// speeder.sh's watcher undoes a trial on its own: power actions wait on its
// lock as they do on JukaHub's own writes.
func TestFastBootHoldsPowerWhileSpeederLocks(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("flock")
	}
	dir := t.TempDir()
	oldLock, oldWriting := fastBootLockFile, fastBootWritingFile
	t.Cleanup(func() { fastBootLockFile, fastBootWritingFile = oldLock, oldWriting })
	fastBootLockFile, fastBootWritingFile = filepath.Join(dir, "lock"), filepath.Join(dir, "writing")
	if fastBootBusyWriting() {
		t.Fatal("busy with no lock file")
	}
	cmd := exec.Command("flock", fastBootLockFile, "sh", "-c", "echo held; exec sleep 5")
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Skipf("no flock tool: %v", err)
	}
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })
	if _, err := out.Read(make([]byte, 8)); err != nil {
		t.Fatal(err)
	}
	if !fastBootBusyWriting() {
		t.Error("not busy while speeder's lock is held")
	}
}
