package main

// emustore.go — Get Emulators (Start → Games → Get Emulators): an EmuDrop-style
// download center for emulators and RetroArch cores, built only from JukaHub's
// existing trusted installers.
//
// EmuDrop's useful shape is a storefront: browse by platform, search, see what
// is installed or has an update, open one screen for details, and install with
// one press while the install bar shows progress. JukaHub already knows how to
// install every emulator and core on the Emulators page (startEmulatorInstall:
// buildbot cores, official Windows releases, Dolphin/ARMSX2/hakuX setups), so
// this screen is the storefront over that machinery — it never downloads games
// or ROMs and adds no new download sources of its own.
//
// Catalog rules:
//   - Handheld: missing or installed RetroArch cores (published by the buildbot
//     or already on the card), system tiles, and JukaHub's own setups (Dolphin,
//     ARMSX2, Xbox, Godot, the 3DS kit).
//   - Windows: the standalone emulators whose official release JukaHub can
//     install (emuWinSpecs), system tiles that route to one, and cores.
//   - Pinned tool rows and unsupported tiles are left to the Emulators page.
//
// The list groups by platform, with a platform chip (A cycles, L1/R1 step),
// a search chip (on-screen keyboard, live narrowing), and Update all when the
// background check found updates. X installs or updates straight from a row; A
// opens the row's sheet. Every install goes through startEmulatorInstall.

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/veandco/go-sdl2/sdl"
)

const (
	emuStoreSceneName = "EmulatorStore"
	emuStoreEntryName = "Get Emulators"
	emuStoreGlyph     = "download"

	emuStorePlatformWindows   = "Windows emulators"
	emuStorePlatformOtherCore = "Other cores"

	// emuStoreSearchVKTarget aims the on-screen keyboard at this screen's
	// search; the grid narrows on every key (vkeyboard.go).
	emuStoreSearchVKTarget vkTargetKind = 1909

	// emuStoreRefreshEvery is how often the rows re-read the catalog while the
	// screen is open, so an install that just finished or an update check that
	// just landed shows up without leaving the screen.
	emuStoreRefreshEvery = 500 * time.Millisecond
	emuStoreChipH        = int32(40)
)

// emuStoreOffer is one installable emulator or core in the store.
type emuStoreOffer struct {
	Key         string // stable id ("core:mgba", "win:PPSSPP", …)
	Name        string
	Subtitle    string
	Platform    string
	Glyph       string
	Core        string
	WinName     string
	Source      string
	Entry       emuEntry // the Emulators-page tile startEmulatorInstall takes
	Installed   bool
	Update      bool
	Installable bool
}

// emuStoreSpecialTile reports a handheld setup the Emulators page installs
// through its own path rather than a plain core.
func emuStoreSpecialTile(e emuEntry) bool {
	return hakuxTile(e) || godotTile(e) || pocketNativeTile(e) || dolphinConsoleTile(e) || ps2ConsoleTile(e)
}

// emuStoreCoreRowName reports whether an entry is a bare core row (named after
// the core) instead of a console/system tile that happens to install that core.
func emuStoreCoreRowName(e emuEntry, core string) bool {
	n := strings.ToLower(strings.TrimSpace(e.Name))
	c := normalizeCoreName(core)
	if n == "" || c == "" {
		return false
	}
	display := strings.ToLower(strings.TrimSpace(coreConfigDisplayName(core)))
	return n == c || n == c+"_libretro" || n == display || n == strings.ReplaceAll(c, "_", " ")
}

// emuStoreSpecialPlatform names the console or setup a special tile belongs
// to. GameCube and Wii are two tiles over the same Dolphin setup, so they keep
// their own rows.
func emuStoreSpecialPlatform(e emuEntry) string {
	switch {
	case pocketNativeTile(e):
		return emu3DSSystem
	case hakuxTile(e):
		return emuXboxEntryName
	case godotTile(e):
		return "Godot"
	}
	if strings.TrimSpace(e.Name) != "" {
		return e.Name
	}
	return "Emulators"
}

// emuStorePlatformFor picks the platform group an offer belongs to.
func emuStorePlatformFor(e emuEntry, core, winName string, special bool) string {
	if special {
		return emuStoreSpecialPlatform(e)
	}
	if core != "" {
		if system, _ := emuCoreInfo(core); system != "" {
			return system
		}
		return emuStorePlatformOtherCore
	}
	if winName != "" {
		if strings.TrimSpace(e.Via) != "" {
			return e.Name
		}
		return emuStorePlatformWindows
	}
	if strings.TrimSpace(e.Name) != "" {
		return e.Name
	}
	return "Emulators"
}

// emuStoreOfferFor turns one catalog entry into a store offer, or false when
// the entry is not something this screen can download. Installed rows stay in
// the list so the storefront shows what the card already has.
func emuStoreOfferFor(e emuEntry) (emuStoreOffer, bool) {
	if e.Pinned || e.Status == emuUnsupported || strings.TrimSpace(e.Name) == "" {
		return emuStoreOffer{}, false
	}
	core := normalizeCoreName(emuCoreForEntry(e))
	special := emuStoreSpecialTile(e)
	winName := ""
	if IsWindows() {
		if name := strings.TrimSpace(emuWinStandaloneFor(e)); name != "" {
			if spec, ok := emuWinSpecFor(name); ok && spec.installable() {
				winName = name
			} else if !special && core == "" {
				// Dolphin and the older desktop extras have no downloader on
				// Windows: their official pages stay on the Emulators page.
				return emuStoreOffer{}, false
			}
		}
	}
	if core == "" && winName == "" && !special {
		return emuStoreOffer{}, false
	}
	if core != "" && !emuCoreInstallSupported() && winName == "" && !special {
		return emuStoreOffer{}, false
	}
	if core != "" && winName == "" && !special {
		if why := emuGPUCoreNotHere(e, core); why != "" {
			return emuStoreOffer{}, false
		}
	}
	key := ""
	switch {
	case special:
		// Keep each setup tile separate: GameCube and Wii share Dolphin, and
		// merging them by core would drop one console.
		key = "emu:" + strings.ToLower(strings.TrimSpace(e.Name)) + ":" + strings.ToLower(strings.TrimSpace(e.Folder))
	case core != "":
		key = "core:" + core
	case winName != "":
		key = "win:" + strings.ToLower(winName) + ":" + strings.ToLower(strings.TrimSpace(e.Via))
	default:
		key = "emu:" + strings.ToLower(strings.TrimSpace(e.Name)) + ":" + strings.ToLower(strings.TrimSpace(e.Folder))
	}
	o := emuStoreOffer{
		Key:         key,
		Name:        emuTileDisplayName(e.Name),
		Platform:    emuStorePlatformFor(e, core, winName, special),
		Glyph:       e.Glyph,
		Core:        core,
		WinName:     winName,
		Entry:       e,
		Installed:   e.Status == emuAvailable || strings.TrimSpace(e.CorePath) != "",
		Update:      emuTileUpdateKnown(e),
		Installable: true,
	}
	if o.Glyph == "" {
		o.Glyph = emuGlyphFor(e.Name, core)
	}
	switch {
	case special:
		o.Source = "JukaHub's built-in installer"
		o.Subtitle = firstFamilyDetail(e.Detail)
		if o.Subtitle == "" {
			o.Subtitle = "JukaHub setup"
		}
	case core != "":
		display := coreConfigDisplayName(core)
		if emuStoreCoreRowName(e, core) {
			o.Name = display
			if system, _ := emuCoreInfo(core); system != "" {
				o.Subtitle = system + " · RetroArch core"
			} else {
				o.Subtitle = "RetroArch core"
			}
		} else if strings.EqualFold(o.Name, display) {
			o.Subtitle = "RetroArch core"
		} else {
			o.Subtitle = display + " core · RetroArch"
		}
		o.Source = "libretro buildbot"
	case winName != "":
		o.Source = "Official GitHub release of " + winName
		if strings.EqualFold(winName, "RetroArch") && emuUpstreamSpecIsBuildbot(winName) {
			o.Source = "libretro buildbot"
		}
		switch {
		case !o.Installed:
			o.Subtitle = "Windows emulator · official release"
		case e.Managed && e.Version != "":
			o.Subtitle = "Windows emulator · " + e.Version + " · managed by JukaHub"
		case e.Managed:
			o.Subtitle = "Windows emulator · managed by JukaHub"
		default:
			o.Subtitle = "Windows emulator · installed outside JukaHub"
		}
	}
	return o, true
}

// emuUpstreamSpecIsBuildbot reports whether a Windows spec comes from the
// libretro buildbot rather than GitHub.
func emuUpstreamSpecIsBuildbot(name string) bool {
	if spec, ok := emuWinSpecFor(name); ok {
		return spec.Buildbot
	}
	return false
}

// firstFamilyDetail keeps the first clause of a catalog detail, which is what
// fits a one-line row subtitle.
func firstFamilyDetail(detail string) string {
	detail = strings.TrimSpace(detail)
	for _, sep := range []string{" — ", " · ", " – "} {
		if i := strings.Index(detail, sep); i > 0 {
			return strings.TrimSpace(detail[:i])
		}
	}
	return detail
}

// emuStoreCatalog builds the storefront's offers from the Emulators page
// catalog. It is pure: tests feed it a synthetic catalog. Duplicate core rows
// are merged, preferring a console tile over a bare core row, and an installed
// copy anywhere marks the offer installed.
func emuStoreCatalog(entries []emuEntry) []emuStoreOffer {
	byKey := map[string]int{}
	out := make([]emuStoreOffer, 0, len(entries))
	for _, e := range entries {
		o, ok := emuStoreOfferFor(e)
		if !ok {
			continue
		}
		if i, exists := byKey[o.Key]; exists {
			old := out[i]
			mergedInstalled := old.Installed || o.Installed
			mergedUpdate := old.Update || o.Update
			// A console tile (\"Game Boy Advance\") reads better than the bare
			// core row (\"mgba\") for the same core.
			if o.Core != "" && emuStoreCoreRowName(old.Entry, old.Core) && !emuStoreCoreRowName(o.Entry, o.Core) {
				o.Installed, o.Update = mergedInstalled, mergedUpdate
				out[i] = o
			} else {
				out[i].Installed, out[i].Update = mergedInstalled, mergedUpdate
			}
			continue
		}
		byKey[o.Key] = len(out)
		out = append(out, o)
	}
	sort.SliceStable(out, func(i, j int) bool {
		pi, pj := out[i].Platform, out[j].Platform
		if pi != pj {
			// Generic buckets sit after the named consoles so the list opens on
			// real platforms.
			if pi == emuStorePlatformWindows {
				return false
			}
			if pj == emuStorePlatformWindows {
				return true
			}
			if pi == emuStorePlatformOtherCore {
				return false
			}
			if pj == emuStorePlatformOtherCore {
				return true
			}
			return strings.ToLower(pi) < strings.ToLower(pj)
		}
		return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name)
	})
	return out
}

// emuStorePlatforms lists the platforms offers carry, in catalog order.
func emuStorePlatforms(offers []emuStoreOffer) []string {
	var out []string
	seen := map[string]bool{}
	for _, o := range offers {
		if o.Platform == "" || seen[o.Platform] {
			continue
		}
		seen[o.Platform] = true
		out = append(out, o.Platform)
	}
	return out
}

// emuStoreFilter returns the offers matching a platform ("" = all) and a
// search query. The query folds punctuation, matches word prefixes, and also
// matches inside the compact text so \"mgba\" finds \"gba\".
func emuStoreFilter(offers []emuStoreOffer, platform, query string) []emuStoreOffer {
	q := newHomeSearchQuery(query)
	out := make([]emuStoreOffer, 0, len(offers))
	for _, o := range offers {
		if platform != "" && o.Platform != platform {
			continue
		}
		if !q.empty() {
			hay := homeSearchFold(strings.Join([]string{
				o.Name, o.Platform, o.Subtitle, o.Core, o.WinName, o.Source, o.Entry.Detail,
			}, " "))
			words := strings.Fields(hay)
			if !homeSearchWordsMatch(words, q.words) &&
				!strings.Contains(strings.ReplaceAll(hay, " ", ""), q.compact) {
				continue
			}
		}
		out = append(out, o)
	}
	return out
}

// emuStoreOfferPill is the right-hand pill a row shows for its live state.
func emuStoreOfferPill(o emuStoreOffer, installing string, queueState ...interface{}) (string, tbxTone) {
	queued := false
	if len(queueState) > 0 {
		switch v := queueState[0].(type) {
		case bool:
			queued = v
		case int:
			queued = v >= 0
		case int64:
			queued = v >= 0
		}
	}
	if !queued {
		if emuStoreQueueIndex(o.Key) >= 0 {
			queued = true
		}
	}
	if queued {
		return "Queued", tbxToneWarn
	}
	if installing != "" &&
		(strings.EqualFold(installing, o.Entry.Name) || strings.EqualFold(installing, o.Name)) {
		return "Installing…", tbxToneAccent
	}
	if o.Update {
		return "Update", tbxToneWarn
	}
	if o.Installed {
		return "Installed", tbxToneGood
	}
	return "Install", tbxToneAccent
}

// emuStoreCanInstall reports whether a press can download or update an offer.
func emuStoreCanInstall(o emuStoreOffer) bool {
	if !o.Installable {
		return false
	}
	if !o.Installed || o.Update {
		return true
	}
	// A Windows emulator JukaHub manages can always ask GitHub for its latest
	// release (the Emulators page's Update does the same).
	return IsWindows() && o.Entry.Managed && o.WinName != ""
}

// emuStoreState is the screen's state. Main thread only.
type emuStoreState struct {
	visit tbxVisit
	nav   tbxNav

	platform    string // "" = all
	query       string
	searchLabel string

	offers    []emuStoreOffer
	view      []emuStoreOffer
	platforms []string
	installed int
	updates   int
	note      string

	dirty       bool
	builtAt     time.Time
	builtBuilds int
}

var emuStore = emuStoreState{searchLabel: "Search", dirty: true, builtBuilds: -1}

// ── Scene ────────────────────────────────────────────────────────────────

func emuStoreEnsureScene(config *Config) {
	if config == nil {
		return
	}
	if sceneIndexExact(config, emuStoreSceneName) < 0 {
		config.Scenes = append(config.Scenes, SceneConfig{Name: emuStoreSceneName})
	}
	for i := range config.Scenes {
		if config.Scenes[i].Name == emuStoreSceneName {
			config.Scenes[i].Elements = nil
			config.Scenes[i].Layout = ""
		}
	}
}

// emuStoreOpen shows Get Emulators (Start menu, Home search, Emulators page).
func emuStoreOpen(config *Config) {
	if config == nil {
		config = appConfig
	}
	if config == nil {
		return
	}
	emuStoreEnsureScene(config)
	qs.open = false
	toolsPanel.open = false
	emuPanel.open = false
	emuStore.dirty = true
	emuStore.builtAt = time.Time{}
	emuStore.builtBuilds = -1
	tbxOpenScene(config, emuStoreSceneName)
}

func emuStoreOnScreen(config *Config) bool {
	return config != nil && currentSceneIndex >= 0 && currentSceneIndex < len(config.Scenes) &&
		config.Scenes[currentSceneIndex].Name == emuStoreSceneName
}

type emuStoreSceneModule struct{ sceneBase }

func (emuStoreSceneModule) render(r *sdl.Renderer, c *Config) bool {
	emuStoreRender(r, c)
	return true
}

func (emuStoreSceneModule) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	if e != nil && e.Type == sdl.KEYDOWN && !tbxSheetVisible(c) {
		switch e.Keysym.Sym {
		case sdl.K_SLASH, sdl.K_s, sdl.K_f:
			emuStoreOpenSearch()
			return true
		}
	}
	return tbxDispatch(c, tbxKeyAction(e), emuStoreAction)
}

func (emuStoreSceneModule) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return tbxDispatch(c, tbxPadAction(e), emuStoreAction)
}

func init() { registerScene(emuStoreSceneModule{sceneBase{name: emuStoreSceneName}}) }

// emuStoreEnter runs once per visit.
func emuStoreEnter() {
	emuStore.dirty = true
	emuStore.builtAt = time.Time{}
	// Update badges come from the same throttled background check the
	// Emulators page runs; the list draws at once and badges appear when it
	// answers.
	emuStartUpdateCheck(emuUpdateCheckInterval)
}

// emuStoreRefresh rebuilds the offers and the filtered view when something
// changed (catalog rebuild, edit, or one refresh interval).
func emuStoreRefresh(force bool) {
	builds := emuCatalogBuilds()
	if !force && !emuStore.dirty && builds == emuStore.builtBuilds && time.Since(emuStore.builtAt) < emuStoreRefreshEvery {
		return
	}
	emuStore.dirty = false
	emuStore.builtAt = time.Now()
	emuStore.builtBuilds = builds
	emuStore.offers = emuStoreCatalog(emulatorEntries())
	emuStore.platforms = emuStorePlatforms(emuStore.offers)
	if emuStore.platform != "" && !emuStoreHasPlatform(emuStore.platform) {
		emuStore.platform = ""
	}
	emuStore.view = emuStoreFilter(emuStore.offers, emuStore.platform, emuStore.query)
	emuStore.installed, emuStore.updates = 0, 0
	for _, o := range emuStore.offers {
		if o.Installed {
			emuStore.installed++
		}
		if o.Update {
			emuStore.updates++
		}
	}
	note := pluralizeCount(len(emuStore.view), "emulator", "emulators")
	if emuStore.platform != "" {
		note += " · " + emuStore.platform
	}
	if q := strings.TrimSpace(emuStore.query); q != "" {
		note += " · \"" + q + "\""
	}
	if emuStore.installed > 0 {
		note += " · " + strconv.Itoa(emuStore.installed) + " installed"
	}
	emuStore.note = note
}

func emuStoreHasPlatform(platform string) bool {
	for _, p := range emuStore.platforms {
		if p == platform {
			return true
		}
	}
	return false
}

// emuStoreOfferByKey finds an offer by its stable key.
func emuStoreOfferByKey(key string) *emuStoreOffer {
	for i := range emuStore.offers {
		if emuStore.offers[i].Key == key {
			return &emuStore.offers[i]
		}
	}
	return nil
}

// ── Filter and search ────────────────────────────────────────────────────

// emuStoreStepPlatform cycles the platform filter by dir (-1 previous, +1
// next), wrapping through \"All platforms\".
func emuStoreStepPlatform(dir int) {
	list := append([]string{""}, emuStore.platforms...)
	pos := 0
	for i, p := range list {
		if p == emuStore.platform {
			pos = i
			break
		}
	}
	pos = (pos + dir + len(list)) % len(list)
	if list[pos] == emuStore.platform {
		return
	}
	emuStore.platform = list[pos]
	emuStore.nav.scroll = 0
	emuStore.dirty = true
	PlayNavSound()
}

func emuStoreSetPlatform(platform string) {
	if platform != "" && platform != emuStore.platform && !emuStoreHasPlatform(platform) {
		return
	}
	if emuStore.platform == platform {
		return
	}
	emuStore.platform = platform
	emuStore.nav.scroll = 0
	emuStore.dirty = true
}

func emuStoreSetQuery(q string) {
	if q == emuStore.query {
		return
	}
	emuStore.query = q
	emuStore.searchLabel = "Search"
	if t := strings.TrimSpace(q); t != "" {
		emuStore.searchLabel = "Search: " + t
	}
	emuStore.nav.scroll = 0
	emuStore.dirty = true
}

// emuStoreOpenSearch opens the on-screen keyboard on the store's search.
func emuStoreOpenSearch() {
	chatInputActive = false
	unitInputActive = false
	vkTarget = emuStoreSearchVKTarget
	vkLayer = vkLayerLetters
	vkLayoutSig = ""
	keyboardPosY, keyboardPosX = 0, 0
	virtualKeyboardActive = true
	vkAnimStart = sdl.GetTicks64()
	sdl.StartTextInput()
	vkEnsureLayout()
	PlayActivateSound()
}

// ── Actions ──────────────────────────────────────────────────────────────

func emuStoreAction(config *Config, act tbxAction) bool {
	nav := &emuStore.nav
	switch act {
	case tbxActConfirm:
		if it, ok := nav.current(); ok && !it.disabled {
			PlayActivateSound()
			emuStoreActivate(config, it.id)
		}
		return true
	case tbxActX:
		emuStoreQuick(config, nav.focus)
		return true
	case tbxActY:
		PlayActivateSound()
		emuStoreOpenAbout(config)
		return true
	case tbxActPageUp:
		emuStoreStepPlatform(-1)
		return true
	case tbxActPageDown:
		emuStoreStepPlatform(1)
		return true
	case tbxActBack:
		return false
	}
	return tbxNavAction(nav, act)
}

func emuStoreActivate(config *Config, id string) {
	switch {
	case id == "platform":
		emuStoreStepPlatform(1)
	case id == "search":
		emuStoreOpenSearch()
	case id == "updall":
		emuStoreUpdateAll()
	case strings.HasPrefix(id, "offer:"):
		if o := emuStoreOfferByKey(strings.TrimPrefix(id, "offer:")); o != nil {
			emuStoreOpenOffer(config, *o)
		}
	}
}

// emuStoreQuick is X: install or update the highlighted offer without the
// details sheet, or clear the search when its chip has focus.
func emuStoreQuick(config *Config, id string) {
	if id == "search" {
		if emuStore.query != "" {
			emuStoreSetQuery("")
			PlayBackSound()
		}
		return
	}
	if !strings.HasPrefix(id, "offer:") {
		return
	}
	o := emuStoreOfferByKey(strings.TrimPrefix(id, "offer:"))
	if o == nil {
		return
	}
	if !emuStoreCanInstall(*o) {
		if o.Installed {
			PlayNavSound()
			ShowToast(o.Name+" is already installed", ToastKindInfo)
		}
		return
	}
	PlayActivateSound()
	emuStoreInstall(*o)
}

// emuStore install queue: X on several rows queues them; they run one at a
// time, each starting only after the previous install clears emuInstalling.
var emuStoreQueueMu sync.Mutex
var emuStoreQueue []string

var emuStoreDrainMu sync.Mutex
var emuStoreDraining bool

func emuStoreQueueLen() int {
	emuStoreQueueMu.Lock()
	defer emuStoreQueueMu.Unlock()
	return len(emuStoreQueue)
}

// emuStoreStatusText is the install queue's status for surfaces outside the
// Emulators page (Home tile, start menu): it names the install in progress and
// the queued count, or just the queued count, so both are visible at a glance.
func emuStoreStatusText() string {
	parts := []string{}
	if name := emuInstallingName(); name != "" {
		parts = append(parts, "Installing "+emuTileDisplayName(name)+"...")
	}
	if n := emuStoreQueueLen(); n > 0 {
		parts = append(parts, fmt.Sprintf("%d queued", n))
	}
	return strings.Join(parts, " - ")
}

// emuStoreStatusBadge is the compact start-menu badge form of the same status.
func emuStoreStatusBadge() string {
	installing := 0
	if emuInstallingName() != "" {
		installing = 1
	}
	queued := emuStoreQueueLen()
	switch {
	case installing > 0 && queued > 0:
		return fmt.Sprintf("%d installing - %d queued", installing, queued)
	case installing > 0:
		return "Installing"
	case queued > 0:
		return fmt.Sprintf("%d queued", queued)
	}
	return ""
}





func emuStoreQueueIndex(key string) int {
	emuStoreQueueMu.Lock()
	defer emuStoreQueueMu.Unlock()
	for i, k := range emuStoreQueue {
		if k == key {
			return i
		}
	}
	return -1
}

func emuStoreQueueRemove(key string) {
	emuStoreQueueMu.Lock()
	defer emuStoreQueueMu.Unlock()
	for i, k := range emuStoreQueue {
		if k == key {
			emuStoreQueue = append(emuStoreQueue[:i], emuStoreQueue[i+1:]...)
			homeTabsTouch()
			return
		}
	}
}

func emuStoreQueueEnqueue(o emuStoreOffer) {
	emuStoreQueueMu.Lock()
	for _, k := range emuStoreQueue {
		if k == o.Key {
			emuStoreQueueMu.Unlock()
			return
		}
	}
	emuStoreQueue = append(emuStoreQueue, o.Key)
	emuStoreQueueMu.Unlock()
	homeTabsTouch()
	emuStoreDrainStart()
}

func emuStoreDrainStart() {
	emuStoreDrainMu.Lock()
	if emuStoreDraining {
		emuStoreDrainMu.Unlock()
		return
	}
	emuStoreDraining = true
	emuStoreDrainMu.Unlock()
	go func() {
		defer func() {
			emuStoreDrainMu.Lock()
			emuStoreDraining = false
			emuStoreDrainMu.Unlock()
		}()
		for {
			for emuInstallingName() != "" {
				time.Sleep(500 * time.Millisecond)
			}
			emuStoreQueueMu.Lock()
			if len(emuStoreQueue) == 0 {
				emuStoreQueueMu.Unlock()
				return
			}
			key := emuStoreQueue[0]
			emuStoreQueue = emuStoreQueue[1:]
			emuStoreQueueMu.Unlock()
			o := emuStoreOfferByKey(key)
			if o == nil {
				continue
			}
			startEmulatorInstall(o.Entry)
			// wait for the install to register as running
			for i := 0; i < 50 && emuInstallingName() == ""; i++ {
				time.Sleep(100 * time.Millisecond)
			}
		}
	}()
}

// emuStoreInstall starts the existing installer for one offer. Every source is
// the Emulators page's own allowlisted source: buildbot cores, official
// Windows releases, or JukaHub's built-in setup installers.
func emuStoreInstall(o emuStoreOffer) {
	if !emuStoreCanInstall(o) {
		return
	}
	if cur := emuInstallingName(); cur != "" &&
		(strings.EqualFold(cur, o.Entry.Name) || strings.EqualFold(cur, o.Name)) {
		ShowToast(o.Name+" is already installing", ToastKindInfo)
		return
	}
	if idx := emuStoreQueueIndex(o.Key); idx >= 0 {
		ShowToast(o.Name+" is already queued", ToastKindInfo)
		return
	}
	// If another install is running, queue this one instead of starting a
	// second download over it.
	if emuInstallingName() != "" {
		emuStoreQueueEnqueue(o)
		ShowToast(o.Name+" queued", ToastKindInfo)
		return
	}
	// startEmulatorInstall checks the network, the shared patch lock, free
	// space, checksums and activation, and reports progress through the
	// install bar and a result toast.
	startEmulatorInstall(o.Entry)
}

func emuStoreUpdateAll() {
	if emuStore.updates == 0 {
		PlayNavSound()
		ShowToast("No emulator updates found — use Update all to check again", ToastKindInfo)
		return
	}
	PlayActivateSound()
	// The Emulators page's L1 action updates every installed emulator and
	// core, and reports through the same install bar.
	startEmulatorUpdateInstalled()
}

// emuStoreOpenOffer opens the details sheet for one offer.
func emuStoreOpenOffer(config *Config, o emuStoreOffer) {
	var b strings.Builder
	state := "Not installed"
	switch {
	case o.Installed && o.Update:
		state = "Installed · update available"
	case o.Installed:
		state = "Installed"
	case o.Update:
		state = "Update available"
	}
	b.WriteString("## Status\n" + state + " · " + o.Platform + "\n\n")
	b.WriteString("## Source\n" + o.Source + "\n\n")
	if o.Subtitle != "" {
		b.WriteString("## About\n" + o.Subtitle + "\n\n")
	}
	if detail := strings.TrimSpace(o.Entry.Detail); detail != "" && !strings.EqualFold(detail, o.Subtitle) {
		b.WriteString("## Details\n" + detail + "\n\n")
	}
	if o.Core != "" {
		b.WriteString("## How it installs\nJukaHub downloads the core and activates it in RetroArch")
		if o.WinName != "" {
			b.WriteString(" (RetroArch's portable Windows build is installed first when it is missing)")
		} else if !IsWindows() {
			b.WriteString(" (if RetroArch is missing from the card, JukaHub installs it first)")
		}
		b.WriteString(".\n")
	} else {
		b.WriteString("## How it installs\nJukaHub downloads the official build and installs it in one step. Progress shows in the install bar.\n")
	}
	buttons := []tbxSheetButton{{label: "Close"}}
	if emuStoreCanInstall(o) {
		label := "Install"
		if o.Installed {
			label = "Update"
		}
		buttons = append(buttons, tbxSheetButton{label: label, primary: true, run: func() { emuStoreInstall(o) }})
	} else if o.Installed {
		buttons = append(buttons, tbxSheetButton{label: "Open Emulators", run: func() { openEmulatorPanel() }})
	}
	tbxOpenSheet(config, tbxSheetSpec{
		token: "emustore-offer-" + o.Key, title: o.Name, subtitle: o.Platform,
		icon: o.Glyph, body: b.String(), buttons: buttons, focus: len(buttons) - 1,
	})
}

// emuStoreOpenAbout is Y: where the downloads come from and what this screen
// never downloads.
func emuStoreOpenAbout(config *Config) {
	body := "## Trusted sources\n" +
		"• RetroArch cores come from the libretro buildbot.\n" +
		"• Windows emulators come from each project's official GitHub releases.\n" +
		"• Dolphin, ARMSX2, Xbox and the other handheld setups use JukaHub's own installers.\n\n" +
		"## No games here\nThis screen downloads emulators and cores only. It never downloads games or ROMs.\n\n" +
		"## Installs\nProgress and cancel are in the install bar. Installed markers and update badges refresh here when a download finishes or the background check answers."
	buttons := []tbxSheetButton{{label: "Close"}}
	if emuStore.updates > 0 {
		buttons = append(buttons, tbxSheetButton{label: "Update all", primary: true, run: emuStoreUpdateAll})
	}
	tbxOpenSheet(config, tbxSheetSpec{
		token: "emustore-about", title: "Emulator downloads", subtitle: "Trusted sources and one-press installs",
		icon: emuStoreGlyph, body: body, buttons: buttons, focus: len(buttons) - 1,
	})
}

// ── Click and wheel routing ──────────────────────────────────────────────

// emuStoreSceneClick routes a click or tap: the sheet first, then the chips
// and rows. A miss is left for the bars.
func emuStoreSceneClick(mx, my int32, config *Config) bool {
	if !emuStoreOnScreen(config) {
		return false
	}
	if tbxSheetVisible(config) {
		tbxSheetMouse(mx, my)
		return true
	}
	it, ok := emuStore.nav.hit(mx, my)
	if !ok {
		return false
	}
	emuStore.nav.focus = it.id
	if !it.disabled {
		PlayActivateSound()
		emuStoreActivate(config, it.id)
	}
	return true
}

// emuStoreSceneWheel scrolls the store or the open sheet.
func emuStoreSceneWheel(config *Config, y int32) bool {
	if y == 0 || !emuStoreOnScreen(config) {
		return false
	}
	if tbxSheetVisible(config) {
		if y > 0 {
			tbxSheetAction(tbxActUp)
		} else {
			tbxSheetAction(tbxActDown)
		}
		return true
	}
	emuStore.nav.scrollBy(-y * 48)
	return true
}
