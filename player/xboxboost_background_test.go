package main

// xboxboost_background_test.go — the boost's background half, on fakes: the
// start's slow work runs beside the game and used to be invisible to a test
// (live caches, a live recognizer, a live /proc), so a step that quietly found
// nothing looked exactly like one that worked. Every category is now behind a
// seam: the test injects a fake cache clearer, a fake prefetch, a fake library
// scan, a fake recognizer, a fake page-cache drop, a fake thread directory and
// a fake command runner, and checks both answers — the action on the fake when
// the target is there, and the line naming what was looked for when it is not.
//
// The end of a boosted game is here too: the threads step back forward, and a
// value someone changed during the game is left alone.

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// fakeBackground is a fake for everything the background half reaches outside
// itself, with a counter per action.
type fakeBackground struct {
	prefetch        int
	prefetchStopped int
	scanning        bool
	scanStopped     int
	speech          bool
	speechAsked     int
	caches          bool
	dropAsked       int
	freeOSCalls     int
}

// withBackgroundFakes puts f behind the background half for one test.
func withBackgroundFakes(t *testing.T, f *fakeBackground) {
	t.Helper()
	oldFree, oldState, oldPrefetch := xboxBoostFreeOSMemory, xboxBoostPrefetchState, xboxBoostPrefetchStop
	oldScan, oldScanStop := xboxBoostScanning, xboxBoostScanStop
	oldSpeech, oldDrop, oldEvict := xboxBoostSpeechStop, xboxBoostDropCaches, xboxBoostEvictCaches
	xboxBoostFreeOSMemory = func() { f.freeOSCalls++ }
	xboxBoostPrefetchState = func() int { return f.prefetch }
	xboxBoostPrefetchStop = func() { f.prefetchStopped++ }
	xboxBoostScanning = func() bool { return f.scanning }
	xboxBoostScanStop = func() { f.scanStopped++ }
	xboxBoostSpeechStop = func() bool { f.speechAsked++; return f.speech }
	xboxBoostDropCaches = func() bool { f.dropAsked++; return f.caches }
	xboxBoostEvictCaches = func() { f.caches = true }
	t.Cleanup(func() {
		xboxBoostFreeOSMemory, xboxBoostPrefetchState, xboxBoostPrefetchStop = oldFree, oldState, oldPrefetch
		xboxBoostScanning, xboxBoostScanStop = oldScan, oldScanStop
		xboxBoostSpeechStop, xboxBoostDropCaches, xboxBoostEvictCaches = oldSpeech, oldDrop, oldEvict
	})
}

// backgroundSession is a session whose speech wait has long passed, so its
// background half runs at once.
func backgroundSession(kind xboxBoostKind) *xboxBoostSession {
	return &xboxBoostSession{
		kind:    kind,
		label:   "test",
		begun:   time.Now().Add(-time.Hour),
		applied: make(chan struct{}),
	}
}

func backgroundDetails(s *xboxBoostSession) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return strings.Join(s.details, "; ")
}

// Every category with something to do does it on the fake, and says what it
// did.
func TestBackgroundHalfActsOnEveryCategory(t *testing.T) {
	f := &fakeBackground{prefetch: 2, scanning: true, speech: true, caches: true}
	withBackgroundFakes(t, f)
	s := backgroundSession(xboxBoostNone)
	s.background(0)

	if f.freeOSCalls == 0 {
		t.Errorf("the Go heap was never handed back")
	}
	if f.prefetchStopped != 1 {
		t.Errorf("two pending prefetches and %d stopped", f.prefetchStopped)
	}
	if f.scanStopped != 1 {
		t.Errorf("a scanning library and %d scans stopped", f.scanStopped)
	}
	if f.speechAsked != 1 || f.speechStopped() != 1 {
		t.Errorf("the recognizer was asked %d times and stopped %d", f.speechAsked, f.speechStopped())
	}
	if f.dropAsked != 1 {
		t.Errorf("the page cache drop was asked for %d times", f.dropAsked)
	}
	details := backgroundDetails(s)
	for _, want := range []string{
		"video link prefetch stopped (2 link(s))",
		"media library scan stopped",
		"speech recognizer stopped",
		"page cache dropped",
	} {
		if !strings.Contains(details, want) {
			t.Errorf("the log has no %q: %q", want, details)
		}
	}
}

// speechStopped is how many times the fake recognizer said it stopped.
func (f *fakeBackground) speechStopped() int {
	if f.speech {
		return f.speechAsked
	}
	return 0
}

// Every category with nothing to do says so, in its own words: no prefetch to
// stop, no scan running, no recognizer to stop, no page cache dropped.
func TestBackgroundHalfSaysWhatWasNotThere(t *testing.T) {
	f := &fakeBackground{}
	withBackgroundFakes(t, f)
	s := backgroundSession(xboxBoostNone)
	s.background(0)

	if f.prefetchStopped != 0 || f.scanStopped != 0 {
		t.Errorf("nothing was there and %d prefetches and %d scans were stopped", f.prefetchStopped, f.scanStopped)
	}
	details := backgroundDetails(s)
	for _, want := range []string{
		"no video link prefetch to stop",
		"media library not scanning",
		"speech recognizer not running",
		"page cache not dropped",
	} {
		if !strings.Contains(details, want) {
			t.Errorf("the log has no %q: %q", want, details)
		}
	}
	if strings.Contains(details, "prefetch stopped") || strings.Contains(details, "scan stopped") {
		t.Errorf("a stopped line for something that was not running: %q", details)
	}
}

// The caches the foreground half empties for the game: the action on the fake,
// and the line.
func TestForegroundCachesAreEmptiedForTheGame(t *testing.T) {
	f := &fakeBackground{}
	withBackgroundFakes(t, f)
	s := &xboxBoostSession{}
	s.freeCaches()
	if !f.caches {
		t.Errorf("JukaHub's caches were not emptied for the game")
	}
	if details := backgroundDetails(s); !strings.Contains(details, "JukaHub's caches emptied") {
		t.Errorf("the log does not say the caches went: %q", details)
	}
}

// ── The radios ──────────────────────────────────────────────────────────────

// fakeRadio is a fake /sys/class/net and a fake iw: one wireless interface,
// with the power saving the fake firmware reports.
type fakeRadio struct {
	root    string
	powerOn bool
	calls   []string
	tools   map[string]string
}

func withFakeRadio(t *testing.T, powerOn bool, tools ...string) *fakeRadio {
	t.Helper()
	r := &fakeRadio{powerOn: powerOn, root: filepath.Join(t.TempDir(), "net"), tools: map[string]string{}}
	for _, tool := range tools {
		r.tools[tool] = "/usr/sbin/" + tool
	}
	oldRoot, oldLook, oldRun := xboxBoostNetRoot, xboxBoostLookPath, xboxBoostRunCmd
	xboxBoostNetRoot = r.root
	xboxBoostLookPath = func(name string) (string, error) {
		if p, ok := r.tools[name]; ok {
			return p, nil
		}
		return "", errors.New(name + " not found")
	}
	xboxBoostRunCmd = r.run
	t.Cleanup(func() { xboxBoostNetRoot, xboxBoostLookPath, xboxBoostRunCmd = oldRoot, oldLook, oldRun })
	return r
}

// run answers as iw would: "Power save: on/off" for `iw dev <if> get
// power_save`, nothing for `iw dev <if> set power_save on|off`.
func (r *fakeRadio) run(name string, args ...string) (string, error) {
	r.calls = append(r.calls, name+" "+strings.Join(args, " "))
	if len(args) < 4 || args[0] != "dev" || args[3] != "power_save" {
		return "", nil
	}
	switch args[2] {
	case "get":
		if r.powerOn {
			return "Power save: on\n", nil
		}
		return "Power save: off\n", nil
	case "set":
		if len(args) >= 5 {
			r.powerOn = args[4] == "on"
		}
	}
	return "", nil
}

// wireless adds one interface with its wireless entry.
func (r *fakeRadio) wireless(t *testing.T, name string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(r.root, name), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.root, name, "wireless"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

// A stream's radio with power saving on is switched off, recorded in the crash
// marker, and switched back on when the stream ends.
func TestBackgroundWiFiActsAndIsRecorded(t *testing.T) {
	dir := t.TempDir()
	withMarker(t, dir)
	r := withFakeRadio(t, true, "iw")
	r.wireless(t, "wlan0")
	s := backgroundSession(xboxBoostStream)
	s.background(0)

	if r.powerOn {
		t.Fatalf("the radio is still power saving: %v", r.calls)
	}
	details := backgroundDetails(s)
	if !strings.Contains(details, "Wi-Fi power saving off (iw:wlan0)") {
		t.Errorf("the log does not say the radio was switched: %q", details)
	}
	raw, err := os.ReadFile(xboxBoostMarkerPath())
	if err != nil || !strings.Contains(string(raw), "iw:wlan0") {
		t.Fatalf("the crash marker does not cover the radio (%v): %s", err, raw)
	}

	// The stream ends.
	s.restoreLocked()
	if !r.powerOn {
		t.Fatalf("the radio's power saving was not put back: %v", r.calls)
	}
	if regularFile(xboxBoostMarkerPath()) {
		t.Errorf("the marker survived the restore")
	}
}

// A radio whose power saving is already off is not recorded and nothing is
// written to it — and the log says so rather than saying nothing.
func TestBackgroundWiFiSaysWhenThereIsNothingToSwitch(t *testing.T) {
	// These sessions step the test process's threads back and are never
	// ended: give them a task list of their own, forgotten afterwards.
	withFakeThreads(t)
	dir := t.TempDir()
	withMarker(t, dir)
	r := withFakeRadio(t, false, "iw")
	r.wireless(t, "wlan0")
	s := backgroundSession(xboxBoostStream)
	s.background(0)
	if details := backgroundDetails(s); !strings.Contains(details, "Wi-Fi power saving already off on wlan0") {
		t.Errorf("a radio already unpaused was reported as %q, want it named", details)
	}
	if raw, _ := os.ReadFile(xboxBoostMarkerPath()); strings.Contains(string(raw), "wlan0") {
		t.Errorf("a radio nothing was written to is in the marker: %s", raw)
	}
	if r.powerOn || len(r.calls) != 1 {
		t.Errorf("the fake radio is power saving %v after %d commands, want the one get and nothing written: %v",
			r.powerOn, len(r.calls), r.calls)
	}

	// No wireless interface at all: the line names the folder it looked in.
	empty := filepath.Join(t.TempDir(), "net")
	if err := os.MkdirAll(empty, 0o755); err != nil {
		t.Fatal(err)
	}
	old := xboxBoostNetRoot
	xboxBoostNetRoot = empty
	t.Cleanup(func() { xboxBoostNetRoot = old })
	none := backgroundSession(xboxBoostStream)
	none.background(0)
	if details := backgroundDetails(none); !strings.Contains(details, "no wireless interface to unpause") || !strings.Contains(details, empty) {
		t.Errorf("no interface was reported as %q, want the folder it looked in", details)
	}

	// No iw and no iwconfig: it says which tools it wanted, not silence.
	noTools := withFakeRadio(t, true)
	noTools.wireless(t, "wlan0")
	noTool := backgroundSession(xboxBoostStream)
	noTool.background(0)
	if details := backgroundDetails(noTool); !strings.Contains(details, "no iw or iwconfig") {
		t.Errorf("a machine with no radio tool was reported as %q", details)
	}
}

// ── JukaHub's own threads ───────────────────────────────────────────────────

// fakeThreads is a fake /proc/self/task: one stat file per thread, and the
// kernel calls behind seams that read and write a thread's nice and I/O class.
type fakeThreads struct {
	root   string
	nice   map[int]int
	ioprio map[int]int
	moves  []string
}

func withFakeThreads(t *testing.T) *fakeThreads {
	t.Helper()
	f := &fakeThreads{root: t.TempDir(), nice: map[int]int{}, ioprio: map[int]int{}}
	oldRoot := xboxBoostTaskRoot
	oldSet, oldGet, oldSetIO, oldBack := xboxBoostThreadNiceSet, xboxBoostThreadIOPrioGet, xboxBoostThreadIOPrioSet, xboxBoostThreadIOPrioBack
	xboxBoostTaskRoot = func() string { return f.root }
	xboxBoostThreadNiceSet = func(tid, nice int) error {
		f.moves = append(f.moves, "nice "+strconv.Itoa(tid)+" "+strconv.Itoa(nice))
		// As the kernel would: the thread's stat file is what reads back.
		return f.writeStat(t, tid, nice)
	}
	xboxBoostThreadIOPrioGet = func(tid int) (int, bool) {
		p, ok := f.ioprio[tid]
		return p, ok
	}
	xboxBoostThreadIOPrioSet = func(tid, prio int) error {
		f.moves = append(f.moves, "ioprio "+strconv.Itoa(tid)+" "+strconv.Itoa(prio))
		f.ioprio[tid] = prio
		return nil
	}
	xboxBoostThreadIOPrioBack = func(prio int) int { return prio }
	t.Cleanup(func() {
		xboxBoostTaskRoot = oldRoot
		xboxBoostThreadNiceSet, xboxBoostThreadIOPrioGet, xboxBoostThreadIOPrioSet, xboxBoostThreadIOPrioBack = oldSet, oldGet, oldSetIO, oldBack
		xboxBoostHub.mu.Lock()
		xboxBoostHub.threads = nil
		xboxBoostHub.mu.Unlock()
	})
	return f
}

// thread adds one thread with its nice and I/O priority (its class in the top
// bits).
func (f *fakeThreads) thread(t *testing.T, tid, nice, ioprioClass int) {
	t.Helper()
	f.ioprio[tid] = ioprioClass << 13
	if err := f.writeStat(t, tid, nice); err != nil {
		t.Fatal(err)
	}
}

// writeStat writes one thread's /proc stat file, with nice as field 19.
func (f *fakeThreads) writeStat(t *testing.T, tid, nice int) error {
	if t != nil {
		t.Helper()
	}
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[16] = strconv.Itoa(nice)
	dir := filepath.Join(f.root, strconv.Itoa(tid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	line := "4242 (JukaHub) " + strings.Join(fields, " ")
	f.nice[tid] = nice
	return os.WriteFile(filepath.Join(dir, "stat"), []byte(line+"\n"), 0o644)
}

// Threads ahead of the boost are stepped back — both their nice and their I/O
// class — a thread that is already behind is left, and the end of the game
// puts exactly the moved ones back, leaving a value someone changed since.
func TestBackgroundThreadsStepBackAndForward(t *testing.T) {
	f := withFakeThreads(t)
	f.thread(t, 11, 0, 2)  // JukaHub's busiest worker
	f.thread(t, 12, 15, 3) // the library index's CRC pass: already behind
	f.thread(t, 13, 0, 0)  // a normal worker with no I/O class
	n, why := xboxBoostStepBack()
	if n != 2 || why != "" {
		t.Fatalf("step back moved %d threads (%q), want 11 and 13", n, why)
	}
	if f.nice[11] != xboxBoostHubNice || f.nice[13] != xboxBoostHubNice {
		t.Errorf("nice = %v, want 11 and 13 at %d", f.nice, xboxBoostHubNice)
	}
	if f.nice[12] != 15 || f.ioprio[12] != 3<<13 {
		t.Errorf("a thread already behind the boost was moved: nice %d, ioprio %d", f.nice[12], f.ioprio[12])
	}
	if f.ioprio[11] != xboxBoostIOIdle || f.ioprio[13] != xboxBoostIOIdle {
		t.Errorf("ioprio = %v, want the idle class on 11 and 13", f.ioprio)
	}

	// While the game played, someone changed one thread's priority on purpose.
	if err := f.writeStat(t, 11, 5); err != nil {
		t.Fatal(err)
	}

	if back := xboxBoostStepForward(); back == 0 {
		t.Fatalf("no thread was put back")
	}
	if f.nice[11] != 5 {
		t.Errorf("a thread someone set to nice 5 during the game is now %d, want it left alone", f.nice[11])
	}
	if f.nice[13] != 0 {
		t.Errorf("thread 13 is at nice %d after the game, want its own 0", f.nice[13])
	}
	if f.ioprio[13] != 0 {
		t.Errorf("thread 13's I/O class is %d after the game, want none", f.ioprio[13])
	}

	// Nothing left to move is a reason, not a silence: every thread is at the
	// boost's priority already (11 kept the value someone set, so it is put
	// back at the boost's for this check).
	f.thread(t, 14, xboxBoostHubNice, 3)
	if err := f.writeStat(t, 11, xboxBoostHubNice); err != nil {
		t.Fatal(err)
	}
	if err := f.writeStat(t, 13, xboxBoostHubNice); err != nil {
		t.Fatal(err)
	}
	f.ioprio[11], f.ioprio[13] = xboxBoostIOIdle, xboxBoostIOIdle
	n, why = xboxBoostStepBack()
	if n != 0 || !strings.Contains(why, "already at priority") || !strings.Contains(why, f.root) {
		t.Errorf("a thread list already stepped back answered (%d, %q), want the reason and the folder (nice %v, ioprio %v, moves %v)",
			n, why, f.nice, f.ioprio, f.moves)
	}

	// A thread directory that is not there names itself.
	old := xboxBoostTaskRoot
	xboxBoostTaskRoot = func() string { return filepath.Join(f.root, "missing") }
	t.Cleanup(func() { xboxBoostTaskRoot = old })
	if n, why = xboxBoostStepBack(); n != 0 || !strings.Contains(why, "not readable") {
		t.Errorf("a missing thread directory answered (%d, %q), want it named", n, why)
	}
}
