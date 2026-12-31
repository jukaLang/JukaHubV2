package main

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// sleepRadioFixture makes the sleep's station operations observable without
// changing any real interface or process on the test machine.
type sleepRadioFixture struct {
	t          *testing.T
	marker     string
	linkUp     bool
	supplicant bool
	radioOn    bool
	failBlock  bool
	failStart  int
	failRead   bool
	failDown   bool
	failStop   bool
	events     []string
}

func (f *sleepRadioFixture) ops() powerSleepRadioOps {
	marked := func() {
		f.t.Helper()
		if _, err := os.Stat(f.marker); err != nil {
			f.t.Fatalf("station changed before its undo marker: %v", err)
		}
	}
	return powerSleepRadioOps{
		linkUp: func(string) (bool, error) {
			if f.failRead {
				return false, errors.New("IFF_UP unreadable")
			}
			return f.linkUp, nil
		},
		supplicantRunning: func(string) bool { return f.supplicant },
		setLink: func(_ string, up bool) error {
			marked()
			if up {
				f.events = append(f.events, "link up")
			} else {
				f.events = append(f.events, "link down")
				if f.failDown {
					return errors.New("link refused")
				}
			}
			f.linkUp = up
			return nil
		},
		stopSupplicant: func(string) error {
			marked()
			f.events = append(f.events, "client stop")
			if f.failStop {
				return errors.New("client refused SIGTERM")
			}
			f.supplicant = false
			return nil
		},
		startSupplicant: func(string) error {
			marked()
			f.events = append(f.events, "client start")
			if f.failStart > 0 {
				f.failStart--
				return errors.New("start failed")
			}
			f.supplicant = true
			return nil
		},
		setRadio: func(on bool) error {
			marked()
			if on {
				f.events = append(f.events, "radio on")
			} else {
				f.events = append(f.events, "radio off")
			}
			f.radioOn = on
			if !on && f.failBlock {
				return errors.New("partial rfkill failure")
			}
			return nil
		},
	}
}

func TestSleepRadioQuiescesAndRestoresStockStation(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, linkUp: true, supplicant: true, radioOn: true}
	changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops())
	if err != nil || !changed || f.linkUp || f.supplicant || f.radioOn {
		t.Fatalf("station did not quiesce: changed=%v err=%v link=%v client=%v radio=%v", changed, err, f.linkUp, f.supplicant, f.radioOn)
	}
	if got := powerSleepRadioMarkerState(mustReadSleepRadioMarker(t, marker)); got != (powerSleepRadioState{"wlan0", true, true}) {
		t.Fatalf("undo marker = %+v, want the original link and client", got)
	}
	restored, err := powerSleepRadioOnAt(marker, f.ops())
	if err != nil || !restored || !f.linkUp || !f.supplicant || !f.radioOn {
		t.Fatalf("station did not restore: restored=%v err=%v link=%v client=%v radio=%v", restored, err, f.linkUp, f.supplicant, f.radioOn)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("completed restoration left its marker: %v", err)
	}
	want := []string{"link down", "client stop", "radio off", "radio on", "link up", "client start"}
	if !reflect.DeepEqual(f.events, want) {
		t.Fatalf("station sequence = %v, want %v", f.events, want)
	}
}

func TestSleepRadioLeavesInitiallyDownStationDown(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, radioOn: true}
	if changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops()); err != nil || !changed {
		t.Fatalf("radio block: changed=%v err=%v", changed, err)
	}
	if restored, err := powerSleepRadioOnAt(marker, f.ops()); err != nil || !restored {
		t.Fatalf("radio restore: restored=%v err=%v", restored, err)
	}
	if f.linkUp || f.supplicant {
		t.Fatal("the wake raised a link or started a client that was down before sleep")
	}
	want := []string{"radio off", "radio on"}
	if !reflect.DeepEqual(f.events, want) {
		t.Fatalf("station sequence = %v, want %v", f.events, want)
	}
}

func TestSleepRadioFailedBlockRollsBackEarlierSteps(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, linkUp: true, supplicant: true, radioOn: true, failBlock: true}
	changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops())
	if changed || err == nil {
		t.Fatalf("partial rfkill failure: changed=%v err=%v", changed, err)
	}
	if !f.linkUp || !f.supplicant || !f.radioOn {
		t.Fatal("failed radio block left the original station down")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("successful rollback left its marker: %v", err)
	}
}

func TestSleepRadioLinkReadFailureFallsBackToLegacyUndo(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, linkUp: true, supplicant: true, radioOn: true, failRead: true}
	changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops())
	if !changed || err == nil {
		t.Fatalf("unreadable link: changed=%v err=%v", changed, err)
	}
	if got := string(mustReadSleepRadioMarker(t, marker)); got != "1\n" {
		t.Fatalf("unreadable link marker = %q, want legacy rfkill undo", got)
	}
	if restored, err := powerSleepRadioOnAt(marker, f.ops()); err != nil || !restored {
		t.Fatalf("restore after unreadable link: restored=%v err=%v", restored, err)
	}
	if !f.linkUp || !f.supplicant || !f.radioOn {
		t.Fatal("link-read fallback changed the original station state")
	}
	want := []string{"radio off", "radio on"}
	if !reflect.DeepEqual(f.events, want) {
		t.Fatalf("link-read fallback sequence = %v, want %v", f.events, want)
	}
}

func TestSleepRadioPartialShutdownStillRestoresOriginalState(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, linkUp: true, supplicant: true, radioOn: true, failDown: true, failStop: true}
	changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops())
	if !changed || err == nil {
		t.Fatalf("partial shutdown: changed=%v err=%v", changed, err)
	}
	if restored, err := powerSleepRadioOnAt(marker, f.ops()); err != nil || !restored {
		t.Fatalf("restore after partial shutdown: restored=%v err=%v", restored, err)
	}
	if !f.linkUp || !f.supplicant || !f.radioOn {
		t.Fatal("partial shutdown left the original station state unrestored")
	}
}

func TestSleepRadioKeepsEarlierUndoMarker(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	original := (powerSleepRadioState{iface: "wlan0", linkUp: true, supplicant: true}).marker()
	if err := os.WriteFile(marker, original, 0o600); err != nil {
		t.Fatal(err)
	}
	f := &sleepRadioFixture{t: t, marker: marker, radioOn: true}
	if changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops()); err != nil || changed {
		t.Fatalf("second switch overwrote first undo: changed=%v err=%v", changed, err)
	}
	if got := mustReadSleepRadioMarker(t, marker); !reflect.DeepEqual(got, original) || len(f.events) != 0 {
		t.Fatalf("existing undo changed: marker=%q events=%v", got, f.events)
	}
}

func TestSleepRadioRestorationRetriesFailedClientStart(t *testing.T) {
	marker := filepath.Join(t.TempDir(), "wifi-off")
	f := &sleepRadioFixture{t: t, marker: marker, linkUp: true, supplicant: true, radioOn: true, failStart: 1}
	if changed, err := powerSleepRadioOffAt(marker, "wlan0", f.ops()); err != nil || !changed {
		t.Fatalf("station quiesce: changed=%v err=%v", changed, err)
	}
	if restored, err := powerSleepRadioOnAt(marker, f.ops()); restored || err == nil {
		t.Fatalf("first restoration: restored=%v err=%v", restored, err)
	}
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("failed restoration lost its retry marker: %v", err)
	}
	if restored, err := powerSleepRadioOnAt(marker, f.ops()); err != nil || !restored || !f.supplicant {
		t.Fatalf("retried restoration: restored=%v err=%v client=%v", restored, err, f.supplicant)
	}
}

func TestSleepRadioLegacyAndDamagedMarkerNeverRaiseUnknownLink(t *testing.T) {
	for _, markerText := range []string{"1\n", "2\neth0;touch /tmp/bad\ntrue\ntrue\n"} {
		marker := filepath.Join(t.TempDir(), "wifi-off")
		if err := os.WriteFile(marker, []byte(markerText), 0o600); err != nil {
			t.Fatal(err)
		}
		f := &sleepRadioFixture{t: t, marker: marker}
		if restored, err := powerSleepRadioOnAt(marker, f.ops()); err != nil || !restored || !f.radioOn {
			t.Fatalf("legacy/damaged marker %q: restored=%v err=%v", markerText, restored, err)
		}
		if len(f.events) != 1 || f.events[0] != "radio on" {
			t.Fatalf("legacy/damaged marker %q changed a link or client: %v", markerText, f.events)
		}
	}
}

func TestWiFiKeeperLeavesSleepQuiesceAlone(t *testing.T) {
	wasActive := powerSleep.active.Load()
	defer powerSleep.active.Store(wasActive)
	powerSleep.active.Store(true)
	if !wifiKeeperYield() {
		t.Fatal("the keeper would act while sleep owns the station")
	}
	k := wifiKeeperState{missingSince: time.Now().Add(-time.Hour)}
	if wait := k.step(time.Now()); wait != wifiKeeperBusyPoll || k.starts != 0 {
		t.Fatalf("keeper acted during sleep: wait=%v starts=%d", wait, k.starts)
	}
}

func mustReadSleepRadioMarker(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
