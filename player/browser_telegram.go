package main

// browser_telegram.go — Telegram in the built-in browser.
//
// Two things make Telegram work well here:
//
//   - t.me preview pages put their "View in Telegram" button behind a tg:
//     link (tg:resolve?domain=name, tg://resolve?domain=name, tg:join?invite=…).
//     That is not a web page, so the browser hands it to the Telegram screen,
//     which can open the username or the invite directly.
//   - Telegram's web app (web.telegram.org, in its /a, /k and /z versions)
//     tests for a full browser and shows "Your browser is not supported".
//     Loading it would only show that page, so the browser shows a card that
//     offers Telegram on this device (and, on a PC, the desktop browser).

import (
	"net/url"
	"strings"
)

// browserTelegramHref reports whether href is a Telegram app link rather
// than a web page.
func browserTelegramHref(href string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(href)), "tg:")
}

// browserOpenTelegramHref opens a tg: link on the Telegram screen. It reports
// whether the link was a Telegram link at all, so the caller keeps its normal
// "cannot open" message for every other scheme.
func browserOpenTelegramHref(config *Config, href string) bool {
	if !browserTelegramHref(href) {
		return false
	}
	if _, _, ok := parseTelegramTarget(href); !ok {
		showToast("That Telegram link cannot be opened here", ToastInfo())
		return true
	}
	PlayActivateSound()
	telegramOpenScreen(config)
	telegramJoinAsync(config, href)
	return true
}

// browserTelegramWebHost reports whether host serves Telegram's web app.
func browserTelegramWebHost(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), "."))
	switch host {
	case "web.telegram.org", "webz.telegram.org":
		return true
	}
	return false
}

// brwTelegramWebCard recognizes Telegram's web app and returns the card that
// replaces its "browser not supported" page. Telegram Web needs a WebSocket,
// WebCrypto and decompression APIs this reader does not have, so the page
// can never get past its own test.
func brwTelegramWebCard(requested string, landed *url.URL) (brwFailure, bool) {
	if landed == nil || !browserTelegramWebHost(landed.Hostname()) {
		return brwFailure{}, false
	}
	f := brwNewFailure(brwFailTelegram, requested, "")
	if strings.TrimSpace(f.URL) == "" {
		f.URL = landed.String()
	}
	f.Host = landed.Hostname()
	f.Title = "Telegram Web needs a full browser"
	if brwHasDesktopBrowser() {
		f.Detail = "Open it in your web browser, or use Telegram on this device."
	} else {
		f.Detail = "Open Telegram on this device instead."
	}
	return f, true
}

var (
	brwTelegramButtons        = []brwCardButton{{action: brwActTelegram, label: "Open Telegram", icon: "chat"}}
	brwTelegramButtonsDesktop = []brwCardButton{
		{action: brwActWallBrowser, label: "Open in web browser", icon: "link"},
		{action: brwActTelegram, label: "Open Telegram", icon: "chat"},
	}
)

// brwTelegramWebButtons are the Telegram Web card's buttons.
func brwTelegramWebButtons() []brwCardButton {
	if brwHasDesktopBrowser() {
		return brwTelegramButtonsDesktop
	}
	return brwTelegramButtons
}
