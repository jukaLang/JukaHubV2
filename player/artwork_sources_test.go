package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestArtworkAbbreviatedSeriesMatchesItsOwnGame(t *testing.T) {
	idx := newArtworkIndex([]string{
		"Grand Theft Auto - Chinatown Wars (USA)",
		"Grand Theft Auto - Sindacco Chronicles (USA)",
		"Grand Theft Auto - Vice City Stories (USA)",
	})
	for stem, want := range map[string]string{
		"GTA China Town Wars":      "Grand Theft Auto - Chinatown Wars (USA)",
		"GTA Sindacco Chronicles":  "Grand Theft Auto - Sindacco Chronicles (USA)",
		"GTA - Vice City Stories":  "Grand Theft Auto - Vice City Stories (USA)",
		"GTA Liberty City Stories": "",
	} {
		got, ok := idx.match(stem)
		if !ok {
			got, _ = idx.closest(stem)
		}
		if got != want {
			t.Errorf("%q matched %q, want %q", stem, got, want)
		}
	}
}

func TestWikipediaPickTakesOnlyTheGameItself(t *testing.T) {
	raw := []byte(`{"query":{"pages":{
	"1":{"title":"Aladdin","index":1,"description":"1992 American film","thumbnail":{"source":"film"}},
	"2":{"title":"Aladdin (video game)","index":2,"description":"1993 video game","thumbnail":{"source":"box"}},
	"3":{"title":"Grand Theft Auto: Vice City","index":3,"description":"2002 video game","thumbnail":{"source":"vc"}}}}}`)
	for title, want := range map[string]string{"Aladdin": "box", "GTA Vice City Stories": ""} {
		if got, err := wikipediaPick(raw, title); err != nil || got != want {
			t.Errorf("wikipediaPick(%q) = %q, %v; want %q", title, got, err, want)
		}
	}
}

func TestDiscSerialFromCueAndName(t *testing.T) {
	dir := t.TempDir()
	// A minimal ISO 9660 image: volume descriptor, root directory, SYSTEM.CNF.
	img := make([]byte, 20*2048)
	pvd := img[16*2048:]
	pvd[0] = 1
	copy(pvd[1:], "CD001")
	pvd[158], pvd[167] = 18, 8 // root at sector 18, 2048 bytes
	rec := img[18*2048:]
	name := "SYSTEM.CNF;1"
	rec[0], rec[2], rec[32] = byte(34+len(name)), 19, byte(len(name))
	copy(rec[33:], name)
	copy(img[19*2048:], `BOOT = cdrom:\SLUS_005.94;1`)
	if err := os.WriteFile(filepath.Join(dir, "g.bin"), img, 0o600); err != nil {
		t.Fatal(err)
	}
	cue := filepath.Join(dir, "g.cue")
	if err := os.WriteFile(cue, []byte("FILE \"g.bin\" BINARY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := psDiscSerial(cue); got != "SLUS-00594" {
		t.Errorf("serial from cue = %q", got)
	}
	if got := psDiscSerial(filepath.Join(dir, "Game (SCUS-94163).chd")); got != "SCUS-94163" {
		t.Errorf("serial from name = %q", got)
	}
}
