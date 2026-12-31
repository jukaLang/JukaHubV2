package main

// faststart_hub_test.go — Faster game starts' step back, on a fake thread
// directory: the bug that made this file exist is that the window's teardown
// reset every thread it found at the window's values, including one that had
// chosen them before the game started (the library index's CRC pass sits at
// nice 19, idle I/O). A deliberately quiet worker was raised with everything
// else. The first test fails on that code.

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// fakeTaskDir is a fake /proc/self/task: one directory per thread with its stat
// and comm files, and the kernel's calls behind the same seams the boost uses,
// recording what each step wrote.
type fakeTaskDir struct {
	t      *testing.T
	root   string
	nice   map[int]int
	ioprio map[int]int
	notes  []string
}

func withFakeTaskDir(t *testing.T) *fakeTaskDir {
	t.Helper()
	f := &fakeTaskDir{t: t, root: t.TempDir(), nice: map[int]int{}, ioprio: map[int]int{}}
	oldRoot := xboxBoostTaskRoot
	oldSet, oldGet, oldSetIO := xboxBoostThreadNiceSet, xboxBoostThreadIOPrioGet, xboxBoostThreadIOPrioSet
	oldNote, oldSound := hubThreadSkipNote, fastStartIsSoundThread
	xboxBoostTaskRoot = func() string { return f.root }
	xboxBoostThreadNiceSet = func(tid, nice int) error {
		f.nice[tid] = nice
		return f.writeStat(tid, nice)
	}
	xboxBoostThreadIOPrioGet = func(tid int) (int, bool) {
		p, ok := f.ioprio[tid]
		return p, ok
	}
	xboxBoostThreadIOPrioSet = func(tid, prio int) error {
		f.ioprio[tid] = prio
		return nil
	}
	hubThreadSkipNote = func(scope, format string, args ...any) {
		f.notes = append(f.notes, scope+": "+fmt.Sprintf(format, args...))
	}
	fastStartIsSoundThread = func(root string, tid int) bool {
		raw, err := os.ReadFile(filepath.Join(root, strconv.Itoa(tid), "comm"))
		return err == nil && strings.HasPrefix(string(raw), "SDLAudio")
	}
	t.Cleanup(func() {
		xboxBoostTaskRoot = oldRoot
		xboxBoostThreadNiceSet, xboxBoostThreadIOPrioGet, xboxBoostThreadIOPrioSet = oldSet, oldGet, oldSetIO
		hubThreadSkipNote, fastStartIsSoundThread = oldNote, oldSound
		fastStartHub.mu.Lock()
		fastStartHub.threads, fastStartHub.seen = nil, nil
		fastStartHub.mu.Unlock()
	})
	return f
}

// thread adds one thread with its nice, I/O priority and comm.
func (f *fakeTaskDir) thread(tid, nice, ioprio int, comm string) {
	f.t.Helper()
	f.ioprio[tid] = ioprio
	if comm == "" {
		comm = "JukaHub"
	}
	dir := filepath.Join(f.root, strconv.Itoa(tid))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "comm"), []byte(comm+"\n"), 0o644); err != nil {
		f.t.Fatal(err)
	}
	if err := f.writeStat(tid, nice); err != nil {
		f.t.Fatal(err)
	}
}

// writeStat writes one thread's /proc stat file, with nice as field 19.
func (f *fakeTaskDir) writeStat(tid, nice int) error {
	fields := make([]string, 20)
	for i := range fields {
		fields[i] = "0"
	}
	fields[0] = "S"
	fields[16] = strconv.Itoa(nice)
	f.nice[tid] = nice
	return os.WriteFile(filepath.Join(f.root, strconv.Itoa(tid), "stat"),
		[]byte("4242 (JukaHub) "+strings.Join(fields, " ")+"\n"), 0o644)
}

// The bug, pinned: a thread that was already at the window's values before the
// game keeps them through the step back and the teardown, and the teardown says
// so; the window still moves the thread that was ahead, and SDL's sound thread
// is never touched.
func TestFastStartLeavesAThreadAlreadySteppedBack(t *testing.T) {
	f := withFakeTaskDir(t)
	f.thread(21, fastStartHubNice, fastStartHubIO, "")   // the CRC pass: already behind
	f.thread(22, 0, 0, "")                               // ahead of the game
	f.thread(23, 0, 0, "SDLAudioP2")                     // music under the game
	f.thread(24, fastStartHubNice+2, fastStartHubIO, "") // behind by its nice already

	if n := fastStartStepBack(); n != 1 {
		t.Fatalf("step back moved %d threads, want only thread 22 (nice %v, ioprio %v)", n, f.nice, f.ioprio)
	}
	if f.nice[21] != fastStartHubNice || f.ioprio[21] != fastStartHubIO {
		t.Fatalf("a thread already behind the game was moved: nice %d, ioprio %d", f.nice[21], f.ioprio[21])
	}
	if f.nice[23] != 0 || f.ioprio[23] != 0 {
		t.Errorf("SDL's sound thread was moved: nice %d, ioprio %d", f.nice[23], f.ioprio[23])
	}

	fastStartStepForward()

	if f.nice[21] != fastStartHubNice || f.ioprio[21] != fastStartHubIO {
		t.Errorf("after the game the already-behind thread is nice %d, ioprio %d; want its own %d / %d",
			f.nice[21], f.ioprio[21], fastStartHubNice, fastStartHubIO)
	}
	if f.nice[22] != 0 || f.ioprio[22] != 0 {
		t.Errorf("the moved thread is nice %d, ioprio %d after the game, want 0 / 0", f.nice[22], f.ioprio[22])
	}
	notes := strings.Join(f.notes, " | ")
	if !strings.Contains(notes, "thread 21 left at priority") || !strings.Contains(notes, "before the game") {
		t.Errorf("the skipped thread was not reported: %q", notes)
	}
	if strings.Contains(notes, "thread 22") {
		t.Errorf("a thread that was put back is reported as left alone: %q", notes)
	}
}

// A thread that started during the game inherited the window's values; the
// teardown takes them back to normal.
func TestFastStartResetsAThreadThatStartedDuringTheGame(t *testing.T) {
	f := withFakeTaskDir(t)
	f.thread(31, 0, 0, "")
	if n := fastStartStepBack(); n != 1 {
		t.Fatalf("step back moved %d threads, want thread 31", n)
	}
	f.thread(32, fastStartHubNice, fastStartHubIO, "") // started while the game loaded

	fastStartStepForward()

	if f.nice[32] != 0 || f.ioprio[32] != 0 {
		t.Errorf("a thread started during the game is nice %d, ioprio %d; want 0 / 0", f.nice[32], f.ioprio[32])
	}
	if f.nice[31] != 0 {
		t.Errorf("the moved thread is nice %d after the game, want its own 0", f.nice[31])
	}
}

// A priority someone changed during the game is theirs: the teardown puts back
// what the thread had where it still holds the window's value, and leaves the
// rest.
func TestFastStartKeepsAPriorityAPersonChanged(t *testing.T) {
	f := withFakeTaskDir(t)
	f.thread(41, 0, 0, "")
	if n := fastStartStepBack(); n != 1 {
		t.Fatalf("step back moved %d threads, want thread 41", n)
	}
	// Someone set it to nice 4 while the game loaded.
	if err := f.writeStat(41, 4); err != nil {
		t.Fatal(err)
	}

	fastStartStepForward()

	if f.nice[41] != 4 {
		t.Errorf("a priority set to 4 during the game is %d after it, want it left", f.nice[41])
	}
	if f.ioprio[41] != 0 {
		t.Errorf("the I/O priority is %d after the game, want the thread's own 0", f.ioprio[41])
	}
}

// The window's step and the boost's share one teardown but not one record: a
// teardown with nothing of its own puts nothing back, and the other's threads
// stay where they were until their own teardown runs.
func TestFastStartAndTheBoostKeepTheirOwnSteps(t *testing.T) {
	f := withFakeTaskDir(t)
	f.thread(51, 0, 0, "")
	if n := fastStartStepBack(); n != 1 {
		t.Fatalf("faststart moved %d threads, want 1", n)
	}
	if back := xboxBoostStepForward(); back != 0 {
		t.Errorf("the boost's teardown put back %d values with no boost step open, want none", back)
	}
	if f.nice[51] != fastStartHubNice {
		t.Errorf("the boost's teardown moved the window's thread to nice %d before the window closed", f.nice[51])
	}
	fastStartStepForward()
	if f.nice[51] != 0 {
		t.Errorf("thread 51 is at nice %d after the window, want its own 0", f.nice[51])
	}
}
