//go:build linux

package main

// multiplayer_pad_linux.go — virtual gamepads for remote Multiplayer seats.
//
// When a local-multiplayer room's host starts a game, every friend who took a
// P2–P4 seat gets an Xbox-style pad through /dev/uinput. The emulator sees an
// ordinary local joystick, so button and stick states arriving over the room
// API drive it at 30 Hz. All buttons are released and the devices removed when
// the game ends or the room closes.

import (
	"errors"
	"os"
	"strconv"
	"sync"
	"syscall"
	"time"
)

const (
	multiplayerAbsInfoSize = 24

	mpBtnThumbL = 0x13d
	mpBtnThumbR = 0x13e
)

var (
	// UI_SET_ABSBIT = _IOW('U', 102, int), UI_ABS_SETUP = _IOW('U', 4,
	// struct uinput_abs_setup).
	multiplayerUISetAbsBit = evdevIOC(evdevIOCWrite, 'U', 102, 4)
	multiplayerUIAbsSetup  = evdevIOC(evdevIOCWrite, 'U', 4, 4+multiplayerAbsInfoSize)
)

var multiplayerPadCodes = []uint16{
	evdevBtnSouth, evdevBtnEast, evdevBtnNorth, evdevBtnWest,
	evdevBtnSelect, evdevBtnStart, mpBtnThumbL, mpBtnThumbR,
	evdevBtnTL, evdevBtnTR, evdevBtnMode,
}

// multiplayerSDLToEvdev maps SDL controller button indices to Linux key codes.
var multiplayerSDLToEvdev = [15]uint16{
	0:  evdevBtnSouth,  // A
	1:  evdevBtnEast,   // B
	2:  evdevBtnNorth,  // X
	3:  evdevBtnWest,   // Y
	4:  evdevBtnSelect, // Back
	5:  evdevBtnMode,   // Guide
	6:  evdevBtnStart,  // Start
	7:  mpBtnThumbL,
	8:  mpBtnThumbR,
	9:  evdevBtnTL, // L1
	10: evdevBtnTR, // R1
}

type multiplayerVirtualPad struct {
	fd      int
	port    int
	buttons uint32
	hatX    int32
	hatY    int32
	axes    [4]int16
	buf     []byte
}

func multiplayerAbsSetupBytes(code uint16, min, max int32) []byte {
	b := make([]byte, 4+multiplayerAbsInfoSize)
	b[0], b[1] = byte(code), byte(code>>8)
	// input_absinfo: value, minimum, maximum, fuzz, flat, resolution.
	put := func(off int, v int32) {
		b[off] = byte(v)
		b[off+1] = byte(v >> 8)
		b[off+2] = byte(v >> 16)
		b[off+3] = byte(v >> 24)
	}
	put(4, 0)
	put(8, min)
	put(12, max)
	return b
}

func multiplayerOpenPad(port int) (*multiplayerVirtualPad, error) {
	fd := -1
	for _, path := range mbridgeUinputPaths {
		if f, err := syscall.Open(path, syscall.O_WRONLY|syscall.O_NONBLOCK|syscall.O_CLOEXEC, 0); err == nil {
			fd = f
			break
		}
	}
	if fd < 0 {
		return nil, errors.New("/dev/uinput is unavailable")
	}
	fail := func(err error) (*multiplayerVirtualPad, error) {
		_ = syscall.Close(fd)
		return nil, err
	}
	steps := []struct {
		req uint32
		arg uintptr
	}{
		{evdevUISetEvBit, evdevEvKey},
		{evdevUISetEvBit, evdevEvAbs},
	}
	for _, st := range steps {
		if err := mbridgeIoctl(fd, st.req, st.arg); err != nil {
			return fail(err)
		}
	}
	for _, code := range multiplayerPadCodes {
		if err := mbridgeIoctl(fd, evdevUISetKeyBit, uintptr(code)); err != nil {
			return fail(err)
		}
	}
	axes := []struct {
		code     uint16
		min, max int32
	}{
		{evdevAbsX, -32768, 32767},
		{evdevAbsY, -32768, 32767},
		{evdevAbsRX, -32768, 32767},
		{evdevAbsRY, -32768, 32767},
		{evdevAbsHat0X, -1, 1},
		{evdevAbsHat0Y, -1, 1},
	}
	for _, ax := range axes {
		if err := mbridgeIoctl(fd, multiplayerUISetAbsBit, uintptr(ax.code)); err != nil {
			return fail(err)
		}
	}
	name := "JukaHub Multiplayer P" + strconv.Itoa(port)
	if err := mbridgeIoctlBuf(fd, evdevUIDevSetup, evdevSetupBytes(name, evdevBusVirtual, 0x045e, 0x028e, 1)); err != nil {
		return fail(err)
	}
	for _, ax := range axes {
		if err := mbridgeIoctlBuf(fd, multiplayerUIAbsSetup, multiplayerAbsSetupBytes(ax.code, ax.min, ax.max)); err != nil {
			return fail(err)
		}
	}
	if err := mbridgeIoctl(fd, evdevUIDevCreate, 0); err != nil {
		return fail(err)
	}
	return &multiplayerVirtualPad{fd: fd, port: port}, nil
}

func (p *multiplayerVirtualPad) write(evs []evdevEvent) error {
	p.buf = p.buf[:0]
	for _, ev := range evs {
		p.buf = evdevEncode(p.buf, ev)
	}
	for {
		_, err := syscall.Write(p.fd, p.buf)
		if !errors.Is(err, syscall.EINTR) {
			return err
		}
	}
}

// apply sends only the changed keys and axes, followed by one SYN_REPORT.
func (p *multiplayerVirtualPad) apply(pad multiplayerPadState) error {
	var evs []evdevEvent
	for i, code := range multiplayerSDLToEvdev {
		want := uint32(0)
		if pad.Buttons&(1<<uint(i)) != 0 {
			want = 1
		}
		had := uint32(0)
		if p.buttons&(1<<uint(i)) != 0 {
			had = 1
		}
		if want != had {
			evs = append(evs, evdevEvent{Type: evdevEvKey, Code: code, Value: int32(want)})
		}
	}
	p.buttons = pad.Buttons
	var hatX, hatY int32
	if pad.Buttons&(1<<sdlDPadLeft) != 0 {
		hatX = -1
	} else if pad.Buttons&(1<<sdlDPadRight) != 0 {
		hatX = 1
	}
	if pad.Buttons&(1<<sdlDPadUp) != 0 {
		hatY = -1
	} else if pad.Buttons&(1<<sdlDPadDown) != 0 {
		hatY = 1
	}
	if hatX != p.hatX {
		evs = append(evs, evdevEvent{Type: evdevEvAbs, Code: evdevAbsHat0X, Value: hatX})
		p.hatX = hatX
	}
	if hatY != p.hatY {
		evs = append(evs, evdevEvent{Type: evdevEvAbs, Code: evdevAbsHat0Y, Value: hatY})
		p.hatY = hatY
	}
	absCodes := [4]uint16{evdevAbsX, evdevAbsY, evdevAbsRX, evdevAbsRY}
	for i, ax := range pad.Axes {
		if ax != p.axes[i] {
			evs = append(evs, evdevEvent{Type: evdevEvAbs, Code: absCodes[i], Value: int32(ax)})
			p.axes[i] = ax
		}
	}
	if len(evs) == 0 {
		return nil
	}
	evs = append(evs, evdevEvent{Type: evdevEvSyn, Code: evdevSynReport})
	return p.write(evs)
}

func (p *multiplayerVirtualPad) release() {
	_ = p.apply(multiplayerPadState{})
	_ = mbridgeIoctl(p.fd, evdevUIDevDestroy, 0)
	_ = syscall.Close(p.fd)
	p.fd = -1
}

// sdlDPad* are sdl.CONTROLLER_BUTTON_DPAD_* as plain numbers, so the mapping
// stays testable.
const (
	sdlDPadUp    = 11
	sdlDPadDown  = 12
	sdlDPadLeft  = 13
	sdlDPadRight = 14
)

var multiplayerPads struct {
	mu     sync.Mutex
	stop   chan struct{}
	done   chan struct{}
	pads   map[int]*multiplayerVirtualPad
	client *multiplayerClient
	err    string
}

func multiplayerPadsSupported() bool {
	for _, path := range mbridgeUinputPaths {
		if _, err := os.Stat(path); err == nil {
			return true
		}
	}
	return false
}

// multiplayerPadsStart begins feeding virtual pads for a local-multiplayer
// game on this host. It runs while the game owns the screen, off the main loop.
func multiplayerPadsStart(client *multiplayerClient, seats []multiplayerSeat) {
	multiplayerPadsStop()
	if client == nil {
		return
	}
	pads := make(map[int]*multiplayerVirtualPad)
	for _, seat := range seats {
		if seat.Host || seat.Port <= 1 {
			continue
		}
		p, err := multiplayerOpenPad(seat.Port)
		if err != nil {
			ShowToast("Could not make virtual player "+strconv.Itoa(seat.Port)+" pad: "+firstLine(err.Error()), ToastKindWarning)
			continue
		}
		pads[seat.Port] = p
	}
	stop := make(chan struct{})
	done := make(chan struct{})
	multiplayerPads.mu.Lock()
	multiplayerPads.stop, multiplayerPads.done, multiplayerPads.pads, multiplayerPads.client = stop, done, pads, client
	multiplayerPads.mu.Unlock()
	go func() {
		defer close(done)
		t := time.NewTicker(33 * time.Millisecond)
		defer t.Stop()
		failed := make(map[int]bool)
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				remote, err := client.RemotePads()
				if err != nil {
					continue
				}
				// A friend who takes a seat after the game started gets
				// a pad now; games that support hotplug pick it up. Only
				// this goroutine adds to pads, and multiplayerPadsStop
				// waits for it before releasing them.
				for port := range remote {
					if port <= 1 || port > multiplayerMaxSeats || pads[port] != nil || failed[port] {
						continue
					}
					p, err := multiplayerOpenPad(port)
					if err != nil {
						failed[port] = true
						logWarn("multiplayer", "virtual player %d pad: %v", port, err)
						continue
					}
					pads[port] = p
				}
				for port, p := range pads {
					_ = p.apply(remote[port])
				}
			}
		}
	}()
}

func multiplayerPadsStop() {
	multiplayerPads.mu.Lock()
	stop, done := multiplayerPads.stop, multiplayerPads.done
	pads := multiplayerPads.pads
	multiplayerPads.stop, multiplayerPads.done, multiplayerPads.pads, multiplayerPads.client = nil, nil, nil, nil
	multiplayerPads.mu.Unlock()
	if stop != nil {
		close(stop)
		if done != nil {
			<-done
		}
	}
	for _, p := range pads {
		p.release()
	}
}

func init() {
	// Create the remote seats' pads before the emulator starts, so its input
	// driver discovers them at launch.
	gameLaunchRegisterPrepare(func(launcher string, game libraryGame) {
		multiplayerSession.mu.Lock()
		hosting, mode, srv, client := multiplayerSession.hosting, multiplayerSession.snap.Mode, multiplayerSession.server, multiplayerSession.client
		multiplayerSession.mu.Unlock()
		if !hosting || mode != multiplayerModeLocal || srv == nil || client == nil {
			return
		}
		if !multiplayerPadsSupported() {
			ShowToast("This host cannot create virtual pads — use Netplay or locally attached controllers", ToastKindWarning)
			return
		}
		multiplayerPadsStart(client, srv.room.Snapshot().Seats)
	})
	gameLaunchRegisterExited(func(game libraryGame, launcher string, _ time.Duration, _ error) {
		multiplayerPadsStop()
	})
}
