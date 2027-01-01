package main

// synth_midi.go — what a MIDI controller plays on the Synth page.
//
// Note On / Note Off play the selected instrument (channel 10 always plays the
// drums, and the drum notes 35–46 map to the kit on any channel). Melodic notes
// are folded to the song's key and scale, the chords instrument sounds its
// triad, velocity sets the level, and with Record from Play on the notes land
// in the pattern at the playhead. CC 1 / 74 open the filter, CC 7 sets the
// live volume, CC 64 is the sustain pedal, pitch bend bends two semitones and
// Start / Stop drive the transport. Everything is ignored while the page is
// not on screen or Mix → MIDI in is off.

import (
	"fmt"
	"sync"
	"sync/atomic"
	"time"
)

var (
	synthMidiInst      atomic.Int32
	synthMidiTab       atomic.Int32
	synthMidiHeldCount atomic.Int32
	synthMidiActivity  atomic.Int64
)

type synthMidiHeld struct {
	inst    int
	lane    int
	st      synthStep
	vel     float64
	accent  bool
	tag     int
	started bool
}

type synthMidiStateT struct {
	mu        sync.Mutex
	held      map[uint64]synthMidiHeld
	sustained map[uint64]synthMidiHeld
	pedal     bool
	mod       float64
	volume    float64
	bend      float64
}

var synthMidiState = synthMidiStateT{volume: 1}

var synthMidiView struct {
	mu       sync.Mutex
	padFlash [7]time.Time
}

func synthMidiOnScreen() bool {
	last := synthLastSeen.Load()
	if last == 0 || time.Since(time.Unix(0, last)) > synthIdleStop {
		return false
	}
	return synthMidiTab.Load() != int32(synthTabPads)
}

func synthMidiBusy() bool {
	if synthMidiHeldCount.Load() > 0 {
		return true
	}
	last := synthMidiActivity.Load()
	return last != 0 && time.Since(time.Unix(0, last)) < 600*time.Millisecond
}

func synthMidiEnabled() bool {
	synth.mu.Lock()
	defer synth.mu.Unlock()
	return synth.loaded && synth.proj.MidiIn
}

func synthMidiSyncCountLocked() {
	synthMidiHeldCount.Store(int32(len(synthMidiState.held) + len(synthMidiState.sustained)))
}

func synthMidiKey(ev midiEvent) uint64 {
	return uint64(ev.device)<<16 | uint64(ev.channel&0x0F)<<8 | uint64(ev.data1&0x7F)
}

func synthMidiVelocity(v int) float64 {
	if v < 1 {
		v = 1
	}
	if v > 127 {
		v = 127
	}
	return 0.2 + 0.8*float64(v)/127
}

func synthMidiDrumLane(note, channel int) int {
	switch note {
	case 35, 36:
		return synthLaneKick
	case 37, 38, 40:
		return synthLaneSnare
	case 39:
		return synthLaneClap
	case 42, 44, 46:
		return synthLaneHat
	}
	if note >= 36 && note <= 43 {
		return (note - 36) % synthDrumLanes
	}
	return ((note % synthDrumLanes) + synthDrumLanes) % synthDrumLanes
}

// synthMidiDegree picks the scale degree whose MIDI note is closest to the
// key played, so an out-of-scale note lands on a neighbour in the song's key.
func synthMidiDegree(p *synthProject, inst, note int) int {
	best := 0
	bestDiff := 1 << 30
	for deg := synthMinDegree; deg <= synthMaxDegree; deg++ {
		diff := synthDegreeMidi(p, inst, deg) - note
		if diff < 0 {
			diff = -diff
		}
		if diff < bestDiff {
			bestDiff = diff
			best = deg
			if diff == 0 {
				break
			}
		}
	}
	return best
}

func synthMidiLane(inst int) int {
	switch inst {
	case synthInstLead:
		return synthLaneLead
	case synthInstChords:
		return synthLaneChord
	}
	return synthLaneBass
}

func synthMidiFlashPad(pad int) {
	if pad < 0 || pad >= len(synthMidiView.padFlash) {
		return
	}
	synthMidiView.mu.Lock()
	synthMidiView.padFlash[pad] = time.Now()
	synthMidiView.mu.Unlock()
}

func synthMidiPadFlash(pad int) time.Time {
	if pad < 0 || pad >= len(synthMidiView.padFlash) {
		return time.Time{}
	}
	synthMidiView.mu.Lock()
	defer synthMidiView.mu.Unlock()
	return synthMidiView.padFlash[pad]
}

func synthMidiDeviceLabel(p *synthProject, empty string) string {
	if !p.MidiIn {
		return "MIDI: off"
	}
	names := midiDeviceNames()
	if len(names) == 0 {
		return empty
	}
	if len(names) == 1 {
		return "MIDI: " + names[0]
	}
	return fmt.Sprintf("MIDI: %s +%d", names[0], len(names)-1)
}

func synthMidiHeaderLabel(p *synthProject) string {
	if !p.MidiIn {
		return "MIDI off"
	}
	names := midiDeviceNames()
	if len(names) == 0 {
		return ""
	}
	if len(names) == 1 {
		return "MIDI: " + names[0]
	}
	return fmt.Sprintf("MIDI: %s +%d", names[0], len(names)-1)
}

func synthMidiPlayLine(p *synthProject) string {
	return synthMidiDeviceLabel(p, "MIDI: none")
}

func synthHandleMidi(ev midiEvent) {
	if !synthMidiEnabled() {
		if synthMidiHeldCount.Load() > 0 {
			synthMidiReleaseAll(false)
		}
		return
	}
	switch ev.kind {
	case midiEvNoteOn:
		if ev.data2 > 0 {
			synthMidiNoteOn(ev)
		}
	case midiEvNoteOff:
		synthMidiNoteOff(ev)
	case midiEvControl:
		synthMidiControl(ev)
	case midiEvPitchBend:
		synthMidiPitchBend(ev)
	case midiEvStart, midiEvContinue:
		synthMidiTransport(true)
	case midiEvStop:
		synthMidiTransport(false)
	case midiEvReset:
		synthMidiReleaseAll(false)
	}
}

func synthMidiNoteOn(ev midiEvent) {
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	inst := int(synthMidiInst.Load())
	if inst < 0 || inst >= synthInsts {
		inst = synthInstBass
	}
	if ev.channel == 9 {
		inst = synthInstDrums
	}
	vel := synthMidiVelocity(ev.data2)
	accent := ev.data2 >= 100
	synthMidiActivity.Store(time.Now().UnixNano())

	if inst == synthInstDrums {
		lane := synthMidiDrumLane(ev.data1, ev.channel)
		st := synthStep{On: true, Accent: accent}
		synthWithEngine(func(p *synthProject, e *synthEngine) {
			e.updateRT()
			if p.RecLive && e.playing {
				pat, step := e.recordStep()
				if step < synthClampInt(p.Steps, 4, synthMaxSteps) {
					p.Patterns[pat].Lanes[lane][step] = st
					synth.dirty = true
					synth.editAt = time.Now()
				}
			}
			e.playLaneVel(lane, st, 0, vel, 0)
		})
		pad := lane
		if accent && lane < 3 {
			pad = lane + synthDrumLanes
		}
		if pad < 7 {
			synthMidiFlashPad(pad)
		}
		return
	}

	p := synthSnapshot()
	degree := synthMidiDegree(&p, inst, ev.data1)
	lane := synthMidiLane(inst)
	st := synthStep{On: true, Note: degree, Accent: accent}
	tag := ev.data1 + 1
	key := synthMidiKey(ev)
	entry := synthMidiHeld{inst: inst, lane: lane, st: st, vel: vel, accent: accent, tag: tag}
	if synthMidiState.held == nil {
		synthMidiState.held = map[uint64]synthMidiHeld{}
	}
	if synthMidiState.sustained == nil {
		synthMidiState.sustained = map[uint64]synthMidiHeld{}
	}
	var old []synthMidiHeld
	if n, ok := synthMidiState.held[key]; ok && n.started {
		old = append(old, n)
	}
	if n, ok := synthMidiState.sustained[key]; ok {
		if n.started {
			old = append(old, n)
		}
		delete(synthMidiState.sustained, key)
	}
	synthMidiState.held[key] = entry
	synthMidiSyncCountLocked()

	started := false
	synthWithEngine(func(p *synthProject, e *synthEngine) {
		e.updateRT()
		for _, n := range old {
			e.releaseTag(n.inst, n.tag)
		}
		if p.RecLive && e.playing {
			pat, step := e.recordStep()
			if step < synthClampInt(p.Steps, 4, synthMaxSteps) {
				p.Patterns[pat].Lanes[lane][step] = st
				synth.dirty = true
				synth.editAt = time.Now()
			}
		}
		e.playLaneVel(lane, st, 0, vel, tag)
		started = true
	})
	if started {
		cur := synthMidiState.held[key]
		cur.started = true
		synthMidiState.held[key] = cur
	}
	if degree >= 0 && degree < 7 {
		synthMidiFlashPad(degree)
	}
}

func synthMidiNoteOff(ev midiEvent) {
	synthMidiActivity.Store(time.Now().UnixNano())
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	key := synthMidiKey(ev)
	entry, ok := synthMidiState.held[key]
	if !ok {
		return
	}
	delete(synthMidiState.held, key)
	if synthMidiState.pedal {
		if synthMidiState.sustained == nil {
			synthMidiState.sustained = map[uint64]synthMidiHeld{}
		}
		synthMidiState.sustained[key] = entry
		synthMidiSyncCountLocked()
		return
	}
	synthMidiSyncCountLocked()
	if entry.started {
		synthWithEngine(func(p *synthProject, e *synthEngine) {
			e.releaseTag(entry.inst, entry.tag)
		})
	}
}

func synthMidiControl(ev midiEvent) {
	synthMidiActivity.Store(time.Now().UnixNano())
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	switch ev.data1 {
	case 1, 74:
		v := synthClamp01(float64(ev.data2) / 127)
		synthMidiState.mod = v
		synthWithEngine(func(p *synthProject, e *synthEngine) { e.modWheel = v })
	case 7:
		v := synthClamp01(float64(ev.data2) / 127)
		synthMidiState.volume = v
		synthWithEngine(func(p *synthProject, e *synthEngine) { e.liveGain = v })
	case 64:
		down := ev.data2 >= 64
		was := synthMidiState.pedal
		synthMidiState.pedal = down
		if !was || down {
			return
		}
		rel := synthMidiState.sustained
		synthMidiState.sustained = nil
		synthMidiSyncCountLocked()
		if len(rel) > 0 {
			synthWithEngine(func(p *synthProject, e *synthEngine) {
				for _, n := range rel {
					if n.started {
						e.releaseTag(n.inst, n.tag)
					}
				}
			})
		}
	case 120:
		synthMidiReleaseAllLocked(true)
	case 123:
		synthMidiReleaseAllLocked(false)
	}
}

func synthMidiPitchBend(ev midiEvent) {
	synthMidiActivity.Store(time.Now().UnixNano())
	semis := float64(ev.value) / 8192 * 2
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	synthMidiState.bend = semis
	synthWithEngine(func(p *synthProject, e *synthEngine) { e.bendSemis = semis })
}

func synthMidiTransport(start bool) {
	if start {
		played := false
		synthWithEngine(func(p *synthProject, e *synthEngine) {
			if !e.playing {
				e.start()
				played = true
			}
		})
		if played {
			trophyEvent(tkSynthPlay)
		}
		return
	}
	synthWithEngine(func(p *synthProject, e *synthEngine) {
		if e.playing {
			e.stop()
		}
	})
}

func synthMidiReleaseAllLocked(allSound bool) {
	synthMidiState.held = nil
	synthMidiState.sustained = nil
	synthMidiState.pedal = false
	synthMidiSyncCountLocked()
	synthWithEngine(func(p *synthProject, e *synthEngine) {
		if allSound {
			e.allNotesOff()
		} else {
			e.releaseAllHeld()
		}
	})
}

func synthMidiReleaseAll(allSound bool) {
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	synthMidiReleaseAllLocked(allSound)
}

func synthMidiDeviceLost(device uint32) {
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	var rel []synthMidiHeld
	for k, n := range synthMidiState.held {
		if uint32(k>>16) == device {
			delete(synthMidiState.held, k)
			if n.started {
				rel = append(rel, n)
			}
		}
	}
	for k, n := range synthMidiState.sustained {
		if uint32(k>>16) == device {
			delete(synthMidiState.sustained, k)
			if n.started {
				rel = append(rel, n)
			}
		}
	}
	synthMidiSyncCountLocked()
	if len(rel) > 0 {
		synthWithEngine(func(p *synthProject, e *synthEngine) {
			for _, n := range rel {
				e.releaseTag(n.inst, n.tag)
			}
		})
	}
}

// synthMidiReset clears the held-note bookkeeping when the page's device
// closes or the Pads page takes over.
func synthMidiReset() {
	synthMidiState.mu.Lock()
	synthMidiState.held = nil
	synthMidiState.sustained = nil
	synthMidiState.pedal = false
	synthMidiSyncCountLocked()
	synthMidiState.mu.Unlock()
}

// synthMidiFlush starts notes that arrived while the device was still opening
// and applies the controller's current CC values to the new engine.
func synthMidiFlush() {
	synthMidiState.mu.Lock()
	defer synthMidiState.mu.Unlock()
	mod, vol, bend := synthMidiState.mod, synthMidiState.volume, synthMidiState.bend
	synthWithEngine(func(p *synthProject, e *synthEngine) {
		e.modWheel, e.liveGain, e.bendSemis = mod, vol, bend
		e.updateRT()
		for k, n := range synthMidiState.held {
			if n.started {
				continue
			}
			e.playLaneVel(n.lane, n.st, 0, n.vel, n.tag)
			n.started = true
			synthMidiState.held[k] = n
		}
	})
}
