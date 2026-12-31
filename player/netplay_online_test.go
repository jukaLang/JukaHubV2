package main

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// A relayed "Host online" room is found in RetroArch's public lobby (the
// live {"fields": {...}} shape with mitm_ip / mitm_port / mitm_session), and
// its link joins through the same public relay without a tunnel.
func TestNetplayRelayHostRoomFound(t *testing.T) {
	lobby := `[
	 {"fields":{"id":1,"username":"Ann","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.7","port":55435,"mitm_ip":"europe-west1.relay.retroarch.com","mitm_port":55435,"mitm_session":"AAAABBBBCCCCDDDD","has_password":false,"connectable":true,"updated":"2026-12-31T09:20:00Z"}},
	 {"fields":{"id":2,"username":"stepan","game_name":"F-Zero (USA)","core_name":"Snes9x","ip":"198.51.100.8","port":55435,"mitm_ip":"us-east1.relay.retroarch.com","mitm_port":55435,"mitm_session":"BBBBCCCCDDDDEEEE","has_password":false,"connectable":true,"updated":"2026-12-31T09:20:00Z"}},
	 {"fields":{"id":3,"username":"Stepan","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.9","port":55435,"mitm_ip":"us-east1.relay.retroarch.com","mitm_port":55435,"mitm_session":"wEjEqdj1ODwFSlRX","has_password":false,"connectable":true,"updated":"2026-12-31T09:20:00Z"}},
	 {"fields":{"id":6,"username":"Stepan","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.12","port":55435,"mitm_ip":"us-east1.relay.retroarch.com","mitm_port":55435,"mitm_session":"OLDROOMDEAD0001","has_password":false,"connectable":true,"updated":"2026-12-31T08:00:00Z"}},
	 {"fields":{"id":7,"username":"Stepan","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.13","port":55435,"mitm_ip":"us-east1.relay.retroarch.com","mitm_port":55435,"mitm_session":"EARLIERROOM00001","has_password":false,"connectable":true,"updated":"2026-12-31T09:19:00Z"}},
	 {"fields":{"id":4,"username":"Stepan","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.10","port":55435,"mitm_ip":"","mitm_port":0,"mitm_session":"","has_password":false,"connectable":true,"updated":"2026-12-31T09:20:00Z"}},
	 {"fields":{"id":5,"username":"Stepan","game_name":"Super Mario Kart (USA)","core_name":"Snes9x","ip":"198.51.100.11","port":55435,"mitm_ip":"ny.remz.ca","mitm_port":55435,"mitm_session":"CCCCDDDDEEEEFFFF","has_password":true,"connectable":true,"updated":"2026-12-31T09:20:00Z"}}
	]`
	rooms, err := parseNetplayLobby([]byte(lobby))
	if err != nil {
		t.Fatal(err)
	}
	host := netplayPlan{
		Nick: "Stepan",
		Core: "/cores/snes9x_libretro.so",
		Session: netplaySession{
			Role: netplayHost, Online: true,
			Game: libraryGame{Path: "/roms/snes/Super Mario Kart (USA).sfc", Title: "Super Mario Kart"},
		},
	}
	room, ok := netplayRelayHostRoom(rooms, host, nil)
	if !ok {
		t.Fatal("own relayed room was not found in the lobby")
	}
	if room.Host != "us-east1.relay.retroarch.com" || room.Port != 55435 || room.Relay != "wEjEqdj1ODwFSlRX" || room.Core != "Snes9x" {
		t.Fatalf("picked the wrong room: %+v", room)
	}

	// A room already in the lobby before hosting started is not ours.
	if _, ok := netplayRelayHostRoom([]netplayRoom{room}, host, map[string]bool{room.key(): true}); ok {
		t.Fatal("a room listed before hosting was taken for ours")
	}
	// A locked room or one without relay details is never taken either.
	for _, r := range rooms {
		if r.Locked || r.Relay == "" {
			if _, ok := netplayRelayHostRoom([]netplayRoom{r}, host, nil); ok {
				t.Fatalf("unusable room taken: %+v", r)
			}
		}
	}

	// No game match: a relayed room in our nick on our core is the fallback
	// (the lobby's game_name is not always the ROM's file name).
	noGame := host
	noGame.Session.Game.Path = "/roms/snes/Super Mario Kart (Europe).sfc"
	other, ok := netplayRelayHostRoom(rooms, noGame, nil)
	if !ok || other.Relay != "wEjEqdj1ODwFSlRX" && other.Relay != "BBBBCCCCDDDDEEEE" {
		t.Fatalf("core fallback picked %+v ok=%v", other, ok)
	}
	if !netplayLobbyCoreMatches("Snes9x", "snes9x") || !netplayLobbyCoreMatches("mGBA", "mgba") || !netplayLobbyCoreMatches("Beetle PCE Fast", "mednafen_pce_fast") ||
		!netplayLobbyCoreMatches("FinalBurn Neo", "fbneo") || !netplayLobbyCoreMatches("Beetle NeoPop", "mednafen_ngp") ||
		!netplayLobbyCoreMatches("Beetle WonderSwan", "mednafen_wswan") || !netplayLobbyCoreMatches("Beetle Virtual Boy", "beetle_vb") {
		t.Fatal("lobby core names did not match their core stems")
	}
	if netplayLobbyCoreMatches("Snes9x", "mgba") || netplayLobbyCoreMatches("", "mgba") {
		t.Fatal("unrelated cores matched")
	}

	// The chat link carries the relay, and RetroArch joins with
	// --connect "relay|port|session".
	invite := netplayPlan{
		Nick: "Stepan",
		Core: "/cores/snes9x_libretro.so",
		Session: netplaySession{
			Role: netplayHost, Online: true,
			Game: libraryGame{Path: "/roms/snes/Super Mario Kart (USA).sfc", Title: "Super Mario Kart"},
			Host: room.Host, Port: room.Port, Relay: room.Relay,
		},
	}
	link := netplayInviteLink(invite)
	parsed, err := parseNetplayInvite(link)
	if err != nil {
		t.Fatalf("parseNetplayInvite(%q): %v", link, err)
	}
	if parsed.Host != room.Host || parsed.Port != room.Port || parsed.Relay != room.Relay || parsed.Core != "snes9x_libretro" || parsed.File != "Super Mario Kart (USA).sfc" {
		t.Fatalf("relay invite fields wrong: %+v (link %q)", parsed, link)
	}
	text := netplayChatMessageText(invite)
	if found, ok := chatNetplayInviteFromMessage(text); !ok || found != link {
		t.Fatalf("chat did not recover the relay link: %q from %q", found, text)
	}

	// Joining the link on the friend's side: relay details pass the plan
	// checks and reach RetroArch as one host|port|session argument.
	dir := t.TempDir()
	rom := filepath.Join(dir, "Super Mario Kart (USA).sfc")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{Path: rom, System: "SNES", Title: "Super Mario Kart"}
	index := map[string][]libraryGame{netplayNormName(rom): {game}}
	installed := map[string]string{netplayCoreNorm("snes9x_libretro"): filepath.Join(dir, "snes9x_libretro.so")}
	join, err := netplayPlanForRoom(parsed, index, installed, "/usr/bin/retroarch", "")
	if err != nil {
		t.Fatalf("relay invite not joinable: %v", err)
	}
	if join.Session.Host != room.Host || join.Session.Port != room.Port || join.Session.Relay != room.Relay {
		t.Fatalf("join plan lost the relay: %+v", join.Session)
	}
	_, args := netplayCommand(join)
	want := "--connect " + room.Host + "|" + "55435" + "|" + room.Relay
	if !strings.Contains(strings.Join(args, " "), want) {
		t.Fatalf("argv = %v, want %q", args, want)
	}
}

// Online rooms fall back to the lobby's plain-http twin when https cannot be
// reached at all (not only on a certificate error), and remember that the
// plain twin answered so the next fetch starts with it.
func TestNetplayFetchLobbyPlainFallback(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `[{"fields":{"username":"ann","game_name":"Tetris","core_name":"mGBA","ip":"203.0.113.5","port":55435,"connectable":true}}]`)
	}))
	defer srv.Close()
	dead := httptest.NewServer(http.NotFoundHandler())
	deadURL := dead.URL
	dead.Close()

	oldURL, oldPlain := netplayLobbyURL, netplayLobbyPlainURL
	oldFirst := netplayLobbyPlainFirst.Swap(false)
	defer func() {
		netplayLobbyURL, netplayLobbyPlainURL = oldURL, oldPlain
		netplayLobbyPlainFirst.Store(oldFirst)
	}()
	netplayLobbyURL = deadURL + "/list/" // connection refused at once
	netplayLobbyPlainURL = srv.URL + "/list/"

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	rooms, err := netplayFetchLobby(ctx)
	if err != nil {
		t.Fatalf("fallback fetch failed: %v", err)
	}
	if len(rooms) != 1 || rooms[0].Nick != "ann" || rooms[0].Host != "203.0.113.5" {
		t.Fatalf("rooms = %+v", rooms)
	}
	if !netplayLobbyPlainFirst.Load() {
		t.Fatal("plain-http fallback was not remembered")
	}
}

// Consoles the netplay table used to miss now map to their RetroArch cores;
// Neo Geo CD must not fall on the Neo Geo cartridge cores.
func TestNetplayCoreTableExtras(t *testing.T) {
	for _, tc := range []struct{ system, core string }{
		{"Master System", "genesis_plus_gx"},
		{"Sega CD", "genesis_plus_gx"},
		{"32X", "picodrive"},
		{"Neo Geo", "fbneo"},
		{"Neo Geo Pocket Color", "mednafen_ngp"},
		{"WonderSwan Color", "mednafen_wswan"},
		{"Atari 5200", "a5200"},
		{"Atari 7800", "prosystem"},
		{"Atari Lynx", "handy"},
		{"Virtual Boy", "beetle_vb"},
		{"Pokemon Mini", "pokemini"},
		{"Vectrex", "vecx"},
	} {
		got := false
		for _, c := range netplayCoreCandidates(tc.system) {
			if c == tc.core+"_libretro" {
				got = true
			}
		}
		if !got {
			t.Errorf("%s: candidates %v miss %s_libretro", tc.system, netplayCoreCandidates(tc.system), tc.core)
		}
	}
	if c := netplayCoreCandidates("Neo Geo CD"); len(c) != 0 {
		t.Errorf("Neo Geo CD got cores %v, want none", c)
	}
	if netplaySupportNote("Neo Geo CD") == "" {
		t.Error("Neo Geo CD has no support note")
	}
	if set, ok := netplayCoreSetFor("Neo Geo"); !ok || set.label != "Neo Geo" {
		t.Errorf("Neo Geo fell on %+v", set)
	}
	if set, ok := netplayCoreSetFor("Arcade"); !ok || set.label != "Arcade" {
		t.Errorf("Arcade fell on %+v", set)
	}
	if set, ok := netplayCoreSetFor("Pokémon Mini"); !ok || set.label != "Pokemon Mini" {
		t.Errorf("Pokémon Mini fell on %+v", set)
	}
	// The lobby's live core names must pass the room check for these systems.
	for _, tc := range []struct{ system, lobbyCore string }{
		{"Neo Geo", "FinalBurn Neo"}, {"Arcade", "FinalBurn Neo"},
		{"Neo Geo Pocket Color", "Beetle NeoPop"}, {"WonderSwan Color", "Beetle WonderSwan"},
		{"Virtual Boy", "Beetle Virtual Boy"}, {"Atari 2600", "Stella"},
	} {
		if !netplaySystemUsesCore(tc.system, tc.lobbyCore) {
			t.Errorf("%s refuses a room on %s", tc.system, tc.lobbyCore)
		}
	}
	if netplaySystemUsesCore("Neo Geo", "Snes9x") || netplaySystemUsesCore("Neo Geo", "mGBA") {
		t.Error("Neo Geo accepted an unrelated core")
	}
}

// RetroArch's relayed-room form "relay|port|session" is accepted by Join by
// address and reaches RetroArch as the same --connect argument a relay room
// uses; bad forms are refused before anything launches.
func TestNetplayRelayAddressJoin(t *testing.T) {
	host, port, session, err := parseNetplayRelayAddress(" us-east1.relay.retroarch.com | 55435 | wEjEqdj1ODwFSlRX ")
	if err != nil || host != "us-east1.relay.retroarch.com" || port != 55435 || session != "wEjEqdj1ODwFSlRX" {
		t.Fatalf("parsed %q %d %q err=%v", host, port, session, err)
	}
	for _, bad := range []string{
		"us-east1.relay.retroarch.com|55435",
		"us-east1.relay.retroarch.com|55435|wEjEqdj1ODwFSlRX|extra",
		"",
		"evil example|55435|wEjEqdj1ODwFSlRX",
		"../x|55435|wEjEqdj1ODwFSlRX",
		"us-east1.relay.retroarch.com|0|wEjEqdj1ODwFSlRX",
		"us-east1.relay.retroarch.com|70000|wEjEqdj1ODwFSlRX",
		"us-east1.relay.retroarch.com|55435|bad session",
		"us-east1.relay.retroarch.com|55435|",
	} {
		if _, _, _, err := parseNetplayRelayAddress(bad); err == nil {
			t.Errorf("bad relay address accepted: %q", bad)
		}
	}

	dir := t.TempDir()
	rom := filepath.Join(dir, "Super Mario Kart (USA).sfc")
	ra := filepath.Join(dir, "retroarch.exe")
	cores := filepath.Join(dir, "cores")
	if err := os.MkdirAll(cores, 0o755); err != nil {
		t.Fatal(err)
	}
	core := filepath.Join(cores, "snes9x_libretro.dll")
	for path, body := range map[string]string{rom: "rom", ra: "exe", core: "core"} {
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	oldRA, oldCores := netplayRetroArchOverride, netplayCoreDirsOverride
	netplayRetroArchOverride, netplayCoreDirsOverride = ra, []string{cores}
	defer func() { netplayRetroArchOverride, netplayCoreDirsOverride = oldRA, oldCores }()

	plan, err := netplayPlanFor(netplayJoin, libraryGame{Path: rom, System: "SNES", Title: "Super Mario Kart"}, "us-east1.relay.retroarch.com|55435|wEjEqdj1ODwFSlRX")
	if err != nil {
		t.Fatalf("relay join plan: %v", err)
	}
	if plan.Session.Host != "us-east1.relay.retroarch.com" || plan.Session.Port != 55435 || plan.Session.Relay != "wEjEqdj1ODwFSlRX" || plan.Core != core {
		t.Fatalf("plan = %+v core=%q", plan.Session, plan.Core)
	}
	if _, args := netplayCommand(plan); !strings.Contains(strings.Join(args, " "), "--connect us-east1.relay.retroarch.com|55435|wEjEqdj1ODwFSlRX") {
		t.Fatalf("argv = %v", args)
	}
	if _, err := netplayPlanFor(netplayJoin, libraryGame{Path: rom, System: "SNES"}, "us-east1.relay.retroarch.com|55435"); err == nil {
		t.Fatal("a two-part relay address was accepted")
	}

	// The remembered address keeps the relay session, so a rematch or
	// Reconnect last asks for the same relayed room.
	if got := plan.Session.rememberedAddress(); got != "us-east1.relay.retroarch.com|55435|wEjEqdj1ODwFSlRX" {
		t.Fatalf("remembered relay address = %q", got)
	}
	again, err := netplayPlanFor(netplayJoin, libraryGame{Path: rom, System: "SNES", Title: "Super Mario Kart"}, plan.Session.rememberedAddress())
	if err != nil || again.Session.Host != plan.Session.Host || again.Session.Port != plan.Session.Port || again.Session.Relay != plan.Session.Relay {
		t.Fatalf("rematch lost the relay: %+v err=%v", again.Session, err)
	}
	if got := (netplaySession{Host: "192.168.1.5", Port: 55435}).rememberedAddress(); got != "192.168.1.5:55435" {
		t.Fatalf("plain remembered address = %q", got)
	}
	if got := (netplaySession{Host: "192.168.1.5", Relay: "wEjEqdj1ODwFSlRX"}).rememberedAddress(); got != "192.168.1.5|55435|wEjEqdj1ODwFSlRX" {
		t.Fatalf("relay remembered address with default port = %q", got)
	}
}

// The panel's Install row runs the Emulators page's install for the console:
// its first mapped RetroArch core, and no entry for consoles RetroArch netplay
// cannot carry.
func TestNetplayCoreInstallTile(t *testing.T) {
	tile, ok := netplayCoreInstallTile("SNES")
	if !ok || tile.Core != "snes9x" || tile.Name != "SNES" || emuCoreForEntry(tile) != "snes9x" {
		t.Fatalf("SNES install entry = %+v ok=%v core=%q", tile, ok, emuCoreForEntry(tile))
	}
	for system, want := range map[string]string{
		"Game Boy Advance": "mgba",
		"Mega Drive":       "genesis_plus_gx",
		"Neo Geo":          "fbneo",
		"Neo Geo Pocket":   "mednafen_ngp",
		"WonderSwan Color": "mednafen_wswan",
		"Virtual Boy":      "beetle_vb",
		"Pokémon Mini":     "pokemini",
		"Atari Lynx":       "handy",
	} {
		tile, ok := netplayCoreInstallTile(system)
		if !ok || tile.Core != want || emuCoreForEntry(tile) != want {
			t.Errorf("%s install entry = %+v ok=%v, want core %s", system, tile, ok, want)
		}
	}
	for _, system := range []string{"Neo Geo CD", "PlayStation Portable", "Nintendo DS", "Unknown System", ""} {
		if tile, ok := netplayCoreInstallTile(system); ok {
			t.Errorf("%q offered an install: %+v", system, tile)
		}
	}
}

// A room that cannot be joined for a missing core names that core: LAN and
// invite rooms carry its stem, online rooms the lobby's library name, which
// is resolved against the console's netplay cores.
func TestNetplayCoreForRoom(t *testing.T) {
	if got := netplayCoreForRoom(netplayRoom{Source: netplayRoomLAN, Core: "mgba_libretro"}, nil); got != "mgba" {
		t.Fatalf("LAN room core = %q, want mgba", got)
	}
	if got := netplayCoreForRoom(netplayRoom{Source: netplayRoomLAN, Core: "../evil"}, nil); got != "" {
		t.Fatalf("unsafe room core = %q, want none", got)
	}

	dir := t.TempDir()
	snes := filepath.Join(dir, "Super Mario Kart (USA).sfc")
	neogeo := filepath.Join(dir, "Metal Slug.zip")
	for _, rom := range []string{snes, neogeo} {
		if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	index := map[string][]libraryGame{
		netplayNormName(snes):   {{Path: snes, System: "SNES", Title: "Super Mario Kart"}},
		netplayNormName(neogeo): {{Path: neogeo, System: "Neo Geo", Title: "Metal Slug"}},
	}
	for _, tc := range []struct{ file, core, want string }{
		{"Super Mario Kart (USA)", "Snes9x", "snes9x"},
		{"Metal Slug", "FinalBurn Neo", "fbneo"},
		{"Not In Library", "Snes9x", ""},
	} {
		got := netplayCoreForRoom(netplayRoom{Source: netplayRoomOnline, File: tc.file, Core: tc.core}, index)
		if got != tc.want {
			t.Errorf("online room %s on %s: core = %q, want %q", tc.file, tc.core, got, tc.want)
		}
	}
}

// The open panel asks the lobby again only when its last try is older than
// netplayLobbyAutoEvery: a fresh try starts nothing, an old one shows a new
// room by itself.
func TestNetplayLobbyAutoRefresh(t *testing.T) {
	oldGet := netplayLobbyGetOverride
	defer func() {
		netplayLobbyGetOverride = oldGet
		netplayOnline.mu.Lock()
		netplayOnline.tried = time.Now()
		netplayOnline.mu.Unlock()
	}()
	calls := make(chan struct{}, 4)
	netplayLobbyGetOverride = func(ctx context.Context) ([]byte, error) {
		select {
		case calls <- struct{}{}:
		default:
		}
		return []byte(`[{"fields":{"username":"ann","game_name":"Tetris","core_name":"mGBA","ip":"203.0.113.5","port":55435,"connectable":true}}]`), nil
	}
	netplayOnline.mu.Lock()
	netplayOnline.busy = false
	netplayOnline.tried = time.Now()
	netplayOnline.mu.Unlock()
	netplayLobbyAutoRefresh()
	select {
	case <-calls:
		t.Fatal("auto refresh fetched again right after a try")
	case <-time.After(50 * time.Millisecond):
	}

	netplayOnline.mu.Lock()
	netplayOnline.tried = time.Now().Add(-time.Minute)
	netplayOnline.mu.Unlock()
	netplayLobbyAutoRefresh()
	select {
	case <-calls:
	case <-time.After(2 * time.Second):
		t.Fatal("auto refresh did not ask the lobby")
	}
	deadline := time.Now().Add(2 * time.Second)
	for {
		rooms, busy, _, _ := netplayOnlineSnapshot()
		if !busy && len(rooms) == 1 && rooms[0].Nick == "ann" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("automatic refresh did not land: rooms=%v busy=%v", rooms, busy)
		}
		time.Sleep(10 * time.Millisecond)
	}

	// A failed try also waits its turn: the time is stamped at the end of
	// the try, so the next tick does not fetch again at once.
	netplayLobbyGetOverride = func(ctx context.Context) ([]byte, error) {
		return nil, errors.New("offline")
	}
	netplayOnline.mu.Lock()
	netplayOnline.tried = time.Now().Add(-time.Minute)
	netplayOnline.mu.Unlock()
	netplayLobbyAutoRefresh()
	deadline = time.Now().Add(2 * time.Second)
	for {
		if _, busy, _, _ := netplayOnlineSnapshot(); !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("failed refresh did not finish")
		}
		time.Sleep(10 * time.Millisecond)
	}
	netplayLobbyAutoRefresh()
	time.Sleep(50 * time.Millisecond)
	if _, busy, _, _ := netplayOnlineSnapshot(); busy {
		t.Fatal("auto refresh fetched again right after a failed try")
	}
	netplayOnline.mu.Lock()
	netplayOnline.tried = time.Now()
	netplayOnline.mu.Unlock()
}
