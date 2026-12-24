package main

// azahar_auto.go — starting a 3DS game on a TrimUI handheld installs the
// Azahar libretro core first, the way a WASM-4 game sets up its core
// (wasm4.go), then starts the game in it.
//
// On a handheld the 3DS shelf is playable only when azahar_libretro.so is on
// the card (azahar_handheld.go). Until now that meant a trip to the Emulators
// page to press Install. Here, a press on a 3DS game does it: the core comes
// from JukaHub's cores-aarch64 release (corefix.go's source), the install card
// shows the progress, and the game starts once the core is in. A start nobody
// pressed for (the resume at power-on) downloads nothing.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// azaharPlayAfterWithin is how long after the press a game still starts by
	// itself once the core is in; later, a toast says it is ready.
	azaharPlayAfterWithin = 20 * time.Minute
	// azaharInstallTimeout bounds one install.
	azaharInstallTimeout = 10 * time.Minute
)

// azaharBusy is what one start is doing.
var azaharBusy atomic.Int32

const (
	azaharIdle       int32 = iota
	azaharChecking
	azaharInstalling
)

// azaharLauncherForGame is chooseGameLauncher's answer for a 3DS game on a
// TrimUI handheld that no emulator plays yet; false for every other game. It
// never blocks: the look for the core runs on a goroutine, the install (when
// needed) with the install card up, and launch gets the core file once it is
// there. Main thread.
func azaharLauncherForGame(game libraryGame, launch func(launcher string)) bool {
	if !IsTrimuiDevice() || IsWindows() {
		return false
	}
	if !strings.EqualFold(strings.TrimSpace(game.System), emu3DSSystem) || launch == nil {
		return false
	}
	if !azaharBusy.CompareAndSwap(azaharIdle, azaharChecking) {
		if azaharBusy.Load() == azaharInstalling {
			ShowToast("The 3DS player is still being set up — start "+game.Label()+" again when that is done", ToastKindInfo)
		}
		return true
	}
	pressed := time.Now()
	unasked := hakuxUnasked
	go func() {
		setup := azaharSetup{Why: "The 3DS player could not be checked — see the log, then start the game again"}
		defer func() {
			if r := recover(); r != nil {
				logWarn("library", "3DS: looking for the core failed: %v", r)
			}
			tbxPost(func() { azaharAfterInspect(game, launch, setup, pressed, unasked) })
		}()
		setup = azaharInspect()
	}()
	return true
}

// azaharSetup is what a 3DS game would start in here.
type azaharSetup struct {
	Core  string
	Fetch bool
	Why   string
}

// azaharInspect looks for the core. Off the main thread.
func azaharInspect() azaharSetup {
	if core := azaharFindCore(); core != "" {
		return azaharSetup{Core: core}
	}
	if azaharCanInstall() {
		return azaharSetup{Fetch: true}
	}
	return azaharSetup{Why: azaharNoCoreHelp()}
}

// azaharAfterInspect goes on from what azaharInspect found. Main thread.
func azaharAfterInspect(game libraryGame, launch func(launcher string), setup azaharSetup, pressed time.Time, unasked bool) {
	azaharBusy.Store(azaharIdle)
	switch {
	case setup.Core != "":
		azaharStart(game, launch, setup.Core, pressed)
	case setup.Fetch:
		if unasked {
			logInfo("library", "3DS: %s not started by itself: the core is not installed (a press installs it)", filepath.Base(game.Path))
			ShowToast("3DS games need their player first — start "+game.Label()+" to set it up", ToastKindInfo)
			return
		}
		if !IsOnline() {
			ShowToast("3DS games need the Azahar core first (once) — connect to the internet and start "+game.Label()+" again", ToastKindWarning)
			return
		}
		azaharBeginInstall(game, launch, pressed)
	default:
		logWarn("library", "3DS: %s cannot start: %s", filepath.Base(game.Path), setup.Why)
		ShowToast(setup.Why, ToastKindWarning)
	}
}

// azaharBeginInstall installs the core with the install card up, then starts
// the game. Main thread.
func azaharBeginInstall(game libraryGame, launch func(launcher string), pressed time.Time) {
	if !azaharBusy.CompareAndSwap(azaharIdle, azaharInstalling) {
		ShowToast("The 3DS player is already being set up", ToastKindInfo)
		return
	}
	if installBarActive() || !tryBeginPatchOp() {
		azaharBusy.Store(azaharIdle)
		ShowToast("Another download or update is running — start "+game.Label()+" again when it is done", ToastKindInfo)
		return
	}
	gen, barCtx := installBarBeginRun("3DS player")
	ShowToast("Getting the 3DS player (once) — "+game.Label()+" starts when it is in", ToastKindInfo)
	PlayActivateSound()
	go func() {
		ctx, cancel := context.WithTimeout(barCtx, azaharInstallTimeout)
		var core string
		var err error
		func() {
			defer func() {
				if r := recover(); r != nil {
					err = fmt.Errorf("the 3DS setup stopped: %v", r)
				}
			}()
			core, err = azaharInstallCore(ctx, func(phase string) { installBarUpdateRun(gen, phase, 0, 0) })
		}()
		cancelled := barCtx.Err() != nil
		cancel()
		endPatchOp()
		if err != nil {
			logWarn("library", "3DS setup: %v", err)
			installBarFailRun(gen, firstLine(emuFriendlyError(err)))
		} else {
			installBarDoneRun(gen)
		}
		tbxPost(func() {
			azaharBusy.Store(azaharIdle)
			switch {
			case err != nil && cancelled:
			case err != nil:
				ShowToast("The 3DS player could not be set up: "+emuFriendlyError(err), ToastKindError)
			default:
				azaharStart(game, launch, core, pressed)
			}
		})
	}()
}

// azaharStart starts the game in core. Main thread.
func azaharStart(game libraryGame, launch func(launcher string), core string, pressed time.Time) {
	if gameScreenSuspended() || videoHoldsScreenAwake() || emuPickOpen() || time.Since(pressed) > azaharPlayAfterWithin {
		ShowToast("3DS games are ready — start "+game.Label()+" again to play", ToastKindSuccess)
		return
	}
	emuPickNoteRan(game, gameOptionsFor(game.Path), core)
	launch(core)
}

// azaharFindCore is the installed Azahar core a game starts in, only with a
// RetroArch to start it; "" when there is none.
func azaharFindCore() string {
	if p := azaharCorePath(); p != "" {
		if ra := coreRetroArchBinary(filepath.Dir(p)); ra != "" {
			return p
		}
	}
	return ""
}

// azaharCanInstall reports whether JukaHub installs the core here.
func azaharCanInstall() bool {
	return coreFixSupported()
}

// azaharNoCoreHelp says what to do where JukaHub installs nothing.
func azaharNoCoreHelp() string {
	return "3DS games need Azahar's libretro core — get it in RetroArch's Online Updater (Core Downloader), then start the game again"
}

// azaharInstallCore installs the core from JukaHub's cores-aarch64 release and
// returns the core file. Off the main thread; the caller holds the patch slot.
func azaharInstallCore(ctx context.Context, phase func(string)) (string, error) {
	client := newEmulatorUpdateClient()
	pool := compatCorePoolDir()
	phase(installPhaseResolving)
	data, err := fetchUpdateBytes(ctx, client, coreFixIndexURL, patchMaxMetadata)
	if err != nil {
		return "", fmt.Errorf("cores index: %w", err)
	}
	entry, ok := coreFixEntry(parseCoreIndex(string(data)), azaharCoreName)
	if !ok {
		return "", fmt.Errorf("no Azahar core is published for this device yet")
	}
	if reason, refused := coreBuildRefused(azaharCoreName, entry.CRC32); refused {
		return "", &coreRefusedError{Core: azaharCoreName, Build: entry.Date, Reason: "was refused here before: " + reason}
	}
	phase(installPhaseDownload)
	build, err := fetchCoreUpdate(ctx, client, coreUpdate{
		Core:   azaharCoreName,
		Date:   entry.Date,
		CRC32:  entry.CRC32,
		URL:    coreFixBaseURL + entry.File,
		Active: coreActiveBinary(azaharCoreName, retroArchCoreDirs()),
	}, pool)
	if err != nil {
		return "", err
	}
	phase(installPhaseExtract)
	target, _, err := activateCoreBuild(build)
	emuCRCForget(target)
	if err != nil || !coreKeepActivatedInPool() {
		if dropErr := coreDropPoolBuild(pool, build); dropErr != nil {
			logDebug("library", "3DS: kept the pool copy of the core: %v", dropErr)
		}
	}
	if err != nil {
		return "", err
	}
	invalidateEmulatorCache()
	invalidateCompatCache()
	coreBuildsRequestReload()
	if azaharFindCore() == "" {
		return "", fmt.Errorf("there is no RetroArch beside %s to start the Azahar core", filepath.Dir(target))
	}
	logInfo("library", "3DS: core %s is in: %s", entry.Date, target)
	return target, nil
}