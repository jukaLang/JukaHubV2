package main

// machines_improve.go — quality-of-life features for the Machines sandbox:
// motion trails, undo, shake, scene save/load and contextual pad hints. The
// physics solver and drawing live in machines.go; panel layout lives in
// machines_config.go.

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"

	"github.com/veandco/go-sdl2/sdl"
)

// machinesTrailLen bounds the per-body motion trace. Keeping it small makes
// copying a body (undo snapshots) and drawing the trail cheap on a handheld.
const machinesTrailLen = 10

// machinesTrail is a bounded, oldest-first trace of a body's recent centres.
type machinesTrail struct {
	pts [machinesTrailLen][2]float64
	n   int
}

func (tr *machinesTrail) push(x, y float64) {
	if tr.n >= machinesTrailLen {
		copy(tr.pts[:], tr.pts[1:])
		tr.n = machinesTrailLen - 1
	}
	tr.pts[tr.n] = [2]float64{x, y}
	tr.n++
}

func (tr *machinesTrail) popOldest() {
	if tr.n <= 0 {
		return
	}
	tr.n--
	copy(tr.pts[:], tr.pts[1:tr.n+1])
}

func (tr *machinesTrail) clear() {
	tr.n = 0
}

// machinesRecordTrails keeps a short trace for moving bodies and clears it
// when trails are off or a body comes to rest.
func machinesRecordTrails() {
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if !machinesShowTrails {
			b.trail.clear()
			continue
		}
		if b.movable() && math.Hypot(b.vx, b.vy) > 0.4 {
			cx, cy := b.center()
			b.trail.push(cx, cy)
		} else if b.trail.n > 0 {
			b.trail.popOldest()
		}
	}
}

func machinesBlendColor(a, b sdl.Color, t float64) sdl.Color {
	if t < 0 {
		t = 0
	}
	if t > 1 {
		t = 1
	}
	return sdl.Color{
		R: uint8(float64(a.R)*(1-t) + float64(b.R)*t),
		G: uint8(float64(a.G)*(1-t) + float64(b.G)*t),
		B: uint8(float64(a.B)*(1-t) + float64(b.B)*t),
		A: 255,
	}
}

// machinesDrawTrails paints each body's trace as fading segments behind it.
func machinesDrawTrails(renderer *sdl.Renderer) {
	if !machinesShowTrails {
		return
	}
	for i := range machinesBodies {
		b := &machinesBodies[i]
		tr := &b.trail
		for j := 1; j < tr.n; j++ {
			fade := 0.35 + 0.55*float64(j)/float64(machinesTrailLen)
			c := machinesBlendColor(b.color, ColorBackground, fade)
			renderer.SetDrawColor(c.R, c.G, c.B, c.A)
			renderer.DrawLine(int32(tr.pts[j-1][0]), int32(tr.pts[j-1][1]),
				int32(tr.pts[j][0]), int32(tr.pts[j][1]))
		}
	}
}

// --- Undo ---

// machinesSnapshot is one undo step: the bodies and the selection at that
// point. Physics settings are not undone, so a player can tune gravity and
// then undo a bad spawn without losing the tuning.
type machinesSnapshot struct {
	bodies   []machinesBody
	joints   []machinesJoint
	selected int
}

const machinesMaxUndo = 16

var (
	machinesUndoStack []machinesSnapshot
	machinesRedoStack []machinesSnapshot
)

func machinesPushUndo() {
	snap := machinesSnapshot{
		bodies:   make([]machinesBody, len(machinesBodies)),
		joints:   append([]machinesJoint(nil), machinesJoints...),
		selected: machinesSelected,
	}
	copy(snap.bodies, machinesBodies)
	machinesUndoStack = append(machinesUndoStack, snap)
	if len(machinesUndoStack) > machinesMaxUndo {
		machinesUndoStack = machinesUndoStack[len(machinesUndoStack)-machinesMaxUndo:]
	}
	// A new edit invalidates any branch of redo history.
	machinesRedoStack = nil
}

func machinesPushSnapshot(stack *[]machinesSnapshot, snap machinesSnapshot) {
	*stack = append(*stack, snap)
	if len(*stack) > machinesMaxUndo {
		*stack = (*stack)[len(*stack)-machinesMaxUndo:]
	}
}

func machinesCurrentSnapshot() machinesSnapshot {
	snap := machinesSnapshot{
		bodies:   make([]machinesBody, len(machinesBodies)),
		joints:   append([]machinesJoint(nil), machinesJoints...),
		selected: machinesSelected,
	}
	copy(snap.bodies, machinesBodies)
	return snap
}

func machinesRestoreSnapshot(last machinesSnapshot) {
	machinesBodies = make([]machinesBody, len(last.bodies))
	copy(machinesBodies, last.bodies)
	machinesJoints = append([]machinesJoint(nil), last.joints...)
	if last.selected >= len(machinesBodies) {
		last.selected = len(machinesBodies) - 1
	}
	if last.selected < 0 {
		last.selected = 0
	}
	machinesSelected = last.selected
	machinesDragIndex = -1
	machinesLastTick = 0
	machinesAccumMS = 0
	machinesEffectsTick = 0
}

// machinesUndo restores the most recent snapshot. It reports whether there was
// anything to restore.
func machinesUndo() bool {
	if len(machinesUndoStack) == 0 {
		return false
	}
	last := machinesUndoStack[len(machinesUndoStack)-1]
	machinesUndoStack = machinesUndoStack[:len(machinesUndoStack)-1]
	machinesPushSnapshot(&machinesRedoStack, machinesCurrentSnapshot())
	machinesRestoreSnapshot(last)
	return true
}

// machinesRedo re-applies a change undone by machinesUndo.
func machinesRedo() bool {
	if len(machinesRedoStack) == 0 {
		return false
	}
	last := machinesRedoStack[len(machinesRedoStack)-1]
	machinesRedoStack = machinesRedoStack[:len(machinesRedoStack)-1]
	machinesPushSnapshot(&machinesUndoStack, machinesCurrentSnapshot())
	machinesRestoreSnapshot(last)
	return true
}

// machinesShake wakes a resting or paused board with a kick to every free body.
func machinesShake() {
	machinesPaused = false
	for i := range machinesBodies {
		b := &machinesBodies[i]
		if !b.movable() {
			continue
		}
		angle := float64(i)*2.399963 + 0.7
		b.vx += 9 * math.Cos(angle)
		b.vy += 9*math.Sin(angle) - 4
	}
	machinesMoving = true
	machinesLastTick = 0
	machinesAccumMS = 0
}

// machinesDuplicateSelected clones the selected body a little up and to the
// right, unpinned and at rest, so a player can repeat a shape quickly.
func machinesDuplicateSelected() {
	if machinesSelected < 0 || machinesSelected >= len(machinesBodies) {
		return
	}
	if len(machinesBodies) >= machinesMaxBodies {
		ShowToast("Scene is full ("+strconv.Itoa(machinesMaxBodies)+" bodies)", ToastKindInfo)
		return
	}
	b := machinesBodies[machinesSelected]
	b.trail.clear()
	b.held, b.pinned = false, false
	b.vx, b.vy = 0, 0
	cx, cy := b.center()
	b.setCenter(cx+30, cy-30)
	machinesFitInBounds(&b, machinesGround())
	machinesPushUndo()
	machinesBodies = append(machinesBodies, b)
	machinesSelected = len(machinesBodies) - 1
	machinesMoving = true
}

// --- Saved scene format ---

const (
	machinesSceneVersion = 1
	machinesSaveKey      = "machinesScene"
)

type machinesWireBody struct {
	Shape    string  `json:"shape"`
	X        float64 `json:"x"`
	Y        float64 `json:"y"`
	W        float64 `json:"w"`
	H        float64 `json:"h"`
	R        float64 `json:"r"`
	Angle    float64 `json:"angle"`
	Pinned   bool    `json:"pinned"`
	Color    string  `json:"color"`
	Material int     `json:"material,omitempty"`
}

type machinesWireJoint struct {
	A    int     `json:"a"`
	B    int     `json:"b"`
	Rest float64 `json:"rest"`
	Rope bool    `json:"rope"`
}

type machinesWireScene struct {
	Version       int                 `json:"version"`
	Bodies        []machinesWireBody  `json:"bodies"`
	Joints        []machinesWireJoint `json:"joints,omitempty"`
	Preset        string              `json:"preset,omitempty"`
	HasSettings   bool                `json:"hasSettings,omitempty"`
	Gravity       float64             `json:"gravity"`
	GravityDir    int                 `json:"gravityDir"`
	Bounce        float64             `json:"bounce"`
	Friction      float64             `json:"friction"`
	Drag          float64             `json:"drag"`
	Wind          float64             `json:"wind"`
	TimeScale     float64             `json:"timeScale"`
	SpawnMode     int                 `json:"spawnMode"`
	SpawnSize     int                 `json:"spawnSize"`
	LinkMode      int                 `json:"linkMode"`
	ShowGrid      bool                `json:"showGrid"`
	ShowVectors   bool                `json:"showVectors"`
	ShowTrails    bool                `json:"showTrails"`
	ShowSparks    *bool               `json:"showSparks,omitempty"`
	FieldMode     int                 `json:"fieldMode,omitempty"`
	SpawnMaterial int                 `json:"spawnMaterial,omitempty"`
}

func machinesColorHex(c sdl.Color) string {
	return fmt.Sprintf("#%02X%02X%02X", c.R, c.G, c.B)
}

// machinesEncodeScene snapshots the board and its physics/view settings.
func machinesEncodeScene() []byte {
	sparks := machinesShowSparks
	wire := machinesWireScene{
		Version:       machinesSceneVersion,
		Preset:        machinesPresetLabel(),
		HasSettings:   true,
		Bodies:        make([]machinesWireBody, 0, len(machinesBodies)),
		Gravity:       machinesGravity,
		GravityDir:    machinesGravityDir,
		Bounce:        machinesRest,
		Friction:      machinesFriction,
		Drag:          machinesDrag,
		Wind:          machinesWind,
		TimeScale:     machinesTimeScale,
		SpawnMode:     machinesSpawnMode,
		SpawnSize:     machinesSpawnSize,
		LinkMode:      machinesLinkMode,
		ShowGrid:      machinesShowGrid,
		ShowVectors:   machinesShowVectors,
		ShowTrails:    machinesShowTrails,
		ShowSparks:    &sparks,
		FieldMode:     machinesFieldMode,
		SpawnMaterial: machinesSpawnMaterial,
	}
	for _, b := range machinesBodies {
		wb := machinesWireBody{
			X:        b.x,
			Y:        b.y,
			W:        b.w,
			H:        b.h,
			R:        b.r,
			Angle:    b.angle,
			Pinned:   b.pinned,
			Color:    machinesColorHex(b.color),
			Material: b.material,
		}
		if b.box {
			wb.Shape = "box"
		} else {
			wb.Shape = "circle"
		}
		wire.Bodies = append(wire.Bodies, wb)
	}
	for _, j := range machinesJoints {
		if j.a >= 0 && j.b >= 0 && j.a < len(wire.Bodies) && j.b < len(wire.Bodies) && j.a != j.b {
			wire.Joints = append(wire.Joints, machinesWireJoint{
				A: j.a, B: j.b, Rest: j.rest, Rope: j.rope,
			})
		}
	}
	data, err := json.Marshal(wire)
	if err != nil {
		return nil
	}
	return data
}

// machinesDecodeScene parses and clamps a saved scene. Unsupported versions and
// malformed data are rejected; out-of-range numbers are clamped like AI scenes.
func machinesDecodeScene(data []byte) (machinesWireScene, bool) {
	var wire machinesWireScene
	if err := json.Unmarshal(data, &wire); err != nil {
		return machinesWireScene{}, false
	}
	if wire.Version != machinesSceneVersion {
		return machinesWireScene{}, false
	}
	finite := func(v float64) float64 {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0
		}
		return v
	}
	clamp := func(v, lo, hi float64) float64 {
		return math.Max(lo, math.Min(hi, v))
	}
	for i := range wire.Bodies {
		b := &wire.Bodies[i]
		switch strings.ToLower(strings.TrimSpace(b.Shape)) {
		case "circle", "ball", "sphere":
			b.Shape = "circle"
		default:
			b.Shape = "box"
		}
		b.W = clamp(finite(b.W), 10, 400)
		b.H = clamp(finite(b.H), 10, 400)
		b.R = clamp(finite(b.R), 4, 150)
		b.Angle = math.Mod(finite(b.Angle), 2*math.Pi)
		b.X = clamp(finite(b.X), 0, float64(screenWidth))
		b.Y = clamp(finite(b.Y), 0, float64(screenHeight))
		b.Material = machinesClampMaterial(b.Material)
	}
	if len(wire.Bodies) > machinesMaxBodies {
		wire.Bodies = wire.Bodies[:machinesMaxBodies]
	}
	joints := make([]machinesWireJoint, 0, len(wire.Joints))
	for _, j := range wire.Joints {
		if len(joints) >= machinesMaxJoints || j.A < 0 || j.B < 0 ||
			j.A >= len(wire.Bodies) || j.B >= len(wire.Bodies) || j.A == j.B {
			continue
		}
		j.Rest = clamp(finite(j.Rest), 10, 1000)
		joints = append(joints, j)
	}
	wire.Joints = joints
	wire.Gravity = clamp(finite(wire.Gravity), 0, 1.2)
	wire.GravityDir = ((wire.GravityDir % 4) + 4) % 4
	wire.Bounce = clamp(finite(wire.Bounce), 0, 1)
	wire.Friction = clamp(finite(wire.Friction), 0, 1)
	wire.Drag = clamp(finite(wire.Drag), 0, 0.25)
	wire.Wind = clamp(finite(wire.Wind), -0.6, 0.6)
	wire.TimeScale = clamp(finite(wire.TimeScale), 0.25, 2)
	wire.SpawnMode = ((wire.SpawnMode % 3) + 3) % 3
	wire.SpawnSize = clampInt(wire.SpawnSize, 0, 2)
	wire.LinkMode = clampInt(wire.LinkMode, 0, 1)
	wire.FieldMode = machinesClampFieldMode(wire.FieldMode)
	wire.SpawnMaterial = machinesClampMaterial(wire.SpawnMaterial)
	return wire, true
}

// machinesApplySavedScene restores a decoded scene and its settings.
func machinesApplySavedScene(wire machinesWireScene, pushUndo bool) {
	if pushUndo {
		machinesPushUndo()
	}
	// Shapes, sizes and colours go through the same bounded parser as AI scenes.
	raw, err := json.Marshal(map[string]any{"bodies": wire.Bodies})
	if err == nil {
		if bodies, ok := machinesParseScene(string(raw)); ok {
			machinesBodies = bodies
		} else {
			machinesBodies = nil
		}
	} else {
		machinesBodies = nil
	}
	machinesJoints = make([]machinesJoint, 0, len(wire.Joints))
	for _, j := range wire.Joints {
		machinesJoints = append(machinesJoints, machinesJoint{
			a: j.A, b: j.B, rest: j.Rest, rope: j.Rope,
		})
	}
	machinesSelected = 0
	if len(machinesBodies) > 0 {
		machinesSelected = len(machinesBodies) - 1
	}
	machinesDragIndex = -1
	presetFound := false
	for i, p := range machinesPresets {
		if p.Name == wire.Preset {
			machinesApplyPreset(i)
			presetFound = true
			break
		}
	}
	if !presetFound {
		machinesConfigDefaults()
		machinesMarkCustom()
	}
	if wire.HasSettings {
		machinesGravity = wire.Gravity
		machinesGravityDir = wire.GravityDir
		machinesRest = wire.Bounce
		machinesFriction = wire.Friction
		machinesDrag = wire.Drag
		machinesWind = wire.Wind
		machinesTimeScale = wire.TimeScale
		machinesSpawnMode = wire.SpawnMode
		machinesSpawnSize = wire.SpawnSize
		machinesLinkMode = wire.LinkMode
		machinesShowGrid = wire.ShowGrid
		machinesShowVectors = wire.ShowVectors
		machinesShowTrails = wire.ShowTrails
		if wire.ShowSparks != nil {
			machinesShowSparks = *wire.ShowSparks
		}
		machinesFieldMode = machinesClampFieldMode(wire.FieldMode)
		machinesSpawnMaterial = machinesClampMaterial(wire.SpawnMaterial)
		if machinesGravity > 0 {
			machinesGravityLast = machinesGravity
		}
	}
	machinesFitAllInBounds(machinesGround())
	machinesLastTick = 0
	machinesAccumMS = 0
	machinesMoving = len(machinesBodies) > 0
}

// machinesSaveScene persists the board in the config's Custom map.
func machinesSaveScene(config *Config) bool {
	data := machinesEncodeScene()
	if len(data) == 0 || config == nil {
		return false
	}
	if config.Variables.Custom == nil {
		config.Variables.Custom = map[string]interface{}{}
	}
	config.Variables.Custom[machinesSaveKey] = string(data)
	saveConfigAsync(config)
	return true
}

// machinesLoadScene restores the board previously saved by machinesSaveScene.
func machinesLoadScene(config *Config) bool {
	if config == nil || config.Variables.Custom == nil {
		return false
	}
	raw, ok := customString(config.Variables.Custom, machinesSaveKey)
	if !ok || strings.TrimSpace(raw) == "" {
		return false
	}
	wire, ok := machinesDecodeScene([]byte(raw))
	if !ok {
		return false
	}
	machinesApplySavedScene(wire, true)
	return true
}

// machinesFooterHints is the controller row for the sandbox; ok is false for
// any other scene (extras.go dispatches scene-specific hints here).
func machinesFooterHints(name string) ([]FooterHint, bool) {
	if name != machinesSceneName {
		return nil, false
	}
	// The original Smart Pro's sticks do not click, so Pin and Gravity sit on
	// L2 / R2 everywhere; on a Brick, F1 / F2 stand in for L3 / R3.
	pin, gravity := "L2", "R2"
	if brickHasFunctionKeys() {
		pin, gravity = padStickClickName("L3"), padStickClickName("R3")
	}
	return []FooterHint{
		{Button: "D-Pad", Label: "Move"},
		{Button: "A", Label: "Spawn"},
		{Button: "X", Label: "Delete"},
		{Button: "Y", Label: "Pause"},
		{Button: "L1/R1", Label: "Rotate"},
		{Button: pin, Label: "Pin"},
		{Button: gravity, Label: "Gravity"},
		{Button: "Guide", Label: "Actions"},
		{Button: "Select", Label: "Settings"},
		{Button: "B", Label: "Back"},
	}, true
}
