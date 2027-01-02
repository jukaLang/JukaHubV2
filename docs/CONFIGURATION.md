# Configuration reference

JukaHub is driven by JSON: the web builder writes the layout, the player writes
your settings. Changing the file changes the app — no rebuild.

---

## Files

| File | Written by | Holds |
|------|-----------|-------|
| `jukaconfig.json` | web builder, hand edits | scenes, elements, variables — the interface |
| `jukaconfig.xml` | web builder (XML export) | the same, in XML |
| `jukauser.json` | the player | your mutable settings; survives updates |
| `jukaconfig.json.bak` | the player (`AtomicWrite`) | previous config, used if the main file is corrupt |

All four live next to the executable (`Apps/JukaHub/` on the handheld).

**Which file wins.** When both `jukaconfig.json` and `jukaconfig.xml` exist, the
one with the newer modification time is loaded; on a tie the JSON is used,
because that is the file the player itself saves. If the chosen file does not
parse, the other format is tried, and then the `.bak`. The loader never
silently discards a project: a broken XML export falls back to the JSON and
says so in the log.

`player/.gitignore` lists both config files: a config can hold API keys and a
Discord token. `jukaconfig.json` is committed anyway (it is the shipped UI), so
keep secrets out of it — `jukauser.json` is yours and is never committed.

**Schema version.** Every config carries `schemaVersion`; the current format is
**2**. A file without the field is treated as version 0 and migrated in memory;
version 2 migrates the old default screen transition `fade` to `none`. A file
written by a *newer* build is refused rather than downgraded (which would
otherwise overwrite it on the next save).

---

## Top level

| Key | Type | Meaning |
|-----|------|---------|
| `schemaVersion` | int | config format; see above |
| `AppName` | string | app name shown in the header/about |
| `Version` | string | design version, shown next to the brand |
| `Width`, `Height` | int | logical canvas (the shipped config uses 1280×720) |
| `Background` | string | background image path |
| `FontPath` | string | default font file |
| `title`, `author`, `description` | string | project metadata |
| `variables` | object | design tokens and settings, see below |
| `channel_profile` | object | `channel_id` and optional `token` for the JukaLand chat channel |
| `variables.Custom.voiceServer` | string | Mumble server (`host:port`) for Chat's Voice tab and private Voice Channels; unset means the free public default `mumble.gamemania.org:42069`. Set from Chat → Voice → Voice server. `JUKAHUB_VOICE_SERVER` overrides it. See [Voice](VOICE_CHANNEL.md). |
| `variables.Custom.voiceRoom` | string | Channel path of the voice room on that server, last part being the room; unset means `Private User-Channels/JukaHub`. Private Voice Channels open next to it. |
| `variables.Custom.voiceRelayURL` | string | Optional self-hosted relay for private Voice Channels (the voice room always uses the voice server), a secure WebSocket base URL such as `wss://voice.example.com/voice`; set from Chat → Voice → Own voice relay, empty clears it. `JUKAHUB_VOICE_RELAY` overrides it. See [Voice](VOICE_CHANNEL.md). |
| `scenes` | array | the screens, see below |

## `variables`

Known keys are typed — they have their own JSON tags and are re-saved as
themselves. **Any other key is kept verbatim in `variables.custom`** and is
available to `$` substitution, which is how the builder stores per-project
settings such as `search_query` or `stream_url`.

| Key | Type | Meaning |
|-----|------|---------|
| `buttonColor`, `labelColor`, `inputColor` | `"#rrggbb"` or `{r,g,b}` | palette. `buttonColor` is a light tint under each scene button's glass; focus rings, pills and highlights use the active theme's accent, not this colour |
| `backgroundImage` | string | your own wallpaper, drawn on every screen (Home included) under the backdrop's dim and colour blooms so glass and text stay readable. Empty or the stock `background.jpg` means Home's procedural backdrop; the stock image is not loaded. A picked image is scaled once to the canvas when it loads. A `.gif` plays: it is decoded frame by frame off the render thread, cropped to the screen's shape and kept within a memory budget (40 MB of frames on the handheld), and pixel art stays sharp at a whole-number scale (see `wallpaperAnimate`). While a wallpaper picture is set, the backdrop's and the lock screen dock's second corner glow take the picture's dominant colour, decoded off the render thread, so glass sits in its palette. The lock screen dock's clock ink mixes that colour toward its white so the time stays readable and still follows the wallpaper |
| `wallpaper` | string | the picture picked in **Settings → Theme & look → Wallpaper** (or Start → Device → Wallpapers), kept in `jukauser.json` and put back at start when the design config names the stock `background.jpg`; `none` means no wallpaper. Whichever came last, the pick or an experience pack's wallpaper, wins; a wallpaper named in the design config itself still beats both |
| `wallpaperAnimate` | bool | Settings → Theme & look → **Animate wallpaper** (on by default): a GIF wallpaper plays; off holds its first frame. Battery Saver holds it too. Plain Reduce Motion does not, because the handheld ships with it on |
| `themeWallpapers` | bool | Settings → Theme & look → **Theme wallpapers** (on by default): a theme with a wallpaper made for it (Synthwave's Neon Horizon, Midnight's Midnight Aurora… [THEMES.md](THEMES.md#theme-wallpapers)) brings it along whenever it is put on, unless `wallpaper` holds a picture — or `none` — picked by hand. Off takes a theme's wallpaper away. `themeWallpaperAuto` (bookkeeping, not exported) remembers the wallpaper a theme put on, which is how it is told from yours |
| `themeAutoUpdate` | bool | Settings → Theme & look → **Update themes automatically** (on by default): a theme installed from the gallery (Community themes) gets its author's new version when the gallery index is read — on opening the panel, and once a day in the background while online. A theme on screen repaints itself. A theme file you edited on the device is never replaced automatically: the panel tags it **Edited · A update**, and A asks once more, keeping your file as `themes/<id>.edited.json.bak`. Off: new versions are only tagged **A update** in the panel |
| `homeClockFace` | `"digital"` / `"analog"` | Settings → Theme & look → **Home clock face** (default `digital`): `analog` draws a round dial with the date beneath on the Home clock widget (and the next alarm when one is armed); `digital` keeps the time-and-date face |
| `fonts`, `fontSizes` | object | per-role font file and size (e.g. `small`, `medium`, `big`) |
| `fullscreen` | bool | start in fullscreen |
| `screenWidth`, `screenHeight` | int | window size on desktop. On supported TrimUI models the runtime uses the device's canvas: 1280×720 on the Smart Pro / Smart Pro S and the native 1024×768 of the Brick, Brick Pro and Hammer panels. Logical font sizes follow that canvas (0.8× on the compact one) so text keeps its proportion to the layout and is rasterised at the panel's own pixels. |
| `tools_path` | string | where yt-dlp / ffmpeg live |
| `fileExplorerRoot` | string | starting directory of the file explorer |
| `weatherEnabled`, `weatherUnit` | bool, `""`/`"C"`/`"F"` | status-bar weather; empty picks C/F from the detected country. In Settings → General, press Weather Unit to cycle Auto, Celsius and Fahrenheit. |
| `weatherPlace`, `weatherLat`, `weatherLon`, `weatherPlaceCountry` | string, number, number, ISO code | the place the forecast is for, chosen under Settings → General → Weather location (a city found by name through Open-Meteo's geocoding). Absent: the place the internet address points to (with a VPN on, the VPN server's), New York when no lookup answers. |
| `tspUsername` | string | name used in the greeting |
| `playbackResolution` | string | maximum video height, e.g. `"720"` |
| `video_show_dislikes` | bool | Settings → Media & playback → **Show dislike counts** (on by default): the crowd's dislike count appears under a YouTube video's title in the player, from Return YouTube Dislike — once per video, cached for six hours. Off, the line is gone and nothing is sent to the service |
| `contentBlockHideShorts`, `contentBlockHideLive`, `contentBlockHideWatched` | bool | Settings → Media & playback → **Content blocking**: keep Shorts, live streams or videos you finished out of the YouTube lists. Hiding Shorts also removes the Shorts tab while it is on. A video counts as watched when 90 % of it played or its end is within a minute; one played to its end stays counted after it leaves the 20-entry Recent list (the newest 500 finished ids are kept in `watched-videos.json` in the data folder) |
| `contentBlockChannels` | array of `"<channel id>\|<name>"` | blocked channels: no video from them appears in search, Trending, Shorts or a feed. The id is a `UC…` channel id when the card carried one and empty otherwise; the name is what the row shows, and a card that names only the uploader still matches it. Blocked from the player sheet's **Block channel** row or removed in Settings → Media & playback |
| `contentBlockKeywords` | array of strings | blocked words: a video whose title or channel name contains one is hidden, in any case. Added with Settings → Media & playback → **Block a word**, one word at a time |
| `subtitleLanguage` | string | Subtitle language code for online video (Settings → General), e.g. `"en"`, `"es"`, or `"pt-BR"`; blank defaults to English. CC fetches a written track in that language, another region of it, the auto-generated track or a YouTube translation — from YouTube's caption list first, yt-dlp second — and caches it under the data folder's `subtitles/`; downloaded videos keep theirs beside the file as `<name>.<lang>.srt`. The code must start with a letter (`all` is refused). |
| `uiLanguage` | string | Interface language (Settings → General → Language): `en` (default), `es`, `pt-BR`, `fr`, `de`, `it`, `ru`, `uk`, `ja`, `ko`, `zh-CN` (`zh`, `zh_CN` and `zh-Hans` mean `zh-CN`); unknown values mean English. Japanese, Korean and Chinese are drawn in their own Noto Sans (JP, KR, SC), downloaded into the fonts folder when the language is picked; until it is there the interface stays in the language it was in. Web pages, PDFs, chat, notes, subtitles, typed text, file names and game titles are never translated. |
| `reducedMotion`, `lowPower` | bool | fewer animations / slower frame cadence |
| `transition` | `"none"` / `"fade"` / `"swipe-up"` / `"swipe-down"` / `"tv-static"` | Settings → Theme & look → **Screen transition** (default `none`): how a new screen arrives — instantly, by fading through the theme background, sliding the old screen up or down as the next arrives, or with a burst of TV static. Reduce motion switches every style to instant |
| `gridColumns`, `searchWidth` | int | Home grid width, search box width |
| `dynamicBg` | bool | animated, weather-aware background instead of the ambient one |
| `liquidBg` | `"off"`/`"slight"`/`"medium"`/`"lively"` | Settings → Theme & look → **Liquid background**, or **R2** on any screen whose footer gives R2 no other job (the footer then shows **R2 Effects**; **W** on Home with a keyboard), which steps the level and style: Off → Water Slight → Water Medium → Water Lively → Fire Slight → Fire Medium → Fire Lively → Fish Slight → Fish Medium → Fish Lively → Hurricane Slight → Hurricane Medium → Hurricane Lively → Winter Snow Slight → Winter Snow Medium → Winter Snow Lively → Off (default `off` when unset; the old `gentle` reads as `medium`). Once on, the effect is behind every screen: the backdrop under the glass becomes a shallow pool (water), a warm flame field (fire) or a pool with swimming fish (fish) that the wallpaper or Home's colours are bent through. Moving the focus drops a ripple under the new tile (a step where no focus ring moves still ripples near the highlight), choosing something splashes, going back swells the surface up, the Smart Pro's sticks stir it (the pointer on a Brick in mouse mode, the mouse on a PC), and occasional rain keeps it moving until two minutes after you last touched anything. Fire adds drifting flame tongues and an ember glow; ripples feed brighter orange-yellow fire. Fish adds 2, 4 or 7 colorful fish according to the level that swim across the screen and bob gently. Hurricane adds swirling storm bands around the centre and slanting wind gusts in cold slate-blue and white, fed by the ripples. Winter Snow tints the water cool and adds falling snowflakes, more at higher levels. An unrecognised value reads as off. Reduce Motion halves the rain and softens the ripples. The effect is drawn between its steps, its light and shadow over the whole backdrop, and while it moves it asks for the full frame rate; Low Power uses a coarser grid, and the handheld steps down to a coarser one still by itself if the effect costs more than 5 ms a frame |
| `liquidStyle` | `"water"`/`"fire"`/`"fish"`/`"hurricane"`/`"winter"` | Style drawn by the liquid background (default `water`). `"snow"` and `"winter snow"` read as `"winter"`. Set by R2's cycle and the Start menu switch remembers the last active style in `liquidBgResumeStyle`. |
| `liquidBgResume` | `"slight"`/`"medium"`/`"lively"` | Last active liquid level, saved when **Liquid background** is switched off. Start → Device → **Liquid background** restores it when switched back on; if absent, the switch uses `medium` |
| `liquidTilt` | bool | **Tilt to slosh** (default on): with the liquid background on, tilting a device that has an accelerometer (Linux IIO under `/sys/bus/iio`, or an SDL sensor on a Windows tablet) sloshes the water. The row appears only where a sensor answered; none is known on the Smart Pro or the Brick |
| `screensaverTimeout` | int | seconds of idleness before the screensaver (or the [ambient screen](AMBIENT.md), which replaces it by default); 25 by default |
| `idleMusic` | bool | Settings → Power & battery → **Music on the idle screen** (default on): the dock's **A** starts your music folder and, with none, internet radio ([AMBIENT](AMBIENT.md#music-on-the-idle-screen)). Off, **A** only pauses or resumes what is already loaded, no station list is fetched, and an idle screen never starts audio by itself |
| `trophiesEnabled` | bool | Settings → General → **Trophies** (default on): JukaHub's own trophies. Off, nothing new is awarded, reported or counted, no celebration card is queued and the top bar's cup hangs no count; what was earned stays in Trophies, and the celebration style (`trophyCelebration`) and the cup's place in the bar (`headerLayout`, `-trophies`) keep their own settings. RetroAchievements' own account and the stick lights' **Celebrate achievements** are separate |
| `autoSleep` | minutes as text, `"0"`/`"3"`/`"5"`/`"10"`/`"15"`/`"30"` | Settings → Power → **Auto sleep** (handheld only; default `"0"`, Off): suspend the handheld after that many minutes without input — never while a game owns the screen, while charging, while music or a video plays (or is paused), while a download, install, extraction or Screen Share viewer is running, while a panel is open, or while any alarm is enabled (a sleeping device cannot ring). The wake counts as input. |
| `travelLock` | bool | Settings → Power & battery → **Travel lock** (TrimUI Smart Pro only; default off): the FN switch locks the power button. Turning it on stores the switch's current position as unlocked (`travelLockAt`, bookkeeping: the reading `"0"`/`"1"` that means locked). Locked, a press does not wake the device (each wake but an alarm's goes back to sleep) and a power-on is turned straight back off by the boot hook `<SD>/System/starts/00-jukahub-travel-lock.sh`, which the setting writes and removes (it logs to `travel-lock.log` in the JukaHub folder). Slide the switch back, or delete the hook, to undo. |
| `sleepPowerOff` | text: whole hours (`"1"`…`"48"`) or minutes with an `m` (`"15m"`, `"30m"`); `"0"` is Off | Settings → Power & battery → **Power off after sleeping**, and Quick Settings → **Auto power off** (handheld only; stops Off, 15 min, 30 min, 1, 2, 4, 6, 8, 12, 24 and 48 h; missing = `"6"`, or `"1"` on a kernel that only light-sleeps; a hand-edited delay over a week is held at a week): after that long asleep the handheld wakes itself on the RTC alarm with the screen off, saves the RetroArch game the sleep was holding (save state + quit through RetroArch's network commands; only RetroArch's exit counts as proof) and powers off. On a charger, or with a game it cannot save that way (a standalone emulator, a port, network commands off, the in-game menu open), it goes back to sleep instead. Time asleep is the longer of BOOTTIME's and the RTC's count (a kernel that leaves the suspend out of BOOTTIME no longer hides the sleep). A NextUI pak game sleeping in minarch gets the same deadline: when minarch saves the game for its sleep (NextUI's `auto_resume.txt` naming the running game, written with its slot-9 state) the RTC alarm is set for the delay, and a wake on that alarm (no power press, no JukaHub alarm due) powers the device off, on a charger too; the marker the wake removed is put back so the next power-on resumes the game. A core without save states, or a marker JukaHub did not see before the suspend, gets no deadline. In Quick Settings, A turns it Off or back on at the last delay (kept in the bookkeeping key `sleepPowerOffLast`) and Left/Right step it. Needs an RTC wake alarm; the row says when there is none |
| `resumeAtPowerOn` | bool | Settings → Power & battery → **Resume game at power on** (default on): the game that power off saved starts again at the next power-on, boot animation skipped, back at its state through RetroArch's auto-load (needs `savestateResume`). Hold **B** at power-on to skip. The one-shot marker `data/resume-at-power-on.json` is deleted as soon as it is read |
| `startIn` | `"home"`/`"switcher"`/`"random"`/`"last"`/`"quickmenu"` | Settings → General → **Start in** (default `"home"`): where JukaHub opens on the first start of a boot (the power-on with autostart, or the first launch from the stock menu; never a relaunch in the same boot, the first-run tour or a screenshot session) — the game switcher, a random game from the whole library, the last game played (resumed in the emulator it last ran in), or the [Quick menu](QUICK_MENU.md). A game that `resumeAtPowerOn` starts comes first. Hold **B** (Esc on a keyboard) as Home comes up to stay on Home. With the game switcher off, `"switcher"` stays on Home |
| `saveFlushSeconds` | number | Seconds between RetroArch's writes of a changed in-game (battery) save during games started from JukaHub (default `10`, at most `3600`; `0` leaves RetroArch's own setting alone). Sets `autosave_interval` for that launch only, and only when your own `retroarch.cfg` value is missing or 0; your value comes back when the game ends. RetroArch writes only when the save changed. See [Pick up and play](PICK_UP_AND_PLAY.md#your-progress-is-safe) |
| `powerKeyMusic` | `"screen-off"`/`"sleep"` | Settings → Power & battery → **Power button while music plays** (handheld only; default `"screen-off"`): with music playing and no game, the power button only turns the screen off and the music keeps playing ([MUSIC_PLAYER.md](MUSIC_PLAYER.md#screen-off)); `"sleep"` sleeps and pauses it |
| `powerOffConfirm` | bool | Settings → Power & battery → **Ask before power off** (handheld only; default `true`). `false`: the Power quick tile on Home and holding the power button on a JukaHub screen power off at once instead of opening the power card (a running RetroArch game is still saved first, and the clean teardown still runs). The card itself — Home's power pill, Quick Settings → **Power**, the power button's Exit-card mode, the lock screen's power menu — stays as it is: it is where Sleep, Restart and Exit are chosen. Holding the key does nothing different while a game owns the screen |
| `batteryPercent` | `"always"`/`"low"`/`"never"` | Settings → Power & battery → **Battery percentage** (default `"always"`): whether the top bar's battery chip (Home's header and every screen's status bar) shows the level beside the gauge — always, only at 20 % or less, or never. The gauge, its colour, the blink and the charging bolt stay; the idle screen, Quick Settings and the battery widgets keep their numbers |
| `battery_warn_pct` | `"auto"` or `5`–`30` | Settings → Power & battery → **Low battery warning at** (default `auto`): one level for the top bar's red battery icon, the stick lights' low-battery pulse (clears 3% higher), the plug-in message and the in-game line. Auto keeps the old levels: message 5%, lights 10%, red below 15% ([Battery warnings](BATTERY_WARNINGS.md)) |
| `battery_blink_pct` | `"auto"` or `3`–`15` | **Blink from** (default `auto`: half the warning level, at least 3; below 5% while the warning is Auto): the battery icon blinks at or below it, never above the red level |
| `battery_warn_games` | bool | **Show over games** (default on): in RetroArch games, "Battery N%" on RetroArch's message line once per percent at or below the warning level (network command `SHOW_MSG`) plus a lights flash; stands down while **Battery in games** (`gameHudBattery`) shows its own line |
| `battery_save_pct` | `"auto"` or `4`–`10` | **Save and suspend at** (default `auto` = 3%): where the low-battery guard saves the running game and puts the handheld to sleep (it never powers off) |
| `chargeReminder` | bool | Settings → Power & battery → **Unplug reminder at 80%** (default on): one toast when charging passes 80% — *Battery N% — unplug to keep the battery healthy* — and one at 100% — *Battery full · 100% — unplug to keep the battery healthy* — each once per charge, until the cable is out and a later charge crosses the level again ([Battery warnings](BATTERY_WARNINGS.md)) |
| `menu_volume_brightness` | `"auto"`/`"on"`/`"off"` | Settings → Display → **Menu + volume sets brightness** (handheld only; default `auto`: only on a JukaHub OS boot or when no stock `keymon` runs). The system's volume step for that press is put back |
| `led_battery_chord` | bool | Settings → Stick lights → **L2 + R2 shows the battery** (default on): both triggers together on Home flash the charge on the lights for 2 s |
| `led_ind_charging_bar` | bool | Settings → Stick lights → **Charging shows a filling bar** (default off): the charging light shows the charge as green quarters instead of the breath |
| `gameHotkeys` | `"auto"`/`"f1f2"`/`"l3r3"`/`"off"` | Settings → Controls → **Game hotkeys** (TrimUI; default `auto`: F1 / F2 on a Brick or Hammer, L3 / R3 on a handheld whose sticks click — the Smart Pro S and the Brick Pro; the original Smart Pro has none, so the row is hidden there). In a RetroArch game the library started (needs the in-game menu, `gameMenu`), the first key held rewinds where the in-game menu has Rewind and the second toggles fast forward. A press with Select, Start or Menu held is ignored; DS games, light-gun games, and on stick handhelds PlayStation and DOS games keep the keys |
| `gameSaveQuitChord` | bool | Settings → Controls → **Menu + Select: save and quit** (default on): Menu + Select pressed together in a RetroArch game the library started saves and quits to JukaHub. With `savestateResume` RetroArch's auto state carries the game on at its next start; without it a save state goes to the current slot. It writes no power-on resume marker, and does nothing in RetroAchievements hardcore |
| `gameWarmUp` | bool | Settings → Games & emulators → **Warm up games before launch** (Linux; default on): 350 ms after a game is highlighted (or Home's Continue card is focused), its RetroArch, core, core `.info` and ROM (≤ 64 MB; ≤ 256 MB in all) are read into the page cache at the lowest CPU and disk priority |
| `fastGameLoad` | bool | Settings → Games & emulators → **Faster game loading** (default on; shown where it applies: Linux card warm-up, Dolphin, ARMSX2, hakuX): each GameCube and Wii launch writes Dolphin's fast disc speed, skips the GameCube BIOS animation and boots a Wii disc into the game (not the Wii menu), including at Dolphin's own speed level; each PS2 launch writes ARMSX2's fast boot (BIOS intro skipped; an accurate-timing retry keeps the intro); and the warm-up reads the first 48 MB of a disc image larger than 64 MB (128 MB when at least 600 MB is free) instead of skipping it. |
| `musicTidyFolder` | bool | Audio settings → **Tidy the Music folder** (handheld only; default on): after a library scan, loose songs move to `Music/Singles` and an album folder dropped straight into Music moves to `Music/<Artist>/<Album>` when its tags agree; never overwrites ([Music player](MUSIC_PLAYER.md)) |
| `musicQuietGame` | bool | Audio settings → **Quiet the game while music plays** (default on): music started from the in-game menu's Music panel mutes the RetroArch game (its `MUTE` command) until the music stops |
| `a11y_audio_channels` | `"stereo"`/`"mono"`/`"mono-left"`/`"mono-right"` | Accessibility → **Audio channels** (default `stereo`): mono left/right = one ear on headphones, Bluetooth or a USB DAC (Mono on the speaker). Video and music at once, games from their next launch (an ALSA `route` downmix). Replaces `a11y_mono_audio`, which is still written beside it; an old `a11y_mono_audio: true` reads as `mono` |
| `cardTidyAtStart` | bool | Settings → About → **Tidy the card at start** (handheld only; default on): once per boot, after the first frame, removes AppleDouble `._` files (with the AppleDouble header, ≤ 64 KB), `.DS_Store`, `Thumbs.db` and `desktop.ini` from Roms, Music, Audiobooks, Videos, Pictures, Screenshots, Saves, BIOS and Overlays, and `.Trashes`, `.Spotlight-V100`, `.fseventsd`, `.TemporaryItems` at the card's top. Never System Volume Information; skipped on a read-only card |
| `gameControls.leftStick`, `gameControls.<console>.leftStick` | `"auto"`/`"on"`/`"off"`/`"own"` | Settings → Controls → **Left stick as D-pad** (handhelds with sticks): for all consoles (default `auto`: on for consoles whose pads had no stick, off for N64, PSP, Dreamcast, PS2, GameCube and Wii; PlayStation follows the pad type) or one console (unset follows the all-consoles choice). Written per launch as `input_player1_analog_dpad_mode` and put back after |
| `clock12`, `dateFormat` | bool, `""`/`"dmy"`/`"mdy"`/`"ymd"`/`"dots"` | Settings → General → Date & time: the 12-hour clock, and the order dates are written in (`9 Nov 2026`, `Nov 9, 2026`, `2026-11-09`, `09.11.2026`); empty follows the country your connection is in |
| `netTimeSync` | bool | Settings → General → Date & time → **Set time automatically** (on by default; shown only where JukaHub may set the clock — the handheld, running as root): SNTP when Wi-Fi connects and hourly (after a failure: again in 1, 2, 5, 10, 30 minutes until one works), the HTTPS date as a fallback; a correction of more than 10 minutes is made only when the HTTPS date confirms it. On Windows, macOS and Linux PCs JukaHub never asks a time server by itself; there the row shows the system's own switch (read from the Windows Time service on Windows) and opens the system's date & time page. **Set date & time** sets the clock by hand on the handheld (and turns this switch off, so the next sync does not undo it); elsewhere it opens the system's page. The time zone chosen on the device is not a config key: it lives in `jukatimezone` next to the binary, which `launch.sh` exports as `TZ` (programs JukaHub starts get a newly chosen zone after JukaHub restarts) |
| `liveBuilder`, `liveBuilderLAN` | bool | Settings → Network → **Live Builder**: whether the web builder's receiver starts with JukaHub (default off on the handheld, on on a PC; either way it switches itself off after 30 minutes without use), and whether a PC listens on the network instead of that computer only. `JUKAHUB_LIVE_BUILDER` and `JUKAHUB_LIVE_LAN` win over both, and the older `liveBuilderDisabled: true` still keeps it off; see [SECURITY.md](../SECURITY.md#live-builder-the-web-builders-receiver) |
| `usbFileTransfer` | bool | Settings → Network → **USB file transfer** (default on, handheld only): a USB cable to a computer opens the SD card there over MTP; off, the cable only charges. See [USB_FILE_TRANSFER.md](USB_FILE_TRANSFER.md) |
| `usbBrowserLink` | bool | Settings → Network → **Browser over USB** (default on, handheld only, shown while USB file transfer is on): the cable also carries a small network, so the computer's browser opens the Phone Companion page at `http://10.73.73.1`; needs RNDIS, ECM or NCM in the firmware's kernel. Switching it re-connects the port. See [USB_FILE_TRANSFER.md](USB_FILE_TRANSFER.md#open-jukahub-in-your-browser-over-the-cable) |
| `vpnEnabled`, `vpnRoute` | bool, `""`/`"config"` | Settings → Network → **VPN** (default off): send the device's traffic through the WireGuard configuration in `data/vpn.json` (imported in Settings, Files or the phone companion; never stored here), and **Send through the VPN**: everything (`""`) or only the configuration's `AllowedIPs` (`"config"`). On without a configuration does nothing; see [VPN.md](VPN.md) |
| `dnsMode`, `dnsServers` | `""`/`"cloudflare"`/`"google"`/`"quad9"`/`"adguard"`/`"family"`/`"opendns"`/`"custom"`, text | Settings → Network → **DNS** (default `""`, Automatic: the network's own servers): the servers that turn names into addresses — a public service, or `"custom"` with up to three IPv4/IPv6 addresses in `dnsServers` separated by spaces or commas (**Custom DNS servers**). On the handheld (as root) for the whole system through `resolv.conf`, kept after every DHCP lease and put back on Automatic, in safe mode and at quit; on Windows for JukaHub's own lookups. A VPN configuration with `DNS =` wins while it runs. Protected from pushed designs; see [DNS.md](DNS.md) |
| `libraryFingerprints` | bool | Settings → Games & emulators → **Fingerprint games in the background** (default on): the CRC32 of games up to 64 MB, read one at a time at the lowest priority while nothing plays and the battery is above 30% (or charging), kept in the library index `data/library-index.db` (**Rebuild library index** starts it over); game details and cover matching use it. Off: a game's CRC32 is read only when its page asks. See [GAME_LIBRARY.md](GAME_LIBRARY.md) |
| `librarySortIgnoreArticles` | bool | Settings → Games & emulators → **Ignore 'The' when sorting** (default on): the library's name order (the Title sort, every other sort's tie-breaker, Home's Favourites) and the letter scrub skip a leading "The", "A" or "An" and No-Intro's trailing ", The" before the end or a subtitle, so "The Legend of Zelda" and "Legend of Zelda, The" both sort under L. Names on screen are unchanged. See [Games Library → Sorting without "The"](GAME_LIBRARY.md#sorting-without-the) |
| `protectStandaloneEmus` | bool | Settings → Power & battery → **Protect standalone emulators** (default on): at 3% battery, at Power off and at Power off after sleeping, a standalone emulator (PPSSPP, DraStic, Flycast, Mednafen, DuckStation, Mupen64Plus, ports, Wine games) is asked to quit cleanly, saving a state on the way out where its own option is on, before the card is synced; at 10% one that cannot save by itself is named. Last record: `data/sessionsafe-last.json`. See [SESSION_SAFETY.md](SESSION_SAFETY.md) |
| `narration`, `narrationRate`, `narrationHints`, `narrationToasts`, `narrationVoice` | bool, `"80"`…`"250"`, bool, bool, `"default"`/`"female"`/`"male"` | Settings → Accessibility → **Narration** (default off; hold L1 + R1 for 3 s or press Ctrl+Alt+Z to switch it from anywhere): speaks the focused control's name, value and what A does, with the offline voice (Windows' own voice on a PC); the speaking rate in percent, whether hints and pop-up messages are read, and the voice. See [ACCESSIBILITY.md](ACCESSIBILITY.md) |
| `coreUpdateMode` | `"off"`/`"notify"`/`"install"` | Settings → Games & emulators → **Emulator updates** (on the handheld the libretro cores, JukaHub's PPSSPP, hakuX, PortMaster's files and the downloaded runtimes; on a PC the emulators JukaHub installed and its RetroArch's cores; default `install`: once a day, while charging or idle — on a PC once JukaHub sits idle, not on a laptop's battery — and never during a game or a video, builds that differ are installed after a check that they can load here, and the replaced one is kept for a one-press roll back; each updater's last check is kept in `emu-autoupdate.json` beside the patch state; a card with no RetroArch at all gets TrimUI's newest one at start unless this is `off` ([PRIVATE_GLIBC](PRIVATE_GLIBC.md#retroarch-on-a-card-without-one)), and the pass keeps it current; on a Smart Pro whose card never had an Xbox launcher, `install` also installs hakuX once, and `data/hakux/auto-install.json` then records that the card had one, so a deleted hakuX is not put back). Written once at start-up with the legacy `emuAutoUpdate` bool beside it (`true` only for `install`), so an older build never installs where this one would not; a stored `emuAutoUpdate` without a mode migrates (explicit off → Off, explicit on → Install automatically). A pick in Settings, on the Core builds page or in an imported settings file also writes `coreUpdateModeChosen: true`; a `"notify"` without it (what earlier builds stored by themselves) becomes `install` once, with a toast |
| `retroArchGlibc` | `"auto"`/`"always"`/`"off"` | Settings → Games & emulators → **RetroArch's C library** (64-bit TrimUI handhelds): which glibc RetroArch starts on when JukaHub launches a game — `auto` (default, **Automatic**: only a game whose core cannot load on the firmware's glibc 2.33 and can on JukaHub's private glibc 2.39, plus RetroArch's own menu once that runtime is installed; so the core updater installs the newest buildbot nightlies), `always` (**JukaHub's glibc 2.39**: every RetroArch launch), `off` (**Firmware's only**: never; builds that need a newer glibc are refused and put back). The runtime is the one in [`PRIVATE_GLIBC.md`](PRIVATE_GLIBC.md), downloaded the first time a core needs it; RetroArch runs on it inside the game's own mount namespace, the card's RetroArch is not changed, and a RetroArch that fails the start-up probe stays on the firmware's (`data/private-glibc/ra/probe.json`). Games started from the firmware's own menu still use the firmware's glibc |
| `emuPickAsk` | `"first"`/`"always"`/`"never"` | Settings → Games & emulators → **Ask which emulator**: how often a game whose console has more than one emulator or core (its own launchers, the other scripts its `Emus` folder lists, installed RetroArch cores that play it) asks **Which emulator?** — `first` (default: once per game; A plays and remembers it for that game, Y plays just once), `always` (every launch; Y always uses the one picked), `never` (the one used last, else the recommended one). A game's or console's pin always wins. Settings → Games & emulators → **Get more cores** sits beside it (handheld; which consoles were done is kept in `emu-morecores.json` beside the patch state, not in the config) |
| `raOfflineAchievements`, `raOfflineWaitWifi` | bool, bool | Settings → Games & emulators → RetroAchievements → **Offline achievements** (default on) and **Wait for Wi-Fi before achievement games** (default on). On, a RetroArch game started from JukaHub sends its RetroAchievements requests through a small server JukaHub runs on `127.0.0.1` while games play (`cheevos_custom_host` for that launch only): online it passes them on and keeps what a later offline game needs, offline it answers from that copy and keeps unlocks (Casual only) to send when the internet is back. Hardcore with internet always goes straight to the server. The wait holds an achievement game up to 8 s while Wi-Fi reconnects (right after a wake); Play again starts it at once. The cache, the sign-in and the queue are in `data/ra-offline/`. See [`RETROACHIEVEMENTS.md`](RETROACHIEVEMENTS.md#offline-achievements) |
| `google_client_id`, `google_client_secret` | string, string (`ENC:`…) | Your own Google OAuth client ("TVs and Limited Input devices") for Drive save sync, set from the phone (Tools → Save sync → **Set up Google sign-in**); used when `JUKAHUB_GOOGLE_CLIENT_ID` is not in the environment, before the client stamped into the build. The secret is encrypted with the device's key; neither is exported with settings. WebDAV keeps its sign-in in `data/webdav.json`, not the config. See [Cloud save sync](CLOUD_SYNC.md) |
| `artAutoFetch` | bool | Settings → Games & emulators → **Find box art automatically** (default on): background box-art passes from the libretro thumbnail set — about 100 s after start on a card that never had one (on a handheld where JukaHub keeps the time, once network time has set the clock or after half an hour), at most daily, and early when the ROM folders gain games; online only, never during a game, on battery only at 20 % or more and after 90 s without input. Only game titles are sent (GET requests to thumbnails.libretro.com). Off leaves the library's Fill gaps (**L1** / **F**). The pass stamp is `data/game-art/.auto-art.json` ([Games Library → Found automatically](GAME_LIBRARY.md#found-automatically)) |
| `backgroundQuietHours` | string | Settings → Games & emulators → **Download quiet hours** (default off): `"<from>-<to>"` in whole hours, e.g. `"22-7"`, `"0-8"`. During the window the automatic box-art pass, the background theme updater and the daily emulator-update pass pause; a running pass stops after its current item and resumes at the next idle or charger look after the window ends. Empty or unreadable means off; before the clock is set the window does not hold |
| `gameplayCovers` | bool | Settings → Games & emulators → **Covers from gameplay** (default on): a library game with no cover at all gets a picture of itself read from the screen two minutes into play (handheld framebuffer; on Windows the game's window while it is in front), black bars trimmed, saved as `data/game-art/.gameplay/<System>/<rom stem>.png`. Black, white or flat frames, those within 30 s of Menu or while a library RetroArch reports PAUSED, and (before minute 4) still or mostly dark ones are skipped and retried every 20 s of play up to 8 minutes. Any real cover found later replaces it; the box-art fetch keeps looking. Off stops new pictures; taken ones stay. Nothing leaves the device. |
| `gameArt` | bool | Settings → Games & emulators → **Game art** (default on): off leaves the library's list layout text only ([Games Library → Artwork](GAME_LIBRARY.md#artwork-game-art-settings-screenshots-title-screens)) |
| `gameArtType` | string | **Art type**: `box` (default), `snap` or `title`. Screenshots and title screens live in `data/game-art/.snap/<System>/` and `data/game-art/.title/<System>/`; a game without one shows its box art |
| `gameArtStyle` | string | **Art style**: `thumbnail` (default, the picture beside the list) or `background` (full height behind the list, dimmed) |
| `gameArtWidth` | string | **Art width**: `0` = Standard (34 %, square), or `30`–`60` (percent of the page) |
| `gameArtRadius` | string | **Art corner radius** in pixels: `0` (default, square) to `24` |
| `consoleBackgrounds` | bool | **Console backgrounds** (default on): `data/backgrounds/<System>.png` or NextUI's `Roms/<console>/.media/bg.png` behind a console's game list |
| `remotePlayAutoDownload` | bool | Settings → Games & emulators → **Download Remote Play automatically** (default on; shown only where Remote Play runs): while `bin/chiaki-stream` or `bin/chiaki-regist` is missing, JukaHub downloads them in the background about a minute after it starts — online, on screen (not behind a game or the idle screen) and with a clock past the build's date — and tries again after 2 to 60 minutes when the network, GitHub or the clock failed it. Off, they download when PS Remote Play opens. See [REMOTE_PLAY.md](REMOTE_PLAY.md#installing-the-helpers). |
| `ssh_readonly`, `ssh_full_root` | bool | the SFTP server refuses every write; or it shares the whole Linux file system instead of the SD card (like `JUKAHUB_SSH_FULL_ROOT=1`, while the **Share whole system…** switch on its panel lasts one run). A design pushed through the Live Builder that sets either waits for approval on the device |
| `castQuality` | `"smooth"`/`"balanced"`/`"sharp"` | Screen Share's picture: Smooth (640 px, 20 fps; the handheld's default), Balanced (960 px, 15 fps; a PC's default) or Sharp (full size, 10 fps). The handheld captures its menus at most about 12 times a second (24 while a viewer plays; fewer when the GPU readback is slow) and re-sends a screen that is not changing once a second |
| `castGames` | bool | Screen Share's **Games too** (handheld only, on by default): while a game or PS Remote Play stream owns the screen the picture comes from `/dev/fb0`, through the bundled ffmpeg when it is installed, else JukaHub's own reader at up to 8 fps and 640 px. Off shows viewers a pause card while you play, sends none of the game's sound and keeps a playing viewer's presses out of the game |
| `castAutoGames` | bool | Screen Share's **Auto-share games** (handheld only, off by default): a game launched from the library while sharing is off turns Screen Share on for the game and stops it when the game exits; sharing that was already on stays on. It opens only the same-Wi-Fi link, never the public internet one |
| `castSound` | bool | Screen Share's **Sound** (on by default): the viewer page's Sound button plays JukaHub's own sound and that of games started while sharing is on (their ALSA output is copied through `JukaHub --share-audio-tap`, once a check at the first share has proven the route; `JUKAHUB_SHARE_TAP=0` keeps games out of it) |
| `castControl` | `"ask"`/`"off"` | Screen Share's **Controllers** (`"ask"` by default): a viewer may ask to play the handheld and plays once you allow it on the panel (a Phone Companion PIN plays without asking); `"off"` refuses every request |
| `castRotate` | `0`/`90`/`180`/`270` | turns a shared game's picture clockwise; unset turns a portrait framebuffer under a landscape canvas a quarter anticlockwise (the guess for a panel mounted sideways) |
| `castToken` | string | Screen Share's view-only link token (16 base32 characters), kept so a bookmarked link — a TV's, say — survives restarts; **Y** on the panel replaces it and the 6-character TV code derived from it. A secret: exported configs redact it |
| `spatialMode` | `"off"`/`"auto"`/`"headphones"`/`"speakers"` | Settings → Sound & haptics → **Spatial audio**, also Tools → Audio (default `off`): virtual surround for everything JukaHub plays — videos, music, podcasts, audiobooks, YouTube, background music — and, with `spatialGames`, games and apps. `headphones` places four virtual loudspeakers and a small virtual room around you, `speakers` widens the stereo of a close pair of speakers, and `auto` picks between them by the output in use. Music's Bit-perfect bypasses it ([SPATIAL_AUDIO.md](SPATIAL_AUDIO.md)) |
| `spatialStrength` | 0–100 | Tools → Audio → **Spatial strength** (default 75; the row steps 25/50/75/100): how much of the effect you get — the far-ear crossfeed, the rear loudspeakers and the room in Headphones mode, the extra width in Speakers mode |
| `spatialRoom` | `"small"`/`"medium"`/`"large"` | Tools → Audio → **Virtual room** (default `medium`): the room the Headphones mode plays in, from close and dry to a hall |
| `spatialGames` | bool | Tools → Audio → **Spatial audio in games & apps** (default on; matters only while `spatialMode` is not `off`): games and apps started from JukaHub play through the same effect — on the handheld every program, through ALSA's LADSPA support once a check has proven it, else (and on Windows) RetroArch games as a DSP filter RetroArch loads for that launch only; the row says when the plugin or a route is missing ([SPATIAL_AUDIO.md](SPATIAL_AUDIO.md)) |
| `netPlayEnabled`, `videoPlayerEnabled`, `screensaverEnabled`, `launcherEnabled`, `externalAppEnabled`, `packageRepoEnabled`, `themeGalleryEnabled` | bool | feature toggles |
| `deviceModel`, `targetPlatform`, `defaultOrientation`, `accentColor` | string | device hints; unknown values mean "no preference", never an error |

Colors accept either form: `"buttonColor": "#1E293B"` or
`"buttonColor": {"r":30,"g":41,"b":59}`.

Reading a variable is case-insensitive, and the capitalized `Custom` block the
web builder emits (`variables.Custom.ButtonColor`) is flattened on load, so a
regenerated config resolves exactly like a hand-written one. Retired keys such
as `audioBackend` are dropped instead of being parked in `custom` and re-saved
forever.

The player writes your live settings (theme, volume, resolution, and anything
else a toggle changes) into `jukauser.json`, which is merged over the design
defaults at startup. Settings → **Smart Widgets** adds `batterySaver`,
`timeOfDayTheme` and `autoStart` there, for example.

`timeOfDayTheme` (Settings → Theme & look → **Light & dark by time of
day**) switches between two colour themes: `themeDay` (default `light`) from
`themeDayStart` and `themeNight` (default `hub`, JukaHub's own glass) from
`themeNightStart`, both `"HH:MM"` (07:00 and 19:00 unless set; a window that
wraps midnight works too). The theme changes at those two times only, so a
theme picked by hand stands until the next switch — and becomes the theme of
that part of the day. High contrast, the colour-blind palettes, a total
conversion and the battery saver's OLED all pause it while they are on.

`hapticsEnabled` (Settings → General → **Vibration**, on by default) turns the
short vibration feedback on or off. Detection checks the handheld's own motor
nodes first — `/sys/class/motor/voltage` plus `/sys/class/gpio/gpio227/value` on
the TG5040 family, `/sys/class/motor/level` on the TG5050 (that node is the
motor: JukaHub writes 0 to it after every pulse, at start and at exit, and
exports no GPIO there) — and
falls back to SDL controller rumble for a USB or Bluetooth pad. The row is
injected only when one of those answered, so hardware without a motor never
shows a switch that cannot do anything; the startup log says which path was
chosen (`[HAPTIC] vibration ready on …`). Because it is an ordinary toggle
variable, a hand-edited `"hapticsEnabled": false` in `jukauser.json` behaves
the same as the switch.

`mouseMode` (Settings → Controls → **Mouse mode**, on by default) lets the held
**Select + L1** chord, and **F6** on a keyboard, turn mouse mode on and off: a
pointer that stays on (left alone for 10 seconds it hides where it is until
the next move or scroll; the first **A** then only shows it) and that the
D-pad and both sticks move
([Controls](CONTROLS.md#mouse-mode-hold-select--l1)). Off, the chord does
nothing and L1 is always the shoulder.

`mouseInGames` (Settings → Controls → **Mouse in games and apps**, on by
default; the row is shown on TrimUI handhelds only) carries the chord into
games, emulators and ports: the pad becomes a uinput mouse ("JukaHub Mouse")
for the running program until the chord again or Menu. Only programs that
draw their own pointer show one.

`voiceMenuButton` (Settings → Controls → **Menu button: voice**, on by default;
the row is shown on handhelds only) makes the TrimUI's Menu button open the
voice orb, and hold-to-talk with it when `menuHoldScreenshot` is off
([Voice](VOICE.md#the-voice-orb)). Off, Menu goes back like B, as it did
before. On a keyboard F4 opens the orb either way.

`menuHoldScreenshot` (Settings → Controls → **Hold Menu: screenshot**, on by
default; handhelds only): holding Menu for 0.7 s and letting go saves the
screen as a PNG, in JukaHub's menus and in a game it launched. A tap still
opens the voice orb (or goes back, where Menu means Back). Shots go to the
`screenshots` folder inside JukaHub's own folder — `Apps/JukaHub/screenshots` on
a TrimUI, beside `JukaHub.exe` on a PC (`screenshot_<time>.png` for JukaHub,
`game_<time>.png` for a game). When that folder is read-only they go to
`/mnt/SDCARD/Screenshots` on a TrimUI and `Pictures\JukaHub` on a PC;
`JUKAHUB_SCREENSHOT_DIR` overrides all of them. The preview card
shows the saved file's path. In a game the picture is the one on screen when
Menu went down; a button, trigger or volume key pressed with Menu cancels it.

`menuHoldInGame` (Settings → Controls → **Hold Menu in a game**, TrimUI
handhelds; `"screenshot"` by default, `"switcher"`, `"off"`): what the same
0.7 s Menu hold does in a game JukaHub launched. `"screenshot"` is the picture
above (and still needs `menuHoldScreenshot` on); `"switcher"` quits the game
exactly as the in-game menu's **Game switcher** row does — RetroArch writes its
auto state — and opens the game switcher (needs `gameSwitcher` on); `"off"`
leaves Menu to the game alone. The hold is cancelled the same way by any other
button, trigger or volume key, so emulator hotkeys never quit a game.

`selectR1Screenshot` (Settings → Controls → **Select + R1: screenshot**, on by
default; the row is shown on TrimUI handhelds only): pressing Select + R1
together in a game JukaHub launched saves the screen at once, no hold, as a
`game_<time>.png` in the same folder; each press is one picture, at most one a
second ([Controls](CONTROLS.md#screenshot-in-a-game-select--r1)). The game
sees the press too. In JukaHub's own menus the pair stays the control-profile
switch.

`screenshotInfoStamp` (Settings → Controls → **Info stamp on screenshots**, off
by default): draws a small card in the bottom-right corner of saved screenshots
with the game title, its console and the session time; JukaHub screens stamp
JukaHub and the app's running time. The text is drawn into the picture before
the same PNG save path, so the file is written once as before. On a game
screen the stamp needs **Hold Menu: screenshot** or **Select + R1: screenshot**
so the game screenshot settings are published.

`quickMenuHomeButton` (Settings → Controls → **Menu button on Home**; handheld
only): `"voice"` (default: a tap of Menu on Home opens the voice orb) or
`"quickmenu"` (a tap of Menu on a bare Home opens the [Quick menu](QUICK_MENU.md)
and a tap on the Quick menu closes it; holding Menu still talks to Juka).
`quickMenuBgOnly` (Settings → Controls → **Quick menu: Backgrounds only**, off by
default): an entry with a theme picture (`.media/quick_<Name>.png`) shows only
the picture and a small label.

`brickF1Key` / `brickF2Key` (Settings → Controls → **F1 key** / **F2 key**;
Brick and Hammer only): what the small keys under the screen do, the same on
every screen — `"controls"` (the Controller card; F1's default),
`"quickSettings"` (F2's default), `"screenshot"`, `"switcher"`, `"search"`,
`"startMenu"`, `"quickMenu"` (the [Quick menu](QUICK_MENU.md)), `"sleep"`,
`"mute"`, `"home"` or `"off"` (nothing in JukaHub; a game still gets L3 / R3). Anything else is the key's default
([Controls](CONTROLS.md#trimui-brick)).

`homeKeyMenus` / `homeKeyGame` (Settings → Controls → **Home key** / **Home
key in a game**; Smart Pro S only, shown once the key is found): what a tap on
the top Home key does. In menus `"home"` (default), `"quickSettings"`,
`"switcher"`, `"quickMenu"` or `"off"`; in a game JukaHub launched `"gameMenu"` (default: the
in-game menu, needs `gameMenu` on), `"retroarchMenu"` (RetroArch's
`MENU_TOGGLE` network command to a library RetroArch; any other game gets the
in-game menu), `"switcher"` (needs `gameSwitcher` on) or `"off"`.
`homeKeyCode` (no row; unset by default) is the evdev key code to read instead
of `KEY_HOMEPAGE` (172) / `KEY_HOME` (102), for a device whose Home key sends
something else; read at start
([Controls](CONTROLS.md#trimui-smart-pro-s-the-home-key)).

`openBooksWith` (Settings → Media & playback → **Open books with**, shown when
KOReader is installed in the card's Apps folder): `"jukahub"` (the default)
opens PDF and EPUB in JukaHub's reader; `"koreader"` sends them to KOReader
instead (Files, chat, game manuals). Open with… → Reader and Y on a manual
still use JukaHub's reader, and it is the fallback when KOReader does not
start. Formats JukaHub cannot show (comics, DjVu, FB2, MOBI/AZW, XPS, CHM,
Word) open in KOReader from Files whenever it is installed. JukaHub hands the
book to KOReader's launch script when the script passes its arguments on
(`"$1"`/`"$@"`); otherwise it runs `luajit reader.lua <book>` from KOReader's
folder.

`ctlModeScreen` (Controller Mode → **Screen while playing**): `"off"` (the
default) turns the panel off 15 seconds after a link starts forwarding (tap
Menu to light it), `"on"` keeps the live controller visible.
`ctlModeUSBShape` (Controller Mode → USB cable → **Shape**): `"xbox"` (the
default, an Xbox 360 controller) or `"hid"` (a generic gamepad). Layouts and
paired PCs live in `controller-mode/` in the data folder, not in this file
([Controller Mode](CONTROLLER_MODE.md)).

`jukaVoice` (Settings → Voice & AI → **Juka's voice**): `"voice"` (the
default) speaks the voice assistant's answers — the orb, the Voice command
page, the game assistant — `"all"` Chat's Juka AI replies as well, and `"off"`
none; `false` reads as off. `jukaVoiceName` (**Voice**): `"hannah"` (the
default), `"autumn"`, `"diana"`, `"austin"`, `"daniel"` or `"troy"` — Groq's
Orpheus voices — or `"device"` for the device's own voice where it has one
(Windows' speech on a PC; espeak-ng, espeak, flite, pico2wave or piper on
Linux, including the optional Piper voice downloaded from Voice & AI on a
TrimUI); anything else is the default. Groq's voice uses the same Groq key as
Chat ([Voice](VOICE.md#jukas-voice)).

`voiceShortcuts` (Settings → Voice & AI → **Voice shortcuts**; none by
default) is the list of words taught to the voice assistant, at most 50. Each
entry has `phrase` (what you say, up to 40 letters) and `kind` — `screen`,
`setting`, `app`, `game`, `file`, `media`, `command` or `web` — with, by kind,
`title` and `where` (the row's title and subtitle), `path` and `system` (games
and files), `command` (a voice command line) or `url` (http or https). An
entry that cannot be used is skipped, and a second entry with the same phrase
is dropped ([Voice](VOICE.md#your-own-words)).

`gameMenu` (Settings → Controls → **In-game menu**, on by default; TrimUI
handhelds) makes holding **Select + L2** in a game pause it under a menu:
Resume game, Ask Juka, Chat, Open chat, Quit to JukaHub
([Controls](CONTROLS.md#in-game-menu-hold-select--l2)).

`gameMenuHidden` (Settings → Controls → **In-game menu entries**; empty by
default) is a comma list of in-game menu rows to leave out: `music`,
`stopwatch`, `save`, `load`, `rewind`, `fast`, `disc`, `cheats`, `manual`,
`ask`, `chat`, `openchat`, `openvoice`, `switcher`, `record`, `perf`, `turbo`,
`closeapps`, `sleep`. Resume game and Quit to JukaHub always show. A hidden row still shows while it is the way to stop
something running (Stop recording, Normal speed, Turbo keys). Names a build does not know
are kept and ignored.

`gameControls.dpadStick` (Settings → Controls → **D-pad as stick** with Game
buttons for: All consoles): `"auto"` (the default: the D-pad pushes the left
analog stick in N64, PSP and Dreamcast RetroArch games on a handheld without
sticks, the Brick and the Hammer) or `"off"`.
`gameControls.<console>.dpadstick` (the same row with a console picked):
`"on"`, `"off"`, or `""` to follow All consoles. Written into the launch's
one-launch remap file as `input_player1_btn_up/down/left/right = "19"/"18"/
"17"/"16"` (RetroArch's left-stick directions)
([Controls](CONTROLS.md#game-buttons-and-turbo-retroarch-games)).

`gameSwitcher` (Settings → Games & emulators → **Game switcher**, on by default)
is the strip of recent games with save-state pictures: X on
Home (Standard and Hero layouts), Start → Games, search, and the in-game menu's
**Game switcher** row (quits the game, then opens the strip). Off hides the
rows and gives X on Home back. Holding A on a card opens that game's page in the
library without starting it; a short A still resumes the game. Reopening the switcher returns to the card you last looked at, unless a new game was played since.

Settings → **Emulation** writes these custom keys; each value goes into
`retroarch.cfg` (or the core-options file) for one library launch and is undone
when RetroArch exits, like `videoFilter`:

| Key | Default | Meaning |
|---|---|---|
| `raTuningSpeed` | `auto` | **Speed** (handhelds): what the emulators trade for frames, per launch — `fast` (frames skipped only when the handheld falls behind: the cores' `auto` frameskip, PPSSPP's automatic frameskip, Flycast's automatic skip; Mupen64Plus-Next and melonDS threaded renderers, N64 frame duping, DeSmuME JIT, Virtual Jaguar fast blitter, Opera DSP thread; the SNES frameskip under the keys the forks register, `snes9x2002_frameskip`, `snes9x_2005_frameskip` and `snes9x_2010_frameskip` (mainline Snes9x has no frameskip option); run-ahead, preemptive frames and rewind off above the 8/16-bit consoles), `fastest` (plus PSP lazy textures / low curves / nearest texture filtering, Dreamcast DSP off / per-strip sorting / no mipmaps or anisotropic filtering, PCSX-ReARMed's GPU thread on (`enabled`), DeSmuME frameskip 1, no transparency blend on Snes9x (`snes9x_gfx_transp` disabled) or Snes9x 2002 (`snes9x2002_transparency` disabled, "improve frame rate at the expense of rendering accuracy"), the 3DO's CEL lists drawn instantly (`opera_cel_speed` unlimited, the core's "draws each CEL list instantly"; its `opera_dsp_threaded` stays a real key, registered under `THREADED_DSP`/`HAVE_THREADS` by `libretro_core_options.c` and polled by `opera_lr_opts.c`), and every key a level writes goes back through `raScopeApply`'s journal when RetroArch exits, including after a crash, the NES's Blargg NTSC filter off (`nestopia_blargg_ntsc_filter` disabled; Nestopia defaults it to `composite`), the Game Boy's Cosine resampler and Fast colour correction (`gambatte_audio_resampler` cc, `gambatte_gbc_color_correction_mode` fast — both values the core's own text calls the low-end ones), SameBoy's colour emulation and high-pass filter off, VBA Next's frameskip 1 (`vbanext_frameskip`, a key only `USE_FRAME_SKIP` builds have), Beetle Saturn's recommended SH-2 sync window (`beetle_saturn_sh2_interleave` 8, its own "measured gain about 15%"), Kronos's frameskip 1 (`kronos_skipframe`), MAME 2000's own automatic frameskip (`mame2000-frameskip` `auto`, the value that uses the frontend's audio-buffer hint), MAME 2010's frameskip 1 (`mame_current_frame_skip`, whose `vars[]` default is `0`), PUAE's frameskip 1 (`puae_gfx_framerate`, "Not compatible with 'Cycle-exact'") and SupaFaust's horizontal blend off (`supafaust_h_filter` `512`, its default `phr256blend_auto512` blending every 256-wide frame up to 512), ARMSX2's GS at its cheapest (no mipmaps, nearest textures, no trilinear or dithering, minimum blending, GS readbacks ignored, deinterlacing off; the emulated CPU keeps PCSX2's timing), N64 Light graphics), `own` (nothing), `auto` (8/16-bit and handheld consoles `own`; PlayStation, N64, DS, arcade, CD consoles `fast`; PSP, Dreamcast, Saturn, Jaguar, 3DS, PS2 `fastest` on the A133P models, `fast` on the Smart Pro S). MAME 2015 and MAME 2016 (no frameskip key; their throttle is the emulator's own timing), FB Alpha 2012 (only the game's DIP switches), SwanStation (`ResolutionScale` `1`, `TextureFilter` `Nearest`, PGXP off, software `UseThread` already on, no frameskip), Beetle PCE (no frameskip; hires blend `disabled`, palette `RGB`, resampler quality `0`, CPU multiplier `1`) and blueMSX (no frameskip; VDP sync `Auto`, no sprite limit `OFF`) need nothing at any level, as do Stella, ProSystem, vecx and Beetle Lynx — their own option tables already default to the cheap path (`stella2014_color_depth`/`prosystem_color_depth` `16bit` with the low-pass filters and `stella2014_mix_frames` `disabled`, `vecx_use_hw` `Software` with `vecx_res_multi` `1`, `lynx_pix_format` `16`) — so no level writes for them. Only options still at the core's default are written, never into a game's or folder's own options file; JukaHub's PPSSPP gets the PSP's level in `ppsspp.ini` (journal `emu-speed-ppsspp.json`; no frameskip while `SkipBufferEffects` is on, and no level skips the PSP's GPU read-backs, which blacked out games that show a read-back picture); GameCube and Wii follow `gamecubeSpeed`; `raTuning.<console>.speed` is one console's own (`""` follows). Coverage is enforced, not implied: every core in the app's own catalogue (`emuCoreSystems`, `player/emusystems.go` — 78 rows, 97 concrete stems through `emuSpeedCoreAliases`) is either a table in `player/emuspeed.go` (39) or a written no-change reason in `player/emuspeed_coverage.go` (58), and `player/emuspeed_coverage_test.go` fails if a new core is added without one |
| `raTuningAudio` | `auto` | resampling: `auto` (per console), `best` (sinc, high), `balanced` (sinc, lower), `fast` (cc), `own` |
| `raTuningLatency` | `auto` | `auto`, `standard` (RetroArch's own), `low` (2 swap images, automatic frame delay, audio ≤ 64 ms), `lowest` (audio ≤ 48 ms, plus 1 frame of run-ahead on light consoles) |
| `raTuningOverlay` | `own` | `own`, `none`, or the path of an overlay `.cfg` |
| `raTuningSmooth` | `true` | v-sync, audio sync and rate control on, VRR runloop off |
| `raTuningThreaded` | `auto` | Threaded video: `auto` (`video_threaded = false` on the Smart Pro S's A523, RetroArch's own value elsewhere), `on` (`true`), `off` (`false`) |
| `raTuningRumble` | `own` | `own` or 0–100 (`input_rumble_gain`) |
| `raTuningRotate` | `upright` | `upright`, `tate` (FBNeo / MAME 2003-Plus vertical mode), `own` |
| `raTuningPAL` | `false` | the PAL region core option where the core has one |
| `raTuningCrop` | `own` | Crop overscan: `on` (`video_crop_overscan = true` for the launch), `off` (`false`: the whole picture), `own` (RetroArch's own value, which crops by default) |
| `videoFilter` | `auto` | the look (also Emulation → Video filter): `auto` (by console), `unmanaged` (RetroArch's own), `sharp`, `smooth`, `pixel`, `scanlines`, `lcd`, `crt`, `pt` ([Looks](LOOKS.md)) |
| `raTuning.<console>.audio` / `.latency` / `.overlay` / `.look` / `.crop` | "" | one console's own choice ("Adjust for"); "" follows the all-consoles value; `.crop` is `on` or `off` |
| `raTuningFFSpeed` | `own` | **Fast-forward speed**: `own` (RetroArch's own; nothing written), `0` (Unlimited), `1.5`, `2`, `3`, `4`, `5`, `6`, `8`, `10`, or another ratio above 1 (up to 30, one decimal) kept from RetroArch's menu — written as `fastforward_ratio` (`"2.000000"`) for the launch; a speed changed in RetroArch's menu during a library game replaces the key the launch read; `raTuning.<console>.ffspeed` is one console's own (`""` follows) |
| `raTuningN64Graphics` | `auto` | **N64 graphics**: `auto` (Light on the Brick family and wherever the N64's Speed is `fastest`, Full elsewhere), `full` (nothing written), `light` — ParaLLEl N64 `parallel-n64-gfxplugin = rice` + `-gfxplugin-accuracy = low`; Mupen64Plus-Next (GLideN64) `mupen64plus-43screensize = 320x240`, `-EnableFBEmulation = False`, `-EnableCopyColorToRDRAM = Off`. Only keys still at the core's default are set; a widescreen launch keeps Full |

Settings → Controls → **Button layout** (handhelds) stores nothing of its own:
**Xbox** turns Accessibility's `a11y_swap_ab` / `a11y_swap_xy` on (clearing the
per-button keymap) and sets `gameControls.buttons` to `swap-both`, keeping the
old value in `buttonLayoutGamesBefore` (bookkeeping, not exported); **Nintendo**
turns the swaps off and puts that value back. `buttonLayoutHints` (`letters`,
the default, or `roles`; shown under Xbox) is what the hints call a button.

Cheats switched on in Game options → **Cheats** set `apply_cheats_after_load`,
`apply_cheats_after_toggle` and (only when empty) `cheat_database_path` for that
launch, and write the game's cheat file, removed again after RetroArch exits.
A game that starts through a NextUI pak gets `Cheats/<TAG>/<ROM file>.cht` on
the card instead (minarch reads it; nothing in `retroarch.cfg` changes), also
removed after the game; a file of the user's own there wins.

`gameAssist` (Settings → Voice & AI → **Game assistant**, on by default) tells
Juka which library game is being played, or was in the last 30 minutes, and on
a TrimUI makes **Select + R2** in a game pause it and open the voice orb over
it. `gameAssistScreen` (**Juka can see the game screen**, off by default; a
TrimUI with `gameAssist` on) sends the paused game's picture, read from
`/dev/fb0`, with the question to Groq's vision model. `gameAssistSpeak`
(**Read answers aloud in games**, on by default; a TrimUI with `gameAssist`
on) speaks the answer over the paused game whatever `jukaVoice` says
([Voice](VOICE.md#asking-about-the-game-youre-playing)).

`vkVoiceAuto` (Settings → Voice & AI → **Start voice typing when the keyboard
opens**, off by default) starts voice typing as a Chat message's keyboard
opens; password, key, address and search fields never listen
([Voice](VOICE.md#voice-typing)).

`autoStart` (Settings → General → **Start JukaHub at login**) writes exactly
one startup entry and removes exactly that entry again. It is off by default on a
desktop. On a TrimUI the first start switches it on once when nobody has set it
yet (the first-run tour's *Start with your device* step says so and can turn it
off); `autoStartDefaulted` records that this happened, so turning it off is
final and a value set beforehand is never overridden:

| Platform | Hook file |
|----------|-----------|
| TrimUI / CrossMix | `<SD>/System/starts/jukahub-autostart.sh` |
| Linux, macOS | `~/.config/autostart/jukahub.desktop` |
| Windows | `HKCU\Software\Microsoft\Windows\CurrentVersion\Run`, value `JukaHub` (an older `%APPDATA%\Microsoft\Windows\Start Menu\Programs\Startup\JukaHub.cmd` is removed) |

The handheld hook is a `#!/bin/sh` script that never holds the firmware's boot
up and is as safe sourced as it is run. It starts JukaHub the way the stock
menu starts an app: it queues JukaHub in `/tmp/cmd_to_run.sh`. With
`autoStartSkipMenu` on (Settings → General → **Skip the stock menu at boot**,
the default since 2026-11-18) it also puts a one-boot stand-in over
`/usr/trimui/bin/MainUI`, so the firmware's loop runs the queue instead of
opening the stock menu; the switch writes or removes
`Apps/JukaHub/.autostart-keep-menu`, which the hook reads. With it off, once the
stock launcher (MainUI) has been up for two seconds and has stopped writing
(eight seconds at most), the hook closes it, so the
firmware's launcher loop runs `launch.sh` with its own environment and brings
MainUI back when JukaHub exits (a loop that reads the queue first starts
JukaHub before MainUI ever shows; when the menu did show, the queued command
puts black on the screen first and the boot fades in from it, instead of the
menu's last picture staying frozen). It starts JukaHub at most once per boot,
steps aside when JukaHub is already running, when another app (a CrossMix
resume, an app picked in the first seconds) is queued, or when MainUI does not
appear within two minutes, and only falls back to running `launch.sh` itself
(with the launcher loop paused by process id and recorded in
`/tmp/jukahub-paused`, which `launch.sh` resumes when JukaHub exits) when the
loop ignores the queue. A start that
hangs leaves `Apps/JukaHub/.autostart-pending` behind (it goes when JukaHub
exits or has been up for 15 s), and the next boot then stays on the stock menu
once. Each boot is logged to
`Apps/JukaHub/autostart.log`, and a hook written by an older build is replaced
the next time JukaHub starts. Once JukaHub has drawn Home the log gets an
indented `boot times` line, in seconds since the kernel started: when the
firmware's launcher script (`runtrimui.sh`) started, this hook's start and
return, when the loop reached the menu's place (the stand-in ran there), when
the queued command started `launch.sh`, and JukaHub's own start and first frame
(from its `/tmp/jukahub-boot-timing`); the gaps are the stock boot's share. Once
per log it also copies the firmware's launcher script, its `/etc/init.d` start
order and the card's mount line (`boot setup:`), for a report. `System/starts`
is the earliest place the stock boot runs anything from the card without the
device's own storage being changed: it runs once the card is mounted, and
`.tmp_update` (MinUI, NextUI, TortOS 1.x) only works after those systems have
replaced `runtrimui.sh` on the device. Other files in `System/starts` are never touched,
and if the SD card cannot be located the toggle stays off and says why rather
than writing somewhere arbitrary.

`startupAnimation` (Settings → General → **Startup animation**) chooses how a
start is greeted: `power` (the default) plays the full boot only when the
device starts into JukaHub and the quick hello otherwise, `always` plays the
full boot on every start, and `quick` never does. A start counts as a power-on
when the autostart hook's `.autostart-pending` marker is there, when it comes
within the first minutes of the kernel's uptime on a TrimUI with `autoStart`
on and the hook's queued command has started JukaHub in this boot (it leaves
`/tmp/jukahub-autostart.ran`), or when `JUKAHUB_BOOT=1` or `--boot` asks for
it (the Windows and Linux login launchers pass `--boot`; Recovery's restart
drops both) — never when JukaHub has already started since the machine
booted, which the kernel's boot id recorded with each first frame
(`bootId` in `startup-state.json`) tells even across a clock change. The firmware boot logo (Settings → General → **Boot
logo**) keeps its record in `Apps/JukaHub/data/bootlogo/state.json`, not in
`jukauser.json`, and so does **Silent boot** (the bootloader's log level, the
settings it changed, and the user's on/off choice) in
`Apps/JukaHub/data/bootenv/state.json`, beside the copies of the bootloader's
settings saved before each write; see [BOOT.md](BOOT.md#silent-boot).

`bootStyle` (Settings → General → **Boot animation**) chooses what the logo
does in that boot: `cinematic` (it falls from the screen, big, shrinking as it
nears the ground, and crashes onto it, which cracks, with a buzz of the
vibration motor and a knock in the chime), `roll` (it rolls in on its rounded
corners), `image` (the logo still), `classic` (the glass light running round
the pane), `random` (cinematic, roll or classic, a different one each start),
several styles joined by commas (`cinematic,roll`: what **A** on the row's
list of styles checks; one of them each start, never the last start's)
or `none` (the default: no boot animation and no quick hello: the fastest
start, `startupAnimation` then has no effect). Reduce motion switched
on by hand, and battery saver, play `cinematic` and `roll` as `image`; an app
launch plays a short version of the style. With several, the style the last
start played is kept in `Apps/JukaHub/data/bootstyle-last`, not in
`jukauser.json`. See [BOOT.md](BOOT.md).

The startup lock (Settings → Privacy & data → **Startup lock**) keeps four
custom keys. `startupLockSecret` is the salted PBKDF2-SHA256 hash,
`jhlock1$<kind>$<iterations>$<salt>$<key>` with kind `code` (a button code) or
`password`; empty or unreadable means no lock. Set it to `""` on a computer to
remove a forgotten code. `startupLockWhen` is `power` (power-on starts only; the
default on the handheld, detected even with the Quick startup animation),
`start` (every start; the default on a PC) or `wake` (every start and after
sleep). `startupLockFails` counts wrong tries in a row (5 free, then 30 s
doubling to 5 minutes, re-imposed after a restart) and `startupLockPending` (bool)
records a lock that was up and never unlocked, so the next start locks whatever
`startupLockWhen` says. All four are bookkeeping: never exported, never logged.
Voice unlock adds three more: `startupLockVoice` is the spoken phrase's hash,
`jhvoice1$<engine>$<words>$<iterations>$<salt>$<key>` (engine `offline` or
`groq`, PBKDF2-SHA256 over the folded words; empty means no phrase),
`startupLockVoiceMode` is `either` (the phrase or the code), `both` (the code,
then the phrase) or `off`, and `startupLockVoiceMisses` counts misses in a row
(5 rest the phrase until the right code). Removing `startupLockSecret` turns
voice unlock off with it. Bookkeeping too: a change needs the code.

A new hash uses 120,000 PBKDF2 iterations, or fewer when a one-time
measurement on the hashing goroutine says this CPU would need longer than
0.7 s for one (never below 20,000); a stored hash keeps the count it was
written with. Reset settings, a restore from Backup & restore and a
config-history rollback carry all seven keys from the running session instead
of taking the file's, so no settings file can turn the lock off — or on —
without the code.

JukaHub OS keeps its state outside `jukauser.json`, in `Apps/JukaHub/os/`:
`os.json` (`enabled` — launch.sh starts `JukaHub --os-session` when it reads
`"enabled": true` —, `layers` mapping a layer id to on/off, `dropCaches`,
default true), `guard.json` (the OS guard's count of failed starts with layers)
and `layers/<id>/layer.json` (the layer format, see
[JUKAHUB_OS.md](JUKAHUB_OS.md)). A running session writes `/tmp/jukaos/`
(`session.json`, `journal.json`, `stock-once`), which a reboot clears.

Quick Settings (`Ctrl+Q`) writes these keys (reopening the panel puts the focus back on the row last used; Home search lists each Quick Settings row as its own hit, such as "Volume" or "Quiet Mode" found by "night", shows the row's current state in its subtitle like `Quick Settings · 65%` or `Quick Settings · On`, and opens the panel on that row). The Sleep timer row steps Off, 15, 30 and 60 minutes; turning it Off keeps the last length on the row, and one press arms it again. While a timer runs, Home's clock widget shows a small moon chip with the minutes left (for example `15 min left`). The footer battery line reads `Full` instead of `Charging` at 100% on the cable:

| Key | Meaning |
|-----|---------|
| `volume` (0–100) + `volumeSet` | mixer level; written only after you move the slider |
| `brightness` (0–100) + `brightnessSet` | screen brightness, same rule; the header's brightness card writes it too |
| `screensaverTimeout` | idle seconds before the screensaver overlay, cycled by the panel and by Settings → Display → Lock screen after |
| `lowPower`, `reducedMotion`, `fullscreen` | the remaining switches |
| `ledSync` | audio-reactive stick/ring LEDs |

Settings → Sound & haptics → **Night volume cap** writes three custom keys:
`nightVolumeCap` (the cap in percent, `0` = off; the row picks Off or 10–80%),
`nightVolumeStart` (start hour, default `22`) and `nightVolumeEnd` (end hour,
default `7`). While the window is active, every volume change through
Settings, Quick Settings and the volume card stops at the cap. A window that
crosses midnight covers the night and morning; `start == end` turns the window
off.

The `*Set` flags separate "never touched" from a real 0, so a fresh install
never overrides the device's own mixer or backlight on first launch. A level is
only restored at startup when its flag is set. The brightness is restored only
where JukaHub is its sole owner — the software dimmer and a plain Linux
backlight: on a TrimUI the firmware keeps its own level (`"brightness"`, 0–10,
in `/mnt/UDISK/system.json`, which every change made in JukaHub also updates),
and on Windows the system keeps it, so neither is overwritten at launch.

Radio switches are **not** replayed at startup: airplane mode is applied when
you press it, not on every boot, and turning it off restores the Wi-Fi/Bluetooth
state that was active before it was enabled.

Each row picks its backend at runtime from a fixed list: `nmcli` then `rfkill`
for Wi-Fi, `bluetoothctl` then `rfkill` for Bluetooth, `rfkill` for airplane
mode, `pactl` then `amixer` for volume. Brightness goes through the brightness
controller (`player/brightnessctl.go`), shared with the header's sun button: the
Allwinner display driver (`/dev/disp`) on a TrimUI, `/sys/class/backlight`
(only direct children of that directory are ever written, and only the
`brightness` file inside them), WMI or DDC/CI on Windows, and otherwise a
software dimmer that darkens JukaHub's own picture. A row with no backend
renders dimmed with the reason, and pressing it says so instead of pretending
to work.

Dock and ambient settings are plain custom keys, documented in
[Dock & ambient](AMBIENT.md): `ambientMode` (bool, default true) chooses
between the ambient idle screen and the starfield screensaver, `ambientWeather`
(default true) shows the dock forecast, and `ambientPhotos` points the slideshow
at a folder.

Video snaps in the Games Library are two custom keys too, documented in
[Games Library → Video snaps](GAME_LIBRARY.md#video-snaps): `gameSnaps` (bool,
default true) switches the preview on or off, and `gameSnapsDir` (string) points
it at a clip collection outside `data/game-snaps/`. `gameSnaps` is written by
Settings → General → **Video snaps**, whose row shows `On`/`Off` from this key
plus how many of the library's games have a clip (`On · 12`, or `On · none` on a
card with no clips); `gameSnapsDir` has no row, so it is edited in
`jukauser.json` or set by the builder.

`networkScanAuthorized` (bool) records the one-time answer to the scanning
prompt on the three network tools (`naabu`, `httpx`, `dnsx`). Absent or `false`
means the first run of any of them asks again; see
[Toolbox → Network scanning](TOOLBOX.md#network-scanning).

`cookieRetentionDays` (int, 0–3650) is how long a saved browser cookie is kept,
written by Settings → General → **Cookies**. 0 — the shipped value — keeps
the session until the Browser's Forget chip drops it; 7, 14, 30 and 90 are the
steps the row offers, and any other number is honoured as written. The policy is
applied when the session is restored at launch and again whenever the setting
changes; see [Browser → Dropping them after a while](BROWSER.md#dropping-them-after-a-while).
`cookieRetentionLabel` is the same value as display text and is rewritten with
it; `cookieRowLabel` is the row's whole value (`30d · since Oct 12`), derived
from the jar's oldest first-seen stamp and re-seeded on every launch and page
entry, so editing it by hand changes nothing. The row's neighbour, **Forget
now**, writes nothing: it drops the saved
session and the file immediately, exactly as the Browser's Forget chip does.

`browserSearchEngine` (string) is the engine the Browser searches with:
`duckduckgo` (the default, and what an unknown value means), `startpage`,
`google`, `bing`, `brave`, `yahoo`, `mojeek`, `wikipedia`, or `custom`, which uses
`browserSearchCustom` (string): a results address with `%s` where the words go
(one ending in `=` takes them at the end, and a bare host gains `https://`). A
`custom` engine without a usable address searches DuckDuckGo Lite.
`browserHomePage` (string) is the page **Home** and a newly opened Browser
show; empty or absent follows the engine's start page, and a value that is not
a web address is ignored the same way. `browserHomeTyped` (string) is the last
address typed for it, kept so the row can still offer it after another choice.
Settings → **Browser** writes all four (a typed value only when it is usable);
see [Browser → Search engine and home page](BROWSER.md#search-engine-and-home-page).

`browserJavaScript` (bool, default true) lets the Browser run page scripts.
Off, every page is drawn as its server sent it; `false`, `0`, `"false"`,
`"0"`, `"no"` and `"off"` all mean off, and a missing key means on. Settings → Browser
→ **JavaScript** writes it as `"true"`/`"false"`; a hand edit applies from the
next page load. See [Browser → JavaScript](BROWSER.md#javascript).

`browserBlockAds` (bool, default true) is Settings → Browser → **Block ads and
trackers**: `false`, `0`, `"false"`, `"0"`, `"no"` and `"off"` let every page
load all the subresources it asks for and keep its ads on the page; anything
else keeps the filter on, and removes the ads from the page. Sites
excepted one by one (Site info → **Allow ads on this site**, or the Filter
chip) are not Custom keys: they live in `data/browser-block.json`. See
[Browser → Ads and trackers](BROWSER.md#ads-and-trackers).

`browserFullScreen` (bool, default true) draws the Browser's page edge to edge,
with every action in the Select menu instead of the address bar, toolbar,
chip row and shared bars; `false` brings that classic layout back. `false`,
`0`, `"false"`, `"0"`, `"no"` and `"off"` all mean off, and a missing key
means on. Settings → Browser → **Full-screen pages** and the menu's own row
write it as `"true"`/`"false"` and rebuild the screen at once; a hand edit
applies from the next launch or config reload. A `Browser` scene a config
ships itself keeps the layout it was written with. See
[Browser → Full screen and the Select menu](BROWSER.md#full-screen-and-the-select-menu).

`browserWPEVersion` (string) is bookkeeping for the WPE browser on a TrimUI
handheld: the release tag JukaHub last installed into `Apps/WPE`, written by
the install and cleared by its removal. It is not a choice — the WPE browser
is offered, updated and removed from Settings → Browser → **WPE browser**, and
a copy installed by hand is used just the same — so editing the key by hand
changes only what JukaHub believes about updates. See
[Browser → The WPE browser](BROWSER.md#the-wpe-browser).

Time-lapse recording is two custom keys, documented in
[Time-lapse](TIMELAPSE.md): `timelapse` (bool, default true) films every game
launch, and `timelapse_interval` is the seconds between stills (default 20,
clamped to 3–300).

`ledSync` is opt-in and writes only inside `/sys/class/leds`: LEDs exposing
`multi_intensity` or `color`, plus brightness-only LEDs whose names look like
stick or ring lights. The colour comes from the RMS level and zero-crossing
frequency of the PCM the video and music path is already handing to SDL (the
`mic` mode below is the only one that listens), and the audio thread is never
blocked by the lights. The TrimUI stick rings are not in the LED class: they
are driven through `/sys/class/led_anim`: a colour goes through `frame_hex`, or
straight into `effect_rgb_hex_lr` with the `static` effect, when a read-back
proves the driver takes it that way; otherwise the brightness (`max_scale_lr`
or `max_scale`) dips to 0, the effect is re-armed in the dark and the
brightness comes back. The level is always the scale node, and what the rings
showed before is put back when the sync stops or a game takes the screen.
Frames are quantised to 32 steps and unchanged frames are skipped, so the loop
runs at 25 fps without hammering sysfs. Stopping the sync, or quitting the app,
blanks the LEDs instead of leaving the last frame lit. With no addressable LED
the row is dimmed and the toggle refuses with the reason.

The LED policy is the custom key `led_policy` — `audio` (the default), `mic`,
`battery`, `charging`, `temperature` or `custom` — cycled by **LED Mode** in
Quick Settings. `mic` lights the sticks from the microphone: the level is the
RMS above a noise floor that follows the room, times `led_mic_sensitivity`
(`low`, `normal` (default) or `high`), coloured by pitch like `audio`. The
microphone is open only while the lights are on in this mode and JukaHub is on
screen, and a voice feature (voice orb, Voice command, voice typing) takes it
over until it is done; nothing is recorded. Settings → Stick lights → **Lights show** →
**Microphone** and **Mic sensitivity** write both keys. Battery runs red → green across 10–80%, charging breathes green
and goes dark unplugged, and temperature runs green → red across 45–80 °C (read
from the thermal zone, cached for two seconds). Custom uses `led_color`
(`"#rrggbb"`) and an optional `led_effect` of `solid` (default), `smooth` (a slow
six-second glow between about half and full brightness, eased so it never looks
like a blink; Charging breathes on the same curve), `pulse` (two-second
breathing) or `rainbow` (a full hue turn every twelve seconds). On the TrimUI
stick rings JukaHub checks every 10 s whether the driver still reports what it
reported after JukaHub's own write; a real outside change (TrimUI's service on
charge or wake) is painted over once, softly, and after two such changes in a
session JukaHub leaves the rings alone until the lights are switched off and
on. The log's `led` scene names the driver state when the rings are taken and
the reason for every colour written. `audio` keeps a soft glow with nothing
playing.

`autoPerformance` (bool, default `true`) is Settings → **Automatic CPU speed**
on the handheld: the CPU clock ceiling follows the app in front (lower on Home
and the menus, higher for games, video, the Synth and HTML5 games), steps with
how busy the CPU is and remembers each app's level in `auto-performance.json`.
A game's own CPU profile or limit wins; with `powerProfiles` (Full speed while
playing) off it only ever lowers the clock.

`cpuFrequency` (`"auto"` or a clock, default `"auto"`) is Settings →
Performance → **CPU frequency** on TrimUI handhelds, under Automatic CPU
speed. The row writes one of the chip's
own clocks as `"1416 MHz"`; a hand-written value is read like
`powerProfileMaxFreq` (`"1.4 GHz"`, `1416`, `1416000` kHz) and means the
nearest clock the chip has. A clock holds `scaling_max_freq` there and, unless
`cpuFrequencyIdle` (bool, default `false`, **Slow down when idle**) is `true`,
`scaling_min_freq` too. `cpuFrequencyUse` (`"all"`/`"hub"`/`"games"`, default
`"all"`) is **CPU frequency for**: everywhere, only JukaHub's own screens, or
only the games, ports and apps it starts. It holds with Automatic CPU speed on
or off; Faster menus, the clock part of Faster game starts, CPU boost in games
and the Heavy-game boost's clock stand aside where it holds, a game's own CPU
options win, the heat guard still lowers it while the chip or battery is hot,
and the idle screens still lower it. `powerProfileMaxFreq` and `powerProfiles`
do not cap it. See
[DEVICE_TUNING.md](DEVICE_TUNING.md#cpu-frequency-set-by-hand).

`menuBoost` (bool, default `true`) is Settings → Performance → **Faster
menus** on TrimUI handhelds, part of Automatic CPU speed: a press (and a held
button's repeats) lifts the hub's clock ceiling to the top the heat guard
allows and its floor to the first operating point at 75% of the top or above,
for 1.5 s after the last press (4 s after a game hands the screen back, 6 s at
the start, always in the Performance power mode); with the clock up and frames
cheap the menus draw at up to 60 fps, and for those 1.5 s Low power does not
slow the frames. It rests under the Battery Saver power mode or the
low-battery saver, while the chip is warm, on the idle screens and in games;
see [DEVICE_TUNING.md](DEVICE_TUNING.md#faster-menus).
`JUKAHUB_UI_PRIORITY=0` in the environment keeps the screen's thread at the
normal priority for one run.

`gameStartBoost` (bool, default `true`) is Settings → Performance →
**Faster game starts** on TrimUI handhelds. A game's Automatic CPU speed
session begins at the top the heat guard allows, with the floor at 75% of it,
for 8 s before the game's learned level. Those seconds are not learned. For
10 s after the start, the disk holding the game reads ahead 1 MB, JukaHub's
threads run at nice 10 and the lowest best-effort I/O level, and the game's
emulator, core and ROM are read ahead if the warm-up did not already read them.
It rests under the Battery Saver power mode and the low-battery saver. The
clock part also rests with Automatic CPU speed off and on a warm chip. A
library launch's RetroArch settings are synced to the card once, just before
the game starts, whatever this row says. See
[DEVICE_TUNING.md](DEVICE_TUNING.md#faster-game-starts).
`JUKAHUB_GAME_START=0` and `JUKAHUB_LAUNCH_BATCH=0` in the environment turn off
the 10-second window and the single sync, each for one run.

`cpuBoostGames` (`"auto"`/`"always"`/`"off"`, default `"auto"`) is Settings →
Performance → **CPU boost in games** on TrimUI handhelds: three seconds
after a boosted game starts (once its launch script has set its own clock),
parked cores come online and the CPU clock is held at the top of what the
launch may use, the floor too under a dynamic governor, with only the heat
guard moving it. `auto` boosts N64, PSP, Dreamcast, DS, Saturn, Jaguar,
GameCube, Wii and PS2 games, ports and the Heavy-game boost's games; `always`
every game. A game's own CPU options win (its Performance is a boost).
`heatLimit` (`"cool"`/`"standard"`/`"warm"`, default `"standard"`) is **Heat
limit**: where the heat guard starts lowering any game's clock. On Standard
that is per model (Smart Pro 80 °C, Smart Pro S 82, Brick Pro 76, Brick and
Hammer 75; the battery 45 °C on all), 6 °C sooner on Cooler and 4 °C later on
Warmer, always under the kernel's own critical trip; see
[DEVICE_TUNING.md](DEVICE_TUNING.md#cpu-boost-in-games-and-the-heat-guard).
`JUKAHUB_HEAT_GUARD=0` in the environment turns the guard off for one run.

`memorySwap` (bool, default `true` on TrimUI handhelds with 1.5 GB of RAM or
less, `false` with more) is Settings → Performance → **Extra memory
(swap)**: two minutes after start, with no game on screen, JukaHub turns on
compressed swap in RAM (zram, three quarters of the RAM up to 768 MB) when the
kernel has it, then a `jukahub.swap` file on the card below it as overflow: 256
MB, or 3.8 GB when a 1 GB handheld can spare it or the card has more than 16 GB
free (only with its size plus 1 GB free) at swappiness 10. An older, smaller
file is replaced when the card can hold the larger one; any other swap that is
already on is left alone. A card whose file system refuses a swap
file is remembered in `memswap.json` (with the kernel and file system) and not
written again until the switch goes off and on. Off switches JukaHub's own
swap off, deletes the file and puts the swappiness back (with less memory
free than the swap holds it stays on until the next start). See
[LOCAL_AI.md](LOCAL_AI.md) for how the AI's memory check counts it. A game,
port or app that takes the screen switches zram and a swap file already
written on at once instead of waiting for that moment, and never starts
writing the file itself; a write a game pauses keeps its part
(`jukahub.swap.part`) and carries on from its last 16 MB at the next quiet
moment.

`videoMemory` (`"auto"` or a size in MB, default `"auto"`) is Settings → Games
& emulators → **Video memory (VRAM)** on TrimUI handhelds: memory assigned to a
game's graphics. Their GPUs share the 1 GB with everything else and have no
VRAM carve-out, so a size works two ways. When a game, emulator, port or app
takes the screen with less than the size free (MemAvailable plus the share of
free swap the AI's check counts), JukaHub empties its own textures and byte
caches at once, then returns its Go heap, stops its idle helpers (the speech
recognizer unless "Hey Juka" keeps it, the offline AI's server, Piper), the
video link prefetch and the media library scan, and drops the page cache; it
never closes an app. And Windows programs under Wine see the size as the
graphics card's memory: `WINE_D3D_CONFIG` gets `VideoMemorySize=<MB>`, which
wins over the prefix's registry (a profile's own `WINE_D3D_CONFIG` that names
`VideoMemorySize` keeps it). The list offers 64 MB up to half the RAM (512 MB
on the handhelds); a bigger number set by hand still reaches Wine, while the
room kept stays at half the RAM. `auto` assigns nothing: games take what is
free and Wine guesses from the GPU — except that on a 1 GB handheld a game
that starts with under 260 MB free still gets JukaHub's caches emptied and
its idle helpers stopped. See
[DEVICE_TUNING.md](DEVICE_TUNING.md#video-memory-vram).

`launchFreeMemory` (bool, default `true` on TrimUI handhelds with 1.5 GB of RAM
or less) is Settings → Performance → **Free memory for apps & games**:
while an app, port or game JukaHub started runs, apps and games left running
from an earlier run end, the firmware's idle SSH, FTP, Telnet, Samba, SFTPGo,
File Browser and Syncthing servers stop (one with a connection open stays),
JukaHub's Syncthing and idle helpers stop, its caches are emptied and its heap
kept small, the page cache is dropped, the swap goes on and
`vm.watermark_scale_factor` rises to 100; three seconds after the last program
ends — quit or crash — the servers start again from their own command lines
and environments and the values go back (through
`/tmp/jukahub-launch-restore.sh`, which `launch.sh` also runs when JukaHub was
killed). `JUKAHUB_LAUNCH_ROOM=0` in the environment turns it off for one run.
See [DEVICE_TUNING.md](DEVICE_TUNING.md#free-memory-for-apps--games).

`xboxBoost` (bool, default `true`) is Settings → Performance →
**Heavy-game boost** (called Xbox boost until 2026-11-21; the key kept the
name) on TrimUI handhelds: for an Xbox game (hakuX) or a GreenOvercast stream,
the launch runs at full CPU speed even with `powerProfiles` off (a
`powerProfileMaxFreq` cap and the game's own CPU options still apply) with
Automatic CPU speed standing aside, parked cores come online, a devfreq GPU and
memory controller run at full speed, the game's disk gets a 1024 KB read-ahead,
JukaHub frees its caches and idle helpers (and sets up its swap at once in the
first minutes after power-on), the game's process group runs at nice −5, "Hey
Juka" stays closed in the game, and a stream gets Wi-Fi power saving off. All
of it is put back when the game exits; see
[DEVICE_TUNING.md](DEVICE_TUNING.md#heavy-game-boost). Where the handheld plays
GameCube, Wii and PS2 games (`gamecube`, `ps2` below), they get the same boost,
and so do PSP, Dreamcast (NAOMI, Atomiswave), Saturn, Jaguar, N64 and DS games
on the A133P models (Smart Pro, Brick, Brick Pro, Hammer).

`gamecube` (`"auto"`/`"on"`/`"off"`, default `"auto"`) is Settings → Games &
emulators → **GameCube & Wii** on TrimUI handhelds: whether GameCube and Wii
games play here, in RetroArch's Dolphin core. `auto` (**Automatic**) and `on`
play them on every model (since 2026-11-21 Automatic includes the A133P models,
where most games run well below full speed), `off` never (JukaHub then sets
nothing up for them; a Dolphin core installed by hand still starts them).
While they play, JukaHub makes `Roms/GC` and `Roms/WII` on the card and lists a
GameCube and a Wii tile on the Emulators page, the first start of a game sets
the core and Dolphin's system files up, and JukaHub keeps `dolphin.json` in its
data folder: the core file it last installed or checked (so a build from before
the October 2026 freeze fix is replaced once), where that build came from
(`coreFrom`: JukaHub's build for TrimUI or the libretro buildbot; `coreGlibc`:
it starts on JukaHub's glibc), the video driver it wrote into Dolphin's
RetroArch override, and the consoles whose Roms folder it found or made
(`folders`: a folder you delete stays deleted until you press its tile or turn
the setting on again). See
[GAME_LIBRARY.md](GAME_LIBRARY.md#gamecube-and-wii-on-the-handheld).

`gamecubeSpeed` (`"auto"`/`"extreme"`/`"fastest"`/`"fast"`/`"own"`, default
`"auto"`) is
Settings → Emulation → **GameCube speed**: the Dolphin settings each
launch gets, written for that launch and put back when RetroArch exits.
`fast` sets dual core, background shaders, native resolution, the Hardware
renderer (Dolphin's Software rasterizer is not a playable choice on this chip),
VI Skip off, no duplicate frames, deferred EFB copies, no upscale of every EFB
copy at native resolution (`dolphin_efb_scaled_copy` off), the fastest texture cache
(`dolphin_texture_cache_accuracy`), frame timing slept on the timer instead of
spun on the core (`dolphin_precision_frame_timing` off), and no run-ahead,
preemptive frames or rewind; `fastest` adds skipped EFB reads
(`dolphin_efb_access_enable` off), fog off
(`dolphin_disable_fog`), EFB format changes not emulated
(`dolphin_efb_emulate_format_changes` off), GPU texture decoding, Immediate XFB,
Disable EFB to VRAM,
nearest texture filtering (`dolphin_force_texture_filtering_mode`), deferred
EFB invalidations (`dolphin_efb_access_defer_invalidation`), async audio
(`dolphin_call_back_audio_method`), fast disc transfer
(`dolphin_fast_disc_speed`), rush frame presentation
(`dolphin_rush_presentation`) and vsync off; `extreme` adds everything Fastest
does and the last CPU lever of the core's own table that still lets a game
boot — the emulated GameCube CPU at 80% of its clock
(`dolphin_cpu_clock_rate` `0.80`, a fifth fewer emulated cycles) — plus the core's
own on-screen messages off (`dolphin_osd_enabled`) and RetroArch no longer
pacing itself on the audio clock (`audio_sync` off); `aggressive` adds the
fastest clock the core's table takes, 10% (`dolphin_cpu_clock_rate` `0.10`), and
Dolphin's own throttle at unlimited (`dolphin_emulation_speed` `0.0`), with VI
Skip on. It also forces every remaining fast-path switch on: fast depth
calculation, copy filter off, fast texture sampling, fastmem arena, skip GC
BIOS, force progressive, `pal60`, early XFB output, EFB/XFB-to-texture paths,
mipmap detection off, bounding box off, pixel lighting off, vertex rounding off
and per-query enable off. It can freeze an intro or break timing that counts
cycles; the CPU clock row still overrides it, and the row now also offers 20%,
10% and 5% stops. `own` writes nothing of the level (the
frame-skipping and CPU-clock rows still apply); `auto` is `aggressive` on the
A133P (Smart Pro, Brick, Brick Pro, Hammer) and `fastest` on the A523 (Smart
Pro S). **Fast,
Fastest and Extreme write Dolphin's stock VI Skip off** (`dolphin_vi_skip`), not
merely omit it: an old level left `enabled` in the options file, and a level
that omitted the key would preserve that intro-screen stop. A game's own
options file gets the same safety cleanup (JIT, dual core, VI Skip off,
Hardware renderer and Fast/Fastest clearing an old level's clock), while its other values
stay. The JIT's slow correctness modes are cleared with it: exact emulated CPU
caches (`dolphin_main_accurate_cpu_cache` off), the MMU
(`dolphin_main_mmu` off), fastmem (`dolphin_fastmem` on), the DSP JIT on and
waiting for shaders off. Those are Dolphin's fast defaults; the safety table
puts them back when a hand edit or an old compatibility experiment left one at
a per-access interpreter path. The launch no longer forces RetroArch's stats OSD (FPS, frame count and
memory) over the player's preset on a TrimUI: that overlay was drawn over every
frame, and the OSD row is the place to choose it. The core skips VI
updates whenever it is more than 20 ms behind
(`CoreTiming.cpp`'s `UpdateVISkip`/`GetVISkip` at the commit
`player/testdata/coreoptions.json` pins), and a GameCube game on this chip runs
at about 1.9 FPS — a 535 ms frame — so it would skip every frame's VI update,
the update a boot sequence waits on. The `gamecubeFrameskip` row's **On** turns stock VI Skip back on for a launch; **Off** pins it off. Fast, Fastest and Extreme
also write `dolphin_cpu_core = "4"` (JITARM64, which is the core's own default
on aarch64): the core's other two CPU cores are interpreters, and a card whose
options file was left at one of them would run the game at interpreter speed for
no picture gain. The safety table also writes `dolphin_main_accurate_cpu_cache =
"disabled"`, `dolphin_main_mmu = "disabled"`, `dolphin_fastmem = "enabled"`,
`dolphin_dsp_jit = "enabled"` and `dolphin_wait_for_shaders = "disabled"`: exact
CPU-cache emulation and the MMU turn each guest memory access into a slow path,
fastmem is the JIT's direct load/store, and waiting for shaders puts a compile
in front of the first frame. The reading to quote for a title is JukaHub's own: every
GameCube start times RetroArch's command port (one answer per emulated frame)
and leaves the result in `data/shader-speed.json` and a `shader: <rom> with
frameskip: N of 60 FPS (command port)` line in the log — on the card,
`grep 'with frameskip:' /mnt/SDCARD/Apps/JukaHub/errors.txt | tail -n 3`, or the
title's row in Settings → Emulation after the session. Dolphin's own defaults already skip the CPU's
frame-buffer reads (`dolphin_efb_access_enable` off) and format-change
emulation (`dolphin_efb_emulate_format_changes` off), so Fastest only writes
the fast value where a file holds another one, and an `enabled` you set for a
game that needs it stays. `dolphin_no_mipmapping` is not among them: the core
declares it only for macOS builds. Beyond the levels, `gamecubeCpuClock` (the emulated
clock, `1.00`/`0.80`/`0.50`/`0.20`/`0.10`/`0.05`, the core's own stops) and `gamecubeFrameskip`
(`auto`/`on`/`off`, Dolphin's VI Skip) are the player's own rows, written for
one launch; `auto` keeps the level's off and only `on` turns VI Skip on — a
measured frame rate no longer turns it on for a game. The emulated CPU's clock is 100% unless chosen:
at 50% timing-sensitive games stall at their logo. A 50% value left in the
options file by the old half-clock levels is cleared by every speed level:
Extreme writes 80%, Fast and Fastest write 100% where the file still held 50%
or Extreme's 80%; a Core Options 0.80 is treated as the level's trade too, not a
player choice. Choosing 50% (or 0.80) here still writes it for the launch, after
the level. Every option these writers
emit is checked against the cores' own declarations by
`player/coreoptions_test.go`. See
[GAME_LIBRARY.md](GAME_LIBRARY.md#gamecube-and-wii-on-the-handheld).

`xboxSpeed` (`"auto"`/`"fastest"`/`"own"`, default `"auto"`) is
Settings → Emulation → **Xbox speed**: hakuX's own display-only frame
skip, written into the installation's `menu-settings`
(`Data/ports/hakux/menu-settings`) for that launch and put back when the game
ends. `fastest` writes the five integers the port's `menu.c` reads — aspect,
upscale filter, FXAA, colour preset and frame skip — with the first four kept
as the file had them (or hakuX's defaults `0 0 0 0` when it had none) and the
fifth `1`, the value its `hakux_menu_init` takes for Skip 1; `own` writes
nothing; `auto` is `fastest`. A `menu-settings` the menu would not accept is
left alone, and a per-game profile hakuX wrote for a game (`profiles/<TITLEID.VERSION>/menu-settings`)
wins over the installation default, so the player's own skip choice survives.
The previous text is journalled in `xbox-speed-scope.json` before the file
changes and restored after the game, only where the file still holds what
JukaHub wrote. The render scale is not written: its override is keyed by the
disc's certificate. See
[GAME_LIBRARY.md](GAME_LIBRARY.md#xbox-on-the-handheld).

`ps2` (bool, default `true`) is Settings → Emulation → **PlayStation
2** on TrimUI handhelds (every model: Smart Pro, Smart Pro S, Brick, Hammer,
Brick Pro): whether PS2 games play here, in RetroArch's ARMSX2 core. On,
JukaHub makes `Roms/PS2` on the card and lists a PlayStation 2 tile on the
Emulators page; a game's first start (or **PS2 emulator** below it, or that
tile) installs ARMSX2's own Linux arm64 libretro core from ARMSX2's GitHub
releases — with its `resources` folder only for a build from before the
2026-09-08 nightly, later ones carry it in the core — and copies the player's
BIOS (from `Bios/PS2`, `Bios` or another BIOS folder) into `pcsx2/bios` in
RetroArch's system folder; PS2 games also get Heavy-game boost, and **PS2
speed** below it is `raTuning.playstation-2.speed` (see `raTuningSpeed`).
Off, JukaHub sets nothing up for PS2 (a PS2 core installed by hand still
starts the games) and `Roms/PS2` shows as not supported. JukaHub keeps
`armsx2.json` in its data folder: the release (and its day) and core file it
installed, the resources folder it put in place (`resourcesNeeded`: a newer
build whose log asked for the folder all the same gets it), a release whose
core this firmware refused, whether it found or made `Roms/PS2` (`folder`: a
folder you delete stays deleted until you press the tile or turn the setting
on again), what the RetroArch binary was built with (`retroArchVulkan` for the
file `retroArchVulkanStamp` names), and the renderer it last wrote into
ARMSX2's core options with the renderers this core build failed with. See
[GAME_LIBRARY.md](GAME_LIBRARY.md#playstation-2-on-the-handheld).

`ps2Renderer` (`"auto"`/`"Vulkan"`/`"OpenGL"`/`"Software"`, default `"auto"`)
is Settings → Emulation → **PS2 renderer**: the `armsx2_renderer` core
option every PS2 start writes into the options file RetroArch reads for ARMSX2.
`auto` (**Automatic**) picks Vulkan where the firmware has a Vulkan driver and
the RetroArch binary was built with Vulkan and its `khr_display` context, else
OpenGL. ARMSX2 is a Vulkan core, so a RetroArch with Vulkan gets Vulkan and
nothing else from Automatic (Software and OpenGL stay a manual choice). A
start that stops with the renderer failing, or after which the core never
drew (its "Null GS"), names that renderer in the card; a crash in its first
half minute is first retried with ARMSX2's own picture when **PS2 speed** was
Fastest. A value you set in RetroArch's own menu stays. Any other value is
written at every start. Each PS2 start also
gets `driver_switch_enable = "true"` and `video_threaded = "false"` for that
start only.

`ps2EEClockRate` (`"auto"`/`"100%"`/`"75%"`/`"50%"`, default `"auto"`) is
Settings → Emulation → **PS2 CPU underclock**: the emulated EE's clock
(`armsx2_ee_cycle_rate`, ARMSX2's own option). `auto` (**Automatic**) follows
**PS2 speed**: **Fastest** runs the EE at 50%, **Fast** and **Emulators' own**
keep the PS2's clock. A rate pins that clock at every level — `100%` is how a
game that needs its own timing keeps it at Fastest — and the launch writes it
for that start only (journalled and put back when RetroArch exits; the
accurate-timing crash retry, `player/ps2_video.go`, writes the core's own
100%). ARMSX2's own text is that any non-default rate "may crash or make games
run too slow", so only the level that already trades the whole picture for
frames spends it by default. At Fastest, RetroArch also turns `video_vsync`
and `audio_sync` off for that launch.

`ps2CycleSkip` (`"auto"`/`"disabled"`/`"mild"`/`"moderate"`/`"maximum"`, default
`"auto"`) is Settings → Emulation → **PS2 cycle skip** (`armsx2_ee_cycle_skip`,
ARMSX2's own option). `auto` means **Fastest** writes `maximum` when the options
file still holds ARMSX2's default `disabled` (a value set in Core Options stays),
and below Fastest the measured frameskip governor chooses (`mild` for a dip,
`moderate` under 60%, `maximum` under 30%). `disabled` (**Off**) pins no cycle
skip even at Fastest; any other value pins that skip at every level. All are
written for one start only. See
[GAME_LIBRARY.md](GAME_LIBRARY.md#playstation-2-on-the-handheld).

`led_brightness` (int, 0–100, default 100) trims every policy's colour, so it
dims audio, battery, charging, temperature and custom alike; 0 is an off LED. It
is applied to the RGB value rather than to the sysfs `brightness` file, because
brightness-only LEDs derive their level from the peak channel.

`led_juka` (string, default `always`) is Settings → Stick lights → **React to
Juka**: while the voice orb or the in-game assistant is up the sticks show Juka
over whatever `led_policy` shows — cyan following your voice while it listens, a
slow violet breath while it thinks, blue following Juka's voice while it answers
(amber when the answer is a problem). `always` lights the sticks for Juka even
with the LED sync off (the loop runs only while Juka is up and the firmware's
ring state is put back after), `on` only while the sync is on and
`led_brightness` is above 0, `off` never; anything else means `always`.
`led_brightness` trims Juka's colour too while the lights are on.

`led_policy` also takes `screen` (Settings → Stick lights → **Screen
colours**): the sticks follow the colours at the left and right edges of the
picture, read from the framebuffer about twelve times a second (two narrow
strips, never a whole frame), in JukaHub and over games. A new colour shows once
it has held for half a second (the TrimUI rings blink on a colour change); the
brightness follows the scene. `led_screen_games` (bool, default `true`) keeps it
on over games; `led_screen_off_systems` (comma-separated console names as the
library spells them) lists consoles whose games keep the firmware's lights —
**For this console** adds or removes the last game's console.

`led_ind_low_battery` (default `true`), `led_ind_charging` and
`led_ind_standby` (default `false`) are the stick-light indicators: a slow red
pulse at 10 % or less while not charging, a green breath while charging, and a
dim glow while the screen is off or the device sleeps — in that order, over any
`led_policy`, also over games, while the lights are on. `led_ind_brightness`
(10–100, default 60) is their brightness; `led_brightness` does not dim them.
The low-battery warning stays on until 13 %, and the indicators and the charger
reading change only after holding for a few seconds, so a wobbling reading does
not flicker the rings.

`led_games` (bool, default `true`) is Settings → Stick lights → **Lights in
games**. `true` is the usual
behaviour: while a game, emulator, port or app owns the screen the sticks show
the firmware's own colour, or Screen colours. `false` keeps them dark then — no
firmware colour, no Screen colours, no achievement rainbow — while the
indicators above, the in-game battery flash and Juka over a paused game still
light. Back in JukaHub the lights return at once. It applies only while the
lights are on (with them off the sticks are the firmware's).

`display_contrast` (-4…5), `display_saturation` (-5…5), `display_exposure`
(-4…5) and `display_colortemp` (-20…20, negative is warmer), all default 0, are
Settings → Display's picture rows: offsets from the firmware's values of
the display driver's `enhance_contrast`, `enhance_saturation`, `enhance_bright`
and `color_temperature` (`/sys/class/disp/disp/attr`). The firmware's values are
kept in `_display_tune_base` the first time a row moves and written back by
**Reset picture**. The **Picture look** row above them (`display_preset`:
Standard, Vivid, Intense, Warm, Cool or Muted) sets those four offsets as a
look in one press; editing one of the four rows by hand clears the preset. The rows always show: where a node is missing JukaHub draws
contrast, exposure and colour temperature over its own frames instead
(`displaytune_soft.go`, JukaHub's screens only), and Saturation stays greyed.
The nodes are written again after a wake.

`uiFont` is Settings → Display → **Font**: empty or `inter` is the bundled Inter;
otherwise a downloaded face's id (`atkinson`, `andika`, `lato`, `firasans`,
`ubuntu`, `poppins`, `kanit`, `comicneue`, `sharetechmono`, `vt323`,
`silkscreen`, `pressstart`, `notosansjp`) or `file:<name>` for a .ttf/.otf in
the data folder's `fonts` folder (TrimUI: `<JukaHub>/data/fonts`; Windows:
`%APPDATA%\JukaHub\fonts`). Nothing is downloaded until a face is picked —
the one exception is Settings → Accessibility → **Legible reading font**
(`a11y_legible_font`), which fetches Atkinson Hyperlegible, or Andika for a
Russian interface, into the same folder by itself (see
[ACCESSIBILITY.md](ACCESSIBILITY.md#legible-reading-font)) — and a face whose
file is missing draws in Inter.

The hotspot (Tools → Hotspot) keeps its name and password in `_hotspot_ssid`
and `_hotspot_pass`; the underscore keeps them out of exported settings. See
[HOTSPOT.md](HOTSPOT.md).

**Quick Settings → LED Style** edits all four keys — mode, effect, colour and
brightness — with the animation running for a live preview, and writes them
through the same debounced user-config save. The panel also carries the **LED
Sync** switch, so turning the lights off does not require leaving it.

LAN Play is `netPlayEnabled` (default true in the shipped config) with a
user-level override in the custom key `netplay_enabled`, written by the **LAN
Play** switch in Quick Settings. The override only exists once the switch is
used, so an older `jukauser.json` never turns the feature off by omission.
The relay used by **Host online** is the custom key `netplay_relay` (`nyc`,
`madrid`, `saopaulo` or `singapore`; default `nyc`), set with ←/→ on that row.

These user settings came on 2026-11-20 (all in the custom map):

- **RetroAchievements in games** (Settings → Games & emulators → RetroAchievements): `raachEnable`,
  `raachHardcore`, `raachChallenge`, `raachUnlockSound`, `raachScreenshot`,
  `raachEncore`, `raachRichPresence`, `raachBadges` and `raachVerbose` are
  `own` (default: write nothing), `on` or `off`; `raachLeaderboards` is `own`,
  `on`, `trackers`, `notifications` or `off`. A chosen value goes into
  `retroarch.cfg` for JukaHub's RetroArch launches of the owner profile only
  and is undone after the game. Sign in for games writes RetroArch's own
  login once and keeps nothing ([RETROACHIEVEMENTS.md](RETROACHIEVEMENTS.md)).
- **Translate games** (Settings → Voice & AI): `aiTranslate` (off by default),
  `aiTranslateLang` (`auto` = JukaHub's language, or `en`, `es`, `pt-BR`,
  `fr`, `de`, `it`, `ru`), `aiTranslateShow` (`text`, `speech` or `image`, the
  last for a custom service only), `aiTranslateService` (`jukahub` = Groq's
  vision model with `groq_api_key` through a 127.0.0.1-only service while the
  game runs, or `custom`) and `aiTranslateURL` (the custom service; exported
  settings treat it as a secret). For that launch only: `ai_service_*`,
  `network_cmd_enable`, and for text or picture mode `menu_enable_widgets` and
  `video_font_enable` ([GAME_TRANSLATION.md](GAME_TRANSLATION.md)).
- **FN switch, lights and GPU** (Settings → Power & battery, Stick lights):
  `fnSwitchMode` is `off`, `travel` (the old `travelLock` reads as this),
  `mute`, `lights` or `airplane`; `led_follow_screen` (default false) scales
  the stick lights with the screen's brightness; `led_celebrate` (default
  true) plays the rainbow when an achievement unlocks; `gpuBoost` is `auto`
  (default: heavy consoles and ports), `always` or `off`. `fnSwitchAt` and
  `fnSwitchHeld` are bookkeeping ([DEVICE_TUNING.md](DEVICE_TUNING.md)).
- **Idle in games** (Settings → Power & battery) and **Battery in games**
  (Settings → Games & emulators):
  `gameIdleDim` (`"0"` off, `"5"`, `"10"`, `"15"`, `"30"` minutes),
  `gameIdleAfter` (`"0"` off, `"5"`, `"10"`, `"30"`, `"60"` minutes after the
  dim), `gameIdleAction` (`sleep` or `poweroff`), `gameHudBattery` (`off`,
  `low` = once each at 20/15/10/5%, `15` or `5` minutes) and `gameHudClock`
  (bool). Scripts in the data folder's `hooks/idle`, `hooks/extended` and
  `hooks/active` run with `/bin/sh` in name order, 10 s each, with
  `JUKAHUB_IDLE_STATE` and `JUKAHUB_IDLE_WHERE` set ([IDLE.md](IDLE.md)).
- **Idle dim on menus** (Settings → Display → **Dim screen when idle**):
  `idleDimAfter` is the seconds without input before the screen dims (`"0"`
  off, the default; `"15"`, `"30"`, `"60"`, `"120"`, `"300"`). Any button
  brings the brightness back. Shown only where JukaHub can move the backlight.
- **Library and idle screen**: `autoCollections` is a comma list of `last`,
  `played`, `all`, `added`, `unplayed`, `multi`, `genres` (unset =
  `last,played,all,added,unplayed`; `none` turns them all off) for the
  Collections tab's automatic folders; `idleScreenKind` (`stars`, `slides` or
  `videos`) picks the idle screen while `ambientMode` is false and
  `idleScreenImages` (`both`, `box` or `shots`) picks the Game slideshow's
  pictures
  ([COLLECTIONS.md](COLLECTIONS.md), [AMBIENT.md](AMBIENT.md)).
- **Kid & Kiosk mode** lives in `data/ui-mode.json` (`mode` full/kiosk/kid,
  the parent code's salted hash, the whole-console kid list), not in the
  config; the environment variable `JUKAHUB_UI_MODE=full` forces Full mode at
  start ([KID_MODE.md](KID_MODE.md)). Custom hotkeys and aspect ratios live in
  `data/game-hotkeys.json` and `data/game-ratio.json`
  ([GAME_HOTKEYS.md](GAME_HOTKEYS.md)).
- **VNC, Telnet, SMB share and Tailscale** (Tools → Network tools):
  `vnc_port` (default `5900`, env `JUKAHUB_VNC_PORT`), `vncPassword` (made on
  first use, 8 characters; a secret: exports leave it out; New password
  replaces it), `telnet_port` (`23` on the handheld, `2323` elsewhere, env
  `JUKAHUB_TELNET_PORT`; the Telnet password is new each start and never
  saved), `smb_readonly` (default `false`: the SMB share refuses every write;
  its password lives in the data folder's `smb_password`, mode 0600) and
  `tailscaleEnabled` (default `false`: run JukaHub's own Tailscale on the
  handheld, installed on first use) ([VNC.md](VNC.md),
  [SMB_SHARE.md](SMB_SHARE.md), [TAILSCALE.md](TAILSCALE.md)).
- **Syncthing beyond saves**: `syncthingAlsoSync` is a comma list of
  `screenshots`, `recordings`, `music`, `books` and `roms` (unset = saves
  only); `syncthingWebGui` (default `false`) opens Syncthing's web GUI to the
  local network with user `jukahub` and the password on the Syncthing page
  ([SAVE_MANAGER.md](SAVE_MANAGER.md)).
- **PlayStation analog and widescreen**: `gameControls.playstation.analog`
  (`auto`, the default: a DualShock for the games on the analog list on a
  handheld with sticks; `always`; `never`); `raTuning.<console>.widescreen`
  (`true` for `nintendo-64`, `playstation`, `dreamcast` or `mega-drive`;
  unset = off). Per-game `analog` (`dualshock`/`standard`) and `widescreen`
  (`on`/`off`) live in `data/game-emu-extras.json`
  ([WIDESCREEN.md](WIDESCREEN.md)).
- **Look packs and the power-off screen** (Settings → Theme & look):
  `consoleNames` (`international`, the default, `na`, `japan` or `short`;
  display only), `iconPack` (a folder under the card's `Icons`; empty = the
  vector glyphs), `homeTabsStart` (the tab the Tabs Home opens on while
  `homeTabsRemember` is off; unset = Main), `shutdownScreen` (`glass`, the
  default, or `picture`), `shutdownPicture` (`builtin:farewell`,
  `builtin:battery` or a file in the card's `Themes/Shutdown`) and the
  bookkeeping key `lookpackBootLogo` (the boot logo a look pack staged for
  Settings → Boot logo) ([LOOK_PACKS.md](LOOK_PACKS.md)).
- **Juka AI icon** (Settings → General → Juka AI icon): `chatAIIconStyle`
  picks the sparkle avatar beside Juka's answers in Chat, the AI tab's icon
  and the voice orb: `new` (the default: the lit gradient disc with the bold
  sparkle, and the voice orb in the same lit sparkle look) or `original` (the
  flat accent disc with the outline sparkle, and the original glowing sphere
  orb and sizes).

### Substitution

`$name` in any text, color or label is replaced with that variable's value:
`"text": "Hello $tspUsername"`. Lookup order is `custom` first, then the typed
fields, then fonts and font sizes. A name that does not resolve is left as the
literal `$name` so a typo is visible rather than silently empty.

## `scenes`

| Key | Meaning |
|-----|---------|
| `name` | scene identifier; `change_scene:<name>` targets it |
| `icon`, `description` | shown in menus and search |
| `background` | per-scene background color/path |
| `layout` | `"home"` switches to the tile home layout; empty is the standard panel layout |
| `elements` | the widgets on the screen |

### The home screen (`layout: "home"`)

The `Main` scene's `style: "tile"` buttons **are** the home menu cards: each
tile's `text`, `x`, `y`, `width`, `height`, `placeholder` (the card subtitle)
and `icon` customize the card that carries the same name — Continue, Media,
Files, Packages, Apps, Favorites, Browser, Chat, Tools, Emulator, Settings
and Exit. Editing a tile (or hot-reloading the config) moves, resizes, renames
and re-icons the card on the next frame; `trigger` keeps controlling what the
card opens. Coordinates are declared on the 1280×720 design canvas and are
scaled (including the 4:3 handheld profile) like every other scene's
geometry. A tile that names no card is ignored — including a tile with no
`text` at all — and geometry outside the canvas or without a positive size falls
back to the built-in card instead of appearing broken. On this scene `icon` names
the card's glyph exactly (`tools` is the slider glyph, `exit` the power ring); an
unknown name draws the plain ring, and an absent one keeps the card's built-in
glyph. The header cluster (network, weather, clock, update,
notifications) is system chrome re-measured every frame and is not
config-customizable.

### Home arrangements and total conversions

The home screen has six arrangements, chosen with the `homeArrangement`
custom variable. **Settings → Theme & look → Home layout** and the strip at
the top of Home's edit mode ([CONTROLS.md](CONTROLS.md#home-layouts)) offer
five of them: Tabs, Standard, Hero grid, Carousel and Widgets.

| Value | In Settings | What it is |
|---|---|---|
| `tabs` (default when unset; `tab`, `jukaos` and `v2` are read as `tabs`) | Tabs | the Tabs Home of JukaOS v2: a strip of tabs (Front page, Recent, Main, Games, Entertainment, Smart Home, Favourites, Collections) in the top bar over a page of tiles, with a search bar above plain page views — see [HOME_TABS.md](HOME_TABS.md) |
| `custom` (and any unknown value) | Standard | the scene's own tiles decide where the cards are — the arrangement described above |
| `dashboard` | Standard | the built-in composition: the wide Continue card with the smaller cards beside it |
| `grid` | Hero grid | a 4×3 mosaic with the Continue card standing two rows tall as a hero tile and the other ten cards filling the rest |
| `carousel` | Carousel | one row of big cards centred on the focused one and wrapping around, with its title and description under it and a row of position dots; the cards are the tiles of `homeTiles` (below), in order, all at one size |
| `widgets` | Widgets | a grid of square cells, seven across, holding the tiles of `homeTiles`, each at its own size: Home cards, Start-menu entries and info widgets; three rows fit on the screen and the grid scrolls past them |

`dashboard` and `grid` ignore the tiles' `x`/`y`/`width`/`height` (and their
titles and icons) while they are in force, and **never rewrite them**: the
scene's elements are left exactly as authored, so switching back to `custom`
puts the user's arrangement back untouched. That is what makes an arrangement
safe to try. `carousel` and `widgets` leave the scene alone too: what they
show, and what edit mode changes, is `homeTiles`. Standard and the Hero grid
cannot be edited on the device; **Edit Home** (L2 on Home) opened on one of
them switches to Widgets first, and back again when editing ends with nothing
changed.

The Tabs Home keeps its own state in these custom variables:
`homeTabViews` (`"<tab or folder>=<view>"` pairs split by `;`, views `grid`,
`row`, `list`, `carousel`, `compact`, `backdrop`, `minimal`, `library`; folder
keys `store` and `col:<id>`), `homeTabViewsLibrary` (the same, kept apart for
while the Library theme is on; a page it does not name is in the `library`
view), `homeTabsShown` (the tab IDs in order,
comma-separated, `-` before a hidden one; an older order that does not name
`front` gets Front page put at the front, any other unnamed tab is shown at
the end except `tools`, hidden until named), `homeTabsGridRing` (`true` by
default: the ring round the selected tile), `homeTabsRemember` (`true`
by default: open on the last tab; `false` opens on Front page) and `homeTabLast` (the
tab to come back to — bookkeeping, left out of the config document). Three
more set its look, each a row in Settings → Theme & look and on the Tabs
Home's arranging sheet (L2): `homeTabsPosition` (`top` by default: the tab
strip sits in the top bar; `bottom` puts it in a bar of its own over the
button hints; only the Tabs Home reads it), `homeDimArt` (`true` by default:
on the Tabs Home and in the Games library every cover but the selected one is
drawn darker and greyer; `false` shows them all in full colour) and
`listEdgeFade` (`true` by default: a long list or grid fades into the page at
an edge with more past it; `false` cuts it off at the edge). Both switches
read `on`, `off`, `1` and `0` too. Its Games
tab reads `homeTabsEmuClean` (Settings → Theme & look → **Hide emulators
without games**): `auto` (the default) hides consoles with no games and dims a
console whose games have no emulator with an Install badge; `all` lists every
console this device has an emulator for, empty ones as "0 games" (`on`, `off`,
`true` and `false` are read too). Collections and non-game favourites live in
`collections.json` ([Other JSON stores](#other-json-stores)). The keys, tab
IDs and examples are in [HOME_TABS.md](HOME_TABS.md#settings-keys).

An experience pack's `homeLayout` takes the same values, `tabs` included: the
pack switches to the Tabs Home, and its card reads "Home: Tabs" over a miniature
of the tab strip. A pack picks the arrangement, never the tiles: on `carousel`
or `widgets` Home shows the user's own `homeTiles`, on `tabs` the user's own
tabs, favourites and collections.

In **Settings → Theme & look**, Colour and Home layout are independent choices.
Colour presets never move a card. The five Home layouts are Tabs, Standard,
Hero grid, Carousel and Widgets. Built-in combinations that only paired a
palette with a layout are hidden from the gallery; saved IDs still work. A
theme file in the themes folder can still set an arrangement and appear under
Styles:

```json
{"name": "Paper tiles", "arrangement": "grid",
 "background": "#f6f1e7", "buttonColor": "#e8dfcd", "...": "the rest of the colours"}
```

The console- and phone-inspired looks (**PS5 Style**, **PS4 Style**, **iOS
Style**, **Android Style**, **Switch 2 Style**, **Switch 2 Style Dark**,
**Xbox Style** and the classic consoles) appear under Styles. They also set
the tile corners and the focus ring; PS5 Style turns the Carousel into the
console's welcome hub (a row of icon tiles over trophy pills and a board of
info cards), PS4 Style reshapes the row as a top-left *shelf* over the
console's information strip, **iOS Style** and **Android Style** turn it into
a phone home screen (a paged app grid over a dock, with page dots), and the
Switch 2 looks as the console's home screen (an edge-scrolling *strip* of
square tiles led by your recent games, over a line of round buttons). **Library** (`convert-library`) dresses the Tabs Home as a
media library: every page in the Library view (a featured banner over a row of
posters, `homeTabViewsLibrary`), a big clock in the wordmark's place and the
tabs in one capsule (`"carouselStyle": "library"` with `"arrangement": "tabs"`).
A theme file can use the same optional keys: `carouselStyle`, `tileRadius`,
`focusRing` and `focusRing2`. See [THEMES.md](THEMES.md#styles-and-layouts).

### Home tiles (`homeTiles`)

The Carousel and Widgets arrangements show one ordered list of tiles, the
`homeTiles` custom variable. Home's edit mode writes it after every finished
change (a drop, a resize, a removal, an addition, a reset) and when editing
ends, so it seldom needs writing by hand. The value is a list of entries
joined by `;`. Each entry is a tile reference, optionally followed by `@` and
a size in grid cells written `WxH` (width, a lowercase `x`, height):

```text
continue@3x2;media@4x1;emulator@2x1;packages;apps;favorites;browser;chat;tools;files;settings;w:clock
```

That is the default list, and what **Reset** in edit mode puts back. On the
seven columns it packs into exactly three rows: Continue 3×2 at the top left,
Media 4×1 beside it, Games 2×1, Packages and Apps under Media, and Favorites,
Browser, Chat, Tools, Files, Settings and the Clock widget along the bottom.

| Reference | Tile |
|---|---|
| `continue`, `media`, `emulator`, `packages`, `apps`, `favorites`, `browser`, `chat`, `tools`, `files`, `settings` | a built-in Home card (`emulator` is the Games card) |
| `w:clock`, `w:weather`, `w:battery`, `w:storage`, `w:nowplaying`, `w:calendar`, `w:playtime` | an info widget |
| `w:mostplayed` | **Most played**: the game with the most play time, its cover and hours; **A** starts it (Playtime while nothing has been played) |
| `w:thismonth` | **This month**: game time this calendar month and how many games; it waits for network time on a handheld whose clock is not set yet. **A** opens Playtime |
| `game:<ROM path>` | a game pinned to Home (Pin to Home in the game options or the game page's More): its cover and name; **A** starts it the way the library does. The path keeps its spelling; a rename moves the pin and a delete removes it |
| `w:wifi`, `w:bluetooth`, `w:power` | a quick control: **A** switches Wi-Fi or Bluetooth on or off (the tile shows the network, or how many devices are connected), or opens the power card — Sleep, Restart and Power off on the handheld, Exit on a desktop. Where the radio cannot be switched (Windows, macOS) the tile opens the Wi-Fi or Bluetooth page instead |
| `app:scene:<Scene>` | a screen row of the Start menu, by the scene's `name` (`app:scene:Weather`) |
| `app:do:<Start menu entry>` | an action row of the Start menu — a tool, a device action, a plugin's button — by its label (`app:do:Wi-Fi Networks`) |

The Start menu's "Send to …" rows cannot be tiles. Inside a reference, `%` is
written `%25`, `;` is `%3B` and `@` is `%40`. The **Add** tile edit mode shows
(`edit:add`) is never stored.

The grid's cells are square (160 × 152 design pixels, seven across the
1216-pixel body) and a tile can be any whole number of them: 1 to 7 across and
1 to 3 down. Two have a floor. In edit mode **X** starts resizing the focused
tile and the D-pad grows or shrinks it a cell at a time; a click on its size
tab steps through 1×1, 2×1, 2×2, 3×2, 4×2 and 3×3. An entry without `@` (and a
newly added tile) has the tile's default size:

| Tile | Default | Smallest |
|---|---|---|
| `continue` | 2×2 | 2×2 (shorter, its chip, progress bar and button would collide) |
| `media` | 2×1 | 2×1 (its waveform needs the second column) |
| `w:calendar` | 2×2 | 1×1 |
| `w:nowplaying` | 2×1 | 1×1 |
| `w:mostplayed` | 2×1 | 1×1 |
| every other card, widget, `app:` and `game:` tile | 1×1 | 1×1 |

A stored size outside those limits is clamped to them (`@9x5` becomes the
largest the grid allows). The carousel draws every tile at the same size, so
sizes only matter on Widgets.

Reading the value is tolerant, so a hand edit never breaks Home:

- a missing or blank `homeTiles` is the default list; `none` is an empty list,
  and Home then shows just the **Add tiles** tile;
- blank entries are skipped, unknown cards are dropped, a reference that
  repeats keeps its first place, and at most 64 tiles are read (edit mode
  stops adding at 64);
- a `w:` widget this version does not know (a typo, or one a newer version
  saved) is kept, drawn dimmed with "Not available here", and keeps its stored
  size, so editing Home here never deletes it;
- an `app:` tile is kept even when its screen or entry does not resolve on
  this device right now: it is drawn dimmed with "Not available here" and
  works again wherever it resolves. The name after `app:scene:` / `app:do:`
  is matched without regard to case.

Tiles are placed in list order, row by row on seven columns: each goes at the
first place after the previous tile where it fits, wrapping to the next row,
and a hole left beside a wide or tall tile is never filled from further down
the list, so the reading order is always the list order.

### Top bar (`headerLayout`)

The order of the controls on the right of every top bar, and which are hidden,
is the `headerLayout` custom variable; Edit Home's **Top bar** row writes it
([CONTROLS](CONTROLS.md#edit-home)). It is a comma-separated list of ids, left
to right; a leading `-` hides that control:

```
brightness,volume,-bluetooth,wifi,weather,clock,battery,media,update,trophies,bug,notifications
```

| Id | Control |
|----|---------|
| `brightness` | the brightness button (sun) |
| `volume` | the volume button (speaker) |
| `bluetooth` | the Bluetooth button |
| `wifi` | the Wi-Fi meter (or the Offline badge) |
| `weather` | today's high / low |
| `clock` | the clock (the calendar button) |
| `battery` | the battery gauge |
| `media` | the now-playing / output chip |
| `update` | the release offer, while one is advertised |
| `trophies` | the trophy room's cup |
| `bug` | Report a bug |
| `notifications` | the notification bell (cannot be hidden) |

Missing or blank is the shipped order above with nothing hidden, and Reset
stores it that way. Ids are read without regard to case; unknown ones and
repeats are skipped, a `-` on `notifications` is ignored, and a control the
list does not name goes back after the one that comes before it in the
shipped order. A control is still only drawn while it has something to show
(no forecast, nothing playing, no release offered), and a crowded bar drops
parts the usual way.

### Quick Settings (`quickSettingsLayout`, `quickSettingsTiles`)

Edit Quick Settings (**L2** in the panel, [CONTROLS](CONTROLS.md#edit-quick-settings))
writes two custom variables:

- `quickSettingsLayout`: `tiles` (the default: a four-column grid), `compact`
  (six columns of icon buttons) or `list` (one row per button). Anything else
  is `tiles`.
- `quickSettingsTiles`: the buttons in order, joined by `;`, each with an
  optional `@WxH` size in grid cells, and a leading `-` on a hidden one:

```
wifi;bluetooth;-airplane;vpn;volume@4x1;brightness@4x1;lowpower;quiet;music
```

| Id | Button | Default size |
|----|--------|--------------|
| `wifi`, `bluetooth`, `airplane`, `vpn` | the radio switches | 1×1 |
| `volume`, `brightness` | the sliders | 2×1 |
| `lowpower`, `quiet`, `music`, `magnifier`, `ledsync`, `motion`, `fullscreen`, `lanplay` | Low Power, Quiet Mode, Background music, Magnifier, LED Sync, Reduced Motion, Fullscreen, LAN Play | 1×1 |
| `powermode`, `lock`, `spatial`, `ledmode`, `experience`, `sleeptimer`, `autooff` | Power Mode, Lock screen, Spatial audio, LED Mode, Experience, Sleep timer, Auto power off | 2×1 |

**Sleep timer** steps through Off, 15, 30 and 60 minutes with A or Left/Right (L1/R1 on the List): a non-zero stop arms the handheld sleep timer (which saves a running game and powers off at the end, `player/sleep_timer.go`) and Off cancels it. While it runs the row shows the minutes left and is tinted like a switch that is on.
| `networks`, `btdevices`, `ledstyle`, `legend`, `closeall`, `power` | Wi-Fi Networks, Bluetooth Devices, LED Style, Controller Legend, Close all apps & games, Power | 1×1 |

Sizes run from one cell (two across for the sliders) to six across and two
rows; the four-column Tiles grid draws anything wider than four across its
whole width, and the List ignores sizes. Missing or blank is the default
order above with nothing hidden, and Reset stores it that way. Ids are read
without regard to case; unknown ones and repeats are skipped, and a button the
list does not name goes back after the one that comes before it in the default
order. A button this device does not have (Bluetooth Devices without
bluetoothctl, Auto power off without an RTC wake-up) keeps its place in the
list and is simply not drawn.

### Background music (`bgMusic`, `bgMusicSource`, `bgMusicVolume`, `bgMusicSelectedPath`)

Settings → Sound & haptics writes the background-music custom variables.
`bgMusic` is the switch (`"true"` / `"false"`; missing is off). `bgMusicSource` is the music:
`calm`, `lofi` and `chip` are the built-in songs, `synth` plays the Synth's
saved `synth.json` (its demo when there is none) and `library` shuffles the
music library's songs (not videos or audiobooks), falling back to the downloads
music folder. `selected` plays the file or shuffles the folder stored in
`bgMusicSelectedPath`; users choose either through the Files picker in Sound &
haptics, and a folder includes supported audio in its subfolders. An unknown
source is `calm`. `bgMusicVolume` is 0–100 (missing is 40). The music pauses
while a game, the music player, a video, the Synth, Quiet
Mode, the voice orb, dictation or an alarm has the speaker, and while the
screen sleeps. `library` and `selected` need ffmpeg already installed (it is
never downloaded for this) and otherwise play `calm`.

### Notifications during videos (`notifyDuringVideo`)

Settings → General → **Notifications during videos** writes `notifyDuringVideo` (`"true"` / `"false"`; missing is
off). Off, a full-screen video that is playing is not interrupted: toasts that
do not answer a button press (pressed at most 1.5 s before) wait out their time
unseen, still filed in the bell, and when the video pauses, stops or leaves full
screen one line says how many came in. Errors always show. On, those toasts show
over the video, and so do new chat messages (Discord, Juka's answers) as
"Sender: message" toasts. Quiet Mode still holds every toast.

### Quiet hours, notifications while playing and chat messages in game (`notifQuietHours`, `notifWhilePlaying`, `chatNotifyInGame`)

Settings → General writes `notifQuietHours`, `notifWhilePlaying` and
`chatNotifyInGame`; the in-game menu (Select + L2) also turns
`chatNotifyInGame` off and on.

- `notifQuietHours`: `""` (off, the default) or `"<from>-<to>"` in whole hours,
  `"22-7"` for 22:00–07:00 (the window may run past midnight). Inside it, toasts
  that do not answer a press wait in the bell, as during a full-screen video;
  errors always show. The window only counts once the clock is set (the
  handheld boots before NTP).
- `notifWhilePlaying`: `"after"` (the default: the one-line summary when the
  game hands the screen back, now counting new unread rows), `"over"` (each
  toast drawn into RetroArch, PPSSPP and Remote Play games by In-game
  indicators; the summary still comes when they are off) or `"bell"` (nothing
  shown).
- `chatNotifyInGame`: `"true"` (the default) or `"false"`; a new Chat
  message is drawn over RetroArch, PPSSPP and Remote Play games as it arrives,
  even with In-game indicators off (the launch hook is loaded either way). The Settings
  → General **Chat messages in game** row and the in-game menu (Select + L2)
  row turn it off and on; "Notifications while playing: Only in the bell"
  holds it too.

The notification centre keeps its unread rows, warnings, errors and rows with an
action in `notifications.json` in the data folder (at most 50 rows; a file over
256 KB or of another version is ignored).

### In-game indicators (`ingameHUD`)

`ingameHUD` (`"true"` / `"false"`; missing is off; Settings → Games &
emulators → In-game indicators) puts JukaHub's `bin/libjukaosd.so` in
`LD_PRELOAD` (with `JUKAHUB_OSD` naming its file in `/tmp`) for RetroArch,
PPSSPP and PS Remote Play streams JukaHub starts, on a handheld only. The hook
draws volume,
brightness, low-battery and (with `notifWhilePlaying` `"over"`) notification
cards over the game's frames (and new Chat messages while `chatNotifyInGame` is
on, even with the switch off). Even when In-game indicators is off, the hook
draws a large launch hint over each RetroArch, PPSSPP or Remote Play game for
8 seconds: **Hold Select + L2** opens the JukaHub menu and **Press Select + R2**
opens JukaHub AI. Without
the library the switch says it comes with the next package.

### Video over games (`videoOverGame`)

`videoOverGame` (`"true"` / `"false"`; missing is on; the in-game menu's **Video over
games** row) lets a video started from the in-game menu's **Video overlay** stay
over RetroArch and PPSSPP games started with the hook library that draws the
video picture (`bin/libjukaosd.so` with the `JKOSD02` marker): when the menu
closes, the game runs on and the video keeps playing in the game's own corner,
about 11 frames a second written to the hook's file in `/tmp` (the hook hides
the picture by itself when JukaHub stops writing it). The same launch keeps
the shared sound mix open (musicgame.go) and keeps the video's output on it (the
output music plays through), so the video is heard under the game; a music
track playing at the launch or started in the menu shares the same mix. Off,
a video closes when the menu closes and the launch plans no shared mix for it.
A game that does not share its sound card (a Bluetooth headset, a firmware
that routes its own sound, the hook library missing or older) shows the picture
without sound under the game; a message says so when the video starts. The switch
applies from the next game the library starts.

### Glass and screen vision (`glassStyle`, `jukaSeesScreen`)

Every Settings section shows every row it has: there is no "More settings"
fold and no "Show all settings" switch, and an older config's
`settingsShowAll` key is ignored. Where a row is shown is decided by one
table, `setPlan` in `player/setplan.go`: the rail's order (in five clusters
with a hairline between them), the headings on each page and the rows under
them. Date & time is a group of General, the on-screen keyboard's row and
RetroAchievements are groups of Controls and of Games & emulators, Kid &
Kiosk mode is a group of Privacy & data, and the processor, memory and heat
rows have their own page, Performance, on a handheld. A row that only works
while a switch above it is on (the temperature unit under Weather, the sound
levels under Interface sounds) is shown only while that switch is on. None of
this changes a key: the plan moves rows, not settings.

- `glassStyle` (`"classic"` default, or `"realistic"`): Settings → Display &
  theme → Glass. See [THEMES.md](THEMES.md#glass-style).
- `jukaSeesScreen` (`"off"`, `"ask"` default, or `"always"`): Settings → Voice & AI → Let
  Juka see the screen. See [VOICE.md](VOICE.md#asking-about-whats-on-screen).

## `elements`

| Field | Type | Notes |
|-------|------|-------|
| `type` | string | see the table below. An unknown type is logged and skipped |
| `text` | string | label/caption/button text |
| `x`, `y` | number or numeric string | accepts `30` and `"30"` (a `px` suffix is tolerated) |
| `width`, `height` | string or int | accepts `"280"` and `280`; surrounding spaces are ignored, while a `px` suffix, a fraction or a negative size falls back to the element's default |
| `color`, `bgColor` | string | hex, or `$variable` |
| `font` | string | role name from `variables.fonts` / `fontSizes` |
| `opacity` | 0–1 | absent means opaque; an explicit `0` is invisible |
| `trigger` | string | what pressing the element does; see below |
| `triggerTarget` | string | target of the trigger (scene name, URL, video, plugin name) |
| `triggerValue` | string | second argument (action name, tab, category, default toggle state) |
| `sceneChange` | string | shorthand for `change_scene` with this target |
| `variable` | string | the config variable the element reads or writes |
| `listVariable` | string | variable a list element draws from |
| `columns`, `rows` | int | grid/list geometry |
| `placeholder` | string | input hint text |
| `style` | string | `"tile"` renders the OS-style app tile |
| `icon` | string | glyph name for a tile: a home card's name (`media`, `files`, `tools`, `exit`, …), an explicit tile glyph (`disk`, `cache`, `clock`, `logs`, …), or empty to let the label pick the picture |
| `source`, `jsonPath` | string | data source for text/list elements |
| `autoRefresh` | bool | re-run the trigger on a timer where supported |
| `image`, `video` | string | media path/URL |
| `mediaVariable`, `videoVariable` | string | variable holding the media URL |
| `externalAppPath`, `externalAppReturn` | string | program to launch for `external_app` |
| `variableChange`, `variableChangeValue` | string | variable to set when the element is activated |
| `command` | string | command run by command-style elements |

### Element types

| Type | What it draws |
|------|---------------|
| `label` | text line |
| `button` | focusable button; runs its trigger |
| `toggle` | on/off switch bound to `variable` (default from `triggerValue`) |
| `input` | text field bound to `variable` |
| `searchresults` | YouTube result list |
| `dynamiclist` | list from `listVariable` (files, IPTV channels, apps, packages) |
| `textlog` | scrolling text from a variable (logs, plugin list, command output) |
| `textbrowser` | system/web/binary data browser |
| `piechart` | disk usage chart |
| `favorites` | saved favourites |
| `unitconverter` | unit conversion panel |
| `chat` | JukaLand chat |
| `shortslist` | YouTube Shorts grid |
| `canvas` | canvas sandbox |
| `packagelist` | Package Manager list: registry packages on the left, the focused one's details on the right, and a ✓ on the rows already on the card; pressing an installed row offers Reinstall / Remove / Cancel |
| `recent` | recently played |
| `image`, `video` | image and video elements |
| `themegallery` | theme preset picker |

### Triggers

| Trigger | Action |
|---------|--------|
| `change_scene` (or `change_scene:<Scene>`) | open another scene |
| `back`, `go_back` | same as B / the header back pill |
| `exit` | graceful shutdown (persists favourites first) |
| `set_variable` | write a value into a variable; `fullscreen`, `buttonColor`, `labelColor` and `weatherUnit` act immediately |
| `save_config` | save settings and confirm with a toast |
| `theme_preset` | apply the theme named in `triggerTarget` |
| `yt_search`, `youtube_search`, `youtube_smart`, `youtube_trending`, `youtube_play`, `play_video_from_var`, `play_focused`, `shorts_fetch`, `shorts_play`, `shorts_refresh` | YouTube search, trending, playback and Shorts |
| `shorts_open` | open the Shorts feed, pre-load it and start playing (the Media scene's **Shorts** button) |
| `custom_link`, `ip_stream`, `play_video_from_var` | play a typed/pasted URL, a stream URL, or a URL held in a variable |
| `music_player`, `podcast_load`, `iptv_load` | audio player, podcasts, Live TV playlists |
| `canvas_run`, `canvas_clear`, `canvas_open`, `jukaland_init` | canvas sandbox and JukaLand |
| `unit_convert`, `unit_swap`, `unit_category` | unit converter |
| `fav_tab`, `fav_play`, `fav_remove` | favourites tabs (`videos`/`recent`/`files`/`iptv`), play, remove |
| `fe_list`, `fe_up` | file explorer: list the current directory, go up one level |
| `app_refresh`, `app_open_folder` | rescan the Apps list, open the apps folder |
| `chat_send`, `chat_clear`, `groq_chat`, `discord_connect` | chat and assistant |
| `attach_image`, `send_to_chat` | files for the chat: `attach_image` opens Files to pick files (any kind, despite the name) for the chat tab on screen; `send_to_chat` puts the focused Files row in the community tab's tray and opens the chat — see [Sending files](CONTROLS.md#sending-files) |
| `tick`, `add_ticker`, `clear_tickers` | stock/crypto tickers |
| `netspeed_run`, `benchmark_run`, `benchmark_random`, `hw_load`, `cron_load`, `cron_startup` | network test, benchmarks, hardware info, scheduled tasks and startup items |
| `terminal_run`, `emulator_run`, `external_app` | run a command, an emulator, or an external program |
| `log_export`, `log_clear` | export or clear the app log |
| `cache_clear` | clear the on-disk cache |
| `plugin_action`, `plugin_refresh` | run a plugin action, rescan the plugins directory — see [Plugin API](PLUGINS.md) |
| `packages_refresh` | re-fetch the Package Manager's registry |
| `textbrowser_refresh` | reload the textbrowser from its source |
| `textbrowser_system`, `_zeroconf`, `_json`, `_processes`, `_network`, `_temps`, `_services`, `_files`, `_copy`, `_clear` | textbrowser data sources and clipboard |
| `tools_open`, `processes_open`, `wifi_open`, `ip_open`, `ip_add`, `ip_fetch` | the built-in tool panels (including the [Wi-Fi picker](WIFI.md)) |
| `companion_open` | the phone companion QR card (toggles) |
| `ftp_toggle`, `ftp_start`, `ftp_stop`, `ssh_toggle`, `ssh_start`, `ssh_stop` | FTP and SSH/SFTP servers |
| anything starting with `http://` or `https://` | opens the URL in the system browser |

On the Tasks screen, **Refresh** (`cron_load`) updates both scheduled tasks and
startup items; **Startup** (`cron_startup`) updates only startup items. On
Windows, scheduled tasks come from a read-only `schtasks /query` and only the
first entries fit in the panel; open Windows Task Scheduler for the full list.
Windows startup-item scanning is not supported. On Linux, the viewer reads cron
and systemd information and checks common startup locations.

An unrecognised trigger does nothing (and is not logged as an error), so a
config from a newer builder degrades to an inert button instead of a crash.

---

## Power tools data

**Tools → Power tools** keeps its own small files next to `jukauser.json`.
They are plain JSON/text so they can be backed up or edited over FTP/SFTP.

| File / setting | Meaning |
|----------------|---------|
| `power-scripts.json` | Saved snippets, an array of `{"name": "…", "command": "…"}`. Built-ins are compiled in and cannot be deleted |
| `power-bench.json` | Benchmark entries (`device`, `kind`, `write`, `read`, `at`, `version`), newest 50 kept, sorted by the slower of read/write |
| `power-config-history/` | The 20 newest `jukauser.json` snapshots. A save only creates one when the content changed |
| `variables.Custom.powerSyncSource` | rsync source folder; defaults to the JukaHub folder when unset |
| `variables.Custom.powerSyncTarget` | rsync target: a folder or `user@host:/path` |
| `variables.Custom.powerBenchURL` | Optional HTTP(S) URL returning a JSON array of benchmark entries for the online board; `JUKAHUB_BENCH_URL` wins when both are set |

Snippets run through `sh -c` (or `cmd /c` on Windows) with a 30-second
timeout and the app's permissions. rsync is invoked directly with `-az
--itemize-changes`, never through a shell, and never with `--delete`.

## Other JSON stores

The config is not the only file the player writes. Everything below holds work
the user did in the app, so every one of them is written through `AtomicWrite`
(compact `marshalStoreJSON`, temp file, rename, `.bak` of the previous version)
and read through `readJSONWithBackup`, which falls back to the `.bak` the writer
leaves beside it. A store that is damaged *and* backupless is logged as such —
none of these start empty without a line in the log. Per-save `fsync` is off by
default for speed (a single `sync` at exit flushes all stores); set
`JUKAHUB_SYNC_STORES=1` to fsync every write.

| File | Holds |
|------|-------|
| `favorites.json` | favourites from before they moved into `jukauser.json` (older cards) |
| `game-options.json` | per-game overrides: CPU ceiling, core, launch flags |
| `auto-performance.json` | Automatic CPU speed: the clock level each game and screen settled at (safe to delete) |
| `game-recents.json` | the Continue row |
| `game-cheats.json` | Game options → Cheats: the cheat file used per game and the switched-on cheats |
| `artwork-aliases.json` | Game options → Name for covers: the title each game's box art is looked up by, read before the built-in aliases. Hand edits are fine; a file JukaHub cannot read is never overwritten ([Games Library → Choosing a cover by hand](GAME_LIBRARY.md#choosing-a-cover-by-hand)) |
| `cheats-pending.json` | one-launch cheat files not yet removed after RetroArch exited (repair record) |
| `musicfavorites.json` | starred tracks |
| `music-playlists.json` | named playlists saved from the audio player |
| `theme-catalog.json` | cached copy of the community theme index, so the Theme library browses offline |
| `theme-updates.json` | which installed themes came from the gallery and a hash of what was written, so a new gallery version can be told apart from your own edits (safe to delete: installed themes are re-adopted, and any that differ from the gallery count as edited) |
| `audioresume.json` | audiobook/podcast positions and playback speed; `bookSpeeds` keeps each audiobook's own speed (`speed` is the default for the rest) |
| `game-history.json` | per-game launches, recent sessions and interrupted launches |
| `playtime-days.json` | play time by game and day for the Playtime screen's By game tab: about 400 days, and the day counting began (a profile keeps its own; safe to delete: the periods start counting again, Ever is kept in `jukauser.json`) |
| `screenscraper.json` | the ScreenScraper sign-in (user, password; mode 0600), written by Settings → Games & emulators → ScreenScraper account; delete it to sign out. Needs a build with `JUKAHUB_SS_DEVID` / `JUKAHUB_SS_DEVPASSWORD` ([Box art](BOX_ART.md)) |
| `game-art/.launchbox-missing.json`, `game-art/.screenscraper-missing.json` | titles LaunchBox or ScreenScraper had no cover for, retried after 30 days (safe to delete) |
| `overlays-made.txt`, `overlays/` | the consoles whose `Overlays/<Console>/` folder JukaHub already made (a folder you delete is not made again), and the one-line RetroArch overlay files written for bare PNG overlays (safe to delete) |
| `ipstreams.json` | the IPTV library you added |
| `saverradio.json` | the radio stations the idle screen plays when the card has no music, downloaded from GitHub and refreshed weekly (safe to delete: it is fetched again) |
| `tvfavorites.json` | starred channels |
| `browser-cookies.json` | saved sessions (mode 0600). **A deliberate drop deletes the `.bak` too** — a whole Forget, one site's Forget, or a retention prune; a forgotten session must not survive on the card |
| `browser-bookmarks.json` | bookmarks. Clearing the last one removes the file and its backup |
| `browser-block.json` | sites where ad-blocking is switched off |
| `partyfriends.json` | LAN party friends |
| `partyhistory.json` | watch-time baselines per room |
| `psremote.json` | PS4/5 host list and pairing keys (mode 0600) |
| `startup-state.json` | startup-app bookkeeping |
| `save-sync/folders.json` | the Syncthing folder manifest |
| `curation/profiles/*.json` | profiles built in the Curation hub |
| `power-scripts.json` | Toolbox snippets (mode 0600) |
| `terminal_history` | terminal history (a text file, one command per line) |
| `notes.json`, `jukaalarm.json` | notes and alarms |
| `collections.json` | the Tabs Home's collections and its non-game favourites: `{"version":1,"collections":[{"id","name","items":[{"ref","title"}],"created"}],"favourites":[{"ref","title"}]}`. Refs are `game:<path>`, `sys:<console>`, `app:scene:…`, `app:do:…` or a Home card ID (`col:<id>` only among favourites). At most 100 collections of 500 items, 500 favourites, names up to 40 characters. A damaged file is restored from the `.bak` and kept as `collections.json.corrupt`. Game favourites are not here: they are the Favorite tag in `game-meta/games.json` |
| `game-hotkeys.json` | custom RetroArch hotkeys: global, per console and per game ([GAME_HOTKEYS.md](GAME_HOTKEYS.md)) |
| `game-ratio.json` | aspect ratio (global, per console, per game) and Hard GPU sync per console |
| `ui-mode.json` | Kid & Kiosk mode: the mode, the parent code's salted hash, consoles for kids, wrong-code waits ([KID_MODE.md](KID_MODE.md)) |
| `game-seen.json` | the library scans each game was first seen in, for Recently added ([COLLECTIONS.md](COLLECTIONS.md)) |

Three files are read but never written by the player, so there is no backup to
fall back to and the loaders say so instead: `game-launchers.json` (per-console
launch paths, written by you or a patch — a broken one falls back to the
built-in catalog), `game-profiles/` catalogs and community imports (a damaged
file is reported as an issue in the panel), and the `port.json`/`plugin.json`/
app `config.json` manifests owned by other software.

Caches are deliberately **not** backed up: `weather_cache`, the
RetroAchievements cache, the artwork-miss store, the patch `db.json` and the
emulator-update `source.json` are rebuilt from their source, so a reset costs a
refetch, not a user's work. `bt-output-volume.json` (the volume the speaker and
each Bluetooth headset, by address, were last left at) has no backup either: a
lost file only means each output starts at the current level once. They are still written atomically where the writer
already did so.

## Privacy and diagnostics

Anonymous diagnostics are controlled by `variables.Custom.telemetryOptIn` in
`jukauser.json` and are **off** unless explicitly enabled in **Tools → Community
& support**. When enabled, every tenth launch sends an informational public
GitHub issue through the JukaHub report service. The issue is titled `[Info]`
and requests the `non-issue` and `from-device` labels. It contains only:

| Field | Example |
|-------|---------|
| `kind` | `anonymous_diagnostics` |
| `version`, `release` | `v1.2.3`, `JukaHub-20261017…` |
| `device`, `platform` | `TrimUI Smart Pro`, `Trimui` |
| `os`, `arch` | `linux`, `arm64` |
| `diagnostics` | CPU core count, build time, update channel, device identification evidence, scene/element/schema counts, free storage, known SD-card health, battery health, network state, config health, failed starts, safe mode, last-crash state, update target and readiness |

No install ID, account, user-authored config content, filename, URL, log or
full diagnostics bundle is sent. The launch count and any pending report stay
on the device; an offline report retries on a later launch. Turning the switch off clears
both. A separately configured telemetry collector (`-X main.telemetryEndpoint=…`
or `JUKAHUB_TELEMETRY_URL`) still receives a one-word `panic` event after a
crash while the switch is on.

**Report a bug** (same panel) sends a report built from `DiagnosticsText`: app
and release version, build date, device, OS/architecture, config scene/element
counts, safe-mode state and backup count. It never includes config values,
tokens, usernames or private paths. Reports go to the JukaHub report service
(`https://generate.jukalang.com/api/bug-report`, which files a public GitHub
issue) unless `JUKAHUB_BUGREPORT_URL`, a `bugReportURL` custom key,
`-X main.bugrepEndpoint=…` or the telemetry collector names another
([BUG_REPORTS.md](BUG_REPORTS.md)).

---

## Related

- [Plugin API](PLUGINS.md) — plugin manifest, entry points and execution contract
- [Controls](CONTROLS.md) — the buttons that drive these elements
- [Building](BUILDING.md) — how the shipped `jukaconfig.json` is produced
