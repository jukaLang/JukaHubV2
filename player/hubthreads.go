package main

// hubthreads.go — one implementation of "JukaHub steps aside for a game",
// shared by the two paths that do it: the heavy-game boost (xboxboost.go, nice
// 10 and the idle I/O class for the game's whole run) and Faster game starts
// (faststart.go, nice 10 and the lowest best-effort I/O level for the first ten
// seconds). Both move only threads ahead of them, both remember what each
// thread had, and both put back only the threads they moved — so a worker that
// put itself behind on purpose is never raised.
//
// It is here, with no build tag, because both callers had their own copy and
// the copies had drifted: Faster game starts reset every thread it found at its
// stepped-back values, including a thread that had chosen them before the game
// started (the library index's CRC pass), so a deliberately quiet worker came
// forward with everything else. One implementation, one fix, and the tests run
// on a fake thread directory rather than on /proc.
//
// The kernel is behind the seams in xboxboost_hub.go (xboxBoostTaskRoot and the
// setpriority / ioprio calls), so a test injects a fake thread tree and sees
// exactly what each step wrote.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// hubThreadMove is one thread a step moved, with what it had.
type hubThreadMove struct {
	tid     int
	nice    int
	ioprio  int
	niced   bool
	ioMoved bool
}

// hubThreadStep is one step's record: every thread that existed when it began
// (seen), and the ones it moved. A thread that was not moved but was there
// before the game keeps its own values: only a thread that started during the
// game inherited the step's.
type hubThreadStep struct {
	mu      sync.Mutex
	seen    map[int]bool
	threads []hubThreadMove
}

// hubThreadRules describe one step: the values it gives, which threads it
// moves, and which it never touches by name (SDL's sound threads, which play
// music under the game).
type hubThreadRules struct {
	// Nice is the priority the step gives; IO the I/O priority.
	Nice int
	IO   int
	// Move reports, for one thread and what it has now, whether its nice and
	// its I/O priority are to be moved.
	Move func(tid, nice, ioprio int, hasNice, hasIO bool) (doNice, doIO bool)
	// Leave reports a thread the step skips (marked seen, never moved).
	Leave func(root string, tid int) bool
}

// hubThreadForward is one step's teardown: the values it gave, and how a
// remembered I/O priority maps back.
type hubThreadForward struct {
	Nice   int
	IO     int
	Scope  string // the log's scope ("xbox", "library")
	IOBack func(prio int) int
}

// hubThreadSkipNote is the honest line for a thread the teardown leaves alone
// because it was already at the step's values before the game. A variable so a
// test can read what was said.
var hubThreadSkipNote = func(scope, format string, args ...any) {
	logInfo(scope, format, args...)
}

// hubThreadNiceAt reads a thread's nice from a /proc stat file (field 19, after
// the parenthesised command name); ok is false when it cannot be read.
func hubThreadNiceAt(statPath string) (int, bool) {
	raw, err := os.ReadFile(statPath)
	if err != nil {
		return 0, false
	}
	s := string(raw)
	// The command name is in parentheses and may hold spaces: fields count
	// from after its closing one (field 3 is the first there).
	i := strings.LastIndexByte(s, ')')
	if i < 0 {
		return 0, false
	}
	fields := strings.Fields(s[i+1:])
	if len(fields) < 17 {
		return 0, false
	}
	n, err := strconv.Atoi(fields[16])
	return n, err == nil
}

// hubThreadNice reads a thread's nice from the task directory's stat file; ok
// is false when it cannot be read.
func hubThreadNice(root string, tid int) (int, bool) {
	return hubThreadNiceAt(filepath.Join(root, strconv.Itoa(tid), "stat"))
}

// hubThreadsStepBack moves JukaHub's threads aside and reports how many it
// moved. When it moves none it says why: the thread directory is not there or
// not readable (and where it looked), the threads were stepped back already,
// or every one of them is already where the step wants it.
func hubThreadsStepBack(st *hubThreadStep, r hubThreadRules) (int, string) {
	root := xboxBoostTaskRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		return 0, "JukaHub's threads are not readable (" + root + ": " + err.Error() + ")"
	}
	st.mu.Lock()
	defer st.mu.Unlock()
	if len(st.threads) > 0 {
		return 0, "JukaHub's threads were stepped back already"
	}
	st.seen = make(map[int]bool, len(entries))
	for _, e := range entries {
		tid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		st.seen[tid] = true
		if r.Leave != nil && r.Leave(root, tid) {
			continue
		}
		nice, hasNice := hubThreadNice(root, tid)
		prio, hasIO := xboxBoostThreadIOPrioGet(tid)
		doNice, doIO := r.Move(tid, nice, prio, hasNice, hasIO)
		m := hubThreadMove{tid: tid}
		if doNice && hasNice && xboxBoostThreadNiceSet(tid, r.Nice) == nil {
			m.nice, m.niced = nice, true
		}
		if doIO && hasIO && xboxBoostThreadIOPrioSet(tid, r.IO) == nil {
			m.ioprio, m.ioMoved = prio, true
		}
		if m.niced || m.ioMoved {
			st.threads = append(st.threads, m)
		}
	}
	if n := len(st.threads); n > 0 {
		return n, ""
	}
	return 0, "no JukaHub thread to step back (every thread in " + root + " is already at priority " +
		strconv.Itoa(r.Nice) + " or behind it)"
}

// hubThreadsForward puts JukaHub's threads back: the ones the step moved to
// their own values where they still hold the step's, and threads that started
// during the game (which inherited them) to normal. A thread that was already
// at the step's values before the game is left alone and said so. It returns
// how many values it put back.
func hubThreadsForward(st *hubThreadStep, f hubThreadForward) int {
	st.mu.Lock()
	moved, seen := st.threads, st.seen
	st.threads, st.seen = nil, nil
	st.mu.Unlock()
	if len(moved) == 0 {
		return 0
	}
	known := make(map[int]hubThreadMove, len(moved))
	for _, m := range moved {
		known[m.tid] = m
	}
	root := xboxBoostTaskRoot()
	entries, err := os.ReadDir(root)
	if err != nil {
		logWarn(f.Scope, "JukaHub's threads could not be put back (%s: %v)", root, err)
		return 0
	}
	back := 0
	for _, e := range entries {
		tid, err := strconv.Atoi(e.Name())
		if err != nil {
			continue
		}
		m, was := known[tid]
		// Only a thread that did not exist at the start inherited the step's
		// values; one that was already at them chose them.
		fresh := !was && !seen[tid]
		if nice, ok := hubThreadNice(root, tid); ok && nice == f.Nice {
			switch {
			case was && m.niced:
				if xboxBoostThreadNiceSet(tid, m.nice) == nil {
					back++
				}
			case fresh:
				if xboxBoostThreadNiceSet(tid, 0) == nil {
					back++
				}
			case !was:
				hubThreadSkipNote(f.Scope,
					"JukaHub's thread %d left at priority %d: it was there before the game", tid, nice)
			}
		}
		if prio, ok := xboxBoostThreadIOPrioGet(tid); ok && prio == f.IO {
			switch {
			case was && m.ioMoved:
				if xboxBoostThreadIOPrioSet(tid, f.IOBack(m.ioprio)) == nil {
					back++
				}
			case fresh:
				if xboxBoostThreadIOPrioSet(tid, 0) == nil {
					back++
				}
			case !was:
				hubThreadSkipNote(f.Scope,
					"JukaHub's thread %d left in I/O class %d: it was there before the game", tid, prio>>13)
			}
		}
	}
	return back
}
