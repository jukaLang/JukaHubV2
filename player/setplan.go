package main

// setplan.go — where every Settings row lives: the rail's order, each page's
// headings, and the rows under them.
//
// This file is the one place that says where a setting is found. The rows are
// made in setBuildSections and the helpers it calls, in whatever section they
// were written for; setApplyPlan (setessentials.go) puts them here. A comment
// elsewhere that names a row's page ("Settings → Games & emulators → Heat
// limit") may be older than its move; this plan is what the user sees.
//
// To place a new row, add its id to a group. A row left out of the plan still
// shows: beside the row it was built after, under the same heading.
//
// The pages, and what changed when the plan was written:
//
//   - General took Date & time (it was folded in before), "Start in" from
//     Power & battery (it is a start-up choice) and "Notifications during
//     videos" from Media & playback, so the notification rows are one group.
//   - Display is the screen only; its copies of three Stick lights rows are
//     gone (Stick lights has its own page).
//   - Theme & look lost its copies of the Accessibility switches; Reduce
//     motion lives in Accessibility, and Animations: Off is the same switch.
//     It took "Hide emulators without games", which is about Home's tabs.
//   - Controls took Swap A and B / Swap X and Y from Games & emulators and
//     the on-screen keyboard's row.
//   - Games & emulators keeps the library, art, saves, the emulators
//     themselves and RetroAchievements (once a page of five rows), and took
//     the two "Battery in games" rows from Power & battery.
//   - Emulation took the GameCube & Wii, PlayStation 2 and Xbox rows and the
//     Video filter.
//   - Performance is new: the processor, memory and heat rows that sat in the
//     middle of Games & emulators, and the GPU boost from Power & battery.
//   - Privacy & data took Kid & Kiosk mode, beside the startup lock.
//   - About is in groups: the device, updates, storage, backup and help; it
//     took "Files start folder" from General.
//
// A heading is a catalogue string like any label (i18n/*.json): prefer a
// phrase to a bare word a film or a folder could be called ("Heat & fan",
// "Home screen"), because content drawn with the translating text call would
// be translated with it.

// The rail's clusters (setSection.Cluster): the rail draws a hairline where
// one ends and the next begins.
const (
	setClusterDevice = iota // General, Network, Display, Sound, Power
	setClusterLook          // Theme & look, Accessibility, Controls, Stick lights
	setClusterPlay          // Games & emulators, Emulation, Performance
	setClusterApps          // Media, Browser, Voice & AI
	setClusterSystem        // Privacy, Plugins, JukaHub OS, Developer, About
)

// setPerformanceSection is the id of the Performance page, which the plan
// makes from rows built for Games & emulators and Power & battery.
const setPerformanceSection = "performance"

// setRetiredRows are built rows the rail leaves out, as "section/row" with the
// section the row was built in. Each is a second copy of a setting that keeps
// its own page, or a line that set nothing; none takes a setting away.
// Deleting a line here puts its row back.
var setRetiredRows = map[string]bool{
	// About → Updates has the same check, with the channel beside it.
	"general/generalUpdatesCheck": true,
	// Copies of the Stick lights page's rows under other ids.
	"screen/displayLed":           true,
	"screen/displayLedBrightness": true,
	"screen/displayLedMore":       true,
	// Accessibility has these three, and is the whole panel as a page, so
	// the door to the panel is not needed either.
	"display/contrast":           true,
	"display/reduceTransparency": true,
	"display/increaseContrast":   true,
	"display/a11y":               true,
	// Accessibility → Key repeat is the same value with more stops.
	"keyboard/slowRepeat": true,
	// The same three rows are built for Games & emulators; Performance shows
	// those.
	"power/cpuFrequency":     true,
	"power/cpuFrequencyUse":  true,
	"power/cpuFrequencyIdle": true,
	// "ffmpeg · built in, nothing to install" and a count of known sites:
	// read-outs that set nothing. The Video sites heading says what the
	// three rows under it are for.
	"media/decoder":    true,
	"media/videoSites": true,
	// "windows · amd64": the bug report carries it, and About JukaHub shows
	// the build.
	"about/system": true,
	// Not a setting; Home's tip has its own way to be dismissed, and Show
	// tips turns them off.
	"about/homeTipHide": true,
}

// setRowsHiddenWhenOff are rows shown only while they can be used, as
// "section/row" with the section the row ends up in: each is greyed out by one
// switch a line or two above it, and with that switch off it only repeated
// "Turn … on to use it".
var setRowsHiddenWhenOff = map[string]bool{
	"general/weatherUnit":       true,
	"general/weatherLocation":   true,
	"general/autostartSkipMenu": true,
	"sound/uiSoundLevel":        true,
	"sound/notifSound":          true,
	"sound/notifVolume":         true,
	"sound/trophySound":         true,
	"sound/bgMusicSource":       true,
	"sound/bgMusicVolume":       true,
	"sound/vibrationLevel":      true,
	"display/timeThemeDay":      true,
	"display/timeThemeDayAt":    true,
	"display/timeThemeNight":    true,
	"display/timeThemeNightAt":  true,
	"network/nearbyShare":       true,
	"network/hoffOffers":        true,
	"network/hoffSettings":      true,
}

// setPlan is the rail, top to bottom.
func setPlan() []setPlanSection {
	return []setPlanSection{
		// ── This device ──────────────────────────────────────────────────
		{
			ID: "general", Cluster: setClusterDevice,
			Subtitle: "You, language, the clock, your AI key and the weather",
			Groups: []setPlanGroup{
				{"About you", []string{"name", "profiles", "uiLanguage", "trophies"}},
				{"Juka AI", []string{"aiProvider", "aiKey", "aiModel", "aiTest", "aiIcon"}},
				{"Date & time", []string{
					"datetime/netTime", "datetime/clockSource", "datetime/setTime", "datetime/timezone",
					"datetime/clock12", "datetime/dateFormat", "datetime/clockLastSet",
				}},
				{"Weather", []string{"weather", "weatherUnit", "weatherLocation"}},
				{"Notifications", []string{"notifQuietHours", "notifWhilePlaying", "chatNotifyInGame", "media/notifyDuringVideo"}},
				{"Startup", []string{
					"autostart", "autostartSkipMenu", "power/startIn", "startupAnimation", "bootStyle",
					"bootPreview", "bootLogo", "silentBoot",
				}},
			},
		},
		{
			ID: "network", Cluster: setClusterDevice,
			Groups: []setPlanGroup{
				{"Connections", []string{"wifi", "bluetooth", "btdevices", "airplane", "hotspot"}},
				{"VPN & DNS", []string{
					"vpn", "vpnProfile", "vpnRoute", "vpnStatus", "tailscale", "dns", "dnsCustom", "dnsFastest",
				}},
				{"Phone & accounts", []string{"companion", "companionAddress", "mailcal"}},
				{"Your devices", []string{
					"syncHub", "peerDevices", "peerName", "peerPaired", "nearbyShare", "hoffOffers",
					"hoffSettings", "lanplay",
				}},
				{"Sharing & USB", []string{
					"networkDrives", "networkShare", "usbFileTransfer", "usbBrowserLink", "usbStorageMode",
					"usbGamepad", "nettools",
				}},
				{"Live Builder", []string{"liveBuilder", "liveBuilderNewCode", "liveBuilderPending"}},
			},
		},
		{
			ID: displaySettingsSection, Cluster: setClusterDevice,
			Subtitle: "Brightness, picture, text size and TV mode",
			Groups: []setPlanGroup{
				{"Screen", []string{"brightness", "brightnessSchedule", "brightnessScheduleLevel", "menuVolumeBrightness", "screensaver"}},
				{"Picture", []string{
					"display_contrast", "display_saturation", "display_exposure", "display_colortemp",
					"displayTuneReset",
				}},
				{"Text", []string{"textSize", "boldText", "uiFont", "uiFontRemove"}},
				{"TV mode", []string{
					"tvMode", "tvModeConnection", "tvModeText", "tvModePads", "tvModePair", "tvModePanelOff",
					"tvModeRestart",
				}},
				{"Window", []string{"fullscreen", "windowBorderless", "windowMonitor"}},
			},
		},
		{
			ID: "sound", Cluster: setClusterDevice,
			Groups: []setPlanGroup{
				{"Volume", []string{"volume", "volumeLimit", "spatialAudio", "audio"}},
				{"Interface sounds", []string{"uiSounds", "uiSoundLevel", "startupSound"}},
				{"Notifications", []string{"notifSound", "notifVolume", "trophySound"}},
				{"Background music", []string{
					"bgMusic", "bgMusicSource", "bgMusicPick", "bgMusicVolume", "bgMusicSkip",
				}},
				{"Vibration", []string{"vibration", "vibrationLevel"}},
			},
		},
		{
			ID: "power", Cluster: setClusterDevice,
			Groups: []setPlanGroup{
				// Power mode stays first: the page opens on it, and Left/Right
				// change the mode at once.
				{"Battery", []string{"powerMode", "batteryNow", "batteryHistory", "batteryPercent", "powerCheck"}},
				{"Saving power", []string{"lowPower", "stillFrames", "batterySaver"}},
				{"Low battery", []string{
					"batteryWarnLevel", "batteryWarnBlink", "batteryWarnGames", "lowBattery", "batterySaveLevel",
					"protectStandaloneEmus",
				}},
				{"Sleep & idle", []string{
					"autoSleep", "idleScreen", "idleMusic", "gameIdleDim", "gameIdleAfter", "gameIdleAction",
					"sleepPowerOff", "resumeAtPowerOn",
				}},
				{"Power button", []string{
					"powerButton", "powerKeyMusic", "powerOffConfirm", "safePowerOff", "fnSwitch",
				}},
			},
		},

		// ── Look and input ───────────────────────────────────────────────
		{
			ID: "display", Cluster: setClusterLook,
			Groups: []setPlanGroup{
				{"Theme", []string{"themes", "community", "themeAutoUpdate", "consoleNames", "iconPack"}},
				{"Colours", []string{
					"menuColour", "colourPalette", "colourBackground", "colourSurface", "colourText",
					"colourFocus", "buttonColor", "labelColor", "inputColor", "colourReset",
				}},
				{"Home screen", []string{
					"homeLayout", "homeTabs", "homeTabsStart", "homeTabsPosition", "homeEdit", "homeDimArt",
					"listEdgeFade", "homeTabsGridRing", "games/homeTabsEmuClean",
				}},
				{"Wallpaper", []string{
					"wallpaper", "wallpaperAnimate", "themeWallpapers", "livebg", "liquidBg", "liquidTilt",
				}},
				{"Glass & motion", []string{"glassStyle", "mainColourOpacity", "animSpeed", "focusBounce"}},
				{"Light & dark", []string{
					"timeTheme", "timeThemeDay", "timeThemeDayAt", "timeThemeNight", "timeThemeNightAt",
					"seasonalTheme",
				}},
				{"Power-off screen", []string{"shutdownScreen", "shutdownPicture"}},
			},
		},
		{
			ID: a11ySettingsSection, Cluster: setClusterLook,
			Groups: []setPlanGroup{
				{"Vision", []string{
					"textSize", "boldText", "legibleFont", "legibleFace", "contrast", "increaseContrast",
					"reduceTransparency", "colorblind", "magnifier", "magnifierZoom",
				}},
				{"Motion & messages", []string{"display/motion", "toastDuration"}},
				{"Narration", []string{
					"narration", "narrationRate", "narrationHints", "narrationToasts", "narrationVoice", "narrationMenus",
				}},
				{"Hearing", []string{
					"monoAudio", "audioBalance", "captionsAlways", "captionSize", "captionBackground",
				}},
				{"Buttons", []string{
					"layoutPreset", "button*", "selectKey", "oneHanded", "chordButton", "stickyChords",
				}},
				{"Timing", []string{"longPress", "repeatDelay", "repeatRate", "slowRepeat"}},
				{"Switch access", []string{"switchAccess", "switchInterval"}},
				{"Power & feedback", []string{"powerMode", "vibrationLevel"}},
				{"Reset", []string{"a11yReset"}},
			},
		},
		{
			ID: "controls", Cluster: setClusterLook,
			Subtitle: "Buttons, sticks, profiles and the on-screen keyboard",
			Groups: []setPlanGroup{
				{"Buttons", []string{
					"buttonLayout", "buttonHintsShow", "games/swapAB", "games/swapXY", "buttonHints", "padStyle",
				}},
				{"Navigation", []string{
					"navModeLibrary", "navModeLists", "navModeSettings", "navModeScreens", "navModeWrap",
				}},
				{"Sticks & pointer", []string{
					"trimuiStickCalibrate", "stickCalibrate", "virtualCursor", "mouseMode", "mouseInGames",
					"cursorPack", "cursorIcon", "cursorColor",
				}},
				{"Control profiles", []string{
					"inputProfile", "inputProfileAuto", "inputProfileHotkey", "inputProfiles",
				}},
				{"Menu & shortcut keys", []string{
					"quickMenuHomeButton", "quickMenuBgOnly", "menuHoldScreenshot", "voiceMenuButton",
					"brickF1Key", "brickF2Key", "homeKeyMenus",
				}},
				{"In games", []string{
					"gameMenu", "gameMenuHidden", "gameHotkeys", "gameSaveQuitChord", "menuHoldInGame",
					"selectR1Screenshot", "homeKeyGame", "localPlay",
				}},
				{"Game buttons", []string{
					"gameControlsConsole", "gameControlsButtons", "gameControlsTurbo", "gameControlsTurboSpeed",
					"gameControlsDpadStick", "raSticksLeft", "psxAnalog",
				}},
				{"Emulator hotkeys", []string{
					"raHotkeysScope", "raHotkeysModifier", "raHotkeysAction", "raHotkeysKey", "raHotkeysClear",
				}},
				{"Keyboard", []string{"keyboard/vk"}},
			},
		},
		{
			ID: ledSettingsSection, Cluster: setClusterLook,
			Groups: []setPlanGroup{
				{"Lights", []string{
					"lightsMissing", "ledsync", "ledMode", "ledColor", "ledEffect", "ledWheel", "ledBrightness",
					"ledFollowScreen",
				}},
				{"Reactions", []string{"ledmicSensitivity", "ledJuka", "ledCelebrate"}},
				{"In games", []string{"ledGames", "ledScreenGames", "ledScreenSystem"}},
				{"Battery & charging", []string{
					"ledIndLowBattery", "ledIndCharging", "ledIndChargeBar", "ledIndStandby", "ledIndBrightness",
					"ledBattChord",
				}},
			},
		},

		// ── Play ─────────────────────────────────────────────────────────
		{
			ID: "games", Cluster: setClusterPlay,
			Subtitle: "Your library, box art, saves, emulators and achievements",
			Groups: []setPlanGroup{
				{"Library", []string{
					"library", "libraryFolders", "portableCard", "romManager", "sortArticles",
					"libraryIndexRebuild", "libraryFingerprints",
				}},
				{"Collections", []string{"autoCollections", "nextuiCollections"}},
				{"Box art & details", []string{
					"libraryConsoleLook", "gameArt", "gameArtType", "gameArtStyle", "gameArtWidth",
					"gameArtRadius", "consoleBackgrounds", "artManager", "artAuto", "screenScraper",
					"screenScraperSignOut", "gameplayCovers", "gameInfo", "snaps",
				}},
				{"In games", []string{
					"gameSwitcher", "gameWarmUp", "ingameHUD", "osd", "power/gameHudBattery", "power/gameHudClock",
				}},
				{"Saves & play time", []string{
					"saves", "saveTimelineMinutes", "playtimeDailyLimit", "playtimeBreakReminder",
				}},
				{"Emulators", []string{
					"emulators", "coreUpdate", "autoEmuInstall", "moreCores", "emuPickAsk", "remotePlayAuto",
					"retroArchGlibc",
				}},
				{"RetroAchievements", []string{
					"achievements/raachNoRA", "achievements/raachSignIn", "achievements/raachProfile",
					"achievements/raOfflineAchievements", "achievements/raOfflineWaitWifi",
				}},
			},
		},
		{
			ID: raTuneSettingsSection, Cluster: setClusterPlay,
			Subtitle: "Sound, picture and speed in RetroArch, GameCube, PS2 and Xbox games",
			Groups: []setPlanGroup{
				{"RetroArch games", []string{
					"raTuneNoRA", "raTuneConsole", "raTuneSpeed", "raFFSpeed", "raTuneAudio", "raTuneLatency",
					"raTuneRumble",
				}},
				{"Picture", []string{
					"raTuneLook", "raTuneLookParam", "raTuneLookValue", "raTuneLookReset", "raTuneLooksGet",
					"games/videoFilter", "raTuneOverlay", "raTuneCrop", "raRatio", "widescreenAll", "widescreen",
					"raTuneSmooth", "raTuneRotate", "raTunePAL", "n64Graphics", "raTuneThreaded", "raHardSync",
				}},
				{"GameCube & Wii", []string{
					"games/gamecube", "games/gamecubeSpeed", "games/gamecubeCpuClock", "games/gamecubeFrameskip",
				}},
				{"PlayStation 2", []string{
					"games/ps2", "games/ps2Emulator", "games/ps2Renderer", "games/ps2Speed",
					"games/ps2EEClockRate", "games/ps2CycleSkip", "games/ps2AllCores",
				}},
				{"Xbox", []string{"games/xboxSpeed"}},
			},
		},
		{
			// Every row here is for a handheld's chip: a PC has no page of
			// its own, and whatever does apply there shows under Emulation.
			ID: setPerformanceSection, Title: "Performance", Glyph: "speed", Cluster: setClusterPlay,
			Subtitle: "Processor speed, memory and heat while you play",
			Skip:     func() bool { return !setHandheld() },
			Else:     raTuneSettingsSection,
			Groups: []setPlanGroup{
				{"Processor", []string{
					"games/autoPerformance", "games/cpuFrequency", "games/cpuFrequencyUse",
					"games/cpuFrequencyIdle", "games/menuBoost",
				}},
				{"Game boosts", []string{
					"games/cpuBoost", "games/cpuBoostGames", "games/gameStartBoost", "games/xboxBoost",
					"power/gpuBoost",
				}},
				{"Memory", []string{"games/videoMemory", "games/memorySwap", "games/launchFreeMemory"}},
				{"Heat & fan", []string{"games/heatLimit", "games/fanMode"}},
			},
		},

		// ── Apps ─────────────────────────────────────────────────────────
		{
			ID: "media", Cluster: setClusterApps,
			Groups: []setPlanGroup{
				{"Playback", []string{"resolution", "subtitles", "audioLanguage"}},
				{"Content blocking", []string{"cbShorts", "cbLive", "cbWatched", "cbChannels", "cbWords", "cbWordAdd"}},
				{"Downloads", []string{"downloads", "keepWatched"}},
				{"Video sites", []string{"videoSiteAdd", "videoDomain", "videoSiteRemove"}},
				{"Books", []string{"openBooksWith"}},
			},
		},
		{ID: "browser", Cluster: setClusterApps},
		{
			ID: voiceAISettingsSection, Cluster: setClusterApps,
			Groups: []setPlanGroup{
				{"Juka's voice", []string{
					"jukaVoice", "jukaVoiceName", "jukaVoiceVolume", "jukaOfflineVoice", "jukaVoiceTest",
					"jukaVoiceTerms",
				}},
				{"Answers & abilities", []string{
					"offlineAI", "ai_device_tools", "ai_device_changes", "ai_terminal",
					"aiPromptPreset", "aiPromptEdit", "aiPromptAdd", "aiPromptDelete", "jukaSeesScreen",
				}},
				{"Hey Juka", []string{"wakeWord", "wakeWordGames", "voiceShortcuts"}},
				{"In games", []string{"gameAssist", "gameAssistScreen", "gameAssistSpeak"}},
				{"Game translation", []string{
					"aiTranslate", "aiTranslateLang", "aiTranslateShow", "aiTranslateService", "aiTranslateURL",
				}},
				{"Voice typing", []string{
					"speechRecognition", "offlineSpeech", "vkVoiceAuto", "vkVoiceButton", "vkVoiceKeyboard",
				}},
			},
		},

		// ── The system ───────────────────────────────────────────────────
		{
			ID: "privacy", Cluster: setClusterSystem,
			Groups: []setPlanGroup{
				{"Browser data", []string{"cookies", "forgetCookies", "clearCache"}},
				{"Your data", []string{"diagnostics", "exportData"}},
				{"Startup lock", []string{
					"startupLock", "startupLockWhen", "startupLockChange", "startupLockVoice",
					"startupLockVoicePhrase",
				}},
				{"Kid & Kiosk mode", []string{
					"uimode/uiMode", "uimode/uiModeKidGames", "uimode/uiModeTimeLimits", "uimode/uiModeForgot",
				}},
				{"What goes online", []string{"net_*"}},
			},
		},
		{ID: "plugins", Cluster: setClusterSystem},
		{ID: jukaosSettingsSection, Cluster: setClusterSystem},
		{ID: "developer", Cluster: setClusterSystem},
		{
			ID: "about", Cluster: setClusterSystem,
			Groups: []setPlanGroup{
				{"This device", []string{
					"device", "drivers", "verified", "devcheck", "stockFirmware", "stockSystem", "emuVersions",
					"aboutPage",
				}},
				{"Updates", []string{"updates", "updatesCheck", "updatesChannel", "updatesAuto", "updatesKeep"}},
				{"Storage", []string{"cardUsage", "cardCheck", "cardTidy", "sdMove", "general/fileRoot"}},
				{"Backup & reset", []string{
					"backupRestore", "configInspector", "maintenanceTasks", "restoreDefaults",
				}},
				{"Help", []string{
					"helpControls", "helpQuickStart", "tour", "homeTips", "bug", "trust", "helpOpenLogs",
				}},
			},
		},
	}
}
