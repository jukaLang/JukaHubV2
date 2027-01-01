# AndroidRT — the bionic translation runtime

The C side of the **AndroidPak** Tier-1 path ([docs/ANDROID.md](../../docs/ANDROID.md)):
NativeActivity NDK games running on the Smart Pro as ordinary native
processes, with a few megabytes of runtime instead of the Android system
image the 1 GB device cannot afford.

It is **experimental**. Penguin Dash v0.5.0 has run on a TrimUI Smart Pro:
its native library loaded, its frames appeared through the firmware's SDL2/EGL
path at 1280×720, and a fresh APK Store download and Run reached a race on the
device. Physical A entered menus, the left stick steered, X jumped, and B
returned to JukaHub with exit status 0. Sound and other controllers still need
testing. AndroidRT includes
the directory contract the Go launcher resolves, its own bionic ELF loader
with a compatibility layer, a JNI environment for a game's Java calls (with
class packs per game family, Minecraft first —
[docs/ANDROID-MINECRAFT.md](../../docs/ANDROID-MINECRAFT.md)), NativeActivity,
androidx GameActivity, SDL2 and SDL 1.2 entry points, an EGL present layer, and failure
messages that name the missing bionic symbol or Java member, and a signal report
that names the game library and offset a run died in (`[androidrt] crash: signal
11 at pc 0x… (libluanti.so+0x100e694) …`; `src/runner.c` + `apak_ldDescribeAddr`). SDL2 games are the
ones whose launcher extends `org.libsdl.app.SDLActivity`: that Java activity is
the only caller of the game's `SDL_main`, so `src/sdlrun.c` plays its side in C
(the `SDLActivity` methods SDL asks back for, `nativeSetupJNI`, the surface
size and callbacks, then `nativeRunMain` on a thread). SDL 1.2 is the same shape
with a different Java entry: `SDLActivity.nativeInit(String)`, implemented by
the APK's bundled `libsdl_main.so`, is the only caller of `SDL_main`. `src/runner.c`
detects it when the library exports `nativeInit` and not `nativeSetupJNI`, loads
the separate `libsdl_main.so` (the game library does not link it; it links the
game library) and runs its `JNI_OnLoad`, then `runSdl1Activity()` calls that
entry instead (skipping the SDL2-only audio, controller, HID and surface
callbacks). Meritous is the measured shape; the host
tests drive its real manifest/DEX with fake x86_64 natives. Its real arm64
GLES1 render is device-blocked (this host has no `libGLESv1_CM`), so no frame
on the Smart Pro is claimed. Aerofoil 1.1.2 is the
measured case: 1,140 frames in 40 s against the host's null GLES. An APK does
not have to subclass SDLActivity to be SDL2: when its manifest activity is its
own Java class but its main library exports `SDL_main` or SDL's
`nativeRunMain` (`src/launchkind.c`'s `apak_launchKindResolve`), the runner
classifies it as SDL2 instead of refusing — Luanti's `MainActivity` +
`libluanti.so` is that shape, and its engine now runs: 1,920 `eglSwapBuffers` in
40 s against the host's null GLES, behind a non-null `ANativeWindow(1280x720)`.
The activity methods such a shell provides (`getUserDataPath`, `getCachePath`,
`getDisplayWidth/Height`, `getDensity`) are answered by name with the runtime's
real directories and panel, because null and zero abort the engine. Two more
pieces of the Java side became runtime code for that class: `src/sdlrun.c`
defines `org.libsdl.app.HIDDeviceManager` and calls the library's own
`HIDDeviceRegisterCallback` before `SDL_main` (SDL's bundled hidapi takes the
JavaVM its worker thread attaches with from that one call — without it
`PLATFORM_hid_init` called `AttachCurrentThread` on null), and `src/runner.c`
installs an APK's first-run data: an `assets/assets.zip` is unpacked once into
the app's data directory with a marker (Luanti's and Freeminer's `builtin/`,
shaders and fonts live there), and an APK that ships its data as a plain
`assets/` tree gets that tree mirrored into the app's external files directory,
which is what SDL's Java glue and titles built on it do before opening those
files by path (Cataclysm: DDA lists 7,964 such files). Both are by shape, not
per package, and the manager's native half is called in every loaded library that
exports it, because an APK that ships its own `libSDL2.so` can carry SDL's Java glue
twice. Freeminer 5.17.0 is the twenty-first title measured with them: 3,120
`eglSwapBuffers` in 120 s behind a non-null `ANativeWindow(1280x720)`; Sonic Robo
Blast 2 2.2.13 (`srb-i.log`, #1,500 in 90 s) and Cataclysm: DDA 0.I-1 (`cdda-i.log`,
#1,140 in 90 s) are the twenty-second and twenty-third. Both were first named by a
new rule: when a title installs its own SIGSEGV/SIGBUS handler the runtime records
that action, prints the faulting pc, function and registers, and only then restores
the title's handler and lets the fault re-fire into it. The AAudio shim also learned
API 26/27's two-pointer `AAudioStream_getTimestamp` shape, which SDL2 calls and which
had been writing a 16-byte struct over the caller's stack canary. SuperTux 0.6.3.23 is
the twenty-fourth (`st-t.log`, #2,940 in 150 s): its FLTK locale setup faulted because
bionic declares `extern const char* _ctype_` — a pointer to the table, not the table —
while the runtime exported the array under that name, so the runtime now exports
`_ctype_`, `_tolower_tab_` and `_toupper_tab_` as pointer variables, the shape Android's
headers compile against. SuperTuxKart 1.4 is the twenty-fifth (`stk-x2.log`, #25,080 in
240 s): an SDL2 APK that ships its own `libSDL2.so` and installs its own 5,118-file
`assets/` tree the way its Java does, and the title that caught the null GLES
advertising more than it answered — `GL_VERSION` said `OpenGL ES 3.2` while
`GL_MAJOR_VERSION`/`GL_MINOR_VERSION` answered 0, so Irrlicht read `OpenGL version:
0.0` and quit with `OpenGL: OpenGL version is too old!`, and `glMapBufferRange`
returned NULL, so its mesh uploader wrote through the pointer and faulted at 0x8. The
double now answers 3 and 2 and hands back writable storage of the mapped length, as
GL ES 3.0 §2.10 requires.
The JNI layer is also the permission system a file-oriented app asks: storage
is granted in every shape it is asked for (`READ_EXTERNAL_STORAGE`,
`WRITE_EXTERNAL_STORAGE`, Android 13's `READ_MEDIA_IMAGES`/`VIDEO`/`AUDIO`
split and `ACCESS_MEDIA_LOCATION`), the network and the run's wake lock too,
while a camera, microphone, contact or location permission is denied because
the runtime has nothing to give for it; `checkSelfPermission`,
`Context.checkPermission` and `PackageManager.checkPermission` all read that
one answer. `Activity.requestPermissions` is answered the way Android answers
it — `onRequestPermissionsResult(code, permissions, grantResults)` on the
activity, with the same grants — so an app's first-run permission gate opens
instead of waiting on a screen that never arrives (a plain `ret` there left
`org.billthefarmer.editor` and `notes` on their all-files prompt). Android 11+'s
all-files access answers true from `Environment.isExternalStorageManager()`,
and so does `isExternalStorageLegacy()`, because the runtime really does own
the external folder the card gives the app. Every one of those answers is
logged once by name — `checkSelfPermission(android.permission.<name>) -> GRANTED`,
`Environment.isExternalStorageManager() -> true: …`, `requestPermissions(code
7): 2 permission(s), 1 granted` — so a launch log says which gate an app passed
instead of moving on silently. The F-Droid **Editor** 1.98 and **Notes** 1.42
APKs are the measured cases: both ask the all-files question on the host
loader, get true, put their own view tree on screen and draw ~470 frames at
1280x720 before the 8 s bound ends the launch with exit status 0. bionic's `wcslcpy`/`wcslcat` and
`setlocale` are in the libc shim.

**CI builds it; every TrimUI archive carries it at `Apps/JukaHub/androidrt`.**
The release's helper job (`.github/workflows/remote-play-helpers.yml`) runs
`build-tsp.sh` natively on an arm64 runner inside an Ubuntu 20.04 root (glibc
2.31, older than the Smart Pro's 2.33) and
[`../native/build-runtimes.sh`](../native/build-runtimes.sh) checks and packages
the result: AArch64, the standard glibc loader, nothing NEEDED beyond the C
library, no glibc symbol newer than 2.31, `apak_tls` at TLS offset 0, and
`loader --version` starts. JukaHub's TrimUI archives carry that folder beside the
binary, and each release also attaches it alone as
`JukaHub-AndroidRT-linux-arm64.zip`, which the APK Store installs
(`../androidrt_install.go`) for a JukaHub that has no copy. The same job runs the
host smoke suite on arm64 as an advisory step, and the weekly checks run it on
x86_64 (TEST-4).

## Directory contract

```text
androidrt/            (Apps/JukaHub/androidrt, Apps/AndroidRT, or JUKAHUB_ANDROIDRT)
  loader              the runner: the bionic loader, the compat layer and the
                      liblog/libandroid/OpenSL ES/EGL-present shims, all in one
                      aarch64 executable (src/*.c); `loader --version` proves it
                      starts on a device without running anything
  launch.sh           the launcher form (used when `loader` is missing)
  surface-probe       the milestone-3 GPU stack measurement
  vulkan-probe        the Vulkan readiness measurement: creates an instance,
                      counts physical devices, reads the device's export
                      extensions, checks EGL's image support, and says whether
                      the two-sided dma-buf bridge is feasible
  props.txt.example   ro.* property overrides (copy to props.txt)
  JukaHub-AndroidRT-LICENSE.txt  CI packages only: this folder's LICENSE
  BUILDINFO.txt       CI packages only: sources, compiler, glibc ceiling, SHA-256s
  SHA256SUMS          CI packages only: every other file, checked before an install
```

`build-tsp.sh` produces the loader, `launch.sh` and both probes. The shims are not separate libraries:
the runner is linked with `-fvisibility=hidden` and `--export-dynamic`, so it
exports exactly the game-facing Android ABI (the `ANDROIDRT_EXPORT` functions),
and its own bionic loader binds a game's `liblog.so`/`libandroid.so`/
`libOpenSLES.so` imports to those. The Go launcher (`../androidpak.go`) finds the
folder (`JUKAHUB_ANDROIDRT`, then a copy the user put on the card such as
`Apps/AndroidRT`, then the one beside the binary, then the APK Store's download)
and either runs `loader <apk>` or `sh launch.sh <apk>` — with `ANDROIDPAK_APK`,
`ANDROIDPAK_STAGED`, `ANDROIDPAK_MAINLIB`, `ANDROIDPAK_ABIS`, `ANDROIDPAK_JAVA_HELPER`
(a Java profile's library, probed for SDL before the interpreter) and `ANDROIDPAK_RT`
in the child environment.

## Device test harness (`JukaHub --androidrt-test`)

`JukaHub --androidrt-test <apk>` runs an app on AndroidRT with nobody
watching, captures the frames its window draws, and compares them with
reference frames. It runs on the handheld (or any host where AndroidRT runs)
before SDL starts, so a rendering change can be checked without a screen.
The app is staged fresh, with input off and its own data folder under
`--out`, so two runs of the same APK behave the same:

```sh
# record a known-good run as the reference frames
JukaHub --androidrt-test foo.apk --seconds 10 --ref refs/foo --record
# after a change: run again and compare
JukaHub --androidrt-test foo.apk --seconds 10 --ref refs/foo --out /tmp/foo-run
```

* `--ref <dir>` — reference folder (`frame-NNNN.ppm`, `last.ppm`): each
  reference is compared with the captured frame of the same name, and a
  missing capture is a failure. `--record` saves this run's frames as the
  references instead.
* `--out <dir>` — frames (`frames/`), `last.ppm`, `run.log`, `diffs/` and
  `report.txt` (default `<temp>/jukahub-androidrt-test/<apk name>`).
* `--seconds N` (`ANDROIDPAK_JAVA_SECONDS`, default 8), `--every-ms N`
  (default 1000), `--max N` (default 8), `--frames N`
  (`ANDROIDRT_SMOKE_FRAMES` for native runs), `--timeout N` (whole-run bound,
  default `--seconds` + 45, at least 60).
* `--tol N` (default 2), `--max-pct F` (default 1.0), `--max-delta N` — the
  same rules as `tests/smoke/framecmp.c`: a pixel fails when a channel differs
  by more than `--tol`, the frame fails when more than `--max-pct` percent of
  the pixels fail or any channel differs by more than `--max-delta`. A failing
  frame's difference map is written as `diffs/<name>`.
* `--env K=V` (repeatable) passes one more variable to the runtime, such as
  `--env ANDROIDPAK_TAP_TEXT=Skip --env ANDROIDPAK_TAP_MS=2500`.
* `--keep-data` keeps the app data folder from the previous run;
  `--allow-exit` accepts a non-zero runtime exit status (a timeout) when the
  frames still match.

Exit status is 0 when every check passed, 1 when one failed, 2 for bad usage.
Frames come from the runner's own capture (`ANDROIDPAK_DUMP_FRAMES`,
`ANDROIDPAK_DUMP_LAST`): the Java activity window is captured today, and a
native game that presents through EGL does not write frames yet.

## Smoke test (host, no device needed)

`tests/smoke/run-smoke.sh` builds the runner and a fake NativeActivity
 game with the *host* gcc (no cross toolchain, works in Git Bash / MinGW
 and on Linux), stages a tree and drives the full lifecycle headlessly:

* dlopen of the fake game from the staged tree,
* `onCreate` served, paths + asset manager handed over,
* onStart → onResume → window 1280x720 → N loop frames →
  onPause → onStop → onDestroy → exit 0.

Three standalone probes print verdicts beyond the lifecycle check: the
surface probe (milestone 3), the **input probe** — it drives the same
`android_inputInject*` producer hooks the device's evdev reader feeds and
asserts the whole AInputQueue contract: `AInputQueue_getEvent` returns
`-EWOULDBLOCK` when empty, `ALooper_pollAll` reports `LOOPER_ID_INPUT`
with the queue as user data while events are pending, axis cadences
coalesce into one MOVE, an event the app holds is never overwritten,
`finishEvent` frees the slot — and the **audio probe**, which runs the
OpenSL ES shim's whole game path (engine routing, `CreateAudioPlayer`,
per-buffer callback delivery, `GetPosition` advancing through underrun,
stop dropping queued content, and `Destroy` from inside the buffer-queue
callback). No ALSA on the host is fine: the shim's silent wall-clock
pacer keeps the callback order and timing truthful.

The **Vulkan path** has its own host check, `tests/smoke/fake_vulkan.c` and
`fake_vulkangame.c`: the fake is a host `libvulkan.so.1` with recognizable
handles, and the game is an NDK-shaped library that imports `libvulkan.so`
through the runtime's own bionic loader. The run proves the runner's
`ANDROIDPAK_VULKAN_LIB`/host binding reaches `vkCreateInstance` and
`vkGetInstanceProcAddr`, that an unknown extension function answers NULL
instead of trapping, and that an absent import is named and answered 0 under
the Vulkan policy — which the runner applies only when `ANDROIDPAK_MISSING`
is unset, so an explicit `trap`/`strict` stays the player's. A failed
`ANDROIDPAK_VULKAN_LIB` is final: the runner parks the virtual `libvulkan.so`
as unavailable instead of falling back to the host's default loader, so the
negative case is measurable on a host that has Vulkan. The same section scans
the game's `.so` through the virtual `libvulkan.so` and has `vulkan-probe`
create an instance and count physical devices; the probe's failure states (no
`vkCreateInstance`, a `VK_SUCCESS` with a NULL instance, no device
enumeration, failed enumeration, zero devices) each get a distinct verdict and
no “try a game” advice, so a stubbed or driverless Vulkan import cannot pass
silently. The probe's EGL half asks the client and display extension strings
separately — `EGL_KHR_image` is a client extension, `EGL_KHR_image_base` and
`EGL_EXT_image_dma_buf_import` are display extensions — resolves
`eglCreateImageKHR` by export or through `eglGetProcAddress` (Mesa answers only
the latter), matches whole tokens,
and loads the EGL through the present layer's own search (`src/eglpath.c`).
It also reads the physical device's export extensions and only calls the
bridge feasible when both sides match: EGL can import a dma-buf **and** the
Vulkan device exposes `VK_EXT_external_memory_dma_buf` +
`VK_KHR_external_memory_fd`. An EGL-only match, a pixmap-only EGL, an
unreadable device list and a failed EGL read each get their own line; an
AHardwareBuffer extension is noted as unusable (no AHB JNI exists). The smoke
fakes cover a Vulkan 1.0 loader with no `vkEnumerateInstanceVersion`, a
loader without `vkEnumeratePhysicalDevices`, and a device whose extensions
are present or absent; Ubuntu's real Mesa loader + lavapipe reports the full
two-sided path. `loader --scan` binds the same loader a run does, so
`ANDROIDPAK_VULKAN_LIB` and a failed override mean the same thing to both.
This is the host half of `PLAN_2026-12-30.md` Part A. Part B2 is the dispatch
bridge (`src/vulkanbridge.c`): it installs the ProcAddr/CreateInstance and
Android-surface/swapchain entry points through the compat overrides, advertises
`VK_KHR_android_surface` only when it can serve it, and prints a per-run
`dispatch:` report of the names the game asked for and whether each resolved.
With `ANDROIDPAK_VULKAN_HEADLESS=1` and a loader that exports
`VK_EXT_headless_surface` (Ubuntu's lavapipe in the suite), an Android surface
becomes a real headless `VkSurfaceKHR` and the game's swapchain, acquire and
present run on the host's real WSI — a host harness that presents to nothing.
Without that path the surface is refused with
`VK_ERROR_EXTENSION_NOT_PRESENT` and the log names the missing EGLImage screen
bridge, so no present capability is claimed. That screen bridge (dma-buf export
from Vulkan, `eglCreateImageKHR`, present through the EGL layer) is Part B3 and
still needs the Smart Pro: this host's software EGL refused a dma-buf import.

The **DEFLATE decoder** (`src/inflate.c`) — the only one this runtime has, and
what turns a compressed APK entry into the bytes an app reads — has two checks
of its own. `tests/smoke/mkinflatevectors.py` writes the streams zlib actually
produces (every level, strategy and window size, plus multi-block streams from
flush points) and `tests/smoke/inflate_zlib_test.c` decodes every one and
requires the exact bytes back, whole and in reads of 1, 3, 7 and 8192 bytes;
`tests/smoke/inflate_malformed_test.c` cuts a stream short at every length,
flips its bits and hands it impossible block headers, and requires a refusal
with a reason instead of a crash, a hang or a half-filled buffer (it is built
with ASan, which is what checks the buffer part). A **colour state list** has
its own check: `tests/smoke/apkdraw_colour_test.c` builds the compiled XML
aapt2 writes for a `res/color` file, asks the drawable loader for it and reads
the pixels back — the shape every AppCompat theme's `windowBackground` has,
and the one that used to be refused as "no default item to draw".
`tests/smoke/windowbg_theme_test.c` then proves the whole path a themed app
takes, not just the drawable: its fixture is shaped the way AppCompat ships
resources (the manifest's theme, a style whose parent holds
`android:windowBackground = @color/page`, and a `res/color/page.xml` colour state
list), the activity's frame is drawn by the runtime, and the pixels are read
back — the window's page colour is the state list's default item, it covers the
frame rather than a corner of it, and the app's own views draw on top of it.
Reverting the drawable fix makes that test fail the way the device did: the
window comes out black behind the app's tree.

The **members a modern AppCompat app's own start-up asks for** are checked in
`tests/smoke/jniservices_test.c`, each of which used to be a phantom answering
null and each null an exception in the app's code:
`ArrayDeque.descendingIterator()` walks a deque from its tail (the three
elements come back `third second first`, so a wrong cursor cannot pass), 
`SdkExtensions.getExtensionVersion` has a real answer and a real member (a
phantom also answers 0, so the class table is checked as well),
`getSystemService("jobscheduler")` answers a `JobScheduler` that accepts
androidx's `enqueue(JobInfo, JobWorkItem)` and holds no pending jobs, and
`View.animate()` answers a `ViewPropertyAnimator` whose `alpha().start()` is the
view's alpha afterwards. Reverting those four makes the same test report 12
failures. The **View members a modern AppCompat screen sets** are pinned in the
same test, with the framework's defaults, because the same Sudoku launch asked
for them and got phantoms: `onFinishInflate()` (empty, as the framework's is),
MotionEvent splitting (on), touchscreen focus blocking, the scroll-container
flag and `OVER_SCROLL_ALWAYS`, `setOutlineProvider` with real
`ViewOutlineProvider.BACKGROUND`/`BOUNDS` objects (a view answers BACKGROUND
until it is set), a state list animator, `Activity.overridePendingTransition`
and `TypedArray.getIndexCount()`. The same run's compatibility report fell from
166 entries to 133. **The round after that closed the gap**: a `DrawerLayout`
now keeps a closed drawer off screen (`-width..0` for a start drawer), so the
tap meant for the app's 592x46 menu button arrives, and
`ViewGroup.generateDefaultLayoutParams()` is shipped with Android's answers
(FrameLayout `-1x-1`, LinearLayout `-1x-2`, RelativeLayout `-2x-2`, in the
container's own params class). The drawer moved from `[0,0 1280x720]` to
`[-1280,0 1280x720]`, `GameActivity` starts, its RecyclerView board draws, and
the report fell from 133 entries to 42 with no logged exception — the run now
also has `MotionEvent.obtain`/`offsetLocation`, a real `VelocityTracker`, a real
`SparseArray` and `BitSet`, `Paint$Cap`/`Paint$Join` constants, `Notification`'s
fields and builder setters, `Service`'s lifecycle hooks, `java.util.Timer`,
`Context.getString`, the primitive `TYPE` classes and `read(byte[])` reading the
whole array. **Round twenty-four closed the rest**: the same 30 s turn now reports
`0 unimplemented members`, logs no exception, and pins the last 22 members by
value — `View.setLayoutDirection/isLayoutRtl`, `setMinimumHeight`/`Width` and
`getSuggestedMinimum*`, `TextView.setMinHeight`/`getMinHeight` (-1 until set),
`ImageView.setAdjustViewBounds`, a real `setElevation`/`getElevation`,
`LinearLayout.setWeightSum`, `RatingBar`'s rating/count/step/listener,
`CheckBox.setButtonDrawable` and a stored checked flag,
`Drawable.setLevel/getLevel/setState/getState`, `Bitmap.Config.ARGB_8888` and the
other five constants, `StringBuilder.lastIndexOf`, `Paint.setTypeface` answering
the typeface it replaced, `LinkedList.addAll`, `ViewConfiguration`'s 64 dp scroll
factors, `AsyncTask`'s two executors, `PendingIntent.getActivity` with a `send()`
that starts the screen, and an `AnimatorInflater.loadStateListAnimator` that
parses the APK's animator XML. The suite now also fails if that run ever prints a
member list or an exception again. `docs/ANDROID.md` round twenty-two has the two
drawer trees, round twenty-three the rule, round twenty-four the members and the
remaining risks. Driving a real app's own button is a manifest-time argument to the
runner rather than a test: `ANDROIDPAK_TAP_TEXT="Skip"` finds the view the app
labels "Skip" in the tree it drew and injects a finger down/up into the same
input queue a touchscreen feeds (`_TAP2_`/`_TAP3_` press a second and third,
and `ANDROIDPAK_TAP4_CLASS="SudokuCellView"` with `_TAP4_NTH` presses a drawn
view that carries no text of its own, by class; `_TAP5_CLASS`/`_TAP5_NTH` (or
`_TAP5_TEXT`) is a fifth press, for a flow that needs one), `ANDROIDPAK_DUMP_LAST` saves the frame the run
ended on, and `ANDROIDPAK_LAYOUT_DEBUG=1` prints the tree with each view's
rectangle — how the app's transition out of its tutorial is measured.
`ANDROIDPAK_TRACE=<text>` prints every interpreted method whose class or name
matches in call order *and the frame that called it*, which is what names the
androidx method that decides a behaviour instead of only the one that throws;
`ANDROIDPAK_THEME_DEBUG=1` adds every theme-attribute lookup and every
`TypedArray.getBoolean` with its attribute id, whether the theme supplied it and
the value it answered, `ANDROIDPAK_THEME_SCAN=<hex attr id>` prints every style
in the table that sets one attribute (so a style the chain walks past can be
told apart from one that is not there), and `ANDROIDPAK_THEME_DEBUG` also traces
`apak_styleValue`'s hops. On the real privacy-friendly Sudoku APK that run goes
create → tutorial frame → Skip → its game activity's `setContentView`, which is
where theming became per-screen: `activityTheme()` is cached by the running
activity class, so the game screen is themed by its own manifest declaration
(`0x7f11000b`, a NoActionBar theme) instead of the splash screen's. It then gets past
androidx's vector-drawable setup: a `<vector>` resource is handed out as
`android/graphics/drawable/VectorDrawable` — the type androidx asks for by name —
carrying the pixels its own path data rasterised, its intrinsic size, its bounds
and a `draw(Canvas)` that composites them (`0x7f080056 ->
android/graphics/drawable/VectorDrawable (compat 0, framework 1)`, 44×44), and no
`used a JNI reference after deleting it` line follows it. That check answers
because an object this runtime creates for Java is now owned from creation
(`allocObject` in `src/jnienv.c` starts it with one reference), so a native that
returns an object still holds a live one after its own cleanup, and the return
path makes it a local of the caller as well. Past it the game screen's own `onCreate` runs to
completion with no exception in the run: its `DrawerLayout`, `CoordinatorLayout`,
`AppBarLayout` and `NavigationView` inflate from the app's layout (children the
runtime's inflater attaches get LayoutParams built from the width and height the
layout attributes gave them, which is what the drawer reads `gravity` from) and the
window draws. Then the app plays: `MainActivity` starts `GameActivity`, its
`GameController.loadLevel` builds the `GameCell[][]` it plays, and
`SudokuFieldLayout.onLayout` gives each of its 36 `SudokuCellView` children a
size and a place from `RelativeLayout.LayoutParams` margins, so every cell
paints itself in `onDraw`. Four runtime gaps sat between that `onLayout` and a
pixel — a `LayoutParams` table that held only 64 views for the whole screen,
`View.onLayout(ZIIII)V` wired to the four-argument `layout()` (so the app's own
`super.onLayout(changed, l, t, r, b)` re-laid its board with the `changed` flag
as the left edge), a `RectF` that kept no edges with no
`drawRect(RectF, Paint)` at all, and an `onDraw` canvas with no translation to
the view's position. All four are general and all four are in `src/jnibase.c`;
`docs/ANDROID.md` round sixteen has the log lines and the frame. A real run of
the fixture now ends on the board the app computed — 6x6 regions with two or
more colours each and the board's own grey field, white cells and black grid
lines — and **section 4f of the smoke suite pins it**: the same fixture, the
tutorial's Skip, the menu's own 592x46 button, `GameActivity`, the absence of
`There is no level`/`NullPointerException`/JNI-after-delete/incorrect
configuration, and the captured frame's `ppmcolours --grid 6` regions and the
area of the board's grey field, cell faces and grid lines. Round sixteen also records the run with the `RectF` fix disabled and
the failure text that check prints.

A **list's rows now come from the app's adapter**. In Android a `ListView` is
Java: the framework calls `getCount()` and `getView()` and places what it
returns, which is why a list screen used to draw an empty rectangle here.
`src/jnibase.c` now has `ArrayAdapter`, `BaseAdapter`'s shared members, the
`AdapterView`/`AbsListView`/`ListView` methods and a layout pass that measures
and stacks the returned rows, scrolls them by a drag or the D-pad and runs the
app's `OnItemClickListener` on a tap; an app's own adapter subclass is ordinary
interpreted Java, so its rows are built by its own code.
`tests/smoke/listview_test.c` (a section of `run-smoke.sh`) pins 28 answers with
no runner and no device: an `ArrayAdapter` over a `java.util.List` builds its
rows with their text, `getCount`/`getItemAtPosition`/`performItemClick` answer
from the adapter, a real touch runs the listener for the row under it, a row's
own `Button` keeps its tap, `add` + `notifyDataSetChanged` rebuilds the rows,
`insert(object, index)` lands at that index, `setSelection` before the first
layout still scrolls, a drag scrolls without pressing a row, a C-defined
adapter class is called for each row, and `smoothScrollToPosition` moves the
first visible position. A **real app** proves the same path with nothing built
in C: `tests/smoke/javac/listapp/` is compiled by javac and dx, its `BaseAdapter`
subclass runs from `classes.dex`, every row comes from its `res/layout/row.xml`,
and `javac_list_test.c` reads the drawn pixels (light page, row background, black
glyphs), then taps a row, taps the Button inside a row, drags and presses the
D-pad — 34 checks, and it caught the runtime calling `onClick` instead of
`onItemClick` on a Java listener, which the C test could not. Not yet:
recycling, header/footer rows, divider lines, long-press, Spinner or GridView
rendering, and a drag that starts on a row's button (see `docs/ANDROID.md`,
rounds thirty-four and thirty-five).

The **SoundPool path** has its own check, `tests/smoke/wavmix_test.c`: it
builds the WAV variants a title ships (16-bit mono at 48 kHz, 8-bit stereo at
22.05 kHz, a 24-bit file, a non-WAV), decodes them, and mixes frames itself
with `WAVMIX_NO_THREAD=1` so it owns the clock — level, centring, per-channel
volume, `getRate`, looping, `unload` and `stop` are all checked as numbers,
not by listening. `jniapp_test.c` then loads one of Penguin Dash's own effects
out of its APK and plays it through `SoundPool`'s methods.

Reading assets out of an APK has its own check, `tests/smoke/apkzip_test.c`:
it writes a real zip file whose entries cover every shape RFC 1951 defines —
stored, a fixed-Huffman block, a dynamic-Huffman block, several blocks in one
stream, and an entry far from the start of the archive — then reads them back
through `apkzip` and requires the exact bytes (the test carries a small
deflate encoder so it needs no compressor binary or network). Bad input is
part of the contract: a truncated stream, a corrupt one, an unknown
compression method, a missing entry and a truncated archive must each be a
clean error. Pointed at a real APK it decodes every entry that archive
declares and checks each against its declared size.

The `dlport.c` shim (dlopen on Linux, LoadLibrary on Windows) is what lets
the device sources run two smoke paths on this repo host.

The **real APK** path (`tests/smoke/run-smoke.sh`, section 4f) is the one that
leaves the synthetic fixtures behind: it runs Privacy Friendly Sudoku
(`org.secuso.privacyfriendlysudoku`) through the real runner from a fresh data
directory, and asserts on the app's own output that its tutorial screen starts,
the Skip control is pressed, that handler starts `MainActivity`, the menu control
the layout labels with `android:onClick` is pressed and its handler's toast
appears, the window draws at 1280x720, no drawable is used after its JNI
reference is deleted, and no vector configuration exception is raised. The frame
the runner dumps (`ANDROIDPAK_DUMP_LAST`) is decoded by `ppmcolours.c`, which
prints `colours: N`; the check requires at least three, so a window that
collapses back to one flat colour fails loudly instead of passing as "drawn".

The fixture is not in the repository: put
`org.secuso.privacyfriendlysudoku_101.apk` at
`tmp/apkstore-trial/org.secuso.privacyfriendlysudoku_101.apk` (the suite wipes
`tests/smoke/tmp`, so that is the place for it) or point `ANDROIDRT_SUDOKU_APK`
at it. Without the file the check **fails**, naming that path and the `curl`
line that fetches it — it never skips, because a suite that stays green without
the fixture would be claiming a screen it never saw. The board, the
special-button column and the keypad are all laid out and drawn now (rounds
sixteen and seventeen), and what stood in the way was never a store or a
service but the runtime's own gaps. The board used to be out of reach, and the reason
was never the store: the level store is writable (the app creates its own `levels` schema, inserts rows
through `ContentValues` and reads them back through a cursor) and `enqueueWork`
now runs the app's own path — `JobScheduler` → `JobIntentService` →
`JobServiceEngine.onStartJob` → its `AsyncTask` processor →
`GeneratorService.onHandleWork`, which measures 264 generated levels in 120 s of
app time. That work now runs on a worker thread: `androidrt_jobsPump()` in
`src/jnibase.c` (called from the frame loop in `src/runner.c`) only hands the
queue to `jobWorkerMain`, so the activity keeps drawing and its taps keep
arriving while the generator fills the store. The screens also get the intent
that started them now (`startedIntentNamesThisScreen` compared a dotted class
name with a JNI-form one and never matched), so `GameActivity` reads its own
`gameType`/`gameDifficulty` extras instead of dying with
`IllegalArgumentException: There is no level`. `tests/smoke/manual/sudoku-prefs.py`
writes the app's own saved choice (`lastChosenGameType`, `lastChosenDifficulty`)
into a run's data directory, which is how a run reaches the game screen quickly:
the generator fills the combo the menu asks for first, the menu press finds a
loadable level, and the app starts `GameActivity`. Its `onCreate` then builds the game screen the app's own layout declares
(rounds fifteen to seventeen): the square board it computes from its
`GameCell[][]`, the special-button column, and a keypad built in code whose keys
are 186x224 rectangles and whose numbers it draws with `Canvas.drawText` at
84 px. Section 4f therefore pins the tutorial, the menu, the board's own colours,
the numbers on it (at least 18 000 px of the app's text colour inside the board,
which is the grid lines plus the digits; the grid lines alone are about 4 700),
the press on one of the board's cells (`input: pressing the view of class
"SudokuCellView" #0 at (266,80), its 112x112 rectangle`) and the press on the
keypad's `1` (`input: pressing the view the app labels "1" at (975,136), its
186x224 rectangle`), plus the app's own service started through the job engine
(`onStartJob(1000)`) and its generator writing levels while the window draws
(`Generated: `). With the ConstraintLayout chain removed the keypad measures
0 px wide and the keypad assertion goes red; with the canvas font switched off
the board's numbers go back to the 8x8 white blocks the canvas used to paint and
the digits assertion goes red; with both back the suite is
`939 passed, 0 failed, 0 skipped`. `ppmcolours --grid N` reports how many
colours each region of a captured frame holds, which is how the board is checked
region by region, and `ppmcolours --rect x,y,w,h` reports the same for one
rectangle — how the check below says what the cell a press selected holds.

Section 4g plays one turn of that game and pins the result: the board's own
empty cell is pressed (class and index, `at (490,80), its 112x112 rectangle`),
the keypad's `4` (`at (1161,136), its 186x224 rectangle`), and then the game
screen's hint button (`at (117,359), its 186x134 rectangle`). The frame it ends
on has the cell the press selected painted in the app's own selected colour with
the number the key press wrote inside it (`9256 px` of `00ff00` and `2116 px` of
the text colour inside `[434,24 112x112]`), and the run no longer logs the hint
button's "select a valid field" toast. A dispatcher that sends each touch event
to the view under the finger, instead of only the events of a gesture to the view
that took its DOWN, delivers the tap's UP to the cell as well: the app's
`selectCell` runs twice, deselects on the second call, and both assertions go
red with the frame showing an unselected white cell.

The last three rounds closed what stood between the Skip press and a playable
game screen: round fifteen implemented `java.lang.reflect.Array` and `new-array`
of an array type (the app's `GameCell[][]`), round sixteen gave the board its
geometry and its pixels (`RectF`, `drawRect(RectF, Paint)`, the app's own
`onLayout`, and a LayoutParams table that grows with the screen), and round
seventeen placed the screen's row of three — a ConstraintLayout chain with
weights and a dimension ratio, the keypad's own `LinearLayout.LayoutParams`
constructors, `addView` keeping a child's params, and a subclass of
`LinearLayout` arranging its children like one. `docs/ANDROID.md` rounds fifteen
to seventeen have the measurements and the root causes: there is no
`There is no level` and no `NullPointerException` from
`GameController.loadLevel`/`QQWing`, the captured frame ends on a 672x672 board
with 112 px cells and its own numbers painted in its cells' text colour, and a
press lands on one of those cells and on the keypad's own `1`. Round eighteen
gave `Canvas.drawText` a real glyph: the runtime's framebuffer has no font
library, so text on an app's own canvas used to be one fixed 8x8 white cell per
character — a sudoku board's givens were white blocks on white cells, which is
exactly the blank grid the earlier rounds' frames showed.

A dialog an Android 13-era app builds itself now opens and answers. The Sudoku
title's own `HintConfirmationDialog` — a subclass of `android.app.DialogFragment`
with its own `onAttach` and `onCreateDialog` — used to throw in `onAttach` and be
caught by the app, and the launch log could not say why, because the three-argument
`Log.e(tag, message, Throwable)` was a phantom. `Log`'s `v`/`d`/`i`/`w`/`e` now
write the throwable's class and message after the app's own line, so a caught
failure names itself; and the five runtime gaps behind the dialog are closed —
`android.app.Fragment` has a constructor (a fragment subclass's field initialisers
run), `DialogFragment.show` drives the receiver the app built instead of a second,
unconstructed instance, `getActivity`/`getContext` answer the host, an
`AlertDialog.Builder` with a theme constructs, and a dialog button's click calls
`onClick(DialogInterface, int)` with the button code, so confirming runs the app's
own handler. Section 4h of the smoke suite pins the window, the app's own message,
the confirm press, `onHintDialogPositiveClick` and the dismissal. **Not checked:
no handheld run** — this was measured with the real APK on the host loader.

**Back is Android's now.** A `KEYCODE_BACK` key reaches the activity the way
the window delivers it: the app's own `dispatchKeyEvent` first, then
`Activity.onBackPressed()`, whose default used to be a no-op and now finishes
the screen; a dialog window on top takes Back first — a cancelable one is
cancelled (the app's `OnCancelListener`/`OnDismissListener` run) and
`setCancelable(false)` keeps it — and `isFinishing()` answers whether
`finish()` was asked for. The real Sudoku APK's game screen
runs its own `GameActivity.onBackPressed` → androidx's `OnBackPressedDispatcher`
→ the framework default → a clean `onPause`/`onStop`/`onDestroy`, and with no
seconds bound the run ends by itself at the press. The key is one press (the
DOWN acts, the UP is consumed), `ANDROIDPAK_KEY_BACK_MS` injects it for a
scripted run, `tests/smoke/run-smoke.sh` section 4i pins the chain, and the
services pack's dialog checks pin the cancelable rule. A controller's B is Back
in every map: the native map's `KEYCODE_BUTTON_B` becomes the Back key before
the app sees it (`ANDROIDPAK_KEY_PAD_B_MS` injects it for a scripted run), and
a dialog still takes the key first. `Activity.isDestroyed()` answers false
while the screen is alive and true from `onDestroy` on, as Android does.
Android 13's `OnBackInvokedDispatcher` is real too: an app that opts into
predictive back with `android:enableOnBackInvokedCallback="true"` (in the
manifest's `<application>` or launcher `<activity>`) has its registered
`OnBackInvokedCallback` invoked on Back, highest priority first; without that
opt-in the callbacks are stored but ignored, as Android 13 does, and
`Activity.onBackPressed()` runs instead. It is covered by `jniservices_test`
(Back reaches the callback, priority order, unregister, and fallback). Since
round fifty-seven each owner has its own dispatcher — an `Activity` and a
`Dialog` answer different `OnBackInvokedDispatcher` objects — and a dialog's
registered callback runs before the dialog is cancelled or dismissed.

Round fifty-seven closed the members a fresh corpus pass still reported and
made several existing answers value-correct. `StyleSpan` stores the style its
constructor was given, `Paint.getColor()` returns the colour `setColor` stored
and `setColor(long)` (API 26) stores its low 32 bits, `TextUtils.join` has the
`Object[]` overload, `Bundle(Bundle)` copies every entry, `Handler.postAtFrontOfQueue`,
`PendingIntent.getForegroundService`, `Service.stopSelf`/`stopSelfResult`,
`Window.setEnterTransition`/`setExitTransition`/`setReturnTransition`/
`setReenterTransition`, `View.isFocusable()` (false on a plain view),
`View.getAutofillId()` with a real `android/view/autofill/AutofillId`,
`View.removeOnAttachStateChangeListener`, `ArrayDeque.addAll` and
`AbstractCollection.addAll` are answered. `Arrays.sort(Object[])` now orders
non-String elements by their own `compareTo` (it used to refuse them) and the
range forms `Arrays.sort(Object[], int, int)` and `Arrays.sort(Object[], int,
int, Comparator)` sort in place. New classes: `android/widget/PopupMenu` (its
`getMenu()` answers one stable `Menu`), `android/os/storage/StorageManager`
`getUuidForPath`/`getCacheQuotaBytes`, `ContentResolver.update`/`delete` (0
rows; no provider is attached), `android/database/SQLException`,
`android/content/pm/SigningInfo` and `Signature` with a non-null
`PackageInfo.signingInfo`, `android/content/pm/ComponentInfo`,
`java/lang/Module` and `Class.getModule()`, `java/security/Key`/`PublicKey`/
`PrivateKey` with real `KeyPair.getPublic()`/`getPrivate()` over placeholder
bytes (RSA is not implemented; logged once), and `java/time/LocalDateTime`
with real `MIN`/`MAX` objects and their field getters, `compareTo`,
`isBefore`/`isAfter`, `equals`. Measured with the rebuilt debug loader (5 s per
app): Fossify Notes 1 → 0 unimplemented members, Markor 2 → 0, Audiobook 3 → 0,
LibreTube 4 → 0; KDE Connect closed five members and org.tasks reached 402,324
interpreted calls (98,572 before) before its next gaps; Fossify Music Player
advanced into its `MediaSession` code and Fossify Messages finished with no
uncaught exception. `jniservices_test` pins the new members by value (section
13k; 362 PASS, 0 FAIL, 0 unimplemented members); no handheld run was made.

Round fifty-eight continues with the next members the corpus uncovered.
`android.util.Base64` is real (`encodeToString`, `decode`, `NO_WRAP`/`CRLF`
honoured); the media stack has `AudioAttributes` and its builder, `Equalizer`
(including the void `usePreset` overload), `MediaSession` with `Token`/`Callback`,
`PlaybackState` with its builder, `MediaController` with `TransportControls`, and
`LogSessionId.LOG_SESSION_ID_NONE`. `RemoteCallbackList` keeps a real callback
list. `java.time` gains `Instant` (wall clock, `ofEpochMilli`, `ofEpochSecond`,
ISO UTC text, comparisons), `ZoneId.of`, `ZoneOffset.UTC` and
`LocalDateTime.ofInstant` (UTC wall time; zone rules are not implemented).
`StandardCharsets` answers `UTF_16`/`UTF_16BE`/`UTF_16LE`, `StandardCopyOption`
its three constants, `LogManager.getLogManager` one manager, `CertificateFactory`
an empty certificate, `KeyFactory.generatePublic`/`generatePrivate` the same
placeholder key bytes as `KeyPairGenerator` (RSA is not implemented; logged
once). `Locale(String, String, String)`, `Vector.addElement`/`elementAt`,
`X509EncodedKeySpec`, `Logger.getHandlers`/`setFormatter` are answered too. With
the rebuilt debug loader (5 s per app) every extra Fossify app draws with 0
unimplemented members, KDE Connect draws with 0 (15.6k interpreted calls, up
from 9.7k) and org.tasks draws with 0 framework gaps. `jniservices_test` now has
413 PASS checks (section 13l adds 51 for this round); the apps that still stop
(Markor, Audiobook, LibreTube, Wikipedia) fail on app-level errors, not on
counted framework members. No handheld run was made.

Round fifty-nine fixed a crash that three apps shared: `View.getHandler()`
answered null, so Kotlin coroutines' `HandlerContext` (built from a view's
handler by Compose's Recomposer and the Main dispatcher factory) held a null
`Handler` and its `isDispatchNeeded` threw `getLooper on a null receiver`.
`View.getHandler()` now answers one shared `Handler` on the main looper, and
`ViewConfiguration.getScrollFriction()` answers AOSP's 0.015. With the rebuilt
debug loader (5 s per app), KDE Connect has 0 uncaught exceptions and grew from
15.6k to 35.2k interpreted calls, Wikipedia lost the `getLooper` uncaught
exception but still stops on Compose's `Modifier.then` null receiver and the
SQLite helper callback exception, and org.tasks still draws at 303k interpreted
calls (156k before). `jniservices_test` has 416 PASS checks (section 13m adds 3
for `View.getHandler` and scroll friction). No handheld run was made.

Round sixty fixed default interface methods through a whole superclass chain:
lookup used to ask only the receiver class's own interfaces, so ACRA's
`Collector.getOrder()` (inherited through `BaseReportFieldCollector`) and
Compose's `Modifier.then` were missing. That closes fdroid (12 → 0 unimplemented
members, draws) and is what lets Wikipedia's activity draw (0 unimplemented
members, 38.3k interpreted calls in one run). The round also adds a real
`java.math.BigDecimal` (`valueOf`, arithmetic, comparisons, `stripTrailingZeros`,
`scale`, the constants) and `java.math.RoundingMode`; a silent
`AccessController.checkPermission`; `android.service.media.MediaBrowserService`
registered as an `android.app.Service` subclass with `$Result` and
`$BrowserRoot` (NewPipe's service now resolves `attachBaseContext`/`onCreate`
and draws at 26.9k calls); `Uri.getAuthority`/`getHost` and
`Uri$Builder.encodedAuthority`; and `PackageInfo.firstInstallTime`.
`jniservices_test` has 426 PASS checks (sections 13n and 13o add 8 for default
interface methods, `AccessController.checkPermission`, `Uri` authority/host,
`BigDecimal`, `RoundingMode.FLOOR` and `MediaBrowserService.onCreate`). Open:
the `FrameworkSQLiteOpenHelper` callback exception (`Pre-packaged database has
an invalid schema`), Compose/AndroidX members in KDE Connect, and the app-level
stops in Markor, Audiobook, LibreTube, Kiss and Termux. No handheld run was made.

Round sixty-one adds `java.time.LocalDate` (`of`, `ofEpochDay`/`toEpochDay`,
`parse`, `now`, the getters, `isLeapYear`, `lengthOfMonth`, comparisons,
`plusDays`, `plusMonths`, `atStartOfDay`, `MIN`/`MAX`/`EPOCH`) and
`java.time.LocalTime` (`of`, `parse`, `toString`, getters, comparisons,
`toSecondOfDay`/`ofSecondOfDay`, `plusSeconds`, its constants), and extends
`LocalDateTime` with `of` overloads (including `(LocalDate, LocalTime)`),
`now`, `toLocalDate`, `toLocalTime` and `plusSeconds`/`minusSeconds`. With the
rebuilt debug loader org.tasks has 0 uncaught exceptions and draws at 238k
interpreted calls (the kotlinx-datetime `LocalDate` initialiser failure is
gone), and Wikipedia draws at 39.9k calls. `jniservices_test` has 433 PASS
checks (section 13p adds 7 for the date and time values). No handheld run was
made.

Round sixty-two gives `AbstractCollection`, `AbstractSet`, `AbstractList` and
`AbstractMap` Java's `equals` and `hashCode` bodies (Kotlin's collection
builders inherit from them), stops `kObject` fill rows from shadowing an
ancestor's real method (LinkedHashSet.equals was hidden by Object's), makes
`Collections.sort(List)` use `Comparable.compareTo` instead of `toString`,
and logs the pending exception when a static initialiser fails. With the
rebuilt debug loader Wikipedia passes its Room schema check and draws with 0
uncaught exceptions at 51.3k interpreted calls (1 called member left:
`java.text.Normalizer`); okhttp's `_UtilCommonKt` initialiser succeeds in
Wikipedia and LibreTube; org.tasks draws at 297k calls; KDE Connect and fdroid
still draw cleanly. `jniservices_test` has 440 PASS checks (sections 13q and
13r add 6 collection-equality checks and 1 sort check). No handheld run was
made.

Round sixty-three adds `java.text.Normalizer` (real NFC/NFD for the
Latin-1 Supplement pairs), the `java.time.Month` and `java.time.DayOfWeek`
enums plus `LocalDate.getMonth()`/`getDayOfWeek()`, and the `java.time` bridge
kotlinx-datetime uses: `LocalTime.ofNanoOfDay`/`toNanoOfDay`,
`LocalDateTime.atZone` → `ZonedDateTime` → `toInstant`, `ZoneId.getRules()` with
real `ZoneRules.isFixedOffset`, `ZoneId.normalized()` returning a
`ZoneOffset`, and `Instant.EPOCH/MIN/MAX`. `java.time.format` now has a
pattern `DateTimeFormatter`, `FormatStyle`, `IsoChronology` and
`DateTimeFormatterBuilder.getLocalizedDateTimePattern`; `IntentFilter`
returns ordered actions through `getAction(int)`. The SQL `CREATE TABLE`
parser keeps trailing quote characters in column defaults, so `DEFAULT x''`
stays `x''` in `PRAGMA table_info` and Room's `WorkSpec` schema check passes.
With the debug loader tasks draws with 0 uncaught exceptions at 260k calls
(2 called members left), Wikipedia at 41k calls, fdroid at 130k and Fossify
Notes at 12k all with 0 unimplemented members, and KDE Connect at 35.4k with 0
uncaught. `jniservices_test` has 454 PASS checks (sections 13t and 13u add 10
checks). No handheld run was made.

Round sixty-four fixes the Glide image path SmartTube uses for its thumbnails:
`RandomAccessFile(File, "r")` now resolves the path from the `File` argument
(before, only a String argument worked and the mapped buffer was zero-filled),
and `FilterInputStream.read(byte[])` dispatches to `read(b, 0, len)` on the
subclass so Glide's `RecyclableBufferedInputStream` override runs. SmartTube
now decodes all 48 images in the 42 s run (was 48 ok, 96 failed) and its last
frame shows real video thumbnails. `jniservices_test` has 456 PASS checks
(section 15 adds 2 checks). No handheld run was made.

Round sixty-five closes the Markor RecyclerView and Audiobook Application.onCreate
stops. `RecyclerView.setLayoutManager` now writes the parent into the layout
manager's `mRecyclerView` field (and clears the old one), so `LayoutManager`'s
`getLayoutDirection` and padding helpers have a real parent. `ExecutionException`
now keeps its Throwable cause and inherits `Throwable.getCause()` instead of
overriding it with null. With the debug loader Markor starts `IntroActivity` and
draws 432 frames without the RecyclerView NPE; Audiobook's Application.onCreate
completes and MainActivity draws 307 frames. `jniservices_test` has 466 PASS
checks (section 17 adds 4 checks). No handheld run was made.

Round sixty-six fills in Base64, copy options, logging, Instant, CertificateFactory
and the MediaSession/MediaController stubs. `android.util.Base64` now has real
`encode`/`encodeToString`/`decode` overloads with `DEFAULT`, `NO_PADDING`,
`NO_WRAP`, `CRLF` and `URL_SAFE` handling, including byte-array decoding.
`StandardCopyOption` and `LinkOption` constants answer their enum names.
`Logger.getLogger` and `LogManager.getLogger` share one cached Logger per name,
with `addLogger` and `getLoggerNames` using the same cache. `Instant.now()` uses
the millisecond wall clock, so `toEpochMilli()` is a real value. `CertificateFactory`
keeps its type, reads certificate bytes into `Certificate.getEncoded()`, returns
a list for `generateCertificates`, a `CertPath` for `generateCertPath`, and a
named `AndroidRT` provider. `MediaSession` keeps a stable token and active flag;
its controller carries the same token, returns stable transport/playback-state
objects, and `PlaybackState.Builder` now stores state, position, speed, actions,
buffered position and active queue that its getters return. `jniservices_test`
has 491 PASS checks (section 17b adds 25 checks). No handheld run was made.

Round sixty-seven adds asset descriptors and charset decoding. `AssetManager.open`
and `openFd` read `assets/<name>` from the staged root first, then from the APK
zip; `AssetFileDescriptor` reports its length and returns a stream with the
asset bytes, and a missing asset throws `FileNotFoundException`. This removes
the `DeviceProfileWriter.openStreamFromAssets` null receiver in Markor.
`Charset.newDecoder()` and `CharsetDecoder` support UTF-8, ISO-8859-1, US-ASCII
and UTF-16 decoding with `CodingErrorAction.REPORT/IGNORE/REPLACE`, partial
input underflow, output overflow and `CoderResult`; `ByteBuffer.wrap(byte[])`
shares its Java array and `CharBuffer.wrap(char[],int,int)` has a working
`slice`/`position`/`limit` view. This removes the `onMalformedInput` null
receiver in Audiobook. `jniservices_test` has 502 PASS checks (section 17c adds
11 checks). Markor draws 454 frames without the `DeviceProfileWriter` failure
and reports `BitSet.valueOf` as its next gap; Audiobook draws 406 frames
without the charset failure and reports only `ConditionVariable.block/open`.
No handheld run.

Round sixty-eight closes the largest gaps from fresh corpus logs. `BitSet`
adds `valueOf`/`toByteArray`/`toLongArray`; `AccessibilityNodeInfo` actions
and `ViewPager2.getAccessibilityDelegate` are implemented; `WeekFields`,
`Bundle` int arrays, `AccelerateInterpolator(float)`, `Dialog.requestWindowFeature`,
`EmojiConsistency` and `View.getDisplay` are covered; and `java.util.logging`
`Handler`/`Formatter`/`SimpleFormatter`/`LogRecord` store and format records.
`Deflater` and `DeflaterOutputStream` use the host zlib bridge for deflate
streams and `Deflater` constants. `jniservices_test` has 521 PASS checks
(section 17d adds 19 checks). Gallery, keyboard and Fossify Clock draw 459-467
frames with 0 unimplemented members; Markor draws 452 frames with 0
unimplemented members and 0 exceptions. libretorrent draws 432 frames with 0
unimplemented members, tasks reports only `Intent.parseIntent`, and KDE Connect
reports only `getLocalSavedStateRegistryOwner`. fr.neamar.kiss did not finish
within 8 s, so no report is available. No handheld run.

Round sixty-nine fixes the next null receivers and media gaps. `Display.getMode()`
and `getSupportedModes()` return a real panel `Display$Mode` with its getters,
which removes the music player's `getPhysicalWidth` null receiver.
`android.os.ConditionVariable` implements blocking and opening across threads,
which closes Audiobook's two called members. The media batch adds
`Spatializer.getImmersiveAudioLevel`, `TelephonyManager.getNetworkCountryIso`,
`PlaybackState.CustomAction` and its `Builder` plus `addCustomAction`. SQLite
now answers `SELECT changes()`, `total_changes()` and `last_insert_rowid()` as a
one-row cursor and tracks row counts, which removes Fossify Notes'
`rawQueryWithFactory` failure. `jniservices_test` has 539 PASS checks (section
17e adds 18 checks). The music player draws 447 frames with 0 unimplemented
members, Audiobook draws 328 frames with 0 unimplemented members, and Fossify
Notes draws 452 frames with 0 unimplemented members. No handheld run.

Round seventy closes fresh Tasks and KISS gaps. `Intent.parseIntent` reads the
intent action, data, MIME type, target component and nested extras, and `Intent`
keeps its data and type values. `Resources.parseBundleExtra` stores parsed extra
values in a bundle. `Process.myUserHandle` and
`LauncherApps.getApplicationInfo` answer real objects. `Character.codePointCount`,
`Character.codePointAt`, `CharBuffer.allocate` and `CharBuffer.put(char[])`
cover the KISS text and buffer calls. `jniservices_test` has 554 PASS checks
(section 17f adds 15 checks). Tasks draws 374 frames with 0 unimplemented
members. KISS does not finish within 10 s, so no report is available; its log
passes the new calls and shows `Character.getType(int)` as the next gap. No
handheld run.

Round seventy-one fixes Audiobook's preferences corruption errors.
`FileInputStream` now throws `FileNotFoundException` for a missing or unreadable
file instead of returning an empty stream, so Audiobook falls back to its
missing-file path instead of parsing empty JSON. `ContentResolver` also answers
an empty persisted-URI permission list instead of null. `jniservices_test` has
556 PASS checks (section 17g adds 2 checks). Audiobook draws 340 frames with 0
unimplemented members, no uncaught exceptions and no preferences errors. No
handheld run.

Round seventy-two fixes the DEX VM's overlapping wide moves. Joda's
`DateTimeFormatter.printTo` does `move-wide v2, v1`, and the old copy order
overwrote the source high word before reading it, so both halves became the low
32 bits of the date's millisecond instant. That made Fossify Calendar fail in
`DateTimeFormatter.parseDateTime` with `Invalid format`. All three wide-move
opcodes now copy both halves atomically. `dexvm_test` has 315 PASS checks
(including `overlapWide`), `jniservices_test` has 556, and Calendar draws 401
frames with 0 unimplemented members and no `Invalid format` exception. No
handheld run.

Round seventy-three locks Audiobook's preferences startup guard with a
smoke test. Section 17g now opens a missing `audiobookshelf/preferences.json`
through `FileInputStream(File)` and checks `FileNotFoundException`, and checks
that an existing empty preferences file still opens and reads EOF.
`jniservices_test` has 559 PASS checks (was 556). A 6 s Audiobook rerun on a
fresh data root with the rebuilt loader draws 76 frames with 0 unknown
classes, 0 unimplemented members and no uncaught preferences or JSON error;
a run with an existing valid preferences file also starts cleanly. No handheld
run.

Round seventy-four closes the remaining `Intent.parseIntent` gap in Tasks.
Tasks itself already reports 0 unimplemented members because Round seventy
implemented the method; the gap was that the parser stayed on `<intent>` and
read extras directly instead of advancing to the matching `</intent>` end tag
as Android does. `intent_parse` now loops through pull-parser events and stops
on that end tag, reading nested `<extra>` elements on the way. The fixture APK
adds `res/xml/shortcut.xml`, and section 17f of `jniservices_test.c` checks
its action, target component, nested typed int extra and parser position;
`jniservices_test` has 570 PASS checks (was 559). `apkres_test` and
`layoutinflate_test` also pass. A fresh 8 s Tasks run with the rebuilt loader
draws 401 frames with 468,345 interpreted calls, 0 unknown classes and 0
unimplemented members, with no uncaught or parse error. No handheld run.

Round eighty-two makes AndroidRT default to English, follow JukaHub's interface
language as its locale, reflow Java-app UI after view changes, and support
selectable text and keyboard input. `device.c` resolves the locale from
`ANDROIDPAK_LANG` (set by JukaHub from `uiLanguageCode()`), then
`JUKAHUB_LANG`, then `LC_ALL`/`LANG`, then `en_US`, normalising JukaHub codes
(`pt-BR` → `pt_BR`) for `Locale.getDefault()`, `LocaleList`,
`Configuration`, `AConfiguration`, system properties, Godot and
`resources.arsc` (which now ranks matching locale-qualified type chunks above
the default and falls back when none match). View mutators request a window
layout so `setText`/`setPadding`/`setVisibility` reflow on the next frame;
hint colour and EditText underlines render correctly. An EditText's `getText()`
returns a live `SpannableStringBuilder`-backed `Editable` with TextWatcher
notifications, painted selection/caret, touch cursor and drag selection, and
focus APIs. A focused EditText opens an on-screen keyboard driven by the
controller (d-pad, A, B, X, Y, Start, Select, Shift) or by touch, physical keys
type into it, single-line Enter fires `OnEditorActionListener` (multiline
inserts a newline), and Copy/Cut/Paste use a real `ClipboardManager`/
`ClipData`. `apkres_test` adds a German-localized string chunk;
`layoutinflate_test`, `apkdraw_colour_test` and `jniservices_test` pass, with
sections 17l–17o covering locale, reflow, selection/keyboard rendering, input,
TextWatchers, selectable TextView and clipboard. No handheld run.

The framework surface keeps filling from real APK runs. The startup batch adds
`ApplicationInfo.processName`, `AbstractList.modCount`, `LinearLayout`
`gravity`, `RelativeLayout.LayoutParams.removeRule/getRule`, `OutputStream`
byte-array writes, `TypedValue.complexToFloat`, the `Log.*(String, Throwable)`
overloads, `Os.getenv`, `WebView.setWebContentsDebuggingEnabled`, a real WebView
user agent, `ConnectivityManager.getNetworkInfo(Network)`,
`TextUtils.join/split`, `TreeMap.descendingKeySet`, `TextView` auto-size
getters/setters, `Field` primitive getters, `PackageManager.ResolveInfoFlags`,
`Configuration.setLocale`, `BlendMode`, `Notification.AUDIO_ATTRIBUTES_DEFAULT`,
`Settings.System` URI constants, `Bitmap.CompressFormat.WEBP_LOSSY`,
`JSONArray(Collection)`, `File.createTempFile`, `Context.getFileStreamPath`,
`ActivityManager.isUserAMonkey` as a static method, and the missing SQLite
exception classes. The next batch adds `OsConstants` fields and values,
`File.toPath`, full `GestureDetector`/`ScaleGestureDetector` touch settings,
`StringBuilder.setCharAt`, `Paint.measureText(CharSequence,int,int)`,
`StyleSpan`, `Notification.BigTextStyle`, `PackageInfo.lastUpdateTime`, and a
basic `TextToSpeech` that calls `OnInitListener.onInit(SUCCESS)`. On the host
loader Termux and Notes now report 0 unimplemented members; AnkiDroid reports
only its app-specific collectors and `createConfigurationContext` override.
A further batch adds `Resources.updateConfiguration`, `SpannableString` span
methods, `ConnectivityManager` default/network callbacks, `FileDescriptor`
fields, `ContentResolver` query stubs, `NetworkRequest.Builder`,
`NotificationManager.getNotificationChannel`, `TelephonyManager` basics,
`Paint.setColorFilter(ColorFilter)` returning the filter, and the `Class.get`
String overload. Aegis and VLC now report 0 unimplemented members on the host
loader. Another batch adds `ApplicationInfo.uid`, `Bundle.EMPTY`/`Uri.EMPTY`,
`MediaStore.canManageMedia`, `MediaStore$Audio$Artists/Albums/Genres/Playlists`
URI fields and `ContentResolver` observer registration, `SparseBooleanArray.append`,
a real `ByteBuffer.asShortBuffer()` view, `ExecutionException`,
`TextUtils$TruncateAt.MARQUEE`, `NotificationChannelGroup`/`NotificationChannel`
getters, `NotificationManager.deleteNotificationChannel`, `Process.isIsolated`,
`URLDecoder.decode`, `AccountManager.get`, `View.getHandler`, ShortcutInfo
builder methods, and `File.isHidden`. On the host loader Gallery, Music Player,
and Wikipedia now report 0 unimplemented members.

**A dialog's listeners run.** `Dialog.setOnShowListener` fires once the window
is up (from `Dialog.show()` and `AlertDialog.Builder.show()`), and
`AlertDialog.Builder.setOnCancelListener`/`setOnDismissListener` exist and reach
the dialog `create()` builds; `setPositiveButton("OK", listener)` keeps its
listener too. The compiled app in the smoke suite proves the order — show, then
cancel, then dismiss — and presses the string-labelled OK.

A Java app's object references now have one owner each, and the owner releases
them. Every object a call or a field read hands back gets a JNI local only when
a *native method* asked for it (a game's own JNI code owns that local, exactly as
JNI says); when the DEX interpreter or the runtime's own C asked, the reference
goes into the interpreter's zone, which the runner drains at every drawn frame,
once before exit, and after each posted callback (`apak_jniPump`), in every env
the runtime created. Both decisions live in `localRef` in `src/jnienv.c`; the
interpreter marks itself with `apak_jniInterpEnter`/`Leave` around its only two
JNI gateways (`callJava`, `fieldRead` in `src/dexvm.c`), and `ffiCall` marks a
native's frame. A drain releases only the one reference the runtime added, so an
object the app stored in a field, a static or an array keeps its own reference
and stays alive — the drain can never destroy an object. Measured on the Sudoku
launch, which used to hold 12 000 000+ locals at 30 s and grow linearly: its
reference peak is now 62 043 at 15 s, 47 348 at 30 s and 141 942 at 60 s, with
0 native-frame locals, and the run ends with
`interpreter references peaked at … and were released at frame boundaries (… released in all)`.
The peak follows one frame's work (47 000-190 000 across runs), not the run
length, while the released total grows with run time (3.9M at 15 s, 16.3M at
60 s). The suite's own 30 s turn (board, keypad, hint, dialog) peaks at 187 702
with 10 127 393 released. Section 4g of the smoke suite requires that peak line, no
`a thread holds … local references` warning, a peak below 1 000 000 and more
than five times the peak released over the run.

## Build

```sh
CROSS=aarch64-linux-gnu- ./build-tsp.sh            # distro cross-gcc
# or
SDK_ROOT=/opt/sdk-tg5050 ./build-tsp.sh            # TG5050 SDK toolchain
# or, on an aarch64 machine, its own gcc (what CI does)
./build-tsp.sh
ANDROIDRT_OUT=/mnt/SDCARD/Apps/AndroidRT ./build-tsp.sh   # straight to card
ANDROIDRT_VERSION=v1.2 ./build-tsp.sh              # what `loader --version` prints (default "dev")
```

A cross gcc from a current distribution links against its own, newer glibc
(2.34 and later version `pthread_create` and friends), and such a loader does
not start on the Smart Pro's glibc 2.33. The release package therefore comes
from an Ubuntu 20.04 arm64 root; to make the same package locally, run
`sh ../native/build-runtimes.sh androidrt` on an aarch64 machine with glibc 2.31 or
older (a 20.04 arm64 container works). It writes
`../native/bin/JukaHub-AndroidRT-linux-arm64.zip`, which `release.sh` and
`package-sdcard.sh` then put into the TrimUI archives.

Host-side sanity (this is Windows here; `run-smoke.sh` above also cross-builds
the runner natively with no cross toolchain):

```sh
bash tests/smoke/fetch-toolchain.sh   # once: android.jar + aapt2 + dx into tmp/toolchain
bash tests/smoke/run-smoke.sh         # host lifecycle check; exit 0 with no skips, 2 when a corpus APK is absent
```

`ndk-check.sh` is the Android-toolchain proof for the same target: with
`ANDROID_NDK_HOME` set, it compiles every runtime source with the NDK's own
clang and sysroot and links `aarch64` and `x86_64` (API 28) twice — as the
executable, and as `libandroidrt.so` the way an APK's `jniLibs` carries native
code — then audits the shared object's type, soname, `NEEDED` set and
undefined symbols. It exits non-zero on any diagnostic or on an undefined
symbol outside bionic's app-process libraries. The shipped artifact is still
the glibc `loader` above: AndroidRT is a glibc program, and the repository has
no Gradle project or APK.

`fetch-toolchain.sh` downloads Google's own platform package (`platform-35_r02.zip`
for `android.jar`), build-tools 34 (`aapt2/aapt2`) and build-tools 30.0.3
(`lib/dx.jar`, the last package that still ships dx) into `tmp/toolchain/` —
git-ignored, nothing installed system-wide — which is exactly where
`run-smoke.sh` already probes (`$JUKAHUB_ROOT/tmp/toolchain/android.jar`,
`aapt2/aapt2`, `dalvik-dx.jar`; `ANDROIDRT_ANDROID_JAR`, `ANDROIDRT_AAPT2` and
`ANDROIDRT_DX_JAR` override each). With them in place the two compiled-app
fixtures stop being absent optional fixtures and run: a javac + dx DEX probe,
and the compiled app whose XML screen, permission callback and click are
checked. Verified on this Windows host through WSL Ubuntu 24.04 (a JDK, gcc,
readelf and python3, and a network to dl.google.com).

## What works vs. what is next

| Piece | Status |
|---|---|
| Runtime directory contract, launch.sh env, ANDROIDPAK handoff | **Done** (`player/androidpak.go`); its Go tests were retired in the November 2026 suite cut — the smoke suite drives the env contract end to end. |
| A prebuilt runtime in every release (AND-14) | **Wired, first CI run pending.** The helper job builds and checks it on arm64 (glibc 2.31), the TrimUI archives carry `androidrt/`, the release attaches `JukaHub-AndroidRT-linux-arm64.zip`; *unproven until that job has run green once*. |
| Lifecycle bridge (`ANativeActivity` struct layout, callback order) | **Done** — a lifecycle callback that never returns no longer strands the process: a helper thread wakes after 2 s, creates and delivers the surface if it does not exist yet, and takes over the ~60 Hz redraw tick and the Java callback pump until the main loop starts or the app exits (below 2 s it does nothing, so ordinary titles keep the plain order). **Done** — the runner classifies the manifest's activity through the APK's own DEX before it starts anything: `GameActivity`, `NativeActivity`, SDL2's `SDLActivity` and SDL 1.2's `nativeInit` shell are driven (the last two through `src/sdlrun.c`), a framework `Activity` with nothing native in its superclass chain goes to the DEX interpreter's startup tier below instead of idling, and is refused by name (exit status 3, one line saying why) only when its class is not in the APK's DEX or `ANDROIDPAK_JAVA=off`. **Done** — covered by the host smoke test (`tests/smoke/run-smoke.sh`, exit 0) and exercised through Penguin Dash's NativeActivity on the Smart Pro. Returning from its native game thread now ends the run; B backed out to JukaHub with exit status 0 on the device. The runner also delivers `onNativeWindowRedrawNeeded` at the display rate while the window is up and focused (what the framework's VSYNC does), which is where a NativeActivity app that draws on that callback — Slint's window adapter, so Cedinia — takes its frames. |
| `liblog.so` | **Done.** Full `__android_log_*` surface to stderr. |
| `libandroid.so` | **Subset.** Window, looper, `AConfiguration` and the asset API. `AAssetManager_open`/`AAsset_read` serve any entry the APK holds — `assets/` and `res/` alike, stored or DEFLATE-compressed — decoded by `src/inflate.c` (the runtime's own RFC 1951 decoder, so no zlib on the device and nothing extracted to disk first); a stored entry is read in place, a deflated one has its compressed bytes read once and decoded through a 32 KiB window, so the uncompressed entry never sits in memory whole. `AAsset_openFileDescriptor` hands out the APK's descriptor and the entry's offset for stored assets, exactly like Android; a corrupt or unsupported entry is a clean error, not a short buffer. Penguin Dash's native window rendered visible frames on the Smart Pro, and its own effect is now opened and played out of its APK by the host tests. Other games may need more Android APIs. |
| `libOpenSLES.so` | **Audio path done.** `slCreateEngine` → `CreateAudioPlayer` (S16 1/2-ch BufferQueue → OutputMix) → `Enqueue`/`SetPlayState` streams PCM through ALSA `default` (`snd_pcm_*` via `dlopen("libasound.so.2")`); missing libasound degrades to silence at real-time pacing instead of failing. Per-buffer callbacks fire from the worker, `Destroy` from inside a callback is safe, and unknown interfaces answer `SL_RESULT_FEATURE_UNSUPPORTED` with the real UUID table. Android's own extensions are handled too: `SL_DATALOCATOR_ANDROIDSIMPLEBUFFERQUEUE` with `SL_ANDROID_DATAFORMAT_PCM_EX` (16-bit or float32 — what oboe, cpal and SDL create) and `SL_IID_ANDROIDCONFIGURATION` (values stored and read back, the Java-proxy pair refused). A player's PCM goes into the mixer's pushed-PCM feed rather than a second device, so audio an app decoded itself and a sample the runtime decoded share one 48 kHz stereo sink; the feed's 64 ms ring is the back-pressure that keeps the player's callback and `GetPosition` in step with playback. Proven by the host audio probe and by `tests/smoke/gbaudio_test.c` on a real title's asset; *unproven with real device sound on the A133P*. |
| `libaaudio.so` | **Audio path done.** AAudio (API 26+), which SDL2 2.0.22+, oboe, cpal and miniaudio probe before OpenSL ES: `AAudio_createStreamBuilder` → setters → `openStream`, a data callback per burst or the app's own `AAudioStream_write`, `AAudioStream_read` (a real capture request answers `AAUDIO_ERROR_UNIMPLEMENTED`; the entry point has to exist because SDL2's `aaudio` driver resolves every symbol at open time and otherwise fails an output-only stream, `Couldn't load AAUDIO function AAudioStream_read`), `requestStart`/`requestPause`/`requestStop`/`requestFlush`, `waitForStateChange`, `getFramesWritten`/`getFramesRead`/`getTimestamp`, and `close` (safe from inside the data callback). S16 and float32 land in the mixer's pushed-PCM feed — the same 48 kHz stereo sink the OpenSL ES player and decoded samples use, so there is no second device — and rates outside 8–48 kHz answer `AAUDIO_ERROR_INVALID_RATE` while capture answers `AAUDIO_ERROR_UNIMPLEMENTED` instead of pretending. The loader maps `libaaudio.so` to the runner, so a title that links it loads and a title that probes with `dlopen` finds it. Smoke: `tests/smoke/aaudio_test.c`. |
| Java/Kotlin bytecode (Tier 2, experimental) | **Startup runs; the interpreter's own fixture completes** (29 interpreted calls, 2,596 bytecode operations, 0 unimplemented members, `SUCCESS: every DEX interpreter check passed`), a DEX that javac + dx produced runs the same way (a loop, a 64-bit long, a long shift, sign extension and caught exceptions, read back through JNI), and a javac + dx **app** goes onscreen from its own resources: aapt2 compiles its `res/layout/main.xml` and `res/values/strings.xml` into binary XML plus `resources.arsc`, its launcher Activity resolved from the manifest's MAIN/LAUNCHER intent filter runs onCreate → onStart → onResume, `setContentView(R.layout.main)` inflates the XML tree (a `LinearLayout` with a `TextView` whose text is `@string/greeting`, a `Button`, and a custom View counting the frames), the TextView's 200x8 size comes from a real measure+layout pass, a view's `style="@style/..."` (its `Headline` inheriting `Base`, so the parent chain gives 120dp x 24dp, with its own `textColor`/`textSize`, and an element that sets its own size over the same style) is applied, the activity's own theme (the manifest's `<activity android:theme="@style/AppTheme">`) feeds the widgets after the element and its style: `?attr/panelWidth`/`?attr/accentColor` resolve through the theme's items, a view with no colour takes the theme's `android:textColor`, and an element's own colour still wins, a theme whose `parent` is a framework style (`@android:style/Theme.Holo.Light`, and `Theme.Material.Light`/`Theme.Material` on a device that has them) takes its unset items from the runtime's framework table (`?android:attr/textColorPrimary` = `0xFF000000`, `?android:attr/listPreferredItemHeight` = 64dp) while the element's own value still wins, a style whose `parent` is a framework style too (`FrameworkParent`, `parent="@android:style/Theme.Holo.Light"`) takes its `android:textColor` (`0xFF000000`) ahead of the theme, a widget with no colour anywhere (`PlainTheme`, `parent=""`) takes its class's default style — a Button `Widget.Button`'s top-level `#FF000000`, a TextView `Widget.TextView`'s `textAppearance` → `TextAppearance.Small`'s 14sp and `?textColorSecondary` (`#8A000000`), an EditText `Widget.EditText`'s `?editTextColor` → the platform default `#FF000000`, with the mapping generic (TextView/Button/EditText/CheckBox/RadioButton/ToggleButton/ProgressBar/SeekBar/Switch) while the theme still beats it (`tapColor = 0xFFFF00FF`), and a real injected touch at the Button's centre runs its `OnClickListener` — lifecycle, the ids `findViewById` found, the text, the dimensions, the style's colour and size (`getCurrentTextColor`, `getTextSize`), the frame count and the click count are all read back through JNI (aapt2's qualified `res/layout-v1/main.xml` beside its empty default copy is why a table now keeps every configuration of a type). `src/dexvm.c` parses the APK's `classes*.dex` and interprets the launcher activity's bytecode in the JNI object model: fields, virtual/direct/static calls, arrays, exceptions, static initialisers, `System.loadLibrary` (loaded from the stage, so the library's `Java_*` natives resolve) and the `onCreate`/`onResume`/`onPause`/`onStop`/`onDestroy` lifecycle. The runner takes this path only when the activity has no native entry and its class is in the DEX (`ANDROIDPAK_JAVA=off` disables it); an app that has not put its own View tree on screen is stopped after `ANDROIDPAK_JAVA_SECONDS` (default 10, `0` waits), while an app that draws keeps running until `finish()` and only an explicit `ANDROIDPAK_JAVA_SECONDS` bounds it. Limits: no Leanback layer, and only part of the framework's view surface. An app's own `resources.arsc` now answers `Resources.getString`, `getText` and `getStringArray` (the array reader had been mis-reading a complex entry's header, so every `string-array` was null), `Activity.getActionBar()` returns a real bar whose custom view is inflated and whose titles are no-ops, `View.getViewTreeObserver()` returns a real observer, and `Uri.fromFile`, `Typeface.create`, `Activity.setTheme`, the `View` listener setters and the `SimpleOnGestureListener`/`SimpleOnScaleGestureListener` adapters an app subclasses all answer; an app that needs something outside that surface still stops at the missing class; an `invoke-custom` call site is executed when its bootstrap is `StringConcatFactory` (the recipe and `makeConcat` forms both) or `LambdaMetafactory.metafactory` — a lambda or method reference becomes a real function object with its captured values that forwards to the implementation (a static target, a captured argument, a captured or SAM-supplied receiver, with reference/primitive adaptation and boxing) — while `altMetafactory`'s marker form, a constructor implementation handle and `invoke-polymorphic` (MethodHandles) stay a catchable `UnsupportedOperationException`; classes defined at run time stay phantoms; Java threads are not scheduled (`Thread.start` is absent) and reflection is partial. The store offers a Java-only APK from **Your APKs** as **Java app — try it (experimental)**, writes its profile with an empty `mainLib`/`javaOnly: true`, and passes a helper library separately so a Java SDL shell keeps its native start and `System.loadLibrary` resolves in `lib/<abi>`. The proof that this is more than a fixture: the F-Droid **Editor** APK (`org.billthefarmer.editor` 1.98, pure Java, no native libraries, 319 classes) is analyzed and added by the store itself, launched by the normal AndroidPak launcher (`launchGameProfile`), and draws its own window at 1280x720, at 60 fps (`ANDROIDPAK_JAVA_FPS`, 0 for no cap; `ANDROIDPAK_JAVA_WINDOW=windowed` opens an ordinary window on a desktop and `off` draws with no window at all), for the whole 35 s it was given — `TestApkStoreRealEditorLaunchPastStartupBound`, opt-in through `JUKAHUB_REAL_APK` and `JUKAHUB_ANDROIDRT_TEST_LOADER`, and that launch is what fixed the array reader, the action bar, the tree observer, `Uri.fromFile` and the listener adapters above. A failure inside a framework call now also logs the calls that led to it (`the calls that led here: …`), which is how each of those was found. Host test: `tests/smoke/dexvm_test.c` against a real DEX fixture (311 checks: the startup code's own `System.out`/`System.err` printing through the log, `Integer`/`Long`/`Double`/`Float`/`Boolean`/`Character` parse and format with Java's exact `parseInt` rules (a radix honoured, whitespace and overflow refused), `String`'s trim/split/replace/case/compare/repeat/indexOf, `java.util.Arrays`' `toString`/`fill`/`copyOf`/`copyOfRange`/`equals`/`sort` (Java's float order, `String[]` by compareTo), and a caught `NumberFormatException`/`ArrayIndexOutOfBoundsException`/`NullPointerException`, `Math` on Java's edge cases (abs/min/max for int/long/float/double with `MIN_VALUE` overflowing back to itself and negative zero kept, floor/ceil/round with ties and saturation, sqrt/pow, the trigonometry, floorDiv/floorMod, `PI`/`E`), a seeded `java.util.Random` on Java's own 48-bit LCG sequence (a reseed replays it, `setSeed` restarts it, nextInt(bound)/nextLong/nextDouble/nextFloat/nextBoolean follow), `java.util.Date` (`getTime`/`setTime`, the clock, Java's `toString` shape), `android.os.Bundle`/`android.content.Intent` extras for String/int/long/boolean/float/double/`String[]` with `getString(name, default)`, `containsKey`, `hasExtra`/`getExtras` and a `Serializable` it cannot carry as a catchable, logged-once refusal, alongside real `StringBuilder`/`ArrayList`/`HashMap` use (put/get/remove, a null key, boxed and String keys, keySet/entrySet iteration, a lookup past the 16-entry resize), String's text helpers (split on a literal or a regular-expression separator, replace, concat, compareTo, lastIndexOf, indexOf, toCharArray), `java.util.regex` over the runtime's own engine (`src/jregex.c`: `Pattern.compile` with flags, `matcher`, `find`/`matches`/`lookingAt`, `group`/`groupCount`/`start`/`end`, `reset`, `split`, `replaceAll`/`replaceFirst`, `quote`/`quoteReplacement`, with a step budget that answers instead of hanging; Java's property classes `\\p{...}`/`\\P{...}` too — the POSIX classes as US-ASCII, the general categories, `IsAlphabetic`/`IsWhite_Space`, `javaLowerCase`, and the scripts `IsLatin`/`sc=Greek` and blocks `InGreek_and_Coptic` — where lookbehind, named groups and an unknown property name stay refused by name) and the boxed parse/format helpers (`Integer.valueOf(String)`, `Integer.toHexString`, `Long.valueOf(String)`, `Long.toString`, `Boolean.toString`), D8-shaped `invoke-custom` concat call sites — a recipe with an argument and a constant, and `makeConcat` — `LambdaMetafactory` call sites that build real function objects (a no-capture static lambda, a captured-argument lambda stored in a field and invoked twice, that object passed to another method, a captured receiver's instance method called through the interface, and `String::length` as a boxed `Function`), a refused `altMetafactory` call site the fixture's own handler catches, and a real `java.util.HashSet` add/size/contains/duplicate/remove/isEmpty/boxed-equality/iterator/clear/exhaustion, with `HashSet(Collection)`, `addAll`/`removeAll`/`retainAll`/`containsAll`/`toArray` on both the set and the list (plus `ArrayList(Collection)`, `lastIndexOf` and `addAll(index, collection)`), each walking the source through its own `iterator()`, and `HashMap(Map)`/`putAll`/`getOrDefault`/`putIfAbsent` copying through the source map's own `entrySet()`), `java.lang.System` (the two clocks, `arraycopy` for object and primitive arrays with `ArrayStoreException` for a type mismatch, `getenv(name)` and `getenv()` as a `Map`, `getProperty`, `identityHashCode`), `StringBuilder`/`StringBuffer` (`append` chaining that returns the receiver, `insert`/`deleteCharAt`/`substring`/`indexOf`/`setLength`/`reverse`, Java's `3.0`/`1.0E10` float text), `String.format` (`%s %S %d %x %X %f %c %b %B %n %%` with `-`/`0`/`+`/space/`,` flags, width and precision, the `(Locale, …)` overload, and a catchable `java.util.UnknownFormatConversionException` for anything else), `ArrayList.add(int, E)` with Java's `[a, b, c]` text and an iterator `remove`, `HashMap`'s tombstoned removal with Java's `{a=1}`/`[a]`/`[a=1]` text, and `equals`/`hashCode`/`toString` on the boxed types agreeing with Java (an `Integer` never equals a `Long`), plus the runner's end-to-end Java launch in `run-smoke.sh`. `player/apkstore_launch_test.go` now builds the host runner and a native fixture library from source (WSL on Windows; local `cc` on Linux), adds the repository Java fixture through the store, reads the profile back, launches it through `launchGameProfile`, and checks the observed staged `libdir=.../lib/arm64-v8a`; `TestApkStoreNativeProfileLaunchesRealChild` launches a store-created native profile and reads the child's own `NATIVE_FIXTURE mainlib=lib/arm64-v8a/libfixture.so` and staged-root lines. The Shattered Pixel Dungeon 4.0.3 run remains opt-in (`JUKAHUB_REAL_APK` plus `JUKAHUB_ANDROIDRT_TEST_LOADER`) and still checks the exact `Pattern.compile` stop, 24/236 counts and exit 1. |
| `ListView` and its adapter | **Rows from the app's adapter** (`src/jnibase.c`): `ArrayAdapter` over a `java.util.List` (an app's row layout, or the framework's simple row for `android.R.layout.*`), `BaseAdapter`'s members, `AdapterView`/`AbsListView`/`ListView` (listener, count, item lookup, selection, scroll position), the measure/layout pass that stacks the rows, a drag or the D-pad to scroll, and the `OnItemClickListener` for a tap. An app's own adapter subclass runs through the DEX interpreter; the compiled-app fixture `tests/smoke/javac/listapp/` proves it with a `BaseAdapter` from `classes.dex`, XML rows, the light theme, a row tap, a Button inside a row, a drag and a D-pad key (34 checks), and `tests/smoke/listview_test.c` has 28. No recycling, header rows, divider lines, long-press or Spinner/GridView rendering yet — `docs/ANDROID.md` rounds thirty-four and thirty-five. |
| Loading bionic-linked game `.so` files | **Own loader** (`src/bionicld.c`, `src/elfdyn.c`): versioned `@LIBC` imports bound through the compat resolver; missing functions become named traps (`ANDROIDPAK_MISSING=trap|zero|strict`), `loader --scan lib.so` lists them. |
| Java side (JNI) | **Shipped** (`src/jni.h`, `src/jnienv.c`, `src/jnibase.c`): JNI 1.6 tables over a C object model, manifest + DEX class index (`src/apkmeta.c`), `JNI_OnLoad` in dependency order, `RegisterNatives`, once-per-name log of everything unimplemented and an exit report in the order the game asked (JukaHub's failure toast names its first entry). Class packs: Minecraft (`src/jnipack_minecraft.c`). `instanceof` answers Java's way over the runtime's own classes: each class carries the interfaces it really implements (`kBaseIfaces`, attached by `apak_jniDefineBaseIfaces`), so a `HashSet` is a `Set`, a `Collection` and an `Iterable`, a `HashMap` a `Map` and not a `Set`, an `ArrayList` a `List`/`RandomAccess`/`Serializable`, a `LinkedList` a `Deque` and a `Queue`, a `TreeSet` a `NavigableSet` through `SortedSet`, and a `String` a `CharSequence` — plus the framework's own interfaces: a `Bundle`/`Intent`/`Bitmap`/`Rect`/`Uri` is an `android.os.Parcelable` (and `Bundle`/`Intent` `Cloneable`), a map entry from `entrySet()` or its iterator is a `java.util.Map$Entry` (through `AbstractMap.SimpleEntry`), an iterator is a `java.util.Iterator`, a stream an app closes is `Closeable`/`Flushable`/`Appendable`, and `java.io.File` is `Comparable`/`Serializable`. `android.os.Parcel` is deliberately not a `Parcelable` — Java's `Parcel` parcels other objects, nothing parcels it — and every unrelated test still answers false; the same list answers the DEX's `instance-of` and `check-cast` (`tests/smoke/typeassign_test.c`, 90 checks). A modern (Android 13-era) AppCompat APK is what the start-up is measured against now: `fill-array-data` continues at the instruction after it, which is where dx leaves the payload at the end of the method (`mkdex.py` lays one out that way and `dexvm_test.c` reads its fourth element back), and the members such an activity asks for exist - a real `TypedArray` from `obtainStyledAttributes` whose items resolve through the app's style chain and the framework theme it ends in, so `hasValue()` and every getter answer the value the theme declares (`Resources$Theme` with `newTheme`/`setTo`/`applyStyle`/`resolveAttribute`, `TypedValue`'s `TYPE_*` codes, and the theme the app applied through `ContextThemeWrapper` as the starting point; `ANDROIDPAK_THEME_DEBUG=1` prints the chain it walked), `ComponentName` and `Context.getComponentName()`, `PackageManager.getActivityInfo`, `Locale.forLanguageTag`, `LocaleList(Locale[])`, `Collections.singleton`, `ArrayDeque.remove(Object)`, `HashMap$View.removeAll`, `LinkedHashMap(int, float, boolean)`, `LayoutInflater`'s factory, `Window.getCallback()` and the framework `FragmentManager`. `java/util/Locale` was registered three times with an empty table winning, so it had no methods at all; all three rows carry the real table. Measured on F-Droid's privacyfriendlysudoku 101: 1071 -> 1882 -> 2061 interpreted calls; the androidx `Theme.AppCompat` abort is gone (the resource table's type-chunk array was capped at 128 and that APK has 187, which hid its whole style table), the decor cast is gone too (an inflated view is the class its tag declares, so `DecorContentParent` answers from the DEX's class_def), and it now stops on androidx asking the **Window** for `android.R.id.content` — the runtime has no decor view hierarchy, which is the next gap and is architectural; 1 called miss remains (`TutorialActivity.getTitle()`, a screen whose class the JNI table resolves apart from the DEX index). An explicit `startActivity` naming another screen of the app runs that screen (`onCreate`, its own window/decor/theme, the intent and its extras as `getIntent()`); one screen runs at a time. `ImageView.ScaleType.values()` answers the eight constants in ordinal order, the same objects the static fields and `valueOf` answer. The services an app asks for at startup: `getSystemService` answers connectivity (+NetworkInfo), power (+wake lock), vibrator, battery and display, with `Context`'s `*_SERVICE` constants holding the names it answers, and `android.os.Environment` gives the folders an app saves into. `AudioManager.getDevices` lists the handheld's speaker and microphone as `android.media.AudioDeviceInfo` objects (type, sample rates, channel counts, encoding), which an audio backend enumerates before it opens a stream; `InputDevice.getDevice` answers `null` for an id the handheld does not have, as Android does. An XML layout that is `<merge>`-rooted inflates into the root the caller supplies (`inflate(layout, root, true)` answers that root) and keeps `android:id` on a child even when its class is missing; the window carries a real `android.widget.Toolbar` as its action bar beside the app's screen (`android.R.id.content`), and `Resources.getIdentifier` answers the framework's `android` ids (`content`, `action_bar`, `home`) as well as the APK's own. A selection is stacked the way Android lays it out: `FrameLayout`, `ScrollView`, `ViewSwitcher`, `RelativeLayout` and the window's own frame put every child in the parent's box (`layout_gravity` moves one that does not fill it), a `ViewSwitcher` measures and draws only the child it shows, and a view with no size draws nothing — laying the Notes editor's switcher children out in a row had left it with no width at all. `android:background` and `android:src` are drawables, and those are decoded too (`src/apkpng.c` for a PNG, on `inflate.c`, and `src/apkdraw.c` for `<shape>`, `<selector>`, `<layer-list>`, `<ripple>`, `<bitmap>`, `<inset>` and `<vector>`), composited by alpha into the same software framebuffer; the theme's `android:windowBackground` (`apak_styleValue` in `src/apkres.c` follows the style parent chain, with the framework's own theme defaults) paints the window before the app's views, which is where an app's page colour comes from. A view draws at its own alpha — `android:alpha`, `setAlpha`/`getAlpha`, clamped to 0..1 as Android clamps it, compositing its background, picture and text with what is behind it and multiplying down to its children — and an `ImageView` places and scales its picture by its `scaleType`, from the layout's `android:scaleType` or from `setScaleType`/`getScaleType` over all eight `ImageView.ScaleType` constants (`fitXY`, `fitStart`, `fitCenter`, `fitEnd`, `center`, `centerCrop`, `centerInside`, `matrix`), an unknown one being named once and the previous one kept. `Context.getSharedPreferences` is a real store: typed getters, `contains`, `edit()` with `put*`/`remove`/`clear`/`commit`/`apply`, one instance per name, and Android's own `shared_prefs/<name>.xml` written atomically (temp file, fsync, rename) under the app's data folder, so settings survive a run — `commit()` writes before it returns, `apply()` merges at once and queues the file to one background writer whose writes are flushed at exit; a path-looking name is refused (spaces are allowed), an oversized or unreadable file is never overwritten, a commit with nothing staged does not rewrite the card, change listeners say in the log that they cannot run, and `getAll()` answers a real `java.util.HashMap`: every key with its value in the type it was stored with (a String, a boxed Integer/Long/Float/Boolean, or a `Set<String>`), whether it was loaded from the file or staged by an `apply()` in this process. A `Set<String>` is a real value in both directions: `putStringSet`/`getStringSet` store it as Android's own `<set>` of sorted `<string>`s, a null set removes the key, and the set survives a restart (`tests/smoke/jniservices_test.c`). An XML layout written for a library is inflated as the framework widget that library wraps — `AppCompatTextView`, `SwitchCompat`, `MaterialButton`, `TextInputLayout`, `MaterialCardView` and the rest (`viewAliasClass` in `src/jnibase.c`) — so a modern app's screen is its own text and widgets rather than the placeholder an unknown class becomes. A title can also carry its own Java inside its native library as a DEX and load it at run time: `dalvik.system.InMemoryDexClassLoader` and the `DexClassLoader` fallback exist on `dalvik/system/BaseDexClassLoader`, `Class.forName(name, false, loader)` consults the app's loader (a default-package `.Name` is `Name`), and the classes they resolve are phantoms whose members answer defaults — except the three a caller dereferences, `get_safe_area`/`get_view_rect` (a `Rect`: no insets, the panel the runtime presents) and `get_clipboard` (an empty `String`). `org.json` is real too: `JSONObject`/`JSONArray` parse a reply, a saved file or a settings blob (objects, arrays, strings with their escapes, `true`/`false`/`null`, and numbers as `Integer`/`Long`/`Double`), `get*` throw Android's `JSONException` for a missing key or a value of the wrong type while `opt*` answer their default, `put`/`remove` store and remove (an explicit null is a present key with a null value), `keys()`/`names()` walk and list the pairs, and `toString()`/`toString(n)` write compact/indented JSON (`tests/smoke/json_test.c`, 78 checks). Sound through Java: `android.media.SoundPool` plays a title's own WAV effects — `src/wavmix.c` decodes 8/16-bit PCM (mono or stereo, resampled to 48 kHz) from a path, the game's data folder or the APK's `assets/`, mixes every voice (per-channel volume, rate, looping) into ALSA `default`, and paces silently without libasound; `unload`/`release` free what a pool loaded, and Ogg Vorbis decodes through that same entry point (`src/oggvorbis.c` over the vendored public-domain `src/stb_vorbis.c`), and so does MP3 (`src/mp3dec.c` over the vendored public-domain/MIT-0 `src/dr_mp3.h`), so effects and music land in one PCM format. `android.media.MediaPlayer` is real with it: `setDataSource(String)` takes the path the app passes — including the absolute `<dataDir>/assets/…` form an engine builds, resolved into the APK's own entry — `prepare()` decodes the track (WAV, Ogg Vorbis or MP3), `start()` plays it as a looping voice into the same ALSA device, and `getDuration`/`getCurrentPosition`/`seekTo`/`pause`/`release` answer from the decoded track. GameActivity bridge: `src/gameactivity.c`. Smoke: `tests/smoke/fake_jnigame.c` (JNI + Minecraft pack), `tests/smoke/fake_gameact.c` (GameActivity glue), `tests/smoke/jniservices_test.c` (the service classes, driven through the JNIEnv table), `tests/smoke/wavmix_test.c` (the WAV decoder and mixer, checked frame by frame), `tests/smoke/apkzip_test.c` (zip entries of every deflate shape, read out of a real archive file), `tests/smoke/jniapp_test.c` (a real title, Penguin Dash: its library is read out of its APK, scanned for the framework names it asks for, those calls are driven through the tables, one of its own `assets/sounds/*.wav` effects is opened through `AAssetManager` and played by `SoundPool` straight from the archive, and its compatibility report must be clean), `tests/smoke/jnigame_test.c` (a second real title, GameBase: a 94 MB pure-native Rust library with no DEX, whose measured Java surface — Activity's window/decor view/assets/Application, KeyCharacterMap, InputDevice, `Build$VERSION.SDK_INT`, `AudioManager.getDevices` — is driven through the same tables, with the same clean report required), `tests/smoke/oggmusic_test.c` (a real title's music: two of Penguin Dash's own Ogg Vorbis tracks read out of its APK, decoded through the mixer's PCM entry point with the decoded length checked against the file's own Ogg granule position and audible RMS required, then played through `MediaPlayer`'s own calls and mixed through the sink), `tests/smoke/mockgl_test.c` (the null GLES a real title draws against: the GL ES 2.0 state raylib reads and the GL ES 3.0 objects wgpu names, so deleting one fails at the link instead of in a title's run as an unresolved import), `tests/smoke/jnidexloader_test.c` (a title's own Java: both DEX class loaders, `Class.forName` with the loader, `loadClass`, the helper's `Rect`/`String` answers and the `Throwable`/`Thread` members, driven through the `JNIEnv` tables), `tests/smoke/gbaudio_test.c` (a second title's own audio: GameBase's `assets/bounce.wav` out of its APK, decoded through the mixer with the length checked against the RIFF header, the `AudioTrack.getMinBufferSize` probe cpal makes before it picks a stream config, then an oboe-shaped OpenSL ES player — Android simple buffer queue, PCM_EX float32, `ANDROIDCONFIGURATION` — fed the same samples, requiring audible RMS, every buffer callback, `GetPosition` at the file's own 180 ms, and `MediaPlayer`'s duration/position/isPlaying on the same asset). |
| PowerVR EGL present | **Shipped, tested with Penguin Dash on Smart Pro** (`src/eglpresent.c`). The native backend never swaps the title's window for a null: with no framebuffer to describe (GPU-less host, or fbdev the runtime cannot open) the `ANativeWindow` the lifecycle handed the title is what goes to `eglCreateWindowSurface`, and the log says which pointer went — `no framebuffer to describe — the title's own ANativeWindow 0x… goes to EGL`. **Shipped**: gbm/KMS when a DRM card exists; on the stock TrimUI firmware the firmware's `/usr/lib/libEGL.so` with SDL's mali-fbdev `{width, height}` window. **SDL-hosted backend** (`ANDROIDPAK_PRESENT=sdl`, `src/sdlhost.h`): the firmware's `libSDL2-2.0.so.0` (dlopen'ed, `ANDROIDPAK_SDL_LIB` overrides) creates the window, EGL surface and GLES context and the game gets exactly those — `eglMakeCurrent` → `SDL_GL_MakeCurrent`, `eglSwapBuffers` → `SDL_GL_SwapWindow`; `auto` falls back to it when the game's `eglInitialize` of the default display fails (retried once after SDL's video driver ran) or the native window surface is refused — a context the game made before that window stays raw EGL, and the log names `ANDROIDPAK_PRESENT=sdl`. Smoke: `tests/smoke/fake_sdl.c` (a fake firmware SDL2 that drives the mock EGL like SDL's mali driver). Penguin Dash reached its main loop and presented frames at 1280×720 with this backend. |
| GameMaker (`libyoyo.so`) | **Startup/frame/live input loop added: host-proven, not device-tested.** `src/gamerunner.c` recognises `com.yoyogames.runner.RunnerActivity`, makes the firmware's SDL2 a fullscreen GLES2 window (the same surface/context the SDL-hosted present backend uses), then calls `RunnerJNILib.Startup` and drives `RunnerJNILib.Process` / `canFlip` through the runtime's JNI layer. Before each `Process`, `src/gminput.c` registers newly seen controllers, drains AndroidRT's input queue in FIFO order and calls the runtime's registered `RunnerJNILib.KeyEvent(IIII)V` / `TouchEvent(IIFF)V` natives, so physical controller buttons and the virtual mouse reach the same GameMaker input path. It announces controllers through `registerGamepadConnected(III)V` and answers the runtime's `GamepadAxesValues(I)[F` poll from the live input-layer axes. The isolated smoke test registers those natives and checks the exact keycode/character, touch coordinates and axes; `tests/smoke/gamemaker_live_test.c` also starts `runGameMakerActivity` with fake SDL/EGL libraries, lets libyoyo's JNI_OnLoad register the natives, and proves the live loop delivers the Xbox pad, all three touch actions, live axes and non-zero motion state before `Process`. The accelerometer arguments come from the runtime's motion state instead of hardcoded zeros; the Smart Pro has no accelerometer, so no producer fills that state and tilt stays zero on the device. Host source compiles and links, and the smoke suite exercises the real runner loop; no GameMaker APK has been run on the Smart Pro, so actual in-game response still needs a device test. |
| Input (`AInputQueue` from the TSP's controller) | **Shim shipped, Penguin Dash gameplay tested on Smart Pro.** `src/inputshim.c` implements the NDK queue semantics (getEvent/hasEvents/preDispatch/finish, axis coalescing, held-slot immutability, `LOOPER_ID_INPUT` wakeups through `ALooper_pollAll`), and `src/evdev.c` reads `/dev/input/event*` on the device (`-DJUKAHUB_EVDEV`, off via `ANDROIDPAK_INPUT=off`). Its `TRIMUI Player1` node reports printed A as BTN_EAST and B as BTN_SOUTH; the reader corrects them while leaving external pads standard. Calibrated analog sticks, trigger values and D-pad hats feed native gamepad events, or keyboard events for games that need them. Physical A, B, left stick and X were tested in Penguin Dash's menus and race. **Menu** shows the touch controls: the right stick moves a finger pointer and A touches (hold A and move to drag; Menu again hides them, lifting a held touch). While they are on, the swap composites a visible overlay into the game's own frame — a right-stick graphic whose knob follows the stick and an A indicator that lights while A is held — with scissor clears, no second surface and no work while the mode is off. **Select + L2** leaves the game and opens JukaHub's in-game menu. |
| Screenshot flash on the app's own screen | **Shipped, host-tested only.** While a title holds the panel JukaHub draws nothing (its main loop is parked), so the confirmation for a screenshot taken of that screen has to be drawn by the runtime that has it: `src/shotflash.c` watches the announce file in `JUKAHUB_SCREENSHOT_FLASH` (written by `player/launchscripts_linux.go` next to `JUKAHUB_SCREENSHOT_LAST`, deliberately a separate file so the `screenshot.last` request protocol stays written only by a request) and flashes white over the title's own frames for 320 ms on JukaHub's ease-out curve — a stepped dissolve through eighths of the panel with scissor clears in the EGL swap wrappers (`src/eglpresent.c`, all three `eglSwapBuffers` variants), a real blended fill in the SDL present path (`src/canvaswindow.c`, which also presents a frame of its own when an idle app has nothing new to draw), and the first look remembering a leftover file so a title never lights up as it starts. The picture is captured before the announce, so the flash cannot land in the saved PNG. Smoke: `tests/smoke/shotflash_test.c`. **Not checked on a handheld**; games presenting through Vulkan get no flash, the same gap as the touch overlay. |
| Video playback (`MediaPlayer` video, `VideoView`) | **View and listeners added; host-tested, no handheld run.** ffmpeg decodes a movie (`src/videoplay.c`) and the frame pass draws it in the `VideoView`'s rectangle. `android.widget.VideoView` is a real class that owns a `MediaPlayer`, prepares through `setVideoPath`/`setVideoURI` (containers and stream pages such as YouTube watch addresses), forwards `start`/`pause`/`stopPlayback`/`seekTo`/duration/position and keeps the app's listeners; `MediaPlayer.prepare`/`prepareAsync` calls `OnPreparedListener.onPrepared(this)` and an unreadable source calls `OnErrorListener.onError`. A movie that plays out, or a decoded music track at its last mixed frame, fires `OnCompletionListener.onCompletion(this)` once on the main loop pump, leaves the playing state, and `start()` plays it again from the beginning (paused tracks resume where they stopped); `prepare()` probes the movie's length so `getDuration()` answers it (or -1 when ffmpeg cannot read it), and `seekTo()` restarts the picture and sound at the requested time with the same volume and pause state (before `start()` it sets where `start()` begins; on a paused movie the new decoder opens paused, publishes the frame at the new position at once and shows it in the view before playback resumes); the movie's sound track plays into the mixer beside its picture (a second ffmpeg child pushes 48 kHz stereo PCM, start/pause/resume/stop, volume and position follow it, and the picture is paced on the sound's exact fractional clock), and no handheld run was made; the picture follows the sound's heard position continuously rather than the mixer's 21 ms block counter, and `tests/smoke/avsync_test.c` measures the two within 0.3 ms mean (0.7 ms max) over a clip. `tests/smoke/videoview_test.c` (90 checks) and `tests/smoke/avsync_test.c` (4 checks) are sections of `run-smoke.sh`; `docs/ANDROID.md` has the details. |

## Milestone order

1. **Measure** — run the loader against a real NDK game APK (any older
   NativeActivity title), and record every undefined symbol it prints.
   JukaHub now performs this capture itself: after a non-zero AndroidPak
   exit it scans `data/game-profiles/logs/<id>.log` for the
   `[androidrt] could not load … undefined symbol:` line and names the
   symbol in a toast and the JukaHub log — or, when the game ran, the first
   Java method/class/field the JNI layer could not provide. The
   GPU half of the same measurement now has dedicated tooling: the surface
   probe (`src/surface.c`, see milestone 3) reports which layer of this
   firmware's GPU stack works, without a game involved.
2. **Fill** — each symbol goes where it belongs: libc semantics into the
   runner's own translation pass (compare
   [bionic_translation](https://gitlab.com/android_translation_layer/bionic_translation)),
   Android services into the shims.
3. **Surface** — the PowerVR EGL backend: single fullscreen EGL window,
   swap-chain driven by `ANativeWindow_setBuffersGeometry`. The candidate
   backend is the **glibc GE8300 userspace** (the KNULLI
   [ge8300-drivers](https://github.com/knulli-cfw/ge8300-drivers) package,
   proven on Linux A133P devices, stock firmware's own GLES userspace as the
   other path) — not the Android/Bionic GPU blobs, which a glibc process cannot
   load.   Current engine scope: [docs/ANDROID.md](../../docs/ANDROID.md).
   The measurement step ships: `src/surface.c` walks the whole stack
   (libEGL → client extensions → gbm device → platform display → config →
   GBM surface → window surface) and prints exactly which layer holds; the
   runner triggers it per launch with `ANDROIDPAK_SURFACE=1`, and
   `tests/smoke/run-smoke.sh` builds the standalone probe binary. glibc
   userspace paths: install the package under the card, or use
   `ANDROIDPAK_EGL_LIB` / `ANDROIDPAK_GBM_LIB`.
4. **Audio** — **shim side done** (Enqueue/SetPlayState → libasound with
   per-buffer callbacks and graceful silent pacing; smoke-proven on the
   host). What remains is hardware verification on the A133P: the
   `default` ALSA device naming on stock firmware, latency tuning
   (`ALSA_LATENCY_US` in [src/openslessim.c](src/openslessim.c)), and
   end-to-end sound from a real bionic game.
5. **Input** — **Penguin Dash gameplay tested on hardware.** The evdev reader
   opened the Smart Pro's `TRIMUI Player1` node; physical A, B, left stick and X
   worked through its menus, race and clean exit. Other native games and
   Bluetooth controllers still need individual tests.

The APK Store offers **Controls** for each game it installed. **Automatic**
uses the Penguin Dash preset for that package and native Android gamepad input
for others. **Gamepad** forces native buttons and axes. **Keyboard** turns the
D-pad and left stick into arrows, A into Enter, B into Back and X into Space.
The same choice can be set in a game profile with `ANDROIDPAK_GAMEPAD_MAP`:
`native`, `keyboard` or `penguin-dash`. Penguin Dash's preset also maps Y to
tricks, Start to pause, shoulder buttons to turns and triggers to paddle/brake.
`ANDROIDPAK_EXIT_ON_MAIN_THREAD=1` enables its clean-exit behavior for another
NativeActivity game that returns from its primary game thread without calling
`ANativeActivity_finish`.

## License

AndroidRT is proprietary to JukaLang / JukaHub and is available only to
JukaHub. See [LICENSE](LICENSE): no other emulator, runtime, fork, derivative
or third party may use, copy, modify or distribute it. Vendored
`src/stb_vorbis.c`, `src/stb_image.h` and `src/dr_mp3.h` keep their own
public-domain / MIT-0 terms. AndroidRT is NOT licensed under the repository's
AGPL-3.0 [LICENSE](../../LICENSE); that license covers only the rest of
JukaHubV2 and grants no right to AndroidRT. The repository [NOTICE](../../NOTICE)
states the same carve-out.

## Related

* [docs/ANDROID.md](../../docs/ANDROID.md) — why Tier 1 exists and how the launcher stages APKs.
* [tests/smoke/run-smoke.sh](tests/smoke/run-smoke.sh) — one-command lifecycle check on the host.
* [../gameprofiles.go](../gameprofiles.go) — the `androidpak` profile runtime.
