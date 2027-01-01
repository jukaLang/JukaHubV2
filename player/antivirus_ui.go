package main

// antivirus_ui.go — the Antivirus app screen: definitions, update check, quick
// and full scans, and the threats a scan finds.
//
// The screen is an everyday app (osapps.go): it opens from Main, the Tools hub,
// Start → Tools, the Apps launcher and JukaLinux's Antivirus icon. The engine
// lives in antivirus.go; this file draws it and routes input.

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// antivirusSceneName is the app's scene and its config name.
const antivirusSceneName = "Antivirus"

// antivirusEntryName is the Start menu / Main tile label.
const antivirusEntryName = "Antivirus"

// antivirusUI is the screen's focus and scroll state. Main thread only.
var antivirusUI struct {
	nav tbxNav
}

// antivirusOpen opens the app (cross-area contract: Main, Tools, Start, the
// Apps launcher and JukaLinux all reach it through this).
func antivirusOpen(config *Config) {
	osAppsOpen(config, antivirusSceneName)
}

// antivirusEnter runs once per visit.
func antivirusEnter(config *Config) {
	_ = config
	avEnsureLoaded()
	antivirusUI.nav.scroll = 0
}

// antivirusLeave runs when the screen is left. A scan keeps running on its
// goroutine; its result is waiting when the app is opened again.
func antivirusLeave() {}

type antivirusScene struct{ sceneBase }

func (antivirusScene) render(r *sdl.Renderer, c *Config) bool {
	antivirusRender(r, c)
	return true
}

func (antivirusScene) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return tbxDispatch(c, tbxKeyAction(e), antivirusAction)
}

func (antivirusScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), antivirusAction)
}

func init() { registerScene(antivirusScene{sceneBase{name: antivirusSceneName}}) }

// ── Small formatting helpers ──────────────────────────────────────────────

func avScanModeLabel(mode string) string {
	if mode == avScanFull {
		return "full scan"
	}
	return "quick scan"
}

func avScanPct(scan avScan) int {
	if scan.total <= 0 {
		return 0
	}
	pct := int(scan.scanned * 100 / scan.total)
	if pct < 0 {
		return 0
	}
	if pct > 100 {
		return 100
	}
	return pct
}

func avDuration(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Second:
		return "<1 s"
	case d < time.Minute:
		return fmt.Sprintf("%d s", int(d.Seconds()+0.5))
	case d < time.Hour:
		return fmt.Sprintf("%d min %d s", int(d.Minutes()), int(d.Seconds())%60)
	default:
		return fmt.Sprintf("%d h %d min", int(d.Hours()), int(d.Minutes())%60)
	}
}

func avSeverityLabel(sev string) string {
	switch strings.ToLower(sev) {
	case "critical":
		return "Critical"
	case "high":
		return "High"
	case "medium":
		return "Medium"
	case "low":
		return "Low"
	}
	return "Medium"
}

func avSeverityTone(sev string) tbxTone {
	switch strings.ToLower(sev) {
	case "critical", "high":
		return tbxToneBad
	case "medium":
		return tbxToneWarn
	}
	return tbxToneNeutral
}

func avUpdateTone(updateTone string) tbxTone {
	switch updateTone {
	case avUpdateToneGood:
		return tbxToneGood
	case avUpdateToneWarn, avUpdateToneError:
		return tbxToneWarn
	case avUpdateToneBusy:
		return tbxToneAccent
	}
	return tbxToneNeutral
}

func antivirusHeaderStatus(snap avSnapshotData) (string, sdl.Color) {
	switch {
	case snap.updating:
		return "Checking…", ColorTextAccent()
	case snap.scan.running:
		return fmt.Sprintf("%d%%", avScanPct(snap.scan)), ColorTextAccent()
	case snap.scan.done && !snap.scan.canceled:
		if n := avActiveThreatCount(snap.scan.threats); n > 0 {
			return pluralizeCount(n, "threat", "threats"), ToastWarnInk()
		}
		if len(snap.scan.threats) > 0 {
			return "Quarantined", ToastSuccessInk()
		}
		return "Clean", ToastSuccessInk()
	}
	return fmt.Sprintf("v%d", snap.defsVersion), ColorTextMuted()
}

// ── Drawing ───────────────────────────────────────────────────────────────

func antivirusRender(renderer *sdl.Renderer, config *Config) {
	snap := avGetSnapshot()
	scan := snap.scan
	nav := &antivirusUI.nav
	if !scan.running && nav.focus == "stop" {
		nav.focus = "scan:" + avScanQuick
		if scan.mode == avScanFull {
			nav.focus = "scan:full"
		}
	}
	status, statusColor := antivirusHeaderStatus(snap)
	header := tbxHeader("Antivirus", "Check definitions, scan files and quarantine threats", "antivirus", status, statusColor)
	fonts, ok := tbxLoadFonts(config)
	if !ok {
		return
	}
	frame := tbxBeginFrame(renderer, config, header)
	body := frame.bodyRect()
	nav.begin(body.Y, body.H)
	tbxClip(renderer, body)
	top := body.Y - nav.scroll
	x, w := frame.x, frame.w
	y := int32(0)
	row := 0
	rowH := tbxRowHeight(fonts)
	drawRow := func(id string, spec tbxRowSpec) sdl.Rect {
		rect := sdl.Rect{X: x, Y: y, W: w, H: rowH}
		screen := rect
		screen.Y += top
		if screen.Y+rowH >= body.Y && screen.Y <= body.Y+body.H {
			tbxDrawRow(renderer, config, fonts, screen, spec, id != "" && nav.focused(id))
		}
		if id != "" {
			nav.add(id, rect, row, false)
			row++
		}
		y += rowH + 8
		return screen
	}

	// The hero card: what the antivirus is doing right now.
	heroH := rowH + 24
	antivirusDrawHero(renderer, config, fonts, sdl.Rect{X: x, Y: top + y, W: w, H: heroH}, snap)
	nav.extend(y + heroH)
	y += heroH + 16

	// Definitions.
	tbxDrawSection(renderer, config, "Definitions", "shield", x, top+y, w)
	y += tbxSectionHeight
	updateSub := fmt.Sprintf("Definitions v%d · %s · updated %s", snap.defsVersion,
		pluralizeCount(snap.defsCount, "signature", "signatures"), avUpdatedLabel(snap.defsUpdated))
	updatePill := "Check"
	updateTone := tbxToneAccent
	updateDim := false
	switch {
	case snap.updating:
		updateSub = "Fetching the latest virus definitions…"
		updatePill, updateTone, updateDim = "Checking", tbxToneAccent, true
	case snap.updateMsg != "" && snap.updateTone == avUpdateToneError:
		updateSub = snap.updateMsg
		updatePill, updateTone = "Retry", tbxToneWarn
	case snap.updateMsg != "" && snap.updateTone == avUpdateToneGood:
		updateSub = snap.updateMsg
		updatePill, updateTone = "Up to date", tbxToneGood
	}
	drawRow("update", tbxRowSpec{
		icon: "update", title: "Check for updates", subtitle: updateSub,
		pill: updatePill, tone: updateTone, dim: updateDim,
	})
	drawRow("", tbxRowSpec{
		icon: "info", title: "Definition source: " + avSourceLabel(snap.defsSource),
		subtitle: "Definitions live in JukaHub's data folder; updates replace them only when newer and valid",
		dim:      true,
	})
	y += 4

	// Scan actions and progress.
	tbxDrawSection(renderer, config, "Scan", "scan", x, top+y, w)
	y += tbxSectionHeight
	if scan.running {
		sub := fmt.Sprintf("Scanning %s · %d of %d files", avScanModeLabel(scan.mode), scan.scanned, scan.total)
		if scan.total == 0 {
			sub = "Finding files to scan…"
		}
		drawRow("stop", tbxRowSpec{icon: "close", title: "Stop scan", subtitle: sub, pill: "Stop", tone: tbxToneWarn})
	}
	quickSub := "Downloads, documents, apps and scripts"
	if scan.running && scan.mode == avScanQuick {
		quickSub = fmt.Sprintf("%d%% · %s", avScanPct(scan), avShortPath(scan.current))
	}
	fullSub := "Every user folder and drive on this device"
	if scan.running && scan.mode == avScanFull {
		fullSub = fmt.Sprintf("%d%% · %s", avScanPct(scan), avShortPath(scan.current))
	}
	drawRow("scan:quick", tbxRowSpec{
		icon: "scan", title: "Quick scan", subtitle: quickSub,
		pill: "Scan", tone: tbxToneAccent, dim: scan.running,
	})
	drawRow("scan:full", tbxRowSpec{
		icon: "search", title: "Full scan", subtitle: fullSub,
		pill: "Scan", tone: tbxToneNeutral, dim: scan.running,
	})
	y += 4

	// Results.
	switch {
	case scan.running:
		// The hero card carries the live progress; nothing below the buttons.
	case scan.done && scan.canceled:
		tbxDrawSection(renderer, config, "Last scan", "info", x, top+y, w)
		y += tbxSectionHeight
		drawRow("", tbxRowSpec{
			icon: "info", title: "Scan stopped",
			subtitle: fmt.Sprintf("Checked %s of %s before stopping", formatNumber(scan.scanned), formatNumber(scan.total)),
			dim:      true,
		})
	case scan.done && len(scan.threats) == 0:
		tbxDrawSection(renderer, config, "Last scan", "check", x, top+y, w)
		y += tbxSectionHeight
		sub := fmt.Sprintf("%s scanned in %s · no threats", pluralizeCount(int(scan.scanned), "file", "files"), avDuration(scan.finished.Sub(scan.started)))
		if scan.skipped > 0 {
			sub += fmt.Sprintf(" · %d skipped", scan.skipped)
		}
		if scan.truncated {
			sub += " · file limit reached"
		}
		drawRow("", tbxRowSpec{icon: "check", title: "No viruses found", subtitle: sub, pill: "Clean", tone: tbxToneGood})
	case scan.done && len(scan.threats) > 0:
		active := avActiveThreatCount(scan.threats)
		tbxDrawSection(renderer, config, fmt.Sprintf("Threats found (%d)", len(scan.threats)), "warning", x, top+y, w)
		y += tbxSectionHeight
		for _, t := range scan.threats {
			pill := avSeverityLabel(t.Severity)
			tone := avSeverityTone(t.Severity)
			switch {
			case t.Quarantined:
				pill, tone = "Quarantined", tbxToneGood
			case t.Quarantining:
				pill, tone = "Moving…", tbxToneAccent
			}
			drawRow("t:"+t.Path, tbxRowSpec{
				icon: "bug", title: t.Name, subtitle: t.Path,
				pill: pill, tone: tone, note: formatSize(t.Size),
			})
		}
		if active == 0 {
			drawRow("", tbxRowSpec{
				icon: "check", title: "All found threats are quarantined",
				subtitle: "Run another scan to check the rest of the device", pill: "Safe", tone: tbxToneGood, dim: true,
			})
		}
	default:
		tbxDrawSection(renderer, config, "How it works", "info", x, top+y, w)
		y += tbxSectionHeight
		drawRow("", tbxRowSpec{
			icon: "info", title: "Signatures, not guesses",
			subtitle: "Files are checked against the definitions for known viruses and malware", dim: true,
		})
		drawRow("", tbxRowSpec{
			icon: "shield", title: "Nothing is changed without asking",
			subtitle: "A threat stays where it is until you choose Quarantine", dim: true,
		})
	}

	nav.extend(y)
	tbxUnclip(renderer)
	nav.end()
	tbxDrawScrollbar(renderer, frame.x+frame.w+10, body.Y, body.H, nav.contentH, nav.scroll)
	tbxEndFrame(renderer, config)
}

func avUpdatedLabel(s string) string {
	if strings.TrimSpace(s) == "" {
		return "unknown"
	}
	return s
}

func avSourceLabel(source string) string {
	if strings.TrimSpace(source) == "" {
		return "Built-in"
	}
	return source
}

// avShortPath shortens a path for the hero's single line, keeping the file
// name and its nearest folder.
func avShortPath(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	base := filepath.Base(path)
	parent := filepath.Base(filepath.Dir(path))
	if parent == "" || parent == "." || parent == string(filepath.Separator) {
		return base
	}
	return parent + string(filepath.Separator) + base
}

func antivirusDrawHero(renderer *sdl.Renderer, config *Config, fonts tbxFonts, rect sdl.Rect, snap avSnapshotData) {
	UIListRow(renderer, rect, glassRowRadius, false, false)
	scan := snap.scan
	active := avActiveThreatCount(scan.threats)
	icon := "antivirus"
	title := "Antivirus is ready"
	sub := fmt.Sprintf("Definitions v%d · %s · updated %s", snap.defsVersion,
		pluralizeCount(snap.defsCount, "signature", "signatures"), avUpdatedLabel(snap.defsUpdated))
	titleInk := ColorTextPrimary()
	progress := -1.0
	switch {
	case snap.updating:
		icon = "update"
		title = "Checking for updates…"
		sub = "Fetching the latest virus definitions"
		titleInk = ColorTextAccent()
	case scan.running:
		icon = "scan"
		title = fmt.Sprintf("Scanning… %d%%", avScanPct(scan))
		titleInk = ColorTextAccent()
		switch {
		case scan.total > 0:
			sub = fmt.Sprintf("%s of %s files · %s", formatNumber(scan.scanned), formatNumber(scan.total), avShortPath(scan.current))
			progress = float64(scan.scanned) / float64(scan.total)
		case strings.TrimSpace(scan.current) != "":
			sub = "Finding files… " + avShortPath(scan.current)
			progress = 0
		default:
			sub = "Finding files to scan…"
			progress = 0
		}
	case scan.done && scan.canceled:
		icon = "info"
		title = "Scan stopped"
		sub = fmt.Sprintf("Checked %s of %s files", formatNumber(scan.scanned), formatNumber(scan.total))
	case scan.done && active > 0:
		icon = "warning"
		title = pluralizeCount(active, "threat", "threats") + " found"
		titleInk = ToastWarnInk()
		sub = fmt.Sprintf("Scanned %s in %s · review and quarantine below", pluralizeCount(int(scan.scanned), "file", "files"), avDuration(scan.finished.Sub(scan.started)))
	case scan.done && len(scan.threats) > 0:
		icon = "check"
		title = "Threats quarantined"
		titleInk = ToastSuccessInk()
		sub = fmt.Sprintf("%s moved to the antivirus quarantine folder", pluralizeCount(len(scan.threats), "threat", "threats"))
	case scan.done:
		icon = "check"
		title = "No viruses found"
		titleInk = ToastSuccessInk()
		sub = fmt.Sprintf("%s scanned in %s", pluralizeCount(int(scan.scanned), "file", "files"), avDuration(scan.finished.Sub(scan.started)))
		if scan.skipped > 0 {
			sub += fmt.Sprintf(" · %d skipped", scan.skipped)
		}
	case snap.updateTone == avUpdateToneError && snap.updateMsg != "":
		icon = "warning"
		title = "Update check failed"
		titleInk = ToastWarnInk()
		sub = snap.updateMsg
	case snap.updateMsg != "" && snap.updateTone == avUpdateToneGood:
		icon = "shield"
		sub = snap.updateMsg + " · " + pluralizeCount(snap.defsCount, "signature", "signatures")
	}
	badge := rect.H - 32
	if badge > 56 {
		badge = 56
	}
	if badge < 32 {
		badge = 32
	}
	box := drawGlassBadge(renderer, sdl.Rect{X: rect.X + 18, Y: rect.Y + (rect.H-badge)/2, W: badge, H: badge})
	DrawHomeIcon(renderer, icon, box, false)
	tx := box.X + box.W + 18
	right := rect.X + rect.W - 20
	textW := right - tx
	if textW < 80 {
		textW = 80
	}
	block := fonts.titleH + 4 + fonts.smallH
	if progress >= 0 {
		block += 12
	}
	y := rect.Y + (rect.H-block)/2
	renderText(renderer, config, fonts.title, ellipsize(fonts.title, title, textW), titleInk, tx, y)
	renderText(renderer, config, fonts.small, ellipsize(fonts.small, sub, textW), ColorTextMuted(), tx, y+fonts.titleH+4)
	if progress >= 0 {
		UIProgressBar(renderer, sdl.Rect{X: tx, Y: y + fonts.titleH + 4 + fonts.smallH + 8, W: textW, H: 5}, progress, glassA(16), WithAlpha(glassAccent(), 220))
	}
}

// ── Input ────────────────────────────────────────────────────────────────

func antivirusAction(config *Config, act tbxAction) bool {
	nav := &antivirusUI.nav
	switch act {
	case tbxActConfirm:
		antivirusActivate(config, nav.focus)
		return true
	case tbxActX:
		if avStopScan() {
			PlayBackSound()
			ShowToast("Stopping the scan…", ToastKindInfo)
			return true
		}
		return false
	case tbxActY:
		if avCheckUpdates() {
			PlayActivateSound()
			ShowToast("Checking for updates…", ToastKindInfo)
		}
		return true
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

func antivirusClick(mx, my int32, config *Config) bool {
	it, ok := antivirusUI.nav.hit(mx, my)
	if !ok {
		return false
	}
	antivirusUI.nav.focus = it.id
	antivirusActivate(config, it.id)
	return true
}

func antivirusWheel(y int32) bool {
	if y == 0 {
		return false
	}
	antivirusUI.nav.scrollBy(-y * 48)
	return true
}

func antivirusHints() []FooterHint {
	snap := avGetSnapshot()
	hints := []FooterHint{{Button: "D-Pad", Label: "Navigate"}}
	focus := antivirusUI.nav.focus
	switch {
	case snap.scan.running:
		if focus == "stop" {
			hints = append(hints, FooterHint{Button: "A", Label: "Stop scan"})
		}
		hints = append(hints, FooterHint{Button: "X", Label: "Stop scan"})
	case strings.HasPrefix(focus, "t:"):
		hints = append(hints, FooterHint{Button: "A", Label: "Details"})
	case focus == "update":
		hints = append(hints, FooterHint{Button: "A", Label: "Check"})
	case strings.HasPrefix(focus, "scan:"):
		hints = append(hints, FooterHint{Button: "A", Label: "Scan"})
	default:
		hints = append(hints, FooterHint{Button: "A", Label: "Select"})
	}
	hints = append(hints, FooterHint{Button: "Y", Label: "Check updates"}, FooterHint{Button: "B", Label: "Back"})
	return hints
}

func antivirusActivate(config *Config, id string) {
	switch {
	case id == "update":
		if avCheckUpdates() {
			PlayActivateSound()
			ShowToast("Checking for updates…", ToastKindInfo)
		}
	case id == "stop":
		if avStopScan() {
			PlayBackSound()
			ShowToast("Stopping the scan…", ToastKindInfo)
		}
	case id == "scan:quick" || id == "scan:full":
		mode := avScanQuick
		if id == "scan:full" {
			mode = avScanFull
		}
		if avStartScan(mode) {
			PlayActivateSound()
			if mode == avScanFull {
				ShowToast("Full scan started — this can take a while", ToastKindInfo)
			} else {
				ShowToast("Quick scan started", ToastKindInfo)
			}
		}
	case strings.HasPrefix(id, "t:"):
		antivirusShowThreat(config, strings.TrimPrefix(id, "t:"))
	}
}

func antivirusShowThreat(config *Config, path string) {
	snap := avGetSnapshot()
	var t avThreat
	found := false
	for _, candidate := range snap.scan.threats {
		if candidate.Path == path {
			t, found = candidate, true
			break
		}
	}
	if !found {
		return
	}
	PlayActivateSound()
	var b strings.Builder
	if t.Description != "" {
		b.WriteString(t.Description + "\n\n")
	}
	b.WriteString("## File\n" + t.Path + "\n")
	b.WriteString("Severity: " + avSeverityLabel(t.Severity) + "\n")
	b.WriteString("Signature: " + t.SignatureID + "\n")
	if t.Size > 0 {
		b.WriteString("Size: " + formatSize(t.Size) + "\n")
	}
	if !t.ModTime.IsZero() {
		b.WriteString("Modified: " + t.ModTime.Format("2006-01-02 15:04") + "\n")
	}
	buttons := []tbxSheetButton{{label: "Close", primary: true}}
	switch {
	case t.Quarantined:
		b.WriteString("\n## Quarantine\nMoved to:\n" + t.QuarantinePath + "\n")
	case t.Quarantining:
		b.WriteString("\nMoving to quarantine…\n")
	case t.Archive != "":
		b.WriteString("\n## Archive\nThis file is inside " + t.Archive + ". Quarantine the archive itself on a computer, or remove the file inside it.\n")
	default:
		buttons = []tbxSheetButton{
			{label: "Close"},
			{label: "Quarantine", primary: true, run: func() { avQuarantineAsync(path) }},
		}
	}
	tbxOpenSheet(config, tbxSheetSpec{
		title: t.Name, subtitle: avSeverityLabel(t.Severity) + " threat", icon: "bug",
		body: strings.TrimSpace(b.String()), tall: true, buttons: buttons,
	})
}
