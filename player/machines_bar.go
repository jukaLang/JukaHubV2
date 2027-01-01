package main

// machines_bar.go — a touch- and pad-friendly action bar for Machines.
//
// The Smart Pro's 1280x720 touchscreen can tap actions directly, while its
// original sticks do not press in (no L3/R3). A visible row of buttons above
// the footer puts every common action one tap away, or one Guide press + A on
// the pad, instead of hiding them behind a long settings list.

import (
	"strconv"

	"github.com/veandco/go-sdl2/sdl"
)

type machinesBarDef struct {
	title  string
	value  func() string
	action func()
}

var (
	machinesQuickBarOpen  bool
	machinesQuickBarIndex int
	machinesBarHover      = -1
)

func machinesBarValuePinned() string {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) && machinesBodies[machinesSelected].pinned {
		return "On"
	}
	return "Off"
}

func machinesBarValueMaterial() string {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) {
		return machinesMaterialName(machinesBodies[machinesSelected].material)
	}
	return machinesMaterialName(machinesSpawnMaterial)
}

func machinesBarValueField() string {
	return machinesFieldName(machinesFieldMode)
}

func machinesBarValueLink() string {
	return machinesLinkModeName(machinesLinkMode)
}

func machinesBarValueRotate() string {
	if machinesSelected >= 0 && machinesSelected < len(machinesBodies) && machinesBodies[machinesSelected].box {
		return strconv.Itoa(int(machinesBodies[machinesSelected].angle*180/3.14159265)) + "°"
	}
	return "Q/E"
}

func machinesBarDefs() []machinesBarDef {
	return []machinesBarDef{
		{title: "Spawn", value: func() string { return "A" }, action: machinesSpawn},
		{title: "Pin", value: machinesBarValuePinned, action: machinesTogglePin},
		{title: "Pause", value: func() string {
			if machinesPaused {
				return "Paused"
			}
			return "Running"
		}, action: func() { machinesPaused = !machinesPaused }},
		{title: "Rotate", value: machinesBarValueRotate, action: func() { machinesRotateSelected(0.2) }},
		{title: "Material", value: machinesBarValueMaterial, action: func() { machinesCycleMaterial(1) }},
		{title: "Field", value: machinesBarValueField, action: func() {
			machinesFieldMode = (machinesFieldMode + 1) % machinesFieldCount
			playHaptic(hapticTogglePulse)
		}},
		{title: "Blast", value: func() string { return "H" }, action: func() { machinesBlastSelected() }},
		{title: "Link", value: machinesBarValueLink, action: func() {
			machinesLinkSelected(machinesLinkMode == machinesLinkRope)
		}},
		{title: "Undo", value: func() string { return "Z" }, action: func() {
			if !machinesUndo() {
				ShowToast("Nothing to undo", ToastKindInfo)
			}
		}},
		{title: "Redo", value: func() string { return "Y" }, action: func() {
			if !machinesRedo() {
				ShowToast("Nothing to redo", ToastKindInfo)
			}
		}},
		{title: "Shake", value: func() string { return "K" }, action: machinesShake},
		{title: "Scene", value: machinesFunSceneShort, action: machinesNextFunScene},
		{title: "Hoop", value: func() string { return machinesOnOff(machinesHoopEnabled) }, action: machinesToggleHoop},
		{title: "More", value: func() string { return "M" }, action: func() {
			machinesQuickBarOpen = false
			machinesOpenPanel()
		}},
	}
}

// machinesBarLayout returns the bar's bounding box and button geometry. The
// same layout is used for drawing and pointer hit-testing, so a tap always
// lands on the button it appears to press.
func machinesBarLayout() (rect sdl.Rect, cols, rows int, btnW, btnH, gap int32) {
	count := len(machinesBarDefs())
	margin := scaleX(16, screenWidth)
	barW := int32(screenWidth) - 2*margin
	if barW < 0 {
		barW = 0
	}
	cols = count
	if barW < 1000 {
		cols = 6
	}
	if cols < 1 {
		cols = 1
	}
	rows = (count + cols - 1) / cols
	btnH = 40
	if screenHeight < 600 {
		btnH = 30
	}
	gap = 6
	pad := 6
	barH := int32(rows)*btnH + int32(rows-1)*gap + int32(2*pad)
	bottom := int32(screenHeight) - footerBarHeight() - 8
	y := bottom - barH
	btnW = (barW - int32(2*pad) - int32(cols-1)*gap) / int32(cols)
	if btnW < 8 {
		btnW = 8
	}
	return sdl.Rect{X: margin, Y: y, W: barW, H: barH}, cols, rows, btnW, btnH, gap
}

func machinesBarHeight() int32 {
	rect, _, _, _, _, _ := machinesBarLayout()
	return rect.H
}

func machinesBarButtonRect(index int) (sdl.Rect, bool) {
	defs := machinesBarDefs()
	if index < 0 || index >= len(defs) {
		return sdl.Rect{}, false
	}
	rect, cols, _, btnW, btnH, gap := machinesBarLayout()
	pad := int32(6)
	row, col := index/cols, index%cols
	x := rect.X + pad + int32(col)*(btnW+gap)
	y := rect.Y + pad + int32(row)*(btnH+gap)
	return sdl.Rect{X: x, Y: y, W: btnW, H: btnH}, true
}

func machinesBarHit(x, y int32) int {
	for i := range machinesBarDefs() {
		r, ok := machinesBarButtonRect(i)
		if ok && x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H {
			return i
		}
	}
	return -1
}

func machinesBarMove(delta int) {
	n := len(machinesBarDefs())
	if n <= 0 || delta == 0 {
		return
	}
	machinesQuickBarIndex = (machinesQuickBarIndex + delta%n + n) % n
	playHaptic(hapticNavPulse)
}

func machinesBarActivate(index int) {
	defs := machinesBarDefs()
	if index < 0 || index >= len(defs) {
		return
	}
	machinesQuickBarIndex = index
	playHaptic(hapticActivatePulse)
	defs[index].action()
}

func machinesDrawBar(r *sdl.Renderer, config *Config) {
	if r == nil || screenWidth <= 0 || screenHeight <= 0 {
		return
	}
	if config == nil {
		config = &Config{}
	}
	rect, _, _, _, _, _ := machinesBarLayout()
	if rect.W <= 0 || rect.H <= 0 {
		return
	}
	id := machinesBarDefs()
	small := getFontSized(config, "small", 13)
	if small == nil {
		return
	}
	fillRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, 12, WithAlpha(ColorBackground, 232))
	strokeRoundedRect(r, rect.X, rect.Y, rect.W, rect.H, 12, 1, ColorBorderSubtle)
	for i, def := range id {
		btn, ok := machinesBarButtonRect(i)
		if !ok {
			continue
		}
		focused := machinesQuickBarOpen && i == machinesQuickBarIndex
		hovered := !machinesQuickBarOpen && i == machinesBarHover
		bg := WithAlpha(ColorBorderSubtle, 90)
		edge := ColorBorderDefault
		if focused || hovered {
			bg = WithAlpha(ColorAccent, 55)
			edge = FocusInk(ColorAccent)
		}
		fillRoundedRect(r, btn.X, btn.Y, btn.W, btn.H, 8, bg)
		strokeRoundedRect(r, btn.X, btn.Y, btn.W, btn.H, 8, 1, edge)
		label := def.title
		if focused {
			label = "A " + label
		}
		tw, _ := measureText(small, label)
		if tw > btn.W-6 {
			label = def.title
			tw, _ = measureText(small, label)
		}
		lx := btn.X + (btn.W-tw)/2
		titleY := btn.Y + 2
		if btn.H >= 36 {
			titleY = btn.Y + 4
		}
		renderText(r, config, small, label, ColorTextPrimary(), lx, titleY)
		if def.value != nil && btn.H >= 30 {
			val := def.value()
			vw, _ := measureText(small, val)
			if vw <= btn.W-6 {
				renderText(r, config, small, val, ColorTextSecondary(),
					btn.X+(btn.W-vw)/2, titleY+int32(small.Height()))
			}
		}
	}
}

// machinesShoulder gives L2 / R2 to Pin and Gravity on Machines (shoulders.go
// routes trigger presses here). The original Smart Pro has no stick clicks, so
// these two actions must not live only on L3 / R3.
func machinesShoulder(s padShoulder, config *Config) bool {
	if !machinesSceneActive(config) {
		return false
	}
	if !machinesPanelOpen {
		switch s {
		case padL2:
			machinesTogglePin()
			playHaptic(hapticTogglePulse)
		case padR2:
			machinesToggleGravity()
			playHaptic(hapticTogglePulse)
		}
	}
	return true
}
