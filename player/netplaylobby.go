package main

import (
	"errors"
	"strings"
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

// netplayReconnectLast joins the last address the netplay panel connected to.
// It reuses the normal plan/launch path, so relay sessions and the reachability
// check behave exactly as they do from the panel.
func netplayReconnectLast(config *Config) error {
	game, ok := netplayLastGame()
	if !ok {
		return errors.New("play a game first")
	}
	address := strings.TrimSpace(netplayLastAddress)
	if address == "" {
		return errors.New("no previous netplay address; join a room first")
	}
	plan, err := netplayPlanFor(netplayJoin, game, address)
	if err != nil {
		return err
	}
	if err := netplayLaunch(plan, config); err != nil {
		return err
	}
	netplayLastAddress = plan.Session.rememberedAddress()
	return nil
}
