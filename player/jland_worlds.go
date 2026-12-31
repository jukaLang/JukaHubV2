package main

// jland_worlds.go — the world archive: the worlds JukaLand keeps besides the
// one on screen.
//
// "New world" used to replace the player's world for good. Now it puts the
// old world in a small archive (the last jlandArchiveMax worlds) first, so a
// new world never costs an old build. The Worlds sheet (Start → Worlds…) lists
// the archive and switches to one: the world on screen takes the switched
// world's place in the archive, so nothing is ever lost. Each entry is a full
// JukaLandState snapshot in jukauser.json (jukalandArchive), saved with the
// same debounced writer the current world uses.

import (
	"fmt"
	"strconv"
	"strings"
)

// jlandArchiveMax is how many worlds the archive keeps besides the current one.
const jlandArchiveMax = 5

// jlandArchiveEntries are the archived worlds, newest first. The slice and
// its snapshots are shared with the cache, so callers never modify them.
func jlandArchiveEntries() []*JukaLandState {
	if userConfigCache == nil {
		return nil
	}
	return userConfigCache.JukaLandArchive
}

// jlandArchiveStore records entries in the cache and asks for a save. The
// archive slice is copied first: a debounced save on its timer must never see
// a slice the main thread is changing.
func jlandArchiveStore(entries []*JukaLandState, config *Config) {
	if userConfigCache == nil {
		return
	}
	clean := make([]*JukaLandState, 0, len(entries))
	for _, e := range entries {
		if e != nil {
			clean = append(clean, e)
		}
	}
	userConfigCache.JukaLandArchive = clean
	if config == nil {
		config = appConfig
	}
	user := userConfigFromVariables(config)
	if user == nil {
		return
	}
	user.JukaLand = userConfigCache.JukaLand
	user.JukaLandArchive = clean
	saveUserConfigDebounced(user)
}

// jlandArchivePush puts snap at the front of entries, keeping at most
// jlandArchiveMax worlds, and returns a new slice. Pure.
func jlandArchivePush(entries []*JukaLandState, snap *JukaLandState) []*JukaLandState {
	if snap == nil {
		return append([]*JukaLandState(nil), entries...)
	}
	out := make([]*JukaLandState, 0, min(len(entries)+1, jlandArchiveMax))
	out = append(out, snap)
	for _, e := range entries {
		if e == nil {
			continue
		}
		if len(out) >= jlandArchiveMax {
			break
		}
		out = append(out, e)
	}
	return out
}

// jlandArchiveCurrent saves a snapshot of the world on screen into the archive.
func jlandArchiveCurrent(config *Config) {
	g := jlandRT.game
	if g == nil || g.World == nil || userConfigCache == nil {
		return
	}
	snap := g.snapshot()
	if snap == nil {
		return
	}
	jlandArchiveStore(jlandArchivePush(userConfigCache.JukaLandArchive, snap), config)
}

// jlandWorldDetail is the short line the Worlds sheet draws for a snapshot:
// its seed and what was done in it. Pure.
func jlandWorldDetail(s *JukaLandState) string {
	if s == nil {
		return ""
	}
	var b strings.Builder
	b.WriteString("Seed ")
	b.WriteString(strconv.FormatInt(s.Seed, 10))
	b.WriteString(" · ")
	b.WriteString(strconv.Itoa(s.Mined))
	b.WriteString(" mined · ")
	b.WriteString(strconv.Itoa(s.Placed))
	b.WriteString(" placed")
	if s.Treasure > 0 {
		b.WriteString(" · ")
		b.WriteString(strconv.Itoa(s.Treasure))
		b.WriteString(" chests")
	}
	if s.Slimes > 0 {
		b.WriteString(" · ")
		b.WriteString(strconv.Itoa(s.Slimes))
		b.WriteString(" slimes")
	}
	return b.String()
}

// jlandWorldSummary is the header line for the current world in the Worlds
// sheet, "" when there is no world. Pure.
func jlandWorldSummary(g *jlandGame) string {
	if g == nil || g.World == nil {
		return ""
	}
	line := fmt.Sprintf("Now playing: seed %d — %d mined, %d placed", g.Seed, g.Stats.Mined, g.Stats.Placed)
	if g.Stats.Treasure > 0 {
		line += fmt.Sprintf(", %d chests", g.Stats.Treasure)
	}
	if g.Stats.Slimes > 0 {
		line += fmt.Sprintf(", %d slimes", g.Stats.Slimes)
	}
	return line
}

// jlandSwitchWorld replaces the world on screen with archive entry index. The
// world being left takes that entry's place in the archive, so both stay. A
// live session is refused: friends are in the world on screen.
func jlandSwitchWorld(index int, config *Config) bool {
	entries := jlandArchiveEntries()
	if index < 0 || index >= len(entries) || entries[index] == nil {
		ShowToast("That saved world is no longer there", ToastKindInfo)
		return false
	}
	if jlandCloudSharedActive() {
		ShowToast("The shared world stays in sync while online", ToastKindInfo)
		return false
	}
	if jlandNet.active() {
		ShowToast("Leave the session before switching worlds", ToastKindWarning)
		return false
	}
	next := jlandFromState(entries[index])
	if next == nil {
		ShowToast("That saved world could not be loaded", ToastKindWarning)
		return false
	}
	out := append([]*JukaLandState(nil), entries...)
	if cur := jlandRT.game; cur != nil && cur.World != nil {
		out[index] = cur.snapshot()
	} else {
		out = append(out[:index], out[index+1:]...)
	}
	jlandArchiveStore(out, config)
	jlandNetInstallWorld(next)
	jlandCloudClear()
	jlandRT.slotShownAt = 0
	jlandRT.invalidUntil = 0
	jlandRT.mobs = jlandRT.mobs[:0]
	jlandRT.hurtUntil = 0
	jlandRT.nextHealAt = 0
	jlandUI.rowSig = ""
	PlayActivateSound()
	ShowToast("Switched world — the old one is kept in Worlds", ToastKindSuccess)
	return true
}
