package main

// netplay.go — LAN play for emulated consoles, without a link cable.
//
// Handhelds that support a link cable (Game Boy, GBA, GBC, SNES, Mega Drive…)
// can play together, but a cable needs both consoles to be in the same room and
// the right adapter. RetroArch already carries the same link-cable protocols
// over TCP, so one device hosts and the other joins over the Wi-Fi both are
// already on. That is the whole feature: pick a game, host or join, and both
// sides run the same core and the same ROM with netplay switched on.
//
// RetroArch is the engine here deliberately: standalone emulators (PPSSPP,
// melonDS, DraStic…) each ship their own incompatible link emulation, so a
// generic "link over Wi-Fi" button has no protocol to speak. The one exception
// is the PSP, whose multiplayer runs in JukaHub's own PPSSPP over a join link
// (netplay_ppsspp.go) instead of being forced into RetroArch, which cannot
// carry it. A console whose core is missing or whose link play RetroArch
// cannot carry is refused with a reason instead of being launched into a
// silent single-player session.

import (
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// netplayDefaultPort is RetroArch's own default netplay TCP port. Both sides
// pass it explicitly so neither depends on whatever is saved in retroarch.cfg.
const netplayDefaultPort = 55435

type netplayRole uint8

const (
	netplayIdle netplayRole = iota
	netplayHost
	netplayJoin
)

// netplaySession is the shared description of a LAN game: who is hosting, which
// game, and the TCP endpoint both sides agree on.
type netplaySession struct {
	Role netplayRole
	Game libraryGame
	Host string
	Port int

	// Relay is the relay session of an online room (netplay_rooms.go): the
	// joiner connects to the relay at Host:Port and names the session.
	Relay string

	// Online hosts publicly through RelayServer (a netplayRelays ID).
	Online      bool
	RelayServer string

	// Password is a locked room's password for this launch only; it reaches
	// RetroArch through --appendconfig and is never written to the config.
	Password string

	// Engine says which program carries the game. Zero is RetroArch; the PSP
	// runs in JukaHub's own PPSSPP (netplay_ppsspp.go).
	Engine netplayEngine

	// Tunnel and TunnelToken are the join link a tunnel host publishes
	// (netplay_tunnel.go): the public https base and the room code guarding
	// its streams. They travel in Chat and the Share sheet instead of an
	// address the other player types.
	Tunnel      string
	TunnelToken string

	// Spectate is a joiner watching the room as an observer instead of taking
	// a player seat (RetroArch's --spectate / netplay_start_as_spectator).
	Spectate bool
}

// netplayEngine names the program a session's game runs in.
type netplayEngine uint8

const (
	// netplayEngineRA is a RetroArch netplay session (netplay.go).
	netplayEngineRA netplayEngine = iota
	// netplayEnginePSP is a PSP session in JukaHub's own PPSSPP
	// (netplay_ppsspp.go).
	netplayEnginePSP
)

// address is the "ip:port" string the other player types in.
func (s netplaySession) address() string {
	if strings.TrimSpace(s.Host) == "" {
		return ""
	}
	port := s.Port
	if port <= 0 || port > 65535 {
		port = netplayDefaultPort
	}
	return net.JoinHostPort(s.Host, strconv.Itoa(port))
}

// rememberedAddress is the address form Join by address keeps, so a rematch
// is one press: a relayed room's "host|port|session" (a relay carries the
// game, so the session is part of the address), or the plain "host:port".
func (s netplaySession) rememberedAddress() string {
	if s.Relay == "" {
		return s.address()
	}
	port := s.Port
	if port <= 0 || port > 65535 {
		port = netplayDefaultPort
	}
	return s.Host + "|" + strconv.Itoa(port) + "|" + s.Relay
}

// netplayPlan is a session with everything the launch needs resolved up front,
// so a missing emulator or core is an error before the screen goes black.
type netplayPlan struct {
	Session   netplaySession
	RetroArch string
	Core      string
	Nick      string

	// AppendConfig is the --appendconfig overlay a host is started with.
	AppendConfig string

	// Link is the wireless-adapter mode and the joiner's player slot
	// (netplay_link.go).
	Link netplayLinkOpts
}

// netplayCoreSet maps a console to the libretro cores that can carry its link
// protocol, best first. Keys are normalised names (see normaliseLauncherName),
// so a folder called "GBA", "Game Boy Advance" or "Nintendo - Game Boy Advance"
// all resolve to the same set.
type netplayCoreSet struct {
	keys        []string
	label       string
	cores       []string
	unsupported string
}

var netplayCoreTable = []netplayCoreSet{
	{
		keys:  []string{"gba", "gameboyadvance", "mgba", "vba", "visualboyadvance"},
		label: "Game Boy Advance",
		cores: []string{"mgba_libretro", "vba_next_libretro", "gpsp_libretro"},
	},
	{
		keys:  []string{"gb", "gbc", "gameboy", "gameboycolor", "gambatte", "sameboy"},
		label: "Game Boy",
		cores: []string{"gambatte_libretro", "sameboy_libretro"},
	},
	{
		keys:  []string{"snes", "sfc", "supernintendo", "superfamicom", "snes9x", "bsnes"},
		label: "SNES",
		cores: []string{"snes9x_libretro", "snes9x2005_plus_libretro", "bsnes_libretro"},
	},
	{
		keys:  []string{"nes", "fc", "famicom", "fceux", "nestopia", "mesen"},
		label: "NES",
		cores: []string{"fceumm_libretro", "nestopia_libretro", "mesen_libretro", "quicknes_libretro"},
	},
	{
		keys:  []string{"md", "megadrive", "genesis", "megadrivegenesis", "genesisplusgx", "segagenesis"},
		label: "Mega Drive / Genesis",
		cores: []string{"genesis_plus_gx_libretro", "picodrive_libretro"},
	},
	{
		keys:  []string{"mastersystem", "segamastersystem", "sms"},
		label: "Master System",
		cores: []string{"genesis_plus_gx_libretro"},
	},
	{
		keys:  []string{"segacd", "megacd"},
		label: "Sega CD",
		cores: []string{"genesis_plus_gx_libretro"},
	},
	{
		keys:  []string{"32x", "mega32x", "segagenesis32x"},
		label: "32X",
		cores: []string{"picodrive_libretro"},
	},
	{
		keys:  []string{"gg", "gamegear"},
		label: "Game Gear",
		cores: []string{"genesis_plus_gx_libretro"},
	},
	{
		keys:  []string{"n64", "nintendo64", "mupen64plus", "mupen64"},
		label: "Nintendo 64",
		cores: []string{"mupen64plus_next_libretro", "parallel_n64_libretro"},
	},
	{
		keys:  []string{"psx", "ps", "ps1", "playstation", "pcsx", "pcsxrearmed"},
		label: "PlayStation",
		cores: []string{"pcsx_rearmed_libretro", "swanstation_libretro", "mednafen_psx_libretro", "beetle_psx_libretro"},
	},
	{
		keys:  []string{"saturn", "sat", "segasaturn", "yabause", "kronos"},
		label: "Saturn",
		cores: []string{"yabause_libretro", "kronos_libretro", "mednafen_saturn_libretro"},
	},
	{
		keys:  []string{"dreamcast", "dc", "flycast"},
		label: "Dreamcast",
		cores: []string{"flycast_libretro"},
	},
	{
		keys:  []string{"arcade", "mame", "fbneo", "fba"},
		label: "Arcade",
		cores: []string{"fbneo_libretro", "mame2003_plus_libretro", "mame2010_libretro"},
	},
	{
		keys:  []string{"pce", "pcengine", "turbografx", "turbografx16", "pcecd"},
		label: "PC Engine",
		cores: []string{"mednafen_pce_libretro", "mednafen_pce_fast_libretro", "beetle_pce_fast_libretro"},
	},
	{
		keys:  []string{"atari2600", "a2600", "2600", "stella"},
		label: "Atari 2600",
		cores: []string{"stella_libretro", "stella2014_libretro"},
	},
	{
		keys:  []string{"neogeo", "neo"},
		label: "Neo Geo",
		cores: []string{"fbneo_libretro"},
	},
	{
		keys:        []string{"neogeocd", "neogeocdneogeo"},
		label:       "Neo Geo CD",
		unsupported: "Neo Geo CD games run in Neo Geo cores' CD mode, which RetroArch netplay cannot carry",
	},
	{
		keys:  []string{"neogeopocketcolor", "neogeopocket", "ngpc"},
		label: "Neo Geo Pocket Color",
		cores: []string{"mednafen_ngp_libretro"},
	},
	{
		keys:  []string{"wonderswancolor", "wonderswan", "wsc"},
		label: "WonderSwan Color",
		cores: []string{"mednafen_wswan_libretro"},
	},
	{
		keys:  []string{"atari5200", "a5200"},
		label: "Atari 5200",
		cores: []string{"a5200_libretro"},
	},
	{
		keys:  []string{"atari7800", "a7800"},
		label: "Atari 7800",
		cores: []string{"prosystem_libretro"},
	},
	{
		keys:  []string{"atarilynx", "lynx"},
		label: "Atari Lynx",
		cores: []string{"handy_libretro"},
	},
	{
		keys:  []string{"virtualboy", "vb"},
		label: "Virtual Boy",
		cores: []string{"beetle_vb_libretro"},
	},
	{
		keys:  []string{"pokemini", "pokemonmini", "pokmonmini"},
		label: "Pokemon Mini",
		cores: []string{"pokemini_libretro"},
	},
	{
		keys:  []string{"vectrex"},
		label: "Vectrex",
		cores: []string{"vecx_libretro"},
	},
	{
		keys:        []string{"psp", "playstationportable", "ppsspp"},
		label:       "PlayStation Portable",
		unsupported: "PSP link play lives inside PPSSPP's own Ad-Hoc mode, not RetroArch netplay",
	},
	{
		keys:        []string{"nds", "nintendods", "ds", "melonds", "desmume", "drastic"},
		label:       "Nintendo DS",
		unsupported: "DS download play needs melonDS's own multiplayer; install melonDS and use its local mode",
	},
}

var (
	// Test seams, matching the *_override variables used elsewhere.
	netplayRetroArchOverride string
	netplayCoreDirsOverride  []string
	netplayPortOverride      int
	netplayListenProbe       = netplayCanListen
	netplayReachProbe        = netplayReachable
)

// netplayCoreSetFor finds the console table entry for a library system name.
// Exact matches win; a longer key inside the name is the fallback so vendor
// prefixed folder names still resolve.
func netplayCoreSetFor(system string) (netplayCoreSet, bool) {
	name := normaliseLauncherName(system)
	if name == "" {
		return netplayCoreSet{}, false
	}
	for _, set := range netplayCoreTable {
		for _, key := range set.keys {
			if key == name {
				return set, true
			}
		}
	}
	best := -1
	bestLen := 0
	for i, set := range netplayCoreTable {
		for _, key := range set.keys {
			if len(key) < 4 || !strings.Contains(name, key) {
				continue
			}
			if len(key) > bestLen {
				best, bestLen = i, len(key)
			}
		}
	}
	if best >= 0 {
		return netplayCoreTable[best], true
	}
	return netplayCoreSet{}, false
}

// netplayCoreCandidates lists the core base names to look for, preferred first.
// Empty when the console has no RetroArch link path.
func netplayCoreCandidates(system string) []string {
	set, ok := netplayCoreSetFor(system)
	if !ok || set.unsupported != "" {
		return nil
	}
	return append([]string(nil), set.cores...)
}

// netplaySupportNote explains why a console cannot use LAN play. Empty means it
// can (the core still has to be installed).
func netplaySupportNote(system string) string {
	set, ok := netplayCoreSetFor(system)
	if !ok {
		label := strings.TrimSpace(system)
		if label == "" {
			label = "this console"
		}
		return "LAN play needs a RetroArch core; none is mapped for " + label
	}
	return set.unsupported
}

// parseNetplayAddress accepts what a person actually types: "192.168.1.5",
// "192.168.1.5:55435", "hostname", "[fe80::1]:55435". A bare address gets the
// default port.
func parseNetplayAddress(raw string, defPort int) (string, int, error) {
	if defPort <= 0 || defPort > 65535 {
		defPort = netplayDefaultPort
	}
	text := strings.TrimSpace(raw)
	text = strings.TrimSpace(strings.TrimSuffix(text, "/"))
	if text == "" {
		return "", 0, errors.New("enter the other device's address")
	}
	if strings.ContainsAny(text, " \t\n") {
		return "", 0, fmt.Errorf("%q is not an address", raw)
	}

	host, portText := text, ""
	switch {
	case strings.HasPrefix(text, "["):
		// Bracketed IPv6, with or without a port.
		if h, p, err := net.SplitHostPort(text); err == nil {
			host, portText = h, p
		} else {
			host = strings.Trim(text, "[]")
		}
	case strings.Count(text, ":") == 1:
		i := strings.LastIndexByte(text, ':')
		host, portText = text[:i], text[i+1:]
	case strings.Count(text, ":") > 1:
		// Bare IPv6: every colon belongs to the address.
		host = text
	}
	host = strings.Trim(strings.TrimSpace(host), "[]")
	if host == "" {
		return "", 0, errors.New("enter the other device's address")
	}

	port := defPort
	if portText != "" {
		p, err := strconv.Atoi(portText)
		if err != nil || p <= 0 || p > 65535 {
			return "", 0, fmt.Errorf("port %q is not a number between 1 and 65535", portText)
		}
		port = p
	}
	return host, port, nil
}

// parseNetplayRelayAddress accepts RetroArch's relayed-room form,
// "relay-host|port|session", with or without the spaces a sentence puts
// around it. Anything else (two parts, four, a bad host, port or session) is
// refused, so it never reaches RetroArch's argv.
func parseNetplayRelayAddress(raw string) (string, int, string, error) {
	text := strings.TrimSpace(raw)
	parts := strings.Split(text, "|")
	if len(parts) != 3 {
		return "", 0, "", errors.New("a relayed room's address is host|port|session")
	}
	host := strings.TrimSpace(parts[0])
	if !netplaySafeHost(host) {
		return "", 0, "", errors.New("the relayed room's address is not usable")
	}
	port, err := strconv.Atoi(strings.TrimSpace(parts[1]))
	if err != nil || port <= 0 || port > 65535 {
		return "", 0, "", errors.New("the relayed room's port is not usable")
	}
	session := strings.TrimSpace(parts[2])
	if !netplaySafeSession(session) {
		return "", 0, "", errors.New("the relayed room's session is not usable")
	}
	return host, port, session, nil
}

// netplayRetroArchNames are the RetroArch binaries a RetroArch folder can
// hold: the upstream name, then TrimUI's own builds. The stock and CrossMix
// images ship only ra64.trimui (ra32.trimui on the oldest firmware), so looking
// for "retroarch" alone reported the handheld's RetroArch as missing.
var netplayRetroArchNames = []string{"retroarch", "ra64.trimui", "ra32.trimui", "retroarch64"}

// netplayCardRetroArch finds RetroArch on the SD cards in roots: the card's
// RetroArch folder first, then a RetroArch app folder.
func netplayCardRetroArch(roots []string) string {
	for _, root := range roots {
		root = strings.TrimSpace(root)
		if root == "" {
			continue
		}
		for _, dir := range []string{filepath.Join(root, "RetroArch"), filepath.Join(root, "Apps", "RetroArch")} {
			for _, name := range netplayRetroArchNames {
				if p := filepath.Join(dir, name); regularFile(p) {
					return p
				}
			}
		}
	}
	return ""
}

// netplayRetroArchMissing is the "RetroArch not found" message, naming the
// folders the handheld looked in so a report says where. Room rows build it on
// every rebuild, so the folders are logged once per card, not per call.
func netplayRetroArchMissing() string {
	if !IsTrimuiDevice() {
		return "RetroArch not found — install it from Emulators, or set JUKAHUB_RETROARCH"
	}
	card := childEnvFirmwareCard()
	if raPathChanged("netplay-missing", card) {
		logWarn("netplay", "no RetroArch binary (%s) in %s or %s, in the launch scripts or anywhere on the card, nor JUKAHUB_RETROARCH",
			strings.Join(netplayRetroArchNames, ", "), filepath.Join(card, "RetroArch"), filepath.Join(card, "Apps", "RetroArch"))
	}
	return "RetroArch not found on " + card + " (searched its RetroArch folders, the launch scripts and the card) — install it from Emulators, or set JUKAHUB_RETROARCH"
}

// netplayTrimuiBuild reports whether path is TrimUI's own RetroArch build.
func netplayTrimuiBuild(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	return strings.HasPrefix(name, "ra64.") || strings.HasPrefix(name, "ra32.")
}

// netplayRetroArchPath finds the RetroArch binary. JUKAHUB_RETROARCH wins so a
// non-standard install can be pointed at without a code change.
func netplayRetroArchPath() string {
	// An explicit override is only honoured when it points at a real file, so a
	// stale path still reports "RetroArch not found" instead of failing later.
	for _, override := range []string{netplayRetroArchOverride, os.Getenv("JUKAHUB_RETROARCH")} {
		if p := strings.TrimSpace(override); p != "" && regularFile(p) {
			return p
		}
	}
	// The card JukaHub runs from, then the handheld's usual mount points. Not
	// on Windows: a TrimUI card in a reader holds an ARM Linux RetroArch.
	if !IsWindows() {
		if p := netplayCardRetroArch([]string{trimuiSDRootFn(), "/mnt/SDCARD", "/mnt/sdcard"}); p != "" {
			return p
		}
		// Then the wider search (rafind.go): more folders, a running RetroArch,
		// the paths the launch scripts name, and a walk of the card.
		if loc := raLocateDevice(); loc.Bin != "" {
			return loc.Bin
		}
	} else if p := emuWinExe("RetroArch"); p != "" {
		// The RetroArch the Emulators page lists — the one it installed,
		// C:\RetroArch-Win64, Steam's, a registry install. Netplay looked
		// only for a "retroarch" with no .exe beside JukaHub and on PATH, so
		// it said "RetroArch not found" next to a RetroArch tile.
		return p
	}
	candidates := []string{
		"/usr/trimui/RetroArch/retroarch",
		"/usr/trimui/RetroArch/ra64.trimui",
		"/usr/bin/retroarch",
		"/usr/local/bin/retroarch",
	}
	if dir, err := P().DataDir(); err == nil && dir != "" {
		candidates = append(candidates,
			filepath.Join(dir, "RetroArch", "retroarch"),
			filepath.Join(dir, "retroarch", "retroarch"),
			filepath.Join(dir, "RetroArch", "retroarch.exe"),
		)
	}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates,
			filepath.Join(filepath.Dir(exe), "RetroArch", "retroarch"),
			filepath.Join(filepath.Dir(exe), "retroarch", "retroarch"),
			filepath.Join(filepath.Dir(exe), "RetroArch", "retroarch.exe"),
		)
	}
	for _, candidate := range candidates {
		if regularFile(candidate) {
			return candidate
		}
	}
	for _, name := range []string{"retroarch", "retroarch.exe"} {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

// netplayCoreDirs lists the folders a core may live in. The RetroArch cores
// folder is the canonical one; a portable build keeps its cores next to the
// binary, which is the common case on a desktop copy.
func netplayCoreDirs() []string {
	if len(netplayCoreDirsOverride) > 0 {
		return append([]string{}, netplayCoreDirsOverride...)
	}
	var dirs []string
	if override := strings.TrimSpace(os.Getenv("JUKAHUB_RETROARCH_CORES")); override != "" {
		dirs = append(dirs, override)
	}
	if exe := netplayRetroArchPath(); exe != "" {
		dirs = append(dirs, filepath.Join(filepath.Dir(exe), "cores"))
		if netplayTrimuiBuild(exe) {
			// TrimUI's build keeps its cores in .retroarch/cores beside it.
			dirs = append(dirs, filepath.Join(filepath.Dir(exe), ".retroarch", "cores"))
		}
	}
	dirs = append(dirs, retroArchCoreDirs()...)
	seen := map[string]bool{}
	out := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		clean := filepath.Clean(dir)
		if seen[clean] {
			continue
		}
		seen[clean] = true
		out = append(out, clean)
	}
	return out
}

// netplayCorePath resolves the installed core file for a console, preferring the
// earlier (better supported) core in the table over a later one in another dir.
func netplayCorePath(system string, dirs []string) string {
	for _, name := range netplayCoreCandidates(system) {
		for _, dir := range dirs {
			for _, ext := range []string{".so", ".dll", ".dylib"} {
				p := filepath.Join(dir, name+ext)
				if regularFile(p) {
					return p
				}
			}
		}
	}
	return ""
}

// netplayPort returns the port both sides use for a session.
func netplayPort() int {
	if netplayPortOverride > 0 && netplayPortOverride <= 65535 {
		return netplayPortOverride
	}
	return netplayDefaultPort
}

// netplayNickname is the name the other player sees. It reuses the display name
// already configured for chat, trimmed to what a RetroArch picker shows.
func netplayNickname() string {
	name := strings.TrimSpace(chatDisplayName())
	if name == "" {
		name = "JukaHub"
	}
	name = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f:
			return -1
		case r == ' ':
			return '_'
		}
		return r
	}, name)
	runes := []rune(name)
	if len(runes) > 20 {
		name = string(runes[:20])
	}
	return name
}

// netplayPlanFor validates everything a launch needs and builds the session.
// A failure here is a message the user can act on, never a black screen.
func netplayPlanFor(role netplayRole, game libraryGame, rawAddress string) (netplayPlan, error) {
	if role != netplayHost && role != netplayJoin {
		return netplayPlan{}, errors.New("choose host or join")
	}
	if strings.TrimSpace(game.Path) == "" {
		return netplayPlan{}, errors.New("no game selected")
	}
	if !regularFile(game.Path) {
		return netplayPlan{}, fmt.Errorf("ROM is missing: %s", filepath.Base(game.Path))
	}
	if note := netplaySupportNote(game.System); note != "" {
		return netplayPlan{}, errors.New(note)
	}
	if strings.TrimSpace(game.Title) == "" {
		game.Title = gameDisplayTitle(game.Path)
	}

	plan := netplayPlan{Nick: netplayNickname()}
	plan.RetroArch = netplayRetroArchPath()
	if plan.RetroArch == "" {
		return netplayPlan{}, errors.New(netplayRetroArchMissing())
	}
	plan.Core = netplayCorePath(game.System, netplayCoreDirs())
	if plan.Core == "" {
		label := strings.TrimSpace(game.System)
		if set, ok := netplayCoreSetFor(game.System); ok && set.label != "" {
			label = set.label
		}
		return netplayPlan{}, fmt.Errorf("no RetroArch core for %s — install one from Emulators", label)
	}

	plan.Session = netplaySession{Role: role, Game: game, Port: netplayPort()}
	switch role {
	case netplayHost:
		ip := localIPv4()
		if ip == "" {
			return netplayPlan{}, errors.New("no Wi-Fi address yet — connect to a network, then host again")
		}
		plan.Session.Host = ip
	case netplayJoin:
		// A relayed room's "host|port|session" (RetroArch's --connect form
		// since 1.10) joins through the relay; anything else is a host:port.
		if host, port, session, err := parseNetplayRelayAddress(rawAddress); err == nil {
			plan.Session.Host, plan.Session.Port, plan.Session.Relay = host, port, session
		} else if strings.Contains(rawAddress, "|") {
			return netplayPlan{}, errors.New("a relayed room's address is host|port|session — or join it from its link")
		} else {
			host, port, err := parseNetplayAddress(rawAddress, netplayPort())
			if err != nil {
				return netplayPlan{}, err
			}
			plan.Session.Host, plan.Session.Port = host, port
		}
	}
	return plan, nil
}

// netplayCommand builds the exact argv: the same core and the same ROM on both
// sides, with netplay switched on and the port passed explicitly.
func netplayCommand(plan netplayPlan) (string, []string) {
	session := plan.Session
	port := session.Port
	if port <= 0 || port > 65535 {
		port = netplayDefaultPort
	}
	args := []string{"-L", plan.Core, session.Game.Path}
	switch {
	case session.Role == netplayHost:
		args = append(args, "--host", "--port", strconv.Itoa(port))
	case session.Relay != "":
		// RetroArch's "address|port|session" form joins a relayed room; --port
		// is only for --host/plain --connect.
		args = append(args, "--connect", session.Host+"|"+strconv.Itoa(port)+"|"+session.Relay)
	default:
		args = append(args, "--connect", session.Host, "--port", strconv.Itoa(port))
	}
	if session.Role == netplayJoin && session.Spectate {
		// An observer watches the room without taking a player slot.
		args = append(args, "--spectate")
	}
	if cfg := strings.TrimSpace(plan.AppendConfig); cfg != "" {
		args = append(args, "--appendconfig", cfg)
	}
	if nick := strings.TrimSpace(plan.Nick); nick != "" {
		args = append(args, "--nick", nick)
	}
	return plan.RetroArch, args
}

// netplayCanListen reports whether this device can bind the netplay port. The
// listener is closed immediately: RetroArch needs to own the port itself.
func netplayCanListen(port int) error {
	if port <= 0 || port > 65535 {
		return fmt.Errorf("port %d is out of range", port)
	}
	ln, err := net.Listen("tcp", ":"+strconv.Itoa(port))
	if err != nil {
		return err
	}
	return ln.Close()
}

// netplayReachable checks that something is listening at the other end before
// RetroArch is started, so a typo is a message instead of a hang.
func netplayReachable(host string, port int, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = 1500 * time.Millisecond
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(port)), timeout)
	if err != nil {
		return err
	}
	return conn.Close()
}

// netplayLaunch starts RetroArch in netplay mode. Errors are returned rather
// than toasted so the panel can keep the exact reason on screen.
func netplayLaunch(plan netplayPlan, config *Config) error {
	switch {
	case plan.Session.Role == netplayHost && plan.Session.Online:
		// The relay carries the game; nothing listens here.
	case plan.Session.Role == netplayHost:
		if err := netplayListenProbe(plan.Session.Port); err != nil {
			return fmt.Errorf("port %d is already in use — close the other session (%w)", plan.Session.Port, err)
		}
	case plan.Session.Relay != "":
		// A relay answers for every room; RetroArch reports a closed session.
	case plan.Session.Role == netplayJoin:
		if err := netplayReachProbe(plan.Session.Host, plan.Session.Port, 1500*time.Millisecond); err != nil {
			return fmt.Errorf("no host answered at %s — check the address and that the other device is hosting", plan.Session.address())
		}
	}

	if plan.Session.Role == netplayHost {
		cfg, err := netplayWriteAppendConfig(plan.Session.Online, plan.Session.RelayServer)
		if err != nil {
			return fmt.Errorf("could not prepare RetroArch's netplay settings: %w", err)
		}
		plan.AppendConfig = cfg
	}
	// A disk sync, the player slot, gpSP's wireless adapter and the player
	// count, for this launch only (netplay_link.go).
	netplayLinkBeforeLaunch(&plan)
	joined := plan // before this launch's own settings file is added
	passwordCfg := false
	if password := strings.TrimSpace(plan.Session.Password); password != "" {
		cfg, err := netplayWritePasswordConfig(password)
		if err != nil {
			return fmt.Errorf("could not prepare the room password: %w", err)
		}
		passwordCfg = true
		if plan.AppendConfig != "" {
			plan.AppendConfig += "|" + cfg
		} else {
			plan.AppendConfig = cfg
		}
	}
	name, args := netplayCommand(plan)
	cmd := hiddenCommand(name, args...)
	cmd.Dir = filepath.Dir(plan.RetroArch)
	if netplayTrimuiBuild(plan.RetroArch) {
		// Every firmware launch.sh starts ra64.trimui from its own folder with
		// HOME pointed there, which is where it finds retroarch.cfg and
		// .retroarch/. JukaHub's own HOME is its app folder. The rest is the
		// firmware's environment, as for any game (childenv.go): JukaHub's
		// library path must not decide which libraries RetroArch loads.
		cmd.Env = append(screenChildEnv(os.Environ()), "HOME="+cmd.Dir)
	}
	restoreProfile := beginLaunchPowerProfile(config, plan.Session.Game.Path) // per-game profile, PWR-6
	// Same hand-off rule as the emulator launchers: the child leads its own
	// process group, so a wrapper script that backgrounds the game keeps the
	// screen parked until the game itself exits.
	screenChildGroupConfigure(cmd)
	// A core that needs a newer glibc than the firmware's: RetroArch on
	// JukaHub's private one (ra_glibc.go), or a download started and a retry.
	if err := raGlibcPrepareDirect(cmd, plan.Core, plan.RetroArch); err != nil {
		restoreProfile()
		if passwordCfg {
			netplayRemovePasswordConfig()
		}
		return err
	}
	launchSplashBeforeChild(launchSplashForEmulator("RetroArch", plan.Session.Game.Title, plan.Session.Game.System, plan.RetroArch))
	if err := screenChildStart(cmd); err != nil {
		restoreProfile()
		if passwordCfg {
			netplayRemovePasswordConfig()
		}
		return fmt.Errorf("could not start RetroArch: %w", err)
	}
	noteGameChildStarted(cmd)
	recorder := startTimelapse(config, plan.Session.Game.Title)
	// A LAN host answers the Netplay panels around it while RetroArch runs
	// (netplay_rooms.go). A beacon that cannot bind only costs the listing:
	// the address on screen still works.
	var beacon *netplayBeacon
	if plan.Session.Role == netplayHost && !plan.Session.Online {
		beacon, _ = startNetplayBeacon(netplayBeaconFor(plan))
	}
	go func() {
		_ = cmd.Wait()
		beacon.Stop()
		screenChildReaped(cmd)
		// The game is gone: close the join link, the joiner's bridges and the
		// online host's room lookup with it (netplay_tunnel.go).
		netTunnelSessionEnded()
		if passwordCfg {
			netplayRemovePasswordConfig()
		}
		restoreProfile()
		recorder.Stop()
	}()
	if plan.Session.Role == netplayJoin {
		netplayNoteJoined(joined)
	}
	trophyEvent(tkNetplay) // hosted or joined, RetroArch started
	recordGameLaunch(plan.Session.Game)
	return nil
}
