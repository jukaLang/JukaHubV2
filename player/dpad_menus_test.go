package main

import (
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func padDown(button uint8) *sdl.ControllerButtonEvent {
	return &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: button}
}

// The converter's pad ring walks categories, both units, the value field, the
// Convert button and the Swap button, and A acts on each one.
func TestUnitConverterDpadReachesEveryControl(t *testing.T) {
	oldCategory, oldFrom, oldTo, oldInput, oldResult, oldFocus :=
		unitCategory, unitFrom, unitTo, unitInputValue, unitResult, unitPadFocus
	defer func() {
		unitCategory, unitFrom, unitTo, unitInputValue, unitResult, unitPadFocus =
			oldCategory, oldFrom, oldTo, oldInput, oldResult, oldFocus
	}()
	unitPickCategory("length")
	unitPadFocus = unitFocusCategory

	if !ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)) || unitCategory != "weight" {
		t.Fatalf("Right on categories gave %q", unitCategory)
	}
	if !ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT)) || unitCategory != "length" {
		t.Fatalf("Left on categories gave %q", unitCategory)
	}
	if !ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN)) || unitPadFocus != unitFocusFrom {
		t.Fatalf("Down from categories gave focus %v", unitPadFocus)
	}
	// Right on From cycles its unit; a fresh category starts at the first unit.
	ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT))
	if unitFrom != "mm" {
		t.Fatalf("first From unit = %q", unitFrom)
	}
	ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT))
	if unitFrom != "cm" {
		t.Fatalf("second From unit = %q", unitFrom)
	}
	for _, want := range []unitFocusArea{unitFocusTo, unitFocusValue, unitFocusConvert, unitFocusSwap} {
		if !ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN)) || unitPadFocus != want {
			t.Fatalf("Down gave focus %v, want %v", unitPadFocus, want)
		}
	}
	unitFrom, unitTo = "km", "m"
	if !ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_A)) || unitFrom != "m" || unitTo != "km" {
		t.Fatalf("A on Swap gave %q -> %q", unitFrom, unitTo)
	}
	unitPadFocus = unitFocusConvert
	unitFrom, unitTo = "km", "m"
	unitInputValue = "1"
	ctrlUnitConverter(padDown(sdl.CONTROLLER_BUTTON_A))
	if unitResult != "1000" {
		t.Fatalf("A on Convert gave %q", unitResult)
	}
}

func TestDevCheckPreviewDpadChoosesBothButtons(t *testing.T) {
	old := devCheckScreen
	defer func() { devCheckScreen = old }()
	devCheckScreen = devCheckScreenState{preview: true, previewSaved: true}
	cfg := &Config{}
	if !devCheckSceneAction(cfg, tbxActRight) || devCheckScreen.previewFocus != 1 {
		t.Fatalf("Right gave preview focus %d", devCheckScreen.previewFocus)
	}
	if hints := devCheckSceneHints(); !strings.Contains(hints[2].Label, "Save again") {
		t.Fatalf("hints with Save focused = %+v", hints)
	}
	if !devCheckSceneAction(cfg, tbxActLeft) || devCheckScreen.previewFocus != 0 {
		t.Fatalf("Left gave preview focus %d", devCheckScreen.previewFocus)
	}
	if hints := devCheckSceneHints(); !strings.Contains(hints[2].Label, "Send report") {
		t.Fatalf("hints with Send focused = %+v", hints)
	}
}

func TestCtrldiagFooterDpadReachesBothChips(t *testing.T) {
	oldDiag, oldFocus := ctrldiag, ctrldiagFooterFocus
	oldMap := ctrldiagMap
	defer func() {
		ctrldiag, ctrldiagFooterFocus, ctrldiagMap = oldDiag, oldFocus, oldMap
	}()
	ctrldiag = ctrldiagPanelState{open: true}
	ctrldiagFooterFocus = ctrldiagFootNone

	// SELECT opens the footer menu and still records its own press.
	if ctrldiagFooterButton(padDown(sdl.CONTROLLER_BUTTON_BACK)) {
		t.Fatal("SELECT was eaten before it could be recorded")
	}
	if ctrldiagFooterFocus != ctrldiagFootMap {
		t.Fatalf("SELECT left focus %d", ctrldiagFooterFocus)
	}
	// D-pad presses move the ring and still reach the press recorder.
	if ctrldiagFooterButton(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)) {
		t.Fatal("D-pad Right was eaten before it could be recorded")
	}
	if ctrldiagFooterFocus != ctrldiagFootReset {
		t.Fatalf("Right left focus %d", ctrldiagFooterFocus)
	}
	if !ctrldiagFooterButton(padDown(sdl.CONTROLLER_BUTTON_A)) {
		t.Fatal("A on Reset was not consumed")
	}
	if ctrldiagFooterFocus != ctrldiagFootNone {
		t.Fatalf("Reset left focus %d", ctrldiagFooterFocus)
	}
	// A release always passes through so held-button timing stays true.
	if ctrldiagFooterButton(&sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONUP, Button: sdl.CONTROLLER_BUTTON_A}) {
		t.Fatal("button release was consumed")
	}

	ctrldiagFooterFocus = ctrldiagFootMap
	ctrldiagMap = ctrldiagMapState{active: true, note: "Mapping"}
	if !ctrldiagFooterButton(padDown(sdl.CONTROLLER_BUTTON_A)) {
		t.Fatal("A on Map it was not consumed")
	}
	if ctrldiagMap.active || ctrldiagMap.note != "Mapping cancelled" {
		t.Fatalf("Map action = active %v note %q", ctrldiagMap.active, ctrldiagMap.note)
	}
}

func TestCmdDeckFormAndConfirmDpadFocus(t *testing.T) {
	old := cmdDeck
	defer func() { cmdDeck = old }()
	cmdDeck.open = true
	cmdDeck.mode = cmdModeForm
	cmdDeck.values = []string{"one", "two"}
	cmdDeck.slot = 0
	cmdDeck.formRunFocus = false
	cfg := &Config{}
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if cmdDeck.slot != 1 || cmdDeck.formRunFocus {
		t.Fatalf("Down to last slot = slot %d run %v", cmdDeck.slot, cmdDeck.formRunFocus)
	}
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if !cmdDeck.formRunFocus {
		t.Fatal("Down from the last slot did not focus Run")
	}
	if hints := cmdDeckFooterHints(); len(hints) == 0 || hints[0].Label != "Run" {
		t.Fatalf("form hints with Run focused = %+v", hints)
	}
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), cfg)
	if cmdDeck.slot != 1 {
		t.Fatal("Right on Run changed the slot")
	}
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP), cfg)
	if cmdDeck.formRunFocus {
		t.Fatal("Up from Run did not return to the slots")
	}

	cmdDeck.mode = cmdModeConfirm
	cmdDeck.confirmFocus = 0
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), cfg)
	if cmdDeck.confirmFocus != 1 {
		t.Fatalf("Left on confirm gave focus %d", cmdDeck.confirmFocus)
	}
	if hints := cmdDeckFooterHints(); len(hints) < 2 || hints[1].Label != "Cancel" {
		t.Fatalf("confirm hints = %+v", hints)
	}
	cmdDeckPad(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), cfg)
	if cmdDeck.confirmFocus != 0 {
		t.Fatalf("Right on confirm gave focus %d", cmdDeck.confirmFocus)
	}
}

func TestSchedSheetDpadFocusesBothButtons(t *testing.T) {
	old := schedUI
	defer func() { schedUI = old }()
	schedUI = schedUIState{sheet: true, sheetItem: schedItem{Toggle: schedToggleXDG}}
	schedUI.sheetFocus = 0
	if !schedHandlePad(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{}) || schedUI.sheetFocus != 1 {
		t.Fatalf("Left in sheet gave focus %d", schedUI.sheetFocus)
	}
	if !schedHandlePad(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), &Config{}) || schedUI.sheetFocus != 2 {
		t.Fatalf("Right in sheet gave focus %d", schedUI.sheetFocus)
	}
}

type dpadPromptTransport struct {
	prompt *ctlPrompt
	did    string
}

func (t *dpadPromptTransport) ID() string                { return "test" }
func (t *dpadPromptTransport) Title() string             { return "Test" }
func (t *dpadPromptTransport) Subtitle() string          { return "" }
func (t *dpadPromptTransport) Available() (bool, string) { return true, "" }
func (t *dpadPromptTransport) Start() error              { return nil }
func (t *dpadPromptTransport) Stop()                     {}
func (t *dpadPromptTransport) Send(ctlPadState)          {}
func (t *dpadPromptTransport) Status() ctlLinkStatus     { return ctlLinkStatus{} }
func (t *dpadPromptTransport) Rows() []ctlRow            { return nil }
func (t *dpadPromptTransport) Prompt() *ctlPrompt        { return t.prompt }
func (t *dpadPromptTransport) Do(action string)          { t.did = action }

func TestCtlModePromptDpadChoosesBothAnswers(t *testing.T) {
	oldMode := ctlMode
	oldChoice, oldKey := ctlUI.promptChoice, ctlUI.promptKey
	defer func() {
		ctlMode = oldMode
		ctlUI.promptChoice, ctlUI.promptKey = oldChoice, oldKey
	}()
	p := &ctlPrompt{Title: "Pair?", Yes: "Pair", No: "Cancel", YesAction: "yes", NoAction: "no"}
	tr := &dpadPromptTransport{prompt: p}
	ctlMode.running = tr
	ctlMode.forwarding = false
	ctlUI.promptKey, ctlUI.promptChoice = "", 0

	if !ctlUIDispatch(&Config{}, tbxActLeft) || ctlUI.promptChoice != 1 {
		t.Fatalf("Left gave prompt choice %d", ctlUI.promptChoice)
	}
	if !ctlUIDispatch(&Config{}, tbxActConfirm) || tr.did != "no" {
		t.Fatalf("A with No focused gave action %q", tr.did)
	}
	tr.prompt = p
	tr.did = ""
	if !ctlUIDispatch(&Config{}, tbxActRight) || ctlUI.promptChoice != 0 {
		t.Fatalf("Right gave prompt choice %d", ctlUI.promptChoice)
	}
	if !ctlUIDispatch(&Config{}, tbxActConfirm) || tr.did != "yes" {
		t.Fatalf("A with Yes focused gave action %q", tr.did)
	}

	// A mouse click on Yes must choose Yes even while the pad ring sits on No.
	oldScene := currentSceneIndex
	defer func() { currentSceneIndex = oldScene }()
	currentSceneIndex = 0
	cfg := &Config{Scenes: []SceneConfig{{Name: ctlModeSceneName}}}
	tr.prompt, tr.did = p, ""
	ctlUIPromptAction(p, tbxActLeft) // ring on No
	ctlUI.promptYes = sdl.Rect{X: 0, Y: 0, W: 100, H: 100}
	ctlUI.promptNo = sdl.Rect{X: 200, Y: 0, W: 100, H: 100}
	if !ctlModeSceneClick(50, 50, cfg) || tr.did != "yes" {
		t.Fatalf("click on Yes with No focused gave action %q", tr.did)
	}
}

func TestUpchSheetButtonsDpadFocus(t *testing.T) {
	oldUI, oldModal := upchUI, patchModal
	defer func() { upchUI, patchModal = oldUI, oldModal }()
	upchUI.sheet = upchSheetHistory
	upchUI.sheetBtn = upchBtnNone
	upchUI.focus = 0
	upchUI.entries = []uhistEntry{{ID: "old", Tag: "v1", Version: "1.0"}}
	upchUI.entriesVer = uhistVersion()
	patchModal = nil
	if !upchSheetController(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)) || upchUI.sheetBtn != upchBtnDelete {
		t.Fatalf("Right in history gave button %d", upchUI.sheetBtn)
	}
	if hints, _ := upchSheetFooterHints(); len(hints) == 0 || hints[0].Label != "Delete" {
		t.Fatalf("history hints with Delete focused = %+v", hints)
	}
	if !upchSheetController(padDown(sdl.CONTROLLER_BUTTON_A)) || patchModal == nil || patchModal.ID != "uhist-delete:old" {
		t.Fatalf("A on Delete gave modal %+v", patchModal)
	}
	if !upchSheetController(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)) || upchUI.sheetBtn != upchBtnNotes {
		t.Fatalf("Right from Delete gave button %d", upchUI.sheetBtn)
	}
	if !upchSheetController(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP)) || upchUI.sheetBtn != upchBtnNone {
		t.Fatalf("Up from buttons gave button %d", upchUI.sheetBtn)
	}

	upchUI.sheet = upchSheetFiles
	upchUI.files = nil
	upchUI.sheetBtn = upchBtnNone
	if !upchSheetController(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT)) || upchUI.sheetBtn != upchBtnLookAgain {
		t.Fatalf("Right in files gave button %d", upchUI.sheetBtn)
	}
	if hints, _ := upchSheetFooterHints(); len(hints) == 0 || hints[0].Label != "Look again" {
		t.Fatalf("files hints with Look again focused = %+v", hints)
	}
}

func TestOnboardingDpadFocusesButtons(t *testing.T) {
	old := onboarding
	defer func() { onboarding = old }()
	stepOf := func(kind string) int {
		for i, s := range onboardingSteps {
			if s.kind == kind {
				return i
			}
		}
		return -1
	}
	onboarding.active = true
	onboarding.step = stepOf("wifi")
	onboarding.btnFocus = onbBtnNone
	onboarding.setupRows, onboarding.setupCursor = nil, 0
	onboardingNext := onboarding.step
	if !handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), &Config{}) || onboarding.btnFocus != onbBtnNext {
		t.Fatalf("Down on a text step gave button %d", onboarding.btnFocus)
	}
	if !handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{}) || onboarding.btnFocus != onbBtnSkip {
		t.Fatalf("Left from Next gave button %d", onboarding.btnFocus)
	}
	if len(onboardingButtonList()) == 3 {
		if !handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{}) || onboarding.btnFocus != onbBtnAction {
			t.Fatalf("Left from Skip gave button %d", onboarding.btnFocus)
		}
	}
	if !handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP), &Config{}) || onboarding.btnFocus != onbBtnNone {
		t.Fatalf("Up from the buttons gave focus %d", onboarding.btnFocus)
	}
	// A on the focused Next button advances the tour.
	onboarding.btnFocus = onbBtnNext
	handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_A), &Config{})
	if onboarding.step != onboardingNext+1 || onboarding.btnFocus != onbBtnNone {
		t.Fatalf("A on Next gave step %d focus %d", onboarding.step, onboarding.btnFocus)
	}

	// On a list step, Down from the last row steps onto the buttons.
	onboarding.step = stepOf("start")
	onboarding.btnFocus = onbBtnNone
	onboarding.setupRows = []setupRow{{}, {}}
	onboarding.setupCursor = 1
	if !handleOnboardingController(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), &Config{}) || onboarding.btnFocus != onbBtnNext {
		t.Fatalf("Down at the last row gave button %d", onboarding.btnFocus)
	}
}

func TestCalendarDpadFocusesButtons(t *testing.T) {
	oldOpen, oldFocus, oldSel := homeCalendarOpen, calendarButtonFocus, calEvSel
	oldY, oldM := calendarViewYear, calendarViewMonth
	defer func() {
		homeCalendarOpen, calendarButtonFocus, calEvSel = oldOpen, oldFocus, oldSel
		calendarViewYear, calendarViewMonth = oldY, oldM
	}()
	homeCalendarOpen = true
	calendarButtonFocus = calBtnNone
	calEvSelect(2026, time.January, 1) // day 1 is always in the first row
	cfg := &Config{}
	if !calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP), cfg) || calendarButtonFocus != calBtnTitle {
		t.Fatalf("Up from the first week gave focus %d", calendarButtonFocus)
	}
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), cfg)
	if calendarButtonFocus != calBtnPrev {
		t.Fatalf("Left from the title gave focus %d", calendarButtonFocus)
	}
	beforeM, beforeY := calendarViewMonth, calendarViewYear
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_A), cfg)
	if calendarViewMonth == beforeM && calendarViewYear == beforeY {
		t.Fatal("A on the previous-month arrow did not change the month")
	}
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if calendarButtonFocus != calBtnNone {
		t.Fatalf("Down from the header gave focus %d", calendarButtonFocus)
	}
	y, m := currentCalendarMonth()
	calEvSelect(y, m, icsDaysIn(y, m)) // last day is in the last row
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if calendarButtonFocus != calBtnSync {
		t.Fatalf("Down from the last week gave focus %d", calendarButtonFocus)
	}
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if calendarButtonFocus != calBtnAlarm {
		t.Fatalf("Down from Sync gave focus %d", calendarButtonFocus)
	}
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP), cfg)
	if calendarButtonFocus != calBtnSync {
		t.Fatalf("Up from Set alarm gave focus %d", calendarButtonFocus)
	}
	calendarPopoverController(padDown(sdl.CONTROLLER_BUTTON_B), cfg)
	if homeCalendarOpen || calendarButtonFocus != calBtnNone {
		t.Fatalf("B left open=%v focus=%d", homeCalendarOpen, calendarButtonFocus)
	}
}

func TestPatchModalDpadChoosesBothButtons(t *testing.T) {
	oldModal, oldHold := patchModal, patchHoldActive
	defer func() { patchModal, patchHoldActive = oldModal, oldHold }()
	patchModal = &patchModalState{ID: "dpad-confirm", Confirm: "Delete", HighRisk: true}
	patchHoldActive = false
	if !handlePatchController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{}) || patchModal == nil || patchModal.ConfirmFocus != patchFocusCancel {
		t.Fatalf("Left on modal gave %+v", patchModal)
	}
	if hints, _ := patchFooterHints(); len(hints) == 0 || hints[1].Button != "A" || hints[1].Label != "Cancel" {
		t.Fatalf("cancel-focused hints = %+v", hints)
	}
	if !handlePatchController(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), &Config{}) || patchModal == nil || patchModal.ConfirmFocus != patchFocusConfirm {
		t.Fatalf("Right on modal gave %+v", patchModal)
	}
	// Moving to Cancel cancels an armed high-risk hold and A closes the modal.
	handlePatchController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{})
	patchModal.ConfirmFocus = patchFocusConfirm
	patchHoldActive = true
	handlePatchController(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), &Config{})
	if patchHoldActive || patchModal == nil || patchModal.ConfirmFocus != patchFocusCancel {
		t.Fatalf("moving to Cancel left hold=%v modal=%+v", patchHoldActive, patchModal)
	}
	if !handlePatchController(padDown(sdl.CONTROLLER_BUTTON_A), &Config{}) || patchModal != nil {
		t.Fatalf("A on Cancel left modal %+v", patchModal)
	}
}

// The Start menu's pairing code is a button: with the rail focused, Down
// past the last group focuses it, Up returns to the rail, Right/Left leave it,
// A enlarges it and the keyboard arrows follow the same path.
func TestStartMenuDpadReachesPairingCode(t *testing.T) {
	oldTB, oldQRRect := tb, startMenuQRRect
	oldZoom, oldCompanion := qrZoom, companion
	oldBorrow, oldGive := qrZoomBorrowBrightness, qrZoomGiveBackBrightness
	defer func() {
		tb, startMenuQRRect = oldTB, oldQRRect
		qrZoom, companion = oldZoom, oldCompanion
		qrZoomBorrowBrightness, qrZoomGiveBackBrightness = oldBorrow, oldGive
	}()
	cfg := &Config{}
	last := startMenuRailLastGroup(cfg)
	tb = startMenuState{startOpen: true, focus: 0, group: last}
	startMenuQRRect = sdl.Rect{X: 20, Y: 400, W: 120, H: 120}

	if !ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg) || !tb.qr || tb.group != last {
		t.Fatalf("Down at the last group gave qr=%v group=%d, want true/%d", tb.qr, tb.group, last)
	}
	ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_DPAD_DOWN), cfg)
	if !tb.qr {
		t.Fatal("Down on the pairing code moved off it")
	}
	ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_DPAD_UP), cfg)
	if tb.qr || tb.focus != 0 || tb.group != last {
		t.Fatalf("Up from the pairing code gave qr=%v focus=%d group=%d", tb.qr, tb.focus, tb.group)
	}

	// Right leaves the code for the entries; Left and L1 from the code go back
	// to the rail instead of being swallowed.
	tb.qr, tb.focus = true, 0
	ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_DPAD_RIGHT), cfg)
	if tb.focus != 1 || tb.qr {
		t.Fatalf("Right from the pairing code gave focus=%d qr=%v", tb.focus, tb.qr)
	}
	tb.qr, tb.focus = true, 0
	ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_DPAD_LEFT), cfg)
	if tb.focus != 0 || tb.qr {
		t.Fatalf("Left from the pairing code gave focus=%d qr=%v", tb.focus, tb.qr)
	}
	tb.qr, tb.focus = true, 0
	startMenuShoulder(padL1, cfg)
	if tb.focus != 1 || tb.qr {
		t.Fatalf("L1 from the pairing code gave focus=%d qr=%v", tb.focus, tb.qr)
	}

	// The keyboard arrows share the path.
	tb = startMenuState{startOpen: true, focus: 0, group: last}
	startMenuMoveDown(cfg)
	if !tb.qr {
		t.Fatal("keyboard Down did not reach the pairing code")
	}
	startMenuMoveUp(cfg)
	if tb.qr || tb.group != last {
		t.Fatalf("keyboard Up from the pairing code gave qr=%v group=%d", tb.qr, tb.group)
	}

	// A on the code closes the menu and opens the full-screen QR card.
	companion.qr = [][]bool{{true, false}, {false, true}}
	qrZoom = qrZoomState{}
	qrZoomBorrowBrightness = func(int) bool { return false }
	qrZoomGiveBackBrightness = func() {}
	tb = startMenuState{startOpen: true, focus: 0, group: last, qr: true}
	ctrlStartMenu(padDown(sdl.CONTROLLER_BUTTON_A), cfg)
	if tb.startOpen || !qrZoom.open || qrZoom.title != "Phone Companion" {
		t.Fatalf("A on the pairing code left open=%v zoom=%+v", tb.startOpen, qrZoom)
	}
}
