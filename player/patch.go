package main

// patch.go is the MISC -> Patch scene: a controller-first list of update
// classes, local actions, backups and diagnostics. It uses the shared design
// system (colors, rounded rects, fonts, toasts, footer) and never draws its
// own header/footer — the shared shell owns those.

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// FooterHint is one controller-hint group shared by the scene footer
// (extras.go) and the Patch scene's contextual hints.
type FooterHint struct {
	Button string
	Label  string
}

// Mouse hit targets, filled every frame by the Patch renderer.
var (
	patchRowRects    []sdl.Rect
	patchMenuRects   []sdl.Rect
	patchModalCard   sdl.Rect
	patchConfirmRect sdl.Rect
	patchCancelRect  sdl.Rect
)

// --- Patch scene state ---

var (
	patchSnap         *PatchSnapshot
	patchFocusIndex   int
	patchScrollY      int32
	patchLastRefresh  uint64
	patchModal        *patchModalState
	patchHoldStart    uint64
	patchHoldActive   bool
	patchHoldDuration = uint64(1000) // hold-to-confirm for high-risk actions
	patchInitDone     bool
)

// The confirmation modal's button focus, in visual order.
const (
	patchFocusConfirm = iota
	patchFocusCancel
)

// patchModalState is an active confirmation modal or package action menu.
type patchModalState struct {
	ID           string
	Title        string
	Body         string
	Confirm      string
	HighRisk     bool
	ConfirmFocus int
	// Menu: when set, the modal shows a vertical action menu instead of the
	// standard confirm/cancel buttons (package install/update/remove).
	Menu        []string
	MenuFocus   int
	PackageID   string
	PackageName string
}

// patchAction describes one top-level action row.
type patchAction struct {
	ID    string
	Label string
	Sub   string
}

func patchActions() []patchAction {
	actions := []patchAction{
		{ID: "check", Label: "Check for updates", Sub: "JukaHub releases · signed Patch repository"},
		{ID: "refresh", Label: "Refresh repository", Sub: "Download + verify the signed package index"},
		{ID: "editrepo", Label: "Edit packages.json", Sub: "Built-in editor · add your own packages (fonts, themes, tools, configs)"},
		{ID: "history", Label: "History & Rollback", Sub: "Transaction log with rollback to the last backup"},
		{ID: "repair", Label: "Verify & repair", Sub: "Validate config, tools, assets; clear stale downloads"},
		{ID: "components", Label: "Component versions", Sub: "App, launcher, tools and packages with SHA-256 digests"},
		{ID: "diagnostics", Label: "Export diagnostics", Sub: "Report + recent log for support · redacted, component digests"},
	}
	// The offline update channel leads the list (upch_ui.go).
	actions = append(upchPatchActions(), actions...)
	if patchState.LastUpdateVer != "" {
		actions = append(actions, patchAction{ID: "apply", Label: "Apply staged update", Sub: patchState.LastUpdateVer + " is staged and verified"})
	} else if updateAvailable() {
		actions = append(actions, patchAction{ID: "install", Label: "Install JukaHub update", Sub: availableUpdateLabel() + " · download & restart after you confirm"})
	}
	if patchSnap != nil && len(patchSnap.Backups) > 0 {
		actions = append(actions, patchAction{ID: "restore", Label: "Restore latest backup", Sub: "Reverts the most recent backup set"})
	}
	// yt-dlp is the one helper YouTube changes force us to update between
	// JukaHub releases. Only the copy in JukaHub's tools folder can be
	// replaced here; one the user installed elsewhere is theirs.
	path, managed := ytdlpManagedPath(appConfig)
	switch {
	case managed && path != "":
		sub := "Check GitHub for a newer release"
		if v := helperToolVersion("yt-dlp"); v != "" {
			sub = "Installed " + v
			if qjs := ytDlpJSRuntimePath(path); qjs != "" {
				if qv := ytdlpJSRuntimeInstalledVersion(qjs); qv != "" {
					sub += " · QuickJS-NG " + qv
				}
			}
			sub += " · check now"
		}
		actions = append(actions, patchAction{ID: "ytdlp", Label: "Update yt-dlp now", Sub: sub})
		actions = append(actions, patchAction{ID: "ytdlpreinstall", Label: "Reinstall yt-dlp", Sub: "Download the newest release again, even if this one reads as current"})
		if label, runtimeSub, ok := ytdlpJSRuntimeOffer(path); ok {
			actions = append(actions, patchAction{ID: "ytdlpjs", Label: label, Sub: runtimeSub})
		}
	case ytdlpTakeoverTarget(appConfig) != "":
		// A yt-dlp from PATH, or none: JukaHub can install its own copy.
		sub := "Download the newest release into JukaHub's tools folder"
		if path != "" {
			sub = "In use: " + path + " (not JukaHub's) · install JukaHub's own newest copy"
		}
		actions = append(actions, patchAction{ID: "ytdlp", Label: "Install latest yt-dlp", Sub: sub})
	}
	return actions
}

// patchFocusables returns all focusable items in visual order.
func patchFocusables() []string {
	var out []string
	for _, a := range patchActions() {
		out = append(out, "action:"+a.ID)
	}
	for _, r := range patchSnap.Rows {
		out = append(out, "row:"+string(r.Component))
	}
	// Package entries (apt-style install/update/remove targets).
	if patchSnap != nil {
		for _, p := range patchSnap.Packages {
			out = append(out, "pkg:"+p.ID)
		}
	}
	for _, b := range patchSnap.Backups {
		out = append(out, "backup:"+b)
	}
	return out
}

// patchClampFocus keeps patchFocusIndex in range.
func patchClampFocus() {
	n := len(patchFocusables())
	if n == 0 {
		patchFocusIndex = 0
		return
	}
	if patchFocusIndex < 0 {
		patchFocusIndex = 0
	}
	if patchFocusIndex >= n {
		patchFocusIndex = n - 1
	}
}

// patchCurrentFocus returns the focused item id ("action:x", "row:x", "backup:x").
func patchCurrentFocus() string {
	list := patchFocusables()
	patchClampFocus()
	if patchFocusIndex < 0 || patchFocusIndex >= len(list) {
		return ""
	}
	return list[patchFocusIndex]
}

// patchMove moves focus by delta, skipping unavailable rows.
func patchMove(delta int) {
	list := patchFocusables()
	if len(list) == 0 {
		return
	}
	// Skip disabled/unavailable rows so focus never lands on a dead item.
	next := patchFocusIndex
	for i := 0; i < len(list); i++ {
		next += delta
		if next < 0 {
			next = len(list) - 1
		}
		if next >= len(list) {
			next = 0
		}
		if patchFocusEnabled(list[next]) {
			break
		}
	}
	if next != patchFocusIndex {
		patchFocusIndex = next
		PlayNavSound()
	}
}

// patchFocusEnabled reports whether an item can be focused/activated.
func patchFocusEnabled(id string) bool {
	if strings.HasPrefix(id, "action:") {
		return true
	}
	if strings.HasPrefix(id, "backup:") {
		return true
	}
	if strings.HasPrefix(id, "row:") {
		comp := PatchComponent(strings.TrimPrefix(id, "row:"))
		for _, r := range patchSnap.Rows {
			if r.Component == comp {
				return r.Enabled
			}
		}
	}
	if strings.HasPrefix(id, "pkg:") {
		return true
	}
	return true
}

// --- Entry points called from main.go ---

// renderPatchScene renders the Patch scene body (background, header, list,
// modal). The shared status bar and footer are drawn by renderScene.
func renderPatchScene(renderer *sdl.Renderer, config *Config) {
	if !patchInitDone {
		patchSnap = BuildPatchSnapshot(config)
		patchInitDone = true
		// Even in safe mode, where the startup check never ran: the swap reads
		// the version-history limit from the mirror this fills.
		upchLoadPrefs(config)
	}
	if sdl.GetTicks64()-patchLastRefresh > 2000 {
		patchSnap = BuildPatchSnapshot(config)
		patchLastRefresh = sdl.GetTicks64()
	}
	patchClampFocus()

	// Home's backdrop, the one every screen stands on (ui_glass.go).
	drawAppBackdrop(renderer, config, screenWidth, screenHeight)

	contentY := int32(72)
	contentH := screenHeight - HomeFooterH - 16 - contentY
	contentTop := contentY
	contentBottom := contentY + contentH

	// Section header: Patch + device + busy/status line.
	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	if font == nil || medium == nil {
		return
	}

	titleStr := "Patch"
	subStr := "Update and repair JukaHub"
	if patchSnap != nil {
		subStr += "  ·  " + deviceDisplayName(patchSnap.Device)
	}
	renderText(renderer, config, medium, titleStr, ColorTextPrimary(), 24, contentTop+2)
	titleW, _, _ := measureUIText(medium, titleStr)
	renderText(renderer, config, font, subStr, ColorTextSecondary(), 24+int32(titleW)+24,
		contentTop+2+int32(medium.Ascent()-font.Ascent()))

	// The second header line starts under the first, whatever the font size.
	statusY := contentTop + 6 + max(int32(medium.Height()), int32(font.Height())+6)
	statusLine := hintSentence("Local checks only · press %s on a row for details", "A", "Details")
	if label := CurrentPatchBusyLabel(); label != "" {
		statusLine = label
	} else if patchState.LastCheckAt != "" {
		statusLine = "Last check: " + patchState.LastCheckAt[:16]
	}
	if patchState.LastCheckError != "" {
		statusLine = patchState.LastCheckError
	}
	renderText(renderer, config, font, statusLine, ColorTextTertiary(), 24, statusY)

	listTop := statusY + int32(font.Height()) + 6
	listH := contentBottom - listTop

	// Build rows for the list (actions, update classes, packages, backups).
	type uiRow struct {
		id     string
		title  string
		sub    string
		right  string // status/right-aligned text
		risk   string
		status PatchRowStatus
	}
	var rows []uiRow
	// Action rows: the footer badge already names "A Open" for whichever row
	// is focused, so repeating it inside every row just said Open twice.
	for _, a := range patchActions() {
		rows = append(rows, uiRow{id: "action:" + a.ID, title: a.Label, sub: a.Sub})
	}
	// Update class rows.
	if patchSnap != nil {
		for _, r := range patchSnap.Rows {
			avail := r.Available
			if avail == "" {
				avail = "—"
			}
			rows = append(rows, uiRow{
				id:     "row:" + string(r.Component),
				title:  ComponentDisplayName(r.Component),
				sub:    fmt.Sprintf("Installed %s · %s", r.Installed, r.Source),
				right:  string(r.Status),
				risk:   r.Risk,
				status: r.Status,
			})
		}
	}
	// Package rows (install/update/remove).
	if patchSnap != nil {
		for _, p := range patchSnap.Packages {
			status := StatusAvailable
			right := hintLine(FooterHint{"A", "Install"})
			installed, current, known := packageStatusFor(&p)
			switch {
			case !known:
				// The checksum check runs in the background; claiming "Install"
				// here would offer to install a package that is already there.
				status = StatusUnavailable
				right = "Checking…"
			case installed && current:
				status = StatusCurrent
				right = "Installed · " + hintLine(FooterHint{"A", "Menu"})
			case installed:
				status = StatusAvailable
				right = "Update · " + hintLine(FooterHint{"A", "Menu"})
			case PackageFilesMissing(&p):
				status = StatusAvailable
				right = "Files missing · " + hintLine(FooterHint{"A", "Menu"})
			}
			rows = append(rows, uiRow{
				id:     "pkg:" + p.ID,
				title:  p.Name,
				sub:    fmt.Sprintf("v%s · %s", p.Version, p.Description),
				right:  right,
				status: status,
			})
		}
	}
	// Backup rows.
	for _, b := range patchSnap.Backups {
		rows = append(rows, uiRow{id: "backup:" + b, title: "Backup " + b, sub: "Restore this backup set",
			right: hintLine(FooterHint{"A", "Restore"})})
	}
	if len(rows) == 0 {
		renderText(renderer, config, font, "Nothing to show.", ColorTextSecondary(), 24, listTop+20)
		return
	}

	// A row holds two lines in the interface fonts, so it takes its height
	// from them: a fixed 64 left the second line on the bottom border.
	titleH, subH := int32(medium.Height()), int32(font.Height())
	rowH := max(int32(64), titleH+subH+20)
	rowGap := int32(10)
	visible := int(listH / (rowH + rowGap))
	if visible < 1 {
		visible = 1
	}
	focusID := patchCurrentFocus()
	focusRow := 0
	for i, r := range rows {
		if r.id == focusID {
			focusRow = i
			break
		}
	}
	// Keep focused row visible.
	if focusRow < int(patchScrollY/(rowH+rowGap)) {
		patchScrollY = int32(focusRow) * (rowH + rowGap)
	}
	if focusRow >= int(patchScrollY/(rowH+rowGap))+visible {
		patchScrollY = int32(focusRow-visible+1) * (rowH + rowGap)
	}
	if patchScrollY < 0 {
		patchScrollY = 0
	}

	// Render rows inside the clipped viewport. The rects are kept for mouse
	// hit-testing, which the scene previously did not support at all.
	patchRowRects = make([]sdl.Rect, len(rows))
	renderWithClip(renderer, 24, listTop, screenWidth-48, listH, func(r *sdl.Renderer) {
		for i, row := range rows {
			y := listTop - patchScrollY + int32(i)*(rowH+rowGap)
			if y+rowH < listTop || y > listTop+listH {
				continue
			}
			patchRowRects[i] = sdl.Rect{X: 24, Y: y, W: screenWidth - 48, H: rowH}
			focused := row.id == focusID
			bg := ColorCard
			border := ColorBorder
			thick := int32(1)
			if focused {
				bg = ColorCardFocus
				border = ColorAccent
				thick = 3
			}
			fillRoundedRect(r, 24, y, screenWidth-48, rowH, RadiusMD, bg)
			strokeRoundedRect(r, 24, y, screenWidth-48, rowH, RadiusMD, thick, border)

			// Risk chip (system updates stand out).
			// Inset from the row's edge, clear of the 3px focus border.
			chipX := int32(40)
			chipY := y + (rowH-22)/2
			riskColor := ColorTextSecondary()
			if row.risk == "System Update" {
				riskColor = WarningInk()
			}
			chipW := int32(0)
			if row.risk != "" {
				ch, _, _ := measureUIText(font, row.risk)
				chipW = int32(ch) + 16
				fillRoundedRect(r, chipX, chipY, chipW, 22, 11, ColorIconSurface)
				renderText(r, config, font, row.risk, riskColor, chipX+8, chipY+1)
			}
			textX := chipX + chipW + 12
			if chipW == 0 {
				textX = chipX
			}
			titleColor := ColorTextPrimary()
			if !patchFocusEnabled(row.id) {
				titleColor = ColorTextTertiary()
			}
			renderText(r, config, medium, row.title, titleColor, textX, y+9)
			renderText(r, config, font, row.sub, ColorTextSecondary(), textX, y+11+titleH)
			_ = row
		}
	})
	// The update channel's row (always the first) carries its download's bar.
	if len(patchRowRects) > 0 {
		upchDrawChannelProgress(renderer, patchRowRects[0], listTop, listH)
	}

	// Right-side status text for focused row (drawn after rows so it stays crisp).
	for i, row := range rows {
		if row.id != focusID {
			continue
		}
		y := listTop - patchScrollY + int32(i)*(rowH+rowGap)
		if y+rowH < listTop || y > listTop+listH {
			continue
		}
		statusColor := ColorTextSecondary()
		switch row.status {
		case StatusAvailable, StatusStaged:
			statusColor = SuccessInk()
		case StatusFailed:
			statusColor = DangerInk()
		case StatusUnavailable:
			statusColor = ColorTextTertiary()
		}
		sw, _, _ := measureUIText(font, row.right)
		renderText(renderer, config, font, row.right, statusColor, screenWidth-24-int32(sw), y+(rowH-subH)/2)
	}

	// Scrollbar when the list overflows.
	totalH := int32(len(rows))*(rowH+rowGap) - rowGap
	if totalH > listH {
		barH := int32(float64(listH) * float64(listH) / float64(totalH))
		barY := listTop + int32(float64(listH-barH)*float64(patchScrollY)/float64(totalH-listH))
		fillRoundedRect(renderer, screenWidth-12, barY, 4, barH, 2, WithAlpha(ColorAccent, 140))
	}

	// The update channel's sheets, under the modal that confirms their actions.
	upchRenderSheet(renderer, config)
	// Modal overlay (drawn last, on top of everything in the scene).
	renderPatchModal(renderer, config, font, medium)
}

// patchModalLayout is the measured confirmation card. The height follows the
// wrapped body, so a long explanation is readable instead of being cut after
// two rune-split lines — the dialog asks before replacing files, and its reason
// is the part that must not be lost.
type patchModalLayout struct {
	card  sdl.Rect
	lines []string
	lineH int32
	textY int32
}

func layoutPatchModal(font *ttf.Font, body string) patchModalLayout {
	const (
		minH    = int32(300)
		bodyTop = int32(66)
		btnZone = int32(88) // button row plus its bottom padding
	)
	w := int32(720)
	if w > screenWidth-48 {
		w = screenWidth - 48
	}
	lineH := int32(font.Height()) + 4
	// Cap the measure so a pathological body cannot produce thousands of lines
	// just to be clamped to the screen below.
	lines := wrapTextLines(font, body, w-48, 14)
	h := minH
	if need := bodyTop + int32(len(lines))*lineH + btnZone; need > h {
		h = need
	}
	if maxH := screenHeight - 64; h > maxH {
		h = maxH
	}
	// If the screen clipped the card, re-wrap to what actually fits so the
	// overflow shows as an ellipsis instead of vanishing under the buttons.
	if fit := int((h - bodyTop - btnZone) / lineH); fit < len(lines) {
		if fit < 1 {
			fit = 1
		}
		lines = wrapTextLines(font, body, w-48, fit)
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return patchModalLayout{
		card:  sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h},
		lines: lines,
		lineH: lineH,
		textY: (screenHeight-h)/2 + bodyTop,
	}
}

// renderPatchModal draws the active confirmation modal.
func renderPatchModal(renderer *sdl.Renderer, config *Config, font, medium *ttf.Font) {
	m := patchModal
	if m == nil || font == nil {
		return
	}
	layout := layoutPatchModal(font, m.Body)
	patchModalCard = layout.card
	x, y, w, h := layout.card.X, layout.card.Y, layout.card.W, layout.card.H

	// Scrim.
	renderer.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	renderer.SetDrawColor(ColorBackground.R, ColorBackground.G, ColorBackground.B, 190)
	renderer.FillRect(&sdl.Rect{X: 0, Y: 0, W: screenWidth, H: screenHeight})

	fillRoundedRect(renderer, x, y, w, h, RadiusLG, ColorCard)
	strokeRoundedRect(renderer, x, y, w, h, RadiusLG, 1, ColorBorder)
	renderer.SetDrawColor(ColorAccent.R, ColorAccent.G, ColorAccent.B, 255)
	renderer.FillRect(&sdl.Rect{X: x, Y: y, W: w, H: 3})

	renderText(renderer, config, medium, ellipsize(medium, m.Title, w-48), ColorTextPrimary(), x+24, y+20)

	textY := layout.textY
	renderWithClip(renderer, x+24, textY, w-48, h-160, func(r *sdl.Renderer) {
		for _, l := range layout.lines {
			renderText(r, config, font, l, ColorTextSecondary(), x+24, textY)
			textY += layout.lineH
		}
	})

	patchMenuRects = nil
	patchConfirmRect, patchCancelRect = sdl.Rect{}, sdl.Rect{}

	// Package action menu: vertical action rows instead of confirm/cancel.
	if len(m.Menu) > 0 {
		menuY := y + h - 64 - int32(len(m.Menu))*44
		patchMenuRects = make([]sdl.Rect, len(m.Menu))
		for i, item := range m.Menu {
			itemY := menuY + int32(i)*44
			patchMenuRects[i] = sdl.Rect{X: x + 24, Y: itemY, W: w - 48, H: 38}
			focused := i == m.MenuFocus
			bg := ColorCardFocus
			if focused {
				bg = ColorCardFocus
				ring := sdl.Rect{X: x + 24, Y: itemY, W: w - 48, H: 38}
				strokeRoundedRectAt(renderer, ring, homeFocusGlide.apply(ring), RadiusMD, 2, ColorAccent)
			} else {
				strokeRoundedRect(renderer, x+24, itemY, w-48, 38, RadiusMD, 1, ColorBorder)
			}
			fillRoundedRect(renderer, x+24, itemY, w-48, 38, RadiusMD, bg)
			itemColor := ColorTextPrimary()
			if item == "Remove" {
				itemColor = DangerInk()
			}
			item = ellipsize(font, item, w-48)
			iw, _, _ := measureUIText(font, item)
			renderText(renderer, config, font, item, itemColor, x+24+(w-48-int32(iw))/2, itemY+9)
		}
		return
	}

	// Confirm / cancel buttons.
	btnY := y + h - 64
	btnH := int32(40)
	confirmW := int32(220)
	cancelW := int32(140)
	confirmX := x + w - confirmW - 24
	cancelX := confirmX - cancelW - 16
	patchConfirmRect = sdl.Rect{X: confirmX, Y: btnY, W: confirmW, H: btnH}
	patchCancelRect = sdl.Rect{X: cancelX, Y: btnY, W: cancelW, H: btnH}

	// Confirm button: hold-to-confirm for high-risk actions.
	confirmLabel := m.Confirm
	if m.HighRisk {
		progress := float64(0)
		if patchHoldActive {
			elapsed := sdl.GetTicks64() - patchHoldStart
			if elapsed >= patchHoldDuration {
				progress = 1
			} else {
				progress = float64(elapsed) / float64(patchHoldDuration)
			}
		}
		if patchHoldActive && progress >= 1 {
			confirmLabel = "Release A to confirm"
		} else if patchHoldActive {
			confirmLabel = hintSentence("Hold %s…", "A", "Confirm")
		} else {
			confirmLabel = hintSentence("Hold %s to confirm", "A", "Confirm")
		}
		UIButton(renderer, config, patchConfirmRect, confirmLabel, UIButtonStyle{
			Variant:      UIButtonCustom,
			Fill:         ColorAccent,
			HoverFill:    ColorAccent,
			FocusFill:    ColorAccent,
			Border:       WithAlpha(ColorAccent, 220),
			LabelColor:   ColorTextInverse(),
			Font:         font,
			Radius:       RadiusMD,
			Progress:     progress,
			ProgressFill: lighten(ColorAccent, 30),
		}, UIButtonState{Focused: m.ConfirmFocus == patchFocusConfirm})
	} else {
		UIButton(renderer, config, patchConfirmRect, confirmLabel, UIButtonStyle{
			Variant:    UIButtonCustom,
			Fill:       ColorCardFocus,
			Border:     ColorAccent,
			LabelColor: ColorTextPrimary(),
			Font:       font,
			Radius:     RadiusMD,
		}, UIButtonState{Focused: m.ConfirmFocus == patchFocusConfirm})
	}
	UIButton(renderer, config, patchCancelRect, "Cancel", UIButtonStyle{
		Variant:    UIButtonCustom,
		Fill:       ColorIconSurface,
		LabelColor: ColorTextSecondary(),
		Font:       font,
		Radius:     RadiusMD,
	}, UIButtonState{Focused: m.ConfirmFocus == patchFocusCancel})
}

// --- Input ---

// patchCloseModal dismisses the active modal. B, Escape and a click outside a
// menu all end here, so no menu carries a "Cancel" row saying the same thing.
func patchCloseModal() {
	if patchModal == nil {
		return
	}
	patchModal = nil
	patchHoldActive = false
	PlayBackSound()
}

// patchModalMoveFocus moves the confirmation modal between Confirm and
// Cancel, kept in range. A modal menu uses patchMenuMove instead.
func patchModalMoveFocus(delta int) {
	if patchModal == nil || len(patchModal.Menu) > 0 {
		return
	}
	next := patchModal.ConfirmFocus + delta
	if next < patchFocusConfirm {
		next = patchFocusConfirm
	}
	if next > patchFocusCancel {
		next = patchFocusCancel
	}
	if next != patchModal.ConfirmFocus {
		patchModal.ConfirmFocus = next
		if next == patchFocusCancel {
			patchHoldActive = false
		}
		PlayNavSound()
	}
}

// patchMenuMove moves the modal menu's focus by delta, kept in range.
func patchMenuMove(delta int) {
	if patchModal == nil || len(patchModal.Menu) == 0 {
		return
	}
	focus := patchModal.MenuFocus + delta
	if focus < 0 {
		focus = 0
	}
	if focus >= len(patchModal.Menu) {
		focus = len(patchModal.Menu) - 1
	}
	patchModal.MenuFocus = focus
}

// handlePatchMouse handles clicks on the Patch list and modals. It returns true
// when the click was consumed.
func handlePatchMouse(mx, my int32, config *Config) bool {
	if patchModal != nil {
		if len(patchModal.Menu) > 0 {
			for i, r := range patchMenuRects {
				if r.W > 0 && pointInRect(mx, my, r) {
					patchModal.MenuFocus = i
					PlayActivateSound()
					patchConfirmModal()
					return true
				}
			}
			// No "Cancel" row: a click outside the card is the way out.
			if patchModalCard.W > 0 && !pointInRect(mx, my, patchModalCard) {
				patchCloseModal()
			}
			return true // the rest of the modal swallows clicks behind it
		}
		if patchConfirmRect.W > 0 && pointInRect(mx, my, patchConfirmRect) {
			if patchModal != nil {
				patchModal.ConfirmFocus = patchFocusConfirm
			}
			PlayActivateSound()
			patchConfirmModal()
			return true
		}
		if patchCancelRect.W > 0 && pointInRect(mx, my, patchCancelRect) {
			if patchModal != nil {
				patchModal.ConfirmFocus = patchFocusCancel
			}
			patchCloseModal()
			return true
		}
		return true
	}
	if upchSheetOpen() {
		return upchSheetMouse(mx, my)
	}
	for i, r := range patchRowRects {
		if r.W <= 0 || !pointInRect(mx, my, r) {
			continue
		}
		patchFocusIndex = i
		patchClampFocus()
		patchActivate(config)
		return true
	}
	return false
}

// handlePatchKey processes keyboard input for the Patch scene. Returns true
// when consumed.
func handlePatchKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	if patchModal != nil {
		if len(patchModal.Menu) > 0 {
			switch e.Keysym.Sym {
			case sdl.K_UP:
				patchMenuMove(-1)
			case sdl.K_DOWN:
				patchMenuMove(1)
			case sdl.K_RETURN, sdl.K_SPACE:
				patchConfirmModal()
			case sdl.K_ESCAPE, sdl.K_b:
				patchCloseModal()
			}
			return true
		}
		switch e.Keysym.Sym {
		case sdl.K_ESCAPE, sdl.K_b:
			patchCloseModal()
			return true
		case sdl.K_LEFT:
			patchModalMoveFocus(1)
			return true
		case sdl.K_RIGHT:
			patchModalMoveFocus(-1)
			return true
		case sdl.K_RETURN, sdl.K_SPACE:
			if patchModal.ConfirmFocus == patchFocusCancel {
				patchCloseModal()
				return true
			}
			if patchModal.HighRisk {
				// Enter holds like the pad's A: the press starts the
				// hold-to-confirm, which completes on its own. Without it a
				// keyboard could never confirm an install or a rollback.
				if !patchHoldActive {
					patchHoldActive = true
					patchHoldStart = sdl.GetTicks64()
				}
				return true
			}
			patchConfirmModal()
			return true
		}
		return true
	}
	if upchSheetOpen() {
		return upchSheetKey(e)
	}
	switch e.Keysym.Sym {
	case sdl.K_UP:
		patchMove(-1)
	case sdl.K_DOWN:
		patchMove(1)
	case sdl.K_PAGEUP:
		patchMove(-6)
	case sdl.K_PAGEDOWN:
		patchMove(6)
	case sdl.K_RETURN, sdl.K_SPACE:
		patchActivate(config)
	case sdl.K_ESCAPE:
		goBackScene(config)
		return true
	default:
		return false
	}
	return true
}

// handlePatchController processes controller input for the Patch scene.
func handlePatchController(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	if patchModal != nil {
		if len(patchModal.Menu) > 0 {
			switch e.Button {
			case sdl.CONTROLLER_BUTTON_DPAD_UP:
				patchMenuMove(-1)
			case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
				patchMenuMove(1)
			case sdl.CONTROLLER_BUTTON_A:
				patchConfirmModal()
			case sdl.CONTROLLER_BUTTON_B:
				patchCloseModal()
			}
			return true
		}
		switch e.Button {
		case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
			patchModalMoveFocus(1)
			return true
		case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
			patchModalMoveFocus(-1)
			return true
		case sdl.CONTROLLER_BUTTON_B:
			patchCloseModal()
			return true
		case sdl.CONTROLLER_BUTTON_A:
			if patchModal.ConfirmFocus == patchFocusCancel {
				patchCloseModal()
				return true
			}
			if patchModal.HighRisk {
				// One press starts one hold; a press that arrives while it
				// runs (a queued one, a repeat) must not restart the clock and
				// leave the bar climbing for ever.
				if !patchHoldActive {
					patchHoldActive = true
					patchHoldStart = sdl.GetTicks64()
					logPatch("patch: A down on %q, holding to confirm", patchModal.ID)
				}
			} else {
				patchConfirmModal()
			}
			return true
		}
		return true
	}
	if upchSheetOpen() {
		return upchSheetController(e)
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		patchMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		patchMove(1)
	case sdl.CONTROLLER_BUTTON_LEFTSHOULDER:
		patchMove(-1)
	case sdl.CONTROLLER_BUTTON_RIGHTSHOULDER:
		patchMove(1)
	case sdl.CONTROLLER_BUTTON_A:
		patchActivate(config)
	case sdl.CONTROLLER_BUTTON_B:
		goBackScene(config)
		return true
	default:
		return false
	}
	return true
}

// handlePatchHoldUpdate must be called every frame while a high-risk modal is
// active; it completes the confirmation once the hold duration elapses.
func handlePatchHoldUpdate() {
	if patchModal == nil || !patchModal.HighRisk || !patchHoldActive {
		return
	}
	if sdl.GetTicks64()-patchHoldStart >= patchHoldDuration {
		logPatch("patch: hold confirmed %q after %d ms", patchModal.ID, sdl.GetTicks64()-patchHoldStart)
		patchHoldActive = false
		patchConfirmModal()
	}
}

// patchHoldButtonUp completes or ends the hold on the release of A. The button
// says "Release A to confirm", so letting go must be what confirms it: the
// frame that sees the full bar can be the very frame the finger leaves, and a
// press a control profile delivers on the release would otherwise never reach
// handlePatchHoldUpdate at all. It reports whether it took the release.
func patchHoldButtonUp(e *sdl.ControllerButtonEvent) bool {
	if e == nil || e.Button != sdl.CONTROLLER_BUTTON_A {
		return false
	}
	if patchModal == nil || !patchModal.HighRisk || !patchHoldActive || patchModal.ConfirmFocus == patchFocusCancel {
		return false
	}
	patchHoldActive = false
	elapsed := sdl.GetTicks64() - patchHoldStart
	if elapsed >= patchHoldDuration {
		logPatch("patch: hold confirmed %q on release after %d ms", patchModal.ID, elapsed)
		patchConfirmModal()
		return true
	}
	// Let go too soon: nothing is installed, and the person is told why
	// instead of being left with a button that seemed dead.
	logPatch("patch: A let go after %d ms of the %d ms hold; nothing confirmed", elapsed, patchHoldDuration)
	ShowToast(hintSentence("Hold %s for a full second to confirm", "A", "Confirm"), ToastKindInfo)
	return true
}

// openInstallUpdateModal asks for confirmation before anything is downloaded.
// The automatic check only advertises a release; this modal is the point where
// the user says yes.
func openInstallUpdateModal() {
	patchModal = &patchModalState{
		ID:       "confirm-install-app",
		Title:    "Install JukaHub " + availableUpdateLabel() + "?",
		Body:     "Downloads the release, replaces the JukaHub files and restarts the app.\n\nNothing is installed until you confirm. Backup and rollback are automatic.",
		Confirm:  "Download & Install",
		HighRisk: true,
	}
}

// patchConfirmModal executes the confirmed modal action.
func patchConfirmModal() {
	m := patchModal
	if m == nil {
		return
	}
	patchModal = nil
	patchHoldActive = false
	// Package action menu: A on a menu item runs the chosen action.
	if len(m.Menu) > 0 {
		action := ""
		if m.MenuFocus >= 0 && m.MenuFocus < len(m.Menu) {
			action = m.Menu[m.MenuFocus]
		}
		switch action {
		case "Rollback last transaction":
			patchModal = &patchModalState{
				ID:       "confirm-rollback",
				Title:    "Roll back the last transaction?",
				Body:     "Restores the files from the transaction's backup set. Any user edits made after the transaction are preserved unless they conflict.",
				Confirm:  "Roll back",
				HighRisk: true,
			}
		case "Update", "Reinstall":
			// Reinstall is the same install over a current copy.
			patchRunInstall(m.PackageID)
		case "Remove":
			patchModal = &patchModalState{
				ID:        "confirm-remove",
				Title:     "Remove " + m.PackageName + "?",
				Body:      "Removes the package's managed files. A backup is created first so the removal can be rolled back.",
				Confirm:   "Remove",
				HighRisk:  true,
				PackageID: m.PackageID,
			}
		case "Forget":
			patchModal = &patchModalState{
				ID:        "confirm-forget",
				Title:     "Forget " + m.PackageName + "?",
				Body:      "The package's files are already gone; this only removes its install record.",
				Confirm:   "Forget",
				HighRisk:  false,
				PackageID: m.PackageID,
			}
		}
		return
	}
	switch m.ID {
	case "confirm-install-app":
		RunPatchOp("Installing JukaHub update", func(ctx context.Context) error {
			return InstallAvailableJukaHubUpdate(ctx, appConfig)
		})
	case "confirm-swap":
		RunPatchOp("Applying staged update", func(ctx context.Context) error {
			return OpApplyStagedSwap(ctx, appConfig)
		})
	case "confirm-restore":
		name := m.Body // body holds the backup set name
		RunPatchOp("Restoring backup", func(ctx context.Context) error {
			return OpRestoreBackup(ctx, appConfig, name)
		})
	case "repair-report":
		// informational; nothing to run
	case "components-info":
		// The card shows short digests so it stays readable; the clipboard copy
		// carries the full hashes a maintainer needs to check a build.
		if err := copyTextToClipboard(componentVersionsText(appConfig, true), "Patch"); err == nil {
			ShowToast("Component report copied", ToastKindSuccess)
		} else {
			ShowToast("Could not copy the component report", ToastKindWarning)
		}
	case "confirm-install":
		RunPatchOp("Installing package", func(ctx context.Context) error {
			return OpInstallPackage(ctx, appConfig, m.PackageID)
		})
	case "confirm-remove":
		RunPatchOp("Removing package", func(ctx context.Context) error {
			return OpRemovePackage(ctx, appConfig, m.PackageID)
		})
	case "confirm-forget":
		RunPatchOp("Forgetting package", func(ctx context.Context) error {
			// Files are already gone; just drop the install record.
			p, _, _ := findPackageByID(m.PackageID)
			name := m.PackageName
			if p != nil {
				name = p.Name
			}
			if err := dbRemoveInstalled(name); err != nil {
				return err
			}
			patchEventSafe(PatchEvent{Kind: PatchEventSnap, Snap: BuildPatchSnapshot(appConfig)})
			return nil
		})
	case "confirm-rollback":
		RunPatchOp("Rolling back transaction", func(ctx context.Context) error { return OpRollbackTx(ctx, appConfig) })
	default:
		// Confirmations raised by the update channel's sheets (upch_ui.go).
		upchModalConfirmed(m.ID)
	}
}

// patchRunInstall installs (or reinstalls) a package now. The press on the row
// or the menu is the confirmation: an install only adds files under JukaHub's
// own folders, and every transaction keeps a backup set to roll back to.
func patchRunInstall(pkgID string) {
	RunPatchOp("Installing package", func(ctx context.Context) error {
		return OpInstallPackage(ctx, appConfig, pkgID)
	})
}

// openPatchHistory shows the transaction history and offers a rollback action
// when a committed transaction with a backup exists.
func openPatchHistory(config *Config) {
	txs := dbTransactions()
	if len(txs) == 0 {
		ShowToast("No transactions yet", ToastKindInfo)
		return
	}
	var sb strings.Builder
	for _, tx := range txs[:minInt(len(txs), 8)] {
		sb.WriteString(fmt.Sprintf("%s  %-9s %s  [%s]\n", shortTime(tx.At), tx.Op, strings.Join(tx.Packages, ", "), tx.Result))
	}
	menu := []string{"Close"}
	rollbackAvailable := false
	for _, tx := range txs {
		if tx.Result == "committed" && tx.BackupSet != "" {
			rollbackAvailable = true
			break
		}
	}
	if rollbackAvailable {
		menu = append([]string{"Rollback last transaction"}, menu...)
	}
	patchModal = &patchModalState{
		ID:    "history",
		Title: "History & Rollback",
		Body:  strings.TrimRight(sb.String(), "\n"),
		Menu:  menu, MenuFocus: 0,
	}
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// shortTime renders an RFC3339 timestamp compactly.
func shortTime(s string) string {
	if len(s) >= 16 {
		return s[:16]
	}
	return s
}

// patchActivate runs the focused item.
func patchActivate(config *Config) {
	id := patchCurrentFocus()
	if id == "" {
		return
	}
	PlayActivateSound()
	switch {
	case strings.HasPrefix(id, "action:"):
		action := strings.TrimPrefix(id, "action:")
		switch action {
		case "check":
			RunPatchOp("Checking for updates", func(ctx context.Context) error {
				err := OpCheckUpdates(ctx, config)
				// A release found now may be downloaded ahead (upch.go).
				upchNudge()
				return err
			})
		case "refresh":
			RunPatchOp("Refreshing repository", func(ctx context.Context) error { return OpRefreshSignedRepo(ctx, config) })
		case "history":
			openPatchHistory(config)
		case "editrepo":
			openPatchRepoEditor(config)
		case "repair":
			RunPatchOp("Repairing JukaHub", func(ctx context.Context) error { return OpRepair(ctx, config) })
		case "components":
			patchModal = &patchModalState{
				ID:      "components-info",
				Title:   "Component versions",
				Body:    componentVersionsText(config, false),
				Confirm: "Copy report",
			}
		case "diagnostics":
			RunPatchOp("Exporting diagnostics", func(ctx context.Context) error { return OpExportDiagnostics(ctx, config) })
		case "ytdlp":
			patchYtDlpUpdate(config)
		case "ytdlpreinstall":
			patchYtDlpReinstall(config)
		case "ytdlpjs":
			patchYtDlpJSRuntime(config)
		case "apply":
			patchModal = &patchModalState{
				ID:       "confirm-swap",
				Title:    "Update JukaHub to " + patchState.LastUpdateVer + "?",
				Body:     "Applying replaces the running executable and restarts JukaHub.\n\nBackup and rollback are automatic.",
				Confirm:  "Apply & Restart",
				HighRisk: true,
			}
		case "install":
			openInstallUpdateModal()
		case "restore":
			if len(patchSnap.Backups) > 0 {
				name := patchSnap.Backups[0]
				patchModal = &patchModalState{
					ID:       "confirm-restore",
					Title:    "Restore backup " + name + "?",
					Body:     name,
					Confirm:  "Restore",
					HighRisk: true,
				}
			}
		default:
			// The update channel's rows (upch_ui.go).
			upchActivateAction(config, action)
		}
	case strings.HasPrefix(id, "row:"):
		comp := PatchComponent(strings.TrimPrefix(id, "row:"))
		patchRowActivate(config, comp)
	case strings.HasPrefix(id, "pkg:"):
		pkgID := strings.TrimPrefix(id, "pkg:")
		p, _, err := findPackageByID(pkgID)
		if err != nil {
			ShowToast(err.Error(), ToastKindError)
			return
		}
		// A press may land before the background check has finished; the menu
		// has to be right, so this one-off falls back to the direct check.
		installed, current, known := packageStatusFor(p)
		if !known {
			installed, current = packageStatusProbe(p)
		}
		if !installed {
			// The row already says what A does, and an install is backed up and
			// reversible: no one-entry menu asking the same question again.
			patchRunInstall(p.ID)
			return
		}
		// Only an installed package has a choice to make. B, Escape or a click
		// outside the menu closes it, so there is no "Cancel" row.
		var menu []string
		if PackageFilesMissing(p) {
			menu = []string{"Reinstall", "Forget"}
		} else {
			primary := "Update"
			if current {
				primary = "Reinstall"
			}
			menu = []string{primary, "Remove"}
		}
		patchModal = &patchModalState{
			ID:          "pkg-menu",
			Title:       p.Name + "  v" + p.Version,
			Body:        p.Description,
			Menu:        menu,
			MenuFocus:   0,
			PackageID:   p.ID,
			PackageName: p.Name,
		}
	case strings.HasPrefix(id, "backup:"):
		name := strings.TrimPrefix(id, "backup:")
		patchModal = &patchModalState{
			ID:       "confirm-restore",
			Title:    "Restore backup " + name + "?",
			Body:     name,
			Confirm:  "Restore",
			HighRisk: true,
		}
	}
}

// patchRowActivate handles A on an update-class row.
func patchRowActivate(config *Config, comp PatchComponent) {
	row := patchRowFor(comp)
	if row == nil || !row.Enabled {
		return
	}
	switch comp {
	case ComponentApp:
		if patchState.LastUpdateVer != "" {
			patchModal = &patchModalState{
				ID:       "confirm-swap",
				Title:    "Update JukaHub to " + patchState.LastUpdateVer + "?",
				Body:     "Applying replaces the running executable and restarts JukaHub.",
				Confirm:  "Apply & Restart",
				HighRisk: true,
			}
			return
		}
		if updateAvailable() {
			openInstallUpdateModal()
			return
		}
		RunPatchOp("Checking for updates", func(ctx context.Context) error { return OpCheckUpdates(ctx, config) })
	case ComponentAssets:
		RunPatchOp("Verifying config & assets", func(ctx context.Context) error { return OpVerifyAssets(ctx, config) })
	case ComponentTools:
		RunPatchOp("Verifying helper tools", func(ctx context.Context) error { return OpVerifyTools(ctx, config) })
	case ComponentPackages:
		openPatchRepoEditor(config)
	}
}

func patchRowFor(comp PatchComponent) *PatchRow {
	if patchSnap == nil {
		return nil
	}
	for i := range patchSnap.Rows {
		if patchSnap.Rows[i].Component == comp {
			return &patchSnap.Rows[i]
		}
	}
	return nil
}

// openPatchRepoEditor opens packages.json in the built-in text editor. It used
// to move the user to the Files screen with the state folder open, which is not
// an editor: on the device there was nothing to open the file with, and the
// desktop build only offered the path text. Patch re-reads its snapshot from
// disk every couple of seconds, so a save shows up without leaving the scene.
func openPatchRepoEditor(config *Config) {
	path := mustRepoPath()
	if _, err := os.Stat(path); err != nil {
		// The starter index is written on first Patch use; create it here too so
		// the row does what it says instead of turning the user away.
		ensureDefaultRepo()
		if _, err := os.Stat(path); err != nil {
			ShowToast("No packages.json yet — created on first Patch use", ToastKindInfo)
			return
		}
	}
	fileEditorOpen(path)
}

// --- Event handling (called from the main loop each frame) ---

// patchDrainEvents drains the worker event channel and applies updates.
func patchDrainEvents() {
	DrainPatchEvents(func(ev PatchEvent) {
		switch ev.Kind {
		case PatchEventState:
			if ev.Row != "" && patchSnap != nil {
				for i := range patchSnap.Rows {
					if patchSnap.Rows[i].Component == ev.Row && ev.Status != "" {
						patchSnap.Rows[i].Status = ev.Status
					}
				}
			}
		case PatchEventToast:
			kind := ToastKindInfo
			if strings.Contains(ev.Text, "failed") || strings.Contains(ev.Text, "error") {
				kind = ToastKindError
			}
			ShowToast(ev.Text, kind)
		case PatchEventModal:
			if ev.Modal != nil {
				patchModal = &patchModalState{
					ID:       ev.Modal.ID,
					Title:    ev.Modal.Title,
					Body:     ev.Modal.Body,
					Confirm:  ev.Modal.Confirm,
					HighRisk: ev.Modal.HighRisk,
				}
			}
		case PatchEventSnap:
			if ev.Snap != nil {
				patchSnap = ev.Snap
			}
		}
	})
	handlePatchHoldUpdate()
}

// PatchSceneFrame is called from the main loop every frame. It drains Patch
// worker events on every scene so background work (including the automatic
// updater) can publish toasts and snapshots no matter where the user is; the
// hold-to-confirm progress only advances while Patch owns the modal.
func PatchSceneFrame() {
	patchDrainEvents()
	// The update channel's background results and sheet upkeep (upch_ui.go):
	// they never pile up while Patch is not drawn.
	upchSceneFrame()
}

// patchFooterHints returns the footer hint override for Patch (nil, false
// keeps the generic hints).
func patchFooterHints() ([]FooterHint, bool) {
	if patchModal != nil {
		if len(patchModal.Menu) == 0 {
			if patchModal.ConfirmFocus == patchFocusCancel {
				return []FooterHint{
					{Button: "Left/Right", Label: "Choose"},
					{Button: "A", Label: "Cancel"},
					{Button: "B", Label: "Cancel"},
				}, true
			}
			if patchModal.HighRisk {
				return []FooterHint{
					{Button: "Left/Right", Label: "Choose"},
					{Button: "Hold A", Label: "Confirm"},
					{Button: "B", Label: "Cancel"},
				}, true
			}
			return []FooterHint{
				{Button: "Left/Right", Label: "Choose"},
				{Button: "A", Label: "OK"},
				{Button: "B", Label: "Cancel"},
			}, true
		}
		return []FooterHint{
			{Button: "A", Label: "OK"},
			{Button: "B", Label: "Cancel"},
		}, true
	}
	if hints, ok := upchSheetFooterHints(); ok {
		return hints, true
	}
	return nil, false
}

// Scene registration. Patch draws its own status bar and footer, and clears the
// clip rect before returning, so the generic renderer never runs for it.
type patchScene struct{ sceneBase }

func (patchScene) render(r *sdl.Renderer, c *Config) bool {
	renderPatchScene(r, c)
	renderStatusBar(r, c)
	renderFooter(r, c)
	r.SetDrawColor(0, 0, 0, 255)
	r.SetDrawBlendMode(sdl.BLENDMODE_BLEND)
	r.SetClipRect(nil)
	return true
}

func (patchScene) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return handlePatchController(e, c)
}

func init() { registerScene(patchScene{sceneBase{name: "Patch"}}) }
