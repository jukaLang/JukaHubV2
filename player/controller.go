package main

import (
	"github.com/veandco/go-sdl2/sdl"
)

// ──────────────────────────────────────────────────────────────────────
// Controller Input — Xbox 360 / Trimui Smart Pro D-pad routing
//
// Button mapping (Xbox 360 → SDL):
//   A (bottom)     → CONTROLLER_BUTTON_A         → Select / confirm
//   B (right)      → CONTROLLER_BUTTON_B         → Back / cancel
//   X (left)       → CONTROLLER_BUTTON_X         → Secondary action
//   Y (top)        → CONTROLLER_BUTTON_Y         → Create / tertiary
//   D-pad          → CONTROLLER_BUTTON_DPAD_*    → Navigate
//   L1 / R1        → LEFTSHOULDER / RIGHTSHOULDER → Scene switch / tab / page
//   Start           → CONTROLLER_BUTTON_START     → Open start menu / pause
//   Back            → CONTROLLER_BUTTON_BACK      → Settings / menu
//   Left stick     → CONTROLLERAXISMOTION        → Navigate (deadzone)
// ──────────────────────────────────────────────────────────────────────

// handleControllerEvent routes all controller button events to overlays and scenes.
// Returns true if consumed.
func handleControllerEvent(e *sdl.ControllerButtonEvent, config *Config) bool {
	// A Multiplayer guest playing on the host's game: the buttons are the
	// game's, not this menu's (multiplayerTick sends them).
	if multiplayerCapturing() {
		return true
	}
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}

	// A ringing alarm is above everything, including the enlarged QR code: it
	// owns the pad until it is snoozed or dismissed.
	if alarmHandleController(e) {
		return true
	}

	// An enlarged QR code sits above every panel: any button dismisses it, and
	// nothing underneath may react to the press that does.
	if ctrlQRZoom(e) {
		return true
	}

	// The active control profile (inmap_runtime.go) comes next: it rewrites a
	// press into a fresh queued one, runs a named action, or holds it back for
	// a hold, a double tap or a chord (and the Select + R1 profile switch).
	// Its own queued presses come back through here untouched.
	if inmapHandleButtonDown(e, config) {
		return true
	}

	// The Start menu floats above the scene it was opened from, so it takes the
	// pad before the scene and its elements see anything.
	if tb.startOpen {
		return ctrlStartMenu(e, config)
	}
	// "Who is playing?" floats above every screen while it is up (profiles_ui.go).
	if profilesPickerController(e, config) {
		return true
	}

	// ── Overlay priority (highest to lowest) ──
	// The podcast library is modal, but its feed keyboard takes the pad first.
	if podPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlPodcastPanel(e, config)
	}
	// The LED style panel is modal too, and owns the pad while it is open.
	if ledPanel.open {
		return ctrlLEDPanel(e, config)
	}
	// The IPStream library is modal: nothing underneath may react. Its Find
	// keyboard, when it is up, owns the pad.
	if ipPanelOpen {
		if virtualKeyboardActive {
			return false
		}
		return ctrlIPPanel(e, config)
	}
	// The process list is modal: nothing underneath may react while it is open.
	if processPanel.open {
		return ctrlProcessPanel(e, config)
	}
	// The memory panel is modal, but its value keyboard takes the pad first.
	if memPanel.open {
		return ctrlMemPanel(e, config)
	}
	// The text editor is modal too, and its line keyboard takes the pad first.
	if fileEditor.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlFileEditor(e, config)
	}
	// Update prompt is the topmost modal.
	if updatePrompt.open {
		return ctrlUpdatePrompt(e, config)
	}
	// The browser's link picker is modal while it is open.
	if browserLinkPanel.open {
		return ctrlBrowserLinks(e, config)
	}
	// As is the picker that forgets one site's cookies.
	if browserCookiePanel.open {
		return ctrlBrowserCookies(e, config)
	}
	// And the saved-page picker, where A opens and X removes.
	if browserBookmarkPanel.open {
		return ctrlBrowserBookmarks(e, config)
	}
	if browserHistoryPanel.open {
		return ctrlBrowserHistory(e, config)
	}
	// And the browser's site-info sheet (connection, certificate, headers).
	if brwInfo.open {
		return brwInfoController(e, config)
	}
	// And the page's Dev tools sheet (network and console).
	if brwDev.open {
		return brwDevController(e, config)
	}
	// The Phone Companion QR card is modal, and B is how a phone closes it
	// after pairing: the phone's remote pushes a real B event.
	if companion.open {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			closeCompanionOverlay()
			PlayBackSound()
		case sdl.CONTROLLER_BUTTON_A:
			// A enlarges the pairing code so a phone can read it at arm's
			// length; B still closes the card.
			qrZoomOpenCard(companion.qr, "Phone Companion")
		case sdl.CONTROLLER_BUTTON_Y:
			companionRestart()
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			companionToggleAddress()
			PlayNavSound()
		}
		return true
	}
	// A picture sent from the phone is fullscreen and takes the pad.
	if castReceiverController(e, config) {
		return true
	}
	// A watched Screen Share takes the pad too: nothing behind it should move.
	if castWatchController(e, config) {
		return true
	}
	// Community hub is the topmost modal when open.
	if communityPanel.open {
		return ctrlCommunity(e, config)
	}
	if themeCommunityPanel.open {
		return ctrlThemeCommunity(e, config)
	}
	// Developer / power-user tools sit above the regular overlays.
	if powerTools.open {
		return ctrlPowerTools(e, config)
	}
	// Closest to mastery panel is modal.
	if raMasteryUI.open {
		return raMasteryPad(e)
	}
	// RetroAchievements is modal; the on-screen keyboard gets the controller
	// while a credential field is being typed.
	if raPanel.open && !virtualKeyboardActive {
		return ctrlRetroAchievements(e, config)
	}
	// Game Profiles is modal and sits above the panel that launched it.
	if gpPanel.open {
		return ctrlGameProfiles(e, config)
	}
	// Smart Pro Compatibility is modal in the same way.
	if cpPanel.open {
		return ctrlCompatPanel(e)
	}
	// Kept core builds is modal and sits above the Emulators page it opens
	// from, so its X cannot install anything behind it.
	if kbPanel.open {
		return ctrlCoreBuildsPanel(e)
	}
	// Windows Apps is modal in the same way.
	if winAppsPanel.open {
		return ctrlWindowsApps(e, config)
	}
	// Remote Cast panel is modal while open.
	if castPanel.open {
		return ctrlCastPanel(e, config)
	}
	// Audio settings are modal: the panel owns the d-pad while open, except
	// while its playlist-name keyboard is up. That keyboard needs the D-pad and
	// A to type, and the main loop hands it the press once this declines.
	if musicSettings.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlMusicSettings(e, config)
	}
	// Accessibility settings are modal: the panel owns the d-pad while open.
	if a11y.open {
		return ctrlAccessibilityPanel(e, config)
	}
	// Smart Home is modal too: the d-pad walks its rows.
	if smartHomePanel.open {
		return ctrlSmartHomePanel(e, config)
	}
	// The calibration wizard owns the pad while it measures it.
	if calibrationPanel.open {
		return ctrlStickCalibration(e, config)
	}
	// The PS Remote Play client panel is modal too, but its keyboard (console
	// address, PSN Account-ID, pairing PIN) takes the pad while it is up. The
	// panel used to keep every press, so behind the keyboard the D-pad moved the
	// hidden list, A ran a row again and B closed the panel.
	if chiakiPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlChiakiPanel(e)
	}
	// Save Manager is modal too and takes priority over the panels that
	// launch it, so its A/B/X bindings cannot leak into the list underneath.
	if savePanel.open {
		return ctrlSaveManager(e)
	}
	// Curation Hub is modal in the same way.
	if curationPanel.open {
		return ctrlCuration(e, config)
	}
	// PortMaster Ports is modal too.
	if portsPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlPortsPanel(e)
	}
	// Apps → Steam is modal too; its search keyboard takes the pad while up.
	if steamPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlSteamPanel(e)
	}
	// PC streaming (Moonlight) is modal too; its address keyboard takes the
	// pad while up (moonlight_ui.go).
	if mlPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlMoonlightPanel(e)
	}
	// LAN play is modal over the game library; its host-address keyboard takes
	// the pad while it is up, as the key chain already lets it take the keys.
	if netplayPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlNetplay(e, config)
	}
	// Downloads is modal: the queue's own bindings must not leak into the
	// panel it was opened from. Its link keyboard takes the pad while it is up.
	if dlPanel.open {
		if virtualKeyboardActive {
			return false
		}
		return ctrlDownloadsPanel(e, config)
	}
	// The game library is modal: nothing underneath may react while it is open.
	if gameLib.open {
		return ctrlGameLibrary(e, config)
	}
	if emuPanel.open {
		return ctrlEmuPanel(e, config)
	}
	// The clock popover is the other top-bar overlay: it takes the pad before the
	// notification centre and the scene, and its D-pad moves the selected day.
	if homeCalendarOpen && calendarPopoverController(e, config) {
		return true
	}
	// The notification centre is a top-bar overlay: while it is open the D-pad
	// walks its rows and A/B close it, matching handleChromeOverlayKey so the
	// controller and the keyboard behave the same on every scene, Home included.
	if nc.open {
		// A runs the row's action, X dismisses it, Y clears them all
		// (notifications_actions.go).
		notifPadButton(config, e.Button)
		return true
	}
	// The Local weather card floats above every scene, so it consumes the
	// controller until it is dismissed.
	if weatherPopoverOpen {
		return ctrlWeatherPopover(e)
	}
	// So does the volume card the speaker button opens: the D-pad moves the
	// level, A mutes, B closes (volumepopover.go).
	if volumePopoverOpen {
		return ctrlVolumePopover(e, config)
	}
	// And the brightness card the sun opens: the D-pad moves the level, A
	// dims, B closes (brightnesspopover.go).
	if brightnessPopoverOpen {
		return ctrlBrightnessPopover(e, config)
	}
	// And the battery card the gauge opens: A/Y refresh the process list,
	// B closes (batterypopover.go).
	if batteryPopoverOpen {
		return ctrlBatteryPopover(e, config)
	}
	// The controller legend is modal like the help overlays around it; F1's
	// pad twin does not exist, so closing is the only way out of it.
	if controlsLegend.open {
		return ctrlControlsLegend(e)
	}
	if shortcutsOpen {
		return ctrlShortcuts(e)
	}
	if clipSearchOpen {
		return ctrlClipboard(e)
	}
	if globalSearchOpen {
		return ctrlGlobalSearch(e, config)
	}
	if qs.open {
		return ctrlQuickSettings(e, config)
	}
	if wpOpen {
		return ctrlWallpaper(e)
	}
	if imageViewerPath != "" {
		return ctrlImageViewer(e, config)
	}
	// Chat member list and profile card float above the chat panel. The
	// on-screen keyboard keeps the pad while it is typing.
	// The member list and the profile card float inside the chat panel, and
	// are dropped when that panel is no longer the scene on screen.
	if !virtualKeyboardActive && chatOverlayOwnsInput(config) && ctrlChatOverlay(e, config) {
		return true
	}
	// A selected message turns the composer into its action bar, but only while
	// the panel that draws it is on screen: chatSelectionOwnsInput drops a bar
	// left behind by a scene change rather than letting it eat the press.
	if !virtualKeyboardActive && chatSelectionOwnsInput(config) && ctrlChatSelection(e, config) {
		return true
	}
	// A handoff offer or a pairing code floats over Home and owns the pad while
	// it is up; Start still opens the menu (hoffcard.go).
	if hoffCardController(e, config) {
		return true
	}

	// The Now Playing chip is the pad-accessible anchor for the floating
	// video. Keep X local to that focus so scene actions remain available.
	// The Browser's Select menu (brw_menu.go) takes its own A and X: it is
	// routed after this function, so both shortcuts below stand aside for it.
	if !virtualKeyboardActive && activeSceneIndex == -1 && !homeLayoutActive && !brwMenu.open &&
		e.Button == sdl.CONTROLLER_BUTTON_X && focusEngine.ElementIndex() == ChromeMediaIndex && closeFocusedMiniVideo() {
		return true
	}

	// A failed helper-tool install keeps its card on screen with an
	// "A: retry" hint; A starts the download again instead of activating the
	// scene underneath (the usual failure is launching before WiFi is joined).
	if e.Button == sdl.CONTROLLER_BUTTON_A && !brwMenu.open {
		if tool, ok := installBarRetryPending(); ok {
			PlayActivateSound()
			retryHelperToolInstall(tool)
			return true
		}
	}
	// In Chat, Start sends what is typed; with nothing typed it falls through
	// to the Start menu like everywhere else. Chat opened from the in-game
	// menu keeps Start for sending (or doing nothing) instead of leaving the
	// paused game for the Start menu.
	if e.Button == sdl.CONTROLLER_BUTTON_START && chatStartSendsDraft(config) {
		return true
	}
	if e.Button == sdl.CONTROLLER_BUTTON_START && inGameChatActive() && !virtualKeyboardActive {
		return true
	}
	// So does Mail while a message is being written (mail_compose.go).
	if e.Button == sdl.CONTROLLER_BUTTON_START && mailStartSends(config) {
		return true
	}
	// On a stock TrimUI Smart Pro, the physical Select button opens the Quick
	// menu from every ordinary screen (and closes it on a second press), while
	// Start opens the Start menu. Placed after the modal overlays so their own
	// B/Select-to-close still works, and before the scene dispatch so Select
	// never falls through to Back or Quick Settings.
	if trimuiSelectQuickMenu(e, padEventRaw, config) {
		return true
	}
	// Start opens the menu from every ordinary screen, on its release: a tap
	// opens the menu, a hold the recent-screens sheet (recentswitch.go). Waiting
	// for the release keeps the menu from flashing up under a hold. Scenes that
	// bind Start themselves (the arcade pause menu, Ambient) keep it, and no
	// panel is covered up by a menu drawn beneath it.
	if e.Button == sdl.CONTROLLER_BUTTON_START && !virtualKeyboardActive &&
		!modalPanelBlocksShoulders() {
		if currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) ||
			!sceneClaimsStart(config.Scenes[currentSceneIndex].Name) {
			recentStartArm(e)
			return true
		}
	}
	// The Brick's front F1 / F2 keys (reported as L3 / R3): the Controller
	// card and Quick Settings by default, the same on every screen.
	if handleBrickFunctionKey(e, config) {
		return true
	}
	return false
}

// ── Shortcuts overlay ──

func ctrlShortcuts(e *sdl.ControllerButtonEvent) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		shortcutsOpen = false
		shortcutsScroll = 0
		PlayBackSound()
		return true
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		shortcutsScrollBy(-shortcutsRowStep)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		shortcutsScrollBy(shortcutsRowStep)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		shortcutsScrollBy(-shortcutsPageStep)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		shortcutsScrollBy(shortcutsPageStep)
	}
	return true // consume all
}

// ── Clipboard overlay ──

func ctrlClipboard(e *sdl.ControllerButtonEvent) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		// The overlay's helpers (clipboard.go) walk the list as shown, so a
		// filtered list copies and removes the entry that is highlighted.
		vkClipMove(-1)
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		vkClipMove(1)
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_A:
		if vkClipCopyFocused() {
			PlayActivateSound()
		}
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		clipShoulder(padL1)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		clipShoulder(padR1)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		clipSearchOpen = false
		clipSearchBuf = ""
		PlayBackSound()
	case sdl.CONTROLLER_BUTTON_X:
		if vkClipDeleteFocused() {
			PlayNavSound()
		}
	}
	return true
}

// ── Global search ──

func ctrlGlobalSearch(e *sdl.ControllerButtonEvent, config *Config) bool {
	// The Home search sheet owns its bindings (globalsearch.go). It declines
	// while its on-screen keyboard is up, so the main loop hands the press to
	// the keyboard, which types into the query.
	return homeSearchController(e, config)
}

// ── Quick Settings ──

// ctrlQuickSettings hands the pad to the panel, which owns every button
// while it is up: its layouts walk differently and L2's editor has keys of
// its own (qs_layout.go qsPad, qs_edit.go).
func ctrlQuickSettings(e *sdl.ControllerButtonEvent, config *Config) bool {
	return qsPad(e, config)
}

// ── Wallpaper picker ──

func ctrlWallpaper(e *sdl.ControllerButtonEvent) bool {
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		wallpaperMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		wallpaperMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		wallpaperUp()
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		wallpaperRight(appConfig)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		wallpaperMove(-wallpaperPage)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		wallpaperMove(wallpaperPage)
	case sdl.CONTROLLER_BUTTON_A:
		// The same path the keyboard takes (wallpaper.go): folders open, the
		// None row clears, a picture is set and remembered.
		wallpaperActivate(appConfig)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		wallpaperClose()
		PlayBackSound()
	}
	return true
}

// ── Image viewer ──

func ctrlImageViewer(e *sdl.ControllerButtonEvent, config *Config) bool {
	// The viewer's whole pad map (zoom, pan, fit modes, lock screen) lives
	// with it in imageviewer.go.
	return imgvController(e, config)
}

// ──────────────────────────────────────────────────────────────────────
// Left stick analog → D-pad mapping
// ──────────────────────────────────────────────────────────────────────

const stickDeadzone = 12000

func handleControllerAxis(e *sdl.ControllerAxisEvent, config *Config) bool {
	// Paint's canvas reads the left stick every frame for a smooth cursor, so
	// it must not become D-pad steps there, and its triggers zoom; with
	// anything open over Paint this declines (paint.go).
	if paintStickAxis(config, e.Axis, e.Value) {
		return true
	}
	// Pads plays effects on the sticks (pads.go): they must not also step
	// the focus there.
	if padsStickAxis(config, e.Axis) {
		return true
	}
	// Analog triggers are buttons in disguise: they arrive as a stream of axis
	// values, so they are latched into single presses (see shoulders.go).
	switch e.Axis {
	case sdl.CONTROLLER_AXIS_TRIGGERLEFT:
		if triggerPressedEdge(0, e.Value) {
			// A control profile may map the trigger (inmap_runtime.go).
			if inmapTriggerPress(inmapBtnL2, config) {
				return true
			}
			// Quick Settings has trigger bindings (L2 edits it), so it
			// takes them before the overlays that only swallow them.
			if qsTriggerPress(padL2) {
				return true
			}
			if triggerOwnedByOverlay() {
				return true
			}
			// L2 + R2 on Home shows the battery on the lights (ledbattlevel.go).
			if battChordTrigger(padL2, config) {
				return true
			}
			return handleShoulderPress(padL2, config)
		}
		return false
	case sdl.CONTROLLER_AXIS_TRIGGERRIGHT:
		if triggerPressedEdge(1, e.Value) {
			// R2 is voice typing while the on-screen keyboard is up
			// (vkvoice_button.go).
			if vkVoiceTrigger(config) {
				return true
			}
			if inmapTriggerPress(inmapBtnR2, config) {
				return true
			}
			if qsTriggerPress(padR2) {
				return true
			}
			if triggerOwnedByOverlay() {
				return true
			}
			if battChordTrigger(padR2, config) {
				return true
			}
			return handleShoulderPress(padR2, config)
		}
		return false
	}
	// The right stick scrolls the Chat history freely (chatinput.go).
	if e.Axis == sdl.CONTROLLER_AXIS_RIGHTY && chatSceneStick(config, e.Value) {
		return true
	}
	// Left stick → D-pad, measured from where the stick rests and past its
	// dead zone (the stick calibration, stickcal.go): a drifting stick no
	// longer steps the focus on its own. A held stick is repeated and
	// accelerated by navrepeat.go from the latest axis samples, so the press
	// here is only the first step (and a direction change).
	if e.Axis == sdl.CONTROLLER_AXIS_LEFTX || e.Axis == sdl.CONTROLLER_AXIS_LEFTY {
		if stickNavBlocked(config) {
			lastStickBtn = 0
			return false
		}
		if dx, dy := stickNavDirection(config); dx != 0 || dy != 0 {
			if btn, ok := padDirectionButton(dx, dy); ok {
				return handleStickDpad(btn)
			}
		}
		lastStickBtn = 0
		return false
	}
	return false
}

var lastStickBtn uint8

func handleStickDpad(btn uint8) bool {
	if btn == 0 || btn == lastStickBtn {
		return false // held repeat is navrepeat.go's job
	}
	lastStickBtn = btn
	// Re-queue the synthetic press instead of routing it here: the main loop
	// is the only place that knows about the virtual keyboard and the scene
	// handlers, and handleControllerEvent covers overlays only. Calling the
	// overlay router directly left the left stick unable to move focus in
	// menus or on the on-screen keyboard. The event is padded and carries its
	// press state, and the same event is the fallback when SDL refuses it.
	fakeEvent := newQueuedControllerButton(sdl.CONTROLLERBUTTONDOWN, 0, btn, sdl.PRESSED)
	if _, err := syntheticEventPush(fakeEvent); err == nil {
		return true
	}
	return handleControllerEvent(&fakeEvent.ControllerButtonEvent, appConfig)
}
