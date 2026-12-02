package main

import (
	"encoding/binary"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNetplayInviteRoundTrip(t *testing.T) {
	plan := netplayPlan{
		Session: netplaySession{
			Role: netplayHost,
			Game: libraryGame{Path: filepath.Join("roms", "GBA", "Pokemon Emerald.gba"), Title: "Pokemon Emerald"},
			Host: "192.168.1.5",
			Port: 55435,
		},
		Core: "/cores/mgba_libretro.so",
		Nick: "Ann",
	}
	link := netplayInviteLink(plan)
	if !strings.HasPrefix(link, "jukahub://netplay?") {
		t.Fatalf("invite = %q", link)
	}
	room, err := parseNetplayInvite(link)
	if err != nil {
		t.Fatal(err)
	}
	if room.Host != "192.168.1.5" || room.Port != 55435 || room.File != "Pokemon Emerald.gba" ||
		room.Core != "mgba_libretro" || room.Nick != "Ann" || room.Title != "Pokemon Emerald" {
		t.Fatalf("room = %+v", room)
	}
	if _, err := parseNetplayInvite("jukahub://netplay?host=192.168.1.5&port=55435&game=../escape.gba&core=mgba_libretro"); err == nil {
		t.Fatal("an invite with a path as its game was accepted")
	}
	if _, err := parseNetplayInvite("jukahub://netplay?host=192.168.1.5&port=99999&game=a.gba&core=mgba_libretro"); err == nil {
		t.Fatal("an invite with an out-of-range port was accepted")
	}
	if netplayInviteIsLink("https://example.com/game") {
		t.Fatal("an http link was taken for a netplay invite")
	}
}

func TestRetroArchAnnouncementIsParsed(t *testing.T) {
	packet := make([]byte, 688)
	binary.BigEndian.PutUint32(packet[0:], netplayRetroArchResponseMagic)
	binary.BigEndian.PutUint32(packet[4:], 0x1234)
	binary.BigEndian.PutUint32(packet[8:], uint32(55435))
	binary.BigEndian.PutUint32(packet[12:], 1)
	copy(packet[16:], "Ann")
	copy(packet[80:], "mgba_libretro")
	copy(packet[176:], "/home/ann/roms/GBA/Pokemon Emerald.gba")
	from := &net.UDPAddr{IP: net.ParseIP("192.168.1.9")}
	room, ok := parseRetroArchAnnouncement(packet, from)
	if !ok {
		t.Fatal("a valid RetroArch announcement was rejected")
	}
	if room.Host != "192.168.1.9" || room.Port != 55435 || room.File != "Pokemon Emerald.gba" ||
		room.Core != "mgba_libretro" || room.Nick != "Ann" || !room.Locked {
		t.Fatalf("room = %+v", room)
	}
	packet[0] = 0
	if _, ok := parseRetroArchAnnouncement(packet, from); ok {
		t.Fatal("a packet with the wrong magic was accepted")
	}
	packet[0] = 0x52
	packet[1] = 0x41
	packet[2] = 0x4E
	packet[3] = 0x53
	copy(packet[80:], "../evil")
	if _, ok := parseRetroArchAnnouncement(packet, from); ok {
		t.Fatal("an announcement with an unsafe core name was accepted")
	}
}

func TestLockedRoomNeedsItsPassword(t *testing.T) {
	dir := t.TempDir()
	rom := filepath.Join(dir, "Pokemon Emerald.gba")
	if err := os.WriteFile(rom, []byte("rom"), 0o644); err != nil {
		t.Fatal(err)
	}
	game := libraryGame{Path: rom, System: "GBA", Title: "Pokemon Emerald"}
	index := map[string][]libraryGame{netplayNormName(rom): {game}}
	installed := map[string]string{netplayCoreNorm("mgba_libretro"): filepath.Join(dir, "mgba_libretro.so")}
	room := netplayRoom{
		Source: netplayRoomLAN, Title: game.Title, File: filepath.Base(rom),
		Core: "mgba_libretro", Host: "192.168.1.5", Port: 55435, Locked: true,
	}
	if _, err := netplayPlanForRoom(room, index, installed, "/usr/bin/retroarch", ""); !errors.Is(err, errNetplayLocked) {
		t.Fatalf("without a password: err = %v, want errNetplayLocked", err)
	}
	plan, err := netplayPlanForRoom(room, index, installed, "/usr/bin/retroarch", "s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if plan.Session.Password != "s3cret" {
		t.Fatalf("password = %q", plan.Session.Password)
	}
}

func TestNetplayPasswordConfigIsSealed(t *testing.T) {
	text, err := netplayPasswordConfigText("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	if text != "netplay_password = \"s3cret\"\n" {
		t.Fatalf("config = %q", text)
	}
	if _, err := netplayPasswordConfigText("bad\"password"); err == nil {
		t.Fatal("a password with a quote was accepted")
	}
	netplayAppendConfigDirOverride = t.TempDir()
	defer func() { netplayAppendConfigDirOverride = "" }()
	path, err := netplayWritePasswordConfig("s3cret")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != text {
		t.Fatalf("written config = %q", raw)
	}
}

// The host posts a room to community Chat and the guest's message bar offers
// Join game on it (chatactions.go): the link survives the message text, and a
// message that holds no invite offers nothing.
func TestNetplayInviteTravelsThroughChat(t *testing.T) {
	plan := netplayPlan{
		Session: netplaySession{
			Role: netplayHost,
			Game: libraryGame{
				Path:  filepath.Join("roms", "GBA", "Pokemon Emerald.gba"),
				Title: "Pokemon Emerald",
			},
			Host: "192.168.1.5",
			Port: 55435,
		},
		Core: "/cores/mgba_libretro.so",
		Nick: "Ann",
	}
	text := netplayChatMessageText(plan)
	if !strings.Contains(text, "Netplay: Pokemon Emerald") || !strings.Contains(text, netplayInviteChatLine+netplayInviteLink(plan)) {
		t.Fatalf("chat message = %q", text)
	}
	link, ok := chatNetplayInviteFromMessage(text)
	if !ok || link != netplayInviteLink(plan) {
		t.Fatalf("link = %q, %v", link, ok)
	}
	room, err := parseNetplayInvite(link)
	if err != nil {
		t.Fatal(err)
	}
	if room.Host != "192.168.1.5" || room.Port != 55435 || room.File != "Pokemon Emerald.gba" ||
		room.Core != "mgba_libretro" || room.Nick != "Ann" {
		t.Fatalf("room = %+v", room)
	}
	// The link pasted on its own, with a full stop after it, is still read.
	if got, ok := chatNetplayInviteFromMessage("come play\n" + netplayInviteLink(plan) + "."); !ok || got != netplayInviteLink(plan) {
		t.Fatalf("pasted link = %q, %v", got, ok)
	}
	// A voice invitation and a bare address are not netplay invites.
	if _, ok := chatNetplayInviteFromMessage("Voice Channel is open\nJoin in JukaHub: https://relay.test/voice/abc"); ok {
		t.Fatal("a voice invite was read as a netplay invite")
	}
	if _, ok := chatNetplayInviteFromMessage("join me at 192.168.1.5"); ok {
		t.Fatal("a bare address was read as a netplay invite")
	}
}

// The action bar's Join game appears on a message with an invite and on no
// other message (juka_pictures_test.go's harness for the chat state).
func TestChatOffersJoinGameForNetplayInvite(t *testing.T) {
	invite := "Netplay: Pokemon Emerald\n" + netplayInviteChatLine +
		"jukahub://netplay?host=192.168.1.5&port=55435&game=Pokemon+Emerald.gba&core=mgba_libretro"
	chatMutex.Lock()
	oldMsgs, oldTab, oldViews := chatMessages, chatActiveTab.Load(), chatViews
	chatMessages = []ChatMessage{
		{ID: "np-1", Sender: "Ann", Text: invite},
		{ID: "np-2", Sender: "Bob", Text: "good game last night"},
	}
	chatActiveTab.Store(int32(chatTabCommunity))
	chatViews[chatTabCommunity].files = nil
	chatMutex.Unlock()
	t.Cleanup(func() {
		chatMutex.Lock()
		chatMessages, chatViews = oldMsgs, oldViews
		chatActiveTab.Store(oldTab)
		chatMutex.Unlock()
	})

	hasJoin := func(index int) bool {
		for _, action := range chatSelectionActions(index) {
			if action.kind == "join_netplay" && action.label == "Join game" {
				return true
			}
		}
		return false
	}
	if !hasJoin(0) {
		t.Fatalf("actions for the invite = %+v, want Join game", chatSelectionActions(0))
	}
	if hasJoin(1) {
		t.Fatalf("actions for a plain message = %+v, want no Join game", chatSelectionActions(1))
	}
}
