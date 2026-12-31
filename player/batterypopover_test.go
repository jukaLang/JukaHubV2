package main

import (
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
	"github.com/veandco/go-sdl2/ttf"
)

// TestBatteryPopoverIconTextShowsLevelAndEstimate pins the two lines written
// inside the large battery icon: the level, and the battery's own estimate
// (never a second guess), in words.
func TestBatteryPopoverIconTextShowsLevelAndEstimate(t *testing.T) {
	drain := batteryEstimate{OK: true, Pct: 72, Left: 190 * time.Minute}
	level, eta := batteryPopoverIconText(72, drain)
	if level != "72%" {
		t.Fatalf("level = %q, want 72%%", level)
	}
	if want := batteryETACapitalize(batteryETAPhraseFor(drain)); eta != want {
		t.Fatalf("eta = %q, want %q", eta, want)
	}
	if eta == "" || eta[0] < 'A' || eta[0] > 'Z' {
		t.Fatalf("eta should start with a capital: %q", eta)
	}

	charge := batteryEstimate{OK: true, Charging: true, OnCable: true, Pct: 40, Left: 40 * time.Minute}
	level, eta = batteryPopoverIconText(40, charge)
	if level != "40%" || eta != batteryETACapitalize(batteryETAPhraseFor(charge)) {
		t.Fatalf("charging icon text = %q / %q", level, eta)
	}
	if batteryPopoverStatus(charge, true) != "Charging" {
		t.Fatalf("charging status = %q", batteryPopoverStatus(charge, true))
	}

	full := batteryEstimate{OK: true, Full: true, OnCable: true, Pct: 100}
	level, eta = batteryPopoverIconText(100, full)
	if level != "100%" || eta != "Fully charged" {
		t.Fatalf("full icon text = %q / %q", level, eta)
	}
	if batteryPopoverStatus(full, true) != "Charged" {
		t.Fatalf("full status = %q", batteryPopoverStatus(full, true))
	}

	// No estimate yet: the second line says what the estimator is doing and
	// does not invent a time.
	level, eta = batteryPopoverIconText(55, batteryEstimate{OnCable: true, Pct: 55})
	if level != "55%" || eta != "Measuring how fast it drains" {
		t.Fatalf("measuring icon text = %q / %q", level, eta)
	}
	if batteryPopoverStatus(batteryEstimate{OnCable: true}, false) != "On cable" {
		t.Fatal("a cable without charging should read On cable")
	}
	if batteryPopoverStatus(batteryEstimate{}, false) != "On battery" {
		t.Fatal("no cable should read On battery")
	}

	level, eta = batteryPopoverIconText(-1, batteryEstimate{})
	if level != "—" || eta != "No battery reading" {
		t.Fatalf("no-battery icon text = %q / %q", level, eta)
	}
}

// TestBatteryPopoverLayoutKeepsCardAndTextOnScreen checks the card geometry at
// the handheld's sizes: the card hangs under the battery icon, stays on
// screen, and the cell holds the large percentage and the estimate line.
func TestBatteryPopoverLayoutKeepsCardAndTextOnScreen(t *testing.T) {
	const titleH, largeH, smallH = int32(24), int32(32), int32(16)
	for _, tc := range []struct {
		name        string
		w, h        int32
		anchor      sdl.Rect
		wantAllRows bool
		minRows     int
	}{
		{"1280x720", 1280, 720, sdl.Rect{X: 1028, Y: 0, W: 78, H: 56}, true, 0},
		{"1024x768", 1024, 768, sdl.Rect{X: 800, Y: 0, W: 66, H: 56}, true, 0},
		{"640x480", 640, 480, sdl.Rect{X: 480, Y: 0, W: 58, H: 48}, false, 0},
		{"480x272", 480, 272, sdl.Rect{X: 340, Y: 0, W: 54, H: 40}, false, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			l := batteryPopoverLayoutFor(tc.w, tc.h, tc.anchor, titleH, largeH, smallH, batteryProcRows)
			if l.card.W < 200 || l.card.H < 120 {
				t.Fatalf("card too small: %+v", l.card)
			}
			if l.card.X < 0 || l.card.Y < 0 || l.card.X+l.card.W > tc.w || l.card.Y+l.card.H > tc.h {
				t.Fatalf("card %+v escapes %dx%d", l.card, tc.w, tc.h)
			}
			if l.card.Y < tc.anchor.Y+tc.anchor.H {
				t.Fatalf("card Y %d is above the icon's bottom %d", l.card.Y, tc.anchor.Y+tc.anchor.H)
			}
			// The cell sits inside the card, with the nub on its right.
			if l.cell.X < l.card.X || l.cell.Y < l.card.Y ||
				l.cell.X+l.cell.W > l.card.X+l.card.W || l.cell.Y+l.cell.H > l.card.Y+l.card.H {
				t.Fatalf("cell %+v escapes card %+v", l.cell, l.card)
			}
			if l.nub.X < l.cell.X+l.cell.W || l.nub.X+l.nub.W > l.card.X+l.card.W {
				t.Fatalf("nub %+v should be right of the cell %+v and inside the card %+v", l.nub, l.cell, l.card)
			}
			// The cell holds its text: two lines on a tall card, one medium
			// line on a compact card.
			need := largeH + 2 + smallH
			if l.compact {
				need = titleH + 4
			}
			if l.cell.H < need {
				t.Fatalf("cell height %d cannot hold the %dpx of icon text", l.cell.H, need)
			}
			if l.cell.W < 120 {
				t.Fatalf("cell width %d too narrow for the text", l.cell.W)
			}
			if l.rowsY < l.headY || l.hint.Y < l.rowsY {
				t.Fatalf("sections out of order: head=%d rows=%d hint=%d", l.headY, l.rowsY, l.hint.Y)
			}
			if l.hint.Y+l.hint.H > l.card.Y+l.card.H {
				t.Fatalf("hint %+v escapes card %+v", l.hint, l.card)
			}
			if tc.wantAllRows && l.rows != batteryProcRows {
				t.Fatalf("rows = %d, want all %d on a tall screen", l.rows, batteryProcRows)
			}
			if l.rows < tc.minRows {
				t.Fatalf("rows = %d, want at least %d on %dx%d", l.rows, tc.minRows, tc.w, tc.h)
			}
			if l.rows < 0 || l.rows > batteryProcRows {
				t.Fatalf("rows = %d out of range", l.rows)
			}
		})
	}
}

// TestBatteryPowerRankRanksShareOfDevice checks the pure ranking: the share is
// of the whole device's CPU time over the window, idle and brand-new processes
// drop out, busy ones come first, and the list is capped.
func TestBatteryPowerRankRanksShareOfDevice(t *testing.T) {
	prev := map[int32]powerProcTimes{
		1: {"retroarch", 10},
		2: {"jukaUI", 10},
		3: {"idle", 10},
		5: {"quiet", 10},
	}
	cur := map[int32]powerProcTimes{
		1: {"retroarch", 12},
		2: {"jukaUI", 10.4},
		3: {"idle", 10.01},
		4: {"brandnew", 0.5},
		5: {"quiet", 10},
	}
	rows := batteryPowerRank(prev, cur, 1.0, 4)
	if len(rows) != 2 {
		t.Fatalf("rows = %+v, want 2 rows", rows)
	}
	if rows[0].Name != "retroarch" || rows[0].PID != 1 {
		t.Fatalf("first row = %+v, want retroarch", rows[0])
	}
	if rows[0].CPU < 49.9 || rows[0].CPU > 50.1 {
		t.Fatalf("retroarch CPU = %v, want 50%% of a 4-core device", rows[0].CPU)
	}
	if rows[1].Name != "jukaUI" || rows[1].CPU < 9.9 || rows[1].CPU > 10.1 {
		t.Fatalf("second row = %+v, want jukaUI at 10%%", rows[1])
	}

	// A process using more CPU time than the whole device has (a sampling
	// quirk on a busy core) is capped, and only the busiest six are listed.
	bigPrev := map[int32]powerProcTimes{}
	bigCur := map[int32]powerProcTimes{}
	names := []string{"p1", "p2", "p3", "p4", "p5", "p6", "p7", "p8"}
	for i, name := range names {
		pid := int32(i + 1)
		bigPrev[pid] = powerProcTimes{name, 0}
		bigCur[pid] = powerProcTimes{name, float64(8 - i)} // 8s .. 1s
	}
	rows = batteryPowerRank(bigPrev, bigCur, 1.0, 2)
	if len(rows) != batteryProcRows {
		t.Fatalf("capped rows = %d, want %d", len(rows), batteryProcRows)
	}
	if rows[0].Name != "p1" || rows[0].CPU != 100 {
		t.Fatalf("top row = %+v, want p1 capped at 100%%", rows[0])
	}
	for i := 1; i < len(rows); i++ {
		if rows[i].CPU > rows[i-1].CPU {
			t.Fatalf("rows not sorted: %+v", rows)
		}
	}
	for _, r := range rows {
		if r.Name == "p7" || r.Name == "p8" {
			t.Fatalf("row %s should not be in the top %d", r.Name, batteryProcRows)
		}
	}
	if got := batteryPowerRank(prev, cur, 0, 4); got != nil {
		t.Fatalf("zero window should rank nothing, got %+v", got)
	}
}

func TestBatteryPowerPercentFormats(t *testing.T) {
	for _, tc := range []struct {
		in   float64
		want string
	}{
		{0.4, "<1%"},
		{1.0, "1.0%"},
		{4.24, "4.2%"},
		{9.96, "10%"},
		{23.6, "24%"},
		{100, "100%"},
	} {
		if got := batteryPowerPercent(tc.in); got != tc.want {
			t.Errorf("batteryPowerPercent(%v) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

// batteryPopoverTestCleanup saves and restores the popover flags and globals a
// test may touch.
func batteryPopoverTestCleanup(t *testing.T) {
	t.Helper()
	oldOpen := batteryPopoverOpen
	oldCal, oldStart, oldNC := homeCalendarOpen, tb.startOpen, nc.open
	oldWeather, oldVol, oldBright, oldQS := weatherPopoverOpen, volumePopoverOpen, brightnessPopoverOpen, qs.open
	oldUI := batteryPopoverUI
	oldUIRows := append([]sdl.Rect(nil), oldUI.rows...)
	oldUIPIDs := append([]int32(nil), oldUI.rowPIDs...)
	oldSample := batteryPowerSample
	oldCursor, oldCursorPID, oldKillPID, oldKillAt := batteryPopoverCursor, batteryPopoverCursorPID, batteryKillPID, batteryKillAt
	t.Cleanup(func() {
		batteryPopoverOpen = oldOpen
		homeCalendarOpen, tb.startOpen, nc.open = oldCal, oldStart, oldNC
		weatherPopoverOpen, volumePopoverOpen, brightnessPopoverOpen, qs.open = oldWeather, oldVol, oldBright, oldQS
		batteryPopoverUI = batteryPopoverUIState{card: oldUI.card, rows: oldUIRows, rowPIDs: oldUIPIDs}
		batteryPopoverCursor, batteryPopoverCursorPID, batteryKillPID, batteryKillAt = oldCursor, oldCursorPID, oldKillPID, oldKillAt
		batteryPowerSample = oldSample
		batteryPowerStop()
	})
	batteryPopoverOpen = false
	homeCalendarOpen, tb.startOpen, nc.open = false, false, false
	weatherPopoverOpen, volumePopoverOpen, brightnessPopoverOpen, qs.open = false, false, false, false
	batteryPopoverUI = batteryPopoverUIState{}
	batteryPopoverResetSelection()
	batteryPowerSample = func() (map[int32]powerProcTimes, error) {
		return map[int32]powerProcTimes{1: {"retroarch", 0}}, nil
	}
	batteryPowerStop()
}

// TestBatteryPopoverToggleAndInput checks opening and closing: it is exclusive
// with the other top-bar cards, it does not open under Quick Settings, and the
// pad, keys and pointer close it (or refresh it) while it owns the input.
func TestBatteryPopoverToggleAndInput(t *testing.T) {
	batteryPopoverTestCleanup(t)

	// Opening closes every other top-bar card.
	homeCalendarOpen, tb.startOpen, nc.open = true, true, true
	weatherPopoverOpen, volumePopoverOpen, brightnessPopoverOpen = true, true, true
	toggleBatteryPopover()
	if !batteryPopoverOpen {
		t.Fatal("toggleBatteryPopover should open the card")
	}
	if homeCalendarOpen || tb.startOpen || nc.open || weatherPopoverOpen || volumePopoverOpen || brightnessPopoverOpen {
		t.Fatal("opening the battery card should close the other top-bar cards")
	}

	// Closing by toggle stops the sampler.
	toggleBatteryPopover()
	if batteryPopoverOpen {
		t.Fatal("second toggle should close the card")
	}
	if rows, _, ready := batteryPowerSnapshot(); len(rows) != 0 || ready {
		t.Fatalf("closing should clear the sampler, got %+v ready=%v", rows, ready)
	}

	// Quick Settings owns the screen: the card stays closed.
	qs.open = true
	toggleBatteryPopover()
	if batteryPopoverOpen {
		t.Fatal("card must not open under Quick Settings")
	}
	qs.open = false

	// Pad: B closes, Y keeps it open and refreshes.
	toggleBatteryPopover()
	if !ctrlBatteryPopover(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_Y}, nil) || !batteryPopoverOpen {
		t.Fatal("Y should refresh and keep the battery card open")
	}
	ctrlBatteryPopover(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_B}, nil)
	if batteryPopoverOpen {
		t.Fatal("B should close the battery card")
	}

	// Keyboard: Esc closes, and keys are swallowed while open.
	toggleBatteryPopover()
	esc := &sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_ESCAPE}}
	if !batteryPopoverKey(esc, nil) || batteryPopoverOpen {
		t.Fatal("Esc should close the battery card and be consumed")
	}
	if batteryPopoverKey(&sdl.KeyboardEvent{Type: sdl.KEYDOWN, Keysym: sdl.Keysym{Sym: sdl.K_a}}, nil) {
		t.Fatal("keys must not be consumed while the card is closed")
	}

	// Pointer: a click inside is inert, a click outside closes.
	toggleBatteryPopover()
	batteryPopoverUI.card = sdl.Rect{X: 500, Y: 80, W: 460, H: 400}
	if !batteryPopoverMouseDown(700, 200, nil) || !batteryPopoverOpen {
		t.Fatal("a click inside the card should be consumed without closing it")
	}
	if !batteryPopoverPointerMotion(nil, 10, 10, false) {
		t.Fatal("pointer motion should be consumed while the card is open")
	}
	if !batteryWheel(nil, 10, 10, -1) {
		t.Fatal("the wheel should be consumed while the card is open")
	}
	if !batteryPopoverMouseDown(10, 700, nil) || batteryPopoverOpen {
		t.Fatal("a click outside the card should close it and be consumed")
	}

	// Another top-bar card takes over: opening the calendar closes the battery
	// card, the same as every other top-bar overlay.
	toggleBatteryPopover()
	if !batteryPopoverOpen {
		t.Fatal("battery card should reopen")
	}
	toggleCalendarPopover()
	if batteryPopoverOpen || !homeCalendarOpen {
		t.Fatal("opening the calendar should close the battery card")
	}
	homeCalendarOpen = false
}

// TestBatteryPopoverKillsProcessWithConfirm checks the two-step process kill:
// the first A arms the selected process, the second A kills it, and nothing is
// killed before the confirmation.
func TestBatteryPopoverKillsProcessWithConfirm(t *testing.T) {
	batteryPopoverTestCleanup(t)
	oldKill := processKillFn
	t.Cleanup(func() { processKillFn = oldKill })
	var killed []int32
	processKillFn = func(pid int32) error {
		killed = append(killed, pid)
		return nil
	}
	toggleBatteryPopover()
	batteryPower.mu.Lock()
	if batteryPower.stop != nil {
		close(batteryPower.stop)
		batteryPower.stop = nil
	}
	batteryPower.gen++
	batteryPower.rows = []powerProc{
		{PID: 101, Name: "retroarch", CPU: 42.5},
		{PID: 102, Name: "jukaui", CPU: 6.2},
	}
	batteryPower.err = ""
	batteryPower.ready = true
	batteryPower.mu.Unlock()
	batteryPopoverUI.rows = []sdl.Rect{{X: 0, Y: 0, W: 100, H: 20}, {X: 0, Y: 24, W: 100, H: 20}}
	batteryPopoverUI.rowPIDs = []int32{101, 102}

	ctrlBatteryPopover(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A}, nil)
	if len(killed) != 0 || !batteryPopoverArmed() || batteryKillPID != 101 {
		t.Fatalf("first A should arm PID 101, killed=%v armed=%v killPID=%d", killed, batteryPopoverArmed(), batteryKillPID)
	}
	ctrlBatteryPopover(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_A}, nil)
	if len(killed) != 1 || killed[0] != 101 {
		t.Fatalf("second A should kill PID 101, killed=%v", killed)
	}
	if batteryKillPID != 0 {
		t.Fatalf("kill target should clear after the kill, got %d", batteryKillPID)
	}
	if !batteryPopoverOpen {
		t.Fatal("killing a process should keep the card open")
	}
}

// TestBatteryPopoverDetailTextIsShort checks the card wording is shorter than
// the Settings wording and never empty for a real estimate.
func TestBatteryPopoverDetailTextIsShort(t *testing.T) {
	e := batteryEstimate{OK: true, Source: batterySourceKernel, Hedged: true}
	short := batteryPopoverDetailText(e, 72)
	full := batteryETADetailFor(e)
	if short == "" || len(short) >= len(full) {
		t.Fatalf("card detail = %q, settings detail = %q", short, full)
	}
}

// TestTopBarCardsStayOpenForMenuScreenshot checks the voice orb's route query
// does not close the top-bar cards: holding Menu saves the screen with the
// card on it, and a Menu tap sends Back to close it.
func TestTopBarCardsStayOpenForMenuScreenshot(t *testing.T) {
	batteryPopoverTestCleanup(t)
	for _, tc := range []struct {
		name string
		open *bool
	}{
		{"weather", &weatherPopoverOpen},
		{"volume", &volumePopoverOpen},
		{"brightness", &brightnessPopoverOpen},
		{"battery", &batteryPopoverOpen},
	} {
		t.Run(tc.name, func(t *testing.T) {
			*tc.open = true
			if why := voiceOrbBlocked(&Config{}); why == "" {
				t.Fatal("the open card should block the voice orb")
			}
			if !*tc.open {
				t.Fatal("checking the Menu route must not close the card")
			}
			*tc.open = false
		})
	}
}

// TestBatteryPowerSamplerPublishesBusiestRows runs the real sampler loop with
// two synthetic samples a moment apart: the busier process comes first and its
// share is a percentage of the device.
func TestBatteryPowerSamplerPublishesBusiestRows(t *testing.T) {
	batteryPopoverTestCleanup(t)
	calls := 0
	batteryPowerSample = func() (map[int32]powerProcTimes, error) {
		calls++
		if calls == 1 {
			return map[int32]powerProcTimes{
				7: {"retroarch", 10},
				8: {"jukaUI", 5},
			}, nil
		}
		return map[int32]powerProcTimes{
			7: {"retroarch", 20},
			8: {"jukaUI", 5.5},
		}, nil
	}
	batteryPowerStart()
	deadline := time.Now().Add(4 * time.Second)
	for {
		rows, errText, ready := batteryPowerSnapshot()
		if ready {
			if errText != "" {
				t.Fatalf("sampler error: %s", errText)
			}
			if len(rows) != 2 || rows[0].Name != "retroarch" || rows[1].Name != "jukaUI" {
				t.Fatalf("rows = %+v", rows)
			}
			if rows[0].CPU <= rows[1].CPU || rows[0].CPU > 100 {
				t.Fatalf("rows out of order or uncapped: %+v", rows)
			}
			return
		}
		if time.Now().After(deadline) {
			t.Fatal("sampler did not publish rows in time")
		}
		time.Sleep(25 * time.Millisecond)
	}
}

// TestBatteryHeaderButtonOpensCard checks the top-bar gauge is a focus stop and
// a click target on a scene's status bar, and a focus stop on Home that opens
// the card on A.
func TestBatteryHeaderButtonOpensCard(t *testing.T) {
	batteryPopoverTestCleanup(t)
	clearMeasuredChromeForTest(t)
	statusBatteryRect = sdl.Rect{X: 1030, Y: 0, W: 70, H: 56}

	// Scene bar: the Battery node is in the graph, labelled for narration.
	g := NewFocusEngine().BuildGraph(SceneConfig{Name: "BatteryProbe"})
	found := false
	for _, n := range g.Nodes {
		if n.Index == ChromeBatteryIndex {
			found = true
			if n.Type != ChromeBatteryType || n.Label != "Battery" {
				t.Fatalf("battery node = %+v", n)
			}
		}
	}
	if !found {
		t.Fatal("BuildGraph has no battery chrome node when the gauge is drawn")
	}
	if !handleChromeBarClick(1060, 28, nil) || !batteryPopoverOpen {
		t.Fatal("clicking the battery gauge should open the card")
	}
	batteryPopoverOpen = false
	batteryPowerStop()

	// Focus activation (A on the pad / Enter key) opens it too.
	focusEngine.SetGraph("BatteryProbe", g)
	if !focusEngine.SetByElementIndex(ChromeBatteryIndex) {
		t.Fatal("could not focus the battery chrome node")
	}
	if !activateChromeFocus(nil) || !batteryPopoverOpen {
		t.Fatal("activating the battery chrome focus should open the card")
	}
	focusEngine.Clear()

	// Home: the gauge joins the focus graph between the clock and the
	// now-playing chip, and activating it opens the same card.
	batteryPopoverOpen = false
	batteryPowerStop()
	if homeFocusGraph[HomeFocusClock].Right != HomeFocusBattery ||
		homeFocusGraph[HomeFocusBattery].Left != HomeFocusClock ||
		homeFocusGraph[HomeFocusBattery].Right != HomeFocusNowPlaying ||
		homeFocusGraph[HomeFocusNowPlaying].Left != HomeFocusBattery {
		t.Fatal("Home focus graph does not place the battery gauge between clock and now playing")
	}
	if !isHomeHeaderFocusID(HomeFocusBattery) {
		t.Fatal("HomeFocusBattery must be a Home header focus ID")
	}
	oldLayout, oldActive := homeLayout, homeLayoutActive
	t.Cleanup(func() {
		homeLayout, homeLayoutActive = oldLayout, oldActive
	})
	homeLayout = NewHomeLayout(1280, 720)
	homeLayoutActive = true
	if !homeLayout.Focus.Set(HomeFocusBattery) {
		t.Fatal("HomeFocusBattery should be focusable by default")
	}
	homeActivate(nil)
	if !batteryPopoverOpen {
		t.Fatal("A on the Home battery chip should open the card")
	}
}

// TestBatteryPopoverRenderSmoke paints the card with real fonts into a
// software renderer: the card hangs under the gauge at a real width, and
// drawing with a live estimate and process rows does not panic.
func TestBatteryPopoverRenderSmoke(t *testing.T) {
	batteryPopoverTestCleanup(t)
	oldW, oldH := screenWidth, screenHeight
	oldPct, oldChg, oldEst := statusBatteryPercent, statusBatteryCharging, batteryPopoverEstimate
	oldAnchor := statusBatteryRect
	t.Cleanup(func() {
		screenWidth, screenHeight = oldW, oldH
		statusBatteryPercent, statusBatteryCharging, batteryPopoverEstimate = oldPct, oldChg, oldEst
		statusBatteryRect = oldAnchor
	})
	screenWidth, screenHeight = 1280, 720
	statusBatteryRect = sdl.Rect{X: 1030, Y: 0, W: 70, H: 56}
	statusBatteryPercent = func() int { return 72 }
	statusBatteryCharging = func() bool { return false }
	batteryPopoverEstimate = func() batteryEstimate {
		return batteryEstimate{OK: true, Pct: 72, Left: 190 * time.Minute}
	}

	if !ttf.WasInit() {
		if err := ttf.Init(); err != nil {
			t.Fatalf("init SDL_ttf: %v", err)
		}
	}
	renderer, _ := settingsTestRenderer(t, screenWidth, screenHeight)
	t.Cleanup(func() {
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
	})

	batteryPopoverOpen = true
	batteryPower.mu.Lock()
	// Stop any goroutine and publish fixed rows for the frame.
	if batteryPower.stop != nil {
		close(batteryPower.stop)
		batteryPower.stop = nil
	}
	batteryPower.gen++
	batteryPower.rows = []powerProc{
		{PID: 101, Name: "retroarch", CPU: 42.5},
		{PID: 102, Name: "jukaui", CPU: 6.2},
	}
	batteryPower.err = ""
	batteryPower.ready = true
	batteryPower.mu.Unlock()

	renderBatteryPopover(renderer, &Config{})
	card := batteryPopoverUI.card
	if card.W != batteryPanelW || card.H <= 0 {
		t.Fatalf("card = %+v, want width %d and a positive height", card, batteryPanelW)
	}
	if card.X < 0 || card.Y < 0 || card.X+card.W > screenWidth || card.Y+card.H > screenHeight {
		t.Fatalf("card %+v escapes the screen", card)
	}
	if card.Y < statusBatteryRect.Y+statusBatteryRect.H {
		t.Fatalf("card Y %d is not under the gauge %+v", card.Y, statusBatteryRect)
	}
}

// TestBatteryGaugeMeasuredByRealBars paints the real scene status bar and the
// real Home header with a pinned battery, then clicks where each one actually
// measured the gauge: this catches a dropped measurement line that the
// hand-set rect tests above cannot see.
func TestBatteryGaugeMeasuredByRealBars(t *testing.T) {
	batteryPopoverTestCleanup(t)
	clearMeasuredChromeForTest(t)
	if !ttf.WasInit() {
		if err := ttf.Init(); err != nil {
			t.Fatalf("init SDL_ttf: %v", err)
		}
	}
	if sdl.WasInit(sdl.INIT_VIDEO)&sdl.INIT_VIDEO == 0 {
		if err := sdl.Init(sdl.INIT_VIDEO); err != nil {
			t.Fatalf("init SDL video: %v", err)
		}
	}
	oldW, oldH, oldScene := screenWidth, screenHeight, currentSceneIndex
	oldPct, oldChg, oldEst := statusBatteryPercent, statusBatteryCharging, batteryPopoverEstimate
	oldLayout, oldActive := homeLayout, homeLayoutActive
	t.Cleanup(func() {
		screenWidth, screenHeight, currentSceneIndex = oldW, oldH, oldScene
		statusBatteryPercent, statusBatteryCharging, batteryPopoverEstimate = oldPct, oldChg, oldEst
		homeLayout, homeLayoutActive = oldLayout, oldActive
		a11yRefreshFonts()
	})
	screenWidth, screenHeight = 1280, 720
	statusBatteryPercent = func() int { return 72 }
	statusBatteryCharging = func() bool { return false }
	batteryPopoverEstimate = func() batteryEstimate {
		return batteryEstimate{OK: true, Pct: 72, Left: 190 * time.Minute}
	}
	renderer, _ := settingsTestRenderer(t, screenWidth, screenHeight)
	t.Cleanup(func() {
		ClearTextCache()
		ClearShapeCache()
		ClearIconAtlas()
	})
	cfg := &Config{Scenes: []SceneConfig{{Name: "Main"}}}
	currentSceneIndex = 0

	// A scene's shared status bar measures the gauge; its centre opens the
	// card and the card hangs under the measured rect.
	renderStatusBar(renderer, cfg)
	if statusBatteryRect.W <= 0 || statusBatteryRect.H <= 0 {
		t.Fatalf("scene status bar did not measure the battery gauge: %+v", statusBatteryRect)
	}
	barGauge := statusBatteryRect
	if !handleChromeBarClick(barGauge.X+barGauge.W/2, barGauge.Y+barGauge.H/2, cfg) || !batteryPopoverOpen {
		t.Fatalf("clicking the measured gauge %+v did not open the battery card", barGauge)
	}
	renderBatteryPopover(renderer, cfg)
	if batteryPopoverUI.card.W != batteryPanelW || batteryPopoverUI.card.Y < barGauge.Y+barGauge.H {
		t.Fatalf("card %+v did not hang under the measured gauge %+v", batteryPopoverUI.card, barGauge)
	}
	batteryPopoverOpen = false
	batteryPowerStop()

	// Home's own header measures the same gauge into the same rect, and a
	// click on it opens the card through Home's item rect.
	statusBatteryRect = sdl.Rect{}
	layout := NewHomeLayout(1280, 720)
	homeLayout = layout
	homeLayoutActive = true
	layout.drawHeader(renderer, loadHomeFonts(), HomeViewData{StatusParts: headerStatusParts(cfg)})
	if statusBatteryRect.W <= 0 || statusBatteryRect.H <= 0 {
		t.Fatalf("Home header did not measure the battery gauge: %+v", statusBatteryRect)
	}
	if layout.Items[HomeFocusBattery].Rect != statusBatteryRect {
		t.Fatalf("Home battery item rect %+v differs from the gauge %+v", layout.Items[HomeFocusBattery].Rect, statusBatteryRect)
	}
	if !layout.Focus.IsEnabled(HomeFocusBattery) {
		t.Fatal("Home battery gauge should be focusable when drawn")
	}
	homeGauge := statusBatteryRect
	if !handleHomeMouseClick(homeGauge.X+homeGauge.W/2, homeGauge.Y+homeGauge.H/2, cfg) || !batteryPopoverOpen {
		t.Fatalf("clicking Home's measured gauge %+v did not open the battery card", homeGauge)
	}
}
