//go:build !linux && !windows

package main

// midi_other.go — no MIDI backend on the remaining platforms. The Synth still
// runs; midiStart just finds no controllers.

func midiPlatformRun() {}
