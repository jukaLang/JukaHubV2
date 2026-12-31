package main

// emurepair.go — after a game crashes or fails to start, put its emulator
// right: update it when a newer build is available, or reinstall a managed
// emulator that is broken or failed to launch.
//
// The daily Emulator updates pass already brings emulators forward at a quiet
// moment. A crash is a moment of its own: the build that just ran is the one
// that failed, and waiting for the next idle pass can leave the player with
// the same crash tomorrow. So the reaper hands the launch's diagnosis here
// (game_library.go, after diag.exited and emulatorCrashSave):
//
//   - libretro core: read the buildbot index; when a different build is
//     published, download, verify and activate it through the usual checked
//     path (fetchCoreUpdate, activateCoreBuild), keeping the build it replaced.
//     A core file that is missing or damaged is reinstalled, and the
//     JukaHub's-own-build fallback (emuInstallOwnBuild) still applies when the
//     buildbot's build cannot load here.
//   - Windows emulator JukaHub installed: a newer release is installed with
//     emuWinAutoInstall; a launch that failed at once (or a folder whose
//     executable is gone) is reinstalled with emuWinReinstall.
//   - handheld standalone emulators JukaHub manages: the same
//     emuRuntimeUpdater their daily pass uses is checked and installed
//     (Dolphin, Dolphin Rt:Core, ARMSX2, hakuX, Godot, FreeJ2ME-Plus), and
//     JukaHub's PPSSPP goes through its own release check.
//
// Only a real crash (a fatal signal) or a failed launch (non-zero exit) starts
// this; a game the player quit is left alone, and so is one the diagnosis
// blames on a missing game file, disc or BIOS. The Emulator updates setting
// keeps its meaning: Off/Notify never installs an update from here, though a
// broken emulator on a quick failed launch may still be reinstalled (as
// corefix.go already does for a core that cannot load). JUKAHUB_NO_CORE_AUTOUPDATE
// stands every download down.

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// emulatorAutoRecoveryEnabled lets the test binary keep after-game recovery
// and the Windows launch auto-install off the network; the app never changes it.
var emulatorAutoRecoveryEnabled = true

// emurepairRequest is what the reaper learned about one failed launch.
type emurepairRequest struct {
	game     libraryGame
	launcher string
	core     string
	corePath string
	kind     string
	quick    bool
	issues   []launchIssue
}

var emurepairClaims struct {
	mu   sync.Mutex
	busy map[string]bool
}

// emurepairClaim marks one emulator as being worked on, so two crashes in a
// row do not start the same download twice.
func emurepairClaim(key string) bool {
	emurepairClaims.mu.Lock()
	defer emurepairClaims.mu.Unlock()
	if emurepairClaims.busy == nil {
		emurepairClaims.busy = map[string]bool{}
	}
	if emurepairClaims.busy[key] {
		return false
	}
	emurepairClaims.busy[key] = true
	return true
}

func emurepairRelease(key string) {
	emurepairClaims.mu.Lock()
	delete(emurepairClaims.busy, key)
	emurepairClaims.mu.Unlock()
}

// emulatorRecoverAfterGame is the reaper's hook (game_library.go). It reads
// only what the diagnosis already left on diag, then works off the reaper.
func emulatorRecoverAfterGame(diag *gameDiagLaunch, waitErr error) {
	if !emulatorAutoRecoveryEnabled || diag == nil || diag.port != "" || diag.stopped {
		return
	}
	switch diag.game.System {
	case androidLibrarySystem, html5LibrarySystem, portsLibrarySystem, oldBitsLibrarySystem:
		return
	}
	code, sig := gameLaunchExitStatus(waitErr)
	kind, _ := emulatorCrashClassify(code, sig, diag.stopped)
	if kind != "crash" && kind != "failed" {
		return
	}
	ran := time.Since(diag.started)
	if !diag.ended.IsZero() {
		ran = diag.ended.Sub(diag.started)
	}
	core, corePath := diag.coreUsed()
	req := emurepairRequest{
		game:     diag.game,
		launcher: strings.TrimSpace(diag.launcher),
		core:     normalizeCoreName(core),
		corePath: corePath,
		kind:     kind,
		quick:    ran <= gameDiagQuickExit+screenSettleDelay,
		issues:   append([]launchIssue(nil), diag.issues...),
	}
	if req.core == "" && req.launcher == "" {
		return
	}
	// A certain missing game file, disc track or BIOS is not the emulator's
	// fault: a failed launch like that is left to the diagnosis card. A fatal
	// signal still gets its update check, since a crash is the emulator's own.
	if req.kind != "crash" && emurepairNonEmulatorCause(req.issues) {
		return
	}
	logInfo("emulators", "after-game: %s ended in a %s (%.1fs); checking %s", filepath.Base(req.game.Path), req.kind, ran.Seconds(), emurepairName(req))
	go emurepairRun(req)
}

// emurepairNonEmulatorCause reports a certain finding that names something
// other than the emulator (the game file, a disc track, the BIOS).
func emurepairNonEmulatorCause(issues []launchIssue) bool {
	for _, is := range issues {
		if is.Level >= int(gameDiagMaybe) {
			continue
		}
		t := strings.ToLower(is.Title)
		if strings.Contains(t, "emulator") || strings.Contains(t, "core") || strings.Contains(t, "crash") || strings.Contains(t, "launcher") {
			continue
		}
		return true
	}
	return false
}

func emurepairName(req emurepairRequest) string {
	if req.core != "" {
		return req.core + " core"
	}
	if req.launcher != "" {
		return filepath.Base(req.launcher)
	}
	return "its emulator"
}

// emurepairWaitQuiet waits for the game's screen to be handed back and any
// install that was already running to finish, bounded.
func emurepairWaitQuiet() bool {
	for i := 0; i < 100; i++ {
		if exitRequested.Load() {
			return false
		}
		if !gameScreenSuspended() && !emuInstallBusy() {
			return true
		}
		time.Sleep(100 * time.Millisecond)
	}
	return !gameScreenSuspended()
}

// emurepairPatchLock waits a bounded time for the shared patch slot, so a
// daily pass holding it for minutes does not stack a second download on top.
func emurepairPatchLock(timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		if exitRequested.Load() {
			return false
		}
		if !gameScreenSuspended() && tryBeginPatchOp() {
			return true
		}
		if time.Now().After(deadline) {
			logInfo("emulators", "after-game repair: another update holds the device; skipped")
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func emurepairRun(req emurepairRequest) {
	if !emurepairWaitQuiet() {
		return
	}
	if !IsOnline() {
		logInfo("emulators", "after-game repair: offline, nothing downloaded")
		return
	}
	if coreAutoUpdateDisabled() {
		return
	}
	allowInstall := emuCoreUpdateModeNow() == coreUpdateInstall
	if IsWindows() {
		if normalizeCoreName(req.core) != "" {
			emurepairCore(req, allowInstall, true)
			return
		}
		emurepairWindows(req, allowInstall, true)
		return
	}
	emurepairHandheld(req, allowInstall, true)
}

// ── libretro cores ──────────────────────────────────────────────────────────

func emurepairCore(req emurepairRequest, allowInstall, allowRepair bool) {
	core := normalizeCoreName(req.core)
	if core == "" {
		return
	}
	active := strings.TrimSpace(req.corePath)
	if active == "" || !regularFile(active) {
		active = coreActiveBinary(core, retroArchCoreDirs())
	}
	if active != "" && coreDirIsSystem(filepath.Dir(active)) {
		return
	}
	if active != "" && coreLoadProblemFile(active, active) != "" {
		// corefix.go replaces a build RetroArch cannot open (a kept build
		// first, then JukaHub's own); the two must not race for the file.
		return
	}
	if _, watched := coreProbationFor(core); watched {
		// The build on probation just failed its first game: probation puts
		// the build before it back and records this one refused.
		return
	}
	if !emurepairClaim("core:" + core) {
		return
	}
	defer emurepairRelease("core:" + core)

	missing := active == "" || !regularFile(active)
	repair := allowRepair && (req.quick || missing)
	if !allowInstall && !repair {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	index, err := fetchCoreIndex(ctx, newEmulatorUpdateClient())
	cancel()
	if err != nil {
		logInfo("emulators", "after-game %s: core index: %v", core, err)
		return
	}
	entry, ok := coreIndexEntryFor(index, core)
	if !ok {
		logInfo("emulators", "after-game %s: no build of it is published for this device", core)
		return
	}
	if reason, refused := coreBuildRefused(core, entry.CRC32); refused {
		logInfo("emulators", "after-game %s: the %s build was refused here before (%s)", core, entry.Date, reason)
		return
	}
	current := false
	if !missing {
		if sum, err := emuCachedCRC32(active); err == nil && strings.EqualFold(sum, entry.CRC32) {
			current = true
		}
	}
	update := !current
	if !update && !repair {
		return
	}
	if update && !allowInstall && !repair {
		return
	}
	if update && coreAutoUpdateNever(core) && !repair {
		return
	}
	if !emurepairPatchLock(20 * time.Second) {
		return
	}
	defer endPatchOp()
	if gameScreenSuspended() {
		return
	}
	label := coreConfigDisplayName(core)
	action := "Reinstalling "
	if update {
		action = "Updating "
	}
	bar := &emuAutoBar{label: action + label}
	bar.begin()
	ctx, cancel = context.WithTimeout(installBarRunContext(), 15*time.Minute)
	defer cancel()
	installBarPhase(installPhaseDownload)
	installBarDetail(label + " " + entry.Date)
	client := newEmulatorUpdateClient()
	upd := coreUpdate{Core: core, Date: entry.Date, CRC32: entry.CRC32, URL: emuCoreBaseURL() + entry.File, Active: active}
	build, err := fetchCoreUpdate(ctx, client, upd, compatCorePoolDir())
	source := ""
	if err != nil {
		plan := emuInstallPlan{Entry: label, Core: core, Action: emuInstallNew, Index: entry, ActivePath: active}
		if !missing {
			plan.Action = emuInstallUpdate
		}
		if own, ok := emuInstallOwnBuild(ctx, client, plan, compatCorePoolDir(), err); ok {
			build, source, err = own, "JukaHub's build for TrimUI", nil
		}
	}
	var backup string
	if err == nil {
		var target string
		target, backup, err = activateCoreBuild(build)
		emuCRCForget(target)
		if err == nil && !coreKeepActivatedInPool() {
			if dropErr := coreDropPoolBuild(compatCorePoolDir(), build); dropErr != nil {
				logDebug("emulators", "kept the pool copy of %s %s: %v", core, entry.Date, dropErr)
			}
		}
	}
	bar.finish()
	if err != nil {
		logWarn("emulators", "after-game %s of %s: %v", map[bool]string{true: "update", false: "reinstall"}[update], core, err)
		var refused *coreRefusedError
		if !errors.As(err, &refused) && ctx.Err() == nil {
			ShowToast(label+" could not be "+map[bool]string{true: "updated", false: "reinstalled"}[update]+": "+emuFriendlyError(err), ToastKindWarning)
		}
		return
	}
	invalidateEmulatorCache()
	invalidateCompatCache()
	emuForgetUpdate(core)
	coreBuildsRequestReload()
	logInfo("emulators", "after-game %s: %s core %s (crc %s) is in place (%s)", map[bool]string{true: "update", false: "reinstall"}[update], core, entry.Date, entry.CRC32, valueOr(source, "the buildbot"))
	if update {
		note := "Updated " + label + " to " + entry.Date + " after the crash"
		if backup != "" {
			note += " · previous build kept"
		}
		note += " · start the game again"
		ShowToast(note, ToastKindSuccess)
		return
	}
	note := label + " reinstalled (" + entry.Date + ")"
	if source != "" {
		note += " · " + source
	}
	note += " · start the game again"
	ShowToast(note, ToastKindSuccess)
}

// ── Windows emulators ───────────────────────────────────────────────────────

// emuWinSpecForLauncher finds the installable Windows emulator a launcher
// belongs to: the managed folder it sits in, or its executable's name.
func emuWinSpecForLauncher(launcher string) (emuWinSpec, bool) {
	launcher = strings.TrimSpace(launcher)
	if launcher == "" {
		return emuWinSpec{}, false
	}
	clean := filepath.Clean(launcher)
	for _, spec := range emuWinSpecs {
		if !spec.installable() {
			continue
		}
		if dir, _, ok := emuWinManaged(spec.Name); ok && emuPathWithin(clean, dir) {
			return spec, true
		}
	}
	base := filepath.Base(clean)
	for _, spec := range emuWinSpecs {
		if !spec.installable() {
			continue
		}
		for _, name := range emuWinLauncherNames(spec.Name) {
			if strings.EqualFold(base, name) {
				return spec, true
			}
		}
	}
	return emuWinSpec{}, false
}

func emurepairWindows(req emurepairRequest, allowInstall, allowRepair bool) {
	if !IsWindows() {
		return
	}
	spec, ok := emuWinSpecForLauncher(req.launcher)
	if !ok || !spec.installable() {
		return
	}
	dir, manifest, managed := emuWinManaged(spec.Name)
	if !managed {
		return
	}
	broken := strings.TrimSpace(manifest.Exe) == "" || !regularFile(filepath.Join(dir, manifest.Exe))
	repair := allowRepair && (req.quick || broken)
	if !allowInstall && !repair {
		return
	}
	if !emurepairClaim("win:" + spec.Name) {
		return
	}
	defer emurepairRelease("win:" + spec.Name)
	if emuWinRunning(spec.Name) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	newer, label, checkErr := emuWinAutoCheck(ctx, emuWinClient(), spec)
	cancel()
	if checkErr != nil {
		logInfo("emulators", "after-game %s: update check: %v", spec.Name, checkErr)
	}
	if broken {
		// A folder whose launcher is gone is reinstalled (emuWinReinstall
		// still fetches the newest release), not merely reported as an update.
		newer, label = false, ""
	}
	if !newer && !repair {
		return
	}
	if newer && !allowInstall && !repair {
		return
	}
	if !emurepairPatchLock(20 * time.Second) {
		return
	}
	defer endPatchOp()
	if gameScreenSuspended() || emuWinRunning(spec.Name) {
		return
	}
	bar := &emuAutoBar{label: "Updating " + spec.Name}
	if !newer {
		bar.label = "Reinstalling " + spec.Name
	}
	bar.begin()
	ctx, cancel = context.WithTimeout(installBarRunContext(), emuWinInstallTimeout)
	defer cancel()
	client := emuWinClient()
	changed := false
	var result emuWinInstallResult
	var err error
	if newer {
		err = emuWinAutoInstall(ctx, client, spec, nil)
		switch {
		case errors.Is(err, errEmuUpdaterCurrent):
			err = nil
		case err == nil:
			changed = true
		}
	} else {
		emuSetInstalling(spec.Name)
		result, err = emuWinReinstall(ctx, client, spec, emuAutoWinProgress(nil))
		emuSetInstalling("")
		if err == nil {
			changed = true
			invalidateEmulatorCache()
			emuForgetUpdate(spec.Name)
			if result.Exe != "" {
				requestAppIconExtraction([]string{result.Exe})
			}
		}
	}
	bar.finish()
	if err != nil {
		logWarn("emulators", "after-game %s of %s: %v", map[bool]string{true: "update", false: "reinstall"}[newer], spec.Name, err)
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) {
			ShowToast(spec.Name+" could not be "+map[bool]string{true: "updated", false: "reinstalled"}[newer]+": "+emuFriendlyError(err), ToastKindWarning)
		}
		return
	}
	if !changed {
		return
	}
	if newer {
		ShowToast("Updated "+spec.Name+" to "+valueOr(label, "the latest version")+" after the crash · start the game again", ToastKindSuccess)
		return
	}
	tag := strings.TrimSpace(result.Tag)
	if tag == "" {
		tag = strings.TrimSpace(manifest.Tag)
	}
	note := spec.Name + " reinstalled"
	if tag != "" {
		note += " (" + tag + ")"
	}
	note += " · start the game again"
	ShowToast(note, ToastKindSuccess)
}

// emulatorRepairAfterLaunchError is launchLibraryFailed's hook: a Windows
// managed emulator whose program could not be started (its launcher is gone,
// or the executable itself fails to start) is reinstalled in the background.
func emulatorRepairAfterLaunchError(rec *launchRecord, err error) {
	if !emulatorAutoRecoveryEnabled || rec == nil || err == nil || !IsWindows() {
		return
	}
	if !IsOnline() || coreAutoUpdateDisabled() {
		return
	}
	launcher := strings.TrimSpace(rec.Launcher)
	spec, ok := emuWinSpecForLauncher(launcher)
	if !ok || !spec.installable() {
		return
	}
	dir, manifest, managed := emuWinManaged(spec.Name)
	if !managed {
		return
	}
	broken := strings.TrimSpace(manifest.Exe) == "" || !regularFile(filepath.Join(dir, manifest.Exe))
	msg := strings.ToLower(err.Error())
	if !broken && !strings.Contains(msg, "launcher is missing") && !strings.Contains(msg, "cannot start") {
		return
	}
	logInfo("emulators", "launch failed for %s; reinstalling %s", filepath.Base(rec.ROM), spec.Name)
	req := emurepairRequest{
		game:     libraryGame{System: rec.System, Path: rec.ROM, Title: rec.Title},
		launcher: launcher,
		quick:    true,
	}
	go emurepairRun(req)
}

// ── Handheld standalone emulators ───────────────────────────────────────────

func emurepairHandheld(req emurepairRequest, allowInstall, allowRepair bool) {
	switch key := emurepairRuntimeKey(req); key {
	case "":
		if normalizeCoreName(req.core) != "" {
			emurepairCore(req, allowInstall, allowRepair)
		}
	case "ppsspp":
		emurepairPPSSPP(allowInstall)
	default:
		emurepairRuntimeUpdater(key, allowInstall)
	}
}

// emurepairRuntimeKey names the handheld updater that owns the emulator this
// launch ran, or "" for a plain libretro core.
func emurepairRuntimeKey(req emurepairRequest) string {
	launcher := strings.TrimSpace(req.launcher)
	if ppssppIsManagedLauncher(launcher) {
		return "ppsspp"
	}
	if dolphinRTIsManagedLauncher(launcher) {
		return "dolphinrt"
	}
	if launcher != "" {
		folder := filepath.Dir(launcher)
		if hakuxIsXboxFolder(filepath.Base(folder), folder) {
			return "hakux"
		}
	}
	if strings.EqualFold(req.game.System, godotSystemName) {
		return "godot"
	}
	if strings.EqualFold(req.game.System, j2meLibrarySystem) || j2meIsCore(launcher) {
		return "j2me"
	}
	core := normalizeCoreName(req.core)
	if core != "" {
		if core == j2meCoreName || core == j2meOldCoreName {
			return "j2me"
		}
		if ps2ManagesCore(core) {
			return "armsx2"
		}
		if dolphinManagesCore(core) {
			if dolphinRTSoC() != "" && dolphinRTIsSystem(req.game.System) {
				return "dolphinrt"
			}
			return "dolphin"
		}
	}
	if dolphinRTIsSystem(req.game.System) && dolphinRTSoC() != "" && dolphinPlaysHere() {
		return "dolphinrt"
	}
	if (strings.EqualFold(req.game.System, "GameCube") || strings.EqualFold(req.game.System, "Wii")) && dolphinAutoSupported() {
		return "dolphin"
	}
	if strings.EqualFold(req.game.System, "PlayStation 2") && ps2ManagesCore(ps2CoreName) {
		return "armsx2"
	}
	return ""
}

func emurepairRuntimeUpdater(key string, allowInstall bool) {
	var u emuRuntimeUpdater
	found := false
	for _, cand := range emuRuntimeUpdatersSnapshot() {
		if cand.Key == key {
			u, found = cand, true
			break
		}
	}
	if !found || u.Check == nil || u.Install == nil || u.busy() {
		return
	}
	if u.Supported != nil && !u.Supported() {
		return
	}
	installed := u.Installed()
	if emuHandheldKey(key) {
		// A crash is its own moment: do not wait for the first quiet check.
		installed = emuHandheldOwnInstalled(key)
	}
	if !installed {
		return
	}
	if !emurepairClaim("runtime:" + key) {
		return
	}
	defer emurepairRelease("runtime:" + key)
	client := emuPassClient(emuWinClient())
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	newer, label, err := u.Check(ctx, client)
	cancel()
	if err != nil {
		logInfo("emulators", "after-game %s: update check: %v", u.Title, err)
	}
	if !newer || !allowInstall {
		return
	}
	if !emurepairPatchLock(20 * time.Second) {
		return
	}
	defer endPatchOp()
	if gameScreenSuspended() || u.busy() {
		return
	}
	bar := &emuAutoBar{label: "Updating " + u.Title}
	bar.begin()
	ctx, cancel = context.WithTimeout(installBarRunContext(), emuWinInstallTimeout)
	defer cancel()
	ctx = emuRuntimeWithCard(ctx, bar)
	err = u.Install(ctx, client, func(line string) {
		if line = strings.TrimSpace(line); line != "" {
			installBarDetail(u.Title + " · " + line)
		}
	})
	bar.finish()
	if errors.Is(err, errEmuUpdaterCurrent) {
		return
	}
	if err != nil {
		logWarn("emulators", "after-game update of %s: %v", u.Title, err)
		if ctx.Err() == nil && !errors.Is(err, context.Canceled) && !errors.Is(err, errRelPackBusy) {
			ShowToast(u.Title+" could not be updated after the crash: "+emuFriendlyError(err), ToastKindWarning)
		}
		return
	}
	invalidateEmulatorCache()
	invalidateCompatCache()
	ShowToast("Updated "+u.Title+" to "+valueOr(label, "the latest version")+" after the crash · start the game again", ToastKindSuccess)
}

func emurepairPPSSPP(allowInstall bool) {
	if !ppssppManagedEnabled() {
		return
	}
	if !emurepairClaim("ppsspp") {
		return
	}
	defer emurepairRelease("ppsspp")
	platform, untested := ppssppPlatform()
	if platform == "" {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	rel, err := ppssppFetchRelease(ctx, newEmulatorUpdateClient())
	cancel()
	if err != nil {
		logInfo("emulators", "after-game PPSSPP: release check: %v", err)
		return
	}
	st := ppssppRecordLatest(rel)
	invalidateEmulatorCache()
	fw := ppssppDetectFirmwareNow()
	if ppssppAutoDecide(coreUpdateInstall, st, rel, fw.Version, untested) != ppssppAutoInstall || !allowInstall {
		return
	}
	if !emurepairPatchLock(20 * time.Second) {
		return
	}
	defer endPatchOp()
	if gameScreenSuspended() {
		return
	}
	bar := &emuAutoBar{label: "Updating PPSSPP"}
	bar.begin()
	ctx, cancel = context.WithTimeout(installBarRunContext(), emuWinInstallTimeout)
	defer cancel()
	outcome := ppssppRunAutoInstall(rel, platform, fw)
	bar.finish()
	switch outcome {
	case ppssppAutoInstalled:
		invalidateEmulatorCache()
		emuForgetUpdate("PPSSPP")
		ShowToast("Updated PPSSPP to "+valueOr(rel.Tag, "the latest version")+" after the crash · start the game again", ToastKindSuccess)
	case ppssppAutoFailed:
		logWarn("emulators", "after-game PPSSPP update failed")
		ShowToast("PPSSPP could not be updated after the crash", ToastKindWarning)
	}
}
