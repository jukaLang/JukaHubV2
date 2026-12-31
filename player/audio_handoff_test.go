package main

import (
	"path/filepath"
	"testing"

	"github.com/veandco/go-sdl2/sdl"
)

// A game must find both the speaker and the headset free before its first
// audio open. JukaHub's virtual outputs must remain usable while it is away.
func TestAudioHandoffDetachesOutputs(t *testing.T) {
	outAudio.mu.Lock()
	oldDevs, oldNext := outAudio.devs, outAudio.nextID
	oldMix, oldStop, oldPCM := outAudio.mixDev, outAudio.mixStop, outAudio.pcm
	oldSuspended := outAudio.suspended
	outAudio.mu.Unlock()
	defer func() {
		outAudio.mu.Lock()
		outAudio.devs, outAudio.nextID = oldDevs, oldNext
		outAudio.mixDev, outAudio.mixStop, outAudio.pcm = oldMix, oldStop, oldPCM
		outAudio.suspended = oldSuspended
		outAudio.mu.Unlock()
	}()
	stop := make(chan struct{})
	func() {
		outAudio.mu.Lock()
		defer outAudio.mu.Unlock()
		outAudio.devs = map[sdl.AudioDeviceID]*outDev{
			outVirtualBase + 1: {real: 11, draining: 12, fifo: []byte{1, 2}, head: 1},
			outVirtualBase + 2: {real: 13},
		}
		outAudio.mixDev, outAudio.mixStop, outAudio.pcm = 14, stop, "bluealsa:test"
		outAudio.suspended = false
		ids := outDetachForChildLocked()
		if len(ids) != 4 {
			t.Fatalf("closed devices = %v, want mixer plus three outputs", ids)
		}
		seen := make(map[sdl.AudioDeviceID]bool)
		for _, id := range ids {
			seen[id] = true
		}
		for _, id := range []sdl.AudioDeviceID{11, 12, 13, 14} {
			if !seen[id] {
				t.Errorf("device %d was kept open", id)
			}
		}
		for _, d := range outAudio.devs {
			if d.real != 0 || d.draining != 0 || len(d.fifo) != 0 {
				t.Fatalf("output still owns audio: %+v", d)
			}
		}
		if !outAudio.suspended || outAudio.mixDev != 0 || outAudio.pcm != "" {
			t.Fatal("audio route was not suspended")
		}
	}()
	select {
	case <-stop:
	default:
		t.Fatal("headset mixer was not stopped")
	}
	var got sdl.AudioSpec
	want := sdl.AudioSpec{Freq: 48000, Format: sdl.AUDIO_S16SYS, Channels: 1, Samples: 512}
	id, err := outOpen(&want, &got, 0)
	if err != nil || id == 0 || got.Freq != want.Freq {
		t.Fatalf("virtual device during handoff: id=%d spec=%+v error=%v", id, got, err)
	}
	if err := outQueue(id, []byte{1, 2}); err == nil || outQueued(id) != 0 {
		t.Fatalf("queued audio reached the game: error=%v queued=%d", err, outQueued(id))
	}
	if outSetRoute("bluealsa:other", 1) {
		t.Fatal("headset reopened while the game owns audio")
	}
	outClose(id)
}

func TestScreenChildAudioReturnsAfterFailedLaunch(t *testing.T) {
	oldNeeded := screenChildAudioNeeded
	screenChildAudioNeeded = func() bool { return true }
	defer func() { screenChildAudioNeeded = oldNeeded }()
	outAudio.mu.Lock()
	oldDevs, oldSuspended := outAudio.devs, outAudio.suspended
	oldMix, oldStop, oldPCM := outAudio.mixDev, outAudio.mixStop, outAudio.pcm
	outAudio.devs, outAudio.suspended = nil, false
	outAudio.mixDev, outAudio.mixStop, outAudio.pcm = 0, nil, ""
	outAudio.mu.Unlock()
	defer func() {
		outAudio.mu.Lock()
		outAudio.devs, outAudio.suspended = oldDevs, oldSuspended
		outAudio.mixDev, outAudio.mixStop, outAudio.pcm = oldMix, oldStop, oldPCM
		outAudio.mu.Unlock()
	}()
	screenChildAudio.mu.Lock()
	oldCount, oldOverlays := screenChildAudio.count, screenChildAudio.overlays
	screenChildAudio.count, screenChildAudio.overlays = 0, 0
	screenChildAudio.mu.Unlock()
	defer func() {
		screenChildAudio.mu.Lock()
		screenChildAudio.count, screenChildAudio.overlays = oldCount, oldOverlays
		screenChildAudio.mu.Unlock()
	}()

	cmd := hiddenCommand(filepath.Join(t.TempDir(), "missing-emulator"))
	if err := screenChildStart(cmd); err == nil {
		t.Fatal("missing emulator started")
	}
	screenChildAudio.mu.Lock()
	count := screenChildAudio.count
	screenChildAudio.mu.Unlock()
	outAudio.mu.Lock()
	suspended := outAudio.suspended
	outAudio.mu.Unlock()
	if count != 0 || suspended {
		t.Fatalf("failed launch kept audio: count=%d suspended=%v", count, suspended)
	}
}

func TestScreenChildAudioBorrowedByPausedOverlay(t *testing.T) {
	oldNeeded := screenChildAudioNeeded
	screenChildAudioNeeded = func() bool { return true }
	defer func() { screenChildAudioNeeded = oldNeeded }()
	outAudio.mu.Lock()
	oldDevs, oldSuspended := outAudio.devs, outAudio.suspended
	oldMix, oldStop, oldPCM := outAudio.mixDev, outAudio.mixStop, outAudio.pcm
	outAudio.devs, outAudio.suspended = nil, false
	outAudio.mixDev, outAudio.mixStop, outAudio.pcm = 0, nil, ""
	outAudio.mu.Unlock()
	defer func() {
		outAudio.mu.Lock()
		outAudio.devs, outAudio.suspended = oldDevs, oldSuspended
		outAudio.mixDev, outAudio.mixStop, outAudio.pcm = oldMix, oldStop, oldPCM
		outAudio.mu.Unlock()
	}()
	screenChildAudio.mu.Lock()
	oldCount, oldOverlays := screenChildAudio.count, screenChildAudio.overlays
	screenChildAudio.count, screenChildAudio.overlays = 1, 0
	screenChildAudio.mu.Unlock()
	defer func() {
		screenChildAudio.mu.Lock()
		screenChildAudio.count, screenChildAudio.overlays = oldCount, oldOverlays
		screenChildAudio.mu.Unlock()
	}()

	audioRouteReleaseForChild()
	if !screenChildAudioOverlayBegin() {
		t.Fatal("paused overlays could not borrow audio")
	}
	if !screenChildAudioOverlayBegin() {
		t.Fatal("paused overlays could not borrow audio")
	}
	outAudio.mu.Lock()
	suspended := outAudio.suspended
	outAudio.mu.Unlock()
	if suspended {
		t.Fatal("audio stayed suspended during the overlay")
	}
	screenChildAudioOverlayEnd()
	outAudio.mu.Lock()
	suspended = outAudio.suspended
	outAudio.mu.Unlock()
	if suspended {
		t.Fatal("one overlay returned audio while another still needed it")
	}
	screenChildAudioOverlayEnd()
	outAudio.mu.Lock()
	suspended = outAudio.suspended
	outAudio.mu.Unlock()
	if !suspended {
		t.Fatal("game did not get audio back after the overlay")
	}
	screenChildAudioDone()
	outAudio.mu.Lock()
	suspended = outAudio.suspended
	outAudio.mu.Unlock()
	if suspended {
		t.Fatal("audio was not restored after the game exited")
	}
}

// A game's shared mix keeps the connected voice call's speaker virtual output
// (and the music's) while every other output stays silent; the kept outputs
// keep their queued sound across the hand-off.
func TestGameMixKeepsVoiceAndMusicOutputs(t *testing.T) {
	outAudio.mu.Lock()
	oldDevs, oldNext := outAudio.devs, outAudio.nextID
	oldMix, oldStop, oldPCM := outAudio.mixDev, outAudio.mixStop, outAudio.pcm
	oldSuspended, oldGameMix, oldKeeps, oldGain := outAudio.suspended, outAudio.gameMix, outAudio.gameKeeps, outAudio.gameGain
	outAudio.mu.Unlock()
	defer func() {
		outAudio.mu.Lock()
		outAudio.devs, outAudio.nextID = oldDevs, oldNext
		outAudio.mixDev, outAudio.mixStop, outAudio.pcm = oldMix, oldStop, oldPCM
		outAudio.suspended, outAudio.gameMix, outAudio.gameKeeps, outAudio.gameGain = oldSuspended, oldGameMix, oldKeeps, oldGain
		outAudio.mu.Unlock()
	}()
	voice, music, other := sdl.AudioDeviceID(outVirtualBase+1), sdl.AudioDeviceID(outVirtualBase+2), sdl.AudioDeviceID(outVirtualBase+3)
	outAudio.mu.Lock()
	outAudio.devs = map[sdl.AudioDeviceID]*outDev{
		voice: {freq: 16000, channels: 1, format: sdl.AUDIO_S16SYS, fifo: []byte{1, 2, 3, 4}},
		music: {freq: 48000, channels: 2, format: sdl.AUDIO_S16SYS, fifo: []byte{5, 6, 7, 8}},
		other: {freq: 48000, channels: 2, format: sdl.AUDIO_S16SYS, fifo: []byte{9, 10, 11, 12}},
	}
	outAudio.suspended = true
	outAudio.mixDev = 1
	outAudio.mixStop = nil
	outAudio.pcm = ""
	outAudio.gameMix = "jhgameout"
	outAudio.gameKeeps = map[sdl.AudioDeviceID]bool{voice: true, music: true}
	outAudio.gameGain = 1
	if !outPlaysLocked(voice) || !outPlaysLocked(music) {
		outAudio.mu.Unlock()
		t.Fatal("a kept output does not play on the shared mix")
	}
	if outPlaysLocked(other) {
		outAudio.mu.Unlock()
		t.Fatal("an output outside the shared mix plays under the game")
	}
	outAudio.mu.Unlock()
	if err := outQueue(voice, []byte{1, 2}); err != nil {
		t.Fatalf("voice output refused sound on the shared mix: %v", err)
	}
	if outQueued(voice) == 0 {
		t.Fatal("voice output queued sound but reports nothing waiting")
	}
	// An overlay borrowing the sound must keep what the shared mix holds
	// (it clears suspended while it plays over the paused game).
	outAudio.mu.Lock()
	outAudio.suspended = false
	outDetachForChildLocked()
	outAudio.suspended = true
	for _, id := range []sdl.AudioDeviceID{voice, music} {
		if got := outAudio.devs[id]; len(got.fifo) == 0 {
			outAudio.mu.Unlock()
			t.Fatalf("kept output %d lost its sound", id)
		}
	}
	if got := outAudio.devs[other]; len(got.fifo) != 0 {
		outAudio.mu.Unlock()
		t.Fatal("an unkept output kept its sound")
	}
	dev, held := outGameMixEndLocked()
	if dev != 1 || !held || outAudio.gameMix != "" || len(outAudio.gameKeeps) != 0 {
		outAudio.mu.Unlock()
		t.Fatalf("game mix end: dev=%d held=%v mix=%q keeps=%v", dev, held, outAudio.gameMix, outAudio.gameKeeps)
	}
	for id, d := range outAudio.devs {
		if len(d.fifo) != 0 {
			outAudio.mu.Unlock()
			t.Fatalf("output %d still holds sound after the game mix ended", id)
		}
	}
	outAudio.mu.Unlock()
}

// An overlay closing over the shared mix (the game keeps playing on it and a
// Chat call's speaker is still on it) is not the game taking the sound card:
// the mix stays open and the call's speaker output stays on it.
func TestOverlayCloseKeepsSharedMixAndVoice(t *testing.T) {
	oldDev := chatVoiceSpeakerDev.Load()
	voice := sdl.AudioDeviceID(outVirtualBase + 8)
	chatVoiceSpeakerDev.Store(uint32(voice))
	defer chatVoiceSpeakerDev.Store(oldDev)
	outAudio.mu.Lock()
	oldSuspended, oldMixDev, oldGameMix := outAudio.suspended, outAudio.mixDev, outAudio.gameMix
	oldKeeps, oldGain := outAudio.gameKeeps, outAudio.gameGain
	outAudio.suspended, outAudio.mixDev, outAudio.gameMix, outAudio.gameGain = true, 1, "jhgameout", 1
	outAudio.gameKeeps = map[sdl.AudioDeviceID]bool{voice: true}
	outAudio.mu.Unlock()
	defer func() {
		outAudio.mu.Lock()
		outAudio.suspended, outAudio.mixDev, outAudio.gameMix = oldSuspended, oldMixDev, oldGameMix
		outAudio.gameKeeps, outAudio.gameGain = oldKeeps, oldGain
		outAudio.mu.Unlock()
	}()
	musicGame.mu.Lock()
	oldPlan, oldLive := musicGame.plan, musicGame.live
	musicGame.plan = nil
	musicGame.mu.Unlock()
	defer func() {
		musicGame.mu.Lock()
		musicGame.plan, musicGame.live = oldPlan, oldLive
		musicGame.mu.Unlock()
	}()

	musicGameAtRelease(false)
	if !audioRouteGameMixActive() {
		t.Fatal("the shared mix closed when the overlay ended")
	}
	outAudio.mu.Lock()
	kept := outAudio.gameKeeps[voice]
	suspended, mix := outAudio.suspended, outAudio.gameMix
	outAudio.mu.Unlock()
	if !kept || !suspended || mix != "jhgameout" {
		t.Fatalf("overlay close changed the shared mix: kept=%v suspended=%v mix=%q", kept, suspended, mix)
	}
}

// A call's speaker output is published while its playback is open so a game
// launch can keep it on the shared mix, and cleared when it closes.
func TestVoiceSpeakerDevicePublished(t *testing.T) {
	old := chatVoiceSpeakerDev.Load()
	defer chatVoiceSpeakerDev.Store(old)
	chatVoiceSpeakerDev.Store(0)
	if chatVoiceSpeakerDevice() != 0 {
		t.Fatal("no output published, but a device was returned")
	}
	chatVoiceSpeakerDev.Store(uint32(outVirtualBase + 7))
	if got := chatVoiceSpeakerDevice(); got != outVirtualBase+7 {
		t.Fatalf("published device = %d, want %d", got, outVirtualBase+7)
	}
}
