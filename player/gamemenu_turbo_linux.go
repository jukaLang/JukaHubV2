//go:build linux

package main

// gamemenu_turbo_linux.go — the pad watcher's half of Turbo keys
// (gamemenu_turbo.go): while the game plays, a button is written down and up
// into the built-in pad's evdev node at the chosen pace.
//
// The watcher already reads the pad beside the game (gameassist_linux.go) and
// holds it open read-write, so the pulses go through the same file: a key
// event for a button, the hat for a D-pad direction, or a trigger axis for
// L2 / R2, each followed by a report. The write comes back to this reader
// too; noteEcho remembers each write and takeEcho drops its echo, so a turbo
// press is never taken for the player's own chord or screenshot press.
//
// The firmware's own reader (trimui_inputd) writes the pad too and may put
// the physical buttons back over a held pulse; turboFollow sees a newer
// release for the turbo key while its pulse is down and writes the press
// again, the way castinput_linux.go reasserts a viewer's held buttons.
//
// The pulses pause while the overlay holds the pad (the game is stopped
// under it) and the watcher's close lets go of a pulse still down, so no
// button is left stuck in the game.

import "time"

const (
	// gaTurboEvery paces the reads while Turbo keys is on: a 20-per-second
	// pulse is 25 ms down and 25 ms up, so the chord watch's 25 ms is too
	// coarse for it.
	gaTurboEvery = 10 * time.Millisecond
	// turboEchoLife is how long a write's echo is waited for: the watcher
	// reads the pad every gaTurboEvery while Turbo keys is on, so an echo is
	// normally there at once; one the pad never sent stops counting after
	// this so it cannot swallow a real press.
	turboEchoLife = 250 * time.Millisecond
)

// turboEcho is one write waiting for its echo from the pad.
type turboEcho struct {
	ev evdevEvent
	at time.Time
}

// turboPad is one watcher's Turbo keys state. The watcher's goroutine owns
// it.
type turboPad struct {
	key    turboKey  // the button being auto-pressed now (turboKeyOff: none)
	down   bool      // the current pulse's press is down
	upAt   time.Time // when the down pulse ends
	next   time.Time // when the next pulse starts
	echoes []turboEcho

	// The pad as it was opened: its keys, whether it has a D-pad hat, and
	// its trigger ranges (zero for a pad whose triggers are buttons).
	keys   []uint64
	hat    bool
	l2, r2 evdevAbsRange
}

// open records the pad's shape for the pulses (gaPadSession.open).
func (t *turboPad) open(fd int, dev evdevDevice) {
	t.keys = dev.Key
	t.hat = evdevHas(dev.Abs, evdevAbsHat0X) && evdevHas(dev.Abs, evdevAbsHat0Y)
	t.l2 = vncPadAxis(fd, evdevAbsZ)
	t.r2 = vncPadAxis(fd, evdevAbsRZ)
}

// reset forgets the pad (gaPadSession.close): the next open reads it again.
func (t *turboPad) reset() { *t = turboPad{} }

// noteEcho remembers one write so its echo can be dropped when it comes back.
func (t *turboPad) noteEcho(ev evdevEvent) {
	now := time.Now()
	keep := t.echoes[:0]
	for _, e := range t.echoes {
		if now.Sub(e.at) < turboEchoLife {
			keep = append(keep, e)
		}
	}
	t.echoes = append(keep, turboEcho{ev: ev, at: now})
}

// takeEcho reports an event that is the echo of one of JukaHub's writes and
// consumes it. Every write has one echo of the same type, code and value, so
// a real press of the same button still counts once the pair is balanced.
func (t *turboPad) takeEcho(ev evdevEvent) bool {
	if ev.Type != evdevEvKey && ev.Type != evdevEvAbs {
		return false
	}
	now := time.Now()
	for i, e := range t.echoes {
		if now.Sub(e.at) >= turboEchoLife {
			continue
		}
		if e.ev.Type == ev.Type && e.ev.Code == ev.Code && e.ev.Value == ev.Value {
			t.echoes = append(t.echoes[:i], t.echoes[i+1:]...)
			return true
		}
	}
	return false
}

// turboEvent is the pad event that presses (down) or releases k: a button
// event, the D-pad's hat axis, or a trigger at the top or bottom of its
// range. ok false when this pad has no such control.
func (s *gaPadSession) turboEvent(k turboKey, down bool) (evdevEvent, bool) {
	key := func(code uint16) (evdevEvent, bool) {
		if !evdevHas(s.turbo.keys, int(code)) {
			return evdevEvent{}, false
		}
		return evdevEvent{Type: evdevEvKey, Code: code, Value: evdevBool(down)}, true
	}
	trigger := func(r evdevAbsRange, axis, btn uint16) (evdevEvent, bool) {
		if r.valid() {
			v := r.min
			if down {
				v = r.max
			}
			return evdevEvent{Type: evdevEvAbs, Code: axis, Value: v}, true
		}
		return key(btn)
	}
	hat := func(axis, neg, pos uint16, dir int32) (evdevEvent, bool) {
		if s.turbo.hat {
			v := int32(0)
			if down {
				v = dir
			}
			return evdevEvent{Type: evdevEvAbs, Code: axis, Value: v}, true
		}
		code := neg
		if dir > 0 {
			code = pos
		}
		return key(code)
	}
	switch k {
	case turboKeyA:
		return key(s.eng.p.codeA)
	case turboKeyB:
		return key(s.eng.p.codeB)
	case turboKeyX:
		return key(s.eng.p.codeX)
	case turboKeyY:
		return key(s.eng.p.codeY)
	case turboKeyL1:
		return key(evdevBtnTL)
	case turboKeyR1:
		return key(evdevBtnTR)
	case turboKeyL2:
		return trigger(s.turbo.l2, evdevAbsZ, gaEvdevBtnTL2)
	case turboKeyR2:
		return trigger(s.turbo.r2, evdevAbsRZ, gaEvdevBtnTR2)
	case turboKeyUp:
		return hat(evdevAbsHat0Y, gaEvdevBtnDpadUp, gaEvdevBtnDpadDown, -1)
	case turboKeyDown:
		return hat(evdevAbsHat0Y, gaEvdevBtnDpadUp, gaEvdevBtnDpadDown, 1)
	case turboKeyLeft:
		return hat(evdevAbsHat0X, gaEvdevBtnDpadLeft, gaEvdevBtnDpadRight, -1)
	case turboKeyRight:
		return hat(evdevAbsHat0X, gaEvdevBtnDpadLeft, gaEvdevBtnDpadRight, 1)
	}
	return evdevEvent{}, false
}

// turboWrite writes one press or release into the pad and notes its echo.
func (s *gaPadSession) turboWrite(k turboKey, down bool) bool {
	ev, ok := s.turboEvent(k, down)
	if !ok {
		return false
	}
	err := s.write([]evdevEvent{ev, {Type: evdevEvSyn, Code: evdevSynReport}})
	if err != nil {
		s.note("Turbo keys could not reach the pad: " + err.Error())
		return false
	}
	s.turbo.noteEcho(ev)
	return true
}

// turboRelease lets go of a pulse still down.
func (s *gaPadSession) turboRelease() {
	if s.turbo.down {
		s.turboWrite(s.turbo.key, false)
		s.turbo.down = false
	}
}

// turboTick advances the auto-press while the game has the pad: one press
// and release at the chosen pace. While the overlay holds the pad the game
// is stopped, so a pulse down is let go and the pace waits.
func (s *gaPadSession) turboTick(now time.Time) {
	want := turboCurrentKey()
	if s.held || want == turboKeyOff {
		s.turboRelease()
		if want == turboKeyOff {
			s.turbo.key = turboKeyOff
		}
		s.turbo.next = time.Time{}
		return
	}
	if want != s.turbo.key {
		s.turboRelease()
		s.turbo.key = want
		s.turbo.next = now
	}
	period := time.Second / time.Duration(turboCurrentHz())
	if s.turbo.down {
		if !now.Before(s.turbo.upAt) {
			s.turboWrite(s.turbo.key, false)
			s.turbo.down = false
		}
		return
	}
	if s.turbo.next.IsZero() {
		s.turbo.next = now
	}
	if now.Before(s.turbo.next) {
		return
	}
	start := s.turbo.next
	if now.Sub(start) >= period {
		// Fell behind (a slow read, the menu just closed): start afresh
		// rather than catching up with a burst of presses.
		start = now
	}
	if !s.turboWrite(s.turbo.key, true) {
		s.turbo.next = now.Add(period)
		return
	}
	s.turbo.down = true
	s.turbo.upAt = start.Add(period / 2)
	s.turbo.next = start.Add(period)
}

// turboFollow puts a down pulse back when a newer event releases it: the
// firmware's pad reader re-sending the physical buttons over JukaHub's
// write. Only the key's own release counts, and only while its pulse is down.
func (s *gaPadSession) turboFollow(ev evdevEvent) {
	if !s.turbo.down || s.turbo.key == turboKeyOff {
		return
	}
	rest, ok := s.turboEvent(s.turbo.key, false)
	if !ok || ev.Type != rest.Type || ev.Code != rest.Code || ev.Value != rest.Value {
		return
	}
	down, ok := s.turboEvent(s.turbo.key, true)
	if !ok || down == rest {
		return
	}
	s.turboWrite(s.turbo.key, true)
}

// turboMaskBitmap clears a Turbo keys key from the pad's held-key bitmap: the
// press is JukaHub's own, not one the chords should see.
func (s *gaPadSession) turboMaskBitmap(bitmap []byte) {
	if !s.turbo.down {
		return
	}
	ev, ok := s.turboEvent(s.turbo.key, true)
	if !ok || ev.Type != evdevEvKey {
		return
	}
	if i := int(ev.Code) / 8; i < len(bitmap) {
		bitmap[i] &^= 1 << (ev.Code % 8)
	}
}

// turboMaskAxis puts a Turbo keys axis back at rest in a value read from the
// pad whole (EVIOCGABS).
func (s *gaPadSession) turboMaskAxis(axis uint16, v int32) int32 {
	if !s.turbo.down {
		return v
	}
	ev, ok := s.turboEvent(s.turbo.key, true)
	if !ok || ev.Type != evdevEvAbs || ev.Code != axis {
		return v
	}
	if rest, ok := s.turboEvent(s.turbo.key, false); ok {
		return rest.Value
	}
	return v
}
