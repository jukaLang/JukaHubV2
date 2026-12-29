package main

// Tests for the guided check's headless parts: its nine steps, the timeout
// fail, B leaving without an answer, the rule that a skipped step is never a
// pass, the restart-resume record, the saved report, and the redaction of a
// report that carries a filename, a Wi-Fi name and an address.

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func devCheckTestRun() devCheckRun {
	run := devCheckRun{ID: 1, Model: "trimui-smart-pro", Finished: true, Steps: map[string]devCheckResult{}}
	for _, s := range devCheckSteps {
		run.Steps[s.id] = devCheckResult{State: dcPass, Auto: true}
	}
	return run
}

func TestDevCheckHasNineSteps(t *testing.T) {
	if len(devCheckSteps) != 9 {
		t.Fatalf("the guided check has %d steps, want 9", len(devCheckSteps))
	}
	want := []string{dcStepScreen, dcStepSpeaker, dcStepButtons, dcStepSleep, dcStepWiFi, dcStepBluetooth, dcStepGame, dcStepUpdate, dcStepJlx}
	for i, id := range want {
		if devCheckSteps[i].id != id {
			t.Fatalf("step %d is %q, want %q", i+1, devCheckSteps[i].id, id)
		}
	}
}

func TestDevCheckScreenResult(t *testing.T) {
	pass := devCheckScreenResult(1280, 720)
	if pass.State != dcPass || !strings.Contains(strings.Join(pass.Evidence, " "), "1280 x 720") {
		t.Fatalf("a 1280x720 panel = %+v", pass)
	}
	if fail := devCheckScreenResult(0, 0); fail.State != dcFail {
		t.Fatalf("an unreported panel = %+v", fail)
	}
}

// A stick that moved but stopped short says how far it got on each axis, so the
// report explains the failure instead of only naming it.
func TestDevCheckButtonsResultPrintsTheStickTravel(t *testing.T) {
	old := ctrldiag
	defer func() { ctrldiag = old }()
	ctrldiag.buttons = map[uint8]*diagButtonState{}
	for _, b := range devCheckButtonsRequired {
		ctrldiag.buttons[b] = &diagButtonState{Presses: 1}
	}
	ctrldiag.axes = [diagAxisCount]diagAxisState{}
	ctrldiag.axes[0] = diagAxisState{Seen: true, Min: -32000, Max: 32000}
	ctrldiag.axes[1] = diagAxisState{Seen: true, Min: -19660, Max: 19660} // ±0.60: short
	ctrldiag.axes[2] = diagAxisState{Seen: true, Min: -32000, Max: 32000}
	ctrldiag.axes[3] = diagAxisState{Seen: true, Min: -32000, Max: 32000}
	ctrldiag.axes[4] = diagAxisState{Seen: true, Min: 0, Max: 32000}
	ctrldiag.axes[5] = diagAxisState{Seen: true, Min: 0, Max: 32000}

	lines, complete, touched := devCheckButtonsResult(nil, true, true)
	joined := strings.Join(lines, " ")
	if !touched {
		t.Fatal("the presses and sticks did not count as touched")
	}
	if complete {
		t.Fatal("a short stick must not complete the step")
	}
	if !strings.Contains(joined, "Left stick did not reach every edge (x -0.98..+0.98, y -0.60..+0.60; 0.70 each way)") {
		t.Fatalf("the short stick's travel is not in the evidence: %q", joined)
	}
	if !strings.Contains(joined, "right stick reached its edges") {
		t.Fatalf("the good stick is not reported as reached: %q", joined)
	}
}

// The travel is measured from where the calibration says the stick rests: a
// stick that sits at +0.30 and pushes 0.60 to the left has reached 0.90 that
// way, not 0.60.
func TestDevCheckStickTravelUsesTheCalibratedCentre(t *testing.T) {
	old := ctrldiag
	defer func() { ctrldiag = old }()
	ctrldiag.axes[0] = diagAxisState{Seen: true, Min: -19660, Max: 30000}
	cfg := &Config{Variables: Variables{Custom: map[string]interface{}{
		"stickCalLeft": "0.150,0.300,0.200,1.000",
	}}}
	lo, hi, seen := devCheckStickTravel(cfg, 0)
	if !seen {
		t.Fatal("a seen axis reported as unseen")
	}
	if lo > -0.89 || lo < -0.91 {
		t.Fatalf("low travel = %+.3f, want about -0.90", lo)
	}
	if hi < 0.60 || hi > 0.63 {
		t.Fatalf("high travel = %+.3f, want about +0.62", hi)
	}
}

func TestDevCheckTimeoutIsAFail(t *testing.T) {
	run := devCheckRun{ID: 2, Step: devCheckStepIndex(dcStepSpeaker), StepStarted: time.Now().Add(-2 * time.Minute), Steps: map[string]devCheckResult{}}
	run.Steps[dcStepSpeaker] = devCheckResult{}

	if !devCheckTimeoutRun(&run, time.Now(), false) {
		t.Fatal("a step two minutes over its timeout did not time out")
	}
	res := run.Steps[dcStepSpeaker]
	if res.State != dcFail || res.Auto {
		t.Fatalf("timed-out step = %+v, want a non-measured fail", res)
	}
	if !strings.Contains(strings.Join(res.Evidence, " "), "Timed out") {
		t.Fatalf("timed-out evidence = %v", res.Evidence)
	}
	if run.Step == devCheckStepIndex(dcStepSpeaker) {
		t.Fatal("the run stayed on the timed-out step")
	}
	if devCheckRunPassed(&run) {
		t.Fatal("a timed-out run counted as a pass")
	}
}

func TestDevCheckPlayerAnswerRewordsTimeout(t *testing.T) {
	res := devCheckResult{State: dcFail, Evidence: []string{
		"Timed out after 45 s with no answer",
		"Output: Speaker · volume 90%",
		"The output played the whole tone in 1.0 s",
	}}
	got := devCheckPlayerAnswer(res, dcPass)
	if got.State != dcPass || got.Auto {
		t.Fatalf("the player's pass = %+v, want a pass that is not measured", got)
	}
	joined := strings.Join(got.Evidence, "; ")
	if !strings.Contains(joined, "Timed out after 45 s; the tester answered afterwards") {
		t.Fatalf("a pass did not reword the timeout: %q", joined)
	}
	if strings.Contains(joined, "with no answer") {
		t.Fatalf("an answered pass still says there was no answer: %q", joined)
	}
	if !strings.Contains(joined, "played the whole tone") {
		t.Fatalf("a pass lost the measurement: %q", joined)
	}
	if len(res.Evidence) != 3 || res.Evidence[0] != "Timed out after 45 s with no answer" {
		t.Fatalf("the answer changed its input: %v", res.Evidence)
	}
}

func TestDevCheckPlayerAnswerWithoutMeasurementSaysSo(t *testing.T) {
	for _, tc := range []struct {
		state string
		want  string
	}{
		{dcPass, "No measurement: the tester marked it working"},
		{dcFail, "No measurement: the tester marked it broken"},
	} {
		got := devCheckPlayerAnswer(devCheckResult{}, tc.state)
		if got.State != tc.state || len(got.Evidence) != 1 || got.Evidence[0] != tc.want {
			t.Fatalf("%s with no measurement = %+v, want %q", tc.state, got, tc.want)
		}
	}
	if got := devCheckPlayerAnswer(devCheckResult{}, dcSkip); len(got.Evidence) != 0 {
		t.Fatalf("a skip with no measurement grew evidence: %v", got.Evidence)
	}
}

func TestDevCheckResultNamesTheSkipBesideAFail(t *testing.T) {
	run := devCheckTestRun()
	run.Steps[dcStepBluetooth] = devCheckResult{State: dcFail}
	run.Steps[dcStepUpdate] = devCheckResult{State: dcSkip, Auto: true, Locked: true}
	run.Steps[dcStepWiFi] = devCheckResult{State: dcNotHere, Auto: true}
	line := devCheckResultLine(&run)
	for _, want := range []string{"1 check failed", "1 check skipped", "1 check cannot run here"} {
		if !strings.Contains(line, want) {
			t.Fatalf("the run's result = %q, want %q", line, want)
		}
	}
}

func TestDevCheckStoredVerdictWithoutMeasurementSaysSo(t *testing.T) {
	f := devCheckFile{SchemaVersion: devCheckSchema, Runs: []devCheckRun{{
		ID:    1,
		Model: "trimui-smart-pro",
		Steps: map[string]devCheckResult{
			dcStepSleep:     {State: dcPass},
			dcStepBluetooth: {State: dcFail},
			dcStepUpdate:    {State: dcSkip, Auto: true, Locked: true},
		},
	}}}
	devCheckSanitize(&f)
	steps := f.Runs[0].Steps
	if got := steps[dcStepSleep].Evidence; len(got) != 1 || !strings.Contains(got[0], "marked it working") {
		t.Fatalf("a stored Pass with no evidence = %v", got)
	}
	if got := steps[dcStepBluetooth].Evidence; len(got) != 1 || !strings.Contains(got[0], "marked it broken") {
		t.Fatalf("a stored Fail with no evidence = %v", got)
	}
	if got := steps[dcStepUpdate].Evidence; len(got) != 0 {
		t.Fatalf("a stored skip grew evidence: %v", got)
	}
}

func TestDevCheckReportShowsThePlayerAnswer(t *testing.T) {
	run := devCheckTestRun()
	run.Model = "trimui-smart-pro"
	run.Release = "JukaHub-20261211024713"
	run.Date = "2026-12-11"
	run.Steps[dcStepSpeaker] = devCheckPlayerAnswer(devCheckResult{State: dcFail, Evidence: []string{
		"Timed out after 45 s with no answer",
		"Output: Speaker · volume 90%",
		"The output played the whole tone in 1.0 s",
	}}, dcPass)
	run.Steps[dcStepBluetooth] = devCheckPlayerAnswer(devCheckResult{}, dcFail)
	run.Steps[dcStepUpdate] = devCheckResult{State: dcSkip, Auto: true, Locked: true, Evidence: []string{
		"Release: JukaHub-20261211024713",
		"No post-update start check is recorded for this release",
	}}
	text := devCheckReport(run, devCheckFacts{})
	for _, want := range []string{
		"| Sound | Pass | Timed out after 45 s; the tester answered afterwards; Output: Speaker",
		"| Bluetooth | Fail | No measurement: the tester marked it broken |",
		"Fail — 1 check failed, 1 check skipped",
		"the tester's answer when JukaHub measured nothing",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("the report lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Fail | —") {
		t.Fatalf("a failed row has no evidence:\n%s", text)
	}
}

func TestDevCheckPausedTimeoutDoesNotFailSleep(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepSleep)
	run.StepStarted = time.Now().Add(-2 * time.Minute)
	run.Steps[dcStepSleep] = devCheckResult{}
	if devCheckTimeoutRun(&run, time.Now(), true) {
		t.Fatal("a paused sleep step timed out")
	}
	if run.Steps[dcStepSleep].State != "" || run.Step != devCheckStepIndex(dcStepSleep) {
		t.Fatal("a paused sleep step changed state")
	}
}

func TestDevCheckBackLeavesWithoutAnswering(t *testing.T) {
	old := devCheck
	oldScreen := devCheckScreen
	oldVF := vfDirOverride
	vfDirOverride = t.TempDir()
	devCheckWrite.pending.Wait()
	devCheckWrite.written = 0
	t.Cleanup(func() {
		// Before t.TempDir removes the folder a save may still be writing to.
		devCheckWrite.pending.Wait()
		devCheck = old
		devCheckScreen = oldScreen
		vfDirOverride = oldVF
	})
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepSpeaker)
	run.Steps[dcStepSpeaker] = devCheckResult{}
	devCheck = struct {
		loaded    bool
		loading   bool
		file      devCheckFile
		cur       int
		facts     devCheckFacts
		saveGen   uint64
		reporting bool
	}{loaded: true, file: devCheckFile{SchemaVersion: devCheckSchema, Runs: []devCheckRun{run}}, cur: 0}
	devCheckScreen = devCheckScreenState{step: devCheckStepIndex(dcStepSpeaker), open: true}

	if !devCheckLeave(&Config{}) {
		t.Fatal("B did not leave the check")
	}
	cur := devCheckRunNow()
	if cur == nil || !cur.Left || devCheckScreen.step != devCheckStepIndex(dcStepSpeaker) || cur.Steps[dcStepSpeaker].State != "" {
		t.Fatal("B answered the step, changed the step, or did not mark the run left")
	}
	if devCheckScreen.open {
		t.Fatal("B left the page marked open")
	}
}

// devCheckTestInstall puts one run in a store in a temporary folder and
// restores every global the page and the controller test touch.
func devCheckTestInstall(t *testing.T, run devCheckRun) {
	t.Helper()
	old := devCheck
	oldScreen := devCheckScreen
	oldCtrldiag := ctrldiag
	oldVF := vfDirOverride
	oldApp := appConfig
	oldKeyboard, oldTarget, oldPrompt := virtualKeyboardActive, vkTarget, osPrompt
	vfDirOverride = t.TempDir()
	appConfig = &Config{}
	devCheck = struct {
		loaded    bool
		loading   bool
		file      devCheckFile
		cur       int
		facts     devCheckFacts
		saveGen   uint64
		reporting bool
	}{loaded: true, file: devCheckFile{SchemaVersion: devCheckSchema, Runs: []devCheckRun{run}}, cur: 0}
	ctrldiag = ctrldiagPanelState{}
	// Each test starts saveGen at 0, so the written mark has to as well, or
	// its saves are taken for stale ones.
	devCheckWrite.pending.Wait()
	devCheckWrite.written = 0
	t.Cleanup(func() {
		devCheck = old
		devCheckScreen = oldScreen
		ctrldiag = oldCtrldiag
		vfDirOverride = oldVF
		appConfig = oldApp
		virtualKeyboardActive, vkTarget, osPrompt = oldKeyboard, oldTarget, oldPrompt
		// Wait for a save started by the test so it cannot write into the
		// temp folder while t.TempDir's cleanup removes it.
		devCheckWrite.pending.Wait()
	})
}

func devCheckTestButtonsRun(t *testing.T) devCheckRun {
	t.Helper()
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepButtons)
	run.Steps[dcStepButtons] = devCheckResult{}
	devCheckTestInstall(t, run)
	devCheckScreen = devCheckScreenState{step: devCheckStepIndex(dcStepButtons), open: true}
	return run
}

func devCheckWaitForStore(t *testing.T, want ...string) []byte {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for {
		data, err := os.ReadFile(devCheckPath())
		if err == nil {
			all := true
			for _, w := range want {
				if !strings.Contains(string(data), w) {
					all = false
					break
				}
			}
			if all {
				return data
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("the run was not saved with %v; last data: %s", want, data)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestDevCheckControllerTestBExitsAndResumes(t *testing.T) {
	clearToastAfterTest(t)
	devCheckTestButtonsRun(t)
	devCheckActivate(&Config{}, "act:controller")
	if !ctrldiag.open || !devCheckScreen.ctrlOpen {
		t.Fatal("the controller test did not open on the buttons step")
	}
	ev := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_B}
	if !devCheckControllerTestEvent(ev, &Config{}) {
		t.Fatal("B did not take the main loop's controller-test path")
	}
	cur := devCheckRunNow()
	if cur == nil || !cur.Left {
		t.Fatal("B did not save the run as left")
	}
	if cur.Step != devCheckStepIndex(dcStepButtons) || cur.Steps[dcStepButtons].State != "" {
		t.Fatal("B answered the buttons step or moved away from it")
	}
	seenB := false
	for _, b := range cur.ButtonsSeen {
		if b == sdl.CONTROLLER_BUTTON_B {
			seenB = true
		}
	}
	if !seenB {
		t.Fatalf("B was not recorded in the run: %v", cur.ButtonsSeen)
	}
	if !strings.Contains(strings.Join(cur.Steps[dcStepButtons].Evidence, " "), "1 of 12") {
		t.Fatalf("the saved evidence does not show B as seen: %v", cur.Steps[dcStepButtons].Evidence)
	}
	if ctrldiag.open || devCheckScreen.open || devCheckScreen.ctrlOpen {
		t.Fatal("B left the controller test or the page open")
	}
	// The progress must be on the card before the page is gone.
	devCheckWaitForStore(t, `"left": true`, `"buttons_seen"`, "1 of 12")

	// Reload the store the way a restart does. This proves the saved run,
	// not the in-memory copy, still has Left and B after sanitize.
	saved := devCheckRead(devCheckPath())
	if len(saved.Runs) != 1 {
		t.Fatalf("the saved store has %d runs, want 1", len(saved.Runs))
	}
	if !saved.Runs[0].Left || saved.Runs[0].Step != devCheckStepIndex(dcStepButtons) {
		t.Fatalf("the reloaded run lost Left or its step: %+v", saved.Runs[0])
	}
	seenB = false
	for _, b := range saved.Runs[0].ButtonsSeen {
		if b == sdl.CONTROLLER_BUTTON_B {
			seenB = true
		}
	}
	if !seenB {
		t.Fatalf("the reloaded run lost B: %v", saved.Runs[0].ButtonsSeen)
	}
	devCheck.file, devCheck.cur, devCheck.loaded = saved, 0, true

	// A later entry at the buttons step shows B already recorded and still
	// asks for the remaining buttons.
	devCheckScreen = devCheckScreenState{step: devCheckStepIndex(dcStepButtons), open: true}
	devCheckActivate(&Config{}, "act:controller")
	if st := ctrldiag.buttons[sdl.CONTROLLER_BUTTON_B]; st == nil || st.Presses == 0 {
		t.Fatal("the reopened controller test forgot B")
	}
	devCheckButtonsDone(devCheckRunNow())
	if got := devCheckRunNow().Steps[dcStepButtons]; got.State != "" {
		t.Fatalf("B alone made the buttons step %+v; the remaining buttons were not still to test", got)
	}
	if !strings.Contains(strings.Join(devCheckRunNow().Steps[dcStepButtons].Evidence, " "), "1 of 12") {
		t.Fatalf("the reopened evidence lost B: %v", devCheckRunNow().Steps[dcStepButtons].Evidence)
	}
	closeCtrldiag()
}

func TestDevCheckReportPreviewBExitsViaController(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = true
	devCheckTestInstall(t, run)
	devCheckScreen = devCheckScreenState{step: -1, open: true, preview: true, previewSaved: true}
	ev := &sdl.ControllerButtonEvent{Type: sdl.CONTROLLERBUTTONDOWN, Button: sdl.CONTROLLER_BUTTON_B}
	if !(devCheckScene{}).handleController(ev, &Config{}) {
		t.Fatal("the report preview did not consume B")
	}
	if cur := devCheckRunNow(); cur == nil || !cur.Left {
		t.Fatal("B on the report preview did not mark the run left")
	}
	if devCheckScreen.open {
		t.Fatal("B on the report preview left the page open")
	}
}

func TestDevCheckNoteKeyboardBExitsViaPad(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepSpeaker)
	run.Steps[dcStepSpeaker] = devCheckResult{}
	devCheckTestInstall(t, run)
	devCheckScreen = devCheckScreenState{step: devCheckStepIndex(dcStepSpeaker), open: true}
	devCheckEditNote()
	if !virtualKeyboardActive || !osPromptActive() || osPrompt.onCancel == nil {
		t.Fatal("the note keyboard did not open with a cancel action")
	}
	if !vkHandleControllerButton(sdl.CONTROLLER_BUTTON_B, &Config{}) {
		t.Fatal("B was not consumed by the note keyboard")
	}
	if virtualKeyboardActive {
		t.Fatal("B left the note keyboard open")
	}
	if cur := devCheckRunNow(); cur == nil || !cur.Left {
		t.Fatal("B on the note keyboard did not mark the run left")
	}
	if devCheckScreen.open {
		t.Fatal("B on the note keyboard left the page open")
	}
}

func TestDevCheckSkippedIsNotAPass(t *testing.T) {
	run := devCheckTestRun()
	run.Steps[dcStepSpeaker] = devCheckResult{State: dcSkip, Auto: true, Evidence: []string{"Silent"}}
	if devCheckRunPassed(&run) {
		t.Fatal("a skipped step counted as a pass")
	}
	if line := devCheckResultLine(&run); !strings.Contains(line, "Not a pass") {
		t.Fatalf("the run's result = %q, want Not a pass", line)
	}
	text := devCheckReport(run, devCheckFacts{})
	if !strings.Contains(text, "A skipped check is never a pass") || !strings.Contains(text, "Result: Not a pass") {
		t.Fatalf("the report did not call a skip not a pass:\n%s", text)
	}
}

func TestDevCheckResumeRecordsTheRunningStep(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepButtons)
	run.StepStarted = time.Now()
	devCheckResumeMark(&run)
	if run.ResumedFrom != "Buttons and sticks" || run.ResumeCount != 1 {
		t.Fatalf("resume = %q x%d, want Buttons and sticks x1", run.ResumedFrom, run.ResumeCount)
	}
	if !run.StepStarted.IsZero() {
		t.Fatal("the resumed step kept the old timeout clock")
	}
	text := devCheckReport(run, devCheckFacts{})
	if !strings.Contains(text, "Resumed after the app or device stopped") || !strings.Contains(text, "Buttons and sticks") {
		t.Fatalf("the report lost the restart record:\n%s", text)
	}
}

func TestDevCheckLeftRunIsNotResumed(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepSleep)
	run.StepStarted = time.Now()
	run.Left = true
	devCheckResumeMark(&run)
	if run.ResumeCount != 0 || run.ResumedFrom != "" {
		t.Fatalf("a run B left was marked as resumed: %q x%d", run.ResumedFrom, run.ResumeCount)
	}
	run.Left = false
	devCheckResumeMark(&run)
	if run.ResumeCount != 1 || run.ResumedFrom != "Sleep and wake" {
		t.Fatalf("a run stopped mid-test was not marked: %q x%d", run.ResumedFrom, run.ResumeCount)
	}
}

func TestDevCheckLockedSkipCannotBecomeAPass(t *testing.T) {
	old := devCheck
	oldScreen := devCheckScreen
	oldVF := vfDirOverride
	vfDirOverride = t.TempDir()
	devCheckWrite.pending.Wait()
	devCheckWrite.written = 0
	t.Cleanup(func() {
		// Before t.TempDir removes the folder a save may still be writing to.
		devCheckWrite.pending.Wait()
		devCheck = old
		devCheckScreen = oldScreen
		vfDirOverride = oldVF
	})
	run := devCheckTestRun()
	run.Finished = false
	run.Step = devCheckStepIndex(dcStepButtons)
	run.Steps[dcStepButtons] = devCheckResult{State: dcSkip, Auto: true, Locked: true}
	devCheck = struct {
		loaded    bool
		loading   bool
		file      devCheckFile
		cur       int
		facts     devCheckFacts
		saveGen   uint64
		reporting bool
	}{loaded: true, file: devCheckFile{SchemaVersion: devCheckSchema, Runs: []devCheckRun{run}}, cur: 0}
	devCheckScreen = devCheckScreenState{step: devCheckStepIndex(dcStepButtons), preview: true, previewSaved: false}

	devCheckAnswer(devCheckStepIndex(dcStepButtons), dcPass)
	if got := devCheckRunNow().Steps[dcStepButtons]; got.State != dcSkip || !got.Locked {
		t.Fatalf("a locked skip answered pass became %+v", got)
	}
	devCheckSetEvidence(run.ID, dcStepButtons, []string{"late measurement"}, dcPass)
	if got := devCheckRunNow().Steps[dcStepButtons]; got.State != dcSkip || !got.Locked {
		t.Fatalf("a late probe changed a locked skip to %+v", got)
	}
	if devCheckRunPassed(devCheckRunNow()) {
		t.Fatal("a run with a skipped step counted as a pass")
	}
	if upd := devCheckUpdateResult(devCheckFacts{}); upd.State != dcSkip || !upd.Locked {
		t.Fatalf("an unrecorded update check = %+v, want a locked skip", upd)
	}

	// Send is refused until the report on screen has been saved.
	devCheckScreen.previewNote = ""
	devCheckSendReport(&Config{})
	if !strings.Contains(devCheckScreen.previewNote, "still being saved") {
		t.Fatalf("send before save said %q", devCheckScreen.previewNote)
	}
}

func TestOSPromptCancelHook(t *testing.T) {
	oldTarget, oldPrompt := vkTarget, osPrompt
	t.Cleanup(func() { vkTarget, osPrompt = oldTarget, oldPrompt })
	vkTarget = osPromptVKTarget
	called := 0
	osPrompt.onCancel = func() { called++ }
	cancel := osPromptCancel()
	if cancel == nil {
		t.Fatal("the note keyboard had no cancel hook")
	}
	cancel()
	if called != 1 {
		t.Fatalf("cancel hook ran %d times, want 1", called)
	}
	if osPromptCancel() != nil {
		t.Fatal("the cancel hook ran twice")
	}
	// Done takes the submit callback and drops the cancel hook: saving a
	// note must not leave the check.
	osPrompt.onCancel = func() { t.Fatal("Done ran the cancel hook") }
	osPromptTake()
	if osPrompt.onCancel != nil {
		t.Fatal("Done kept the cancel hook")
	}
}

func TestDevCheckReportAndPayloadRedact(t *testing.T) {
	run := devCheckTestRun()
	run.Steps[dcStepWiFi] = devCheckResult{State: dcPass, Evidence: []string{
		`wifi: online on "HomeNet" with 192.168.1.50`,
		"missing /mnt/SDCARD/roms/Game.zip",
	}, Note: `C:\Users\Bob\game.zip`}
	text := devCheckReport(run, devCheckFacts{})
	for _, leak := range []string{"HomeNet", "192.168.1.50", "Game.zip", "Bob", "/mnt/SDCARD", `C:\Users`} {
		if strings.Contains(text, leak) {
			t.Fatalf("the report leaked %q:\n%s", leak, text)
		}
	}
	if !strings.Contains(text, "[wifi]") || !strings.Contains(text, "[ip]") {
		t.Fatalf("the report did not mark the Wi-Fi name and address:\n%s", text)
	}
	// A bare name with no path and an extension the first list did not know.
	for _, leak := range []string{"MySave.srm", "notes.txt", "kernel.log"} {
		if scrubbed := devCheckScrub("missing " + leak + " on the card"); strings.Contains(scrubbed, leak) {
			t.Fatalf("the scrub kept %q: %q", leak, scrubbed)
		}
	}
	payload := devCheckPayload(&Config{Version: "1.2.3"}, run, devCheckFacts{}, time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC))
	if payload.Kind != "bug_report" || payload.ID == "" || payload.Description == "" {
		t.Fatalf("payload = %+v", payload)
	}
	for _, leak := range []string{"HomeNet", "192.168.1.50", "Game.zip", "Bob"} {
		if strings.Contains(payload.Description, leak) {
			t.Fatalf("the payload leaked %q:\n%s", leak, payload.Description)
		}
	}
}

func TestDevCheckReportFileIsReadable(t *testing.T) {
	run := devCheckTestRun()
	run.Finished = true
	text := devCheckReport(run, devCheckFacts{})
	dir := t.TempDir()
	used, err := devCheckWriteReport(dir, "check-1.md", "", text)
	if err != nil {
		t.Fatal(err)
	}
	if used != "check-1.md" {
		t.Fatalf("report name = %q", used)
	}
	data, err := os.ReadFile(dir + "/" + used)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Check this handheld") && !strings.Contains(string(data), "guided device check") {
		t.Fatalf("saved report is not readable:\n%s", data)
	}
	// Saving again must replace the earlier file, not fail on it.
	used2, err := devCheckWriteReport(dir, "check-1.md", used, text+"\n\nUpdated.\n")
	if err != nil {
		t.Fatalf("saving again: %v", err)
	}
	if used2 != used {
		t.Fatalf("saving again used %q, want %q", used2, used)
	}
	data, err = os.ReadFile(dir + "/" + used2)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "Updated.") {
		t.Fatalf("saving again did not replace the report:\n%s", data)
	}
}
