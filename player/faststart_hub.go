package main

// faststart_hub.go — Faster game starts' half of JukaHub stepping aside: nice
// 10 and the lowest best-effort I/O level (IOPRIO_CLASS_BE << 13 | 7) for the
// first fastStartWindow seconds, so the game's reads go first and JukaHub's
// still go — the idle class waits for a quiet card, which a game streaming its
// disc may never leave. SDL's sound threads stay as they are: music JukaHub
// keeps playing under the game keeps its place on the CPU.
//
// The walk and the teardown are hubthreads.go's, shared with the heavy-game
// boost. This file was the copy that had drifted: it reset every thread it
// found at the window's values when the window closed, so a worker that had put
// itself behind before the game started (the library index's CRC pass) came
// forward with the rest. With one teardown, that cannot happen here and in the
// boost at the same time.
//
// Untagged, so its tests run on a fake thread directory; the sound-thread check
// and the kernel calls are the Linux half's (faststart_linux.go).

const (
	// fastStartHubNice is JukaHub's threads' priority while a game loads, and
	// fastStartHubIO their I/O priority.
	fastStartHubNice = 10
	fastStartHubIO   = 2<<13 | 7
)

// fastStartHub is the window's step.
var fastStartHub = &hubThreadStep{}

// fastStartIsSoundThread reports one of SDL's sound threads ("SDLAudioP2");
// faststart_linux.go reads the thread's comm.
var fastStartIsSoundThread = func(root string, tid int) bool { return false }

// fastStartIOAhead reports an I/O priority ahead of fastStartHubIO: the
// "none" class (which follows the nice) or a best-effort level under 7. The
// real-time and idle classes are someone's choice and stay.
func fastStartIOAhead(prio int) bool {
	class := prio >> 13
	level := prio & 0x1fff
	return class == 0 || (class == 2 && level < 7)
}

// fastStartIOBack is the value that puts an I/O priority back. The "none"
// class takes no level (ioprio_set refuses one), though ioprio_get reports a
// thread that never did I/O as "none, level 4".
func fastStartIOBack(prio int) int {
	if prio>>13 == 0 {
		return 0
	}
	return prio
}

// fastStartStepBack moves JukaHub's threads behind the game and reports how
// many it moved; when it moves none it says why, in the debug log (a start
// with nothing to step is a quiet, normal start).
func fastStartStepBack() int {
	n, why := hubThreadsStepBack(fastStartHub, hubThreadRules{
		Nice: fastStartHubNice,
		IO:   fastStartHubIO,
		Move: func(tid, nice, ioprio int, hasNice, hasIO bool) (bool, bool) {
			return hasNice && nice < fastStartHubNice, hasIO && fastStartIOAhead(ioprio)
		},
		Leave: fastStartIsSoundThread,
	})
	if n == 0 && why != "" {
		logDebug("library", "faster game start: %s", why)
	}
	return n
}

// fastStartStepForward puts JukaHub's threads back when the window closes, and
// reports how many values it returned; a thread that was already behind the
// game before it started keeps its own.
func fastStartStepForward() int {
	back := hubThreadsForward(fastStartHub, hubThreadForward{
		Nice:   fastStartHubNice,
		IO:     fastStartHubIO,
		Scope:  "library",
		IOBack: fastStartIOBack,
	})
	if back > 0 {
		logDebug("library", "faster game start over: %d of JukaHub's priorities put back", back)
	}
	return back
}
