package main

// xboxboost_hub.go — the heavy-game boost's half of JukaHub stepping aside:
// nice 10 and the idle I/O class for the game's whole run. The walk and the
// teardown are hubthreads.go's, shared with Faster game starts (faststart.go),
// so the two cannot drift again; this file holds what is the boost's own — the
// values it gives, which threads it moves — and the seams the shared code and
// the tests use for the kernel.
//
// The kernel's implementations are xboxboost_hub_linux.go's init; off the
// handheld, and in a test, they are whatever is behind them.

import "os"

const (
	// xboxBoostHubNice is JukaHub's threads' priority while a boosted game
	// plays; xboxBoostIOIdle the idle I/O class (IOPRIO_CLASS_IDLE << 13).
	xboxBoostHubNice = 10
	xboxBoostIOIdle  = 3 << 13
)

// xboxBoostHub is the boost's step: the threads it moved and the ones it saw.
var xboxBoostHub = &hubThreadStep{}

// The seams the shared step reads: where JukaHub's threads are listed, and
// the calls that give one a nice value or an I/O priority.
var (
	// xboxBoostTaskRoot is where JukaHub's threads are listed (one directory
	// per thread id), and where each thread's stat file is read.
	xboxBoostTaskRoot = func() string { return "/proc/self/task" }
	// xboxBoostThreadNiceSet gives one thread a nice value.
	xboxBoostThreadNiceSet = func(tid, nice int) error { return os.ErrInvalid }
	// xboxBoostThreadIOPrioGet reads one thread's I/O priority; ok is false
	// when the kernel will not say.
	xboxBoostThreadIOPrioGet = func(tid int) (int, bool) { return 0, false }
	// xboxBoostThreadIOPrioSet sets one thread's I/O priority.
	xboxBoostThreadIOPrioSet = func(tid, prio int) error { return os.ErrInvalid }
	// xboxBoostThreadIOPrioBack maps a remembered I/O priority to the one a
	// thread goes back to when it had done no I/O at all (faststartIOBack):
	// the kernel refuses to write "none, level 4" back.
	xboxBoostThreadIOPrioBack = func(prio int) int { return prio }
)

// xboxBoostThreadNice is hubThreadNice, the boost's name for it in older call
// sites and tests.
func xboxBoostThreadNice(root string, tid int) (int, bool) { return hubThreadNice(root, tid) }

// xboxBoostStepBack moves JukaHub's threads behind the game and reports how
// many it moved, or why it moved none.
func xboxBoostStepBack() (int, string) {
	return hubThreadsStepBack(xboxBoostHub, hubThreadRules{
		Nice: xboxBoostHubNice,
		IO:   xboxBoostIOIdle,
		Move: func(tid, nice, ioprio int, hasNice, hasIO bool) (bool, bool) {
			// Behind the game: a lower nice, or an I/O class that is not
			// already idle.
			return hasNice && nice < xboxBoostHubNice, hasIO && ioprio>>13 != 3
		},
	})
}

// xboxBoostStepForward puts JukaHub's threads back and reports how many values
// it returned to what they were.
func xboxBoostStepForward() int {
	return hubThreadsForward(xboxBoostHub, hubThreadForward{
		Nice:   xboxBoostHubNice,
		IO:     xboxBoostIOIdle,
		Scope:  "xbox",
		IOBack: xboxBoostThreadIOPrioBack,
	})
}
