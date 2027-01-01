//go:build windows

package main

// midi_windows.go — MIDI input through winmm's midiIn API.
//
// Windows exposes USB MIDI controllers as winmm input devices. midiInOpen is
// given a function callback that receives MIM_DATA with the message packed in
// dwParam1; the bytes go through the same midiParser as the Linux backend. A
// short poll keeps the open handles in step with devices plugged in or removed
// after startup.

import (
	"fmt"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	midiWinCallbackFunction = 0x00030000
	midiWinMIMData          = 0x3C3
)

var (
	midiWinmmDLL           = windows.NewLazySystemDLL("winmm.dll")
	procMidiInGetNumDevs   = midiWinmmDLL.NewProc("midiInGetNumDevs")
	procMidiInGetDevCapsW  = midiWinmmDLL.NewProc("midiInGetDevCapsW")
	procMidiInOpen         = midiWinmmDLL.NewProc("midiInOpen")
	procMidiInStart        = midiWinmmDLL.NewProc("midiInStart")
	procMidiInStop         = midiWinmmDLL.NewProc("midiInStop")
	procMidiInReset        = midiWinmmDLL.NewProc("midiInReset")
	procMidiInClose        = midiWinmmDLL.NewProc("midiInClose")
	midiWinCallbackAddress = windows.NewCallback(midiWinProc)
)

type midiWinCaps struct {
	wMid           uint16
	wPid           uint16
	vDriverVersion uint32
	szPname        [32]uint16
	dwSupport      uint32
}

type midiWinDevice struct {
	handle uintptr
	id     uint32
	devID  uint32
	name   string
	closed bool
	parser midiParser
	mu     sync.Mutex
}

type midiWinKey struct {
	id   uint32
	name string
}

var (
	midiWinMu       sync.Mutex
	midiWinOpen     = map[midiWinKey]*midiWinDevice{}
	midiWinByHandle = map[uintptr]*midiWinDevice{}
	midiWinWarned   = map[midiWinKey]bool{}
)

func midiPlatformRun() {
	for {
		midiWinScan()
		time.Sleep(1500 * time.Millisecond)
	}
}

func midiWinScan() {
	n := midiWinNumDevs()
	current := make([]midiWinKey, 0, n)
	present := make(map[midiWinKey]bool, n)
	for i := uint32(0); i < n; i++ {
		name, ok := midiWinDeviceName(i)
		if !ok {
			continue
		}
		k := midiWinKey{id: i, name: name}
		current = append(current, k)
		present[k] = true
	}

	midiWinMu.Lock()
	var closing []*midiWinDevice
	for k, dev := range midiWinOpen {
		if present[k] {
			continue
		}
		delete(midiWinOpen, k)
		delete(midiWinByHandle, dev.handle)
		closing = append(closing, dev)
	}
	for k := range midiWinWarned {
		if !present[k] {
			delete(midiWinWarned, k)
		}
	}
	midiWinMu.Unlock()
	for _, dev := range closing {
		midiWinCloseDevice(dev)
	}

	for _, k := range current {
		midiWinMu.Lock()
		_, open := midiWinOpen[k]
		midiWinMu.Unlock()
		if open {
			continue
		}
		dev, err := midiWinOpenDevice(k.id, k.name)
		if err != nil {
			midiWinMu.Lock()
			first := !midiWinWarned[k]
			midiWinWarned[k] = true
			midiWinMu.Unlock()
			if first {
				logWarn("midi", "could not open %s: %v", k.name, err)
			}
			continue
		}
		midiWinMu.Lock()
		midiWinOpen[k] = dev
		midiWinMu.Unlock()
	}
}

func midiWinNumDevs() uint32 {
	r, _, _ := procMidiInGetNumDevs.Call()
	return uint32(r)
}

func midiWinDeviceName(devID uint32) (string, bool) {
	var caps midiWinCaps
	r, _, _ := procMidiInGetDevCapsW.Call(
		uintptr(devID),
		uintptr(unsafe.Pointer(&caps)),
		uintptr(unsafe.Sizeof(caps)),
	)
	if r != 0 {
		return "", false
	}
	name := windows.UTF16ToString(caps.szPname[:])
	if name == "" {
		name = fmt.Sprintf("MIDI device %d", devID+1)
	}
	return name, true
}

func midiWinOpenDevice(devID uint32, name string) (*midiWinDevice, error) {
	var handle uintptr
	r, _, _ := procMidiInOpen.Call(
		uintptr(unsafe.Pointer(&handle)),
		uintptr(devID),
		midiWinCallbackAddress,
		0,
		midiWinCallbackFunction,
	)
	if r != 0 {
		return nil, fmt.Errorf("midiInOpen failed (MMRESULT %d)", r)
	}
	dev := &midiWinDevice{handle: handle, devID: devID, name: name}
	dev.id = midiRegisterDevice(name)
	midiWinMu.Lock()
	midiWinByHandle[handle] = dev
	midiWinMu.Unlock()
	r, _, _ = procMidiInStart.Call(handle)
	if r != 0 {
		midiWinMu.Lock()
		delete(midiWinByHandle, handle)
		midiWinMu.Unlock()
		procMidiInClose.Call(handle)
		midiUnregisterDevice(dev.id)
		return nil, fmt.Errorf("midiInStart failed (MMRESULT %d)", r)
	}
	return dev, nil
}

func midiWinCloseDevice(dev *midiWinDevice) {
	dev.mu.Lock()
	dev.closed = true
	dev.mu.Unlock()
	procMidiInStop.Call(dev.handle)
	procMidiInReset.Call(dev.handle)
	procMidiInClose.Call(dev.handle)
	midiUnregisterDevice(dev.id)
	synthMidiDeviceLost(dev.id)
}

func midiWinProc(hmo, msg, instance, param1, param2 uintptr) uintptr {
	if uint32(msg) != midiWinMIMData {
		return 0
	}
	midiWinMu.Lock()
	dev := midiWinByHandle[hmo]
	midiWinMu.Unlock()
	if dev == nil {
		return 0
	}
	dev.mu.Lock()
	defer dev.mu.Unlock()
	if dev.closed {
		return 0
	}
	status := byte(param1 & 0xFF)
	n := midiWinMessageLen(status)
	var data [3]byte
	data[0] = status
	data[1] = byte(param1 >> 8)
	data[2] = byte(param1 >> 16)
	dev.parser.feed(data[:n], func(ev midiEvent) {
		ev.device = dev.id
		midiDispatch(ev)
	})
	return 0
}

func midiWinMessageLen(status byte) int {
	switch {
	case status >= 0xF8:
		return 1
	case status >= 0xF0:
		switch status {
		case 0xF1, 0xF3:
			return 2
		case 0xF2:
			return 3
		}
		return 1
	case status&0xF0 == 0xC0 || status&0xF0 == 0xD0:
		return 2
	}
	return 3
}
