package main

import (
	"testing"
	"time"
)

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
