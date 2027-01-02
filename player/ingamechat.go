package main

// ingamechat.go — Chat from the in-game menu over a paused game.
//
// The in-game menu's Chat row pauses the game the way the menu already does
// and switches to the real Chat scene: history, tabs, the on-screen keyboard
// and Start to send all work as they do from Home, while the game stays
// stopped behind them. Leaving Chat (B, Esc or Backspace) restores the scene
// the game was paused over and resumes the game. Alarm, sleep and the game
// ending close it through the same path; the three-minute overlay cap is kept
// open while the player is typing or scrolling.

import (
	"sync/atomic"
	"time"
)

// gmChat is the in-game menu's Chat row, numbered past the menu's other rows
// (Open chat and Open voice chat take 175 and 176 in gamemenu_open.go).
const gmChat gmItem = 180

// inGameChatLive mirrors whether the in-game menu's Chat view is open, for
// goroutines that raise toasts as well as the main thread.
var inGameChatLive atomic.Bool

// inGameChatActive reports whether the in-game menu's Chat view is open over a
// paused game. Any goroutine.
func inGameChatActive() bool { return inGameChatLive.Load() }

// gmChatOpen switches from the in-game menu to the Chat scene with the game
// still paused. Main thread, from gmPress.
func gmChatOpen(config *Config) {
	if config == nil || !gaOverlay.active || gaOverlay.mode != gaModeMenu {
		return
	}
	chatIdx := sceneIndexExact(config, chatSceneName)
	if chatIdx < 0 {
		setToast("Chat is not in this layout")
		return
	}
	if chatIdx != currentSceneIndex && uiModeSceneTarget(config, chatIdx, false) != chatIdx {
		setToast("Chat is not available here")
		return
	}
	ret := currentSceneIndex
	if chatIdx != currentSceneIndex {
		if transitionPhase != "none" {
			return
		}
		PlayActivateSound()
		switchScene(config, chatIdx, false)
		if pendingSceneIndex != chatIdx {
			pendingSceneIndex = currentSceneIndex
			transitionPhase = "none"
			sceneFadeAlpha = 0
			setToast("Chat is not available here")
			return
		}
		completeSceneTransition(config)
		transitionPhase = "none"
		sceneFadeAlpha = 0
	} else {
		PlayActivateSound()
	}
	// The Chat scene owns the pad now: release the grab and stop the watcher
	// so presses reach the real Chat UI.
	gaPadStop()
	gaLink.request.Store(false)
	gaLink.release.Store(false)
	gaLink.held.Store(false)
	gaLink.lost.Store(false)
	gaLink.live.Store(false)
	gaTakePresses()
	gaOverlay.mode = gaModeChat
	inGameChatLive.Store(true)
	gaOverlay.chatReturnScene = ret
	gaOverlay.chatHistoryLen = len(sceneHistory)
	gaOverlay.capAt = time.Now().Add(gaOverlayCap)
	gaOverlay.chatInputMark = lastInputUnixNano.Load()
	chatHeaderClear()
	chatSyncVisibility(config)
	frameMarkDirty()
	logInfo("gamemenu", "in-game Chat opened over the paused game")
}

// inGameChatScene reports whether the scene on screen is one of Chat's own
// screens (Chat itself, its Voice tab, or Files while picking an attachment).
func inGameChatScene(config *Config) bool {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return false
	}
	switch config.Scenes[currentSceneIndex].Name {
	case chatSceneName, chatVoiceSceneName:
		return true
	case "FileExplorer":
		return chatPickActive()
	}
	return false
}

// gaChatTick is the in-game Chat's upkeep, once a frame from gameAssistRender.
func gaChatTick(config *Config) {
	if !inGameChatActive() {
		return
	}
	now := time.Now()
	// The idle screens stay away while Chat is up, so the upkeep's own nudge
	// must not count as the player typing: only a newer timestamp does.
	if lastInputUnixNano.Load() != gaOverlay.chatInputMark {
		gaOverlay.capAt = now.Add(gaOverlayCap)
	}
	if now.Sub(gaOverlay.nudgedAt) >= time.Second {
		gaOverlay.nudgedAt = now
		screensaverNotifyInput()
		gaOverlay.chatInputMark = lastInputUnixNano.Load()
	}
	switch {
	case alarmFiringActive():
		gaChatClose(config, "an alarm rings")
		return
	case !gameScreenSuspended():
		gaChatClose(config, "the game ended")
		return
	case !now.Before(gaOverlay.capAt) && !powerSleepActive():
		gaChatClose(config, "it was up for three minutes")
		return
	case !inGameChatScene(config):
		gaChatClose(config, "the player left Chat")
		return
	}
}

// gaChatClose leaves the in-game Chat and gives the paused game back. The
// previous scene is restored first, so the game resumes over the screen the
// player was on before opening Chat.
func gaChatClose(config *Config, why string) {
	if !inGameChatActive() {
		return
	}
	if virtualKeyboardActive {
		vkCloseKeyboard()
	}
	chatStopInlineTyping()
	if chatPickActive() {
		chatPickCancel()
	}
	ret := gaOverlay.chatReturnScene
	if n := gaOverlay.chatHistoryLen; n >= 0 && len(sceneHistory) > n {
		sceneHistory = sceneHistory[:n]
	}
	gaOverlay.chatReturnScene, gaOverlay.chatHistoryLen = -1, -1
	inGameChatLive.Store(false)
	gaOverlay.mode = gaModeMenu
	if config != nil && ret >= 0 && ret < len(config.Scenes) && currentSceneIndex != ret {
		if transitionPhase == "fade-out" {
			completeSceneTransition(config)
		}
		transitionPhase = "none"
		sceneFadeAlpha = 0
		switchScene(config, ret, false)
		if transitionPhase == "fade-out" {
			completeSceneTransition(config)
		}
		transitionPhase = "none"
		sceneFadeAlpha = 0
	}
	chatSyncVisibility(config)
	frameMarkDirty()
	gaClose(why, false)
}
