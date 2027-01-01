//go:build linux

package main

// midi_linux.go — MIDI input through ALSA raw MIDI nodes.
//
// A class-compliant USB MIDI controller shows up as /dev/snd/midiC<card>D<dev>
// (snd-usb-audio + snd-rawmidi). The scanner watches /dev/snd for those nodes,
// opens each one read-only in its own goroutine and feeds the bytes to
// midiParser; unplugging closes the node and the next scan picks it up again
// when it is plugged back in. No libasound or cgo is needed.

import (
	"bufio"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
)

var (
	midiLinuxMu      sync.Mutex
	midiLinuxOpen    = map[string]bool{}
	midiLinuxBackoff = map[string]time.Time{}
	midiLinuxNodeRe  = regexp.MustCompile(`^midiC(\d+)D(\d+)$`)
	midiLinuxCardRe  = regexp.MustCompile(`^\s*(\d+)\s+\[([^\]]+)\]\s*:\s*(.*)$`)
)

func midiPlatformRun() {
	for {
		midiLinuxScan()
		time.Sleep(1500 * time.Millisecond)
	}
}

func midiLinuxScan() {
	entries, err := os.ReadDir("/dev/snd")
	if err != nil {
		return
	}
	cards := midiLinuxCards()
	now := time.Now()
	for _, ent := range entries {
		m := midiLinuxNodeRe.FindStringSubmatch(ent.Name())
		if m == nil {
			continue
		}
		card, _ := strconv.Atoi(m[1])
		path := filepath.Join("/dev/snd", ent.Name())
		midiLinuxMu.Lock()
		if midiLinuxOpen[path] {
			midiLinuxMu.Unlock()
			continue
		}
		if until, ok := midiLinuxBackoff[path]; ok && now.Before(until) {
			midiLinuxMu.Unlock()
			continue
		}
		midiLinuxOpen[path] = true
		midiLinuxMu.Unlock()
		name := cards[card]
		if name == "" {
			name = "MIDI " + ent.Name()
		}
		go midiLinuxRead(path, name)
	}
}

// midiLinuxRead owns one raw MIDI node until it errors or is unplugged.
func midiLinuxRead(path, name string) {
	f, err := os.OpenFile(path, os.O_RDONLY, 0)
	if err != nil {
		midiLinuxMu.Lock()
		delete(midiLinuxOpen, path)
		midiLinuxMu.Unlock()
		return
	}
	id := midiRegisterDevice(name)
	defer func() {
		f.Close()
		midiUnregisterDevice(id)
		synthMidiDeviceLost(id)
		midiLinuxMu.Lock()
		delete(midiLinuxOpen, path)
		midiLinuxBackoff[path] = time.Now().Add(3 * time.Second)
		midiLinuxMu.Unlock()
	}()
	var p midiParser
	buf := make([]byte, 256)
	for {
		n, err := f.Read(buf)
		if n > 0 {
			p.feed(buf[:n], func(ev midiEvent) {
				ev.device = id
				midiDispatch(ev)
			})
		}
		if err != nil {
			if err == io.EOF {
				return
			}
			return
		}
		if n == 0 {
			time.Sleep(10 * time.Millisecond)
		}
	}
}

// midiLinuxCards maps ALSA card numbers to their human names from
// /proc/asound/cards ("1 [MPKmini2]: USB-Audio - MPK mini 2" -> "MPK mini 2").
func midiLinuxCards() map[int]string {
	out := map[int]string{}
	f, err := os.Open("/proc/asound/cards")
	if err != nil {
		return out
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		m := midiLinuxCardRe.FindStringSubmatch(sc.Text())
		if m == nil {
			continue
		}
		n, _ := strconv.Atoi(m[1])
		desc := strings.TrimSpace(m[3])
		if i := strings.LastIndex(desc, " - "); i >= 0 {
			desc = strings.TrimSpace(desc[i+3:])
		}
		if desc == "" {
			desc = strings.TrimSpace(m[2])
		}
		out[n] = desc
	}
	return out
}
