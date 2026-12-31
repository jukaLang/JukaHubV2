package main

import (
	"reflect"
	"testing"
	"time"
)

func TestMBridgeTextEventsTypePhoneText(t *testing.T) {
	// H is shifted, i is a plain letter, and ! is Shift+1: the three shapes
	// the phone's textarea sends. Each key has its own press and release frame.
	want := []evdevEvent{
		{Type: evdevEvKey, Code: evdevKeyLeftShift, Value: 1},
		{Type: evdevEvKey, Code: 35, Value: 1},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: 35, Value: 0},
		{Type: evdevEvKey, Code: evdevKeyLeftShift, Value: 0},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: 23, Value: 1},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: 23, Value: 0},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: evdevKeyLeftShift, Value: 1},
		{Type: evdevEvKey, Code: 2, Value: 1},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: 2, Value: 0},
		{Type: evdevEvKey, Code: evdevKeyLeftShift, Value: 0},
		{Type: evdevEvSyn, Code: evdevSynReport},
	}
	if got := mbridgeTextEvents("Hi!"); !reflect.DeepEqual(got, want) {
		t.Fatalf("Hi! events = %#v\nwant %#v", got, want)
	}
}

func TestMBridgeTextKeyUsesKeyboardRows(t *testing.T) {
	for _, tc := range []struct {
		r    rune
		code uint16
	}{
		{'q', 16}, {'p', 25},
		{'a', 30}, {'l', 38},
		{'z', 44}, {'m', 50},
		{'0', 11}, {'9', 10},
	} {
		code, shift, ok := mbridgeTextKey(tc.r)
		if !ok || shift || code != tc.code {
			t.Errorf("%q = (%d, %v, %v), want code %d without Shift", tc.r, code, shift, ok, tc.code)
		}
	}
	code, shift, ok := mbridgeTextKey('A')
	if !ok || !shift || code != 30 {
		t.Fatalf("A = (%d, %v, %v), want Shift+30", code, shift, ok)
	}
	if events := mbridgeTextEvents("é"); len(events) != 0 {
		t.Fatalf("unsupported text produced %#v; want nothing", events)
	}
}

func TestMBridgeNamedKeyEvents(t *testing.T) {
	events, ok := mbridgeNamedKeyEvents("enter")
	if !ok {
		t.Fatal("enter is not a named key")
	}
	want := []evdevEvent{
		{Type: evdevEvKey, Code: evdevKeyEnter, Value: 1},
		{Type: evdevEvSyn, Code: evdevSynReport},
		{Type: evdevEvKey, Code: evdevKeyEnter, Value: 0},
		{Type: evdevEvSyn, Code: evdevSynReport},
	}
	if !reflect.DeepEqual(events, want) {
		t.Fatalf("enter events = %#v\nwant %#v", events, want)
	}
	if _, ok := mbridgeNamedKeyEvents("a"); ok {
		t.Fatal("a gamepad button was accepted as a Windows key")
	}
}

func TestWineStartTogglesKeyboardWithoutChangingQuitChord(t *testing.T) {
	now := time.Unix(100, 0)
	bridge := mbridgeEngine{p: mbridgeParams{keys: true, keyboardToggle: true}}
	bridge.setOn(true, now)
	events, _ := bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnStart, Value: 1}, now.Add(time.Second), nil)
	if len(events) != 3 || events[0] != (evdevEvent{Type: evdevEvKey, Code: evdevKeyF12, Value: 1}) ||
		events[1] != (evdevEvent{Type: evdevEvSyn, Code: evdevSynReport}) ||
		events[2] != (evdevEvent{Type: evdevEvKey, Code: evdevKeyF12, Value: 0}) {
		t.Fatalf("Start press = %#v; want one F12 tap in separate frames", events)
	}
	events, _ = bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnStart, Value: 1}, now.Add(1050*time.Millisecond), nil)
	if len(events) != 0 {
		t.Fatalf("repeated Start down = %#v; want no second tap", events)
	}
	events, _ = bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnStart, Value: 0}, now.Add(1100*time.Millisecond), nil)
	if len(events) != 0 {
		t.Fatalf("Start release = %#v; F12 was already released", events)
	}

	bridge.setOn(true, now)
	bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnSelect, Value: 1}, now.Add(time.Second), nil)
	events, _ = bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnStart, Value: 1}, now.Add(1100*time.Millisecond), nil)
	if len(events) != 5 || events[0].Code != evdevKeyLeftAlt || events[1].Code != evdevKeyF4 ||
		events[2].Type != evdevEvSyn || events[3].Code != evdevKeyF4 || events[4].Code != evdevKeyLeftAlt {
		t.Fatalf("Select+Start = %#v; want Alt+F4", events)
	}
	for _, event := range events {
		if event.Code == evdevKeyF12 {
			t.Fatalf("Select+Start also sent keyboard toggle: %#v", events)
		}
	}
	bridge.tick(now.Add(3200*time.Millisecond), nil)
	if !bridge.quit {
		t.Fatal("Select+Start held for two seconds did not request quit")
	}
}

func TestWineStartRemainsEnterWithoutVirtualKeyboard(t *testing.T) {
	now := time.Unix(100, 0)
	bridge := mbridgeEngine{p: mbridgeParams{keys: true}}
	bridge.setOn(true, now)
	events, _ := bridge.feed(evdevEvent{Type: evdevEvKey, Code: evdevBtnStart, Value: 1}, now.Add(time.Second), nil)
	if len(events) != 1 || events[0].Code != evdevKeyEnter {
		t.Fatalf("direct Wine Start = %#v; want Enter", events)
	}
}
