package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

var (
	probeQsBase        qsState
	probeHooks         []string
	probeBorderless    bool
	probeMonitorIndex  int
	probeDisplayBounds = []displayBounds{{X: 0, Y: 0, W: 1920, H: 1080}, {X: 1920, Y: 0, W: 1920, H: 1080}}
)

func probeSceneIndex(c *Config) int {
	for i := range c.Scenes {
		if c.Scenes[i].Name == "Settings" {
			return i
		}
	}
	c.Scenes = append(c.Scenes, SceneConfig{Name: "Settings"})
	return len(c.Scenes) - 1
}

func probeCloneQS(q qsState) qsState {
	q.toggles = append([]qsToggle(nil), q.toggles...)
	q.sliders = append([]qsSlider(nil), q.sliders...)
	q.links = append([]qsLink(nil), q.links...)
	q.cycles = append([]qsCycle(nil), q.cycles...)
	return q
}

func probeStopLiveBuilder() {
	srv := liveBuilderCurrent()
	if srv == nil {
		return
	}
	srv.Stop()
	liveBuilderState.mu.Lock()
	liveBuilderState.srv = nil
	liveBuilderState.mu.Unlock()
}

func probeResetUi(c *Config) {
	probeStopLiveBuilder()
	qs = probeCloneQS(probeQsBase)
	quietModeBind(c)
	refreshBrowserJavaScriptSetting(c)
	refreshBrowserBlockAdsSetting(c)
	stillFramesPublish(c)
	portableCardPublish(c)
	tvSettingNow.Store(tvSettingCode(tvModeSetting(c)))
	syncAutoFlag.Store(syncAutoSetting(c))
	nearbyShareFlag.Store(nearbySettingShare(c))
	hoffOffersFlag.Store(hoffSettingOffers(c))
	hoffSettingsFlag.Store(hoffSettingShareSettings(c))
	syncthingWebGUIOn.Store(syncthingWebGUISetting(c))
	syncthingLANOnly.Store(syncthingLANOnlySetting(c))
	syncthingPortPref.Store(int32(syncthingPortSetting(c)))
	appConfig = c
	currentSceneIndex = probeSceneIndex(c)
	pendingSceneIndex = -1
	transitionPhase = "none"
	sceneFadeAlpha = 255
	setHub = setHubState{viewSection: -1, expandRow: -1, cfg: c, scene: "Settings"}
	setHub.visit = sceneWorkContext()
	setHub.sheet = setSheetState{}
	currentToast = ToastState{}
	toastQueue = nil
	recoveryCard.open = false
	tbxSheet.open = false
	colourPick.open = false
	tzPicker.open = false
	clockSheet.open = false
	wpOpen = false
	virtualKeyboardActive = false
	vkTarget = vkTargetScene
	onboarding.active = false
	musicSettings.open = false
	uiUnlock.open = false
	tbxPrompt = struct {
		title       string
		placeholder string
		submit      func(string)
		secret      bool
	}{}
	partyUI = partyUIState{}
	qs.open = false
	toolsPanel.open = false
	smartHomePanel.open = false
	emuPanel.open = false
	gameLib.open = false
	savePanel.open = false
	wifiPanel.open = false
	companion.open = false
	themeCommunityPanel.open = false
	gpPanel.open = false
	raPanel.open = false
	a11y.open = false
	artChoose.open = false
	gameOptsUI.open = false
	ledPanel.open = false
	podPanel.open = false
	powerTools.open = false
	communityPanel.open = false
	updatePrompt.open = false
	nc.open = false
	processPanel.open = false
	winAppsPanel.open = false
	portsPanel.open = false
	steamPanel.open = false
	mlPanel.open = false
	browserForgetConfirm.armedAt = time.Time{}
	probeHooks = probeHooks[:0]
	probeBorderless = false
	probeMonitorIndex = 0
}

// The probe compares a wide snapshot of visible and persistent state before
// and after one press.
func probeSnap(c *Config, row setRow) string {
	var b strings.Builder
	keys := make([]string, 0, len(c.Variables.Custom))
	for k := range c.Variables.Custom {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		fmt.Fprintf(&b, "custom[%s]=%v;", k, c.Variables.Custom[k])
	}
	varsJSON, _ := json.Marshal(c.Variables)
	b.Write(varsJSON)
	for _, qt := range qs.toggles {
		fmt.Fprintf(&b, "qt[%v]=%v/%v;", qt.Action, qt.Value, qt.Available)
	}
	for _, qsld := range qs.sliders {
		fmt.Fprintf(&b, "qsld[%s]=%v/%v;", qsld.Action, qsld.Value, qsld.Available)
	}
	fmt.Fprintf(&b, "|scene=%d|pending=%d|phase=%s|", currentSceneIndex, pendingSceneIndex, transitionPhase)
	v := setHubReadRow(c, row)
	fmt.Fprintf(&b, "row(on=%v idx=%d val=%q detail=%q opts=%v)", v.on, v.index, v.value, v.detail, v.options)
	fmt.Fprintf(&b, "|sheet=%v,%q,%d,%d,%v|tbx=%v|rec=%v,%q|cp=%v|tz=%v|ck=%v|wp=%v|vk=%v,%v|ob=%v|uiunlock=%v|ms=%v|prompt=%q,%d|",
		setHub.sheet.open, setHub.sheet.title, len(setHub.sheet.options), setHub.sheet.cursor, setHub.sheet.checked,
		tbxSheet.open, recoveryCard.open, recoveryCard.title,
		colourPick.open, tzPicker.open, clockSheet.open, wpOpen, virtualKeyboardActive, vkTarget, onboarding.active,
		uiUnlock.open, musicSettings.open, tbxPrompt.title, partyUI.inputMode)
	fmt.Fprintf(&b, "qs=%v|tools=%v|home=%v|emu=%v|gl=%v|save=%v|wifi=%v|comp=%v|theme=%v|gp=%v|ra=%v|a11y=%v|art=%v|gopt=%v|led=%v|pod=%v|pt=%v|comm=%v|upd=%v|nc=%v|proc=%v|win=%v|ports=%v|steam=%v|ml=%v|",
		qs.open, toolsPanel.open, smartHomePanel.open, emuPanel.open, gameLib.open, savePanel.open, wifiPanel.open,
		companion.open, themeCommunityPanel.open, gpPanel.open, raPanel.open, a11y.open, artChoose.open,
		gameOptsUI.open, ledPanel.open, podPanel.open, powerTools.open, communityPanel.open, updatePrompt.open,
		nc.open, processPanel.open, winAppsPanel.open, portsPanel.open, steamPanel.open, mlPanel.open)
	fmt.Fprintf(&b, "toast=%q|", currentToast.Message)
	return b.String()
}

func TestSettingsEveryRowPressHasEffect(t *testing.T) {
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(wd, "jukaconfig.json")
	if _, err := os.Stat(cfgPath); err != nil {
		t.Fatalf("config fixture: %v", err)
	}
	tmp := t.TempDir()
	t.Chdir(tmp)
	t.Setenv("LOCALAPPDATA", filepath.Join(tmp, "localappdata"))
	t.Setenv("APPDATA", filepath.Join(tmp, "appdata"))
	prevDir := bkupExportDirOverride
	bkupExportDirOverride = tmp
	defer func() {
		probeStopLiveBuilder()
		closeSharedCache()
		bkupExportDirOverride = prevDir
	}()
	prevTrimui, prevRoot, prevExe := autostartIsTrimui, trimuiSDRootFn, autostartExeFn
	sd := filepath.Join(tmp, "sd")
	autostartIsTrimui = func() bool { return true }
	trimuiSDRootFn = func() string { return sd }
	autostartExeFn = func() (string, error) { return filepath.Join(sd, "Apps", "JukaHub", "JukaHub.exe"), nil }
	defer func() {
		autostartIsTrimui, trimuiSDRootFn, autostartExeFn = prevTrimui, prevRoot, prevExe
	}()
	prevOpen := openSystemSettingsPageFn
	openedPages := []string{}
	openSystemSettingsPageFn = func(kind string) error {
		openedPages = append(openedPages, kind)
		return nil
	}
	defer func() { openSystemSettingsPageFn = prevOpen }()
	prevFolder := openFolderAtFn
	openFolderAtFn = func(dir string) error {
		probeHooks = append(probeHooks, "openFolder:"+dir)
		return nil
	}
	defer func() { openFolderAtFn = prevFolder }()
	prevBoot := bootOSPreviewStartFn
	bootOSPreviewStartFn = func(c *Config) {
		probeHooks = append(probeHooks, "bootPreview")
	}
	defer func() { bootOSPreviewStartFn = prevBoot }()
	prevBounds, prevBorderGet, prevBorderSet, prevDisplayGet, prevMonitorSet :=
		desktopDisplayBoundsFn, windowBorderlessNowFn, setWindowBorderlessFn, windowDisplayIndexFn, setWindowMonitorFn
	desktopDisplayBoundsFn = func() []displayBounds { return probeDisplayBounds }
	windowBorderlessNowFn = func() bool { return probeBorderless }
	setWindowBorderlessFn = func(on bool) {
		probeBorderless = on
		probeHooks = append(probeHooks, fmt.Sprintf("windowBorderless:%v", on))
	}
	windowDisplayIndexFn = func() int { return probeMonitorIndex }
	setWindowMonitorFn = func(index int) {
		probeMonitorIndex = index
		probeHooks = append(probeHooks, fmt.Sprintf("windowMonitor:%d", index))
	}
	defer func() {
		desktopDisplayBoundsFn, windowBorderlessNowFn, setWindowBorderlessFn, windowDisplayIndexFn, setWindowMonitorFn =
			prevBounds, prevBorderGet, prevBorderSet, prevDisplayGet, prevMonitorSet
	}()
	prevCopy, prevLib, prevExport, prevUpch := devOptionsCopyLogsFn, libIndexRebuildStartFn, privacyExportAllDataFn, upchSettingsCheckFn
	devOptionsCopyLogsFn = func(*Config) { probeHooks = append(probeHooks, "copyLogs") }
	libIndexRebuildStartFn = func() { probeHooks = append(probeHooks, "indexRebuild") }
	privacyExportAllDataFn = func() { probeHooks = append(probeHooks, "exportData") }
	upchSettingsCheckFn = func(*Config) { probeHooks = append(probeHooks, "updatesCheck") }
	defer func() {
		devOptionsCopyLogsFn, libIndexRebuildStartFn, privacyExportAllDataFn, upchSettingsCheckFn = prevCopy, prevLib, prevExport, prevUpch
	}()

	base, err := loadConfig(cfgPath)
	if err != nil {
		t.Fatalf("load config: %v", err)
	}
	prevJS, prevAds := browserJavaScriptOff.Load(), browserBlockAdsOff.Load()
	prevStill, prevPortable := stillOnSetting.Load(), portableCardOn.Load()
	prevTV := tvSettingNow.Load()
	prevSync, prevNearby := syncAutoFlag.Load(), nearbyShareFlag.Load()
	prevHoffOffers, prevHoffSettings := hoffOffersFlag.Load(), hoffSettingsFlag.Load()
	prevSyncthingGUI, prevSyncthingLAN, prevSyncthingPort := syncthingWebGUIOn.Load(), syncthingLANOnly.Load(), syncthingPortPref.Load()
	prevTVMode := tvMode
	prevA11y := a11y
	prevFontChoice := uiFontChoice()
	defer func() {
		browserJavaScriptOff.Store(prevJS)
		browserBlockAdsOff.Store(prevAds)
		stillOnSetting.Store(prevStill)
		portableCardOn.Store(prevPortable)
		tvSettingNow.Store(prevTV)
		syncAutoFlag.Store(prevSync)
		nearbyShareFlag.Store(prevNearby)
		hoffOffersFlag.Store(prevHoffOffers)
		hoffSettingsFlag.Store(prevHoffSettings)
		syncthingWebGUIOn.Store(prevSyncthingGUI)
		syncthingLANOnly.Store(prevSyncthingLAN)
		syncthingPortPref.Store(prevSyncthingPort)
		tvMode = prevTVMode
		a11y = prevA11y
		legibleFontReset()
		a11yRefreshFonts()
		uiFontSetChoice(prevFontChoice)
	}()
	probeResetUi(base)
	qsInit()
	probeQsBase = probeCloneQS(qs)

	// These rows need state a fresh desktop does not have; their own tests
	// press them with that state set up (settings_effects_stateful_test.go).
	dedicated := map[string]bool{
		"screen/display_saturation":  true,
		"screen/uiFontRemove":        true,
		"screen/tvModeRestart":       true,
		"controls/raHotkeysClear":    true,
		"lights/ledScreenSystem":     true,
		"emulation/raTuneLookParam":  true,
		"emulation/raTuneLookValue":  true,
		"emulation/raTuneLookReset":  true,
		"emulation/widescreen":       true,
		"media/cbChannels":           true,
		"media/cbWords":              true,
		"network/liveBuilderNewCode": true,
		"about/stockFirmware":        true,
		"voiceai/jukaVoiceTerms":     true,
	}
	// Device-only rows: the guard is tested off-device, the install runs only
	// on a TrimUI handheld.
	deviceOnly := map[string]bool{
		"voiceai/jukaOfflineVoice": true,
	}
	seenDedicated, seenDeviceOnly := map[string]bool{}, map[string]bool{}

	sections := setSections()
	total, infoRows, natural, forcedCount, dedicatedSkip, deviceSkip := 0, 0, 0, 0, 0, 0
	noEffect, forcedNoEffect, emptySheets, pickNoEffect := 0, 0, 0, 0
	for _, sec := range sections {
		rows := setSectionRows(base, sec)
		for _, row := range rows {
			if row.ID == "" {
				continue
			}
			total++
			key := sec.ID + "/" + row.ID
			if dedicated[key] {
				seenDedicated[key] = true
				dedicatedSkip++
				continue
			}
			if deviceOnly[key] {
				seenDeviceOnly[key] = true
				deviceSkip++
				continue
			}
			c, err := loadConfig(cfgPath)
			if err != nil {
				t.Fatalf("%s: load config: %v", row.ID, err)
			}
			c.Variables.Custom = cloneCustomMap(c.Variables.Custom)
			probeResetUi(c)
			r := row
			if r.Kind == setKindInfo {
				infoRows++
				continue
			}
			setHub.rows = []setRow{r}
			view := setHubReadRow(c, r)
			forced := false
			if !view.visible || view.disabled {
				forced = true
			}
			if forced {
				// Force the row on screen and press it to see whether its
				// handler still does something useful when the condition is met.
				// Re-read the row with Visible cleared so its switch state or
				// options are filled in.
				r.Visible = nil
				r.WhenUsable = false
				setHub.rows = []setRow{r}
				view = setHubReadRow(c, r)
				view.visible = true
				view.disabled = false
				forcedCount++
			} else {
				natural++
			}
			prefix := ""
			if forced {
				prefix = "FORCED-"
			}
			setHub.views = []setRowView{view}
			setHub.row = 0
			setHub.inPane = true
			openedPages = openedPages[:0]
			probeHooks = probeHooks[:0]
			before := probeSnap(c, r)
			var panicked interface{}
			func() {
				defer func() { panicked = recover() }()
				setHubActivate(c, 0, 0)
			}()
			if panicked != nil {
				t.Errorf("PANIC %s%s/%s %q: %v", prefix, sec.ID, row.ID, row.Label, panicked)
				continue
			}
			after := probeSnap(c, r)
			effect := before != after || len(openedPages) > 0 || len(probeHooks) > 0
			if !effect && r.Kind == setKindChoice {
				// A carousel at its end (Clamp) does nothing on A (+1); prove
				// the row still changes when stepped the other way.
				func() {
					defer func() { panicked = recover() }()
					setHubActivate(c, 0, -1)
				}()
				if panicked == nil {
					after = probeSnap(c, r)
					effect = before != after
				}
			}
			if !effect {
				if forced {
					forcedNoEffect++
				} else {
					noEffect++
				}
				t.Errorf("%sNOEFFECT %s/%s kind=%v label=%q toast=%q", prefix, sec.ID, row.ID, r.Kind, r.Label, currentToast.Message)
				continue
			}
			// For list sheets, prove the options are real entries and picking one
			// changes state (or at least closes the sheet).
			if setHub.sheet.open {
				if len(setHub.sheet.options) == 0 {
					emptySheets++
					t.Errorf("%sEMPTYSHEET %s/%s opened an empty list", prefix, sec.ID, row.ID)
					continue
				}
				beforePick := probeSnap(c, r)
				var pickPanicked interface{}
				func() {
					defer func() { pickPanicked = recover() }()
					setSheetKey(&setHub.sheet, sdl.K_RETURN)
				}()
				if pickPanicked != nil {
					t.Errorf("PICKPANIC %s/%s %q: %v", sec.ID, row.ID, row.Label, pickPanicked)
					continue
				}
				afterPick := probeSnap(c, r)
				if beforePick == afterPick {
					pickNoEffect++
					t.Errorf("%sNOPICKEFFECT %s/%s kind=%v label=%q", prefix, sec.ID, row.ID, r.Kind, r.Label)
				}
			}
		}
	}
	for key := range dedicated {
		if !seenDedicated[key] {
			t.Errorf("dedicated test names row %q that the Settings catalogue does not have", key)
		}
	}
	for key := range deviceOnly {
		if !seenDeviceOnly[key] {
			t.Errorf("device-only list names row %q that the Settings catalogue does not have", key)
		}
	}
	t.Logf("PROBE total=%d info=%d natural=%d forced=%d dedicated=%d deviceOnly=%d noEffect=%d forcedNoEffect=%d emptySheets=%d pickNoEffect=%d",
		total, infoRows, natural, forcedCount, dedicatedSkip, deviceSkip, noEffect, forcedNoEffect, emptySheets, pickNoEffect)
}

func cloneCustomMap(m map[string]interface{}) map[string]interface{} {
	out := make(map[string]interface{}, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}
