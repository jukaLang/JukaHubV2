package main

// fastboot_ui.go — the Settings → General → Fast boot row, and
// `JukaHub fast-boot [status|on|off|keep]` for an SSH shell (fastboot.go).

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"
)

var fastBootUI struct {
	mu    sync.Mutex
	busy  bool
	armAt time.Time
	armOn fastBootStatus
}

func fastBootRowVisible(*Config) bool { return fastBootSupportedFn() }

func fastBootRowValue(*Config) string {
	fastBootUI.mu.Lock()
	busy := fastBootUI.busy
	fastBootUI.mu.Unlock()
	if busy {
		return "Working…"
	}
	switch fastBootCurrent() {
	case fastBootRestart:
		return "Restart to finish"
	case fastBootTrial:
		return "Trial"
	case fastBootOn:
		return "On"
	case fastBootBroken:
		return "Incomplete"
	}
	return "Off"
}

func fastBootRowDetail(*Config) string {
	switch fastBootCurrent() {
	case fastBootRestart:
		return "Installed; A twice restarts"
	case fastBootTrial:
		if !fastBootThisBoot() {
			return "This start took the normal path, so it cannot be kept; it undoes itself"
		}
		return "A twice keeps it. Left alone, it undoes itself two minutes after power-on"
	case fastBootOn:
		if !fastBootThisBoot() {
			return "Installed, but this start took the normal path · A twice removes it"
		}
		return "Starts in about 2.5 s · A twice puts the factory boot back"
	case fastBootBroken:
		return "Removing it did not finish · A twice tries again"
	}
	return "Rewrites the bootloader to start in about 2.5 s instead of 15 · A twice installs a trial"
}

// fastBootRowOpen arms on the first press and acts on a second within four
// seconds.
// fastBootTrialCardOpen offers to keep a trial as soon as Home is up, so the
// two minutes are not spent looking for the setting. Focus starts on "Not
// now": a button held or mashed through the start can only close the card.
// Main thread.
func fastBootTrialCardOpen() {
	if !fastBootSupportedFn() || fastBootCurrent() != fastBootTrial || !fastBootThisBoot() || fastBootTrialLeft() <= 0 {
		return
	}
	// Another card has the screen; the toasts and the setting still say it.
	if recoveryCard.open || onboarding.active || tbxSheet.open {
		return
	}
	recoveryCardShow(recoveryCardSpec{
		title:    "Fast boot works",
		subtitle: "This start used it",
		icon:     "check",
		body:     "Keep it, or do nothing: two minutes after power-on the factory boot is put back and the handheld restarts.",
		options: []recoveryOption{
			{icon: "restore", title: "Not now", detail: "Decide later, within the two minutes",
				run: func(*Config) { recoveryCardClose() }},
			{icon: "check", title: "Keep fast boot", detail: "Settings → General → Fast boot undoes it",
				run: func(*Config) { recoveryCardClose(); fastBootKeepFromCard() }},
		},
		back: func(*Config) { recoveryCardClose() },
	})
}

// fastBootKeepFromCard keeps the trial off the main thread, taking turns with
// the Settings row.
func fastBootKeepFromCard() {
	u := &fastBootUI
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		ShowToast("Fast boot is still working…", ToastKindInfo)
		return
	}
	u.armAt, u.busy = time.Time{}, true
	u.mu.Unlock()
	go func() {
		err := fastBootKeep(context.Background())
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
		if err != nil {
			logWarn("fastboot", "%v", err)
			ShowToast("Fast boot: "+err.Error(), ToastKindError)
			return
		}
		ShowToast("Fast boot kept", ToastKindSuccess)
	}()
}

func fastBootRowOpen(*Config) {
	status := fastBootCurrent()
	if status == fastBootTrial && !fastBootThisBoot() {
		ShowToast("This start took the normal path, so the trial cannot be kept", ToastKindWarning)
		return
	}
	u := &fastBootUI
	u.mu.Lock()
	if u.busy {
		u.mu.Unlock()
		ShowToast("Fast boot is still working…", ToastKindInfo)
		return
	}
	armed := !u.armAt.IsZero() && u.armOn == status && time.Since(u.armAt) <= bootEnvArmWindow
	if !armed {
		u.armAt, u.armOn = time.Now(), status
		u.mu.Unlock()
		var format string
		switch status {
		case fastBootOff:
			format = "Press %s again to rewrite the bootloader and restart (backed up, undoable)"
		case fastBootRestart:
			format = "Press %s again to restart"
		case fastBootTrial:
			format = "Press %s again to keep fast boot"
		default:
			format = "Press %s again to put the factory boot back and restart"
		}
		ShowToast(hintSentence(format, "A", "Set"), ToastKindInfo)
		return
	}
	u.armAt, u.busy = time.Time{}, true
	u.mu.Unlock()
	if status == fastBootOff {
		ShowToast("Installing fast boot. Do not power off", ToastKindWarning)
	}
	go func() {
		var err error
		restart := true
		switch status {
		case fastBootOff:
			err = fastBootInstall(context.Background())
		case fastBootTrial:
			restart = false
			err = fastBootKeep(context.Background())
		case fastBootOn, fastBootBroken:
			err = fastBootRemove(context.Background())
		}
		u.mu.Lock()
		u.busy = false
		u.mu.Unlock()
		switch {
		case err != nil:
			logWarn("fastboot", "%v", err)
			ShowToast("Fast boot: "+err.Error(), ToastKindError)
		case restart:
			devPowerRequest(devPowerReboot)
		default:
			ShowToast("Fast boot kept", ToastKindSuccess)
		}
	}()
}

func handleFastBootCommand(args []string) (handled bool, exitCode int) {
	if len(args) == 0 || args[0] != "fast-boot" {
		return false, 0
	}
	InitLogging()
	op := "status"
	if len(args) > 1 {
		op = args[1]
	}
	var err error
	switch op {
	case "status":
	case "on":
		err = fastBootInstall(context.Background())
	case "off":
		err = fastBootRemove(context.Background())
	case "keep":
		err = fastBootKeep(context.Background())
	default:
		fmt.Fprintln(os.Stderr, "use: JukaHub fast-boot [status|on|off|keep]")
		return true, 2
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "fast-boot: "+err.Error())
		exitCode = 1
	} else if op == "on" || op == "off" {
		fmt.Println("Done. Restart the handheld now.")
	}
	fmt.Println("Fast boot: " + fastBootRowValue(nil))
	return true, exitCode
}
