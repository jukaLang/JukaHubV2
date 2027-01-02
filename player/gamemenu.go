package main

// gamemenu.go — the in-game menu: hold Select + L2 in any game or emulator
// JukaHub started (RetroArch, PPSSPP, a port) and the game pauses under a
// small glass menu: Resume game, Save state and Load state (a RetroArch game
// the library started: six slots with pictures, gamemenu_states.go), Cheats
// (the same game with cheats switched on: gamemenu_cheats.go), Ask Juka (with
// the game assistant on), Sleep and Quit to JukaHub.
//
// It is the game assistant's overlay in another mode, so it inherits all of
// its machinery and guard rails (gameassist.go): the pad watcher sees the
// chord and grabs the pad (gameassist_linux.go), the game's process group is
// stopped (SIGSTOP) while its last frame stays on screen dimmed, presses reach
// the menu through gaLink's queue, an alarm or the game ending takes it down,
// and the three-minute cap gives the game back. Nothing is asked of the
// emulator, which is why it works over any of them.
//
// Quit to JukaHub asks the game to quit the way the exit path does
// (gamesuspend.go stopScreenChildren): an interrupt to its process group —
// RetroArch and PPSSPP both treat it as quit, writing SRAM and settings on
// the way out — then a continue so the stopped game acts on it. The overlay
// hands the screen back to the game for its last frames, and once the group
// is gone the parked main loop shows JukaHub again. A game that ignores the
// interrupt is killed after gmQuitGrace.
//
// Sleep gives the game back as Resume does and puts the handheld to sleep the
// way its power button does (sleepNow, powersleep.go): every kind of game —
// RetroArch, PPSSPP, a port — is frozen with the rest of the system while it
// sleeps and carries on when it wakes.
//
// A Linux handheld only, like the assistant's overlay: on a PC nothing can be
// drawn over a game's own window.

import (
	"os/exec"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// gameMenuKey is the Custom setting behind Settings → Controls →
	// "In-game menu" (on unless it is false).
	gameMenuKey = "gameMenu"
	// gmQuitGrace is how long a game asked to quit gets before its group is
	// killed: RetroArch writing a save state on exit takes a moment.
	gmQuitGrace = 6 * time.Second
	// gmForceQuitHold is how long Select + Start are held to end a game from
	// the pad alone (gameForceQuit): long enough that no game's own use of
	// the pair ends it.
	gmForceQuitHold = 3 * time.Second
)

// gmQuitting is set from Quit to JukaHub until the game is gone (or killed):
// neither chord reopens an overlay over a game writing its save on the way
// out (gameAssistParkedTick, gaOpen). Any goroutine.
var gmQuitting atomic.Bool

// gmItem is one row of the menu.
type gmItem int

const (
	gmResume gmItem = iota
	gmAsk
	gmQuit
	gmSave
	gmLoad
	gmUndoLoad
	gmSleep
	gmRewind
	gmFast
	gmCloseBg     // close background apps, keep the game (closeall.go)
	gmMusic       // JukaHub's music: A play/pause, Left/Right previous/next (musicgame.go)
	gmSwitch      // quit to the game switcher (gameswitcher.go)
	gmCheats      // the game's cheats, switched on and off (gamemenu_cheats.go)
	gmDisc        // a multi-disc game's disc: Left/Right pick, A puts it in (discpage.go)
	gmManual      // the game's controls and text guides (gamemanual_ingame.go)
	gmCustomMusic // play your own custom music over the game (ingame_music.go)
	gmVideo       // float the playing video over the game (videomini.go)
	gmOverlay     // old TV, scanlines, pixel transparency over the paused game (gameoverlay.go)
	gmVoiceChat   // mute or unmute a live Chat voice call (chatvoicechannel.go)
)

// gameMenuEnabled reports Settings → Controls → In-game menu.
func gameMenuEnabled(c *Config) bool {
	if c == nil {
		return false
	}
	return customBool(c.Variables.Custom, gameMenuKey, true)
}

// gameMenuSettingsRow is the switch, shown on a handheld that can draw over a
// game (Settings → Controls, under the mouse rows: stickcal.go).
func gameMenuSettingsRow() setRow {
	return setRow{
		ID: gameMenuKey, Label: "In-game menu", Kind: setKindToggle,
		Detail:  setStatic("Hold Select + L2 in a game: resume, save or load, sleep, ask Juka or quit"),
		Visible: func(*Config) bool { return gameAssistSupported() },
		Get:     gameMenuEnabled,
		Set: func(c *Config, on bool) {
			gameAssistStore(c, gameMenuKey, on)
			setToast("In-game menu: " + setOnOff(on))
		},
	}
}

// gmItems is the menu's rows: the save slots only for a RetroArch game the
// library started (gmStatesAvailable), Ask Juka only with the game assistant
// on.
func gmItems(config *Config) []gmItem {
	items := []gmItem{gmResume}
	if nativeMenuShown() {
		// RetroArch's own menu, PPSSPP's pause menu, or the stock quick menu.
		items = append(items, gmNativeMenu)
	}
	// Join another player's room from the menu (gamemenu_join.go), or host
	// the running game and post its join link to Discord chat (gamemenu_host.go).
	items = append(items, gmJoin, gmHost)
	if _, _, ok := musicGameMenuState(); ok {
		// Music from JukaHub plays (or was paused for the game): its row comes
		// right under Resume.
		items = append(items, gmMusic)
	}
	// Custom music chosen in Settings: a file or folder played on top of the
	// game through the shared mix.
	if p := bgmSelectedPathIn(appConfig); p != "" && audioRouteGameMixActive() {
		items = append(items, gmCustomMusic)
	}
	// Video overlay: choose a video file to play in the bottom-right corner
	// (gamemenu_video.go). Always offered in the in-game menu.
	items = append(items, gmVideo)
	if stopwatchGameMenuShown() {
		// A started stopwatch or countdown: live like Music, so beside it
		// (stopwatch.go).
		items = append(items, gmStopwatch)
	}
	if gmStatesAvailable() {
		items = append(items, gmSave, gmLoad)
		if gmStatesUndoAvailable() {
			items = append(items, gmUndoLoad)
		}
		if rewind, _ := retroTransportAvailable(); rewind {
			items = append(items, gmRewind)
		}
		items = append(items, gmFast)
		if gmDiscAvailable() {
			items = append(items, gmDisc)
		}
		if gmCheatsAvailable() {
			items = append(items, gmCheats)
		}
		// The game picture's screen overlay (gameoverlay.go): only a library
		// RetroArch game has the command interface that can change it live.
		items = append(items, gmOverlay)
	}
	if gmManualAvailable() {
		items = append(items, gmManual)
	}
	if aiTranslateMenuShown() {
		// With "Translate games" on (aitranslate.go).
		items = append(items, gmTranslate)
	}
	if gameAssistEnabled(config) {
		items = append(items, gmAsk)
	}
	// Open Chat or the Voice page: the game quits like Quit to JukaHub and
	// the screen opens once JukaHub has the screen back (gamemenu_open.go).
	items = append(items, gmOpenChat, gmOpenVoice)
	// A live Chat voice call: A mutes or unmutes it (chatvoicechannel.go).
	if snap := chatVoiceSnapshotNow(); snap.Invite != "" && !snap.Ended {
		items = append(items, gmVoiceChat)
	}
	// Chat over the paused game: read and send messages (ingamechat.go),
	// where the mode in force lets the Chat scene open.
	if idx := sceneIndexExact(config, chatSceneName); idx >= 0 && uiModeSceneTarget(config, idx, false) == idx {
		items = append(items, gmChat)
	}
	// Chat messages over the game: on unless turned off here (chatnotify.go).
	items = append(items, gmChatNotify)
	// Video over games: a video stays over the running game (videopip.go).
	if videoOverGameRowShown() {
		items = append(items, gmVideoOverGame)
	}
	if gameSwitcherEnabled(config) {
		items = append(items, gmSwitch)
	}
	if screenRecSupported() {
		// Record screen / Stop recording (screenrec.go).
		items = append(items, gmRecord)
	}
	if gmPerfAvailable(config) {
		// The game's CPU profile, changed while it runs (ingamehud.go).
		items = append(items, gmPerf)
	}
	// Turbo keys: auto-press a button over and over while the game runs
	// (gamemenu_turbo.go).
	items = append(items, gmTurbo)
	// The port's own A/B and X/Y (gamemenu_controls.go).
	items = append(items, gmControls)
	// Brightness, volume, radios, lights, power off (gamemenu_quick.go).
	items = append(items, gmQuick)
	// Rows hidden in Settings → Controls → In-game menu entries go last
	// (gamemenu_entries.go); Resume and Quit always stay.
	return gmEntriesFilter(config, append(items, gmCloseBg, gmSleep, gmQuit))
}

// gmCache holds the menu's row list and its labels for a short stretch while
// the menu is up. gmItems asks ~20 availability helpers — some read /proc,
// files or the config map — and gmLabel reads settings, the battery and files
// for rows like Music, Video and Stopwatch. Both ran on every draw frame (60x
// a second) and again on every press, while the game behind them is stopped.
// A short TTL plus an invalidate on every press keeps live rows (music,
// recording, stopwatch, fast forward) current without repeating that work.
const gmCacheEvery = 150 * time.Millisecond

var gmCache struct {
	openedAt time.Time
	at       time.Time
	items    []gmItem
	labels   map[gmItem][2]string
	hotkeys  string
	hotSet   bool
	hotAt    time.Time
}

func gmCacheInvalidate() {
	gmCache.at = time.Time{}
	gmCache.labels = nil
	gmCache.hotSet = false
	gmCache.hotkeys = ""
}

func gmCachedItems(config *Config) []gmItem {
	now := time.Now()
	if gmCache.items != nil && gmCache.openedAt == gaOverlay.openedAt &&
		!gmCache.at.IsZero() && now.Sub(gmCache.at) < gmCacheEvery {
		return gmCache.items
	}
	gmCache.openedAt = gaOverlay.openedAt
	gmCache.at = now
	gmCache.labels = nil
	gmCache.items = gmItems(config)
	return gmCache.items
}

// gmCachedHotkeys is the game hotkeys line (gameHotkeysMenuHint) cached for
// the same span as the row words: the paused game does not change hotkeys
// while the menu is up, so the per-frame config scans are skipped.
func gmCachedHotkeys(config *Config) string {
	if gmCache.hotSet && gmCache.openedAt == gaOverlay.openedAt &&
		!gmCache.hotAt.IsZero() && time.Now().Sub(gmCache.hotAt) < gmCacheEvery {
		return gmCache.hotkeys
	}
	gmCache.hotSet = true
	gmCache.openedAt = gaOverlay.openedAt
	gmCache.hotAt = time.Now()
	gmCache.hotkeys = gameHotkeysMenuHint(config)
	return gmCache.hotkeys
}

func gmCachedLabel(it gmItem) (string, string) {
	if gmCache.labels == nil {
		gmCache.labels = make(map[gmItem][2]string, 24)
	}
	if v, ok := gmCache.labels[it]; ok {
		return v[0], v[1]
	}
	l, s := gmLabel(it)
	gmCache.labels[it] = [2]string{l, s}
	return l, s
}

// gmLabel is a row's words: its label and the smaller line under it.
func gmLabel(it gmItem) (string, string) {
	switch it {
	case gmNativeMenu:
		return nativeMenuLabel()
	case gmAsk:
		return "Ask Juka", "Say what you need help with"
	case gmOpenChat:
		return "Open chat", "Quit, then open Chat"
	case gmOpenVoice:
		return gmOpenVoiceLabel()
	case gmVoiceChat:
		return gmVoiceChatLabel(chatVoiceSnapshotNow())
	case gmChat:
		return "Chat", "Read and send messages while the game is paused"
	case gmChatNotify:
		return gmChatNotifyLabel(chatNotifyInGameEnabled(appConfig), notifWhilePlayingMode() == notifPlayBell)
	case gmVideoOverGame:
		return gmVideoOverGameLabel(videoOverGameLive.Load(), ingameHUD.file != nil && ingameHUD.pip)
	case gmQuit:
		return "Quit to JukaHub", "Progress since your last save is lost"
	case gmSave:
		return "Save state", "Six slots, each with a picture and its date"
	case gmLoad:
		if raachHardcoreRunning() {
			// RetroArch refuses it; the picker does not open (raach_unlocks.go).
			return "Load state", "Hardcore mode is on: RetroArch loads no states"
		}
		return "Load state", "Go back to a moment you saved"
	case gmUndoLoad:
		return "Undo load", "Go back to the moment before the state was loaded"
	case gmSleep:
		return "Sleep", "The game carries on when the handheld wakes"
	case gmRewind:
		return "Rewind", "Step back through recent gameplay"
	case gmFast:
		_, fast := retroTransportAvailable()
		if fast {
			return "Normal speed", "Turn fast forward off and keep playing"
		}
		if note := raFFSpeedGameNote(gaOverlay.system); note != "" {
			return "Fast forward", note // the speed it runs at (raffspeed.go)
		}
		return "Fast forward", "Run the game faster until you switch it off"
	case gmCloseBg:
		return "Close background apps", closeAllMenuSub()
	case gmSwitch:
		return "Game switcher", "Quit, then pick up another recent game"
	case gmCheats:
		return "Cheats", gmCheatsSub()
	case gmManual:
		return "Manual", gmManualSub()
	case gmDisc:
		return gmDiscLabel()
	case gmMusic:
		// A opens the now-playing panel (ingame_music.go).
		return ingameMusicRowLabel()
	case gmStopwatch:
		return stopwatchGameMenuLabel()
	case gmRecord:
		return screenRecMenuLabel()
	case gmTranslate:
		return aiTranslateMenuLabel()
	case gmQuick:
		return gmQuickLabel()
	case gmPerf:
		return gmPerfLabel()
	case gmTurbo:
		return gmTurboLabel()
	case gmControls:
		return gmcLabel()
	case gmOverlay:
		return "Screen overlay", gameOverlayValue(appConfig) + " · applies on resume"
	case gmCustomMusic:
		return "Custom music", "Play your own track over the game"
	case gmVideo:
		return gmVideoMenuLabel()
	case gmJoin:
		return gmJoinLabel()
	case gmHost:
		return gmHostLabel()
	}
	return "Resume game", ""
}

// gmVoiceChatLabel is the Voice chat row's title and line for the live call:
// what the call is doing and what A does to it.
func gmVoiceChatLabel(snap chatVoiceSnapshot) (string, string) {
	const label = "Voice chat"
	if snap.Ended {
		return label, "The call ended"
	}
	if snap.Status == chatVoiceMicGone {
		sub := "No microphone · A retries"
		if n := len(snap.People); n > 0 {
			sub += " · " + gmVoicePeopleCount(n)
		}
		return label, sub
	}
	if !snap.Connected {
		return label, "Connecting…"
	}
	sub := "Connected"
	if snap.Muted {
		sub = "Muted"
	}
	if n := len(snap.People); n > 0 {
		sub += " · " + gmVoicePeopleCount(n)
	}
	if snap.Muted {
		sub += " · A unmutes"
	} else {
		sub += " · A mutes"
	}
	return label, sub
}

// gmVoicePeopleCount is "1 person" or "N people".
func gmVoicePeopleCount(n int) string {
	if n == 1 {
		return "1 person"
	}
	return strconv.Itoa(n) + " people"
}

// gmShowMenu turns the overlay into the menu, from the assistant (Select +
// L2 over it, or B after the menu opened it): the orb goes, and so does
// whatever Juka was saying.
func gmShowMenu() {
	if voiceOrb.phase != orbHidden {
		voiceOrbCancelRequest()
		voiceOrbHideNow()
	}
	jukaSpeakStop()
	gaOverlay.mode = gaModeMenu
	gaOverlay.sel = 0
}

// gmPress acts on one press while the menu is up.
func gmPress(config *Config, b gaButton) {
	gmCacheInvalidate()
	if gmPick.open {
		gmPickPress(b)
		return
	}
	if gmJoinActive() {
		gmJoinPress(config, b) // Multiplayer Play join panel (gamemenu_join.go)
		return
	}
	if gmCheatsActive() {
		gmCheatsPress(b)
		return
	}
	if gmManualActive() {
		gmManualPress(b)
		return
	}
	if ingameMusicActive() {
		ingameMusicPress(b) // the Music panel (ingame_music.go)
		return
	}
	if gmControlsActive() {
		gmControlsPress(config, b) // the port's A/B and X/Y (gamemenu_controls.go)
		return
	}
	if gmTurboActive() {
		gmTurboPress(config, b) // Turbo keys (gamemenu_turbo.go)
		return
	}
	if gmQuickActive() {
		gmQuickPress(config, b) // Quick settings (gamemenu_quick.go)
		return
	}
	if gmVideoPickActiveFor(config) {
		gmVideoPickPress(config, b) // Video overlay file picker (gamemenu_video.go)
		return
	}
	// A floating video over the menu closes on B before the menu itself does —
	// unless it stays over the live game when the menu closes (videopip.go).
	if videoMiniVisible() && b == gaBtnB && !videoStaysOverGame() {
		closeMiniVideo()
		return
	}
	// R2 pauses or resumes the video from any row; the picker has its own
	// Pause video row too. A loading video is not ready to pause.
	if videoMiniVisible() && b == gaBtnR2 {
		if gmVideoTogglePause() {
			PlayActivateSound()
		}
		return
	}
	items := gmCachedItems(config)
	if gaOverlay.sel >= len(items) {
		gaOverlay.sel = len(items) - 1
	}
	switch b {
	case gaBtnUp:
		gaOverlay.sel = (gaOverlay.sel + len(items) - 1) % len(items)
		PlayNavSound()
	case gaBtnDown:
		gaOverlay.sel = (gaOverlay.sel + 1) % len(items)
		PlayNavSound()
	case gaBtnB, gaBtnMenu, gaBtnMenuChord:
		PlayBackSound()
		gaClose("the player went back", true)
	case gaBtnChord:
		// Select + R2 over the menu: straight to the assistant.
		if gameAssistEnabled(config) {
			gmAskJuka(config)
		}
	case gaBtnLeft, gaBtnRight:
		// The Music row's sideways meaning is the track, the Disc row's the
		// disc. No shoulder or hotkey is needed for them.
		if items[gaOverlay.sel] == gmVideo && videoMiniVisible() {
			// On the Video overlay row Left and Right seek the video by ten
			// seconds, like the player's shoulders.
			var sought bool
			if b == gaBtnLeft {
				sought = gmVideoSeekSeconds(-10)
			} else {
				sought = gmVideoSeekSeconds(10)
			}
			if sought {
				PlayNavSound()
			}
		}
		if items[gaOverlay.sel] == gmMusic || items[gaOverlay.sel] == gmCustomMusic {
			if b == gaBtnLeft {
				ingameMusicStep(-1)
			} else {
				ingameMusicStep(1)
			}
		}
		if items[gaOverlay.sel] == gmDisc {
			gmDiscStep(b == gaBtnRight)
		}
		if items[gaOverlay.sel] == gmStopwatch {
			// Right takes a lap (stopwatch.go).
			stopwatchGameMenuPress(b)
		}
		if items[gaOverlay.sel] == gmPerf {
			if b == gaBtnLeft {
				gmPerfStep(config, -1)
			} else {
				gmPerfStep(config, 1)
			}
		}
		if items[gaOverlay.sel] == gmOverlay {
			PlayNavSound()
			if b == gaBtnLeft {
				gameOverlayStep(config, -1)
			} else {
				gameOverlayStep(config, 1)
			}
		}
	case gaBtnA:
		switch items[gaOverlay.sel] {
		case gmStopwatch:
			stopwatchGameMenuPress(b)
		case gmMusic:
			ingameMusicOpen()
		case gmResume:
			PlayBackSound()
			gaClose("the player resumed", true)
		case gmNativeMenu:
			nativeMenuOpen()
		case gmAsk:
			gmAskJuka(config)
		case gmOpenChat:
			gmOpenChatFromGameMenu()
		case gmOpenVoice:
			gmOpenVoiceFromGameMenu()
		case gmVoiceChat:
			// Mute or unmute the live call without leaving the game.
			PlayActivateSound()
			chatVoiceToggleMute()
		case gmChat:
			gmChatOpen(config)
		case gmChatNotify:
			PlayActivateSound()
			if notifWhilePlayingMode() == notifPlayBell {
				// Only in the bell holds every card: say why nothing changes.
				setToast("Chat messages: Notifications while playing is Only in the bell")
				break
			}
			on := !chatNotifyInGameEnabled(config)
			chatNotifyInGameSet(config, on)
			setToast("Chat messages in game: " + setOnOff(on))
		case gmVideoOverGame:
			PlayActivateSound()
			on := !videoOverGameLive.Load()
			videoOverGameSet(config, on)
			msg := "Video over games: " + setOnOff(on)
			if on {
				if ingameHUD.file == nil || !ingameHUD.pip {
					msg += " · starts with the next game"
				} else if !audioRouteGameMixActive() {
					msg += " · sound starts with the next game"
				}
			}
			setToast(msg)
		case gmQuit:
			gmQuitGame()
		case gmSwitch:
			// Quit to JukaHub, and the switcher once the screen is back.
			gameSwitcherFromGameMenu()
		case gmSave, gmLoad:
			PlayActivateSound()
			gmPickOpen(items[gaOverlay.sel] == gmSave)
		case gmUndoLoad:
			PlayActivateSound()
			gmUndoLoadAct()
		case gmSleep:
			gmSleepNow()
		case gmRewind:
			PlayActivateSound()
			retroTransportCommand(true)
		case gmFast:
			PlayActivateSound()
			retroTransportCommand(false)
		case gmCheats:
			gmCheatsOpen()
		case gmManual:
			gmManualOpen()
		case gmDisc:
			gmDiscApply()
		case gmCloseBg:
			// The game stays paused here; the row's line shows the result.
			PlayActivateSound()
			closeAllFromGameMenu()
		case gmRecord:
			// Start: the game carries on, recorded. Stop: the menu stays and
			// the row's line says where the clip went (screenrec.go).
			screenRecMenuPress(config)
		case gmTranslate:
			// Gives the game back, then asks RetroArch (aitranslate.go).
			aiTranslateMenuPress()
		case gmTurbo:
			gmTurboOpen()
		case gmControls:
			gmControlsOpen()
		case gmCustomMusic:
			// Load the chosen file or folder and start it over the game.
			if ingameCustomMusicPlay() {
				ingameMusicOpen()
			}
		case gmVideo:
			gmVideoPickOpen(config)
		case gmJoin:
			gmJoinOpen(config)
		case gmHost:
			gmHostStart(config)
		case gmQuick:
			gmQuickOpenRow()
		case gmOverlay:
			PlayNavSound()
			gameOverlayStep(config, 1)
		case gmPerf:
			// A steps on, as Right does: Auto, Battery saver, Balanced,
			// Performance, then back to Auto.
			if gameCPUProfiles[len(gameCPUProfiles)-1] == normaliseGameCPUProfile(gameOptionsFor(ingameHUD.gamePath).CPUProfile) {
				gmPerfStep(config, -len(gameCPUProfiles))
			} else {
				gmPerfStep(config, 1)
			}
		}
	}
}

// gmAskJuka swaps the menu for the assistant listening; B there comes back.
func gmAskJuka(config *Config) {
	PlayActivateSound()
	// A video in the mini-window would talk over the microphone: pause it (a
	// loading one starts paused instead of starting while Juka listens).
	if videoMiniVisible() {
		gmVideoPauseForListening()
	}
	gaOverlay.mode = gaModeAsk
	gaOverlay.fromMenu = true
	gaListen(config)
}

// gmSleepNow gives the game back and puts the handheld to sleep: a stopped
// game would sit out the wake-up stopped, and the overlay's three-minute cap
// would end it the moment the handheld woke anyway.
func gmSleepNow() {
	PlayActivateSound()
	gaClose("the player put the handheld to sleep", true)
	sleepNow("game-menu")
}

// gmQuitGame asks the paused game to quit and hands it the screen for its way
// out: the interrupt is queued while it is stopped, the continue (gaClose →
// gaResume) delivers it.
func gmQuitGame() {
	gmQuitting.Store(true)
	cmds := liveScreenChildren()
	for _, cmd := range cmds {
		// The player left: not a game that failed to start (gamelaunch_watch.go).
		gameLaunchNoteStop(cmd)
		gmInterruptGame(cmd)
	}
	PlayActivateSound()
	gaClose("the player quit to JukaHub", true)
	// Children the overlay did not pause (none, normally) are continued too,
	// so every one acts on the interrupt.
	for _, cmd := range cmds {
		_ = alarmSignalChild(cmd, false)
	}
	go gmQuitWatch(cmds)
}

// gameForceQuit ends the game after the pad watcher saw Select + Start held for
// gmForceQuitHold (gameassist_linux.go). It is Quit to JukaHub without the menu:
// nothing is drawn and the game is not paused, so it works when the game's
// screen is black, when the game ignores the pad, and when JukaHub's overlay
// could not come up over it — the cases that left only the power key (Juka,
// 2026-11-15: a PSP game went black and the handheld had to be restarted).
// The game is asked to quit (an interrupt, so it can still save) and killed
// after gmQuitGrace. Main thread (gameAssistParkedTick).
func gameForceQuit() {
	if gaOverlay.active || gmQuitting.Load() || powerSleepActive() {
		// The overlay's own Quit is right there; a quit is already under way;
		// or the handheld sleeps with the game stopped (a hold in a pocket).
		return
	}
	cmds := liveScreenChildren()
	if len(cmds) == 0 {
		return
	}
	logInfo("gamemenu", "Select + Start held for %s: ending the game (%d process group(s))", gmForceQuitHold, len(cmds))
	// Before the interrupt, while the emulator is still there to be seen.
	ppssppNoteForceQuit()
	gmQuitting.Store(true)
	for _, cmd := range cmds {
		// The player left: not a game that failed to start (gamelaunch_watch.go).
		gameLaunchNoteStop(cmd)
		vfoNoteForced(cmd, "needed Select + Start held to leave it") // verified_observe.go
		gmInterruptGame(cmd)
		// A game paused by an alarm acts on the interrupt at once.
		_ = alarmSignalChild(cmd, false)
	}
	go gmQuitWatch(cmds)
}

// gmQuitWatch kills what is left of the game after gmQuitGrace. An alarm that
// rings meanwhile pauses the game itself (alarmvol.go): the clock waits for
// it, so a game stopped by the ring is never killed mid-save.
func gmQuitWatch(cmds []*exec.Cmd) {
	defer gmQuitting.Store(false)
	defer func() {
		if r := recover(); r != nil {
			logWarn("gamemenu", "watching the game quit failed: %v", r)
		}
	}()
	deadline := time.Now().Add(gmQuitGrace)
	for time.Now().Before(deadline) {
		if !gmAnyLive(cmds) {
			return
		}
		if alarmFiringActive() || powerSleepActive() {
			// A sleep stops the game too (powersleep.go): no kill mid-save.
			deadline = time.Now().Add(gmQuitGrace)
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, cmd := range cmds {
		if gmAnyLive([]*exec.Cmd{cmd}) && cmd.Process != nil {
			logInfo("gamemenu", "the game (pid %d) did not quit within %s; killing its group", cmd.Process.Pid, gmQuitGrace)
			vfoNoteForced(cmd, "did not quit when asked; JukaHub ended it") // verified_observe.go
			_ = screenChildKill(cmd)
		}
	}
}

// gmAnyLive reports whether any of cmds is still a live screen child.
func gmAnyLive(cmds []*exec.Cmd) bool {
	live := liveScreenChildren()
	for _, cmd := range cmds {
		if gaCmdIn(live, cmd) {
			return true
		}
	}
	return false
}

// gmController maps a Bluetooth pad's D-pad onto the menu (gameAssistController
// has A, B and the guide button).
func gmController(button uint8) (gaButton, bool) {
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		return gaBtnUp, true
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		return gaBtnDown, true
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		return gaBtnLeft, true
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		return gaBtnRight, true
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		// A Bluetooth pad's R1 works the video as the handheld's R2 does.
		return gaBtnR2, true
	}
	return 0, false
}

// ── Drawing ──────────────────────────────────────────────────────────────

// gmDraw is the menu card in the middle of the screen: the game paused and
// which game it is, the rows, and the buttons that work it.
func gmDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	if gmPick.open {
		gmPickDraw(renderer, fonts)
		return
	}
	if gmJoinActive() {
		gmJoinDraw(renderer, config, fonts)
		return
	}
	if gmCheatsActive() {
		gmCheatsDraw(renderer, fonts)
		return
	}
	if gmManualActive() {
		gmManualDraw(renderer, fonts)
		return
	}
	if ingameMusicActive() {
		ingameMusicDraw(renderer, fonts)
		return
	}
	if gmControlsActive() {
		gmControlsDraw(renderer, config, fonts)
		return
	}
	if gmTurboActive() {
		gmTurboDraw(renderer, config, fonts)
		return
	}
	if gmQuickActive() {
		gmQuickDraw(renderer, config, fonts)
		return
	}
	if gmVideoPickActive() {
		gmVideoPickDraw(renderer, config, fonts)
		return
	}
	items := gmCachedItems(config)
	if gaOverlay.sel >= len(items) {
		gaOverlay.sel = len(items) - 1
	}
	pad := orbPad
	rowGap := int32(6)
	if len(items) > 6 {
		pad = max32(9, orbPad/2)
		rowGap = 4
	}
	kicker := "GAME PAUSED"
	title := gaOverlay.title
	if title == "" {
		title = "Your game"
	}
	hint := "D-pad move · " + orbKeyName("A") + " select · " + orbKeyName("B") + " resume"
	if videoMiniVisible() {
		if gaOverlay.sel >= 0 && gaOverlay.sel < len(items) && items[gaOverlay.sel] == gmVideo {
			hint = "Left/Right 10s · " + orbKeyName("R2") + " pause/play · " + orbKeyName("A") + " choose · B close video"
		} else {
			hint = "D-pad move · " + orbKeyName("A") + " select · " + orbKeyName("R2") + " pause · B close video"
		}
	}
	// The game's one-button hotkeys, on a line of their own (gamehotkeys.go).
	hotkeys := gmCachedHotkeys(config)

	w := screenWidth * 54 / 100
	if minW := scaleX(520, screenWidth); w < minW {
		w = minW
	}
	if w > screenWidth-4*pad {
		w = screenWidth - 4*pad
	}
	inner := w - 2*pad
	title = ellipsize(fonts.body, title, inner)

	// Each row's words are cached for gmCacheEvery (and refreshed on every
	// press): gmLabel reads settings, files (Music, Video, Stopwatch) and the
	// battery, which used to run for every row on every frame.
	labels := make([]string, len(items))
	subsText := make([]string, len(items))
	for i, it := range items {
		labels[i], subsText[i] = gmCachedLabel(it)
	}
	subs := true
	rowH := func(i int) int32 {
		h := fonts.bodyH + 2*pad
		if subsText[i] != "" && subs {
			h += 2 + fonts.smallH
		}
		return h
	}
	h := pad + fonts.tinyH + 2 + fonts.bodyH + pad
	for i := range items {
		h += rowH(i) + rowGap
	}
	h += pad/2 + fonts.hintH + pad
	if hotkeys != "" {
		h += 2 + fonts.hintH
	}
	if gaOverlay.system != "" {
		h += 2 + fonts.smallH
	}
	if h > screenHeight-2*pad {
		// Every row (save slots, Ask Juka, Close background apps) on a short
		// screen: the rows go one line each — the smaller line rides the
		// row's right end, the quick panel's value style — so the card fits
		// without losing the notes.
		subs = false
		for _, sub := range subsText {
			if sub != "" {
				h -= 2 + fonts.smallH
			}
		}
	}
	// Still too tall (Music, Rewind, Disc, Cheats, Ask Juka and the game
	// switcher all on a 720-px screen): show a window of rows that follows
	// the selection, with a small arrow where more rows hide.
	first, visible := 0, len(items)
	if h > screenHeight-2*pad && len(items) > 0 {
		per := fonts.bodyH + 2*pad + rowGap
		fixed := h - int32(len(items))*per
		visible = int((screenHeight - 2*pad - fixed) / per)
		if visible < 1 {
			visible = 1
		}
		if visible > len(items) {
			visible = len(items)
		}
		first = gaOverlay.sel - visible/2
		if first > len(items)-visible {
			first = len(items) - visible
		}
		if first < 0 {
			first = 0
		}
		h = fixed + int32(visible)*per
	}

	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	if videoMiniVisible() {
		// A floating video sits in the bottom-right corner over the paused
		// game (videomini.go) and draws after this card: slide the card left
		// of it when the centred card would run under it, so the rows and
		// their scroll arrows stay visible.
		clear := screenWidth - videoMiniMargin - videoMiniWidth() - videoMiniMargin
		if card.X+card.W > clear {
			card.X = max32(pad, clear-card.W)
		}
	}
	fill := glassSheetFill()
	fill.A = 240
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())

	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, kicker, x, y, glassAccent(), textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, title, x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH
	if gaOverlay.system != "" {
		drawText(renderer, fonts.small, ellipsize(fonts.small, gaOverlay.system, inner), x, y+2, ColorTextSecondary(), textAlignLeft)
		y += 2 + fonts.smallH
	}
	y += pad

	accent := glassAccent()
	// The arrows are drawn, not typed: the bundled fonts may lack ▲ and ▼.
	arrowR := max32(4, fonts.smallH/4)
	arrowX := card.X + card.W - pad - arrowR
	if first > 0 {
		ay := y - pad/2 - arrowR
		fillTriangleFilled(renderer, pt{arrowX - arrowR, ay + arrowR}, pt{arrowX + arrowR, ay + arrowR}, pt{arrowX, ay - arrowR/2}, ColorTextSecondary())
	}
	for i := range items {
		if i < first || i >= first+visible {
			continue
		}
		label, sub := labels[i], subsText[i]
		rh := rowH(i)
		row := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: rh}
		if i == gaOverlay.sel {
			f := accent
			f.A = 56
			fillRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, f)
			strokeRoundedRect(renderer, row.X, row.Y, row.W, row.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
		}
		ty := row.Y + pad
		if sub != "" && subs {
			drawText(renderer, fonts.body, ellipsize(fonts.body, label, inner-pad), row.X+pad, ty, ColorTextPrimary(), textAlignLeft)
			drawText(renderer, fonts.small, ellipsize(fonts.small, sub, inner-pad), row.X+pad, ty+fonts.bodyH+2, ColorTextSecondary(), textAlignLeft)
		} else if sub != "" {
			// One-line row: the note rides the row's right end (the quick
			// panel's value style) so a long menu keeps every row's note
			// without spending a second line on it.
			span := row.W - 2*pad
			noteW, _ := measureText(fonts.small, sub)
			if maxNote := span * 45 / 100; noteW > maxNote {
				noteW = maxNote
				sub = ellipsize(fonts.small, sub, noteW)
			}
			labelMax := span - noteW - pad
			drawText(renderer, fonts.body, ellipsize(fonts.body, label, max32(labelMax, fonts.bodyH)), row.X+pad, ty, ColorTextPrimary(), textAlignLeft)
			if noteW > 0 {
				drawText(renderer, fonts.small, sub, row.X+row.W-pad, ty+(fonts.bodyH-fonts.smallH)/2, ColorTextSecondary(), textAlignRight)
			}
		} else {
			drawText(renderer, fonts.body, ellipsize(fonts.body, label, inner-pad), row.X+pad, ty, ColorTextPrimary(), textAlignLeft)
		}
		y += rh + rowGap
	}
	if first+visible < len(items) {
		ay := y - rowGap + pad/2 + arrowR/2
		fillTriangleFilled(renderer, pt{arrowX - arrowR, ay - arrowR}, pt{arrowX + arrowR, ay - arrowR}, pt{arrowX, ay + arrowR/2}, ColorTextSecondary())
	}
	y += pad / 2
	drawText(renderer, fonts.hint, ellipsize(fonts.hint, hint, inner), card.X+card.W/2, y, ColorTextSecondary(), textAlignCenter)
	if hotkeys != "" {
		drawText(renderer, fonts.hint, ellipsize(fonts.hint, hotkeys, inner), card.X+card.W/2, y+fonts.hintH+2, ColorTextSecondary(), textAlignCenter)
	}
}
