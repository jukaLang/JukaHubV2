//go:build !linux

package main

// launchscripts_other.go — launch scripts and the screenshot request file are
// a Linux handheld feature (launchscripts.go, launchscripts_linux.go): a
// desktop has no /bin/sh hooks folder to run and no /tmp/jukahub to watch.

import "time"

// launchScriptRunOne runs nothing here.
func launchScriptRunOne(path string, env []string) (int, time.Duration, []byte, error) {
	return 0, 0, nil, nil
}

// shotRequestChildEnv leaves the environment as it is here.
func shotRequestChildEnv(env []string) []string { return env }

// shotFlashNotify has no child to tell here: the flash is drawn by the
// runtime that has the screen, which only exists on the handheld.
func shotFlashNotify(string) {}

// shotRequestWatch has nothing to watch here.
func shotRequestWatch() {}
