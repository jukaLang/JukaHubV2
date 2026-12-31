package main

// jukalinux_sound.go — JukaLinux's own startup sound.
//
// The sounds/ folder under data/jukalinux is reserved for the user's own boot
// sound (untitled*.wav/.ogg). This file connects that folder to playback:
// when a sound file is there, JukaLinux plays it as its startup sound instead
// of leaving the JukaHub chime as the only answer. The decode reuses the same
// ffmpeg path the notification tracks use, so no new dependency is added.

import (
	"context"
	"path/filepath"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// jlxPlayCustomBootSound decodes and plays the first sound file in the JukaLinux
// sounds folder, if there is one. It runs on its own goroutine: the decode
// (ffmpeg) must not hold up the desktop opening.
// jlxStartupSoundValue is the text the Settings row shows for the startup sound.
func jlxStartupSoundValue() string {
	if path := jlxCustomBootSoundPath(jlxDefaultPaths()); path != "" {
		return filepath.Base(path)
	}
	return "JukaHub chime"
}

func jlxPlayCustomBootSound() {
	path := jlxCustomBootSoundPath(jlxDefaultPaths())
	if path == "" {
		return
	}
	bootSfxPrepare()
	if !audioAvailable {
		return
	}
	rate := bootSfxBank.rate
	if rate <= 0 {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pcm := musicSoundDecode(ctx, path, rate)
	if len(pcm) == 0 {
		logWarn("jukalinux", "custom boot sound %s could not be decoded", filepath.Base(path))
		return
	}
	bootSfxPlayPcmAt(pcm, bootSfxVolume())
	_ = sdl.GetError()
}
