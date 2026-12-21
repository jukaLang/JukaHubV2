package main

// batterypopover.go — the card the top bar's battery icon opens.
//
// The battery gauge sits in the top bar's system corner (statusbar_status.go),
// right of the clock and left of the now-playing chip, on Home and on every
// scene's status bar. A, a click or a tap on it opens this card under it:
//
//   - a large battery icon with the charge percentage and the battery's own
//     estimate written inside it: the time left, or the time to full on the
//     charger (battery_eta.go supplies the estimate, never a second guess);
//   - the processes that drain the power most right now, busiest CPU first,
//     as a share of the device's CPU time over the last sample window;
//   - the estimate's basis, in words (batteryETADetailFor).
//
// It is a top-bar overlay like the volume and brightness cards: modal while it
// is up (the pad, the keys and the pointer all belong to it), closed by B, Esc
// or a click outside, and put away when the scene changes, Quick Settings opens
// or a full-screen surface covers the header.
//
//	Pad:      A/Y refresh the process list, B/Back/Start close
//	Keyboard: R, Enter or Space refresh, Esc/B close
//	Pointer:  click outside the card closes; the card itself is inert

import (
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shirou/gopsutil/v4/process"
	"github.com/veandco/go-sdl2/sdl"
)

const (
	// batteryPanelW is the card's width on the 1280-wide canvas.
	batteryPanelW = int32(460)
	// batteryProcRows is how many processes the drain list shows.
	batteryProcRows = 6
	// batteryIconMaxH and batteryIconMinH bound the large cell's height; the
	// cell shrinks on a short screen so the card still fits.
	batteryIconMaxH = int32(96)
	batteryIconMinH = int32(64)

	// The process sampler: a short first window so the list fills in at once,
	// then one refresh every batteryPowerEvery while the card is up. It runs
	// on its own goroutine; the render thread only copies the last rows.
	batteryPowerFirstWait = 700 * time.Millisecond
	batteryPowerEvery     = 2500 * time.Millisecond
	// batteryPowerMinCPU drops processes that used less than half a percent of
	// the device's CPU time in the window: noise, not a drain worth naming.
	batteryPowerMinCPU = 0.5
)

// batteryPopoverOpen is the card's open flag (render/event thread).
var batteryPopoverOpen bool

// batteryPopoverUI is the card as last drawn, so the pointer handler knows what
// is inside it.
var batteryPopoverUI struct {
	card sdl.Rect
}

// batteryPopoverEstimate supplies the estimate (battery_eta.go); a variable so
// a render test can pin one instead of depending on the host's battery.
var batteryPopoverEstimate = batteryETA

// powerProc is one process in the card's "Drains power most" list.
type powerProc struct {
	PID  int32
	Name string
	CPU  float64 // percent of the device's total CPU time over the sample window
}

// powerProcTimes is one process in a raw sample: its name and cumulative CPU
// seconds (user + system).
type powerProcTimes struct {
	name string
	cpu  float64
}

// batteryPopoverIconText is the two lines written inside the big battery icon:
// the level and the estimated time ("about 3 h 10 min left", "full in about
// 40 min", "almost full"). Without an estimate it says what the estimator is
// doing in the same words its detail line uses; it never invents a time. Pure.
func batteryPopoverIconText(pct int, e batteryEstimate) (level, eta string) {
	if pct < 0 {
		return "—", "No battery reading"
	}
	if pct > 100 {
		pct = 100
	}
	level = strconv.Itoa(pct) + "%"
	if e.Full {
		return level, "Fully charged"
	}
	if phrase := batteryETAPhraseFor(e); phrase != "" {
		return level, batteryETACapitalize(phrase)
	}
	switch {
	case e.Holding:
		return level, "Holding its charge"
	case e.Charging:
		return level, "Measuring how fast it charges"
	}
	return level, "Measuring how fast it drains"
}

// batteryPopoverStatus is the state word at the card's top right. Pure.
func batteryPopoverStatus(e batteryEstimate, charging bool) string {
	switch {
	case e.Full:
		return "Charged"
	case e.Charging, charging:
		return "Charging"
	case e.OnCable:
		return "On cable"
	}
	return "On battery"
}

// batteryPowerPercent writes a CPU share for a row: "<1%", one decimal under
// 10%, whole numbers above. Pure.
func batteryPowerPercent(pct float64) string {
	if pct < 1 {
		return "<1%"
	}
	if pct < 9.95 {
		return strconv.FormatFloat(pct, 'f', 1, 64) + "%"
	}
	return strconv.FormatFloat(pct, 'f', 0, 64) + "%"
}

// batteryPopoverLayout is where everything on the card goes.
type batteryPopoverLayout struct {
	card, cell, nub, hint sdl.Rect
	titleY, titleH        int32
	detailY, headY        int32
	rowsY, rowH, rowStep  int32
	placeholderY          int32
	pad                   int32
	rows                  int
}

// batteryPopoverLayoutFor anchors the card under the battery icon (or under
// the bar before the icon was measured), clamped to the screen, and lays its
// rows out from the measured font heights. It keeps the card on screen on a
// short panel by shrinking the icon and dropping process rows. Pure.
func batteryPopoverLayoutFor(screenW, screenH int32, anchor sdl.Rect, titleH, largeH, smallH int32, rows int) batteryPopoverLayout {
	if rows < 0 {
		rows = 0
	}
	if rows > batteryProcRows {
		rows = batteryProcRows
	}
	pad := volumePanelPad
	w := batteryPanelW
	if w > screenW-32 {
		w = screenW - 32
	}
	if w < 200 {
		w = 200
	}

	// On a short panel (a 480x272 handheld) the margins and gaps tighten so
	// the icon, its words and at least one line of the card still fit under
	// the bar.
	titleGap, iconDetailGap, detailSectionGap := int32(10), int32(6), int32(12)
	headRowsGap, rowsHintGap := int32(8), int32(12)
	if screenH < 400 {
		pad = 12
		titleGap, iconDetailGap, detailSectionGap = 6, 4, 8
		headRowsGap, rowsHintGap = 4, 6
	}
	minCellForText := largeH + 2 + smallH + 10
	cellH := batteryIconMaxH
	if minH := largeH + smallH + 22; cellH < minH {
		cellH = minH
	}
	if screenH < 560 {
		cellH = max32(minCellForText, batteryIconMinH)
	}
	rowH := max32(smallH+10, 26)
	rowStep := rowH + 4
	hintH := smallH
	measure := func(rows int, cellH int32) int32 {
		h := pad + titleH + titleGap + cellH + iconDetailGap + smallH + detailSectionGap + smallH + headRowsGap
		if rows > 0 {
			h += int32(rows) * rowStep
		} else {
			h += smallH + 4
		}
		return h + rowsHintGap + hintH + pad
	}
	h := measure(rows, cellH)

	top := HomeTopBarH + 8
	if anchor.W > 0 {
		top = anchor.Y + anchor.H + 8
	}
	maxH := screenH - top - 8
	if h > maxH {
		cellH = max32(minCellForText, batteryIconMinH)
		h = measure(rows, cellH)
		for rows > 0 && h > maxH {
			rows--
			h = measure(rows, cellH)
		}
	}
	if top+h > screenH-8 {
		top = screenH - 8 - h
	}
	if top < 8 {
		top = 8
	}

	x := screenW - 32 - w
	if anchor.W > 0 {
		x = anchor.X + anchor.W/2 - w/2
	}
	if x+w > screenW-16 {
		x = screenW - 16 - w
	}
	if x < 16 {
		x = 16
	}

	nubW := int32(12)
	if n := cellH / 7; n > nubW {
		nubW = n
	}
	l := batteryPopoverLayout{rows: rows, rowH: rowH, rowStep: rowStep, titleH: titleH, pad: pad}
	y := top + pad
	l.titleY = y
	y += titleH + titleGap
	cellW := w - 2*pad - nubW - 3
	l.cell = sdl.Rect{X: x + pad, Y: y, W: cellW, H: cellH}
	nubH := cellH * 42 / 100
	if nubH < 8 {
		nubH = 8
	}
	l.nub = sdl.Rect{X: l.cell.X + cellW + 3, Y: y + (cellH-nubH)/2, W: nubW, H: nubH}
	y += cellH + iconDetailGap
	l.detailY = y
	y += smallH + detailSectionGap
	l.headY = y
	y += smallH + headRowsGap
	l.rowsY = y
	l.placeholderY = y
	if rows > 0 {
		y += int32(rows) * rowStep
	} else {
		y += smallH + 4
	}
	y += rowsHintGap
	l.hint.Y = y
	l.hint.H = hintH
	y += hintH + pad
	l.card = sdl.Rect{X: x, Y: top, W: w, H: y - top}
	return l
}

// ── Power-drain process sampler ───────────────────────────────────────────

// batteryPowerSample reads every process's name and cumulative CPU time.
// gopsutil is the project's process library (processes.go); it is a variable
// so tests can feed samples without depending on the host's processes.
var batteryPowerSample = readBatteryPowerSample

func readBatteryPowerSample() (map[int32]powerProcTimes, error) {
	procs, err := process.Processes()
	if err != nil {
		return nil, err
	}
	out := make(map[int32]powerProcTimes, len(procs))
	for _, p := range procs {
		if p == nil {
			continue
		}
		ts, err := p.Times()
		if err != nil || ts == nil {
			continue
		}
		name, err := p.Name()
		name = strings.TrimSpace(name)
		if err != nil || name == "" {
			name = "pid " + strconv.Itoa(int(p.Pid))
		}
		out[p.Pid] = powerProcTimes{name: name, cpu: ts.User + ts.System}
	}
	return out, nil
}

// batteryPowerRank turns two CPU-time samples into the busiest processes:
// CPU is the share of the whole device's CPU time used over dt seconds
// (delta CPU seconds / (dt * cores) * 100), capped at 100, only processes in
// both samples that used at least batteryPowerMinCPU percent, busiest first,
// at most batteryProcRows. Pure.
func batteryPowerRank(prev, cur map[int32]powerProcTimes, dt float64, cores int) []powerProc {
	if dt <= 0 || len(prev) == 0 || len(cur) == 0 {
		return nil
	}
	if cores < 1 {
		cores = 1
	}
	rows := make([]powerProc, 0, len(cur))
	for pid, c := range cur {
		p, ok := prev[pid]
		if !ok {
			continue
		}
		d := c.cpu - p.cpu
		if d <= 0 {
			continue
		}
		pct := d / (dt * float64(cores)) * 100
		if pct <= 0 {
			continue
		}
		if pct > 100 {
			pct = 100
		}
		if pct < batteryPowerMinCPU {
			continue
		}
		name := c.name
		if name == "" {
			name = p.name
		}
		rows = append(rows, powerProc{PID: pid, Name: name, CPU: pct})
	}
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].CPU != rows[j].CPU {
			return rows[i].CPU > rows[j].CPU
		}
		if rows[i].Name != rows[j].Name {
			return rows[i].Name < rows[j].Name
		}
		return rows[i].PID < rows[j].PID
	})
	if len(rows) > batteryProcRows {
		rows = rows[:batteryProcRows]
	}
	return rows
}

// batteryPower is the sampler's published state: written by the sampler
// goroutine under mu, copied by render and tests under mu.
var batteryPower struct {
	mu    sync.Mutex
	gen   uint64
	stop  chan struct{}
	rows  []powerProc
	err   string
	ready bool
}

// batteryPowerPublish stores one sample for the sampler generation gen; a
// sample from a card that was already closed (or reopened) is dropped.
func batteryPowerPublish(gen uint64, rows []powerProc, errText string) {
	batteryPower.mu.Lock()
	defer batteryPower.mu.Unlock()
	if batteryPower.gen != gen {
		return
	}
	if errText != "" {
		batteryPower.err = errText
		return
	}
	batteryPower.rows = rows
	batteryPower.err = ""
	batteryPower.ready = true
}

func batteryPowerLoop(gen uint64, stop <-chan struct{}) {
	prev, err := batteryPowerSample()
	if err != nil {
		batteryPowerPublish(gen, nil, err.Error())
		return
	}
	prevAt := time.Now()
	wait := batteryPowerFirstWait
	for {
		timer := time.NewTimer(wait)
		select {
		case <-stop:
			timer.Stop()
			return
		case <-timer.C:
		}
		wait = batteryPowerEvery
		cur, err := batteryPowerSample()
		now := time.Now()
		if err != nil {
			batteryPowerPublish(gen, nil, err.Error())
			continue
		}
		rows := batteryPowerRank(prev, cur, now.Sub(prevAt).Seconds(), runtime.NumCPU())
		prev, prevAt = cur, now
		batteryPowerPublish(gen, rows, "")
	}
}

// batteryPowerStart restarts the sampler for a freshly opened card: the old
// goroutine (if any) is stopped, the rows are cleared and the first sample is
// taken after batteryPowerFirstWait.
func batteryPowerStart() {
	batteryPower.mu.Lock()
	if batteryPower.stop != nil {
		close(batteryPower.stop)
	}
	batteryPower.gen++
	gen := batteryPower.gen
	stop := make(chan struct{})
	batteryPower.stop = stop
	batteryPower.rows = nil
	batteryPower.err = ""
	batteryPower.ready = false
	batteryPower.mu.Unlock()
	go batteryPowerLoop(gen, stop)
}

// batteryPowerStop ends the sampler and forgets its rows.
func batteryPowerStop() {
	batteryPower.mu.Lock()
	if batteryPower.stop != nil {
		close(batteryPower.stop)
		batteryPower.stop = nil
	}
	batteryPower.gen++
	batteryPower.rows = nil
	batteryPower.err = ""
	batteryPower.ready = false
	batteryPower.mu.Unlock()
}

// batteryPowerSnapshot copies the last published rows and status for the
// render thread.
func batteryPowerSnapshot() (rows []powerProc, errText string, ready bool) {
	batteryPower.mu.Lock()
	defer batteryPower.mu.Unlock()
	if len(batteryPower.rows) > 0 {
		rows = append([]powerProc(nil), batteryPower.rows...)
	}
	return rows, batteryPower.err, batteryPower.ready
}

// ── Open, close, input ────────────────────────────────────────────────────

// toggleBatteryPopover opens or closes the card. It is exclusive with the
// other top-bar overlays and does not open under Quick Settings, which is
// drawn over it and would leave it holding the pad unseen.
func toggleBatteryPopover() {
	if batteryPopoverOpen {
		dismissBatteryPopover()
		return
	}
	if qs.open {
		return
	}
	batteryPopoverOpen = true
	homeCalendarOpen = false
	tb.startOpen = false
	nc.open = false
	dismissWeatherPopover()
	dismissVolumePopover()
	dismissBrightnessPopover()
	batteryPowerStart()
}

// dismissBatteryPopover closes the card. A no-op when it is closed, so every
// dismissal path (a scene change, an outside click) can call it.
func dismissBatteryPopover() {
	if !batteryPopoverOpen {
		return
	}
	batteryPopoverOpen = false
	batteryPowerStop()
}

// batteryPopoverRefresh restarts the process sample now.
func batteryPopoverRefresh() {
	batteryPowerStart()
}

// ctrlBatteryPopover owns the pad while the card is up: no press may reach the
// scene underneath.
func ctrlBatteryPopover(e *sdl.ControllerButtonEvent, config *Config) bool {
	if e == nil || e.Type != sdl.CONTROLLERBUTTONDOWN {
		return true
	}
	switch e.Button {
	case sdl.CONTROLLER_BUTTON_A, sdl.CONTROLLER_BUTTON_Y:
		batteryPopoverRefresh()
		PlayNavSound()
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		dismissBatteryPopover()
		PlayBackSound()
	}
	return true
}

// batteryPopoverKey is the keyboard's half of the same bindings. It owns every
// key while the card is up.
func batteryPopoverKey(e *sdl.KeyboardEvent, config *Config) bool {
	if e == nil || e.Type != sdl.KEYDOWN || !batteryPopoverOpen {
		return false
	}
	switch e.Keysym.Sym {
	case sdl.K_r, sdl.K_RETURN, sdl.K_KP_ENTER, sdl.K_SPACE, sdl.K_a:
		if e.Repeat == 0 {
			batteryPopoverRefresh()
			PlayNavSound()
		}
	case sdl.K_ESCAPE, sdl.K_b, sdl.K_BACKSPACE:
		dismissBatteryPopover()
		PlayBackSound()
	case sdl.K_F10:
		// F10 is Start's keyboard twin (inputhints.go), and Start closes the
		// card on the pad.
		if e.Repeat == 0 {
			dismissBatteryPopover()
			PlayBackSound()
		}
	}
	return true
}

// batteryPopoverMouseDown takes every click while the card is up: a click
// inside the card is inert, and a click anywhere else closes the card without
// pressing what is under it.
func batteryPopoverMouseDown(mx, my int32, config *Config) bool {
	if !batteryPopoverOpen {
		return false
	}
	if batteryPopoverUI.card.W > 0 && !pointInRect(mx, my, batteryPopoverUI.card) {
		dismissBatteryPopover()
	}
	return true
}

// batteryPopoverPointerMotion keeps the pointer from hovering (and so
// focusing) the cards behind the card while it is up.
func batteryPopoverPointerMotion(config *Config, x, y int32, held bool) bool {
	return batteryPopoverOpen
}

// batteryWheel swallows the wheel while the card is up so the scene behind it
// does not scroll under the pointer.
func batteryWheel(config *Config, x, y, dy int32) bool {
	return batteryPopoverOpen
}

// renderBatteryPopover draws the card. The shared render loop calls it on every
// screen with the other top-bar overlays (renderTopBarOverlays), so it floats
// above the scene and its status bar.
func renderBatteryPopover(renderer *sdl.Renderer, config *Config) {
	if !batteryPopoverOpen || renderer == nil {
		return
	}
	font, _ := getCachedFont(config, "small")
	medium, _ := getCachedFont(config, "medium")
	large, _ := getCachedFont(config, "large")
	if medium == nil {
		medium = font
	}
	if large == nil {
		large = medium
	}
	if font == nil || medium == nil || large == nil {
		return
	}
	// The rows update in the background and the estimate counts down: ask for
	// a few frames a second while the card is up.
	requestFrameEvery(300)

	rows, errText, ready := batteryPowerSnapshot()
	// Reserve the full row block even before the first sample (or when only a
	// few processes are busy): the card then keeps one height instead of
	// growing under the pointer a moment after it opens.
	layoutRows := len(rows)
	if layoutRows < batteryProcRows {
		layoutRows = batteryProcRows
	}
	lay := batteryPopoverLayoutFor(screenWidth, screenHeight, statusBatteryRect,
		int32(medium.Height()), int32(large.Height()), int32(font.Height()), layoutRows)
	batteryPopoverUI.card = lay.card

	pct := statusBatteryPercent()
	charging := statusBatteryCharging()
	e := batteryPopoverEstimate()
	col := statusBatteryColor(pct)
	if pct < 0 {
		col = ColorTextSecondary()
	}
	if charging {
		col = statusBatteryChargingColor()
	}

	drawOverlayScrimFade(renderer, volumeScrimFade)
	drawOverlayCard(renderer, lay.card)
	drawOverlayCardAccent(renderer, lay.card.X, lay.card.Y, lay.card.W)

	pad := lay.pad
	left := lay.card.X + pad
	right := lay.card.X + lay.card.W - pad
	textW := lay.card.W - 2*pad

	// Title row: "Battery" left, the state word right. Both use the theme's
	// text inks so the card stays readable on the light and contrast themes;
	// the gauge's own colour stays on the icon.
	renderText(renderer, config, medium, "Battery", ColorTextPrimary(), left, lay.titleY)
	state := batteryPopoverStatus(e, charging)
	stateInk := ColorTextSecondary()
	if charging {
		stateInk = glassAccent()
	}
	sw, _ := measureText(medium, state)
	renderText(renderer, config, medium, state, stateInk, right-sw, lay.titleY)

	// The large battery icon: cell outline, charge fill and terminal nub, with
	// the percentage and the estimated time written inside the cell.
	cell := lay.cell
	fill := pct
	if fill < 0 {
		fill = 0
	}
	if fill > 100 {
		fill = 100
	}
	strokeRoundedRect(renderer, cell.X, cell.Y, cell.W, cell.H, 12, 3, WithAlpha(col, 230))
	fillRoundedRect(renderer, lay.nub.X, lay.nub.Y, lay.nub.W, lay.nub.H, 4, WithAlpha(col, 230))
	inner := sdl.Rect{X: cell.X + 5, Y: cell.Y + 5, W: cell.W - 10, H: cell.H - 10}
	if inner.W > 0 && inner.H > 0 {
		fillRoundedRect(renderer, inner.X, inner.Y, inner.W, inner.H, 8, WithAlpha(col, 26))
		if fill > 0 {
			fw := inner.W * int32(fill) / 100
			if fw < 3 {
				fw = 3
			}
			if fw > inner.W {
				fw = inner.W
			}
			fillRoundedRect(renderer, inner.X, inner.Y, fw, inner.H, 8, WithAlpha(col, 88))
		}
	}
	level, eta := batteryPopoverIconText(pct, e)
	eta = ellipsize(font, eta, cell.W-28)
	levelH := int32(large.Height())
	etaH := int32(font.Height())
	totalH := levelH + 2 + etaH
	ty := cell.Y + (cell.H-totalH)/2
	cx := cell.X + cell.W/2
	// The card's text ink follows the theme: near-white on the dark themes,
	// near-black on the light ones, so the two lines hold their contrast
	// against the tinted cell fill in every palette.
	ink := ColorTextPrimary()
	drawText(renderer, large, level, cx, ty, ink, textAlignCenter)
	drawText(renderer, font, eta, cx, ty+levelH+2, ink, textAlignCenter)

	// The estimate's basis in words, as Settings shows it.
	detail := batteryETADetailFor(e)
	if pct < 0 {
		detail = "No battery reading"
	}
	if detail == "" {
		detail = " "
	}
	renderText(renderer, config, font, ellipsize(font, detail, textW), ColorTextTertiary(), left, lay.detailY)

	// The drain list: heading, the measure note, then the rows. The note names
	// the measure (CPU time share), because that is what the sampler reads;
	// hardware video decoders do not report their work here.
	renderText(renderer, config, font, "Drains power most", ColorTextSecondary(), left, lay.headY)
	note := "Share of CPU time"
	nw, _ := measureText(font, note)
	renderText(renderer, config, font, note, ColorTextTertiary(), right-nw, lay.headY)
	accent := glassAccent()
	if len(rows) == 0 || lay.rows == 0 {
		msg := "Measuring which processes drain the most…"
		switch {
		case errText != "":
			msg = "Process list not available: " + firstLine(errText)
		case len(rows) > 0:
			// A short screen had no room for the rows: name the busiest one
			// on the placeholder line instead of showing an empty list.
			msg = "Top: " + rows[0].Name + " · " + batteryPowerPercent(rows[0].CPU) + " of CPU time"
		case ready:
			msg = "No process used measurable CPU time just now"
		}
		renderText(renderer, config, font, ellipsize(font, msg, textW), ColorTextTertiary(), left, lay.placeholderY)
	} else {
		for i := 0; i < lay.rows && i < len(rows); i++ {
			r := rows[i]
			row := sdl.Rect{X: left, Y: lay.rowsY + int32(i)*lay.rowStep, W: textW, H: lay.rowH}
			fillRoundedRect(renderer, row.X, row.Y, row.W, row.H, 6, glassA(22))
			barW := int32(float64(row.W) * uiClamp01(r.CPU/100))
			if barW > 0 {
				if barW < 4 {
					barW = 4
				}
				fillRoundedRect(renderer, row.X, row.Y, barW, row.H, 6, WithAlpha(accent, 46))
			}
			cpuText := batteryPowerPercent(r.CPU)
			cw, _ := measureText(font, cpuText)
			name := ellipsize(font, r.Name, row.W-20-cw-10)
			ty := row.Y + (row.H-int32(font.Height()))/2
			renderText(renderer, config, font, name, ColorTextPrimary(), row.X+10, ty)
			renderText(renderer, config, font, cpuText, accent, row.X+row.W-10-cw, ty)
		}
	}

	hint := hintLine(FooterHint{"A", "Refresh"}, FooterHint{"B", "Close"})
	renderText(renderer, config, font, ellipsize(font, hint, textW), ColorTextTertiary(), left, lay.hint.Y)
}
