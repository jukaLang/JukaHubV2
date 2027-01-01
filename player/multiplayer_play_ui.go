package main

// multiplayer_play_ui.go — the Multiplayer Play screen in Tools.
//
// A room browser for netplay: every JukaHub (and plain RetroArch host) on the
// Wi-Fi and the public lobby's rooms whose game is in this library. The D-pad
// chooses a room, Left/Right picks the controller to join as (Auto, Controller
// 2, 3 or 4), A joins and launches the game, and Y rescans. Mouse and touch
// select rows, cycle the controller row and press Join or Refresh. B goes back
// to Tools.

import (
	"context"
	"strconv"
	"strings"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// mpRowHit is one visible room row's click target and room index.
type mpRowHit struct {
	index int
	rect  sdl.Rect
}

// mpUI is the screen's focus and the last frame's geometry.
var mpUI struct {
	visit    context.Context
	visitAt  time.Time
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
	// The last frame's geometry, for the mouse.
	listRect       sdl.Rect
	roomHits       []mpRowHit
	controllerRect sdl.Rect
	joinRect       sdl.Rect
	refreshRect    sdl.Rect
}

// The header's icon, built once.
var mpHeaderGlyph = func(r *sdl.Renderer, box sdl.Rect, _ sdl.Color) {
	DrawHomeIcon(r, "network", box, false)
}

// multiplayerPlayToolsTile is Multiplayer Play's tile in the Tools hub's
// Together section, beside Local play.
func multiplayerPlayToolsTile() toolsHubTile {
	tile := toolsHubTile{
		id: "multiplayerplay", label: "Multiplayer Play", icon: "network",
		need:  toolsHubNeedLAN,
		value: "Join a room and pick which controller you play",
	}
	if !netplayEnabled(appConfig) {
		tile.value = "LAN play is off — turn it on in Quick Settings"
		tile.tone = toolsHubToneWarn
	}
	return tile
}

// multiplayerPlayOpen opens Multiplayer Play (the Tools hub tile).
func multiplayerPlayOpen(config *Config) {
	if config == nil {
		return
	}
	inmapEnsureScenes(config)
	idx := sceneIndexExact(config, multiplayerPlayScene)
	if idx < 0 || idx == currentSceneIndex {
		return
	}
	qs.open = false
	changeSceneTo(config, idx)
}

// mpUIEnsureVisit sets the screen up when it is entered: the room scan starts,
// the library is available for matching and the online list refreshes.
func mpUIEnsureVisit() {
	ctx := sceneWorkContext()
	if ctx == mpUI.visit {
		return
	}
	mpUI.visit = ctx
	mpUI.visitAt = time.Now()
	mpUI.focus, mpUI.sel, mpUI.first, mpUI.button = 0, 0, 0, 0
	mpUI.status, mpUI.warn = "", false
	mpUI.rows = nil
	mpUI.sig = ""
	mpUI.lastRows = time.Time{}
	if currentSceneWorkName() != multiplayerPlayScene {
		return
	}
	mpEnsureLibrary()
	if netplayEnabled(appConfig) {
		mpStartDiscovery()
		mpRefreshOnlineIfStale()
	}
	mpRebuildRows(true)
	// Leaving the screen stops the scan it started.
	runSceneTask(func(ctx context.Context) {
		<-ctx.Done()
		mpStopDiscovery()
	})
}

// mpRebuildRows refreshes the room list when a scan, the lobby fetch or a
// library scan lands (or force). The highlighted room keeps its place by key.
func mpRebuildRows(force bool) {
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
	if !force && sig == mpUI.sig {
		return
	}
	mpUI.sig = sig
	selectedKey := ""
	if row, ok := mpSelectedRow(); ok {
		selectedKey = row.key
	}
	rows := mpBuildRoomRows()
	mpUI.rows = rows
	if len(rows) == 0 {
		mpUI.sel, mpUI.first = 0, 0
		return
	}
	if selectedKey != "" {
		for i, row := range rows {
			if row.key == selectedKey {
				mpUI.sel = i
				return
			}
		}
	}
	if mpUI.sel >= len(rows) {
		mpUI.sel = len(rows) - 1
	}
	if mpUI.sel < 0 {
		mpUI.sel = 0
	}
}

// mpSelectedRow is the highlighted room, false when the list is empty.
func mpSelectedRow() (mpRoomRow, bool) {
	if mpUI.sel < 0 || mpUI.sel >= len(mpUI.rows) {
		return mpRoomRow{}, false
	}
	return mpUI.rows[mpUI.sel], true
}

// mpSelectedSeats is the highlighted room's controller count (four when no
// room is selected yet, so every controller choice is visible).
func mpSelectedSeats() int {
	if row, ok := mpSelectedRow(); ok && row.seats > 0 {
		return row.seats
	}
	return 4
}

// mpEffectiveSlot is the controller choice for the highlighted room, falling
// back to Auto when the chosen controller is not offered by its console.
func mpEffectiveSlot() int {
	if !mpSlotValid(mpUI.slot, mpSelectedSeats()) {
		return 0
	}
	return mpUI.slot
}

// mpStepSlot moves the controller choice one step left or right.
func mpStepSlot(dir int) {
	choices := mpSlotChoices(mpSelectedSeats())
	cur := mpEffectiveSlot()
	idx := 0
	for i, s := range choices {
		if s == cur {
			idx = i
			break
		}
	}
	idx = (idx + dir + len(choices)) % len(choices)
	mpUI.slot = choices[idx]
	mpUI.status = mpSlotStatus(mpUI.slot)
	mpUI.warn = false
	PlayNavSound()
}

func mpSetStatus(msg string, warn bool) {
	mpUI.status, mpUI.warn = msg, warn
	if warn {
		PlayErrorSound()
	}
}

// mpJoinSelected joins the highlighted room with the chosen controller.
func mpJoinSelected(c *Config) {
	row, ok := mpSelectedRow()
	if !ok {
		mpSetStatus("Pick a room first — Y refreshes the list", true)
		return
	}
	plan, err := mpPlanForRow(row, mpEffectiveSlot())
	if err != nil {
		mpSetStatus(err.Error(), true)
		return
	}
	slot := plan.Link.Slot
	PlayActivateSound()
	if err := netplayLaunch(plan, c); err != nil {
		mpSetStatus(firstLine(err.Error()), true)
		return
	}
	netplayLastAddress = plan.Session.rememberedAddress()
	// The game owns the screen now; stop scanning until it hands the screen
	// back (the next frame on this screen starts the scan again).
	mpStopDiscovery()
	mpUI.status, mpUI.warn = "", false
	ShowToast(mpJoinToast(row, plan, slot), ToastKindInfo)
}

// mpRefreshRooms starts a fresh LAN scan and asks the lobby again.
func mpRefreshRooms(c *Config) {
	if !netplayEnabled(c) {
		mpSetStatus("LAN play is off — turn it on in Quick Settings", true)
		return
	}
	mpEnsureLibrary()
	mpRestartDiscovery()
	netplayRefreshLobby()
	mpUI.lastRows = time.Time{}
	mpRebuildRows(true)
	mpUI.status, mpUI.warn = "Looking for rooms…", false
	PlayNavSound()
}

// mpUIConfirm is A / Enter.
func mpUIConfirm(c *Config) {
	switch mpUI.focus {
	case 1:
		mpStepSlot(1)
	case 2:
		if mpUI.button == 0 {
			mpJoinSelected(c)
		} else {
			mpRefreshRooms(c)
		}
	default:
		if len(mpUI.rows) == 0 {
			mpRefreshRooms(c)
			return
		}
		mpJoinSelected(c)
	}
}

// mpUIMove walks the screen with the D-pad (or the arrows).
func mpUIMove(dx, dy int) {
	switch mpUI.focus {
	case 1:
		switch {
		case dy < 0:
			mpUI.focus = 0
			PlayNavSound()
		case dy > 0:
			mpUI.focus, mpUI.button = 2, 0
			PlayNavSound()
		case dx != 0:
			mpStepSlot(dx)
		}
	case 2:
		switch {
		case dy < 0:
			mpUI.focus = 1
			PlayNavSound()
		case dx != 0:
			mpUI.button = 1 - mpUI.button
			PlayNavSound()
		}
	default:
		switch {
		case dy < 0 && mpUI.sel > 0:
			mpUI.sel--
			PlayNavSound()
		case dy < 0:
			focusEngine.ClearFocus()
			focusChromeBar()
		case dy > 0 && mpUI.sel < len(mpUI.rows)-1:
			mpUI.sel++
			PlayNavSound()
		case dy > 0:
			mpUI.focus = 1
			PlayNavSound()
		case dx != 0:
			mpStepSlot(dx)
		}
	}
}

// mpUIHints is the screen's footer, following the focused zone.
func mpUIHints() []FooterHint {
	switch mpUI.focus {
	case 1:
		return []FooterHint{{Button: "Left/Right", Label: "Controller"}, {Button: "A", Label: "Change"}, {Button: "B", Label: "Back"}}
	case 2:
		return []FooterHint{{Button: "Left/Right", Label: "Button"}, {Button: "A", Label: "Select"}, {Button: "B", Label: "Back"}}
	}
	joinHint := "Join"
	if len(mpUI.rows) == 0 {
		joinHint = "Refresh"
	}
	return []FooterHint{{Button: "D-Pad", Label: "Choose"}, {Button: "Left/Right", Label: "Controller"},
		{Button: "A", Label: joinHint}, {Button: "Y", Label: "Refresh"}, {Button: "B", Label: "Back"}}
}

// mpUIPad is the screen's controller handler.
func mpUIPad(e *sdl.ControllerButtonEvent, c *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return false
	}
	mpUIEnsureVisit()
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_START, sdl.CONTROLLER_BUTTON_GUIDE,
		sdl.CONTROLLER_BUTTON_LEFTSTICK, sdl.CONTROLLER_BUTTON_RIGHTSTICK:
		return false
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		mpUIMove(0, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		mpUIMove(0, 1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		mpUIMove(-1, 0)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT:
		mpUIMove(1, 0)
	case sdl.CONTROLLER_BUTTON_A:
		mpUIConfirm(c)
	case sdl.CONTROLLER_BUTTON_Y:
		mpRefreshRooms(c)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK:
		goBackScene(c)
	default:
		return false
	}
	return true
}

// mpUIKey is the screen's keyboard handler.
func mpUIKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN {
		return false
	}
	mpUIEnsureVisit()
	switch e.Keysym.Sym {
	case sdl.K_UP:
		mpUIMove(0, -1)
	case sdl.K_DOWN:
		mpUIMove(0, 1)
	case sdl.K_LEFT:
		mpUIMove(-1, 0)
	case sdl.K_RIGHT:
		mpUIMove(1, 0)
	case sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE:
		mpUIConfirm(c)
	case sdl.K_PAGEUP:
		if mpUI.focus == 0 && len(mpUI.rows) > 0 {
			mpUI.sel = max(0, mpUI.sel-5)
			PlayNavSound()
		}
	case sdl.K_PAGEDOWN:
		if mpUI.focus == 0 && len(mpUI.rows) > 0 {
			mpUI.sel = min(len(mpUI.rows)-1, mpUI.sel+5)
			PlayNavSound()
		}
	case sdl.K_HOME:
		if mpUI.focus == 0 && len(mpUI.rows) > 0 {
			mpUI.sel = 0
			PlayNavSound()
		}
	case sdl.K_END:
		if mpUI.focus == 0 && len(mpUI.rows) > 0 {
			mpUI.sel = len(mpUI.rows) - 1
			PlayNavSound()
		}
	case sdl.K_y, sdl.K_r:
		if e.Repeat == 0 {
			mpRefreshRooms(c)
		}
	case sdl.K_ESCAPE, sdl.K_BACKSPACE:
		goBackScene(c)
	default:
		return false
	}
	return true
}

// mpUIClick handles a click or a tap on the screen.
func mpUIClick(mx, my int32, c *Config) bool {
	mpUIEnsureVisit()
	if mpUI.joinRect.W > 0 && hitTouchTarget(mpUI.joinRect, mx, my) {
		mpUI.focus, mpUI.button = 2, 0
		mpJoinSelected(c)
		return true
	}
	if mpUI.refreshRect.W > 0 && hitTouchTarget(mpUI.refreshRect, mx, my) {
		mpUI.focus, mpUI.button = 2, 1
		mpRefreshRooms(c)
		return true
	}
	if mpUI.controllerRect.W > 0 && pointInRect(mx, my, mpUI.controllerRect) {
		mpUI.focus = 1
		if mx < mpUI.controllerRect.X+mpUI.controllerRect.W/2 {
			mpStepSlot(-1)
		} else {
			mpStepSlot(1)
		}
		return true
	}
	for _, hit := range mpUI.roomHits {
		if hit.rect.W > 0 && pointInRect(mx, my, hit.rect) && pointInRect(mx, my, mpUI.listRect) {
			if mpUI.focus == 0 && hit.index == mpUI.sel {
				mpJoinSelected(c)
				return true
			}
			mpUI.focus, mpUI.sel = 0, hit.index
			PlayNavSound()
			return true
		}
	}
	return true
}

// mpUIWheel scrolls the room list with the mouse wheel.
func mpUIWheel(dy int32) bool {
	if mpUI.focus != 0 || len(mpUI.rows) == 0 {
		return true
	}
	if dy > 0 && mpUI.sel > 0 {
		mpUI.sel--
	} else if dy < 0 && mpUI.sel < len(mpUI.rows)-1 {
		mpUI.sel++
	}
	return true
}

// mpUIStatusText is the header's right-hand read-out.
func mpUIStatusText(c *Config) string {
	if !netplayEnabled(c) {
		return ""
	}
	if len(mpUI.rows) > 0 {
		return mpRoomCountText(len(mpUI.rows))
	}
	if localIPv4() != "" && time.Since(mpUI.visitAt) < 4*time.Second {
		return "Scanning…"
	}
	return ""
}

// mpUISubtitle is the header's supporting line.
func mpUISubtitle(c *Config) string {
	switch {
	case !netplayEnabled(c):
		return "LAN play is off — turn it on in Quick Settings"
	case localIPv4() == "":
		return "No Wi-Fi — connect to a network to find rooms"
	default:
		return "Join a room on this Wi-Fi or online and pick which controller you play"
	}
}

// mpEmptyTitleBody is the empty list's explanation; since is when the
// screen or panel opened.
func mpEmptyTitleBody(c *Config, since time.Time) (string, string) {
	switch {
	case !netplayEnabled(c):
		return "LAN play is off", "Turn LAN play on in Quick Settings to find and join rooms."
	case localIPv4() == "":
		return "No Wi-Fi", "Connect to a network to find rooms on this Wi-Fi or online."
	case time.Since(since) < 4*time.Second:
		return "Looking for rooms…", "Scanning this Wi-Fi and the online lobby."
	default:
		return "No rooms yet", "Host a game from its library page (X → Netplay), or press Y to refresh."
	}
}

// ── Drawing ──────────────────────────────────────────────────────────────

// mpUIRender draws the screen.
func mpUIRender(renderer *sdl.Renderer, c *Config) {
	drawAppBackdrop(renderer, c, screenWidth, screenHeight)
	mpUIEnsureVisit()
	if currentSceneWorkName() == multiplayerPlayScene {
		if netplayEnabled(c) && !gameScreenSuspended() && !mpDiscoveryOn.Load() {
			mpStartDiscovery()
			mpRefreshOnlineIfStale()
		}
		if now := time.Now(); now.Sub(mpUI.lastRows) > 500*time.Millisecond {
			mpUI.lastRows = now
			netplayLobbyAutoRefresh()
			mpRebuildRows(false)
		}
	}
	title := FontForRole(c, TypeBody)
	small := FontForRole(c, TypeLabel)
	big := FontForRole(c, TypeTitle)
	if title == nil || small == nil || big == nil {
		renderStatusBar(renderer, c)
		renderFooter(renderer, c)
		return
	}
	margin := scaleX(homeSideMargin, screenWidth)
	top := headerBarHeight() + scaleY(8, screenHeight)
	bottom := screenHeight - bottomBarHeight(multiplayerPlayScene) - 16
	header := UIPageHeader{
		Title:     "Multiplayer Play",
		Subtitle:  mpUISubtitle(c),
		TitleSize: menuTitleSize,
		Glyph:     mpHeaderGlyph,
		Status:    mpUIStatusText(c),
		X:         margin,
		Y:         top,
		W:         screenWidth - 2*margin,
	}
	contentY := UIPageHeaderDraw(renderer, c, header) + 20
	body := sdl.Rect{X: margin, Y: contentY, W: screenWidth - 2*margin, H: bottom - contentY}
	if body.H < 120 {
		renderStatusBar(renderer, c)
		renderFooter(renderer, c)
		return
	}
	mpUIDrawBody(renderer, c, title, small, body)
	renderStatusBar(renderer, c)
	renderFooter(renderer, c)
}

// mpUIDrawBody lays out and draws the room list, controller row and buttons.
func mpUIDrawBody(renderer *sdl.Renderer, c *Config, title, small *ttf.Font, body sdl.Rect) {
	chrome := chromeTier(focusEngine.ElementIndex()) != 0
	th, sh := int32(title.Height()), int32(small.Height())
	rowGap := int32(8)
	rowH := th + sh + 18
	if rowH < 54 {
		rowH = 54
	}
	ctrlH := rowH
	btnH := th + 20
	if btnH < 46 {
		btnH = 46
	}
	gap := int32(12)
	noteH := sh + 8
	listH := body.H - ctrlH - btnH - noteH - 3*gap
	if listH < rowH {
		listH = rowH
	}
	listRect := sdl.Rect{X: body.X, Y: body.Y, W: body.W, H: listH}
	mpUI.listRect = listRect
	ctrlRect := sdl.Rect{X: body.X, Y: listRect.Y + listRect.H + gap, W: body.W, H: ctrlH}
	mpUI.controllerRect = ctrlRect
	btnY := ctrlRect.Y + ctrlRect.H + gap
	btnW := (body.W - gap) / 2
	if btnW > 360 {
		btnW = 360
	}
	totalBtnW := btnW*2 + gap
	btnX := body.X + (body.W-totalBtnW)/2
	joinRect := sdl.Rect{X: btnX, Y: btnY, W: btnW, H: btnH}
	refreshRect := sdl.Rect{X: btnX + btnW + gap, Y: btnY, W: btnW, H: btnH}
	mpUI.joinRect, mpUI.refreshRect = joinRect, refreshRect

	mpUI.roomHits = mpUI.roomHits[:0]
	if len(mpUI.rows) == 0 {
		emptyTitle, emptyBody := mpEmptyTitleBody(c, mpUI.visitAt)
		UIEmptyState(renderer, c, listRect, "network", emptyTitle, emptyBody)
	} else {
		visible := int((listRect.H + rowGap) / (rowH + rowGap))
		if visible < 1 {
			visible = 1
		}
		if visible > len(mpUI.rows) {
			visible = len(mpUI.rows)
		}
		if mpUI.sel < mpUI.first {
			mpUI.first = mpUI.sel
		}
		if mpUI.sel >= mpUI.first+visible {
			mpUI.first = mpUI.sel - visible + 1
		}
		if maxFirst := len(mpUI.rows) - visible; mpUI.first > maxFirst {
			mpUI.first = maxFirst
		}
		if mpUI.first < 0 {
			mpUI.first = 0
		}
		for vi := 0; vi < visible; vi++ {
			i := mpUI.first + vi
			row := mpUI.rows[i]
			r := sdl.Rect{X: listRect.X, Y: listRect.Y + int32(vi)*(rowH+rowGap), W: listRect.W, H: rowH}
			mpUI.roomHits = append(mpUI.roomHits, mpRowHit{index: i, rect: r})
			UIListRow(renderer, r, glassRowRadius, i == mpUI.sel && !chrome, pointInRect(mouseX, mouseY, r))
			labelColor := ColorTextPrimary()
			detailColor := ColorTextTertiary()
			if row.err != "" {
				labelColor = ColorTextSecondary()
				detailColor = WarningInk()
			}
			drawText(renderer, title, ellipsize(title, row.label, r.W-32), r.X+16, r.Y+8, labelColor, textAlignLeft)
			drawText(renderer, small, ellipsize(small, row.detail, r.W-32), r.X+16, r.Y+8+th+2, detailColor, textAlignLeft)
		}
		if len(mpUI.rows) > visible {
			trackH := int32(visible)*(rowH+rowGap) - rowGap
			drawScrollbar(renderer, listRect.X+listRect.W-8, listRect.Y, 6, trackH,
				float64(visible)/float64(len(mpUI.rows)),
				float64(mpUI.first)/float64(len(mpUI.rows)-visible))
		}
	}

	// Controller row: the controller the player joins as.
	UIListRow(renderer, ctrlRect, glassRowRadius, mpUI.focus == 1 && !chrome, pointInRect(mouseX, mouseY, ctrlRect))
	drawText(renderer, title, "Controller", ctrlRect.X+18, ctrlRect.Y+8, ColorTextPrimary(), textAlignLeft)
	drawText(renderer, small, "Host is controller 1; pick the controller you join as", ctrlRect.X+18, ctrlRect.Y+8+th+2, ColorTextTertiary(), textAlignLeft)
	slotValue := "‹  " + mpSlotLabel(mpEffectiveSlot()) + "  ›"
	slotColor := ColorTextPrimary()
	if mpUI.focus == 1 && !chrome {
		slotColor = ColorTextAccent()
	}
	drawText(renderer, title, slotValue, ctrlRect.X+ctrlRect.W-18, ctrlRect.Y+(ctrlRect.H-th)/2, slotColor, textAlignRight)

	// Join and Refresh.
	UIButton(renderer, c, joinRect, mpJoinActionLabel(mpEffectiveSlot()), UIButtonStyle{Font: title, Variant: UIButtonPrimary}, UIButtonState{
		Focused: mpUI.focus == 2 && mpUI.button == 0 && !chrome,
		Hovered: pointInRect(mouseX, mouseY, joinRect),
	})
	UIButton(renderer, c, refreshRect, "Refresh rooms", UIButtonStyle{Font: title}, UIButtonState{
		Focused: mpUI.focus == 2 && mpUI.button == 1 && !chrome,
		Hovered: pointInRect(mouseX, mouseY, refreshRect),
	})

	noteY := btnY + btnH + gap
	if noteY+sh <= body.Y+body.H {
		note := "To host, pick a game in the library and press X → Netplay"
		noteColor := ColorTextTertiary()
		if mpUI.status != "" {
			note = mpUI.status
			noteColor = ColorTextSecondary()
			if mpUI.warn {
				noteColor = WarningInk()
			}
		}
		drawText(renderer, small, ellipsize(small, note, body.W), body.X, noteY, noteColor, textAlignLeft)
	}
}

// ── Scene registration ───────────────────────────────────────────────────

type multiplayerPlayModule struct{ sceneBase }

func (multiplayerPlayModule) render(r *sdl.Renderer, c *Config) bool {
	mpUIRender(r, c)
	return true
}

func (multiplayerPlayModule) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	return mpUIKey(e, c)
}

func (multiplayerPlayModule) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return mpUIPad(e, c)
}

func init() { registerScene(multiplayerPlayModule{sceneBase{name: multiplayerPlayScene}}) }
