package main

// netplay_invite.go — GAME-10: shareable invites, locked rooms, and plain
// RetroArch hosts on the LAN.
//
// RetroArch answers its LAN discovery query on UDP 55435 with a fixed
// struct ad_packet (network/netplay/netplay_frontend.c): the RANS magic, the
// content CRC, the TCP port, a password flag, then NUL-padded nick, frontend,
// core, versions, content and subsystem names. A PC running plain RetroArch
// is therefore listed beside the JukaHubs that answer the JSON beacon.
//
// An invite is a jukahub://netplay link with the host, port, game and core.
// It names no password: a locked room still asks for it on this device, and
// the password reaches RetroArch only through a one-launch --appendconfig.

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	// netplayRetroArchDiscoveryPort is RetroArch's LAN discovery port.
	netplayRetroArchDiscoveryPort = 55435
	// netplayRetroArchResponseMagic is "RANS" in network byte order.
	netplayRetroArchResponseMagic = 0x52414E53
	// netplayRetroArchQuery is "RANQ" in network byte order.
	netplayRetroArchQuery = "\x52\x41\x4e\x51"
	// netplayRetroArchMinLen covers the header through the content name's
	// first byte: a shorter packet cannot name a game.
	netplayRetroArchMinLen = 176
	// netplayRetroArchCoreAt and netplayRetroArchContentAt are the ad_packet
	// field offsets (NETPLAY_NICK_LEN 32, NETPLAY_HOST_STR_LEN 32,
	// NETPLAY_HOST_LONGSTR_LEN 256).
	netplayRetroArchCoreAt    = 80
	netplayRetroArchContentAt = 176
	// netplayInviteScheme is the URL scheme of a shared room.
	netplayInviteScheme = "jukahub"
	// netplayPassVKTarget aims the on-screen keyboard at a room's password
	// (masked, submit only).
	netplayPassVKTarget vkTargetKind = 3610
)

// netplayPassBuffer is the room password being typed; cleared when the
// keyboard closes. Main thread.
var netplayPassBuffer string

// netplayPasswordRow is the locked room waiting for that password.
var netplayPasswordRow netplayRow

var errNetplayLocked = errors.New("this room has a password")

// netplayCString reads a NUL-padded field from an ad_packet.
func netplayCString(b []byte) string {
	if i := bytes.IndexByte(b, 0); i >= 0 {
		b = b[:i]
	}
	return netplayCleanText(string(b), len(b))
}

// parseRetroArchAnnouncement reads a plain RetroArch host's discovery reply.
// from is the datagram's source: that address is the host.
func parseRetroArchAnnouncement(payload []byte, from *net.UDPAddr) (netplayRoom, bool) {
	if from == nil || len(payload) < netplayRetroArchMinLen || len(payload) > 2048 {
		return netplayRoom{}, false
	}
	if binary.BigEndian.Uint32(payload[0:4]) != netplayRetroArchResponseMagic {
		return netplayRoom{}, false
	}
	port := int(int32(binary.BigEndian.Uint32(payload[8:12])))
	if port <= 0 || port > 65535 {
		return netplayRoom{}, false
	}
	locked := binary.BigEndian.Uint32(payload[12:16]) != 0
	nick := netplayCString(payload[16:48])
	coreEnd := netplayRetroArchCoreAt + 32
	if len(payload) < coreEnd {
		return netplayRoom{}, false
	}
	core := netplayCString(payload[netplayRetroArchCoreAt:coreEnd])
	if !netplaySafeCoreLabel(core) {
		return netplayRoom{}, false
	}
	contentEnd := netplayRetroArchContentAt + 256
	if len(payload) < contentEnd {
		contentEnd = len(payload)
	}
	content := netplayCString(payload[netplayRetroArchContentAt:contentEnd])
	content = strings.ReplaceAll(content, "\\", "/")
	file := netplayCleanText(filepath.Base(content), 160)
	if file == "" || file == "." || file == "/" {
		return netplayRoom{}, false
	}
	return netplayRoom{
		Source: netplayRoomLAN,
		Nick:   nick,
		Title:  gameDisplayTitle(file),
		File:   file,
		Core:   core,
		Host:   from.IP.String(),
		Port:   port,
		Locked: locked,
	}, true
}

// netplayInviteLink is the link a hosted game is shared as. It carries no
// password; a locked room asks for it on the device joining. A tunnel host's
// link names the public join address and its room token instead of an address
// to type, and omits the host's LAN address (netplay_tunnel.go).
func netplayInviteLink(plan netplayPlan) string {
	session := plan.Session
	q := url.Values{}
	core := ""
	if session.Tunnel != "" {
		// A tunnel link names the public join address, its room token and the
		// engine the far end runs the game in. A RetroArch join dials its own
		// bridge, so the room's nominal address is the loopback netplay port;
		// a PSP join names no address (its ports are PPSSPP's own) and no
		// core (the join matches the game by name).
		q.Set("tunnel", session.Tunnel)
		if token := strings.TrimSpace(session.TunnelToken); token != "" {
			q.Set("token", token)
		}
		q.Set("engine", netplayEngineParam(session.Engine))
		if session.Engine == netplayEngineRA {
			port := session.Port
			if port <= 0 || port > 65535 {
				port = netplayDefaultPort
			}
			q.Set("host", "127.0.0.1")
			q.Set("port", strconv.Itoa(port))
			core = strings.TrimSuffix(filepath.Base(plan.Core), filepath.Ext(plan.Core))
		}
	} else {
		port := session.Port
		if port <= 0 || port > 65535 {
			port = netplayDefaultPort
		}
		q.Set("host", session.Host)
		q.Set("port", strconv.Itoa(port))
		core = strings.TrimSuffix(filepath.Base(plan.Core), filepath.Ext(plan.Core))
	}
	q.Set("game", filepath.Base(session.Game.Path))
	if core != "" {
		q.Set("core", core)
	}
	if nick := strings.TrimSpace(plan.Nick); nick != "" {
		q.Set("nick", nick)
	}
	if session.Relay != "" {
		q.Set("relay", session.Relay)
	}
	return netplayInviteScheme + "://netplay?" + q.Encode()
}

// netplayEngineParam is the engine's name in a join link.
func netplayEngineParam(engine netplayEngine) string {
	if engine == netplayEnginePSP {
		return "psp"
	}
	return "ra"
}

// parseNetplayInvite reads a link back into a room. Everything that reaches
// RetroArch's argv is validated here. A tunnel link (netplay_tunnel.go) names
// its public https base, its 32-hex room token and the engine the far end
// runs the game in; its core is optional (a PSP join matches the game by
// name, a RetroArch join carries the core it needs).
func parseNetplayInvite(raw string) (netplayRoom, error) {
	raw = strings.TrimSpace(raw)
	u, err := url.Parse(raw)
	if err != nil {
		return netplayRoom{}, errors.New("that is not a JukaHub invite link")
	}
	if !strings.EqualFold(u.Scheme, netplayInviteScheme) || !strings.EqualFold(u.Host, "netplay") {
		return netplayRoom{}, errors.New("that is not a JukaHub invite link")
	}
	q := u.Query()
	tunnel := strings.TrimSpace(q.Get("tunnel"))
	token := strings.TrimSpace(q.Get("token"))
	engineParam := strings.TrimSpace(q.Get("engine"))
	host := strings.TrimSpace(q.Get("host"))
	var engine netplayEngine
	if tunnel != "" {
		if t, err := url.Parse(tunnel); err != nil || t.Host == "" ||
			(t.Path != "" && t.Path != "/") || !strings.EqualFold(t.Scheme, "https") {
			return netplayRoom{}, errors.New("the invite's join address is not usable")
		}
		if !netplayTunnelTokenOK(token) {
			return netplayRoom{}, errors.New("the invite's room token is not usable")
		}
		switch strings.ToLower(engineParam) {
		case "ra":
			engine = netplayEngineRA
		case "psp":
			engine = netplayEnginePSP
		default:
			return netplayRoom{}, errors.New("the invite does not name a multiplayer engine")
		}
		if host != "" && !netplaySafeHost(host) {
			return netplayRoom{}, errors.New("the invite's address is not usable")
		}
	} else {
		if !netplaySafeHost(host) {
			return netplayRoom{}, errors.New("the invite's address is not usable")
		}
	}
	port := 0
	if rawPort := strings.TrimSpace(q.Get("port")); rawPort != "" {
		p, err := strconv.Atoi(rawPort)
		if err != nil || p <= 0 || p > 65535 {
			return netplayRoom{}, errors.New("the invite's port is not usable")
		}
		port = p
	} else if tunnel == "" {
		return netplayRoom{}, errors.New("the invite's port is not usable")
	}
	game := strings.TrimSpace(q.Get("game"))
	if game == "" || game == "." || game == "/" || filepath.Base(game) != game {
		return netplayRoom{}, errors.New("the invite does not name a game")
	}
	core := strings.TrimSpace(q.Get("core"))
	if core != "" && !netplaySafeCoreName(core) {
		return netplayRoom{}, errors.New("the invite's core is not usable")
	}
	if core == "" && tunnel == "" {
		return netplayRoom{}, errors.New("the invite's core is not usable")
	}
	if core == "" && tunnel != "" && engine == netplayEngineRA {
		return netplayRoom{}, errors.New("the invite's core is not usable")
	}
	if tunnel != "" && engine == netplayEngineRA {
		// A RetroArch join dials the joiner's local bridge, so the link must
		// name its port; the loopback host is the bridge's address when the
		// link leaves it out.
		if port == 0 {
			return netplayRoom{}, errors.New("the invite's port is not usable")
		}
		if host == "" {
			host = "127.0.0.1"
		}
	}
	relay := strings.TrimSpace(q.Get("relay"))
	if relay != "" && !netplaySafeSession(relay) {
		return netplayRoom{}, errors.New("the invite's relay session is not usable")
	}
	return netplayRoom{
		Source: netplayRoomLAN,
		Nick:   netplayCleanText(q.Get("nick"), 24),
		Title:  gameDisplayTitle(game),
		File:   game,
		Core:   core,
		Host:   host,
		Port:   port,
		Relay:  relay,
		Tunnel: tunnel,
		Token:  token,
		Engine: engine,
	}, nil
}

// netplayTunnelTokenOK accepts the 32-hex room code a join link carries
// (netTunnelNewToken's output); anything shorter or non-hex is refused.
func netplayTunnelTokenOK(token string) bool {
	if len(token) != 32 {
		return false
	}
	for _, r := range token {
		if r < '0' || r > '9' && r < 'a' || r > 'f' {
			return false
		}
	}
	return true
}

// netplayPasswordConfigText is the one-launch overlay that gives RetroArch a
// room's password. A quote or line break cannot be stored in its config
// format, so it is refused rather than written wrong.
func netplayPasswordConfigText(password string) (string, error) {
	if password == "" {
		return "", errors.New("the password is empty")
	}
	if len(password) > 128 || strings.ContainsAny(password, "\"\r\n") {
		return "", errors.New("that password cannot travel in RetroArch's settings")
	}
	return "netplay_password = \"" + password + "\"\n", nil
}

// netplayPasswordConfigPath is where the one-launch password overlay lives.
func netplayPasswordConfigPath() string {
	dir := netplayAppendConfigDirOverride
	if dir == "" {
		d, err := P().DataDir()
		if err != nil || d == "" {
			d = os.TempDir()
		}
		dir = d
	}
	return filepath.Join(dir, "netplay-join.cfg")
}

// netplayWritePasswordConfig writes that overlay and returns its path.
func netplayWritePasswordConfig(password string) (string, error) {
	text, err := netplayPasswordConfigText(password)
	if err != nil {
		return "", err
	}
	path := netplayPasswordConfigPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		return "", err
	}
	return path, nil
}

// netplayRemovePasswordConfig deletes the password overlay once the session
// that needed it is over, so the password does not stay on the card.
func netplayRemovePasswordConfig() {
	_ = os.Remove(netplayPasswordConfigPath())
}

// netplayJoinInvite opens a shared link on this device: the game and core are
// resolved exactly as a discovered room's are.
func netplayJoinInvite(raw string) (netplayPlan, error) {
	room, err := parseNetplayInvite(raw)
	if err != nil {
		return netplayPlan{}, err
	}
	return netplayPlanForRoom(room, netplayLibraryIndex(), netplayInstalledCores(netplayCoreDirs()), netplayRetroArchPath(), "")
}

// netplayInviteChatLine starts the line an invite travels on in chat, the way
// chatVoiceInviteLine does for a voice channel: the bubble shows a sentence a
// person can read, and the line carries the link a JukaHub presses Join game
// on. Discord keeps the text as typed, so the link arrives whole.
const netplayInviteChatLine = "Join game in JukaHub: "

// netplayChatMessageText is what the host posts to community Chat: the game,
// then the invite link (netplayInviteLink). A RetroArch room can be joined as a
// player or watched as an observer; a PSP room is players only.
func netplayChatMessageText(plan netplayPlan) string {
	title := gameDisplayTitle(filepath.Base(plan.Session.Game.Path))
	if strings.TrimSpace(title) == "" {
		title = "a game"
	}
	how := "Join as a player or join as an observer in JukaHub:"
	if plan.Session.Engine == netplayEnginePSP {
		how = "Join as a player in JukaHub:"
	}
	return "Netplay: " + title + "\n" + how + "\n" + netplayInviteChatLine + netplayInviteLink(plan)
}

// chatNetplayInviteFromMessage finds the room a chat message carries: the
// link on the netplayInviteChatLine line, or on its own, since people paste
// it by itself too. The link has no spaces (url.Values encodes them), so a
// word at a time is enough, and punctuation a sentence puts after it is
// dropped.
func chatNetplayInviteFromMessage(text string) (string, bool) {
	for _, field := range strings.Fields(text) {
		field = strings.TrimRight(field, ".,;:!?)]}\"'")
		if netplayInviteIsLink(field) {
			return field, true
		}
	}
	return "", false
}

// netplayInviteSupportsObserver reports whether a join link's room can be
// watched as an observer: RetroArch netplay has spectator mode, while PSP
// Ad-Hoc rooms are players only.
func netplayInviteSupportsObserver(raw string) bool {
	room, err := parseNetplayInvite(raw)
	return err == nil && room.Engine != netplayEnginePSP
}

// netplayTunnelJoinRoom joins a join link's room over its tunnel: a PSP game
// starts in JukaHub's PPSSPP with its two fixed bridges (pspNetJoinInvite), a
// RetroArch game through one bridge to the host's netplay port, then
// netplayLaunch as a normal join would. Main thread.
func netplayTunnelJoinRoom(room netplayRoom, config *Config) (netplayPlan, error) {
	return netplayTunnelJoinRoomRole(room, config, false)
}

// netplayTunnelJoinRoomRole is netplayTunnelJoinRoom with the choice of
// joining as a player or watching as an observer (RetroArch only).
func netplayTunnelJoinRoomRole(room netplayRoom, config *Config, observer bool) (netplayPlan, error) {
	game, ok := netplayMatchGame(room, netplayLibraryIndex())
	if !ok {
		return netplayPlan{}, fmt.Errorf("%s is not in your library", room.Title)
	}
	if room.Engine == netplayEnginePSP {
		if observer {
			return netplayPlan{}, errors.New("PSP games don't support observers — join as a player instead")
		}
		if !netplayIsPSP(game.System) {
			return netplayPlan{}, fmt.Errorf("the invite is for a PSP game, but your copy of %s is for %s", filepath.Base(game.Path), game.System)
		}
		return pspNetJoinInvite(room, config)
	}
	if netplayIsPSP(game.System) {
		return netplayPlan{}, fmt.Errorf("the invite is for a RetroArch game, but your copy of %s is for PSP — ask for a PSP join link", filepath.Base(game.Path))
	}
	if err := netTunnelPing(room.Tunnel, 10*time.Second); err != nil {
		return netplayPlan{}, errors.New("no host answered at the join link — the host must stay in the game")
	}
	port, bridge, err := netTunnelBridgeStart(room.Tunnel, room.Token, netTunnelRoleRA, 0)
	if err != nil {
		return netplayPlan{}, errors.New("cannot open the join listener: " + firstLine(err.Error()))
	}
	netTunnelJoinReset(bridge)
	plan, err := netplayPlanForRoom(room, netplayLibraryIndex(), netplayInstalledCores(netplayCoreDirs()), netplayRetroArchPath(), "")
	if err != nil {
		netTunnelJoinClose()
		return netplayPlan{}, err
	}
	// The bridge is the host as far as RetroArch sees it.
	plan.Session.Role = netplayJoin
	plan.Session.Host = "127.0.0.1"
	plan.Session.Port = port
	plan.Session.Tunnel, plan.Session.TunnelToken = room.Tunnel, room.Token
	plan.Session.Engine = netplayEngineRA
	plan.Session.Spectate = observer
	if err := netplayLaunch(plan, config); err != nil {
		netTunnelJoinClose()
		return netplayPlan{}, err
	}
	if gameLaunchWasHeld(game.Path) {
		netTunnelJoinClose()
		return netplayPlan{}, errors.New("the launch is waiting for another step — press Join game again in a moment")
	}
	if strings.TrimSpace(game.Title) == "" {
		game.Title = gameDisplayTitle(game.Path)
	}
	plan.Session.Game = game
	return plan, nil
}

// netplayJoinFromChat joins a room shared in chat. Chat has no status line, so
// a room that cannot be joined says why in a toast: the guest may not have the
// game, or its core. Main thread, as the panel's own Join is.
func netplayJoinFromChat(raw string, config *Config) {
	netplayJoinFromChatRole(raw, config, false)
}

// netplayJoinFromChatRole joins a room shared in chat as a player or watches
// it as an observer. A PSP room has no spectator mode and says so in a toast.
func netplayJoinFromChatRole(raw string, config *Config, observer bool) {
	if observer && !netplayInviteSupportsObserver(raw) {
		ShowToast("PSP games don't support observers — join as a player instead", ToastKindWarning)
		return
	}
	verb := "Joining "
	if observer {
		verb = "Watching "
	}
	if room, err := parseNetplayInvite(raw); err == nil && room.Tunnel != "" {
		plan, err := netplayTunnelJoinRoomRole(room, config, observer)
		if err != nil {
			ShowToast("Cannot join: "+netplayInviteErrorText(err), ToastKindWarning)
			return
		}
		ShowToast(verb+plan.Session.Game.Label()+observerSuffix(observer), ToastKindInfo)
		return
	}
	plan, err := netplayJoinInvite(raw)
	if err != nil {
		ShowToast("Cannot join: "+netplayInviteErrorText(err), ToastKindWarning)
		return
	}
	plan.Session.Spectate = observer
	if err := netplayLaunch(plan, config); err != nil {
		ShowToast("Cannot join "+plan.Session.Game.Label()+": "+err.Error(), ToastKindError)
		return
	}
	ShowToast(verb+plan.Session.Game.Label()+observerSuffix(observer), ToastKindInfo)
}

// observerSuffix finishes the toast for an observer join ("" for a player).
func observerSuffix(observer bool) string {
	if observer {
		return " as an observer"
	}
	return ""
}

// netplayInviteIsLink reports whether raw is a JukaHub netplay invite, for the
// companion's Open field and the panel's address row.
func netplayInviteIsLink(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	return err == nil && strings.EqualFold(u.Scheme, netplayInviteScheme) && strings.EqualFold(u.Host, "netplay")
}

// netplayInviteErrorText keeps a bad link's reason short enough for a toast.
func netplayInviteErrorText(err error) string {
	if err == nil {
		return ""
	}
	return fmt.Sprintf("%v", err)
}
