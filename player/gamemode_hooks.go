package main

// gamemode_hooks.go — registers Game Mode's launch hook before the other
// started/exited hooks (file name order puts it ahead of screenrec.go and the
// rest), so the game profile is in force when later hooks run.

import (
	"os/exec"
	"time"
)

func init() {
	gameLaunchRegisterStarted(func(game libraryGame, _ string, _ *exec.Cmd) { sessionGameStarted(game) })
	gameLaunchRegisterExited(func(game libraryGame, _ string, _ time.Duration, _ error) { sessionGameExited(game) })
	Cleanup = append(Cleanup, sessionShutdown)
}
