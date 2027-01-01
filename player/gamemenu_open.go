package main

// gamemenu_open.go — the in-game menu's Open chat and Open voice chat rows.
//
// The menu runs over a game that owns the screen, so opening a JukaHub screen
// from it takes the same road as the Game switcher row (gameswitcher.go): the
// game quits the way Quit to JukaHub quits it (gmQuitGame, so RetroArch writes
// its auto state on the way out), and once JukaHub has the screen back the
// Chat screen or the Voice page opens. Chat opens on the community tab at the
// newest message; Voice opens the Voice page and joins the community room
// when no call is running (a live call is shown, not left).

import (
	"sync/atomic"
	"time"
)

const (
	// gmOpenChat and gmOpenVoice are numbered past the rows other files added
	// (100–165).
	gmOpenChat  gmItem = 170
	gmOpenVoice gmItem = 171

	// gmOpenAfterWait bounds the wait for the screen after the game quits; a
	// game that holds on past it gets no screen opened.
	gmOpenAfterWait = 30 * time.Second
	gmOpenAfterPoll = 150 * time.Millisecond
)

// What the in-game menu asked to open once the game handed the screen back.
const (
	gmOpenNone int32 = iota
	gmOpenChatTarget
	gmOpenVoiceTarget
)

// gmOpenAfterGame is the pending target until the screen opens (or the wait
// gives up). Any goroutine.
var gmOpenAfterGame atomic.Int32

// gmOpenVoiceLabel is the Open voice chat row's line: what A will do once the
// game quits.
func gmOpenVoiceLabel() (string, string) {
	if snap := chatVoiceSnapshotNow(); snap.Invite != "" && !snap.Ended {
		return "Open voice chat", "Quit, then open the Voice page"
	}
	return "Open voice chat", "Quit, then join the community voice room"
}

// gmOpenChatFromGameMenu and gmOpenVoiceFromGameMenu run the rows: the game
// quits, and the wait goroutine opens the screen once JukaHub has it back.
func gmOpenChatFromGameMenu() {
	gmOpenAfterQuit(gmOpenChatTarget)
}

func gmOpenVoiceFromGameMenu() {
	gmOpenAfterQuit(gmOpenVoiceTarget)
}

func gmOpenAfterQuit(target int32) {
	gmOpenAfterGame.Store(target)
	gmQuitGame()
	go gmOpenWaitForScreen(target)
}

// gmOpenWaitForScreen waits for the game's process group to be gone and the
// screen handed back (gamesuspend.go), then opens the target on the main
// loop.
func gmOpenWaitForScreen(target int32) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("gamemenu", "waiting for the game to quit failed: %v", r)
		}
	}()
	deadline := time.Now().Add(gmOpenAfterWait)
	for {
		time.Sleep(gmOpenAfterPoll)
		if !gameScreenSuspended() {
			break
		}
		if time.Now().After(deadline) {
			gmOpenAfterGame.CompareAndSwap(target, gmOpenNone)
			logInfo("gamemenu", "the game did not hand the screen back within %s; not opening the screen", gmOpenAfterWait)
			return
		}
	}
	tbxPost(func() {
		if gmOpenAfterGame.CompareAndSwap(target, gmOpenNone) {
			gmOpenScreenAfterGame(target)
		}
	})
}

// gmOpenScreenAfterGame opens what the row asked for. Main thread.
func gmOpenScreenAfterGame(target int32) {
	config := appConfig
	if config == nil {
		return
	}
	switch target {
	case gmOpenChatTarget:
		gmOpenChatScreen(config)
	case gmOpenVoiceTarget:
		if !chatVoiceTabOpen(config, true) {
			ShowToast("The Voice page is not available right now", ToastKindInfo)
		}
	}
}

// gmOpenChatScreen opens Chat on the community tab at the newest message, the
// way a chat notification's Open does (notifications_actions.go).
func gmOpenChatScreen(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	idx := sceneIndexExact(config, chatSceneName)
	if idx < 0 {
		ShowToast("Chat is not part of this setup", ToastKindInfo)
		return
	}
	if idx != currentSceneIndex {
		changeSceneTo(config, idx)
	}
	chatEnsureLoaded()
	chatSelectTab(chatTabCommunity)
	chatJumpToLatest()
}
