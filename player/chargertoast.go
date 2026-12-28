package main

// chargertoast.go — one short toast when the charger is plugged in or taken
// out (ROADMAP_LOG.md, TortOS): "Charging · 64%" or "Charger removed · 64%",
// so you know the cable took without opening the status bar. The first reading
// after a start only sets the state, so booting on the charger stays quiet.

import "fmt"

// chargerToastState remembers the last cable reading. Render thread only.
var chargerToastState struct {
	have    bool
	cableIn bool
}

// chargerToastStep decides whether one battery reading is a cable change and
// the toast for it. Pure. The first reading (have false) sets the memory
// without a toast; an unchanged reading stays quiet; percent < 0 leaves the
// level out.
func chargerToastStep(have, cableIn bool, percent int, plugged bool) (show bool, message string, nextHave, nextCable bool) {
	if !have {
		return false, "", true, plugged
	}
	if plugged == cableIn {
		return false, "", true, plugged
	}
	if plugged {
		message = "Charging"
	} else {
		message = "Charger removed"
	}
	if percent >= 0 {
		message = fmt.Sprintf("%s · %d%%", message, percent)
	}
	return true, message, true, plugged
}

// chargerToastTick feeds one reading from widgetsTick's once-a-second look.
func chargerToastTick(percent int, cableIn bool) {
	show, message, have, cable := chargerToastStep(chargerToastState.have, chargerToastState.cableIn, percent, cableIn)
	chargerToastState.have, chargerToastState.cableIn = have, cable
	if show {
		if eta := batteryETAChargerToast(); eta != "" {
			message += " · " + eta
		}
		ShowToast(message, ToastKindInfo)
	}
}
