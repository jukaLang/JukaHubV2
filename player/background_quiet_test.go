package main

import (
	"testing"
	"time"
)

func TestBackgroundQuietWindow(t *testing.T) {
	prev := backgroundQuietWindow.Load()
	t.Cleanup(func() { backgroundQuietWindow.Store(prev) })

	c := &Config{}
	c.Variables.Custom = map[string]interface{}{backgroundQuietHoursKey: "22-7"}
	backgroundQuietBind(c)
	at := func(hour int) time.Time {
		return time.Date(2026, 12, 23, hour, 30, 0, 0, time.Local)
	}
	if !backgroundQuietNow(at(23)) || !backgroundQuietNow(at(6)) {
		t.Fatal("22-7 window must hold late at night and before 7")
	}
	if backgroundQuietNow(at(7)) || backgroundQuietNow(at(12)) {
		t.Fatal("22-7 window must not hold from 7 to 22")
	}

	c.Variables.Custom[backgroundQuietHoursKey] = "0-8"
	backgroundQuietBind(c)
	if !backgroundQuietNow(at(7)) || backgroundQuietNow(at(8)) {
		t.Fatal("0-8 window boundaries are wrong")
	}

	c.Variables.Custom[backgroundQuietHoursKey] = ""
	backgroundQuietBind(c)
	if backgroundQuietNow(at(3)) {
		t.Fatal("empty window must leave downloads running")
	}

	c.Variables.Custom[backgroundQuietHoursKey] = "22-7"
	backgroundQuietBind(c)
	if backgroundQuietNow(time.Date(2023, 12, 23, 23, 30, 0, 0, time.UTC)) {
		t.Fatal("an unset clock must not hold downloads")
	}
}

func TestBoxArtMomentRespectsQuietHours(t *testing.T) {
	c := boxArtConditions{
		Enabled: true, Network: true, Online: true, ClockSet: true,
		ClockTrusted: true, Charging: true, Quiet: true,
	}
	if ok, why := boxArtMomentOK(c, true); ok || why != "download quiet hours" {
		t.Fatalf("quiet hours moment = %v (%q), want a quiet-hours pause", ok, why)
	}
	c.Quiet = false
	if ok, why := boxArtMomentOK(c, true); !ok {
		t.Fatalf("without quiet hours, charger moment = false (%q)", why)
	}
}
