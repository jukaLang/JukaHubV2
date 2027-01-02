package main

// gamemenu_join.go — the in-game menu's Multiplayer Play panel.
//
// The Menu / Select + L2 menu's "Multiplayer Play" row opens the same room
// list as Tools → Multiplayer Play over the paused game: rooms on the Wi-Fi
// and online, each matched to the library, with the controller choice (Auto,
// Controller 2, 3 or 4) beside Join and Refresh. Joining quits the paused game
// the way Game switcher does and launches the room's game through netplay
// once the screen is handed back, so a player can join someone else's game
// without leaving the game first.

import (
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

// gmJoin is the in-game menu's Multiplayer Play row, numbered past the menu's
// own rows and the other feature panels.
const gmJoin gmItem = 170

// gmJoinAfterGame is set from the join press until the old game has quit and
// the room's game has been handed to netplayLaunch.
var gmJoinAfterGame atomic.Bool

// gmj is the join panel. Main thread only.
var gmj struct {
	open     bool
	at       time.Time
	openedAt time.Time
	focus    int // 0 rooms, 1 controller, 2 buttons
	sel      int
	first    int
	button   int // 0 join, 1 refresh
	slot     int
	status   string
	warn     bool
	rows     []mpRoomRow
	sig      string
	lastRows time.Time
}

// gmJoinLabel is the in-game menu row's words.
func gmJoinLabel() (string, string) {
	if !netplayEnabled(appConfig) {
		return "Multiplayer Play", "LAN play is off — turn it on in Quick Settings"
	}
	if localIPv4() == "" {
		return "Multiplayer Play", "Needs Wi-Fi — join a room and pick your controller"
	}
	return "Multiplayer Play", "Join a room and pick which controller you play"
}

// gmJoinActive reports whether the join panel is up over this opening of the
// menu. A new opening of the menu starts on the menu itself.
func gmJoinActive() bool {
	if !gaOverlay.active || gaOverlay.mode != gaModeMenu {
		return false
	}
	if gmj.open && !gmj.at.Equal(gaOverlay.openedAt) {
		gmJoinClosePanel()
	}
	return gmj.open
}

// gmJoinClosePanel closes the panel and stops the scan it started. Safe when
// the panel is already closed.
func gmJoinClosePanel() {
	if !gmj.open {
		return
	}
	gmj.open = false
	gmj.rows = nil
	gmj.sig = ""
	mpStopDiscovery()
}

// gmJoinCleanup is called by gaClose: the overlay went away (the player
// resumed, an alarm rang, the game ended), so the panel and its scan go too.
func gmJoinCleanup() {
	gmJoinClosePanel()
}

// gmJoinOpen shows the panel from the menu row's A.
func gmJoinOpen(config *Config) {
	gmj.open = true
	gmj.at, gmj.openedAt = gaOverlay.openedAt, time.Now()
	gmj.focus, gmj.sel, gmj.first, gmj.button = 0, 0, 0, 0
	gmj.status, gmj.warn = "", false
	gmj.rows = nil
	gmj.sig = ""
	gmj.lastRows = time.Time{}
	mpEnsureLibrary()
	if netplayEnabled(config) {
		mpStartDiscovery()
		mpRefreshOnlineIfStale()
	} else {
		gmj.status, gmj.warn = "LAN play is off — turn it on in Quick Settings", true
	}
	gmJoinRebuild(true)
	PlayActivateSound()
}

// gmJoinRebuild refreshes the panel's room list when a scan, lobby fetch or
// library scan lands (or force), keeping the highlighted room by key.
func gmJoinRebuild(force bool) {
	lan, lanRev := netplayLANSnapshot()
	online, _, _, onlineRev := netplayOnlineSnapshot()
	_ = lan
	_ = online
	sig := strings.Join([]string{
		strconv.FormatUint(lanRev, 10),
		strconv.FormatUint(onlineRev, 10),
		strconv.FormatUint(gameLib.scanGen, 10),
		strconv.Itoa(gameLib.lib.Total),
		strconv.FormatUint(homeTabsLib.gen, 10),
		localIPv4(),
		strconv.FormatBool(netplayEnabled(appConfig)),
	}, "|")
	if !force && sig == gmj.sig {
		return
	}
	gmj.sig = sig
	selectedKey := ""
	if row, ok := gmJoinSelectedRow(); ok {
		selectedKey = row.key
	}
	rows := mpBuildRoomRows()
	gmj.rows = rows
	if len(rows) == 0 {
		gmj.sel, gmj.first = 0, 0
		return
	}
	if selectedKey != "" {
		for i, row := range rows {
			if row.key == selectedKey {
				gmj.sel = i
				return
			}
		}
	}
	if gmj.sel >= len(rows) {
		gmj.sel = len(rows) - 1
	}
	if gmj.sel < 0 {
		gmj.sel = 0
	}
}

// gmJoinSelectedRow is the highlighted room, false when the list is empty.
func gmJoinSelectedRow() (mpRoomRow, bool) {
	if gmj.sel < 0 || gmj.sel >= len(gmj.rows) {
		return mpRoomRow{}, false
	}
	return gmj.rows[gmj.sel], true
}

// gmJoinSelectedSeats is the highlighted room's controller count.
func gmJoinSelectedSeats() int {
	if row, ok := gmJoinSelectedRow(); ok && row.seats > 0 {
		return row.seats
	}
	return 4
}

// gmJoinEffectiveSlot is the controller choice for the highlighted room,
// falling back to Auto when its console does not offer that controller.
func gmJoinEffectiveSlot() int {
	if !mpSlotValid(gmj.slot, gmJoinSelectedSeats()) {
		return 0
	}
	return gmj.slot
}

// gmJoinStepSlot moves the controller choice one step left or right.
func gmJoinStepSlot(dir int) {
	choices := mpSlotChoices(gmJoinSelectedSeats())
	cur := gmJoinEffectiveSlot()
	idx := 0
	for i, s := range choices {
		if s == cur {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(choices)) % len(choices)
	gmj.slot = choices[idx]
	gmj.status, gmj.warn = mpSlotStatus(gmj.slot), false
	PlayNavSound()
}

// gmJoinRefresh starts a fresh LAN scan and asks the lobby again.
func gmJoinRefresh(config *Config) {
	if !netplayEnabled(config) {
		gmj.status, gmj.warn = "LAN play is off — turn it on in Quick Settings", true
		PlayErrorSound()
		return
	}
	mpEnsureLibrary()
	mpRestartDiscovery()
	netplayRefreshLobby()
	gmj.lastRows = time.Time{}
	gmJoinRebuild(true)
	gmj.status, gmj.warn = "Looking for rooms…", false
	PlayNavSound()
}

// gmJoinConfirmSelected builds the join plan and, when it is valid, quits the
// paused game and launches the room's game once the screen is handed back.
func gmJoinConfirmSelected(config *Config) {
	row, ok := gmJoinSelectedRow()
	if !ok {
		gmj.status, gmj.warn = "Pick a room first — Refresh finds rooms", true
		PlayErrorSound()
		return
	}
	plan, err := mpPlanForRow(row, gmJoinEffectiveSlot())
	if err != nil {
		gmj.status, gmj.warn = err.Error(), true
		PlayErrorSound()
		return
	}
	if plan.Session.Role == netplayJoin && plan.Session.Relay == "" {
		if err := netplayReachProbe(plan.Session.Host, plan.Session.Port, 1500*time.Millisecond); err != nil {
			gmj.status = "no host answered at " + plan.Session.address() + " — check the address and that the other device is hosting"
			gmj.warn = true
			PlayErrorSound()
			return
		}
	}
	if !gmJoinAfterGame.CompareAndSwap(false, true) {
		gmj.status, gmj.warn = "Still leaving the last game — try again in a moment", true
		PlayErrorSound()
		return
	}
	slot := plan.Link.Slot
	PlayActivateSound()
	gmJoinClosePanel()
	gmQuitGame()
	go gmJoinWaitForScreen(plan, row, slot)
}

// gmJoinWaitForScreen waits for the paused game to quit and the screen to come
// back (the game switcher's own wait), then launches the room's game on the
// main loop.
func gmJoinWaitForScreen(plan netplayPlan, row mpRoomRow, slot int) {
	defer func() {
		if r := recover(); r != nil {
			gmJoinAfterGame.Store(false)
			logWarn("multiplayer", "waiting for the game to quit failed: %v", r)
		}
	}()
	deadline := time.Now().Add(gswAfterGameWait)
	for {
		time.Sleep(gswAfterGamePoll)
		if !gameScreenSuspended() && !gmQuitting.Load() {
			break
		}
		if time.Now().After(deadline) {
			gmJoinAfterGame.Store(false)
			logInfo("multiplayer", "the game did not hand the screen back within %s; room not joined", gswAfterGameWait)
			tbxPost(func() {
				ShowToast("The game did not close in time — room not joined", ToastKindWarning)
			})
			return
		}
	}
	tbxPost(func() {
		gmJoinAfterGame.Store(false)
		if err := netplayLaunch(plan, appConfig); err != nil {
			ShowToast("Could not join: "+firstLine(err.Error()), ToastKindWarning)
			return
		}
		netplayLastAddress = plan.Session.rememberedAddress()
		ShowToast(mpJoinToast(row, plan, slot), ToastKindInfo)
	})
}

// gmJoinPress acts on one press while the panel is up.
func gmJoinPress(config *Config, b gaButton) {
	gmJoinRebuild(false)
	switch b {
	case gaBtnUp:
		switch gmj.focus {
		case 0:
			if gmj.sel > 0 {
				gmj.sel--
				PlayNavSound()
			}
		case 1:
			gmj.focus = 0
			PlayNavSound()
		case 2:
			gmj.focus = 1
			PlayNavSound()
		}
	case gaBtnDown:
		switch gmj.focus {
		case 0:
			if gmj.sel < len(gmj.rows)-1 {
				gmj.sel++
				PlayNavSound()
			} else {
				gmj.focus = 1
				PlayNavSound()
			}
		case 1:
			gmj.focus, gmj.button = 2, 0
			PlayNavSound()
		}
	case gaBtnLeft:
		if gmj.focus == 2 {
			gmj.button = 1 - gmj.button
			PlayNavSound()
		} else {
			gmJoinStepSlot(-1)
		}
	case gaBtnRight:
		if gmj.focus == 2 {
			gmj.button = 1 - gmj.button
			PlayNavSound()
		} else {
			gmJoinStepSlot(1)
		}
	case gaBtnA:
		switch gmj.focus {
		case 1:
			gmJoinStepSlot(1)
		case 2:
			if gmj.button == 0 {
				gmJoinConfirmSelected(config)
			} else {
				gmJoinRefresh(config)
			}
		default:
			if len(gmj.rows) == 0 {
				gmJoinRefresh(config)
				return
			}
			gmJoinConfirmSelected(config)
		}
	case gaBtnB, gaBtnMenu:
		PlayBackSound()
		gmJoinClosePanel()
	case gaBtnMenuChord:
		PlayBackSound()
		gmJoinClosePanel()
		gaClose("the player went back", true)
	}
}

// gmJoinEmptyTitleBody is the empty list's explanation for the in-game panel.
func gmJoinEmptyTitleBody(config *Config) (string, string) {
	switch {
	case !netplayEnabled(config):
		return "LAN play is off", "Turn LAN play on in Quick Settings to find and join rooms."
	case localIPv4() == "":
		return "No Wi-Fi", "Connect to a network to find rooms on this Wi-Fi or online."
	case time.Since(gmj.openedAt) < 4*time.Second:
		return "Looking for rooms…", "Scanning this Wi-Fi and the online lobby."
	default:
		return "No rooms yet", "Use Host game in this menu, or X → Netplay in the library, then Refresh."
	}
}

// gmJoinDraw is the join panel card over the paused game.
func gmJoinDraw(renderer *sdl.Renderer, config *Config, fonts tbxFonts) {
	if now := time.Now(); now.Sub(gmj.lastRows) > 500*time.Millisecond {
		gmj.lastRows = now
		if netplayEnabled(config) {
			netplayLobbyAutoRefresh()
		}
		gmJoinRebuild(false)
	}
	pad := orbPad
	w := screenWidth * 64 / 100
	if minW := scaleX(600, screenWidth); w < minW {
		w = minW
	}
	if w > screenWidth-4*pad {
		w = screenWidth - 4*pad
	}
	inner := w - 2*pad
	rowH := fonts.bodyH + fonts.smallH + 14
	if rowH < 48 {
		rowH = 48
	}
	rowGap := int32(6)
	ctrlH := rowH
	btnH := fonts.bodyH + 16
	if btnH < 40 {
		btnH = 40
	}
	head := pad + fonts.tinyH + 2 + fonts.bodyH + 2 + fonts.smallH + pad/2
	foot := pad/2 + fonts.hintH + pad
	visible := 5
	if len(gmj.rows) > 0 {
		maxVisible := int((screenHeight - 2*pad - head - ctrlH - btnH - foot - 4*rowGap) / (rowH + rowGap))
		if maxVisible < 1 {
			maxVisible = 1
		}
		if visible > maxVisible {
			visible = maxVisible
		}
		if visible > len(gmj.rows) {
			visible = len(gmj.rows)
		}
		if gmj.sel < gmj.first {
			gmj.first = gmj.sel
		}
		if gmj.sel >= gmj.first+visible {
			gmj.first = gmj.sel - visible + 1
		}
		if maxFirst := len(gmj.rows) - visible; gmj.first > maxFirst {
			gmj.first = maxFirst
		}
		if gmj.first < 0 {
			gmj.first = 0
		}
	}
	listH := int32(0)
	if len(gmj.rows) > 0 {
		listH = int32(visible)*(rowH+rowGap) - rowGap
	} else {
		listH = rowH * 2
	}
	h := head + listH + rowGap + ctrlH + rowGap + btnH + foot
	card := sdl.Rect{X: (screenWidth - w) / 2, Y: (screenHeight - h) / 2, W: w, H: h}
	fill := glassSheetFill()
	fill.A = 240
	fillRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, fill)
	strokeRoundedRect(renderer, card.X, card.Y, card.W, card.H, orbBubbleRadius, 1, glassSheetEdge())

	accent := glassAccent()
	x, y := card.X+pad, card.Y+pad
	drawText(renderer, fonts.tiny, "MULTIPLAYER PLAY", x, y, accent, textAlignLeft)
	y += fonts.tinyH + 2
	drawText(renderer, fonts.body, "Join a room", x, y, ColorTextPrimary(), textAlignLeft)
	y += fonts.bodyH + 2
	subtitle := mpRoomCountText(len(gmj.rows)) + " · " + mpSlotLabel(gmJoinEffectiveSlot())
	switch {
	case !netplayEnabled(config):
		subtitle = "LAN play is off — turn it on in Quick Settings"
	case localIPv4() == "":
		subtitle = "No Wi-Fi — connect to a network"
	case len(gmj.rows) == 0:
		subtitle = "Looking for rooms…"
	}
	drawText(renderer, fonts.small, ellipsize(fonts.small, subtitle, inner), x, y, ColorTextSecondary(), textAlignLeft)
	y += fonts.smallH + pad/2

	if len(gmj.rows) == 0 {
		emptyTitle, emptyBody := gmJoinEmptyTitleBody(config)
		emptyRect := sdl.Rect{X: card.X + pad, Y: y, W: inner, H: listH}
		cy := emptyRect.Y + (emptyRect.H-(fonts.bodyH+4+fonts.smallH))/2
		drawText(renderer, fonts.body, ellipsize(fonts.body, emptyTitle, inner), card.X+card.W/2, cy, ColorTextPrimary(), textAlignCenter)
		drawText(renderer, fonts.small, ellipsize(fonts.small, emptyBody, inner), card.X+card.W/2, cy+fonts.bodyH+4, ColorTextTertiary(), textAlignCenter)
	} else {
		rowX := card.X + pad/2
		rowW := card.W - pad
		for vi := 0; vi < visible; vi++ {
			i := gmj.first + vi
			row := gmj.rows[i]
			rect := sdl.Rect{X: rowX, Y: y + int32(vi)*(rowH+rowGap), W: rowW, H: rowH}
			if i == gmj.sel {
				f := accent
				f.A = 56
				fillRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, orbBubbleRadius-4, f)
				strokeRoundedRect(renderer, rect.X, rect.Y, rect.W, rect.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
			}
			labelColor := ColorTextPrimary()
			detailColor := ColorTextTertiary()
			if row.err != "" {
				labelColor = ColorTextSecondary()
				detailColor = WarningInk()
			}
			drawText(renderer, fonts.body, ellipsize(fonts.body, row.label, rowW-2*pad), rect.X+pad, rect.Y+6, labelColor, textAlignLeft)
			drawText(renderer, fonts.small, ellipsize(fonts.small, row.detail, rowW-2*pad), rect.X+pad, rect.Y+6+fonts.bodyH+2, detailColor, textAlignLeft)
		}
		arrowR := max32(4, fonts.smallH/4)
		arrowX := card.X + card.W - pad/4 - arrowR
		if gmj.first > 0 {
			ay := y + arrowR
			fillTriangleFilled(renderer, pt{arrowX - arrowR, ay + arrowR/2}, pt{arrowX + arrowR, ay + arrowR/2}, pt{arrowX, ay - arrowR}, ColorTextSecondary())
		}
		if gmj.first+visible < len(gmj.rows) {
			ay := y + listH - arrowR
			fillTriangleFilled(renderer, pt{arrowX - arrowR, ay - arrowR/2}, pt{arrowX + arrowR, ay - arrowR/2}, pt{arrowX, ay + arrowR}, ColorTextSecondary())
		}
	}
	y += listH + rowGap

	ctrlRect := sdl.Rect{X: card.X + pad/2, Y: y, W: card.W - pad, H: ctrlH}
	if gmj.focus == 1 {
		f := accent
		f.A = 56
		fillRoundedRect(renderer, ctrlRect.X, ctrlRect.Y, ctrlRect.W, ctrlRect.H, orbBubbleRadius-4, f)
		strokeRoundedRect(renderer, ctrlRect.X, ctrlRect.Y, ctrlRect.W, ctrlRect.H, orbBubbleRadius-4, themeFocusRingWidth(), accent)
	}
	drawText(renderer, fonts.body, "Controller", ctrlRect.X+pad, ctrlRect.Y+6, ColorTextPrimary(), textAlignLeft)
	drawText(renderer, fonts.small, "Host is controller 1; pick the controller you join as", ctrlRect.X+pad, ctrlRect.Y+6+fonts.bodyH+2, ColorTextTertiary(), textAlignLeft)
	slotValue := "‹  " + mpSlotLabel(gmJoinEffectiveSlot()) + "  ›"
	slotColor := ColorTextPrimary()
	if gmj.focus == 1 {
		slotColor = accent
	}
	drawText(renderer, fonts.body, slotValue, ctrlRect.X+ctrlRect.W-pad, ctrlRect.Y+(ctrlRect.H-fonts.bodyH)/2, slotColor, textAlignRight)
	y += ctrlH + rowGap

	gap := int32(10)
	btnW := (inner - gap) / 2
	joinRect := sdl.Rect{X: card.X + pad, Y: y, W: btnW, H: btnH}
	refreshRect := sdl.Rect{X: joinRect.X + btnW + gap, Y: y, W: btnW, H: btnH}
	UIButton(renderer, config, joinRect, mpJoinActionLabel(gmJoinEffectiveSlot()), UIButtonStyle{Font: fonts.body, Variant: UIButtonPrimary}, UIButtonState{
		Focused: gmj.focus == 2 && gmj.button == 0,
	})
	UIButton(renderer, config, refreshRect, "Refresh", UIButtonStyle{Font: fonts.body}, UIButtonState{
		Focused: gmj.focus == 2 && gmj.button == 1,
	})
	y += btnH + pad/2

	hint := "D-pad move · Left/Right controller · " + orbKeyName("A") + " join · " + orbKeyName("B") + " back"
	switch gmj.focus {
	case 1:
		hint = "Left/Right controller · " + orbKeyName("A") + " change · " + orbKeyName("B") + " back"
	case 2:
		hint = "Left/Right button · " + orbKeyName("A") + " select · " + orbKeyName("B") + " back"
	}
	hintColor := ColorTextSecondary()
	if gmj.status != "" {
		hint = gmj.status
		if gmj.warn {
			hintColor = WarningInk()
		}
	}
	drawText(renderer, fonts.hint, ellipsize(fonts.hint, hint, inner), x, y, hintColor, textAlignLeft)
}
