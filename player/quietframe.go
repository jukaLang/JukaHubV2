package main

// quietframe.go — PERF-12: the still-frame cache also covers the Games library
// and the Downloads panel.
//
// Home already kept its last quiet frame in a texture (homeidleframe.go). The
// other two list screens kept drawing their whole page for the one-second
// safety redraw: Downloads copied its queues and built fresh row slices, and
// the library rebuilt its console list, every time. Left alone they are
// pictures that do not change either.
//
// A quiet overlay frame is reused only while its own state is unchanged and
// nothing on it is moving: no scan, cover fetch, cover decode, snap preview,
// active download, storage refresh, toast, animation or open sheet. The key
// below holds every field the screen prints that can change without a press;
// the shared cache in homeidleframe.go compares it and drops the texture when
// it moves. Input still marks the frame dirty first, so a press always draws
// at once.
//
// The quiet checks run on the cache-hit path, which the backlog's allocation
// probe measures: they take locks, copy plain values and hash strings in
// place, and allocate nothing.

import (
	"strings"
	"time"
)

// quietScreenKind names the screen a still frame belongs to.
type quietScreenKind uint8

const (
	quietScreenNone quietScreenKind = iota
	quietScreenHome
	quietScreenLibrary
	quietScreenDownloads
)

// quietOverlayKey is what must not change for a Library or Downloads frame to
// be reused. Every field is comparable, so the comparison is free.
type quietOverlayKey struct {
	kind   quietScreenKind
	minute int

	// Games library.
	libFocus     int
	libSystem    int
	libCursor    int
	libScroll    int
	libSysScroll int
	libGridCols  int
	libScanning  bool
	libScanGen   uint64
	libTotal     int
	libWithArt   int
	libSystems   int
	libRecents   int
	libQuery     string
	libTag       string
	libArtSeen   uint64
	libArtFetch  uint64
	// The parts of the grid that change off the render thread without a press:
	// the view store (hidden games, layout, sort), Home's library and
	// collection stores, the automatic-collection switches, tag metadata and
	// load state, the automatic-collection store's load state and revision,
	// and the clip census. The systems cache keys on the collection and
	// metadata parts; this key adds the view store and the census.
	libViewLoaded     bool
	libShowHidden     bool
	libLayout         string
	libSort           string
	libColLoaded      bool
	libColGen         uint64
	libHomeReady      bool
	libHomeGen        uint64
	libAutoMask       uint32
	libAutoCollLoaded bool
	libAutoCollRev    uint64
	libGmetaRev       uint64
	libGmetaLoaded    bool
	libKid            bool
	libSnapKnown      bool
	libSnapWithClip   int
	libSnapGames      int

	// Downloads panel.
	dlTab          downloadTab
	dlCursor       int
	dlScroll       int32
	dlRows         int
	dlQueueHash    uint64
	dlQueueCount   int
	dlPaused       bool
	dlBrowserHash  uint64
	dlBrowserCount int
	dlLibGen       uint64
	dlStorage      downloadStorage
}

// quietOverlay tracks how long the open Library or Downloads screen has been
// unchanged. Main thread only; the cache copy and capture both run there.
var quietOverlay struct {
	armed bool
	kind  quietScreenKind
	key   quietOverlayKey
	since time.Time
}

// quietFrameScreen reports which still screen the current frame belongs to,
// or quietScreenNone when it must be drawn in full. Main thread.
func quietFrameScreen(config *Config, now time.Time) quietScreenKind {
	if config == nil {
		return quietScreenNone
	}
	if stillQuiet(config, now) {
		quietOverlay.armed = false
		return quietScreenHome
	}
	return quietOverlayScreen(config, now)
}

// quietOverlayScreen is quietFrameScreen for the modal overlays: the Games
// library or Downloads, once the same picture has stayed put for stillLingerMS.
func quietOverlayScreen(config *Config, now time.Time) quietScreenKind {
	if quietFrameBlocked(now) {
		quietOverlay.armed = false
		return quietScreenNone
	}
	var key quietOverlayKey
	kind := quietScreenNone
	switch {
	case modalPanelOnlyLibrary():
		if !libraryQuietReady(config) {
			quietOverlay.armed = false
			return quietScreenNone
		}
		key, kind = libraryQuietKey(config, now), quietScreenLibrary
	case modalPanelOnlyDownloads():
		var ready bool
		key, ready = downloadsQuietKey(now)
		if !ready {
			quietOverlay.armed = false
			return quietScreenNone
		}
		kind = quietScreenDownloads
	default:
		quietOverlay.armed = false
		return quietScreenNone
	}
	if !quietOverlay.armed || quietOverlay.kind != kind || quietOverlay.key != key {
		quietOverlay.armed, quietOverlay.kind, quietOverlay.key, quietOverlay.since = true, kind, key, now
		return quietScreenNone
	}
	if now.Sub(quietOverlay.since) < stillLingerMS*time.Millisecond {
		return quietScreenNone
	}
	return kind
}

// quietFrameBlocked reports something moving or appearing over the screen that
// a reused texture would hide. No allocation: it runs on the copy path.
func quietFrameBlocked(now time.Time) bool {
	switch {
	case still.animating, uiAnimating(), transitionPhase != "none", html5GameActive(),
		ambientIsActive(), ss.active, voiceOrbActive(), saverToastShowing(),
		toastOnScreen(toastNow()), volumeHUDVisible(), powerKeyCardRequested.Load(),
		installBarProgressing(), activityBusyActive(now), fnHUDVisible():
		return true
	case onboarding.active, tbxSheet.open, recoveryCard.open, virtualKeyboardActive, kbPanel.open:
		return true
	case quickMusicPlaying(), castIsEnabled(), vncSrv.Running():
		return true
	case companionScreenPending(), castUIFrameDue(now), screenshotRequested:
		return true
	case playerPhase() == "playing":
		return true
	}
	if frameRateCtrl != nil {
		if video, moving := frameRateCtrl.stillBlockers(); video || moving {
			return true
		}
		if frameRateCtrl.GameActive() {
			return true
		}
	}
	// Anything that asked for a frame while this one was drawn is animating
	// (requestFrameEvery, adaptive.go).
	if frameWant.frame == frameCount && frameWant.ms > 0 {
		return true
	}
	return false
}

// libraryQuietReady reports the Games library has nothing left to animate or
// load. A console's page keeps its live drawing while video snaps are on,
// because the focused clip is a moving picture.
func libraryQuietReady(config *Config) bool {
	if gameLib.scanning || artworkFetchRunning() || libraryArtDecodeBusy() || snapPreviewActive() {
		return false
	}
	if gameLibMenu.open || gameOptsUI.open || gameRandomUI.open || hiddenItemsUI.open || playNextUI.open || gmetaSheetOpen() {
		return false
	}
	if gameLib.focus != 0 && snapPreviewEnabled(config) {
		return false
	}
	return true
}

// libraryQuietKey reads the Games library's visible state. Main thread; it
// only reads plain fields and locks, so it allocates nothing.
func libraryQuietKey(config *Config, now time.Time) quietOverlayKey {
	view := libraryViewQuiet()
	colGen, colLoaded := homeTabsColGenQuiet()
	gmetaRevValue, gmetaLoaded := gmetaQuietState()
	autoLoaded, autoRev := autoCollQuietState()
	withClip, snapGames, snapKnown := snapClipCount()
	return quietOverlayKey{
		kind:              quietScreenLibrary,
		minute:            now.Minute(),
		libFocus:          gameLib.focus,
		libSystem:         gameLib.system,
		libCursor:         gameLib.cursor,
		libScroll:         gameLib.scroll,
		libSysScroll:      gameLib.sysScroll,
		libGridCols:       gameLib.gridCols,
		libScanning:       gameLib.scanning,
		libScanGen:        gameLib.scanGen,
		libTotal:          gameLib.lib.Total,
		libWithArt:        gameLib.lib.WithArt,
		libSystems:        len(gameLib.lib.Systems),
		libRecents:        len(gameLib.recents),
		libQuery:          gameLib.query,
		libTag:            gmetaFilterTag(),
		libArtSeen:        gameLib.artSeen,
		libArtFetch:       artworkFetchGeneration(),
		libViewLoaded:     view.loaded,
		libShowHidden:     view.showHidden,
		libLayout:         view.layout,
		libSort:           view.sort,
		libColLoaded:      colLoaded,
		libColGen:         colGen,
		libHomeReady:      homeTabsLib.ready,
		libHomeGen:        homeTabsLib.gen,
		libAutoMask:       autoCollMaskQuiet(config),
		libAutoCollLoaded: autoLoaded,
		libAutoCollRev:    autoRev,
		libGmetaRev:       gmetaRevValue,
		libGmetaLoaded:    gmetaLoaded,
		libKid:            uiModeLevel.Load() == 2,
		libSnapKnown:      snapKnown,
		libSnapWithClip:   withClip,
		libSnapGames:      snapGames,
	}
}

// libraryViewQuietState reads the library view store without loading it from
// disk (the draw has already loaded it before a frame can be cached).
type libraryViewQuietState struct {
	loaded     bool
	showHidden bool
	layout     string
	sort       string
}

func libraryViewQuiet() libraryViewQuietState {
	libraryViewStore.mu.Lock()
	defer libraryViewStore.mu.Unlock()
	if !libraryViewStore.loaded {
		return libraryViewQuietState{}
	}
	return libraryViewQuietState{
		loaded:     true,
		showHidden: libraryViewStore.data.ShowHidden,
		layout:     libraryViewStore.data.Layout,
		sort:       libraryViewStore.data.Sort,
	}
}

// homeTabsColGenQuiet reads Home's collection store generation without
// loading the file.
func homeTabsColGenQuiet() (gen uint64, loaded bool) {
	homeTabsColStore.mu.Lock()
	defer homeTabsColStore.mu.Unlock()
	return homeTabsColStore.gen, homeTabsColStore.loaded
}

// gmetaQuietState reads the game metadata store's change counter and whether
// its first load landed, without loading it.
func gmetaQuietState() (rev uint64, loaded bool) {
	gmetaStore.mu.Lock()
	defer gmetaStore.mu.Unlock()
	return gmetaStore.rev, gmetaStore.loaded
}

// autoCollQuietState reads the automatic-collection store's load state and
// change counter without loading it.
func autoCollQuietState() (loaded bool, rev uint64) {
	autoCollStore.mu.Lock()
	defer autoCollStore.mu.Unlock()
	return autoCollStore.loaded, autoCollStore.rev
}

// autoCollMaskQuiet is autoCollEnabled as a comparable bit mask, parsed
// without allocating. The automatic-collection switches gate the collection
// rows in the Games library's grid.
func autoCollMaskQuiet(c *Config) uint32 {
	var raw any
	ok := false
	if c != nil && c.Variables.Custom != nil {
		raw, ok = c.Variables.Custom[autoCollSettingKey]
	}
	if !ok {
		var mask uint32
		for i, s := range autoCollSwitches {
			if s.on {
				mask |= 1 << uint(i)
			}
		}
		return mask
	}
	s, isString := raw.(string)
	if !isString {
		return 0
	}
	var mask uint32
	for len(s) > 0 {
		part := s
		if comma := strings.IndexByte(s, ','); comma >= 0 {
			part, s = s[:comma], s[comma+1:]
		} else {
			s = ""
		}
		part = strings.TrimSpace(part)
		for i := range autoCollSwitches {
			if strings.EqualFold(part, autoCollSwitches[i].name) {
				mask |= 1 << uint(i)
			}
		}
	}
	return mask
}

// downloadsQuietKey reads the Downloads panel's visible state and reports
// whether it is at rest: no library load, no active transfer, and a current
// storage reading. Main thread; allocates nothing.
func downloadsQuietKey(now time.Time) (quietOverlayKey, bool) {
	key := quietOverlayKey{
		kind:     quietScreenDownloads,
		minute:   now.Minute(),
		dlTab:    dlPanel.tab,
		dlCursor: dlPanel.cursor,
		dlScroll: dlPanel.scroll,
		dlRows:   len(dlPanel.rows),
	}
	if dlLibraryBusy() {
		return key, false
	}
	key.dlLibGen = dlLibraryGen()
	qHash, qN, qActive, qPaused := downloadsQuietReading()
	if qActive {
		return key, false
	}
	bHash, bN, bActive := browserDownloadsQuietReading()
	if bActive {
		return key, false
	}
	stats, fresh := downloadStorageQuiet()
	if !fresh {
		return key, false
	}
	key.dlQueueHash, key.dlQueueCount, key.dlPaused = qHash, qN, qPaused
	key.dlBrowserHash, key.dlBrowserCount = bHash, bN
	key.dlStorage = stats
	return key, true
}

// quietMix folds one value into an FNV-1a hash.
func quietMix(h, v uint64) uint64 {
	h ^= v
	return h * 1099511628211
}

// quietHashString folds a string into an FNV-1a hash without allocating.
func quietHashString(h uint64, s string) uint64 {
	for i := 0; i < len(s); i++ {
		h = quietMix(h, uint64(s[i]))
	}
	return quietMix(h, 0xff)
}

// quietHashInt folds a signed count into an FNV-1a hash.
func quietHashInt(h uint64, v int64) uint64 {
	return quietMix(h, uint64(v))
}

// downloadsQuietReading packs the media queue into a comparable summary: every
// row field the panel prints, hashed in place. No copy, no allocation.
func downloadsQuietReading() (hash uint64, count int, active, paused bool) {
	downloads.mu.Lock()
	defer downloads.mu.Unlock()
	paused = downloads.paused
	h := uint64(1469598103934665603)
	for _, it := range downloads.items {
		if it == nil {
			continue
		}
		count++
		if it.Status == downloadActive {
			active = true
		}
		h = quietMix(h, uint64(it.ID))
		h = quietMix(h, uint64(it.Status))
		h = quietMix(h, uint64(it.Kind))
		if it.Paused {
			h = quietMix(h, 1)
		} else {
			h = quietMix(h, 0)
		}
		h = quietHashInt(h, it.Done)
		h = quietHashInt(h, it.Total)
		h = quietHashString(h, it.Title)
		h = quietHashString(h, it.Source)
		h = quietHashString(h, it.Err)
		h = quietHashString(h, it.Path)
		h = quietHashString(h, it.libraryID)
	}
	return h, count, active, paused
}

// browserDownloadsQuietReading is downloadsQuietReading for the browser's own
// save queue, which the panel merges with the media queue.
func browserDownloadsQuietReading() (hash uint64, count int, active bool) {
	browserDownloads.mu.Lock()
	defer browserDownloads.mu.Unlock()
	h := uint64(1469598103934665603)
	for _, it := range browserDownloads.items {
		if it == nil {
			continue
		}
		count++
		if it.Status == downloadActive {
			active = true
		}
		h = quietMix(h, uint64(it.ID))
		h = quietMix(h, uint64(it.Status))
		h = quietHashInt(h, it.Done)
		h = quietHashInt(h, it.Total)
		h = quietHashString(h, it.Title)
		h = quietHashString(h, it.Source)
		h = quietHashString(h, it.Err)
		h = quietHashString(h, it.Path)
	}
	return h, count, active
}

// downloadStorageQuiet returns the cached card reading while it is current and
// no background walk is running.
func downloadStorageQuiet() (downloadStorage, bool) {
	downloadStorageCache.mu.Lock()
	defer downloadStorageCache.mu.Unlock()
	if downloadStorageCache.busy || downloadStorageCache.at.IsZero() ||
		time.Since(downloadStorageCache.at) >= downloadStorageRefresh {
		return downloadStorageCache.stats, false
	}
	return downloadStorageCache.stats, true
}

// dlLibraryBusy reports the saved-files list is still loading for the first
// time. A refresh keeps the old list on screen; its new generation is in the
// key and drops the cached frame when it lands.
func dlLibraryBusy() bool {
	dlLibrary.mu.Lock()
	defer dlLibrary.mu.Unlock()
	return dlLibrary.loading && !dlLibrary.loaded
}

// libraryArtDecodeBusy reports a focused cover decode is running or its
// picture is waiting for its texture upload on the render thread.
func libraryArtDecodeBusy() bool {
	libraryArtDecode.mu.Lock()
	defer libraryArtDecode.mu.Unlock()
	return libraryArtDecode.pending || libraryArtDecode.done != nil
}

// snapPreviewActive reports a video snap decoder is armed or playing.
func snapPreviewActive() bool {
	snapState.mu.Lock()
	defer snapState.mu.Unlock()
	return snapState.starting || snapState.playing
}
