# Android engine

JukaHub does not ship a complete Android. The **AndroidPak** path runs a
limited class of native (NDK) apps and games through **AndroidRT**, a small runtime
JukaHub builds and ships: every TrimUI package carries it beside the app, and
the APK Store installs the same build from JukaHub's releases on a device that
lacks it. Penguin Dash v0.5.0 has been played on a Smart Pro with AndroidRT;
other games need individual testing. The **APK Store**
(Packages → More stores, or Start → Games → APK Store) is the front door to
it: it finds the APKs on the card, says what each one is and whether it can
run, and adds the ones worth trying to Games in one press — the Games
Library's Android row and Game Profiles. Java apps (almost every Android app)
cannot run on AndroidRT and the store says so; where a real Android container
(Waydroid) exists, on Linux machines with a binder kernel, the store can
install APKs into it. The **F-Droid** tab browses F-Droid's signed repository
inside JukaHub and downloads APKs for inspection; a native ARM64 APK is added
to Games only after the same compatibility check.

On Windows, the APK Store is available from Packages, Start → Games and search.
It scans the PC's Downloads folder and can inspect or download APKs; AndroidRT
runs them on the handheld.

**On a Smart Pro, in short:** copy an NDK game's APK to `/mnt/SDCARD/APKs`
(or send it from a phone), open the APK Store, press **A** on the game →
**Add to Games**, then play it from the Games Library's **Android** row (or the
store's Play). If AndroidRT is missing, the store offers to install it with one
press first.

For the device-tested Store download, open **Store → Penguin Dash → Install**. The APK is
checked against its pinned SHA-256, its package and native arm64 launcher are
checked, and its profile is added to Games. The **Run** button starts it through
AndroidRT. A fresh Store download, install and Run were tested on a Smart Pro:
the game's SHA-256 matched and its main loop presented frames at 1280×720.
With the physical Smart Pro controls, A entered the menu, the left stick
steered a race, X jumped, and B exited back to JukaHub normally. Sound and
other controllers still need testing.

The Store also offers the author's **Glory of Rome** APK as an experimental
native candidate. Its package, arm64 library, NativeActivity entry and GLES2 /
OpenSL ES imports were inspected, but it has not been launched on a Smart Pro.
The Store checks its pinned hash and repeats the native compatibility check
before adding it. The **Cedinia** entry points to the author's NativeActivity
file app; it is listed for local APK inspection and has no automatic download
because its touch and storage behavior on the handheld are untested.

## APK Store

The screen has four tabs ([player/apkstore.go](../player/apkstore.go)):

* **Your APKs.** A bounded scan (two folders deep, at most 300 files, a few
  seconds) of `/mnt/SDCARD/APKs`, `Android`, common `Roms/Android` and
  `Roms/APK` case variants, `Apps/Android`, `Apps/APK`, `Data/APKs`,
  `Downloads`, the Phone Companion's `PhoneDrop` folder (a phone sends an APK
  there in one tap), the store's own download folder and JukaHub's downloads;
  on a computer, the user's Downloads. `JUKAHUB_APK_DIRS` (a PATH-style list)
  adds folders. Each APK is read once and cached by path, size and time:
  * the zip directory (ABIs, native libraries, DEX files, icons);
  * the binary `AndroidManifest.xml`, decoded in Go
    ([apkstore_axml.go](../player/apkstore_axml.go)): package, version, SDK
    levels, the label, the launcher activity (MAIN/LAUNCHER, activity-aliases
    followed), NativeActivity's `android.app.lib_name`, `hasCode`, the GLES
    version, whether the file is one piece of a split app — and, when the
    label or icon is a resource reference, just enough of `resources.arsc` to
    resolve it (default locale first; the densest PNG or JPEG icon;
    adaptive-icon XML and WebP are skipped). Both decoders are bounded in
    memory as well as in offsets: each pool string is decoded at most once
    and shared, a pool decodes at most 8 MiB of text, an element's attributes
    past 128 and a resource's configurations past 256 are not read, and a
    value is decoded only when it is used — running out of memory is not a
    panic that a recover() could catch;
  * AndroidPak's own triage (`inspectAndroidPak`, the titles it knows);
  * the engine the libraries and activities give away (Unity, Unreal, Godot,
    GameMaker, LÖVE, SDL, Cocos2d-x, Flutter, React Native, Xamarin,
    NativeActivity, GameActivity);
  * when the start is Java and nothing else says, whether a library of the
    chosen ABI exports an entry point AndroidRT can start
    (`ANativeActivity_onCreate`, GameActivity's `GameActivity_onCreate` or the
    JNI name of its `initializeNativeCode` — what `runner.c` looks for): an
    uncompressed library is read through its ELF section headers (only its
    dynamic string table), a compressed one as a stream, at most 64 MiB per
    APK. None means a Java app with helper libraries. Only when one is found
    are the DEX files searched (bounded) for a NativeActivity or GameActivity
    subclass. For a direct NativeActivity or GameActivity launcher without a
    named library, the same search selects the library that exports the
    corresponding entry instead of guessing from library size.

  The verdict is one of: **Native APK — try it (experimental)**, **Minecraft
  class pack (experimental)**, **Native entry, Java start — may not run**,
  **Needs Android's Java runtime — can't run on AndroidRT** (with the reason and
  the route that works instead, such as a PortMaster build or PortMaster's
  GMLoader for GameMaker games — Java apps that carry helper libraries
  included), **One piece of a split APK** (a `base.apk` or `split_config…` piece
  of an App Bundle install: it needs a single, universal APK), **Wrong CPU**
  (x86-only builds, and 32-bit-only `armeabi-v7a` builds: AndroidRT's loader
  takes 64-bit `arm64-v8a` libraries only) or **Not a readable APK**. A Java
  app is never offered as something to try. A native launcher takes precedence
  over a bundled SDL or other engine library, so such an APK can be tried even
  when its libraries also identify an engine that normally starts in Java.

  A on an APK offers **Add to Games**: the store writes one profile per APK to
  `<data>/game-profiles/local/apkstore-<id>.json` (runtime `androidpak`; the
  manifest's NativeActivity library — `android.app.lib_name` X is `libX.so`,
  as Android maps it — or the discovered native entry as `mainLib`) and saves the
  launcher icon as the game's cover. The game then appears on the **Games
  Library's Android row** ([GAME_LIBRARY.md](GAME_LIBRARY.md#android-games))
  and in **Start → Games → Game Profiles**. Two APKs of one package (two
  versions of a game) get two profiles: the second id carries a short hash of
  its path. **Play** launches through the same path (triage, memory pre-flight,
  tmpfs staging, launch log, first-run report) in the background — the row
  says "Starting…" while a big game is staged, and a second Play meanwhile
  (here, in the Games Library or in Game Profiles) says it is already starting
  — and **Remove from Games** deletes only the store's own profile file and the
  cover it saved; the APK stays. When AndroidRT is missing, Play offers
  **Install and play** and Add offers **Install and add**: one press installs
  the runtime (below), then the game starts or is added; nothing downloads
  without that press, and while it is being installed the sheets say so
  instead of offering a second install. X shows
  everything the store read, the profile's state and how the last run ended
  (from its launch log). The APK must sit inside the folders game profiles
  launch from (the card on a handheld). A hand-written profile for an APK the
  verdict says cannot run shows as "In Games · won't run", with Play offered
  but not suggested.
* **Store.** A short catalogue ([apkstore_catalog.json](../player/apkstore_catalog.json),
  also served as `apk-catalog.json` from the builder site) of titles and kinds
  of APK: status (experimental / won't run / works), how to get the APK
  legally (your own APK — JukaHub never hands out paid apps) and what works
  instead. An entry may carry a direct download for free software, but only
  with a SHA-256 and a size, from the HTTPS hosts JukaHub's patch downloader
  trusts (GitHub, F-Droid and the libretro buildbot); the file is checked before it is
  kept, it is saved as `<id>.apk` (or `<id>-<hash>.apk` when a different file
  already has that name — a download never replaces a file it did not write),
  and an entry without a hash offers no download. A catalogue title with a
  package matching an APK already on the card shows that APK's actual verdict
  and can add it to Games directly when the scan finds a native candidate.
  Native candidates with no catalogue entry also appear as local Store rows,
  including 32-bit-only and split APKs that cannot be added. An eligible APK
  has an Add action in both tabs; blocked APKs keep their actual scan verdict
  and an Open action. This lists candidates, not a promise that each app works
  on the handheld. Named game rows include Reset Generation Revived,
  OpenGothic, ReChan, Horizon, SuperTuxKart and Downhill Revived even though
  none has a verified Store download. Their entries explain the current
  AndroidRT blocker or what still needs a device trial.
  The built-in list carries author-published Penguin Dash v0.5.0 and Glory of
  Rome APKs. Penguin Dash has rendered on a Smart Pro; Glory of Rome is only a
  structurally checked candidate. Built-in title rows and both APK identities
  are pinned in the app: a fetched catalogue cannot hide them, change a known
  blocker, or replace an executable download. A newer list is fetched at most
  once a day (256 KiB cap, schema-checked) and used only when
  it is newer, dated no more than three days past today (or past the built-in
  list's date, on a handheld whose clock has not been set), and at least half
  of its entries are readable.
* **F-Droid.** Reads the official repository's signed entry file with a pinned
  F-Droid key, then checks the index's SHA-256 before making a compact local
  app list. The first read fetches the full index (about 73 MB in November
  2026); later visits use the saved list and check for updates once a day.
  Search by name, package or summary, narrow to Games, and page through all
  listed apps. **Download & check** verifies the selected APK against the
  signed index's SHA-256 and saves it in the APKs folder. The store then
  checks the actual package and native entry: an eligible ARM64 native APK is
  added to Games; a Java app remains in **Your APKs** with its cannot-run
  verdict. The downloaded app is not claimed to run until tested on the
  handheld. The F-Droid Android client itself still needs Android.
* **Runtime.** Whether AndroidRT is ready and which copy is in use (bundled
  with JukaHub, installed from its releases, or your own), with **Install**
  when there is none and **Update to …** when a newer release than the
  installed copy is out (asked at most every half hour, only for the copy the
  store installed); whether this machine can run it (aarch64 Linux only — on a
  PC the store reads APKs but apps and games run on the handheld), the RAM, whether
  Waydroid is usable here, and what AndroidRT can and cannot run. An install
  shows its progress on the row and on the install bar (Stop on the AndroidRT
  sheet ends it), and a failure says why in one line (offline, GitHub
  refusing, the card full, the download not verifying, the runtime not
  starting on this device).

**Waydroid.** Where the `waydroid` command exists, the kernel exposes a
binder device and Waydroid's session is running, A on an APK also offers
**Install into Android**: `waydroid app install <apk>` with the path validated
first (absolute, a regular `.apk`, no name that reads as an option). Waydroid's
exit status proves nothing — with the session stopped it logs the failure and
exits 0, and the container finishes an install on its own — so the session is
checked again just before, failure words in the output count as a failure,
and the store calls the APK installed only when `waydroid app list` shows its
package; otherwise the toast says it was handed over. The app then opens from
Waydroid's own window. A stock TrimUI kernel has no binder device, so this is
for Linux machines and community firmware
([apkstore_waydroid.go](../player/apkstore_waydroid.go)).

## Why an APK cannot simply be run

An `.apk` is a zip holding DEX bytecode, optional native libraries, and
resources. Running it needs:

* **ART** to execute the DEX — there is no interpreter for it in this app;
* **bionic** for the native `.so` files — they are linked against Android's
  libc, not glibc, so a Linux loader cannot start them;
* **the Android framework** — every app's lifecycle, resources, intents and
  permissions live in `system_server`;
* **SurfaceFlinger** to put pixels on the panel.

Reimplementing that stack inside AndroidRT would be a multi-year project.
A tuned Android image can run on this hardware, as GammaOS Core demonstrates;
running Android alongside stock Linux and JukaHub is harder because both
systems would share the handheld's limited memory, and the stock kernel and
display path need additional integration.

### An actual Android store APK

The official F-Droid APK was checked on 2026-11-12. It contains three DEX
files and one ARM64 native library, a graphics helper. It has no NativeActivity
or GameActivity launcher for AndroidRT to start. F-Droid also needs Android's
package manager to install apps, so copying its APK to the card cannot turn it
into a working store on stock TrimUI. The APK Store lists F-Droid with this
verdict; it does not offer an AndroidRT install for it. A full Android firmware
is required to run that APK on the handheld.

For the original **TrimUI Smart Pro (A133P)**, that firmware already exists:
[GammaOS Core Beta 3](https://github.com/TheGammaSqueeze/GammaOSCore/releases/tag/beta3_a133p)
is an Android 13 build that boots from a separate microSD card. It is a
different operating system from the stock TrimUI Linux environment where
JukaHub runs. With GammaOS booted, install F-Droid using Android's normal APK
installer and try apps there; this has not been tested as a JukaHub flow. The
release notes document hardware limitations, including Bluetooth and sleep
issues. Use the release's device-specific image and instructions; the Smart Pro
S has different hardware and must not use the A133P image. For the **TrimUI
Brick**, the same author publishes GammaOS Nano
([GammaOSNext v1.4.1-TRIMUIBRICK](https://github.com/TheGammaSqueeze/GammaOSNext/releases/tag/v1.4.1-TRIMUIBRICK)),
an Android 14 build that also boots from its own microSD card and leaves the
stock firmware alone; JukaHub does not run inside it either.

### Streaming and video apps

Testers asked to install an Android movie-streaming app (Colosseum) through
JukaHub. Colosseum's APK is a Qt 6 app: Qt for Android starts in Java
(QtActivity), and its window, input, sound and video (libmpv) go through
Android's framework, so AndroidRT cannot start it; its Linux build is for
x86-64 PCs only. Stremio, VLC for Android and other video apps are Java apps
too. The APK Store recognises Qt apps and video players (mpv, VLC, ijkplayer,
Media3's FFmpeg decoder, Kodi libraries) and ends their verdict with the route
that works on the handheld: **Media → Movies & TV** ([MOVIES_TV.md](MOVIES_TV.md))
— your Jellyfin server, the media servers on your home network and free
public-domain films.

## AndroidPak: NDK-only games without Android (Tier 1)

A large class of Android games are **NDK games**: the DEX layer is thin glue
that calls into a native `lib/<abi>/*.so` main entry. Those games can run as
ordinary native processes if their bionic-linked libraries are loaded by the
[bionic translation loader](https://gitlab.com/android_translation_layer/bionic_translation)
plus shims for `liblog`/`libandroid`/OpenSL ES — a few megabytes of runtime
instead of the system image's several hundred. The `androidpak` [game
profile runtime](GAME_PROFILES.md) is the hub's side of exactly this path:

* **Triage.** An APK is inspected read-only before launch: which ABIs it ships
  (`arm64-v8a` wins, matching the A133P), which `.so` is the native entry
  (the manifest's `android.app.lib_name`, an exported activity entry found by
  the APK Store, or the largest library as a fallback), and a hard refusal
  with a reason for packages that are pure Java/Dalvik or ship only x86 ABIs.
* **Staging.** The native subset (`lib/<chosen abi>`, `assets/`, `res/`,
  manifest, `resources.arsc`) is extracted into a bounded tmpfs staging dir
  (`$TMPDIR/jukahub-android/pak-<id>`, 512 MiB cap), so a small game's
  session never re-reads the APK from the SD card and never soaks the whole
  package into RAM — `classes.dex` and signatures are never extracted. A game
  whose `assets/` and `res/` unpack to more than 64 MiB stages only its
  libraries, the manifest and `resources.arsc`: AndroidRT reads its assets
  straight from the APK on the card (stored entries in place, deflated ones
  decoded by the runtime's own inflater, below), because hundreds of MB of
  assets in tmpfs are RAM the handheld
  does not have. A tmpfs that fills up anyway is named in the error, with
  `JUKAHUB_ANDROID_STAGE` (a folder on the card) as the way round it.
* **Launch.** AndroidRT (see [Where AndroidRT comes from](#where-androidrt-comes-from))
  is started as `loader <apk>` or via its own `launch.sh`, with `ANDROIDPAK_APK`, `ANDROIDPAK_STAGED`,
  `ANDROIDPAK_MAINLIB`, `ANDROIDPAK_ABIS` and `ANDROIDPAK_RT` in the child
  environment. The direct-loader form additionally gets `ANDROIDPAK_SHIMS`
  (the runtime's `shims/` directory, which the runner preloads with
  `RTLD_GLOBAL`) and a staged-first `LD_LIBRARY_PATH`, the same paths
  `launch.sh` arranges for itself. The first run's failure is captured:
  when the profile exits non-zero, the launch log is scanned for the
  runner's undefined-symbol line and the symbol is named in a toast and the
  JukaHub log — that symbol is the next shim to write
  ([player/androidrt/README.md](../player/androidrt/README.md)). The staging
  dir is deleted after the game exits.
* **Room for the launch.** Before anything is staged the free memory
  (`/proc/meminfo`) is checked against the staged bytes plus a runtime
  budget; a launch that would not leave the hub itself alive is refused with
  the numbers, and `JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB` (MiB, `0` disables)
  opts out. The pre-flight lives in [player/androidpak.go](../player/androidpak.go).
* **Input.** The runtime hands games a real `AInputQueue` fed from the
  device's `/dev/input/event*` by the evdev reader; `ANDROIDPAK_INPUT=off`
  launches without it (the game keeps running, just blind), and a node set
  the process cannot read prints the missing-`input`-group note instead of
  failing the launch. The Smart Pro's printed A/B buttons are corrected for
  its `TRIMUI Player1` input node, while external Xbox-style pads keep their
  standard layout. In **Your APKs → game → Controls**, Automatic picks the
  Penguin Dash preset or standard Android gamepad input; Keyboard converts
  the D-pad and left stick to arrow keys, A to Enter, B to Back and X to Space
  for native games with keyboard-only controls. A profile may also set
  `ANDROIDPAK_GAMEPAD_MAP` to `native`, `keyboard` or `penguin-dash`.
  See [player/androidrt/README.md](../player/androidrt/README.md).

The AndroidRT source, cross-build script, and **headless smoke check** live in
[`player/androidrt/`](../player/androidrt/README.md). AndroidRT loads the game
with its own bionic ELF loader (NDK imports are versioned `@LIBC` symbols that
glibc's `dlopen` refuses), gives it a Java side through its own JNI
environment (below), drives NativeActivity and androidx GameActivity entry
points, and presents through the firmware's SDL2 and EGL. The host smoke
suite (207 assertions, 208 when a real APK is at hand, about 15 s with the host
compiler) exercises the loader (and its harmless `loader --version`), the
bionic compatibility layer, the service classes `getSystemService` answers
(`tests/smoke/jniservices_test.c`), one real title's measured Java surface —
Penguin Dash's APK is scanned for the framework names its library asks for and
those calls are driven through the JNI tables (`tests/smoke/jniapp_test.c`) —
the JNI environment with the Minecraft class pack, the GameActivity bridge with a fake
GameActivity glue, the present layer against a mock GPU stack (including the
stock-TrimUI defaults) and its SDL-hosted backend against a fake firmware
SDL2, the looper/input queue and the OpenSL ES path — without a device.
JukaHub's AndroidPak profile support triages and stages an APK and hands it to
AndroidRT, which JukaHub's CI builds for the handheld
(`player/androidrt/build-tsp.sh`) and ships. Penguin Dash has been played on a
Smart Pro; other titles need individual tests. Camera, identity, privacy and
framework features stay out of scope by design.

### Where AndroidRT comes from

* **Bundled.** Every TrimUI JukaHub package carries the runtime beside the app,
  in `Apps/JukaHub/androidrt/` (`loader`, `launch.sh`, `surface-probe`,
  `props.txt.example`, `BUILDINFO.txt`, `SHA256SUMS`). It is replaced with
  JukaHub itself, so nothing else updates it.
* **Installed from JukaHub's releases.** Each release also carries
  `JukaHub-AndroidRT-linux-arm64.zip`. The Runtime tab's **Install** (or the
  one-press offer when Play or Add finds no runtime) puts it in
  `<data>/androidrt` (`Apps/JukaHub/data/androidrt` on the handheld): the
  newest release carrying it, stable before beta; the archive must match the
  release's signed manifest (or GitHub's checksum) and every file its own
  `SHA256SUMS`; and its loader has to start on this device —
  `loader --version`, which touches no game, file or GPU — before the new copy
  replaces anything ([player/relpack.go](../player/relpack.go),
  [player/androidrt_install.go](../player/androidrt_install.go)). The daily
  **Emulator updates** pass keeps this copy current under the same setting as
  the emulators (Settings → Games & emulators → Emulator updates: Off / Notify
  me / Install automatically), never while an Android game runs.
* **Your own.** A runtime you built (`CROSS=aarch64-linux-gnu-
  player/androidrt/build-tsp.sh`) and copied to `/mnt/SDCARD/Apps/AndroidRT`
  (also `Apps/androidrt`, `Apps/bionic-translation`, `PortMaster/AndroidRT`,
  `PortMaster/runtimes/androidrt`, `Emus/PortMaster/AndroidRT`) is used before
  both; `JUKAHUB_ANDROIDRT` points at any folder and is used as given.

A launch takes `JUKAHUB_ANDROIDRT`, then your own copy, then the bundled one,
then the installed one. A folder counts only when it can start games: it holds
a `loader` this device can run — the right CPU, and no glibc newer than the
firmware's (the same ELF check JukaHub applies to emulator cores) — or a
`launch.sh`, so an empty or half-copied `Apps/AndroidRT` does not hide the
bundled runtime; the folders passed over are named in the Runtime tab and in
the "not installed" message. A loader that lost its execute bit (unpacked onto
an ext4 card by a tool that drops permissions) gets it back; FAT and exFAT
cards give every file that bit, which is how JukaHub itself runs from the
card.

### The Java side: AndroidRT's JNI environment

There is no Java VM on the device, but most NDK games still call Java through
JNI (`activity->env`, `JNI_OnLoad`). AndroidRT answers those calls itself
(`src/jni.h`, `src/jnienv.c`, `src/jnibase.c`):

* **The JNI 1.6 function tables** (`JavaVM`, `JNIEnv`) over a small object
  model: classes registered by name whose methods and fields are written in
  C, strings, primitive and object arrays, local/global/weak references,
  pending exceptions, `RegisterNatives` (the runtime calls the game's natives
  back), `AttachCurrentThread` for game threads.
* **`android.os.Build`** answers with the handheld (manufacturer TrimUI, the
  model JukaHub detected, `SDK_INT` 28).
* **The services an app asks for.** `getSystemService` answers `window`,
  `activity` and `audio`, and now also `connectivity` (a `NetworkInfo` whose
  `isConnected` is the interface JukaHub runs on), `power` (a `PowerManager`
  whose `newWakeLock` hands back a lock that acquires and releases — the screen
  stays on for the whole run anyway), `vibrator` (`hasVibrator` is false:
  there is no motor), `batteryservice` (`getIntProperty` reads the firmware's
  `/sys/class/power_supply` files, `Integer.MIN_VALUE` for a property it has
  none of, as Android answers) and `display` (the one panel).
  `android.os.Environment` gives the folders an app saves into — external
  storage is the runtime's own external folder — and `Context`'s `*_SERVICE`
  constants hold the names `getSystemService` answers, so an app that reads
  `Context.CONNECTIVITY_SERVICE` gets the same string. A service the device
  really has not (`sensor`, `location`, `bluetooth`, …) is still `null`, and
  says so once in the log.
* **The sound classes a title loads samples and music with.**
  `android.media.SoundPool` is real: it decodes the WAV effects a title ships
  (8- or 16-bit PCM, mono or stereo, any rate — resampled to 48 kHz stereo,
  `src/wavmix.c`) and mixes every playing voice into ALSA, the same
  `libasound` the OpenSL ES shim writes to, so a title that reaches sound
  through Java rather than OpenSL ES plays its effects. An effect is found
  where the app names it — a path, the game's data folder, or the APK's own
  `assets/` — a pool owns the samples it loaded so `release()` takes them away
  again, and per-channel volume, `getRate`, `setLoop` and
  `stop`/`pause`/`resume` act on the voice, with silence-at-real-time pacing
  when the firmware has no sound device. Ogg Vorbis decodes too — the format
  every title's music ships in — through the same entry point
  (`src/oggvorbis.c` + the public-domain `src/stb_vorbis.c`), so a sound or
  music file in either format lands as one 48 kHz stereo sample. MP3 is not
  decoded and says so once. `android.media.MediaPlayer` is the music path:
  `setDataSource(String)` takes the path the app passes — including the
  absolute `<dataDir>/assets/…` form an engine builds for itself, which is
  resolved into the APK's own entry — `prepare()` decodes it, `start()` plays
  that sample as a looping voice into the same ALSA device, and
  `getDuration()`, `getCurrentPosition()` and `seekTo()` are exact because the
  whole track is decoded rather than guessed at. That is what makes SFML's
  `sf::Music` (which hands its `.ogg` to `MediaPlayer` on Android) audible.
* **Assets straight out of the APK.** `AAssetManager_open`/`AAsset_read` —
  the calls an app's native code binds to `libandroid.so` — serve any entry
  the archive holds, `assets/…` and `res/…` alike, whether the packer stored
  it or DEFLATE'd it. Compression is decoded by the runtime's own RFC 1951
  inflater (`src/inflate.c`: stored, fixed-Huffman and dynamic-Huffman
  blocks, every length/distance code), so nothing has to be extracted to
  disk first and no zlib has to exist on the device — the same decoder runs
  in the host tests. A stored entry is read in place; a deflated one has its
  compressed bytes read once and decoded through a 32 KiB window, so the
  uncompressed entry never sits in memory whole. A corrupt, truncated or unsupported entry is a clean
  error with a reason (`AAssetManager_open` answers `NULL`), never a short
  buffer handed to the app as data.
* **A second title, measured the same way.** GameBase ships no DEX at all —
  a manifest, assets, and one 94 MB `lib/arm64-v8a/libgame_base.so` (a Rust
  game built on the `jni` crate) — so its whole surface is readable from that
  binary: 213 ELF imports, every one answered by the runtime or by the libc it
  binds to, and thirteen Java class names. Twelve were already answered; the
  one that was not is `android.media.AudioDeviceInfo`, which an audio backend
  enumerates before it opens a stream — `AudioManager.getDevices` now lists the
  handheld's speaker and its microphone, with their type, sample rate, channel
  counts and encoding. The same measurement found `InputDevice.getDevice`
  answering a device for any id at all; it answers `null` for an id the
  handheld does not have now, as Android does. Host test, driven through the
  `JNIEnv` tables: `tests/smoke/jnigame_test.c`. Whether the game itself starts
  is still a device question — its library is 94 MB and it wants a
  NativeActivity launch.
* **A third title, and the Java a native app loads itself.** Cedinia
  (`io.github.qarmin.cedinia`, Czkawka's Android app) ships no DEX in its APK:
  its Java is *inside* `lib/arm64-v8a/libcedinia.so` as two DEX blobs (its own
  `CediniaActivity`/`CediniaFilePicker`/`CediniaPickerFragment` and Slint's
  `SlintAndroidJavaHelper`/`SlintInputView`). Slint hands the second one to
  `dalvik.system.InMemoryDexClassLoader` while its window is built, and the
  runtime answered `null`, so the app panicked at
  `androidwindowadapter.rs:177` (`NullPtr("FindClass result")`) before any
  window existed. `dalvik/system/BaseDexClassLoader`,
  `InMemoryDexClassLoader` and the `DexClassLoader` fallback are real classes
  now; the classes they resolve are phantoms — named, inheriting, members
  answering defaults — because there is still no bytecode interpreter.
  `Class.forName(name, false, loader)` consults the app's loader, `.Name` and
  `Name` are one class, and the three queries the caller dereferences
  (`get_safe_area`, `get_view_rect`, `get_clipboard`) answer real objects: no
  insets, the panel the runtime presents, an empty clipboard. `Throwable`'s
  suppressed list and `Thread.setContextClassLoader` answer too. The second
  gap the run found was the frame: `onNativeWindowRedrawNeeded` was in the
  callbacks table but never delivered, so an app that draws on it (Slint
  does) created its window and idled; the runner now asks for a frame at the
  display rate while the window is up and focused, as the framework's VSYNC
  does. Proved by running the real ARM64 binary (cross-built runtime under
  `qemu-aarch64`): Activity created and resumed, `android_main`, window
  1280×720, EGL context and surface, Skia's surface, then 1020 `eglSwapBuffers`
  in 20 s with zero undefined imports and no panic — against the runtime's
  mock EGL/GLES, since this host has no GPU. Host test:
  `tests/smoke/jnidexloader_test.c`.
* **A fourth title, and a constant that was one off.** Glory of Rome
  (`com.danheskett.gloryofrome`) is a raylib game in one 24 MB
  `libgloryofrome.so` plus a two-class DEX; it launches as a NativeActivity
  title. The run is clean by the numbers the runtime itself prints: 295 ELF
  imports bound and `undefined symbols: 0 — every import resolved`, its own
  `GloryOfRomeActivity` answered as the APK's Java code with defaults, then
  `onCreate → onStart → onResume → onNativeWindowCreated 1280x720 →
  onWindowFocusChanged(1)`, the game's own `[boot] resources loaded, opening
  the window`, `[boot] font ready`, and **1,560 `eglSwapBuffers` in 30 s**
  (≈52 fps) with no panic. What it needed first was GL ES 2.0 state the null
  GLES had not been asked for before — `glBlendFuncSeparate`,
  `glBlendEquationSeparate`, `glDepthFunc`, `glClearDepthf`, `glDetachShader`,
  `glVertexAttrib1fv` and `glGetFloatv` (answering the identity for a matrix:
  zeros draw nothing) — without which three of its calls trapped to zero and
  seven of its imports stayed unresolved. Its own Java answers `null` for
  `getDisplay()`, which is honest (there is no `Display` object to hand out)
  and which raylib survives with `GetCurrentMonitor() couldn't get the display
  object`. Host test for the GL surface: `tests/smoke/mockgl_test.c`. Two
  things this run could not prove: the frames were counted against that null
  GLES, and the app's own `eglCreateWindowSurface` call carried a **null**
  native window (the log says `native=null`), which the mock accepts and a
  device would refuse — a presentation question for hardware, not something a
  GPU-less host can settle.
* **AAudio's error codes were one off the platform's.** `src/aaudiosim.c`
  defined `AAUDIO_ERROR_ILLEGAL_ARGUMENT` as −901 where Android has −898,
  `INVALID_HANDLE` as −904 where it is −892, `INVALID_STATE` as −903 where it
  is −895, and so on down the list. Nothing in this repo compared them by name
  because nothing here turned them into an enum — but an app does: oboe's C++
  maps an AAudio result into its own `Result`, and oboe's Rust side looks that
  number up in a table generated from its `Result` enum with `unwrap()`. The
  measurement was GameBase (Bevy → cpal → oboe) panicking at
  `oboe-0.6.1/src/definitions.rs:141` with "called `Option::unwrap()` on a
  `None` value" from inside its first audio data callback, after the stream had
  opened and started. With the platform's own values (−880…−899, gaps
  included), that callback runs and the title moves past audio.
* **GameBase's own audio.** The title is Bevy → cpal → oboe → OpenSL ES, so
  its sound arrives as float32 through an Android simple buffer queue rather
  than as a file. `CreateAudioPlayer` now accepts
  `SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE` and `SL_ANDROID_DATAFORMAT_PCM_EX`
  (signed-int and float representations; float is converted once to the
  mixer's S16), routes `SL_IID_ANDROIDCONFIGURATION` for the stream-type key
  oboe sets before Realize, and hands the PCM to a mixer feed instead of a
  second ALSA stream — a bounded ring the app writes into at its own rate and
  channel count, resampled once into the same 48 kHz stereo mix as every
  decoded voice, whose back-pressure keeps the player's callback and
  `GetPosition` in step with what actually played. `AudioTrack.getMinBufferSize`
  answers only for the rates this board plays (96 and 192 kHz answer
  `ERROR_BAD_VALUE`, as a device does), so cpal settles on 48 kHz stereo
  float32 — the mixer's own rate — instead of probing upward. Host test:
  `tests/smoke/gbaudio_test.c` reads the title's `assets/bounce.wav` out of
  the APK, decodes and mixes it, then pushes the same samples through an
  oboe-shaped player; the RIFF header's own 180 ms is the expectation
  throughout. MP3/AAC still have no decoder.
* **AAudio, the library modern titles look for first.** SDL2 from 2.0.22,
  oboe, cpal and miniaudio all reach for `libaaudio.so` before OpenSL ES, and
  a title that names it in `DT_NEEDED` did not load at all while the runtime
  had no such library. `src/aaudiosim.c` is that library now: builder and
  output stream, a data callback for every burst or the app's own
  `AAudioStream_write`, the state machine an app waits on
  (`STARTED`/`PAUSED`/`STOPPED`, `waitForStateChange`), and a stream clock
  (`getFramesWritten`, `getFramesRead`, `getTimestamp`) that reports what the
  sink actually took. Its PCM goes into the same mixer feed the OpenSL ES
  player writes to, so S16 and float32 streams from either API are one 48 kHz
  stereo mix rather than two devices. Rates this board cannot play answer
  `AAUDIO_ERROR_INVALID_RATE` (so an app lands on a rate it can hear), capture
  answers `AAUDIO_ERROR_UNIMPLEMENTED` instead of being faked, and `close()`
  from inside the data callback frees the stream cleanly instead of
  deadlocking. Host test: `tests/smoke/aaudio_test.c` drives an oboe-shaped
  stream, the write() path, every refusal and a self-closing stream through
  the real ABI, with the mixer pulled by hand so "audible" and the stream
  clock are numbers.
* **What the APK says about itself.** The binary `AndroidManifest.xml` names
  the package and the launcher activity; the `classes*.dex` index says which
  Java classes the app defines and what they extend (`src/apkmeta.c`). An app
  class becomes a known class whose unimplemented members answer defaults.
* **Nothing unimplemented is faked silently.** `FindClass` of a class nobody
  has returns `null`; a member nobody implements gets an ID whose calls return
  `0`/`false`/`null`; each such name is logged **once**, and the run ends with
  a `[androidrt][jni] report:` — the list of what to implement next, in the
  order the game asked. When a run fails, JukaHub's toast names the first
  Java method the game called that has no implementation (else the first
  class it could not get, else the first member it looked up), read from that
  report — or, when the game crashed before the report, from the first-seen
  log lines ([player/androidpak.go](../player/androidpak.go)).
* **System.loadLibrary semantics.** Every loaded library's `JNI_OnLoad` runs
  before the activity starts, dependencies first.
* **Class packs** (`src/jnipack_*.c`) implement one game family's Java
  methods and are selected by the manifest's package name. The first is
  Minecraft: Bedrock Edition — see [ANDROID-MINECRAFT.md](ANDROID-MINECRAFT.md).
* **GameActivity** (`src/gameactivity.c`): androidx GameActivity games have no
  `ANativeActivity_onCreate`; the runtime plays the Java side of
  `com.google.androidgamesdk.GameActivity` and drives its natives
  (`initializeNativeCode`, `onStartNative`, `onSurfaceCreatedNative`, input),
  host-tested against a fake glue (`tests/smoke/fake_gameact.c`).

Environment switches: `ANDROIDPAK_JNI=off` (hand the game a null env, the old
behaviour), `ANDROIDPAK_JNI_TRACE=1` (log every lookup), `ANDROIDPAK_JNI_UNKNOWN=phantom`
(unknown classes become empty classes instead of `null`), `ANDROIDPAK_PACKAGE`
(package name when the manifest cannot be read; JukaHub sets it for titles it
recognises) and `ANDROIDPAK_DEVICE` (JukaHub's device id: panel size, DPI and
the display contract).

### Display: the stock firmware's own SDL2 and EGL

The stock TrimUI Smart Pro and Brick firmware has no DRM card: its PowerVR
GE8300 userspace draws straight to the panel, and the firmware's SDL2 reaches
it through SDL's `mali` fbdev video driver — SDL's generic fbdev-EGL driver,
whatever the GPU is called. On that firmware (`ANDROIDPAK_DEVICE=trimui-*`, or
`/usr/trimui` present) the present layer loads the firmware's
`/usr/lib/libEGL.so` first. A DRM/KMS + GBM stack (for example a community GPU
driver package) still selects the `gbm` backend automatically.

**The stock default: the SDL-hosted backend (`sdl`).** Two ports on this
firmware found that GLES contexts made with raw EGL draw nothing — a black
panel, sound playing, no error — while contexts SDL owns show:
[NextOS ports issue #1](https://github.com/NextOs-Ports/nextos-universal-ports/issues/1)
(Horizon Chase on the Brick Pro, fixed by `HC_PURE_SDL_CONTEXTS=1`). A black panel without an error is the
one failure the runtime cannot notice and fall back from, and every program
that draws on the stock firmware — JukaHub, RetroArch, the ports — draws
through that SDL2. So on the PowerVR models (Smart Pro, Brick, Brick Pro,
Hammer) `auto` starts on `sdl`: the firmware's own SDL2
(`/usr/lib/libSDL2-2.0.so.0`, loaded at run time — nothing links against it)
creates the fullscreen window, its EGL surface and the GLES context, and the
game gets exactly those: its window surface is SDL's, its context is SDL's
(re-created when the game asks for another GLES version; a context the game
makes before its window, on a window config, builds SDL's window and is SDL's
too), `eglMakeCurrent` becomes `SDL_GL_MakeCurrent` and every `eglSwapBuffers`
an `SDL_GL_SwapWindow`. SDL is pointed at the game's own libEGL and the GLES
library beside it, the game's config sizes (colour, depth, stencil, samples)
become SDL's GL attributes, and SDL's signal handlers stay off so JukaHub can
still stop the game. `SDL_GL_SwapWindow` returns nothing, so on this backend
a failed swap (even a lost context) never reaches the game. The log says
`stock firmware (Smart Pro): auto chose the SDL-hosted backend` followed by
`backend sdl (...)`. When the firmware's SDL2 does not start, the log says why
and `auto` uses the native backend.

**Native (`native`).** The game's window goes to EGL as the `{uint16 width,
height}` struct SDL's `mali` driver passes, sized to the panel (1280×720 Smart
Pro, 1024×768 Brick). It is `auto`'s choice on the Smart Pro S (tg5050), whose
GPU really is a Mali, and the fallback above. On native, `auto` switches to
`sdl` by itself when the native backend fails — the game's `eglInitialize` of
the default display fails (SDL starts there and the call is made once more), or
EGL refuses the game's window surface — and says so in the log
(`backend sdl (fallback: ...)`). Only the window surface is SDL's after that
second kind of fallback when the game made its GLES context before its window:
that context stays raw EGL, its frames go through plain `eglSwapBuffers`, and
the log says so (then set `ANDROIDPAK_PRESENT=sdl`). TrimUI's own GE8300 build
of SDL2 is said to create its surface with a NULL native window
([mpv-tsp](https://github.com/matweew/mpv-tsp)); if a device run ever needs
the native backend and EGL refuses the struct, `ANDROIDPAK_EGL_WINDOW=null` is
the setting to try.

`ANDROIDPAK_PRESENT=auto|gbm|native|sdl|off`, `ANDROIDPAK_EGL_WINDOW=fbdev|null`,
`ANDROIDPAK_EGL_LIB=<path>` and `ANDROIDPAK_SDL_LIB=<path>` override each
choice (an explicit `native` never falls back, for diagnostics — it is how to
try raw EGL on the stock firmware; an explicit `sdl` whose SDL2 does not start
is chosen like `auto`). The first device run's `[androidrt][present] backend
...` line is the evidence of which one works.

### Titles triage recognises

* **Minecraft: Bedrock Edition** (`libminecraftpe.so`): needs the arm64-v8a
  build (a 32-bit-only APK is refused with that reason); launched with the
  Minecraft class pack. Experimental — [ANDROID-MINECRAFT.md](ANDROID-MINECRAFT.md).
* **Terraria and other Xamarin/Mono apps** (`libmonodroid.so`,
  `libmonosgen-2.0.so`, `assemblies/`): the game is C#/.NET code run by a Mono
  runtime inside the Java app, which AndroidRT does not provide, so triage
  refuses them with that reason. Terraria's PC version is an XNA game; on
  Linux handhelds such games run through FNA on Mono with the user's own game
  files (the PortMaster model, [PORTMASTER.md](PORTMASTER.md)).

### Trying a game on the device

1. Open **Start → Games → APK Store → Runtime**. The AndroidRT row should say
   **Ready · Bundled with JukaHub**. If it says **Missing**, press **A** →
   **Install** (Wi-Fi needed); if it names folders it passed over, those say
   why (a copy for another CPU, a glibc too new, no loader).
2. Put the APK in `/mnt/SDCARD/APKs` (or send it with the Phone Companion),
   press **Y** in the store to read the card again, then **A** on the game →
   **Add to Games** (or write an `androidpak` [game profile](GAME_PROFILES.md)
   by hand).
3. Play it from the Games Library's **Android** row or the store's **Play**,
   then send back the profile's launch log
   (`Apps/JukaHub/data/game-profiles/logs/<id>.log`; **X** on the APK in the
   store names it). The lines that matter: `[androidrt] manifest:`,
   `[androidrt][present] stock firmware …` and `[androidrt][present] backend …`
   (which display path ran), `SDL2 … video driver …`, `undefined symbol`,
   `trap:` and `[androidrt][jni] report:` (what the game needed that AndroidRT
   lacks), and the final `exit:` line.
4. If the game runs (sound, input) but the panel stays black, launch it once
   more with `ANDROIDPAK_PRESENT=native` in the profile's `env` (raw EGL, the
   other display path) and send both logs. JukaHub's own log (**Tools →
   Logs**) adds the `androidpak`, `androidrt` and `relpack` lines of the launch
   and of an install.

## The ways Android could exist here, ranked

| Approach | Verdict |
|----------|---------|
| **Container integration (Waydroid)** — Android runs in a container on the device kernel. | **Install only in JukaHub today.** The APK Store detects Waydroid (binary + binder device) and installs APKs into it; the earlier engine that listed and launched container apps through a display bridge (`android.go`) is no longer in the tree. A stock TrimUI kernel has no binder device. |
| **QEMU / full emulation** | Not viable. There is no KVM on the handheld, so it is software emulation on a 1.8 GHz A53: single-digit FPS, plus the system image's RAM. |
| **A custom ART/Dalvik interpreter** | Out of scope. DEX execution is the smaller half; the framework, bionic and SurfaceFlinger are the rest. |
| **AndroidPak — NDK games via AndroidRT** | **Shipped; experimental.** The hub triages APKs, stages the native subset to tmpfs and launches AndroidRT — bundled with JukaHub's TrimUI packages, or installed from its releases by the APK Store — with its own bionic loader, JNI environment and SDL2/EGL present layer. Penguin Dash v0.5.0 raced on a Smart Pro with physical A, B, stick and X controls; B exited cleanly. Sound and other titles remain unverified ([GAME_PROFILES.md](GAME_PROFILES.md), [AndroidRT](../player/androidrt/README.md)). |
| **Sideloading APKs into the container** | **Shipped in the APK Store.** The package is read and triaged first; `waydroid app install <file>` gets a validated path. |
| **Full Android firmware** | **Available for the original Smart Pro.** [GammaOS Core Beta 3](https://github.com/TheGammaSqueeze/GammaOSCore/releases/tag/beta3_a133p) boots Android 13 from microSD. It can run ordinary APKs through Android itself, subject to app and device compatibility. JukaHub's stock-Linux build does not run in that Android session. |
| **ADB bridge to a real phone** | A different product: install and drive apps on a paired phone. Not part of this engine. |

## What ships now

* **The APK Store** (above): scan, manifest and resource-table reading,
  triage, engine and verdict, one-press Add to Games (game profile, Games
  Library row and cover), Play/Remove, the catalogue and its verified
  downloads, the runtime (Install / Update) and Waydroid status.
* **AndroidPak** profile support: triage, the memory pre-flight, tmpfs
  staging, the runtime contract and the first-run report
  ([player/androidpak.go](../player/androidpak.go)).
* **AndroidRT**, built by CI for the handheld: in every TrimUI package
  (`Apps/JukaHub/androidrt`) and as `JukaHub-AndroidRT-linux-arm64.zip` on each
  release, which the Runtime tab installs and the Emulator updates pass keeps
  current; its source and host smoke suite are in
  [player/androidrt](../player/androidrt/README.md).
* **The Games Library's Android row**
  ([GAME_LIBRARY.md](GAME_LIBRARY.md#android-games)).
* **Waydroid**: detection (the `waydroid` command, a binder device at
  `/dev/binder`, `/dev/binderfs/binder`, `/dev/binderfs/anbox-binder` or
  `/dev/anbox-binder`, `waydroid status`) and APK install. Listing and
  launching container apps from JukaHub, and the WestonPack display bridge the
  removed `android.go` had, are not part of this tree.

## Requirements

* **AndroidPak / AndroidRT:** an aarch64 Linux handheld (the TrimUI Smart Pro
  and Brick), AndroidRT (bundled with JukaHub's TrimUI package, or installed
  from the Runtime tab), and the APK on the card. A PC reads APKs in the store
  but does not run them.
* **Waydroid install:** a kernel with the binder module (`binder_linux`) —
  the hard gate — and Waydroid installed, initialised and with its session
  running (a one-time root step that belongs to Waydroid).

## Limits

* AndroidRT runs native (NDK) apps and games only; Java apps and the engines that start
  in Java (Unity, Unreal, Godot, GameMaker, LÖVE, SDL, Cocos2d-x) cannot run
  on it, and the store says so instead of offering them — with the route that
  works instead where there is one (a PortMaster build, PortMaster's GMLoader
  for GameMaker games). JukaHub's own Java (Tools → Java, [JAVA.md](JAVA.md))
  runs desktop `.jar` programs and J2ME phone games, but it cannot run an
  APK's DEX code, and AndroidRT does not try to fake an Android Java VM. Real
  Android apps need a full Android system: the separate GammaOS Core
  boot on the original Smart Pro, or Waydroid on Linux with a binder kernel.
  Installing OpenJDK on stock TrimUI would not execute APK DEX code or provide
  Android's app framework, package manager, graphics and system services.
* Memory is shared with everything else on a 1 GB device: a launch that would
  not leave the hub alive is refused with the numbers.
* **One game has been played on hardware.** Penguin Dash v0.5.0 reached its main
  loop and presented frames through the Smart Pro's PowerVR GLES display.
  Physical A, B, left stick and X controls worked through menus and a race;
  backing out returned to JukaHub with exit status 0. Its WAV effects and its
  ten Ogg Vorbis music tracks now decode and mix inside the runtime
  (host-tested, out of its own APK); sound on the device is still untested.
  The store's
  reading, triage, verdicts, profiles, catalogue and Waydroid probe also have
  host-side tests; other Android games need individual device tests.

## Next slices

1. **Verify game audio** — exercise Penguin Dash's sound output on the Smart
   Pro. Its WAV effects and its Ogg Vorbis music both decode and mix in the
   runtime (`src/wavmix.c`, `src/oggvorbis.c`; host tests in
   `tests/smoke/wavmix_test.c`, its own APK's effect in `jniapp_test.c`, and
   `tests/smoke/oggmusic_test.c`, which decodes two of its real tracks out of
   the APK and plays them through `MediaPlayer`'s own calls); what is unproven
   is the sound that comes out of the speaker. The Store's Install and Run
   buttons, race controls and normal exit have been tested on the device.
2. **More catalogue entries** — test other free NDK games on hardware before
   offering their author-published APKs in the Store. GameBase
   (`libgame_base.so`) is the next one: its Java surface and ELF imports are
   measured and answered on the host, so what is left to prove is the launch
   itself.
3. **Container data** — expose Waydroid's data directory to the Save Manager
   so an app's state can be snapshotted like a game save.

## Related

* [Windows apps](WINDOWS_APPS.md) — the same integration pattern for Wine.
* [Game profiles](GAME_PROFILES.md) — the display and power model both reuse.
* [PortMaster ports](PORTMASTER.md) — where WestonPack comes from.
