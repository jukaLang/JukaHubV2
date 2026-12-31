package main

// xboxboost_port_test.go covers which ports get the whole handheld: every game
// port on a 1 GB handheld (Streets of Rage 4 ran into the card's swap file
// beside JukaHub, JH-K7NKHB; the OldBits games' Hub starts them at nice -19 on a
// machine with nothing else running, JH-49UVPR), the streaming port as its own
// kind, and the launchers that are not games.

import (
	"os"
	"path/filepath"
	"testing"
)

func TestXboxBoostPortKindGivesGamePortsTheBoost(t *testing.T) {
	dir := t.TempDir()
	// An OldBits game: a console game recompiled to run natively.
	gameDir := filepath.Join(dir, "desa")
	if err := os.MkdirAll(gameDir, 0o755); err != nil {
		t.Fatal(err)
	}
	oldBits := filepath.Join(dir, oldBitsLauncherPrefix+"Desa"+".sh")
	body := "#!/bin/bash\n" + oldBitsLauncherDirMark + gameDir + "\ncd '" + gameDir + "' || exit 1\n"
	if err := os.WriteFile(oldBits, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := xboxBoostPortKind(oldBits); got != xboxBoostGame {
		t.Fatalf("an OldBits game's kind = %v, want the game boost", got)
	}
	// A PortMaster port: the heavy ones are native games as well.
	plain := filepath.Join(dir, "StreetsOfRage4.sh")
	if got := xboxBoostPortKind(plain); got != xboxBoostGame {
		t.Fatalf("a game port's kind = %v, want the game boost", got)
	}
	// The Hub's menu is not a game: it is a launcher for them.
	hub := filepath.Join(dir, oldBitsHubScriptName)
	if got := xboxBoostPortKind(hub); got != xboxBoostNone {
		t.Fatalf("the Hub itself was boosted as a game: %v", got)
	}
	// GreenOvercast keeps its streaming kind, which the game's must not take.
	stream := filepath.Join(dir, "GreenOvercast.sh")
	if got := xboxBoostPortKind(stream); got != xboxBoostStream {
		t.Fatalf("the streaming port's kind = %v", got)
	}
}

func TestXboxBoostPortsNeedMemoryIsTheOneGigabyteHandhelds(t *testing.T) {
	was := xboxBoostRAMTotalMB
	defer func() { xboxBoostRAMTotalMB = was }()
	for total, want := range map[uint64]bool{
		0:    false, // no /proc/meminfo (a PC): nothing to decide here
		974:  true,  // TrimUI Smart Pro
		990:  true,  // TrimUI Brick
		1500: false, // 2 GB and up: the port has the room already
		2048: false,
	} {
		xboxBoostRAMTotalMB = func() uint64 { return total }
		if got := xboxBoostPortsNeedMemory(); got != want {
			t.Fatalf("with %d MB of RAM: need = %v, want %v", total, got, want)
		}
	}
}
