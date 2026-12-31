package main

// ps2_wait.go — a PS2 game pressed while ARMSX2 is being set up is kept, and
// starts when the setup ends, instead of having to be pressed again. Only the
// latest press is kept.

import "time"

type ps2Waiting struct {
	game    libraryGame
	launch  func(launcher string)
	pressed time.Time
}

// ps2Waiter is only touched on the main thread.
var ps2Waiter *ps2Waiting

func ps2WaitKeep(game libraryGame, launch func(launcher string)) {
	ps2Waiter = &ps2Waiting{game: game, launch: launch, pressed: time.Now()}
}

func ps2WaitDrop() { ps2Waiter = nil }

// ps2WaitRun starts the waiting game in core. It reports whether there was one
// that was still wanted: after ps2PlayAfterWithin the player has moved on.
func ps2WaitRun(core string) bool {
	w := ps2Waiter
	ps2Waiter = nil
	if w == nil || core == "" || time.Since(w.pressed) > ps2PlayAfterWithin {
		return false
	}
	ps2Start(w.game, w.launch, core)
	return true
}
