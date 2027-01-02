package main

// gamemenu_host.go — the in-game menu's Host game row.
//
// The Menu / Select + L2 menu already lets a player join a room (gamemenu_join.go);
// this row hosts the game that is running instead. Hosting a join link means
// quitting the paused game and starting it again the way the Netplay panel's
// "Host with a join link" row does (netTunnelHostBegin), because RetroArch and
// PPSSPP only open their host server at launch. Once the public link answers,
// netTunnelHostAnnounce posts it in community Chat (mirrored to Discord), where
// a friend can join as a player or watch as an observer.

import (
	"strings"
	"sync/atomic"
	"time"
)

// gmHost is the in-game menu's Host game row, numbered after gmJoin.
const gmHost gmItem = 171

// gmHostAfterGame is set from the host press until the old game has quit and
// netTunnelHostBegin has been called for the current game.
var gmHostAfterGame atomic.Bool

// gmHostCurrentGame is the library game behind the running screen child. The
// library records the newest launch, and the overlay tracks the same title.
func gmHostCurrentGame() (libraryGame, bool) {
	game, ok := netplayLastGame()
	if !ok || strings.TrimSpace(game.Path) == "" {
		return libraryGame{}, false
	}
	if s := gaSessionSnapshot(); s.running && strings.TrimSpace(s.title) != "" &&
		strings.TrimSpace(game.Title) != "" && !strings.EqualFold(strings.TrimSpace(game.Title), strings.TrimSpace(s.title)) {
		return libraryGame{}, false
	}
	if strings.TrimSpace(game.Title) == "" {
		game.Title = gameDisplayTitle(game.Path)
	}
	return game, true
}

// gmHostLabel is the row's title and the smaller line under it.
func gmHostLabel() (string, string) {
	if !netplayEnabled(appConfig) {
		return "Host game", "LAN play is off — turn it on in Quick Settings"
	}
	if !IsOnline() {
		return "Host game", "Needs internet — post a join link to Discord chat"
	}
	game, ok := gmHostCurrentGame()
	if !ok {
		return "Host game", "No library game is running"
	}
	if _, live := netTunnelHostLivePlan(game.Path); live {
		return "Host game", "Join link is live — A posts it to Discord chat again"
	}
	return "Host game", "Post a join link to Discord chat — friends join as players or observers"
}

// gmHostStart hosts the running game: the paused game quits, the screen comes
// back, and the game starts again with the join link server open. Main thread.
func gmHostStart(config *Config) {
	if !netplayEnabled(config) {
		ShowToast("Netplay is off · turn LAN play on in Quick Settings", ToastKindInfo)
		return
	}
	game, ok := gmHostCurrentGame()
	if !ok {
		ShowToast("Host a library game first", ToastKindInfo)
		return
	}
	if live, ok := netTunnelHostLivePlan(game.Path); ok {
		PlayActivateSound()
		netplayShareInviteToChat(live)
		return
	}
	if !IsOnline() {
		ShowToast("Connect to the internet to post a join link", ToastKindWarning)
		return
	}
	if reason, ok := netplayReadiness(game); !ok {
		ShowToast("Cannot host: "+firstLine(reason), ToastKindWarning)
		return
	}
	if !gmHostAfterGame.CompareAndSwap(false, true) {
		ShowToast("Still opening the last host — try again in a moment", ToastKindInfo)
		return
	}
	PlayActivateSound()
	ShowToast("Hosting "+game.Label()+" — reopening it with a join link for Discord chat", ToastKindInfo)
	gmQuitGame()
	go gmHostWaitForScreen(game)
}

// gmHostWaitForScreen waits for the paused game to quit and the screen to come
// back (the game switcher's own wait), then starts the host on the main loop.
func gmHostWaitForScreen(game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			gmHostAfterGame.Store(false)
			logWarn("multiplayer", "waiting for the game to quit failed: %v", r)
		}
	}()
	deadline := time.Now().Add(gswAfterGameWait)
	for {
		time.Sleep(gswAfterGamePoll)
		if !gameScreenSuspended() && !gmQuitting.Load() {
			break
		}
		if time.Now().After(deadline) {
			gmHostAfterGame.Store(false)
			logInfo("multiplayer", "the game did not hand the screen back within %s; game not hosted", gswAfterGameWait)
			tbxPost(func() {
				ShowToast("The game did not close in time — not hosted", ToastKindWarning)
			})
			return
		}
	}
	tbxPost(func() {
		gmHostAfterGame.Store(false)
		if err := netTunnelHostBegin(game, appConfig); err != nil {
			ShowToast("Could not host: "+firstLine(err.Error()), ToastKindError)
		}
	})
}
