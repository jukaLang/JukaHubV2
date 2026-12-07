package main

import (
	"strings"
	"sync"
)

var sdGuardrailShown bool
var sdGuardrailMu sync.Mutex

func sdGuardrailTick() {
	sdGuardrailMu.Lock()
	if sdGuardrailShown {
		sdGuardrailMu.Unlock()
		return
	}
	sdGuardrailMu.Unlock()
	report := sdHealthCached()
	if len(report.Findings) == 0 {
		sdGuardrailMu.Lock()
		sdGuardrailShown = true
		sdGuardrailMu.Unlock()
		return
	}
	sdGuardrailMu.Lock()
	sdGuardrailShown = true
	sdGuardrailMu.Unlock()
	if onboarding.active || gameScreenSuspended() {
		// defer
		sdGuardrailMu.Lock()
		sdGuardrailShown = false
		sdGuardrailMu.Unlock()
		return
	}
	showToast("SD card: "+strings.Join(report.Findings, "; "), ToastWarn())
}
