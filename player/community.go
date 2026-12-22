package main

// community.go — the in-app community hub: release notes shown after an
// update, the way into Report a bug (bugrep.go), and the anonymous telemetry
// switch.
//
// It is an overlay (like Tools and Quick Settings) rather than a scene so it
// works on every config, including configs that never define an About scene.
// The panel is reachable from Tools → Community & support, and the changelog
// page opens itself once after an update.

import (
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/skip2/go-qrcode"
	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

type communityPage int

const (
	communityPageHome communityPage = iota
	communityPageChangelog
	communityPageBIOSDoctor
	communityPageROMAudit
	communityPageJournal
	communityPageSteamAch
	communityPagePluginMarket
	communityPageOfflineRef
	communityPageWineComponents
	communityPageWineApps
	communityPageSiteVideos
	communityPageDiagnosticsQR
)

type communityAction int

const (
	communityActionWhatsNew communityAction = iota
	communityActionBIOSDoctor
	communityActionPluginCatalog
	communityActionOfflineRef
	communityActionCastReceiver
	communityActionWineComponents
	communityActionWineApps
	communityActionDiagnosticsQR
	communityActionReportBug
	communityActionTelemetry
	communityActionClose
)

type communityRow struct {
	label  string
	value  string
	detail string
	hint   string
	action communityAction
}

type communityPanelState struct {
	open   bool
	page   communityPage
	cursor int
	scroll int
}

var communityPanel communityPanelState

// communityRowRects is filled by renderCommunityPanel so clicks map back to
// rows. Render/event thread only.
var communityRowRects []sdl.Rect

var communityPanelRect sdl.Rect

// communityHomeVisible is the number of landing rows that fitted the last
// render. The event handlers use it to page the list without needing a font.
// Render/event thread only.
var communityHomeVisible = 5

// communityQRRect is the diagnostics code as drawn, so a tap can enlarge it.
// Render/event thread only; empty when the page has no code to show.
var communityQRRect sdl.Rect

var communityDiagnosticQR struct {
	url  string
	path string
	qr   [][]bool
	err  string
}

// communityRows builds the hub's landing list. The diagnostics row states the
// default and public destination explicitly.
func communityRows(config *Config) []communityRow {
	telemetryDetail := "Every 10 launches: public Info issue with anonymous device facts — off by default"
	return []communityRow{
		{
			label:  "What's new",
			value:  "Changelog",
			detail: "Release notes for this build",
			hint:   hintLine(FooterHint{"A", "Read"}),
			action: communityActionWhatsNew,
		},
		{
			label:  "BIOS Doctor",
			value:  "PS1 · Dreamcast · Saturn",
			detail: "Check required filenames and SHA-256 fingerprints",
			hint:   hintLine(FooterHint{"A", "Inspect"}),
			action: communityActionBIOSDoctor,
		},
		{
			label:  "Plugin catalog",
			value:  "Install from <data>/plugin-catalog",
			detail: "Local plugins only: nothing is downloaded and plugins are not sandboxed",
			hint:   hintLine(FooterHint{"A", "Browse"}),
			action: communityActionPluginCatalog,
		},
		{
			label:  "Offline reference",
			value:  "Read from <data>/reference",
			detail: "Local text and saved pages; no network, no scripts",
			hint:   hintLine(FooterHint{"A", "Read"}),
			action: communityActionOfflineRef,
		},
		{
			label:  "Cast receiver",
			value:  "Show a phone picture fullscreen",
			detail: "Open /cast on the phone, enter the PIN and send a PNG or JPEG",
			hint:   hintLine(FooterHint{"A", "Wait"}),
			action: communityActionCastReceiver,
		},
		{
			label:  "WINE components",
			value:  "Optional downloads you list",
			detail: "Install from an HTTPS URL with a SHA-256; nothing is fetched automatically",
			hint:   hintLine(FooterHint{"A", "Install"}),
			action: communityActionWineComponents,
		},
		{
			label:  "Wine apps",
			value:  "Free Windows programs to try",
			detail: "Open-source tools from their own sites; nothing is downloaded here",
			hint:   hintLine(FooterHint{"A", "Browse"}),
			action: communityActionWineApps,
		},
		{
			label:  "Diagnostics QR",
			value:  "Redacted support report",
			detail: "Save a report and show a time-limited phone link",
			hint:   hintLine(FooterHint{"A", "Export"}),
			action: communityActionDiagnosticsQR,
		},
		{
			label:  "Report a bug",
			value:  "Describe the problem",
			detail: "Becomes a public GitHub issue, not under your name; you review it first",
			hint:   hintLine(FooterHint{"A", "Open"}),
			action: communityActionReportBug,
		},
		{
			label:  "Anonymous diagnostics",
			value:  telemetryStatusValue(),
			detail: telemetryDetail,
			hint:   hintLine(FooterHint{"A", "Toggle"}),
			action: communityActionTelemetry,
		},
		{
			label:  "Close",
			value:  "Back to the app",
			hint:   "B",
			action: communityActionClose,
		},
	}
}

// openCommunityPanel shows the hub. Opening the changelog marks it seen so the
// same release does not auto-open on every launch.
func openCommunityPanel(config *Config, page communityPage) {
	if config == nil {
		return
	}
	// Overlays never stack: the hub replaces Tools/Quick Settings.
	toolsPanel.open = false
	qs.open = false
	communityPanel.open = true
	communityPanel.page = page
	communityPanel.cursor = 0
	communityPanel.scroll = 0
	plugMarketConsentClose()
	communityRowRects = nil
	communityPanelRect = sdl.Rect{}
	if page == communityPageChangelog {
		startChangelog(config)
	}
}

func closeCommunityPanel() {
	communityPanel.open = false
	plugMarketConsentClose()
	PlayBackSound()
}

func communityPanelMove(delta int) {
	rows := communityRows(appConfig)
	if len(rows) == 0 {
		return
	}
	communityPanel.cursor += delta
	if communityPanel.cursor < 0 {
		communityPanel.cursor = len(rows) - 1
	}
	if communityPanel.cursor >= len(rows) {
		communityPanel.cursor = 0
	}
	PlayNavSound()
}

// communityHomeWindow returns the scroll and cursor that keep the cursor
// inside a window of visible rows. It is pure so the paging rules can be
// checked without a renderer.
func communityHomeWindow(cursor, scroll, visible, total int) (int, int) {
	if total <= 0 {
		return 0, 0
	}
	if visible < 1 {
		visible = 1
	}
	if visible > total {
		visible = total
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	if scroll > total-visible {
		scroll = total - visible
	}
	if scroll < 0 {
		scroll = 0
	}
	if cursor < scroll {
		scroll = cursor
	}
	if cursor >= scroll+visible {
		scroll = cursor - visible + 1
	}
	return scroll, cursor
}

// communityHomeScroll pages the landing list and moves the selection with the
// window. RenderCommunityPanel reconciles the same window on every frame, so
// a D-pad move that runs before the first render still lands in view.
func communityHomeScroll(delta int) {
	communityPanel.scroll, communityPanel.cursor = communityHomePage(
		communityPanel.cursor, communityPanel.scroll, delta, communityHomeVisible, len(communityRows(appConfig)))
}

// communityHomePage scrolls by delta rows and brings the cursor with the
// window, the way a wheel notch or a shoulder button should behave.
func communityHomePage(cursor, scroll, delta, visible, total int) (int, int) {
	if total <= 0 {
		return 0, 0
	}
	if visible < 1 {
		visible = 1
	}
	if visible > total {
		visible = total
	}
	scroll += delta
	if scroll < 0 {
		scroll = 0
	}
	if scroll > total-visible {
		scroll = total - visible
	}
	if cursor < scroll {
		cursor = scroll
	}
	if cursor >= scroll+visible {
		cursor = scroll + visible - 1
	}
	return scroll, cursor
}

func communityPanelActivate(config *Config) {
	rows := communityRows(config)
	if communityPanel.cursor < 0 || communityPanel.cursor >= len(rows) {
		return
	}
	switch rows[communityPanel.cursor].action {
	case communityActionWhatsNew:
		communityPanel.page = communityPageChangelog
		communityPanel.scroll = 0
		startChangelog(config)
	case communityActionBIOSDoctor:
		biosScanStart()
		communityPanel.page = communityPageBIOSDoctor
		communityPanel.scroll = 0
	case communityActionPluginCatalog:
		plugMarketUI.cursor = 0
		communityPanel.page = communityPagePluginMarket
		communityPanel.scroll = 0
		PlayActivateSound()
	case communityActionOfflineRef:
		offlineRefUI.cursor, offlineRefUI.open, offlineRefUI.lines = 0, false, nil
		communityPanel.page = communityPageOfflineRef
		communityPanel.scroll = 0
		PlayActivateSound()
	case communityActionCastReceiver:
		castReceiverShow("", "")
	case communityActionWineComponents:
		wineComponentsUI.cursor = 0
		communityPanel.page = communityPageWineComponents
		communityPanel.scroll = 0
		PlayActivateSound()
	case communityActionWineApps:
		wineAppCatalogUI.cursor = 0
		communityPanel.page = communityPageWineApps
		communityPanel.scroll = 0
		PlayActivateSound()
	case communityActionDiagnosticsQR:
		prepareCommunityDiagnosticsQR(config)
		communityPanel.page = communityPageDiagnosticsQR
		communityPanel.scroll = 0
		PlayActivateSound()
	case communityActionReportBug:
		// The form is a full screen of its own now (bugrep.go).
		communityPanel.open = false
		PlayActivateSound()
		bugrepOpenScreen(config)
	case communityActionTelemetry:
		on := !telemetryOptedIn()
		if err := setTelemetryOptedIn(config, on); err != nil {
			ShowToast("Could not save the telemetry setting", ToastKindError)
			return
		}
		if on {
			ShowToast("Anonymous diagnostics on — public Info issue every 10 launches", ToastKindSuccess)
		} else {
			ShowToast("Anonymous diagnostics off — nothing is sent", ToastKindInfo)
		}
		PlayActivateSound()
	case communityActionClose:
		closeCommunityPanel()
	}
}

func prepareCommunityDiagnosticsQR(config *Config) {
	communityDiagnosticQR.url = ""
	communityDiagnosticQR.path = ""
	communityDiagnosticQR.qr = nil
	communityDiagnosticQR.err = ""
	path, err := ExportDiagnostics(config)
	if err != nil {
		communityDiagnosticQR.err = "Could not save diagnostics: " + err.Error()
		return
	}
	communityDiagnosticQR.path = path
	companionStart()
	if companion.srv == nil {
		communityDiagnosticQR.err = companion.err
		if communityDiagnosticQR.err == "" {
			communityDiagnosticQR.err = "Connect to Wi-Fi to create a phone link."
		}
		return
	}
	link, err := companion.srv.issueDiagnosticsLink(DiagnosticsText(config))
	if err != nil {
		communityDiagnosticQR.err = err.Error()
		return
	}
	code, err := qrcode.New(link, qrcode.Medium)
	if err != nil {
		communityDiagnosticQR.err = "Could not create QR code: " + err.Error()
		return
	}
	communityDiagnosticQR.url = link
	communityDiagnosticQR.qr = code.Bitmap()
}

// ── Links ───────────────────────────────────────────────────────────────────

// jukaHubIssuesNew is where a bug report filed through the phone path lands
// (bugrepIssueURL).
const jukaHubIssuesNew = "https://github.com/jukaLang/JukaHubV2/issues/new"

// openExternalURL hands a URL to the desktop without going through a shell.
func openExternalURL(raw string) error {
	link, ok := externalURLAllowed(raw)
	if !ok {
		return fmt.Errorf("refusing to open an unsupported link: %q", raw)
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "windows":
		// rundll32 avoids cmd.exe, so a query string full of & and % arrives
		// intact and cannot be parsed as shell syntax.
		cmd = hiddenCommand("rundll32", "url.dll,FileProtocolHandler", link)
	case "darwin":
		cmd = hiddenCommand("open", link)
	default:
		cmd = hiddenCommand("xdg-open", link)
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

// ── Input ──────────────────────────────────────────────────────────────────

func handleCommunityKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !communityPanel.open {
		return false
	}
	if communityPanel.page == communityPageBIOSDoctor {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_DOWN:
			communityPanel.scroll += 2
		case sdl.K_PAGEUP:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_PAGEDOWN:
			communityPanel.scroll += 10
		case sdl.K_y:
			biosScanStart()
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE, sdl.K_RETURN, sdl.K_SPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageROMAudit {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_DOWN:
			communityPanel.scroll += 2
		case sdl.K_PAGEUP:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_PAGEDOWN:
			communityPanel.scroll += 10
		case sdl.K_HOME:
			communityPanel.scroll = 0
		case sdl.K_END:
			communityPanel.scroll = 1 << 20
		case sdl.K_y:
			romAuditStart()
		case sdl.K_x:
			romAuditExport()
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE, sdl.K_RETURN, sdl.K_SPACE:
			closeCommunityPanel()
		}
		return true
	}
	if communityPanel.page == communityPageJournal || communityPanel.page == communityPageSteamAch {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_DOWN:
			communityPanel.scroll += 2
		case sdl.K_PAGEUP:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_PAGEDOWN:
			communityPanel.scroll += 10
		case sdl.K_HOME:
			communityPanel.scroll = 0
		case sdl.K_END:
			communityPanel.scroll = 1 << 20
		case sdl.K_x:
			if communityPanel.page == communityPageJournal {
				journalSave()
			}
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE, sdl.K_RETURN, sdl.K_SPACE:
			closeCommunityPanel()
		}
		return true
	}
	if communityPanel.page == communityPageSiteVideos {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			siteVideosMove(-1)
		case sdl.K_DOWN:
			siteVideosMove(1)
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
			siteVideosActivate()
		case sdl.K_y:
			vkOpenVideoSearch()
		case sdl.K_x:
			vkOpenOtherVideosPlay()
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageWineApps {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			wineAppCatalogMove(-1)
		case sdl.K_DOWN:
			wineAppCatalogMove(1)
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
			wineAppCatalogOpen()
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageWineComponents {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			wineComponentsMove(-1)
		case sdl.K_DOWN:
			wineComponentsMove(1)
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
			wineComponentsActivate()
		case sdl.K_x:
			wineComponentsVerify()
		case sdl.K_y:
			if err := wineComponentsCreateTemplate(); err != nil {
				ShowToast("Could not make the example list: "+firstLine(err.Error()), ToastKindError)
			} else {
				ShowToast("Example components.json written — fill in its SHA-256", ToastKindSuccess)
			}
		case sdl.K_DELETE:
			wineComponentsRemove()
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPagePluginMarket {
		if plugMarketConsent.open {
			switch e.Keysym.Sym {
			case sdl.K_LEFT, sdl.K_UP:
				plugMarketConsentMove(-1)
			case sdl.K_RIGHT, sdl.K_DOWN:
				plugMarketConsentMove(1)
			case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
				if plugMarketConsent.focus == 0 {
					plugMarketConsentConfirm(config)
				} else {
					plugMarketConsentCancel()
				}
			case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
				plugMarketConsentCancel()
			}
			return true
		}
		switch e.Keysym.Sym {
		case sdl.K_UP:
			plugMarketMove(-1)
		case sdl.K_DOWN:
			plugMarketMove(1)
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
			plugMarketActivate(config)
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageOfflineRef {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			if offlineRefUI.open {
				communityPanel.scroll -= 2
				if communityPanel.scroll < 0 {
					communityPanel.scroll = 0
				}
			} else {
				offlineRefMove(-1)
			}
		case sdl.K_DOWN:
			if offlineRefUI.open {
				communityPanel.scroll += 2
			} else {
				offlineRefMove(1)
			}
		case sdl.K_PAGEUP:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_PAGEDOWN:
			communityPanel.scroll += 10
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_a:
			if offlineRefUI.open {
				offlineRefClose()
			} else {
				offlineRefOpen()
				communityPanel.scroll = 0
			}
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			if offlineRefUI.open {
				offlineRefClose()
			} else {
				communityPanel.page = communityPageHome
				communityPanel.cursor = 0
				PlayBackSound()
			}
		}
		return true
	}
	if communityPanel.page == communityPageDiagnosticsQR {
		// The code is the page's only control: A/Enter enlarges it, B backs
		// out to the list. Selecting the code used to mean leaving the page.
		switch e.Keysym.Sym {
		case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE, sdl.K_a:
			qrZoomOpenCard(communityDiagnosticQR.qr, "Diagnostics export")
		case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageChangelog {
		switch e.Keysym.Sym {
		case sdl.K_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_DOWN:
			communityPanel.scroll += 2
		case sdl.K_PAGEUP:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.K_PAGEDOWN:
			communityPanel.scroll += 10
		case sdl.K_HOME:
			communityPanel.scroll = 0
		case sdl.K_END:
			communityPanel.scroll = 1 << 20
		case sdl.K_RETURN, sdl.K_SPACE, sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			communityPanel.scroll = 0
			PlayBackSound()
		}
		return true
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		communityPanelMove(-1)
	case sdl.K_DOWN:
		communityPanelMove(1)
	case sdl.K_PAGEUP:
		communityHomeScroll(-communityHomeVisible)
	case sdl.K_PAGEDOWN:
		communityHomeScroll(communityHomeVisible)
	case sdl.K_HOME:
		communityPanel.cursor, communityPanel.scroll = 0, 0
	case sdl.K_END:
		rows := communityRows(config)
		if len(rows) > 0 {
			communityPanel.cursor = len(rows) - 1
			communityPanel.scroll = 1 << 20
		}
	case sdl.K_RETURN, sdl.K_SPACE:
		communityPanelActivate(config)
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		closeCommunityPanel()
	}
	return true
}

func ctrlCommunity(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN || !communityPanel.open {
		return false
	}
	if communityPanel.page == communityPageROMAudit {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			communityPanel.scroll += 2
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			communityPanel.scroll += 10
		case sdl.CONTROLLER_BUTTON_Y:
			romAuditStart()
		case sdl.CONTROLLER_BUTTON_X:
			romAuditExport()
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			closeCommunityPanel()
		}
		return true
	}
	if communityPanel.page == communityPageJournal || communityPanel.page == communityPageSteamAch {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			communityPanel.scroll += 2
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			communityPanel.scroll -= 10
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
			communityPanel.scroll += 10
		case sdl.CONTROLLER_BUTTON_X:
			if communityPanel.page == communityPageJournal {
				journalSave()
			}
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			closeCommunityPanel()
		}
		return true
	}
	if communityPanel.page == communityPageSiteVideos {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			siteVideosMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			siteVideosMove(1)
		case sdl.CONTROLLER_BUTTON_A:
			siteVideosActivate()
		case sdl.CONTROLLER_BUTTON_Y:
			vkOpenVideoSearch()
		case sdl.CONTROLLER_BUTTON_X:
			vkOpenOtherVideosPlay()
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageWineApps {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			wineAppCatalogMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			wineAppCatalogMove(1)
		case sdl.CONTROLLER_BUTTON_A:
			wineAppCatalogOpen()
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageWineComponents {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			wineComponentsMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			wineComponentsMove(1)
		case sdl.CONTROLLER_BUTTON_A:
			wineComponentsActivate()
		case sdl.CONTROLLER_BUTTON_X:
			wineComponentsVerify()
		case sdl.CONTROLLER_BUTTON_Y:
			if err := wineComponentsCreateTemplate(); err != nil {
				ShowToast("Could not make the example list: "+firstLine(err.Error()), ToastKindError)
			} else {
				ShowToast("Example components.json written — fill in its SHA-256", ToastKindSuccess)
			}
		case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
			wineComponentsRemove()
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPagePluginMarket {
		if plugMarketConsent.open {
			switch e.Button {
			case sdl.CONTROLLER_BUTTON_DPAD_LEFT, sdl.CONTROLLER_BUTTON_DPAD_UP:
				plugMarketConsentMove(-1)
			case sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_DPAD_DOWN:
				plugMarketConsentMove(1)
			case sdl.CONTROLLER_BUTTON_A:
				if plugMarketConsent.focus == 0 {
					plugMarketConsentConfirm(config)
				} else {
					plugMarketConsentCancel()
				}
			case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
				plugMarketConsentCancel()
			}
			return true
		}
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			plugMarketMove(-1)
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			plugMarketMove(1)
		case sdl.CONTROLLER_BUTTON_A:
			plugMarketActivate(config)
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageOfflineRef {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			if offlineRefUI.open {
				communityPanel.scroll -= 2
				if communityPanel.scroll < 0 {
					communityPanel.scroll = 0
				}
			} else {
				offlineRefMove(-1)
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			if offlineRefUI.open {
				communityPanel.scroll += 2
			} else {
				offlineRefMove(1)
			}
		case sdl.CONTROLLER_BUTTON_A:
			if offlineRefUI.open {
				offlineRefClose()
			} else {
				offlineRefOpen()
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			if offlineRefUI.open {
				offlineRefClose()
			} else {
				communityPanel.page = communityPageHome
				communityPanel.cursor = 0
				PlayBackSound()
			}
		}
		return true
	}
	if communityPanel.page == communityPageBIOSDoctor || communityPanel.page == communityPageDiagnosticsQR {
		if communityPanel.page == communityPageDiagnosticsQR {
			switch e.Button {
			case sdl.CONTROLLER_BUTTON_A:
				qrZoomOpenCard(communityDiagnosticQR.qr, "Diagnostics export")
			case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
				communityPanel.page = communityPageHome
				communityPanel.cursor = 0
				PlayBackSound()
			}
			return true
		}
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			if communityPanel.page == communityPageBIOSDoctor {
				communityPanel.scroll -= 2
				if communityPanel.scroll < 0 {
					communityPanel.scroll = 0
				}
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			if communityPanel.page == communityPageBIOSDoctor {
				communityPanel.scroll += 2
			}
		case sdl.CONTROLLER_BUTTON_Y:
			if communityPanel.page == communityPageBIOSDoctor {
				biosScanStart()
			}
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			PlayBackSound()
		}
		return true
	}
	if communityPanel.page == communityPageChangelog {
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_UP:
			communityPanel.scroll -= 2
			if communityPanel.scroll < 0 {
				communityPanel.scroll = 0
			}
		case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
			communityPanel.scroll += 2
		case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
			communityPanel.page = communityPageHome
			communityPanel.cursor = 0
			communityPanel.scroll = 0
			PlayBackSound()
		}
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		communityPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		communityPanelMove(1)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		communityHomeScroll(-communityHomeVisible)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		communityHomeScroll(communityHomeVisible)
	case sdl.CONTROLLER_BUTTON_A:
		communityPanelActivate(config)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		closeCommunityPanel()
	}
	return true
}

func handleCommunityMouse(mx, my int32, config *Config) bool {
	if !communityPanel.open {
		return false
	}
	if communityPanel.page == communityPagePluginMarket && plugMarketConsent.open {
		if communityPanelRect.W > 0 && !pointInRect(mx, my, communityPanelRect) {
			plugMarketConsentCancel()
		}
		return true
	}
	if communityPanel.page != communityPageHome {
		if communityPanel.page == communityPagePluginMarket || communityPanel.page == communityPageOfflineRef ||
			communityPanel.page == communityPageWineComponents || communityPanel.page == communityPageWineApps ||
			communityPanel.page == communityPageSiteVideos {
			// The card is opened from the hub: a tap inside keeps it open,
			// a tap outside goes back to the hub list.
			if communityPanelRect.W > 0 && !pointInRect(mx, my, communityPanelRect) {
				communityPanel.page = communityPageHome
				communityPanel.cursor = 0
				PlayBackSound()
			}
			return true
		}
		if communityPanel.page == communityPageROMAudit || communityPanel.page == communityPageJournal ||
			communityPanel.page == communityPageSteamAch {
			// A click on the report is a scroll page, not a way back to the
			// hub: this page is opened from the Games Library, not from the
			// hub's list, so B/Back is the way out.
			if communityPanelRect.W > 0 && !pointInRect(mx, my, communityPanelRect) {
				closeCommunityPanel()
			}
			return true
		}
		// The diagnostics code enlarges on a tap; every other click on a
		// sub-page returns to the list.
		if communityQRRect.W > 0 && pointInRect(mx, my, communityQRRect) {
			qrZoomOpenCard(communityDiagnosticQR.qr, "Diagnostics export")
			return true
		}
		if communityPanelRect.W > 0 && !pointInRect(mx, my, communityPanelRect) {
			closeCommunityPanel()
			return true
		}
		// A click on the notes card returns to the list; scrolling has its own
		// wheel handler.
		communityPanel.page = communityPageHome
		communityPanel.cursor = 0
		communityPanel.scroll = 0
		return true
	}
	for i, r := range communityRowRects {
		if r.W > 0 && pointInRect(mx, my, r) {
			communityPanel.cursor = i
			communityPanelActivate(config)
			return true
		}
	}
	if communityPanelRect.W > 0 && !pointInRect(mx, my, communityPanelRect) {
		closeCommunityPanel()
	}
	return true
}

func handleCommunityWheel(y int32) bool {
	if !communityPanel.open {
		return false
	}
	if communityPanel.page == communityPageHome {
		communityHomeScroll(-int(y) * 3)
		return true
	}
	if communityPanel.page == communityPageChangelog || communityPanel.page == communityPageBIOSDoctor ||
		communityPanel.page == communityPageROMAudit || communityPanel.page == communityPageJournal ||
		communityPanel.page == communityPageSteamAch {
		communityPanel.scroll -= int(y) * 3
		if communityPanel.scroll < 0 {
			communityPanel.scroll = 0
		}
		return true
	}
	return false
}

// ── Render ─────────────────────────────────────────────────────────────────

// communityPanelSize is the card's size. headerH is the measured title band
// (the shared page header plus the gap under it) rather than a number this
// function guesses, so the card and the bar drawn into it cannot disagree.
func communityPanelSize(page communityPage, rowH, headerH, noteH int32) (int32, int32) {
	panelW := overlayCardWidth(screenWidth, 760, 40)
	var panelH int32
	if page == communityPageChangelog || page == communityPageBIOSDoctor ||
		page == communityPageROMAudit || page == communityPageJournal || page == communityPageSteamAch ||
		page == communityPagePluginMarket || page == communityPageOfflineRef || page == communityPageWineComponents ||
		page == communityPageWineApps || page == communityPageSiteVideos || page == communityPageDiagnosticsQR {
		panelH = 620
		if panelH > screenHeight-40 {
			panelH = screenHeight - 40
		}
	} else {
		// The privacy line's band (noteH) is part of the card, so a short list
		// keeps every row on screen and still shows the sentence.
		panelH = headerH + int32(len(communityRows(appConfig)))*rowH + noteH + 34 + 34
		if panelH > screenHeight-20 {
			panelH = screenHeight - 20
		}
	}
	return panelW, panelH
}

func renderCommunityPanel(renderer *sdl.Renderer, config *Config) {
	if renderer == nil || !communityPanel.open {
		return
	}
	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if font == nil {
		return
	}
	if medium == nil {
		medium = font
	}
	smallH := int32(font.Height())
	medH := int32(medium.Height())
	// The row height comes from the fonts. A fixed 76px stacked three lines of
	// 30px text on top of each other on a build whose default small font is
	// taller than 18px, which made every detail line overlap the next label.
	const rowPad = int32(10)
	rowH := 2*rowPad + smallH + 2 + medH + 2 + smallH

	// The title band is the shared page header, built before the card is sized so
	// the panel and the bar that fills it measure the same height.
	title := "Community & support"
	sub := "Updates, feedback and privacy"
	if communityPanel.page == communityPageChangelog {
		title = "What's new"
		sub = changelogSubtitle(config)
	} else if communityPanel.page == communityPageBIOSDoctor {
		title = "BIOS Doctor"
		sub = "Firmware presence and SHA-256 fingerprints"
	} else if communityPanel.page == communityPageROMAudit {
		title = "ROM Audit"
		sub = "No-Intro and Redump DATs: missing, bad dumps, duplicates, renames"
	} else if communityPanel.page == communityPageJournal {
		title = "Play Journal"
		sub = "Sessions, status and this year in games"
	} else if communityPanel.page == communityPageSteamAch {
		title = "Steam Achievements"
		sub = "Unlocked and still to earn, from your account"
	} else if communityPanel.page == communityPagePluginMarket {
		title = "Plugin catalog"
		sub = "Local plugins only — read before you install"
	} else if communityPanel.page == communityPageOfflineRef {
		title = "Offline reference"
		sub = "Documents on the card; nothing is fetched"
	} else if communityPanel.page == communityPageWineComponents {
		title = "WINE components"
		sub = "Your list, verified downloads, no surprises"
	} else if communityPanel.page == communityPageWineApps {
		title = "Wine apps"
		sub = "Free open-source Windows programs, from their own sites"
	} else if communityPanel.page == communityPageSiteVideos {
		title = siteVideoUI.site.Name
		if strings.TrimSpace(title) == "" {
			title = siteVideoUI.site.Host
		}
		sub = "Saved, favourite and watched videos from this site"
	} else if communityPanel.page == communityPageDiagnosticsQR {
		title = "Diagnostics export"
		sub = "A time-limited QR link to the redacted support report"
	}
	header := UIPanelHeader(title, sub, "chat")
	headerH := UIPanelHeaderBand(config, header, 9)

	// The privacy line's band is part of the card's height and of the band the
	// rows scroll inside, so the card and the list cannot disagree about it.
	noteH := smallH + 6
	panelW, panelH := communityPanelSize(communityPanel.page, rowH, headerH, noteH)
	panelX := (screenWidth - panelW) / 2
	panelY := (screenHeight - panelH) / 2
	communityPanelRect = sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH}
	const padX = OverlayPadX

	drawOverlayScrim(renderer)
	drawOverlayCard(renderer, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	drawOverlayCardAccent(renderer, panelX, panelY, panelW)

	header = overlayHeaderOnCard(header, sdl.Rect{X: panelX, Y: panelY, W: panelW, H: panelH})
	UIPageHeaderDraw(renderer, config, header)

	if communityPanel.page == communityPageChangelog {
		renderCommunityChangelog(renderer, config, font, panelX, panelY, panelW, panelH, padX, smallH, headerH)
		return
	}
	if communityPanel.page == communityPageJournal {
		renderCommunityJournal(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPageSteamAch {
		renderCommunitySteamAch(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPagePluginMarket {
		renderCommunityPluginMarket(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPageOfflineRef {
		renderCommunityOfflineRef(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPageWineComponents {
		renderCommunityWineComponents(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPageWineApps {
		renderCommunityWineApps(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}
	if communityPanel.page == communityPageSiteVideos {
		renderReportCard(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH,
			siteVideosLines(siteVideoUI.cursor),
			[]FooterHint{{"Up/Down", "Pick"}, {"A", "Play"}, {"Y", "Search"}, {"X", "Paste link"}, {"B", "Back"}})
		return
	}
	if communityPanel.page == communityPageROMAudit {
		report, scanning, checked, total := romAuditSnapshot()
		if report == nil && !scanning {
			romAuditStart()
			scanning = true
		}
		shown := romAuditReport{}
		if report != nil {
			shown = *report
		}
		renderCommunityROMAudit(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH, shown, scanning, checked, total)
		return
	}
	if communityPanel.page == communityPageBIOSDoctor {
		report, scanning := biosScanSnapshot()
		if report == nil && !scanning {
			biosScanStart()
			scanning = true
		}
		shown := biosDoctorReport{}
		if report != nil {
			shown = *report
		}
		renderCommunityBIOSDoctor(renderer, config, font, panelX, panelY, panelW, panelH, padX, headerH, shown, scanning)
		return
	}
	if communityPanel.page == communityPageDiagnosticsQR {
		renderCommunityDiagnosticsQR(renderer, config, font, medium, panelX, panelY, panelW, panelH, padX, headerH)
		return
	}

	focusColor := installHighlight()
	rows := communityRows(config)
	if communityPanel.cursor >= len(rows) {
		communityPanel.cursor = len(rows) - 1
	}
	if communityPanel.cursor < 0 {
		communityPanel.cursor = 0
	}
	rowW := overlayRowIn(panelW)
	// The hit rects are reused frame to frame with every one zeroed
	// (brwMenuRects' pattern): building the slice anew allocated on every
	// frame at 30 fps, and an entry the frame does not draw must not keep
	// last frame's target.
	if cap(communityRowRects) < len(rows) {
		communityRowRects = make([]sdl.Rect, len(rows))
	}
	communityRowRects = communityRowRects[:len(rows)]
	for i := range communityRowRects {
		communityRowRects[i] = sdl.Rect{}
	}
	// clip the scrolling content to the card body, keeping the privacy line's
	// band above the footer: that sentence used to be drawn only when every
	// row fitted, which never happened on the Smart Pro's 720-tall card with
	// the hub's eleven rows.
	clip := sdl.Rect{X: panelX, Y: panelY + headerH, W: panelW, H: panelH - headerH - 40 - noteH}
	visible := int(clip.H / rowH)
	if visible < 1 {
		visible = 1
	}
	if visible > len(rows) {
		visible = len(rows)
	}
	communityHomeVisible = visible
	communityPanel.scroll, communityPanel.cursor = communityHomeWindow(
		communityPanel.cursor, communityPanel.scroll, visible, len(rows))
	renderer.SetClipRect(&clip)
	for i := 0; i < visible; i++ {
		idx := communityPanel.scroll + i
		row := rows[idx]
		y := panelY + headerH + int32(i)*rowH
		r := sdl.Rect{X: panelX + padX, Y: y, W: rowW, H: rowH - 8}
		communityRowRects[idx] = r
		focused := idx == communityPanel.cursor
		rowBg := WithAlpha(ColorSurfaceRow, 190)
		if focused {
			rowBg = WithAlpha(focusColor, 46)
		}
		fillRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, rowBg)
		if focused {
			strokeRoundedRect(renderer, r.X, r.Y, r.W, r.H, 12, 1, focusColor)
		}
		labelY := r.Y + rowPad
		valueY := labelY + smallH + 2
		detailY := valueY + medH + 2
		// The label has the value's whole line: a long translated label is
		// ellipsized to the row rather than running under the value.
		renderText(renderer, config, font, ellipsize(font, row.label, overlayRowTextWidth(r.W, 0)), ColorTextSecondary(), r.X+16, labelY)
		// The hint shares the value's line, right-aligned: its own translated
		// width is what the value has to leave room for, or a long value runs
		// under the hint and past the card.
		hintW := int32(0)
		if row.hint != "" {
			w, _, _ := measureUIText(font, row.hint)
			hintW = int32(w)
		}
		valueColor := ColorTextPrimary()
		if row.action == communityActionTelemetry {
			if telemetryOptedIn() {
				valueColor = ColorToastSuccess
			} else {
				valueColor = ColorTextTertiary()
			}
		}
		renderText(renderer, config, medium,
			ellipsize(medium, row.value, overlayRowTextWidth(r.W, hintW)), valueColor, r.X+16, valueY)
		if row.detail != "" {
			// The detail has its own line, so it takes the whole row: the old
			// `r.W-180` was a hint allowance from when the hint sat on this
			// line and cut a long detail 148 px early.
			renderText(renderer, config, font,
				ellipsize(font, row.detail, overlayRowTextWidth(r.W, 0)), ColorTextTertiary(), r.X+16, detailY)
		}
		if row.hint != "" {
			hintColor := ColorTextSecondary()
			if focused {
				hintColor = focusColor
			}
			renderText(renderer, config, font, row.hint, hintColor, r.X+r.W-hintW-16, valueY)
		}
	}
	if len(rows) > visible {
		thumbFrac := float64(visible) / float64(len(rows))
		scrollFrac := float64(communityPanel.scroll) / float64(len(rows)-visible)
		drawScrollbar(renderer, panelX+panelW-12, panelY+headerH+4, 4, clip.H-8, thumbFrac, scrollFrac)
	}
	renderer.SetClipRect(nil)

	// The privacy sentence explains the switch in the list, so it is drawn
	// under the rows whether or not they all fit: the band above the footer is
	// reserved for it, which is the same line a short list already drew.
	noteY := panelY + headerH + int32(visible)*rowH + 2
	note := "Off by default. Never includes designs, files, links or account data."
	renderText(renderer, config, font, ellipsize(font, note, rowW), ColorTextTertiary(), panelX+padX, noteY)

	// The footer names what the panel accepts: the list pages with L/R (and a
	// keyboard's Page Up/Down and Home/End through hintKeyFor), which a D-pad
	// device had no way to discover. The range gives way first on a narrow
	// card: the way out outranks it.
	hints := []FooterHint{{Button: "A", Label: "Select"}}
	var droppable []FooterHint
	if len(rows) > visible {
		page := FooterHint{Button: "L / R", Label: fmt.Sprintf("Page %d-%d of %d",
			communityPanel.scroll+1, communityPanel.scroll+visible, len(rows))}
		hints, droppable = append(hints, page), []FooterHint{page}
	}
	hints = append(hints, FooterHint{Button: "B", Label: "Close"})
	footer := overlayHintLine(font, panelW-2*padX, hints, droppable)
	fw, _, _ := measureUIText(font, footer)
	renderText(renderer, config, font, footer, ColorTextTertiary(),
		panelX+(panelW-int32(fw))/2, panelY+panelH-30)
}

func renderCommunityDiagnosticsQR(renderer *sdl.Renderer, config *Config, font, medium *ttf.Font,
	panelX, panelY, panelW, panelH, padX, headerH int32) {
	qrSize := int32(248)
	if qrSize > panelW-64 {
		qrSize = panelW - 64
	}
	// Under the shared page header's measured band, with the air a QR wants.
	qrRect := sdl.Rect{X: panelX + (panelW-qrSize)/2, Y: panelY + headerH + 24, W: qrSize, H: qrSize}
	fillRoundedRect(renderer, qrRect.X, qrRect.Y, qrRect.W, qrRect.H, 10, sdl.Color{R: 255, G: 255, B: 255, A: 255})
	labelY := qrRect.Y + qrRect.H + 18
	communityQRRect = sdl.Rect{}
	if len(communityDiagnosticQR.qr) > 0 {
		drawCompanionQR(renderer, sdl.Rect{X: qrRect.X + 8, Y: qrRect.Y + 8, W: qrRect.W - 16, H: qrRect.H - 16}, communityDiagnosticQR.qr)
		// The code is a control on this page, so it is ringed like the other
		// selected things and recorded for the click and A paths.
		communityQRRect = qrRect
		strokeRoundedRect(renderer, qrRect.X-3, qrRect.Y-3, qrRect.W+6, qrRect.H+6, 12, 3, installHighlight())
		label := "Scan to download · link expires in 10 minutes"
		w, _, _ := measureUIText(font, label)
		renderText(renderer, config, font, label, ColorTextSecondary(), panelX+(panelW-int32(w))/2, labelY)
		labelY += int32(font.Height()) + 8
	} else {
		message := communityDiagnosticQR.err
		if message == "" {
			message = "No QR link is available. Connect to Wi-Fi and try again."
		}
		lines := wrapMeasured([]rune(message), panelW-2*padX, func(s string) int32 {
			w, _, _ := measureUIText(font, s)
			return int32(w)
		})
		for _, line := range lines {
			renderText(renderer, config, font, line, ColorTextSecondary(), panelX+padX, labelY)
			labelY += int32(font.Height()) + 4
		}
	}
	if communityDiagnosticQR.path != "" {
		name := communityDiagnosticQR.path
		if i := strings.LastIndexAny(name, `/\\`); i >= 0 {
			name = name[i+1:]
		}
		label := "Saved locally: " + name
		w, _, _ := measureUIText(font, label)
		renderText(renderer, config, font, ellipsize(font, label, panelW-2*padX), ColorTextTertiary(),
			panelX+(panelW-int32(w))/2, labelY)
	}
	footer := hintLine(FooterHint{"B", "Back"})
	if len(communityDiagnosticQR.qr) > 0 {
		footer = hintLine(FooterHint{"A", "Enlarge"}, FooterHint{"B", "Back"})
	}
	fw, _, _ := measureUIText(medium, footer)
	renderText(renderer, config, medium, footer, ColorTextTertiary(),
		panelX+(panelW-int32(fw))/2, panelY+panelH-30)
}
