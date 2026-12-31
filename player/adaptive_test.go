package main

import (
	"testing"
	"time"
)

// A port that runs out of room keeps its pages on the card unless JukaHub
// gives its caches back: JH-K7NKHB's Streets of Rage 4 ran with 29 MB free
// while the hub held its caches, and the kernel stopped the hub for 1m44s.
func TestEvictUnderGameOnlyAtCritical(t *testing.T) {
	for level, want := range map[MemoryPressureLevel]bool{
		MemNormal:   false, // >150 MB free: nothing to give back
		MemWarning:  false, // 80–150 MB: the light clear, not the full one
		MemCritical: true,  // <80 MB: the caches go for the port
	} {
		if got := evictUnderGame(level); got != want {
			t.Fatalf("evictUnderGame(%v) = %v, want %v", level, got, want)
		}
	}
}

// The clear the report needs is one the branch itself runs: Critical clears
// everything under a game, Warning the light clear (the report had 39 s between
// the two, and that is where a trim keeps the first long stop from being
// long), and with the assistant drawing over a paused game only what it never
// draws goes.
func TestEvictUnderGameNowClears(t *testing.T) {
	oldEvictor, oldLive, oldLight := cacheEvictor, gaLink.live.Load(), gameLightEvict
	defer func() {
		cacheEvictor = oldEvictor
		gaLink.live.Store(oldLive)
		gameLightEvict = oldLight
	}()
	gaLink.live.Store(false)
	full, light := 0, 0
	clear := func() { full++ }
	gameLightEvict = func() { light++ }
	cacheEvictor = &cachePressureEvictor{}
	if evictUnderGameNow(MemNormal, 0, clear) || full != 0 || light != 0 {
		t.Fatal("a Normal level cleared the caches under a game")
	}
	if !evictUnderGameNow(MemWarning, 0, clear) || full != 0 || light != 1 {
		t.Fatalf("a Warning level cleared %d full and %d light, want only the light clear", full, light)
	}
	cacheEvictor = &cachePressureEvictor{}
	if !evictUnderGameNow(MemCritical, 0, clear) || full != 1 || light != 1 {
		t.Fatalf("a Critical level cleared %d full and %d light, want one more full clear", full, light)
	}
	cacheEvictor = &cachePressureEvictor{}
	gaLink.live.Store(true)
	if !evictUnderGameNow(MemCritical, 0, clear) || full != 1 || light != 2 {
		t.Fatalf("the assistant's overlay cleared %d full and %d light, want only what it does not draw", full, light)
	}
}

func TestUiBoostPressingFollowsTheRealDeadline(t *testing.T) {
	oldOn, oldLive, oldUntil := uiBoostOn.Load(), uiBoostLive.Load(), uiBoostUntil.Load()
	defer func() {
		uiBoostOn.Store(oldOn)
		uiBoostLive.Store(oldLive)
		uiBoostUntil.Store(oldUntil)
	}()

	now := time.Now()
	until := now.Add(4 * time.Second)
	uiBoostOn.Store(true)
	uiBoostLive.Store(true)
	uiBoostUntil.Store(until.UnixNano())
	nowMS := uint64(now.UnixMilli())

	if !uiBoostPressing(nowMS) {
		t.Fatal("a four-second return boost was treated as expired")
	}
	if !uiBoostPressing(nowMS + 3000) {
		t.Fatal("the boost expired after the old 1.5 s window")
	}
	if uiBoostPressing(nowMS + 4001) {
		t.Fatal("the boost outlived its deadline")
	}
	uiBoostLive.Store(false)
	if uiBoostPressing(nowMS + 100) {
		t.Fatal("a boost that is not live counted as pressing")
	}
	uiBoostLive.Store(true)
	uiBoostUntil.Store(0)
	if uiBoostPressing(nowMS) {
		t.Fatal("an unset deadline counted as pressing")
	}
	uiBoostOn.Store(false)
	uiBoostUntil.Store(until.UnixNano())
	if uiBoostPressing(nowMS) {
		t.Fatal("a boost the setting turned off counted as pressing")
	}
}

func TestLiquidLowPowerCadence(t *testing.T) {
	if got := liquidLowPowerFrameMSFor(DeviceTrimuiSmartProS); got != frameProfileFor(true).Idle {
		t.Fatalf("Smart Pro S water cadence = %d, want the idle cadence %d", got, frameProfileFor(true).Idle)
	}
	for _, model := range []DeviceModel{DeviceTrimuiSmartPro, DeviceTrimuiBrick, DeviceUnknown} {
		if got := liquidLowPowerFrameMSFor(model); got != liquidLowPowerFrameMS {
			t.Errorf("%s water cadence = %d, want %d", model, got, liquidLowPowerFrameMS)
		}
	}
}

func TestFrameProfiles(t *testing.T) {
	handheld := frameProfileFor(true)
	desktop := frameProfileFor(false)
	if handheld.Burst == 0 || handheld.Burst >= handheld.Active {
		t.Fatalf("handheld burst is not faster than active: %+v", handheld)
	}
	if desktop.Active >= handheld.Active {
		t.Fatalf("desktop is not faster than handheld: %+v vs %+v", desktop, handheld)
	}
	if got := handheld.delayFor(FrameRateDeepIdle, false); got != handheld.Deep {
		t.Fatalf("deep delay = %d, want %d", got, handheld.Deep)
	}
	if got := handheld.delayFor(FrameRateActive, true); got != handheld.Idle {
		t.Fatalf("low-power active delay = %d, want %d", got, handheld.Idle)
	}
	if got := handheld.backdropDelay(100, 1, false, true); got != handheld.Burst {
		t.Fatalf("burst backdrop delay = %d, want %d", got, handheld.Burst)
	}
	if got := handheld.backdropDelay(100, 1, true, false); got != handheld.Idle {
		t.Fatalf("low-power backdrop delay = %d, want %d", got, handheld.Idle)
	}
}
