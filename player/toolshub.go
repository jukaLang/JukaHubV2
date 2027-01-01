package main

// toolshub.go — the Tools hub: one full-screen page for every tool.
//
// It replaced two older screens. The config's "Misc" scene was a page of
// shortcut buttons (Terminal, Cron, Net Speed …) and the Tools overlay was a
// modal of thirty-five tiles (the FTP & IP panel) that the Misc page opened
// with an "FTP & IP" button. Neither showed what needed a network, the overlay
// buried Watch Party and the toolkits under its network rows, and the user
// had two "Tools" screens with a "Classic Tools" tile pointing from one to the
// other. Now:
//
//   - Tools is this Go-owned scene, injected in memory (ensureToolsHubScene),
//     with Watch Party first, then the toolkits, connectivity, the system tools
//     and updates/support, each a section of glass tiles;
//   - every network tool moved to its own Network tools page
//     (nettoolsscreen.go), and the Wi-Fi picker became a page as well
//     (wifiscreen.go);
//   - the IP address sits in the header's top-right corner as a chip that
//     copies it when pressed;
//   - a tile the network cannot serve is dimmed with a "Needs Wi-Fi" or
//     "Needs internet" tag and explains itself when pressed.
//
// The three pages share their scene plumbing here: the injected scenes, the
// scene-entry hook core.go calls, and the click/wheel/key hooks main.go calls.

import (
	"context"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	toolsHubSceneName = "Tools"
	netToolsSceneName = "NetworkTools"
	wifiScrSceneName  = "WiFi"
	// toolsHubLegacyScene is the classic Tools page this hub replaced. Configs
	// written before the hub still carry it; ensureToolsHubScene retires it.
	toolsHubLegacyScene = "Misc"
)

// toolsHubSlowValues are the tile values that read the disk (installed tools,
// the security posture). They refresh when the hub opens and every 15 s
// while it stays open, not on every rebuild.
type toolsHubSlowValues struct {
	toolbox      string
	toolboxReady bool
	audit        string
	auditReady   bool
	security     string
	securityWarn bool
	at           time.Time
}

// toolsHubDiskValues are the card values read from the card: the toolbox and
// audit counts.
type toolsHubDiskValues struct {
	toolbox      string
	toolboxReady bool
	audit        string
	auditReady   bool
}

// toolsHubDisk holds the last card read and the read in flight. The read stats
// every tool path and walks PATH for every audit tool: done on the UI thread
// it held the screen for 1.6 s when the hub opened (tmp/scenes-final.log), so
// it runs on a goroutine; the hub shows the last values until it lands.
var toolsHubDisk struct {
	mu       sync.Mutex
	values   toolsHubDiskValues
	inFlight bool
}

// toolsHubReadDiskFn reads the card-backed values; tests replace it.
var toolsHubReadDiskFn = toolsHubReadDisk

// toolsHubReadDisk is the card read: the toolbox summary and the security
// audit count.
func toolsHubReadDisk() toolsHubDiskValues {
	var v toolsHubDiskValues
	v.toolbox = toolboxSummaryValue()
	v.toolboxReady = toolboxInstalledCount() > 0
	installed := secAuditInstalledCount()
	v.audit = strconv.Itoa(installed) + " of " + strconv.Itoa(len(secAuditCatalog())) + " installed"
	v.auditReady = installed > 0
	return v
}

// toolsHubDiskSnapshot is the last published card read.
func toolsHubDiskSnapshot() toolsHubDiskValues {
	toolsHubDisk.mu.Lock()
	defer toolsHubDisk.mu.Unlock()
	return toolsHubDisk.values
}

// toolsHubDiskNewer reports whether a card read published values the hub has
// not shown yet.
func toolsHubDiskNewer() bool {
	v := toolsHubDiskSnapshot()
	s := &toolsHub.slow
	return v.toolbox != s.toolbox || v.toolboxReady != s.toolboxReady || v.audit != s.audit || v.auditReady != s.auditReady
}

// toolsHub is the hub's state: its tiles, its focus and the slow values.
var toolsHub = struct {
	page    toolsHubPage
	tiles   []toolsHubTile
	builtAt time.Time
	slow    toolsHubSlowValues
}{page: newToolsHubPage()}

// toolsHubWiFiName is the connected network's name, read off the render thread
// when the hub opens so the Wi-Fi tile can say where the device is connected.
var toolsHubWiFiName struct {
	mu   sync.Mutex
	ssid string
	at   time.Time
	busy bool
}

// The two hub actions that run in the background report through a toast; the
// flags stop a second press from starting a second run.
var (
	toolsHubCacheRunning atomic.Bool
	toolsHubDiscRunning  atomic.Bool
)

// ── Scenes ────────────────────────────────────────────────────────────────

// ensureToolsHubScene gives the Tools hub, the Network tools page, the Wi-Fi
// page and the Calculator a scene each, in memory, like ensureAlarmScene: the
// shipped configs carry none of them and the user's config file is never
// rewritten for it. It also retires the classic "Misc" page: buttons that
// pointed at it now open the hub, and the scene itself is dropped, so an
// older config on the card shows the same single Tools screen as a new one.
// Idempotent; called at startup and after every config reload.
func ensureToolsHubScene(config *Config) {
	if config == nil {
		return
	}

	toolsHubEnsureScenes(config)
	// The three pages are drawn and driven by Go. A button another feature
	// injected into one of them would win the keyboard from the page (the
	// element dispatch runs first), so their element lists stay empty.
	for i := range config.Scenes {
		switch config.Scenes[i].Name {
		case toolsHubSceneName, netToolsSceneName, wifiScrSceneName:
			config.Scenes[i].Elements = nil
			config.Scenes[i].Layout = ""
		}
	}
}

// toolsHubEnsureScenes appends whichever of the pages' scenes are missing.
// Appending never moves an existing scene, so it is safe on the live config;
// the entry points call it in case a config was swapped underneath them.
func toolsHubEnsureScenes(config *Config) {
	if config == nil {
		return
	}
	toolsHubEnsureScene(config, toolsHubSceneName, "T", "Tools")
	toolsHubEnsureScene(config, netToolsSceneName, "", "Network tools")
	toolsHubEnsureScene(config, wifiScrSceneName, "", "Wi-Fi")
	toolsHubEnsureScene(config, "Calculator", "C", "Quick math with history")
	// The Synth (synth.go) is reached from this hub and the Start menu. The
	// Pads (pads.go) are its last page, so the hub has one tile for both.
	synthEnsureScene(config)
	// So are the everyday apps: Notes, Tasks, Voice Memos, Paint, Stopwatch,
	// Pomodoro and Solitaire (osapps.go).
	osAppsEnsureScenes(config)
	// Machines physics sandbox (machines.go).
	machinesEnsureScene(config)
	// Controller Mode's page (ctlmode.go).
	ctlModeEnsureScene(config)
	// Connection check, What's using space, Verify a file and the Screen
	// test (toolspages.go).
	toolsPagesEnsureScenes(config)
}

// toolsHubEnsureScene appends a scene when no scene of that name exists.
func toolsHubEnsureScene(config *Config, name, icon, description string) {
	if sceneIndexExact(config, name) >= 0 {
		return
	}
	config.Scenes = append(config.Scenes, SceneConfig{
		Name:        name,
		Icon:        icon,
		Description: description,
	})
}

// toolsHubOpen opens the Tools hub at its top (cross-area contract: Home, the
// Start menu, the "tools_open" trigger and every other entry point call it).
// Coming back from a tool goes through the scene history instead and keeps
// the tile that was used.
func toolsHubOpen(config *Config) {
	if config == nil {
		return
	}
	toolsHubEnsureScenes(config)
	idx := sceneIndexExact(config, toolsHubSceneName)
	if idx < 0 {
		return
	}
	// The hub replaces the panel it was opened from, and a fresh visit shows
	// every tool, not the last search (toolsearch.go).
	qs.open = false
	toolsHubFind.query, toolsHubFind.typing = "", false
	toolsHub.page.reset()
	if idx == currentSceneIndex {
		toolsHubEnter(config)
		return
	}
	changeSceneTo(config, idx)
}

// toolsScenesEnter runs when a scene transition lands (core.go calls it for
// every scene). Each page loads what it shows as it opens: the hub's values,
// the Network tools probes that need no input, the Wi-Fi scan.
func toolsScenesEnter(config *Config, name string) {
	// The everyday apps load what they show too, and the one being left saves
	// (osapps.go). So do the small tool pages (toolspages.go).
	osAppsSceneEnter(config, name)
	toolsPagesEnter(config, name)
	switch name {
	case toolsHubSceneName:
		toolsHubEnter(config)
	case netToolsSceneName:
		netToolsEnter(config)
	case wifiScrSceneName:
		wifiScrEnter(config)
	}
}

// toolsHubTourScene is the scene the first-run tour was drawn over when one of
// its rows opened a page (the Wi-Fi page, the Tools hub). Pages are scenes,
// not modal panels, so the tour cannot wait for "the panel to close"; it waits
// for the user to come back to this scene instead.
var toolsHubTourScene string

// toolsHubTourMark remembers the scene the tour is on before a row navigates.
func toolsHubTourMark() {
	toolsHubTourScene = ""
	if appConfig != nil && currentSceneIndex >= 0 && currentSceneIndex < len(appConfig.Scenes) {
		toolsHubTourScene = appConfig.Scenes[currentSceneIndex].Name
	}
}

// toolsHubTourReset forgets the mark (a new tour starts where it is).
func toolsHubTourReset() { toolsHubTourScene = "" }

// toolsHubTourAway reports whether a tour row took the user to another scene
// that they have not come back from yet. The tour hides and lets the keys
// through meanwhile, exactly as it does under a modal panel.
func toolsHubTourAway() bool {
	if toolsHubTourScene == "" || appConfig == nil || currentSceneIndex < 0 || currentSceneIndex >= len(appConfig.Scenes) {
		return false
	}
	return appConfig.Scenes[currentSceneIndex].Name != toolsHubTourScene
}

// toolsScenesCurrent names the current scene when it is one of the three
// tools pages, or "".
func toolsScenesCurrent(config *Config) string {
	if config == nil || currentSceneIndex < 0 || currentSceneIndex >= len(config.Scenes) {
		return ""
	}
	switch name := config.Scenes[currentSceneIndex].Name; name {
	case toolsHubSceneName, netToolsSceneName, wifiScrSceneName:
		return name
	}
	return ""
}

// toolsScenesHandleKey gives the tools pages their keys before the generic
// element dispatch, the way Patch and Alarm get theirs. It steps aside while
// the top bar holds the focus, so the bar's own handler answers.
func toolsScenesHandleKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !toolsHubRingVisible() {
		return false
	}
	switch toolsScenesCurrent(config) {
	case toolsHubSceneName:
		return toolsHubKey(e, config)
	case netToolsSceneName:
		return netToolsKey(e, config)
	case wifiScrSceneName:
		return wifiScrKey(e, config)
	}
	return false
}

// toolsScenesClick routes a click or tap on a tools page.
func toolsScenesClick(mx, my int32, config *Config) bool {
	if toolsPagesClick(mx, my, config) {
		return true
	}
	switch toolsScenesCurrent(config) {
	case toolsHubSceneName:
		return toolsHubClick(mx, my, config)
	case netToolsSceneName:
		return netToolsClick(mx, my, config)
	case wifiScrSceneName:
		return wifiScrClick(mx, my, config)
	}
	return false
}

// toolsScenesWheel scrolls a tools page (or its open sheet).
func toolsScenesWheel(config *Config, y int32) bool {
	if toolsPagesWheel(config, y) {
		return true
	}
	switch toolsScenesCurrent(config) {
	case toolsHubSceneName:
		return toolsHub.page.wheel(y)
	case netToolsSceneName:
		return netToolsWheel(y)
	case wifiScrSceneName:
		return wifiScrWheel(y)
	}
	return false
}

// toolsScenesFooterHints is the footer for a tools page, following its open
// sheet the way Patch's footer follows its dialog. hints is the default
// navigate/open/back row.
func toolsScenesFooterHints(name string, hints []FooterHint) []FooterHint {
	// The small tool pages follow their focus and their sheet (toolspages.go).
	if pageHints, ok := toolsPagesFooterHints(name); ok {
		return pageHints
	}
	switch name {
	case toolsHubSceneName:
		if toolsHub.page.chip {
			return []FooterHint{{Button: "D-Pad", Label: "Navigate"}, {Button: "A", Label: "Copy IP"}, {Button: "B", Label: "Back"}}
		}
		// Search and pins (toolsearch.go).
		return toolsHubFindHints(append(hints, FooterHint{Button: "L1/R1", Label: "Section"}))
	case netToolsSceneName:
		return netToolsFooterHints(hints)
	case wifiScrSceneName:
		return wifiScrFooterHints(hints)
	}
	return hints
}

// ── Hub ───────────────────────────────────────────────────────────────────

// toolsHubEnter refreshes everything the hub shows as it opens.
func toolsHubEnter(config *Config) {
	toolsHubRefreshSlow(config)
	toolsHubRebuild(config)
	toolsHubRefreshWiFiName()
	toolsHub.page.follow = true
}

// toolsHubRefreshSlow reads the values that touch the disk. The card values
// are read on a background task (toolsHubDisk): the report takes the last
// ones at once and starts a read when none runs, and the new values reach the
// hub when it finishes (toolsHubDiskNewer).
func toolsHubRefreshSlow(config *Config) {
	s := &toolsHub.slow
	toolsHubDisk.mu.Lock()
	if !toolsHubDisk.inFlight {
		toolsHubDisk.inFlight = true
		go func() {
			v := toolsHubReadDiskFn()
			toolsHubDisk.mu.Lock()
			toolsHubDisk.values = v
			toolsHubDisk.inFlight = false
			toolsHubDisk.mu.Unlock()
			frameMarkDirty()
		}()
	}
	v := toolsHubDisk.values
	toolsHubDisk.mu.Unlock()
	s.toolbox, s.toolboxReady = v.toolbox, v.toolboxReady
	s.audit, s.auditReady = v.audit, v.auditReady
	s.security, s.securityWarn = securityPostureValue(config)
	s.at = time.Now()
}

// toolsHubRefreshWiFiName reads the connected network's name in the
// background; the Wi-Fi tile shows it on the next rebuild.
func toolsHubRefreshWiFiName() {
	toolsHubWiFiName.mu.Lock()
	if toolsHubWiFiName.busy || (!toolsHubWiFiName.at.IsZero() && time.Since(toolsHubWiFiName.at) < 20*time.Second) {
		toolsHubWiFiName.mu.Unlock()
		return
	}
	toolsHubWiFiName.busy = true
	toolsHubWiFiName.mu.Unlock()
	started := runSceneTask(func(context.Context) {
		ssid := ""
		if st, err := wifiReadStatus(); err == nil && st.Connected {
			ssid = st.SSID
		}
		toolsHubWiFiName.mu.Lock()
		toolsHubWiFiName.ssid = ssid
		toolsHubWiFiName.at = time.Now()
		toolsHubWiFiName.busy = false
		toolsHubWiFiName.mu.Unlock()
	})
	if !started {
		toolsHubWiFiName.mu.Lock()
		toolsHubWiFiName.busy = false
		toolsHubWiFiName.mu.Unlock()
	}
}

// toolsHubWiFiSSID is the last network name read, or "". Screenshot mode
// names a stand-in network instead (screenshotmode.go).
func toolsHubWiFiSSID() string {
	toolsHubWiFiName.mu.Lock()
	defer toolsHubWiFiName.mu.Unlock()
	if toolsHubWiFiName.ssid != "" && shotModeOn() {
		return shotSSID
	}
	return toolsHubWiFiName.ssid
}

// toolsHubRebuild rebuilds the tiles and keeps the focus on the same tool. A
// new search lands on its first result instead.
func toolsHubRebuild(config *Config) {
	focusID := ""
	if c := toolsHub.page.cursor; c >= 0 && c < len(toolsHub.tiles) {
		focusID = toolsHub.tiles[c].id
	}
	net := toolsHubReadNet()
	searchWas := toolsHubFind.applied
	// The search and the pins shape the list (toolsearch.go).
	toolsHub.tiles = toolsHubFindApply(toolsHubBuildTiles(config, net, toolsHub.slow, toolsHubWiFiSSID()), net)
	if toolsHubFind.applied != searchWas {
		focusID = ""
		toolsHub.page.reset()
	}
	toolsHub.builtAt = time.Now()
	if focusID != "" {
		if i := toolsHubIndexOf(toolsHub.tiles, focusID); i >= 0 {
			toolsHub.page.cursor = i
		}
	}
	toolsHub.page.clampCursor(len(toolsHub.tiles))
}

// toolsHubBuildTiles is the hub's tile list, in display order. A tile whose
// screen this config does not have is left out rather than drawn dead.
func toolsHubBuildTiles(config *Config, net toolsHubNet, slow toolsHubSlowValues, ssid string) []toolsHubTile {
	tiles := make([]toolsHubTile, 0, 24)
	has := func(scene string) bool { return sceneIndexExact(config, scene) >= 0 }

	// TOGETHER — Watch Party leads the page.
	party := toolsHubTile{
		id: "party", section: "Together", sectionIcon: "users",
		label: "Watch Party", icon: "party", need: toolsHubNeedLAN, wide: true,
		value: "Watch the same stream together on Wi-Fi or online, with a shared queue",
	}
	if partyActive() {
		party.tone = toolsHubToneGood
		party.value = "You are in a room"
		if invite := partyInviteText(); invite != "" {
			party.value = "In a room · invite " + invite
		}
	}
	tiles = append(tiles, party)
	// Party Mode: the game show friends play from their phones
	// (partymode_ui.go).
	if has(pmodeSceneName) {
		tiles = append(tiles, pmodeHubTile())
	}
	// Local play sits beside it: players joining with their own pads, and
	// pass and play (hotseat_ui.go). Multiplayer Play is the network room
	// browser (multiplayer_play_ui.go).
	tiles = append(tiles, hotseatToolsTile(), multiplayerPlayToolsTile())
	// Multiplayer room: online rooms that pick Netplay or shared controllers
	// for the game and emulator (multiplayer_ui.go).
	multi := toolsHubTile{
		id: "multiplayer", section: "Together", sectionIcon: "users",
		label: "Multiplayer room", icon: "gamepad",
		value: "Host a game online; friends join with their own controller",
	}
	if multiplayerActive() {
		multi.tone = toolsHubToneGood
		multi.value = "In a multiplayer room"
		if invite := multiplayerInviteText(); invite != "" {
			multi.value = "In a room · invite " + invite
		}
	}
	tiles = append(tiles, multi)
	// Your other JukaHubs: who is playing what on this Wi-Fi, and saves kept
	// the same across devices (peer.go, nearby.go, ssync.go).
	tiles = append(tiles, nearbyHubTile(), ssyncHubTile())
	// Your mail and calendars, beside the saves that follow you
	// (mailcal_ui.go).
	tiles = append(tiles, mailcalHubTile())

	// EVERYDAY APPS — Notes, Tasks, Voice Memos, Paint, the clocks and the
	// Calculator (osapps.go), and the QR maker (qrmaker.go).
	apps := append(osAppsHubTiles(has), qrMakerHubTile())
	if apps[0].section == "" {
		apps[0].section, apps[0].sectionIcon = "Everyday apps", "apps"
	}
	tiles = append(tiles, apps...)

	// TOOLKITS
	toolbox := toolsHubTile{
		id: "toolbox", section: "Toolkits", sectionIcon: "toolbox",
		label: "Toolbox", icon: "toolbox", value: slow.toolbox,
	}
	if slow.toolboxReady {
		toolbox.tone = toolsHubToneGood
	}
	audit := toolsHubTile{id: "audit", label: "Audit toolkit", icon: "audit", value: slow.audit}
	if slow.auditReady {
		audit.tone = toolsHubToneGood
	}
	security := toolsHubTile{id: "sectrust", label: "Security & trust", icon: "shield", value: slow.security}
	if slow.securityWarn {
		security.tone = toolsHubToneWarn
	}
	tiles = append(tiles, toolbox, audit, security)
	// Ubuntu's arm64 programs on the handheld (linuxpkg_ui.go): only there.
	if linuxPkgSupported() {
		tiles = append(tiles, linuxPkgHubTile())
	}
	// Java programs and JukaHub's own Java (javaui.go): everywhere.
	if has(javaSceneName) {
		tiles = append(tiles, javaHubTile())
	}

	// CONNECTIVITY
	network := toolsHubTile{
		id: "nettools", section: "Connectivity", sectionIcon: "network",
		label: "Network tools", icon: "network",
		value: "File servers, probes and lookups",
	}
	switch ftp, ssh := ftpSrv.Running(), sshSrv.Running(); {
	case ftp && ssh:
		network.value, network.tone = "FTP and SFTP are on", toolsHubToneGood
	case ftp:
		network.value, network.tone = "FTP server is on", toolsHubToneGood
	case ssh:
		network.value, network.tone = "SFTP server is on", toolsHubToneGood
	}
	wifi := toolsHubTile{id: "wifi", label: "Wi-Fi", icon: "wifi", value: "Not connected — choose a network"}
	switch {
	case net.ip != "" && ssid != "":
		wifi.value, wifi.tone = ssid, toolsHubToneGood
	case net.ip != "":
		wifi.value, wifi.tone = "Connected · "+net.ip, toolsHubToneGood
	default:
		wifi.icon = "wifi-off"
	}
	tiles = append(tiles, network, wifi)
	// Every step from Wi-Fi to the internet, checked in one press
	// (conncheck_ui.go); no need, it is what to run when offline.
	tiles = append(tiles, connCheckHubTile())
	// The card as a drive on a computer, over WebDAV (davshare_ui.go).
	tiles = append(tiles, davShareHubTile())
	// The handheld as a Wi-Fi network of its own, on the firmware's hotspot
	// tools (hotspot.go); a PC shares its connection from its own settings.
	if hotspotSupported() {
		hs := toolsHubTile{id: "hotspot", label: "Hotspot", icon: "radar", value: hotspotTileValue()}
		if hotspotHoldsRadio() {
			hs.tone = toolsHubToneGood
		}
		tiles = append(tiles, hs)
	}
	if has("NetSpeed") {
		tiles = append(tiles, toolsHubTile{
			id: "netspeed", label: "Net speed", icon: "speed",
			need: toolsHubNeedInternet, value: "Download, upload and ping",
		})
	}
	// The handheld as a game controller for a PC or phone (ctlmode_ui.go).
	// No network need: its Bluetooth link works offline.
	if has(ctlModeSceneName) {
		tiles = append(tiles, toolsHubTile{id: "ctlmode", label: "Controller Mode", icon: "gamepad", value: "Play PC and phone games with this handheld"})
	}

	// SYSTEM
	system := make([]toolsHubTile, 0, 12)
	if has("Terminal") {
		system = append(system, toolsHubTile{id: "terminal", label: "Terminal", icon: "terminal", value: "Run commands on this device"})
		system = append(system, toolsHubTile{id: "cmddeck", label: "Commands", icon: "list", value: "Ready-made commands, no typing"})
	}
	if has("Cron") {
		system = append(system, toolsHubTile{id: "sched", label: "Scheduled tasks", icon: "schedule", value: "Timed jobs and startup items"})
	}
	if has("Hardware") {
		system = append(system, toolsHubTile{id: "hardware", label: "Hardware monitor", icon: "hardware", value: "CPU, memory and temperature"})
	}
	if has("DiskSpace") {
		system = append(system, toolsHubTile{id: "disk", label: "Disk space", icon: "disk", value: "How full each drive is"})
	}
	// What fills a drive, folder by folder (spaceuse_ui.go), and one file's
	// checksums (filecheck_ui.go).
	system = append(system, spaceUseHubTile(), fileCheckHubTile())
	// The collection at a glance, and the same scan as a CSV (collection.go).
	system = append(system,
		toolsHubTile{id: "collection", label: "Collection overview", icon: "rom", value: "Games, covers, saves and free space in one look"},
		toolsHubTile{id: "exportlib", label: "Export game list", icon: "logs", value: "Every game as a CSV for a spreadsheet"},
	)
	// The guided hands-on check of this device, with its report (devcheck_ui.go),
	// and the display's own test cards (screentest.go).
	system = append(system, devCheckHubTile(), screenTestHubTile())
	// The games' SD card: health flags, read test, fake card test
	// (cardcheck_ui.go); handheld only.
	if cardCheckSupported() {
		system = append(system, cardCheckHubTile())
	}
	// The one-press card clean-up (cardsweep_ui.go): swap file, old logs,
	// backups, junk, caches and update leftovers.
	system = append(system, cardSweepHubTile())
	// The two handheld-only tools: what is on the USB-C port (usbotg.go) and
	// the battery gauge's calibration cycle (batterycal.go). A PC has neither
	// a sysfs USB role switch nor a fuel gauge JukaHub can read.
	if P().IsHandheld() {
		usb := toolsHubTile{id: "usbotg", label: "USB & OTG", icon: "plug", value: usbOtgTileValue()}
		if usb.value == "" {
			usb.value = "Sticks, pads and DACs on USB-C"
		}
		system = append(system, usb)
		// The handheld as a controller for a computer (usbpad_ui.go).
		if usbPadSupported() {
			pad := toolsHubTile{id: "usbpad", label: "USB controller", icon: "gamepad", value: usbPadTileValue()}
			if usbPadOn() {
				pad.tone = toolsHubToneGood
			}
			system = append(system, pad)
		}
		batt := toolsHubTile{id: "battcal", label: "Battery calibration", icon: "battery", value: batteryCalTileValue()}
		if batt.value == "" {
			batt.value = "Teach the gauge your battery"
		}
		system = append(system, batt)
	}
	if has("Benchmark") {
		system = append(system, toolsHubTile{id: "benchmark", label: "Benchmark", icon: "benchmark", value: "Storage read and write speed"})
	}
	if has("LogExporter") {
		system = append(system, toolsHubTile{id: "logs", label: "Logs", icon: "logs", value: "Export logs for a bug report"})
	}
	cache := toolsHubTile{id: "cache", label: "Clear cache", icon: "broom", value: "Thumbnails and saved lookups"}
	if toolsHubCacheRunning.Load() {
		cache.value, cache.tone = "Clearing…", toolsHubToneBusy
	}
	system = append(system, cache)
	system = append(system, toolsHubTile{id: "powertools", label: "Power tools", icon: "power", value: "Files · Scripts · Sync"})
	disc := toolsHubTile{id: "disc", label: "Disc helpers", icon: "disc", value: "Cue sheets and multi-disc playlists"}
	if toolsHubDiscRunning.Load() {
		disc.value, disc.tone = "Checking your disc games…", toolsHubToneBusy
	}
	system = append(system, disc)
	system = append(system, cueGenToolsTile()) // CUE Generator (cuegen.go)
	system = append(system, toolsHubTile{id: "rommgr", label: "ROM manager", icon: "rom", value: "File loose games, BIOS and duplicates"})
	system = append(system, toolsHubTile{id: "rommcloud", label: "RomM server", icon: "rom", value: "Your server's games, covers, saves and BIOS"})
	// The Calculator is one of the everyday apps above.
	if has(synthSceneName) {
		system = append(system, toolsHubTile{id: "synth", label: "Synth", icon: "synth", value: "Groovebox and 64 pads: one app"})
	}
	// The trophy room is injected on demand (trophyOpenRoom), so its tile is
	// there whatever the config carries. Its value is the live count, which is
	// what makes the tile worth opening; trophySummary is cached between frames.
	trophies := toolsHubTile{id: "trophies", label: "Trophies & playtime", icon: "trophy", value: "Your stats and badges"}
	if earned, shown := trophySummary(); shown > 0 {
		trophies.value = strconv.Itoa(earned) + " of " + strconv.Itoa(shown) + " earned"
	}
	system = append(system, trophies)
	// What the Game Boy games printed (gbprinter_ui.go).
	system = append(system, gbpHubTile())
	system[0].section, system[0].sectionIcon = "System", "cpu"
	tiles = append(tiles, system...)

	// YOUR SETUP — experience packs, the settings as one file, and backups
	// (xpack.go, cfgdoc.go, bkup.go).
	packs := toolsHubTile{
		id: "xpack", section: "Your setup", sectionIcon: "sparkles",
		label: "Themes", icon: "sparkles",
		value: "Retro Arcade, Movie Night and more in one switch",
	}
	if name := xpackLabelCache; name != "" {
		packs.value, packs.tone = "Using "+name, toolsHubToneGood
	}
	cfgTile := toolsHubTile{id: "cfgdoc", label: "Config", icon: "code", value: "What you changed, as one file to diff and share"}
	if up := cfgdocUpstreamLabel(config); up != "" {
		cfgTile.value, cfgTile.tone = up+" since the last update", toolsHubToneWarn
	}
	backup := toolsHubTile{id: "bkup", label: "Backup & restore", icon: "backup", value: "Your whole setup in one file for any device"}
	if bkupAutoEnabled(config) {
		backup.value, backup.tone = "Weekly backup is on", toolsHubToneGood
	}
	tiles = append(tiles, packs, cfgTile, backup)
	// Everything onto a new SD card, checked (sdmove_ui.go): handheld only.
	if sdMoveSupported() {
		tiles = append(tiles, sdMoveHubTile())
	}

	// UPDATES & SUPPORT
	support := make([]toolsHubTile, 0, 3)
	if has("Patch") {
		updates := toolsHubTile{id: "updates", label: "Updates", icon: "update", value: "Updates, packages and rollback"}
		if updateAvailable() {
			updates.value, updates.tone = "Update "+availableUpdateLabel()+" is ready", toolsHubToneWarn
		}
		support = append(support, updates)
	}
	support = append(support,
		toolsHubTile{id: "bug", label: "Report a bug", icon: "bug", value: "Send a report with diagnostics"},
		toolsHubTile{id: "community", label: "Community & support", icon: "community", value: "What's new, help and feedback"},
	)
	support[0].section, support[0].sectionIcon = "Updates & support", "update"
	tiles = append(tiles, support...)

	toolsHubApplyNeeds(tiles, net)
	return tiles
}

// toolsHubHeaderGlyph is the header's icon, built once.
var toolsHubHeaderGlyph = func(r *sdl.Renderer, box sdl.Rect, _ sdl.Color) {
	DrawHomeIcon(r, "tools", box, false)
}

// toolsHubHeader is the hub's page bar. The subtitle says what the network
// allows, so the dimmed tiles below explain themselves at a glance.
func toolsHubHeader(net toolsHubNet) UIPageHeader {
	sub := "Share, fix and tinker — everything that is not a game or a video"
	subInk := sdl.Color{}
	switch {
	case net.ip == "":
		sub, subInk = "Offline — tools that need Wi-Fi are dimmed until you connect", ColorToastWarn
	case !net.online:
		sub, subInk = "No internet on this Wi-Fi — tools that need it are dimmed", ColorToastWarn
	}
	return UIPageHeader{
		Title:         "Tools",
		Subtitle:      sub,
		SubtitleColor: StatusInk(subInk),
		TitleSize:     menuTitleSize,
		Glyph:         toolsHubHeaderGlyph,
	}
}

// renderToolsHub draws the hub: Home's backdrop, the page, then the shared
// status bar and footer on top.
func renderToolsHub(renderer *sdl.Renderer, config *Config) {
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)
	// A letter typed into the search rebuilds at once (toolsearch.go), and a
	// finished card read (toolsHubDisk) shows on the next frame.
	if toolsHub.tiles == nil || time.Since(toolsHub.builtAt) > time.Second || toolsHubFindStale() || toolsHubDiskNewer() {
		if time.Since(toolsHub.slow.at) > 15*time.Second || toolsHubDiskNewer() {
			toolsHubRefreshSlow(config)
		}
		toolsHubRebuild(config)
	}
	net := toolsHubReadNet()
	header := toolsHubHeader(net)
	toolsHubFindHeader(&header, len(toolsHub.tiles))
	toolsHubDrawPage(renderer, config, &toolsHub.page, header, toolsHub.tiles, net.ip, toolsHubRingVisible())
	if len(toolsHub.tiles) == 0 && toolsHubFind.applied != "" {
		toolsHubFindDrawEmpty(renderer, config, header, net.ip)
	}
	renderStatusBar(renderer, config)
	renderFooter(renderer, config)
	renderer.SetDrawColor(0, 0, 0, 255)
	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	renderer.SetClipRect(nil)
}

// toolsHubPress is A / Enter on the hub: the chip copies the address, a tile
// opens its tool.
func toolsHubPress(config *Config) {
	if toolsHub.page.chip {
		toolsHubCopyIP()
		return
	}
	toolsHubActivate(config, toolsHub.page.cursor)
}

// toolsHubActivateSound is PlayActivateSound, replaced in tests that drive the
// activation path without opening the audio device.
var toolsHubActivateSound = PlayActivateSound

// The two collection tools' launches are variables so a test can prove the
// tile dispatch reaches them without opening a sheet.
var (
	collectionOverviewLaunch = collectionOverviewOpen
	libraryExportLaunch      = libraryExportOpen
)

// toolsHubActivate opens the tool behind tile idx. A dimmed tile says what it
// needs and stays on the hub: it never navigates anywhere unexpected.
func toolsHubActivate(config *Config, idx int) {
	if idx < 0 || idx >= len(toolsHub.tiles) {
		return
	}
	t := toolsHub.tiles[idx]
	if t.blocked != "" {
		ShowToast(toolsHubBlockedMessage(t.label, t.blocked), ToastKindWarning)
		return
	}
	// A pinned copy opens what its tile opens; a Network tools tool found by
	// the search opens that page on it (toolsearch.go).
	id := toolsHubBaseID(t.id)
	if id != "powertools" {
		// Power tools plays its own sound as it opens.
		toolsHubActivateSound()
	}
	if spec, ok := strings.CutPrefix(id, toolsNetPrefix); ok {
		netToolsOpenAt(config, spec)
		return
	}
	if osAppsHubActivate(config, id) {
		return
	}
	switch id {
	case "party":
		partyOpenScreen(config)
	case "partymode":
		pmodeOpenScreen(config)
	case "localplay":
		hotseatOpen(config)
	case "multiplayerplay":
		multiplayerPlayOpen(config)
	case "multiplayer":
		multiplayerOpenScreen(config)
	case "nearby":
		nearbyOpenScreen(config)
	case "ssync":
		ssyncOpenScreen(config)
	case "mailcal":
		mailcalOpenSettings(config)
	case "toolbox":
		tbxOpenScreen(config)
	case "audit":
		auditOpenScreen(config)
	case "sectrust":
		sectrustOpenScreen(config)
	case "linuxpkg":
		linuxPkgOpenScreen(config)
	case "java":
		javaOpenScreen(config)
	case "nettools":
		netToolsOpen(config)
	case "wifi":
		wifiScrOpen(config)
	case "hotspot":
		hotspotOpenScreen(config)
	case "netspeed":
		toolsHubOpenScene(config, "NetSpeed")
	case "ctlmode":
		ctlModeOpen(config)
	case "conncheck":
		connCheckOpen(config)
	case "spaceuse":
		spaceUseOpen(config, "")
	case "filecheck":
		fileCheckOpen(config, "")
	case "screentest":
		screenTestOpen(config)
	case "qrmaker":
		qrMakerOpen(config)
	case "unitconv":
		toolsHubOpenScene(config, "UnitConverter")
	case "terminal":
		toolsHubOpenScene(config, "Terminal")
	case "cmddeck":
		cmdDeckOpenFromAnywhere(config, "")
	case "sched":
		schedOpen(config)
	case "hardware":
		toolsHubOpenScene(config, "Hardware")
	case "disk":
		toolsHubOpenScene(config, "DiskSpace")
	case "usbotg":
		usbOtgOpenScreen(config)
	case "usbpad":
		usbPadOpenScreen(config)
	case "battcal":
		batteryCalOpenScreen(config)
	case "devcheck":
		devCheckOpenScreen(config)
	case "cardcheck":
		cardCheckOpenScreen(config)
	case "cardcleanup":
		cardCleanupOpen(config)
	case "netdrive":
		davShareOpenScreen(config)
	case "benchmark":
		toolsHubOpenScene(config, "Benchmark")
	case "logs":
		toolsHubOpenScene(config, "LogExporter")
	case "cache":
		toolsHubClearCache()
	case "powertools":
		openPowerTools(config)
	case "disc":
		toolsHubRunDiscHelpers()
	case "cuegen":
		cueGenNow(nil) // cuegen.go
	case "collection":
		collectionOverviewLaunch(config)
	case "exportlib":
		libraryExportLaunch(config)
	case "rommgr":
		rommOpen(config)
	case "rommcloud":
		rommCloudOpen(config)
	case "synth":
		toolsHubOpenScene(config, synthSceneName)
	case "trophies":
		trophyOpenRoom(config)
	case "gbprinter":
		gbpBookOpenScene(config)
	case "xpack":
		xpackOpenGallery(config)
	case "cfgdoc":
		cfgdocOpenInspector(config)
	case "bkup":
		bkupOpenScreen(config)
	case "sdmove":
		sdMoveOpenScreen(config)
	case "updates":
		toolsHubOpenScene(config, "Patch")
	case "bug":
		bugrepOpenScreen(config)
	case "community":
		openCommunityPanel(config, communityPageHome)
	}
}

// toolsHubOpenScene switches to a config scene by its exact name. A missing
// scene is reported, never replaced by Home (findSceneIndex's fallback).
func toolsHubOpenScene(config *Config, name string) {
	idx := sceneIndexExact(config, name)
	if idx < 0 {
		ShowToast(sceneDisplayName(name)+" is not part of this build", ToastKindInfo)
		return
	}
	if reason, blocked := offlineSceneBlock(name); blocked {
		ShowToast(reason, ToastKindWarning)
		return
	}
	changeSceneTo(config, idx)
}

// toolsHubClearCache empties the shared cache (artwork lookups, feeds) off the
// render thread, the job the classic page's "Clear Cache" button did inline.
func toolsHubClearCache() {
	if !toolsHubCacheRunning.CompareAndSwap(false, true) {
		ShowToast("Already clearing the cache", ToastKindInfo)
		return
	}
	go func() {
		defer toolsHubCacheRunning.Store(false)
		db, err := openSharedCache("jukahub.cache")
		if err == nil {
			err = cacheClear(db)
		}
		if err != nil {
			ShowToast("Could not clear the cache: "+firstLine(err.Error()), ToastKindError)
			return
		}
		ShowToast("Cache cleared — artwork and lookups load fresh", ToastKindSuccess)
	}()
}

// toolsHubRunDiscHelpers writes the missing cue sheets and playlists in the
// background: walking a card full of disc images is too slow for a frame.
func toolsHubRunDiscHelpers() {
	if !toolsHubDiscRunning.CompareAndSwap(false, true) {
		ShowToast("Disc helpers are already running", ToastKindInfo)
		return
	}
	ShowToast("Checking your disc games…", ToastKindInfo)
	go func() {
		defer toolsHubDiscRunning.Store(false)
		report := generateDiscHelpers(romLibraryRoots())
		kind := ToastKindInfo
		switch {
		case report.Created() == 0 && len(report.Errors) > 0:
			kind = ToastKindError
		case len(report.Errors) > 0:
			kind = ToastKindWarning
		case report.Created() > 0:
			kind = ToastKindSuccess
		}
		ShowToast(report.Summary(), kind)
	}()
}

// ── Hub input ─────────────────────────────────────────────────────────────

// toolsHubKey is the hub's keyboard.
func toolsHubKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	p := &toolsHub.page
	switch e.Keysym.Sym {
	case sdl.K_UP:
		return p.move(toolsHub.tiles, 0, -1)
	case sdl.K_DOWN:
		return p.move(toolsHub.tiles, 0, 1)
	case sdl.K_LEFT:
		return p.move(toolsHub.tiles, -1, 0)
	case sdl.K_RIGHT:
		return p.move(toolsHub.tiles, 1, 0)
	case sdl.K_PAGEUP:
		p.jumpSection(toolsHub.tiles, -1)
	case sdl.K_PAGEDOWN:
		p.jumpSection(toolsHub.tiles, 1)
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		toolsHubPress(config)
	case sdl.K_y, sdl.K_SLASH:
		// Search and pins (toolsearch.go); Ctrl+F searches too.
		toolsHubSearchOpen()
	case sdl.K_f:
		if e.Keysym.Mod&sdl.KMOD_CTRL == 0 {
			return false
		}
		toolsHubSearchOpen()
	case sdl.K_x:
		toolsHubPinFocused()
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b:
		// B clears a search before it leaves the hub.
		if !toolsHubSearchClear() {
			goBackScene(config)
		}
	default:
		return false
	}
	return true
}

// toolsHubPad is the hub's controller.
func toolsHubPad(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	p := &toolsHub.page
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		return p.move(toolsHub.tiles, 0, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		return p.move(toolsHub.tiles, 0, 1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		return p.move(toolsHub.tiles, -1, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		return p.move(toolsHub.tiles, 1, 0)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		p.jumpSection(toolsHub.tiles, -1)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		p.jumpSection(toolsHub.tiles, 1)
	case sdl.CONTROLLER_BUTTON_A:
		toolsHubPress(config)
	case sdl.CONTROLLER_BUTTON_Y:
		// Search and pins (toolsearch.go).
		toolsHubSearchOpen()
	case sdl.CONTROLLER_BUTTON_X:
		toolsHubPinFocused()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		// B clears a search before it leaves the hub.
		if !toolsHubSearchClear() {
			goBackScene(config)
		}
	default:
		return false
	}
	return true
}

// toolsHubClick is a click or tap on the hub: the chip copies, a tile takes
// the focus and opens. A miss is left for the bars.
func toolsHubClick(mx, my int32, config *Config) bool {
	p := &toolsHub.page
	if p.chipRect.W > 0 && hitTouchTarget(p.chipRect, mx, my) {
		p.chip = true
		toolsHubCopyIP()
		return true
	}
	if i := p.hitTile(mx, my); i >= 0 {
		p.chip = false
		p.cursor = i
		p.wantX = -1
		toolsHubActivate(config, i)
		return true
	}
	return false
}

// toolsHubScene registers the hub with the scene registry.
type toolsHubScene struct{ sceneBase }

func (toolsHubScene) render(r *sdl.Renderer, c *Config) bool {
	renderToolsHub(r, c)
	return true
}

func (toolsHubScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return toolsHubKey(e, c)
}

func (toolsHubScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return toolsHubPad(e, c)
}

func init() { registerScene(toolsHubScene{sceneBase{name: toolsHubSceneName}}) }
