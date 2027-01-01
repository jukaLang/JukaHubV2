package main

// multiplayer_play.go — the shared model behind the Multiplayer Play screen
// and the in-game menu's join panel.
//
// Multiplayer Play is the Tools hub's room browser for netplay: it scans the
// LAN and the public lobby, matches every room to the local library, and lets
// the player pick a controller (RetroArch's player slot) before joining and
// launching the game. Both the Tools screen (multiplayer_play_ui.go) and the
// in-game menu (gamemenu_join.go) build rows and launch plans through this
// file, so the two entry points always list and join the same rooms.

import (
	"errors"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

const (
	// multiplayerPlayScene is the Multiplayer Play screen's scene name.
	multiplayerPlayScene = "MultiplayerPlay"
	// mpOnlineRowsMax bounds the public lobby rooms listed, as the netplay
	// panel does: a handheld list of more than a screenful is not browsable.
	mpOnlineRowsMax = 30
	// mpRoomsMax bounds every room the screen lists at once.
	mpRoomsMax = 40
)

// mpRoomRow is one room of the Multiplayer Play list, resolved up front so a
// frame never touches the library or core folders.
type mpRoomRow struct {
	room   netplayRoom
	key    string
	label  string
	detail string
	plan   netplayPlan
	err    string
	locked bool
	system string
	seats  int
}

// mpDiscoveryOn says whether Multiplayer Play started the shared netplay LAN
// scan, so leaving the screen (or launching a game) stops only its own scan.
var mpDiscoveryOn atomic.Bool

// mpStartDiscovery starts the shared LAN scan once for this visit.
func mpStartDiscovery() {
	if mpDiscoveryOn.Swap(true) {
		return
	}
	netplayStartDiscovery()
}

// mpStopDiscovery stops the shared LAN scan if Multiplayer Play started it.
func mpStopDiscovery() {
	if !mpDiscoveryOn.Swap(false) {
		return
	}
	netplayStopDiscovery()
}

// mpRestartDiscovery clears the heard rooms and starts a fresh scan at once.
func mpRestartDiscovery() {
	netplayStartDiscovery()
	mpDiscoveryOn.Store(true)
}

// mpRefreshOnlineIfStale asks the public lobby for its list when the last
// fetch is older than the netplay panel's own minute.
func mpRefreshOnlineIfStale() {
	if _, busy, _, _ := netplayOnlineSnapshot(); !busy && netplayOnlineStale(time.Minute) {
		netplayRefreshLobby()
	}
}

// mpEnsureLibrary makes sure the library index room matching reads is
// populated. Home's Tabs scan is adopted when it has a snapshot; otherwise the
// library's own scan starts once, and the row list picks it up when it lands.
func mpEnsureLibrary() {
	if len(gameLib.lib.Systems) == 0 && homeTabsLib.ready {
		gameLib.lib = homeTabsLib.report
		invalidateGameLibrarySystemsCache()
	}
	if len(gameLib.lib.Systems) == 0 && !gameLib.scanning {
		startGameLibraryScan()
	}
}

// mpSlotChoices are the controllers a joiner can ask for. P1 is the host's
// controller; a two-controller console offers Auto or Controller 2, and a
// console with more pads offers 3 and 4 too. Pure.
func mpSlotChoices(seats int) []int {
	if seats <= 2 {
		return []int{0, 2}
	}
	return []int{0, 2, 3, 4}
}

// mpSlotValid reports whether slot is one of the choices for seats. Pure.
func mpSlotValid(slot, seats int) bool {
	for _, s := range mpSlotChoices(seats) {
		if s == slot {
			return true
		}
	}
	return false
}

// mpSlotLabel is a controller choice's words. Pure.
func mpSlotLabel(slot int) string {
	if slot < 2 {
		return "Auto (first free)"
	}
	return "Controller " + strconv.Itoa(slot)
}

// mpSlotStatus is the line after stepping the controller choice. Pure.
func mpSlotStatus(slot int) string {
	if slot < 2 {
		return "Joining in the first free controller"
	}
	return "Joining as controller " + strconv.Itoa(slot) + " — if it is taken, RetroArch says so"
}

// mpJoinActionLabel is the join button's words for the chosen controller.
// Pure.
func mpJoinActionLabel(slot int) string {
	if slot < 2 {
		return "Join room"
	}
	return "Join as Controller " + strconv.Itoa(slot)
}

// mpBuildRoomRows lists the live rooms: LAN rooms first, then the public
// lobby's rooms whose game is in this library. Locked and unresolvable rooms
// stay listed with the reason they cannot be joined here.
func mpBuildRoomRows() []mpRoomRow {
	if !netplayEnabled(appConfig) {
		return nil
	}
	lan, _ := netplayLANSnapshot()
	online, _, _, _ := netplayOnlineSnapshot()
	index := netplayLibraryIndex()
	installed := netplayInstalledCores(netplayCoreDirs())
	retroArch := netplayRetroArchPath()
	rows := make([]mpRoomRow, 0, len(lan)+mpOnlineRowsMax)
	for _, room := range lan {
		if len(rows) >= mpRoomsMax {
			return rows
		}
		rows = append(rows, mpRoomRowFor(room, index, installed, retroArch))
	}
	listedOnline := 0
	for _, room := range online {
		if len(rows) >= mpRoomsMax || listedOnline >= mpOnlineRowsMax {
			break
		}
		if _, ok := netplayMatchGame(room, index); !ok {
			continue
		}
		rows = append(rows, mpRoomRowFor(room, index, installed, retroArch))
		listedOnline++
	}
	return rows
}

// mpRoomRowFor resolves one room's title, system, controller seats and join
// plan. The plan is cached on the row so a press does not rescan cores.
func mpRoomRowFor(room netplayRoom, index map[string][]libraryGame, installed map[string]string, retroArch string) mpRoomRow {
	row := mpRoomRow{room: room, key: room.key()}
	title := strings.TrimSpace(room.Title)
	if title == "" {
		title = strings.TrimSpace(room.File)
	}
	if title == "" {
		title = "Unknown game"
	}
	who := strings.TrimSpace(room.Nick)
	if who == "" {
		who = "Someone"
	}
	row.label = title + " · " + who
	system := strings.TrimSpace(room.System)
	if game, ok := netplayMatchGame(room, index); ok && strings.TrimSpace(game.System) != "" {
		system = game.System
	}
	password := ""
	if room.Locked {
		// Resolve the game and core behind a locked room, as the netplay
		// panel does, without ever joining with this placeholder.
		password = "\x00"
	}
	plan, err := netplayPlanForRoom(room, index, installed, retroArch, password)
	switch {
	case err == nil:
		row.plan = plan
		row.plan.Session.Password = ""
		if gameSystem := strings.TrimSpace(plan.Session.Game.System); gameSystem != "" {
			system = gameSystem
		}
		if room.Locked {
			row.locked = true
			row.err = "Password-protected — join from the game's Netplay panel"
		}
	case errors.Is(err, errNetplayLocked):
		row.locked = true
		row.err = "Password-protected — join from the game's Netplay panel"
	default:
		row.err = firstLine(err.Error())
	}
	row.system = system
	if system != "" {
		row.seats, _ = netplayMaxPlayersFor(system)
	}
	if row.seats < 2 {
		row.seats = 2
	}
	row.detail = mpRoomDetail(room, row.system, row.plan, row.err)
	return row
}

// mpRoomDetail is the smaller line under a room: where it is, who hosts it,
// its console and core, and why it cannot be joined when it cannot.
func mpRoomDetail(room netplayRoom, system string, plan netplayPlan, errText string) string {
	where := "On this Wi-Fi"
	if room.Source == netplayRoomOnline {
		where = "Online"
		if room.Country != "" {
			where += " (" + strings.ToUpper(room.Country) + ")"
		}
		if room.Relay != "" {
			where += " · relay"
		}
	}
	parts := []string{where}
	if system != "" {
		parts = append(parts, system)
	}
	if plan.Core != "" {
		parts = append(parts, netplayCoreLabel(plan.Core))
	} else if core := strings.TrimSuffix(strings.TrimSpace(room.Core), "_libretro"); core != "" {
		parts = append(parts, core)
	}
	if errText != "" {
		parts = append(parts, errText)
	} else {
		parts = append(parts, "ready")
	}
	return strings.Join(parts, " · ")
}

// mpPlanForRow turns a room row and a controller choice into the launch plan.
// A controller not offered by the room's console falls back to Auto.
func mpPlanForRow(row mpRoomRow, slot int) (netplayPlan, error) {
	if row.err != "" {
		return netplayPlan{}, errors.New(row.err)
	}
	plan := row.plan
	if !mpSlotValid(slot, row.seats) {
		slot = 0
	}
	plan.Link.Slot = slot
	return plan, nil
}

// mpJoinToast is the confirmation after joining a room. Pure.
func mpJoinToast(row mpRoomRow, plan netplayPlan, slot int) string {
	who := strings.TrimSpace(row.room.Nick)
	if who == "" {
		who = "the host"
	}
	msg := "Joining " + who + " in " + plan.Session.Game.Label()
	if slot >= 2 {
		msg += " as controller " + strconv.Itoa(slot)
	}
	return msg
}

// mpRoomCountText is the screen's room count for its header. Pure.
func mpRoomCountText(n int) string {
	return pluralizeCount(n, "room", "rooms")
}
