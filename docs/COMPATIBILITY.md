# Performance & Compatibility Intelligence

The A133P in the Smart Pro is comfortable with PS1 and lighter systems. N64,
Dreamcast and PSP are game-dependent: some titles hold full speed, others need
frameskip, a lower render size or a different core. GameCube, Wii, Nintendo
3DS, PlayStation 2 and Xbox are named as well: instead of "unreported", each
has a hardware tier that says plainly how well its games run on the handheld
(see
[GameCube, Wii, Nintendo 3DS, PlayStation 2 and Xbox](#gamecube-wii-nintendo-3ds-playstation-2-and-xbox)).
JukaHub's compatibility panel turns that guesswork into three answers:

* **What is known about this ROM** — a community report, or an honest hardware
  tier when nobody has reported it yet.
* **What to try** — a one-press boost plan with concrete emulator settings.
* **Which core build to use** — the build JukaHub recommends and the builds that
  are actually installed on the device.

Open it from **Emulators → Smart Pro Compatibility**. Nothing on this screen
launches a game or changes a ROM; it prepares the emulator and records what it
did.

## The report catalog

Reports live in the app data folder:

```text
data/performance/
├── catalog.json      starter catalog (copied once, never overwritten)
├── import/*.json     community packs, loaded automatically
├── local/*.json      your overrides; a matching id wins
├── boost/*.json      recipes written by the panel
└── cores/            optional core-build pool
```

On the handheld that is `Apps/JukaHub/data/performance`. Drop a pack in
`import/` and press **Y** in the panel (or reopen it) — no restart is needed.

A file can hold one report:

```json
{
  "schemaVersion": 1,
  "id": "n64-goldeneye-007",
  "title": "GoldenEye 007",
  "system": "Nintendo 64",
  "aliases": ["Golden Eye"],
  "status": "performance-issues",
  "verifiedOnSmartPro": false,
  "core": "mupen64plus_next",
  "coreVersion": "2.5.9",
  "notes": "Four-player split-screen drops frames.",
  "settings": {
    "frameSkip": 1,
    "resolutionScale": 75,
    "audioQuality": "low",
    "retroArch": {
      "mupen64plus-169screensize": "640x360"
    }
  }
}
```

…or a bundle with a shared header:

```json
{
  "schemaVersion": 1,
  "updated": "2026-10-20",
  "entries": [
    { "id": "ps1-final-fantasy-vii", "title": "Final Fantasy VII", "system": "PlayStation", "status": "playable" }
  ]
}
```

Only the fields a report needs are required. Missing settings fall back to the
platform tier.

### Status values

| `status` | Meaning in the panel |
| --- | --- |
| `playable` | Runs at the baseline; no boost is offered first. |
| `audio-issues` | Sound crackles or drops; lower audio quality is suggested. |
| `performance-issues` | Slowdowns; frameskip and/or a lower render size are suggested. |
| `unplayable` | A report says it does not work; the plan is a best-effort experiment. |
| `unknown` | No verdict; the hardware tier is shown instead. |

`verifiedOnSmartPro` is a claim, not an automatic promotion. Set it to `true`
only when the game was actually tested on this hardware. The panel shows
**VERIFIED ON SMART PRO** for those reports. Without a report, PS1 and lighter
systems carry the **SMART PRO TIER** badge; N64, Dreamcast and PSP carry
**GAME-DEPENDENT** until a community report says otherwise. The heavy consoles
carry badges of their own: **HEAVY · MOSTLY SLOW** for GameCube on the A133P
models and Wii on the Smart Pro S, **RUNS POORLY** for Wii on the A133P models,
and **EXPERIMENTAL** for Xbox through hakuX.

### Matching

A ROM matches on its **system** plus its **normalised title**. Normalisation
strips the file extension, region/revision tags such as `(USA)` or `[!]`, and
punctuation. Alternate names must be listed in `aliases`; the panel does not
guess with fuzzy matching, so a report for the wrong game is never applied by
accident.

The systems scanned from `Roms/<system>/` are the same ones JukaHub's ROM
library uses: NES, SNES, Game Boy, GBC, GBA, Mega Drive, PlayStation, Nintendo
64, Saturn, Dreamcast, PSP, Nintendo DS, GameCube, Wii, Nintendo 3DS,
PlayStation 2 and Xbox.
The starter catalog has no reports for those five consoles yet (the seed is
community data, not JukaHub's guesses): the hardware tier is the honest answer
until a community pack reports a game.

## Boost plans

A plan is built from the report when one exists, otherwise from the hardware
tier. It contains a frameskip, a render scale and an audio quality, plus the
documented RetroArch core options for the recommended core. The panel writes:

1. `boost/<key>.json` — a readable recipe with the settings, core, ROM path and
   timestamp. This is always written, even when no emulator config is found.
2. When RetroArch's config folder exists, `config/<Core>/<Game>.opt` — a
   per-game core-option override. It is applied on the next load of that ROM.

JukaHub never edits a global emulator config. The override starts with a
`# JukaHub boost mode` header; **X** removes only overrides with that header and
the matching recipe, leaving a user-authored `.opt` alone.

A game's own `.opt` is the only options file RetroArch reads for that game:
every option missing from it falls back to the core's default, not to the
core's or the content folder's `.opt`. So the override carries the options
RetroArch would otherwise have read for the game (the content folder's
`<folder>.opt`, else the core's `<Core>.opt`) under the boost's own values; a
boost that changes the N64 render size does not also switch off what the
firmware tuned for the GPU.

The core options use libretro's documented keys, for example:

| Core | Option |
| --- | --- |
| PPSSPP | `ppsspp_frameskip`, `ppsspp_auto_frameskip`, `ppsspp_internal_resolution` |
| Flycast | `flycast_frame_skipping`, `flycast_skip_frame`, `flycast_internal_resolution`, `flycast_threaded_rendering` |
| Mupen64Plus-Next | `mupen64plus-169screensize`, `mupen64plus-43screensize` |
| PCSX-ReARMed | `pcsx_rearmed_frameskip` |

A report can add or correct keys in `settings.retroArch`; the panel treats the
catalog as the source of truth. Frameskip is only emitted for cores that expose
it (PPSSPP, Flycast and PCSX-ReARMed); N64 and DS plans lower the render size
instead of promising a setting their core does not have. The default plans are
deliberately conservative and never touch a setting known to break a game
outright.

**A** applies the selected game's plan. **X** reverts it. The recipe is
reviewable, so a user can see exactly what changed and copy it to another card.

## Core-build manager

The second tab lists the cores JukaHub can see:

* **ACTIVE** — a core binary in RetroArch's `cores/` folder.
* **POOL** — an extra build in `data/performance/cores/<core>/<version>/`.

The pool layout is intentionally simple:

```text
data/performance/cores/
└── ppsspp/
    ├── 1.17.1/ppsspp_libretro.so
    └── 1.18.0/ppsspp_libretro.so
```

Press **A** on a pool build to activate it. Close RetroArch first; JukaHub is
not the process that owns its loaded cores. JukaHub copies the current active
binary to `<name>.jukahub-<timestamp>.bak` beside it and installs the selected
build as `<core>_libretro.so` (or `.dll` on Windows). The previous core is never
deleted.

Those `.bak` files are the undo, and the **Emulators** page turns them into a
key: **R1** on a tile whose core has one puts the newest build back, keeping the
build it replaced so the press is reversible. It is the same operation as
activating a pool build, so it works on a card with no pool and on the Windows
build, and it never fetches anything. See [CONTROLS.md](CONTROLS.md#emulators).

Each game's detail pane names the core its report was written for and whether
that core is **active**, **outdated**, only in the **pool**, or **missing**. A
recommendation therefore never points at a core the user does not have.

### Fetching newer builds

On a TrimUI Smart Pro, opening **Emulators** also fetches the complete ARM64
buildbot index in the background. Every published core that is not on the card
appears as a **Not installed** tile, even when there is no ROM folder yet. Press
**A** to download and activate that core; the same checksum and firmware-load
checks apply. These are RetroArch cores, so installing one does not create a
firmware `Emus/` launcher or make a console the hardware cannot run playable.

**U** (or **L1**) on the Core-builds tab checks the libretro aarch64 buildbot
and fills the pool with copies of any installed core whose build differs from
the one the index lists. The comparison is the CRC32 the index publishes, so a
core that already matches is left alone, and a download that does not match the
promised checksum is thrown away instead of installed.

Fetched builds land in `data/performance/cores/<core>/<date>/`, next to a
`source.json` that records the URL, checksum and fetch time. **Activating one is
still a separate press** in the same tab: the download can never replace the core
RetroArch is using, and activation keeps the previous binary as a `.bak`. This
channel is nightly, not stable — the buildbot publishes no stable aarch64 tree —
so treat a fetched build as a candidate to try, not as a guaranteed upgrade.

A build is only kept if it can load on this firmware. The buildbot compiles its
nightlies on its own build image, not against the handheld's userspace (TrimUI's
firmware has shipped glibc 2.33 since 1.0.4), so before a download reaches the
pool — and again before any activation or rollback replaces a core — JukaHub
reads the binary's ELF header and version tables: it must be the architecture
RetroArch here runs (read from the `ra64.trimui` that owns the cores folder),
and every symbol version it needs (`GLIBC_2.34`, `GLIBCXX_3.4.30`, …) must be
one the firmware's own library defines. A build that fails is refused with the
reason — "the 2026-11-09 build cannot load on this firmware: needs GLIBC_2.34;
this firmware's libc.so.6 has up to GLIBC_2.33" — the installed core stays, and
that exact build (by its checksum) is remembered in
`data/performance/core-refused.json` so the daily check does not download it
again; the next build the index lists is checked as usual. The same check
refuses a build that links a device-access library — libudev, libusb, BlueZ's
libbluetooth, libevdev — that neither the firmware's folders nor RetroArch's
own have: RetroArch does not bring those, and every start would end at its
`dlopen`. The refusal names every such library at once ("needs
libusb-1.0.so.0 and libudev.so.1, which this firmware does not have").

Where RetroArch can start on JukaHub's glibc (below), JukaHub supplies
libusb, libudev, libbluetooth and X11's input library libXi itself instead
(libXi since 2026-11-24: a stock Smart Pro had every other library the
buildbot's Dolphin links, and refused it for "libXi.so.6 and
libusb-1.0.so.0"; Dolphin uses it only in an X11 window, never in
RetroArch's): it writes small stand-in libraries into
`data/private-glibc/devlibs/` (a few kilobytes each, no download) that
export exactly the functions and symbol versions the core imports and answer
"no such device" — libusb's "not supported", a NULL udev, no Bluetooth
adapter, no XInput 2 — which is all a handheld could offer Dolphin's USB,
GameCube-adapter, Wii Remote and X11 input code anyway. They are written when the
updater checks such a build, before every launch of a core that links them
(whichever way the core reached the card: RetroArch's own Online Updater
included), and by the start's look at the installed cores; `devlibs.json`
lists what each one exports, and a later build that imports more widens it.
The folder goes last on the library path of the launches of such cores and
of RetroArch's own menu on JukaHub's glibc (which may load one), so a
firmware that has the real library keeps it. libevdev gets no stand-in:
Dolphin's evdev input backend needs a working udev, so a build that links it
stays refused, the refusal naming it alone. A build that loads only with the
stand-ins must then have every library it links somewhere RetroArch looks,
or it is refused with the missing ones named. This is what lets the libretro
buildbot's Dolphin — a desktop build that links libusb, libudev and libXi —
run when JukaHub's own TrimUI build of it is not published.

On the 64-bit TrimUI handhelds a symbol version the firmware lacks is no
longer the end of it: with Settings → Games & emulators → **RetroArch's C
library** on **Automatic** (the default), RetroArch starts on JukaHub's
private glibc 2.39 for a core that needs it ([PRIVATE_GLIBC](PRIVATE_GLIBC.md#retroarch)).
A build whose only problem is such a gap in libc, libm, libpthread, libdl,
librt, libstdc++ or libgcc_s gets that runtime installed and RetroArch probed
first, then the check reads the runtime's libraries before the firmware's — so
the newest nightlies install. Builds refused only for that are fetched again
once a RetroArch passes the probe. A core the card does not have yet is
checked as the file it will become, in the first cores folder JukaHub may
write, whose RetroArch decides; until 2026-11-20 it was checked against the
firmware's libraries alone, which refused the buildbot's Dolphin
(`GLIBCXX_3.4.32`) on a Brick Pro whose RetroArch could have run it. A build
refused only because the runtime's download failed is not remembered. A gap
in libstdc++ or libgcc_s needs the complete runtime from Ubuntu's signed
index: a card whose runtime is the pinned glibc-only fallback gets the
complete one first (2026-11-22; before, every such build stayed refused there,
the buildbot's PPSSPP on a Smart Pro among them). When the runtime cannot be
used, the refusal says why before the firmware's gap — "cannot load on this
firmware's own C library, and JukaHub's newer one could not be used: RetroArch
did not start on it (…)" — and a press on the Emulators page then installs
JukaHub's own TrimUI build of the core from the `cores-aarch64` release below,
when it has one, instead of stopping there (an update leaves a working
installed core alone). **Firmware's only** restores the strict
check above. Archives are
streamed to the card, including MAME's build, which exceeds the old 96 MB
limit. A corrupt archive over 512 MB or an extracted core over 1 GB is refused
and remembered the same way.

`GLIBCXX_3.4.30` in such a refusal is not a glibc version, however much it
reads like one: GLIBCXX numbers the C++ library, libstdc++ — 3.4.29 is GCC
11's, 3.4.30 GCC 12's — which the buildbot's nightlies need and the firmware's
own (GCC 7's, up to 3.4.24) lacks. JukaHub's glibc 2.39 runtime carries GCC
14's libstdc++, which defines every version up to 3.4.33, so it covers them,
and a refusal that names a GLIBCXX version now says so. Since 2026-11-23
JukaHub installs that complete runtime by itself a few minutes after it starts,
on a handheld whose RetroArch can start on it (online, between games, unless
**Emulator updates** is Off), and probes RetroArch with it, so installs,
updates and the start-up look find it there instead of fetching it first.

#### A core that is already broken

The check above stops JukaHub's own installs, but RetroArch's **Online Updater**
("Update Installed Cores", "Core Downloader") fetches the same buildbot nightlies
with no check at all, and so does a core copied over by hand. On a stock Smart
Pro that is enough to stop three consoles: the firmware runs Game Boy, Game Boy
Color and Game Boy Advance all on mGBA, and the November 2026 nightly of
`mgba_libretro.so` needs `GLIBC_2.35` from `libm.so.6`, which stops at
`GLIBC_2.32` on this firmware, so every game quits a second after **A** with
`version 'GLIBC_2.35' not found` in RetroArch's log.

Where RetroArch can start on JukaHub's private glibc (above), such a core is
not broken: the start-up look installs that runtime for it (when it may
download, as below) and leaves the newer build in place, and a game of it
starts RetroArch on the runtime. Otherwise — the setting on **Firmware's only**,
a RetroArch that failed the probe, a gap the runtime does not close either —
JukaHub puts a build that loads in place of such a core
(`player/corefix.go`), from the first of:

1. a build of it the card kept beside it (`*.jukahub-<time>.bak`) that passes
   the same load check — the build the card had before JukaHub's first update
   (the firmware's or CrossMix's) first, else the newest, never one a
   probation rolled back for not starting a game;
2. JukaHub's own build for the device: the rolling release
   [`cores-aarch64`](https://github.com/jukaLang/JukaHubV2/releases/tag/cores-aarch64),
   which `.github/workflows/retroarch-cores.yml` compiles every week from each
   core's newest upstream libretro commit in the Ubuntu 20.04 (glibc 2.31)
   arm64 build root (`player/native/build-cores.sh`: mGBA, Gambatte, gpSP,
   Snes9x, Snes9x 2005, FCEUmm, Nestopia, PicoDrive, Genesis Plus GX,
   PCSX-ReARMed, Beetle PCE Fast, Beetle WonderSwan, Beetle NeoPop,
   FinalBurn Neo, FreeJ2ME-Plus, WASM-4 and Dolphin — Dolphin with GCC 13 from
   Ubuntu's toolchain PPA, since its tree needs C++23, and libstdc++ linked in;
   Dolphin's own setup installs it before the buildbot's nightly). Its
   `index-extended.txt` has the buildbot's own format, so
   the download goes through the usual checks: allowlisted hosts, the index's
   CRC32, and the load check against this firmware.

That happens at two moments. After a game that did not start because its core
cannot load, the diagnosis card's first finding is "JukaHub is fixing the … core"
and a toast says when to start the game again; the fix acts on the file the
finding names. A minute after JukaHub starts, it looks over every active
libretro core outside the firmware's own folders — that catches what
RetroArch's updater changed while JukaHub was closed — and fixes the ones that
are surely broken: built for another architecture, or asking the firmware's C
library (libc, libm, libpthread, libdl, librt) for a symbol version it does not
have. Anything less certain (a newer libstdc++, desktop OpenGL) is only logged
there and left for a game that fails to prove it. That look remembers the files
that loaded, by size and time, in `data/performance/core-loadcheck.json`, so a
start reads only the cores that changed (a firmware update, which changes the
system libraries, makes it read them all again). Unless **Emulator updates** is
**Install automatically**, the look only puts back kept builds and downloads
nothing; a game that fails still fetches JukaHub's build
(`JUKAHUB_NO_CORE_AUTOUPDATE` stops that download too). The broken build is
kept as a `.bak` like any replaced build, and no install path will take it
back: every one runs the load check. A core with nothing to replace it is named
in one toast per broken build, then only logged.

To do the same by hand: download the core's zip from the `cores-aarch64`
release and unzip it into `RetroArch/.retroarch/cores/` over the file of the
same name.

#### Cores the handheld does not offer

The Emulators page lists every core the buildbot publishes for this device as
a tile to install, and **Get more cores** picks from the same list. Neither
offers a core that cannot work on a TrimUI handheld (`player/coretrimui.go`):
one for a console no TrimUI chip runs (Wii U, PS3, Vita, Switch, Xbox 360 —
and GameCube and Wii while **GameCube & Wii** is Off), a PS2 core other
than ARMSX2 (Play!, PCSX2), Kronos (desktop OpenGL 4.3), Beetle Saturn and the
accuracy-first bsnes and higan builds (a desktop-class CPU), Doom 3, RemoteJoy
(a PSP on a USB cable), the video processor (a capture card), Dolphin's
launcher core and RetroArch's developer tests; nor a build this device already
refused for a reason no new try changes (not one JukaHub's private glibc would
fix) — the buildbot's next build of that core gets its own check, and its tile
comes back. A core that is installed is always listed, whatever it is.

The 3DS is the one console that has both a route here and no listed core:
Azahar's libretro core is built for this chip in the `cores-aarch64` release
and plays the shelf's games when copied into `RetroArch/.retroarch/cores/` by
hand, but it expects 2 GB of RAM and a Vulkan driver (a Smart Pro has 1 GB)
and only the lightest games reach playable speed, so the page does not offer
it; Pocket Native builds play 3DS games smoothly
([GAME_LIBRARY.md](GAME_LIBRARY.md#nintendo-3ds-on-the-handheld)).

Since 2026-11-23 the page also knows, before any download, which of the
buildbot's builds load here at all. JukaHub's cores workflow reads every
linux/aarch64 nightly the buildbot publishes, each week
(`player/native/survey-cores.py`): the libraries each one links and the symbol
versions it needs of each, the two tables the load check reads. It publishes
them as `buildbot-needs.json` in the `cores-aarch64` release, and the handheld
reads that file with the buildbot's index and checks every core the way the
loader would (`player/corecompat.go`): each library in the firmware's folders,
in RetroArch's, among JukaHub's stand-ins or brought by JukaHub's glibc, each
version defined by the firmware's copy or by that runtime's. A core that loads
neither way — it needs desktop OpenGL (`libGL.so.1`), another library the
handheld does not have, or a version newer than JukaHub's glibc 2.39 runtime
has, or RetroArch cannot start on that runtime here — is not offered, unless
JukaHub builds it for TrimUI itself: then its tile says "JukaHub's build for
TrimUI" and an install takes that build without downloading the buildbot's. A
core that loads only on the runtime says "runs on JukaHub's glibc 2.39". The
build the survey read is refused before a download whenever nothing here could
change its answer (a missing library, a newer version), by a press and by the
daily update alike, so no update puts a build that cannot load in front of a
game. A core the survey does not list, a survey more than 30 days old, or a
build newer than the one it read changes nothing: the load check after the
download decides, as before.

### Core updates and your save states

A save state is a snapshot of the core's memory in that core's own format, so
a new build of a core can refuse a state an older build wrote. On the handheld,
**Settings → Games & emulators → Emulator updates** decides what the daily check
does — for the libretro cores, the PPSSPP build JukaHub manages, hakuX, RetroArch
and PortMaster when JukaHub installed them, Dolphin (GameCube and Wii), ARMSX2
(PlayStation 2), the Godot port and the FreeJ2ME-Plus pair for J2ME games when
JukaHub set them up, and the runtimes JukaHub downloads (the Windows-app
runtime, AndroidRT); the row says which of those this device has. On a PC the
same setting covers the emulators JukaHub installed there (see
[below](#beyond-the-cores-hakux-runtimes-and-a-pcs-emulators)):

| Setting | What happens |
| --- | --- |
| **Install automatically** (default) | Once a day, while the device charges or after two idle minutes — never during a game or while a video plays — JukaHub reads the buildbot index, compares it with the installed cores and installs the builds that differ, keeping each replaced build as a `.bak`; then it brings hakuX and the runtimes forward the same way, each keeping what its own install keeps for a roll back. A game that starts mid-pass stops it between cores (and between the others); the rest follow at the next quiet moment. The pass ends with one toast ("Updated 3 emulator cores (…) · updated hakuX v0.1.5") that the notification centre keeps. |
| **Notify me** | The same daily check, but nothing is downloaded: cores with a different build, and new versions of the rest, are announced once, and the Emulators page or the Core-builds page installs them on a press. |
| **Off** | No daily check. The pages still update on a press. |

**Start** on the Core builds page steps through the same three settings. The
setting began as an on/off switch that was on unless switched off; it then
became these three with **Notify me** as the default, and since 2026-11-10 the
default is **Install automatically** again. Every choice someone made is kept:
an explicit off of the old switch stays **Off**, an explicit on stays **Install
automatically**, and a mode picked in Settings or on the Core builds page is
remembered as picked. A card on which nobody chose — including the "Notify me"
the previous builds stored by themselves — moves to **Install automatically**
once, with a toast that says so and where to change it.

A card that has never had a pass waits for a quiet moment too, but no longer
than one 20-minute poll: after that the first pass runs at the next moment that
is not a game or another install, so a handheld that is always in use on battery
still gets its first update. While a pass is due the scheduler looks every
minute instead of every 20.

On CrossMix, whose image ships its own builds of many cores, "differs" is all a
checksum can say: the first pass replaces a shipped core with the buildbot's
nightly whenever the bytes differ. The shipped build is the `.bak` beside it,
**R1** on the Emulators page puts it back, and a nightly that cannot load on the
firmware is refused before it replaces anything. Cores the buildbot does not
carry, and cores on the firmware's read-only partition (`/usr/trimui/…`), are
left alone. Every pass writes one line to the device log with its counts
(installed, updated, current, refused, failed, held for a press, on the
firmware partition, not published for this device).

Three arcade cores stay with a press: current MAME, MAME 2003-Plus and
FinalBurn Neo, whose nightlies move the romset the core expects, so an unattended
update could stop games that ran the day before. The MAME cores frozen at one
MAME release — MAME 2000, 2003, 2003 Midway, 2010, 2015 and 2016 — expect the
same romset from every nightly, and since 2026-11-26 the pass updates them like
any other core.

#### GPU cores, probation and automatic rollback

Cores that draw with the GPU — Mupen64Plus-Next and ParaLLEl N64, Flycast,
PPSSPP, the "HW" PlayStation core and the other entries in `player/corerisk.go`
— are a special case on the handheld. Its RetroArch draws with OpenGL ES only
(the PowerVR GE8300 has no desktop OpenGL), and the buildbot's generic
`linux/aarch64` builds are made for desktop Linux. A build that links
`libGL.so.1` cannot even be opened there, and one that asks RetroArch for a
desktop OpenGL context gets refused; either way the game is back at JukaHub a
second after **A**, while the build the firmware or CrossMix shipped worked.
(That is what broke N64 in November 2026.) So:

- **A build that links desktop OpenGL is refused** before it replaces anything,
  like a build that needs a newer glibc, on a press too.
- **A GPU core that cannot run here is not offered.** Since 2026-11-26 the
  Emulators page's downloadable tiles and **Get more cores** leave out a GPU
  core unless something shows its build draws with OpenGL ES: a variant named
  for it (`…_gles2`, `…_gles3`), JukaHub's own build for TrimUI, or the cores
  workflow's survey finding an OpenGL ES library in the buildbot's build and no
  desktop one. A console's "no emulator found" tile does not install such a
  core either; the press says why. (On 2026-11-25 a Smart Pro installed Yaba
  Sanshiro from that list and the build was refused: it needs `libGL.so.1`.)
  Dolphin and ARMSX2 keep their own setups, which pick a build that loads here.
- **The automatic pass leaves a GPU core on the firmware's build.** It names it
  once in its toast, as the build made for this GPU; a press on the core's own
  tile still installs the buildbot build. A GPU core JukaHub already moved to
  the buildbot's builds keeps following them.
- **Every new build is on probation until a game has run with it.** If the first
  game that uses it fails at once — RetroArch could not open the core, the
  content or the GPU context failed, it crashed, or it exited with an error
  within seconds, and nothing else (a missing game file or BIOS) explains it —
  the build before it is put back, the new build is remembered as refused so no
  automatic pass downloads it again, and a toast says so: "The new N64 core
  (Mupen64Plus-Next) didn't start here — went back to the one that worked". A
  game that runs past the first seconds ends the probation. The watch lives in
  `data/performance/core-probation.json`, so a reboot changes nothing.
- **A one-time repair.** On the first start of this build, a GPU core that an
  earlier automatic pass replaced — or whose active file cannot be opened here —
  gets the firmware's kept build back, once per replaced build, with a toast;
  **R1** on the Emulators page undoes it.
- **The build the card came with is never pruned.** The five newest `.bak`
  files are kept as before, plus the firmware's or CrossMix's own build.

The launch log names the core build each RetroArch game runs (file, checksum,
the GPU library it links, and whether it is the firmware's build, a JukaHub
update or on probation), and the "didn't start" card says when a core build
needs desktop OpenGL.

A pass stops while the card still has room. Every update stores the archive,
writes the new build twice (the pool copy and the active file), and keeps the
one it replaced, so a
first pass over a whole shipped core set can need gigabytes; before each core
the pass checks that 256 MB plus four copies of that core would stay free, and
otherwise ends with a toast that the card is almost full. The cores it did not
reach keep their builds, and the next day's pass tries again.

If a pass runs out of time (20 minutes) after updating some cores, the rest
follow at the next quiet moment; one that ran out of time before it settled any
core waits for the next day, so a connection too slow for a single build does
not restart the same downloads every minute.

Every install, automatic or not, downloads over HTTPS only (redirects
included), checks the CRC32 the index publishes for the core binary, records
the SHA-256 of what it installed in the build's `source.json`, and keeps the
build it replaced as a `.bak` that **R1** on the Emulators page restores. The
libretro buildbot publishes per-core archives for `linux/aarch64` only in its
nightly tree, and only CRC32 checksums: there is no stable per-core channel for
this device and no SHA-256 or signature to verify against.

JukaHub remembers which build of each core was active when
(`data/core-history.json`, written whenever it replaces a core). A game's page
compares the time of each save state with that history and, when some states
were written by a build other than the installed one, says so in one line next
to **SAVE STATES**, naming the build when it knows it. Rolling the core back
with **R1** makes those states loadable again. Only replacements JukaHub made
are recorded; a core changed outside JukaHub is noticed through its file time
only. Times from a clock that was wrong — anything before 2020, which is what
the handheld can read before it reaches the network — are never used: such a
replacement is not recorded, such a state is not judged, and while the
installed binary carries such a time the line stays off.

Standalone emulators are no longer looked up on the handheld. Earlier builds
checked PPSSPP, mGBA and Flycast's GitHub releases and "staged" an aarch64
archive in `data/emulator-updates/`, but none of them publishes a build for this
firmware, so nothing ever arrived while the result read like an update. Where a
launcher runs the libretro core (`mgba`, `flycast`, `ppsspp`), that core is
updated like every other; the standalone PPSSPP that JukaHub installs and
manages itself for the PSP launchers follows the same **Emulator updates**
setting. An old `data/emulator-updates/` folder can be deleted.

#### Beyond the cores: hakuX, runtimes and a PC's emulators

Everything else JukaHub installs and can bring forward by itself runs in the
same pass, after the cores, under the same setting: hakuX on the Smart Pro
(when JukaHub installed it; a copy put there by hand is never replaced), the
Windows-app runtime and AndroidRT when they were downloaded, and on a PC every
emulator JukaHub installed. On a Smart Pro whose card never had an Xbox
launcher, **Install automatically** also installs hakuX once, by itself — the
same verified install as **X** on the Xbox tile, after a check that the card
keeps 256 MB free besides the download and its unpacked files — and the pass's
toast says where Xbox games go. The card then remembers it had one
(`Apps/JukaHub/data/hakux/auto-install.json`): a hakuX you delete is not put
back, and an `Emus/XBOX` you made yourself is never replaced. *Notify me* does
not announce it, *Off* never installs it, and on the Brick Pro (untested) it
stays a press.

Since 2026-11-26 the same pass also keeps the emulators JukaHub sets up on the
handheld itself current, each with the install its own tile runs
(`player/emuautoupdate_handheld.go`):

- **Dolphin** (GameCube and Wii): JukaHub's own build for TrimUI whenever the
  cores workflow publishes a new one; where the core in use is the libretro
  buildbot's nightly, the next nightly a week after it at the earliest — it is
  one of the buildbot's largest downloads, with a new build nearly every day. A
  build that cannot load here never replaces the one there, and JukaHub's own
  build is only replaced by a newer one of its own.
- **ARMSX2** (PlayStation 2): the release a setup would pick (the newest stable
  one with a Linux arm64 libretro core, else the newest nightly), with whatever
  else that release needs beside the core (its resources folder, for a build
  that does not carry it); a stable release as soon as it is out, a nightly a
  week after the release in use at the earliest.
- **The Godot port**: when the standalone port's repository has a commit newer
  than the install (`godot-port.json` records the commit from now on).
- **FreeJ2ME-Plus**: a newer core-and-jar pair in JukaHub's `cores-aarch64`
  release, into RetroArch's own system folder.

Only what JukaHub set up and nobody changed since is replaced: a core copied in
by hand, a port put on the card some other way, a pair from elsewhere keep their
own way of updating. **L1** (Update) on the Emulators page runs the same four
after the cores, hakuX and PPSSPP, without the week's wait.

Each is checked once a day and keeps its own record
(`emu-autoupdate.json` beside the patch state), so:

- one that is running — an Xbox game, an Android game, an emulator open on the
  PC — is skipped and updated at the next quiet moment;
- one whose install fails is tried again after an hour, then two, four… up to a
  day; only its first failure is named in the toast;
- a build the pass installed that is offered again means it was rolled back
  (R1 on the Xbox tile, Roll back on a Windows tile): the pass leaves it alone
  and installs the next build when one comes out;
- nothing that only checks puts a card on screen: the install card appears when
  something is downloaded.

Nearly all of these ask GitHub, which answers 60 requests an hour per address
to an app that does not sign in. One pass asks about each project once (the
install reuses the check's answer), the Emulators page's own check is reused
while it is fresh, and a release asked about before is asked conditionally, so
an unchanged one comes back without its body (that saves the connection; GitHub
still counts the request, since JukaHub does not sign in). When
GitHub refuses (HTTP 403 or 429, or no requests left) every GitHub lookup —
the pass's and the page's — waits an hour; what it kept from running is done
when the hour is over, not the next day.

On a PC (Windows) the pass covers the emulators JukaHub installed and manages
(each folder's `.jukahub-emu.json`), including ones added later such as the Xbox
360 emulator, and the cores of the RetroArch JukaHub installed, from the
buildbot's Windows tree. An emulator installed by hand, and the cores of a
RetroArch someone else installed (Steam's included), are never touched. An
update lays the new release over the folder and keeps every file it replaces,
which **Roll back** on the tile restores. The pass runs once JukaHub has been
left alone for three minutes, never while a game or emulator it started is on
screen, another install runs or a video plays, and not while a laptop runs on
its battery — unless it is three days overdue. An emulator that is running,
whoever started it, waits; so do RetroArch's cores while that RetroArch runs.
RetroArch itself is moved only from stable release to stable release: when the
buildbot's stable folder cannot be read the installer would take today's
nightly, which the pass leaves for a press on the tile. The first time a PC
whose user never chose a mode has something JukaHub installed, a toast says
that its emulators now update by themselves and where to change it. The Core
builds page shows the mode (and **Start** steps it) when RetroArch is
JukaHub's.

## Controls

| Input | Games tab | Core-builds tab |
| --- | --- | --- |
| Up/Down | Move the selected game | Move the selected build |
| Left/Right or Tab | Switch tab | Switch tab |
| A | Apply the boost plan | Activate a pool build |
| X | Revert the selected plan | — |
| Y / R | Rescan ROMs, catalog and cores | Rescan |
| U / L1 | — | Check the buildbot for newer core builds |
| B / Esc / Backspace | Back to Emulators | Back to Emulators |

Mouse and touch select rows and tabs in the same way.

## GameCube, Wii, Nintendo 3DS, PlayStation 2 and Xbox

These five consoles used to show as "unreported" and nothing else. They now get
a hardware tier before any game report, shown in the panel (with a sentence on
what the chip does with the console), as a chip on the game's own page, and in
the Emulators page tiles:

| Console | Chip | Tier | What it means in practice |
| --- | --- | --- | --- |
| GameCube | A133P (Smart Pro, Brick, Brick Pro, Hammer) | Heavy | Most games at half speed or less. |
| GameCube | A523 (Smart Pro S) | Game-dependent | The lighter games at or near full speed; heavy 3D well below it. |
| Wii | A133P | Runs poorly | Games do not reach playable speed. |
| Wii | A523 | Heavy | Few games reach playable speed. |
| PlayStation 2 | both | Game-dependent | ARMSX2: light games (2D, menus, simple 3D) at or near full speed; most 3D games well below it, the Smart Pro S a little better. |
| Nintendo 3DS | both | Game-dependent | Pocket Native: the tested games (Pokémon, Mario Kart 7, Animal Crossing) at or near full speed; heavy 3D below it, and a game nobody has tried may not boot. Azahar's core, installed by hand, is the slower answer. |
| Xbox | Smart Pro | Experimental | hakuX: many games do not boot, and those that do often run slowly. On a PC, xemu runs far more. |

**Settings → Emulation → GameCube & Wii: On** only says the emulator is
enabled; the tier is about speed. A game's own report (from a pack) wins when it says `playable`, and the panel
still offers the speed plan for `performance-issues` reports. An unreported
GameCube, Wii or PS2 game gets the same kind of boost plan as a
game-dependent system (`dolphinBoostOptions` or `ps2BoostOptions`, core
options only: the plan does not print a frameskip, render-size or audio trade
these cores would never receive); an Xbox game says plainly that hakuX has no
RetroArch plan and its speed is **Settings → Emulation → Xbox speed**; a 3DS
game's speed is **Settings → Emulation**'s speed levels (Azahar's trades,
written at launch) and Pocket Native's own settings, so its plan carries no
core options either. The game page's details column shows one chip from the same data
(**Runs poorly**, **Runs: light games only**, **Experimental**, or the
report's verdict).

Loading is helped by **Faster game loading** (`fastGameLoad`, default on,
Settings → Games & emulators): for GameCube and Wii, Dolphin's fast disc
speed, the GameCube boot animation skipped and a Wii disc boots the game and
not the Wii menu — written at every launch, including Dolphin's own speed
level; for PlayStation 2, ARMSX2's fast boot (the BIOS intro skipped). Those
options are written at every launch, so a value saved at "off" in the core's
options does not turn them back off; skipping the GameCube BIOS and the PS2
intro were already the cores' defaults, the Wii direct boot and the Fast
level's disc speed are new. A value the player chose in RetroArch's own
options stays. The warm-up also reads the first 48 MB of a disc image larger
than 64 MB into the page cache instead of skipping it whole, and 128 MB when
at least 600 MB is free, and a game in its accurate-timing retry after a crash
still gets its BIOS intro back. How the emulators are set up is in
[GAME_LIBRARY.md](GAME_LIBRARY.md#gamecube-and-wii-on-the-handheld) and
[GAME_LIBRARY.md](GAME_LIBRARY.md#playstation-2-on-the-handheld).

More openness on how these five consoles run is in
[CONSOLE_SUPPORT.md](CONSOLE_SUPPORT.md) and its public record
`console-support.json`: what each chip's tier means, what evidence is on
record and what is still untested. The game page's **More → How well it runs**
row opens the same record.

## Limits

* The catalog is community data. A report is a starting point, not a promise;
  revisions of a ROM can behave differently.
* The panel reads ROM names and the core folders. It does not launch games, so
  the boost override applies the next time the game is opened in RetroArch.
* Reports never execute code and are size-limited. Only import files you trust;
  a malformed report is skipped and reported instead of hiding the rest of a
  pack.
* The Smart Pro Tier is a hardware expectation based on the A133P and 1 GB of
  RAM. N64, Dreamcast, PSP and DS remain game-dependent regardless of the badge.
* The heavy-console tiers are expectations, not promises: GameCube, Wii,
  Nintendo 3DS and PlayStation 2 reports are thin, and the Smart Pro S answers
  differently from the A133P models (see the table above). How the Dolphin
  core is set up, kept current and given its first settings is in
  [GAME_LIBRARY.md](GAME_LIBRARY.md#gamecube-and-wii-on-the-handheld).
* PlayStation 2 games run in the ARMSX2 core: light games at or near full speed
  on the A133P models, most 3D games well below it. How ARMSX2 and the BIOS are
  set up, where the games go (`Roms/PS2`) and which renderer each start gets is
  in [GAME_LIBRARY.md](GAME_LIBRARY.md#playstation-2-on-the-handheld).
* Xbox games run in hakuX, not RetroArch. The compatibility panel cannot
  install or boost it, and the Experimental tier means many games do not boot
  on the Smart Pro at all. xemu on a PC is the way to play those games well.
