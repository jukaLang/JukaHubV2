package main

// fastboot.go — Fast boot for the Brick, Hammer and Brick Pro.
//
// Settings → General → Fast boot installs pvaibhav's Startup Speeder Upper
// (MIT, https://github.com/pvaibhav/nextui-startup-speeder-upper-pak): a
// patched first-stage loader and U-Boot plus a small boot system in the unused
// recovery partition, about 2.5 s from power-on to the frontend instead of 15.
//
// JukaHub does not reimplement any of the writing. It downloads one pinned
// release, checks every file against the hashes below and runs its speeder.sh,
// which checks the firmware by hash, leaves the backup boot areas alone and
// reverts a trial that nobody confirms. JukaHub adds the preconditions, a copy
// of the boot areas on the SD card, and takes turns with Silent boot
// (bootenv.go), which edits the same bootloader settings.
//
// The Smart Pro and Smart Pro S have no patched bootloader upstream, so there
// is nothing to install on them.

import (
	"archive/zip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const (
	fastBootVersion = "2.0.1"
	fastBootKitURL  = "https://github.com/pvaibhav/nextui-startup-speeder-upper-pak/releases/download/" +
		fastBootVersion + "/Startup.Speeder.Upper.pakz"
	fastBootKitSHA    = "fd6fa669ad824d063071d6c3c902a4c0054694d83783d67fc0960cc31a4ca26d"
	fastBootKitPrefix = "Tools/tg5040/Startup Speeder Upper.pak/"
	fastBootKitMax    = 8 << 20

	// The trial reverts itself this long after power-on (speeder.sh
	// WATCH_SECS).
	fastBootTrialSecs = 120
	fastBootMinCharge = 50
)

// fastBootKitFiles are the files taken from the release, and their hashes.
var fastBootKitFiles = map[string]string{
	"speeder.sh":                 "235832e019f5a79fd34f7de7c2c8138a9fea586642c0b6e418d661a6997f269d",
	"LICENSE":                    "fc0989712cbc1a011012960f7689feaf930558837525876f3ccc18994a2a6a22",
	"THIRD-PARTY.md":             "6575cdeb9d411c01cde0af27ff005b4950c2edc59e4b0c19096f602e6eb875b7",
	"bin/repack_pkg":             "f19e817f1acf7bcda543d220f5cb20e8346d3c649f84cd4e41594cf2eade8274",
	"bin/bootclock":              "a78fed537029ca79a9576528eb43da108ba8886964567d0837f9999f942c2228",
	"data/TG3040/pkg.meta":       "f9cf3cf86f85ab78f49ecf2b7d7aa4a8439acbfbef688bb0ec7098318155d3a3",
	"data/TG3040/prod_fast.bin":  "343b0377a3685a0f7b548df63bd40c8c862e7a0ce490c52e56e9aa6bb0a12b5e",
	"data/TG3040/p8.meta":        "1f231cd0d193c9deee42cb023cb88b98df22bf45b095823f2ab5791b57ff656c",
	"data/TG3040/p8-baseos.sqfs": "0b2efa06c01ea47cb4bbf48541fe376519097f5b7ac6652b9bcd4492816f1920",
	"data/TG4040/pkg.meta":       "afcdb440f662c74263789bb8feb5de9528370e18556f8fe9b7d9a50e406f7e28",
	"data/TG4040/prod_fast.bin":  "0441c1c36bfa8c1101ebb3fec0367471b5cd04f1dc67aa90be3e514eac1b88f6",
	"data/TG4040/p8.meta":        "0c1666aced9f6d697003c2235d6c2f1976cb7c9f96a7c60887c7e4821d8f2e7e",
	"data/TG4040/p8-baseos.sqfs": "7095acf672153315f581344869749ac3beca637820531186e355c67dc58c6ba4",
}

// Overridable for tests.
var (
	fastBootPhaseFile  = "/etc/startup-speeder-upper"
	fastBootBootIDFile = "/proc/sys/kernel/random/boot_id"
	fastBootUptimeFile = "/proc/uptime"
	fastBootCmdline    = "/proc/cmdline"
	// Per process, so an SSH command cannot empty the folder the app's own
	// installer is running from.
	fastBootStageDir = fmt.Sprintf("/tmp/jukahub-fastboot-%d", os.Getpid())
	// Set by a removal and cleared by the restart that empties /tmp: the
	// running boot still looks like a fast one.
	fastBootRemovedFlag = "/tmp/jukahub-fastboot-removed"
	fastBootDisk        = "/dev/mmcblk0"
	fastBootP8          = "/dev/mmcblk0p8"

	fastBootDataDirFn   = defaultFastBootDataDir
	fastBootSupportedFn = fastBootSupported
	fastBootRunFn       = fastBootRunScript
	fastBootStageFn     = fastBootStage
	fastBootPreflightFn = fastBootPreflight
)

func defaultFastBootDataDir() (string, error) {
	dir, err := P().DataDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "fastboot"), nil
}

// fastBootSupported is the Brick family on its own firmware. speeder.sh checks
// the model again, and the firmware's boot package by hash.
func fastBootSupported() bool {
	if !bootEnvPlatformSupported() || !IsTrimuiDevice() || jukaosNativeActive() {
		return false
	}
	switch DetectDevice() {
	case DeviceTrimuiBrick, DeviceTrimuiHammer, DeviceTrimuiBrickPro:
		return true
	}
	return false
}

func fastBootReadTrim(path string) string {
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// fastBootStatus is what speeder.sh recorded, read without running it.
type fastBootStatus int

const (
	fastBootOff     fastBootStatus = iota
	fastBootRestart                // installed, not restarted since
	fastBootTrial                  // running, waiting to be kept
	fastBootOn                     // kept
	fastBootBroken                 // an undo that has not finished
)

func fastBootCurrent() fastBootStatus {
	fields := map[string]string{}
	for _, line := range strings.Split(fastBootReadTrim(fastBootPhaseFile), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			fields[k] = v
		}
	}
	switch fields["phase"] {
	case "":
		// The record lives in the root overlay and the boot chain does
		// not: after a factory reset this boot is the only sign left.
		if _, err := os.Stat(fastBootRemovedFlag); err != nil && fastBootThisBoot() {
			return fastBootOn
		}
		return fastBootOff
	case "kept":
		return fastBootOn
	case "trial":
		if fields["boot"] == fastBootReadTrim(fastBootBootIDFile) {
			return fastBootRestart
		}
		return fastBootTrial
	}
	return fastBootBroken
}

// fastBootThisBoot reports whether this boot took the fast path.
func fastBootThisBoot() bool {
	return strings.Contains(fastBootReadTrim(fastBootCmdline), "root=/dev/mmcblk0p8")
}

// fastBootTrialLeft is the seconds before an unconfirmed trial reverts.
func fastBootTrialLeft() int {
	up, _, _ := strings.Cut(fastBootReadTrim(fastBootUptimeFile), ".")
	n, err := strconv.Atoi(up)
	if err != nil {
		return 0
	}
	return max(0, fastBootTrialSecs-n)
}

// ── The kit ──────────────────────────────────────────────────────────────

// fastBootReadKit returns the kit kept on the card, or an error when a file
// is missing or is not the pinned one.
func fastBootReadKit(dir string) (map[string][]byte, error) {
	out := make(map[string][]byte, len(fastBootKitFiles))
	for name, want := range fastBootKitFiles {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(b)
		if hex.EncodeToString(sum[:]) != want {
			return nil, fmt.Errorf("%s is damaged", name)
		}
		out[name] = b
	}
	return out, nil
}

// fastBootUnpack takes the pinned files out of the release archive.
func fastBootUnpack(archive, dir string) error {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer z.Close()
	for _, f := range z.File {
		name, ok := strings.CutPrefix(f.Name, fastBootKitPrefix)
		if !ok {
			continue
		}
		// Only names in the table are written, so no path can leave dir.
		if _, wanted := fastBootKitFiles[name]; !wanted {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return err
		}
		b, err := io.ReadAll(io.LimitReader(r, fastBootKitMax))
		r.Close()
		if err != nil {
			return err
		}
		dest := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(dest, b, 0o755); err != nil {
			return err
		}
	}
	return nil
}

// fastBootStage makes sure the kit is on the card (downloading it once) and
// copies it, checked, to RAM, where it can be run whatever the card's file
// system allows.
func fastBootStage(ctx context.Context) error {
	data, err := fastBootDataDirFn()
	if err != nil {
		return err
	}
	kit := filepath.Join(data, "kit")
	files, err := fastBootReadKit(kit)
	if err != nil {
		if err := os.MkdirAll(data, 0o755); err != nil {
			return err
		}
		archive := filepath.Join(data, "speeder.pakz")
		if err := downloadToFile(ctx, newPatchClient(), fastBootKitURL, archive, fastBootKitSHA, fastBootKitMax); err != nil {
			return fmt.Errorf("downloading the fast boot files (Wi-Fi is needed once): %w", err)
		}
		defer os.Remove(archive)
		if err := fastBootUnpack(archive, kit); err != nil {
			return err
		}
		if files, err = fastBootReadKit(kit); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(fastBootStageDir); err != nil {
		return err
	}
	for name, b := range files {
		dest := filepath.Join(fastBootStageDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(dest), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(dest, b, 0o700); err != nil {
			return err
		}
	}
	return nil
}

// fastBootWriting is true while speeder.sh may be writing boot areas;
// devPowerRequest holds restarts and power-off back meanwhile.
var fastBootWriting atomic.Bool

// fastBootWritingFile says the same to other processes: it holds the pid of an
// SSH `fast-boot on` while the app's power card is still on screen.
var fastBootWritingFile = "/tmp/jukahub-fastboot-writing"

// fastBootLockFile is speeder.sh's own lock, held by everything in it that
// writes: also its watcher's revert at the end of a trial, and a script that
// outlives the JukaHub that started it.
var fastBootLockFile = "/tmp/startup-speeder-upper.lock"

// fastBootMarkWriting holds power actions back until the returned func runs.
func fastBootMarkWriting() func() {
	fastBootWriting.Store(true)
	if err := os.WriteFile(fastBootWritingFile, []byte(strconv.Itoa(os.Getpid())), 0o600); err != nil {
		logWarn("fastboot", "could not mark the write: %v", err)
	}
	return func() {
		_ = os.Remove(fastBootWritingFile)
		fastBootWriting.Store(false)
	}
}

func fastBootBusyWriting() bool {
	if fastBootWriting.Load() || fastBootLockHeld(fastBootLockFile) {
		return true
	}
	// A marker left by a process that died does not count.
	pid, err := strconv.Atoi(fastBootReadTrim(fastBootWritingFile))
	if err != nil {
		return false
	}
	_, err = os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil
}

// fastBootRunScript runs the staged speeder.sh. It has no timeout: stopping it
// part way through a write is the one thing worse than waiting. It runs in its
// own session and answers into files, so neither stopping JukaHub nor a closed
// pipe stops it.
func fastBootRunScript(args ...string) (string, error) {
	out, err := os.CreateTemp(fastBootStageDir, "out-*")
	if err != nil {
		return "", err
	}
	defer out.Close()
	errOut, err := os.CreateTemp(fastBootStageDir, "err-*")
	if err != nil {
		return "", err
	}
	defer errOut.Close()
	cmd := hiddenCommandContext(context.Background(), "/bin/sh",
		append([]string{filepath.Join(fastBootStageDir, "speeder.sh")}, args...)...)
	cmd.Stdout, cmd.Stderr = out, errOut
	fastBootDetach(cmd)
	runErr := cmd.Run()
	// speeder.sh answers on stdout and explains failures on stderr.
	if runErr != nil {
		why, _ := os.ReadFile(errOut.Name())
		return "", fmt.Errorf("%w: %s", runErr, strings.TrimSpace(string(why)))
	}
	b, err := os.ReadFile(out.Name())
	return strings.TrimSpace(string(b)), err
}

// ── Backup ───────────────────────────────────────────────────────────────

// fastBootBackup copies the areas the install writes to the SD card, into a
// folder named for their contents: a card moved to another handheld, or a
// firmware update, gets its own copy and replaces none. speeder.sh undoes
// itself from the eMMC's own backup areas; this copy is for repairs by hand.
func fastBootBackup(dir, state string) error {
	areas := []struct {
		name, dev    string
		skip, sector int64
		data         []byte
	}{
		{name: "boot0-sector16.bin", dev: fastBootDisk, skip: 16, sector: 128},
		{name: "boot_package-sector32800.bin", dev: fastBootDisk, skip: 32800, sector: 4096},
		{name: "recovery-p8.bin", dev: fastBootP8, sector: 4096},
	}
	var sums strings.Builder
	for i := range areas {
		a := &areas[i]
		f, err := os.Open(a.dev)
		if err != nil {
			return err
		}
		a.data = make([]byte, a.sector*512)
		_, err = f.ReadAt(a.data, a.skip*512)
		f.Close()
		if err != nil {
			return fmt.Errorf("reading %s: %w", a.name, err)
		}
		fmt.Fprintf(&sums, "%x  %s\n", sha256.Sum256(a.data), a.name)
	}
	id := sha256.Sum256([]byte(sums.String()))
	// state says whether these are factory areas or a half-applied mix.
	backup := filepath.Join(dir, "backup", fmt.Sprintf("%s-%x", state, id[:6]))
	done := filepath.Join(backup, "SHA256SUMS")
	if _, err := os.Stat(done); err == nil {
		return nil
	}
	if err := os.MkdirAll(backup, 0o755); err != nil {
		return err
	}
	for _, a := range areas {
		if err := writeFileSynced(filepath.Join(backup, a.name), a.data, 0o644); err != nil {
			return err
		}
	}
	// Written last: its presence says the copy is complete.
	return writeFileSynced(done, []byte(sums.String()), 0o644)
}

// ── Taking turns with Silent boot ────────────────────────────────────────

const fastBootSilentMarker = "silent-boot-was-on"

// fastBootSilentOff puts the bootloader's own settings back before an install:
// speeder.sh only accepts them untouched.
func fastBootSilentOff(dir string) error {
	p := bootEnvSafeProbe()
	switch p.Status {
	case bootEnvStatusOn, bootEnvStatusOnNext, bootEnvStatusNoEffect:
	default:
		return nil
	}
	if bootEnvLoadState().Version != bootEnvStateVersion {
		return nil // quiet without JukaHub's doing; speeder.sh will judge it
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if err := writeFileSynced(filepath.Join(dir, fastBootSilentMarker), []byte("1\n"), 0o644); err != nil {
		return err
	}
	if _, err := bootEnvRunOp(bootEnvOpOff); err != nil {
		return fmt.Errorf("switching Silent boot off first: %w", err)
	}
	return nil
}

// fastBootSilentRestore lets Silent boot switch itself back on at the next
// start, once fast boot is gone.
func fastBootSilentRestore() {
	dir, err := fastBootDataDirFn()
	if err != nil || fastBootCurrent() != fastBootOff {
		return
	}
	marker := filepath.Join(dir, fastBootSilentMarker)
	if _, err := os.Stat(marker); err != nil {
		return
	}
	st := bootEnvLoadState()
	st.Choice = bootEnvChoiceOn
	if err := bootEnvSaveState(st); err != nil {
		logWarn("fastboot", "could not turn Silent boot back on: %v", err)
		return
	}
	_ = os.Remove(marker)
}

// ── Operations ───────────────────────────────────────────────────────────

var fastBootMu sync.Mutex

func fastBootPreflight() error {
	switch {
	case !fastBootSupportedFn():
		return errors.New("fast boot exists only for the Brick, Hammer and Brick Pro on their own firmware")
	case !autoStartInstalled():
		return errors.New("turn on Start JukaHub at login first, so you can confirm the trial in time")
	}
	if pct := updateBatteryPercent(); !updateBatteryCharging() && pct < fastBootMinCharge {
		return fmt.Errorf("connect the charger or charge to %d%% first", fastBootMinCharge)
	}
	return nil
}

// fastBootInstall applies fast boot as a trial. The caller restarts.
func fastBootInstall(ctx context.Context) (err error) {
	fastBootMu.Lock()
	defer fastBootMu.Unlock()
	if err := fastBootPreflightFn(); err != nil {
		return err
	}
	if fastBootCurrent() != fastBootOff {
		return errors.New("fast boot is already installed or half removed")
	}
	data, err := fastBootDataDirFn()
	if err != nil {
		return err
	}
	if err := fastBootStageFn(ctx); err != nil {
		return err
	}
	release, err := fastBootClaimBootEnv()
	if err != nil {
		return err
	}
	defer release()
	defer func() {
		if err != nil {
			fastBootSilentRestore()
		}
	}()
	if err := fastBootSilentOff(data); err != nil {
		return err
	}
	state, err := fastBootRunFn("state")
	if err != nil {
		return err
	}
	if state != "stock" && state != "partial" {
		return fmt.Errorf("this firmware or boot setup is not one fast boot knows (%s); nothing was changed", state)
	}
	if err := fastBootBackup(data, state); err != nil {
		return fmt.Errorf("could not back up the boot areas, so nothing was changed: %w", err)
	}
	_ = os.Remove(fastBootRemovedFlag)
	defer fastBootMarkWriting()()
	// "web" is speeder.sh's install for a system without NextUI's hooks: its
	// own init script reverts the trial after two minutes.
	_, err = fastBootRunFn("install", "", "web")
	return err
}

// fastBootTrialPending is a trial still waiting for its answer. Nothing may
// start a game by itself then: the card could not be answered, and the
// restart that undoes the trial would land in the middle of play.
func fastBootTrialPending() bool {
	return fastBootSupportedFn() && fastBootCurrent() == fastBootTrial
}

// fastBootClaimBootEnv keeps the Silent boot row off the bootloader settings
// while speeder.sh rewrites them. The returned func releases it.
func fastBootClaimBootEnv() (func(), error) {
	if !bootEnvBegin("fastboot") {
		return nil, errors.New("the bootloader settings are busy; try again in a moment")
	}
	return func() { bootEnvFinish(bootEnvSafeProbe()) }, nil
}

// fastBootKeep ends the trial.
func fastBootKeep(ctx context.Context) error {
	fastBootMu.Lock()
	defer fastBootMu.Unlock()
	// speeder.sh checks what is on the eMMC, not which way this start went.
	// Keeping from a normal start would keep a fast path nobody has seen work.
	if !fastBootThisBoot() {
		return errors.New("this start took the normal path, so the trial cannot be kept")
	}
	if err := fastBootStageFn(ctx); err != nil {
		return err
	}
	defer fastBootMarkWriting()()
	_, err := fastBootRunFn("keep", "")
	return err
}

// fastBootRemove puts the factory boot chain back. The caller restarts.
func fastBootRemove(ctx context.Context) error {
	fastBootMu.Lock()
	defer fastBootMu.Unlock()
	if !fastBootSupportedFn() {
		return errors.New("fast boot is not for this device")
	}
	if err := fastBootStageFn(ctx); err != nil {
		return err
	}
	release, err := fastBootClaimBootEnv()
	if err != nil {
		return err
	}
	defer release()
	// speeder.sh's remove resets whatever it finds that is not stock, so it
	// only runs on a setup it recognises as this install.
	state, err := fastBootRunFn("state")
	if err != nil {
		return err
	}
	recorded := fastBootReadTrim(fastBootPhaseFile) != ""
	switch {
	case state == "fast", state == "restart", state == "trial", state == "undo":
	case recorded && (state == "partial" || state == "stock"):
	default:
		return fmt.Errorf("fast boot is not installed here (%s); nothing was changed", state)
	}
	defer fastBootMarkWriting()()
	if _, err := fastBootRunFn("remove"); err != nil {
		return err
	}
	if err := os.WriteFile(fastBootRemovedFlag, nil, 0o600); err != nil {
		logWarn("fastboot", "could not note the removal: %v", err)
	}
	fastBootSilentRestore()
	return nil
}

// ── Startup ──────────────────────────────────────────────────────────────

// fastBootStartup tells the user, while there is still time, that a trial
// needs an answer.
func fastBootStartup() {
	if !fastBootSupportedFn() {
		return
	}
	for fastBootCurrent() == fastBootTrial {
		left := fastBootTrialLeft()
		if left <= 0 {
			return
		}
		ShowToastAlways(fmt.Sprintf("Fast boot trial: keep it in Settings → General → Fast boot. It undoes itself in %d s", left), ToastKindWarning)
		time.Sleep(15 * time.Second)
	}
}
