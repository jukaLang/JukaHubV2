package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// The startup lock stores a salted slow hash, never the code; the right code
// verifies, a wrong one, the other kind's or a tampered value does not; and
// the wrong-attempt count survives a save and reload (a restart must not
// reset the wait).
func TestBootLockHashAndBackoffPersistence(t *testing.T) {
	stored, err := bootLockHash(bootLockKindCode, "UDLRAB")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stored, "UDLRAB") || !strings.HasPrefix(stored, bootLockHashTag+"$code$") {
		t.Fatalf("stored form leaks or is mis-tagged: %q", stored)
	}
	if again, _ := bootLockHash(bootLockKindCode, "UDLRAB"); again == stored {
		t.Fatal("two hashes of one code share a salt")
	}
	if st, ok := bootLockParse(stored); !ok || st.iter < 100000 || len(st.salt) != bootLockSaltLen {
		t.Fatalf("parse: %+v %v", st, ok)
	}
	if !bootLockVerify(stored, "UDLRAB") {
		t.Fatal("the right code was refused")
	}
	for _, wrong := range []string{"UDLRBA", "UDLRA", "", "udlrab"} {
		if bootLockVerify(stored, wrong) {
			t.Fatalf("wrong code %q accepted", wrong)
		}
	}
	pw, _ := bootLockHash(bootLockKindPassword, "UDLRAB")
	if pw == stored || !bootLockVerify(pw, "UDLRAB") {
		t.Fatal("password hash must differ from the code's and still verify")
	}
	parts := strings.Split(stored, "$")
	parts[1] = bootLockKindPassword // a kind swapped by hand changes the hash input
	if bootLockVerify(strings.Join(parts, "$"), "UDLRAB") {
		t.Fatal("a swapped kind verified")
	}
	parts = strings.Split(stored, "$")
	parts[2] = "999999999" // an absurd iteration count is no lock, not a freeze
	for _, bad := range []string{"", "plain", strings.Join(parts, "$"), stored + "$x"} {
		if _, ok := bootLockParse(bad); ok {
			t.Fatalf("parsed %q", bad)
		}
	}

	m := map[string]interface{}{}
	if bootLockFailsFrom(m) != 0 || bootLockWaitFor(0) != 0 || bootLockWaitFor(bootLockFreeTries-1) != 0 {
		t.Fatal("no wait before the free tries are used")
	}
	bootLockStoreFails(m, 7)
	m[bootLockSecretKey] = stored
	m[bootLockPendingKey] = true // a start that never got past the lock
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	var back map[string]interface{}
	if err := json.Unmarshal(raw, &back); err != nil {
		t.Fatal(err)
	}
	if got := bootLockFailsFrom(back); got != 7 {
		t.Fatalf("fails after reload = %d, want 7", got)
	}
	if !bootLockPendingFrom(back) {
		t.Fatal("the never-unlocked mark did not survive the reload")
	}
	if bootLockSecretFrom(back) != stored || !bootLockVerify(bootLockSecretFrom(back), "UDLRAB") {
		t.Fatal("stored code did not survive the reload")
	}
	want := map[int]time.Duration{5: 30 * time.Second, 6: time.Minute, 7: 2 * time.Minute, 8: 4 * time.Minute, 9: 5 * time.Minute, 40: 5 * time.Minute}
	for fails, d := range want {
		if got := bootLockWaitFor(fails); got != d {
			t.Fatalf("wait after %d = %v, want %v", fails, got, d)
		}
	}
	back[bootLockFailsKey] = "-3"
	if bootLockFailsFrom(back) != 0 {
		t.Fatal("a negative hand-edited count must read as 0")
	}
}

// A settings install — Reset settings, a restore from Backup & restore, a
// config-history rollback — carries the lock's keys from the live session, so
// no file can turn the lock off or on without the code (bootLockKeepOnInstall).
func TestBootLockSurvivesSettingsInstall(t *testing.T) {
	stored, err := bootLockHash(bootLockKindPassword, "hunter22")
	if err != nil {
		t.Fatal(err)
	}
	live := map[string]interface{}{
		bootLockSecretKey:    stored,
		bootLockWhenKey:      bootLockWhenWake,
		bootLockFailsKey:     float64(3),
		bootLockPendingKey:   true,
		bootLockVoiceKey:     "voice-hash",
		bootLockVoiceModeKey: bootLockVoiceEither,
		bootLockVoiceMissKey: float64(2),
	}
	// The shipped/reset settings: no lock, a different theme.
	install := map[string]interface{}{bootLockSecretKey: "", "theme": "dark"}
	bootLockKeepOnInstall(live, install)
	for k, want := range live {
		if got, ok := install[k]; !ok || got != want {
			t.Fatalf("install[%s] = %v (%v), want %v", k, got, ok, want)
		}
	}
	if install["theme"] != "dark" {
		t.Fatal("an install must keep everything that is not the lock's")
	}
	// The other direction: a file carrying a lock cannot add one while the
	// session has none (and a lock removed with the forgot hint stays off).
	for _, liveWhenOff := range []map[string]interface{}{{"theme": "dark"}, nil} {
		installWhenOff := map[string]interface{}{bootLockSecretKey: stored, bootLockVoiceKey: "x", "theme": "light"}
		bootLockKeepOnInstall(liveWhenOff, installWhenOff)
		for _, k := range bootLockKeys {
			if _, ok := installWhenOff[k]; ok {
				t.Fatalf("%s was installed from the file", k)
			}
		}
		if installWhenOff["theme"] != "light" {
			t.Fatal("the rest of the install was dropped")
		}
	}
	bootLockKeepOnInstall(live, nil) // a design-only install has no Custom map
}

// The PBKDF2 count a new hash uses fits the budget and never drops below the
// floor; a stored hash keeps the count it wrote, so a slower calibration later
// cannot lock an owner out.
func TestBootLockIterationCalibration(t *testing.T) {
	cases := []struct {
		per, budget time.Duration
		want        int
	}{
		{0, 700 * time.Millisecond, bootLockIter},                        // no reading: the default
		{10 * time.Millisecond, 700 * time.Millisecond, bootLockIterMin}, // far too slow
		{time.Microsecond, 700 * time.Millisecond, bootLockIter},         // fast: no more than the default
		{20 * time.Microsecond, 700 * time.Millisecond, 35000},           // fits the budget
		{time.Millisecond, 0, bootLockIter},                              // no budget: the default
	}
	for _, c := range cases {
		if got := bootLockIterForCost(c.per, c.budget); got != c.want {
			t.Fatalf("%v/%v: got %d, want %d", c.per, c.budget, got, c.want)
		}
	}
	stored, err := bootLockHash(bootLockKindCode, "UDLRAB")
	if err != nil {
		t.Fatal(err)
	}
	st, ok := bootLockParse(stored)
	if !ok || st.iter < bootLockIterMin || st.iter > bootLockIter {
		t.Fatalf("stored iterations = %d (%v), want %d..%d", st.iter, ok, bootLockIterMin, bootLockIter)
	}
	if !bootLockVerify(stored, "UDLRAB") {
		t.Fatal("a hash written with the calibrated count does not verify")
	}
}

// A PC mouse presses the lock's power choices by hit-testing the last frame's
// rows (bootLockPowerHit); a point outside every row is no press.
func TestBootLockPowerHit(t *testing.T) {
	prev := append([]sdl.Rect(nil), bootLock.powerRects...)
	defer func() { bootLock.powerRects = prev }()
	bootLock.powerRects = []sdl.Rect{
		{X: 100, Y: 200, W: 380, H: 52},
		{X: 100, Y: 260, W: 380, H: 52},
	}
	if i, ok := bootLockPowerHit(120, 210); !ok || i != 0 {
		t.Fatalf("first row = %d, %v", i, ok)
	}
	if i, ok := bootLockPowerHit(479, 311); !ok || i != 1 {
		t.Fatalf("second row = %d, %v", i, ok)
	}
	// pointInRect counts its edges as inside, so the misses are a pixel out.
	for _, p := range [][2]int32{{99, 210}, {481, 210}, {120, 199}, {120, 313}} {
		if i, ok := bootLockPowerHit(p[0], p[1]); ok {
			t.Fatalf("point %v hit row %d", p, i)
		}
	}
}

// Kiosk / Kid mode's file (uimode.go) keeps the parent code as the startup
// lock's salted hash, never the code; the mode, the wrong-try count and the
// kid consoles survive a save and reload; a hand edit to a mode or code it
// does not know is Full mode or no code; and deleting the file — the escape
// hatch — is Full mode even with a .bak beside it.
func TestUIModeFileCodeAndRoundTrip(t *testing.T) {
	path := filepath.Join(t.TempDir(), uiModeFileName)
	if got := uiModeLoad(path); got.Mode != uiModeFull || got.Code != "" {
		t.Fatalf("no file: %+v, want Full with no code", got)
	}
	code, err := bootLockHash(bootLockKindCode, "UDLRAB")
	if err != nil {
		t.Fatal(err)
	}
	in := uiModeFile{Mode: uiModeKid, Code: code, Fails: 3, KidConsoles: []string{" Game Boy ", "game boy", "", "SNES"}}
	if err := uiModeSave(path, in); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "UDLRAB") {
		t.Fatal("the code itself was written")
	}
	back := uiModeLoad(path)
	if back.Mode != uiModeKid || back.Fails != 3 || !bootLockVerify(back.Code, "UDLRAB") || bootLockVerify(back.Code, "UDLRBA") {
		t.Fatalf("reload: %+v", back)
	}
	if len(back.KidConsoles) != 2 || back.KidConsoles[0] != "Game Boy" || back.KidConsoles[1] != "SNES" {
		t.Fatalf("kid consoles = %q", back.KidConsoles)
	}
	password, _ := bootLockHash(bootLockKindPassword, "UDLRAB")
	for _, bad := range []uiModeFile{
		{Mode: "admin", Code: "plain", Fails: -4},
		{Mode: uiModeKiosk, Code: password},
	} {
		got := uiModeNormalize(bad)
		if got.Code != "" || got.Fails != 0 || (bad.Mode == "admin" && got.Mode != uiModeFull) {
			t.Fatalf("normalize %+v = %+v", bad, got)
		}
	}
	// A second save leaves the first as the .bak; deleting the live file
	// must still be Full mode, not the backup's Kid mode.
	if err := uiModeSave(path, uiModeFile{Mode: uiModeKiosk}); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if got := uiModeLoad(path); got.Mode != uiModeFull {
		t.Fatalf("deleted file reads as %q, want full", got.Mode)
	}
}
