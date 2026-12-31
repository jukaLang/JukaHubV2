package main

// audioroute.go — every JukaHub sound reaches a Bluetooth headset.
//
// Before this file, a connected headset stayed silent. Three things stood in
// the way, all on the handhelds (BlueALSA over BlueZ, no PulseAudio):
//
//   - Every output was opened once on ALSA's "default", which is the speaker
//     codec. Nothing ever pointed JukaHub at the headset, and alsa-lib reads
//     its configuration once per process, so even a firmware that rewrites an
//     .asoundrc on connect is not seen by an app already running.
//   - BlueALSA takes ONE client per PCM ("Device or resource busy" for the
//     second, documented in its TROUBLESHOOTING.md; dmix cannot sit on it).
//     JukaHub keeps up to five outputs open at once: UI sounds (also trophy
//     chime, alarm, Juka's voice), video/music, background music, the synth and
//     the boot chime. Pointing each at the headset would give the first one
//     sound and the rest errors.
//   - Holding the headset while a game runs would starve the game the same way.
//
// So every output now goes through the out* functions below instead of SDL's.
// They return a virtual device id. On the speaker route each virtual device is
// backed by its own SDL device, exactly as before (passthrough). On the headset
// route all of them feed one small mixer, which owns the single SDL device
// opened on "bluealsa:SRV=org.bluealsa,DEV=<addr>,PROFILE=a2dp" and
// resamples, up-mixes and sums them. Callers keep their own format and rate and see the queue sizes
// they always saw, so pacing loops do not change.
//
// The output monitor (audiooutput.go) picks the route. Before a game starts,
// JukaHub closes every real output so the game can open the speaker or headset
// itself; the child gets AUDIODEV pointing at a connected headset. When the
// game exits, the speaker outputs reopen and the monitor can take the headset
// back. Windows never leaves the speaker route: the system owns the default
// output there, and audiohotplug.go reopens the outputs on a new one (Bluetooth
// headphones included).
//
// audioroute_bluealsa.go gets BlueALSA and the headset's A2DP stream ready
// first (the stock TrimUI firmware starts neither), hands the headset to games
// through ALSA's "default", and keeps what the diagnostics block shows.

import (
	"errors"
	"fmt"
	"math"
	"os"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	// outVirtualBase starts the virtual ids, far above any id SDL hands out,
	// so an id that is not in the table is known to be a raw SDL device.
	outVirtualBase sdl.AudioDeviceID = 1 << 24
	// outMixTick is how often the mixer tops up the headset's queue, and
	// outMixLead how much it keeps queued there. BlueALSA adds its own buffer
	// on top, so a short lead keeps UI sounds from lagging further.
	outMixTick = 10 * time.Millisecond
	outMixLead = 120 * time.Millisecond
	// outFIFOMax caps one virtual device's backlog while mixed. Callers pace
	// themselves on the queue size long before this; the cap only matters when
	// the headset stopped consuming and the monitor has not switched yet.
	outFIFOMax = 4 * time.Second
	// outRetryAfter is how long a headset PCM that would not open is left
	// alone before the next attempt, and outQuickRetries how many attempts
	// are scheduled that soon before the monitor's own pace takes over.
	outRetryAfter   = 3 * time.Second
	outQuickRetries = 5
	// outLostHold is how long a headset whose stream died is left alone.
	outLostHold = 30 * time.Second
	// outStallAfter is how long the headset's queue may stay full while
	// sound waits before the stream is taken for dead. A headset that drops
	// its A2DP profile after a reconnect leaves SDL with a device that
	// accepts every byte and plays none, and nothing reports an error, so the
	// queue itself is the only sign (see outMixStepLocked).
	outStallAfter = 6 * time.Second
	// outStallHold is how long a headset that was not taking sound is left
	// alone; shorter than outLostHold because asking for its audio profile
	// again usually brings it back at once.
	outStallHold = 10 * time.Second
	// outBluealsaRestartAfter spaces attempts to start a missing bluealsa
	// (audioroute_bluealsa.go).
	outBluealsaRestartAfter = time.Minute
)

// outDev is one virtual output device.
type outDev struct {
	format   sdl.AudioFormat
	freq     int32
	channels int
	samples  uint16
	paused   bool
	// real is the device's own SDL device on the speaker route, 0 while mixed.
	real sdl.AudioDeviceID
	// draining is the speaker device still playing what it had queued when the
	// route moved to the headset; the mixer starts on this device's backlog
	// once it is empty, so nothing plays twice or out of order.
	draining sdl.AudioDeviceID
	// fifo[head:] is the backlog while mixed, in the caller's format; phase is
	// the resampler's fractional position in it, in input frames.
	fifo  []byte
	head  int
	phase float64
	// dead is set when the speaker device would not reopen after the headset
	// route ended; outQueue then drops instead of buffering.
	dead bool
}

var outAudio struct {
	mu      sync.Mutex
	devs    map[sdl.AudioDeviceID]*outDev
	nextID  sdl.AudioDeviceID
	pcm     string            // headset PCM while mixed, "" on the speaker route
	mixDev  sdl.AudioDeviceID // the one SDL device on the headset
	mixRate int32
	mixStop chan struct{}
	// suspended means a screen-taking child owns the sound hardware. Virtual
	// outputs remain valid, but none may keep or open a real SDL device.
	suspended bool
	gain      float64 // headset volume, 0..1 (the header's volume, see audioRouteUpdate)
	acc       []int32
	out       []byte
	// failedPCM is held off until holdUntil: it would not open, or its
	// stream died; failedTries counts the quick retries spent on it.
	failedPCM   string
	holdUntil   time.Time
	failedTries int
	// mixStall counts the ticks the headset's queue stayed full while a
	// caller had sound waiting (outStallAfter of them is a stalled stream).
	mixStall int
	// gameMix is the shared (dmix) PCM the music and a connected voice call
	// keep playing on while a game runs (musicgame.go), "" otherwise. While
	// it is set, mixDev is open on it and the mixer plays only gameKeeps (the
	// music's and the call's virtual outputs), at gameGain, until an in-game
	// overlay borrows the sound and every output joins in.
	gameMix   string
	gameKeeps map[sdl.AudioDeviceID]bool // virtual outputs heard on it (music, voice chat)
	gameGain  float64
	// exclusive is the bit-perfect DAC device holding the real output
	// (usbdac_bitperfect.go): every output here is held back, as for a game,
	// until it lets go.
	exclusive bool
}

// outHeldLocked reports whether the outputs are held back: a game owns the
// sound hardware, or the bit-perfect DAC device does.
func outHeldLocked() bool {
	return outAudio.suspended || outAudio.exclusive
}

// outPlaysLocked reports whether the virtual device id is heard now: always,
// unless the outputs are held back — then only what the game's shared mix
// keeps (the music, and a voice call's speaker).
func outPlaysLocked(id sdl.AudioDeviceID) bool {
	if !outHeldLocked() {
		return true
	}
	return outAudio.suspended && outAudio.gameMix != "" && outAudio.gameKeeps[id]
}

// audioDevEnvMu serialises every SDL open that may set AUDIODEV (SDL's ALSA
// driver reads it during the open, and only then): the outputs here and the
// microphone (voicemic.go). Without it one open could pick up the other's PCM.
var audioDevEnvMu sync.Mutex

// outOpenReal opens a real SDL playback device, on pcm when it is set (via
// AUDIODEV) and on the default output otherwise.
func outOpenReal(desired, obtained *sdl.AudioSpec, allowed int, pcm string) (sdl.AudioDeviceID, error) {
	return outOpenRealConf(desired, obtained, allowed, pcm, "")
}

// outOpenRealConf is outOpenReal with conf, an ALSA file defining pcm, added
// to this process's ALSA_CONFIG_PATH for the open only (after the system's
// alsa.conf, or after what JukaHub already set there). alsa-lib reloads its
// configuration when that list changes, at this open and again at the next
// one after it is put back; the open device keeps what it was opened with.
func outOpenRealConf(desired, obtained *sdl.AudioSpec, allowed int, pcm, conf string) (id sdl.AudioDeviceID, err error) {
	defer func() {
		if r := recover(); r != nil {
			id = 0
			err = fmt.Errorf("audio device open failed: %v", r)
		}
	}()
	if desired == nil {
		return 0, errors.New("no audio spec")
	}
	audioDevEnvMu.Lock()
	defer audioDevEnvMu.Unlock()
	if conf != "" {
		prev, had := os.LookupEnv("ALSA_CONFIG_PATH")
		path := prev
		if path == "" {
			path = spatialALSABaseConf()
		}
		if path == "" {
			return 0, errors.New("no system alsa.conf to add " + conf + " to")
		}
		_ = os.Setenv("ALSA_CONFIG_PATH", path+":"+conf)
		defer func() {
			if had {
				_ = os.Setenv("ALSA_CONFIG_PATH", prev)
			} else {
				_ = os.Unsetenv("ALSA_CONFIG_PATH")
			}
		}()
	}
	if pcm != "" {
		prev, had := os.LookupEnv("AUDIODEV")
		_ = os.Setenv("AUDIODEV", pcm)
		defer func() {
			if had {
				_ = os.Setenv("AUDIODEV", prev)
			} else {
				_ = os.Unsetenv("AUDIODEV")
			}
		}()
	}
	id, err = sdlOpenAudioDeviceSafe("", false, desired, obtained, allowed)
	if err == nil && id == 0 {
		err = errors.New("SDL opened no device")
	}
	if err != nil {
		return 0, err
	}
	return id, nil
}

// outMixable reports whether the mixer can take a device of this shape:
// signed 16-bit native-endian, mono or stereo — what every output here uses.
func outMixable(format sdl.AudioFormat, channels uint8) bool {
	return format == sdl.AUDIO_S16SYS && (channels == 1 || channels == 2)
}

// outOpen is sdl.OpenAudioDevice("", false, ...) for JukaHub's outputs. The
// device starts paused, as SDL's do.
func outOpen(desired, obtained *sdl.AudioSpec, allowed int) (sdl.AudioDeviceID, error) {
	if desired == nil || obtained == nil {
		return 0, errors.New("no audio spec")
	}
	if !outMixable(desired.Format, desired.Channels) {
		return outOpenReal(desired, obtained, allowed, "")
	}
	d := &outDev{paused: true, samples: desired.Samples}
	for {
		outAudio.mu.Lock()
		mixed := outAudio.mixDev != 0
		suspended := outHeldLocked()
		outAudio.mu.Unlock()
		if mixed || suspended {
			// Mixed or handed to a game: keep the caller's own format.
			*obtained = *desired
			if obtained.Freq <= 0 {
				obtained.Freq = 48000
			}
		} else if d.real == 0 {
			// SDL may change only the rate (the flags callers pass); the mixer
			// can take any rate later. Opened without outAudio.mu: an ALSA open
			// can be slow, and the render thread queues UI sounds under that lock.
			id, err := outOpenReal(desired, obtained, allowed&sdl.AUDIO_ALLOW_FREQUENCY_CHANGE, "")
			if err != nil {
				return 0, err
			}
			d.real = id
		}
		outAudio.mu.Lock()
		if outHeldLocked() && d.real != 0 {
			// The game (or the bit-perfect DAC device) claimed audio while SDL
			// was opening this device.
			id := d.real
			d.real = 0
			outAudio.mu.Unlock()
			sdl.CloseAudioDevice(id)
			continue
		}
		if !outHeldLocked() && d.real == 0 && outAudio.mixDev == 0 {
			// The game ended, or the headset route ended, during the open.
			outAudio.mu.Unlock()
			continue
		}
		break
	}
	defer outAudio.mu.Unlock()
	if d.real != 0 && outAudio.mixDev != 0 {
		// The headset was routed meanwhile: the new speaker device is empty,
		// so as "draining" it is reaped by the mixer once unpaused.
		d.draining, d.real = d.real, 0
	}
	d.format, d.freq, d.channels = desired.Format, obtained.Freq, int(desired.Channels)
	if d.freq <= 0 {
		d.freq = 48000
	}
	if outAudio.devs == nil {
		outAudio.devs = make(map[sdl.AudioDeviceID]*outDev, 6)
		outAudio.nextID = outVirtualBase
	}
	outAudio.nextID++
	id := outAudio.nextID
	outAudio.devs[id] = d
	return id, nil
}

// outQueue is sdl.QueueAudio.
func outQueue(id sdl.AudioDeviceID, data []byte) error {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	d := outAudio.devs[id]
	if d == nil {
		return sdl.QueueAudio(id, data)
	}
	if !outPlaysLocked(id) {
		return errors.New("audio output is in use by a game")
	}
	if d.real != 0 {
		// Screen Share's viewers hear it too (castaudio.go; one atomic load
		// while nobody listens).
		castAudioOwnQueue(id, int(d.freq), d.channels, d.paused, data)
		return sdl.QueueAudio(d.real, data)
	}
	if d.dead {
		// Its speaker device would not reopen: dropped, as on mute hardware,
		// so no caller waits on a queue that never drains. outSetRoute("")
		// tries the open again.
		return errors.New("no audio device")
	}
	d.compact()
	// Whole frames only: a stray byte the mixer cannot play would keep the
	// queue from ever reading empty.
	fsz := 2 * d.channels
	data = data[:len(data)/fsz*fsz]
	limit := int(float64(d.freq)*outFIFOMax.Seconds()) * fsz
	if len(d.fifo)-d.head+len(data) > limit {
		return errors.New("audio backlog full")
	}
	d.fifo = append(d.fifo, data...)
	castAudioOwnQueue(id, int(d.freq), d.channels, d.paused, data)
	return nil
}

// outQueued is sdl.GetQueuedAudioSize, in the caller's own format.
func outQueued(id sdl.AudioDeviceID) uint32 {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	d := outAudio.devs[id]
	if d == nil {
		return sdl.GetQueuedAudioSize(id)
	}
	if !outPlaysLocked(id) {
		return 0
	}
	if d.real != 0 {
		return sdl.GetQueuedAudioSize(d.real)
	}
	n := uint32(len(d.fifo) - d.head)
	if d.draining != 0 {
		n += sdl.GetQueuedAudioSize(d.draining)
	}
	return n
}

// outClear is sdl.ClearQueuedAudio.
func outClear(id sdl.AudioDeviceID) {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	d := outAudio.devs[id]
	if d == nil {
		sdl.ClearQueuedAudio(id)
		return
	}
	if d.real != 0 {
		sdl.ClearQueuedAudio(d.real)
	}
	if d.draining != 0 {
		sdl.ClearQueuedAudio(d.draining)
	}
	d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
	castAudioOwnClear(id)
}

// outPause is sdl.PauseAudioDevice.
func outPause(id sdl.AudioDeviceID, paused bool) {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	d := outAudio.devs[id]
	if d == nil {
		sdl.PauseAudioDevice(id, paused)
		return
	}
	d.paused = paused
	castAudioOwnPause(id, paused)
	if d.real != 0 {
		sdl.PauseAudioDevice(d.real, paused)
	}
	if d.draining != 0 {
		sdl.PauseAudioDevice(d.draining, paused)
	}
}

// outClose is sdl.CloseAudioDevice. The SDL closes run after the lock is
// released: an ALSA close waits out its last buffers.
func outClose(id sdl.AudioDeviceID) {
	outAudio.mu.Lock()
	d := outAudio.devs[id]
	if d == nil {
		outAudio.mu.Unlock()
		sdl.CloseAudioDevice(id)
		return
	}
	delete(outAudio.devs, id)
	rdev, ddev := d.real, d.draining
	d.real, d.draining = 0, 0
	outAudio.mu.Unlock()
	castAudioOwnClear(id)
	if rdev != 0 {
		sdl.CloseAudioDevice(rdev)
	}
	if ddev != 0 {
		sdl.CloseAudioDevice(ddev)
	}
}

// compact drops the played part of the backlog once it is the larger half.
func (d *outDev) compact() {
	if d.head == 0 {
		return
	}
	if d.head == len(d.fifo) {
		d.fifo, d.head = d.fifo[:0], 0
		return
	}
	if d.head > 64<<10 && d.head > len(d.fifo)/2 {
		n := copy(d.fifo, d.fifo[d.head:])
		d.fifo, d.head = d.fifo[:n], 0
	}
}

// mixInto adds up to frames output frames of d's backlog to acc (stereo
// int32), resampling linearly from d.freq to rate. It returns how many output
// frames were added (from the start of acc). The last buffered frame is played
// on its own rather than held back for interpolation, so a backlog always
// drains to zero — callers wait for that (the boot chime, Juka's voice).
func (d *outDev) mixInto(acc []int32, frames int, rate int32) int {
	fsz := 2 * d.channels
	data := d.fifo[d.head:]
	n := len(data) / fsz
	if n == 0 || rate <= 0 {
		return 0
	}
	step := float64(d.freq) / float64(rate)
	pos := d.phase
	sample := func(frame, ch int) float64 {
		off := frame*fsz + ch*2
		return float64(int16(uint16(data[off]) | uint16(data[off+1])<<8))
	}
	i := 0
	for ; i < frames; i++ {
		i0 := int(pos)
		if i0 >= n {
			break
		}
		i1 := i0 + 1
		if i1 >= n {
			i1 = i0
		}
		frac := pos - float64(i0)
		l := sample(i0, 0) + (sample(i1, 0)-sample(i0, 0))*frac
		r := l
		if d.channels == 2 {
			r = sample(i0, 1) + (sample(i1, 1)-sample(i0, 1))*frac
		}
		acc[2*i] += int32(l)
		acc[2*i+1] += int32(r)
		pos += step
	}
	used := int(pos)
	if used >= n {
		d.head += n * fsz
		d.phase = 0
	} else {
		d.head += used * fsz
		d.phase = pos - float64(used)
	}
	d.compact()
	return i
}

// outMixLoop tops up the headset's queue until the route leaves it. It takes
// the lock each tick and quits once mixStop is no longer its own channel, so a
// route switch never has to wait for it.
func outMixLoop(stop chan struct{}) {
	ticker := time.NewTicker(outMixTick)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
		}
		outAudio.mu.Lock()
		if outAudio.mixStop != stop {
			outAudio.mu.Unlock()
			return
		}
		why, drained := outMixStepLocked()
		outAudio.mu.Unlock()
		for _, id := range drained {
			sdl.CloseAudioDevice(id)
		}
		if why != "" {
			// The headset went away under SDL (out of range, switched off), or
			// it accepts the stream and never plays it (a reconnect that left
			// it without its A2DP profile): back to the speaker at once
			// instead of waiting for the monitor, and no new attempt for a
			// while, so a headset at the edge of range does not make every
			// output hop back and forth.
			outRouteMu.Lock()
			outAudio.mu.Lock()
			still := outAudio.mixStop == stop
			if still && outAudio.gameMix != "" {
				// The shared PCM under a game failed: the music pauses, the
				// game keeps its sound (musicgame.go).
				dev, held := outGameMixEndLocked()
				outAudio.mu.Unlock()
				if dev != 0 {
					sdl.CloseAudioDevice(dev)
				}
				if !held {
					outToSpeaker() // an overlay had the sound: it gets the speaker
				}
				outRouteMu.Unlock()
				logInfo("audio", "the shared output under the game stopped; music paused")
				go musicGamePause("the shared output stopped")
				return
			}
			pcm := ""
			if still {
				pcm = outAudio.pcm
				hold := outLostHold
				if why == "stalled" {
					hold = outStallHold
				}
				outAudio.failedPCM, outAudio.failedTries = pcm, outQuickRetries
				outAudio.holdUntil = time.Now().Add(hold)
			}
			outAudio.mu.Unlock()
			if still {
				switch why {
				case "stalled":
					// The queue says BlueALSA took the bytes and the headset played
					// none of them. Asking BlueZ for the A2DP sink again is what
					// revives it after a reconnect; until then the speaker plays.
					logInfo("audio", "the headset took sound and played none; back to the speaker and asking for its audio profile again")
					outToSpeaker()
					audioDiagRoute("speaker", "headset stopped taking sound")
					if addr := bluealsaPCMAddr(pcm); addr != "" {
						go a2dpConnect(addr, "the headset stopped taking sound")
					}
				default:
					logInfo("audio", "headset output stopped; back to the speaker")
					outToSpeaker()
					audioDiagRoute("speaker", "headset stream stopped")
				}
				audioRouteKick()
			}
			outRouteMu.Unlock()
			return
		}
	}
}

// outMixStepLocked mixes one top-up. stop is "died" when the headset device
// has stopped (SDL closes a device whose ALSA stream failed for good), "stalled"
// when it has taken nothing for outStallAfter while sound waited, and ""
// otherwise; drained are speaker devices that finished playing, for the caller
// to close once the lock is released.
func outMixStepLocked() (stop string, drained []sdl.AudioDeviceID) {
	dev, rate := outAudio.mixDev, outAudio.mixRate
	if dev == 0 || rate <= 0 {
		return "", nil
	}
	if sdl.GetAudioDeviceStatus(dev) == sdl.AUDIO_STOPPED {
		return "died", nil
	}
	for _, d := range outAudio.devs {
		if d.draining != 0 && !d.paused && sdl.GetQueuedAudioSize(d.draining) == 0 {
			drained = append(drained, d.draining)
			d.draining = 0
		}
	}
	target := uint32(float64(rate)*outMixLead.Seconds()) * 4
	queued := sdl.GetQueuedAudioSize(dev)
	if queued >= target {
		// The lead is full and nothing was mixed this tick. Healthy, that
		// lasts one tick: the next one finds the queue drained. A queue that
		// stays full while a caller has sound waiting is a stream the headset
		// is not playing (the reconnect case), and it would stay silent for
		// ever: SDL reports no error for it.
		if outMixPendingLocked() {
			outAudio.mixStall++
			if time.Duration(outAudio.mixStall)*outMixTick >= outStallAfter {
				return "stalled", drained
			}
		} else {
			outAudio.mixStall = 0
		}
		return "", drained
	}
	outAudio.mixStall = 0
	frames := int(target-queued) / 4
	if cap(outAudio.acc) < frames*2 {
		outAudio.acc = make([]int32, frames*2)
		outAudio.out = make([]byte, frames*4)
	}
	acc := outAudio.acc[:frames*2]
	for i := range acc {
		acc[i] = 0
	}
	// Only as many frames as the longest backlog filled are queued: padding the
	// rest of the top-up with silence put a gap into a stream whose next block
	// had not been queued yet (every start of music, a video or Juka's voice
	// after a quiet moment, when the whole lead is asked for at once).
	mixed := 0
	for id, d := range outAudio.devs {
		if d.paused || d.draining != 0 || d.real != 0 || !outPlaysLocked(id) {
			continue
		}
		if n := d.mixInto(acc, frames, rate); n > mixed {
			mixed = n
		}
	}
	if mixed == 0 {
		// Nothing to play: SDL plays silence by itself, no need to queue it.
		return "", drained
	}
	acc = acc[:mixed*2]
	gain := outAudio.gain
	if outAudio.gameMix != "" {
		// Music under a game: its own level (musicgame.go), not the header's.
		gain = outAudio.gameGain
	}
	out := outAudio.out[:mixed*4]
	for i, v := range acc {
		f := float64(v) * gain
		if f > 32767 {
			f = 32767
		} else if f < -32768 {
			f = -32768
		}
		s := int16(f)
		out[2*i] = byte(s)
		out[2*i+1] = byte(uint16(s) >> 8)
	}
	_ = sdl.QueueAudio(dev, out)
	return "", drained
}

// outMixPendingLocked reports whether any virtual output has sound waiting to
// play (so a stalled headset queue is silence, not a quiet moment).
func outMixPendingLocked() bool {
	for id, d := range outAudio.devs {
		if !d.paused && d.draining == 0 && d.real == 0 && len(d.fifo) > d.head && outPlaysLocked(id) {
			return true
		}
	}
	return false
}

// bluealsaPCMAddr is the device address in a BlueALSA PCM ("DEV=AA:BB:…"),
// "" when the string is not one.
func bluealsaPCMAddr(pcm string) string {
	_, rest, ok := strings.Cut(pcm, "DEV=")
	if !ok {
		return ""
	}
	addr, _, _ := strings.Cut(rest, ",")
	if !looksLikeBluetoothAddress(strings.TrimSpace(addr)) {
		return ""
	}
	return strings.TrimSpace(addr)
}

// audioRouteLinkChanged is the output monitor's note that the kernel's
// Bluetooth link list changed: a headset connected, dropped or came back. A
// reconnect is a fresh stream, so any hold left from the last one is dropped
// and the headset is tried at once instead of waiting it out (the report of a
// headset that reconnects and stays silent).
func audioRouteLinkChanged() {
	outAudio.mu.Lock()
	outAudio.failedPCM, outAudio.failedTries, outAudio.holdUntil = "", 0, time.Time{}
	outAudio.mu.Unlock()
	// A reconnect keeps the same address, so the old connection's spent
	// A2DP requests must not stop the new stream from being asked for.
	audioDiagSet(func() { audioDiag.a2dpN, audioDiag.a2dpAt = 0, time.Time{} })
	audioRouteKick()
}

// outHandBackLocked queues d's unplayed backlog on its speaker device d.real
// and empties the backlog.
func outHandBackLocked(d *outDev) {
	frame := 2 * d.channels
	if rest := d.fifo[d.head:]; len(rest) >= frame {
		_ = sdl.QueueAudio(d.real, rest[:len(rest)/frame*frame])
	}
	d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
}

// outToSpeaker leaves the headset: the mixer stops, its device closes, and
// every virtual device gets its own speaker device back, with whatever it
// still had to play queued there first. A device whose speaker would not open
// before is tried again. The caller holds outRouteMu, not outAudio.mu: the SDL
// closes and opens run outside that lock (the render thread queues UI sounds
// under it), and anything queued meanwhile waits in the backlog.
func outToSpeaker() {
	outAudio.mu.Lock()
	if outAudio.suspended {
		outAudio.mu.Unlock()
		return
	}
	if outAudio.mixStop != nil {
		close(outAudio.mixStop)
		outAudio.mixStop = nil
	}
	mixDev := outAudio.mixDev
	outAudio.mixDev, outAudio.pcm, outAudio.mixStall = 0, "", 0
	// Neither the shared PCM under a game nor the bit-perfect DAC device
	// outlives the route it was on.
	outAudio.gameMix, outAudio.gameKeeps = "", nil
	wasExclusive := outAudio.exclusive
	outAudio.exclusive = false
	var reopen []*outDev
	for _, d := range outAudio.devs {
		switch {
		case d.real != 0:
		case d.draining != 0:
			// Its old speaker device is still open: back in service at once.
			d.real, d.draining, d.dead = d.draining, 0, false
			outHandBackLocked(d)
		default:
			reopen = append(reopen, d)
		}
	}
	outAudio.mu.Unlock()
	if mixDev != 0 {
		sdl.CloseAudioDevice(mixDev)
	}
	if wasExclusive {
		dacExclusiveDrop()
	}
	ids := make([]sdl.AudioDeviceID, len(reopen))
	for i, d := range reopen {
		want := sdl.AudioSpec{Freq: d.freq, Format: d.format, Channels: uint8(d.channels), Samples: d.samples}
		var got sdl.AudioSpec
		id, err := outOpenReal(&want, &got, 0, "")
		if err != nil {
			if !d.dead {
				logWarn("audio", "speaker output would not reopen: %v", err)
			}
			continue
		}
		ids[i] = id
	}
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	for i, d := range reopen {
		id := ids[i]
		live := false
		for _, cur := range outAudio.devs {
			if cur == d {
				live = true
				break
			}
		}
		switch {
		case !live || d.real != 0 || outAudio.mixDev != 0:
			// Closed meanwhile (or, defensively, routed again): not needed.
			if id != 0 {
				sdl.CloseAudioDevice(id)
			}
		case id == 0:
			// Dropped from now on, as on mute hardware; retried next time.
			d.dead = true
			d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
		default:
			d.real, d.dead = id, false
			sdl.PauseAudioDevice(id, d.paused)
			outHandBackLocked(d)
		}
	}
}

// outToHeadsetLocked moves every output onto id, the device already opened on
// the headset PCM at rate. The speaker route is current (outSetRoute).
func outToHeadsetLocked(pcm string, id sdl.AudioDeviceID, rate int32) {
	if rate <= 0 {
		rate = 48000
	}
	sdl.PauseAudioDevice(id, false)
	outAudio.mixDev, outAudio.mixRate, outAudio.pcm = id, rate, pcm
	outAudio.mixStall = 0
	for _, d := range outAudio.devs {
		// The mixer needs no device of its own: one without a speaker is
		// heard again.
		d.dead = false
		if d.real == 0 {
			continue
		}
		if d.draining != 0 {
			sdl.CloseAudioDevice(d.draining)
		}
		d.draining, d.real = d.real, 0
		d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
	}
	stop := make(chan struct{})
	outAudio.mixStop = stop
	go outMixLoop(stop)
}

// outRouteMu serialises route changes. The headset device is opened before
// outAudio.mu is taken — a BlueALSA open is a D-Bus round trip, and the render
// thread queues UI sounds under that lock — so two changes must not interleave.
var outRouteMu sync.Mutex

// outSetRoute moves the outputs to pcm ("" = speaker) at headset volume gain.
// It reports whether the route is now pcm.
func outSetRoute(pcm string, gain float64) bool {
	outRouteMu.Lock()
	defer outRouteMu.Unlock()
	outAudio.mu.Lock()
	outAudio.gain = gain
	if outAudio.suspended {
		outAudio.mu.Unlock()
		return false
	}
	current := outAudio.pcm
	held := pcm != "" && pcm == outAudio.failedPCM && time.Now().Before(outAudio.holdUntil)
	dead := false
	for _, d := range outAudio.devs {
		dead = dead || d.dead
	}
	outAudio.mu.Unlock()
	if pcm == current {
		if pcm == "" && dead {
			// A speaker device that would not reopen: try again.
			outToSpeaker()
		}
		return true
	}
	if pcm == "" {
		logInfo("audio", "output route: speaker")
		outToSpeaker()
		reason := "headset gone"
		if gameScreenSuspended() {
			reason = "handed to the game"
		}
		audioDiagRoute("speaker", reason)
		return true
	}
	if held {
		return false
	}
	if current != "" {
		// BlueALSA would refuse a second client of the same headset; any other
		// headset's device closes before the new one opens.
		outToSpeaker()
	}
	want := sdl.AudioSpec{Freq: 48000, Format: sdl.AUDIO_S16SYS, Channels: 2, Samples: 1024}
	var got sdl.AudioSpec
	id, err := outOpenReal(&want, &got, sdl.AUDIO_ALLOW_FREQUENCY_CHANGE, pcm)
	if err != nil {
		if own, ok := bluealsaPCMDefine(pcm, err); ok {
			// ALSA did not know the "bluealsa" PCM; JukaHub's own definition
			// is tried once per run, and undone when it does not reach
			// BlueALSA either.
			pcm = own
			id, err = outOpenReal(&want, &got, sdl.AUDIO_ALLOW_FREQUENCY_CHANGE, pcm)
			if err != nil && !bluealsaPCMResolved(err) {
				bluealsaPCMUndefine(err.Error())
			}
		}
	}
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	if err == nil && gameScreenSuspended() {
		// A game started while the headset opened: it is the game's. (The
		// launch increments the count before it releases, so either this sees
		// the game or the release sees this route.)
		sdl.CloseAudioDevice(id)
		return false
	}
	audioDiagSet(func() {
		audioDiag.tried, audioDiag.openErr = pcm, ""
		if err != nil {
			audioDiag.openErr = err.Error()
		}
	})
	if err != nil {
		if pcm != outAudio.failedPCM {
			logWarn("audio", "headset output %q would not open: %v", pcm, err)
			outAudio.failedTries = 0
		}
		outAudio.failedPCM, outAudio.holdUntil = pcm, time.Now().Add(outRetryAfter)
		// Right after a connect the headset's A2DP stream needs a moment to
		// appear in BlueALSA: try again soon, a few times, then fall back to
		// the monitor's own pace.
		if outAudio.failedTries < outQuickRetries {
			outAudio.failedTries++
			time.AfterFunc(outRetryAfter, audioRouteKick)
		} else if outAudio.failedTries == outQuickRetries {
			// The quick retries are spent: the whole picture goes to the log
			// once (it takes outAudio.mu, hence its own goroutine). A USB DAC
			// has no Bluetooth picture; its open error above says it all.
			outAudio.failedTries++
			if !usbDACPCMIs(pcm) {
				go btLogDiagnostics("the headset's audio would not open")
			}
		}
		return false
	}
	outToHeadsetLocked(pcm, id, got.Freq)
	outAudio.failedPCM, outAudio.failedTries = "", 0
	what := "headset"
	if usbDACPCMIs(pcm) {
		what = "USB DAC"
	}
	logInfo("audio", "output route: %s (%s, %d Hz)", what, pcm, outAudio.mixRate)
	audioDiagRoute(pcm, fmt.Sprintf("%s opened at %d Hz", what, outAudio.mixRate))
	return true
}

// ── Route policy ─────────────────────────────────────────────────────────────

// bluealsaPCM is the ALSA PCM of a headset's A2DP stream.
func bluealsaPCM(addr string) string {
	name := "bluealsa"
	if bluealsaOwnALSAPath() != "" {
		name = bluealsaOwnPCMName // the firmware does not define "bluealsa"
	}
	return name + ":SRV=" + bluealsaService() + ",DEV=" + addr + ",PROFILE=a2dp"
}

// audioRouteKicks wakes the output monitor for an early probe.
var audioRouteKicks = make(chan struct{}, 1)

// audioRouteKick asks the output monitor to probe now (a headset was just
// connected from the Bluetooth page, bluealsa was started).
func audioRouteKick() {
	select {
	case audioRouteKicks <- struct{}{}:
	default:
	}
}

// audioRouteUpdate applies the monitor's finding: addr is the connected
// headset's address, "" for none. While a game holds the screen the speaker
// route is kept, so the game can open the headset itself.
func audioRouteUpdate(addr string) {
	// Only the handhelds: a desktop Linux has PipeWire or PulseAudio for its
	// headsets, and starting bluealsa there would take the headset from them.
	// Windows follows the system's own default output (audiohotplug.go).
	if runtime.GOOS != "linux" || !IsTrimuiDevice() {
		return
	}
	if addr == "" {
		// Nothing connected: the next connect starts with fresh retries.
		outAudio.mu.Lock()
		outAudio.failedPCM, outAudio.failedTries = "", 0
		outAudio.mu.Unlock()
		audioDiagSet(func() { audioDiag.a2dpN, audioDiag.a2dpAt = 0, time.Time{} })
		bluealsaPrestart()
	}
	// A USB DAC comes first (usbdac.go): plugging one in is the most explicit
	// choice of output there is. A DAC that would not open falls through to
	// the headset or the speaker, and is tried again on the next probe.
	if dacPCM := usbDACRoutePCM(); dacPCM != "" && !gameScreenSuspended() && audioRouteSDLDriverOK() {
		gain := 1.0
		if v, ok := systemVolume(); ok {
			gain = math.Max(0, math.Min(100, float64(v))) / 100
		}
		if outSetRoute(dacPCM, gain) {
			usbDACRouted(true)
			// The headset's per-output volume and its codec are not in play.
			btFollowRoute(addr, false)
			return
		}
		usbDACOpenFailed()
	}
	usbDACRouted(false)
	pcm := ""
	if addr != "" && !gameScreenSuspended() {
		// Already on this headset: nothing to check again (a stream that dies
		// stops the mixer, which goes back to the speaker by itself).
		if want := bluealsaPCM(addr); audioRouteChildPCM() == want {
			pcm = want
		} else if audioRouteSDLDriverOK() && bluealsaEnsure(addr) {
			pcm = want
		}
	}
	// The volume keys move the speaker codec, which the headset never hears:
	// the header's level is applied in the mixer instead. Linear, not a curve:
	// the headset has its own volume on top, and a quiet speaker setting must
	// not make the headset seem dead.
	gain := 1.0
	if pcm != "" {
		if v, ok := systemVolume(); ok {
			gain = math.Max(0, math.Min(100, float64(v))) / 100
		}
	}
	outSetRoute(pcm, gain)
	// Per-output volume, pause when the headset drops, its codec
	// (bt_audiofollow.go).
	cur := audioRouteChildPCM()
	btFollowRoute(addr, cur != "" && !usbDACPCMIs(cur))
	if !gameScreenSuspended() {
		// A headset that stays connected without the sound is said, once
		// (audioroute_bluealsa.go).
		audioRouteNoteStuck(addr, cur != "")
	}
}

// audioRouteSetVolume applies a volume change (0..100) to the headset at once;
// setSystemVolume calls it. Harmless on the speaker route, where the next
// headset route reads the level afresh anyway.
func audioRouteSetVolume(pct int) {
	outAudio.mu.Lock()
	outAudio.gain = math.Max(0, math.Min(100, float64(pct))) / 100
	outAudio.mu.Unlock()
}

// audioRouteChildPCM is the headset PCM a child should be given as AUDIODEV,
// "" on the speaker route.
func audioRouteChildPCM() string {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	return outAudio.pcm
}

// audioRouteReleaseForChild closes every real output before a screen-taking
// child starts. The virtual ids stay valid, so callers can finish and close
// normally while the emulator owns ALSA. This includes the always-open UI
// sound device, which otherwise keeps the Brick's speaker busy.
//
// Music that plays at the launch, and a connected voice call's speaker, keep
// playing on a shared PCM the game's sound is mixed with (musicgame.go: the
// device opens here, after every other one is closed and before the game
// starts); music that cannot stay pauses.
func audioRouteReleaseForChild() {
	outRouteMu.Lock()
	held := musicGameHold()
	outAudio.mu.Lock()
	exclusive := outAudio.exclusive
	ids := outDetachForChildLocked()
	outAudio.mu.Unlock()
	for _, id := range ids {
		sdl.CloseAudioDevice(id)
	}
	if exclusive {
		// The bit-perfect DAC device too, before the game opens the DAC.
		dacExclusiveDrop()
	}
	musicGameAtRelease(held)
	outRouteMu.Unlock()
}

// outDetachForChildLocked removes all real devices from the route and returns
// them for closing outside outAudio.mu. It also drops queued JukaHub sound,
// which must not play when the game hands the hardware back.
func outDetachForChildLocked() []sdl.AudioDeviceID {
	if outAudio.suspended {
		return nil
	}
	if outAudio.gameMix != "" && outAudio.mixDev != 0 {
		// An overlay over the game hands the sound back: the music keeps the
		// shared PCM it plays on, everything else goes quiet again.
		outAudio.suspended = true
		for id, d := range outAudio.devs {
			if !outAudio.gameKeeps[id] {
				d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
			}
		}
		return nil
	}
	outAudio.suspended = true
	outAudio.exclusive = false
	if outAudio.mixStop != nil {
		close(outAudio.mixStop)
		outAudio.mixStop = nil
	}
	ids := make([]sdl.AudioDeviceID, 0, len(outAudio.devs)*2+1)
	if outAudio.mixDev != 0 {
		ids = append(ids, outAudio.mixDev)
	}
	outAudio.mixDev, outAudio.pcm, outAudio.mixStall = 0, "", 0
	for _, d := range outAudio.devs {
		if d.real != 0 {
			ids = append(ids, d.real)
		}
		if d.draining != 0 {
			ids = append(ids, d.draining)
		}
		d.real, d.draining, d.dead = 0, 0, false
		d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
	}
	return ids
}

// audioRouteResumeAfterChild gives JukaHub fresh speaker devices after the
// last child exits (or a launch fails). The monitor can then take a connected
// headset back without competing with the child during its startup.
func audioRouteResumeAfterChild() {
	outRouteMu.Lock()
	outAudio.mu.Lock()
	// An overlay may still be up when the game ends: the music's shared PCM
	// ends with the game all the same.
	if !outAudio.suspended && outAudio.gameMix == "" {
		outAudio.mu.Unlock()
		outRouteMu.Unlock()
		return
	}
	outAudio.suspended = false
	outAudio.mu.Unlock()
	// outToSpeaker also closes the music's shared PCM, and hands the music
	// what it had queued there, so it carries on from the speaker.
	outToSpeaker()
	outRouteMu.Unlock()
	audioRouteKick()
}

// audioRouteBorrowForOverlay gives JukaHub its sound while an overlay (the
// in-game menu, an alarm) is up over a paused game. With the music on a
// shared PCM, every output joins it there — the paused game still holds the
// card through it — instead of reopening on the speaker.
func audioRouteBorrowForOverlay() {
	outRouteMu.Lock()
	outAudio.mu.Lock()
	if outAudio.suspended && outAudio.gameMix != "" && outAudio.mixDev != 0 {
		outAudio.suspended = false
		outAudio.mu.Unlock()
		outRouteMu.Unlock()
		return
	}
	outAudio.mu.Unlock()
	outRouteMu.Unlock()
	audioRouteResumeAfterChild()
}

// outGameMixBegin opens the shared PCM pcm while a game holds the outputs
// and has the mixer play keeps (the music's and a voice call's virtual
// outputs) on it at gain. It reports whether it did. conf, when set, is the
// ALSA file that defines pcm (musicgame.go's own dmix), in force for this
// open only (outOpenRealConf). The caller holds outRouteMu
// (audioRouteReleaseForChild); the open runs without outAudio.mu, like every
// other here.
func outGameMixBegin(pcm, conf string, keeps []sdl.AudioDeviceID, gain float64) bool {
	outAudio.mu.Lock()
	live := make(map[sdl.AudioDeviceID]bool, len(keeps))
	for _, id := range keeps {
		if outAudio.devs[id] != nil {
			live[id] = true
		}
	}
	ok := outAudio.suspended && outAudio.mixDev == 0 && len(live) > 0
	outAudio.mu.Unlock()
	if !ok || pcm == "" {
		return false
	}
	want := sdl.AudioSpec{Freq: 48000, Format: sdl.AUDIO_S16SYS, Channels: 2, Samples: 1024}
	var got sdl.AudioSpec
	id, err := outOpenRealConf(&want, &got, sdl.AUDIO_ALLOW_FREQUENCY_CHANGE, pcm, conf)
	if err != nil {
		logInfo("audio", "music under the game: %s would not open: %v", pcm, err)
		return false
	}
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	for k := range live {
		if outAudio.devs[k] == nil {
			delete(live, k)
		}
	}
	if !outAudio.suspended || outAudio.mixDev != 0 || len(live) == 0 {
		sdl.CloseAudioDevice(id)
		return false
	}
	rate := got.Freq
	if rate <= 0 {
		rate = 48000
	}
	sdl.PauseAudioDevice(id, false)
	outAudio.mixDev, outAudio.mixRate = id, rate
	outAudio.gameMix, outAudio.gameKeeps, outAudio.gameGain = pcm, live, gain
	stop := make(chan struct{})
	outAudio.mixStop = stop
	go outMixLoop(stop)
	logInfo("audio", "sound kept under the game plays on %s (%d Hz, level %.0f%%)", pcm, rate, gain*100)
	return true
}

// outGameMixEndLocked stops the mixer on the shared PCM and returns its device
// for closing outside the lock, with whether a game still holds the outputs.
func outGameMixEndLocked() (sdl.AudioDeviceID, bool) {
	if outAudio.mixStop != nil {
		close(outAudio.mixStop)
		outAudio.mixStop = nil
	}
	dev := outAudio.mixDev
	outAudio.mixDev = 0
	for id := range outAudio.gameKeeps {
		if d := outAudio.devs[id]; d != nil {
			d.fifo, d.head, d.phase = d.fifo[:0], 0, 0
		}
	}
	outAudio.gameMix, outAudio.gameKeeps = "", nil
	return dev, outAudio.suspended
}

// audioRouteGameMixActive reports whether music plays on a shared PCM under a
// game right now.
func audioRouteGameMixActive() bool {
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	return outAudio.gameMix != "" && outAudio.mixDev != 0
}

// audioRouteGameMixKeep puts output id on the shared mix under the running
// game, when one is open, so a stream that starts after the launch plays
// there too: a video started in the in-game menu (videopip.go). It reports
// whether a mix is open and keeps id now. Any goroutine.
func audioRouteGameMixKeep(id sdl.AudioDeviceID) bool {
	if id == 0 {
		return false
	}
	outAudio.mu.Lock()
	defer outAudio.mu.Unlock()
	if outAudio.gameMix == "" || outAudio.mixDev == 0 || outAudio.devs[id] == nil {
		return false
	}
	if outAudio.gameKeeps == nil {
		outAudio.gameKeeps = make(map[sdl.AudioDeviceID]bool, 3)
	}
	outAudio.gameKeeps[id] = true
	return true
}
