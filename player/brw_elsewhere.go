package main

// brw_elsewhere.go — the Browser menu's "take this page elsewhere" row.
//
// JukaHub's built-in browser is the default everywhere (browser.go). When a
// page needs more than it can draw, the Select menu's row hands it on, in the
// row's fixed place: on a PC to the desktop's own web browser, on a handheld
// with the WPE browser installed (wpebrowser.go) to WPE — a real WebKit — and
// on a handheld without it, the address as a full-screen QR code (qrzoom.go),
// so a phone can open it. On that last handheld, Settings → Browser offers to
// download WPE, and so does every page the built-in browser cannot draw.

// brwElsewhereQRTitle heads the handheld's QR card.
const brwElsewhereQRTitle = "Open on your phone"

// brwElsewhereEntry is the row's words, glyph and read-out on this device.
func brwElsewhereEntry() (label, icon, value string) {
	if brwHasDesktopBrowser() {
		return "Open in web browser", "link", ""
	}
	if wpeBrowserInstalled() {
		return "Open in WPE browser", "globe", ""
	}
	return brwElsewhereQRTitle, "phone", "QR code"
}

// brwElsewhereActivate runs the row for the page on screen: the desktop's
// browser opens it on a PC, the WPE browser takes it on a handheld that has
// it, and the QR card shows it on the rest. Main thread.
func brwElsewhereActivate(config *Config) {
	page := brwInfoPageURL(config)
	if page == "" {
		PlayNavSound()
		ShowToast("Open a page first", ToastKindInfo)
		return
	}
	if brwHasDesktopBrowser() {
		if err := openExternalURL(page); err != nil {
			ShowToast("Couldn't open your web browser: "+err.Error(), ToastKindWarning)
			return
		}
		PlayActivateSound()
		ShowToast("Opened in your web browser", ToastKindInfo)
		return
	}
	if wpeBrowserInstalled() {
		PlayActivateSound()
		wpeLaunch(config, page)
		return
	}
	modules := tbxQRModules(page)
	if len(modules) == 0 {
		PlayNavSound()
		ShowToast("This address is too long for a QR code", ToastKindInfo)
		return
	}
	// The caption names the host only: a search address carries what was
	// searched for, and the code itself already holds the whole address.
	qrZoomOpenCardDetail(modules, brwElsewhereQRTitle, "Scan to open "+brwHostOf(page))
}
