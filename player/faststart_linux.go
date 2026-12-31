//go:build linux

package main

// faststart_linux.go — the Linux half of Faster game starts (faststart.go):
// the card's read-ahead, and the names of SDL's sound threads, which the
// window leaves alone. The step's bookkeeping is faststart_hub.go's (no build
// tag, shared with the heavy-game boost through hubthreads.go); what is here
// needs the kernel or /proc.

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// init points faststart_hub.go's seam at /proc: a thread's comm names SDL's
// sound threads.
func init() { fastStartIsSoundThread = fastStartSoundThread }

// fastStartReadAheadPlan is the read-ahead raise for the disks paths are on,
// each disk once: the heavy-game boost's plan (1 MB where lower,
// xboxboost_linux.go).
func fastStartReadAheadPlan(paths ...string) []saverSysfsWrite {
	var plan []saverSysfsWrite
	for _, p := range paths {
		for _, w := range xboxBoostReadAheadPlan(p) {
			dup := false
			for _, have := range plan {
				if have.Path == w.Path {
					dup = true
					break
				}
			}
			if !dup {
				plan = append(plan, w)
			}
		}
	}
	return plan
}

// fastStartApply makes the planned writes and keeps the ones that took, with
// what the kernel reads back (what the restore compares with).
func fastStartApply(plan []saverSysfsWrite) []saverSysfsWrite {
	var done []saverSysfsWrite
	for _, w := range plan {
		if err := os.WriteFile(w.Path, []byte(w.Written+"\n"), 0o644); err != nil {
			logDebug("library", "faster game start: %s left as it is (%v)", w.Path, err)
			continue
		}
		if got := saverReadTrimmed(w.Path); got != "" {
			w.Written = got
		}
		done = append(done, w)
	}
	return done
}

// fastStartSoundThread reports one of SDL's sound threads ("SDLAudioP2") in the
// thread list root: music JukaHub keeps playing under a game keeps its place on
// the CPU.
func fastStartSoundThread(root string, tid int) bool {
	raw, err := os.ReadFile(filepath.Join(root, strconv.Itoa(tid), "comm"))
	return err == nil && strings.HasPrefix(string(raw), "SDLAudio")
}
