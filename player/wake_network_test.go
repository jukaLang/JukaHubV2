package main

// wake_network_test.go — a stopped JukaHub is not a sleeping device. The wake
// watcher (wake_resume.go) must open the reconnect window and nudge the radio
// only for a real suspend; a process that was starved by a game leaves the
// radio and its connections alone (the report behind these lines showed the
// supplicant wrongly declared missing during a port).

import (
	"testing"
	"time"
)

// drainWakeNudge drops a probe request left by an earlier call, so it is not
// mistaken for the one the test under way asked for.
func drainWakeNudge() {
	for {
		select {
		case <-netProbeNudge:
		default:
			return
		}
	}
}

// drainKeeperKick drops a keeper request left by an earlier call.
func drainKeeperKick() {
	for {
		select {
		case <-wifiKeeperKickCh:
		default:
			return
		}
	}
}

func TestNetWakeNotedStallOnlyAsksForAProbe(t *testing.T) {
	oldMon := netMon
	t.Cleanup(func() { netMon = oldMon })
	netMon = &netMonitor{checked: true, online: true, portal: "https://portal.example"}
	drainWakeNudge()

	netWakeNoted(false)

	if netMon.wake.open || !netMon.wake.at.IsZero() {
		t.Fatalf("a stopped process opened a reconnect window: %+v", netMon.wake)
	}
	if !netMon.online || netMon.portal == "" {
		t.Fatalf("a stopped process changed the verdict: online=%v portal=%q", netMon.online, netMon.portal)
	}
	select {
	case <-netProbeNudge:
	default:
		t.Fatal("a stopped process did not ask for a fresh probe")
	}
}

func TestNetWakeNotedSleepOpensAReconnectWindow(t *testing.T) {
	oldMon := netMon
	t.Cleanup(func() { netMon = oldMon })
	netMon = &netMonitor{checked: true, online: true}
	drainWakeNudge()

	netWakeNoted(true)

	if !netMon.wake.open {
		t.Fatal("a sleep while online did not open the reconnect window")
	}
	if age := time.Since(netMon.wake.at); age < 0 || age > time.Minute {
		t.Fatalf("wake window is anchored %s away", age)
	}
	select {
	case <-netProbeNudge:
	default:
		t.Fatal("a sleep did not ask for a probe")
	}
}

// A device that was offline before it slept has nothing to reconnect to: the
// window stays shut, but the probe is still asked (wake_resume.go).
func TestNetWakeNotedSleepWhileOfflineKeepsWindowShut(t *testing.T) {
	oldMon := netMon
	t.Cleanup(func() { netMon = oldMon })
	netMon = &netMonitor{checked: true, online: false}
	drainWakeNudge()

	netWakeNoted(true)

	if netMon.wake.open {
		t.Fatal("an offline device opened a reconnect window after a sleep")
	}
	select {
	case <-netProbeNudge:
	default:
		t.Fatal("an offline sleep did not ask for a probe")
	}
}

// withWakeNoticeState resets the state wakeNotice touches and restores it.
func withWakeNoticeState(t *testing.T) {
	t.Helper()
	oldMon := netMon
	oldCount := wakes.count.Load()
	oldLast := wakes.last
	oldRunning := wifiResumeRunning.Load()

	wifiResume.mu.Lock()
	oldGen, oldRan, oldActions := wifiResume.gen, wifiResume.ran, wifiResume.actions
	wifiResume.gen, wifiResume.ran, wifiResume.actions = 0, false, nil
	wifiResume.mu.Unlock()
	netMon = &netMonitor{checked: true, online: true}
	drainWakeNudge()
	drainKeeperKick()

	t.Cleanup(func() {
		netMon = oldMon
		wakes.count.Store(oldCount)
		wakes.last = oldLast
		wifiResume.mu.Lock()
		wifiResume.gen, wifiResume.ran, wifiResume.actions = oldGen, oldRan, oldActions
		wifiResume.mu.Unlock()
		wifiResumeRunning.Store(oldRunning)
		drainWakeNudge()
		drainKeeperKick()
	})
}

// A stopped process wakes the rest of JukaHub (LEDs, Bluetooth, …) but must not
// start the post-sleep radio watcher or the reconnect window.
func TestWakeNoticeStallLeavesTheRadioAlone(t *testing.T) {
	withWakeNoticeState(t)
	before := wakes.count.Load()

	wakeNotice(wakeEvent{At: time.Now(), Slept: 17 * time.Second, Suspend: false})

	if wifiResume.gen != 0 {
		t.Fatalf("a stopped process started the radio watcher (gen %d)", wifiResume.gen)
	}
	if wifiResumeRunning.Load() != 0 {
		t.Fatalf("a stopped process left %d radio watchers running", wifiResumeRunning.Load())
	}
	if netMon.wake.open {
		t.Fatal("a stopped process opened the reconnect window")
	}
	if got := wakes.count.Load(); got != before+1 {
		t.Fatalf("wake count = %d, want %d: a stopped process is still a wake for subscribers", got, before+1)
	}
}

// A real suspend is what the radio watcher and the reconnect window are for.
func TestWakeNoticeSleepStartsTheReconnect(t *testing.T) {
	withWakeNoticeState(t)

	wakeNotice(wakeEvent{At: time.Now(), Slept: 15 * time.Minute, Suspend: true})

	if wifiResume.gen != 1 {
		t.Fatalf("a sleep did not start the radio watcher (gen %d)", wifiResume.gen)
	}
	if !netMon.wake.open {
		t.Fatal("a sleep while online did not open the reconnect window")
	}
}
