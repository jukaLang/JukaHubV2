package main

import (
	"errors"
	"testing"
	"time"
)

func TestWakeRampCurve(t *testing.T) {
	// Endpoints and clamping.
	if got := wakeRampRaw(50, 200, 0); got != 50 {
		t.Errorf("t=0 raw = %d, want 50", got)
	}
	if got := wakeRampRaw(50, 200, -0.5); got != 50 {
		t.Errorf("t<0 raw = %d, want 50", got)
	}
	if got := wakeRampRaw(50, 200, 1); got != 200 {
		t.Errorf("t=1 raw = %d, want 200", got)
	}
	if got := wakeRampRaw(50, 200, 2); got != 200 {
		t.Errorf("t>1 raw = %d, want 200", got)
	}
	// Ease-out: the half-way point is well past the linear middle.
	mid := wakeRampRaw(50, 200, 0.5)
	linear := 125
	if mid <= linear {
		t.Errorf("ease-out midpoint raw = %d, want above %d", mid, linear)
	}
	// Monotonic and bounded.
	prev := 50
	for i := 1; i <= 20; i++ {
		got := wakeRampRaw(50, 200, float64(i)/20)
		if got < prev || got > 200 {
			t.Fatalf("raw at t=%.2f = %d, not between %d and 200", float64(i)/20, got, prev)
		}
		prev = got
	}
}

func TestWakeRampStartRaw(t *testing.T) {
	cases := []struct{ target, want int }{
		{0, 0},
		{1, 0},
		{2, 1},
		{4, 1},
		{220, 55},
		{100, 25},
	}
	for _, c := range cases {
		if got := wakeRampStartRaw(c.target); got != c.want {
			t.Errorf("wakeRampStartRaw(%d) = %d, want %d", c.target, got, c.want)
		}
	}
}

func TestWakeRampEnabled(t *testing.T) {
	if !wakeRampEnabled(nil) {
		t.Fatal("a nil config means the fade is on by default")
	}
	c := &Config{}
	if !wakeRampEnabled(c) {
		t.Fatal("missing key must default to on")
	}
	setStoreBool(c, wakeRampKey, false)
	if wakeRampEnabled(c) {
		t.Fatal("stored off must switch the fade off")
	}
	setStoreBool(c, wakeRampKey, true)
	if !wakeRampEnabled(c) {
		t.Fatal("stored on must switch the fade on")
	}
}

func TestWakeRampRow(t *testing.T) {
	r := wakeRampRow()
	if r.ID != "wakeBrightnessRamp" || r.Label != "Gentle wake" || r.Kind != setKindToggle {
		t.Fatalf("row = %q %q kind %v", r.ID, r.Label, r.Kind)
	}
	if r.Get == nil || r.Set == nil {
		t.Fatal("row needs Get and Set")
	}
	c := &Config{}
	r.Set(c, false)
	if r.Get(c) {
		t.Fatal("Set(false) did not store off")
	}
	r.Set(c, true)
	if !r.Get(c) {
		t.Fatal("Set(true) did not store on")
	}
}

// withWakeRampFake installs a fake clock and writer for the fade state and
// restores the globals after the test.
func withWakeRampFake(t *testing.T, cfg *Config) (*time.Time, *[]int, *wakeRampState) {
	t.Helper()
	oldNow, oldWrite, oldCfg := wakeRampNow, wakeRampWrite, appConfig
	now := time.Unix(1000, 0)
	written := []int{}
	appConfig = cfg
	wakeRampNow = func() time.Time { return now }
	wakeRampWrite = func(sysfs bool, raw int) error {
		written = append(written, raw)
		return nil
	}
	t.Cleanup(func() {
		wakeRampCancel()
		wakeRampNow, wakeRampWrite, appConfig = oldNow, oldWrite, oldCfg
	})
	return &now, &written, &wakeRamp
}

func TestWakeRampFade(t *testing.T) {
	now, written, _ := withWakeRampFake(t, &Config{})
	wakeRampBegin(false, 200)
	if len(*written) != 1 || (*written)[0] != 50 {
		t.Fatalf("begin writes %v, want [50]", *written)
	}
	if !wakeRampActive() {
		t.Fatal("fade must be active after begin")
	}
	*now = now.Add(wakeRampDuration / 2)
	wakeRampTick()
	if len(*written) != 2 {
		t.Fatalf("mid-fade wrote %v, want a second step", *written)
	}
	mid := (*written)[1]
	if mid <= 50 || mid >= 200 {
		t.Fatalf("mid-fade raw = %d, want between 50 and 200", mid)
	}
	*now = now.Add(wakeRampDuration / 2)
	wakeRampTick()
	if len(*written) != 3 || (*written)[2] != 200 {
		t.Fatalf("end writes %v, want final 200", *written)
	}
	if wakeRampActive() {
		t.Fatal("fade must end at the target")
	}
	wakeRampTick()
	if len(*written) != 3 {
		t.Fatalf("tick after the end wrote %v", *written)
	}
}

func TestWakeRampCancelAndFinish(t *testing.T) {
	now, written, _ := withWakeRampFake(t, &Config{})
	wakeRampBegin(false, 200)
	wakeRampCancel()
	if wakeRampActive() {
		t.Fatal("cancel must end the fade")
	}
	*now = now.Add(wakeRampDuration)
	wakeRampTick()
	if len(*written) != 1 {
		t.Fatalf("tick after cancel wrote %v", *written)
	}
	// Finish writes the target once and clears the fade.
	wakeRampBegin(true, 160)
	wakeRampFinishNow()
	if wakeRampActive() {
		t.Fatal("finish must clear the fade")
	}
	if got := *written; len(got) != 3 || got[1] != 40 || got[2] != 160 {
		t.Fatalf("writes = %v, want start 40 then finish at the target 160", got)
	}
	wakeRampFinishNow()
	if got := *written; len(got) != 3 {
		t.Fatalf("second finish wrote more: %v", got)
	}
}

func TestWakeRampOffAndErrors(t *testing.T) {
	cfg := &Config{}
	setStoreBool(cfg, wakeRampKey, false)
	_, written, _ := withWakeRampFake(t, cfg)
	wakeRampBegin(false, 200)
	if wakeRampActive() || len(*written) != 0 {
		t.Fatalf("switched off must not fade: active=%v writes=%v", wakeRampActive(), *written)
	}

	// A failed first write ends the fade at once.
	cfg2 := &Config{}
	now, written2, _ := withWakeRampFake(t, cfg2)
	*now = time.Unix(1000, 0)
	oldWrite := wakeRampWrite
	wakeRampWrite = func(bool, int) error { return errors.New("no backlight") }
	defer func() { wakeRampWrite = oldWrite }()
	wakeRampBegin(false, 200)
	if wakeRampActive() {
		t.Fatal("a failed start write must not leave the fade active")
	}
	if len(*written2) != 0 {
		t.Fatalf("failed writer recorded %v", *written2)
	}
}
