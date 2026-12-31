//go:build !windows

package main

// sdlDefaultAudioName is only read on Windows (audiohotplug.go).
func sdlDefaultAudioName() string { return "" }
