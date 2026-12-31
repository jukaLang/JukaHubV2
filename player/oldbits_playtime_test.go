package main

// oldbits_playtime_test.go — the time played in OldBits games is read from the
// session files OldBits Hub writes and credited to each game's OldBits row.

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// oldBitsSessionTestSetup puts the playtime ledger, the per-day store and the
// counted-session file in temporary places and restores them afterwards.
func oldBitsSessionTestSetup(t *testing.T) string {
	t.Helper()
	dir := playtimeTestStore(t)
	prevPlaytime := playtime
	prevPeriods := playtimePeriods
	prevSeenPath := oldBitsSessionsSeenPath
	t.Cleanup(func() {
		deadline := time.Now().Add(2 * time.Second)
		for oldBitsSessionsScanning.Load() && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		oldBitsSessionsPending.mu.Lock()
		oldBitsSessionsPending.list = nil
		oldBitsSessionsPending.mu.Unlock()
		oldBitsSessionsSeen.mu.Lock()
		oldBitsSessionsSeen.path = ""
		oldBitsSessionsSeen.names = nil
		oldBitsSessionsSeen.mu.Unlock()
		oldBitsSessionsSeenPath = prevSeenPath
		playtime = prevPlaytime
		playtimePeriods = prevPeriods
	})
	playtime = playtimeState{loaded: true, data: newPlaytimeData()}
	playtimePeriods = struct {
		loaded  bool
		path    string
		data    playtimePeriodsFile
		dirty   bool
		rev     uint64
		run     map[string]map[string]playtimePeriodsRunEntry
		runSeq  uint64
		view    clockJumpView
		confirm uint64
	}(playtimePeriods)
	playtimePeriods.loaded = true
	playtimePeriods.path = filepath.Join(dir, "playtime-periods.json")
	playtimePeriods.data = playtimePeriodsFile{Version: playtimePeriodsVersion, Days: map[string]map[string]int64{}}
	playtimePeriods.dirty = false
	playtimePeriods.rev = 0
	playtimePeriods.run = nil
	oldBitsSessionsSeenPath = func() string { return filepath.Join(dir, "oldbits-sessions.json") }
	return dir
}

// oldBitsSessionTestHub writes a fake Hub program folder with a catalogue and
// the given session files.
func oldBitsSessionTestHub(t *testing.T, files map[string]string) string {
	t.Helper()
	hub := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hub, "data", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"futurama","title":"Futurama","install":{"dir":"futurama","launcher_name":"Futurama"}},` +
		`{"id":"gh","title":"Guitar Hero","install":{"dir":"gh","launcher_name":"Guitar Hero"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(hub, "data", "sessions", name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return hub
}

func oldBitsSessionTestBody(game string, start, end int64) string {
	return fmt.Sprintf("game=%s\nversion=2026.11.30\nstart=%d\nend=%d\nrc=0\n", game, start, end)
}

func TestOldBitsSessionParse(t *testing.T) {
	game, start, end, ok := oldBitsSessionParse("game=futurama\nversion=1\nstart=1764000000\nend=1764003600\nrc=0\n")
	if !ok || game != "futurama" || start != 1764000000 || end != 1764003600 {
		t.Fatalf("parsed %q %d %d %v, want futurama 1764000000..1764003600", game, start, end, ok)
	}
	for _, bad := range []string{
		"game=_hub\nstart=1764000000\nend=1764003600\n", // Hub crash
		"game=futurama\nstart=1764003600\nend=1764003600\n",
		"game=futurama\nstart=1764003600\nend=1764000000\n",
		"game=futurama\nstart=\nend=1764000000\n",
		"game=\nstart=1764000000\nend=1764003600\n",
		"no keys here",
	} {
		if _, _, _, ok := oldBitsSessionParse(bad); ok {
			t.Errorf("accepted bad session %q", bad)
		}
	}
}

func TestOldBitsSessionsCreditGamesFromHubFiles(t *testing.T) {
	oldBitsSessionTestSetup(t)
	end := time.Now().Add(-time.Minute).Truncate(time.Second)
	startA := end.Add(-time.Hour)
	startB := end.Add(-30 * time.Minute)
	hub := oldBitsSessionTestHub(t, map[string]string{
		fmt.Sprintf("%d-futurama.txt", startA.Unix()): oldBitsSessionTestBody("futurama", startA.Unix(), startA.Unix()+3600),
		fmt.Sprintf("%d-gh.txt", startB.Unix()):       oldBitsSessionTestBody("gh", startB.Unix(), startB.Unix()+1800),
		fmt.Sprintf("%d-_hub.txt", startB.Unix()):     oldBitsSessionTestBody("_hub", startB.Unix(), startB.Unix()+60),
		fmt.Sprintf("%d-ty.txt", startB.Unix()+1):     "game=ty\nstart=100\nend=50\n",
	})

	sessions := oldBitsSessionsRead(hub)
	if len(sessions) != 2 {
		t.Fatalf("read %d sessions (%+v), want 2 (Futurama and Guitar Hero)", len(sessions), sessions)
	}
	if sessions[0].Title != "Futurama" || sessions[1].Title != "Guitar Hero" {
		t.Fatalf("titles = %q, %q; want Futurama, Guitar Hero", sessions[0].Title, sessions[1].Title)
	}

	oldBitsSessionsPending.mu.Lock()
	oldBitsSessionsPending.list = append(oldBitsSessionsPending.list, sessions...)
	oldBitsSessionsPending.mu.Unlock()
	oldBitsSessionsDrain()

	if got := playtimeGameSecondsFor(oldBitsLibrarySystem, "Futurama"); got != 3600 {
		t.Fatalf("OldBits Futurama time = %d, want 3600", got)
	}
	if got := playtimeGameSecondsFor(oldBitsLibrarySystem, "Guitar Hero"); got != 1800 {
		t.Fatalf("OldBits Guitar Hero time = %d, want 1800", got)
	}
	if got := playtimeGameSecondsFor(portsLibrarySystem, "Futurama"); got != 0 {
		t.Fatalf("OldBits time leaked into the Ports console: %d", got)
	}
	if playtime.data.Total != 5400 {
		t.Fatalf("total = %d, want 5400", playtime.data.Total)
	}
	day := end.Format(wrappedDayKey)
	if got := playtime.data.GameDays[day]; got != 5400 {
		t.Fatalf("GameDays[%s] = %d, want 5400", day, got)
	}
	if got := playtimePeriods.data.Days[day]["OldBits|Futurama"]; got != 3600 {
		t.Fatalf("periods OldBits|Futurama = %d, want 3600", got)
	}
	if len(playtime.sessions) != 2 {
		t.Fatalf("session log holds %d records, want 2: %+v", len(playtime.sessions), playtime.sessions)
	}
	for _, s := range playtime.sessions {
		if s.System != oldBitsLibrarySystem {
			t.Errorf("session log record %+v is not under OldBits", s)
		}
	}

	// The counted file names are saved, so the same Hub files are not added
	// again on the next read or the next run.
	seenPath := oldBitsSessionsSeenPath()
	if raw, err := os.ReadFile(seenPath); err != nil || !strings.Contains(string(raw), "futurama.txt") {
		t.Fatalf("counted sessions file = %q, err %v", raw, err)
	}
	oldBitsSessionsSeen.mu.Lock()
	oldBitsSessionsSeen.path, oldBitsSessionsSeen.names = "", nil
	oldBitsSessionsSeen.mu.Unlock()
	oldBitsSessionsPending.mu.Lock()
	oldBitsSessionsPending.list = append(oldBitsSessionsPending.list, sessions...)
	oldBitsSessionsPending.mu.Unlock()
	oldBitsSessionsDrain()
	if got := playtimeGameSecondsFor(oldBitsLibrarySystem, "Futurama"); got != 3600 {
		t.Fatalf("Futurama time after re-reading the same session = %d, want 3600", got)
	}
	if got := playtimeGameSecondsFor(oldBitsLibrarySystem, "Guitar Hero"); got != 1800 {
		t.Fatalf("Guitar Hero time after re-reading the same session = %d, want 1800", got)
	}
	if playtime.data.Total != 5400 {
		t.Fatalf("total after re-reading = %d, want 5400", playtime.data.Total)
	}
}

// A few Hub games are installed in a folder named differently from the
// catalogue id the Hub writes in its sessions ("gh" vs "gh1"). The session
// must still credit the game row's title, not a title made from the id.
func TestOldBitsSessionsMatchCatalogueIDToInstalledFolder(t *testing.T) {
	oldBitsSessionTestSetup(t)
	end := time.Now().Add(-time.Minute).Truncate(time.Second)
	start := end.Add(-20 * time.Minute)
	hub := t.TempDir()
	if err := os.MkdirAll(filepath.Join(hub, "data", "sessions"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(hub, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	catalog := `{"games":[{"id":"gh1","title":"Guitar Hero","install":{"dir":"gh","launcher_name":"Guitar Hero"}}]}`
	if err := os.WriteFile(filepath.Join(hub, "assets", "catalog_snapshot.json"), []byte(catalog), 0o644); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("%d-gh1.txt", start.Unix())
	if err := os.WriteFile(filepath.Join(hub, "data", "sessions", name),
		[]byte(oldBitsSessionTestBody("gh1", start.Unix(), start.Unix()+1200)), 0o644); err != nil {
		t.Fatal(err)
	}
	sessions := oldBitsSessionsRead(hub)
	if len(sessions) != 1 || sessions[0].Title != "Guitar Hero" {
		t.Fatalf("sessions = %+v, want the catalogue's Guitar Hero for gh1", sessions)
	}
}

func TestOldBitsSessionsKickReadsOffThreadAndCreditsOnce(t *testing.T) {
	oldBitsSessionTestSetup(t)
	start := time.Now().Add(-time.Hour).Truncate(time.Second)
	hub := oldBitsSessionTestHub(t, map[string]string{
		fmt.Sprintf("%d-futurama.txt", start.Unix()): oldBitsSessionTestBody("futurama", start.Unix(), start.Unix()+900),
	})

	oldBitsSessionsKickAt(hub)
	deadline := time.Now().Add(3 * time.Second)
	for {
		oldBitsSessionsDrain()
		if playtimeGameSecondsFor(oldBitsLibrarySystem, "Futurama") == 900 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the Hub session was not credited in time")
		}
		time.Sleep(2 * time.Millisecond)
	}
	for oldBitsSessionsScanning.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	if oldBitsSessionsScanning.Load() {
		t.Fatal("the Hub session reader did not finish")
	}

	// A second kick over the same folder does not count the session again.
	oldBitsSessionsKickAt(hub)
	for oldBitsSessionsScanning.Load() && time.Now().Before(deadline) {
		time.Sleep(time.Millisecond)
	}
	oldBitsSessionsDrain()
	oldBitsSessionsDrain()
	if got := playtimeGameSecondsFor(oldBitsLibrarySystem, "Futurama"); got != 900 {
		t.Fatalf("Futurama time after a second kick = %d, want 900", got)
	}
}

// The counted-session list keeps every live session file, however many the
// Hub has written: trimming the list would credit the oldest sessions again
// on the next read. Names whose file is gone are dropped.
func TestOldBitsSessionsSeenSaveKeepsLiveSessions(t *testing.T) {
	oldBitsSessionsSeen.mu.Lock()
	prevPath, prevNames := oldBitsSessionsSeen.path, oldBitsSessionsSeen.names
	oldBitsSessionsSeen.mu.Unlock()
	t.Cleanup(func() {
		oldBitsSessionsSeen.mu.Lock()
		oldBitsSessionsSeen.path, oldBitsSessionsSeen.names = prevPath, prevNames
		oldBitsSessionsSeen.mu.Unlock()
	})

	path := filepath.Join(t.TempDir(), "oldbits-sessions.json")
	names := map[string]bool{"old-removed.txt": true}
	live := map[string]bool{}
	for i := 0; i < 2100; i++ {
		n := fmt.Sprintf("%d-game.txt", 100000+i)
		names[n] = true
		live[n] = true
	}
	oldBitsSessionsSeenSave(path, names, live)
	oldBitsSessionsSeen.mu.Lock()
	oldBitsSessionsSeen.path, oldBitsSessionsSeen.names = "", nil
	oldBitsSessionsSeen.mu.Unlock()
	got := oldBitsSessionsSeenLoad(path)
	if len(got) != len(live) {
		t.Fatalf("saved %d names, want all %d live sessions kept", len(got), len(live))
	}
	if got["old-removed.txt"] {
		t.Fatal("a session file no longer on the card was kept in the counted list")
	}
}

func TestOldBitsHubMenuIsNotRecordedAsAGameLaunch(t *testing.T) {
	if portRecordsGameLaunch("/mnt/SDCARD/Roms/PORTS/OldBits Hub.sh", false) {
		t.Error("OldBits Hub was recorded as a game launch")
	}
	if portRecordsGameLaunch("/mnt/SDCARD/Ports/OldBits Hub.SH", false) {
		t.Error("OldBits Hub with a different case was recorded as a game launch")
	}
	if portRecordsGameLaunch("/mnt/SDCARD/Ports/PortMaster/PortMaster.sh", true) {
		t.Error("PortMaster was recorded as a game launch")
	}
	if !portRecordsGameLaunch("/mnt/SDCARD/Ports/Sonic.sh", false) {
		t.Error("an ordinary port is not recorded as a game launch")
	}
}
