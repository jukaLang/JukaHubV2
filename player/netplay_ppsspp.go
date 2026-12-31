package main

// netplay_ppsspp.go — PSP multiplayer through PPSSPP's Ad-Hoc mode, carried
// by the tunnel in netplay_tunnel.go.
//
// PPSSPP's Ad-Hoc is its own network: it talks to an ad hoc server on TCP 27312
// (or UDP 27312) and, in relay mode, sends every PDP and PTP socket to a packet
// relay on TCP 27313 (aemu_postoffice) instead of straight to the other PSP, so
// no player has to accept incoming connections. PPSSPP's built-in ad hoc
// server runs that relay beside it (PPSSPP 1.21 and the builds after it): a
// host that turns it on with the server address 127.0.0.1 serves the room for
// everyone, and several players from one IP are told apart by their MAC
// through the relay.
//
// That is what makes a tunnel enough. The host's JukaHub publishes its own
// loopback 27312 and 27313 through the tunnel; each joiner's JukaHub opens
// 127.0.0.1:27312 and 127.0.0.1:27313 and carries every connection over the
// tunnel to the host's PPSSPP. Both sides' PPSSPP are pointed at 127.0.0.1
// with relay mode "Yes", so all players meet in the host PPSSPP's relay.
//
// The network settings reach PPSSPP through its ppsspp.ini for one launch:
// the journal in JukaHub's data folder records what the file held, and the
// value goes back after the game's process group is gone, only where the file
// still holds what JukaHub wrote (a change made in PPSSPP's own menu wins).
// This needs JukaHub's own PPSSPP (ppsspp_managed.go), whose ppsspp.ini
// JukaHub knows; a PSP game played in the firmware's PPSSPP is refused with
// the reason before anything starts.

import (
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// netplayPSPAdhocPort is PPSSPP's ad hoc (PRO) server port.
	netplayPSPAdhocPort = 27312
	// netplayPSPRelayPort is the packet relay (aemu_postoffice) port PPSSPP's
	// built-in ad hoc server listens on beside the ad hoc server.
	netplayPSPRelayPort = 27313
	// pspNetJournalName is the journal of the ppsspp.ini edits in JukaHub's
	// data folder.
	pspNetJournalName = "netplay-ppsspp.json"
)

type pspNetKind uint8

const (
	pspNetIdle pspNetKind = iota
	pspNetHost
	pspNetJoin
)

// pspNet is the PSP session waiting for its game to start or running now.
var pspNet struct {
	mu       sync.Mutex
	kind     pspNetKind
	gamePath string
}

func pspNetSetPending(kind pspNetKind, path string) {
	pspNet.mu.Lock()
	pspNet.kind, pspNet.gamePath = kind, path
	pspNet.mu.Unlock()
}

func pspNetPending() (pspNetKind, string) {
	pspNet.mu.Lock()
	defer pspNet.mu.Unlock()
	return pspNet.kind, pspNet.gamePath
}

// netplayIsPSP reports whether a library system is the PSP.
func netplayIsPSP(system string) bool {
	if strings.EqualFold(strings.TrimSpace(system), ppssppLibrarySystem) {
		return true
	}
	if set, ok := netplayCoreSetFor(system); ok && len(set.keys) > 0 {
		for _, key := range set.keys {
			if key == "psp" || key == "ppsspp" {
				return true
			}
		}
	}
	return false
}

// pspNetplayIniOpts are the ppsspp.ini values a PSP netplay session needs:
// networking on, the ad hoc server address pointed at loopback (the host
// PPSSPP runs the built-in server and relay there; joiners' JukaHub listens
// there), relay mode "Yes" (1) and TCP, never ENet.
func pspNetplayIniOpts(host bool) []emuSpeedINIOpt {
	builtin := "False"
	if host {
		builtin = "True"
	}
	return []emuSpeedINIOpt{
		{Section: "Network", Key: "EnableWlan", Value: "True"},
		{Section: "Network", Key: "proAdhocServer", Value: "127.0.0.1"},
		{Section: "Network", Key: "AdhocServerRelayMode", Value: "1"},
		{Section: "Network", Key: "AdhocUseUdp", Value: "False"},
		{Section: "Network", Key: "EnableAdhocServer", Value: builtin},
	}
}

// pspNetplayIniPlan lists the edits the session makes to an ini's lines. Pure.
func pspNetplayIniPlan(path string, lines []string, host bool) []emuSpeedINIEdit {
	var edits []emuSpeedINIEdit
	for _, o := range pspNetplayIniOpts(host) {
		cur, had := ppssppINIValue(lines, o.Section, o.Key)
		cur = strings.TrimSpace(cur)
		if had && strings.EqualFold(cur, o.Value) {
			continue
		}
		if !had {
			cur = ""
		}
		edits = append(edits, emuSpeedINIEdit{Path: path, Section: o.Section, Key: o.Key, Before: cur, Wrote: o.Value})
	}
	return edits
}

// netplaySafeIniValue reports whether a journalled value is safe to write back
// into the ini: one short line, no control characters.
func netplaySafeIniValue(s string) bool {
	if len(s) > 128 || strings.ContainsAny(s, "\r\n\t") {
		return false
	}
	for _, r := range s {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

// pspNetplayIniKnown reports whether a journal entry is one this file could
// have written.
func pspNetplayIniKnown(e emuSpeedINIEdit, ini string) bool {
	if ini == "" || e.Section != "Network" || filepath.Clean(e.Path) != filepath.Clean(ini) {
		return false
	}
	if !netplaySafeIniValue(e.Before) {
		return false
	}
	for _, host := range []bool{true, false} {
		for _, o := range pspNetplayIniOpts(host) {
			if o.Key == e.Key && o.Value == e.Wrote {
				return true
			}
		}
	}
	return false
}

func pspNetJournalPath() string {
	dir, err := P().DataDir()
	if err != nil || dir == "" {
		return ""
	}
	return filepath.Join(dir, pspNetJournalName)
}

// pspNetplayEditMu serialises the ini edits and the restore.
var pspNetplayEditMu sync.Mutex

// pspNetplayApplyIni writes the session's network settings into JukaHub's
// PPSSPP ini for this launch. It first puts back anything an interrupted
// launch left, so its values are not taken for PPSSPP's own.
func pspNetplayApplyIni(host bool) error {
	ini := ppssppActiveIni()
	if ini == "" {
		return errors.New("PSP multiplayer needs JukaHub's PPSSPP — install it from Emulators, start a PSP game once, then try again")
	}
	pspNetplayEditMu.Lock()
	defer pspNetplayEditMu.Unlock()
	pspNetplayRestoreLocked()
	journal := pspNetJournalPath()
	if journal == "" {
		return errors.New("JukaHub's data folder is unavailable")
	}
	raw, err := os.ReadFile(ini)
	if err != nil {
		return errors.New("cannot read ppsspp.ini: " + firstLine(err.Error()))
	}
	lines := strings.Split(strings.ReplaceAll(string(raw), "\r\n", "\n"), "\n")
	edits := pspNetplayIniPlan(ini, lines, host)
	if len(edits) == 0 {
		return nil
	}
	data, err := json.Marshal(emuSpeedINIJournal{Edits: edits})
	if err == nil {
		err = AtomicWriteDurable(journal, data, 0o644)
	}
	if err != nil {
		return errors.New("cannot record PPSSPP's settings to put back: " + firstLine(err.Error()))
	}
	if err := writePPSSPPControls(ini, func(lines []string) []string {
		for _, e := range edits {
			lines = ppssppSetSectionValue(lines, e.Section, e.Key, e.Wrote)
		}
		return lines
	}); err != nil {
		return errors.New("cannot set PPSSPP's network settings: " + firstLine(err.Error()))
	}
	return nil
}

// pspNetplayRestoreIni puts back what the journal records, where the ini still
// holds what was written, and removes the journal.
func pspNetplayRestoreIni() {
	pspNetplayEditMu.Lock()
	defer pspNetplayEditMu.Unlock()
	pspNetplayRestoreLocked()
}

func pspNetplayRestoreLocked() {
	journal := pspNetJournalPath()
	if journal == "" {
		return
	}
	raw, err := os.ReadFile(journal)
	if err != nil {
		return
	}
	var j emuSpeedINIJournal
	if err := json.Unmarshal(raw, &j); err != nil {
		logWarn("netplay", "PSP netplay settings journal is unreadable and goes: %v", err)
		_ = os.Remove(journal)
		return
	}
	ini := ppssppActiveIni()
	if ini == "" {
		return // no ini to put back now; the journal stays for the next try
	}
	var edits []emuSpeedINIEdit
	for _, e := range j.Edits {
		if pspNetplayIniKnown(e, ini) {
			edits = append(edits, e)
		}
	}
	if len(edits) > 0 {
		text, err := os.ReadFile(ini)
		if err != nil {
			logWarn("netplay", "cannot read %s to put PPSSPP's settings back: %v", ini, err)
			return
		}
		lines := strings.Split(strings.ReplaceAll(string(text), "\r\n", "\n"), "\n")
		var back []emuSpeedINIEdit
		for _, e := range edits {
			if cur, had := ppssppINIValue(lines, e.Section, e.Key); had && strings.EqualFold(strings.TrimSpace(cur), e.Wrote) {
				back = append(back, e)
			}
		}
		if len(back) > 0 {
			if err := writePPSSPPControls(ini, func(lines []string) []string {
				for _, e := range back {
					if e.Before == "" {
						lines = ppssppRemoveSectionKey(lines, e.Section, e.Key)
					} else {
						lines = ppssppSetSectionValue(lines, e.Section, e.Key, e.Before)
					}
				}
				return lines
			}); err != nil {
				logWarn("netplay", "cannot put PPSSPP's settings back in %s: %v", ini, err)
				return
			}
		}
	}
	if err := os.Remove(journal); err != nil && !os.IsNotExist(err) {
		logWarn("netplay", "cannot remove %s: %v", journal, err)
	}
}

func init() {
	gameLaunchRegisterPrepare(pspNetplayLaunchPrepare)
	gameLaunchRegisterExited(pspNetplayLaunchExited)
}

// pspNetplayLaunchPrepare applies the session's ppsspp.ini values just before
// JukaHub's PPSSPP starts with the pending PSP game (main thread).
func pspNetplayLaunchPrepare(launcher string, game libraryGame) {
	kind, path := pspNetPending()
	if kind == pspNetIdle || path == "" || !strings.EqualFold(filepath.Clean(game.Path), filepath.Clean(path)) {
		return
	}
	if !ppssppIsManagedLauncher(scriptForLaunch(launcher, game.Path)) {
		return
	}
	if err := pspNetplayApplyIni(kind == pspNetHost); err != nil {
		logWarn("netplay", "PSP multiplayer settings: %v", err)
		ShowToast("PSP multiplayer settings: "+firstLine(err.Error()), ToastKindWarning)
	}
}

// pspNetplayLaunchExited ends the PSP netplay session when its game is gone
// (reaper goroutine): the ini goes back, the joiner listeners close and the
// host tunnel closes.
func pspNetplayLaunchExited(game libraryGame, _ string, _ time.Duration, _ error) {
	kind, path := pspNetPending()
	if kind == pspNetIdle {
		return
	}
	if path != "" && !strings.EqualFold(filepath.Clean(game.Path), filepath.Clean(path)) {
		return
	}
	pspNetplayRestoreIni()
	pspNetSetPending(pspNetIdle, "")
	netTunnelSessionEnded()
}

// pspNetReady checks everything a PSP netplay session needs before anything
// opens or launches: the ROM, JukaHub's PPSSPP, and that this game really
// starts in it.
func pspNetReady(game libraryGame) error {
	if strings.TrimSpace(game.Path) == "" {
		return errors.New("no game selected")
	}
	if !regularFile(game.Path) {
		return fmt.Errorf("ROM is missing: %s", filepath.Base(game.Path))
	}
	if ppssppActiveIni() == "" {
		return errors.New("PSP multiplayer needs JukaHub's PPSSPP — install it from Emulators, start a PSP game once, then try again")
	}
	if !ppssppIsManagedLauncher(scriptForLaunch(resolveGameLauncherFor(game), game.Path)) {
		return errors.New("PSP multiplayer needs JukaHub's PPSSPP for this game — pick it in the game's emulator choice")
	}
	return nil
}

// pspNetHostPortsFree checks that PPSSPP's built-in ad hoc server and relay
// can bind their ports on the host.
func pspNetHostPortsFree() error {
	for _, p := range []int{netplayPSPAdhocPort, netplayPSPRelayPort} {
		if err := netplayCanListen(p); err != nil {
			return fmt.Errorf("port %d is already in use — close the other PPSSPP or ad hoc server, then host again", p)
		}
	}
	return nil
}

// pspNetHostPlan is the host's plan for the join link and the chat message.
func pspNetHostPlan(game libraryGame) (netplayPlan, error) {
	if err := pspNetReady(game); err != nil {
		return netplayPlan{}, err
	}
	if strings.TrimSpace(game.Title) == "" {
		game.Title = gameDisplayTitle(game.Path)
	}
	return netplayPlan{
		Session: netplaySession{Role: netplayHost, Game: game, Engine: netplayEnginePSP},
		Nick:    netplayNickname(),
	}, nil
}

// pspNetLaunchHost starts the PSP game in JukaHub's PPSSPP with the host's
// network settings. The pending session is cleared if the launch does not
// happen, so the tunnel and the ini go back; launched is false when a launch
// gate held the game (its own card is up).
func pspNetLaunchHost(game libraryGame) (launched bool, err error) {
	pspNetSetPending(pspNetHost, game.Path)
	if err := launchLibraryGame(game, resolveGameLauncherFor(game)); err != nil {
		pspNetplayRestoreIni()
		pspNetSetPending(pspNetIdle, "")
		return false, err
	}
	if gameLaunchWasHeld(game.Path) {
		pspNetplayRestoreIni()
		pspNetSetPending(pspNetIdle, "")
		netTunnelHostStop()
		return false, nil
	}
	return true, nil
}

// pspNetPortOpen reports whether something answers on a loopback port.
func pspNetPortOpen(port int) bool {
	conn, err := net.DialTimeout("tcp", "127.0.0.1:"+strconv.Itoa(port), 300*time.Millisecond)
	if err != nil {
		return false
	}
	_ = conn.Close()
	return true
}

// pspNetHostServerUp waits until the host PPSSPP's built-in ad hoc server
// (27312) and its packet relay (27313) are both listening. An empty reason
// means the session ended meanwhile and nothing should be said.
func pspNetHostServerUp(wait time.Duration) (bool, string) {
	deadline := time.Now().Add(wait)
	adhoc, relay := false, false
	for {
		if kind, _ := pspNetPending(); kind != pspNetHost {
			return false, ""
		}
		if !adhoc {
			adhoc = pspNetPortOpen(netplayPSPAdhocPort)
		}
		if !relay {
			relay = pspNetPortOpen(netplayPSPRelayPort)
		}
		if adhoc && relay {
			return true, ""
		}
		if time.Now().After(deadline) {
			break
		}
		time.Sleep(700 * time.Millisecond)
	}
	if adhoc {
		return false, "This PPSSPP build has no built-in relay — update JukaHub's PPSSPP in Emulators, then host again"
	}
	return false, "PPSSPP did not start its ad hoc server — the join link was not posted"
}

// pspNetJoinInvite joins a PSP game shared by a join link: JukaHub opens
// PPSSPP's ad hoc and relay ports on loopback and carries them through the
// tunnel, then starts the same game in JukaHub's PPSSPP.
func pspNetJoinInvite(room netplayRoom, config *Config) (netplayPlan, error) {
	game, ok := netplayMatchGame(room, netplayLibraryIndex())
	if !ok {
		return netplayPlan{}, fmt.Errorf("%s is not in your library", room.Title)
	}
	if !netplayIsPSP(game.System) {
		return netplayPlan{}, fmt.Errorf("the invite is for a PSP game, but your copy of %s is for %s", filepath.Base(game.Path), game.System)
	}
	if err := pspNetReady(game); err != nil {
		return netplayPlan{}, err
	}
	if err := netTunnelPing(room.Tunnel, 10*time.Second); err != nil {
		return netplayPlan{}, errors.New("no host answered at the join link — the host must stay in the game")
	}
	// The join needs both fixed PPSSPP ports free first, so a running PPSSPP
	// with its own server is a clear message and not two failed sockets.
	for _, p := range []int{netplayPSPAdhocPort, netplayPSPRelayPort} {
		if err := netplayCanListen(p); err != nil {
			return netplayPlan{}, fmt.Errorf("port %d is already in use — close PPSSPP or the other netplay session, then join again", p)
		}
	}
	_, ba, err := netTunnelBridgeStart(room.Tunnel, room.Token, netTunnelRolePSPAdhoc, netplayPSPAdhocPort)
	if err != nil {
		return netplayPlan{}, fmt.Errorf("port %d is already in use — close PPSSPP or the other netplay session, then join again", netplayPSPAdhocPort)
	}
	_, bb, err := netTunnelBridgeStart(room.Tunnel, room.Token, netTunnelRolePSPRelay, netplayPSPRelayPort)
	if err != nil {
		ba.Close()
		return netplayPlan{}, fmt.Errorf("port %d is already in use — close PPSSPP or the other netplay session, then join again", netplayPSPRelayPort)
	}
	netTunnelJoinReset(ba, bb)
	pspNetSetPending(pspNetJoin, game.Path)
	launcher := resolveGameLauncherFor(game)
	if err := launchLibraryGame(game, launcher); err != nil {
		pspNetplayRestoreIni()
		pspNetSetPending(pspNetIdle, "")
		netTunnelJoinClose()
		return netplayPlan{}, err
	}
	if gameLaunchWasHeld(game.Path) {
		pspNetplayRestoreIni()
		pspNetSetPending(pspNetIdle, "")
		netTunnelJoinClose()
		return netplayPlan{}, errors.New("the launch is waiting for another step — press Join game again in a moment")
	}
	if strings.TrimSpace(game.Title) == "" {
		game.Title = gameDisplayTitle(game.Path)
	}
	return netplayPlan{
		Session: netplaySession{Role: netplayJoin, Game: game, Tunnel: room.Tunnel, TunnelToken: room.Token, Engine: netplayEnginePSP},
		Nick:    netplayNickname(),
	}, nil
}
