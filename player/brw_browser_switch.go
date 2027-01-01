package main

// brw_browser_switch.go — the easy switch between the official built-in
// browser and the WPE browser (wpebrowser.go).
//
// The Browser's Select menu has the switch as its first list row: with WPE
// installed it opens WPE on the page on screen and makes WPE the default
// browser; while WPE is the default it puts Official back. Without WPE on a
// handheld it offers the download question. Settings → Browser →
// "Default browser" holds the same choice, and the browser open paths
// (openBrowserHome, openBrowserAtURLAs, browserOpenURL) follow it.

import (
	"strings"
)

const (
	brwBrowserKey      = "browserDefault"
	brwBrowserOfficial = "official"
	brwBrowserWPE      = "wpe"
)

// brwDefaultBrowserChoice is the stored default browser: "wpe" or "official".
func brwDefaultBrowserChoice(c *Config) string {
	if strings.EqualFold(brwSetting(c, brwBrowserKey), brwBrowserWPE) {
		return brwBrowserWPE
	}
	return brwBrowserOfficial
}

// brwDefaultBrowserActive is the browser in force now. A removed or missing
// WPE falls back to the official browser.
func brwDefaultBrowserActive(c *Config) string {
	if brwDefaultBrowserChoice(c) == brwBrowserWPE && wpeBrowserInstalled() {
		return brwBrowserWPE
	}
	return brwBrowserOfficial
}

// brwDefaultBrowserIsWPE reports whether opens should go to WPE now.
func brwDefaultBrowserIsWPE(c *Config) bool {
	return brwDefaultBrowserActive(c) == brwBrowserWPE
}

// brwSetDefaultBrowser stores the choice (callers save the user config).
func brwSetDefaultBrowser(c *Config, id string) {
	if strings.EqualFold(strings.TrimSpace(id), brwBrowserWPE) {
		id = brwBrowserWPE
	} else {
		id = brwBrowserOfficial
	}
	brwStore(c, brwBrowserKey, id)
}

// brwDefaultBrowserLabel names the choice for rows and toasts.
func brwDefaultBrowserLabel(id string) string {
	if id == brwBrowserWPE {
		return "WPE browser"
	}
	return "Official (built-in)"
}

// brwDefaultBrowserSettingsRow is Settings → Browser → "Default browser".
func brwDefaultBrowserSettingsRow() setRow {
	return setRow{
		ID:    "defaultBrowser",
		Label: "Default browser",
		Kind:  setKindChoice,
		Detail: func(c *Config) string {
			if !wpeBrowserInstalled() {
				return "Install the WPE browser below to switch; links open the official browser now"
			}
			if brwDefaultBrowserIsWPE(c) {
				return "Links and the Browser app open the WPE browser; switch back here or with WPE browser in Quick Settings"
			}
			return "Links and the Browser app open the official browser; WPE opens from the Browser menu or here"
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: brwBrowserOfficial, Label: "Official (built-in)", Note: "JukaHub's own reader browser"},
				{Value: brwBrowserWPE, Label: "WPE browser", Note: "Full WebKit for pages the reader can't draw"},
			}
		},
		Current: func(c *Config) int {
			if brwDefaultBrowserActive(c) == brwBrowserWPE {
				return 1
			}
			return 0
		},
		Value: func(c *Config) string {
			return brwDefaultBrowserLabel(brwDefaultBrowserActive(c))
		},
		Choose: func(c *Config, value string) {
			if strings.EqualFold(value, brwBrowserWPE) && !wpeBrowserInstalled() {
				ShowToast("Install the WPE browser first — its row is below", ToastKindInfo)
				wpeOfferSwitch(c)
				return
			}
			brwSetDefaultBrowser(c, value)
			ShowToast("Default browser: "+brwDefaultBrowserLabel(brwDefaultBrowserActive(c)), ToastKindInfo)
		},
	}
}

// brwMenuBrowserSwitchItem is the first list row of the Browser's Select
// menu: switch to WPE, back to Official, or get WPE when it is missing.
func brwMenuBrowserSwitchItem(c *Config) brwMenuItem {
	if wpeBrowserInstalled() {
		if brwDefaultBrowserIsWPE(c) {
			return brwMenuItem{Label: "Switch to Official browser", Icon: "browser", Value: "Official"}
		}
		return brwMenuItem{Label: "Switch to WPE browser", Icon: "globe", Value: "WPE"}
	}
	if IsTrimuiDevice() {
		return brwMenuItem{Label: "Get the WPE browser", Icon: "download", Value: "Download"}
	}
	return brwMenuItem{Label: "Switch to WPE browser", Icon: "globe", Value: "Handheld only", Disabled: true}
}

// brwSwitchBrowser runs the menu's switch row. Main thread.
func brwSwitchBrowser(config *Config) {
	if !wpeBrowserInstalled() {
		if IsTrimuiDevice() {
			wpeOfferSwitch(config)
			return
		}
		PlayNavSound()
		ShowToast("The WPE browser is for the handheld", ToastKindInfo)
		return
	}
	if brwDefaultBrowserIsWPE(config) {
		brwSetDefaultBrowser(config, brwBrowserOfficial)
		if config != nil {
			saveUserConfigDebounced(userConfigFromVariables(config))
		}
		PlayActivateSound()
		ShowToast("Default browser: Official (built-in)", ToastKindInfo)
		return
	}
	page := brwInfoPageURL(config)
	if !wpeLaunch(config, page) {
		return
	}
	brwSetDefaultBrowser(config, brwBrowserWPE)
	if config != nil {
		saveUserConfigDebounced(userConfigFromVariables(config))
	}
	ShowToast("WPE browser opened · default browser: WPE", ToastKindInfo)
}
