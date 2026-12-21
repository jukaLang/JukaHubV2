package main

// settings_effects_stateful_test.go — presses the Settings rows whose real
// effect needs state that a desktop or a fresh install does not have: a colour
// engine, blocked entries, a recent game, own hotkeys, a removable font, a
// shader look, a running Live Builder, TV refit state and the stock firmware
// card. Each test presses the row through the Settings hub (setHubActivate)
// and checks the effect its label promises.

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

func effectFixtureConfig(t *testing.T) *Config {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	c, err := loadConfig(filepath.Join(wd, "jukaconfig.json"))
	if err != nil {
		t.Fatalf("load config fixture: %v", err)
	}
	c.Variables.Custom = effectCloneCustom(c.Variables.Custom)
	return c
}

func effectCloneCustom(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

func effectIsolate(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Chdir(tmp)
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "localappdata"))
	t.Setenv("APPDATA", filepath.Join(tmp, "appdata"))
}

func effectSceneIndex(c *Config) int {
	for i := range c.Scenes {
		if c.Scenes[i].Name == "Settings" {
			return i
		}
	}
	c.Scenes = append(c.Scenes, SceneConfig{Name: "Settings"})
	return len(c.Scenes) - 1
}

func effectResetUI(c *Config) {
	quietModeBind(c)
	appConfig = c
	currentSceneIndex = effectSceneIndex(c)
	pendingSceneIndex = -1
	transitionPhase = "none"
	setHub = setHubState{viewSection: -1, expandRow: -1, cfg: c, scene: "Settings"}
	setHub.sheet = setSheetState{}
	currentToast = ToastState{}
	toastQueue = nil
	tbxSheet = tbxSheetState{}
	recoveryCard.open = false
	virtualKeyboardActive = false
	tbxPrompt = struct {
		title       string
		placeholder string
		submit      func(string)
		secret      bool
	}{}
}

func effectFindRow(t *testing.T, c *Config, id string) setRow {
	t.Helper()
	for _, sec := range setSections() {
		for _, row := range setSectionRows(c, sec) {
			if row.ID == id {
				return row
			}
		}
	}
	t.Fatalf("Settings row %q not found", id)
	return setRow{}
}

func effectView(t *testing.T, c *Config, row setRow, force bool) (setRow, setRowView) {
	t.Helper()
	r := row
	if force {
		r.Visible = nil
		r.WhenUsable = false
	}
	setHub.rows = []setRow{r}
	v := setHubReadRow(c, r)
	if force {
		v.visible = true
		v.disabled = false
	}
	return r, v
}

func effectPress(t *testing.T, c *Config, row setRow, force bool) {
	t.Helper()
	_, v := effectView(t, c, row, force)
	setHub.views = []setRowView{v}
	setHub.row = 0
	setHub.inPane = true
	setHubActivate(c, 0, 0)
}

func TestSettingsRowDisplayTuneWritesPanelAndResets(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	prevProbe, prevRead, prevWrite := displayTuneProbeFn, displayTuneReadFn, displayTuneWriteFn
	writes := map[string]int{}
	displayTuneProbeFn = func(string) bool { return true }
	displayTuneReadFn = func(string) (int, bool) { return 10, true }
	displayTuneWriteFn = func(node string, v int) error {
		writes[node] = v
		return nil
	}
	displayTuneAvail.once = sync.Once{}
	displayTuneAvail.ok = nil
	defer func() {
		displayTuneProbeFn, displayTuneReadFn, displayTuneWriteFn = prevProbe, prevRead, prevWrite
		displayTuneAvail.once = sync.Once{}
		displayTuneAvail.ok = nil
	}()

	saturation := effectFindRow(t, c, "display_saturation")
	_, view := effectView(t, c, saturation, false)
	if !view.visible || view.disabled {
		t.Fatalf("saturation row is not enabled with a writable panel node: visible=%v disabled=%v", view.visible, view.disabled)
	}
	effectPress(t, c, saturation, false)
	if got := customStringValue(c.Variables.Custom, "display_saturation"); got != "1" {
		t.Errorf("saturation row did not store its new offset: %q", got)
	}
	if writes["enhance_saturation"] != 11 {
		t.Errorf("saturation row wrote node=%d, want baseline 10 + offset 1 = 11 (writes=%v)", writes["enhance_saturation"], writes)
	}

	reset := effectFindRow(t, c, "displayTuneReset")
	_, resetView := effectView(t, c, reset, false)
	if !resetView.visible || resetView.disabled {
		t.Fatalf("reset row not enabled after a picture change: visible=%v disabled=%v", resetView.visible, resetView.disabled)
	}
	effectPress(t, c, reset, false)
	if _, ok := c.Variables.Custom["display_saturation"]; ok {
		t.Error("reset row left the saturation offset behind")
	}
	if _, ok := c.Variables.Custom[displayTuneBaseKey]; ok {
		t.Error("reset row left the panel baseline behind")
	}
	if writes["enhance_saturation"] != 10 {
		t.Errorf("reset row wrote node=%d, want baseline 10 (writes=%v)", writes["enhance_saturation"], writes)
	}
	if !strings.Contains(currentToast.Message, "Picture reset") {
		t.Errorf("reset toast = %q, want Picture reset", currentToast.Message)
	}
}

func TestSettingsRowWidescreenTogglesSelectedConsole(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	prevScope, prevMode := raTuneScope, widescreenDisplayModeFn
	raTuneScope = "Nintendo 64"
	widescreenDisplayModeFn = func() (int, int, bool) { return 1024, 768, true }
	defer func() { raTuneScope, widescreenDisplayModeFn = prevScope, prevMode }()

	row := effectFindRow(t, c, "widescreen")
	if _, view := effectView(t, c, row, false); view.visible {
		t.Fatal("widescreen row shown on a 4:3 screen")
	}
	widescreenDisplayModeFn = func() (int, int, bool) { return 1280, 720, true }
	_, view := effectView(t, c, row, false)
	if !view.visible {
		t.Fatalf("widescreen row hidden for Nintendo 64 on a wide screen: detail=%q", view.detail)
	}
	effectPress(t, c, row, false)
	if !widescreenConsoleOn(c, "Nintendo 64") {
		t.Error("pressing widescreen did not turn it on for Nintendo 64")
	}
	if !strings.Contains(currentToast.Message, "Nintendo 64 widescreen: On") {
		t.Errorf("widescreen toast = %q", currentToast.Message)
	}
	effectResetUI(c)
	effectPress(t, c, row, false)
	if widescreenConsoleOn(c, "Nintendo 64") {
		t.Error("pressing widescreen again did not turn it off")
	}
	if !strings.Contains(currentToast.Message, "Nintendo 64 widescreen: Off") {
		t.Errorf("second widescreen toast = %q", currentToast.Message)
	}
}

func TestSettingsRowLedScreenSystemTogglesLastGameConsole(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	c.Variables.LEDSync = true
	c.Variables.Custom[ledKeyPolicy] = ledPolicyScreen

	gameRecentsMu.Lock()
	prevRecents, prevLoaded := gameRecents, gameRecentsLoaded
	gameRecents = []recentGame{{System: "nes", Title: "Test Game"}}
	gameRecentsLoaded = true
	gameRecentsMu.Unlock()
	defer func() {
		gameRecentsMu.Lock()
		gameRecents, gameRecentsLoaded = prevRecents, prevLoaded
		gameRecentsMu.Unlock()
	}()

	row := effectFindRow(t, c, "ledScreenSystem")
	effectPress(t, c, row, true) // Stick lights hardware is absent on a desktop.
	if ledScreenSystemOn(c, "nes") {
		t.Error("pressing For this console did not switch the last console off")
	}
	if !strings.Contains(customStringValue(c.Variables.Custom, ledKeyScreenOffSystems), "nes") {
		t.Errorf("off systems = %q, want nes", customStringValue(c.Variables.Custom, ledKeyScreenOffSystems))
	}
	effectResetUI(c)
	effectPress(t, c, row, true)
	if !ledScreenSystemOn(c, "nes") {
		t.Error("pressing For this console again did not put the last console back on")
	}
	if _, ok := c.Variables.Custom[ledKeyScreenOffSystems]; ok {
		t.Errorf("off systems still stored after switching on: %v", c.Variables.Custom[ledKeyScreenOffSystems])
	}
}

func TestSettingsRowClearHotkeysDropsScopeChoices(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	prevScope := raHotkeyScope
	raHotkeyScope = "PlayStation"
	level := raHotkeyLevelNow()
	raHotkeyStore.clear(level)
	defer func() {
		raHotkeyStore.clear(level)
		raHotkeyScope = prevScope
	}()
	raHotkeyStore.set(level, "menu", "a")

	row := effectFindRow(t, c, "raHotkeysClear")
	_, view := effectView(t, c, row, false)
	if !view.visible {
		t.Fatal("Clear these hotkeys is hidden with own hotkeys stored")
	}
	effectPress(t, c, row, false)
	if len(raHotkeyStore.fields(level)) != 0 {
		t.Errorf("own hotkeys still stored after Clear: %v", raHotkeyStore.fields(level))
	}
	if !strings.Contains(currentToast.Message, "PlayStation hotkeys: cleared") {
		t.Errorf("clear hotkeys toast = %q", currentToast.Message)
	}
}

func TestSettingsRowRemoveFontDeletesFileAfterConfirm(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	fonts := filepath.Join(t.TempDir(), "fonts")
	if err := os.MkdirAll(fonts, 0o755); err != nil {
		t.Fatal(err)
	}
	fontPath := filepath.Join(fonts, "UserFace.ttf")
	if err := os.WriteFile(fontPath, []byte("not a real font, only a file to remove"), 0o644); err != nil {
		t.Fatal(err)
	}
	uiFontDirCache.Lock()
	prevDir := uiFontDirCache.dir
	uiFontDirCache.dir = fonts
	uiFontDirCache.Unlock()
	uiFontListCache.Lock()
	uiFontListCache.at, uiFontListCache.files = time.Time{}, nil
	uiFontListCache.Unlock()
	defer func() {
		uiFontDirCache.Lock()
		uiFontDirCache.dir = prevDir
		uiFontDirCache.Unlock()
		uiFontListCache.Lock()
		uiFontListCache.at, uiFontListCache.files = time.Time{}, nil
		uiFontListCache.Unlock()
	}()

	row := effectFindRow(t, c, "uiFontRemove")
	_, view := effectView(t, c, row, false)
	if !view.visible {
		t.Fatal("Remove a font is hidden with a removable font in the fonts folder")
	}
	effectPress(t, c, row, false)
	if !setHub.sheet.open || len(setHub.sheet.options) == 0 {
		t.Fatalf("Remove a font opened sheet=%v options=%d", setHub.sheet.open, len(setHub.sheet.options))
	}
	found := false
	for _, o := range setHub.sheet.options {
		if o.Value == uiFontFilePrefix+"UserFace.ttf" {
			found = true
		}
	}
	if !found {
		t.Fatalf("font sheet options = %+v, want UserFace.ttf", setHub.sheet.options)
	}
	setSheetKey(&setHub.sheet, sdl.K_RETURN)
	if !tbxSheet.open || !strings.Contains(tbxSheet.spec.title, "Remove UserFace") {
		t.Fatalf("choosing a font did not ask before removing: tbxOpen=%v title=%q", tbxSheet.open, tbxSheet.spec.title)
	}
	if len(tbxSheet.spec.buttons) < 2 {
		t.Fatalf("confirm sheet buttons = %+v", tbxSheet.spec.buttons)
	}
	tbxSheetActivate(1)
	if _, err := os.Stat(fontPath); !os.IsNotExist(err) {
		t.Errorf("font file still there after confirming Remove: err=%v", err)
	}
	if !strings.Contains(currentToast.Message, "Removed UserFace") {
		t.Errorf("remove font toast = %q", currentToast.Message)
	}
}

func TestSettingsRowBlockedChannelsSheetRemovesEntry(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	if _, blocked := contentBlockBlockChannel(c, VideoInfo{Channel: "Desk Shop"}); !blocked {
		t.Fatal("could not seed a blocked channel")
	}
	row := effectFindRow(t, c, "cbChannels")
	_, view := effectView(t, c, row, false)
	if view.disabled {
		t.Fatal("Blocked channels is disabled with one blocked channel")
	}
	effectPress(t, c, row, false)
	if !setHub.sheet.open || len(setHub.sheet.options) == 0 {
		t.Fatalf("Blocked channels opened sheet=%v options=%d", setHub.sheet.open, len(setHub.sheet.options))
	}
	setSheetKey(&setHub.sheet, sdl.K_RETURN)
	if n := contentBlockRulesFor(c).channelCount(); n != 0 {
		t.Errorf("pressing the blocked channel in its sheet left %d rules", n)
	}
	if !strings.Contains(currentToast.Message, "back") {
		t.Errorf("unblock toast = %q", currentToast.Message)
	}
}

func TestSettingsRowBlockedWordsSheetRemovesEntry(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	if _, added := contentBlockAddWord(c, "spoilers"); !added {
		t.Fatal("could not seed a blocked word")
	}
	row := effectFindRow(t, c, "cbWords")
	_, view := effectView(t, c, row, false)
	if view.disabled {
		t.Fatal("Blocked words is disabled with one blocked word")
	}
	effectPress(t, c, row, false)
	if !setHub.sheet.open || len(setHub.sheet.options) == 0 {
		t.Fatalf("Blocked words opened sheet=%v options=%d", setHub.sheet.open, len(setHub.sheet.options))
	}
	setSheetKey(&setHub.sheet, sdl.K_RETURN)
	if n := contentBlockRulesFor(c).wordCount(); n != 0 {
		t.Errorf("pressing the blocked word in its sheet left %d rules", n)
	}
	if !strings.Contains(currentToast.Message, "no longer hides videos") {
		t.Errorf("unblock word toast = %q", currentToast.Message)
	}
}

func TestSettingsRowsLookTuneSelectValueAndReset(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	c.Variables.Custom[videoFilterConfigKey] = "crt"

	videoFilterProbes.mu.Lock()
	prevGen, prevUIGen, prevUIDone, prevUIRunning, prevUI :=
		videoFilterProbes.gen, videoFilterProbes.uiGen, videoFilterProbes.uiDone, videoFilterProbes.uiRunning, videoFilterProbes.ui
	videoFilterProbes.gen = 41
	videoFilterProbes.uiGen = 41
	videoFilterProbes.uiDone = true
	videoFilterProbes.uiRunning = false
	videoFilterProbes.ui = videoFilterProbe{
		Ext: "glslp",
		Looks: map[string]videoFilterLook{
			"crt": {Shader: "/test/crt.glslp"},
		},
	}
	videoFilterProbes.mu.Unlock()
	defer func() {
		videoFilterProbes.mu.Lock()
		videoFilterProbes.gen, videoFilterProbes.uiGen = prevGen, prevUIGen
		videoFilterProbes.uiDone, videoFilterProbes.uiRunning = prevUIDone, prevUIRunning
		videoFilterProbes.ui = prevUI
		videoFilterProbes.mu.Unlock()
	}()

	params := []lookParam{
		{Name: "scan", Label: "Scanlines", Default: 0, Min: 0, Max: 1, Step: 0.5},
		{Name: "bright", Label: "Brightness", Default: 0, Min: 0, Max: 1, Step: 0.5},
	}
	lookParamCache.mu.Lock()
	prevParamGen, prevByPath, prevRunning := lookParamCache.gen, lookParamCache.byPath, lookParamCache.running
	lookParamCache.byPath = map[string][]lookParam{"/test/crt.glslp": params}
	lookParamCache.running = map[string]bool{}
	lookParamCache.mu.Unlock()
	defer func() {
		lookParamCache.mu.Lock()
		lookParamCache.gen, lookParamCache.byPath, lookParamCache.running = prevParamGen, prevByPath, prevRunning
		lookParamCache.mu.Unlock()
	}()

	prevScope, prevSel := raTuneScope, lookTuneSel
	raTuneScope, lookTuneSel = "", ""
	key := lookTuneScopeKey()
	lookTuneClear(key, "crt")
	defer func() {
		lookTuneClear(key, "crt")
		raTuneScope, lookTuneSel = prevScope, prevSel
	}()

	paramRow := effectFindRow(t, c, "raTuneLookParam")
	_, view := effectView(t, c, paramRow, false)
	if view.disabled {
		t.Fatalf("Tune look disabled with an installed look: %q", view.detail)
	}
	effectPress(t, c, paramRow, false)
	if !setHub.sheet.open || len(setHub.sheet.options) != 2 {
		t.Fatalf("Tune look sheet open=%v options=%+v", setHub.sheet.open, setHub.sheet.options)
	}
	setSheetKey(&setHub.sheet, sdl.K_RETURN)
	if lookTuneSel != "scan" {
		t.Errorf("choosing a look setting selected %q, want scan", lookTuneSel)
	}

	valueRow := effectFindRow(t, c, "raTuneLookValue")
	_, valueView := effectView(t, c, valueRow, false)
	if !valueView.visible {
		t.Fatal("Value row hidden with a tunable look")
	}
	effectResetUI(c)
	effectPress(t, c, valueRow, false)
	got := lookTuneValues(key, "crt")
	if got["scan"] != 0.5 {
		t.Errorf("Value row stored scan=%v, want 0.5 (values=%v)", got["scan"], got)
	}

	resetRow := effectFindRow(t, c, "raTuneLookReset")
	_, resetView := effectView(t, c, resetRow, false)
	if !resetView.visible {
		t.Fatal("Reset look hidden after tuning the look")
	}
	effectResetUI(c)
	effectPress(t, c, resetRow, false)
	if left := lookTuneValues(key, "crt"); len(left) != 0 {
		t.Errorf("Reset look left tuned values: %v", left)
	}
	if !strings.Contains(currentToast.Message, "settings reset") {
		t.Errorf("reset look toast = %q", currentToast.Message)
	}
}

func TestSettingsRowNewPairingCodeRotatesRunningLiveBuilder(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	srv, _, _ := newLiveBuilderTestServer(t, liveBuilderTestConfig("Main"))
	srv.codePath = filepath.Join(t.TempDir(), liveBuilderCodeFile)
	if err := srv.Start(); err != nil {
		t.Fatalf("start Live Builder test server: %v", err)
	}
	liveBuilderState.mu.Lock()
	prevSrv := liveBuilderState.srv
	liveBuilderState.srv = srv
	liveBuilderState.mu.Unlock()
	defer func() {
		srv.Stop()
		liveBuilderState.mu.Lock()
		liveBuilderState.srv = prevSrv
		liveBuilderState.mu.Unlock()
	}()

	before := srv.Code()
	row := effectFindRow(t, c, "liveBuilderNewCode")
	_, view := effectView(t, c, row, false)
	if !view.visible {
		t.Fatal("New pairing code hidden while Live Builder runs")
	}
	effectPress(t, c, row, false)
	deadline := time.Now().Add(2 * time.Second)
	for {
		tbxDrainUI()
		if strings.Contains(currentToast.Message, "New pairing code") || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if srv.Code() == before {
		t.Errorf("pairing code did not change (still %q)", before)
	}
	if !strings.Contains(currentToast.Message, "New pairing code") {
		t.Errorf("new pairing code toast = %q", currentToast.Message)
	}
}

func TestSettingsRowTvModeRestartRequestsExit(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	c.Variables.Custom[tvModeKey] = tvModeOn

	prevRefit := tvMode.refit
	tvMode.refit = "wide"
	defer func() { tvMode.refit = prevRefit }()

	prevExit := exitRequested.Load()
	oldCleanupLen := len(Cleanup)
	oldCleanup := Cleanup
	exitRequested.Store(false)
	defer func() {
		Cleanup = oldCleanup[:oldCleanupLen]
		exitRequested.Store(prevExit)
	}()

	row := effectFindRow(t, c, "tvModeRestart")
	_, view := effectView(t, c, row, false)
	if !view.visible {
		t.Fatalf("Restart to fit the screen hidden with TV mode on and a refit pending: %q", view.detail)
	}
	effectPress(t, c, row, false)
	if !exitRequested.Load() {
		t.Error("Restart to fit the screen did not request the app exit")
	}
	if len(Cleanup) != oldCleanupLen+1 {
		t.Errorf("restart cleanup hooks = %d, want %d", len(Cleanup), oldCleanupLen+1)
	}
}

func TestSettingsRowStockFirmwareOpensSheet(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	d := DetectDevice()
	fwReleaseCache.mu.Lock()
	prevAt, prevModel, prevRelease, prevOK, prevErr :=
		fwReleaseCache.at, fwReleaseCache.model, fwReleaseCache.release, fwReleaseCache.ok, fwReleaseCache.err
	fwReleaseCache.mu.Unlock()
	fwStoreRelease(d, fwRelease{}, false)
	defer func() {
		fwReleaseCache.mu.Lock()
		fwReleaseCache.at, fwReleaseCache.model = prevAt, prevModel
		fwReleaseCache.release, fwReleaseCache.ok, fwReleaseCache.err = prevRelease, prevOK, prevErr
		fwReleaseCache.mu.Unlock()
	}()

	prevRoot := trimuiSDRootFn
	trimuiSDRootFn = func() string { return t.TempDir() }
	defer func() { trimuiSDRootFn = prevRoot }()

	row := effectFindRow(t, c, "stockFirmware")
	effectPress(t, c, row, true) // hidden off a handheld, but the sheet still opens
	deadline := time.Now().Add(3 * time.Second)
	for {
		tbxDrainUI()
		if tbxSheet.open || time.Now().After(deadline) {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !tbxSheet.open {
		t.Fatal("Stock firmware did not open its sheet")
	}
	if tbxSheet.spec.title != "Stock firmware" {
		t.Errorf("Stock firmware sheet title = %q", tbxSheet.spec.title)
	}
	tbxCloseSheet()
}

func TestSettingsDisabledRowPressExplainsWhy(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	row := effectFindRow(t, c, "display_saturation")
	if _, view := effectView(t, c, row, false); !view.disabled {
		t.Skip("this display has the screen's colour engine, so saturation is enabled")
	}
	_, view := effectView(t, c, row, false)
	setHub.views = []setRowView{view}
	setHub.row = 0
	setHub.inPane = true
	setHubActivate(c, 0, 0)
	if currentToast.Message != view.detail {
		t.Errorf("disabled row toast = %q, want its detail %q", currentToast.Message, view.detail)
	}
	if _, stored := c.Variables.Custom["display_saturation"]; stored {
		t.Error("pressing a disabled row changed its setting")
	}
}

func TestSettingsRowVoiceTermsOpensPageOrQR(t *testing.T) {
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)

	prevOpen := ttsOpenURLFn
	opened := ""
	ttsOpenURLFn = func(u string) error {
		opened = u
		return nil
	}
	defer func() { ttsOpenURLFn = prevOpen }()

	prevQR := qrZoom
	qrZoom.open = false
	defer func() {
		qrZoom.open, qrZoom.title, qrZoom.modules, qrZoom.detail = prevQR.open, prevQR.title, prevQR.modules, prevQR.detail
		qrZoom.save, qrZoom.restore = prevQR.save, prevQR.restore
	}()

	row := effectFindRow(t, c, "jukaVoiceTerms")
	effectPress(t, c, row, true) // hidden until Groq asks for the terms
	if runtime.GOOS == "windows" {
		if opened != ttsGroqTermsURL {
			t.Errorf("Turn on Groq's voice opened %q, want %q", opened, ttsGroqTermsURL)
		}
		if !strings.Contains(currentToast.Message, "Accept the terms") {
			t.Errorf("terms toast = %q", currentToast.Message)
		}
		return
	}
	if !qrZoom.open || qrZoom.title != "Turn on Groq's voice" {
		t.Errorf("terms QR card open=%v title=%q", qrZoom.open, qrZoom.title)
	}
}

func TestSettingsOfflineVoiceHiddenWhereUnsupported(t *testing.T) {
	if ttsOfflineVoiceSupported() {
		t.Skip("offline voice is supported on this device; its install is a device-only path")
	}
	c := effectFixtureConfig(t)
	effectIsolate(t)
	effectResetUI(c)
	row := effectFindRow(t, c, "jukaOfflineVoice")
	_, view := effectView(t, c, row, false)
	if view.visible {
		t.Fatal("Download offline voice shown where the device has no Piper voice")
	}
	// Its guard must not start a download (or hang) when pressed off-device.
	if !ttsStartVoiceInstall(false) {
		t.Error("ttsStartVoiceInstall(false) refused on an unsupported platform")
	}
	if installBarActive() {
		t.Error("ttsStartVoiceInstall started an install bar on an unsupported platform")
	}
}
