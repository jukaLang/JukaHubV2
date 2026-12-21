# Device tuning: stick, power, ports

Four fixes for the quirks of running other people's software on an A133P
handheld. Each one is opt-out, scoped as narrowly as it can be, and reports what
it could not do instead of pretending.

## The Brick-family canvas: type follows geometry

The Brick, Brick Pro and Hammer run the 1280×720 design on their panel's own
**1024×768** canvas, so SDL presents it 1:1 instead of upscaling a smaller
frame. Scene geometry is mapped once at load — and so is every logical font
size (`uiScaleFontSize`: 0.8×, floor 9px): x and widths shrink by a fifth, y
and heights grow by 6.7% (48 px). Text that kept its 1280 size on a 1024 canvas
overflows: buttons ellipsised to "Play …" and the seven-group Media hint row
ran off both edges.

The canvas used to be 960×720, which SDL then stretched 1.0667× to the panel
with nearest-neighbour sampling. Every glyph landed between panel pixels, so
strokes stepped and captions looked pixelated even though their effective size
(0.75 × 1.0667 = 0.8) was right. Drawing at 1024×768 keeps that size and gains
the missing pixels.

Two rows adapt instead of clipping:

- The controller hint bar is measured before it is drawn (`planFooterHints`),
  then laid out with tighter gaps and, if needed, a smaller size. Hints are
  dropped from the end only when even the smallest type does not fit, so
  navigate / open / back always stay on screen.
- Home cards whose title no longer fits step down one type tier
  (card → helper → small) before the title is ellipsised, which is why the
  narrow Favorites and Browser cards keep the whole word.

Scenes are still authored at 1280×720, and labels with no width of their own are
ellipsised at the panel edge rather than drawn past it. Nothing in a config has
to change for the compact canvas. `JukaHub --scene-dump tmp/scenes` renders
every shipped scene at 1280×720 and 1024×768 and writes the frames to `tmp/`
for a visual pass.

The canvas is normally chosen from the detected device. When the hardware cannot
be named, the panel's own aspect decides: a 4:3 display gets the compact canvas
instead of a letterboxed 16:9 strip, and the startup log says so (`[ui] panel
1024x768 (device not identified): 1024x768 panel, compact canvas 1024x768`).

### How the device names itself

The panel only decides the canvas. Everything else about a Brick — the front
**F1 / F2** keys, the handheld texture and decode budgets, the LED and haptic
layout, the package `devices` gate — needs the *model*, and TrimUI images are not
consistent about exposing one. A Brick's kernel may describe only the SoC
(`sun50iw10`, `allwinner,sun50i-a100`), its hostname may be a build string, and
the model code may appear in neither. Identification therefore reads every
source the image offers and classifies the union:

1. **The launcher's environment.** `DEVICE` first (NextUI reports a Brick as
   `DEVICE=brick`), then `PLATFORM` (`tg3040`). The order is deliberate: NextUI
   reports the Brick as `PLATFORM=tg5040` as well, so the platform code alone
   would name a Smart Pro.
2. **A model code in the kernel's board description.** Device-tree `model` and
   `compatible` (`/proc/device-tree`, falling back to the sysfs mirror
   `/sys/firmware/devicetree/base/`), then the `Hardware` / `Revision` values in
   `/proc/cpuinfo`, then the hostname. A single unopposed code is the board; two
   conflicting codes are refused, and `TG3040` plus the name `Hammer` is a
   Hammer.
3. **The model names the image ships.** `/etc/os-release`,
   `/etc/trimui_version`, `/etc/trimui/version`, `/etc/version`, and the string
   table of `/usr/trimui/bin/MainUI` — the vendor launcher is the same source
   community launchers read with `strings MainUI | grep ^Trimui` to tell a Brick
   from a Smart Pro. The binary is scanned in chunks and only when a TrimUI file
   is present, so a desktop build never reads it.
4. **The panel.** When the image is demonstrably TrimUI (its own files exist) but
   nothing names a model, 1024×768 selects the Brick family and 1280×720 the
   Smart Pro family. The panel cannot name a variant, so the family's base model
   is used instead of guessing a Pro or a Hammer.

A model named by an earlier source wins over a later one; a name that contradicts
the panel loses to the panel's family. `JUKAHUB_DEVICE_MODEL` still overrides
everything, for a desktop build imitating a handheld. The result is cached for the
process: the board cannot change under a running app, and the frame-rate
controller reads it every frame.

The startup log records the evidence, so a device that stays unidentified says
what its firmware actually exposed:

```
[device] trimui-brick (from panel 1024x768): dt model="sun50iw10" compatible="allwinner,sun50i-a100" cpuinfo="Allwinner sun50iw10 (Family: sun50i-a100)" hostname="..." firmware="Trimui Brick" trimui=true panel=1024x768 env(device="" platform="" model="")
```

The same facts, minus the hostname, are on the `Device id` line of Diagnostics
and of an exported diagnostics bundle.

## PPSSPP stick calibration

`Start → Stick Calibration` (also offered on desktop when a `ppsspp.ini` is
found). Three seconds of holding a stick, then the fix is written.

The Smart Pro's left stick reaches PPSSPP through SDL, and two PPSSPP defaults
make it feel broken:

| PPSSPP key | Default | Effect on this device |
|------------|---------|----------------------|
| `AnalogLimiter` | `0.600` | clamps the stick to 60% of its range — a full push reads as half input |
| `AnalogDeadzone` | `0.150` | small pushes near centre vanish entirely |

The wizard measures the stick at rest (drift) and its reach while you roll it
around the rim, then writes both keys under `[ControlMapping]`:

- `AnalogLimiter = 0.000` disables the clamp. A stick that cannot reach half
  range is a limiter problem, not a deadzone problem, so this is always written.
- `AnalogDeadzone` sits just above the measured drift (floor `0.02`, ceiling
  `0.12`, never more than half the measured reach).

The first write copies the original to `ppsspp.ini.bak` and never overwrites
that backup again, so the pre-calibration state is always recoverable. Line
endings, comments and every other section are preserved. Restart PPSSPP for the
new values to load.

Where it looks for the ini: `<SD>/PSP/SYSTEM/ppsspp.ini`,
`<SD>/ppsspp/PSP/SYSTEM/`, `<SD>/Apps/PPSSPP/PSP/SYSTEM/`, then
`~/.config/ppsspp/PSP/SYSTEM/` and `~/.local/share/ppsspp/PSP/SYSTEM/`.

## Performance on launch, battery on return

Every emulator and PortMaster launch raises the CPU governor to `performance`
and drops it back when the child process exits, so the hub idles cheap while a
game runs at full speed.

On the Smart Pro the governor alone is not the whole story. The A133P is an
A100 bin that advertises a **2 GHz** top OPP, but some firmware boots with
`scaling_max_freq` at 1.8 GHz, and the performance governor can only reach what
that ceiling allows. The launch profile therefore also lifts the ceiling to the
highest frequency the policy advertises (2 GHz here) and writes the firmware's
own value back on return. That lift is the difference between "performance" and
the chip's full clock:

```
power profile: 2.0 GHz ceiling, performance for the running game
```

| Key | Default | Meaning |
|-----|---------|---------|
| `powerProfiles` | `true` | the whole switch |
| `powerProfilePerf` | `performance` | governor name for the running game |
| `powerProfileBattery` | `powersave` → `schedutil` → `ondemand` | first one the CPU offers |
| `powerProfileMaxFreq` | `auto` (top OPP) | clock ceiling for a launch; `auto`/`max`, `2000` (MHz), `1.8` (GHz) or `1800000` (kHz) |

The ceiling belongs to a launch, never to the hub, and the kernel clamps the
request to its nearest supported frequency — nothing invents an OPP it does not
have. A cap below the boot ceiling is written as well as a lift: on a firmware
that already runs at 2 GHz, `powerProfileMaxFreq: 1800` lowers the ceiling for
the game and puts 2 GHz back on exit. A single game can override the global cap
from the library's options sheet (**Start** / **O**), where its own clock wins
for that launch only; see
[docs/GAME_LIBRARY.md](GAME_LIBRARY.md#per-game-launch-options). All four cores share one policy on this chip, so a pinned
`performance` governor heats the whole SoC; the community guide linked below
measured the trade-off and recommends 1.8 GHz over 2 GHz for long sessions.

Honest limits: writing `scaling_governor` and `scaling_max_freq` needs root on
most firmwares. The app checks whether the governor is writable before promising
anything, and an unsupported device gets one line — `Performance mode
unavailable: governor is read-only on this firmware` — instead of a switch that
silently does nothing. If an emulator's own `launch.sh`/`cpufreq.sh` writes its
own governor or ceiling after the hub raised the profile, that script wins: the
child runs last and the hub does not fight it. Nested launches are depth-counted,
so quitting one emulator does not drop the profile while another is still
running.

When the game ends the hub gets its own values back, not the script's. The
launch notes each policy's `scaling_min_freq` and `scaling_max_freq` and every
online core before it starts; afterwards it puts back a floor or ceiling the
script moved and brings back any core the script parked (`cpuN/online`), once
the governor and its own ceiling are back. A core is only ever brought back,
never parked, and none while the kernel's thermal limit is active; a ceiling
noted under that limit is not noted at all. Before this, the menus after a GBA
game ran on two cores with the script's floor until JukaHub restarted. The log
says `power profile: put back N CPU setting(s) the game's launch script
changed`.

Background on the TSP's shared policy, the stock `cpufreq.sh` defaults and the
2 GHz heat trade-off: <https://github.com/guiopen/tsp-optimization>.

### Faster menus

**Faster menus** (Settings → Performance, under Automatic CPU speed;
`menuBoost`, on by default) is the hub's own share of the clock. Automatic CPU
speed runs Home and the menus low — 1.2 GHz to start, 816 MHz once quiet —
under the firmware's `ondemand` governor, which idles the clock between frames
and looks at the load only now and then, so the frames a press asked for (a
page opening, a list scrolling, the keyboard coming up) were drawn at that low
clock until the next two-second sample. Now these lift the menus' session for a
moment:

| Asked by | Held for |
|---|---|
| a press: a button, a key, a touch, a stick pushed past its dead zone (a held button's repeats keep it up) | 1.5 s after the last one |
| a game handing the screen back | 4 s |
| JukaHub's start | 6 s |
| the Performance power mode | as long as the hub is in front |

While it holds, `scaling_max_freq` is at the top of Automatic CPU speed's table
under the heat guard's dial, and `scaling_min_freq` at the first operating
point at or above 75% of that top (1.6 GHz of the Smart Pro's 2 GHz), so no
governor idles the clock between those frames; then both go back, the floor to
the value found and the ceiling to the level the load chose. A press wakes
Automatic CPU speed's ticker at once instead of at its next sample. Both are
Automatic CPU speed's own writes: the same compare-and-restore and crash
marker, and a launch takes them back before it records what it restores. It
stands aside with Automatic CPU speed off or refused, under the Battery Saver
power mode or the low-battery saver, while the chip or the battery is warm (the
heat guard steps nothing up then) or the kernel's thermal limit is active, on
the idle screens (whose low-power state ends it before lowering the clock),
during the voice assistant's own boost, and in games.

The frame rate follows the press too. The handheld ships with Low power on,
which held the menus at 24 fps even while they were in use; its promise is "a
slower frame rate when nothing moves", so for 1.5 s after a press the menus
draw at the active 30 fps, and while the clock is boosted and the screen's
frames cost 11 ms or less (a running average; back to 30 fps over 14 ms) at up
to 60 fps. The Automatic CPU speed row then reads `Home · 1.6–2.0 GHz while you
press, then 1.2 GHz`, and each run's first boost is a `power` line in the log
(`faster menus: first boost, Home held at 1.6–2.0 GHz (for 1.5s)`).

Two more things keep the hub quick, with no switch. **A press is handled at
once**: an awake frame's sleep looks for a queued press every 8 ms and ends
there, so the press is drawn on the next frame instead of after the rest of the
sleep (up to 66 ms on a menu left alone for ten seconds); stick drift does not
count. **The screen's thread goes first**: JukaHub draws every frame on its
main thread, which runs at nice −5 on a TrimUI handheld, about three times the
share of a background thread while every core is busy (a port unpacking, a
cover scan, Syncthing). It is set with `SCHED_RESET_ON_FORK`, so every thread
and process it starts begins at nice 0 again and games and helpers run as
before; the Heavy-game boost still steps it back behind a boosted game.
`JUKAHUB_UI_PRIORITY=0` in the environment leaves it alone for one run.

### The hub's own real-time apps

JukaLand, Solitaire, CHIP8, Pads and Synth are not menus: their picture moves
while nobody presses anything, and their frames are what the player watches.
They used to inherit both of the menus' trades — the handheld's 30 fps cadence,
which idles to 24 and then 15 fps, and Automatic CPU speed's menu class with its
1.2 GHz start and 816 MHz floor — so once a thumb stopped, JukaLand's world was
drawn at a quarter of the screen's rate on a menu's clock. That was the "frame
rate dropped" report from the Smart Pro: nothing on the screen had got slower,
nothing on it was asking for frames either. Now:

- the main loop gives them a 60 fps frame budget, the same one an HTML5 game
gets (`html5FramePace`): the frame's own cost comes out of the budget instead
  of being added on top of a menu's sleep, and a thumb at rest does not slow the
  picture to a menu's cadence;
- Automatic CPU speed classes them heavy, as it already classes the Synth and
  HTML5 games: the session starts at the top of the table and never goes below
  1.2 GHz, under the heat guard's dial as always, and the settings row shows
  the app's name where a menu shows `Home`.

The list is by scene name (`player/realtimeapps.go`). A game or app the hub
launches takes the launch profile's full clock anyway, so it does not need to
be in it; Battery Saver's own budget still stretches these frames when it is
on.

The seven arcade minigames on the Games screen — Snake, Tetris, 2048, Pong,
Minesweeper, Flappy, Brick Breaker — are the same kind of picture while one is
played. They draw into that scene's frames, so a running game takes the same
60 fps budget and the same heavy clock class (the settings row says `Games`),
and the loop draws every frame while it runs; the Games screen with no game
open is a menu like any other. Until 2026-12-05 they were left out of both
halves: dirty-frame presentation only presents a frame when something changed
or moved by itself, a game asked for neither, so the panel was redrawn about
once a second and Flappy moved a screen at a time between presses
(`player/minigame_framerate_test.go`). JukaLand asked for no frames either,
since its 60 fps budget only set how long a frame could wait, not whether it
was drawn; it now asks every tick the way the liquid background does.

What one frame costs, measured by `player/minigame_loop_test.go` — which plays each
game for a simulated second through the real loop (`dirtyFrameDue` -> `tickActiveGame`
-> the Games scene's `render` -> `Present`) into an SDL software renderer on the
dev machine, five runs, average / 95th percentile: Snake 3.8-4.3 / 5.3-7.1 ms;
Tetris 3.0-4.3 / 4.1-7.0; 2048 3.3-4.1 / 3.9-5.9; Pong 2.8-3.8 / 4.1-5.1;
Minesweeper 3.7-4.2 / 4.6-6.1; Flappy 4.9-5.6 / 5.5-8.8; Brick Breaker
3.2-4.5 / 3.9-6.2. Every game drew 63 of the second's 63 iterations, the idle
Games menu asked for no frame and drew 1 in 63 (the safety redraw), and the test
fails if a game's average or 95th percentile reaches the 16 ms budget. A stray
frame of 17 or 31 ms in two runs was a GC or scheduler pause in the harness, not
draw work, which is why the max is printed rather than asserted. The handheld's
A133P is not this machine: its own figures are still to be measured.

### Faster game starts

The seconds between **A** and a game's first frame went to three things, and
each now costs less.

**JukaHub's own preparation, with no switch.** Before a RetroArch game starts,
a dozen or more of JukaHub's features set a launch-only value in
`retroarch.cfg` or a core's `.opt` file: the save-state switches behind
Continue, the OSD, the log, the picture mode, the controls, the speed level.
Each edit used to sync its journal, the journal's folder and the config to the
card on its own, some thirty fsyncs on a FAT card before the emulator could
start. A library launch now writes each edit to its file at once, so a later
feature still reads what an earlier one set, and syncs them together just
before the game starts: the journal first, then each file once. The journal's
promise is unchanged, since the user's values reach the card before the
launch's edits do. While a launch is preparing, no restore from the game before
it runs: that restore used to be able to undo the new launch's first edits
halfway through. `JUKAHUB_LAUNCH_BATCH=0` syncs each edit on its own again for
one run. The debug log says `launch settings: 14 edits in 2 files synced once
at the start in 40ms (batch open 210ms)`.

**The clock.** Automatic CPU speed starts a game where it settled last time
(1.0 GHz for a GBA game, say), and it used to move there about two seconds
after the start, while RetroArch was still loading the core, the ROM and the
auto state. With **Faster game starts** (Settings → Performance, under
Game boosts; `gameStartBoost`, on by default), a game's session begins at the
top of Automatic CPU speed's table under the heat guard's dial, with
`scaling_min_freq` at 75% of that top, the values Faster menus uses. It holds
there for 8 s before taking the game's own level. Those seconds are not learned
and do not move the level, so a game keeps the clock it needs while it plays.
Games that CPU boost in games already holds at the top, and games with their
own CPU setting, are left as they are. The Automatic CPU speed row reads
`Game · starting at 1.6–2.0 GHz, then 1.0 GHz`, and each run's first such start
is a `power` line (`faster game start: Game at 1.6–2.0 GHz for 8s, then
1.0 GHz`).

**The card and JukaHub.** The row also opens a 10-second window at the start.
For those seconds:

- The disk holding the ROM and the emulator reads ahead 1 MB (`read_ahead_kb`)
  instead of the kernel's usual 128 KB, so a core or ROM loads in fewer and
  larger reads.
- JukaHub's own threads step behind the game, at nice 10 and the lowest
  best-effort I/O level. Its work right after a start (the recents, the game's
  record, the log) then waits for the game's reads. The idle I/O class is not
  used, because a game streaming its disc could starve it. SDL's sound threads
  keep their place, so music JukaHub plays under a game does not stutter. Only
  threads ahead of the game move: one that had already put itself behind (the
  library index's CRC pass sits at nice 19, idle I/O) keeps its own values
  through the window, and the debug log says so (`JukaHub's thread N left at
  priority 10: it was there before the game`).
- The game's emulator, core and ROM are read ahead while RetroArch is still
  setting up its screen and sound. Files the highlight's warm-up already read
  are skipped, and this runs only with **Warm up games before launch** on.

The window closes after 10 s, or as soon as the game ends. The read-ahead goes
back to the value found, and JukaHub's threads to their own priorities — only
the threads it moved, only where they still hold the window's values (a
priority set during the game is kept), and threads started during the window
back to normal. The heavy-game boost uses the same teardown for its own step
(`player/hubthreads.go`), so the two cannot drift apart.

The heavy-game boost already raises the read-ahead for its games and steps
JukaHub back for their whole run, so the window leaves those two parts to it.
Everything rests under the Battery Saver power mode and the low-battery saver.
The clock part also rests with Automatic CPU speed off, while the chip or
battery is warm, and while the kernel's thermal limit is active.
`JUKAHUB_GAME_START=0` turns the window off for one run. The log's `library`
line says what a start got (`faster game start for "Game": mmcblk0 reads ahead
128 → 1024 KB; JukaHub's 23 threads behind the game; start warm-up, for 10s`).

### The Browser on each handheld

The Browser sets its own pace by the chip (`webpage_tune.go`): on the Smart
Pro S (A523, eight cores, Wi-Fi 6) four threads decode a page's pictures, two
screens ahead of the view and one behind, up to 8 MB of new pictures reach the
GPU per frame and ten of the page's images download at once; on the A133P
models (Smart Pro, Brick, Brick Pro, Hammer) two threads, one screen ahead and
4 MB per frame, so a core stays free for the menus and the sound. Each picture
is scaled to the size its box has on the screen before it becomes a texture,
so the 64 MB picture cache holds a whole page. The log's `browser` line
`reader tune: …` names the choice; `JUKAHUB_WEB_DECODE=0` goes back to decoding
on the drawing thread for one run. The page itself is painted once into GPU
tiles and copied each frame — 12 tiles on the Smart Pro S, 10 on the A133P
models (`JUKAHUB_WEB_TILES=0` paints it directly for one run) — and while its
pictures and web fonts arrive it is laid out again at most every 250 ms on the
Smart Pro S and 400 ms on the A133P models; the page as the server sent it is
drawn after 0.9 s and 0.8 s of its scripts. See
[BROWSER.md](BROWSER.md#speed-on-the-handhelds).

### CPU boost in games and the heat guard

Two things keep a game's clock where it belongs: **CPU boost in games** raises
it, and the **heat guard** lowers it whenever the handheld gets too hot,
whoever set the clock.

**CPU boost in games** (Settings → Performance, `cpuBoostGames`: `auto`
by default, `always` or `off`). The launch profile above lifts the governor and
the ceiling before the game starts, but the firmware's own launch scripts run
after it: TrimUI's `cpufreq.sh` files put an emulator back on `ondemand`,
sometimes under a lower ceiling, and Automatic CPU speed used to read a game
waiting on its GPU as quiet and step it down. A boosted launch is held instead.
Three seconds after the start, when the script's lines have run, every parked
core comes online and the clock is held at the top of what the launch may use:
`scaling_max_freq` there and, when the governor left is a dynamic one,
`scaling_min_freq` too, so no governor idles the clock between frames. With
Full speed while playing off, the top is the firmware's own ceiling. Auto
boosts N64, PSP, Dreamcast (NAOMI, Atomiswave), DS, Saturn, Jaguar, GameCube,
Wii and PS2 games, ports, and every game the Heavy-game boost takes, while the
PlayStation and the 8/16-bit consoles, which run at full speed well under the
top clock, keep following Automatic CPU speed (and save the battery); Always
boosts every game. A game's own options win: Performance there is a
boost, while Battery saver, Balanced or a CPU limit are not. An emulator on the
`userspace` governor (NextUI's minarch) sets its own clock and gets the heat
guard only. Everything goes back when the game ends, only where it is still
the value written, and the auto-performance marker in the temp directory
covers a crash. While it holds, the Automatic CPU speed row reads
`<game> · CPU boost · 2.0 GHz` (`heavy-game boost` for those games), and the
boost row shows the last session: `Last boosted: Tekken 3 · 2.0 GHz · peak 74 °C`.

**The heat guard** has no off switch, and neither has the fan's emergency speed
in Auto, Quiet or Max. The one exception is Fan → **Off (firmware)**, where
JukaHub does not write the fan at all — curve, emergency and hand-back included
— and leaves it to the firmware's own control (use it only where something else
drives the fan; the row says who that is). Every two seconds (in Automatic CPU
speed's tick, whether that is on or not) the guard reads the hottest CPU/GPU
thermal zone and the battery's own `temp`, and moves one dial: the highest clock
the heat allows.

| Reading | What the dial does |
|---|---|
| 3 °C or more under the soft limit (battery: 2 °C) | after 20 s, one operating point back up every 15 s, never sooner than 45 s after a step down; a level that proved too hot is tried again only every 2 minutes, until the chip has been cool for 3 minutes |
| just under the soft limit | holds; Automatic CPU speed steps no higher |
| soft limit | one step under the clock in front at once, then one more every 20 s while the reading is not falling |
| hard limit | one step every 4 s |
| critical limit | straight to 1.0 GHz, then lower (down to 600 MHz) while it stays there |

Hot and very hot steps stop at the first operating point at or above 1.0 GHz:
the game slows, it does not stop. Automatic CPU speed and CPU boost keep their
clock under the dial. A game JukaHub does not clock (its own CPU setting, a
launch script's ceiling, Automatic CPU speed off, the Heavy-game boost with CPU
boost off) has its `scaling_max_freq` lowered to the dial, and a raised
`scaling_min_freq` with it, and both put back once the dial lifts, only where
the value is still the guard's: a newer value someone else wrote is theirs.

The limits are per model. Chip temperature in °C, soft / hard / critical, on
**Heat limit** → Standard:

| Model | Chip | Why |
|---|---|---|
| Smart Pro (TG5040) | 80 / 87 / 95 | the thresholds Automatic CPU speed always used |
| Smart Pro S (TG5050) | 82 / 88 / 95 | its fan is flat out by 75 °C |
| Brick Pro (TG4040) | 76 / 83 / 92 | a smaller body than the Smart Pro |
| Brick and Hammer (TG3040), an unidentified TrimUI | 75 / 82 / 92 | the smallest body, whose metal back is the heat sink |

The battery's are 45 / 50 / 55 °C on every model. **Cooler** takes 6, 5 and
3 °C off the chip's limits and 3 and 2 off the battery's soft and hard ones;
**Warmer** adds 4 to the chip's soft and hard limits and 2 to the battery's.
The critical limit always stays 10 °C under the kernel's own lowest hot or
critical trip point on the chip's zones, and each limit at least a few degrees
under the next. With no temperature reading at all the dial holds, and only
the kernel's own limits apply.

A RetroArch game shows one line on its message line when the guard first slows
it ("Hot (84 °C): CPU slowed to 1.6 GHz to cool down"), one at critical ("Very
hot (95 °C): CPU at 1.0 GHz, save and let it cool") and one when it is back at
full speed; JukaHub's in-game menu adds "(cooling)" to its temperature
meanwhile, and the hub gets a toast. The log's `heat` lines name the model's
limits and the kernel's trip points at start, every step (`84 °C (hot, limit
80 °C): CPU limit none → 1.8 GHz`) and each warm game's peak when it ends.
Settings → Performance → **Heat limit** shows the temperature and what
the dial does now, and Drivers & hardware's Thermal line says where it starts.
`JUKAHUB_HEAT_GUARD=0` in the environment turns the guard off for one run, for
comparing.

### CPU frequency set by hand

Everything above picks the clock for you. **CPU frequency** (Settings → Power
& battery, under Battery; the same rows sit under Automatic CPU speed in Games
& emulators) lets you pick it yourself:

| Row | Key | Choices |
|---|---|---|
| CPU frequency | `cpuFrequency` | **Automatic** (the default), or one of the clocks the chip offers, in MHz from the top down (2000 … 408 MHz on the Smart Pro); **A** opens the list, **Left**/**Right** step and stop at the ends |
| CPU frequency for | `cpuFrequencyUse` | **Menus and games** (`all`, the default), **Menus only** (`hub`: JukaHub's own screens, video and music) or **Games only** (`games`: every game, port and app JukaHub starts) |
| Slow down when idle | `cpuFrequencyIdle` | off (the default): the CPU stays at that clock; on: it is a ceiling, and a governor that follows the load runs lower when there is little to do |

The list is the fastest cluster's operating points (`scaling_available_frequencies`),
so nothing outside the chip's own table is ever written; the Smart Pro S's second
cluster gets the same share of its own range. A clock set by hand holds
`scaling_max_freq` there and, unless Slow down when idle is on, `scaling_min_freq`
too, so no governor runs it faster or slower; the governor itself is never
touched. It is a session of Automatic CPU speed's own kind, with the same
compare-and-restore, hand-over between screens and crash marker, and it holds
whether Automatic CPU speed is on or off. Where it holds, Faster menus, the clock
part of Faster game starts, CPU boost in games and the Heavy-game boost's clock
stand aside (the Heavy-game boost's GPU, memory, read-ahead and priority work
still run). Nothing it holds is learned.

What still wins over it:

- **the heat guard**: its dial lowers any clock while the chip or the battery is
  hot and gives it back once they cool; the row then reads "held at 1200 MHz
  while it cools";
- **a game's own CPU options** (its profile or CPU limit in the library's options
  sheet): the more specific choice;
- **the idle screens**, which lower the clock a few seconds after they come up
  and put it back on wake, and the voice assistant's short boost.

A game's clock is set three seconds after it starts, once its launch script has
run (its first seconds run under the launch profile), so what goes back when it
ends is the script's own setting. In the hub a change is in force at once. A
value in the config may be written like `powerProfileMaxFreq` (`"1416 MHz"`,
`"1.4 GHz"`, `1416000` kHz) and means the chip's nearest clock; neither
`powerProfileMaxFreq` nor Full speed while playing caps a clock picked here.

The row reads `1416 MHz in menus and games · now 1416 MHz` (`Up to …` with Slow
down when idle on), the Automatic CPU speed row `<app> · set by hand · 1.4 GHz`,
and the rows standing aside say so. The log has `CPU frequency set by hand:
1416 MHz (for all, slow down when idle Off)` when it is chosen and `CPU frequency:
automatic again` when it is cleared. Juka's `performance_set` takes
`cpu_frequency` (`auto`, `1.4 GHz`, `1416`; the nearest clock the chip has), and
Settings search finds the row by "overclock", "underclock", "processor", "MHz"
and "GHz" too.

### Heavy-game boost

An Xbox game (hakuX), a GameCube, Wii or PS2 game where the handheld plays
them, an Xbox stream (GreenOvercast, started from the X1 pill, Cloud Gaming or
the library's Ports row) and — on the A133P models (Smart Pro, Brick, Brick
Pro, Hammer) — a PSP, Dreamcast (NAOMI, Atomiswave), Saturn, Jaguar, N64 or DS
game get more than the launch profile: on 1 GB of RAM and four A53 cores none
of them has a frame to spare. The Smart Pro S plays the second group without
it. Settings → Performance → **Heavy-game boost** (`xboxBoost`, on by
default; it was called Xbox boost until 2026-11-21 and the key kept that name)
does this for that launch only:

- the launch profile at full speed even with `powerProfiles` off (a
  `powerProfileMaxFreq` cap and the game's own CPU options still apply), and
  Automatic CPU speed stands aside, so the clock never steps down while the
  game waits on its GPU (CPU boost in games holds it at the top unless that is
  off, and only the [heat guard](#cpu-boost-in-games-and-the-heat-guard) slows
  it);
- every parked core online (`cpuN/online` reading `0`);
- the GPU's devfreq node under `/sys/class/devfreq`, by the name the driver
  registered — `gpu`, an address like `1c40000.gpu`, or a Mali, Vivante,
  Panfrost, Lima, galcore or Adreno name (`mali0`, `kgsl-3d0`) — on its
  `performance` governor, or with `min_freq` raised to `max_freq` where it has
  none. A node that is not there at all, a node that offers nothing to raise
  and a card already read ahead are named in the log (`boost on for …`)
  instead of being passed over silently: a tuning step that quietly finds
  nothing is a tuning step that never happened;
- the memory controller's devfreq node, where the kernel has one (a name with
  `dram`, `ddr` or `dmc`), the same way: an emulator of a 3D console waits on
  memory as much as on the CPU;
- the read-ahead of the disk the game is read from
  (`/sys/block/<disk>/queue/read_ahead_kb`) raised to 1024 KB where it is
  lower — the kernel's default is 128 KB — so a disc image streamed during play
  is read in long runs;
- JukaHub's memory: its textures and byte caches are emptied before the start,
  then the Go heap is handed back, the warm speech recognizer, the media
  library scan and the video link prefetch stop, and the page cache is dropped
  and compacted (every game start already stops the offline AI and the Piper
  voice); a start in the first minutes after power-on sets up the swap
  (Extra memory) at once instead of waiting for its quiet moment;
- the game's process group at nice −5 (an OldBits game keeps the nice −19 its
  launcher line gives it), ahead of background work, and JukaHub's
  own threads at nice 10 in the idle I/O class until the game ends (only
  threads that were higher are moved, and each gets its own value back);
- on a chip with a faster CPU cluster (the Smart Pro S: four cores at 2.0 GHz,
  four at 1.4 GHz) the game held to the fast cluster's cores from its start;
- "Hey Juka" closed for the game;
- streams only: Wi-Fi power saving off (`iw`, else `iwconfig`), as the
  Moonlight hand-off does.

A launch where one of those wrote nothing says why, in the same `xbox` line:
a GPU or memory node left at its own governor because its driver offers no
`performance` and no floor to raise, the CPU's online switches in a folder
that is not there, a card already read ahead, a chip with one clock or a fast
cluster under four cores (so nothing to hold the game to), a priority the
kernel refused, and the swap setup left to Extra memory's own quiet moment
(Extra memory off, or this run's setup already under way). A category that
finds nothing in silence looks exactly like one that worked.

The same holds for the half that runs beside the game: `JukaHub's caches
emptied`, `video link prefetch stopped (2 link(s))` or `no video link prefetch
to stop`, `media library scan stopped` or `media library not scanning`,
`speech recognizer stopped` or `speech recognizer not running (nothing to
stop)`, `page cache dropped`, `page cache already dropped for this start` (a port's own
clean-up did it just before) or `page cache not dropped (JukaHub is not root
here, or the firmware keeps it)`, `JukaHub's N threads behind the game` or the
reason none were moved (every thread already at the boost's priority or
behind it, or the thread list it read), and on a stream the radios: `Wi-Fi
power saving off (iw:wlan0)`, `Wi-Fi power saving already off on wlan0`, `no
wireless interface to unpause (looked in /sys/class/net)` or `no iw or
iwconfig`. JukaHub's threads are put back when the game ends (their own nice
and I/O class, only where the thread still holds the boost's — a worker that
set its own priority during the game keeps it); the radios are in the crash
marker too, because they outlive JukaHub. The prefetch, scan, recognizer and
page-cache steps are one-way by design: nothing was taken from a person, only
JukaHub's own work stopped, so nothing there is put back. The firmware's
music service is not the boost's: the hakuX launcher stops it for the game and
brings it back (`hakux_handoff.go`).

### Unused firmware processes

The stock firmware runs background processes JukaHub never uses: its own
music service (`musicserver` on TrimUI), the stock menu's Bluetooth settings
helper (`trimui_btmanager`; JukaHub talks to `bluetoothd` itself) and the idle
network servers (SSH, FTP, Telnet, Samba, SFTPGo, File Browser and a Syncthing
that is not JukaHub's own). `runtrimui.sh` starts them at boot, so they kept
running — and showing in the battery card's drain list — while JukaHub owned
the screen. JukaHub stops them at start on a TrimUI handheld (on a goroutine,
before its first frame), records how each ran (program, arguments, folder,
environment) in `/tmp/jukahub-fwprocs.json`, and starts them again when
JukaHub quits for the stock menu. A network server with a connection open is
in use and stays. While a game has the handheld with JukaHub closed (the
screen hand-off) the processes stay stopped and start again on JukaHub's next
exit; a record left by a crash is used by the next run. The firmware's menu,
input, keymon, scene, cooling, Wi-Fi and Bluetooth daemons are never touched,
and other devices are not touched. `hardwareservice` stays running because it
drives the Smart Pro S fan, and the lights while JukaHub is not driving them
(Stick lights off, or a screen hand-off game); `thermald` stays for cooling.
`player/fwprocs.go` holds the record and the decisions, and
`player/fwprocs_linux.go` the `/proc` scan, the stop and the restart.

Everything is put back when the game's process group is gone, and only where
the value is still the one written, so a launch script's own change wins. A
marker in the temp directory lets the next start put back what a crash left.
An Xbox game on the handheld is boosted differently, because JukaHub closes
for it (the screen hand-off, [CONTROLS.md](CONTROLS.md#hakux-on-the-smart-pro)):
the parked cores, GPU and memory clocks and the read-ahead are set just
before it quits and put back by that marker when it starts again after the
game, and the hand-off script gives the CPU the `performance` governor for
the game's length (JukaHub's memory, priority and wake word no longer
matter: it is not running).
An OldBits game on a 1 GB handheld takes the same hand-off (`oldbits_handoff.go`) when OldBits Hub's own
launcher, whose quit watcher ends it, runs it (JukaHub's fallback stays beside JukaHub): it runs as OldBits
Hub's own menu runs it (`LBHUB_WRAP=1`, nice −19, the firmware's sh and PATH), SSH and — with Free memory for
apps & games on — the other idle servers stop before JukaHub quits and start again when the game ends. Every
boosted hand-off's script also drops the page cache JukaHub left and compacts memory once JukaHub has gone, and
keeps the console log level at 1 and RCU grace periods expedited for the game's length, as JukaHub has them
while it runs (`JUKAHUB_KERNEL_TUNE=0` leaves both alone).
The log's `xbox` lines name each change (`boost on for Halo: …`, `boost off
after 42m0s of Halo: 3 of 3 values put back`), and the Settings row shows what
the last session got.

What the boost cannot do is make an emulator itself faster: that is the
emulators' own settings (see [Emulator speed](#emulator-speed) for RetroArch's
cores and JukaHub's PPSSPP, and GameCube speed for Dolphin). In an Xbox game,
**Menu** opens hakuX's settings: a lower render scale (0.5× is the default)
and display frame skip matter most, and both are kept per game ("Apply
settings" and a restart for the scale). For a stream that stutters, pick 720p
and 30 fps in GreenOvercast's settings.

### Emulator speed

Settings → Emulation → **Speed** decides, per console ("Adjust for"), how much
accuracy the emulators trade for frames. Each launch from the library gets its
console's level for that launch only, put back when RetroArch exits:

| Level | What it writes |
|-------|----------------|
| **Fast** | Frames skipped only when the handheld falls behind (the cores' audio-buffer frameskip: `auto` in PCSX-ReARMed, FBNeo, MAME 2000 / 2003 / 2003-Plus (`mame2000-frameskip`: the core's own words are "Skip rendering frames to keep the audio output in sync when the host cannot run the game at full speed. 'auto' uses the frontend's audio-buffer hint"), PicoDrive, Genesis Plus GX, Snes9x 2002, Snes9x 2005 and Snes9x 2010 — the two newer forks spell the key `snes9x_2005_frameskip` and `snes9x_2010_frameskip`, and mainline Snes9x registers no frameskip option at all — gpSP, mGBA, Handy, Beetle PCE Fast; PPSSPP's automatic frameskip; Flycast's automatic skip at "some"; YabaSanshiro's / Yabause's frameskip), Mupen64Plus-Next's threaded renderer and frame duping, melonDS's threaded renderer, DeSmuME's JIT, Virtual Jaguar's fast blitter, Opera's DSP thread; on every console above the 8/16-bit ones, RetroArch's run-ahead, preemptive frames and rewind off, an audio buffer of at least 64 ms for the frameskip to watch (unless that console's Latency is Low or Lowest) and, on the A133P with Threaded video on Auto, threaded video (software-drawn cores hand the GPU driver's work to another core) |
| **Fastest** | Fast, plus: PSP lazy texture caching, low curve detail, nearest texture filtering (`ppsspp_texture_filtering` nearest, or `TextureFiltering 2` in JukaHub's own PPSSPP); Dreamcast DSP off, per-strip alpha sorting, no mipmaps or anisotropic filtering, more skippable frames; PCSX-ReARMed's GPU thread on (`pcsx_rearmed_gpu_thread_rendering` enabled — its own table offers auto/disabled/enabled, and anything else fell to Auto); DeSmuME skipping one frame in two; Snes9x's transparency blend off (`snes9x_gfx_transp` disabled: the colour-math pass of every frame is skipped, so a waterfall, a shadow or a faded sprite loses its transparency) and Snes9x 2002's transparency effects off (`snes9x2002_transparency` disabled — the core's own words are "Disable to improve frame rate at the expense of rendering accuracy"); 3DO's CEL engine drawing each sprite list in one go (`opera_cel_speed` unlimited — "Above 1x is not accurate but can raise frame rates in drawing-bound games. 'Unlimited' draws each CEL list instantly") beside its DSP thread; the NES's Blargg NTSC filter off
(`nestopia_blargg_ntsc_filter` disabled — the core's own default is `composite`,
which modulates every frame into a CRT composite signal with its bleed, dot
crawl and softness); Game Boy's Cosine audio resampler and Fast colour
correction (`gambatte_audio_resampler` `cc` — "'Sinc' produces the highest
quality. 'Cosine' improves performance on low-end hardware" — and
`gambatte_gbc_color_correction_mode` `fast`, "may be used on low-end hardware
if the 'Accurate' method is too slow"); SameBoy's hardware colour emulation and
audio high-pass filter off (`sameboy_color_correction_mode` and
`sameboy_high_pass_filter_mode`, both `off`); Game Boy Advance through VBA Next
drawing every other frame (`vbanext_frameskip` `1`); Beetle Saturn at
its own recommended SH-2 sync window (`beetle_saturn_sh2_interleave` `8`, the
core's own "measured gain about 15% on Daytona USA and Virtua Fighter 2"), and
Kronos skipping every other frame (`kronos_skipframe` `1`); MAME 2010 skipping every other frame (`mame_current_frame_skip` `1` — its `vars[]` default is `0`, draw every frame), the Amiga (PUAE) skipping every other frame (`puae_gfx_framerate` `1`, the core noting it is "Not compatible with 'Cycle-exact'"), and the Faust SNES core (SupaFaust) horizontal blend off (`supafaust_h_filter` `512`: its default `phr256blend_auto512` blends each 256-wide frame up to 512); ARMSX2's GS at its cheapest (no mipmaps, nearest textures, no trilinear or dithering, minimum blending, GS readbacks ignored, deinterlacing off) while its emulated CPU keeps PCSX2's own timing; N64 Light graphics |
| **Emulators' own** | nothing |

Every value here goes back when the game ends: `emuSpeedPrepare` hands them to
`raScopeApply`, which records each key with the value the file had (or that it
had none) in `retroarch-launch-scope.json` before writing a byte
(`racfgscope.go`, `raScopePlanFormat`/`raScopeApplyFormat`), and
`raScopeRestoreLocked` — on RetroArch's exit, on the failsafe, and at the next
start — puts each record back, for any key and whether or not the table still
has it. A crash is the same path: the journal was written before the edit, so
the next start restores it. `player/emuspeed_restore_test.go` runs the same
apply-and-restore on a real file and requires the bytes back for
`yabasanshiro_frameskip`, `opera_dsp_threaded` and `opera_cel_speed`.

**Audited core by core, with nothing left to win** (each checked against its own
option table rather than from memory, 2026-12-01): **Genesis Plus GX**
`genesis_plus_gx_frameskip` is `disabled|auto|manual` and already `auto`;
**PicoDrive** `picodrive_frameskip` is `disabled|auto|manual` and already `auto`;
**Beetle PCE Fast** `pce_fast_frameskip` is `disabled|auto|manual` and already
`auto`; **FBNeo** `fbneo-frameskip-type` is `disabled|Fixed|Auto|Manual` and
already `Auto`; **MAME 2003-Plus** `mame2003-plus_frameskip` is
`disabled`, `1`–`11`, `auto`, `auto_aggressive`, `auto_max` (`core_options.c`),
so the level's `auto` is a value the core reads and skips with when the
frontend says it is behind — the two more aggressive values only skip on a
lower threshold, a smoothness trade with nothing more removed from a frame;
**MAME 2003** `mame2003_frameskip` takes the same `auto`. **DeSmuME** and
**DeSmuME 2015** `desmume_frameskip` is `0`–`9` and `desmume_cpu_mode`
`jit|interpreter`, both already at the level's values with the picture at the
core's own 1x; **melonDS** `melonds_threaded_renderer` (`enabled|disabled`) is
already `enabled` and the core has no frameskip; **Yabause**
(`yabause/src/libretro/libretro_core_options.h`) `yabause_frameskip` is
`disabled|enabled`, default `disabled`; **YabaSanshiro** registers its own in the
`yabasanshiro` branch of `libretro/yabause`,
`yabause/src/libretro/libretro.c`: `{ "yabasanshiro_frameskip", "Auto-frameskip;
enabled|disabled" }`. The first value of a variable is the frontend's default,
so auto frameskip is already on and `enabled` — not `disabled` — is the core's
default: the level's write is a no-op, and a player's own `disabled` is kept and
logged as theirs (it used to be written back to `enabled`); **gpSP** and **mGBA**
`gpsp_frameskip` / `mgba_frameskip` are `disabled|auto|auto_threshold|fixed_interval`
and already `auto`; **Handy** `handy_frameskip` is `OFF|Auto|Manual` and
already `Auto`; **Virtual Jaguar** `virtualjaguar_usefastblitter` was relabelled
`Accurate|Fast` in v2.3.2 with "the stored values deliberately left alone", so
`enabled` is still the fast blitter and the level already writes it; **Opera**
(`libretro/opera-libretro`, `libretro_core_options.c`) does register
`opera_dsp_threaded` — under `#if defined(THREADED_DSP) && defined(HAVE_THREADS)`,
values `disabled|enabled`, default `disabled`, "Run the DSP (audio processor) on
a separate CPU thread" — and `opera_lr_opts.c` polls it on every load
(`getval("dsp_threaded")` prefixes `opera_`) into `opera_lr_dsp_init()`, so the
key the levels write is the one current builds read. Its High Resolution already
defaults to off (`opera_lr_opts.c`:
`opera_lr_opts_get_high_resolution` reads `getval_is_enabled("high_resolution",
false)`), and its one per-frame trade, the CEL Engine Speed, is taken in the
Fastest row above. **FCEUmm**
(`libretro-fceumm`, `src/drivers/libretro/libretro_core_options.h`) has nothing
left: `fceumm_sndquality` is already `Low`, the value its own text calls the one
that does not "increase performance requirements", and `fceumm_ntsc_filter`
is already `disabled`. **Nestopia** is the exception among the light cores: its
`nestopia_blargg_ntsc_filter` defaults to `composite`, and that per-frame
filter is the trade Fastest takes (above). **Mainline Snes9x** has no frameskip
option to write, which is why its only trade is the transparency blend above.
**Stella** and **Stella 2014** (`stella-libretro`, `libretro_core_options.h`)
are already at `stella2014_color_depth` `16bit` (the cheap one of
`16bit|24bit`), `stella2014_low_pass_filter` `disabled` and
`stella2014_mix_frames` `disabled`; **ProSystem** (`prosystem-libretro`,
`core/libretro_core_options.h`) at `prosystem_color_depth` `16bit` and
`prosystem_low_pass_filter` `disabled`; **vecx** (`libretro/libretro-vecx`)
with `vecx_use_hw` `Software` — the software renderer, the cheap side of
`Software|Hardware` — `vecx_res_multi` `1` (no upscale) and
`vecx_bloom_brightness` `0`; **Beetle Lynx** (`beetle-lynx-libretro`,
`libretro_core_options.h`) at `lynx_pix_format` `16` (RGB565, the cheap side of
`16|32`) and `lynx_force_60hz` `disabled`. None of the four has a filter,
resampler or upscale on by default, so they get no table and every level leaves
them alone. **Kronos**'s other defaults are cheap too (`kronos_resolution_mode`
`original`, `kronos_video_filter_type` `0`, mesh and banding `disabled`), so its
only trade is the frameskip above.

**The arcade and computer cores, audited the same way.** **MAME 2015**
(`libretro/mame2015-libretro`, `src/osd/retro/libretro.c`) and **MAME 2016**
(`src/osd/retro/libretro.cpp`) register no frameskip in their `vars[]` at all —
read configuration, auto save/load, throttle, cheats, the nag/gameinfo/warning
screens, the alternate render method, boot to OSD/CLI, and on 2016 the "Main
CPU Overclock" whose default is `default` — so no level writes for them; their
throttle is the emulator's own timing and turning it off would run a game too
fast, not skip a frame. **FB Alpha 2012**
(`libretro/fbalpha2012`, `svn-current/trunk/src/burner/libretro/libretro.cpp`)
sets only the loaded game's DIP switches as variables, so there is no frameskip
key to take. **SwanStation** (`libretro/swanstation`,
`src/libretro/libretro_core_options.h`) already ships the cheap side of every
trade: `swanstation_GPU_ResolutionScale` `1`, `swanstation_GPU_TextureFilter`
`Nearest`, the three PGXP switches off with `WidescreenHack` off, and
`swanstation_GPU_UseThread` (its software renderer) already `true`; it has no
frameskip option. **Beetle PCE** (`libretro/beetle-pce-libretro`,
`libretro_core_options.h`) has no frameskip key either, and its defaults are
already the cheap ones: `pce_hires_blend` `disabled`, `pce_palette` `RGB`,
`pce_resamp_quality` `0` (the lowest of `0`–`6`) and `pce_ocmultiplier` `1`.
**blueMSX** (`libretro/blueMSX-libretro`, `libretro_core_options.h`) has no
frameskip key, `bluemsx_vdp_synctype` already `Auto` and
`bluemsx_nospritelimits` `OFF`. None of the six has a per-frame pass left to
turn off, so no level writes for them.

**Every supported core is accounted for, not only the ones with a trade.** The
list is the app's own core catalogue — `emuCoreSystems` in
`player/emusystems.go`, the table the Emulators and Core builds pages read to
say which console a core runs — **79 rows, which expand to 98 concrete core
stems** once the family prefixes are expanded (`emuSpeedCoreAliases`, e.g.
`mame` → MAME 2000/2003/2003-Plus/2003 Midway/2010/2015/2016/current,
`beetle_saturn` → Beetle Saturn and Mednafen Saturn). Each stem is in exactly
one of two states: a speed table in `player/emuspeed.go` (**41** of the 98 —
Azahar's core and the older Citra it shares a table with joined on 2026-12-07),
or a written reason in `player/emuspeed_coverage.go` (**57**) saying what was
checked and why no level changes it. The reasons group as:

* the 8/16-bit and handheld cores Automatic already leaves at the emulator's
own settings, and whose own option tables register no filter, resampler or
upscale to turn off (FCEUmm, Stella/Stella 2014, ProSystem, vecx, the Lynx,
Neo Geo Pocket and WonderSwan cores, Virtual Boy, Pokémon Mini, Gearboy, TGB
Dual, VBA-M, Meteor, SMS Plus, Gearsystem, Blastem, bsnes, QuickNES, Mesen,
Mesen-S, Beetle PCE and Mednafen PCE);
* the emulators that are not RetroArch launches at all — DuckStation, PCSX2,
  Play!, lrps2, and Dolphin (whose speed is `dolphin_speed.go`'s);
* the cores whose only lever is a correctness one — current MAME's and MAME
2015/2016's throttle (off runs games too fast), DOSBox-pure's CPU cycles, NeoCD's
CD speed — and the two cores with no frameskip at all (ParaLLEl N64, whose
cheap trade is the graphics plugin `n64light.go` takes, and FB Alpha 2012, whose
only variables are the loaded game's DIP switches).

`player/emuspeed_coverage_test.go` enforces the mapping: a core added to
`emuCoreSystems` without a table or a reason fails it, as does a placeholder
reason or a reason for a core the catalogue no longer names. It prints the tally
(98 / 41 / 57) on every run.

**The CPU clock, for the two consoles whose emulated CPU is the bottleneck.**
Beside the levels there are two rows for the emulated CPU's clock: **PS2 CPU
underclock** (ARMSX2's `armsx2_ee_cycle_rate`, `auto` | `100%` | `75%` | `50%`
— its own words are "Below 100% speeds up emulation but can cause stutter or
breakage") and **GameCube & Wii CPU clock** (Dolphin's `dolphin_cpu_clock_rate`,
`1.00` | `0.80` | `0.50` — stops of the core's own clock enum; 0.75 is not one,
so a launch writing it would store a value Dolphin never applies, which is what
`coreoptions_test.go` caught). The PS2 row's default, **Automatic**, follows
PS2 speed: **Fastest** runs the emulated EE at 50% (2026-12-16: Juka, "apply
every speed hack possible"), and Fast and Emulators' own keep the PS2's own
clock; a rate pins that clock at every level, and `100%` is how a game that
counts the emulated CPU's cycles — a boot sequence that waits on one — keeps
its timing at Fastest. The GameCube row defaults to the stock clock and only a
chosen rate writes it; **Aggressive** (Automatic on the A133P) spends 10% and
Dolphin's own throttle at unlimited (`dolphin_emulation_speed` `0.0`), with
fast-depth, no-copy-filter, fast-texture-sampling, fastmem-arena, skip-GC-BIOS,
force-progressive, pal60, early-XFB, EFB/XFB-to-texture and the slow-path
switches off. The row now offers 20%, 10% and 5% stops too. Fast,
Fastest and Extreme clear a clock trade left by another level (the old 50% or
Extreme's 80%): Extreme writes 80%, Fast and Fastest write 100% where the file
still held either. A game's own options file gets the same cleanup (including
the JIT and dual core); Dolphin's own leaves it. A player who wants 50% or 80%
chooses it in this row, whose value is merged after the level and wins. Each is written for that launch only,
through `raScopeApply`, and put back when RetroArch exits; the PS2's
accurate-timing retry of a crashed start resets its clock to 100% with the rest
of the picture (`ps2AccurateOptionValues`, `ps2_video.go`).

**The 3DS, when Azahar's libretro core is on the card.** The console counts as
Heavy (no run-ahead or rewind, the fast audio resampler) and has a speed row of
its own. Every level that changes anything writes the recompiler switches —
`citra_use_cpu_jit`, `citra_use_shader_jit` and `citra_use_hw_shader` at
`enabled`, over whatever the options file holds (`emuSpeedOpt.Always`), because
interpreting an ARM11 and a PICA200 on four A53s is not a slow game but a
stopped one; **Fast** writes those three and nothing else, **Emulators' own**
writes nothing, and **Fastest** adds the core's picture and clock trades —
`citra_cpu_clock_percentage` at `75`, `citra_shaders_accurate_mul` `disabled`
and `citra_texture_sampling` `NearestNeighbor` — the core's own value, where its
label says "Nearest Neighbor"; RetroArch matches the value, so the label spelled
as a value left the game-controlled sampler in place (`emuSpeedTableFor("azahar",
…)`) — for one launch, put back when RetroArch exits. The core registers no
frame-skip option at all, so a 3DS game that falls behind cannot drop a frame.
JukaHub does not
install the core (it expects 2 GB of RAM and a Vulkan driver — see
[GAME_LIBRARY.md](GAME_LIBRARY.md#nintendo-3ds-on-the-handheld)), so the row has
a launch to act on only after a player copies `azahar_libretro.so` into
RetroArch's cores folder by hand.

**Frame skipping, where the core has any.** Dolphin's frame skipping is VI Skip
(`dolphin_vi_skip`, "Skip VI updates to improve performance", off by default):
when it cannot keep up it stops running the vertical-blank interrupt for a frame
instead of slowing the game's audio and timing down. On this chip every frame is
late enough to engage it, and the dropped VI update can be the one a boot
sequence waits on, so **Fast, Fastest and Extreme write stock VI Skip off**
(a game's own options file gets the same cleanup, plus the JIT and dual core).
That is also how an old level's `enabled`
value is cleared: a level that merely omitted the key would leave it in the
core's options file. **GameCube frame skipping**
beside GameCube speed is the player's own choice — Automatic keeps the level's
off, On turns stock VI Skip on under any level (including "Dolphin's own"), and
Off pins it off even under a level for a game Dolphin warns it can freeze. The choice
replaces the level's entry in the table rather than writing the key twice, and
is written for one launch only.

**The PS2's own threads and patches.** ARMSX2 ships MTVU (VU1 on a thread of
its own) and Instant VU1 on, but a card where an old experiment or a hand edit
turned one off would keep the VU waiting on the EE on a four-core chip, so the
levels write both (`emuSpeedOpt.Always`): MTVU at Fast as well (it changes no
pixel), Instant VU1, the progressive No-Interlacing Patches
(`armsx2_no_interlacing_patches`) and the software renderer's four worker threads
(`armsx2_sw_threads`) at Fastest. A game that hangs with one keeps its own
setting in its own options file (RetroArch's "Save Game Options"), which no
level writes.

ARMSX2 has no frame-skip option at all — its table has none, and RetroArch skips
frames only while fast-forwarding — so a PS2 game that falls behind cannot drop
frames the way Dolphin can. The core's nearest trade is EE Cycle Skip
(`armsx2_ee_cycle_skip`, `disabled` | `mild` | `moderate` | `maximum`, disabled by
default; "Makes the emulated EE skip cycles. Helps games with obvious VU-driven
slowdown; can cause false FPS readings and breakage"). **PS2 cycle skip** is that
as a row of its own, **Automatic** by default: Fastest writes `maximum` when
the options file still holds `disabled`, below Fastest the measured governor
chooses, and **Off** pins `disabled` even at Fastest. It is written for one
launch only and reset to `disabled` by the accurate-timing retry with the stock
clock. Fastest also turns RetroArch's `video_vsync` and `audio_sync` off for
that launch. Treating it as a frameskip would be wrong: the game keeps its
speed and the emulated CPU's work is what is dropped, so it is a speed hack and
its own warning stands.

**A PS2 game that measures late gets cycle skip on its next start.** RetroArch
does not let a frontend change a core option in a running core, so JukaHub closes
the loop across launches with the reading it already takes: RetroArch's own
frame-timing line in the launch log (the one the Shader speed row shows) is kept
per game. A run below 97 % of the game's rate engages ARMSX2's cycle skip at
`mild` under 97 %, `moderate` under 60 % and `maximum` under 30 %, since that
core has no adaptive version. A dip under 97 % needs two runs in a row (one can
be a loading scene); a run below 60 % engages at once, because a game that slow
is not one. Two full-speed runs take it back off. A game JukaHub has already
measured (its command-port probe, or the number its Shader speed row shows) gets
the lever on its very next start with no frameskip run recorded yet, so a game
already measured at 2.39 of 60 FPS is a `maximum` cycle skip next time. **The
GameCube gets no automatic measured lever**: stock VI Skip is off in every
speed level and the frame-skipping row is the player's, because the
measured 1.87 FPS is exactly the case that used to turn on the option that
stopped the intro. The same
command-port probe still runs on a GameCube start, quietly, only to record how
far from playable the chip is (the title's FPS in Settings and
`data/shader-speed.json`); it changes no option. On a PS2 start, with no look
applied and the lever JukaHub's to move, the governor takes its own reading
from RetroArch's command port: while the core plays, RetroArch polls that port
once per emulated frame, so the pace of its GET_STATUS answers is the game's
frame pace. The port is the one the launch scopes on (`network_cmd_enable`), and
the reading needs no framebuffer, so it sees ARMSX2's Vulkan output on the PS2
and a KMS/DRM panel too. The first sample starts about nine seconds after the
launch (the loading skip and settle) and takes about two seconds at 2.39 FPS; it
is retried while RetroArch is still loading, and sampled again every ten seconds,
so the latest reading before the game ends is the one the next start uses. A
session shorter than `frameskipAutoMinRun` (30 s) still counts for that reading:
the 30 s minimum only gates folding the exit log into the record. The probe is
quiet (no toast) and keeps its reading under its own key in
`data/shader-speed.json`. If the command port cannot answer (the interface is
off or blocked, or a build does not read it), the probe writes nothing and
RetroArch's own line — 4096 frames, about 28 minutes at 2.39 FPS — remains the
only fallback. Nothing here was measured on a device; 2.39 FPS is the reading
that started this work.
The rows stay the player's: a choice by hand —
a non-default row (frame skipping On or Off, cycle skip Mild/Moderate/Maximum)
is never measured against or replaced, "Emulators' own" speed is left alone, and
the lever is scoped to that launch, so the options file is unchanged after the
game. The record lives in `data/frameskip-auto.json`.

**Auto** (the default) is by console and chip: the 8/16-bit consoles and the
handhelds keep their emulators' own settings; PlayStation, N64, DS, arcade and
the CD consoles get Fast; PSP, Dreamcast, Saturn, Jaguar and PS2 get Fastest on
the A133P models and Fast on the Smart Pro S. GameCube and Wii follow
**GameCube speed** (the Speed row with GameCube or Wii picked is that setting);
**PS2 speed** under Emulation is the PS2's own Speed.

A setting someone made wins: an option is written only where the core's
options file holds the core's own default for it, a key the file lacks is not
added, and a game's or a folder's own options file (RetroArch's "Save Game
Options") is left alone. A core that never ran has no options file yet;
RetroArch writes one when it exits, so its second start gets the level. The
GameCube and PS2 are the exception: their launch hooks make the core's own
options file (with its folder) for that first game, so the first PS2 game gets
Fastest and the CPU underclock/cycle skip rows, and the first GameCube game
gets its level (Extreme on the A133P, Fastest on the Smart Pro S) with VI Skip
off, instead of waiting for a second start.
JukaHub's own PPSSPP gets the PSP's level in its `ppsspp.ini` the same way
(`FrameSkip 1` + `AutoFrameSkip`, not while `SkipBufferEffects` is on, a pair
PPSSPP never runs together; Fastest adds `TextureBackoffCache`,
`SplineBezierQuality 0`, `TextureFiltering 2` (nearest: PPSSPP's
`[Graphics] TextureFiltering` is 1, Auto, unless someone set it, and 2 drops
the bilinear blend from every filtered texel) and no anisotropic filtering),
journalled in
`emu-speed-ppsspp.json` and put back after the game. No level skips the PSP's
GPU read-backs (since 2026-11-23): a game that shows a picture it reads back
from the GPU goes black without them. Heavy
consoles' cores also log warnings only once a core has played a game in this
run of JukaHub (a game that does not start is still diagnosed from the first
launch's full log). The log's `emulation` lines (`emulator speed for this
launch`) say what each launch got.

## PortMaster audio, per launch

Some ports start silent or crackly because they autodetect an SDL audio driver
the firmware does not have. JukaHub pins the driver **for the port process
only**:

| Key | Default | Meaning |
|-----|---------|---------|
| `portAudioWorkaround` | `true` (Linux only) | set `SDL_AUDIODRIVER` for port launches |
| `portAudioDriver` | `alsa` | driver name |
| `portAudioDevice` | *(empty)* | also sets `SDL_AUDIODEV` and `AUDIODEV` |

This is a child-process environment, not a system change: there is nothing to
restore if the port crashes or is killed, and JukaHub's own audio is untouched.
Non-Linux builds get no override at all.

## Ports that cannot run here

PortMaster ports declare their architectures in `port.json`
(`{"arch":["aarch64","armhf"]}`), with `info.txt` as a fallback. The Ports panel
reads that manifest and flags what this chip cannot run:

- `64-bit ready` — a 64-bit (or architecture-independent) build is present.
- `32-bit build` — the only builds are `armhf`, and this firmware starts 32-bit
  ARM programs (it has a 32-bit loader, as the stock TrimUI firmware does: its
  own apps and `/usr/trimui/lib` are 32-bit, and PortMaster's probe declares
  `DEVICE_HAS_ARMHF="Y"`). The port is offered and launched like any other.
- `32-bit only` — the only builds are `armhf`/`i386` and this firmware runs
  neither (an x86 build, or an armhf one on a 64-bit-only CFW); the row says so,
  appears in the panel summary (`2 ports · 1 cannot run here (32-bit only)`),
  and pressing it explains instead of launching a binary that cannot load.

The same rule judges the Ports Store before a download, so a store port the
launch would allow is not greyed out over its architecture. JukaHub being a
64-bit program says nothing about a port: what counts is whether the firmware
has a 32-bit ARM loader.

A small curated map in `port_compat.go` pins ports the community has
hand-checked; it overrides the manifest by folder name. Unknown ports get no
badge at all — a guess is worse than silence.

Manifests are sometimes wrong (a port with a 64-bit wrapper that does not list
`aarch64`). `portIgnoreCompat: true` in `jukauser.json` launches flagged ports
anyway; the badge stays visible so the decision is deliberate.

## Battery calibration

**Tools → Battery calibration** is for a battery % that jumps around or a
handheld that dies with charge still showing (the classic "dies at 15%"). It
runs the cycle ArkOS-style firmwares call calibration — one full charge, one
full drain — which is how the fuel gauge (the AXP PMIC on the Smart Pro and
Smart Pro S) relearns the cell's real capacity:

1. **Charge to full.** Plugged in until the battery says Full, or reads 100%
   with almost no charge current for ten minutes.
2. **Run it down.** Unplug and play as usual until the handheld switches
   itself off. A background sampler — not tied to any screen, so it keeps going
   behind games — logs the raw gauge and the voltage once a minute to
   `battery_cal_samples.jsonl` in the data folder (appended and fsynced, so a
   power cut keeps every earlier reading; thinned past 3000 readings).
3. **Finish.** On the next start JukaHub sees the last reading was 5% or less
   (or the voltage near the cutoff) and finishes by itself; any other ending
   gets one question on the screen: "Did it switch itself off?".

From the drain JukaHub also learns how far off the % was. The true charge at a
reading is the share of the run's use still ahead of it, so the method assumes
a fairly steady load and the screen says so. Use is counted from monotonic gaps
capped at five minutes; a longer gap (suspend, reboot, JukaHub not running)
counts for what the level dropped at the run's own pace, so a wrong wall clock
before NTP never stretches the run. The readings are binned at gauge 0, 5, …
100, pooled to be monotonic, and stored as a 21-point table in
`battery_cal.json`. The result is said in plain words ("Your battery read 14%
when it actually shut down", "The gauge is accurate within 3% — no correction
needed"), and **Correct the battery %** turns on by itself when the gauge was
more than 4 points off and the run was not rough. With it on, every reader of
the level — the corner, the battery saver, the low-battery warning and guard —
sees the corrected %, so the warning comes at a true 5% and the guard at a true
3%.

Honest limits: nothing is written to the PMIC (no register writes, no "reset
gauge" files — they differ between drivers and a wrong one can stop charging).
Charging, cancelling or Reset calibration never touch the battery itself. The
correction is learned on a discharge and applied while charging too, where the
gauge's curve differs a little. A run that was charged before it ran out goes
back to step 1. No battery reported (Windows desktops) shows "Not available on
this device".

## Stock Smart Pro hardware limits

On firmware 1.1.0, the AXP2202 battery exposes charge counters and a
read-only `constant_charge_current`, but no charging end threshold or writable
charge-stop control. JukaHub therefore does not offer an 80% charge limit on
this image. Changing the displayed battery percentage through calibration
does not stop charging.

The built-in ALSA codec identifies itself as `audiocodec`. JukaHub selects it
by that ID, so it can find the speaker controls even when a USB DAC takes card
0 at boot. `amixer -c audiocodec scontrols` worked on the tested Smart Pro;
volume on an attached USB DAC still needs a live test. Stock 1.1.0 keymon maps
its 20 audible steps to raw digital attenuation from 45 down to 0, with step 0
at raw 63; live steps 1 and 4 matched that map. JukaHub now uses the stock map
on this model. If the built-in codec is absent, it leaves volume alone rather
than changing an unrelated USB card.

The same firmware has configfs FunctionFS for USB file transfer, but its
kernel explicitly omits ECM and RNDIS gadget functions. It cannot offer
networking over USB without a different kernel.

## The FN switch

On the original Smart Pro the FN slide switch is a latching GPIO (gpio243,
the pin Travel lock reads). Settings → Power & battery → **Fn key setting**
opens TrimUI's own Fnkey setting, in the stock screen's multi-selection shape
(its 1.0.3 editor checks several functions at once). A opens a list that stays
open while functions are checked:

| Function | Slid | Slid back |
|----------|------|-----------|
| CPU performance | the menus keep the fast clock (the Faster menus boost, held) and the game CPU boost is *Always* (Settings → Performance) | both go back to what they had |
| Mute | the speaker goes to 0 | the level it had comes back |
| Stick lights off | the lights go dark, in games too | the lights show your mode again |
| Airplane mode | Wi-Fi and Bluetooth off | exactly the radios that were on come back |
| Fast forward | a running RetroArch game plays fast (`gameHotkeysFastToggle`) | normal speed comes back |
| Night mode | the screen turns warmer (Colour temperature offset −14 on the driver node, or JukaHub's own soft tint where the node is missing) | your saved Colour temperature comes back |
| Travel lock | the power button cannot wake or start the device | it works again |

CPU performance is a live boost, as the stock Fnkey setting's CPU mode is:
while the switch is slid, JukaHub's own menus hold the fast clock through the
Faster menus boost (`player/uiboost.go`), and games started then get the game
CPU boost. It works with Faster menus off, and the heat guard still lowers the
clock when the chip or battery is warm.

Nothing checked is Nothing, the default. Mute, Stick lights off and Travel lock
are offered only where the device has something for them to drive. Fast forward
and Night mode always show; Fast forward does nothing while no game runs, and
Night mode's saved Colour temperature is never changed (`player/nightmode.go`). Travel lock
is the old **Travel lock** switch, unchanged (its boot hook included): checking
it takes the hook and clears the other functions; checking anything else turns
it off. A config with the old single choice (`fnSwitchMode`) still runs it, and
the old key follows the first function, so a build without the list keeps
working. The list itself is `fnSwitchModes`.

Which position is which is not documented, so the first function checked on a
device stores the position the switch is in right then as "off" (`fnSwitchAt`,
like `travelLockAt`), the reader's first refresh does the same when the setting
is already there, and Travel lock does it for its own pin. A pin that is not a
switch never changes and so never does anything. The switch's position decides,
nothing is toggled blindly: slid on, only what is not muted, dark or blocked
changed; slid back, only what the switch did is undone. What it holds is kept in
`fnSwitchHeld`, so a restart with the switch slid back unmutes, brings the
radios back and lets the menus' clock down, and a restart with it slid on
applies the functions again. A
goroutine reads the pin every 250 ms (two equal readings make a position), so
the switch works while a game runs; toasts only show when JukaHub has the
screen.

**The switch's own notification.** Every settled move of the switch raises
JukaHub's card at the top of the screen for 2.4 s — `FN on · Mute + Stick lights
off`, or `FN off` — whatever the setting is, including with nothing checked
(`player/fnhud.go`). It is drawn like the volume card rather than left to the
stock OSD, whose pop-up belongs to the firmware's own layer and can linger; this
one goes away by itself. It is not drawn while a game owns the screen.

**The other TrimUI handhelds.** On the Smart Pro S, Brick, Brick Pro and Hammer
the firmware reads this switch itself and runs its own Fnkey setting, so there
JukaHub has no pin to drive: the row is shown but disabled, says so, and names
**App → Fnkey setting** (the stock screen) instead. This is the same split as
Travel lock, which only the original Smart Pro can lock.

## Stick lights: critical battery, screen brightness, achievements

Three additions to Settings → Stick lights:

- **Critical battery.** With the Low battery warning on, at 5% or less and not
  charging the slow red breath becomes a faster (1 s), deeper and brighter
  pulse (the indicator brightness plus 40 points), until the charge is back at
  7%.
- **Follow screen brightness** (`led_follow_screen`, off): the lights'
  Brightness is scaled by the backlight's level, never below 10% and never
  above the Brightness you set; Off stays Off. The warnings keep their own
  Indicator brightness.
- **Celebrate achievements** (`led_celebrate`, on): a RetroAchievements unlock
  runs a three-second rainbow over the rings, over the game too, and then they
  show what they showed before. On rings where a colour change costs a dip it
  is six pure colours faded through dark. Nothing happens with the lights off,
  at Brightness Off, or where the LEDs have no colour.

## GPU boost in games

Settings → Performance → **GPU boost in games** (`gpuBoost`) does for
other games what Heavy-game boost does for the GPU: the GPU's devfreq node —
by the name its driver registered, `gpu`, an address, or a Mali, Vivante,
Panfrost, Lima, galcore or Adreno name under `/sys/class/devfreq` — runs its
`performance` governor, or has `min_freq` raised to `max_freq`, for the length of
one launch.

| Value | Boosted launches |
|-------|------------------|
| `auto` (default) | N64, PSP, Dreamcast (and NAOMI / Atomiswave), Nintendo DS, Saturn, PlayStation, GameCube / Wii, PS2, and ports |
| `always` | every game and port |
| `off` | none |

It uses Heavy-game boost's own plan and lock, so the two never write the node
at once, and a launch Heavy-game boost already holds is left to it. Values are put back
when the game's process group is gone, only where they are still the ones
written; a marker in the temp directory (`jukahub-gpu-boost.json`) lets the
next start put back what a crash left. CPU governors are not touched
(Automatic CPU speed and the launch profile own them). The row only shows on a
handheld whose GPU has a devfreq node; the log's `gpu` lines say what each
launch got.

## Video memory (VRAM)

A PC with built-in graphics sets part of its RAM aside as video memory in the
firmware, and handheld PCs let you assign it (a ROG Ally in Armoury Crate);
Winlator asks for a Video Memory Size for Windows games. The TrimUI handhelds
have nothing to set aside: the A133P's PowerVR GE8300 and the A523's Mali-G57
take their textures and buffers from the same 1 GB as everything else, when a
game asks, so its graphics get whatever is free at that moment. Settings →
Performance → **Video memory (VRAM)** (`videoMemory`) assigns a size
anyway and makes it true where it can be:

- **Room at every start.** When a game, emulator, port or app takes the screen
  with less than the size free (MemAvailable plus the share of free swap the
  AI's check counts), JukaHub gives back what only it holds: its own textures
  — they live in that same memory — and byte caches at once, then its Go
  heap, its idle helpers (the speech recognizer unless "Hey Juka" keeps it,
  the offline AI's server, a Piper voice), the video link prefetch, the media
  library scan and the kernel's page cache. It never closes an app. The row
  then says how much the last game started with ("Made room for the last
  game: 498 MB free").
- **What Windows games see.** Under Wine, Direct3D and DirectDraw report the
  size as the graphics card's memory (`WINE_D3D_CONFIG=VideoMemorySize=<MB>`,
  which wins over the prefix's registry and leaves the prefix unchanged), so a
  game that refuses to start below some amount of VRAM, or picks its texture
  quality by it, sees what was assigned. A Wine profile whose own
  `WINE_D3D_CONFIG` names `VideoMemorySize` keeps its value.

| Value | What happens |
|-------|--------------|
| Auto (default) | Nothing is assigned: games take what is free — on a 1 GB handheld a game that starts with under 260 MB free still gets JukaHub's caches emptied, as every app and heavy game does with Free memory for apps & games on — and Wine guesses from the GPU |
| 64 MB to 512 MB | That much kept free at each start; Windows games see that much VRAM |

The list stops at half the RAM (512 MB on the 1 GB handhelds): past that the
game would have little left to run in. A bigger number written into
`jukauser.json` by hand still reaches Wine, while the room kept stays at half
the RAM. More VRAM does not make the GPU faster; it decides whether a big
game's textures fit without the kernel first pushing other memory out. The
log's `mem` lines say what each start found and freed (`video memory: 512 MB
assigned, 301 MB free as a game took the screen`, then `freed … for video
memory`). For more memory overall there is **Extra memory (swap)**
(`memorySwap` in [CONFIGURATION.md](CONFIGURATION.md)).

## Free memory for apps & games

A 1 GB handheld has room for JukaHub or for a big app, not always for both.
Settings → Performance → **Free memory for apps & games**
(`launchFreeMemory`, on by default on the TrimUI handhelds) hands whatever
JukaHub starts — an app from Apps or the App Center, a port, a Windows program,
an Android game, an emulator, a game from the library — the handheld's memory,
and hands it back afterwards:

- **What stops.** Before the program starts, apps and games still running from
  an earlier run end for good (the rules of *Close all apps & games*). The
  firmware's idle background servers stop until the program ends: SSH
  (`dropbear`, `sshd`), FTP (`ftpd`, `vsftpd`, BusyBox `tcpsvd` running
  `ftpd`, …), Telnet, Samba (`smbd`, `nmbd`), SFTPGo, File Browser and a
  Syncthing that is not JukaHub's. A server with a connection open to it — an
  SSH session, a copy over Samba — is in use and stays. JukaHub's own
  Syncthing stops too (syncing waits for games anyway), and so do its idle
  helpers: a Piper voice, the speech recognizer (unless "Hey Juka" keeps it),
  the offline AI's server, the video link prefetch and the media library scan.
  The firmware's input, audio, Wi-Fi, Bluetooth and VPN daemons, its menu and
  anything not named here are never touched.
- **Memory.** JukaHub's textures and caches are emptied, its Go heap is handed
  back and kept small while the program runs (GOGC 25), and the kernel's page
  cache is dropped and memory compacted. A library game on a console the
  handheld plays with room to spare only gets the caches trimmed, so the menu
  is back at once afterwards. The kernel starts reclaiming sooner
  (`vm.watermark_scale_factor` 10 → 100: kswapd keeps about 10 MB free ahead of
  the program's allocations instead of making it wait for them), and with zram
  idle pages go into it first (swappiness 100).
- **Swap.** The swap goes on as the program starts instead of at the quiet
  moment two minutes after JukaHub starts: zram where the kernel has it (the
  stock TrimUI kernels do not), and the swap file when it is already written. A
  launch never starts writing the file — that would compete with the program
  for the card — and a write a game paused carries on where it stopped at the
  next quiet moment (`memorySwap` in [CONFIGURATION.md](CONFIGURATION.md)).
- **Everything comes back** three seconds after the last program ends, whether
  it quit or crashed: each server starts again from its own program,
  arguments, folder and environment (unless it is running again already), each
  kernel value goes back where it still holds what was written, and JukaHub's
  collector and Syncthing return. What to put back is written to
  `/tmp/jukahub-launch-restore.sh` before anything stops, so if JukaHub quits
  during the app its exit hook runs it, if JukaHub is killed `launch.sh` runs it
  once JukaHub is gone, and one still there runs at JukaHub's next start.

The log says what each start did and what each end put back:

```
mem: free memory for Moonlight: kernel reclaims sooner (watermark_scale_factor 10 → 100); stopped SSH server (pid 812), Samba (pid 820), JukaHub's Syncthing until it ends; JukaHub's heap kept small (GOGC 60 → 25); swap: On: 3.8 GB swap file on the card, 12 MB in use; 611 MB available (402 MB before)
mem: free memory for Moonlight over after 24m3s (it ended): put back watermark_scale_factor 10; SSH server started again; Samba started again
```

While an app runs, SSH answers only if a session was already open when it
started. Turn the row off to start programs beside everything that runs;
`JUKAHUB_LAUNCH_ROOM=0` in the environment turns it off for one run.

## Threaded video in RetroArch

RetroArch can run its video driver on a thread of its own (`video_threaded`).
That hides slow frames on a weak CPU, but frames reach the screen a little
later and less evenly, and on the Smart Pro S's A523 the uneven pacing shows.
**Settings → Emulation →
Threaded video**: *Auto* (the default) turns it off for RetroArch games started
from the library on a Smart Pro S and leaves RetroArch's own value on the other
TrimUIs and PCs; *On* and *Off* set it everywhere. Like the other Emulation
settings it is written for that launch and put back when RetroArch exits, so
games started from the firmware's menu keep RetroArch's own setting
(`raTuningThreaded` in [Configuration](CONFIGURATION.md)).

## Related

- Ports and PortMaster installation: [PORTMASTER.md](PORTMASTER.md)
- Emulator discovery and the Emulators panel: [DEVELOPMENT.md](DEVELOPMENT.md)
- Config keys in general: [CONFIGURATION.md](CONFIGURATION.md)
