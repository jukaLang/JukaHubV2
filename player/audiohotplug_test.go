package main

import (
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// Only a playback device that came or went on Windows moves JukaHub's open
// outputs: a capture device, another system and anything else leave them be.
func TestAudioHotplugOnlyFollowsAWindowsPlaybackChange(t *testing.T) {
	cases := []struct {
		name string
		goos string
		ev   *sdl.AudioDeviceEvent
		want bool
	}{
		{"added on Windows", "windows", &sdl.AudioDeviceEvent{Type: sdl.AUDIODEVICEADDED}, true},
		{"removed on Windows", "windows", &sdl.AudioDeviceEvent{Type: sdl.AUDIODEVICEREMOVED}, true},
		{"capture device", "windows", &sdl.AudioDeviceEvent{Type: sdl.AUDIODEVICEADDED, IsCapture: 1}, false},
		{"linux", "linux", &sdl.AudioDeviceEvent{Type: sdl.AUDIODEVICEADDED}, false},
		{"other event", "windows", &sdl.AudioDeviceEvent{Type: sdl.KEYDOWN}, false},
		{"no event", "windows", nil, false},
	}
	for _, tc := range cases {
		if got := audioHotplugRelevant(tc.goos, tc.ev); got != tc.want {
			t.Errorf("%s: relevant = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// A default-output move is a new endpoint; a failed read (empty name) is not.
func TestAudioHotplugDefaultChange(t *testing.T) {
	cases := []struct {
		name        string
		prev, cur   string
		wantChanged bool
	}{
		{"speaker to headphones", "Speakers", "Headphones", true},
		{"same output", "Speakers", "Speakers", false},
		{"failed read", "Speakers", "", false},
		{"no previous read", "", "Headphones", false},
	}
	for _, tc := range cases {
		if got := audioHotplugDefaultChanged(tc.prev, tc.cur); got != tc.wantChanged {
			t.Errorf("%s: changed = %v, want %v", tc.name, got, tc.wantChanged)
		}
	}
}
