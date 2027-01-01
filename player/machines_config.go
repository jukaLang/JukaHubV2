package main

// machines_config.go — the Machines sandbox's advanced settings.
//
// A settings panel (M on a keyboard, Select on a pad) holds the physics and
// view options the sandbox used to hard-code: gravity strength and direction,
// bounce, friction, air drag, wind, time speed, what a fresh body is, the
// grid and velocity arrows. Presets set the whole physics set in one step:
// Earth, Moon, Zero-G, Bouncy, Ice, Underwater and Storm. Any manual change
// makes the preset read "Custom"; Reset puts Earth and the defaults back.
//
// The panel owns the input and freezes the scene while it is open.

import (
	"fmt"
	"math"

	"github.com/veandco/go-sdl2/sdl"
)

// Physics, view and spawn settings. The zero values that match the old
// hard-coded sandbox are set by machinesConfigDefaults.
var (
	machinesDrag        = 0.01
	machinesWind        = 0.0
	machinesTimeScale   = 1.0
	machinesGravityDir  = 0 // 0 down, 1 left, 2 up, 3 right
	machinesGravityLast = 0.5
	machinesSpawnMode   = 0 // 0 alternate, 1 box, 2 ball
	machinesSpawnSize   = 1 // 0 small, 1 normal, 2 large
	machinesShowGrid    = true
	machinesShowVectors = false
	machinesShowTrails  = true
	machinesPreset      = 0
	machinesPanelOpen   = false
	machinesPanelRow    = 0
)

// machinesPreset is one named physics set. Dir is a quarter turn of gravity.
type machinesPresetDef struct {
	Name     string
	Gravity  float64
	Dir      int
	Bounce   float64
	Friction float64
	Drag     float64
	Wind     float64
}

var machinesPresets = []machinesPresetDef{
	{Name: "Earth", Gravity: 0.5, Dir: 0, Bounce: 0.25, Friction: 0.25, Drag: 0.01, Wind: 0},
	{Name: "Moon", Gravity: 0.12, Dir: 0, Bounce: 0.30, Friction: 0.20, Drag: 0.0, Wind: 0},
	{Name: "Zero-G", Gravity: 0.0, Dir: 0, Bounce: 0.45, Friction: 0.10, Drag: 0.0, Wind: 0},
	{Name: "Bouncy", Gravity: 0.5, Dir: 0, Bounce: 0.82, Friction: 0.12, Drag: 0.005, Wind: 0},
	{Name: "Ice", Gravity: 0.5, Dir: 0, Bounce: 0.10, Friction: 0.02, Drag: 0.005, Wind: 0},
	{Name: "Underwater", Gravity: 0.16, Dir: 0, Bounce: 0.08, Friction: 0.60, Drag: 0.14, Wind: 0},
	{Name: "Storm", Gravity: 0.5, Dir: 0, Bounce: 0.35, Friction: 0.20, Drag: 0.02, Wind: 0.35},
}

// Panel rows, top to bottom.
const (
	machinesRowPreset = iota
	machinesRowGravity
	machinesRowGravityDir
	machinesRowBounce
	machinesRowFriction
	machinesRowDrag
	machinesRowWind
	machinesRowTime
	machinesRowSpawn
	machinesRowSize
	machinesRowGrid
	machinesRowVectors
	machinesRowTrails
	machinesRowSparks
	machinesRowMaterial
	machinesRowField
	machinesRowLinkMode
	machinesRowLink
	machinesRowUndo
	machinesRowRedo
	machinesRowBlast
	machinesRowShake
	machinesRowDuplicate
	machinesRowUnlink
	machinesRowScene
	machinesRowHoop
	machinesRowScore
	machinesRowNext
	machinesRowAI
	machinesRowAIPromptNext
	machinesRowAIPromptEdit
	machinesRowClear
	machinesRowSave
	machinesRowLoad
	machinesRowReset
	machinesRowCount
)

// machinesConfigDefaults resets every setting to the original sandbox:
// Earth physics, down gravity, alternating spawns, grid on, arrows off.
func machinesConfigDefaults() {
	machinesGravity = 0.5
	machinesGravityLast = 0.5
	machinesRest = 0.25
	machinesFriction = 0.25
	machinesDrag = 0.01
	machinesWind = 0
	machinesTimeScale = 1
	machinesGravityDir = 0
	machinesSpawnMode = 0
	machinesSpawnSize = 1
	machinesShowGrid = true
	machinesShowVectors = false
	machinesShowTrails = true
	machinesShowSparks = true
	machinesFieldMode = machinesFieldOff
	machinesSpawnMaterial = machinesMatDefault
	machinesLinkMode = machinesLinkSpring
	machinesPreset = 0
	machinesHoopEnabled = true
	machinesHoopFlash = 0
	machinesScore = 0
	machinesCombo = 0
	machinesLastScoreMS = 0
	machinesFunSceneIndex = -1
	machinesConfetti = nil
	machinesFloats = nil
}

// machinesApplyPreset loads preset index's physics. The view and spawn
// choices stay as the player set them.
func machinesApplyPreset(index int) {
	if index < 0 || index >= len(machinesPresets) {
		return
	}
	p := machinesPresets[index]
	machinesGravity = p.Gravity
	if p.Gravity > 0 {
		machinesGravityLast = p.Gravity
	}
	machinesGravityDir = p.Dir
	machinesRest = p.Bounce
	machinesFriction = p.Friction
	machinesDrag = p.Drag
	machinesWind = p.Wind
	machinesTimeScale = 1
	machinesPreset = index
}

// machinesMarkCustom marks the physics as hand-tuned after a manual change.
func machinesMarkCustom() {
	if machinesPreset >= 0 {
		machinesPreset = -1
	}
}

func machinesPresetLabel() string {
	if machinesPreset >= 0 && machinesPreset < len(machinesPresets) {
		return machinesPresets[machinesPreset].Name
	}
	return "Custom"
}

// machinesGravityVector turns the gravity strength and its quarter-turn
// direction into the acceleration applied to each body.
func machinesGravityVector() (gx, gy float64) {
	switch machinesGravityDir & 3 {
	case 1:
		return -machinesGravity, 0
	case 2:
		return 0, -machinesGravity
	case 3:
		return machinesGravity, 0
	default:
		return 0, machinesGravity
	}
}

func machinesGravityDirName(dir int) string {
	switch dir & 3 {
	case 1:
		return "Left"
	case 2:
		return "Up"
	case 3:
		return "Right"
	default:
		return "Down"
	}
}

func machinesSpawnModeName(mode int) string {
	switch mode {
	case 1:
		return "Box"
	case 2:
		return "Ball"
	default:
		return "Alternate"
	}
}

func machinesSpawnSizeName(size int) string {
	switch size {
	case 0:
		return "Small"
	case 2:
		return "Large"
	default:
		return "Normal"
	}
}

func machinesRoundTo(v, step float64) float64 {
	if step <= 0 {
		return v
	}
	return math.Round(v/step) * step
}

func machinesClampFloat(v, lo, hi float64) float64 {
	return math.Max(lo, math.Min(hi, v))
}

// machinesPanelLabel and machinesPanelValue are the two columns of one row.
func machinesPanelLabel(row int) string {
	switch row {
	case machinesRowPreset:
		return "Preset"
	case machinesRowGravity:
		return "Gravity"
	case machinesRowGravityDir:
		return "Gravity direction"
	case machinesRowBounce:
		return "Bounce"
	case machinesRowFriction:
		return "Friction"
	case machinesRowDrag:
		return "Air drag"
	case machinesRowWind:
		return "Wind"
	case machinesRowTime:
		return "Time speed"
	case machinesRowSpawn:
		return "New body"
	case machinesRowSize:
		return "Body size"
	case machinesRowGrid:
		return "Grid"
	case machinesRowVectors:
		return "Velocity arrows"
	case machinesRowTrails:
		return "Motion trails"
	case machinesRowSparks:
		return "Impact sparks"
	case machinesRowMaterial:
		return "Body material"
	case machinesRowField:
		return "Force field"
	case machinesRowLinkMode:
		return "Link type"
	case machinesRowLink:
		return "Connect nearest link"
	case machinesRowUndo:
		return "Undo last change"
	case machinesRowRedo:
		return "Redo last change"
	case machinesRowBlast:
		return "Blast at selected"
	case machinesRowShake:
		return "Shake the board"
	case machinesRowDuplicate:
		return "Duplicate selected"
	case machinesRowUnlink:
		return "Unlink selected"
	case machinesRowScene:
		return "Load fun scene"
	case machinesRowHoop:
		return "Basketball hoop"
	case machinesRowScore:
		return "Reset score"
	case machinesRowNext:
		return "Select next body"
	case machinesRowAI:
		return "Generate AI design"
	case machinesRowAIPromptNext:
		return "Next AI prompt"
	case machinesRowAIPromptEdit:
		return "Custom AI prompt"
	case machinesRowClear:
		return "Clear the board"
	case machinesRowSave:
		return "Save scene"
	case machinesRowLoad:
		return "Load scene"
	case machinesRowReset:
		return "Reset to Earth defaults"
	}
	return ""
}

func machinesPanelValue(row int) string {
	switch row {
	case machinesRowPreset:
		return machinesPresetLabel()
	case machinesRowGravity:
		if machinesGravity == 0 {
			return "Off"
		}
		return fmt.Sprintf("%.2f", machinesGravity)
	case machinesRowGravityDir:
		return machinesGravityDirName(machinesGravityDir)
	case machinesRowBounce:
		return fmt.Sprintf("%.2f", machinesRest)
	case machinesRowFriction:
		return fmt.Sprintf("%.2f", machinesFriction)
	case machinesRowDrag:
		return fmt.Sprintf("%.2f", machinesDrag)
	case machinesRowWind:
		return fmt.Sprintf("%+.2f", machinesWind)
	case machinesRowTime:
		return fmt.Sprintf("%.2f×", machinesTimeScale)
	case machinesRowSpawn:
		return machinesSpawnModeName(machinesSpawnMode)
	case machinesRowSize:
		return machinesSpawnSizeName(machinesSpawnSize)
	case machinesRowGrid, machinesRowVectors, machinesRowTrails, machinesRowSparks:
		on := machinesShowGrid
		switch row {
		case machinesRowVectors:
			on = machinesShowVectors
		case machinesRowTrails:
			on = machinesShowTrails
		case machinesRowSparks:
			on = machinesShowSparks
		}
		if on {
			return "On"
		}
		return "Off"
	case machinesRowMaterial:
		return machinesMaterialName(machinesSpawnMaterial)
	case machinesRowField:
		return machinesFieldName(machinesFieldMode)
	case machinesRowLinkMode:
		return machinesLinkModeName(machinesLinkMode)
	case machinesRowScene:
		return machinesNextFunSceneName()
	case machinesRowHoop:
		return machinesOnOff(machinesHoopEnabled)
	case machinesRowScore:
		return machinesFunScoreText()
	case machinesRowLink, machinesRowUndo, machinesRowRedo, machinesRowBlast,
		machinesRowShake, machinesRowDuplicate, machinesRowUnlink, machinesRowNext,
		machinesRowAI, machinesRowAIPromptNext, machinesRowAIPromptEdit,
		machinesRowClear, machinesRowSave, machinesRowLoad, machinesRowReset:
		return "Enter / A"
	}
	return ""
}

func machinesOpenPanel() {
	machinesPanelOpen = true
	machinesPanelRow = 0
}

func machinesClosePanel() {
	machinesPanelOpen = false
}

func machinesPanelMove(delta int) {
	n := int(machinesRowCount)
	if n <= 0 {
		return
	}
	machinesPanelRow = (machinesPanelRow + delta%n + n) % n
}

// machinesPanelAdjust changes one row by direction dir (-1 left, +1 right).
// It reports whether anything changed.
func machinesPanelAdjust(row, dir int) bool {
	if dir == 0 {
		return false
	}
	switch row {
	case machinesRowPreset:
		n := len(machinesPresets)
		if n == 0 {
			return false
		}
		next := machinesPreset
		if next < 0 {
			if dir > 0 {
				next = 0
			} else {
				next = n - 1
			}
		} else {
			next = (next + dir%n + n) % n
		}
		machinesApplyPreset(next)
		return true
	case machinesRowGravity:
		v := machinesRoundTo(machinesGravity+0.05*float64(dir), 0.05)
		machinesGravity = machinesClampFloat(v, 0, 1.2)
		if machinesGravity > 0 {
			machinesGravityLast = machinesGravity
		}
		machinesMarkCustom()
		return true
	case machinesRowGravityDir:
		machinesGravityDir = ((machinesGravityDir+dir)%4 + 4) % 4
		machinesMarkCustom()
		return true
	case machinesRowBounce:
		machinesRest = machinesClampFloat(machinesRoundTo(machinesRest+0.05*float64(dir), 0.05), 0, 1)
		machinesMarkCustom()
		return true
	case machinesRowFriction:
		machinesFriction = machinesClampFloat(machinesRoundTo(machinesFriction+0.05*float64(dir), 0.05), 0, 1)
		machinesMarkCustom()
		return true
	case machinesRowDrag:
		machinesDrag = machinesClampFloat(machinesRoundTo(machinesDrag+0.01*float64(dir), 0.01), 0, 0.25)
		machinesMarkCustom()
		return true
	case machinesRowWind:
		machinesWind = machinesClampFloat(machinesRoundTo(machinesWind+0.05*float64(dir), 0.05), -0.6, 0.6)
		machinesMarkCustom()
		return true
	case machinesRowTime:
		machinesTimeScale = machinesClampFloat(machinesRoundTo(machinesTimeScale+0.25*float64(dir), 0.25), 0.25, 2)
		machinesMarkCustom()
		return true
	case machinesRowSpawn:
		machinesSpawnMode = ((machinesSpawnMode+dir)%3 + 3) % 3
		return true
	case machinesRowSize:
		machinesSpawnSize = clampInt(machinesSpawnSize+dir, 0, 2)
		return true
	case machinesRowGrid:
		machinesShowGrid = !machinesShowGrid
		return true
	case machinesRowVectors:
		machinesShowVectors = !machinesShowVectors
		return true
	case machinesRowTrails:
		machinesShowTrails = !machinesShowTrails
		if !machinesShowTrails {
			for i := range machinesBodies {
				machinesBodies[i].trail.clear()
			}
		}
		return true
	case machinesRowSparks:
		machinesShowSparks = !machinesShowSparks
		if !machinesShowSparks {
			machinesSparks = nil
		}
		return true
	case machinesRowMaterial:
		n := machinesMatCount
		machinesSpawnMaterial = (machinesSpawnMaterial + dir%n + n) % n
		if machinesSelected >= 0 && machinesSelected < len(machinesBodies) &&
			machinesBodies[machinesSelected].material != machinesSpawnMaterial {
			machinesPushUndo()
			machinesBodies[machinesSelected].material = machinesSpawnMaterial
		}
		playHaptic(hapticTogglePulse)
		return true
	case machinesRowField:
		n := machinesFieldCount
		machinesFieldMode = (machinesFieldMode + dir%n + n) % n
		playHaptic(hapticTogglePulse)
		return true
	case machinesRowLinkMode:
		machinesLinkMode = 1 - machinesLinkMode
		return true
	case machinesRowLink:
		machinesClosePanel()
		machinesLinkSelected(machinesLinkMode == machinesLinkRope)
		return true
	case machinesRowUndo:
		if !machinesUndo() {
			ShowToast("Nothing to undo", ToastKindInfo)
		}
		return true
	case machinesRowRedo:
		if !machinesRedo() {
			ShowToast("Nothing to redo", ToastKindInfo)
		}
		return true
	case machinesRowBlast:
		machinesClosePanel()
		machinesBlastSelected()
		return true
	case machinesRowShake:
		machinesClosePanel()
		machinesShake()
		return true
	case machinesRowDuplicate:
		machinesClosePanel()
		machinesDuplicateSelected()
		return true
	case machinesRowUnlink:
		machinesClosePanel()
		machinesUnlinkSelected()
		return true
	case machinesRowScene:
		machinesClosePanel()
		machinesNextFunScene()
		return true
	case machinesRowHoop:
		machinesToggleHoop()
		return true
	case machinesRowScore:
		machinesFlushHighScore(nil)
		machinesScore = 0
		machinesCombo = 0
		machinesLastScoreMS = 0
		machinesHoopFlash = 0
		machinesFloats = nil
		return true
	case machinesRowNext:
		machinesClosePanel()
		if len(machinesBodies) > 0 {
			machinesSelected = (machinesSelected + 1) % len(machinesBodies)
		}
		return true
	case machinesRowAI:
		machinesClosePanel()
		machinesAIGenerate(machinesAIPrompt)
		return true
	case machinesRowAIPromptNext:
		machinesAIPromptIndex = (machinesAIPromptIndex + 1) % len(machinesAIPrompts)
		machinesAIPrompt = machinesAIPrompts[machinesAIPromptIndex]
		ShowToast("AI prompt: "+machinesAIPrompt, ToastKindInfo)
		return true
	case machinesRowAIPromptEdit:
		machinesClosePanel()
		machinesOpenPromptKeyboard()
		return true
	case machinesRowClear:
		machinesClosePanel()
		machinesClear()
		return true
	case machinesRowSave:
		if machinesSaveScene(appConfig) {
			ShowToast("Machines scene saved", ToastKindInfo)
		} else {
			ShowToast("No config to save the scene to", ToastKindInfo)
		}
		return true
	case machinesRowLoad:
		if machinesLoadScene(appConfig) {
			ShowToast("Machines scene loaded", ToastKindInfo)
		} else {
			ShowToast("No saved Machines scene yet", ToastKindInfo)
		}
		return true
	case machinesRowReset:
		machinesConfigDefaults()
		return true
	}
	return false
}

// machinesPanelKey handles a key press while the settings panel is up:
// Up/Down pick a row, Left/Right change it, Enter/Space activates it, and
// M, Esc or B closes it.
func machinesPanelKey(e *sdl.KeyboardEvent) {
	if e == nil {
		return
	}
	switch e.Keysym.Sym {
	case sdl.K_UP, sdl.K_w:
		machinesPanelMove(-1)
	case sdl.K_DOWN, sdl.K_s:
		machinesPanelMove(1)
	case sdl.K_LEFT, sdl.K_a:
		machinesPanelAdjust(machinesPanelRow, -1)
	case sdl.K_RIGHT, sdl.K_d, sdl.K_RETURN, sdl.K_SPACE:
		machinesPanelAdjust(machinesPanelRow, 1)
	case sdl.K_ESCAPE, sdl.K_BACKSPACE, sdl.K_b, sdl.K_m:
		machinesClosePanel()
	}
}

// machinesPanelPad handles a pad press while the settings panel is up:
// D-pad picks and changes, A activates, X resets, B or Select closes.
func machinesPanelPad(button uint8) {
	switch button {
	case sdl.CONTROLLER_BUTTON_DPAD_UP:
		machinesPanelMove(-1)
	case sdl.CONTROLLER_BUTTON_DPAD_DOWN:
		machinesPanelMove(1)
	case sdl.CONTROLLER_BUTTON_DPAD_LEFT:
		machinesPanelAdjust(machinesPanelRow, -1)
	case sdl.CONTROLLER_BUTTON_DPAD_RIGHT, sdl.CONTROLLER_BUTTON_A:
		machinesPanelAdjust(machinesPanelRow, 1)
	case sdl.CONTROLLER_BUTTON_X:
		machinesPanelAdjust(machinesRowReset, 1)
	case sdl.CONTROLLER_BUTTON_B, sdl.CONTROLLER_BUTTON_BACK, sdl.CONTROLLER_BUTTON_START:
		machinesClosePanel()
	}
}

// machinesDrawPanel paints the settings card over the sandbox.
func machinesDrawPanel(r *sdl.Renderer, config *Config) {
	if r == nil || screenWidth <= 0 || screenHeight <= 0 {
		return
	}
	font, _ := getCachedFont(config, "small")
	if font == nil {
		return
	}
	// Dim the scene so the card reads as a layer above it.
	r.SetDrawColor(0, 0, 0, 150)
	scrim := sdl.Rect{X: 0, Y: 0, W: int32(screenWidth), H: int32(screenHeight)}
	r.FillRect(&scrim)

	rows := int(machinesRowCount)
	titleH := int32(40)
	hintH := int32(font.Height()) + 8
	minRowH := int32(font.Height()) + 4
	avail := int32(screenHeight) - 16 - titleH - hintH - 8
	// Short handheld screens scroll the list around the focused row instead
	// of squeezing every row into an unreadable sliver.
	maxRows := int(avail / minRowH)
	if maxRows < 1 {
		maxRows = 1
	}
	if maxRows > rows {
		maxRows = rows
	}
	rowH := min(int32(32), max(minRowH, avail/int32(maxRows)))
	start := 0
	if rows > maxRows {
		start = machinesPanelRow - maxRows/2
		if start < 0 {
			start = 0
		}
		if start > rows-maxRows {
			start = rows - maxRows
		}
	}
	panelW := min(int32(560), int32(screenWidth)-24)
	panelH := titleH + int32(maxRows)*rowH + hintH + 8
	x := (int32(screenWidth) - panelW) / 2
	y := (int32(screenHeight) - panelH) / 2
	fillRoundedRect(r, x, y, panelW, panelH, 14, WithAlpha(ColorBackground, 242))
	strokeRoundedRect(r, x, y, panelW, panelH, 14, 2, ColorBorderDefault)

	title := "Machines — settings"
	renderText(r, config, font, title, ColorTextPrimary(), x+20, y+14)
	sub := "Preset: " + machinesPresetLabel()
	sw, _ := measureText(font, sub)
	renderText(r, config, font, sub, WithAlpha(glassAccent(), 235), x+panelW-sw-20, y+14)

	listTop := y + titleH
	fontH := int32(font.Height())
	for n := 0; n < maxRows; n++ {
		row := start + n
		ry := listTop + int32(n)*rowH
		rx := x + 10
		rw := panelW - 20
		if row == machinesPanelRow {
			fillRoundedRect(r, rx, ry, rw, rowH-2, 10, WithAlpha(ColorAccent, 46))
			strokeRoundedRect(r, rx, ry, rw, rowH-2, 10, 2, FocusInk(ColorAccent))
		}
		ty := ry + (rowH-2-fontH)/2
		label := machinesPanelLabel(row)
		value := machinesPanelValue(row)
		labelColor := ColorTextPrimary()
		if row == machinesRowReset {
			labelColor = ColorTextSecondary()
		}
		renderText(r, config, font, label, labelColor, rx+10, ty)
		vw, _ := measureText(font, value)
		valueColor := ColorTextPrimary()
		if row == machinesPanelRow {
			valueColor = FocusInk(ColorAccent)
		}
		renderText(r, config, font, value, valueColor, rx+rw-vw-10, ty)
	}

	hint := "W/S row · A/D change · Enter activate · F5 save · F9 load · M/Esc close   |   Pad: D-Pad, A change, X reset, B close"
	if int32(len(hint))*fontH/2 > panelW-20 {
		hint = "Up/Down row · Left/Right change · B close"
	}
	hw, _ := measureText(font, hint)
	renderText(r, config, font, hint, ColorTextTertiary(), x+(panelW-hw)/2, y+panelH-hintH+2)
}
