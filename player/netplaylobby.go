package main

import (
	"errors"
	"path/filepath"
	"strings"
	"sync"
)

// netplayAvailableRooms returns the real rooms the existing netplay system
// knows about: LAN rooms heard by the discovery beacon and the public lobby
// list. The feature screen is a view of these, not a second lobby.
func netplayAvailableRooms() []netplayRoom {
	lan, _ := netplayLANSnapshot()
	online, _, _, _ := netplayOnlineSnapshot()
	out := make([]netplayRoom, 0, len(lan)+len(online))
	out = append(out, lan...)
	out = append(out, online...)
	return out
}

// netplayRefreshRooms starts a LAN scan and asks for the online list again.
func netplayRefreshRooms() {
	netplayStartDiscovery()
	netplayRefreshLobby()
}

func netplayLastGame() (libraryGame, bool) {
	recents := recentGames()
	if len(recents) == 0 || strings.TrimSpace(recents[0].Path) == "" {
		return libraryGame{}, false
	}
	return libraryGame{Path: recents[0].Path, System: recents[0].System, Title: recents[0].Title}, true
}

// netplayOpenLastGamePanel opens the full netplay panel for the most recent
// game, where hosting, LAN/online room matching, relays and passwords already
// live.
func netplayOpenLastGamePanel() error {
	if !netplayEnabled(appConfig) {
		return errors.New("netplay is off — turn LAN play on in Quick Settings")
	}
	game, ok := netplayLastGame()
	if !ok {
		return errors.New("play a game first")
	}
	openNetplayPanel(game)
	return nil
}

// netplayLastJoin is the last room this visit joined, exactly as it was
// launched (game, core, password, player slot), so Reconnect goes back to that
// room and not to whatever was played since.
var netplayLastJoin struct {
	mu   sync.Mutex
	plan netplayPlan
	ok   bool
}

// netplayNoteJoined records a join that started. A join over a link is not
// kept: its bridge closes with the game, so the invite has to be opened again.
func netplayNoteJoined(plan netplayPlan) {
	netplayLastJoin.mu.Lock()
	defer netplayLastJoin.mu.Unlock()
	if plan.Session.Tunnel != "" {
		netplayLastJoin.plan, netplayLastJoin.ok = netplayPlan{}, false
		return
	}
	netplayLastJoin.plan, netplayLastJoin.ok = plan, true
}

// netplayReconnectLast joins that room again through the normal launch path,
// so relay sessions and the reachability check behave as they do from the panel.
func netplayReconnectLast(config *Config) error {
	if !netplayEnabled(config) {
		return errors.New("netplay is off — turn LAN play on in Quick Settings")
	}
	netplayLastJoin.mu.Lock()
	plan, ok := netplayLastJoin.plan, netplayLastJoin.ok
	netplayLastJoin.mu.Unlock()
	if !ok {
		return errors.New("no room to go back to; join a room first")
	}
	if !regularFile(plan.Session.Game.Path) {
		return errors.New("ROM is missing: " + filepath.Base(plan.Session.Game.Path))
	}
	return netplayLaunch(plan, config)
}
