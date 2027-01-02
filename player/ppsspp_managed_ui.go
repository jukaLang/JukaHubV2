package main

// ppsspp_managed_ui.go — the Emulators page side of JukaHub's own PPSSPP
// (ppsspp_managed.go).
//
// The tester's first question was "what version of PPSSPP does JukaHub use?",
// and nothing on the page answered it. The handheld's PSP tile now leads its
// footer line with the answer — "PPSSPP 1.18.1 (firmware) · 1.20.3 available"
// or "PPSSPP 1.20.3 (JukaHub) · firmware 1.18.1 kept" — and X on that tile opens
// a PPSSPP card: install or update JukaHub's build, choose which PPSSPP plays
// PSP games, or install RetroArch's PPSSPP core, which is what X did on this
// tile before. The card is the shared modal glass card (recoverycard.go), so it
// draws over the page and owns the input while it is up, and needs nothing from
// the page's own drawing code.
//
// Everything slow — the release check, the download, a firmware scan — runs off
// the render thread and reports through the install bar and toasts. What the
// tile reads per catalog build is the published state and the last firmware
// detection; a detection that is missing or old is started in the background and
// the catalog is rebuilt when it lands.

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"
)

// ppssppTileName is the name of the tile the last catalog build decorated, so a
// press can tell the PSP tile from the rest without scanning the card.
var ppssppTileName atomic.Pointer[string]

// ppssppTileAct is the footer's word for X on that tile, from the same build
// (ppssppTileAction).
var ppssppTileAct atomic.Pointer[string]

// ppssppPSPTileIndex finds the PSP tile in a handheld catalog: the tile whose
// launcher PSP games resolve to (findGameLauncher), else a tile named after the
// PSP (a Roms/PSP folder with no emulator). Core rows are RetroArch's, never it.
func ppssppPSPTileIndex(entries []emuEntry) int {
	if launcher := findGameLauncher(ppssppLibrarySystem, entries); launcher != "" {
		for i, e := range entries {
			if !e.Pinned && e.Launch == launcher {
				return i
			}
		}
	}
	for i, e := range entries {
		if e.Pinned || strings.TrimSpace(e.Core) != "" {
			continue
		}
		if ppssppPSPName(e.Name) {
			return i
		}
	}
	return -1
}

// ppssppPSPName reports whether an emulator tile's name is the PSP's.
func ppssppPSPName(name string) bool {
	switch normaliseLauncherName(name) {
	case "psp", "ppsspp", "playstationportable":
		return true
	}
	return false
}

// ppssppTileLine is the answer the PSP tile leads with: which PPSSPP plays PSP
// games, and what else there is.
func ppssppTileLine(st ppssppState, fw ppssppFirmwareInfo, haveFw bool, platform string) string {
	if b, ok := st.build(st.Active); ok {
		line := b.label() + " (" + ppssppSourceShort(b.Tag) + ")"
		switch {
		case fw.Version != "":
			line += " · firmware " + fw.Version + " kept"
		case fw.Launcher != "" || !haveFw:
			line += " · firmware PPSSPP kept"
		}
		if ppssppNewer(st.LatestVersion, b.Version) && st.Bad[st.LatestTag] == "" {
			if _, have := st.build(st.LatestTag); have {
				// Installed and left (the card's "Go back"): not a download.
				line += " · " + st.LatestVersion + " installed"
			} else {
				line += " · " + st.LatestVersion + " available"
			}
		}
		return line
	}
	line := "PPSSPP (firmware)"
	switch {
	case fw.Version != "":
		line = "PPSSPP " + fw.Version + " (firmware)"
	case haveFw && fw.Launcher == "":
		line = "No PPSSPP on the card"
	}
	newest, installed := st.newest()
	switch {
	case installed && st.Bad[newest.Tag] != "":
		line += " · JukaHub's " + strings.TrimPrefix(newest.label(), "PPSSPP ") + " did not start"
	case installed:
		line += " · JukaHub's " + strings.TrimPrefix(newest.label(), "PPSSPP ") + " installed"
	case platform == "":
		line += " · no JukaHub build for this model"
	case st.LatestVersion != "" && (fw.Version == "" || ppssppNewer(st.LatestVersion, fw.Version)):
		line += " · " + st.LatestVersion + " available"
	}
	return line
}

// ppssppDecorateCatalog puts the PPSSPP line on the handheld's PSP tile. The
// tile keeps its own detail (its folder and script) after the line. On a card
// whose firmware has no PSP launcher at all, the tile becomes JukaHub's build
// while that build plays PSP games, so it is not listed as missing.
func ppssppDecorateCatalog(entries []emuEntry) []emuEntry {
	if !ppssppManagedEnabled() {
		return entries
	}
	i := ppssppPSPTileIndex(entries)
	if i < 0 {
		ppssppTileName.Store(nil)
		return entries
	}
	ppssppRequestFirmwareRefresh()
	fw, haveFw := ppssppFirmwareCached()
	st := ppssppSnapshot()
	platform, _ := ppssppPlatform()
	e := &entries[i]
	name := e.Name
	ppssppTileName.Store(&name)
	action, short := ppssppTileAction(st, platform)
	ppssppTileAct.Store(&short)
	line := ppssppTileLine(st, fw, haveFw, platform) + " · " + hintSentence("%s: "+action, "X", short)
	if detail := strings.TrimSpace(e.Detail); detail != "" {
		line += " — " + detail
	}
	e.Detail = line
	if e.Status != emuAvailable {
		if b, ok := st.build(st.Active); ok && regularFile(b.script()) {
			e.Status = emuAvailable
			e.Launch = b.script()
		}
	}
	return entries
}

// ppssppTileOpensCard reports whether X on this tile opens the PPSSPP card.
func ppssppTileOpensCard(e emuEntry) bool {
	if e.Pinned || !ppssppManagedEnabled() {
		return false
	}
	p := ppssppTileName.Load()
	return p != nil && *p == e.Name
}

// ppssppTileXLabel is the X hint for the PSP tile ("" elsewhere), for the
// page's footer.
func ppssppTileXLabel(e emuEntry) string {
	if !ppssppTileOpensCard(e) {
		return ""
	}
	if p := ppssppTileAct.Load(); p != nil && *p != "" {
		return *p
	}
	return "PPSSPP"
}

// ppssppTileAction is what X on the PSP tile does first — the PPSSPP card's
// first choice (openPPSSPPCard) — for the tile's line, and the footer's word
// for it. The line said "1.20.3 available · X: PPSSPP builds", and a tester
// pressed A to install it, which only started the firmware's PPSSPP
// (2026-11-25, JH-FRF8NW): it names the install now.
func ppssppTileAction(st ppssppState, platform string) (action, short string) {
	if platform == "" {
		return "PPSSPP builds", "PPSSPP"
	}
	newest, installed := st.newest()
	switch {
	case !installed:
		return strings.TrimSpace("install PPSSPP " + st.LatestVersion), "Install"
	case ppssppUpdateOffered(st, newest) && st.LatestVersion == "":
		return "update JukaHub's PPSSPP", "Update"
	case ppssppUpdateOffered(st, newest):
		return "update to PPSSPP " + st.LatestVersion, "Update"
	}
	return "PPSSPP builds", "PPSSPP"
}

// ppssppUpdateOffered reports whether the card offers an update over newest,
// the newest build installed: a newer release that did not fail here.
func ppssppUpdateOffered(st ppssppState, newest ppssppBuild) bool {
	return st.LatestTag != "" && st.LatestTag != newest.Tag && st.Bad[st.LatestTag] == "" &&
		ppssppWorthOver(st.LatestTag, st.LatestVersion, newest)
}

// ppssppTileStart is what A on the handheld's PSP tile starts — the launcher of
// the PPSSPP that plays PSP games, and what it gets in place of a game — and
// whether that is PPSSPP's own menu (menu). Any other tile keeps its launcher.
//
// A tester's A on that tile ended in "PPSSPP didn't start … could not find
// setterm" (2026-11-25, JH-FRF8NW). The firmware's launch scripts are written
// for MainUI, which starts them with a game only: TrimUI's ends in
// `./PPSSPPSDL_gl "$*"`, and with no game "$*" is ONE empty argument. PPSSPP
// takes an argument that does not start with "-" for the game to boot, so it
// printed "File not found: " and quit with status 1 (setterm is the firmware
// SDL's harmless "setterm -cursor off"). The firmware's launcher gets
// ppssppMenuArg there now; JukaHub's own build, while PSP games use it — the
// PPSSPP the tile's line names — starts through its own script, which opens
// PPSSPP's menu by itself when it is given no game (ppssppLauncherScript).
func ppssppTileStart(e emuEntry, launcher string) (start string, args []string, menu bool) {
	if ppssppIsManagedLauncher(launcher) {
		return launcher, nil, true
	}
	if !ppssppTileOpensCard(e) {
		// A firmware PPSSPP launched from the tile with no managed build and
		// no card still needs a non-empty game argument: PPSSPP takes any
		// argument that does not start with "-" for the game to boot, and an
		// empty one (its "$*" with nothing given) makes it quit with
		// "File not found:". Hand it the menu argument so it opens its own
		// menu instead (JH-NH3ZCD).
		// Only PPSSPP reads it: another console's launcher takes it for a
		// game (JH-4BGXN8).
		if ppssppPSPName(e.Name) && launcherShellScript(launcher) && !retroArchLauncher(launcher) {
			return launcher, []string{ppssppMenuArg}, false
		}
		return launcher, nil, false
	}
	st := ppssppSnapshot()
	if b, ok := st.build(st.Active); ok && regularFile(b.script()) {
		return b.script(), nil, true
	}
	if !launcherShellScript(launcher) || retroArchLauncher(launcher) {
		// RetroArch's PPSSPP core behind the tile reads no option of
		// PPSSPP's, and RetroArch opens its own menu with no game.
		return launcher, nil, false
	}
	return launcher, []string{ppssppMenuArg}, true
}

// ppssppCardBody explains, in a paragraph, what the card's choices mean.
func ppssppCardBody(st ppssppState, fw ppssppFirmwareInfo, haveFw bool, untested bool) string {
	var b strings.Builder
	active, usingOurs := st.build(st.Active)
	switch {
	case usingOurs:
		b.WriteString("PSP games run JukaHub's " + active.label() + " (" + ppssppSourceName(active.Tag) + ") from JukaHub's data folder. ")
	case fw.Launcher != "":
		b.WriteString("PSP games run " + ppssppFirmwareLabel(fw) + ", the build on your card (" + filepath.Base(fw.Launcher) + "). ")
	case haveFw:
		b.WriteString("Your card has no PPSSPP launcher for PSP games. ")
	default:
		b.WriteString("PSP games run the PPSSPP on your card. ")
	}
	if usingOurs && ppssppBinaryCanResume(active.binary()) {
		b.WriteString("It saves a PSP game for a power off or a flat battery, and the game starts again exactly there. ")
	}
	b.WriteString("JukaHub keeps a newer PPSSPP of its own — JuggyMcNutty's PPSSPP 2.0 build for this model, or the TrimUI build packaged by minui-psp, whichever is newer — and updates it with the Emulator updates setting. ")
	b.WriteString("Both use the firmware's save folders, so saves and save states carry over either way, and if JukaHub's build does not start, the game opens in the firmware's PPSSPP instead.")
	if reason, alone := ppssppScreenAloneReason(); alone {
		b.WriteString(" PSP games get the screen to themselves: JukaHub closes while one plays and comes back when it ends (" + reason)
		if t, ok := parseReleaseTimestamp(st.ScreenAloneAt); ok && !t.Before(minSaneClock) {
			b.WriteString(", " + timeAgo(t))
		}
		b.WriteString("). In the game, PPSSPP's own menu (Menu) has Exit.")
	} else if IsTrimuiDevice() {
		b.WriteString(" PSP games stay beside JukaHub, so its in-game menu and Juka AI work in them; if PPSSPP draws under JukaHub's last frame, JukaHub clears that frame to show it. If the screen still stays black, the option below can give PSP games the screen to themselves.")
	}
	if untested {
		b.WriteString(" This model is untested with that build: if its buttons do not work in PPSSPP, use the in-game menu to quit and choose the firmware's PPSSPP here.")
	}
	if line := ppssppCheckLine(st); line != "" {
		b.WriteString(" " + line)
	}
	if usingOurs {
		if reason := ppssppFallbackReason(ppssppLastStatusLine(active)); reason != "" {
			b.WriteString(" Last launch opened in the firmware's PPSSPP: " + reason + ".")
		}
	}
	switch {
	case haveFw && fw.Stick == "" && fw.Launcher == "":
		b.WriteString(" With no firmware PPSSPP on this card, JukaHub's keeps PSP saves in its own folder.")
	case haveFw && fw.Stick == "":
		b.WriteString(" No firmware save folder was found yet — play a PSP game once with the firmware's PPSSPP so both can share it.")
	}
	return b.String()
}

// ppssppCheckLine says when the automatic check last read the release and what
// it found, so "did it look?" has an answer on the card ("" before any check).
func ppssppCheckLine(st ppssppState) string {
	t, ok := parseReleaseTimestamp(st.CheckedAt)
	if !ok || t.Before(minSaneClock) {
		return ""
	}
	line := "Last checked " + timeAgo(t)
	if st.LatestTag != "" {
		found := ppssppSourceName(st.LatestTag)
		if st.LatestVersion != "" {
			found = "PPSSPP " + st.LatestVersion + " (" + found + ")"
		}
		line += ": newest for this model is " + found
	}
	return line + "."
}

// ppssppInstallDetail names where the install button's build comes from.
func ppssppInstallDetail(latestTag string) string {
	if ppssppIsResumeTag(latestTag) {
		return "JukaHub's own save-on-request build (1.20.3)"
	}
	if ppssppIsOwnTag(latestTag) {
		return "JuggyMcNutty's PPSSPP 2.0 build for the PowerVR handhelds"
	}
	return "The TrimUI build from minui-psp"
}

// openPPSSPPCard opens the PPSSPP card for the PSP tile (main thread).
func openPPSSPPCard(e emuEntry) {
	st := ppssppSnapshot()
	fw, haveFw := ppssppFirmwareCached()
	platform, untested := ppssppPlatform()
	newest, installed := st.newest()
	_, usingOurs := st.build(st.Active)
	tile := e.Name
	var options []recoveryOption

	switch {
	case platform == "":
		options = append(options, recoveryOption{icon: "info", title: "No JukaHub build for this model",
			detail: "minui-psp publishes PPSSPP for the Smart Pro, the Brick and the Smart Pro S; JukaHub builds its own for the Smart Pro and the Brick", disabled: true})
	case !installed:
		title := "Install PPSSPP"
		if st.LatestVersion != "" {
			title += " " + st.LatestVersion
		}
		options = append(options, recoveryOption{icon: "download", title: title + " for PSP games",
			detail: ppssppInstallDetail(st.LatestTag) + " · uses your saves · the firmware's PPSSPP stays",
			run:    func(*Config) { recoveryCardClose(); ppssppStartInstall(tile, true) }})
	case ppssppUpdateOffered(st, newest):
		title := "Update JukaHub's PPSSPP"
		if st.LatestVersion != "" {
			title = "Update to PPSSPP " + st.LatestVersion
		}
		options = append(options, recoveryOption{icon: "update", title: title,
			detail: ppssppSourceName(st.LatestTag) + " · " + newest.label() + " is kept as the way back",
			run:    func(*Config) { recoveryCardClose(); ppssppStartInstall(tile, false) }})
	default:
		options = append(options, recoveryOption{icon: "refresh", title: "Check for a newer PPSSPP",
			detail: "Installed: " + newest.label() + " (" + ppssppSourceName(newest.Tag) + ")",
			run:    func(*Config) { recoveryCardClose(); ppssppStartInstall(tile, false) }})
	}

	// Universal resume (instantresume.go): only JukaHub's own build can be
	// asked to save a PSP game for a power off or a flat battery.
	if platform == ppssppOwnPlatform && !ppssppActiveCanResume(st) {
		options = append(options, recoveryOption{icon: "download", title: "Resume PSP games after a power off",
			detail: "Installs JukaHub's own save-on-request PPSSPP build, which can save the game for a power off or a flat battery · uses your saves",
			run:    func(*Config) { recoveryCardClose(); ppssppStartInstallFrom(tile, true, true) }})
	}

	if prev, ok := ppssppGoBackTarget(st); ok {
		active, _ := st.build(st.Active)
		title := "Go back to the previous build"
		if prev.Tag == st.RolledBack {
			// The build the user went back from: choosing it is going forward.
			title = "Use " + prev.label() + " again"
		}
		options = append(options, recoveryOption{icon: "history", title: title,
			detail: prev.label() + " (" + ppssppSourceName(prev.Tag) + ") · " + active.label() + " stays installed and is not switched back to by itself",
			run:    func(*Config) { recoveryCardClose(); ppssppStartGoBack(prev.Tag) }})
	}

	switch {
	case usingOurs:
		title := "Use the firmware's PPSSPP"
		if fw.Version != "" {
			title += " " + fw.Version
		}
		detail := "JukaHub's build stays installed"
		if fw.Launcher != "" {
			detail = "PSP games go back to " + filepath.Base(fw.Launcher) + " · " + detail
		}
		options = append(options, recoveryOption{icon: "restore", title: title,
			detail: detail, run: func(*Config) { recoveryCardClose(); ppssppStartSwitch(false) }})
	case installed:
		options = append(options, recoveryOption{icon: "check", title: "Use JukaHub's " + newest.label() + " for PSP games",
			detail: "Saves are shared · the firmware's PPSSPP takes over if it does not start",
			run:    func(*Config) { recoveryCardClose(); ppssppStartSwitch(true) }})
	}

	// Where PSP games play: beside JukaHub, or with the panel to themselves
	// (ppsspp_picture.go, hakux_handoff.go).
	if _, alone := ppssppScreenAloneReason(); alone {
		options = append(options, recoveryOption{icon: "restore", title: "Play PSP games beside JukaHub again",
			detail: "JukaHub's in-game menu, sleep and hotkeys work in them · if the picture stays black, you can give them the screen to themselves here",
			run:    func(*Config) { recoveryCardClose(); ppssppStartScreenMode(false) }})
	} else if IsTrimuiDevice() {
		options = append(options, recoveryOption{icon: "gamepad", title: "Give PSP games the screen to themselves",
			detail: "JukaHub closes while one plays and comes back after · for a picture that stays black",
			run:    func(*Config) { recoveryCardClose(); ppssppStartScreenMode(true) }})
	}

	if installed {
		options = append(options, ppssppRAOption(st))
	}

	if installed && !usingOurs {
		options = append(options, recoveryOption{icon: "trash", title: "Remove JukaHub's PPSSPP",
			detail: "Frees the space its builds take · saves stay in the firmware's folders",
			run:    func(*Config) { recoveryCardClose(); ppssppStartRemove() }})
	}

	if emuCoreInstallSupported() && emuCoreForEntry(e) != "" {
		entry := e
		options = append(options, recoveryOption{icon: "gamepad", title: "RetroArch's PPSSPP core",
			detail: "Install or update the libretro core RetroArch plays PSP games with",
			run:    func(*Config) { recoveryCardClose(); startEmulatorInstall(entry) }})
	}

	recoveryCardShow(recoveryCardSpec{
		title:    "PPSSPP",
		subtitle: ppssppTileLine(st, fw, haveFw, platform),
		icon:     "gamepad",
		body:     ppssppCardBody(st, fw, haveFw, untested),
		options:  options,
	})
	PlayActivateSound()
}

// ppssppStartInstall installs (or updates to) the newest release off the event
// thread, through the install bar. use is the first install's promise: PSP
// games switch to it. An update switches by the automatic rule — when the user
// chose JukaHub's PPSSPP, already plays a JukaHub build, or the new build is
// newer than the firmware's.
func ppssppStartInstall(tile string, use bool) {
	ppssppStartInstallFrom(tile, use, false)
}

// ppssppStartInstallFrom is ppssppStartInstall; own installs JukaHub's own
// build whatever ppssppPickRelease would choose — the card's "Resume PSP
// games after a power off" (ppsspp_resume.go) — and only one whose notes say
// it takes the save request. Once installed, a later check keeps it on a tie
// (ppssppPickRelease prefers the build installed).
func ppssppStartInstallFrom(tile string, use, own bool) {
	platform, _ := ppssppPlatform()
	if own && platform != ppssppOwnPlatform {
		ShowToast("JukaHub builds its own PPSSPP for the Smart Pro and the Brick only", ToastKindInfo)
		return
	}
	if platform == "" {
		ShowToast("No PPSSPP build is published for this model", ToastKindInfo)
		return
	}
	if !IsOnline() {
		ShowToast("No internet connection — connect to install PPSSPP", ToastKindWarning)
		return
	}
	if !tryBeginPatchOp() {
		ShowToast("An update is already running", ToastKindInfo)
		return
	}
	installBarBeginLabelled("PPSSPP", "Installing PPSSPP for PSP games")
	installBarPhase(installPhaseResolving)
	emuSetInstalling(tile)
	go func() {
		defer endPatchOp()
		defer emuSetInstalling("")
		// The timeout derives from the card's run token, so a cancel from the
		// install card or the activity strip stops the transfer.
		ctx, cancel := context.WithTimeout(installBarRunContext(), 45*time.Minute)
		defer cancel()
		client := newEmulatorUpdateClient()
		var rel ppssppRelease
		var err error
		if own {
			// The card's "Resume PSP games after a power off": install a build
			// whose notes name save-on-request. JukaHub's 2.0 build does not take
			// the request yet, so its 1.20.3 save-on-request build stands in.
			rel, err = ppssppFetchResumeInstallRelease(ctx, client)
		} else {
			rel, err = ppssppFetchRelease(ctx, client)
		}
		if err != nil {
			installBarFail(installCardDetail(emuFriendlyError(err)))
			ShowToast("PPSSPP: "+emuFriendlyError(err), ToastKindError)
			return
		}
		ppssppRecordLatest(rel)
		ppssppStampCheck(time.Now())
		fw := ppssppDetectFirmwareNow()
		st := ppssppSnapshot()
		build, current := st.newest()
		current = current && build.Tag == rel.Tag && regularFile(build.binary()) && regularFile(build.script())
		if !current {
			build, err = ppssppInstall(ctx, emuWinClient(), rel, platform, fw, emuInstallBarReport)
			if err != nil {
				installBarFail(installCardDetail(emuFriendlyError(err)))
				ShowToast("PPSSPP: "+emuFriendlyError(err), ToastKindError)
				return
			}
			trophyEvent(tkEmuInstall) // a new build; "already the newest" installs nothing
		}
		installBarPhase(installPhaseDone)
		installBarDone()
		invalidateEmulatorCache()

		st = ppssppSnapshot()
		// A check or an update switches by the automatic rule, and never to a
		// build whose launcher already reported that it does not start or that
		// the user went back from; only the first install, asked for in so many
		// words, switches regardless.
		switchNow := use || (build.usable(st) && build.Tag != st.RolledBack && ppssppShouldSwitch(st, build, fw.Version, ppssppUserPinnedNow()))
		if _, active := st.build(st.Active); active && st.Active == build.Tag {
			switchNow = false
		}
		if switchNow {
			choice := ppssppChoiceAuto
			if use {
				choice = ppssppChoiceJukaHub
			}
			if _, err := ppssppSwitchToBuild(build.Tag, choice, fw); err != nil {
				ShowToast(build.label()+" is installed, but PSP games could not be switched to it: "+err.Error(), ToastKindWarning)
				return
			}
			invalidateEmulatorCache()
		}
		PlaySuccessSound()
		st = ppssppSnapshot()
		kept := ppssppFirmwareLabel(fw)
		if a, ok := st.build(st.Active); ok {
			kept = a.label() // a JukaHub build the user went back to, say
		}
		switch {
		case current && st.Active == build.Tag && !switchNow:
			ShowToast(build.label()+" is the newest build, and PSP games use it", ToastKindSuccess)
		case current && st.Active == build.Tag:
			ShowToast(build.label()+" is the newest build · PSP games use it now", ToastKindSuccess)
		case current:
			ShowToast(build.label()+" is the newest build · PSP games keep "+kept, ToastKindInfo)
		case st.Active == build.Tag:
			ShowToast("PSP games now use "+build.label()+" · saves are shared with the firmware's PPSSPP", ToastKindSuccess)
		default:
			ShowToast(build.label()+" installed · PSP games keep "+kept+" until you switch", ToastKindSuccess)
		}
	}()
}

// ppssppStartSwitch is the card's "Use JukaHub's PPSSPP" / "Use the firmware's
// PPSSPP". It rewrites a launcher and the launcher file, so it waits for any
// install to finish rather than racing it.
func ppssppStartSwitch(useJukaHub bool) {
	if !tryBeginPatchOp() {
		ShowToast("An update is running — try again when it finishes", ToastKindInfo)
		return
	}
	go func() {
		defer endPatchOp()
		fw := ppssppDetectFirmwareNow()
		if useJukaHub {
			b, err := ppssppSwitchToBuild("", ppssppChoiceJukaHub, fw)
			if err != nil {
				ShowToast("PPSSPP: "+err.Error(), ToastKindError)
				return
			}
			invalidateEmulatorCache()
			PlaySuccessSound()
			ShowToast("PSP games now use JukaHub's "+b.label()+" · saves are shared with the firmware's PPSSPP", ToastKindSuccess)
			return
		}
		if err := ppssppSwitchToFirmware(ppssppChoiceFirmware); err != nil {
			ShowToast("PPSSPP: "+err.Error(), ToastKindError)
			return
		}
		invalidateEmulatorCache()
		PlaySuccessSound()
		ShowToast("PSP games use "+ppssppFirmwareLabel(fw)+" again · JukaHub's build stays installed", ToastKindSuccess)
	}()
}

// ppssppStartScreenMode is the card's "Give PSP games the screen to themselves"
// (alone) and "Play PSP games beside JukaHub again". Off the event thread: it
// writes the PPSSPP state.
func ppssppStartScreenMode(alone bool) {
	go func() {
		reason := ""
		if alone {
			reason = "you chose it on the PPSSPP card"
		}
		if err := ppssppSetScreenAlone(reason, false); err != nil {
			ShowToast("PPSSPP: "+err.Error(), ToastKindError)
			return
		}
		PlaySuccessSound()
		if alone {
			ShowToast("PSP games get the screen to themselves · JukaHub closes while one plays and comes back after", ToastKindSuccess)
			return
		}
		ShowToast("PSP games play beside JukaHub again · its in-game menu and sleep work in them", ToastKindSuccess)
	}()
}

// ppssppStartGoBack is the card's "Go back to the previous build": a launcher
// and the launcher file are rewritten, so it waits for any install to finish.
func ppssppStartGoBack(tag string) {
	if !tryBeginPatchOp() {
		ShowToast("An update is running — try again when it finishes", ToastKindInfo)
		return
	}
	go func() {
		defer endPatchOp()
		fw := ppssppDetectFirmwareNow()
		from, to, err := ppssppGoBack(tag, fw)
		if err != nil {
			ShowToast("PPSSPP: "+err.Error(), ToastKindError)
			return
		}
		invalidateEmulatorCache()
		PlaySuccessSound()
		ShowToast("PSP games use "+to.label()+" again · "+from.label()+" stays installed — choose it here to go forward", ToastKindSuccess)
	}()
}

// ppssppStartRemove is the card's "Remove JukaHub's PPSSPP", off the event
// thread (removing a build is thousands of files on the card).
func ppssppStartRemove() {
	if !tryBeginPatchOp() {
		ShowToast("An update is running — try again when it finishes", ToastKindInfo)
		return
	}
	go func() {
		defer endPatchOp()
		removed, kept, err := ppssppRemoveBuilds()
		invalidateEmulatorCache()
		switch {
		case err != nil:
			ShowToast("PPSSPP: "+err.Error(), ToastKindError)
		case len(kept) > 0:
			ShowToast(fmt.Sprintf("Removed %s · kept %s: a folder still holds saves or a mount — restart and try again",
				pluralizeCount(removed, "build", "builds"), strings.Join(kept, ", ")), ToastKindWarning)
		default:
			PlaySuccessSound()
			ShowToast("JukaHub's PPSSPP removed · PSP games use the firmware's PPSSPP", ToastKindSuccess)
		}
	}()
}
