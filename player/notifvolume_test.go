package main

// notifvolume_test.go covers the notification volume (its own setting, so a
// message is heard without the interface clicks getting louder) and the sound
// an incoming chat makes while the panel is idle.

import "testing"

// withNotifVolumeDefaults puts the sound levels back after a test that changes
// them: they are process-wide, like every other UI sound setting.
func withNotifVolumeDefaults(t *testing.T) {
	t.Helper()
	prevNotifSet, prevNotif := notifLevelSet.Load(), notifLevel.Load()
	prevSfxSet, prevSfx := bootSfxLevelSet.Load(), bootSfxLevel.Load()
	prevMuted := bootSfxMuted.Load()
	t.Cleanup(func() {
		notifLevelSet.Store(prevNotifSet)
		notifLevel.Store(prevNotif)
		bootSfxLevelSet.Store(prevSfxSet)
		bootSfxLevel.Store(prevSfx)
		bootSfxMuted.Store(prevMuted)
	})
	bootSfxApply(true, 100)
	notifLevelSet.Store(false)
}

func TestNotifVolumeFollowsInterfaceLevelUntilSet(t *testing.T) {
	withNotifVolumeDefaults(t)
	if got := notifVolumePercent(); got != 100 {
		t.Fatalf("default = %d", got)
	}
	// Nothing stored: the interface level, which is what notifications used
	// before the setting existed.
	bootSfxApply(true, 40)
	notifVolumeBind(&Config{})
	if got := notifVolumePercent(); got != 40 {
		t.Fatalf("unset volume = %d, want the interface level 40", got)
	}
	// Stored: its own level, and the interface level no longer moves it.
	cfg := &Config{}
	notifVolumeSetPrefs(cfg, 70)
	bootSfxApply(true, 10)
	notifVolumeBind(cfg)
	if got := notifVolumePercent(); got != 70 {
		t.Fatalf("stored volume = %d", got)
	}
	if v, ok := customString(cfg.Variables.Custom, notifVolumeKey); !ok || v != "70" {
		t.Fatalf("stored value = %q, %v", v, ok)
	}
}

func TestNotifVolumeBindParsesAndClamps(t *testing.T) {
	withNotifVolumeDefaults(t)
	cases := []struct {
		value interface{}
		want  int
	}{
		{70.0, 70},
		{"55%", 55},
		{"0.5", 50},
		{150.0, 100},
		{-5.0, 0},
		{"loud", 100}, // unreadable keeps the default (the interface level)
	}
	for _, tc := range cases {
		cfg := &Config{Variables: Variables{Custom: map[string]interface{}{notifVolumeKey: tc.value}}}
		notifVolumeBind(cfg)
		if got := notifVolumePercent(); got != tc.want {
			t.Fatalf("%v = %d, want %d", tc.value, got, tc.want)
		}
	}
	// The setter clamps too, and applies at once.
	cfg := &Config{}
	notifVolumeSetPrefs(cfg, 150)
	if got := notifVolumePercent(); got != 100 {
		t.Fatalf("150 = %d", got)
	}
	notifVolumeSetPrefs(cfg, -20)
	if got := notifVolumePercent(); got != 0 {
		t.Fatalf("-20 = %d", got)
	}
}

// An idle chat message plays the notification sound; with by event chosen there
// is no sound of the user's, so it gets the soft chime rather than a silence.
func TestNotifChatScore(t *testing.T) {
	score, ok := notifChatScore(&Config{})
	if !ok || score.Name != "Chime" {
		t.Fatalf("by event = %+v, %v", score, ok)
	}
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{notifSoundKey: "confirm"}}}
	if score, ok := notifChatScore(cfg); !ok || score.Name != "Confirm" {
		t.Fatalf("chosen sound = %+v, %v", score, ok)
	}
	// An unknown preset is not played, but a message still sounds.
	cfg.Variables.Custom[notifSoundKey] = "no-such-sound"
	if score, ok := notifChatScore(cfg); !ok || score.Name != "Chime" {
		t.Fatalf("unknown sound = %+v, %v", score, ok)
	}
	// A track is played from its file, not from a score.
	cfg.Variables.Custom[notifSoundKey] = alarmMusicPrefix + "Music/theme.mp3"
	if _, ok := notifChatScore(cfg); ok {
		t.Fatal("a track resolved to a score")
	}
}

func TestBootSfxScaleAtLevels(t *testing.T) {
	pcm := []byte{100, 0, 100, 0}
	if got := bootSfxScale(pcm, 100); len(got) != 4 || got[0] != 100 {
		t.Fatalf("full volume changed the samples: %v", got)
	}
	// Half the slider squares to a quarter of full scale.
	if got := bootSfxScale(pcm, 50); len(got) != 4 || got[0] != 25 || got[2] != 25 {
		t.Fatalf("half volume = %v", got)
	}
	if got := bootSfxScale(pcm, 0); got != nil {
		t.Fatalf("zero volume = %v, want nothing to play", got)
	}
}
