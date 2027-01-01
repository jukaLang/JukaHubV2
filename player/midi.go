package main

// midi.go — MIDI input for the Synth.
//
// A USB MIDI controller (keyboard, pad controller or groovebox) attached to
// the handheld is opened by the platform backend — ALSA raw MIDI on Linux,
// winmm on Windows — and its byte stream is parsed into note, control and
// transport events here. While the Synth page is on screen synth_midi.go
// plays the selected instrument, records into the pattern when Record from
// Play is on, follows the sustain pedal and drives the filter, volume and
// pitch bend; outside the page the events are ignored. The platform files
// are midi_linux.go and midi_windows.go; midi_other.go is the empty fallback.

import (
	"sort"
	"sync"
	"sync/atomic"
	"time"
)

type midiEventKind uint8

const (
	midiEvNoteOff midiEventKind = iota
	midiEvNoteOn
	midiEvAftertouch
	midiEvControl
	midiEvProgram
	midiEvChannelPressure
	midiEvPitchBend
	midiEvClock
	midiEvStart
	midiEvContinue
	midiEvStop
	midiEvActiveSensing
	midiEvReset
)

type midiEvent struct {
	kind    midiEventKind
	device  uint32
	channel int
	data1   int
	data2   int
	value   int // pitch bend in -8192..8191
}

// midiParser turns a MIDI 1.0 byte stream into events. Running status,
// interleaved real-time bytes and SysEx blocks are handled; data bytes with no
// status are dropped.
type midiParser struct {
	status  byte
	data    [2]byte
	have    int
	need    int
	sysSkip int
	inSysex bool
}

func (p *midiParser) feed(b []byte, fn func(midiEvent)) {
	for _, c := range b {
		if c >= 0xF8 {
			// System real-time may sit between any two bytes and never
			// disturbs running status or a SysEx block.
			switch c {
			case 0xF8:
				fn(midiEvent{kind: midiEvClock})
			case 0xFA:
				fn(midiEvent{kind: midiEvStart})
			case 0xFB:
				fn(midiEvent{kind: midiEvContinue})
			case 0xFC:
				fn(midiEvent{kind: midiEvStop})
			case 0xFE:
				fn(midiEvent{kind: midiEvActiveSensing})
			case 0xFF:
				fn(midiEvent{kind: midiEvReset})
			}
			continue
		}
		if p.inSysex {
			if c == 0xF7 {
				p.inSysex = false
			}
			continue
		}
		if c >= 0x80 {
			if c >= 0xF0 {
				// System common cancels running status and its data bytes are
				// skipped: none of it plays a note.
				p.status = 0
				p.have = 0
				p.need = 0
				p.sysSkip = 0
				switch c {
				case 0xF0:
					p.inSysex = true
				case 0xF1, 0xF3:
					p.sysSkip = 1
				case 0xF2:
					p.sysSkip = 2
				}
				continue
			}
			p.status = c
			p.have = 0
			if c&0xF0 == 0xC0 || c&0xF0 == 0xD0 {
				p.need = 1
			} else {
				p.need = 2
			}
			continue
		}
		if p.sysSkip > 0 {
			p.sysSkip--
			continue
		}
		if p.status == 0 {
			continue
		}
		p.data[p.have] = c
		p.have++
		if p.have < p.need {
			continue
		}
		st := p.status
		ch := int(st & 0x0F)
		switch st & 0xF0 {
		case 0x80:
			fn(midiEvent{kind: midiEvNoteOff, channel: ch, data1: int(p.data[0]), data2: int(p.data[1])})
		case 0x90:
			if p.data[1] == 0 {
				fn(midiEvent{kind: midiEvNoteOff, channel: ch, data1: int(p.data[0])})
			} else {
				fn(midiEvent{kind: midiEvNoteOn, channel: ch, data1: int(p.data[0]), data2: int(p.data[1])})
			}
		case 0xA0:
			fn(midiEvent{kind: midiEvAftertouch, channel: ch, data1: int(p.data[0]), data2: int(p.data[1])})
		case 0xB0:
			fn(midiEvent{kind: midiEvControl, channel: ch, data1: int(p.data[0]), data2: int(p.data[1])})
		case 0xC0:
			fn(midiEvent{kind: midiEvProgram, channel: ch, data1: int(p.data[0])})
		case 0xD0:
			fn(midiEvent{kind: midiEvChannelPressure, channel: ch, data1: int(p.data[0])})
		case 0xE0:
			v := int(p.data[0]) | int(p.data[1])<<7
			fn(midiEvent{kind: midiEvPitchBend, channel: ch, value: v - 8192, data1: int(p.data[0]), data2: int(p.data[1])})
		}
		p.have = 0
	}
}

// ── Device registry ──────────────────────────────────────────────────────

var midiDevices struct {
	mu   sync.Mutex
	next uint32
	list map[uint32]string
}

func midiRegisterDevice(name string) uint32 {
	if name == "" {
		name = "MIDI controller"
	}
	midiDevices.mu.Lock()
	if midiDevices.list == nil {
		midiDevices.list = map[uint32]string{}
	}
	midiDevices.next++
	id := midiDevices.next
	midiDevices.list[id] = name
	midiDevices.mu.Unlock()
	logInfo("midi", "input attached: %s", name)
	return id
}

func midiUnregisterDevice(id uint32) {
	midiDevices.mu.Lock()
	name, ok := midiDevices.list[id]
	delete(midiDevices.list, id)
	midiDevices.mu.Unlock()
	if ok {
		logInfo("midi", "input removed: %s", name)
	}
}

// midiDeviceNames is the attached controllers' names, sorted and de-duplicated
// for the page header and the Play card.
func midiDeviceNames() []string {
	midiDevices.mu.Lock()
	seen := make(map[string]bool, len(midiDevices.list))
	out := make([]string, 0, len(midiDevices.list))
	for _, name := range midiDevices.list {
		if !seen[name] {
			seen[name] = true
			out = append(out, name)
		}
	}
	midiDevices.mu.Unlock()
	sort.Strings(out)
	return out
}

// midiLastEvent is the time of the last MIDI byte, so the Synth can keep its
// animation cadence up while a controller is being played.
var midiLastEvent atomic.Int64

func midiDispatch(ev midiEvent) {
	midiLastEvent.Store(time.Now().UnixNano())
	if !synthMidiOnScreen() {
		return
	}
	synthHandleMidi(ev)
}

var midiStartOnce sync.Once

// midiStart begins watching for attached MIDI controllers. It is a no-op
// after the first call and on platforms without a backend.
func midiStart() {
	midiStartOnce.Do(func() { go midiPlatformRun() })
}
