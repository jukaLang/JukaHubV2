package main

// audiohotplug.go — following the system's default output on Windows.
//
// SDL opens the default WASAPI endpoint when an output opens, and keeps it:
// moving the system's default output does not move a device that is already
// open. So when Bluetooth headphones connected, Windows sent every other app's
// sound to them while JukaHub's video, music and interface sounds stayed on the
// speakers. The handheld (audioroute.go) routes a BlueALSA headset itself; on
// Windows the default output is the system's to choose, so JukaHub now listens
// for SDL's playback-device changes, waits for the new endpoints to settle and
// reopens every open output on the new default.
//
// The virtual device ids audioroute.go hands out never change: callers keep
// queueing to the same id, and the output behind it is the fresh device. A
// device that will not open is left on its old endpoint and tried again at the
// next change. The event handler runs on the main loop and only starts a short
// settle timer; the reopen runs on its own goroutine, serialised against a
// game's handoff by outRouteMu. Other systems are untouched: PulseAudio and
// PipeWire move their clients' streams themselves.

import (
	"runtime"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// audioHotplugSettle lets a headset's several endpoints (A2DP, hands-free, the
// LE audio pair) finish arriving before the outputs are moved: the first event
// of a connect would otherwise reopen them on an endpoint that is about to be
// replaced.
const audioHotplugSettle = 700 * time.Millisecond

// audioHotplugPollEvery is how often the main loop checks Windows' default
// playback output. SDL does not post an event when the default changes to an
// endpoint that is already present (a paired Bluetooth headset that connects
// again, say), so the outputs would stay on the speaker without this check.
const audioHotplugPollEvery = time.Second

// audioHotplugRetryEvery and audioHotplugFollowTries retry the move after the
// settle wait. A freshly connected Bluetooth endpoint can refuse its first
// opens for a few seconds; an output that stays on the old speaker would keep
// the sound there until the next device change. The retries cover the same
// window SDL's WASAPI endpoint lookup waits on Windows (about eight seconds).
const (
	audioHotplugRetryEvery  = 900 * time.Millisecond
	audioHotplugFollowTries = 8
)

// audioHotplugWatch is the last default output name seen on Windows.
var audioHotplugWatch struct {
	at   time.Time
	name string
	have bool
}

// audioHotplugDefaultChanged reports whether the Windows default output moved
// from prev to current. An empty name is a failed read, not a device.
func audioHotplugDefaultChanged(prev, current string) bool {
	return prev != "" && current != "" && prev != current
}

// audioHotplugTick is the main loop's once-a-second check of Windows' default
// output. It catches a default change that brought no SDL device event and
// starts the same settle-and-reopen move as an event.
func audioHotplugTick() {
	if runtime.GOOS != "windows" {
		return
	}
	now := time.Now()
	w := &audioHotplugWatch
	if !w.at.IsZero() && now.Sub(w.at) < audioHotplugPollEvery {
		return
	}
	w.at = now
	name := sdlDefaultAudioName()
	if name == "" {
		return
	}
	if !w.have {
		w.name, w.have = name, true
		return
	}
	if audioHotplugDefaultChanged(w.name, name) {
		logInfo("audio", "default playback output changed: %q -> %q", w.name, name)
		w.name = name
		audioHotplugFollowSoon()
	}
}

// audioHotplugRelevant reports whether an SDL event is a playback device that
// came or went on a system whose default output JukaHub must follow.
func audioHotplugRelevant(goos string, ev *sdl.AudioDeviceEvent) bool {
	if goos != "windows" || ev == nil || ev.IsCapture != 0 {
		return false
	}
	return ev.Type == sdl.AUDIODEVICEADDED || ev.Type == sdl.AUDIODEVICEREMOVED
}

// audioHotplugEvent is the main loop's event case for SDL's audio hotplug.
func audioHotplugEvent(ev *sdl.AudioDeviceEvent) {
	if !audioHotplugRelevant(runtime.GOOS, ev) {
		return
	}
	audioHotplugFollowSoon()
}

// audioHotplugFollow is the settle timer's generation: a later event replaces
// the pending move, so one connect produces one reopen.
var audioHotplugFollow struct {
	mu  sync.Mutex
	gen uint64
}

func audioHotplugFollowSoon() {
	if shotModeOn() {
		return
	}
	audioHotplugFollow.mu.Lock()
	audioHotplugFollow.gen++
	gen := audioHotplugFollow.gen
	audioHotplugFollow.mu.Unlock()
	go func() {
		time.Sleep(audioHotplugSettle)
		for attempt := 0; attempt < audioHotplugFollowTries; attempt++ {
			if attempt > 0 {
				time.Sleep(audioHotplugRetryEvery)
			}
			audioHotplugFollow.mu.Lock()
			latest := audioHotplugFollow.gen
			audioHotplugFollow.mu.Unlock()
			if latest != gen {
				return
			}
			if audioFollowSystemDefaultOnce(attempt == audioHotplugFollowTries-1) {
				return
			}
		}
	}()
}

// audioFollowSystemDefault reopens every open output on the system's default
// playback device.
func audioFollowSystemDefault() {
	audioFollowSystemDefaultOnce(true)
}

// audioFollowSystemDefaultOnce reopens every open output on the system's
// default playback device and reports whether every output moved (or there
// was nothing to move). A new device opens before its old one closes, so a
// caller queueing during the move still has a device to write to; the few
// frames the old device had left are lost, which is shorter than the gap of
// closing first. The caller holds outRouteMu: a game's handoff and this must
// not cross.
func audioFollowSystemDefaultOnce(logFailure bool) bool {
	defer func() {
		if r := recover(); r != nil {
			logWarn("audio", "system output change failed: %v", r)
		}
	}()
	outRouteMu.Lock()
	defer outRouteMu.Unlock()

	type move struct {
		id   sdl.AudioDeviceID
		d    *outDev
		old  sdl.AudioDeviceID
		spec sdl.AudioSpec
	}
	outAudio.mu.Lock()
	if outAudio.suspended || outAudio.exclusive || outAudio.mixDev != 0 {
		outAudio.mu.Unlock()
		return false
	}
	moves := make([]move, 0, len(outAudio.devs))
	for id, d := range outAudio.devs {
		if d.real == 0 {
			continue
		}
		moves = append(moves, move{
			id:  id,
			d:   d,
			old: d.real,
			spec: sdl.AudioSpec{
				Freq:     d.freq,
				Format:   d.format,
				Channels: uint8(d.channels),
				Samples:  d.samples,
			},
		})
	}
	outAudio.mu.Unlock()
	if len(moves) == 0 {
		return true
	}

	moved := 0
	var firstErr error
	for _, m := range moves {
		var got sdl.AudioSpec
		// A headset may not take the speaker's rate; SDL resamples to one it
		// does. The channels stay as the caller made them, because the queue
		// framing is in them.
		id, err := outOpenReal(&m.spec, &got, sdl.AUDIO_ALLOW_FREQUENCY_CHANGE, "")
		if err != nil || id == 0 {
			// The follow loop tries again while the new endpoint settles.
			if err != nil && firstErr == nil {
				firstErr = err
			}
			continue
		}
		outAudio.mu.Lock()
		still := outAudio.devs[m.id] == m.d && m.d.real == m.old
		if still {
			m.d.real = id
			if got.Freq > 0 {
				m.d.freq = got.Freq
			}
			m.d.dead = false
			// The current pause state, not the one read before the open: a
			// pause or resume may have happened meanwhile, and it paused the
			// old device.
			sdl.PauseAudioDevice(id, m.d.paused)
		}
		outAudio.mu.Unlock()
		if !still {
			sdl.CloseAudioDevice(id)
			continue
		}
		sdl.CloseAudioDevice(m.old)
		moved++
	}
	if firstErr != nil && logFailure {
		logWarn("audio", "system output change: the new default would not open: %v", firstErr)
	}
	if moved > 0 {
		logInfo("audio", "system output changed; moved %d JukaHub outputs to the new default", moved)
	}
	return moved == len(moves)
}
