package main

import (
	"bytes"
	"testing"
)

func TestSteamShortcutBlock(t *testing.T) {
	block := steamShortcutBlock(3, 0x81234567, "JukaHub", "C:\\Games\\JukaHub.exe", "C:\\Games\\JukaHub.exe")
	for _, want := range []string{
		"\x00" + "3\x00", "appid\x00", "appname\x00", "JukaHub\x00",
		"exe\x00", "C:\\Games\\JukaHub.exe\x00", "icon\x00", "LastPlayTime\x00",
		"tags\x00", "JukaHub",
	} {
		if !bytes.Contains(block, []byte(want)) {
			t.Fatalf("block is missing %q", want)
		}
	}
	if block[len(block)-1] != 0x08 {
		t.Fatal("the entry does not end with a block terminator")
	}
}

// steamTestShortcutsFile builds a file the way Steam writes it: the shortcuts
// block holding the entries, closed, then the root closed.
func steamTestShortcutsFile(entries ...[]byte) []byte {
	data := []byte(steamShortcutsHeader)
	for _, e := range entries {
		data = append(data, e...)
	}
	return append(data, 0x08, 0x08)
}

func TestSteamAppendShortcutKeepsExistingGames(t *testing.T) {
	// One existing shortcut with an unusual value type (int32) that a
	// parse-and-rewrite would turn into a string.
	entry := steamShortcutBlock(7, 0x8aaaaaaa, "Other game", "/old/game", "/old/icon")
	old := steamTestShortcutsFile(entry)
	data, err := steamAppendShortcut(old, "/new/jukahub", "/new/jukahub")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, entry) {
		t.Fatal("the existing shortcut's bytes changed")
	}
	if !bytes.HasSuffix(data, []byte{0x08, 0x08}) {
		t.Fatal("the file does not end with both terminators")
	}

	// The new entry must be inside the "shortcuts" block, where Steam and
	// steamShortcutGames read it, numbered after the existing one.
	list := parseBinaryVDF(data).child("shortcuts")
	if list == nil || len(list.Order) != 2 {
		t.Fatalf("shortcuts block = %+v", list)
	}
	if got := list.child("7").get("appname"); got != "Other game" {
		t.Fatalf("entry 7 = %q", got)
	}
	added := list.child("8")
	if added == nil || added.get("appname") != "JukaHub" || added.get("exe") != "/new/jukahub" {
		t.Fatalf("entry 8 = %+v", added)
	}
	if got := steamNextShortcutIndex(data); got != 9 {
		t.Fatalf("next index = %d, want 9", got)
	}

	// Running it again must not add a second JukaHub.
	again, err := steamAppendShortcut(data, "/new/jukahub", "/new/jukahub")
	if err != nil || !bytes.Equal(again, data) {
		t.Fatalf("second run changed the file: %v", err)
	}
}

func TestSteamAppendShortcutFreshAndUnreadable(t *testing.T) {
	fresh, err := steamAppendShortcut(nil, "/new/jukahub", "/new/jukahub")
	if err != nil {
		t.Fatal(err)
	}
	list := parseBinaryVDF(fresh).child("shortcuts")
	if list == nil || list.child("0").get("appname") != "JukaHub" {
		t.Fatalf("fresh file = %q", fresh)
	}
	if !bytes.HasSuffix(fresh, []byte{0x08, 0x08}) {
		t.Fatal("fresh file does not end with both terminators")
	}

	empty := steamTestShortcutsFile()
	if got, err := steamAppendShortcut(empty, "/new/jukahub", "/new/jukahub"); err != nil ||
		parseBinaryVDF(got).child("shortcuts").child("0") == nil {
		t.Fatalf("empty shortcuts block = %q, %v", got, err)
	}

	// A file that is not in Steam's layout is refused, never overwritten.
	for _, bad := range [][]byte{[]byte("garbage"), []byte("\x00other\x00\x08\x08"), []byte("\x00shortcuts\x00truncated")} {
		if got, err := steamAppendShortcut(bad, "/new/jukahub", "/new/jukahub"); err == nil || got != nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
