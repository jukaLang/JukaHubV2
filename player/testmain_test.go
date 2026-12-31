package main

import (
	"os"
	"path/filepath"
	"testing"
)

// TestMain disables the debounced user-config writer for the whole test binary.
// Loading the shipped jukaconfig.json schedules a save; without this, running
// the suite rewrote jukauser.json and jukauser.json.bak in the checkout a
// second after a test finished. Direct saves (saveUserConfig) still work, and
// TestDebouncedUserConfigSaveStaysInScheduledDir turns the writer back on for
// its own check.
func TestMain(m *testing.M) {
	userConfigWritesEnabled = false
	// The Wi-Fi suite stubs wpa_cli output, so it must be answered by the
	// supplicant backend even on a Windows machine that has netsh. The Windows
	// backend's own tests call the winWifi* functions directly.
	wifiPOSIXForced = true
	// Keep the browser's per-site filter exceptions away from the developer's
	// real data directory: page loads in the suite consult that list.
	dir, err := os.MkdirTemp("", "jukahub-browser-block")
	if err == nil {
		browserAdBlockSitesPath = func() string { return filepath.Join(dir, "browser-block.json") }
		resetBrowserAdBlockSitesForTest()
		// HTTP cache disk storage must not touch the developer's real cache.
		httpCacheDiskDirOverride = filepath.Join(dir, "httpcache")
		// Videos played to the end are remembered for the content block's
		// Hide watched switch; the suite's playback must not reach the real
		// list on the developer's card.
		contentBlockWatchedPath = func() string { return filepath.Join(dir, "watched-videos.json") }
	}
	// Same reason for the cookie jar: it is written to the data directory now,
	// and a page load in the suite must not touch the real card.
	cookieDir, cookieErr := os.MkdirTemp("", "jukahub-browser-cookies")
	if cookieErr == nil {
		browserCookiesPath = func() string { return filepath.Join(cookieDir, "browser-cookies.json") }
		browserResetCookies()
	}
	// The on-screen keyboard learns typed words into the data directory too;
	// the suite's typing must not reach the real store.
	if err == nil {
		vkLearnedPath = func() string { return filepath.Join(dir, "vk-words.json") }
		// Play time by game and day (playtime_periods.go) is saved with playtime.
		playtimePeriodsTestPath = filepath.Join(dir, playtimePeriodsFileName)
	}
	// The Emulators pages start a background buildbot/GitHub check when they
	// open, and Windows installs land in the real Emulators folder: neither
	// belongs in the suite, which swaps those URLs and folders per test.
	emuUpdateChecksEnabled = false
	// After-game recovery and the Windows launch auto-install download and
	// replace emulators: the suite never lets them reach the network or the
	// developer's real install folders.
	emulatorAutoRecoveryEnabled = false
	// The YouTube client table's daily check reaches a release and the shared
	// cache; the suite calls its parsing and fetch functions directly instead.
	ytClientTableOff = true
	// The chat's sender loop would connect to Discord and Groq from the suite
	// whenever a test opens the Chat scene; its tests drive chatSyncStep.
	chatSyncEnabled = false
	emuDir, emuErr := os.MkdirTemp("", "jukahub-emulators")
	if emuErr == nil {
		emuWinRootsOverride = []string{emuDir}
	}
	// The Downloads library (dl_library.go) scans and indexes the download
	// folder in the background whenever Media or Favorites opens; the suite
	// must never read or write the real one.
	dlDir, dlErr := os.MkdirTemp("", "jukahub-downloads")
	if dlErr == nil {
		downloadsRootOverride = dlDir
	}
	// A game's page keeps its data (games.json, the libretro lists) and the ROM
	// manager its undo journal in the data directory: the suite uses a
	// temporary one, writes it synchronously and never looks a game up online.
	gmetaDir, gmetaErr := os.MkdirTemp("", "jukahub-gamemeta")
	if gmetaErr == nil {
		gmetaStorePath = func() string { return filepath.Join(gmetaDir, "games.json") }
		// Playtime has its own files (playtime_store.go): never the real ones.
		playtimeStorePath = func() string { return filepath.Join(gmetaDir, playtimeFileName) }
		playtimeSessionsPath = func() string { return filepath.Join(gmetaDir, playtimeSessionsFileName) }
		gmetaDatDir = func() string { return filepath.Join(gmetaDir, "libretro") }
		rommJournalPath = func() string { return filepath.Join(gmetaDir, "rom-journal.json") }
		// Core replacements in the suite note their builds (corebuilds_history.go).
		coreHistoryPathFn = func() string { return filepath.Join(gmetaDir, "core-history.json") }
	}
	gmetaSyncWrites = true
	gmetaCelebrations = false
	gmetaLookupEnabled = false
	gmetaBackgroundLoads = false
	rommScanEnabled = false
	// The APK Store never walks the real card or fetches its catalogue online
	// from a test (apkstore.go).
	apkStoreScanEnabled = false
	// Opening the PS Remote Play panel installs missing helpers from GitHub
	// where Remote Play runs (linux/arm64); the suite never does, on any host.
	// The installer's own tests switch it back on (psremote_helpers_install_test.go).
	psHelperSupportedFn = func() bool { return false }
	// Subtitles: CC outlives a stopped video, so the suite must never fetch
	// for real or write the real subtitle cache (testhelpers_test.go).
	subtitlesCleanup := subtitlesIsolateForTests()
	code := m.Run()
	subtitlesCleanup()
	// Core replacements queue their history writes (corebuilds_history.go);
	// they land before the folder goes, so none can recreate it afterwards.
	coreHistoryFlush()
	if gmetaErr == nil {
		os.RemoveAll(gmetaDir)
	}
	if dlErr == nil {
		os.RemoveAll(dlDir)
	}
	if emuErr == nil {
		os.RemoveAll(emuDir)
	}
	if err == nil {
		os.RemoveAll(dir)
	}
	if cookieErr == nil {
		os.RemoveAll(cookieDir)
	}
	os.Exit(code)
}
