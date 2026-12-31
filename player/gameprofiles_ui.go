package main

// gameprofiles_ui.go — the Game Profiles overlay.
//
// The panel is the launcher half of gameprofiles.go: it lists every valid
// profile, shows exactly why one is unavailable, launches with A, exports a
// shareable file with X, and rescans import/local with Y. It is reachable from
// Start → Game Profiles and from the pinned row at the top of Emulators.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

type gameProfilePanelState struct {
	open      bool
	cursor    int
	scroll    int
	returnEmu bool
	// offerID is the Android profile whose A found no AndroidRT: its row
	// offers "Install and play" (A again) until the cursor moves or B.
	offerID string
}

var gpPanel gameProfilePanelState

// gameProfilePanelStartingID is the profile a background start from this
// panel is still staging (gameProfilePanelStart); render thread only. It
// outlives a closed panel, so no second game stages beside it on a 1 GB
// handheld.
var gameProfilePanelStartingID string

// gameProfileRowHit maps a click back to a loaded profile index. Only touched
// on the render/event thread.
type gameProfileRowHit struct {
	index int
	rect  sdl.Rect
}

var gameProfileRowHits []gameProfileRowHit
var gameProfilePanelRect sdl.Rect

// openGameProfilePanel shows the overlay and rebuilds the catalog. When
// returnEmu is true, closing returns to the Emulators list.
func openGameProfilePanel(returnEmu bool) {
	qs.open = false
	toolsPanel.open = false
	emuPanel.open = false
	raPanel.open = false
	gpPanel = gameProfilePanelState{open: true, returnEmu: returnEmu}
	gameProfilePanelRect = sdl.Rect{}
	gameProfileRowHits = nil
	invalidateGameProfileCache()
	entries := gameProfileEntries()
	if n := len(entries); n == 0 {
		logDebug("gameprofiles", "panel opened with no profiles (folder %s)", gameProfilesImportDir())
	}
	PlayActivateSound()
}

func closeGameProfilePanel() {
	if !gpPanel.open {
		return
	}
	if restoreLibraryFromHandoff() {
		gpPanel = gameProfilePanelState{}
		gameProfilePanelRect = sdl.Rect{}
		gameProfileRowHits = nil
		PlayBackSound()
		return
	}
	returnEmu := gpPanel.returnEmu
	gpPanel = gameProfilePanelState{}
	gameProfilePanelRect = sdl.Rect{}
	gameProfileRowHits = nil
	if returnEmu {
		// The emulator cursor and cache were left intact while profiles were on
		// top, so B lands exactly where the user left the list.
		emuPanel.open = true
		emuPanelRect = sdl.Rect{}
		emuRowHits = nil
	}
	PlayBackSound()
}

func gameProfilePanelMove(delta int) {
	entries := gameProfileEntries()
	if len(entries) == 0 {
		return
	}
	gpPanel.offerID = ""
	gpPanel.cursor += delta
	if gpPanel.cursor < 0 {
		gpPanel.cursor = len(entries) - 1
	}
	if gpPanel.cursor >= len(entries) {
		gpPanel.cursor = 0
	}
	PlayNavSound()
}

// gameProfilePanelActivate is A on a row. A Wine profile starts here: its
// launch reads the settings it needs on this thread and continues on a
// goroutine of its own (launchWineProfile, wineStart). Every other runtime
// starts in the background like the Games Library's Play
// (gameProfilePanelStart): resolving the profile, triaging and staging an APK
// and starting the process take seconds on the handheld. An Android profile on
// a device that could run AndroidRT but has none offers the one-press install
// first.
func gameProfilePanelActivate() {
	entries := gameProfileEntries()
	if len(entries) == 0 {
		ShowToast("No game profiles yet — drop JSON into "+gameProfilesImportDir(), ToastKindInfo)
		return
	}
	if gpPanel.cursor < 0 || gpPanel.cursor >= len(entries) {
		return
	}
	entry := entries[gpPanel.cursor]
	id, title := entry.Profile.ID, entry.Profile.Title
	if gpPanel.offerID != "" && gpPanel.offerID == id {
		gameProfilePanelInstallAndPlay(id)
		return
	}
	gpPanel.offerID = ""
	if gameProfilePanelStartingID != "" {
		PlayNavSound()
		ShowToast("Another game is starting — wait a moment", ToastKindInfo)
		return
	}
	if pid := gameProfileRunningPID(id); pid > 0 {
		PlayNavSound()
		ShowToast(fmt.Sprintf("%s is already running (pid %d)", title, pid), ToastKindInfo)
		return
	}
	if gameProfilePanelStarting(entry) {
		PlayNavSound()
		ShowToast(title+" is already starting", ToastKindInfo)
		return
	}
	if entry.Profile.Runtime == gameRuntimeWine {
		if err := launchGameProfile(entry); err != nil {
			gameProfilePanelFailed(entry, err)
			return
		}
		gameProfilePanelLaunched(title)
		return
	}
	if entry.Profile.Runtime == gameRuntimeAndroidPak && androidRTSupported() && androidRuntimeMissingNow() {
		if androidRTInstalling() {
			PlayNavSound()
			ShowToast("AndroidRT is being installed — "+title+" can start once the install bar is done", ToastKindInfo)
			return
		}
		gpPanel.offerID = id
		PlayActivateSound()
		return
	}
	gameProfilePanelStart(entry)
}

// gameProfilePanelStarting reports a launch of entry under way: its start
// claim, or for a Wine profile the minutes Windows may spend preparing before
// the program runs (wineLaunchPhase).
func gameProfilePanelStarting(entry gameProfileEntry) bool {
	id := entry.Profile.ID
	if gameProfileStartingNow(id) {
		return true
	}
	return entry.Profile.Runtime == gameRuntimeWine && wineLaunchPhase("profile:"+id) != ""
}

// gameProfilePanelStart starts a profile in the background, the way the Games
// Library starts an Android game (launchAndroidLibraryGame). The start is
// claimed here, before the background work, so no other Play (here, the
// library's or the APK Store's) starts the game a second time while this one
// stages it, and the row says "Starting…" meanwhile; the time-lapse settings
// are read here too: the launch goroutine must not read the config. The panel
// stays up until the answer: a game that started closes it, one that did not
// opens the launch-failure dialog.
func gameProfilePanelStart(entry gameProfileEntry) {
	// The same pre-launch notice the APK Store's Play shows: an APK AndroidRT
	// can start but cannot show says what it needs, and where the content
	// plays instead, before the start is claimed.
	if apkStoreLaunchAsk(appConfig, entry.Profile, func() { gameProfilePanelStartAnyway(entry, false) }) {
		return
	}
	gameProfilePanelStartAnyway(entry, false)
}

// gameProfilePanelStartAnyway starts a profile in the background, once the
// pre-launch notice (if any) has been acknowledged. memAnyway is the failure
// card's "Launch anyway" (launchMemoryRetry): this start alone may skip the
// AndroidPak memory pre-flight.
func gameProfilePanelStartAnyway(entry gameProfileEntry, memAnyway bool) {
	id, title := entry.Profile.ID, entry.Profile.Title
	if !gameProfileClaimStart(id) {
		PlayNavSound()
		ShowToast(title+" is already starting", ToastKindInfo)
		return
	}
	tl := timelapseSettingsFor(appConfig)
	gameProfilePanelStartingID = id
	PlayActivateSound()
	go func() {
		err := func() error {
			// Released once the game has started (its PID is recorded by
			// then, and the running check takes over) or the start failed.
			defer gameProfileReleaseStart(id)
			return launchGameProfileClaimed(entry, tl, memAnyway)
		}()
		tbxPost(func() {
			if gameProfilePanelStartingID == id {
				gameProfilePanelStartingID = ""
			}
			if err != nil {
				gameProfilePanelFailed(entry, err)
				return
			}
			gameProfilePanelLaunched(title)
		})
	}()
}

// gameProfilePanelLaunched closes the panel behind a game that started.
func gameProfilePanelLaunched(title string) {
	gpPanel.open = false
	gpPanel.offerID = ""
	gameProfilePanelRect = sdl.Rect{}
	gameProfileRowHits = nil
	PlaySuccessSound()
	ShowToast("Launching "+title, ToastKindSuccess)
}

// gameProfilePanelFailed opens the launch-failure dialog, with the profile's
// log when there is one.
func gameProfilePanelFailed(entry gameProfileEntry, err error) {
	logWarn("gameprofiles", "launch %s failed: %v", entry.Profile.ID, err)
	logPath := filepath.Join(gameProfilesLogsDir(), entry.Profile.ID+".log")
	if _, statErr := os.Stat(logPath); statErr != nil {
		logPath = ""
	}
	PlayErrorSound()
	// A launch refused for memory is not a dead end: the card's Launch anyway
	// starts the same profile with the check skipped (androidpak.go). The
	// pre-launch notice it already acknowledged is not asked again.
	showLaunchFailureDialogRetry(entry.Profile.Title, err, logPath,
		launchMemoryRetry(err, func() { gameProfilePanelStartAnyway(entry, true) }))
}

// gameProfilePanelInstallAndPlay is A on the "Install and play" offer:
// AndroidRT is installed from JukaHub's releases on the install bar, and the
// game starts when it is in — only if the panel is still up (someone who
// left meanwhile gets the install's toast, not a game starting).
func gameProfilePanelInstallAndPlay(id string) {
	gpPanel.offerID = ""
	androidRTStartInstall(func(err error) {
		if err != nil || !gpPanel.open {
			return
		}
		for _, entry := range gameProfileEntries() {
			if entry.Profile.ID == id {
				gameProfilePanelStart(entry)
				return
			}
		}
	})
}

func gameProfilePanelExport() {
	entries := gameProfileEntries()
	if len(entries) == 0 || gpPanel.cursor < 0 || gpPanel.cursor >= len(entries) {
		ShowToast("No profile selected", ToastKindWarning)
		return
	}
	entry := entries[gpPanel.cursor]
	path, err := exportGameProfile(entry)
	if err != nil {
		ShowToast("Export failed: "+err.Error(), ToastKindError)
		return
	}
	PlaySuccessSound()
	ShowToast("Exported "+entry.Profile.Title+" to "+path, ToastKindSuccess)
}

// gameProfilePanelBack is B: it takes an "Install and play" offer back, or
// closes the panel.
func gameProfilePanelBack() {
	if gpPanel.offerID != "" {
		gpPanel.offerID = ""
		PlayBackSound()
		return
	}
	closeGameProfilePanel()
}

func gameProfilePanelRescan() {
	gpPanel.offerID = ""
	invalidateGameProfileCache()
	entries := gameProfileEntries()
	if gpPanel.cursor >= len(entries) {
		gpPanel.cursor = len(entries) - 1
	}
	if gpPanel.cursor < 0 {
		gpPanel.cursor = 0
	}
	ready := 0
	for _, entry := range entries {
		if entry.ready() {
			ready++
		}
	}
	ShowToast("Rescanned "+pluralizeCount(len(entries), "profile", "profiles")+fmt.Sprintf(" · %d ready", ready), ToastKindInfo)
	PlayNavSound()
}

// ctrlGameProfiles is called from the controller overlay priority chain.
func ctrlGameProfiles(e *sdl.ControllerButtonEvent, config *Config) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		gameProfilePanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		gameProfilePanelMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		gameProfilePanelActivate()
	case sdl.CONTROLLER_BUTTON_X:
		gameProfilePanelExport()
	case sdl.CONTROLLER_BUTTON_Y:
		gameProfilePanelRescan()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		gameProfilePanelBack()
	}
	return true
}

// handleGameProfileKey processes keyboard input while the panel is open and
// consumes every key so the scene underneath never reacts behind it.
func handleGameProfileKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !gpPanel.open {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		gameProfilePanelMove(-1)
	case sdl.K_DOWN:
		gameProfilePanelMove(1)
	case sdl.K_RETURN, sdl.K_SPACE:
		gameProfilePanelActivate()
	case sdl.K_x:
		gameProfilePanelExport()
	case sdl.K_y, sdl.K_r:
		gameProfilePanelRescan()
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		gameProfilePanelBack()
	}
	return true
}

// handleGameProfileMouse activates a clicked row or closes the panel on a
// click outside it. Returns true when the click was consumed.
func handleGameProfileMouse(mx, my int32, config *Config) bool {
	if !gpPanel.open {
		return false
	}
	for _, hit := range gameProfileRowHits {
		if pointInRect(mx, my, hit.rect) {
			gpPanel.cursor = hit.index
			gameProfilePanelActivate()
			return true
		}
	}
	if gameProfilePanelRect.W > 0 && pointInRect(mx, my, gameProfilePanelRect) {
		return true
	}
	closeGameProfilePanel()
	return true
}

func gameProfileStatus(entry gameProfileEntry) (string, sdl.Color) {
	if pid := gameProfileRunningPID(entry.Profile.ID); pid > 0 {
		return "Running", accentColor
	}
	if gameProfilePanelStarting(entry) {
		return "Starting…", accentColor
	}
	if gpPanel.offerID != "" && gpPanel.offerID == entry.Profile.ID {
		return "Needs AndroidRT", ColorToastWarn
	}
	if !entry.ready() {
		return "Unavailable", ColorToastError
	}
	return "Ready", ColorToastSuccess
}

func gameProfileSummary(entries []gameProfileEntry, issues int) string {
	ready := 0
	for _, entry := range entries {
		if entry.ready() {
			ready++
		}
	}
	parts := []string{pluralizeCount(len(entries), "profile", "profiles"), fmt.Sprintf("%d ready", ready)}
	if unavailable := len(entries) - ready; unavailable > 0 {
		parts = append(parts, fmt.Sprintf("%d unavailable", unavailable))
	}
	if issues > 0 {
		parts = append(parts, pluralizeCount(issues, "file issue", "file issues"))
	}
	return strings.Join(parts, " · ")
}

// gameProfileDetailLine is the second row line: runtime, executable, source
// and the tested firmware, or the exact reason the profile cannot launch.
func gameProfileDetailLine(entry gameProfileEntry) string {
	if gpPanel.offerID != "" && gpPanel.offerID == entry.Profile.ID {
		return "No AndroidRT yet · it installs from JukaHub's releases (a few MB), then the game starts"
	}
	if entry.Issue != "" {
		return entry.Issue
	}
	parts := []string{gameProfileRuntimeLabel(entry.Profile.Runtime), filepath.ToSlash(entry.Profile.Executable)}
	if entry.Profile.TestedFirmware != "" {
		parts = append(parts, "tested on "+entry.Profile.TestedFirmware)
	}
	switch entry.Source {
	case "local":
		parts = append(parts, "local override")
	case "import":
		parts = append(parts, "imported")
	}
	if entry.Profile.Notes != "" {
		parts = append(parts, entry.Profile.Notes)
	}
	return strings.Join(parts, " · ")
}

// renderGameProfilesPanel draws the modal launcher list. Rows that do not fit
// are scrolled with the cursor.
func renderGameProfilesPanel(renderer *sdl.Renderer, config *Config) {
	if !gpPanel.open || renderer == nil {
		return
	}
	entries := gameProfileEntries()
	issues := len(gameProfileIssues())
	if gpPanel.cursor >= len(entries) {
		gpPanel.cursor = len(entries) - 1
	}
	if gpPanel.cursor < 0 {
		gpPanel.cursor = 0
	}

	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if medium == nil {
		medium = font
	}
	smallH := int32(font.Height())
	medH := int32(medium.Height())

	const padX = OverlayPadX
	rowH := 8 + medH + 4 + smallH + 8

	// The title band is the shared page header, built before the card is sized so
	// the panel and the bar that fills it measure the same height.
	header := UIPanelHeader("Game Profiles", gameProfileSummary(entries, issues), "settings")
	headerH := UIPanelHeaderBand(config, header, 14)
	footerH := 20 + smallH

	panelW := int32(880)
	if panelW > screenWidth-48 {
		panelW = screenWidth - 48
	}
	var visible int32
	var bodyH int32
	if len(entries) == 0 {
		bodyH = 18 + medH + 4 + smallH + 4 + smallH + 4 + smallH + 18
	} else {
		maxRows := (screenHeight - 40 - headerH - footerH) / rowH
		if maxRows < 3 {
			maxRows = 3
		}
		visible = int32(len(entries))
		if visible > maxRows {
			visible = maxRows
		}
		bodyH = visible * rowH
	}
	panelH := headerH + bodyH + footerH
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	gameProfilePanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}

	if len(entries) > 0 {
		// Keep the cursor inside the visible window.
		if gpPanel.cursor < gpPanel.scroll {
			gpPanel.scroll = gpPanel.cursor
		}
		if gpPanel.cursor >= gpPanel.scroll+int(visible) {
			gpPanel.scroll = gpPanel.cursor - int(visible) + 1
		}
		if gpPanel.scroll > len(entries)-int(visible) {
			gpPanel.scroll = len(entries) - int(visible)
		}
		if gpPanel.scroll < 0 {
			gpPanel.scroll = 0
		}
	} else {
		gpPanel.scroll = 0
	}

	drawOverlayScrim(renderer)

	drawOverlayCard(renderer, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)

	header = overlayHeaderOnCard(header, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	UIPageHeaderDraw(renderer, config, header)

	if len(entries) == 0 {
		gameProfileRowHits = nil
		y := panelY + headerH
		renderText(renderer, config, medium, "No profiles yet", ColorTextPrimary(), panelX+padX, y)
		y += medH + 4
		renderText(renderer, config, font, "Drop a profile JSON into:", ColorTextSecondary(), panelX+padX, y)
		y += smallH + 4
		renderText(renderer, config, font, ellipsize(font, gameProfilesImportDir(), panelW-2*padX),
			accentColor, panelX+padX, y)
		y += smallH + 4
		renderText(renderer, config, font, hintSentence("then press %s to rescan.", "Y", "Rescan"), ColorTextTertiary(), panelX+padX, y)
	} else {
		focusColor := installHighlight()
		rowW := panelW - 2*padX
		gameProfileRowHits = make([]gameProfileRowHit, 0, visible)
		for i := int32(0); i < visible; i++ {
			idx := gpPanel.scroll + int(i)
			entry := entries[idx]
			y := panelY + headerH + i*rowH
			r := sdl.Rect{X: panelX + padX, Y: y, W: rowW, H: rowH - 8}
			gameProfileRowHits = append(gameProfileRowHits, gameProfileRowHit{index: idx, rect: r})

			focused := idx == gpPanel.cursor
			rowBg := WithAlpha(ColorSurfaceRow, 190)
			if focused {
				rowBg = WithAlpha(focusColor, 46)
			}
			fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, rowBg)
			if focused {
				strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, 1, focusColor)
			}

			renderText(renderer, config, medium, entry.Profile.Title, ColorTextPrimary(), r.X+16, r.Y+8)
			label, labelColor := gameProfileStatus(entry)
			lw, _, _ := measureUIText(font, label)
			renderText(renderer, config, font, label, labelColor, r.X+r.W-16-int32(lw), r.Y+8+(medH-smallH)/2)

			detail := gameProfileDetailLine(entry)
			detailColor := ColorTextTertiary()
			switch {
			case gpPanel.offerID != "" && gpPanel.offerID == entry.Profile.ID:
				detailColor = ColorToastWarn
			case !entry.ready():
				detailColor = ColorToastError
			}
			renderText(renderer, config, font, ellipsize(font, detail, r.W-32),
				detailColor, r.X+16, r.Y+8+medH+4)
		}
	}

	backLabel := "Back"
	if gpPanel.returnEmu {
		backLabel = "Emulators"
	}
	var hint string
	switch {
	case len(entries) == 0:
		hint = hintLine(FooterHint{"Y", "Rescan"}, FooterHint{"B", backLabel})
	case gpPanel.offerID != "":
		hint = hintLine(FooterHint{"A", "Install and play"}, FooterHint{"B", "Not now"})
	default:
		hint = hintLine(FooterHint{"A", "Launch"}, FooterHint{"X", "Export"},
			FooterHint{"Y", "Rescan"}, FooterHint{"B", backLabel})
	}
	renderText(renderer, config, font, hint, ColorTextSecondary(), panelX+padX, panelY+panelH-footerH+8)
}
