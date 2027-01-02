# JukaHub developer guide

Orientation for working on the player. Practical tasks live on their own pages;
this page is the architecture and the design system.

## How it works

JukaHub has two parts:

1. **Web builder** — the drag-and-drop editor at
   [generate.jukalang.com](https://generate.jukalang.com) (this repository's
   `index.html`, `style.css`, `script.js`) that produces `jukaconfig.json`.
2. **Player** — the Go + SDL2 runtime in `player/`. It reads the config and
   renders it, so changing the file changes the app with no rebuild.

The player is controller-first, drawn entirely with SDL2 primitives, and
targets a 1280×720 logical canvas.

## Where to read next

| Page | Covers |
|------|--------|
| [CONTRIBUTING.md](../CONTRIBUTING.md) | local setup, the checks to run, tests, what to commit |
| [QUICK_START.md](QUICK_START.md) | the five-minute path: build, run, check, open a PR |
| [ARCHITECTURE.md](ARCHITECTURE.md) | the three runtimes and where a change lands |
| [BUILDING.md](BUILDING.md) | Windows/Linux/ARM64 builds, packaging, releases, CI |
| [CONFIGURATION.md](CONFIGURATION.md) | config files, variables, elements and every trigger |
| [CONTROLS.md](CONTROLS.md) | controller and keyboard bindings per screen |
| [PACKAGES.md](PACKAGES.md) | package format, the signed repository, Patch transactions |
| [GAME_PROFILES.md](GAME_PROFILES.md) | game-profile schema, Box64/Wine launching, import/export |
| [WINDOWS_APPS.md](WINDOWS_APPS.md) | .exe discovery, Wine display bridge, WestonPack setup |
| [ANDROID.md](ANDROID.md) | AndroidRT: NDK games as native processes (bionic loader, JNI environment, stock EGL) |
| [PLUGINS.md](PLUGINS.md) | plugin manifest and the script execution contract |
| [SECURITY.md](../SECURITY.md) | secret storage, crypto, threat notes |
| [MODERNIZATION.md](../player/MODERNIZATION.md) | the engineering backlog: every open task, the hardware checks, the parking lot |
| [UX_REVIEW.md](UX_REVIEW.md) | the November 2026 design critique and its open findings |
| [TOOLBOX.md](TOOLBOX.md) | the curated tool catalog: install, run, the download allowlist and its gaps |
| [trimui/README.md](../player/trimui/README.md) | device package and launcher details |

## Repository layout

```text
JukaHubV2/
├── index.html, style.css, script.js   # web builder UI
├── player/                            # the Go application
│   ├── main.go                        # entry point, event loop, background services
│   ├── core.go                        # scene rendering, input, trigger dispatch
│   ├── controller.go                  # gamepad / keyboard / touch routing
│   ├── focus.go                       # focus graph and spatial navigation
│   ├── design.go, themes.go           # design tokens and theme presets
│   ├── homelayout.go, home.go         # Home screen
│   ├── vkeyboard.go                   # on-screen keyboard
│   ├── videoplayer.go, videosubs.go   # embedded ffmpeg playback
│   ├── patch_*.go, packages.go        # package manager
│   ├── community.go, changelog.go     # community hub, bug report, release notes
│   ├── powertools.go, powertools_backend.go  # developer tools overlay and probes
│   ├── telemetry.go                   # opt-in diagnostics issues and crash telemetry
│   ├── plugins.go                     # plugin loader and runner
│   ├── widgets.go, autostart.go       # contextual widgets, start-at-login
│   ├── config.go, xmlconfig.go        # config types and both loaders
│   ├── *_test.go                      # unit, render and focus tests
│   ├── jukaconfig.json                # committed design config
│   ├── trimui/                        # device package assets and notes
│   └── build.bat, release.sh, package-sdcard.sh
├── docs/                              # user and developer documentation
└── .github/workflows/                 # CI: SD-card package, releases, tags
```

## Architecture

### Startup

`main.go` runs one sequence, in order, because each step depends on the last:

1. SDL/TTF/image init, then load the config (JSON or XML, whichever is newer —
   see [CONFIGURATION.md](CONFIGURATION.md)) and validate it.
2. Merge `jukauser.json` over the design defaults.
3. Tune the garbage collector for the device, then resolve safe mode (plugins,
   updates and network work off for this launch).
4. Inject the scenes the config does not ship: the alarm editor and the Smart
   Widgets page. Both are in-memory only, so a user config is never rewritten.
5. Start the background services — Patch, disk chart, FTP/SSH servers,
   screensaver — each behind a safe-mode check. Network work (weather, tool
   health, telemetry, the update check, the network monitor, the companion
   listener and update check) is queued with `deferStartupTask` and run
   after the first frame instead of competing with cold font rasterisation.

The boot budget is two seconds from process start to a usable first frame,
managed in `startup.go`. `startupMarkNow` records a cheap timestamp per phase
(pre-SDL, SDL, config, the one-time secret-store sweep, modules, window, splash,
first frame) and
`startupLog` prints one line with the deltas and the total:

```
startup: pre-sdl=0ms sdl=+18ms config=+5ms secrets=+0ms modules=+71ms window=+152ms splash=+761ms first-frame=+112ms total=1122ms target=2000ms
```

`secrets` is the SEC-8 JSON-store sweep. It runs once for a device key and
writes `.secretstore-migrated` in the data folder; later starts spend 0 ms
there. The first start after the upgrade can still show the one-time sweep's
cost, which used to be counted as part of `config`.

The splash is not a fixed animation: it receives what is left of the budget
after the phases above, minus a reserve for the first frame (300 ms, or half the
boot cost when the boot is slower than that). It is capped at 750 ms and
skipped entirely when less than 250 ms remain, so a slow card opens the UI
directly instead of adding an animation on top. The whole 3.6 s splash timeline
is compressed into whatever window it gets, so a short run still shows the
complete sequence.

A relaunch within ten minutes skips the splash entirely. The marker in
`<data>/startup-state.json` is written only after a successful first frame, so
a crashed or still-booting launch is never mistaken for a warm one. The bench
mode always measures the cold path; `JUKAHUB_BENCH_WARM=1` exercises the warm
path with the same exit harness.

### Boot measurements

Headless Windows desktop (SDL dummy drivers, shipped 1280x720 config, cold
runs before and after the October 2026 pass):

| Phase | Before | After |
|---|---:|---:|
| SDL init | 20–24 ms | 17–19 ms |
| config | 3–5 ms | 3–5 ms |
| modules (scene setup, deferred listeners removed) | 90–110 ms | 66–83 ms |
| window + renderer | 148–300 ms | 148–161 ms |
| splash | 757–776 ms | 757–770 ms |
| first frame | 121–133 ms | 109–112 ms |
| **cold total** | **1165–1321 ms** | **1107–1129 ms** |
| **warm total (splash skipped)** | — | **370–408 ms** |

These are desktop numbers. On the TrimUI the SD card and the 1 GB CPU move the
phases, which is why the same script runs on the device; the 2 s target is a
device claim. The important comparison is warm vs cold, not the absolute
desktop milliseconds.

`GODEBUG=inittrace=1` shows only ~2.8 ms of package initialisation in total
(`main` 1.2 ms, `net` 1.0 ms, gopsutil 0.6 ms), so lazy-loading imports is not
where the remaining time is. The first frame is rasterisation, not init.

Environment variables:

| Variable | Effect |
|----------|--------|
| `JUKAHUB_STARTUP_TARGET_MS` | boot budget in ms (500–30000), default 2000 |
| `JUKAHUB_STARTUP_BENCH=1` | exit after the first frame, so a headless run can be timed |
| `JUKAHUB_BENCH_WARM=1` | with bench mode, use the warm path instead of forcing cold |
| `JUKAHUB_STARTUP_STATE` | override the marker path (the bench uses a temp file) |
| `JUKAHUB_BENCH_RUNS`, `JUKAHUB_BENCH_LIMIT_MS` | sample count and threshold for `startup-bench.sh` |
| `JUKAHUB_BOOT_PREFETCH=0` | turn the recorded boot prefetch off (also: a `data/boot-prefetch.off` file); by default the first start since boot uses it; `=1` forces it on for every start, such as after `drop_caches` for a bench |
| `JUKAHUB_FRAME_CACHE=0` | draw Home's first frame without `data/first-frame.cache` |
| `JUKAHUB_DEVICE_PROBE_CACHE=0` | detect the model from scratch instead of `data/device-probe.json` |
| `JUKAHUB_BOOTGUARD_SYNC=1` | flush the boot guard's record in line, as before 2026-11-18 |
| `JUKAHUB_WAIT_DISPLAY=<file>` | wait (8 s at most) for that file before starting SDL; set by the Smart Pro image while its display drivers load |
| `JUKAHUB_KERNEL_TUNE=0` | TrimUI: leave `/sys/kernel/rcu_expedited` and the kernel console's log level as they are at start (by default both are set to 1 before SDL and put back at exit; keep the console's level for a serial-console session) |
| `JUKAHUB_UI_PRIORITY=0` | TrimUI: keep the main (screen) thread at the normal priority (by default it runs at nice −5 with `SCHED_RESET_ON_FORK`, so what it starts begins at 0; see [DEVICE_TUNING.md](DEVICE_TUNING.md#faster-menus)) |
| `JUKAHUB_GAME_START=0` | TrimUI: no Faster game starts window for this run: no 1 MB card read-ahead, no step back of JukaHub's threads and no start warm-up during a game's first 10 s (the clock part follows the Settings row; see [DEVICE_TUNING.md](DEVICE_TUNING.md#faster-game-starts)) |
| `JUKAHUB_LAUNCH_BATCH=0` | Sync each launch-time RetroArch setting to the card on its own, as before 2026-11-23 (by default a library launch writes them as they come and syncs the journal and each file once, just before the game starts; `racfgscope.go`) |
| `JUKAHUB_WEB_DECODE=0` / `=N` | TrimUI: decode the Browser's pictures on the drawing thread when they are drawn, as before 2026-11-23 (`0`), or with N threads (1-8); by default the Smart Pro S uses 4 and the A133P models 2, scaling each picture to its box (`webpage_tune.go`, `webpage_decode.go`; see [BROWSER.md](BROWSER.md#speed-on-the-handhelds)) |
| `JUKAHUB_WEB_TILES=0` / `=N` | Browser: paint the page directly every frame (`0`), as before 2026-11-26 and as a PC does by default, or keep N GPU page tiles (1-64, on a PC too); by default the Smart Pro S keeps 12 and the A133P models 10 (`webpage_tiles.go`, `webpage_tune.go`; see [BROWSER.md](BROWSER.md#the-page-on-the-gpu)) |

`startup-bench.sh` builds once, deletes the marker before every sample and
fails on a median over the limit. CI runs it with a 5 s limit (the runner is
shared and slower); on a device run it with the 2 s budget:

```bash
cd player
JUKAHUB_BENCH_RUNS=5 JUKAHUB_BENCH_LIMIT_MS=2000 ./startup-bench.sh
```

`JUKAHUB_STARTUP_BENCH=1` with `SDL_VIDEODRIVER=dummy` is how boot time is
checked without a display; on a development machine the reported total is
~1.1 s cold and ~0.38 s warm.

`JukaHub --idle-frame-alloc-check` with `SDL_VIDEODRIVER=dummy` is the
automated check for the quiet-frame cache (`player/quietframe.go`,
`player/idleframe_probe.go`): it waits for Home to settle, then opens the Games
library and Downloads in turn; the last two screens get in-memory fixtures
(games, collections, view entries, one saved download row) before they are
measured. Every batch copies 200 frames and runs the production fast path
(`homeStillFrameFast`, including its ticks) 200 times; the check exits non-zero
if a frame misses the cache or either path allocates beyond the slack.
`TestIdleFrameAllocations` builds the player and runs it in an isolated folder;
the old `--home-frame-alloc-check` flag is accepted for the same run.

### Render loop and cadence

One loop per frame: poll events → advance animation state → render the scene
plus overlays → present → sleep. The sleep comes from the frame-rate controller
in `adaptive.go`, which picks a cadence from activity:

| Platform | Active | Idle | Deep idle |
|----------|-------:|-----:|----------:|
| Handheld (TrimUI) | 33 ms (~30 fps) | 42 ms (~24 fps) | 66 ms (~15 fps) |
| Desktop | 16 ms (~60 fps) | 33 ms (~30 fps) | 50 ms (~20 fps) |

The handheld is capped at 30 fps on purpose: it cannot sustain 60 while drawing
menus, the keyboard or decoded video, and the extra frames only cost battery and
heat. The `lowPower` setting caps the cadence at the idle profile. Animations
select the fastest tier through `SetAnimationActive`.

Battery saver (see the Smart Widgets page) turns `lowPower` and `reducedMotion`
on and switches to the OLED theme below 20%, restoring your own settings when
charged again.

The cadence only covers the frame loop. Anything on a timer of its own — the
weather forecast, the connectivity probe, the audio-output probe, the LED
animation — waits through `waitForPoll` in
[`player/backgroundwork.go`](../player/backgroundwork.go) first, and skips its
work while `backgroundPaused` is true: a launched game, emulator or port owns
the framebuffer (`gameScreenSuspended`), or the desktop window is minimised.
The tick is kept, so coming back costs one interval at most; the transition back
to the foreground broadcasts a wake that refreshes the slow readings at once
(the forecast is on a ten-minute timer). A new poller should use the same
gate rather than reading on its own schedule.

### Scenes

A scene either uses the generic element renderer or owns its body. Owning it is
one small interface ([`player/scene.go`](../player/scene.go)) registered from the
scene's own file:

```go
type sceneModule interface {
	sceneName() string
	render(renderer *sdl.Renderer, config *Config) bool      // false → generic renderer
	handleKey(e *sdl.KeyboardEvent, config *Config) bool     // false → generic navigation
	handleController(e *sdl.ControllerButtonEvent, config *Config) bool
}
```

`sceneBase` supplies the name and the no-op defaults, so a scene declares only
the methods it needs and an `init` registers it:

```go
type alarmModule struct{ sceneBase }

func (alarmModule) render(r *sdl.Renderer, c *Config) bool { renderAlarmClock(r, c); return true }
func (alarmModule) handleKey(e *sdl.KeyboardEvent, c *Config) bool {
	handleAlarmInput(e, c)
	return true
}
func (alarmModule) handleController(e *sdl.ControllerButtonEvent, c *Config) bool {
	return ctrlAlarm(e)
}

func init() { registerScene(alarmModule{sceneBase{name: "Alarm"}}) }
```

All three dispatchers (`renderScene` in `core.go`, the key chain in `main.go`,
`handleSceneController`) ask the registry, so a scene is defined in exactly one
table: its own `init`. The scene's renderer, key handler and controller mapping
live in the same file. Scenes that need nothing special — the config-driven
screens — are simply not registered and keep the generic path.

Overlays (wallpaper picker, Quick Settings, search) are
checked before scene routing, so a floating panel always wins the D-pad.

Before adding a scene, check the name is not already taken by a different type
in the file (for example the alarm editor already had an `alarmScene`); the
registry logs and ignores a duplicate name instead of panicking at startup.

### Scene-scoped background work

Work that only matters while a screen is up belongs to that screen. A scene
transition cancels the previous generation and starts a new one
([`player/scenetasks.go`](../player/scenetasks.go)):

```go
runSceneTask(func(ctx context.Context) {
	fetchSomethingContext(ctx)
	if ctx.Err() != nil {
		return // the scene is gone; do not publish into the next one
	}
	publishCustom("something", value)
})
```

The yt-dlp media searches joined the same scope: `executeYouTubeSearch` and
`executeYouTubeSearchPage` spawn their worker through `runSceneTask`
(`executeYouTubeSearchContext`), so a search or a Shorts fetch belongs to the
screen that shows its list. A scene transition cancels the run, kills the
extractor process through `exec.CommandContext` and publishes nothing into the
next screen — before this, leaving while a search loaded left yt-dlp running
behind the home screen, with its results landing there afterwards.

Rules that keep it honest:

- pass `ctx` into the request (`httpGetTextContext`, `fetchURLContext`,
  `doWithRetry`) so cancellation closes it instead of waiting out a timeout;
- check `ctx.Err()` before publishing: a cancelled task must not leave a stale
  value on the next screen;
- use `runCancelableGroup` when one unit of scene work fans out into several
  calls and one failure should stop the rest — it is the errgroup contract,
  kept in-tree because the vendored module set is pinned;
- clean up temporary state on the cancel path (the benchmarks remove their temp
  file);
- `runSceneTask` never blocks the caller: a transition does not wait for the
  network. Tests join tasks with `waitForSceneWork`.

Process-wide chrome (network monitor, weather ticker, audio output) is not scene
work and keeps its own goroutine.

### Focus and navigation

`focus.go` builds a spatial focus graph per scene from the focusable elements,
plus the top-bar chrome (back pill, Apps pill, clock, notification bell), which
is hand-wired left-to-right so a diagonal vector cannot hijack Left/Right along
a content row. The graph is rebuilt on each key press so dynamic buttons and
freshly measured chrome rects are included, and re-installing it keeps the
current node instead of resetting your place.

Home is the exception: it draws its own layout, so `homefocus.go` owns a
separate graph. The header chips are nodes there too (weather, clock, the
notification bell and the update offer), each enabled only while the layout
actually drew it — that is how **Right** from the clock reaches the bell on
Home, where the chrome graph is not in charge.

Back navigation is universal: the header pill, **B**, `Escape` and any
body-level Back trigger all pop the same scene history, falling back to Home.

### Config, schema and compatibility

The config format is versioned (`schemaVersion`, currently **2**): older files
are migrated in memory, and a file from a newer build is refused rather than
downgraded and later overwritten. Unknown element types are logged and skipped;
unrecognised triggers are inert. Both alone mean a config from a newer builder
degrades instead of crashing.

### Durable stores

A JSON file the app writes is a store, and a store holds work the user cannot
get back. Both halves of the rule are in `config_health.go`:

- **Write with `AtomicWrite`.** It writes a temp file in the same directory,
  renames it into place and keeps the previous content as `<file>.bak` (a
  hardlink in fast mode, a copy when the card has no hardlinks). A
  `os.WriteFile` of a document truncates first, so a card pulled mid-save leaves
  half a file. Per-save `fsync`s were removed because three of them on a slow
  card cost tens of milliseconds to seconds per store write; `bootSyncFilesystems`
  syncs everything once at teardown instead. Set `JUKAHUB_SYNC_STORES=1` to
  restore per-write fsyncs.
- **Encode with `marshalStoreJSON`.** Compact JSON with one trailing newline
  instead of `json.MarshalIndent`: faster to encode and roughly half the bytes
  to write on a slow card, still readable by every store loader.
- **Read with `readJSONWithBackup`.** It tries the live file, then the `.bak`,
  logs the recovery, and logs the unrecoverable case instead of returning an
  empty store silently. A *missing* file stays a first run (`os.IsNotExist`),
  never a reason to resurrect an old backup.

If a store can be deleted by the user (a Forget chip, a cleared list), delete
its `.bak` in the same step: otherwise the deleted data is still on the card and
the next damaged read restores it. Caches are the exception — they may be plain
writes if a reset only costs a refetch — but the read should still not pretend
the cache was simply empty. `store_durability_test.go` and the `store_durability_*`
files pin the pattern per store.

### Menu audit

`player/menu_audit_test.go` walks both shipped configs (`jukaconfig.json` and
`trimui/jukaconfig.device.json`) and fails when the UI and the code disagree:

- every scene has a renderer (a registered scene module or renderable elements),
  so no menu row leads to a blank screen;
- every button trigger is a `case` in `handleTrigger` — the test parses that
  switch, so a trigger that only survives in a comment does not count;
- every `change_scene:` target, Apps row and home card resolves to a scene the
  config really has;
- interactive elements stay inside the content panel and never overlap;
- every scene paints text when rendered offscreen;
- a scene that ships in both configs has identical geometry on the desktop and
  the handheld — both panels are 1280×720, so a screen has no reason to look
  different.

`TestFooterHintsMatchTheHandlers` keeps the footer badges honest (Chat says
"A Type", because A opens the keyboard), and
`TestAboutSceneDrawsTheSharedChrome` pins the About screen to the shared header
and footer. For pictures of real screens, see [Screenshots](#screenshots).

The test binary turns off `jukauser.json` writes (`TestMain` in
`testmain_test.go`), so a run cannot rewrite the checkout's user config; the few
tests that assert a real save re-enable `userConfigWritesEnabled` themselves.

A test seam that production code reads **on a goroutine** must be swapped under
a lock, not by assignment. `browserPageFetcher` is the worked example: the load
path reads it once per request through `currentBrowserPageFetcher`, tests swap
it with `setBrowserPageFetcherForTest`, and `resetBrowserStateForTest` joins the
loads still on the wire (`waitForBrowserFetches`). A bare swap is a real data
race — the race-detector job (weekly now, in `weekly.yml`) caught exactly that,
because a page load can outlive the test that started it.

### Text input and wrapping

Every buffer that accepts typed text must delete with `trimLastRune`, never by
slicing a byte: the on-screen keyboard inserts arbitrary runes, so a byte-sliced
backspace leaves half a character behind and the next press looks dead.
`TestNoByteSlicedTextEdits` fails on any `x = x[:len(x)-1]` in the package (the
a few slice-of-lines cases are listed in the test).

Use `wrapTextLines` for dialog and card copy. `renderText` draws a single line:
passing it a string with `\n` used to run the text off the panel instead of
breaking it.

### Memory on the device

`applyGCForDevice()` installs a soft heap limit before the first heavy
allocation, and a memory-pressure monitor evicts caches on the handheld when
free RAM drops. Caches (textures, text, thumbnails, chat images) are bounded
and invalidated when their inputs change — follow that pattern rather than
adding an unbounded map.

**A count is not a byte ceiling.** An entry cap is a byte cap only when every
entry is the same size, and almost none are: an icon can be 64px or 256px, a
chat photo can be 48 MB decoded, a feed body can be 1 MiB. Every texture and
byte cache in the player therefore carries a **byte budget** as well as its
count, and the two are checked on insert in the same eviction loop. The new
caches use `byteOrderedStore` ([cachebudget.go](../player/cachebudget.go)),
which owns the two bounds and the release callback; the older ones implement
the same rule in place.

| Cache | Bounds | Handheld / desktop budget |
|-------|--------|---------------------------|
| `TextCache` (`textcache.go`) | entries + bytes | 24 / 64 MB |
| `homeTextCache` (`homelayout.go`) | entries + bytes | 8 / 48 MB |
| `shapeTextures` (`shapeCache.go`) | entries + bytes | 12 / 48 MB |
| `thumbnailTextures` (`thumbstore.go`) | bytes | 64 / 192 MB |
| library box art (`game_library_ui.go`) | bytes | 32 / 96 MB |
| `appIconTextures` (`appicons.go`) | entries + bytes | 8 / 32 MB |
| `chatImages` (`chat.go`) | entries + bytes | 24 / 64 MB |
| pending chat image download (`chat.go`) | one active or queued image, at most 32 MB encoded | 32 MB |
| `chatAvatars` (`chat.go`) | entries + bytes | 4 MB |
| pending avatar downloads (`chat.go`) | four active or queued images, at most 1 MB each | 4 MB |
| `thumbnailDataCache` (`thumbstore.go`) | entries + bytes | 16 / 48 MB |
| `conditionalCache` bodies (`httpcache.go`) | entries + bytes | 8 / 16 MB |
| AI vision media (`vision_chat.go`) | entries + bytes | 8 / 12 MB |
| `iconAtlas` (`iconatlas.go`) | one fixed strip | 256 KB |
| `ambientGlowCache` (`backgroundfx.go`) | one fixed texture | 256 KB |
| video overlay / UI layer (`vkeyboard.go`) | one layer per canvas | freed with the renderer |
| `textBrowserWrapCache`, `lyricCache` | exactly one entry | no growth |

Avatar images also refuse headers above 4 MP before decoding their 64 px crop.
AI video frames are limited to 16 MB before loading the generated file.

The remaining count-bounded maps hold short strings with a hard length limit
(text measurement, sanitize and fit caches at `maxTextFitLen` = 240 bytes, the
app-label cache, the resolved-icon path cache); their combined worst case is a
few hundred kilobytes, which is why they are listed rather than instrumented.
`JUKAHUB_TEXSTATS=1` logs the texture caches, including the launcher icons and
chat images, with their budgets, so a regression is visible in a log line
instead of guessed at.

### What a long session holds

A budget is a ceiling, not a prediction. A desktop measurement (2026-10-26, a
long chat-and-reader session with every ceiling pinned to the handheld branch)
put the `[tex]` total at about 88 MB: the chat picture cache sits on its 24 MB
cap by design (a sliding window of the newest pictures), page images used
56 MB of their 64 MB ceiling — the budget to revisit first if the card ever
needs room — and the shape cache was the tightest fit at 11.7 MB of 12 MB. The
harness that produced these numbers was retired with the render tests; on the
device, `JUKAHUB_TEXSTATS=1` prints the same `[tex]` line for a real session.

A critical-memory sweep clears every one of these: `EvictCachesForPressure` in
`adaptive.go` and the shutdown path in `main.go` both list them, so a cache that
grows back to its budget straight after a sweep cannot happen by omission.

Per-frame paths must not allocate. Text goes through `substituteVars` and
the texture cache for every label on every frame, so both have zero-allocation
fast paths (`varPattern` is compiled once; the cache key is a struct and its
LRU is O(1)). The Live TV filter bar reads a cached count instead of filtering
the whole playlist per frame, and the File Explorer toolbar caches its
validated path instead of stat-ing the SD card.

The benchmarks that used to time a desktop home frame were retired with the
render tests: a desktop software-renderer number never predicted the device.
The device measures itself instead (next section).

### Frame time on the device

Nothing above can answer "does this build hold 60 fps on a Smart Pro", because
the desktop is not the device. The main loop therefore measures itself:
`frameStatsRecord` in [framestats.go](../player/framestats.go) times each
iteration from the top of the loop to just after `Present` (input, scene logic,
drawing and the flip — not the idle delay that follows), and keeps a histogram.

The buckets are the hardware's own budgets rather than even steps — ≤8 ms (half a
60 Hz frame), ≤17 ms (one), ≤33 ms (30 fps), ≤50 ms (a hitch you feel), ≤100 ms
(a stall) and the overflow — so a percentile is reported as a bucket edge
(`p50 ≤8ms`) and a frame is never one `time.Now` of noise away from the wrong
side of a vsync.

One line a minute goes to the log, and therefore into the log tail of a
diagnostics bundle:

```
[frame] last 1m: 3595 frames (59.9 fps), avg 7.8ms, p50 ≤8ms, p99 ≤8ms, max 42ms, over 17ms 0.1%
```

The line describes the window that just ended, so a slow boot does not colour an
hour of report; the lifetime histogram is what `Diagnostics → Frame time` shows,
next to a share table (`≤8ms 99.9%, ≤17ms 99.9%, ≤33ms 100.0%, >33ms 0.0%`).
`JUKAHUB_FRAMESTATS=1` shortens the window to five seconds for a focused
measurement. Frames are not recorded while a game owns the screen — those
iterations present nothing, and counting them would report the child's cost as
the app's.

## Design system

Controller-first, dark, optimised for a 1280×720 canvas read at arm's length.

### Scene shell

1. **Global header** (56 px) — brand, version and the active scene on the left;
   the Wi-Fi meter, weather, clock, battery gauge and (while playing) the
   now-playing title with its headphone glyph on the right, from one shared
   helper so it never shifts between screens. The meter and the gauge are drawn
   by `player/statusbar_status.go`, the title by `player/statusbar_media.go`, for
   both this bar and the home header; the cluster itself is still
   `headerStatusParts` returning strings.
2. **Scene body** — clipped inside a content panel that ends 16 px above the
   footer, so no element can reach the footer band.
3. **Footer** (48 px) — hints that reflect real bindings.
4. Toasts, the start menu and overlays render last, on top of everything.

### Home screen

The grid is fixed in `homelayout.go` (a config can retarget a card, not
rearrange it): **Continue** spans the left column, **Media**, **Files**,
**Packages** and **Apps** fill the middle-right, **Settings** takes the top-right
corner, and **Favorites**, **Browser**, **Chat**, **Tools** and **Emulator** run
along the bottom row. **Exit** sits on the footer's left end. The header carries
the weather chip, the clock, the notification bell and the update offer, and the
PS4/PS5 launcher tiles and phone-pairing QR are drawn just below it on the right.

### Ambient background

Four soft colour blobs (cyan, purple, blue, soft white), tinted from the active
theme, orbit and breathe on multi-minute cycles at low alpha. They are drawn
from one cached radial-glow texture with a handful of copies per frame — no
per-frame allocation and no blur shaders. Cards and text stay opaque on top.
`variables.dynamicBg` swaps this for the animated, weather-aware background.

### Colour tokens

Base palette from `design.go` (theme presets override these through
`ApplyThemeColors`):

| Token | Value |
|-------|-------|
| Background | `#070B12` |
| Top bar | `#16202F` |
| Surface / panel | `#16202F` |
| Card | `#1F2B3E` |
| Card raised (rows, tiles) | `#27364C` |
| Card focused | `#384D6E` |
| Card hover | `#2E4059` |
| Border | `#3A4B6B` |
| Border focus | `#6EE7FF` at ~31% alpha |
| Accent | `#55D8FF` |
| Accent secondary | `#8B7CFF` |
| Text primary / secondary / tertiary | `#F6F8FC` / `#B4C1D4` / `#8FA0BA` |
| Success / warning / danger | `#48D597` / `#FFBF69` / `#F0788A` |

Each step of the ramp is a measurable step, not a suggestion: the panel sits
1.20:1 above the background, rows 1.34:1 above the panel and a focused row
1.43:1 above a resting one, and tertiary text clears 4.5:1 on a raised row.
`TestShippedDarkPaletteSeparates` enforces those floors — the ramp used to move
by ~1.1:1 a level, which flattened cards, rows and page into one dark blue field
on a handheld panel. The shipped configs' `buttonColor`/`inputColor` have the
same guard (`TestShippedConfigsKeepButtonsVisible`).

Spacing follows a 4 pt grid (`SpaceXS`…`Space3XL`) with an "airy" variant for
larger screens; corner radii match the same scale (`RadiusSM` … `RadiusXXL`).

### Typography

One type scale, used everywhere through `FontForRole` in `player/design.go`:
Caption 15, Label 17, Body 19, Heading 22, Title 28 px. Raw
`getFontSized(...)` calls are not allowed; page titles come from one pattern
(`statusBarCaption`, which ignores the scene name) so every screen agrees.
User-facing copy never uses `(s)` or `N/A` readouts — pluralise with
`pluralizeCount` (see `player/favorites.go`) and leave `sched_model.go`'s
`N/A` handling as data parsing. Icons are drawn with outlined, even strokes
(see `player/iconstroke_test.go`).

Bundled Inter (`Inter-Regular.ttf`). Text is drawn through the caching text
renderer, which reads the font's `cmap` and substitutes characters the font
cannot draw (full-width forms, `【】`, circled digits, emoji) so a title never
becomes a row of boxes; characters with no sensible substitute collapse to a
single `…`. A font role that is not configured falls back to
`Inter-Regular.ttf` at 24 px.

### Focus and icons

- The focused card gets a bright border on a raised surface, readable in
  grayscale and from viewing distance.
- Focus never changes card geometry; pressed feedback darkens the card and
  shifts content 1–2 px briefly.
- Icons are drawn with SDL geometry — never emoji or glyphs the font may lack.

### Themes

25 presets, applied live from Settings → Themes or the Smart Widgets page and
persisted in `jukauser.json`: `dark`, `light`, `oled`, `midnight`, `hub`,
`ocean`, `sunset`, `red`, `green`, `blue`, `highcontrast`, `anime`, `cute`,
`girly`, `sakura`, `lavender`, `sand`, `nord`, `gruvbox`, `dracula`, `matrix`,
`fallout`, `cyberpunk`, `mono`, `vaporwave`. Each preset defines background,
surfaces, text, borders and the accent colour. The gallery order is pinned in
`themePresetOrder` — never rely on map iteration, which would shuffle the cards
every frame.

A `themes/*.json` file next to the app adds a preset to the gallery at startup
(`themeloader.go`): every colour must be `#rrggbb` or `#rrggbbaa`, the file name
is the preset id, a built-in id wins on a collision, and invalid files are
logged and skipped.

### Screenshots

The README's pictures should come from the app, so they show real screens
without the details of the machine that took them. From `player/`, after a build:

```text
JukaHub --screenshot-tour ../screenshots
```

opens Home, Media, Settings → Theme & look and the dock one after another,
writes `home.png`, `media.png`, `settings.png` and `ambient.png` (one frame of
the 1280×720 canvas each) into the folder, and quits — about half a minute.
Leave the window visible while it runs. `JukaHub --screenshot-mode` is the same
session without the walk: F12 or Start → Screenshot saves the next frame as a
PNG into `--screenshot-dir` (default: the `screenshots` folder beside the app).
`JUKAHUB_SCREENSHOT_MODE=1` turns the mode on from `launch.sh` on the handheld.

### Scene dump

`JukaHub --scene-dump ../scenes` writes every configured scene at both canvases
and quits: `../scenes/1280x720/<scene>.png` and
`../scenes/1024x768/<scene>.png`. It is a walk of the real pages, not the
README tour, so it is the quick way to see what a layout change did to all of
them. The Browser is included because `main.go` injects its scene before the
window opens and its page is waited out — scripts, pictures and web fonts still
on the wire delay the capture (up to 20 s), so its PNG is the page, not the
loading card. The Exit scene is skipped because opening it quits. Sheets, the
Start menu and Quick Settings are drawn over a scene rather than being scenes,
so they are not in the dump. A few states a page cannot show at rest are added after
the pages, reached the way a pad reaches them: the Text lab's sheets and the Convert
tile (`screenshot_textlab.go`), the Synth's four pages with its page tabs, instrument
chips and pattern strip under the D-pad's ring, and the Pads page's own tab bar (`screenshot_synth.go`). On a machine without a display, run it with
`SDL_VIDEODRIVER=dummy SDL_AUDIODRIVER=dummy`; the parent starts one child per
size so each layout is built at the canvas it is captured at, and the whole
walk takes well under a minute per size. Network pages show whatever state they
can reach, so a dump is not a substitute for the README tour's settled feeds.

### Screenshot details

`screenshotmode.go` swaps out what identifies the person taking the picture:
the hints name the pad's buttons whatever is plugged in, every clock reads 9:41
on Saturday 14 November and the dock's next alarm 10:45, no weather is drawn,
the LAN address reads 192.168.1.42 and the pairing QR encodes it with PIN
123456, and the Wi-Fi name reads HomeNet. The greeting's user name, the
wallpaper, toasts, recent searches, the update offer, the first-run tour, the
handoff card, the headset name and the dock's chat preview and photos are left
out. The watch history (the Continue card, Media's rows) stays, so play
something you are happy to publish first. Screens the tour does not open — the
Wi-Fi screen and its details, the Hardware monitor, the network tools — still
read the system directly: do not capture those.

## Scripts and paks: launch hooks, screenshot request, debug logging

Linux handhelds only; a PC ignores all of it. Code: `launchscripts.go`,
`launchscripts_linux.go`, `devoptions.go`.

### Launch scripts

Your own shell scripts run around every game and app JukaHub starts
(pre- and post-launch hooks). They live beside the idle hooks
([IDLE.md](IDLE.md)) in JukaHub's data folder:

```
Apps/JukaHub/data/hooks/pre-launch/*.sh            before every game and app
Apps/JukaHub/data/hooks/pre-launch/<console>/*.sh  before that console's games
Apps/JukaHub/data/hooks/post-exit/*.sh             after every game and app
Apps/JukaHub/data/hooks/post-exit/<console>/*.sh   after that console's games
```

- `<console>` matches, ignoring case, the console's name as JukaHub shows it
  (`Game Boy Advance`), the same in lower case with dashes
  (`game-boy-advance`) or the ROM's own folder on the card (`GBA`). Apps use
  the folder `apps`.
- Every `*.sh` (not hidden, a regular file, executable or not, at most 32 per
  folder) runs with `/bin/sh`, one at a time, in name order: the shared folder
  first, then the console's. Name them `10-fan.sh`, `20-led.sh` to order them.
- Each script gets at most **5 seconds**; then it is stopped together with
  everything it started (its process group).
- Output (stdout and stderr, the first 8 KB) goes to `launch-scripts.log` in
  JukaHub's folder, with the exit code and the time taken; one line per run
  goes into JukaHub's own log too.
- **Exit code 3 from a pre-launch script cancels the start**: the scripts
  after it do not run, the game or app does not start, and a toast names the
  script. Any other non-zero exit code is only logged. Post-exit exit codes
  are only logged.
- Pre-launch scripts never block the screen: the start is held, the scripts
  run in the background ("Running your launch scripts…" after 0.7 s) and the
  game starts when they are done. Post-exit scripts run in the background
  after the game has ended.
- Settings → Developer → **Launch scripts** turns them off (on by default;
  with empty folders nothing runs and nothing is slower).

Environment (on top of the firmware's, the same a game gets):

| Variable | Value |
|---|---|
| `JUKAHUB_STAGE` | `pre-launch` or `post-exit` |
| `JUKAHUB_KIND` | `game` or `app` |
| `JUKAHUB_ROM` | the game file (empty for an app) |
| `JUKAHUB_APP` | the app's file (empty for a game) |
| `JUKAHUB_TITLE` | the name the library shows |
| `JUKAHUB_CONSOLE` | the console's name, e.g. `Game Boy Advance` (empty for an app) |
| `JUKAHUB_CONSOLE_KEY` | its folder form, e.g. `game-boy-advance` (`apps` for an app) |
| `JUKAHUB_EMULATOR` | the launcher JukaHub starts: a `launch.sh`, a core or a program |
| `JUKAHUB_CORE` | the libretro core's name when the launcher is a core, else empty |
| `JUKAHUB_EXIT_CODE` | post-exit only: the game's or app's exit code, `-1` when it was killed |
| `JUKAHUB_RAN_FOR` | post-exit only: whole seconds it ran |
| `JUKAHUB_SCREENSHOT_REQUEST`, `JUKAHUB_SCREENSHOT_LAST` | the screenshot request files below |
| `JUKAHUB_SCREENSHOT_FLASH` | where to announce a saved screenshot to the child that has the screen, so it can flash it (`src/shotflash.c`) |

A pre-launch script that keeps a console's games off a nearly empty battery:

```sh
#!/bin/sh
# hooks/pre-launch/game-boy-advance/10-battery.sh
cap=$(cat /sys/class/power_supply/*battery*/capacity 2>/dev/null | head -n 1)
[ -n "$cap" ] && [ "$cap" -lt 5 ] && { echo "battery at $cap%"; exit 3; }
exit 0
```

### Screenshot request

While a game or app JukaHub started is running, any program (a launch
script, a pak, a helper the game started) can ask for a screenshot of the
game's screen:

1. create `/tmp/jukahub/screenshot.request` (its content is ignored);
2. within half a second JukaHub reads the screen the way Hold Menu does in a
   game, saves a PNG in JukaHub's `screenshots` folder, writes the PNG's
   path (one line) to `/tmp/jukahub/screenshot.last` and deletes the request;
3. when the request is gone, read `screenshot.last`. If it is missing, the
   screenshot failed (JukaHub's log says why).

```sh
touch "$JUKAHUB_SCREENSHOT_REQUEST"
while [ -e "$JUKAHUB_SCREENSHOT_REQUEST" ]; do sleep 0.1; done
cat "$JUKAHUB_SCREENSHOT_LAST"
```

The folder is only watched while a child JukaHub started is running, and
both paths are in every such child's environment. On a screen JukaHub cannot
read (a KMS/DRM panel without a framebuffer copy) the request fails.

Beside the answer, every saved screenshot (this one and Hold Menu's in a
game) writes the PNG's path to `JUKAHUB_SCREENSHOT_FLASH` — a *separate*
file from `screenshot.last`, which stays the answer to a request and is
written only by one. While an Android app has the panel JukaHub draws
nothing, so the runtime that holds the screen flashes the path itself
(`player/androidrt/src/shotflash.c`, composited into the app's own frames
by the EGL swap wrappers and the SDL present). Nothing else reads that
file, and a child that ignores it is unchanged.

### Debug logging and logs

Settings → Developer → **Debug logging** lets debug lines into JukaHub's log
at once, no restart, and is remembered (`debugLogging`, off by default). It
works beside `JUKAHUB_LOG_LEVEL`: off means the normal level. Debug lines go to
the in-app log only (Tools → Logs); `errors.txt` keeps warnings and errors.
**Copy logs to the card** writes one zip (`JukaHub-logs/jukahub-logs-<date>.zip`
at the top of the card) with the in-app log and the log files, names and
networks masked as in the Phone Companion's "Download logs".

## Security

Sensitive values (API keys, tokens) are encrypted with AES-256-GCM and can be
prepared from a PC:

```bash
cd player
./JukaHub -set-secret discord_token        # value read from stdin
./JukaHub -check-secrets                   # which values decrypt, and why not
```

No key setup is needed: the first run creates a device key (DPAPI on Windows, a
`0600` file under `.userdata/jukahub` on the card) and encrypted values look like
`ENC:device-…/…`. Set `JUKAHUB_CRYPTO_KEY` (and optionally
`JUKAHUB_CRYPTO_SALT`) only for a scripted setup where the same key must be used
on several machines. The player warns about plaintext secrets, the built-in
fallback key and tokens that fail validation. Never commit a config with real credentials —
`jukaconfig.json` and `jukauser.json` are git-ignored for that reason.

Full details: [SECURITY.md](../SECURITY.md).

## Key files

| File | Purpose |
|------|---------|
| `player/main.go` | entry point, SDL2 init, event loop, background services |
| `player/core.go` | scene rendering, input routing, text helpers, triggers |
| `player/scene.go` | scene interface, registry and per-scene routing |
| `player/focus.go` | focus graph, spatial navigation, chrome tiers |
| `player/controller.go` | gamepad, keyboard and touch routing |
| `player/design.go`, `player/themes.go` | design tokens and theme presets |
| `player/config.go`, `player/xmlconfig.go` | config types, JSON/XML loading |
| `player/config_health.go` | config validation, atomic writes, backups |
| `player/crypto.go` | AES-256-GCM encryption and key management |
| `player/patch_engine.go` | install / update / verify / rollback engine |
| `player/patch_signed.go` | signed repository verification (Ed25519) |
| `player/plugins.go` | plugin loader and script runner |
| `player/companion.go` | phone companion HTTP server, PIN auth, uploads (no SDL) |
| `player/companionui.go` | companion QR card and phone-to-SDL input bridge |
| `player/widgets.go` | battery saver, time-of-day theme, Smart Widgets page |
| `player/build.bat` | Windows build wrapper (toolchain check, SDL2 staging) |
| `player/package-sdcard.sh` | TrimUI SD-card package |
| `player/release.sh` | release artifacts and `manifest.json` |
| `player/tools/i18n-gaps` | reports interface strings a language catalogue is missing, validates plain and plural translations with the player's own key parser, and writes translator starter files |
| `tools/smarttube-deps.py` | reads an APK's binary manifest, DEX reference tables and ELF imports (standard library only) for the AndroidTV dependency report |
| `docs/dependency_report.md` | the measured SmartTube 32.80 dependency graph: the AndroidTV work's technical specification |
| `docs/ANDROIDTV_ARCHITECTURE.md` | the AndroidTV design: Surface buffer queue, MediaCodec/Cedar, WebView IPC, View/Canvas/Leanback, memory budgets and stop gates |

## Roadmap

Ported from JukaHub V1: canvas sandbox, favorites tabs, unit converter, disk
space chart, ffplay/ffmpeg playback, image viewer, chat, YouTube Shorts, random
I/O benchmark, log viewer, theme presets, plugin system — all done.

Open work, documented here so it is not rediscovered:

- A plugin install/uninstall screen (the API exists, the UI does not).
- Drawing callbacks for plugins (`PluginContext` is declared but never passed).
- Nothing on the video/player test front: the intermittent native crash in the
  fullscreen video test was fixed at its cause (renderer-owned textures reused
  after their renderer).
- The shortcuts overlay lists `F5` (refresh), which is not wired to anything
  yet. `Ctrl+L` is: it opens the LogExporter scene everywhere except the
  terminal, which keeps Ctrl+L to clear its output.

Open work lives in one place, the [engineering backlog](../player/MODERNIZATION.md);
add an idea there (as a task with *Why* and *Done when*, or to its parking lot)
instead of starting another list.
