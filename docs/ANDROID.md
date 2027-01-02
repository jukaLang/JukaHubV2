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
Library's Android row and Game Profiles. A Java app (almost every Android app)
runs on AndroidRT's DEX interpreter: the app's own Java runs and the views it
builds — in code or from an XML layout — are drawn at 60 fps, so it is added to
Games and played like a native game. An app that draws through an engine's own
OpenGL surface still stops, and the store says so instead of promising it. Where the Android
Translation Layer is available, on Linux machines with a Wayland or X11 display,
it can launch a Java APK; the store does not install into an Android container.
The **F-Droid** tab browses F-Droid's signed repository
inside JukaHub and downloads APKs for inspection; a native ARM64 APK is added
to Games only after the same compatibility check.

The open record of what was actually tested — played on a handheld, started
on a test host only, checked only, listed only or blocked — is in
[ANDROID_APP_SUPPORT.md](ANDROID_APP_SUPPORT.md), as `apk-support.json`, and in
the Store's **Runtime → What was actually tested** sheet.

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
  * for a Godot, GameMaker or SDL APK whose Java shell AndroidRT can drive
    natively, which library carries the engine's native start
    (`libgodot_android.so`'s GodotLib natives, `libyoyo.so`'s RunnerJNILib
    natives, or SDL's `SDL_main`/SDLActivity natives). That library becomes
    the profile's `mainLib`, so the runner skips the Java shell and calls the
    engine directly. A Godot, GameMaker or SDL label with no such library
    found stays on the Java startup tier.

  The verdict is one of: **Native APK — try it (experimental)**, **Godot /
  GameMaker / SDL game — try it (experimental)** (the engine library was
  found and AndroidRT drives its native start directly), **Minecraft class
  pack (experimental)**, **Native entry, Java start — may not run**,
  **Java app — try it (experimental)** (the DEX interpreter runs the activity
  and the views it builds are drawn at 60 fps; the APK can be added from **Your
  APKs** and Play starts it. Where the store knows the app cannot draw — an
  engine's own OpenGL surface, an Android TV app's Leanback UI, a media app's
  decoder, a Mono app — the launch says why first, with the route that works
  instead, such as a PortMaster build or PortMaster's GMLoader for GameMaker
  games — Java apps that carry helper libraries included), **One piece of a split APK** (a `base.apk` or `split_config…` piece
  of an App Bundle install: it needs a single, universal APK), **Wrong CPU**
  (x86-only builds, and 32-bit-only `armeabi-v7a` builds: AndroidRT's loader
  takes 64-bit `arm64-v8a` libraries only) or **Not a readable APK**. A Java
  app is offered from **Your APKs**, not from a catalogue download: the store
  writes its profile with no `mainLib` and `javaOnly: true`, and the runner takes the DEX path. A
  native launcher takes precedence
  over a bundled SDL or other engine library, so such an APK can be tried even
  when its libraries also identify an engine that normally starts in Java.
  A Godot, GameMaker or SDL engine game with its engine library found is a
  native-tier download, so a verified Store entry such as Astro Strike is
  installed and played from the Store directly.

  A on an APK offers **Add to Games**: the store writes one profile per APK to
  `<data>/game-profiles/local/apkstore-<id>.json` (runtime `androidpak`; the
  manifest's NativeActivity library — `android.app.lib_name` X is `libX.so`,
  as Android maps it — or the discovered native entry as `mainLib`) and saves the
  launcher icon as the game's cover. A Java-only APK uses the same path with
  an empty `mainLib` and `javaOnly: true`. The game then appears on the **Games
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
  added to Games; a Java/Kotlin APK is added from **Your APKs** the same way and
  draws its own screen. An APK the runtime has no answer for remains there
  with their cannot-run verdict. The downloaded app is not claimed to run until
  tested on the handheld. The F-Droid Android client itself still needs
  Android.
* **Runtime.** Whether AndroidRT is ready and which copy is in use (bundled
  with JukaHub, installed from its releases, or your own), with **Install**
  when there is none and **Update to …** when a newer release than the
  installed copy is out (asked at most every half hour, only for the copy the
  store installed); whether this machine can run it (aarch64 Linux only — on a
  PC the store reads APKs but apps and games run on the handheld), the RAM,
  and what AndroidRT can and cannot run. **What was actually tested** opens the
  open record of every app test with its evidence level, result and remaining
  limits ([ANDROID_APP_SUPPORT.md](ANDROID_APP_SUPPORT.md)); each matching
  Store title and local APK sheet shows the same evidence. An install shows its progress on the
  row and on the install bar (Stop on the AndroidRT sheet ends it), and a
  failure says why in one line (offline, GitHub refusing, the card full, the
  download not verifying, the runtime not starting on this device).

## A window for a Java app: the View/Canvas layer and its WebView and video

The Tier 2 interpreter used to start a Java activity and exit without a
window. Now the activity's own View tree is drawn: `setContentView(View)`
stores the root, every frame the runner paints it into a software Canvas
(`player/androidrt/src/jnibase.c`: rectangles, lines, circles, paths, text,
clipping, translate/rotate, `Bitmap`, `Paint`) and presents the result at
60 fps through the firmware's SDL2 (`src/canvaswindow.c`).
`ANDROIDPAK_JAVA_FPS` sets that rate (1–240, `0` for no cap; 60 is the
default, the framework's own VSYNC rate), and the presenter uploads only the
rectangle that changed, so a screen the app drew the same as last frame costs
a row compare instead of a 1280x720 texture upload (`androidrt_canvas_frameDelta`
in `src/jnibase.c`, `apak_canvasWindowFrameRect` in `src/canvaswindow.c`). The
upload goes through `SDL_LockTexture(texture, &rect)` with a row copy and
`SDL_UnlockTexture` — `SDL_UpdateTexture` with a rectangle was measured landing
only that rectangle's first row on SDL's software renderer, which corrupts the
picture the moment an app changes something without failing any framebuffer
test. `tests/smoke/present_rect_test.c` guards it: it drives the real window
(SDL's dummy video driver, `ANDROIDPAK_JAVA_WINDOW=windowed` so the surface is
1:1) through small, corner, multi-rect, sub-row, clipped and translated
changes, reads the window back after each and requires it pixel-identical to a
full-frame present of the same frame. `ANDROIDPAK_JAVA_WINDOW=windowed` is also
what a desktop run wants, since fullscreen-desktop is the monitor's size and
SDL scales a small framebuffer up to it.
`ANDROIDPAK_JAVA_SECONDS` still bounds a run whose activity never calls
`finish()`; `ANDROIDPAK_JAVA_SECONDS=0` runs until it does.
An app that builds its UI in code (`new TextView(this)`, `LinearLayout.addView`,
a `WebView`) draws, and so does an app whose screen comes from an XML layout
(`setContentView(R.layout.main)`) — that path is the next section.

### XML layouts: `setContentView(R.layout.main)`

An XML layout is three things the runtime has to join up: the id the app passes
(an `int` from its `R` class), `resources.arsc` (which says that id names
`res/layout/main.xml`), and that file, which aapt compiled into binary XML.
`player/androidrt/src/apkres.c` reads both formats — string pools, packages,
type/entry tables and the default configuration, plus the AXML chunk stream —
and `jnibase.c` turns the tree into views:

* Every element becomes the class its tag names (`LinearLayout`, `TextView`,
  `Button`, `WebView`, a dotted class name), created through the same object
  model as the rest of the framework, so the draw pass presents it exactly like
  a code-built tree.
* Attributes are resolved through the table, references and all: `android:id`
  (so `findViewById` finds it), `text`, `textColor`, `textSize`, `background`
  (a colour or a drawable), `src` (an ImageView's icon), `padding` and its
  four sides, `orientation`, `gravity`, `layout_gravity`, `visibility`,
  `layout_width`/`layout_height` (`match_parent`/`wrap_content`/a dimension)
  and `layout_weight`.
* `LayoutInflater` is real: `Context.getLayoutInflater()` and
  `LayoutInflater.from`, `inflate(int, ViewGroup)` and
  `inflate(int, ViewGroup, boolean)`, `setContentView(int)`, and `<include>` is
  followed.
* Measure/layout follows Android's own rules: `match_parent` takes what is
  offered, `wrap_content` takes what the content needs, a dimension takes its
  pixels, weights divide what is left, and text measures as the canvas's
  8-pixel cells at its `textSize`. A `LinearLayout` puts its children in a
  row or a column; a `FrameLayout` and its family (`ScrollView`,
  `ViewSwitcher`, `RelativeLayout`, the window's frame) stack them, each at
  the parent's box, and `layout_gravity` places one that does not fill it.
  A `ViewSwitcher` shows one child at a time — the first, until the app
  switches — so the other is not measured or drawn. The Notes app's editor
  is a `ViewSwitcher` around a `ScrollView`; laying that switcher's children
  out side by side had left the editor with no width at all.
* A `<merge>` root is what real Android makes it: it is no View of its own, so
  its children go into the root the caller supplied — `inflate(int, root,
  true)` answers that root, and `setContentView` puts the children in the
  window's content frame — and a `<merge>` child whose class this runtime does
  not have keeps its `android:id` on the placeholder, so a lookup by id still
  answers it. Real Android refuses a merge with `attachToRoot=false`
  (`InflateException`), so this runtime does too. The Notes app's
  `findViewById(getResources().getIdentifier("action_bar", "id",
  "android"))` answered null because the `<merge>` had lost that id.
* The window has an action bar the way `PhoneWindow` has one: a real
  `android.widget.Toolbar` that `findViewById` answers for the id
  `getIdentifier("action_bar", "id", "android")` names, kept beside the app's
  screen (the app's root is `android.R.id.content`, `16908290`), so an app
  that sets its navigation icon, title or subtitle there calls a real object
  rather than a null. `Resources.getIdentifier` consults the APK's
  `resources.arsc` for the app's own package and the framework table by name
  for `android` (`content`, `action_bar`, `home`); an id it cannot resolve is
  `0`, as Android answers, and the lookups are real returns, not only the
  JNIEnv's `RETI` value (a `RETI(...)` without a `return` left the caller
  reading a stale value).

A layout written for a library is inflated as the framework widget that
library wraps, the same swap Android's own AppCompat inflater makes: an
`<androidx.appcompat.widget.AppCompatTextView>` (or an `AppCompatButton`, an
`EditText`, a `SwitchCompat`, a support-v7 name) is the framework widget, and
the Material tags — `MaterialButton`, `MaterialTextView`, `TextInputLayout`,
`MaterialCardView`, `MaterialToolbar`, `Chip`, `Slider` and the rest — are the
framework or androidx widget each stands for (`viewAliasClass` in
`src/jnibase.c`), so the app's text, sizes and clicks are real instead of a
placeholder where its screen should be.

What it does not do, and handles deliberately rather than silently: an element
whose class this runtime does not have becomes a real `View` with a placeholder
background that names the class and logs that once (its children still inflate
and draw); a font style is logged once and left at its default;
`android:clickable` and `android:longClickable` set the view's real click state
(and `setOnClickListener`/`setOnLongClickListener` make it clickable, as
Android's do), and `android:hint` fills `TextView.getHint()` and draws as the
faded hint of an empty field; a layout id that is not a layout in the table, or a layout file that
does not parse, sets a placeholder View that says so — never an empty window.
Only the default resource configuration is consulted, so a `layout-land/` or a
locale-specific variant of a layout is not selected yet.

Two attributes an app's screen is usually built from are honoured rather than
logged. `android:alpha` is the view's own opacity, and `setAlpha(float)` and
`getAlpha()` read and write the same value: a value above 1 is opaque and one
below 0 is invisible, the clamp Android applies when it composites, and the
fade really draws — the view's background rectangle, its picture's pixels and
its text cells are composited with what is behind them, and a child inherits
its parent's alpha the way Android multiplies down the tree, so a faded
container fades what it holds. An `ImageView`'s picture is placed by its
`scaleType`, from the layout (`android:scaleType="centerCrop"`) or from code
(`setScaleType`/`getScaleType` with `ImageView.ScaleType`'s eight constants,
`valueOf` and `values` included), and every one of them scales the picture
for real: `fitXY` stretches it into the view, `fitStart`/`fitCenter`/`fitEnd`
fit it inside and letterbox it left, centre or right, `center` leaves it at
its own size and crops what overhangs, `centerCrop` fills the view and crops
the picture's edges away, `centerInside` fits it but never enlarges it, and
`matrix` uses the app's own image matrix (identity here). An unknown scale
type is named once and the previous one stands. WebView, video and surface
views present through their own backend, so an alpha above one of those is not
applied to its pixels yet.

### Drawables: the pictures and shapes a screen is made of

`android:background` and `android:src` name a drawable resource, and in an APK
that is a file: a PNG, or a compiled XML drawable. Both are decoded here, into
the pixels the software framebuffer draws (composited by their alpha, so an
icon's transparent corners stay transparent).

* `apkpng.c` is the PNG decoder: truecolour, truecolour with alpha,
  grayscale, grayscale with alpha and palette images, bit depths 1/2/4/8
  (palette and grayscale), `tRNS` transparency, and the per-row filters
  (None, Sub, Up, Average, Paeth). Its DEFLATE stream is decoded by
  `inflate.c`, the same built-in RFC 1951 decoder the zip reader uses, so no
  zlib is linked; a corrupt or truncated stream is a clean refusal with a
  reason, and an interlaced PNG is refused by name rather than misread.
* `apkdraw.c` rasterises the XML drawables an app's buttons and backgrounds
  use: `<shape>` (a solid colour or a linear gradient, a rounded rectangle
  or an oval, its `<size>`), `<selector>` (the item with no state, which is
  the default; and a **colour state list** — a `res/color` file, whose items
  name `android:color` instead of `android:drawable` — as a solid fill, which
  is what nearly every AppCompat theme's `windowBackground` is),
  `<layer-list>` and `<ripple>` (their items, composited),
  `<bitmap>`, `<inset>`, and `<vector>` — its `pathData` and `fillColor`
  (with `M L H V C S Q T A Z`, absolute and relative, `<group>` transforms
  and `evenOdd` fill) rasterised by a scanline fill. A drawable this module
  does not know (an animated vector, a level list) is logged once with its
  tag and left undrawn, not silently blank.
* A view's background fills its bounds, a shape's or a vector's size comes
  from the view (a PNG keeps its own), and an ImageView's `src` is drawn at
  its intrinsic size, shrunk to fit and centred — Android's `FIT_CENTER`.
  The draw is cached and re-rasterised only when the view's size changes.
  `View.setBackgroundResource`, `setBackgroundColor`, `setImageResource`,
  `setImageBitmap` and the two `setBackground(Drawable)`/
  `setImageDrawable(Drawable)` setters do the same from code, and
  `Resources.getDrawable` answers the PNG's or shape's real pixels.

### Themes: the window's own background

An activity's window is painted with its theme's `android:windowBackground`
before the app's views draw — that is where nearly every app's page colour comes
from (white for a light theme, `#303030` for Material). `apkres.c` now reads
styles as well as values: `apak_styleValue` follows a style's parent chain to
the given framework attribute, and `apak_styleEnd` names the style the chain
ends in that the APK does not contain. The manifest's `android:theme` (the
activity's, else the application's) resolves through them; a theme whose chain
reaches the device's own framework style gets the framework's documented
default for the ones this runtime knows (`Theme`, `Theme.Light`, `Theme.Holo`,
`Theme.Holo.Light`, `Theme.Material`, `Theme.Material.Light`,
`Theme.DeviceDefault`, `Theme.DeviceDefault.Light`). A window background that
is a drawable (a gradient, a texture) is rasterised and stretched over the
panel — including a colour state list, which is what an AppCompat theme's
`windowBackground` usually resolves to, so a light theme's page is its own
colour instead of the black the window fell back to when the list could not
be read. The Notes app's window was black until this: its theme inherits
`Theme.Material`, and the app draws its own page in code on top of it.
`tests/smoke/windowbg_theme_test.c` proves that path from the manifest's theme
to the pixels of the drawn frame, with a fixture built the way AppCompat lays
its resources out (round six, below).

### WebView: the app's page, drawn by JukaHub's own Browser

A WebView needs an HTML engine, and JukaHub already has one. The runtime does
not carry a second engine: `android.webkit.WebView` is a real View whose
pixels come from the Browser's page path.

* The hub hands the app a directory in `ANDROIDPAK_WEBVIEW_DIR` and answers it
  from `player/androidwebview.go`. The runtime writes `req` (the address, the
  size, a serial, the scroll offset, whether `req.html` holds inline markup, the
  base URL, and a fresh flag) and reads `frame` (`ANDROIDRTWV1 <w> <h> <code>
  <serial> <titleLen>` then the title and w×h ARGB pixels, `src/webview.h`).
* One renderer serves the app (`JukaHub --webview-frame <dir> --watch`) and
  stays until the hub exits — an app that used a WebView leaves it running
  idle, holding the page it last drew. It is kept alive through its stdin
  pipe, which closes when the hub exits, so no renderer outlives the hub. It holds the page it loaded,
  and a scroll — which the runtime asks about like a page load — re-lays that
  document out at the new offset instead of downloading it again. The fresh
  flag is set by `loadUrl`, `loadData`, Back, Forward and `reload`, so an
  explicit reload still asks the server; a request with no fresh line (an
  older runtime) is treated as fresh. If the watching child cannot stay up,
  the hub falls back to one child per request, which still draws every page.
* Each frame is painted in a short-lived child process (`JukaHub
  --webview-frame <dir>`) with SDL's dummy video driver. The page is loaded by
  `browseWebPageResult`, the one load path the Browser window itself uses, so
  the charset the response declares, the cookie jar a redirect fills, `<meta
  refresh>`, the browser-identity headers, the linked style sheets and their
  `@import`s, the ad and tracker filter, a bot check's card, the script pass
  and the picture and web-font passes all behave as they do in the Browser;
  it is drawn with `browserPageLayout` → `drawWebDocument` on the Browser's
  own geometry (the element spans the view and the page is drawn seven pixels
  in from each side). A page the Browser would answer with its failure card
  gets that same card here. A child is deliberate: SDL textures belong to the
  renderer that made them, so a second page painted on the hub's own
  renderer would break both.
* The app sees Android's contract: `loadUrl`, `loadData`,
  `loadDataWithBaseURL`, `getUrl`, `getTitle`, `goBack`/`goForward`/`reload`
  with a real link history, `canGoBack`/`canGoForward`, `getSettings` (a real
  object), `getProgress`, `scrollTo`/`scrollBy`, `setWebViewClient`, and
  `destroy`.
* `setWebViewClient` is Android's client contract, kept on the runtime's side
  (`src/webview.c`'s `ApakWebViewClient`, filled by `src/jnibase.c` with
  thunks that call the app's own Java object):
  * `onPageStarted` when a load begins — `loadUrl`, `loadData`, Back, Forward
    or `reload`. A navigation the client took is not one.
  * `onPageFinished` once per page whose frame arrived, whether it rendered
    or failed, so the app is not left waiting.
  * `onReceivedError` when the page could not be loaded, with the frame's own
    code (never a guessed Android `ERROR_*` value: 1 when the host could not
    fetch the page, 2 when the document was too big), the Browser's sentence
    as the description and the page's address as the url (`about:blank` for
    `loadData`).
  * `shouldOverrideUrlLoading` before every `loadUrl` navigation, and its
    boolean decides: a true answer leaves the page as it is — no request is
    written and the address, scroll, history and `onPageStarted` do not
    change — while false loads the new page. `loadData` is not consulted, as
    on Android.
* What it does not do, and says so once in the log: `evaluateJavascript` has no
  return value to hand back, and `addJavascriptInterface` cannot let a page
  script call into the app.
* No renderer attached (a PC build, or a hub that has not started one): the
  view draws the reason instead of a blank rectangle and `onPageStarted` still
  fires, so the app is not left waiting. A page that could not be fetched
  comes back as code 1, with the Browser's card painted and its sentence as
  the title, which the view draws and `onReceivedError` reports.

### Video: ffmpeg, the copy JukaHub already manages

`MediaPlayer` video is decoded by ffmpeg (`src/videoplay.c`), not by a
MediaCodec: the launcher passes the hub's own binary as `ANDROIDPAK_FFMPEG`
(`gameprofiles.go`), the runtime starts the picture child with `-i <file>
-an -vf scale=w:h -pix_fmt rgba -f rawvideo -r 30 -` and a second sound child
with `-i <file> -vn -ac 2 -ar 48000 -f s16le -`, and reader threads swap
complete frames into a double buffer the frame pass draws and push the
movie's sound track into the mixer's pushed-PCM feed. The picture is paced on
the sound's heard clock (`apak_wavmixFeedPlayed`): frame k is due when the
listener has heard `k * 48000 / fps` frames. The mixer mixes in 1024-frame
blocks (21.3 ms), so that clock ramps continuously through the block being
played: the picture is not snapped to block boundaries and does not run
against the sound by up to one mixer period. 30 fps is exactly 1600 sound
frames per picture frame, not a rounded 33 ms; a movie without sound uses
the same `k / fps` deadline on the monotonic nanosecond clock.
`setDataSource` recognises the usual containers (mp4, mkv, webm, avi, mov,
m4v, 3gp, 3g2, ts, mpg, flv, wmv, ogv, m3u8) and stream pages (a YouTube
watch, shorts, embed or live address, `youtu.be`, Vimeo, Dailymotion, Twitch
videos, Streamable, Bilibili), and `setDisplay`/`setSurface` are recorded so
the app's own calls keep working. `MediaPlayer.prepare()` probes the movie's
length from ffmpeg's `Duration:` line, so `getDuration()` answers it (and -1
when no Duration is readable). `MediaPlayer.start()` opens both decoders,
`pause()` suspends the picture and the feed, a later `start()` resumes them
where they stopped, `stop()` closes both, `setVolume()` sets the feed's gain,
`seekTo()` opens both decoders again at the requested position (ffmpeg `-ss`,
clamped to the movie's length when it is known) with the same volume and
pause state, and sets where a not-yet-started movie will begin, and
`getCurrentPosition()` reports the played sound (or the paced frames when
there is no sound).

`android.widget.VideoView` is a real class around that player: it owns one
`MediaPlayer`, forwards `setVideoPath`/`setVideoURI` (which prepare the
movie), `start`, `pause`, `stopPlayback`, `seekTo`, the position, duration and
`isPlaying`, and keeps the app's prepared/completion/error/info listeners on
the player. Its frames are drawn in the view's own rectangle, so a video plays
in the bounds the app laid out. `MediaPlayer.prepare()`/
`prepareAsync()` now calls the app's `OnPreparedListener.onPrepared(this)`
with the player itself, and an unreadable source calls
`OnErrorListener.onError(this, what, extra)`; a movie that plays out, and a
decoded music track that mixes its last frame, call
`OnCompletionListener.onCompletion(this)` once on the main loop pump
(`apak_jniAddPumpHook`), leave the playing state, and keep their final
position; `start()` after that plays again from the beginning (or from a seek
made after the end), a paused movie or track is never treated as finished,
and resuming a paused track continues where it stopped instead of starting
over. `isPlaying()`, `getDuration()` and
`getCurrentPosition()` on a video used to fall through to the audio branch
(the video `RETZ`/`RETI` had no `return`, and `getCurrentPosition` read the
play state of a player that had none), so a prepared video answered a
duration of 0 and `getCurrentPosition` could dereference null; all three
answer per their branch now. `tests/smoke/videoview_test.c` pins 22 answers
with no runner and no device.

## Android Translation Layer: launching an app, not just its startup

JukaHub's AndroidRT runs native code and a Java activity with a software View
layer, but it has no hardware video decoder and no full Android framework. The other project that runs APKs on
GNU/Linux is the **[Android Translation Layer](https://gitlab.com/android_translation_layer/android_translation_layer)**
(ATL, GPL-3.0-or-later): a Wine-style translation layer that provides Android
framework APIs over GTK4 and takes the app's Java from a standalone ART, with
`bionic_translation` for its native libraries. It needs no binder device and no
container, so it is the lightest route to a real Android window on a handheld
that boots Linux — and it is early software whose application support is app by
app.

JukaHub ships none of ATL. It uses a copy the owner installed, in this order:
`JUKAHUB_ATL` (the binary, or its folder), `Apps/AndroidTL`,
`Apps/android-translation-layer`, `Apps/ATL` or `Apps/JukaHub/data/androidtl` on
the card, then `android-translation-layer` on `PATH`. Where a copy is found:

* the APK sheet gets **Run with ATL**, and so does the pre-launch notice a
  Java-tier APK shows from the Store, the Games Library or the Game Profiles
  panel — the same sheet that explains the missing View layer and offers
  **Start it anyway**;
* JukaHub starts it the way ATL's README does,
  `android-translation-layer <apk> -l <activity>` (the manifest activity with
  dots as slashes, and no `-l` when the launcher is unknown so ATL picks its
  own entry), in its own process, writing the output to `androidatl.log` in
  JukaHub's data folder (`player/androidatl.go`).

That is how a SmartTube-class app would run on the handheld: its Java needs a
framework, and ATL is a framework. What is proven here is the detection, the
button, the exact argv and the log — not an app on screen: ATL must be built
for the device (the aarch64/Mobian port is the closest), needs GTK4, Wayland or
X11, a GPU stack and Java, and nothing in this repository tests it on a TrimUI.

## Why an APK cannot simply be run

An `.apk` is a zip holding DEX bytecode, optional native libraries, and
resources. Running it needs:

* **ART** to execute the DEX — AndroidRT has a partial interpreter that runs an
  activity and draws the views it builds, but not ART's runtime or JIT;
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

**SmartTube** is the same case and is recognised by name: its packages
(`app.smarttube.fdroid`, the GitHub stable and beta builds, and the older
SmartTubeNext id) make the store say what it is instead of a generic Java
answer. It is an Android TV app — a Kotlin/Java TV interface on Android's
Leanback and View framework over ExoPlayer and the platform's MediaCodec
decoder — so AndroidRT has neither a View layer to draw it nor a hardware
decoder to play with, and its libraries carry no NativeActivity or
GameActivity entry to start ([apkstore_verdict.go](../player/apkstore_verdict.go),
`apkStoreKnownTVApps`). The verdict ends with the route that works:
**Media** (Start → Media: its For you, Trending and Shorts tabs, and its search
box) plays YouTube here through yt-dlp, and the Browser hands a youtube.com
link to the same player, and running SmartTube itself needs a
full Android firmware (gammaOS Core, gammaOS Nano), or the Android Translation
Layer. Pressing Play on
such an APK says the same thing before anything starts — "No screen for … yet",
with the explanation and **Start it anyway** — instead of opening and showing
nothing (`apkStoreLaunchNotice`). The measured dependency graph (1,082
framework classes, 20 `MediaCodec` methods, no decoder library in the
APK) and the design it implies are in
[dependency_report.md](dependency_report.md) and
[ANDROIDTV_ARCHITECTURE.md](ANDROIDTV_ARCHITECTURE.md).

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
  with a reason for packages that ship only x86 ABIs. A pure Java/Dalvik APK
  has no native entry; the store keeps it as a Java profile (the DEX interpreter
  runs its activity and draws the views it builds).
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
  `ANDROIDPAK_MAINLIB`, `ANDROIDPAK_ABIS`, `ANDROIDPAK_JAVA_HELPER` (a Java
  profile's library, probed before the interpreter) and `ANDROIDPAK_RT` in the
  child environment. The direct-loader form additionally gets `ANDROIDPAK_SHIMS`
  (the runtime's `shims/` directory, which the runner preloads with
  `RTLD_GLOBAL`) and a staged-first `LD_LIBRARY_PATH`, the same paths
  `launch.sh` arranges for itself. The first run's failure is captured:
  when the profile exits non-zero, the launch log is scanned for the
  runner's undefined-symbol line and the symbol is named in a toast and the
  JukaHub log — that symbol is the next shim to write
  ([player/androidrt/README.md](../player/androidrt/README.md)). The staging
  dir is deleted after the game exits.
* **Room for the launch.** Before anything is staged the launch is measured
  against the staged bytes plus a runtime budget and the room the hub keeps
  for itself. The measure is the hub's headroom (`MemAvailable` plus the swap
  credit, as every other start gate counts it), and being short is not a
  refusal by itself: JukaHub frees what it can first — every texture and byte
  cache it holds (as `memFreeLaunch`: the screen hand-over that would clear
  them runs after this check), its idle helpers and the kernel's page cache,
  which the APK and the hub's own reading have just filled — and only a launch
  still short after that is refused, with the numbers. A Java-only game within
  26 MiB of the floor is not refused: the screen hand-over stops the idle
  servers and enables swap a second later, and the 2026-12-11 FlappyBird
  report started at 263 MiB free against a 289 MiB need (26 short) when
  **Launch anyway** was chosen; the card it filed at 269 MiB was 20 short. A
  native game keeps the full floor. A launch that is
  refused has given its textures up for nothing, so the menu behind the card
  redraws them, once. The card that refusal opens offers **Launch anyway**,
  which starts that same profile with the check skipped for that one start and
  the numbers kept in the log: a handheld has no shell to set a variable in, so
  the choice has to be on the card. `JUKAHUB_ANDROIDPAK_MEM_RESERVE_MB` (MiB,
  `0` disables) still opts a whole run out.
  The pre-flight lives in [player/androidpak.go](../player/androidpak.go).
* **Input.** The runtime hands games a real `AInputQueue` fed from the
  device's `/dev/input/event*` by the evdev reader; `ANDROIDPAK_INPUT=off`
  launches without it (the game keeps running, just blind), and a node set
  the process cannot read prints the missing-`input`-group note instead of
  failing the launch. The Smart Pro's printed A/B buttons are corrected for
  its `TRIMUI Player1` input node, while external Xbox-style pads keep their
  standard layout. In **Your APKs → game → Controls**, Automatic picks the
  Penguin Dash preset or standard Android gamepad input; Keyboard converts
  the D-pad and left stick to arrow keys, A to Enter, B to Back and X to Space
  for native games with keyboard-only controls. A pad's B is Back for a Java
  app in every map: the runtime turns `KEYCODE_BUTTON_B` into the Back key, so
  it runs the activity's own `onBackPressed` (round twenty-nine). A profile may
  also set
  `ANDROIDPAK_GAMEPAD_MAP` to `native`, `keyboard` or `penguin-dash`.
  See [player/androidrt/README.md](../player/androidrt/README.md).

The AndroidRT source, cross-build script, and **headless smoke check** live in
[`player/androidrt/`](../player/androidrt/README.md). AndroidRT loads the game
with its own bionic ELF loader (NDK imports are versioned `@LIBC` symbols that
glibc's `dlopen` refuses), gives it a Java side through its own JNI
environment (below), drives NativeActivity and androidx GameActivity entry
points, and presents through the firmware's SDL2 and EGL. The host smoke
suite (452 passed cases with the APK corpus here; 440 and one skip without the
Meritous APK) exercises the loader (and its harmless `loader --version`), the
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
  `vulkan-probe`, `props.txt.example`, `JukaHub-AndroidRT-LICENSE.txt`,
  `BUILDINFO.txt`, `SHA256SUMS`). It is replaced with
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

There is no full Android Java VM on the device, but most NDK games still call
Java through JNI (`activity->env`, `JNI_OnLoad`), and a Java activity's startup
can be interpreted. AndroidRT answers those calls itself (`src/jni.h`,
`src/jnienv.c`, `src/jnibase.c`, and `src/dexvm.c` for the APK's own DEX):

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
* **Settings that outlive a run.** `Context.getSharedPreferences(name, mode)`
  is the store an app keeps its few lasting values in — sound on or off, the
  chosen profile, a high score — and the runtime implements it for real
  (`src/jnibase.c`): one instance per name for the whole run, as Android hands
  back; the five typed getters and `contains`; and `edit()` with
  `putString`/`putInt`/`putLong`/`putFloat`/`putBoolean`/`remove`/`clear`,
  `commit()` writing the file before it returns and answering whether it
  landed; `apply()` merges at once, so the next getter sees the value, and
  hands the file to one background writer, whose queue is flushed when the
  runtime exits (a process killed outright loses a write still in it, as
  Android's `apply()` does). If that writer cannot be started, or the run is
  already exiting, `apply()` writes on the calling thread rather than losing
  the value. Values go to `<data>/shared_prefs/<name>.xml` in Android's own
  element shapes (`<string>`, `<int value=…/>`, …), written to a temp file,
  fsynced and renamed over the old one, so a cut halfway leaves the previous
  settings and a second run reads back exactly what the first committed. A
  `clear()` drops the puts staged before it, a null `putString` is a remove
  (Android's `commitToMemory` removes a null value), and a commit with
  nothing staged answers true without rewriting the card, so a title that
  saves defensively pays nothing. A name that is a path (a separator or a
  control character) is refused instead of joined into a path — spaces are
  allowed, as Android allows them; a file over 1 MiB or one that cannot be
  read is left alone and `commit()` answers false rather than overwriting it
  with less. A `Set<String>` is stored too, in the shape Android's own file
  keeps one — `<set name="…">` with a `<string>` each, sorted — so
  `putStringSet`/`getStringSet` round-trip an app's tags or favourites, and a
  null set is a remove as `commitToMemory` takes it. `getAll()` answers Android's
  map: a `java.util.HashMap` holding every key the store has, each value in the
  type it was stored with — a `String`, a boxed `Integer`, `Long`, `Float` or
  `Boolean`, or a `Set<String>` — for values read out of the prefs file and for
  values an `apply()` staged in this process (a snapshot is taken under the
  store's lock, then boxed outside it). What the runtime cannot honour says so
  in the log instead of pretending: change listeners are Java bytecode and
  never run.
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
  (`src/oggvorbis.c` + the public-domain `src/stb_vorbis.c`), and so does MP3
  (`src/mp3dec.c` + the vendored public-domain `src/dr_mp3.h`), so a sound or
  music file in any of the three formats lands as one 48 kHz stereo sample.
  `android.media.MediaPlayer` is the music path:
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
  answering defaults — because a class defined at run time cannot be handed
  to the interpreter yet. The APK's own startup bytecode does run: see Tier 2
  below.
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
* **A fifth title, and the capability answers that are the spec's floors.**
  GameBase is Bevy 0.15 → wgpu 23 → GLES: one 94 MB Rust library, no DEX, no
  game-activity glue. It stopped at wgpu's first bind-group layout
  (`Too many bindings of type DynamicUniformBuffers in Whole pipeline, limit
  is 0, count was 2`), because the null GLES behind a GPU-less host answered 0
  for the GL ES uniform-block limits and wgpu derives
  `max_dynamic_uniform_buffers_per_pipeline_layout` from them. The numbers now
  answered are the floors the specification guarantees, not values tuned until
  the app stopped complaining: GL ES 3.0.6 §6.2 state tables for 12 vertex /
  12 fragment uniform blocks, 16384-byte uniform blocks, and 1024/896 uniform
  components per stage; GL ES 3.2's table for 60 combined blocks, 72
  uniform-buffer bindings, 8 draw buffers and 8 colour attachments; GL ES 3.1's
  for 16 vertex-attribute bindings and a 2048-byte attribute stride. The
  version string is ES 3.2 / GLSL ES 3.20 because that is what those numbers
  answer to, and because naga refuses the title's cube-array textures under a
  3.00 profile. Two gaps were host fidelity rather than runtime behaviour, and
  both are things the platform guarantees: Android window surfaces are sRGB
  (`EGL_KHR_gl_colorspace`, which wgpu turns into `supports_srgb()` — without
  it Bevy is handed linear formats only, asks for an sRGB *view* of the
  surface, and wgpu refuses because GLES has no `SURFACE_VIEW_FORMATS`), and ES
  3.2 makes float colour buffers core (`EXT_color_buffer_float`), without which
  Bevy's tonemapping pass — an `Rgba16Float` target — is not renderable. With
  them: Activity created and resumed, window 1280×720, Bevy's
  `Creating new window "Game Base"`, and **1,140 `eglSwapBuffers` in 40 s**
  (the latest campaign run; the first run of this round counted 1,020 in 60 s),
  zero undefined imports, zero panics. What is a test double, plainly: those
  frames are drawn into the null GLES, so nothing on screen was checked; the
  numbers say a renderer completed 1,140 frames, and startup under qemu takes
  ~30 s before the first one. Host tests: `tests/smoke/mockgl_test.c` asserts
  every floor above by name.
* **An SDL2 title, and the Java activity whose only job is to call `SDL_main`.**
  An SDL2 APK's launcher extends `org.libsdl.app.SDLActivity`; its Java
  `onCreate` calls `nativeSetupJNI()`, starts a thread that calls
  `nativeRunMain(library, "SDL_main", …)`, and its surface callbacks call
  `nativeSetScreenResolution`/`onNativeSurfaceCreated`. The game's entry is
  reached only through that Java, so the runtime plays the Java side itself
  (`src/sdlrun.c`): it defines `org.libsdl.app.SDLActivity` with the methods
  SDL asks it for (`getNativeSurface` answers the window's `Surface`,
  `getContext` the activity, `getDisplayDPI` the panel's metrics, and the
  window/clipboard/cursor calls are named no-ops rather than phantoms), calls
  SDL's two manager `nativeSetupJNI`s and the surface natives in
  `SDLActivity`'s order, then runs `SDL_main` on a thread of its own and
  feeds keys from the input queue as `onNativeKeyDown`/`onNativeKeyUp`.
  `src/launchkind.c` classifies the activity as `APAK_LAUNCH_SDL2` from the
  same DEX walk that finds NativeActivity and GameActivity, so the decision
  is not a package list. Proved by **Aerofoil 1.1.2**: SDL2 initialised, the
  game created its own `ANativeWindow` (1280×720) and presented **1,140
  `eglSwapBuffers` in 40 s** against the host's null GLES, no panic, no
  unresolved imports of its own. Host test: `tests/smoke/sdlapp_test.c` with
  a fake SDL2 glue (`fake_sdl2app.c`), which records that the calls arrive in
  `SDLActivity`'s order and asks Java for the Surface the way SDL's window
  code does. Julius (Caesar III) now reaches its own data-import code this
  way but has no game data in the corpus, and it is not counted as running.
* **A Java-only title used to be refused by name; Tier 2 now runs its startup.** Shattered Pixel Dungeon
  (`com.shatteredpixel.shatteredpixeldungeon`, libGDX) loads its 3240 classes
  and binds `libgdx.so` with zero unresolved imports, but its activity is
  `AndroidLauncher` — Java bytecode extending `p` extending
  `android.app.Activity`, whose `onCreate` is what calls
  `initialize(new GDXGame(), …)`. The library happens to export GameActivity's
  glue, so the runner used to take that path and wait for a native main that
  only the app's Java would have started: a silent idle. The runner now
  classifies the manifest's activity through the APK's own DEX (`GameActivity`
  → drive it, `NativeActivity` → drive it, a framework `Activity` with nothing
  native in between → the DEX interpreter). The store now writes that profile
  as **Java app — try it (experimental)** and accepts it from **Your APKs**;
  it is no longer refused by name. Measured on the real 4.0.3 APK through the
  runner: the activity's constructor completes, `onCreate` runs 24 interpreted
  calls and 236 bytecode ops, and stops at
  `java/util/regex/Pattern.compile(Ljava/lang/String;I)` — a missing framework
  class, reported as `NoSuchMethodError` and exit status 1. An earlier run also
  stopped on `java/util/HashSet`; it is now a real class (`add`, `contains`,
  `remove`, `size`, `isEmpty`, `clear`, and an iterator, with string-content
  and boxed-value equality; duplicate add, remove and isEmpty are covered by
  the fixture, as are iterator/hasNext/next, clear, isEmpty after clear, and a
  caught NoSuchElementException from an exhausted iterator), so the same
  startup executes past it. This is the tested core, not the whole JDK class.
  The methods that take another collection — `addAll`, `removeAll`,
  `retainAll`, `containsAll` and `toArray`/`toArray(T[])` — work on both
  `HashSet` and `ArrayList`, with `ArrayList(Collection)`, `lastIndexOf` and
  `addAll(index, collection)` beside them, and `HashMap` has its copy
  constructor, `putAll`, `getOrDefault` and `putIfAbsent`. Each one walks
  whatever collection or map the app passes through its own
  `iterator()`/`entrySet()`, so a `Collections` wrapper, a `Properties` or the
  app's own list works the same way, and a `Set` still de-duplicates.
  `Pattern.compile` was the stop this run measured, and it is answered now:
  `java/util/regex` is a real class over AndroidRT's own engine
  (`player/androidrt/src/jregex.c`), not over the host's POSIX `regcomp`.
  POSIX extended regular expressions are a different language — `\d`, `\w`,
  `\s`, `\b`, lazy quantifiers, `(?:...)` and `$1` in a replacement are all
  absent — and there is no `regcomp` at all on Windows, where the whole
  class used to vanish behind `#if !defined(_WIN32)`. The engine is a
  backtracking matcher over the subset Java apps use: character classes and
  their shorthands, `.`, `^`, `$`, `\A`, `\z`, `\Z`, `\b`, `\B`, capturing
  groups, `(?:...)`, lookahead `(?=)`/`(?!)`, alternation, `{n}`, `{n,}`,
  `{n,m}` with the lazy (`?`) and possessive (`+`) suffixes, inline
  `(?i)`/`(?s)`/`(?m)` flags, `\Q...\E`, and `$1`-`$9` in a replacement. It
  matches UTF-8 text by character, and a step budget plus a depth limit make
  a pattern that backtracks without bound answer "no match" instead of
  hanging the handheld. Backreferences (`\1`-`\9`, fold-aware under `(?i)`,
  failing when the group did not take part) and up to 8192 capturing groups are
  supported — the Editor APK's keyword alternation carries about a thousand, and
  the old 32-group cap turned its `Pattern.compile` into a
  `PatternSyntaxException` before its window existed. Java's property classes
  (`\p{...}`/`\P{...}`: the US-ASCII POSIX classes, the Unicode general
  categories, the binary properties such as `IsAlphabetic`/`IsWhite_Space`,
  `java.lang.Character`'s own tests such as `javaLowerCase`, and the scripts
  `IsLatin`/`sc=Greek` and blocks `InGreek_and_Coptic`/`blk=Greek`, inside a
  class or on their own) are answered now, so the F-Droid **Notes** APK
  (`org.billthefarmer.notes` 1.42, 449 classes, 1996 methods) gets past the
  `\p{Graph}` its checklist pattern carried — it used to stop in the
  pattern's constructor with `Illegal repetition near index 43`, before its
  window existed. Measured through the runner, its activity inflates its whole
  screen (`setContentView`, `Resources.getIdentifier`, `findViewById`) and
  **reaches a 1280x720 window** — 35 interpreted calls, 557 bytecode ops,
  **0 unimplemented members**, 59.9 fps, exit status 0 — since the `<merge>`
  layout, the action bar and `getIdentifier` were fixed (the layout section
  above). Its dumped first frame is its own full background with one small
  white block at the top left: the layout is laid out to the whole window,
  but the widgets that need a bitmap or a shape background are not drawn yet,
  so what is proven is the window and the tree, not the editor's real UI.
  Lookbehind, named groups
  and an unknown property name are still refused by name as a
  `PatternSyntaxException` rather than misread. `Pattern.compile` (both overloads), `Pattern.matcher`,
  `Pattern.split` (with a limit), `Pattern.quote`, `Pattern.matches`,
  `Matcher.find`/`find(int)`/`matches`/`lookingAt`/`group`/`groupCount`/
  `start`/`end`/`reset`/`replaceAll`/`replaceFirst` and
  `Matcher.quoteReplacement` are registered on every platform and share one
  implementation, and `String.split` goes through the same engine, so
  `"a.b".split("\\.")` and `"a1b".split("\\d")` answer the two pieces Java
  returns instead of a caught `UnsupportedOperationException`. The real 4.0.3
  APK was not re-run in that pass (it is the opt-in `JUKAHUB_REAL_APK` test),
  so what is proven there is the engine and its bindings on the host, not the
  title getting past that line on a handheld. `java/util/Random` is also
  reported unknown, but its null result does not stop this startup. A Java app
  that gets past these lines has a screen — the runner draws the views it builds
  — so the stop this run reports is now the one thing between it and a window.
* **Tier 2: the DEX interpreter runs a Java title's startup (`src/dexvm.c`).**
  The APK's `classes*.dex` is parsed and bound into the JNI object model, and
  a launcher activity with no native entry is run as the app's own bytecode:
  instance and static fields, virtual/direct/static dispatch (native methods
  resolve through the JNI layer), arrays, exceptions and catch handlers,
  static initialisers, `System.loadLibrary` from the staged `lib/<abi>`
  folder, and the `onCreate` → `onResume` → `onPause` → `onStop` →
  `onDestroy` lifecycle. `ANDROIDPAK_JAVA=off` disables the tier, and a title
  that never calls `setContentView` is stopped after `ANDROIDPAK_JAVA_SECONDS`
  (default 10) because there is no window to keep up. Once the app's own View
  tree is drawing, that bound comes off and the app runs until `finish()` — an
  explicit `ANDROIDPAK_JAVA_SECONDS` still bounds it. What it is not: all of
  Android. Leanback is missing, and the Resources layer reaches only as far as
  an app's own `resources.arsc` (strings, formatted strings and string-arrays)
  plus the framework objects named here, so an app that needs more stops where
  the log says. The measured real-APK proof: the F-Droid Editor
  (`org.billthefarmer.editor` 1.98, 319 classes, no native libraries) was added
  by the store itself, launched by `launchGameProfile`, and drew its own
  1280x720 window at 60 fps for the whole 35 s it was given, then exited 0 —
  the eight runtime fixes that run needed are the `ResTable_map_entry` layout in
  the array reader, `Activity.getActionBar()` answering a real bar,
  `View.getViewTreeObserver()`, `Uri.fromFile`, `Typeface.create`, the
  `TextView`/`EditText` editing methods, the subclassable
  `SimpleOnGestureListener`/`SimpleOnScaleGestureListener` classes, and the
  regex engine's group cap, backreferences and `{n,}`. An `invoke-custom` call site is executed when
  its bootstrap is `StringConcatFactory` — D8 compiles every `a + b` into one,
  so a startup that builds a message runs (the recipe form and `makeConcat`
  are both handled) — or `LambdaMetafactory.metafactory`, so a lambda or
  method reference becomes a real function object that carries its captured
  values and forwards to the implementation (a static target, a captured or
  SAM-supplied receiver, with primitive widening and boxing);
  `altMetafactory`'s marker form, a constructor implementation handle and
  `invoke-polymorphic` (MethodHandles) stay a catchable
  `UnsupportedOperationException`, classes defined at
  run time are still phantoms, and Java threads are not scheduled. Host proof: `tests/smoke/dexvm_test.c` runs a
  real DEX through the interpreter (311 checks: loops, arrays, `22b`'s
  literal and source bytes, `3rc`'s type index, sign extension, one
  `encoded_catch_handler` per `try_item`, the startup
  code's own `System.out`/`System.err` printing, `Integer`/`Long`/`Double`/
  `Float`/`Boolean`/`Character` parse and format, `String`'s trim/split/
  replace/case/compare/repeat/indexOf, `java.util.Arrays`' toString/fill/
  copyOf/copyOfRange/equals/sort, and a caught `NumberFormatException`,
  `ArrayIndexOutOfBoundsException` and `NullPointerException`, a six-word
  `filled-new-array/range`, a wide `filled-new-array`, allocation, override
  dispatch, a wide argument, sign
  extension, caught `throw` and caught `1/0`, a typed handler before a
  catch-all, encoded static values, a malformed 35c count, a NULL allocation,
  an unsupported opcode, a failed `<clinit>`, array covariance, a framework
  `invoke-static` with no receiver, a package-manager lookup, a
  packed-switch payload, two D8 `invoke-custom` concat call sites (the
  recipe form and `makeConcat`), and `LambdaMetafactory` call sites that
  build and invoke real function objects (a static lambda, a captured-argument
  lambda stored and invoked twice, that object passed to another method, a
  captured receiver's instance method, and `String::length` boxed as a
  `Function`) with a refused `altMetafactory` call site the fixture's handler
  catches, and real `java.lang.StringBuilder`/`java.util.ArrayList` use — the
  text of appends, `length`, `reverse`, and a list's `add`/`get`/`size`/
  `contains`/`remove`/`iterator`, plus a real `java.util.HashMap` —
  `put`/`get`/`remove`/`containsKey`/`containsValue`/`keySet`/`values`/
  `entrySet` with `Map.Entry` iteration, plus the text helpers every startup
  parses with — `split` on a literal separator (a regular expression is a
  catchable refusal, logged once), `replace` in both forms, `concat`,
  `compareTo`, `lastIndexOf`, `indexOf` from an index, `toCharArray`,
  `String.valueOf(char)`, `Integer.valueOf(String)`, `Integer.toHexString`,
  `Long.valueOf(String)`, `Long.toString(long)` and `Boolean.toString`, with
  Java's trailing-empty-piece rule and `NumberFormatException`/`NPE`), real
  `java.lang.Math` on Java's own edge cases (the `Integer.MIN_VALUE`/`Long`
  `abs` overflow, negative zero in `max`/`min`, `floor`/`ceil`, `round`'s ties
  and saturation, `sqrt`/`pow`, the trigonometry, `floorDiv`/`floorMod`, the
  `PI`/`E` constants), a `java.util.Random` whose seeded stream is Java's own
  48-bit LCG sequence (a reseed replays it, `setSeed` restarts it, and
  `nextInt(bound)`/`nextLong`/`nextDouble`/`nextFloat`/`nextBoolean` follow), a
  `java.util.Date` whose `getTime`/`setTime`/clock/`toString` behave like
  Java's, and `android.os.Bundle`/`android.content.Intent` extras for String,
  int, long, boolean, float, double and `String[]` — `put*`/`get*`,
  `getString(name, default)`, `containsKey`, `hasExtra`, `getExtras` — with a
  `Serializable` that is not a String, and a Parcelable, staying a catchable,
  logged-once refusal instead of a wrong value, `java.lang.System`'s
  `currentTimeMillis`/`nanoTime`, `arraycopy` in an `int[]` and in a
  `String[]` (a type mismatch caught as an `ArrayStoreException`) and
  `getenv` by name and as a `Map`, a `StringBuilder` chain plus
  `insert`/`deleteCharAt`/`substring`/`indexOf` and a reversed
  `StringBuffer`, `String.format`'s `%s %d %b %c`/width/pad/hex/
  precision/grouping forms and the `Locale` overload with an unsupported
  conversion caught as a `UnknownFormatConversionException`, an
  `ArrayList`'s `add(int, E)` and iterator `remove`, a `HashMap`'s
  `{k1=1}`/`[k1]`/`[1]`/`[k1=1]` shapes and its iterator's removal, and
  the boxed `equals`/`hashCode`/`toString` (an `Integer` never equal to a
  `Long`), and
  `run-smoke.sh` launches a Java-only APK through the real runner. The
  interpreter itself now completes that fixture — `SUCCESS: every DEX
  interpreter check passed`, 29 interpreted calls and 2,596 bytecode
  operations, 0 unimplemented members — and every value the checks read back
  (the loop's sum, the wide array's two elements, `int-to-byte`'s -1, the
  typed and catch-all handlers, the packed switch) travels through
  `apak_jniStaticGet`, out of the JNI layer. A DEX the Java compiler
  produced is the other half of the proof:
  `tests/smoke/javac/Probe.java` through javac and dx becomes a real
  `classes.dex` whose counted loop, 64-bit long, long shift, sign extension
  and two caught exceptions run on the interpreter and come back through
  JNI (`tests/smoke/javac_dex_test.c`: 55, 1099511627783, 256, -56, 1, 1)
  — which is what caught opcode `0x84` being implemented as `int-to-byte`
  when the spec says `long-to-int` (`0x8d` is `int-to-byte`). An app, not a
  bare class, is the end of that proof: `tests/smoke/javac/app/MainActivity.java`
  is an Activity built the same way, and `tests/smoke/javac_app_test.c`
  resolves its launcher from the APK manifest's MAIN/LAUNCHER intent filter
  with `apkmeta.c`, instantiates it, runs onCreate → onStart → onResume. Its
  screen is the APK's, not the code's: aapt2 (8.1.1, `ANDROIDRT_AAPT2` or the
  git-ignored `tmp/toolchain/aapt2`) compiles `res/layout/main.xml` into
  binary XML and links it against `android.jar` into `resources.arsc` and `R`,
  so `setContentView(R.layout.main)` inflates that tree,
  `findViewById(R.id.label)`/`(R.id.tap)` find the ids the XML declared, the
  TextView's text is the XML's `@string/greeting`, its 200x8 size comes from
  a real measure+layout pass over `wrap_content`, the
  `<com.example.app.CounterView>`'s `onDraw` counts the frames (1, then 2),
  and a touch injected at the inflated Button's centre `(24,60)` through the
  real input queue runs its `OnClickListener`, which rewrites the label to
  `clicked 1`; the state comes back through
  `apak_jniStaticGet`/`apak_jniVmCallStatic`: a lifecycle of 7, the Intent's
  action MAIN, one click and two drawn frames. That run found a real
  resolution bug and fixed it: aapt2 writes an empty default
  `res/layout/main.xml` beside the real `res/layout-v1/main.xml`, and
  `apkres.c` kept one chunk per type preferring the default, so the tree
  inflated with every attribute dropped (no id, no text, no layout params);
  a table now keeps every configuration of a type and resolves an id from the
  most specific one that applies to the device (`apak_resSetConfig` takes its
  sdk version and dpi) and holds the entry. The earlier pass's two fixes
  remain: `View.getWidth()`/`getHeight()` answer the view's laid-out size
  instead of the panel's, and `getLeft`/`getTop`/`getRight`/`getBottom`
  exist. The other
  four corpus titles below were not re-run for this pass; Shattered Pixel
  Dungeon 4.0.3 is the one real APK that was, and its Tier 2 stop point is
  recorded above (the table keeps its Tier 1 baseline).

* **An activity's theme feeds its widgets, not just the window: `?attr/...`
  resolves, a theme item is the fallback for an attribute the element and
  its style leave unset, and the element's own value wins (element > style
  > theme).** `activityTheme()` takes `Activity.setTheme(id)` first (it used
  to be a no-op), then the launched `<activity android:theme>` matched by
  `android:name` and scanned under `<application>` — where a real manifest
  puts it, which is the bug the first attempt exposed — then its
  `<application android:theme>`; `resolveAttr` reads a `?attr/name` through
  `resolveThemeAttr` (the theme's items via `apak_styleValue`, following a
  reference, 8 hops at most), and `attrSrcFind` falls back to the theme
  after the element and its `style`. Proof: `AppTheme`
  (`android:textColor #FFFF00FF`, `panelWidth 90dp`, `accentColor
  #FF3366CC`) and `Accented`'s `?attr/accentColor`; the app reads
  `themedWidth = 90` from `?attr/panelWidth` alone,
  `themedColor`/`colorsColor = 0xFFFF00FF`, `overriddenThemeColor =
  0xFF00FF00` and `accentedColor = 0xFF3366CC`.

* **A widget with no colour anywhere (no element attribute, no `style=`, no
  theme item) takes its class's default style — its own item, its
  `textAppearance`'s, or what a `?attr` there resolves to — the
  platform's black.** `defaultStyleAttr` maps the framework's widget style
  attributes to their classes: Button and ImageButton
  `android:buttonStyle`, TextView `android:textViewStyle`, EditText
  `android:editTextStyle` (0x0101006E), CheckBox `android:checkboxStyle`,
  RadioButton `android:radioButtonStyle`, ToggleButton
  `android:buttonStyleToggle`, ProgressBar `android:progressBarStyle`,
  SeekBar `android:seekBarStyle` and Switch `android:switchStyle`; the
  theme's item names the style, and otherwise `frameworkStyleFor` applies
  the API's own `Theme` value per attribute (`Widget.Button`, `Widget.Text-
  View` 0x01030022, `Widget.EditText` 0x01030023, `Widget.ImageButton`,
  `Widget.CompoundButton.CheckBox`/`RadioButton`, `Widget.Button.Toggle`,
  `Widget.ProgressBar`, `Widget.SeekBar`). The layouts have no such
  attribute in the API and keep today's default.
  `frameworkStyleItem` follows a style's own item, then a `?attr` item
  through the theme (`themeAttrValue`: the activity theme's item, else the
  framework's documented default — `editTextColor`/`textColorPrimary`
  `@color/primary_text_light` `#FF000000`, `textColorSecondary`
  `@color/secondary_text_light` `#8A000000`, and their inverses), then the
  style's `textAppearance` (the theme's `?textAppearance*` style, else the
  framework's `TextAppearance`/`.Medium`/`.Small`/`.Medium.Inverse`/
  `.Small.Inverse`) whose `textColor`/`textSize` sit below the theme and
  above the built-in fallback, then the parent chain (`Widget.Button` →
  `Widget`), 8 hops. It is the last source, after the theme (element >
  `style=` > theme > default style), so a Button in `AppTheme` still takes
  `#FFFF00FF`: `PlainTheme` (`parent=""`) with `res/layout/plain.xml`'s
  Button gives `plainColor = 0xFF000000`, its `plainLabel` (a TextView)
  `Widget.TextView`'s `textAppearance` → `TextAppearance.Small`'s 14sp and
  `?textColorSecondary` (`#8A000000`), its `plainInput` (an EditText)
  `?editTextColor` → `#FF000000`, and the main screen's Button
  `tapColor = 0xFFFF00FF`; `frameworkFound = 127`.

* **A theme's `parent` can be a framework style: its items then come from
  the runtime's own framework table, and the element's own value still
  wins.** `AppTheme parent="@android:style/Theme.Holo.Light"` declares
  only its extras, and the framework style (on the device, not in the APK)
  supplies `android:windowBackground` (`#FFF3F3F3`) and the
  `?android:attr/textColorPrimary` (`0xFF000000`) and
  `?android:attr/listPreferredItemHeight` (64dp) that a view names —
  `frameworkItem`'s height is 64, `frameworkColor`'s colour `0xFF000000`,
  and `frameworkOverride`'s own `#FF112233` beats the style's framework
  colour. The table also carries `Theme.Material.Light`/`Theme.Material`
  (`#DE000000` text, 48dp rows) and `DeviceDefault`, which ends in Holo,
  with a device's ids; an unknown framework theme is a miss, so a caller
  keeps today's default. The fixture links against the API-16
  `android.jar` the toolchain uses (Holo, not Material), which is why it
  proves the path with `Theme.Holo.Light`.

* **A style's `parent` can be a framework style too: its items are
  defaults after the app's own styles and before the theme.** `attrSrcFind`
  follows the style chain's end (`apak_styleEnd`) into the framework table
  (`frameworkThemeItem`) before it asks the theme — `FrameworkParent`
  (`parent="@android:style/Theme.Holo.Light"`, whose own `panelWidth 70dp`
  nothing here references) styles the app's `frameworkStyled` view with no
  own colour, and the framework
  style's `android:textColor` (`#FF000000`) wins over `AppTheme`'s
  `#FFFF00FF` — `frameworkStyledColor = 0xFF000000`. The framework table
  carries `android:textColor` too (API 16's `Theme.Light` =
  `@color/primary_text_light`), so a widget's default text colour is the
  framework's rather than white when the theme or a style supplies it.

* **A view's `style="@style/..."` is read out of the APK's
  `resources.arsc` — with every style it inherits from — and a value on the
  element itself still wins.** Real apps put their look in
  `res/values/styles.xml` and name it from the layout
  (`style="@style/Headline"`); this runtime read only the element's own
  attributes, so a styled view kept the default size, colour and 8px text.
  `applyLayoutAttrs` now reads the `style` attribute (framework id
  `0x010100dd`) through `apak_styleValue`, which walks the style's `parent`
  chain, and uses its items as the defaults for every attribute it applies
  (`android:id`, `orientation`, `gravity`, `layout_gravity`, `background`,
  `src`, `text`, `textColor`, `textSize`, `padding` and its four sides,
  `layout_width`/`layout_height`, `layout_weight`, `visibility`), while the
  element's own value is read first and wins. `TextView.getTextSize()`
  answers the inflated size in px and `getCurrentTextColor()` the inflated
  colour (or the draw pass's white) instead of a phantom 0 and a missing
  method. Proof: `Headline` inherits `Base` (120dp x 24dp) and adds
  `textColor #FFFFA000` and `textSize 20sp`; the app reads back
  `styledWidth = 120`, `styledHeight = 24` (from the parent, so the chain is
  exercised), `styledColor = 0xFFFFA000`, `styledSize = 20.0`, and
  `overriddenWidth = 40`/`overriddenHeight = 12` from an element that sets
  its own size over the same style.

* **`org.json` is real, so a server's reply or a saved setting is data, not a
  null.** Almost every Java app decodes a reply, a saved file or a settings
  blob with `org.json`, and the class table declared `JSONObject` and
  `JSONArray` as phantoms — every `getString()` answered null and the reply
  looked empty. Now `new JSONObject(String)` / `new JSONArray(String)` parse
  (objects, arrays, and strings with `\" \\ \/ \b \f \n \r \t` and
  `\uXXXX`; an integral number that fits an `int` is an `Integer`, one that
  fits a `long` a `Long`, anything else a `Double`; `true`/`false`/`null`),
  `get`/`getString`/`getInt`/`getLong`/`getDouble`/`getBoolean`/
  `getJSONObject`/`getJSONArray` throw Android's `JSONException` for a
  missing key ("No value for …") or a value of the wrong type ("Value … at …
  of type … cannot be converted to …"), the `opt*` getters answer their
  default (`NaN` for `optDouble`, `""` for `optString`), `has`/`isNull`/
  `length` answer the stored pairs, `put` (every primitive, and by index on an
  array) stores, replaces, appends and removes a null, `remove` answers the
  removed value, `keys()` walks the names in insertion order through a real
  `org/json/JSONObject$Keys` iterator (`remove()` is a catchable
  `UnsupportedOperationException`, because the walk is a snapshot), `names()`
  answers the key list as a `JSONArray`, and `toString()`/`toString(n)` write
  compact/indented JSON (Java's number text, the escapes Android's writer
  names, and a printable non-ASCII character as itself). An explicit JSON null
  is a present key whose value is null, so `has`/`isNull` are true and
  `optString` answers its fallback — which is what an app's `!= JSONObject.NULL`
  intends, since Java's sentinel is a static field this runtime does not
  carry. Host proof: `tests/smoke/json_test.c` drives all of it through
  `apak_jniCallMethod` (78 checks, ending "SUCCESS: every org.json check
  passed"), pinning the two exception texts and a settings round trip. Not
  checked: no Java APK that parses JSON was launched here, so what is proven
  is the runtime's own classes, not an app on a handheld.

### The APK corpus, measured title by title

Every APK in the test corpus, classified from its manifest activity through the
APK's own DEX, then either run or refused. Frames are `eglSwapBuffers` lines
from that run's log (the counter logs #1–#3, then every 60th, so each number is
a floor, not an exact count). Unresolved is the loader's own count for that run.

In the Tier 1 round twenty-five titles ran and five were bytecode, refused by name (Tier 2 now starts those five; see the Tier 2 note above). Every frame count below is the
last `eglSwapBuffers` line of the named log (saved in the campaign's qemu work tree);
`window` is the count of `eglCreateWindowSurface … native=ANativeWindow(…)` lines, so a
row with `window 0` would not be a title that ran. Each log also reports
`undefined symbols: 0` and no panic, except Aerofoil: its log reports 23
unresolved imports, all GLES1 fixed-function entry points that `libSDL2.so`
imports for a renderer path its GL2 display driver never calls (this host has no
`libGLESv1_CM.so`); the missing-symbol policy answers them 0, and the game's own
library imports nothing unresolved.

| Title (APK) | Package, manifest activity | Log | Frames | Window |
|---|---|---|---|---|
| FlappyBird (`FlappyBird-signed.apk`) | `com.flappybird.game`, `android.app.NativeActivity` | `flappy-b.log` | **596,340** / 25 s | 1 |
| Alex vs Bus (`alexvsbus.apk`) | `com.github.m374lx.alexvsbus`, `com.github.m374lx.alexvsbus.NativeLoader` | `r2-alexvsbus.log` | **66,060** / 40 s | 1 |
| SuperTuxKart 1.4 (`stk.apk`) | `org.supertuxkart.stk`, `org.supertuxkart.stk.SuperTuxKartActivity` | `stk-x2.log` | **25,080** / 240 s | 1 |
| Raylib Flying Blocks (`raylibgame.apk`) | `oostap2.raylib.flyingblocks`, `android.app.NativeActivity` | `r2-raylibgame.log` | **13,320** / 40 s | 1 |
| Penguin Dash (`penguin.apk`) | `com.anathemasit.penguindash`, `android.app.NativeActivity` | `r2-penguin.log` | **8,100** / 120 s | 1 |
| Raylib Bowling Alley (`RaylibBowlingAlley2026.apk`) | `com.example.raylibbowlingalley2026`, `com.example.raylibbowlingalley2026.MainActivity` | `r2-RaylibBowlingAlley2026.log` | **4,920** / 45 s | 1 |
| Raylib Arctic Outpost (`RaylibArcticOutpostSurvival2026.apk`) | `com.example.raylibarcticoutpostsurvival2026`, `com.example.raylibarcticoutpostsurvival2026.MainActivity` | `k-RaylibArcticOutpostSurvival2026.log` | **3,840** / 45 s | 1 |
| Freeminer 5.17.0 (`org.freeminer.freeminer_5170000.apk`) | `org.freeminer.freeminer`, `org.freeminer.freeminer.MainActivity` | `fm-a.log` | **3,120** / 120 s | 1 |
| SuperTux 0.6.3.23 (`SuperTux-0.6.3.23.apk`) | `org.lethargik.supertux2`, `org.lethargik.supertux2.MainActivity` | `st-t.log` | **2,940** / 150 s | 1 |
| Raylib Battle Kart Arena (`RaylibBattleKartArena2026.apk`) | `com.example.raylibbattlekartarena2026`, `com.example.raylibbattlekartarena2026.MainActivity` | `k-RaylibBattleKartArena2026.log` | **2,580** / 45 s | 1 |
| Raylib Breakout Lab (`RaylibBreakoutLab2026.apk`) | `com.example.raylibbreakoutlab2026`, `com.example.raylibbreakoutlab2026.MainActivity` | `r2-RaylibBreakoutLab2026.log` | **2,520** / 45 s | 1 |
| Runner (`runnergame.apk`) | `com.mahmoud.deno`, `com.mahmoud.deno.NativeLoader` | `r2-runnergame.log` | **2,340** / 40 s | 1 |
| OpenTrail (`opentrail.apk`) | `com.danheskett.opentrail`, `com.danheskett.opentrail.OpenTrailActivity` | `r2-opentrail.log` | **2,280** / 40 s | 1 |
| OpenSweeper (`opensweeper-build-24-android-arm64.apk`) | `com.danheskett.opensweeper`, `com.danheskett.opensweeper.OpensweeperActivity` | `sweeper-c.log` | **2,220** / 40 s | 1 |
| Raylib Asteroid Salvage (`RaylibAsteroidSalvage2026.apk`) | `com.example.raylibasteroidsalvage2026`, `com.example.raylibasteroidsalvage2026.MainActivity` | `r2-RaylibAsteroidSalvage2026.log` | **2,040** / 45 s | 1 |
| Raylib Battle City (`raylibbattlecity.apk`) | `com.example.raylibbattlecity`, `com.example.raylibbattlecity.MainActivity` | `r2-raylibbattlecity.log` | **1,920** / 40 s | 1 |
| Raylib Bomberman 1983 (`RaylibBomberman1983Lite.apk`) | `com.example.raylibbomberman1983lite`, `com.example.raylibbomberman1983lite.MainActivity` | `r2-RaylibBomberman1983Lite.log` | **1,800** / 45 s | 1 |
| Raylib Arcade Factory (`RaylibArcadeFactoryDefense2026.apk`) | `com.example.raylibarcadefactorydefense2026`, `com.example.raylibarcadefactorydefense2026.MainActivity` | `k-RaylibArcadeFactoryDefense2026.log` | **1,740** / 45 s | 1 |
| Sonic Robo Blast 2 2.2.13 (`srb2.apk`) | `org.stjr.srb2`, `org.stjr.srb2.SRB2Game` | `srb-i.log` | **1,500** / 90 s | 1 |
| Glory of Rome (`gloryofrome.apk`) | `com.danheskett.gloryofrome`, `com.danheskett.gloryofrome.GloryOfRomeActivity` | `r2-gloryofrome.log` | **1,440** / 30 s | 1 |
| Cataclysm: DDA 0.I-1 (`cdda-android-x64.apk`) | `com.cleverraven.cataclysmdda.experimental`, `com.cleverraven.cataclysmdda.SplashScreen` | `cdda-i.log` | **1,140** / 90 s | 1 |
| GameBase (`gamebase.apk`) | `com.gamebase.game`, `android.app.NativeActivity` | `r2-gamebase.log` | **1,140** / 40 s | 1 |
| Aerofoil (`Aerofoil-1.1.2-android.apk`) | `org.thecodedeposit.aerofoil`, `org.thecodedeposit.aerofoil.GpActivity` | `s1-aerofoil.log` | **1,140** / 40 s | 1 |
| Cedinia (`cedinia.apk`) | `io.github.qarmin.cedinia`, `android.app.NativeActivity` | `r2-cedinia.log` | **960** / 20 s | 1 |
| Luanti 5.18 (`net.minetest.minetest_5180000.apk`) | `net.minetest.minetest`, `net.minetest.minetest.MainActivity` | `lua-t.log` | **1,920** / 40 s | 1 |

The five bytecode titles in the Tier 1 round, each refused before any native code could
start — exit status 3, the activity named, and the reason. Tier 2 now starts an
activity whose class is in the APK's DEX; these measurements are kept as the
Tier 1 baseline and were not re-run, except Shattered Pixel Dungeon, whose
Tier 2 run is recorded above.

| Title (APK) | Package, manifest activity | Log | Out-of-scope reason | Result |
|---|---|---|---|---|
| Shattered Pixel Dungeon (`spd.apk`) | `com.shatteredpixel.shatteredpixeldungeon`, `com.shatteredpixel.shatteredpixeldungeon.android.AndroidLauncher` | `h-spd.log` | Java bytecode activity (`AndroidLauncher`/`GameActivity`), no native entry point | exit **3** |
| GLXY (`com.kaeruct.glxy_23.apk`) | `com.kaeruct.glxy`, `com.kaeruct.glxy.AndroidLauncher` | `h-com.kaeruct.glxy_23.log` | Java bytecode activity (`AndroidLauncher`/`GameActivity`), no native entry point | exit **3** |
| Rocket Guardian (`atm.rocketguardian_1.apk`) | `atm.rocketguardian`, `atm.rocketguardian.AndroidLauncher` | `h-atm.rocketguardian_1.log` | Java bytecode activity (`AndroidLauncher`/`GameActivity`), no native entry point | exit **3** |
| Tensy (`se.voxelmanip.tensy_2.apk`) | `se.voxelmanip.tensy`, `se.voxelmanip.tensy.GameActivity` | `h-se.voxelmanip.tensy_2.log` | Java bytecode activity (`AndroidLauncher`/`GameActivity`), no native entry point | exit **3** |
| Meritous (`net.asceai.meritous_4.apk`) | `net.asceai.meritous`, `net.asceai.meritous.MainActivity` | `h-net.asceai.meritous_4.log` | Java bytecode activity (`AndroidLauncher`/`GameActivity`), no native entry point | exit **3** |

In that round all five exited 3 before any native code ran: 0.39 s (Meritous),
0.57 s (Tensy), 0.57 s (GLXY), 0.72 s (Rocket Guardian) and 4.37 s for Shattered Pixel
Dungeon on a cold APK cache — those wall clocks include the harness's own unzip and the
loader's APK indexing, which is why the first run of a large APK is slower. Each prints:

After the present-path mutation was reverted, four titles were re-run with the
rebuilt loader to show the earlier numbers still hold: Cedinia 960 frames / 20 s
(table: 960), Glory of Rome 1,440 / 30 s (1,440), OpenTrail 2,220 / 40 s (2,280
— 2.6 % lower, machine load) and Raylib Flying Blocks 23,460 / 40 s (13,320 —
73 % higher; it renders as fast as the host lets it, so its count moves with
load rather than with the runtime). All four kept a non-null window, 0 unresolved
symbols and no panic; the table's numbers stay the numbers of the logs it names.


The Tier 1 refusal looked like this (Tier 2 replaces it with the interpreter's
line when the class is in the DEX):

```
[androidrt] <package>: activity <class> is Java bytecode, not a NativeActivity or
[androidrt]   GameActivity — its native library exports no entry point and this
[androidrt]   runtime executes no bytecode, so there is nothing to start.
[androidrt]   refusing by name instead of idling: out of Tier 1 scope.
```

### Candidates this pass that did not reach frames

Five more titles were fetched and driven through the same ARM64 runner. Each stopped
for a reason the run itself names; none is a hand-wave, and the log that shows it is
in the same qemu work tree:

| Title (APK) | What it is | Log | What stopped it |
|---|---|---|---|
| NetHack-Android 3.6.6-2 (`NetHack-3.6.6-2-unstable.apk`) | `com.tbd.forkfront.ForkFront`, the ForkFront Java UI over `libnethack.so` | `nh-g.log` | Refused by name: the activity is Java bytecode, and the native library exports only two JNI entries (`Java_com_tbd_forkfront_NetHackIO_RunNetHack`, `…SaveNetHackState`) with no drawing, no `ANativeWindow` and no `SDL_*` symbol in it — every cell it shows is drawn by Java |
| NetHack 5.0 r13 (`app-arm64-v8a-release.apk`) | The maintained NetHack 5.0 port, same ForkFront front end | `nh5.log` | Same refusal and the same shape: `libnethack.so` exposes only the two `NetHackIO` JNI entries |
| Slash'EM 2.6.6 (`slex-2.6.6.apk`) | `com.tbd.forkfront.ForkFront` again | `slex.log` | Same Java-UI refusal; its only native code is `lib/armeabi/libslex.so` — 32-bit, so an arm64 loader has nothing to call even if the UI were playable |
| OpenJazz 20260301 (`OJ-20260301-debug.apk`) | SDL2, `libOpenJazz.so` | `oj-g.log` | Past the audio-device call now (the Java audio list is answered, and SDL opens its native path): it runs its path list and stops with `Unable to find game data files` — Jazz Jackrabbit's data is not in the APK, so this is the data refusal, not a runtime gap |
| Prehistorik 2 0.4.0 (`pre2-v0.4.0-arm64-v8a.apk`) | python-for-android build over SDL2 | `pre2-a.log` | Logs `Initializing Python for Android` and dies: the app's real entry is CPython, which this runtime does not embed |

Two of those are one class: SDL 2.28+ calls back into Java for audio device enumeration,
and a `null` answer is not survivable. The device list is the next Java side to play;
neither title is counted as running until its own log shows frames.

One class under them was closed here. Modern SDL2 no longer needs Java to *play* audio:
the Java backend answers `null` and dies, but SDL2's own `aaudio` driver talks to
`libaaudio.so`, which this runtime already provides. It refused to open, though, with
`Couldn't load AAUDIO function AAudioStream_read` — the driver resolves every entry
point at open time, so a missing read failed the output stream too. `src/aaudiosim.c`
exports it now, answering `AAUDIO_ERROR_UNIMPLEMENTED` for a real capture request
(never silence passed off as recorded audio), and `oj-f.log` shows an SDL2 title
getting past audio initialisation with it. The Java audio-device list it asks for next
is still unimplemented, which is what that table row records.

A second class closed in this pass is the **Java shell around a bundled engine**.
The DEX walk can only see an activity's superclass chain, so an app whose manifest
activity is its own Java class used to be refused even when the library it ships
exports SDL's own natives: Luanti's `net.minetest.minetest.MainActivity` is plain
Java, `libluanti.so` carries SDL2 inside it and exports
`Java_org_libsdl_app_SDLActivity_nativeRunMain` plus `main`, and the Java side only
ever started it. `src/launchkind.c` now resolves that shape
(`apak_launchKindResolve`: a Java-only activity whose main library exports
`SDL_main` or SDL's `nativeRunMain` is SDL2, not a refusal) and the runner asks the
library before refusing; a library's SDL symbols never reclassify a NativeActivity
or GameActivity title. `tests/smoke/launchkind_test.c` covers all three cases and
`run-smoke.sh` asserts the two that matter. With the title classified, the engine
calls back into its activity for the things the Java shell used to return: its own
path getters (`getUserDataPath`, `getCachePath`) and panel metrics
(`getDisplayWidth`, `getDisplayHeight`, `getDensity`). `src/jnienv.c`'s phantom
answers now answer those by shape — a `get*()String` naming Cache/External/a
path-directory gets the runtime's matching directory, a `get*()I` naming
Width/Height gets the panel, `getDensity` the panel's dpi/160 — because null and
zero are not "no information": Minetest aborts on `!path_cache.empty()` and on a
zero-sized display.

The first run in that state died before any `egl*` call, and the runner's signal
report named the call: `[androidrt] crash: signal 11 at pc
0x… (libluanti.so+0x100e694 in PLATFORM_hid_init+0x54), lr 0x… (…+0x100e678 in
PLATFORM_hid_init+0x38), fault address (nil)` followed by `x0 0x0` (`lua-l.log`).
`PLATFORM_hid_init` is SDL2's bundled HIDAPI Android backend; qemu's `-d in_asm`
shows `blr x8` after `ldr x8,[x0]` / `ldr x8,[x8,#0x20]`, i.e. `AttachCurrentThread`
(JavaVM slot 4) on the null `g_JVM` that `hid_init()` attaches with. `g_JVM` is
only ever set by `Java_org_libsdl_app_HIDDeviceManager_HIDDeviceRegisterCallback`,
which SDL's Java `HIDDeviceManager.acquire(this)` calls from `SDLActivity.onCreate`
— a Java step this runtime was not performing, so the static stayed null.

`src/sdlrun.c` now plays that class too: it defines
`org/libsdl/app/HIDDeviceManager` (`initialize` reports no USB/Bluetooth HID
devices, `openDevice` false, the report methods `-1`/false, `closeDevice` a no-op)
and calls the library's own exported `HIDDeviceRegisterCallback` with an instance
before `SDL_main`, exactly where Java does. The line in the run is
`[androidrt][sdl] HIDDeviceManager registered (no USB/Bluetooth HID devices on this host)`.
The rule is by shape — every SDL2 title gets the manager — so no package is special-cased.
The manager's native half is called in *every* loaded library that exports it, not just
the first one found: an APK that ships SDL as its own `libSDL2.so` (Cataclysm: DDA,
SRB2) can carry the Java glue twice — once in that library and once linked into the
app — and each copy keeps its own hidapi statics, so one call leaves the other copy's
`g_JVM` null. Cataclysm reproduced exactly that until every exporter answered.

With the VM in place the engine initialised video (its Irrlicht shader and audio
stages appear in the log) and then stopped in its own first-run asset install:
no `client/shaders`, no `Arimo-Regular.ttf`, no `builtin/`, because Luanti ships
that tree as `assets/assets.zip` and its `MainActivity` unpacks it into the app's
data directory on first launch. `src/runner.c` now performs that install by shape
too: if the APK has `assets/assets.zip`, it is unpacked once into the data
directory the game is given, with `[androidrt] assets: installing assets/assets.zip
into … (the app's Java does this on first run)` / `assets.zip installed` and a
`.androidrt-assets-ok` marker so later launches skip it.

After those two Java-side steps Luanti runs: `[mockgpu] eglCreateWindowSurface
config=0 native=ANativeWindow(1280x720) (0x1198300)` and `eglSwapBuffers #780` in
30 s (`lua-p.log`, the run that also logged `assets.zip installed`), then
`#1,920` in 40 s in `lua-t.log`, the corpus table's row, whose data directory was
already installed (the harness kept it, because writing several thousand small
files through the 9p mount dominates a 40 s window). One non-null window, no
crash line in either. Luanti is also the one title whose log carries unresolved
symbols — twenty GL ES 1.1 fixed-function and OES names (`glOrthof`, `glColor4f`,
`glVertexPointer`, `glGenFramebuffersOES`, `glShaderBinary`, …) that this host's
null GLES does not implement and the loader answers with zero while Irrlicht's
ES2 shader path presents; a device's `libGLESv1_CM` has them. Everything else
resolves (`wcslcpy`/`wcslcat`, which the run asked for, are now in the runtime's
libc shim, as bionic has them).

### A title's own signal handler no longer hides the fault

Cataclysm, SuperTux and SRB2 each install their own SIGSEGV/SIGBUS handler, and the
runtime's reporter used to hand the fault straight back before it named it, so their
logs read "died in its own handler" with no frame. `src/bioniccompat.c` now intercepts
`sigaction` and `signal` for SIGSEGV/SIGBUS/SIGILL/SIGFPE/SIGABRT, records the title's
action and keeps the runtime's reporter installed. When a fault arrives the reporter
prints the faulting pc, the enclosing function and the register file first, then
restores the title's action and returns, so the faulting instruction re-fires into the
title's handler exactly as it would on a device. That is how SuperTux's
`FL_FindLocale+0x7c`, CDDA's `PLATFORM_hid_init+0x50` and SRB2's stack-canary failure
were named rather than guessed.

One of the two titles the naming unblocked then failed in a shared place. With video
up, SRB2 aborted in `__stack_chk_fail`, and the runtime's own message named the caller:
`libSDL2.so+0x3ba34`, SDL's `aaudio_DetectBrokenPlayState`. The AAudio shim was the
cause — `AAudioStream_getTimestamp` has two shapes, API 26/27's
`(stream, clockid, int64_t *framePosition, int64_t *timeNanoseconds)` and API 28+'s
single `AAudioTimestamp *`, and SDL2 calls the older one, so the 16-byte struct write
ran over the caller's stack canary (the second out-parameter's stack slot). The shim
reads the fourth argument register at entry to tell the shapes apart and writes the two
separate words for the legacy call. With that fixed SRB2 presents
`eglSwapBuffers #1,500` in 90 s (`srb-i.log`) and Cataclysm `#1,140` in 90 s
(`cdda-i.log`), each behind a non-null `ANativeWindow(1280x720)` and with no crash line.

SuperTux's fault was not the game's either, and naming it was what made it fixable.
`FL_FindLocale` reads `LC_ALL`, `LC_MESSAGES`, `LANG` and `LANGUAGE` and trims each
value with `isspace`, which on Android goes through `_ctype_`. bionic declares that
symbol as a *pointer* to the 257-byte table (`extern const char* _ctype_;`), and the
runtime was exporting the array itself under that name, so the title's
`ldr x22, [x8]` loaded the table's own first eight bytes — `0x2020202020202000`, the
flags for NUL and the control characters — as if they were a table address, and the
next `ldrb w8, [x22, 'e' + 1]` faulted with a null fault address. The register dump
added to the reporter during this pass is what showed it: the GOT slot held the right
pointer while `x22` held the table's contents. `src/bioniccompat.c` now exports
`_ctype_`, `_tolower_tab_` and `_toupper_tab_` as pointer variables to the tables,
which is the shape Android's own headers compile against, and the smoke suite's
`fake_bionic.c` declares them the same way. SuperTux 0.6.3.23 then opens a non-null
`ANativeWindow(1280x720)` and presents `eglSwapBuffers #2,940` in 150 s with no crash
line (`st-t.log`): the twenty-fourth title, and the one that proves the ctype shape
matters for any title whose libc is bionic's.

SuperTuxKart's fault was the null GLES's, twice, and both times the double answered a
capability it had advertised. Irrlicht reads the version two ways: the `GL_VERSION`
string (which said `OpenGL ES 3.2 mockgles unnamed`) and, on ES 3, the
`GL_MAJOR_VERSION`/`GL_MINOR_VERSION` integers. The integers fell through the
double's `default:` and answered 0, so the game logged `OpenGL version: 0.0` beside a
correct version string and quit with `OpenGL: OpenGL version is too old!` after about
1,100 presented frames. The double now answers 3 and 2, the same version its string
claims, and `tests/smoke/mockgl_test.c` checks that the string, the two integers and
the GLSL 3.20 version agree. The second was a map: `SP::SPMeshBuffer::uploadGLMesh`
received the `glMapBufferRange` pointer for a vertex range and wrote its 12-byte
vertices at offsets 0 and 8; the double returned NULL, so `str w10, [x21, #8]` faulted
at address 0x8. GL ES 3.0 §2.10 makes a map call return a usable pointer (NULL only on
running out of memory), so the double now hands out a zeroed scratch region grown to
the requested length for `glMapBufferRange` and `glMapBuffer`. With both, SuperTuxKart
1.4 opens `ANativeWindow(1280x720)`, installs its own 5,118-file `assets/` tree into
the app's external files directory through its `AssetsAndroid` extractor (no
user-supplied data), and presents `eglSwapBuffers #25,080` in 240 s with no crash line
(`stk-x2.log`): the twenty-fifth title, and the first to need the double's *integers*
to match its string.

The NetHack family is the boundary of that rule, and it is a real boundary, not a
launcher gap: `libnethack.so` contains no `ANativeWindow`, no `egl*` and no `SDL_*`
symbol at all — its only exports are `Java_com_tbd_forkfront_NetHackIO_RunNetHack`
and `…SaveNetHackState`, and ForkFront draws every cell in Java. Starting those
engines would mean running their Java UI, which is a bytecode interpreter, not a
launch kind. Tier 2 runs their Java now, and the store adds them as **Java app —
try it (experimental)**; ForkFront draws every cell in Java, so the views it
builds are the screen the runner draws, and the log still names where it stops.

### The null native window, and where it came from

Every one of these titles used to reach EGL as `eglCreateWindowSurface(display,
config, NULL)`. The titles were not at fault: the lifecycle log shows the window
being handed over (`onNativeWindowCreated 1280x720`) and the app's own glue
acquiring it (`ANativeWindow_acquire(0x…)`). The handle was lost one layer
later, inside the present layer: with no framebuffer to describe — a GPU-less
host, or a device whose fbdev the runtime could not open — `eglpresent.c`
passed `P.nativeWindowValue`, the *fbdev* `{uint16 width, height}` description,
which is NULL exactly when there is no fbdev. The title's own `ANativeWindow`,
a perfectly valid surface target, was dropped right before EGL saw it, and a
real driver answers that with `EGL_BAD_NATIVE_WINDOW`.

The fix is one line of intent: when there is no framebuffer description to
give, the window the title brought is what goes to EGL, and the log says so —
`no framebuffer to describe — the title's own ANativeWindow 0x… goes to EGL`.
The null GLES then stopped guessing too: it asks the platform API
(`ANativeWindow_getWidth`/`getHeight`, exported by the runtime) and prints
`eglCreateWindowSurface config=3 native=ANativeWindow(1280x720) (0x116d350)`.
A title that genuinely passes `EGL_NO_NATIVE_WINDOW` now reads
`native=null (nil)`, which is distinguishable from the runtime having no window
(the lifecycle log then has no pointer at all). Host tests: `fake_game.c`
registers `onNativeWindowCreated` and asserts the handle, its size through the
platform API, and that `activity->window` agrees — that runs in the smoke
suite's lifecycle sections.

Twenty of those twenty-five titles would look "unknown" to a test that trusted the
manifest's activity string: `…alexvsbus.NativeLoader`, `com.mahmoud.deno.NativeLoader`,
`…gloryofrome.GloryOfRomeActivity`, `…opentrail.OpenTrailActivity`,
`…opensweeper.OpensweeperActivity`, `org.stjr.srb2.SRB2Game`,
`com.cleverraven.cataclysmdda.SplashScreen`, `org.lethargik.supertux2.MainActivity`,
`org.supertuxkart.stk.SuperTuxKartActivity` and the eight
`com.example.raylib*` `MainActivity` classes are the APK's own classes, not
`android.app.NativeActivity`. They are native because their chain reaches
`android.app.NativeActivity` or, for the SDL-shaped ones, passes through
`org.libsdl.app.SDLActivity`, both of which `src/launchkind.c` follows and
`tests/smoke/launchkind_test.c` covers with the Alex vs Bus class. The five
bytecode titles reach `AndroidLauncher`/`GameActivity` classes that never lead
there, and say so by name.

None of those frames is a claim about pixels: they are presented into the null
GLES behind a GPU-less host (see the real/stub/test-double note below). What the
runs do prove is that each title's own renderer reached its swap call that many
times with its imports bound and no panic.

That decision is no longer a hand-verified anecdote: `src/launchkind.c` holds
the rule (walk the activity's superclass chain through the APK's DEX: end at
`GameActivity` → drive it, at `NativeActivity` → drive it, at a framework
`Activity` with nothing native in between → refuse), and
`tests/smoke/launchkind_test.c` checks it against a synthetic class table shaped
exactly like the DEX index's answers, inside the smoke suite.

### The smoke suite's Linux half, and the three defects the skip hid

`tests/smoke/run-smoke.sh` used to end on this machine with "SKIP: bionic
loader, looper/input and present-layer suites need Linux" after 48 cases — the
MinGW subset. Building the Linux half for the first time found three real
defects, all now fixed:

1. **`src/vulkan.c` had never compiled.** It names `VkInstance`/`VkDevice` in
   the two proc-address shims and includes no Vulkan header: the NDK's
   `vulkan/vulkan.h` is not in the file, and a host without `libvulkan-dev` has
   no such type. The two handles are now declared in the file when the header is
   absent (they are opaque `VK_DEFINE_HANDLE` pointers the shim only forwards),
   so the loader builds with or without Vulkan headers.
2. **The present-layer assertions encoded the bug that was fixed last round.**
   `present-native` required `native=null`, and the fbdev cases expected
   `native=OTHER(1280x720)` from the mock's old unconditional `{uint16 width,
   height}` read. The native backend now asserts the window that reached EGL
   (`native=ANativeWindow(1280x720)`) *and* `expect_not … native=null`, and the
   fbdev cases declare the framebuffer they model (`MOCKGPU_FBDEV_SIZE=
   1280x720` / `1024x768`), so the fbdev contract is compared against a stated
   geometry instead of inferred from bytes.
3. **The relocation count compared the wrong thing.** readelf's "contains N
   entries" under-counts a `DT_RELR` bitmap: glibc's `libc.so.6` is 147 RELA
   entries plus 32 RELR words that expand to 1,067 relocations. The harness
   summed the section headers (179) and compared that with the reader (1,214).
   It now counts readelf's expanded relocation rows — what the runtime actually
   applies — and the two agree on libc, libm and libz.

How it runs here: on the Windows host `sh tests/smoke/run-smoke.sh` now
re-executes itself inside the WSL distribution that has `cc`, `readelf` and
`file` (default `Ubuntu-24.04`; `ANDROIDRT_SMOKE_WSL=<distro>` chooses one,
`ANDROIDRT_SMOKE_WSL=no` keeps the MinGW subset) and reports that run's status.
This machine's distribution is Ubuntu 24.04 with `build-essential`, `file` and
`python3` installed (`wsl --install -d Ubuntu-24.04` puts it there); the suite
needs `cc`, `readelf` and `file`, and says so plainly when a distribution has
none of them instead of pretending to test.
The measured run this round, on Ubuntu 24.04 in WSL (gcc 13.3, binutils 2.42,
file 5.45):

```
== smoke: 452 passed, 0 failed, 0 skipped (logs in …/tests/smoke/tmp) ==
```

Exit 0. The Meritous APK is in `tmp/apkstore-trial` for this run. Without it
the suite reports 440 passed / 0 failed / 1 skipped and exits 2, because a
skip is never counted as a pass; the Java fixture's checks still run either
way (47 at that round, 254 now that the startup code's own log prints,
number parse/format, `String` search/case/repeat, `java.util.Arrays`'
`toString`/`fill`/`copy`/`equals`/`sort`, `Character`'s ASCII classes and the caught
`NumberFormatException`/`ArrayIndexOutOfBoundsException`/`NPE` are included
too, with lambdas, `StringBuilder`/`StringBuffer`,
`ArrayList`, `HashMap`, the text helpers, `Math`, `Random`, `Date`, the
Bundle/Intent extras, `System` and `String.format`). The current
suite is **650 passed, 0 failed, 0
skipped**. This round added
the SharedPreferences section — the platform store driven through the `JNIEnv`
tables, then the same binary run a second time with `--prefs-reload`, so a
setting committed by one process and read by the next is measured rather than
claimed — and the services test now opens two preference files, checks
Android's own XML element shapes, refuses a path-looking name, and drives
`apply()`: the value is readable the moment it returns, a commit that follows
writes the newer map rather than dropping the applied key, and a write still
queued on a second file at process exit is flushed for the next run; a third
run drives `apak_prefsFlush()` itself — the function the runner calls before
`_exit` — and checks the inline fallback an apply() takes with the writer
stopped. That run reports 90 checks in its first phase (89 on the Windows
subset, where a `stat`-based check is compiled out), 59 after the restart,
and 51 in the flush-mode run; 3 of those 51 are the new flush checks. The
suite reports 452. It covers the bionic loader (ELF reader against real
libc/libm/libz, the APS2 decoder, NDK-stub games, the trap/zero/strict
policies), the
`android_native_app_glue` looper/input/choreographer contract, the EGL present
layer against the mock libEGL/libgbm/libdrm (gbm, native, stock-firmware
defaults, the SDL-hosted backend and both automatic fallbacks), and the
ALooper/AInputQueue, surface and OpenSL ES probes all executing their
assertions. The MinGW subset is untouched and still passes when it is asked for
(`ANDROIDRT_SMOKE_WSL=no`: 48 passed, 0 failed, 1 skipped — the Linux half
it cannot run — exit 2).

#### Store launch tests: default fixtures, and the Go skips that remain

`player/apkstore_launch_test.go` now runs both store paths without any
`JUKAHUB_*` environment. `TestApkStoreJavaProfileLaunchesRealChild` builds the
host runner and `libhelper.so` from `androidrt/src` through WSL on Windows (or
the local `cc` on Linux), adds `androidrt/tests/store-fixtures/java-fixture.apk`
through `apkStoreAddProfile`, reads the profile back from the Games catalog,
launches it through `launchGameProfile`, and checks the child's observed
`mainlib=`, `java helper=lib/arm64-v8a/libhelper.so`,
`libdir=<stage>/lib/arm64-v8a`, `bound 9 classes (16 with bytecode)` and exit 0.
The Java fixture's helper is deliberately entry-less, so the store keeps the
profile on the Java tier while still giving the interpreter a real ABI
directory. `TestApkStoreNativeProfileLaunchesRealChild` takes
`native-base.apk` (its manifest names `android.app.NativeActivity`) plus
`libfixture.so` through the same store -> profile -> Play path; the child prints
`NATIVE_FIXTURE mainlib=lib/arm64-v8a/libfixture.so` and the staged root it
received, and those lines are the assertions. The focused
`androidPakMainLib`/`buildAndroidPakCommand` check (a profile base name must
never be exported) remains in the Java test. The committed APKs are
reproducible with `player/androidrt/tests/store-fixtures/make-fixtures.sh`
(which calls `python3 player/androidrt/tests/smoke/mkdex.py <out> [activity]`);
the runner and native/helper `.so` files are built by
`player/androidrt/tests/store-fixtures/build.sh`. A host with no WSL compiler
and no local Linux `cc` fails these tests with that reason rather than
silently skipping them. The opt-in `TestApkStoreRealShatteredPixelDungeonLaunch`
skips when `JUKAHUB_REAL_APK` or `JUKAHUB_ANDROIDRT_TEST_LOADER` is unset and
still checks the exact `Pattern.compile` stop, 24/236 counts and exit 1.

A clean `go clean -testcache && go test -count=1 ./...` on this Windows host
with no `JUKAHUB_*` set reached only the expected platform/external skips. The
skip list is named here because a skip is not a pass:

`TestFDroidRefreshLive` (network opt-in), `TestPrivateGlibcExtractOfficialPackage`
(pinned glibc package absent), `TestTTSExtractPinnedPiperArchive` (pinned Piper
archive absent), `TestTrimuiHookParses`, `TestCoreLoadProblemFileNotProgram`,
`TestNativeLoadProblemRechecksWhenALibraryChanges`,
`TestRunInstalledCoreUpdatesRefusesABuildThatCannotLoad`, `TestSSHRootDefaultsToTheCard`,
`TestFTPRootDirUsesDesktopShare`, `TestFTPShareRootRefusesEscapingSymlink`,
`TestFTPRefusesWritesThroughSymlinks`, `TestDetectDeviceBeforeInitLogging`,
`TestPPSSPPLauncherScript`, `TestPPSSPPLauncherFallsBack`,
`TestPPSSPPMountChecksResolveLinks`, `TestRALocateReadsLaunchScripts`,
`TestUhistUpdateProbationPlan`, `TestTrimuiSystemVolumeWriteThroughSymlink`,
`TestSupplicantSocketTransport`, `TestSupplicantSocketScriptJoinsReplies`, and
`TestWestonLaunchScriptKeepsAppWordsAndStatus` (platform facilities: Windows
has no POSIX symlinks/unixgram sockets/POSIX `sh` and the Linux ELF checks need
a Linux host; these are not Java-tier regressions). The two opt-in real-APK
tests are also skipped when their fixture variables are unset; that is stated
in their `t.Skip` reason and above.

#### What the suite fails on: three deliberate breaks, one group each

Green is only worth something if the cases can go red. Three minimal breaks were
put into the runtime itself — not into a test's expected string — one at a time,
each followed by the whole suite, then reverted:

| Group | Break (in `src/`) | What the suite reported | Exit |
|---|---|---|---|
| bionic loader | `elfdyn.c`: `apak_elfForEachReloc` stops enumerating `DT_RELR` relocations | `FAIL: relocations of libc.so.6: 147 vs readelf 1214`, `… libm.so.6: 41 vs readelf 44`, and the NDK-stub games dying with `exit 139` (`FAIL: NDK-shaped game runs to a clean exit`, `FAIL: ANDROIDPAK_MISSING=zero keeps going`) | 1 |
| looper/input | `looper.c`: `ALooper_pollOnce` returns `ident + 1` for a ready fd | the probe's own `[input-probe] FAIL: pollOnce returns the fd's ident, fd, events and data`, `FAIL: pollAll reports LOOPER_ID_INPUT with the attached data`, then `FAIL: looper + input queue contract (exit 1, wanted 0)` and `FAIL: the looper/input probe ran every assertion` | 1 |
| present layer | `eglpresent.c`: the native backend hands EGL `P.nativeWindowValue` again — the title's window is withheld, exactly the bug fixed earlier | mock log `eglCreateWindowSurface config=0 native=null ((nil))`, then `FAIL: native backend hands EGL the title's own window` and `FAIL: and never a null native window` | 1 |

With those breaks reverted the suite is green; on this tree it reports 452
passed / 0 failed / 0 skipped / exit 0 (the Meritous APK is present in the
corpus). Without that APK the same tree reports 440 / 0 / 1 and exits 2.

The third row is why `present-native` asserts both directions: the window that
reached EGL (`native=ANativeWindow(1280x720)`) *and* that `native=null` is
absent, so a withheld window cannot pass by producing some other pointer.

The SharedPreferences work was proved the same way this round: taking
`commit()`'s snapshot before it merged (an older map written over a newer one)
failed `commit() wrote the newer map: neither the applied nor the committed key
is lost` in the first phase, and making the writer drop its queue with the exit
flush disabled failed `an apply() still queued at process exit was flushed to
the card — missing` in the reload phase. Both were reverted before the run
above.

This pass added a direct proof of the standing flush check: with
`apak_prefsFlush()` temporarily a no-op, three `--prefs-flush` runs failed
`apak_prefsFlush() wrote the queued apply() to the card` (and its fallback
check), while the first phase's `apply() is readable the moment it returns` and
`contains()` assertions still passed. The no-op was reverted before the runs
above.

The looper/input group gained a case from this: the probe prints its own verdict,
so `PASS: the looper/input probe ran every assertion` now pins that it reached the
end of its assertions — a probe that dies early exits non-zero too, but only this
line shows the checks were actually executed.

The SDL2 driver has a case of its own as well (`tests/smoke/sdlapp_test.c`
driving `src/sdlrun.c` against the fake glue `fake_sdl2app.c`): the calls must
arrive in `SDLActivity`'s order (`nativeSetupJNI`, the panel's
`nativeSetScreenResolution 1280x720`, `onNativeSurfaceCreated`/`Changed`, then
`nativeRunMain` naming `SDL_main`), SDL's Java `getNativeSurface` must answer
the window (`[androidrt][sdl] getNativeSurface answered a Surface with window
1280x720`), and `SDL_main` must only run through `nativeRunMain` — not
`ANativeActivity_onCreate`.

#### A skip is not a pass

`skip()` counts, and the summary refuses to be green with a non-zero count:
`== smoke: N passed, 0 failed, N skipped ==` followed by
`INCOMPLETE: … the suite is not green` and **exit 2** (a failing case exits 1).
The Windows subset no longer exits 0 either — it prints the same INCOMPLETE
notice naming what did not run and exits 2. Both were measured this round:
`ANDROIDRT_SMOKE_WSL=no` → 48 passed, 0 failed, 1 skipped, exit 2;
`ANDROIDRT_SMOKE_WSL=NotADistro` → `NOTE: no Linux host with cc/readelf/file in
WSL (tried NotADistro)` → 48 passed, 0 failed, 1 skipped, exit 2.

* **Penguin Dash runs again, and what looked like a hang was not the runtime.**
  `com.anathemasit.penguindash` is a NativeActivity title whose entry blocks
  inside `onStart` while its own engine thread initialises; on a cold cache it
  spends ~30 s unpacking its assets over the host's 9p share before the first
  frame, which read as an idle process with no lifecycle lines. The measured
  run above is the same binary with that path warm. Its last two unresolved
  imports were `glVertexAttrib3f`/`glVertexAttrib4f` — constant vertex
  attributes, GL ES 2.0 §2.8 core, which no driver may be missing — so the null
  GLES answers them instead of the loader reporting a gap the title cannot
  work around.
* **A lifecycle callback that never returns no longer means a process that
  never starts.** Some glues start their own loop inside `onStart` and do not
  return until the app is over; that leaves the framework thread inside the
  app's code, where the surface and the frame tick would normally be created.
  `activity.c` now starts a helper thread before `onCreate`: if a lifecycle
  callback has not returned after 2 s, it creates and delivers the surface,
  then takes over the ~60 Hz redraw tick and the Java callback pump until the
  main loop starts (or the app exits). Under 2 s the helper exits without doing
  anything, so the ordinary order is untouched for titles that behave. On a
  device this pattern is an ANR; here it is the difference between a title that
  draws and a process that sits still.
* **A fourth title, and a constant that was one off.** Glory of Rome
  (`com.danheskett.gloryofrome`) is a raylib game in one 24 MB
  `libgloryofrome.so` plus a two-class DEX; it launches as a NativeActivity
  title. The run is clean by the numbers the runtime itself prints: 295 ELF
  imports bound and `undefined symbols: 0 — every import resolved`, its own
  `GloryOfRomeActivity` answered as the APK's Java code with defaults, then
  `onCreate → onStart → onResume → onNativeWindowCreated 1280x720 →
  onWindowFocusChanged(1)`, the game's own `[boot] resources loaded, opening
  the window`, `[boot] font ready`, and **1,440 `eglSwapBuffers` in 30 s**
  (≈48 fps, the latest campaign run) with no panic. What it needed first was GL ES 2.0 state the null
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
  throughout. AAC still has no decoder; MP3 decodes since round forty-three.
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
`ANDROIDPAK_EGL_LIB=<path>`, `ANDROIDPAK_GLES2_LIB=<path>`, `ANDROIDPAK_Z_LIB=<path>` and `ANDROIDPAK_SDL_LIB=<path>` override each
choice (an explicit `native` never falls back, for diagnostics — it is how to
try raw EGL on the stock firmware; an explicit `sdl` whose SDL2 does not start
is chosen like `auto`). The first device run's `[androidrt][present] backend
...` line is the evidence of which one works.

Whatever the backend, the swap is also where the runtime draws over the
title's own frame with the context the title already has — no second surface
and no second renderer. Two things go through it: the visible touch controls
(a right-stick graphic and an A indicator, while **Menu** has them on) and the
**screenshot flash**. JukaHub's own loop is parked while a title holds the
panel, so a screenshot of that screen (Hold Menu in a game, or the
`screenshot.request` file a script writes — see
[DEVELOPMENT.md](DEVELOPMENT.md#screenshot-request)) can only be confirmed on
the title's own frames: `player/launchscripts_linux.go` writes the saved
PNG's path to `JUKAHUB_SCREENSHOT_FLASH` (`/tmp/jukahub/screenshot.flash`,
beside but separate from `screenshot.last`, which stays the answer to a
request) and `src/shotflash.c` flashes white over the next frames for 320 ms,
composited into `eglSwapBuffers`/`...WithDamageKHR`/`...WithDamageEXT` and,
for a Java app drawn through SDL, into the present fill (`src/canvaswindow.c`,
which also re-presents a held frame when an idle app has nothing new to draw).
Because `glClear` does not blend in GLES, the GL path steps the flash down
through eighths of the panel with scissor clears — a dissolve rather than a
fade; the SDL path blends the whole curve in one fill. Two limits: a title
presenting through **Vulkan** gets no flash (the same gap as the touch
overlay), and the flash is drawn after the picture is captured, so it can
never appear inside the saved PNG. Smoke: `tests/smoke/shotflash_test.c`.
**Not checked on a handheld.**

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

## Vulkan (experimental; the device measurement decides the present layer)

APKs that draw with **Vulkan** rather than GLES load and start through
AndroidRT; what they cannot yet do is present a frame. That is measured, not
guessed:

- **The loader is bound.** `apak_vulkanPrepare()` (`player/androidrt/src/vulkan.c`)
  opens the host's `libvulkan.so.1` — or `ANDROIDPAK_VULKAN_LIB` — and binds it as
  the virtual `libvulkan.so` the game imports (a bundled `libvulkan.so` in the APK
  still wins). A failed override is final: the name is parked and the game's
  Vulkan imports stay undefined by name instead of silently binding another
  loader. With a loader bound, `ANDROIDPAK_MISSING` defaults to `zero` (an absent
  Vulkan function answers 0/NULL and the run continues); an explicit `trap`,
  `zero` or `strict` is never overridden.
- **The dispatch is intercepted.** `apak_vkBridgeInstall()` (`src/vulkanbridge.c`)
  answers `vkGetInstanceProcAddr`/`vkGetDeviceProcAddr`, `vkCreateInstance` and
  the surface/swapchain entry points, records what the game asked for, and prints
  the report (`[androidrt][vulkan] dispatch: N asked, M resolved, K unavailable`).
  It advertises `VK_KHR_android_surface` only when it can serve a surface; without
  a present path `vkCreateAndroidSurfaceKHR` refuses with
  `VK_ERROR_EXTENSION_NOT_PRESENT` and the log says so. It never reports a
  present it cannot do.
- **What is missing is the screen path.** Rendering a frame needs a swapchain
  whose images the EGL present layer can show. The planned bridge is a dma-buf:
  Vulkan exports the image (`VK_EXT_external_memory_dma_buf` +
  `VK_KHR_external_memory_fd`), EGL imports it (`eglCreateImageKHR` +
  `EGL_KHR_image_base` + `EGL_EXT_image_dma_buf_import`), and the present layer
  draws it. Both halves are required; the `AHardwareBuffer` route is not usable
  because AndroidRT implements no `AHardwareBuffer` JNI.

### Measuring it on the device

The probe ships beside the runtime (`Apps/JukaHub/androidrt/vulkan-probe`). One
run answers both questions — the firmware's loader, then JukaHub's own staged
package (the PS2 path's modern loader and PowerVR ICD in
`data/ps2-vulkan-probe`, found by the probe):

```sh
cd /mnt/SDCARD/Apps/JukaHub/androidrt
./vulkan-probe --staged
```

It prints `libvulkan:` (which file it opened), `loader API version`,
`vkCreateInstance`, `physical devices`, `device external memory:` and, for each
pass, the EGL client and display extension strings, `eglCreateImageKHR:` and a
verdict. Read the verdict, not a single extension token:

| Verdict | What it means |
|---------|---------------|
| `EGLImage bridge feasible: dma-buf import path` | EGL imports a dma-buf and the Vulkan device can export one: the screen path can be built. |
| `EGLImage bridge NOT feasible` (EGL-only, pixmap-only or neither) | Vulkan games can load and compute, but cannot present on this firmware. |
| `EGLImage bridge unknown` | The EGL or the device extension list could not be read; re-run and read the line above it. |
| `No libvulkan.so found`, or a create/enumeration failure | No Vulkan device to render on; only a game shipping its own loader and not presenting could run. |

`--staged-dir DIR` (or `ANDROIDPAK_STAGED_VULKAN_DIR=DIR`) names another staged
folder; `VK_ICD_FILENAMES` you already set is kept. `--vulkan-only` skips the EGL
questions.

Until that measurement says the dma-buf path exists, a Vulkan title that needs to
render will fail at `vkCreateAndroidSurfaceKHR`/`vkCreateSwapchainKHR`. Titles
that only compute, or fall back to GLES, are unaffected.

## The ways Android could exist here, ranked

| Approach | Verdict |
|----------|---------|
| **QEMU / full emulation** | Not viable. There is no KVM on the handheld, so it is software emulation on a 1.8 GHz A53: single-digit FPS, plus the system image's RAM. |
| **A custom ART/Dalvik interpreter** | **A narrow DEX interpreter ships** (`src/dexvm.c`): it runs the launcher activity's own bytecode against the JNI object model, and the runner draws the views it builds at 60 fps; it still stops at the missing framework (no Resources or Leanback, partial reflection and collections). A full ART replacement is still out of scope — the framework, bionic and SurfaceFlinger are the rest. |
| **AndroidPak — NDK games via AndroidRT** | **Shipped; experimental.** The hub triages APKs, stages the native subset to tmpfs and launches AndroidRT — bundled with JukaHub's TrimUI packages, or installed from its releases by the APK Store — with its own bionic loader, JNI environment and SDL2/EGL present layer. Penguin Dash v0.5.0 raced on a Smart Pro with physical A, B, stick and X controls; B exited cleanly. Sound and other titles remain unverified ([GAME_PROFILES.md](GAME_PROFILES.md), [AndroidRT](../player/androidrt/README.md)). |
| **Full Android firmware** | **Available for the original Smart Pro.** [GammaOS Core Beta 3](https://github.com/TheGammaSqueeze/GammaOSCore/releases/tag/beta3_a133p) boots Android 13 from microSD. It can run ordinary APKs through Android itself, subject to app and device compatibility. JukaHub's stock-Linux build does not run in that Android session. |
| **ADB bridge to a real phone** | A different product: install and drive apps on a paired phone. Not part of this engine. |

## What ships now

* **The APK Store** (above): scan, manifest and resource-table reading,
  triage, engine and verdict, one-press Add to Games (game profile, Games
  Library row and cover), Play/Remove, the catalogue and its verified
  downloads and the runtime (Install / Update).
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

## Requirements

* **AndroidPak / AndroidRT:** an aarch64 Linux handheld (the TrimUI Smart Pro
  and Brick), AndroidRT (bundled with JukaHub's TrimUI package, or installed
  from the Runtime tab), and the APK on the card. A PC reads APKs in the store
  but does not run them.

## Limits

* AndroidRT runs native (NDK) apps and games, drives Godot's GodotLib,
  GameMaker's libyoyo RunnerJNILib and SDL's SDL_main natively, and runs a Java
  activity on the DEX interpreter, drawing the views it builds at 60 fps; a
  plain Java/Kotlin app is therefore a native game's equal in the store. What
  it still cannot do is draw an engine's own surface through a Java View/GL
  bridge or supply Android's heavy parts (Resources, Leanback, MediaCodec, a
  full ART), so engines without a native driver (Unity, Unreal, LÖVE,
  Cocos2d-x and the like) and TV/media apps still cannot run, and the store
  says so — with the route that works instead where there is one (a
  PortMaster build, PortMaster's GMLoader for GameMaker games).
  JukaHub's own Java (Tools → Java, [JAVA.md](JAVA.md)) runs desktop `.jar`
  programs and J2ME phone games, but it is not what runs an APK's DEX code;
  `src/dexvm.c` is. A real Android screen and full app support still need a
  full Android system: the separate GammaOS Core boot on the original Smart
  Pro. Installing OpenJDK on stock
  TrimUI would neither execute APK DEX code nor provide Android's app
  framework, package manager, graphics and system services.
* Memory is shared with everything else on a 1 GB device: a launch that would
  not leave the hub alive is refused with the numbers.
* **One game has been played on hardware.** Penguin Dash v0.5.0 reached its main
  loop and presented frames through the Smart Pro's PowerVR GLES display.
  Physical A, B, left stick and X controls worked through menus and a race;
  backing out returned to JukaHub with exit status 0. Its WAV effects and its
  ten Ogg Vorbis music tracks now decode and mix inside the runtime
  (host-tested, out of its own APK); sound on the device is still untested.
  The store's reading, triage, verdicts, profiles and catalogue also have
  host-side tests; other Android games need individual device tests.

## Running unseen real APKs (2026-12-05 round)

Four more F-Droid releases were run through the runner to find interpreter
gaps. All four are downloaded from `https://f-droid.org/repo/<package>_<versionCode>.apk`:

| Package | Version | Source | What the run shows now |
| --- | --- | --- | --- |
| `de.marmaro.krt.ffupdater` | 179 | F-Droid repo (2 DEX files) | `MainActivity.onCreate` runs, then stops at a copy-on-write collection the WorkManager initialiser adds to (the process then takes signal 11) |
| `com.simplemobiletools.flashlight` | 66 | F-Droid repo (an `activity-alias` names the launcher) | stops at an `ArrayList.get` index while an atomic counter is built |
| `org.secuso.privacyfriendlysudoku` | 101 | F-Droid repo (AppCompat ActionBar theme) | stops on a cast of what `Thread.currentThread()` answers |
| `org.secuso.privacyfriendlynotes` | 105 | F-Droid repo (1102 resource entries, 3 DEX files) | stops on the same `Thread.currentThread()` cast |

None of them draws a frame yet, so they are not counted as working apps.
What the round did fix is general: the `invoke-*/range` operand order in
`src/dexvm.c` (the method index and first register were swapped, so every
`/range` call in an obfuscated APK threw `VerifyError`), `fill-array-data`
bounds in code units, `Enum`'s `(String,int)` constructor, the reference
and atomic boxes with the three field updaters, `Executors` (real services
that run a submitted task, and the `ThreadFactory` overloads),
`Looper`/`Thread` singletons that live for the whole run, casts that follow
a class's `class_def` interfaces, and the reflection methods
(`getDeclaredMethods`, `getInterfaces`, annotations) answering empty arrays
instead of null. The suite still reports **705 passed, 0 failed, 0 skipped**.

Still open: the copy-on-write collections, the lifecycle/fragment Java code
these apps run at startup, and a regression fixture for the `/range`
decoding and the interface-aware cast, which have none yet.

## Running unseen real APKs (2026-12-05 round 2)

The same four F-Droid releases were run again, through the same runner, after
the interface-aware cast and the copy-on-write collections:

| Package | Version | Source | What the run shows now |
| --- | --- | --- | --- |
| `de.marmaro.krt.ffupdater` | 179 | F-Droid repo (2 DEX files) | `onCreate` now gets past the Kotlin/WorkManager startup and the `Boolean`/`AtomicReferenceArray` lookups it needed; it stops in androidx's fragment/ViewModel initialisation (a null array in a collection's constructor), and a `-O1` build of the runner takes signal 11 before that is reached (an ASan build runs on to `FragmentHostCallback`) |
| `com.simplemobiletools.flashlight` | 66 | F-Droid repo (an `activity-alias` names the launcher) | stops at `ArrayList.get` while an atomic counter is built |
| `org.secuso.privacyfriendlysudoku` | 101 | F-Droid repo (AppCompat ActionBar theme) | stops at `ArrayList.get` (its constructor's read of an empty collection) |
| `org.secuso.privacyfriendlynotes` | 105 | F-Droid repo (1102 resource entries, 3 DEX files) | stops at the same `ArrayList.get` |

None of them draws a frame yet, so the table above is startup progress,
not four working apps — no frame dump exists for any of them.

What the round fixed is general:
`java/lang/Boolean`'s `TRUE`/`FALSE` are now real static fields of type
`java.lang.Boolean` (they were absent, so `GetStaticFieldID` answered -1 and
the app dereferenced null), and `java.util.concurrent.atomic.AtomicReferenceArray`
is implemented (`<init>(I)`, `length`, `get`, `set`, `lazySet`, `getAndSet`,
`compareAndSet`, backed by a payload array of retained references).
`src/dexvm.c` also no longer shifts a negative `int` left (undefined in C) —
the shift now goes through `uint32_t`/`uint64_t`, which UBSan flagged at
`shl-int/lit8`.

The `/range` decoding and the interface-aware cast now have their regression
fixture: `tests/smoke/mkdex.py` writes an `invoke-static/range` call, an
`instance-of` and a `class_def` whose interface `type_list` names
`test/Greeter`, and `tests/smoke/dexvm_test.c` reads the three fields back
(`range` 123, `iface` 1, `notIface` 0), while `run-smoke.sh` asserts the
three `PASS:` lines. The suite reports **708 passed, 0 failed, 0 skipped**.

### Interfaces: `instanceof` answers Java's way

Java puts an interface *beside* a class's superclass, never in it, so a
`HashSet`'s chain is `AbstractSet → AbstractCollection → Collection → Object`
and `java.util.Set` is nowhere on it. The runtime keeps each class's interfaces
in a list of its own (`ApakJClass.ifaces`) and `isSubclassLocked` walks them —
honouring an interface that extends another, and one a superclass implements —
so `instanceof`, `check-cast` and `IsAssignableFrom` all agree with Java. What
was missing was the data: `kBaseIfaces` in `src/jnibase.c` described the
runtime's own classes but nothing registered it, so a real `HashSet` answered
false for `Set`, `Collection` and `Iterable`, a `HashMap` false for `Map`, and
an app that branches on them (`if (extra instanceof Set)`) took the wrong
path. `apak_jniDefineBase` now calls `apak_jniDefineBaseIfaces(kBaseIfaces)`
after the class tables exist, and the table covers the collection hierarchy
(`Set`/`List`/`Queue` → `Collection` → `Iterable`, `Deque` → `Queue`,
`SortedSet`/`NavigableSet`, `SortedMap`/`NavigableMap`), every concrete
collection the runtime builds (`ArrayList`, `LinkedList`, `HashSet`,
`LinkedHashSet`, `TreeSet`, `HashMap`, `LinkedHashMap`, `TreeMap`,
`ArrayDeque`, the copy-on-write collections — with `Serializable`, `Cloneable`
and `RandomAccess` where Java has them), `String`/`StringBuilder` →
`CharSequence` (and `Appendable`, `Comparable`, `Serializable`), the boxed
numbers → `Comparable`, `Thread` → `Runnable`, and `SpannableString` →
`CharSequence`. The interface names an app tests are classes too
(`java.lang.CharSequence`, `java.util.RandomAccess`, `SortedMap`,
`NavigableSet`, …), because a name the runtime has never heard of answers false
for a value that really implements it. Nothing is made true speculatively: a
`HashSet` is still not a `List` or a `Map`, and a `HashMap` still not a `Set`,
a `Collection` or a `Deque` — `tests/smoke/typeassign_test.c` (90 checks) walks
the true and false matrix, including `TreeSet`'s three-deep interface chain,
`LinkedList`'s `Queue` through `Deque`, and that a `LinkedHashMap` is still a
`HashMap` through its superclass.

The rest of the table is the framework's own interfaces, each row a fact about
the class it sits on: `android.os.Parcelable` on the values an app saves
(`Bundle`, `Intent`, `Bitmap`, `Rect`, `Uri`) and `java.lang.Cloneable` where
Android has it (`Bundle`, `Intent`), `java.io.Serializable` on
`AbstractMap.SimpleEntry`, `java.io.Closeable`/`Flushable`/`Appendable` on the
streams an app writes and closes (`InputStream`/`OutputStream`/`Reader`/
`Writer`/`PrintStream`/`RandomAccessFile`/`Socket`, with `Closeable` →
`AutoCloseable`), `java.io.Serializable`/`Comparable` on `java.io.File`, and
`java.util.Iterator` on the one iterator that had been built without it. Map
entries answer through their real superclass — the runtime's entries are
`AbstractMap.SimpleEntry`, whose parent is `java.util.Map$Entry` — so an entry
from `entrySet()` or its iterator is a `Map.Entry` and a `keySet()` iterator's
`next()` is the key, not an entry. `java.util.AbstractSequentialList` is a
class now, which restores `LinkedList`'s real superclass chain
(`AbstractSequentialList → AbstractList → AbstractCollection → Collection`)
instead of linking it to `Object`.

What is still not answered, deliberately: `android.os.Parcel` is **not** a
`Parcelable` — Java's `Parcel` parcels other objects and nothing parcels it, so
answering true would send an app down a path calling `writeToParcel` on a class
that has none — and the test asserts that false answer. Nothing the runtime
builds is a `Comparator` (there are no runtime comparator objects to ask
about). A name that is not in the table, on a class that does not implement it,
still answers false; that is the only remaining shape of the gap, and closing
it is another row, not another mechanism.

Still open, in the order the logs hit it: the null array inside
`java.util.LinkedHashMap`'s constructor (the collection
`FragmentManagerViewModel` builds), androidx's fragment main-thread check, and
the `ArrayList.get` index error in flashlight, sudoku and notes.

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
## Fifth slice: repairing the lost file and reaching onCreate

A scripted edit had truncated `jnibase.c`; the missing part had never been
committed, so it was rebuilt in the normal way from the last committed
version (`git show HEAD:player/androidrt/src/jnibase.c`) and the classes that
had lived only in the deleted region were re-registered in a `kLate` table
that is defined after every other table, so their real implementations win
over the no-op stubs that were hiding them (a later `apak_jniDefine` for the
same name and signature replaces the impl). The runtime now builds and links
at `-O0`.

The result is the first time an Activity is constructed at all: before this
slice all four APKs died in `Activity.<init>` with `NullPointerException`,
which the runtime's own report explained as
`FindClass returned null for java/util/WeakHashMap`, then `java/lang/Enum`,
`java/util/ArrayDeque`, `java/lang/ref/WeakReference`. Those and the
following are real runtime capabilities again:

- `java.util.WeakHashMap` and `java.util.concurrent.ConcurrentHashMap` on the
  runtime's map payload, `java.lang.Enum` (`<init>(String,int)`, `name`,
  `ordinal`, `equals`, `hashCode`, `compareTo`), `java.util.ArrayDeque`
  (`addFirst`/`peek`/`poll`/`push`/`pop` on the list payload),
  `java.lang.ref.WeakReference`/`Reference`, `Executors`'s `ThreadFactory`
  overloads (answering a real executor object), and the atomic boxes
  (`AtomicInteger`, `AtomicLong`, `AtomicBoolean`, `AtomicReference`).
- `Looper.getMainLooper()`/`myLooper()` answered a *static* call with
  `self`, i.e. null, so everything that asked for the main looper got null;
  they now answer this run's one main looper, `getThread()` answers the main
  thread, and `isCurrentThread()` is true for it. With `Handler.getLooper()`
  falling back to the same looper, androidx's "Must be called from main
  thread of fragment host" is gone from every log.
- `CopyOnWriteArrayList`/`CopyOnWriteArraySet` keep their real method tables
  (they had been re-registered as plain `Object`s), and `Bundle` carries
  objects again (the object rows were no-op stubs).
- `new-instance` on a class nothing registered now throws
  `NoClassDefFoundError` naming the class instead of producing a null whose
  `<init>` faults two steps later, and a null receiver's
  `NullPointerException` names the class and signature.

### Frame dump evidence

There is none. No staged APK reaches a drawn frame yet, so there are no
pixel counts or colour histograms to quote. The runner does now reach
Activity instantiation and `onCreate`; the first remaining failures are:

| Package | Version | Source | First remaining failure |
| --- | --- | --- | --- |
| `org.secuso.privacyfriendlysudoku` | 101 / 3.2.6 | https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk | `IllegalArgumentException: Window callback may not be null`, then `androidx/appcompat/R$styleable.<clinit>` dies on `opcode 0xfb at 126` |
| `org.secuso.privacyfriendlynotes` | 105 / 2.2.2 | https://f-droid.org/repo/org.secuso.privacyfriendlynotes_105.apk | `ClassCastException: java/util/List` in the constructor |
| `com.simplemobiletools.flashlight` | 66 / 5.2.0 | https://f-droid.org/repo/com.simplemobiletools.flashlight_66.apk | `NoSuchMethodError: AtomicReferenceFieldUpdater.newUpdater` |
| `de.marmaro.krt.ffupdater` | 179 / 81.0.0 | https://f-droid.org/repo/de.marmaro.krt.ffupdater_179.apk | `NoSuchMethodError: AtomicReferenceFieldUpdater.newUpdater` |

The smoke suite was not run this round: the WSL VM died with
`Wsl/Service/0x8007274c` on every long run again, so the last complete run
is still the earlier 708 passed, 0 failed, 0 skipped, and this round's
fixture change is unverified by a full run. The loader's own compile and
link are the verified checks here.

Honest gaps: no frame dump for any APK; `AtomicReferenceFieldUpdater`, the
`Window` callback, the notes constructor cast and the `R$styleable` opcode
0xfb are the next root causes. Nothing was committed or pushed.

## Running a modern (Android 13-era) APK (2026-12-06 round)

F-Droid's `org.secuso.privacyfriendlysudoku` 101 - an AppCompat app with 7471
classes, an `activity-alias` launcher and a `targetSdk` 31 build of the same
shape a 33 one has - was run through `tests/smoke/manual/apk-run.sh` again.

| What the run showed | Why |
| --- | --- |
| `androidx/appcompat/R$styleable.<clinit>`: `opcode 0xfb at 126 is not implemented` | `0xfb` is not an opcode there: it is the high half of the `sput-object` at 125. `fill-array-data` resumed at `pc0 + 3 + payload length`, so a payload dx had placed at the *end* of the method (where it always puts one) moved execution into the middle of the next instruction. |
| then `NullPointerException: hasValue on a null receiver` | `Context`/`Activity.obtainStyledAttributes` did not exist, so the splash screen's `TypedArray` was null. |
| then `IllegalArgumentException: Window callback may not be null` | `Window.getCallback()` did not exist; androidx's `WindowCallbackWrapper` refuses a null. |
| then `Throwable: unknown component` | `Context.getComponentName()` and `ComponentName` did not exist, so the component handed to `PackageManager.getActivityInfo` was null. |
| then `NullPointerException: findFragmentByTag on a null receiver` | `Activity.getFragmentManager()` had no framework `FragmentManager`. |
| now: `IllegalStateException: You need to use a Theme.AppCompat theme (or descendant)` | androidx's own check. The runtime resolves no theme attribute yet, so this is where a modern AppCompat app stops today. |

What the round fixed, all general: execution after `fill-array-data` is the
next instruction (`src/dexvm.c`), proven by a fixture whose payload sits last
(`mkdex.py`'s `fill_array`; `dexvm_test.c` reads `fillHit` = 44); a real
`TypedArray` behind `Context`/`Activity.obtainStyledAttributes` (`length()`,
`hasValue()` false, getters answering the app's default); `ComponentName`
(both constructors, the getters, `flattenToString`, `unflattenFromString`,
`equals`/`hashCode`) and `Context.getComponentName()`;
`PackageManager.getActivityInfo` with an `ActivityInfo` carrying `name`,
`packageName`, `exported`, `enabled`, `configChanges`, `softInputMode` and
`theme`; `Locale.forLanguageTag`, `LocaleList(Locale[])`,
`Collections.singleton`, `ArrayDeque.remove(Object)`,
`HashMap$View.removeAll(Collection)` and `LinkedHashMap(int, float, boolean)`
(the map is real; its `accessOrder` flag is not modelled);
`LayoutInflater.getFactory`/`getFactory2`/`setFactory`/`setFactory2` and
`cloneInContext`; `Window.getCallback`/`setCallback`;
`Activity.getLastNonConfigurationInstance`; and a `FragmentManager`/
`FragmentTransaction` that answer null/accept their steps because no fragment
is ever added. `java/util/Locale` was also registered three times with an
empty member table winning, so the class had no methods at all; all three
rows carry the real table now.

Measured on the same APK: 958 -> 1071 interpreted calls, and the report's
*called* misses went from 12 to 0, and the activity finishes with exit status 0. The
suite covers the new members and the
payload-last fixture; the androidx theme check it stops on is the next gap, and
closed in the round below (theme attributes resolve now; the run stops one step
further on, at androidx's own decor cast).
## Running a modern (Android 13-era) APK, round two: the theme, and a second screen (2026-12-06)

The same measured target as the round before (`org.secuso.privacyfriendlysudoku`
101, AppCompat, `targetSdk` 34), the same command
(`APK=... SECS=15 sh tests/smoke/manual/apk-run.sh` after
`sh tests/smoke/manual/build-loader.sh`), the same host. What changed, stop by
stop:

| what the run said | what it was | where it is fixed |
|---|---|---|
| `IllegalStateException: You need to use a Theme.AppCompat theme (or descendant)` | the marker androidx reads (`AppCompatTheme_windowActionBar`) resolved to nothing, for every attribute | `src/apkres.c` (`growTypes`: the type-chunk table was capped at 128 and this APK has 187), `src/jnibase.c` (`Resources$Theme`, `TypedArray`, `TypedValue`, `themedStyleId`) |
| `ClassCastException: androidx/appcompat/widget/DecorContentParent` | androidx casting its own decor view out of `findViewById`, which this runtime does not build | not fixed — the next gap |

The cap is the interesting one. `typeFor` answered from a fixed
`TypeChunk types[128]`, and a real table carries one chunk per resource type
*and configuration*: attr, color, dimen, drawable, id, layout, mipmap, string,
style, styleable … × the densities, locales and sdk versions the app ships
resources for. At 187 the scan simply stopped, which dropped the style type
(the app's whole `R.style` table, `Theme.AppCompat` and the 122-item
`Base.V7.Theme.AppCompat.Light` with it). `apak_resTypeOf`, `apak_styleValue`
and every `?attr/...` lookup after them answered nothing — with no error,
because a missing type is indistinguishable from a missing attribute. The
array grows now; the layout fixture writes 140 empty chunks before its five
real ones, so a fixed cap loses everything and the suite says so.

On top of that the theme layer an AppCompat activity uses exists:
`Resources.newTheme()`, `Theme.setTo`/`applyStyle`/`resolveAttribute`,
`obtainStyledAttributes` over the theme's chain, and a `TypedArray` that
answers the *declared* value per attribute (a colour, a boolean, a reference
for `getResourceId`, a string, a dimension), with `TypedValue`'s `TYPE_*`
codes. `ContextThemeWrapper.setTheme` reaches `Theme.applyStyle`, and the
theme a lookup starts from is the applied one — the splash-screen pattern
(`SplashTheme` in the manifest, `setTheme(R.style.AppTheme)` in `onCreate`)
resolves against `AppTheme` afterwards, which is why the androidx marker is
found. `ANDROIDPAK_THEME_DEBUG=1` prints the chain a lookup walks.

An explicit `startActivity(Intent)` naming another screen of the app now runs
that screen: a new activity object of that class is created, its `onCreate`
runs with the intent as `getIntent()` (extras included, since an `Intent`'s
extras are the map it stores), the screen that started it finishing itself is
ignored, and the new screen gets its own `Window`, `WindowManager`, decor view
and theme — androidx refuses to install its delegate into a window one is
already installed in, which is `IllegalStateException: AppCompat has already
installed itself into the Window`. One screen runs at a time; there is no back
stack, and a class the DEX index does not resolve is reported and skipped.

Measured: 1071 → 1882 interpreted calls, 0 called misses in the compatibility
report, exit status 0, and the stop is androidx's decor cast.

Remaining gaps, in the order the run meets them:

* the AppCompat decor hierarchy (`abc_screen_simple`, `decor_content_parent`,
  `action_bar_activity_content` and the widgets they hold) — a `findViewById`
  answer that is the class androidx casts it to;
* a screen start whose class the JNI class table has not seen yet
  (`...TutorialActivity is not a screen this runtime can start`: the class has
  to be resolved through the DEX index before the activity object is made);
* no frame is drawn yet — the app has not called `setContentView`.

## Running a modern (Android 13-era) APK, round three: the declared class, and the window's decor (2026-12-06)

Same target (`org.secuso.privacyfriendlysudoku` 101, AppCompat, `targetSdk` 34),
same command (`APK=... SECS=15 sh tests/smoke/manual/apk-run.sh` after
`sh tests/smoke/manual/build-loader.sh`), same host.

| what the run said | what it was | where it is fixed |
|---|---|---|
| `ClassCastException: androidx/appcompat/widget/DecorContentParent` | the app's DEX declares `ActionBarOverlayLayout implements DecorContentParent`, but the inflated object was the alias (`FrameLayout`), so the object's class never carried the interface | `src/jnibase.c` (`declaredViewClass`, inflation prefers the declared class), `src/jnienv.c` (`apak_jniDeclareIfaces`) |
| the sub-decor had no `action_bar_activity_content` | `<include layout="@layout/...">` resolved its attribute first, following the reference into the layout file's type and losing the id | `src/jnibase.c` (`inflateChildren`, the include branch) |
| `NullPointerException: setDecorPadding on a null receiver` | androidx asks the **Window** for `android.R.id.content`; this runtime's window has no decor view with a content frame | not fixed — the remaining gap, see below |

Measured: 1882 → 2061 interpreted calls, the decor cast gone, 1 called miss
(`TutorialActivity.getTitle()`), and the stop is the window's missing decor
hierarchy. Frames are presented (1280x720, 60 fps) but the app's own window is
black: `onCreate` never reaches `setContentView`.

A layout element is now inflated as the class its tag declares whenever that
class exists — an app's DEX declares androidx's widgets with their real
superclass and interfaces, so the object answers `instanceof`, `check-cast` and
`IsAssignableFrom` from its own class_def rather than by the shape the runtime
gave it. The alias class is still what supplies the behaviour (a `TextView`
measures and draws), and it remains the fallback for a class nothing declares.

Reflection: `Class.getDeclaredMethod`/`getMethod` build a real
`java.lang.reflect.Method` (name, accessible flag, `invoke`), and `invoke` calls
the method's own signature — the lookup is by name and parameter list
(`apak_jniMethodSig`), because the caller never names a return type. That is
what lets AppCompat's `ViewUtils` reach `View.makeOptionalFitsSystemWindows`
and `computeFitSystemWindows`.

Framework members that run then needed: `View.setLayoutParams`/`getLayoutParams`
(width and height become the measure spec), `setOnApplyWindowInsetsListener`/
`get`, `getPaddingLeft/Top/Right/Bottom`, `(Context, AttributeSet, int)`
constructors, `ImageView.getDrawable`, `TypedArray.getLayoutDimension`,
`Window.findViewById` (decor, then the installed content view) and
`Activity.getTitle`/`setTitle`. `ANDROIDPAK_LAYOUT_DEBUG=1` prints each inflated
element with the class it became and its id.

Remaining gaps, in the order the run meets them:

* the window's decor hierarchy: `Window.findViewById(android.R.id.content)` has
  to be a content frame the sub-decor can adopt, and the sub-decor's own
  `setDecorPadding`/`setAttachListener` need it to be a real `ContentFrameLayout`
  — the runtime's window is one view, not a decor tree. This is architectural,
  not a missing member: every member the run called exists;
* `TutorialActivity` — a screen started by class name whose class the JNI table
  resolves differently from the DEX index, so `getTitle` was looked up on the
  screen class instead of `android/app/Activity` (1 called miss in the report);
* no frame of the app's own content yet, because of the first gap.

## Running a modern (Android 13-era) APK, round four: the decor tree, the content frame, and a screen from the DEX index (2026-12-06)

Same target (`org.secuso.privacyfriendlysudoku` 101, AppCompat, `targetSdk` 34),
same command (`APK=... SECS=15 sh tests/smoke/manual/apk-run.sh` after
`sh tests/smoke/manual/build-loader.sh`), same host. This round took the
window's missing decor hierarchy as its first obstacle instead of an
architectural limit.

| what the run said | what it was | where it is fixed |
|---|---|---|
| `NullPointerException: setDecorPadding on a null receiver` | androidx asks the **Window** for `android.R.id.content` and the window was one view, so there was no content frame to adopt | `src/jnibase.c`: `decorBuild` builds a root decor and, inside it, a content frame (`androidx/appcompat/widget/ContentFrameLayout`, id `android.R.id.content`) before any app content exists; `Window.findViewById(int)` searches that decor first and `Window.getDecorView()` answers it |
| `ContentFrameLayout.setId(I)V`, `setForeground(Drawable)V` called and not implemented | the `View` members androidx writes on the frame it adopts (it renames the frame's id to `android.R.id.content` and sets its foreground) | `View.setId`/`getId`/`setForeground`/`getForeground`/`setBackground`/`getBackground`/`getParent`/`setContentDescription`/`getContentDescription`/`setTooltipText`/`setEllipsize`/`getTransformationMethod`/`setWillNotDraw`/`setDescendantFocusability`/`isLaidOut`/`postOnAnimation` |
| `NullPointerException: Rect.set(IIII) on a null receiver` | the content frame's padding `Rect` is a **field initialiser**, which runs in the class's constructor — and the runtime made the object without running one | `src/dexvm.c` `apak_dexvmRunCtor` runs a class's own constructor (`(Context, AttributeSet)`, then `(Context)`, then `()`), called for the decor's frame and for every inflated view of a class the APK declares |
| `NullPointerException: getDeclaredField on a null receiver`, `NoClassDefFoundError: no class android/widget/Scroller` | a Java activity through the interpreter constructs framework classes this runtime does not model (`WindowInsets`, `Scroller`, `DataSetObservable`, `SparseBooleanArray`, `EdgeEffect`) | unknown classes become phantoms for a Java activity (`apak_jniUnknownClassesBecomePhantoms`, called by `src/runner.c` when the interpreter runs the app), and `new-instance` of a class nothing implements makes a phantom instance instead of throwing |
| `TutorialActivity` "could not start" and `TutorialActivity.getTitle()` called-but-unimplemented | the screen's class is the APK's own and had no JNI-table entry, and its inherited members were looked up on the screen class | `src/jnienv.c` `apak_jniSetActivityClass` falls back to the DEX index (`apak_jniLoadClass`) when the table has no entry, which registers the class with its DEX superclass chain; `src/dexvm.c` logs which start step failed |

Measured on the same APK, same command: **2061 → 2622 interpreted calls**, the
window's content frame exists (`Window.findViewById(android.R.id.content)`
answers it, one child: the activity's content view), and the run now stops at a
member list rather than a crash: `WindowInsets.consumeDisplayCutout`,
`Scroller.<init>`, `EdgeEffect.<init>`, `ViewPager.getImportantForAccessibility`
/ `setImportantForAccessibility` / `setAccessibilityDelegate`,
`TutorialActivity.onCreatePanelView` / `getTitle`,
`ComponentActivity.onCreatePanelMenu` / `onPreparePanel` — 11 called members.
`android.R.id.content` resolving to the new frame is what let androidx reach
`applyFixedSizeWindow` at all. The members that run then asked for and got:
`View$MeasureSpec.makeMeasureSpec`/`getMode`/`getSize` (the 32-bit measure word),
`ViewConfiguration`'s static `getTapTimeout`/`getLongPressTimeout` real
milliseconds, `KeyCharacterMap.load(int)`, `MenuInflater(Context)`, and
`Resources.getIntArray`/`getBoolean(int)`, `TypedArray.getValue`,
`Rect.set`, `Html.fromHtml`.

**Not reached this round, stated plainly:** the app's own `onCreate` still does
not finish `setContentView`, so the sudoku window is still black
(`tmp/apk-frame.ppm` is a single colour). The stop is inside
`AppCompatDelegateImpl.createSubDecor`, where `WindowInsetsCompat$Impl`'s
reflective read of `android.view.WindowInsets` calls `Class.getDeclaredField` on
a null `Class` and the view constructor throws; the 13 called misses above are
the rest of the tail. Neither the mission's "nonzero frames of the app's own
content" nor "0 called misses" is met.

The suite pins what did land with three named checks:
`Window.findViewById(android.R.id.content) answers the content frame`,
`the activity's content view sits under that content frame` (in
`tests/smoke/layoutinflate_test.c`), and
`a screen class absent from the JNI table resolves through the DEX index` plus
`and the screen it names starts` (in `tests/smoke/dexvm_test.c`).
`sh tests/smoke/run-smoke.sh` from a clean `tmp/`: 810 → **815 passed, 0 failed,
0 skipped**, exit 0.

Remaining gaps, in the order the run meets them:

* `WindowInsetsCompat`'s reflective field read — a null `Class` for
  `android/view/WindowInsets` (`Class.getDeclaredField` has a real answer now;
  the class the app asks for is what is missing);
* `android/widget/Scroller`, `android/widget/EdgeEffect`,
  `android/util/SparseBooleanArray.clear` — framework classes the runtime still
  answers as phantoms (an object exists, its methods do not);
* the accessibility members on `View` (`getImportantForAccessibility`,
  `setImportantForAccessibility`, `setAccessibilityDelegate`);
* the activity lifecycle callbacks androidx forwards through
  `ComponentActivity` (`onCreatePanelMenu`, `onPreparePanel`,
  `onCreatePanelView`) and `MenuInflater.<init>`;
* only after those: `setContentView` completing and the frame being drawn.

## Running a modern (Android 13-era) APK, round five: the app's own screen draws (2026-12-06)

Same target (`org.secuso.privacyfriendlysudoku` 101, AppCompat, `targetSdk` 34),
same command (`APK=... SECS=20 sh tests/smoke/manual/apk-run.sh` after
`sh tests/smoke/manual/build-loader.sh`), same host, clean `tmp/`. This round
started from the stop the last one named — `createSubDecor` reflecting through a
null `Class` — and ended with the app's own activity's tree on screen.

| what the run said | what it was | where it is fixed |
|---|---|---|
| `NoClassDefFoundError: no class android/database/DataSetObservable`, `NoSuchMethodError: android/animation/AnimatorListenerAdapter.<init>()V`, `no class android/view/View$AccessibilityDelegate`, `GetStaticFieldID android/text/TextUtils$TruncateAt.END` | androidx's sub-decor constructs these; as phantoms they had no constructor, no callbacks and no enum constants | `src/jnibase.c`: `android.database.Observable`/`DataSetObservable` with a real observer list (`notifyChanged`/`notifyInvalidated` call `onChanged`/`onInvalidated`), `android.view.View$AccessibilityDelegate` with the framework's defaults, `android.animation.AnimatorListenerAdapter` with its empty callbacks, and `android.text.TextUtils$TruncateAt` as a real enum (`START`/`MIDDLE`/`END` exist with the class) |
| `TutorialActivity.getTitle()` and `onCreatePanelView()` called-but-unimplemented | they are `Activity` members and only existed in the ActionBar's table | `kActivity` carries `getTitle`, `setTitle(CharSequence)`, `setTitle(int)` (which resolves the string resource through the APK's table), `onCreatePanelView`, `onCreatePanelMenu`, `onPreparePanel` and `onMenuItemSelected` |
| `ViewGroup.onDraw(Canvas)` called and not implemented | the framework's `View.onDraw` has an empty body and a custom view that calls `super.onDraw(canvas)` reached nothing | `View.onDraw`/`ViewGroup.onDraw` exist with that empty body |
| the tree exists but every view is `0x0`, so `tmp/apk-frame.ppm` is one colour | Android's `addView` calls `requestLayout()` and the request walks to the window's root; the node layer has no parent links, so nothing re-laid the tree after `setContentView(View)` | `view_addView` marks the window's content view and its frame for the next layout pass (`requestWindowLayout`), and `setContentView` replaces the frame's previous child instead of stacking |
| a screen that "started" without running its `onCreate` | `callActivityMethod` answered success when the class or the method id was missing | `src/dexvm.c` logs which class declares the callback and fails loudly when the class object or method id is absent |

Measured on the same APK, same command: **2622 → 3691 interpreted calls**;
**0 unknown classes, 0 APK classes without implementation, 0 unimplemented
members (0 called)**; the second screen `TutorialActivity` starts from the APK's
DEX index with its `onCreate` resolved through its own class chain; the run
prints

```
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/TutorialActivity set its content view (androidx/appcompat/widget/ActionBarOverlayLayout) — the activity's own view tree is under android.R.id.content and the window draws it
[androidrt] lifecycle: the app's View tree is drawing at 1280x720 (60 fps)
[androidrt] lifecycle: drew 1036 frames of the activity's window at 1280x720
```

and the saved frame holds the tutorial screen's own pixels — 7 distinct
colours (a white divider at 1280×2, the pager's colours, the dots), not one
cleared colour. The count is `androidrt_activity_framesDrawn()`, incremented by
the draw pass and reported by `src/runner.c`; the pixels come from the same
software canvas the rest of the runtime draws into.

What the run shows, in the order the app builds it: the decor
(`FrameLayout` → `ContentFrameLayout` → `ActionBarOverlayLayout` →
`ContentFrameLayout` with id `android.R.id.content`), the app's
`RelativeLayout` filling 1280×720, its `ViewPager`, the dots `LinearLayout` with
three 64×56 `TextView`s, the white 1280×2 divider and the two `Button`s.
`ANDROIDPAK_LAYOUT_DEBUG=1` prints exactly that tree, one line per view, which is
how the missing geometry was found; the run also says what the window background
resolved to (`the window background is the runtime's own` here).

**Still open, stated plainly:** the app's later screens were not driven in this
round (round seven pressed the tutorial's *Skip* and reached the game activity,
which still stops before its board draws — see rounds seven and eight); nothing
was tried on a handheld; the window's `windowBackground` came from an AppCompat
resource this runtime did not resolve, so the window painted black behind the
app's tree (the tree itself paints in its own colours — **closed in the round
below**); and the frame count is this host's software canvas, not a presented
surface.

The suite pins the new behaviour with seven named checks in
`tests/smoke/layoutinflate_test.c` (`Object.getClass on a framework object
answers its Class, not null`, `Class.getSuperclass of a framework class is its
real superclass`, `Class.getDeclaredField finds a framework class's real field`,
`the activity's setContentView completed and installed its root`, `the activity's
view tree is under android.R.id.content, with its children`, `the frame counter
counts one frame per draw of the window`, `the drawn frame holds the view
tree's own colours, not one cleared colour`), all named in
`tests/smoke/run-smoke.sh`, whose clean-`tmp/` run is **822 passed, 0 failed,
0 skipped**, exit 0.

## Round six: the window's own page colour (2026-12-08)

The stop round five named — "the window's `windowBackground` comes from an
AppCompat resource this runtime does not resolve, so the window paints black
behind the app's tree" — is closed, and the whole path is now proven with
pixels rather than a claim.

| what the run said | what it was | where it is fixed |
|---|---|---|
| the window is black behind the app's tree, and the log names a `res/color` file as its background | the theme resolved, the reference was followed to the file, and the drawable rasteriser refused the file: a colour state list is a `<selector>` whose items name `android:color`, and only items with `android:drawable` were read | `src/apkdraw.c` (`loadXmlDrawable`, the `<selector>` branch): a colour item is drawn as a solid fill, the item with no `state_*` wins, and Android's "the last item is the fallback" rule holds when there is no default one. A selector that names neither a colour nor a drawable is still refused by name, so a blank view is never silent |

`windowBackgroundLoad` (`src/jnibase.c`) needed no change: it already resolved
the manifest's theme, walked the style parent chain, followed `@color/...` to
the `res/color` file, and handed that path to the drawable loader. What was
missing was the last step.

Proven end to end by `tests/smoke/windowbg_theme_test.c`, whose fixture is
shaped the way AppCompat ships resources rather than the way a minimal test
would: the manifest's `<application android:theme>` is `@style/PageTheme`,
`PageTheme` has no item of its own and inherits from `Base.PageTheme` (the
arrangement `Theme.AppCompat.Light` → `Base.Theme.AppCompat.Light` uses), that
parent holds `android:windowBackground = @color/page`, and `res/color/page.xml`
is a two-item colour state list (a pressed item and the default). The test
drives `Activity.setContentView(R.layout.main)` and
`androidrt_activity_drawFrame()`, then reads the framebuffer:

```
[androidrt] lifecycle: the window background is res/color/page.xml
PASS: the whole bottom row of the window is the theme's page colour
PASS: and so is the whole right-hand column
PASS: the page colour covers more than 80% of the window
PASS: the state list's pressed item is not what gets painted
PASS: the activity's own views drew over the page
```

The negative is measured too: with the `<selector>` change reverted, the same
fixture and the same run report the three pixel checks as failures — the
window comes out black, exactly the way the device did — so the test cannot
pass on the old behaviour.

Still open, unchanged by this round: the app's later screens are not driven
themselves (the tutorial's *Skip* is pressed from round seven on, but the game
activity still stops before its board draws), nothing has been tried on a
handheld, and the frame count is this host's software canvas rather than a
presented surface. What the window paints behind an app's tree is no longer
among them.

## Round seven: the app's own Skip handler runs; its game screen still stops (2026-12-08)

Same target (`org.secuso.privacyfriendlysudoku` 101, AppCompat), same command
(`APK=... SECS=20 sh tests/smoke/manual/apk-run.sh`), clean `tmp/`, this host.
This round set out to close round five's remaining stop — the tutorial's *Skip*
is never pressed, so the game screen never runs — and it got further than the
limitation says, without closing it. Both halves are recorded below, plainly.

**What the run said first.** On the APK F-Droid serves today `SplashActivity`'s
`onCreate` threw before any screen existed:

```
[androidrt][jni] called java/util/ArrayDeque.descendingIterator()Ljava/util/Iterator; — not implemented, returned null
[androidrt][jni] exception in a Java activity: java/lang/NullPointerException: hasNext on a null receiver (java/util/Iterator.hasNext()Z, called from androidx/activity/OnBackPressedDispatcher.hasEnabledCallbacks)
```

| what the run said | what it was | where it is fixed |
|---|---|---|
| `hasNext on a null receiver`, from `OnBackPressedDispatcher.hasEnabledCallbacks` | `ArrayDeque.descendingIterator()` answered null; androidx walks the pending back-press callbacks backwards to ask whether any is enabled | `src/jnibase.c`: a real descending iterator over the deque's list payload (`start at the tail, one step down per next()`, `NoSuchElementException` when exhausted), registered as `java/util/ArrayDeque$DescendingIterator` |
| `SdkExtensions.getExtensionVersion(I)I` was a phantom answering 0 | androidx's `BuildCompat` asks the build which extension package it has before deciding which API path to take | the class is real now and answers 0, which is what a build without the extension package answers |
| `enqueue on a null receiver`, from androidx's `JobIntentService` | `getSystemService("jobscheduler")` answered null, so the app's own skip handler faulted building its background job | `getSystemService("jobscheduler")` answers a `JobScheduler`; `enqueue(JobInfo, JobWorkItem)`, `JobWorkItem` and `getAllPendingJobs()` exist (the runtime schedules nothing, so it accepts the job and holds none) |
| `alpha on a null receiver`, from `BaseActivity.onResume` | `View.animate()` answered null, so a screen that fades itself in faulted in its own `onResume` | `ViewPropertyAnimator` exists: `start()` applies the alpha the app asked for, the geometric transforms are named once in the log as not drawn (this runtime has no animation clock) |

With those four the app runs its start-up to the tutorial, and **the Skip is
pressable**: `ANDROIDPAK_TAP_TEXT=Skip` makes the runner find the view the app
labels "Skip" in the tree it drew and inject a finger down and up into the same
input queue a device's touchscreen feeds, so the app's own click handler runs —
it reaches `startActivity(MainActivity)`, the game screen:

```
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][dexvm] org/secuso/privacyfriendlysudoku/ui/MainActivity.onCreate(Landroid/os/Bundle;)V is declared by org/secuso/privacyfriendlysudoku/ui/MainActivity (with code)
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/MainActivity set its content view (androidx/appcompat/widget/ActionBarOverlayLayout) — the activity's own view tree is under android.R.id.content and the window draws it
```

**What still stops it, and why the limitation stands.** `MainActivity.onCreate`
does not run to completion, so the game screen never becomes a drawn screen:

* `IllegalStateException: This Activity already has an action bar supplied by the window decor` — androidx's `setSupportActionBar` reached its "the window already has one" branch, which means the `?attr/windowActionBar` it read through the app's theme chain came back `true` (the app's own theme is a NoActionBar descendant, so its chain sets `false`); app-defined attribute resolution is where to look, and it was not narrowed further this round.
* `NullPointerException: getMenu on a null receiver` — `NavigationView.getMenu()` answers null, because a Material navigation view's menu is not inflated by this runtime.
* the tutorial's own layout places its children at `0,0` with `wrap_content` sizes: `RelativeLayout`'s rules (`layout_alignParentBottom`, `layout_toEndOf`, margins) are not applied, which is why the Skip button is at `[0,0 32x26]` rather than where the app puts it.
* the frame the run ends on is still two colours (the black the window starts as and the runtime's own `0x024265` container fill), not the game's board.

So pressing Skip is done and measured; rendering the screen it opens needs the
three stops above (app-attribute theme fidelity, `NavigationView`'s menu, and
`RelativeLayout` placement) before the board itself can be judged. That is why
the tutorial-only limitation stays in this document rather than being deleted:
the app now transitions out of the tutorial, and the screen it transitions to is
not yet the game.

**What the suite pins.** Six new named checks in `tests/smoke/jniservices_test.c`,
all asserted in `tests/smoke/run-smoke.sh`: `ArrayDeque.descendingIterator()
answers a real Iterator, not null`, `and walks the deque from its tail, which is
what Java's does` (the three elements come back `third second first`),
`SdkExtensions.getExtensionVersion answers 0 (a build without the extension
pack), not a phantom` and `and the member is really in the class table, so the
answer is the runtime's, not a default`, `getSystemService("jobscheduler")
answers the handheld's JobScheduler, not null` with `and enqueue(JobInfo,
JobWorkItem) takes JobIntentService's job instead of faulting on null`, and
`View.animate() answers a ViewPropertyAnimator, not null` with `and the view's
alpha is the value the animation asked for`. The negative is measured: with the
four additions reverted the same test reports **12 FAIL** and exit 1, each for
its own reason, and the restored tree is back to `SUCCESS: every service check
passed`.

## Round eight: what still stands between the Skip press and a game-screen frame (2026-12-08)

Same target and command as round seven. This round set out to render
`MainActivity`'s own board; it did not get there, and this is the measurement of
why, with the exact sites — no claim is made that the game screen draws.

What the run does today, in order (the log lines are the run's own):

```
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][dexvm] org/secuso/privacyfriendlysudoku/ui/MainActivity.onCreate(Landroid/os/Bundle;)V is declared by org/secuso/privacyfriendlysudoku/ui/MainActivity (with code)
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/MainActivity set its content view (androidx/appcompat/widget/ActionBarOverlayLayout) — the activity's own view tree is under android.R.id.content and the window draws it
[androidrt][jni] exception in a Java activity: java/lang/IllegalStateException: This Activity already has an action bar supplied by the window decor. Do not request Window.FEATURE_SUPPORT_ACTION_BAR and set windowActionBar to false in your theme to use a Toolbar instead.
```

So the app's own skip handler, its `startActivity`, its new activity and its
`setContentView` all run; `onCreate` then dies in androidx before the board's
view is laid out or drawn.

**The first blocker, measured.** androidx builds a window-decor action bar and
then rejects the app's Toolbar. The trace (`ANDROIDPAK_TRACE=requestWindowFeature`,
which now prints the caller as well as the call) names the frame that decides it:

```
[androidrt][dexvm] call androidx/appcompat/app/AppCompatDelegateImpl.requestWindowFeature(I)Z (from androidx/appcompat/app/AppCompatDelegateImpl.createSubDecor)
```

and the theme instrument added this round pins the value to the app's own
attributes (`ANDROIDPAK_THEME_DEBUG=1` now prints every `TypedArray.getBoolean`
with its attribute id):

```
[androidrt][theme] getBoolean(1) attr 0x7f04015b has=0 data=0x00000000 default=0
```

In that run 1,819 app-attribute lookups resolve through the activity theme
`0x7f110008` and 3,316 are asked, but the AppCompatTheme booleans that decide
the action bar come back *absent*, so androidx falls back to its own defaults
and builds the decor bar.
The site to fix is the chain walk, not androidx: `src/jnibase.c`'s `taResolveId`
→ `themeItem` and `src/apkres.c`'s `apak_styleValue`, which follow a style's
parent chain for a fixed 8 hops. Either that walk is too short for this theme's
chain, or the app's attributes have to be resolved through the framework theme
the chain ends in; the diagnostic that would decide between the two — naming
each hop and the style it lands in — is the next thing to add there.

**The other two blockers, unchanged and confirmed this round:**

* `androidx/material ... NavigationView.getMenu()` answers null:
  `NullPointerException: getMenu on a null receiver
  (com/google/android/material/navigation/NavigationView.getMenu()Landroid/view/Menu;,
  called from org/secuso/privacyfriendlysudoku/ui/MainActivity.selectNavigationItem)`.
  Needs the drawer's menu inflated from the `app:menu` resource an app names, and
  a `Menu` whose items are the ones that resource declares.
* `RelativeLayout`'s rules are not applied (`layout_alignParentBottom`,
  `layout_toEndOf`, `layout_below`, margins), so the app's children are laid out
  at `0,0` with their `wrap_content` sizes — the tutorial's Skip button sits at
  `[0,0 32x26]` instead of where the app puts it.

Neither is a missing single member; each is a subsystem (menu inflation; a rule
engine), which is why this round landed diagnostics instead of a half-built
version of either. The two additions that did land are small and complete:
`ANDROIDPAK_THEME_DEBUG=1` now prints the attribute id, whether the theme set it
and the value for every boolean read, and `ANDROIDPAK_TRACE=<text>` now names
the caller frame, which is what turned "androidx won't use my Toolbar" into a
named site. The suite is unchanged and green: **828 passed, 0 failed, 0 skipped**,
1 optional fixture absent, exit 0.

**The tutorial-only limitation therefore stays**, and it now says more than it
did: the app's Skip handler runs and starts its game activity, whose `onCreate`
reaches `setContentView` and stops on the action-bar decision above, with
`NavigationView`'s menu and `RelativeLayout` placement behind it. What is *not*
open any more is the claim that the runtime cannot press the tutorial's Skip —
round seven closed that, and it stays closed.

## Round nine: the action-bar stop is closed; a vector drawable is the next one (2026-12-08)

Same target (`org.secuso.privacyfriendlysudoku` 101 from F-Droid, 5,192,839
bytes), same host, same command (`APK=tests/smoke/tmp/apk/sudoku.apk SECS=35 sh
tests/smoke/manual/apk-run.sh`, with `ANDROIDPAK_TAP_TEXT=Skip`). This round
closed round eight's first stop — and it turned out not to be a hop limit at
all, but *which screen's theme* was being read.

**What was wrong, measured.** `activityTheme()` resolved the manifest's theme
once, and `nameIsLaunched()` compared the manifest's dotted class name with the
running activity's slashed DEX name without normalising both, so no activity
ever matched its own `android:theme` and every screen fell back to the
`<application>` theme. A one-off scan of every style that sets the attribute the
action bar is decided by (`ANDROIDPAK_THEME_SCAN=7f0403f7`) shows the override
the game screen was missing:

```
[androidrt][style-scan] style 0x7f11000b sets attr 0x7f0403f7 type 0x12 data 0x00000000 parent 0x7f110008
[androidrt][style-scan] style 0x7f110099 sets attr 0x7f0403f7 type 0x12 data 0xffffffff parent 0x7f1100f7
```

`0x7f11000b` is the app's NoActionBar theme (`windowActionBar=false`), parented
on `0x7f110008` — the application theme the run was using for every screen,
whose own chain answers `true` at style `0x7f110099`. androidx therefore read
`windowActionBar=true`, built a window-decor action bar, and refused the app's
Toolbar.

**What changed (`player/androidrt/src`).**

| site | change | why it matters beyond this app |
|---|---|---|
| `jnibase.c` `activityTheme()` | the theme is cached *per activity class* instead of once per run; starting another activity resolves that activity's theme | a splash screen's theme no longer leaks into the screen it starts |
| `jnibase.c` `nameIsLaunched()` | both sides compared with `/` read as `.`, and a manifest's relative `.Main` name resolved against the package | per-activity themes are actually found |
| `apkres.c` `apak_styleValue()` | the parent walk runs to the end of the chain (64 hops, a self-parent ends it) instead of stopping at 8 | deep AppCompat chains answer their own attributes instead of "not set" |
| `jnibase.c` `kWindow` | `requestFeature(int)` and `hasFeature(int)` are real: a feature bit is set once, refused when already set or after the decor exists | a window that answers nothing tells androidx nothing |
| `jnibase.c` `kContext` | `getDrawable(int)` answers the drawable this runtime can read, not null | every app that asks its context for an icon |

The run now says, in order:

```
[androidrt][theme] activity org/secuso/privacyfriendlysudoku/ui/SplashActivity is themed by 0x7f11014b
[androidrt][theme] activity org/secuso/privacyfriendlysudoku/ui/TutorialActivity is themed by 0x7f11000b
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/TutorialActivity set its content view (androidx/appcompat/widget/FitWindowsLinearLayout) — the activity's view tree is under android.R.id.content and the window draws it
[androidrt] dump: the first drawn frame is .../apk-frame.ppm (1280x720)
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][theme] activity org/secuso/privacyfriendlysudoku/ui/MainActivity is themed by 0x7f11000b
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/MainActivity set its content view (androidx/appcompat/widget/FitWindowsLinearLayout) — the activity's view tree is under android.R.id.content and the window draws it
[androidrt][jni] exception in a Java activity: java/lang/IllegalStateException: This app has been built with an incorrect configuration. Please configure your build for VectorDrawableCompat.
```

The tutorial frame is no longer one fill colour: it holds seven, read back from
the saved PPM (`000000` ×916466, `808080` ×2320, `026499` ×1696, `448bb2` ×647,
`ffffff` ×261, `80b1cc` ×160, and one more) — the NoActionBar theme the tutorial
now gets is what those colours come from, and `FitWindowsLinearLayout` instead of
`ActionBarOverlayLayout` is the same fact seen in the sub-decor. The last frame
(`ANDROIDPAK_DUMP_LAST`) is still the window's own two colours (black and
`0x024265`), not a board.

**The stop that remains, exactly.** `MainActivity.onCreate` now gets past the
action bar and dies in androidx's vector-drawable setup:
`AppCompatResources.getDrawable` → `ResourceManagerInternal.getDrawable` →
`ResourceManagerInternal.checkVectorDrawableSetup`, which throws when the
drawable for `R.drawable.abc_vector_test` is not a
`VectorDrawableCompat`/`VectorDrawable`. This runtime decodes a `<vector>`
resource into a `Bitmap`, so the fidelity fix is a drawable object that *is* a
vector drawable (bounds, intrinsic size, `draw(Canvas)`) rather than asking
androidx to accept a pixel buffer. Behind it, unchanged from round eight:
`NavigationView.getMenu()` (null receiver; no menu inflated from `app:menu`) and
`RelativeLayout`'s rules (every child at `0,0`).

No smoke check for the game screen was added: the behaviour it must assert does
not exist yet, and a check that asserts today's failure would weaken the suite
rather than pin the feature. The suite's own result with these changes is
**828 passed, 0 failed, 0 skipped**, 1 optional fixture absent, exit 0.

**The limitation, narrowed.** The action-bar stop is gone: the game activity is
themed by its own declaration, sets its content view, and the Skip handler's
`startActivity(MainActivity)` is measured end to end. What is still not true is
that the game screen draws — the board sits behind the vector-drawable stop
above, the drawer's menu and `RelativeLayout`'s rules.

## Round ten: the vector drawable is the right type; the handle does not survive the call (2026-12-08)

Same fixture (`org.secuso.privacyfriendlysudoku` 101, F-Droid), same command as
round nine. Round nine's stop #1 was attacked with real runtime behaviour and did
not land: the work was reverted rather than left half-applied, and this section
records exactly where it stops so the next pass starts at the defect instead of
at the symptom.

**What was built and measured, before the revert.** `res_getDrawable` gained a
`VectorDrawable`/`VectorDrawableCompat` object: the vector's own path data
rasterised by `apkdraw.c`, its intrinsic size, bounds, alpha, and a `draw(Canvas)`
that composites those pixels into the frame buffer (nearest-neighbour from
intrinsic size to bounds, source-over with the drawable's alpha). `Contents.
getDrawable` handed it out, and `ImageView.setImageDrawable` painted it. On the
real run that object was the right type — the runtime printed, from inside the
call:

```
[androidrt][drawable] getDrawable(0x7f080056), cached 0
[androidrt][drawable] resource 0x7f080056: vector 1
[androidrt][drawable] 0x7f080056 -> androidx/appcompat/graphics/drawable/VectorDrawableCompat (compat 1, framework 0, 44x44 alpha 255)
```

`compat 1` is `apak_jniIsInstance` saying the object *is* the class
`ResourceManagerInternal.isVectorDrawable` asks about, at its real 44×44 size. Yet
the app still threw, one line later:

```
[androidrt][jni] the game used a JNI reference after deleting it — treated as null
[androidrt][jni] exception in a Java activity: java/lang/IllegalStateException: This app has been built with an incorrect configuration. Please configure your build for VectorDrawableCompat.
```

**The blocking site.** `player/androidrt/src/jnienv.c`, `obj()` (the function that
validates a handle coming from interpreted code) finds `DEAD_MAGIC` on the
drawable this native returned, nulls it, and
`androidx/appcompat/widget/ResourceManagerInternal.checkVectorDrawableSetup` then
sees a null drawable and raises the configuration error. It is a handle-lifetime
defect, not a drawable-type defect: `apak_jniRetain` on the returned object before
returning did not prevent it, and neither did two retains (measured, same
message), so the release that kills it is not a simple refcount drop the caller
can compensate for — it is the frame bookkeeping described in `jnienv.c` around
`PopLocalFrame`. What it needs is a fix in that bookkeeping (a value returned by a
native and stored by interpreted code must stay valid), after which the vector
check passes on the object already proven acceptable.

The attempt also exposed one genuine crash and fixed it while measuring: the first
version closed the loaded draw twice (`apak_drawClose` after the pixels were
handed off), which ASan reported as `heap-use-after-free ... in apak_drawClose
(apkdraw.c:1141) from res_getDrawable (jnibase.c:7408)`. That version was reverted
with the rest, so the tree carries no part of it.

**State of the tree.** Round nine's fixes stand (per-activity themes, the deeper
style walk, `Window.requestFeature`, `Context.getDrawable`); nothing from this
round remains — `src/jnibase.c`, `src/apkdraw.c` and `src/apkdraw.h` were restored
and the loader rebuilt from them. The real run therefore still ends at the vector
check, and the limitation is unchanged: the tutorial renders with the app's own
theme, the Skip press starts `MainActivity` and its `onCreate` reaches
`setContentView`, and the board is behind the two stops below.

Remaining stops, in the order the run hits them:

1. `androidx/appcompat/widget/ResourceManagerInternal.checkVectorDrawableSetup`:
   `IllegalStateException: This app has been built with an incorrect
   configuration. Please configure your build for VectorDrawableCompat.` — the
   handle-lifetime defect above (`player/androidrt/src/jnienv.c`, `obj()`).
2. `com/google/android/material/navigation/NavigationView.getMenu()`:
   `NullPointerException: getMenu on a null receiver` — no menu inflated from the
   drawer's `app:menu`.
3. `RelativeLayout` rules (`layout_alignParentBottom`, `layout_toEndOf`,
   `layout_below`, `layout_centerHorizontal`, margins) are not applied: every child
   sits at `0,0`.

No smoke check was added: the game screen does not draw yet, so a check would have
to assert today's failure, which weakens the suite instead of pinning the feature.
The suite is unchanged and green.

## Round eleven: the returned object survives, the vector drawable lands, the drawer's params do not (2026-12-08)

Same fixture (`org.secuso.privacyfriendlysudoku` 101, F-Droid, 5,192,839 bytes), same
harness. This round closed two of the three stops named in round ten and found the
next two; it did not reach a game-screen frame, so nothing was added to the smoke
suite and the tutorial-only limitation stays.

### The JNI lifetime defect, and what it actually was

Round ten reported that a drawable a native returned arrived dead. Measuring the
object's whole life (a temporary trace on `retainLocked`/`releaseLocked`/
`addLocalLocked`, and the class of the handle `obj()` rejected) showed something
different from the guess: the object was a **Bitmap** that had never been a local
reference at all, and the only reference it ever had was one the reader itself took
and then gave back:

```
[androidrt][drawable] getDrawable(0x7f080056), cached 0
[androidrt][jni] retain 0x...67f0 refs=1
[androidrt][jni] release 0x...67f0 refs=1
[androidrt][jni] free 0x...67f0 android/graphics/Bitmap refs 0
[androidrt][jni] return android/content/Context.getDrawable -> 0x...67f0 android/graphics/Bitmap magic=dead refs=0
```

`allocObject` (`player/androidrt/src/jnienv.c`) created every object with
`refs = 0`: the creator held nothing, and the value only became owned when the
return path in `invoke()` made it a local of the calling frame. Anything the native
did between creating the object and returning it — dropping a temporary, freeing a
state object that outlived its use — destroyed the object it was about to return.

The fix is at that contract, not at a call site: **an object this runtime creates for
Java starts with one reference, held by its creator**, and the return path still
makes it a local reference of the caller as well. A native that builds an object and
returns it therefore hands over a live object whatever it cleans up on the way out,
and the caller's frame holds its own reference.

Measured after the fix, the same run no longer reports a dead handle for the
returned drawable, and the `RETO` fall-through that had returned the Bitmap after
logging the VectorDrawable was fixed too (`RETO` only assigns; the vector branch
now returns).

### The vector drawable, landed

`res_getDrawable` hands a `<vector>` resource out as
`android/graphics/drawable/VectorDrawable` — the platform drawable for a vector on
API 21+, and the type `ResourceManagerInternal.isVectorDrawable` accepts by name —
carrying the pixels `apkdraw.c` rasterised from the vector's own path data, its
intrinsic size, its bounds, its alpha, and a `draw(Canvas)` that composites those
pixels into the frame buffer source-over. `ImageView.setImageDrawable` paints it.
The run now reports:

```
[androidrt][drawable] 0x7f080056 d=yes b=yes bmp=yes vector=1 size=44x44
[androidrt][drawable] 0x7f080056 -> android/graphics/drawable/VectorDrawable (compat 0, framework 1)
```

and `checkVectorDrawableSetup` no longer throws: the
`IllegalStateException: This app has been built with an incorrect configuration`
line is gone from the run.

### What else the run needed, and what still stops it

`MainActivity.onCreate` now gets past the vector check, its level query and its
theme reads, because this round added, in the runtime:

- `android.database.sqlite` — `SQLiteOpenHelper.getWritableDatabase`/
  `getReadableDatabase`, `SQLiteDatabase.query`/`rawQuery`/`execSQL`/`insert`/
  `update`/`delete`/transactions, and a cursor. (This round's store was an empty
  one; round thirty-one gave it a file under the app's data folder, so its rows
  outlive a run — see [round thirty-one](#round-thirty-one-the-apps-database-outlives-the-run-2026-12-12).)
- `Resources$Theme.obtainStyledAttributes(AttributeSet, int[], int, int)` (and the
  three-argument form), which androidx's `ActionBarDrawerToggle` asks for and which
  answered null, so `TypedArray.getColor` was called on a null receiver.
- `Activity.getString(int)`, answered from the APK's resources.
- `ViewGroup.addView` giving the added child its LayoutParams — the caller's when it
  passed any, otherwise the parent's own `generateDefaultLayoutParams()` — and
  `Gravity.getAbsoluteGravity`, so a drawer child's gravity resolves.

With those in place the drawer's parameters arrive: the children the runtime's
inflater attaches (`addChildView` in `player/androidrt/src/jnibase.c`, which calls
`rt_viewgroup_add` directly rather than `ViewGroup.addView`) now get their
LayoutParams from the width and height the layout attributes already put on them,
so `View.getLayoutParams()` answers an object instead of null and
`DrawerLayout.getDrawerViewAbsoluteGravity` reads `gravity` from it.

### Where the run stands

The fixture now goes create → tutorial frame → Skip → the game screen, and the game
screen's own `onCreate` runs to completion with **no exception in the run at all**:

```
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][theme] activity org.secuso.privacyfriendlysudoku/ui/MainActivity is themed by 0x7f11000b
[androidrt] lifecycle: org.secuso.privacyfriendlysudoku/ui/MainActivity set its content view (androidx/appcompat/widget/FitWindowsLinearLayout)
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku/ui/MainActivity
[androidrt] lifecycle: the app's View tree is drawing at 1280x720 (60 fps)
[androidrt] lifecycle: drew 920 frames of the activity's window at 1280x720
```

`androidx/drawerlayout/widget/DrawerLayout` inflates with two children,
`CoordinatorLayout` and `AppBarLayout` under it, the `NavigationView` (id
`0x7f090156`) among them — the app's own tree, not a substitute for it.

What is still missing is that the frames it draws are **empty**: the frame the run
ends on is 1280×720 of a single colour (`000000`, 921,600 pixels, one distinct
colour). The window is up and drawing; its children paint nothing yet — the next
piece is why (the drawer's children measure to zero, and the game board itself is a
custom `View` whose `onDraw` the runtime has not been asked for). No board pixels
have been captured, so no smoke check was added: a check now would have to assert
today's black frame, which weakens the suite instead of pinning the feature. The
suite is unchanged and green (828 passed, 0 failed, 0 skipped).


## Round twelve: the inflated tree gets Android's stacking rule, the menu's own `android:onClick` runs, and a smoke check pins the frame (2026-12-08)

Round eleven ended on one sentence: the app's window was up and drawing at
1280x720, and the frame it drew was 921,600 pixels of a single colour. This round
found the line that made that true, closed it, and landed the check that refuses
to let it come back.

### One colour because the tree never got geometry

`jview_stacksChildren()` — the predicate `rtv_measure` and `rtv_layout_children`
ask to decide whether a `ViewGroup` arranges its children in sequence (a
`LinearLayout` does) or stacks them on top of each other (`FrameLayout` does) —
answered from a **list of stacking containers by name**. A container whose class
was not on that list fell into the linear row path. `DrawerLayout` and
`CoordinatorLayout` are not on that list, so the app's whole screen was measured
as a row: the drawer took the width, the content took none, every child was laid
out at `0,0` with a zero size, and nothing painted.

The fix is the platform's rule rather than a list
(`player/androidrt/src/jnibase.c`, `jview_stacksChildren`): only `LinearLayout`,
`TableLayout`, `TableRow`, `RadioGroup` and `AbsoluteLayout` lay children out in
sequence; every other `ViewGroup` stacks them. The app's own inflated tree then
gets real rectangles — `ANDROIDPAK_LAYOUT_DEBUG=1` on the screen the Skip press
opens:

```
[androidrt][layout]         androidx/drawerlayout/widget/DrawerLayout id=7f0900b4 [0,0 1280x720]
[androidrt][layout]           androidx/coordinatorlayout/widget/CoordinatorLayout id=00000000 [0,0 1280x720]
[androidrt][layout]             com/google/android/material/appbar/AppBarLayout id=7f090053 [0,0 1280x0]
[androidrt][layout]             android/widget/LinearLayout id=7f090121 [0,0 1280x720]
```

### The menu's buttons had no listener: `android:onClick`

With real geometry the second tap found the button the app labels
`新しいゲーム` at its 592x46 rectangle and pressed it — and nothing happened.
The layout names its handler instead of setting a listener
(`android:onClick="onClick"`, framework attribute `0x0101026f`), and the
inflater ignored the attribute, so the view had no listener at all; `View` had
no `performClick()` either. Both now exist: the inflater stores the method name
on the view (`RtView.onClickName`), and `runViewClick` calls the listener the app
set, or the method the layout named on the view's activity, from
`onTouchEvent` (on the up event, exactly as Android orders it) and from
`performClick()`.

The app's handler then ran and **hit the next stop**: `Toast.makeText(...)`
answered null, because `makeText` returned its receiver and a static call has
none:

```
[androidrt][jni] exception in a Java activity: java/lang/NullPointerException: show on a null receiver (android/widget/Toast.show()V, called from ...)
```

`Toast` is now a real object carrying its text (`makeText` in both overloads:
`CharSequence` and string resource id, split because the first version read a
resource id as a pointer and crashed at fault address `0x7f100058`), and `show()`
writes the text to the log once. The handler's toast is the run's proof that the
app's own code was reached through its own view tree:

```
[androidrt][jni] toast: バックグラウンドで新しいレベルを生成中…
```

### The screen that started another screen died under its own callback

Pressing Skip starts `MainActivity` and the tutorial's own posted callback then
calls `finish()`. `apak_jniSetActivityClass` (`player/androidrt/src/jnienv.c`)
cleared `F_PERMANENT` from the previous activity object and left nothing holding
it, so the object was freed while the app still pointed at it:

```
[androidrt][jni] the game used a JNI reference after deleting it — treated as null
[androidrt][dexvm] no method org/secuso/privacyfriendlysudoku/ui/TutorialActivity.finish()V (kind 0, receiver class )
[androidrt][jni] exception in a posted callback: java/lang/NoSuchMethodError: org/secuso/privacyfriendlysudoku/ui/TutorialActivity.finish()V
```

The comment above that code already promised "the screen that started it keeps
its own object"; the runtime now really does keep one (`retainLocked(g_activity)`
when the screen changes), so the app's callback runs `finish()` on a live object
and both lines are gone from the run.

### The run, as it happens

A fresh data directory, as on a new handheld — the app opens its tutorial, its
own Skip handler closes it, and the menu button is pressed after that
(`tests/smoke/manual/apk-run.sh` with `ANDROIDPAK_TAP_TEXT=Skip
ANDROIDPAK_TAP2_TEXT=新しいゲーム`):

```
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku.ui.TutorialActivity
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku.ui.MainActivity
[androidrt] input: pressing the view the app labels "新しいゲーム" at (960,138), its 592x46 rectangle
[androidrt][jni] toast: バックグラウンドで新しいレベルを生成中…
[androidrt] lifecycle: drew 1504 frames of the activity's window at 1280x720
```

The frame the run ends on is 1280x720 with **three** distinct colours: `000000`
(901,200 px, the window), `ffffff` (18,352 px, the app's own menu text) and
`a14260` (2,048 px, its toolbar). No `used a JNI reference after deleting it`
line, no `incorrect configuration` exception.

### The check

`tests/smoke/run-smoke.sh` section 4f ("the real Sudoku APK: an AppCompat
activity's own tree, drawn") drives that same run and asserts, on the app's own
output: the tutorial screen starts, the Skip control is pressed, the handler
starts `MainActivity`, the menu layout's control is pressed, the
`android:onClick` handler runs (its toast line), the window draws at 1280x720,
no dead-reference line and no vector configuration exception appear, and the
captured frame holds at least three distinct colours.
`tests/smoke/ppmcolours.c` decodes the PPM the runner dumps and prints
`colours: N`.

The fixture lives at `tmp/apkstore-trial/org.secuso.privacyfriendlysudoku_101.apk`
(the suite wipes `tests/smoke/tmp`, so a fixture there would not survive a run);
`ANDROIDRT_SUDOKU_APK` points it elsewhere. When it is missing the check
**fails** — it does not skip — naming the exact path and the `curl` line that
fetches it, because a suite that stays green without the fixture would be
claiming a screen it never saw. Run that way
(`ANDROIDRT_SUDOKU_APK=/tmp/no-such-sudoku.apk sh tests/smoke/run-smoke.sh`):

```
FAIL: REFUSED: the Sudoku APK fixture is missing at /tmp/no-such-sudoku.apk — download it with: curl -fsSL -o /tmp/no-such-sudoku.apk https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk (or point ANDROIDRT_SUDOKU_APK at an APK) and run the suite again; this check never passes without it
== smoke: 828 passed, 1 failed, 0 skipped, 1 optional fixture(s) absent ==
```

### What the check says when the fix is gone

Putting `DrawerLayout` and `CoordinatorLayout` back on the linear list in
`jview_stacksChildren` (the pre-fix behaviour), rebuilding and re-running the
suite:

```
FAIL: the second tap presses the control the menu layout labels (no "input: pressing the view the app labels "新しいゲーム"" in .../sudoku.log)
FAIL: the layout's android:onClick reaches the app's own handler (no "toast: バックグラウンドで新しいレベルを生成中" in .../sudoku.log)
FAIL: no drawable was used after its JNI reference was deleted (unexpected "used a JNI reference after deleting it" in .../sudoku.log)
FAIL: the captured frame holds 1 distinct colour(s) (see .../sudoku-colours.log); the app's tree drew a flat window
== smoke: 836 passed, 4 failed, 0 skipped, 1 optional fixture(s) absent ==
```

Restored, the same suite run is:

```
== smoke: 840 passed, 0 failed, 0 skipped, 1 optional fixture(s) absent ==
```

exit 0.

### What still stands between this frame and a board

The button this round made pressable is the app's *new game*, and it runs into
the level store. `MainActivity.onClick` in the traced run:

```
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/NewLevelManager.isLevelLoadable(Lorg/secuso/privacyfriendlysudoku/game/GameType;Lorg/secuso/privacyfriendlysudoku/game/GameDifficulty;)Z (from org/secuso/privacyfriendlysudoku/ui/MainActivity.onClick)
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/database/DatabaseHelper.getLevels(...)
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/NewLevelManager.checkAndRestock()V (from org/secuso/privacyfriendlysudoku/ui/MainActivity.onClick)
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/GeneratorService.enqueueWork(Landroid/content/Context;Landroid/content/Intent;)V (from org/secuso/privacyfriendlysudoku/controller/NewLevelManager.checkAndRestock)
```

`enqueueWork` is the last call the app's own code makes, and then the app shows
its "generating a new level in the background" toast and waits. Two stops, in
the order the run hits them:

1. **The level store.** `android.database.sqlite` was, at this point, an empty
   database: `getLevels` answers no rows and there was no file to put a
   generated level in (round thirty-one gave the store one — see [round
   thirty-one](#round-thirty-one-the-apps-database-outlives-the-run-2026-12-12)). `NewLevelManager.isLevelLoadable` therefore
   always answers false, so the app never has a puzzle to open — the game screen
   exists only once the store can hold one.
2. **The background service.** `GeneratorService` is a `JobIntentService`;
   `enqueueWork(Context, Intent)` dispatches through androidx and the runtime has
   no `Context.startService`/`JobScheduler` behind it, so the work never runs.

The limitations this round *drops* are the ones it closed: the drawer geometry,
the unpressable `android:onClick` button, the null `Toast`, and the dead
reference under the app's own `finish()`. What remains is narrower than round
eleven's "the board is a custom view nobody asked to draw": the tutorial and the
main menu draw with real geometry and their own handlers run, and the board needs
the level store and service execution above. Two smaller geometry gaps are still
visible in the tree dump — `AppBarLayout` measures to `1280x0` (its
`actionBarSize` dimension attribute) and the tutorial's `RelativeLayout` still
places its children at `0,0` with `wrap_content` sizes, which is why Skip is
pressed at `(16,13)` inside a 32x26 button rather than where the layout puts it.

## Round thirteen: a writable level store and the service path behind `enqueueWork` (2026-12-08)

Round twelve pinned the screen up to the game menu. The next stop was the level
the app never had: `MainActivity.onClick` asks `NewLevelManager` for a level,
`checkAndRestock` hands the request to `GeneratorService.enqueueWork(Context,
Intent)`, and both halves of that — a writable `android.database.sqlite` and a
service dispatch — were stubs. Both are real now, and this round records what
that bought and what it does not.

**The store.** `android.database.sqlite` is backed by a database that
is *writable*, keyed by database name (it was in memory only in this round;
round thirty-one keeps it in a file under the app's data folder): `SQLiteOpenHelper.getWritableDatabase()`
runs the app's own `onCreate(db)` (so the schema in the trace is
`org.secuso.privacyfriendlysudoku.controller.database.DatabaseHelper.onCreate`,
not one written here), `SQLiteDatabase.execSQL` parses CREATE/DROP/ALTER/INSERT/
UPDATE/DELETE/SELECT, `ContentValues` (`put`/`getAsString`/`keySet`/...) carries
the columns, `insert`/`update`/`delete`/`query`/`rawQuery` act on the table, and
a `SQLiteCursor` walks the rows it selected with the column list the app asked
for (`getColumnIndex`, `getString`, `getInt`, `moveToNext`, `getCount`, ...).
`sqlite_master` is synthesised so the app's own `SELECT name FROM sqlite_master
WHERE type = 'table'` loop sees its tables. A real run shows the app inserting
into its own table:

```
[androidrt][db] insert into levels
[game][GeneratorService][D] Generated: Default_6x6,	Easy
[androidrt][db] query levels (columns given) where level_difficulty = ? AND level_gametype = ? -> rows
```

**The service path.** `JobScheduler.schedule`/`enqueue` now create the scheduled
component, run its own `<init>`, `onCreate()` and `onStartCommand()`, and then do
what the framework does on API 26+ — hand the job to the `JobServiceEngine` the
service built in `onCreate` (`mJobImpl`) through `onStartJob(JobParameters)`.
That is enough for androidx's own `JobIntentService` to start its processor
(`CommandProcessor`, an `AsyncTask`), take the intent off the `JobWorkItem` and
call the app's `onHandleWork`:

```
[androidrt][job] the app scheduled org.secuso.privacyfriendlysudoku.controller.GeneratorService (job 1000); running its work
[androidrt][job] org.secuso.privacyfriendlysudoku.controller.GeneratorService.onStartJob(1000)
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/GeneratorService.onHandleWork(Landroid/content/Intent;)V (from androidx/core/app/JobIntentService$CommandProcessor.doInBackground)
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/controller/GeneratorService.handleGenerationStart(Landroid/content/Intent;)V
```

Behind that path the app needed a handful of framework pieces that were answering
null and stopping it: `android.util.Pair` (the generation list is a list of
`Pair<GameType, GameDifficulty>`, and every pair held two nulls),
`Enum.valueOf(Class, String)` (which is how the intent's extras name the type and
the difficulty), `System.getProperties()` (`java.util.Properties` is real now, and
the getters still answer the runtime's own `line.separator`/`os.name`/
`http.agent` first, so the DEX fixture's checks keep passing), `Intent.setAction`
(the action used to be dropped, so the generator compared against `MAIN` and took
neither branch), `Notification.Builder` (the service's progress notification; an
unimplemented overload answered null and the app's own work died with
`NullPointerException: setContent on a null receiver`), and a `Handler`/
`Message`/`Looper`/`HandlerThread` message loop, since a `Handler` message is how
a service schedules work on its own looper.

**What does not happen yet, and the measurement.** The runtime runs Java on one
thread, and that thread is the frame loop: `androidrt_jobsPump()` (in
`player/androidrt/src/jnibase.c`, called from the frame loop in
`src/runner.c`) runs the queued job inline. The app's `onHandleWork` regenerates
its *whole* level list — 42 (type, difficulty) pairs — before it returns, so the
frame loop is blocked for the entire generation. Measured on the fixture: 264
rows written to `levels` in 120 s of the app's own time, and the frame counter
does not advance while it runs. Two consequences, both observed:

* the scripted taps and the app's `finish()` never happen inside the window the
  4f check gives the run — with the pump wired in, `the real Sudoku APK runs to
  the end of its launch` fails with `exit 124` (the harness had to kill it);
* `NewLevelManager.isLevelLoadable` only turns true once that run is over, so
  `GameActivity` still never starts inside a run: the game screen's board is not
  drawn, and section 4f still pins the tutorial and the game menu it pinned in
  round twelve (`840 passed, 0 failed, 0 skipped, 1 optional fixture(s) absent`).

The queued-job path is therefore implemented and proven up to the app's own
`onHandleWork` and its own inserts, but the pump call is not wired into the frame
loop — wiring it makes the app's generation outlast every run and takes the
existing check red. What remains between this and a board is a way to run
interpreted service work off the frame loop (a worker thread for the AsyncTask
processor, or a job pump that yields), not more of the app's own code.

## Round fourteen: the app's service work leaves the frame loop, its screens get their own intents, and the game screen runs its own `onCreate` (2026-12-08)

Round thirteen left the queued-job pump out of the frame loop, because running
`GeneratorService.onHandleWork` inline stalls the loop for the whole generation.
This round moves that work to a worker thread instead:

* `androidrt_jobsPump()` (`player/androidrt/src/jnibase.c`, called from the frame
  loop in `src/runner.c`) now only *hands* the queue to `jobWorkerMain`, which
  runs `jobRunNow` on its own thread with that thread's own JNI environment
  (`apak_jniThreadEnv`), the way `JobScheduler` runs a service off the main
  loop. The app keeps drawing and its taps keep arriving while the generator
  fills the store: in one 220 s run the second and third presses both landed
  *while* `Generated:` lines were still coming out, and the run drew 4375 frames
  of its window.
* `startedIntentNamesThisScreen` compared the intent component's **dotted** class
  name (`org.secuso.privacyfriendlysudoku.ui.GameActivity`) with the running
  screen's **JNI-form** name (`org/secuso/privacyfriendlysudoku/ui/GameActivity`),
  so no screen ever matched the intent that started it and `Activity.getIntent()`
  answered the launch's empty intent. `GameActivity` then read none of its
  extras, fell back to its 9x9/Moderate defaults and died with
  `java/lang/IllegalArgumentException: There is no level`. With the two names
  normalised the same way, the screen receives its own intent: the exception is
  gone and `GameActivity.onCreate` runs.
* `tests/smoke/manual/sudoku-prefs.py` writes the app's own saved choice
  (`lastChosenGameType`, `lastChosenDifficulty`, in Android's
  `<data>/shared_prefs/<package>_preferences.xml` shape) into a run's data
  directory. `MainActivity.onCreate` reads exactly those keys, and the
  generator fills the combos it is asked for first, so a run starts as a player
  who last chose 6x6/Easy instead of waiting for the 9x9 list to come round.
* `tests/smoke/ppmcolours.c` takes `--grid N` and prints, per region of the
  captured frame, how many distinct colours it holds plus `busy cells: B of N²`
  — a frame can be "several colours" and still be chrome only, and this says
  which regions actually carry content.

What the run reaches now, and where it stops. With the settings above the menu's
own `新しいゲーム` press finds a loadable level (the store has 6x6/Easy rows the
app generated), and the app starts `GameActivity`: its `onCreate` runs,
`GameController.loadLevel` is called with the level the app itself stored, and
then the app's own `QQWing` code walks into a null array:

```
[androidrt][jni] exception in a Java activity: java/lang/NullPointerException: array read on a null array
[androidrt][dexvm] the calls that led here:
[androidrt][dexvm]     org/secuso/privacyfriendlysudoku/controller/GameController.loadLevel -> ...
[androidrt][dexvm]     org/secuso/privacyfriendlysudoku/controller/qqwing/QQWing.mark -> ... QQWing.getPossibilityIndex(II)
[androidrt][jni] exception in a Java activity: java/lang/NullPointerException: array-length of a null array
[androidrt][dexvm] org.secuso.privacyfriendlysudoku.ui.GameActivity could not start: its onCreate did not run to completion
```

`QQWing`'s own arrays are allocated in its constructor, two of them through
`randomBoardArray = fillIncrementing(new int[BOARD_SIZE])` /
`randomPossibilityArray = fillIncrementing(new int[ROW_COL_SEC_SIZE])`; the
interpreter is asked to read/length an array reference that is null there, so
the screen's `onCreate` never completes inside a run and the frame the run ends
on is still chrome only:

```
frame: board.ppm 1280x720
colours: 3
colour 000000 901200
colour ffffff 18352
colour a14260 2048
grid: 6 x 6
busy cells: 7 of 36
```

That is the exact stop, and it is narrower than round thirteen's: the store, the
service, the worker thread, the level the app generated and the game screen's
own `onCreate` all run; what is missing is an array reference the interpreter
hands back null to `QQWing`.

Section 4f of `tests/smoke/run-smoke.sh` gained the two assertions this round can
honestly make on the same fixture run — the app's own service is started through
the job engine (`onStartJob(1000)`) and its generator writes levels while the
window draws (`Generated: `) — on top of the tutorial, the Skip handler, the
menu's `android:onClick` toast, the 1280x720 frame with three or more colours, and
the JNI/vector negatives it already pinning. Turning the enabling change off is
what the two new assertions catch: with `androidrt_jobsPump()` removed from the
frame loop (`src/runner.c`) and the loader rebuilt, the same fixture run printed
**no** `[androidrt][job]` line, **no** `onStartJob(1000)` and **no** `Generated:`
line at all (`onStartJob lines: 0`, `Generated lines: 0`, `job lines: 0`), so both
fail; with the call back, the whole suite is `== smoke: 842 passed, 0 failed, 0
skipped, 1 optional fixture(s) absent ==` and exits 0 — the same suite that was
840 checks before these two were added, and the "1 optional fixture absent" is the
optional fixture the suite has always reported (the Sudoku APK itself is found at
`tmp/apkstore-trial/org.secuso.privacyfriendlysudoku_101.apk`).

No board assertion was added: there is no board frame to pin yet, and a check
for one would only be red.

## Round fifteen: why the board was null — a missing `java.lang.reflect.Array` (2026-12-08)

The stop round fourteen ended on was a `NullPointerException` in the app's own
`QQWing`, and the guess then was a lost array reference. The reference was not
lost: the app never got an array. Its `GameBoard.<init>(GameType)` builds the
board through reflection:

```
[androidrt][dexvm]     org/secuso/privacyfriendlysudoku/game/GameBoard.<init> -> java/lang/reflect/Array.newInstance(Ljava/lang/Class;[I)...
[androidrt][field] store org/secuso/privacyfriendlysudoku/game/GameBoard.field <- (nil) (null, declared [[Lorg/secuso/privacyfriendlysudoku/game/GameCell;) in org/secuso/privacyfriendlysudoku/game/GameBoard.<init>(Lorg/secuso/privacyfriendlysudoku/game/GameType;)V
[androidrt][field] org/secuso/privacyfriendlysudoku/game/GameBoard.field reads back null (declared [[Lorg/…GameCell;) in org/secuso/privacyfriendlysudoku/game/GameBoard.initCells([I)V
[androidrt][jni] exception in a Java activity: java/lang/NullPointerException: array read on a null array
```

`java.lang.reflect.Array` was not implemented in the runtime at all, so
`Array.newInstance` resolved to a phantom method that answered `null`; the app
stored that `null` into its own `GameCell[][] field`, and every later cell read
in the app's code was a read on a null array. Two runtime gaps, both fixed in
`src/jnibase.c` and both general rather than `QQWing`- or Sudoku-specific:

* **`java.lang.reflect.Array` implemented**: `newInstance(Class, int)`,
  `newInstance(Class, int[])` (a multi-dimension request is an array of arrays;
  each level's class name is the component's descriptor with one `[` more, which
  is what makes the app's own `(GameCell[][])` cast succeed), `getLength`,
  `get`/`set`, `getInt`/`setInt`.
* **`new-array` of an array type allocates**: a descriptor whose component is
  itself an array (`[[L…;`, `[[I`) allocated nothing before, because the element
  *class* of the outer level was looked up as a class name and the lookup failed
  with an exception pending. The outer level is now an object array of the
  component's array class, and an unknown element class falls back to
  `java/lang/Object` instead of leaving an exception behind.

After both, the game screen starts on its own and finishes its own `onCreate`
with the level the app generated — no `There is no level`, no
`NullPointerException` from `GameController.loadLevel` or `QQWing`:

```
[androidrt] input: pressing the view the app labels "新しいゲーム" at (960,138), its 592x46 rectangle
[androidrt][dexvm] org/secuso/privacyfriendlysudoku/ui/GameActivity.onCreate(Landroid/os/Bundle;)V is declared by org/secuso/privacyfriendlysudoku/ui/GameActivity (with code)
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/GameActivity set its content view (androidx/appcompat/widget/FitWindowsLinearLayout) — the activity's own view tree is under android.R.id.content and the window draws it
```

**The board still does not reach the screen, and the reason is geometry, not
code.** The app inflates its board and its 36 cells (a 6×6 level, from the saved
`Default_6x6`/`Easy` choice) into the game screen's tree, but the runtime's
layout pass gives the board and every cell a zero-sized rectangle:

```
[androidrt][layout]               org/secuso/privacyfriendlysudoku/ui/view/SudokuSpecialButtonLayout id=7f0901e1 [24,24 0x672] bg=00000000 kind=0
[androidrt][layout]               org/secuso/privacyfriendlysudoku/ui/view/SudokuFieldLayout id=7f0901e0 [24,24 0x0] bg=ffcccccc kind=0
[androidrt][layout]                 org/secuso/privacyfriendlysudoku/ui/view/SudokuCellView id=00000000 [24,24 0x0] bg=00000000 kind=0
… 35 more cells, every one 0x0
```

and the captured game-screen frame is the empty window:

```
frame: tests/smoke/tmp/board.ppm 1280x720
colours: 1
colour ffffff 921600
```

The board's cells are placed by `SudokuCellView.setValues` →
`RelativeLayout.LayoutParams(w, h)` with `leftMargin`/`topMargin`, and the
`ConstraintLayout` the board sits in is `0dp`-sized (match-constraint), so the
board's size and its cells' sizes both come from layout semantics the runtime
approximates. Making the runtime honour `onMeasure`/`onLayout` and
`LayoutParams` margins was attempted in this round and **reverted**: it put the
main menu's buttons at 0 px tall, which is a regression in behaviour the suite
already pins, and a half-working layout engine is worse than the honest gap. The
menu was re-verified after the revert (`pressing the view the app labels
"新しいゲーム" at (960,138), its 592x46 rectangle`).

So the honest state is: the missing `Array` was the reason there was no board at
all, and it is fixed; what remains is the layout of the app's own board views
(`SudokuFieldLayout`/`SudokuCellView` inside a `ConstraintLayout`, sized from
`LayoutParams` margins), which the runtime cannot lay out yet. No smoke check
pins a board frame because there is still no board frame; section 4f keeps
pinning the service dispatch and the generator that a real run does perform.
(Round sixteen below closes this: the board renders, and section 4f pins it.)

## Round sixteen: the board draws — four runtime gaps between `onLayout` and a pixel (2026-12-08)

Round fifteen ended with the game screen's own `onCreate` complete and its
inflated tree in place, but every node of the board at zero size:

```
[androidrt][layout]               org/secuso/privacyfriendlysudoku/ui/view/SudokuFieldLayout id=7f0901e0 [24,24 0x0] bg=ffcccccc kind=0
[androidrt][layout]                 org/secuso/privacyfriendlysudoku/ui/view/SudokuCellView id=00000000 [24,24 0x0] bg=00000000 kind=0
```

and a captured frame of one colour. This round drove the same real run
(`tests/smoke/manual/apk-run.sh`, `ANDROIDPAK_TAP_TEXT=Skip` at 2.5 s,
`ANDROIDPAK_TAP2_TEXT=新しいゲーム` at 8–18 s, `ANDROIDPAK_LAYOUT_DEBUG=1`,
`ANDROIDPAK_DUMP_LAST`) until the frame was the board the app computed, and
each stop turned out to be a runtime gap, not the app's:

1. **The LayoutParams table had 64 entries for the whole screen.**
   `applyViewLayoutParams` kept a view's `LayoutParams` in a fixed array
   (`#define VIEW_LPS 64`); `viewExtraSlot` answered `-1` once it was full, and
   the function returned before reading anything. The cells do call
   `setLayoutParams` — the call reached `IMPL(view_setLayoutParams)` — but by
   then the game screen's chrome had taken the table, so a cell's width,
   height and margins were dropped on the floor and the cell stayed 0×0. The
   table now grows with the views on the screen (`realloc`, doubling), because
   one view per board cell is an ordinary screen, not an edge case.

2. **`View.onLayout(boolean, int, int, int, int)` was wired to
   `layout(int, int, int, int)`.** The app's own `SudokuFieldLayout.onLayout`
   starts with `super.onLayout(changed, l, t, r, b)`, and the runtime read that
   as a four-argument layout: `changed` (1) became the left edge. Every pass
   ended by re-laying the board out at `(1,24)-(24,1256)` — a 23 px strip —
   so the board's own background and section lines painted a sliver:

   ```
   [androidrt][layout]               org/secuso/privacyfriendlysudoku/ui/view/SudokuFieldLayout id=7f0901e0 [1,24 23x1232] bg=ffcccccc kind=0
   y=80: 0-0 a14260 | 1-2 cccccc | 3-3 000000 | 4-11 cccccc | 12-12 000000 | 13-21 cccccc | 22-22 000000 | 23-23 cccccc | 24-1279 a14260
   ```

   On Android `View.onLayout` is empty and only a `ViewGroup` overrides it, so
   `onLayout(ZIIII)V` is now a no-op; `layout(IIII)V` keeps the four-argument
   implementation.

3. **A `RectF` did not keep its edges, and `drawRect(RectF, Paint)` did not
   exist.** A cell paints its face with
   `canvas.drawRect(new RectF(3, 3, mWidth - 3, mHeight - 3), p)`. `RectF`'s
   `(FFFF)` constructor and `set(FFFF)` were `obj_noop`, `width()`/`height()`
   answered 0, `drawRect(RectF, Paint)` was not registered at all and
   `drawRect(Rect, Paint)` was a documented no-op — so `onDraw` ran, returned
   success and painted nothing. A probe inside the call shows the two states:

   ```
   [androidrt][layout] drawRectF 0,0..0,0 color=ffffffff tx=24      (before: the rect kept no edges)
   [androidrt][layout] drawRectF 3,3..109,109 color=ffffffff tx=24  (after: 112x112 cell, 3 px inset)
   ```

4. **A view's `onDraw` was handed a canvas with no translation.** Android
   gives `onDraw` a canvas already translated to the view's position; the
   runtime reset the translation to zero for every view, so a view painting at
   `(0, 0, getWidth(), getHeight())` painted the window's corner instead of
   itself. The translation is now the view's own `(left, top)`.

Two pieces of the layout pass are what let the app's own geometry land, and
both are narrower than the round-fifteen attempt that put the menu's buttons at
0 px tall:

* a child's `leftMargin`/`topMargin` are read off its `LayoutParams` and
  applied **only in a `RelativeLayout` parent** — the container whose children
  Android places by exactly those margins. In a `ConstraintLayout` a margin is
  one term of a constraint and the runtime's own placement already models it,
  so applying it twice is what shrank the menu;
* `0dp` in a container that stacks its children is placed as *fill* in the
  **layout** pass only. Filling on the **measure** side is what grew the menu's
  `ConstraintLayout` and pushed its buttons off screen; it stays out.

The app's own `onLayout` is called before the runtime places the children, so
`SudokuFieldLayout.onLayout` → `SudokuCellView.setValues` →
`RelativeLayout.LayoutParams(w, h)` + margins → `setLayoutParams` reaches the
nodes in time for that same pass. Nothing in the runtime names
`SudokuFieldLayout`, `SudokuCellView` or the app: it is
`LayoutParams` → node, `0dp` → fill, `onLayout` → the app's own method, a table
that grows, `RectF` that holds its edges, `drawRect(RectF, Paint)` that paints,
and a canvas in the view's coordinates.

**The same run, end to end.** One `tests/smoke/manual/apk-run.sh` run of the
existing fixture (6×6 easy, the app's saved `lastChosenGameType`/
`lastChosenDifficulty`) goes create → tutorial → Skip → menu → game screen:

```
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku.ui.TutorialActivity
[androidrt] input: pressing the view the app labels "Skip" at (16,13), its 32x26 rectangle
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku.ui.MainActivity
[androidrt] input: pressing the view the app labels "新しいゲーム" at (960,138), its 592x46 rectangle
[androidrt] lifecycle: org/secuso/privacyfriendlysudoku/ui/GameActivity set its content view (androidx/appcompat/widget/FitWindowsLinearLayout) — the activity's own view tree is under android.R.id.content and the window draws it
[androidrt][lifecycle] the app started its screen org.secuso.privacyfriendlysudoku.ui.GameActivity
```

with no `There is no level`, no `NullPointerException` from
`GameController.loadLevel` or `QQWing`, no `used a JNI reference after deleting
it`, no `incorrect configuration` — and the frame the run ends on is the board:

```
frame: tests/smoke/tmp/suite.ppm 1280x720
colours: 4
colour cccccc 418341
colour ffffff 404752
colour a14260 93440
colour 000000 5067
grid: 6 x 6
…
busy cells: 34 of 36
colours across busy cells: 105
```

`cccccc` is the board's field, `ffffff` the face of its cells, `000000` its
grid lines and digits, `a14260` the app's own background around it. A scan
line across the board says the same thing pixel by pixel — grey field, black
section line, white cell, grey gutter, next cell:

```
y=80: 0-23 a14260 | 24-25 cccccc | 26-26 000000 | 27-132 ffffff | 133-138 cccccc | 139-244 ffffff | 245-250 cccccc | 251-356 ffffff | 357-362 cccccc | 363-468 ffffff
```

The main menu in the same run still lays out and presses its 592x46 buttons:
`input: pressing the view the app labels "新しいゲーム" at (960,138), its 592x46
rectangle`.

**The smoke check now pins that board.** Section 4f of
`tests/smoke/run-smoke.sh` writes the app's saved preferences, runs the same
fixture for 26 s of the app's own time (Skip at 2.5 s, 新しいゲーム at 8 s),
and asserts, from the real run's output: the tutorial and MainActivity screens,
the Skip press, the menu's own 592x46 press, `GameActivity set its content
view`, `GameActivity` started, the absence of `There is no level`, of a
JNI-after-delete line, of `incorrect configuration` and of
`NullPointerException`, the job-engine and generator lines round fourteen
pins, and then the frame: `ppmcolours --grid 6` must report at least 30 of 36
regions holding two or more colours and at least 60 distinct colours across
them, and the frame must hold at least 100 000 px of the board's grey field, at
least 100 000 px of its cell faces and at least 1 000 px of its grid lines and
digits. The areas are what makes it a board and not chrome: the screen paints
960 white pixels of its own whether or not the board has a size. With the APK
absent the check still refuses with the fixture path it looked for.

**The check catches the regression.** With `RectF`'s edges stored again as
`obj_noop` (gap 3 above, and nothing else changed), the same run still reaches
`GameActivity`, still presses the menu's 592x46 button and still passes the
30-of-36 regions line — and the board's cell faces are gone, so the area
assertion is what goes red, with the real text:

```
FAIL: the frame is not the board: field 821505 px, cell face 960 px, grid lines and digits 5695 px, so the game screen drew no board (see …/tests/smoke/tmp/sudoku-palette.log and …/tests/smoke/tmp/sudoku.log)
== smoke: 844 passed, 1 failed, 0 skipped, 1 optional fixture(s) absent ==
```

Restoring those two entries puts the 404 752 px of cell face back and the suite
reports `845 passed, 0 failed, 0 skipped` (`RC=0`). The region count alone would
not have caught it: the board's field and lines are still drawn, so 30 of 36
regions still hold two or more colours. The area is the part of the frame that
only the app's own cells paint.

Round seventeen then places that board: the app's screen is one horizontal
chain of three — the special-button column, the board square by its own
`"h,1:1"`, and the keypad — and the keypad's six keys become rectangles a press
reaches.

Round eighteen then paints what the board is for: `Canvas.drawText` gets a real
5×7 glyph font at the paint's size and colour, so the puzzle's givens and the
player's entries are visible numbers instead of 8×8 white blocks on a white cell.

## Round seventeen: the game screen's own row of three — a ConstraintLayout chain, and a keypad built in code (2026-12-08)

Round sixteen ended on the board: 404 752 px of cell face in the frame and 30 of
36 regions busy. It was not yet the screen the app asks for. The board filled
the whole window and the two views beside it measured nothing:

```
[androidrt][layout]   SudokuSpecialButtonLayout id=7f0901e1 [24,24 0x672]
[androidrt][layout]   SudokuFieldLayout id=7f0901e0 [24,24 1232x672]
[androidrt][layout]   SudokuKeyboardLayout id=7f0901df [24,24 0x672]
```

so the special buttons and the keypad had no rectangle a press could land in:
the game could be looked at, not played. The APK's own compiled layout for
`content_game_view` says what the screen is — one horizontal chain of three
children (this is the 3.2.6 build the Play Store ships, not the vertical
arrangement in the older source tree):

```
androidx.constraintlayout.widget.ConstraintLayout   (main_content)
  CreateSudokuSpecialButtonLayout  0dp x match  constraintHorizontal_weight=1  start→parent       end→sudokuLayout
  SudokuFieldLayout                0dp x 0dp    constraintHorizontal_weight=4  ratio "h,1:1"      start→special  end→keyboard
  SudokuKeyboardLayout             0dp x match  constraintHorizontal_weight=2  start→sudokuLayout end→parent
```

Five gaps sat between that and a playable screen, and every one of them is the
runtime's:

1. **No constraint attribute was read at all.** Nothing in the runtime knew
   `layout_constraintStart_toEndOf`, `layout_constraintHorizontal_weight` or
   `layout_constraintDimensionRatio`, and a `ConstraintLayout` was treated as a
   container that stacks its children. A `0dp` child was therefore given the
   whole box (the board, 1232x672) — except the two children that also carry
   `android:layout_weight`, which the stacking rule reads as a *LinearLayout*
   weight and turns into a zero-width child, so the keypad and the special
   buttons came out 0 px wide in the same box.

2. **There was no chain to place them.** A container whose class chain reaches
   a `ConstraintLayout` now lays its children out as the chain its anchors
   describe (`rtvIsConstraintLayout`, `rtvChainOrder`, `rtvLayoutChain`): the
   `0dp` children divide the row by their chain weights, a `0dp` height with a
   dimension ratio follows the width (`"h,1:1"` is a square), and a ratio child
   cannot grow past the row's height — an `"h,1:1"` board whose weight asked for
   more width than the row is tall keeps its square and hands the surplus back
   to the chain, which is how ConstraintLayout resolves a match-constraint child
   with a ratio. A child shorter than the row is centred between its two parent
   anchors, as Android's default vertical bias does. A group that is not one
   chain over all of its visible children keeps the ordinary placement.

3. **`LinearLayout$LayoutParams`'s constructors did not exist.** The keypad
   builds its two rows and its six keys in code
   (`new LinearLayout.LayoutParams(WRAP_CONTENT, MATCH_PARENT, 1)`), and the run
   said so once per signature:

   ```
   [androidrt][jni] GetMethodID android/widget/LinearLayout$LayoutParams.<init>(IIF)V -> not implemented; calls return nothing …
   ```

   so a container built in code had no width, height or weight at all: every row
   measured to its text and every key to nothing. The `(II)`, `(IIF)` and copy
   constructors now store the width and the height and keep the share
   (`lpWeightSet`/`lpWeightGet`), and `setMargins(IIII)` and `getWeight()F`
   answer.

4. **`addView(view)` replaced the child's own params.** The keypad sets a key's
   weight *before* adding it, and a bare `addView` built the group's default
   params and copied those over the top, so the weight (and the key's size) went
   with them. A bare `addView` now keeps the child's own `LayoutParams`, as
   Android's does, and only a child that has none gets the group's default.

5. **A subclass of a layout was treated as a stacking container.**
   `jview_stacksChildren` read the *leaf* class name, so
   `SudokuKeyboardLayout` and `CreateSudokuSpecialButtonLayout` — both
   `LinearLayout`s, but neither named like one — were laid out by stacking every
   child over the same box, and the keypad's two columns overlapped. The
   arrangement now follows the class chain: a container that extends
   `LinearLayout` arranges its children in a line, exactly as the framework's
   does.

That is the whole screen, end to end, from the real APK, with
`ANDROIDPAK_LAYOUT_DEBUG=1` and the taps section 4f sends — the tutorial's Skip at
2.5 s, the menu's `新しいゲーム` at 8 s, and the keypad's `1` at 21 s:

```
[androidrt][layout]   SudokuSpecialButtonLayout id=7f0901e1 [24,24 186x672]
[androidrt][layout]     SudokuSpecialButton id=00000000 [24,24 186x134]
…
[androidrt][layout]     SudokuSpecialButton id=00000000 [24,560 186x134]
[androidrt][layout]   SudokuFieldLayout id=7f0901e0 [210,24 672x672]
[androidrt][layout]     SudokuCellView id=00000000 [210,24 112x112]
…
[androidrt][layout]   SudokuKeyboardLayout id=7f0901df [882,24 373x672]
[androidrt][layout]     SudokuButton id=00000000 [882,24 186x224] text="1"
[androidrt][layout]     SudokuButton id=00000000 [1068,24 186x224] text="4"
…
[androidrt] input: pressing the view the app labels "1" at (975,136), its 186x224 rectangle
```

The board is the square its own `"h,1:1"` asks for (672x672, 112 px a cell) and
the keypad's six keys are real, pressable rectangles beside it. The frame the
run ends on:

```
colours: 6
colour a14260 447306
colour ffffff 393754
colour cccccc 43064
colour ff0000 22244
colour f6d126 11172
colour 000000 4060
busy cells: 33 of 36
colours across busy cells: 112
```

`cccccc` is the board's field — the gutters and the 3 px inset of each cell, not
a strip down the window — `ffffff` its cell faces and the keypad's keys,
`000000` its lines and digits, `a14260` the app's background, and `ff0000` /
`f6d126` the special-button column and the selected-key colours.

**The smoke check pins the playable screen.** Section 4f now runs the fixture for
30 s of the app's own time and presses the keypad's `1` at 21 s, asserting the
press reaches `input: pressing the view the app labels "1" at (975,136), its
186x224 rectangle`; the board's own area assertions stay, with the field's floor
lowered from 100 000 px to 25 000 px for a reason the frame shows: the board is a
square in a row now, so its grey is the 43 064 px of gutters and insets rather
than the 418 341 px of a board stretched over the whole window. The cell face
(393 754 px), the 33 of 36 busy regions, the 112 colours across them and the
keypad press are what only a laid-out game screen produces.

**The check catches the regression.** With the chain call removed (`if (0 &&
rtvIsConstraintLayout(...))` — gap 2 above, and nothing else changed) the same
run still reaches `GameActivity`, still presses the menu's 592x46 button, still
draws the board stretched over the window — `cccccc 418341`, `ffffff 404752`,
`a14260 93440`, `000000 5067`, 34 of 36 regions busy, 105 colours — and the
keypad is 0 px wide again, so the keypad assertion is what goes red, with its
real text:

```
FAIL: the game screen's own keypad key is pressed (no "input: pressing the view the app labels "1" at (975,136), its 186x224 rectangle" in …/tests/smoke/tmp/sudoku.log)
== smoke: 845 passed, 1 failed, 0 skipped, 1 optional fixture(s) absent ==
```

Restoring the call puts the 672x672 board and the 186x224 key back and the suite
reports `846 passed, 0 failed, 0 skipped` (`RC=0`). The board's own assertions
alone would not have caught it: the stretched board still fills the frame's grey
and its cells still paint 404 752 px of face. The keypad — the one part of the
screen the app builds in code — is what only the chain produces.

## Round eighteen: the board's numbers — `Canvas.drawText` paints a real glyph, at the paint's size and colour (2026-12-08)

Round seventeen pinned the game screen's geometry: the board square, the
special-button column beside it, and a keypad a press reaches. Run it and look
at the frame, and the screen is still empty in the one way that matters: 36
white cells and **no numbers at all**. The puzzle is there — `GameController`
loaded it, the cells hold their `GameCell`s, the frame's own region report says
33 of 36 cells are busy — but every number is invisible, and so is the player's
own entry. A sudoku board with no digits is a blank grid and nothing else.

The reason is the runtime's canvas text. `Canvas.drawText` painted one fixed 8×8
**white** block per character, at 8 px, at the character position, whatever the
paint said:

```c
IMPL(canvas_drawText) { … for (int i=0; s[i]; i++) { for (int by=0;by<8;by++) for (int bx=0;bx<8;bx++)
    { … g_fb[py*g_fb_w+px]=0xFFFFFFFFu; } } }
```

The app draws its numbers with exactly this call — `SudokuCellView.drawValue`:

```java
p.setColor(textColor);
p.setTextSize(Math.min(mHeight * 3 / 4, mHeight * 3 / 4));   // 84 px on a 112 px cell
p.setTextAlign(Paint.Align.CENTER);
canvas.drawText(Symbol.getSymbol(symbolsToUse, mGameCell.getValue()-1), mHeight / 2, mHeight / 2 + mHeight / 4, p);
```

so a given's "6" was an 8×8 white square in the top-left corner of a white cell,
and the notes path (`setTextSize(mWidth / 4)`, `Align.RIGHT`) painted the same.
Two gaps sat behind it, and both are the runtime's:

1. **`Canvas.drawText` ignored the paint completely.** No size, no colour, no
   anchor: a fixed white block per character. The framebuffer has no font
   library, so the block *was* the font — which is why an inflated layout's
   `TextView` text (round thirteen) is a row of cells and why an app that draws
   its own text had nothing legible to show.

2. **`Paint.Align` had no constants, and `Paint.setTextAlign` did not exist.**
   `Paint$Align` was registered with no fields, so `Paint.Align.CENTER` read back
   null and `setTextAlign` was an unimplemented member; nothing anywhere kept the
   anchor an app asks for, which is the one piece of a measurement the app needs
   to place a number in the middle of its cell.

Both are fixed in `player/androidrt/src/jnibase.c`:

- `Paint.Align`'s `LEFT`/`CENTER`/`RIGHT` exist as soon as the class does (like
  `Paint.Style`'s), `Paint.setTextAlign` stores the anchor and `getTextAlign`
  answers it, so the app's `p.setTextAlign(Paint.Align.CENTER)` is a real call.
- A built-in 5×7 bitmap font (`kGlyphDigits`, `kGlyphLetters` and the
  punctuation a board, a clock or a scoreboard uses) is what `drawText` now
  paints: each glyph is scaled by the paint's text size (`round(textSize / 7)`,
  so the app's 84 px digit is twelve times the font), painted in the paint's
  colour and alpha, anchored by its align (`LEFT` at the position, `CENTER` and
  `RIGHT` measured from the whole string's width), inside the canvas's current
  transform and clip. A character the font has no glyph for keeps the filled
  cell the canvas painted before, so nothing that used to paint something paints
  nothing. Lowercase letters use the uppercase glyph, the way a tiny bitmap font
  does.

The same frame, from the same run of the real APK (`tests/smoke/run-smoke.sh`
section 4f: Skip at 2.5 s, `新しいゲーム` at 8 s, the board's own cell at 19 s, the
keypad's `1` at 21 s):

```
before   colour 000000 4732      colour ffffff 393290   colour cccccc 42832
after    colour 000000 26752     colour ffffff 373566   colour cccccc 41900
```

and the digits are the app's own numbers, at the size it asked for, in the
colour it set: 3 6 5 / 3 / 2 5 / 6 2 3 6 on the 6x6 easy board, with the `1` the
run pressed visible in the value-highlighted (yellow) cell that holds it. The
board's regions are unchanged in count — 33 of 36 busy, 114 distinct colours
across them — and the cell face is 20 000 px smaller because the numbers now
cover it.

**What this round did *not* find broken**, because it was measured before it was
assumed: the board's selection and value highlighting already worked. The tapped
cell paints its `Connected` background (its 3 px inset disappears, 965 px of
gutter against 1 148 px in a cell beside it) and pressing the keypad's `1` paints
`CellHighlightTypes.Value_Highlighted` on the cell that holds a given 1, because
`SudokuCellView.setHighlightType` really stores the enum (`0x78d0a4cfeb30`, not
the `Default` every other cell holds) and `drawInfo`'s switch really selects the
branch. The defect was only the text.

**The check pins it.** Section 4f now also presses the board's own cell — a
custom view with no text of its own, pressed by class and index, its
`112x112` rectangle at `(266,80)` from the board's own `onLayout` — and it
asserts the frame carries at least 18 000 px of the app's text colour, which is
the grid lines (`~4 700` px) plus the numbers. With the font switched off at its
lookup (`glyph5x7` returning NULL, and nothing else changed) the same run still
draws the board, still presses the cell and the keypad, still paints the
highlighted cell — and the numbers go back to white blocks, so the assertion is
what goes red, with its real text:

```
FAIL: the frame is not the board with its numbers: field 42832 px, cell face 393290 px, text colour 4732 px (the grid lines alone are about 4 060, so the board's own digits are not painted), see …/tests/smoke/tmp/sudoku-palette.log and …/sudoku.log
== smoke: 846 passed, 1 failed, 0 skipped, 1 optional fixture(s) absent ==
```

Restoring the lookup puts the numbers back and the suite reports
`847 passed, 0 failed, 0 skipped` (`RC=0`).

Round nineteen then makes the board answer: the tap a player makes keeps its
cell selected, because a view is sent the rest of a gesture only when it consumed
the gesture's ACTION_DOWN — and a clickable view answers its own DOWN, which is
what keeps every button in the tree working under that rule.

## Round nineteen: a tap keeps its cell — the touch target, and the answer a view gives its own DOWN (2026-12-08)

Round eighteen made the board legible. Play it and the board still does not
answer: press a cell and nothing stays selected. The cell flashes, no row and
column highlight appears, and every control that needs a selection behaves as if
the player had chosen nothing at all.

The evidence, from one run of the real APK (`ANDROIDPAK_TRACE=GameController`,
`ANDROIDPAK_DEX_TRACE_NAMES=getSelectedRow,getSelectedCol,isValidCellSelected`,
a press on the board's cell `(0,2)` at `(490,80)`):

```
input: pressing the view of class "SudokuCellView" #2 at (490,80), its 112x112 rectangle
call GameController.selectCell(II)V (from SudokuFieldLayout$1.onTouch)
call GameController.selectCell(II)V (from SudokuFieldLayout$1.onTouch)
value of GameController.getSelectedRow = 0/0
value of GameController.getSelectedCol = 2/2
value of GameController.isValidCellSelected = 1/1
value of GameController.getSelectedRow = -1/4294967295
value of GameController.getSelectedCol = -1/4294967295
value of GameController.isValidCellSelected = 0/0
```

One tap, two `selectCell` calls. `SudokuFieldLayout`'s listener acts on every
event it is given:

```java
public boolean onTouch(View v, MotionEvent event) {
    if(v instanceof SudokuCellView) { … gameController.selectCell(row, col); }
    return false;
}
```

and `GameController.selectCell` deselects when the same cell is chosen twice
(`else if(selectedRow == row && selectedCol == col) { selectedRow = -1; … }`).
So the press selects the cell and the release, delivered to the same listener,
takes it away again. With no cell selected, the game screen's own hint button
answers its `hint_usage` toast instead of asking for its hint confirmation:

```
call GameController.isValidCellSelected()Z (from SudokuSpecialButtonLayout$1.onClick)
toast: 有効なフィールドを選択して、ヒントボタンを押すと、解決策を表示します。
```

and the frame carries no selection colour at all — 5 colours, no green, the
tapped cell still white.

Android sends that listener **one** event per tap. A `ViewGroup` keeps the child
that consumed the ACTION_DOWN (`mFirstTouchTarget`) and sends the MOVE and UP of
that gesture to that child and to no one else; a child that answered `false` for
the DOWN — this listener returns `false`, and `SudokuCellView.onTouchEvent` has
nothing to answer either — is never the target, and the UP goes to the parents
that did handle the DOWN. This runtime instead hit-tested **every** event by
position and handed each one to the deepest view under the point:

```c
if (hit && callViewBool(hit, viewName, sig, a)) return 1;   /* for the DOWN *and* the UP */
```

Two more pieces held the rule out of reach, and the second is why nothing
noticed:

1. **`View.onTouchEvent` never answered `true` for anything.** Its branches ended
   with `RETZ(1)`, and `RETZ` only stores the answer — there is no `return` in
   it — so the last line `RETZ(0)` overwrote every "yes" with "no". A view that
   reported `false` for its DOWN could not become a touch target under the new
   rule, and every button in the tree would have stopped clicking.
2. Because the old dispatcher re-hit-tested each event, a click worked anyway:
   the UP found the button by position and ran `onClick`. The wrong answer was
   invisible until a dispatcher started trusting it.

All three are fixed in `player/androidrt/src/jnibase.c`:

- `androidrt_activity_dispatchMotion` keeps `g_touchTarget`, the view that
  consumed the gesture's ACTION_DOWN (from a new out-parameter on
  `dispatchMotionToViews`), sends the MOVE to that view only, sends it the UP and
  clears it there; with no target the UP is not delivered to the child at all.
  An Activity that overrides `dispatchTouchEvent` still gets every event, as
  before.
- `View.onTouchEvent` answers `true` for an ACTION_DOWN when the view is
  clickable — it has a click listener, an `android:onClick`, or was told
  `setClickable(true)` — and each branch returns after storing its answer, the
  way Android's `View` consumes its own DOWN and performs its click on the UP.

The same turn, from section 4g of `tests/smoke/run-smoke.sh` (Skip at 2.5 s,
`新しいゲーム` at 8 s, the board's cell `(0,2)` at 19 s, the keypad's `4` at 21 s,
the hint button at 23 s):

```
before   colours: 5   colour 000000 26752   colour 00ff00 (none)
         cell [434,24 112x112]: no 00ff00, 112 px of text (the cell's own border)
after    colours: 6   colour 000000 28756   colour 00ff00 9256
         cell [434,24 112x112]: 00ff00 9256, 000000 2116, cccccc 1172
```

The cell the press selected is painted in the app's own selected colour, and the
number the key press wrote is inside it: 2 116 px of the app's text colour where
an empty cell had none (the board's own text went from 26 752 px to 28 756 px,
which is that digit). The hint button no longer logs its "select a valid field"
toast; it now reaches its own dialog — `HintConfirmationDialog.show` — which this
runtime reports as unimplemented (`android/app/DialogFragment is unknown —
phantom`), and that is the next genuine gap.

**The check pins it.** Section 4g presses the board's own empty cell by class and
index, the keypad's `4`, and the hint button, and asserts three things about the
result: the press lines with their exact rectangles (`(490,80) 112x112`,
`(1161,136) 186x224`, `(117,359) 186x134`), at least 5 000 px of the app's
selected colour and 800 px of its text colour inside that cell's own
`[434,24 112x112]` rectangle (a new `ppmcolours --rect x,y,w,h` mode reports one
rectangle's palette), and the absence of the hint button's "no field selected"
toast. With the dispatcher's new rule disabled — the old
`return dispatchMotionToViews(…)` for every touch event, nothing else changed —
the cell is pressed, the key is pressed, the hint button is pressed, and both new
assertions fail with their real text:

```
FAIL: the hint button no longer answers that no field is selected (unexpected "有効なフィールドを選択して" in …/tests/smoke/tmp/sudoku-select.log)
FAIL: the board never selected the cell it was pressed on: 0 px of the app's selected colour and 112 px of text inside the cell's 112x112 rectangle (an unselected empty cell is white, so a press that selected it is what puts a colour there), see …/sudoku-select-cell.log and …/sudoku-select.log
== smoke: 852 passed, 2 failed, 0 skipped, 1 optional fixture(s) absent ==
```

Restoring the rule puts the selection back and the suite reports
`854 passed, 0 failed, 0 skipped` (`RC=0`).

## Round twenty: a dialog the app builds — DialogFragment, and the constructor a fragment needs (2026-12-09)

Round nineteen gave the board a selected cell. The game screen's own hint button
then asks the player to confirm, and nothing happens: no window, no message, and
the next press behaves as if no hint was requested.

The cause was invisible at first, because the app *catches* the failure: its own
`HintConfirmationDialog` threw inside `onCreateDialog` and the app logged it with
`Log.e(tag, message, throwable)` — a three-argument overload this runtime did not
have. It answered nothing, so the launch log showed the runtime's call-site line
and no cause at all. With that overload implemented (`android/util/Log`'s
`v`/`d`/`i`/`w`/`e`, each writing the throwable's class and message after the
app's own), the same press says what it caught:

```
[game][QQWing][E] Exception Occured — java/lang/NullPointerException: add on a null receiver (java/util/LinkedList.add(Ljava/lang/Object;)Z, called from …SudokuSpecialButtonLayout$HintConfirmationDialog.onAttach)
```

The app's own class is small and its source is public:

```java
public static class HintConfirmationDialog extends DialogFragment {
    LinkedList<IHintDialogFragmentListener> listeners = new LinkedList<>();
    @Override public void onAttach(Activity activity) {
        super.onAttach(activity);
        if (activity instanceof IHintDialogFragmentListener) listeners.add((IHintDialogFragmentListener) activity);
    }
    @Override public Dialog onCreateDialog(Bundle savedInstanceState) {
        AlertDialog.Builder builder = new AlertDialog.Builder(getActivity(), R.style.AppTheme_Dialog);
        builder.setMessage(R.string.hint_confirmation)
               .setPositiveButton(R.string.hint_confirmation_confirm, …)
               .setNegativeButton(R.string.cancel, …);
        return builder.create();
    }
}
```

`listeners` is null, so the field initialiser never ran. Five runtime gaps stood
between that press and a window, and each one alone was enough to lose it:

1. **`android/app/Fragment` had no constructor.** The class was registered with
   `java.lang.Object`'s method table, which has no `Fragment()`, so a fragment
   subclass's `<init>` stopped at its `invoke-direct {p0}, Landroid/app/Fragment;-><init>()V`
   line: the `LinkedList` was never created and `listeners` stayed null. The class
   now has its own table — a constructor plus the host answers a fragment asks for
   (`getActivity`, `getContext`, `requireActivity`, `getResources`, `setArguments`,
   `getTag`, `isAdded`, `isVisible`, and the no-op lifecycle a fragment without a
   view needs).
2. **`DialogFragment.show(FragmentManager, String)` is an instance method, and the
   runtime created a fresh object for it.** It called `apak_jniNewInstance` for the
   class the lookup started from, so the fragment it drove had never run its own
   constructor and every field the app had set was null. It now drives the receiver
   the app already built (`new HintConfirmationDialog()` in the click handler), and
   only creates one when `show` is genuinely static.
3. **`DialogFragment.getActivity()` answered null.** Its own `onCreateDialog` asks
   the host for a context to build the builder with. The runtime has one host
   activity, so that is the fragment's; `getContext`/`requireActivity`/`requireContext`
   answer the same object.
4. **`AlertDialog.Builder(Context, int)` did not exist**, so an app whose dialog has
   its own theme (`R.style.AppTheme_Dialog` here) built a builder with no state.
   Both constructors now create it.
5. **A dialog button's click used the wrong signature.** The dispatcher called
   `onClick(DialogInterface)` on the app's listener; Android's method is
   `onClick(DialogInterface, int)` and the `int` is the button
   (`BUTTON_POSITIVE` −1, `BUTTON_NEGATIVE` −2). The call matched no method, so
   confirming did nothing but close the window. It now passes both, and falls back
   to the one-argument shape for listeners that only have that.

The same turn now ends on the app's own window and runs the app's own handler
(section 4h of `tests/smoke/run-smoke.sh`, which presses the hint button at 23 s
and the dialog's confirm button at 25 s):

```
[androidrt] lifecycle: a dialog window was shown and is drawn over the activity (このヒントを使用してもよろしいですか? ヒントを使用すると、個人のベストタイムを達成することができなくなります。)
[androidrt] input: pressing the view of class "AlertDialogButton" #0 at (220,452), its 120x40 rectangle
[androidrt][dexvm] call …ui/GameActivity.onHintDialogPositiveClick()V (from …HintConfirmationDialog$2.onClick)
[androidrt][dexvm] call …controller/SaveLoadStatistics.onHintUsed()V (from …GameController.notifyHintListener)
[androidrt] lifecycle: the dialog window was dismissed
```

The confirm press reaches the app's own statistics path, which is what a hint
touches on a real device. **The check pins it.** Section 4h asserts the window, the
app's own Japanese `hint_confirmation` message, the confirm press with its
exact rectangle, `onHintDialogPositiveClick`, the dismissal, and the absence of
both the old NPE and `android/app/DialogFragment is unknown — phantom`.

What this does not cover: a fragment *manager* that keeps a back stack and restores
fragments across a recreation (`androidx.fragment.app.*` is still a phantom, and
this app uses the framework's `android.app.FragmentManager`), a dialog that is
built in XML (`onCreateView`) rather than in code, and a dialog with a list or a
custom view. The next measured gap in this run is the runtime's local-reference
bookkeeping: the same launch prints `a thread holds 12 000 000+ local references`,
because every interpreted call that returns an object adds a JNI local that
nothing frees — on a 1 GB handheld that is the memory an app runs out of.

## Round twenty-one: who owns a returned object — the interpreter's reference zone (2026-12-09)

Every launch of a Java app grew its main thread's JNI local references without
limit. The Sudoku run printed its progress as a warning, one line per 16 384
references:

```
[androidrt][jni] warning: a thread holds 12091392 local references (the game never deletes them)
[androidrt][jni] warning: a thread holds 12337152 local references (the game never deletes them)
...
[androidrt][jni] report: … 12369920 … (at exit, after 30 s)
```

That is 12 million references at 30 s, still growing linearly, on a handheld
with 1 GB of memory. Two paths fed it, and both are the same mistake in
different clothes:

1. `invoke` (jnienv.c) gave every object-returning call a JNI local reference,
   and `localRef` did the same for `AllocObject`, `NewObject`, `NewStringUTF`,
   `ToReflectedMethod` and the field getters. That is right for a native
   caller — JNI says the local belongs to the native's frame — but the DEX
   interpreter also calls those functions, and its frames never end. Each
   interpreted call and each interpreted field read left one more reference
   behind.
2. `apak_jniPopFrameKeep` popped each interpreted call's local frame but moved
   the frame's remaining references into the *enclosing* frame, so the
   outermost interpreted call — the activity's `onCreate`, or one drawn frame —
   held everything it had ever touched and nothing released it.

**The ownership rule now.** A reference the runtime adds to an object it hands
back has exactly one owner, and who that is depends on who asked:

| Asker | The reference | Who releases it |
|---|---|---|
| A native method (`nativeDepth > 0`: a game's, or a helper library's, own JNI code running inside `ffiCall`) | a JNI local in that thread's list | the native: `DeleteLocalRef`, `PopLocalFrame`, or thread exit, as JNI specifies. Nothing here touches it behind the native's back. |
| The DEX interpreter (`interpDepth > 0`) and this runtime's own C method implementations | one entry in the **interpreter's zone** | the runtime, at the enclosing drawn frame's end |

All of it lives in one place: `localRef` in `src/jnienv.c` decides, so every
JNI function that returns an object follows the rule without its own copy of
it. `src/dexvm.c` marks when the interpreter is the asker: `callJava` and
`fieldRead` — the interpreter's only two gateways into JNI — bracket their
calls with `apak_jniInterpEnter`/`Leave`, and `src/jnienv.c` marks a native's
frame around `ffiCall`. `apak_jniPopFrameKeep` keeps the value it returns
through the same `localRef`, so the value a nested call hands back is owned the
same way as any other.

**Why a drain cannot free something that is still needed.** Every object starts
with the reference its creator holds (`allocObject` sets `refs = 1`), and every
object field, static field and object-array slot that stores it takes a
reference of its own (`fieldSet`, `staticSet`, `apak_jniArraySet`). The zone's
entry is one more reference on top. Draining releases *only that one*:

* an object the app stored in a field, a static or an array keeps at least one
  reference and stays alive;
* an object nothing else holds keeps the creator's reference, exactly as it does
  today for a native caller that forgets `DeleteLocalRef`;
* a reference a native owns is never in the zone, so the drain cannot reach it.

So the drain cannot destroy an object and cannot touch a reference the app or a
Java caller owns. It only removes the count the runtime itself added.

**Where it drains.** `runJavaActivity` (`src/runner.c`) drains at the top of
every drawn frame and once more before the run exits — the frame boundary is
where the native work that started the interpreted code is over. A posted
callback is a boundary too: `apak_jniPump` drains after each task it runs, so a
title that posts work but has no drawn-frame loop of its own still releases its
runtime references. A drain drains every env the runtime created, not only the
drawing thread's, because one frame of work can leave references in a job
worker's env as well. The run now ends with its own measurement, which is what
the smoke test reads:

```
[androidrt] lifecycle: interpreter references peaked at 187702 and were released at frame boundaries (10127393 released in all); 0 native-frame local(s) still held
[androidrt][jni] report: the interpreter's zone held at most 187702 reference(s), 10127328 released at frame boundaries, 653 still held; 0 native-frame local(s)
```

Measured on the same Privacy Friendly Sudoku sequence (Skip, new game, a cell,
the keypad, the hint button), with the same host loader:

| Run | Before | After |
|---|---|---|
| 15 s (Skip, new game) | 2 700 000-odd held, rising | peak 62 043, 3 911 595 released |
| 30 s (Skip, new game) | 12 091 392-12 369 920 held, rising | peak 47 348, 12 698 138 released |
| 60 s (Skip, new game) | (not run; linear) | peak 141 942, 16 293 782 released |
| the suite's own 30 s turn (4g: board, key, hint, dialog) | 12 091 392 at 30 s | peak 187 702, 10 127 393 released |

No warning line appears in any of these runs, and the `native-frame local(s)`
count is 0. The peak follows one frame's work, not the length of the run: it
sits between 47 000 and 190 000 across these runs, and a frame that inflates the
game screen, draws the hint dialog and keeps the level generator running holds
more than a quiet one. The released total is the half that grows with run time
(3.9M at 15 s, 12.7M at 30 s, 16.3M at 60 s), which is what a frame drain looks
like: everything a frame added is released at its end. A leak of the old kind
would show the opposite, a peak that climbs 12M and beyond in step with the run.

**The check pins it:** section 4g of `tests/smoke/run-smoke.sh` now also
requires the peak line in the log, the absence of any
`a thread holds … local references` line, a peak below 1 000 000, and more than
five times the peak released over the run (which is what says the drain runs
frame after frame). The frame it captures is unchanged (the selected cell still
reads `00ff00 9256` and `000000 2116`), so the UI the earlier rounds pinned is
the same.

What this does **not** change: a native game's own locals (its JNI contract is
untouched), and the reference an object is *created* with — a C shim that builds
an object and never gives it to a field still leaves that one reference behind,
as before. The zone bounds the references the runtime adds when it answers Java;
it does not turn the runtime into a tracing collector.

## Round twenty-two: the View members a screen's start-up sets (2026-12-10)

The runtime's own compatibility report is the measurement this round started
from: the 30 s Privacy Friendly Sudoku turn (the board, a cell, the keypad, the
hint dialog) ended with a list of 166 unimplemented-member entries. Read by
name, the biggest family was not a Java class an app uses badly but **the View
members a modern AppCompat screen sets on the views it builds**, plus four
framework members that are one line each:

| Member | What the app uses it for |
|---|---|
| `View.onFinishInflate()` | Every compound view binds the children it looks after there, and its `super.onFinishInflate()` found nothing. The framework's own is empty, for a View and a ViewGroup alike (the inflater calls it per root), so the runtime's is empty too — but declared. |
| `setMotionEventSplittingEnabled` / `is…` | androidx's DrawerLayout and ViewPager turn it off on their own children. On from API 11, off is what is stored. |
| `setTouchscreenBlocksFocus` / `get…` | Material's AppBarLayout. Off by default. |
| `setScrollContainer` / `is…` | A view that scrolls. Off by default. |
| `setOverScrollMode` / `get…` | `OVER_SCROLL_ALWAYS` (0) until it is set, as the framework answers. |
| `setOutlineProvider` / `get…`, `ViewOutlineProvider.BACKGROUND`/`BOUNDS` | Material's shape drawable asks a view for its outline. The two constants are real objects, so a view answers BACKGROUND before it is set and an app's comparison is the same object. |
| `setStateListAnimator` / `get…` | AppBarLayout's elevation animation. Stored and answered. |
| `Activity.overridePendingTransition(int, int)` | A screen calls it as it starts. The handheld has no activity transition to run, so the member answers void. |
| `TypedArray.getIndexCount()` | androidx's `saveAttributeDataForStyleable` copies that many items. This runtime's array holds one item per id the caller asked about, so it answers `length()`. |

Each one is stored where it belongs (the per-view state table in `jnibase.c`,
including two object slots and four flags) and answered back with the
framework's default, so an app that sets a flag and reads it gets its own value
and one that never sets it gets Android's answer.

**Measured on the same 30 s turn:** the count the report header prints fell from
**166 to 133** (a member the app both asked for and called is two lines there),
and `tests/smoke/run-smoke.sh` section 0 (`jniservices_test.c`) pins every new
answer by its value, not by its existence — FrameLayout/LinearLayout/… are gone
from the list, `onFinishInflate`, the six flags, the two constants, the
animator, the transition and `getIndexCount` are all answered. The suite is
`876 passed, 0 failed, 0 skipped` (865 before this round), with the Meritous APK
still the one absent optional fixture, and the Sudoku frames of sections 4f/4g
unchanged (the selected cell still reads `00ff00 9256` and `000000 2116`).

**One member was measured and deliberately not shipped:**
`ViewGroup.generateDefaultLayoutParams()`. Its Android answer is a params object
of the container's own class — FrameLayout fills its parent, LinearLayout fills
the crossing axis, RelativeLayout wraps — so an app that casts a child's
`getLayoutParams()` back gets the type it built the screen with. Implemented
that way, the decor tree the runtime builds changed shape:

```
before: com/google/android/material/navigation/NavigationView id=7f090156 [0,0 0x720]
          com/google/android/material/internal/NavigationMenuView id=7f0900a1 [0,0 0x15]
after:  com/google/android/material/navigation/NavigationView id=7f090156 [0,0 1280x720]
          com/google/android/material/internal/NavigationMenuView id=7f0900a1 [0,0 1280x720]
```

The app's drawer is closed, and a closed drawer is off screen in Android. This
runtime lays DrawerLayout out as its superclass (a FrameLayout), so a closed
drawer only stayed out of the way because its menu view measured to nothing.
With MATCH_PARENT defaults it filled the window, took the tap at (960,138)
meant for the menu's own 592x46 button, and its `RecyclerView.onTouchEvent` then
called `MotionEvent.obtain(MotionEvent)` — answered null by a phantom — and
threw. `GameActivity` never started and section 4f's board assertions went red.
The fix is not a different default: it is DrawerLayout child placement (a closed
drawer at `-width`, and a hit test that respects it). The round therefore keeps
the runtime's existing params and leaves that member, its three container
answers and `MotionEvent.obtain`/`VelocityTracker` on the next round's list —
written down here because the measurement, not the guess, is what says why.

The rest of the remaining 133 entries are the same kind of small, named gap:
`android.util.SparseArray`, `java.util.BitSet(int)`, `Integer.TYPE`,
`TypedArray.getIndex(int)`, `MaterialShapeDrawable.getState()`, `CheckBox.setButtonDrawable`,
`RatingBar`'s setters and `Toolbar.findOnBackInvokedDispatcher()`.

## Round twenty-three: the closed drawer off screen, and the members that path needed (2026-12-10)

Round twenty-two ended with a measurement and a list. This round closes both: the
closed navigation drawer is now laid out where Android puts it, so the tap meant
for the app's menu button arrives, and every member that path then reached is
implemented with the framework's own answer.

**The drawer rule.** A `DrawerLayout` is a FrameLayout that stacks its children:
the first child is the content, every later child is a drawer. Android keeps a
closed drawer off screen — a start drawer at `-width`, an end drawer at the
parent's right edge — and `openDrawer`/`closeDrawer`/`getDrawerLockMode`/
`setDrawerLockMode` move it. The runtime now lays a DrawerLayout out that way
(`rtv_layout_children`, `jnibase.c`): a later child that is not open is placed at
`boxL - width` for `layout_gravity` start (or at the right edge for end), the
content child keeps the parent's box, and the hit test only sees a drawer that
is inside the parent. With that in place, a MATCH_PARENT default from
`ViewGroup.generateDefaultLayoutParams()` no longer moves the drawer over the
content — which is why the member could be shipped this round:

```
round twenty-two (before):  com/google/android/material/navigation/NavigationView id=7f090156 [0,0 1280x720]
                              com/google/android/material/internal/NavigationMenuView id=7f0900a1 [0,0 1280x720]
round twenty-three (after): com/google/android/material/navigation/NavigationView id=7f090156 [-1280,0 1280x720]
                              com/google/android/material/internal/NavigationMenuView id=7f0900a1 [-1280,0 1280x720]
```

The tap at (960,138) now reaches the app's own 592x46 menu button, its handler
runs, `GameActivity` starts and its `RecyclerView` board draws. The 30 s run ends
on the board with the cell the press selected in the app's own colour.

**Shipped this round**, each with Android's semantics:

| Member | What it does here |
|---|---|
| `DrawerLayout` placement, `openDrawer`/`closeDrawer`/`isDrawerOpen`/`getDrawerLockMode`/`setDrawerLockMode` | The rule above. The lock modes are stored per drawer and `isDrawerOpen` answers what the placement says. |
| `ViewGroup.generateDefaultLayoutParams()` | FrameLayout `-1x-1`, LinearLayout `-1x-2` (horizontal) or `-2x-1` (vertical), RelativeLayout `-2x-2`, and the base container `-2x-2`; the object is of the container's own `LayoutParams` subclass, so an app's cast back succeeds. `addView(child)` now carries it. |
| `MotionEvent.obtain(MotionEvent)`, `offsetLocation`, `findPointerIndex`, `recycle` | A copy of the event (its action, time, pointers and axes), the copy's own offsets moved by `offsetLocation` while the original keeps its own, and recycles that leave the event usable. |
| `VelocityTracker` (`obtain`, `addMovement`, `computeCurrentVelocity`, `getXVelocity`/`getYVelocity`, `recycle`, `clear`) | The last two movements' distance over their time, in px/s, scaled by the unit the caller passes. |
| `android.util.SparseArray` | A real container: `put` keeps values in key order and holds them, `get`/`get(default)`/`size`/`keyAt`/`valueAt`/`indexOfKey`/`remove`/`clear` answer from it. |
| `java.util.BitSet` | A real bit set: `set`/`get`/`clear`/`length`/`size`/`cardinality`/`nextSetBit`/`isEmpty`. |
| `Paint$Cap` / `Paint$Join` | `BUTT`/`ROUND`/`SQUARE` and `MITER`/`ROUND`/`BEVEL`, built through `Enum.<init>(String,int)` so `name()` answers the constant's own name. |
| `TypedArray.getIndex(int)` | The attribute id at that index, which is what an app reads back from the array it obtained. |
| `Notification`'s public fields, its `Builder` setters | Instance fields with Android's defaults (`when` 0, `icon` 0, `sound` null …), and the setters Material's foreground service uses (`setTicker(CharSequence, RemoteViews)`, `setContentInfo`, `setLargeIcon(Icon)`, `setSortKey`, `setPublicVersion`, `setSound(Uri, AudioAttributes)`, `setSettingsText`, `setShortcutId`, `setGroupAlertBehavior`, `setAllowSystemGeneratedContextualActions`, `setBubbleMetadata`, `setForegroundServiceBehavior`) answer the builder. |
| `Service.onCreate`/`onDestroy`/`onStartCommand`/`onBind`/`startForeground` | The framework's own: empty for the first two, `START_STICKY` (0) for the third, null binder for `onBind` — so a service that does not override them is not a reported gap. |
| `JobServiceEngine.<init>(Service)`, `getBinder`, `onStartJob`/`onStopJob` | An engine whose binder is null (there is no scheduler) and whose callbacks answer false. |
| `java.util.Timer` | `cancel` stops it, `purge` answers 0 with nothing left, and the `schedule`/`scheduleAtFixedRate` shapes are accepted so the app's own timer is usable rather than null. |
| `Context.getString(int)` | `Resources.getString(id)`: the app's string from its own `resources.arsc`. |
| `Intent.setExtrasClassLoader`, `View.saveAttributeDataForStyleable` (instance), `getLayoutDirection` (LTR, 0), `findOnBackInvokedDispatcher` (null on an SDK 28 build), `set/getImportantForAutofill` (AUTO, 0), `Resources.getValue` | One member each; each is the framework's answer for a build without that service. |
| `Integer.TYPE` … `Void.TYPE` | `int.class` and the rest: nine class objects whose name is the primitive's own word, so `Array.newInstance(Boolean.TYPE, n, n)` is a `boolean[n][n]`. |

**Two bugs the measurement found, both fixed:**

* `FileInputStream.read(byte[])`/`InputStreamReader.read(char[])` bound the
  one-argument shape to the three-argument implementation, so
  `read(b)` read its offsets off arguments that were never passed. It reads the
  whole array now (`off = 0`, `len = b.length`).
* `Array.newInstance(Boolean.TYPE, n, n)` returned `Object[][]` because
  `Boolean.TYPE` was null, and the app's own `(boolean[][])` cast of it threw
  `ClassCastException: [[Z` out of `MainActivity.onCreate` — the screen the run
  was supposed to start. With the primitive `TYPE` fields in place the cast
  succeeds, `MainActivity.onCreate` runs to completion, and the run logs **no
  exception at all** (before: `MainActivity could not start` and
  `NullPointerException: getMenu on a null receiver` in `selectNavigationItem`).

**Measured on the same 30 s turn:** the report header went from **133 entries to
42** (24 unimplemented members, 20 of them called) and the run is clean — the
board, the cell, the keypad, the hint dialog and its cancel all happen, with no
logged exception. The suite pins the new answers by value: a closed drawer's
rectangle is `-width..0` (were it `0..1280` the cell-colour assertions of
section 4f change), `openDrawer`/lock modes move it, the three
`generateDefaultLayoutParams` shapes and the child params `addView` carries,
`MotionEvent.obtain`/`offsetLocation` with the original unchanged, a 100 px drag
in 100 ms reading 1000 px/s, `read(byte[])` reading four bytes, a SparseArray's
`(2, 1, 3)` coming back `1, 2, 3`, a BitSet's length/cardinality/`nextSetBit`,
`Paint$Cap.BUTT.name()`, a `Notification.when` default and store, and
`Timer.purge()`. The suite is `905 passed, 0 failed, 0 skipped` (876 before this
round), with the Meritous APK still the one absent optional fixture.

**Still open** (the 22 remaining members, all one-liners): `AnimatorInflater.loadStateListAnimator`,
`MaterialShapeDrawable.getState()`, `ViewConfiguration.getScaledScrollFactor()`
(both axes), AppCompat's `RatingBar` setters and `CheckBox`'s button drawable,
`AsyncTask.THREAD_POOL_EXECUTOR`, `PendingIntent.getActivity`, the app's own
`setWeightSum`/`setLayoutDirection`/`setMinHeight`/`setAdjustViewBounds`
(the View members behind them), `VectorDrawable.getLevel`/`DrawerArrowDrawable.getLevel`,
`Bitmap$Config.ARGB_8888`, `StringBuilder.lastIndexOf`, `Paint.setTypeface` and
`LinkedList.addAll`. Not measured this round: a real device, and any run other
than the host loader.

## Round twenty-four: the last twenty-two members, and a report at zero (2026-12-10)

Round twenty-three ended with 22 unimplemented members (20 of them called) on the
same 30 s turn of the real Privacy Friendly Sudoku. All 22 are implemented this
round, each with the framework's own answer rather than a value that only
silences the report, and the report now prints:

```
report: 0 unknown classes, 0 APK classes without implementation, 0 unimplemented members (0 called)
```

The turn itself is unchanged in what it does — the drawer stays at
`[-1280,0 1280x720]`, the menu tap reaches the app's handler, `GameActivity`
starts, its RecyclerView board draws, the cell press selects the cell, the keypad
writes the digit and the hint dialog opens and closes — and it logs **no
exception** (round twenty-three already fixed the two that used to appear).

**What was added, with Android's semantics:**

| Member | What it does here |
|---|---|
| `View.setLayoutDirection(int)`, `isLayoutRtl()` | The direction is stored (LTR 0, RTL 1) and `getLayoutDirection` answers it; a view that was never told stays LTR, as an LTR configuration resolves. |
| `View.setMinimumHeight/Width`, `getMinimumHeight/Width`, `getSuggestedMinimumHeight/Width` | The floor is stored and the suggested size follows it. |
| `TextView.setMinHeight/setMinWidth`, `getMinHeight/getMinWidth` | The pixel minimum is stored; the getters answer it, and `-1` before it is ever set (Android's own answer for a minimum given in lines or ems). The setter also raises the view's minimum, so the suggested size sees it. |
| `ImageView.setAdjustViewBounds` / `getAdjustViewBounds` | Stored and answered. |
| `View.setElevation` / `getElevation` | The z is stored and answered (it used to answer 0 whatever was set). |
| `LinearLayout.setWeightSum` / `getWeightSum` | The divisor is stored and answered. |
| `RatingBar.setRating/getRating`, `setNumStars/getNumStars`, `setStepSize/getStepSize`, `setOnRatingBarChangeListener` | Stars, count (5 until told, Android's default for the style), step and listener are stored; the getters answer them. |
| `CheckBox.setButtonDrawable` / `getButtonDrawable`, `CompoundButton.setChecked` / `isChecked` | The check mark object is kept (retained) and answered; the checked flag is stored and answered. |
| `Drawable.setLevel` / `getLevel`, `setState` / `getState` | Kept per drawable. `getLevel` answers 0 until set — what `VectorDrawable` and `DrawerArrowDrawable` read to pick a frame — and `getState` answers the empty array before a state is given, as the framework's does. |
| `Bitmap.Config.ARGB_8888` and the other five | Six real constants built through `Enum.<init>(String,int)`, so `name()` answers `ARGB_8888`, `RGB_565`, … and a comparison is the same object. |
| `StringBuilder.lastIndexOf(String)`, `lastIndexOf(String,int)` | The backwards search in the builder's own buffer, `-1` when it is not there. |
| `Paint.setTypeface(Typeface)` / `getTypeface` | The typeface is stored; the setter answers the one it replaced (null the first time), and the getter answers the current one. |
| `LinkedList.addAll(Collection)`, `addAll(int, Collection)` | Appends the source's elements in the source's order and answers whether the list grew. |
| `ViewConfiguration.getScaledHorizontalScrollFactor()` / `getScaledVerticalScrollFactor()` | AOSP's `HORIZONTAL_SCROLL_FACTOR`/`VERTICAL_SCROLL_FACTOR`, 64 dp an axis value, scaled by the display's density. |
| `AsyncTask.THREAD_POOL_EXECUTOR`, `SERIAL_EXECUTOR` | Real `java.util.concurrent.Executor` objects; `execute(runnable)` runs the runnable now, because this runtime has one Java thread — which is what `executeOnExecutor` expects of an executor it is handed. |
| `PendingIntent.getActivity/getBroadcast/getService` | The factory keeps the intent it was given, and `send()` starts the screen that intent names, the same path `Context.startActivity` takes. |
| `AnimatorInflater.loadStateListAnimator(Context,int)` | Reads the animator resource from the APK's own table and keeps the elevation (or `translationZ`) each `<item>`'s `objectAnimator` asks for; attaching it to a view applies the current item's value. |
| `StateListAnimator.addState/setState/jumpToCurrentState` | The animator list is kept, and `setState`/`jumpToCurrentState` apply the selected item's value to the target view. |

Each of these is pinned by value in `tests/smoke/jniservices_test.c` section 13i
and in `tests/smoke/run-smoke.sh` section 0: 31 checks that set a value and read
it back (48 for a minimum height, 3.5 for a weight sum, 2.5 stars of 7, level 3,
`lastIndexOf` 3 in `aXbXc`, the typeface that was replaced, `b` in second place
after `addAll`, 64 dp, a non-null executor and pending intent). Section 4f of the
suite now also asserts the zero-count line, the absence of the member list and
the absence of any logged exception on the real app's own 30 s turn, so a
regression in any one of them fails a test: a deliberately broken
`RatingBar.getRating` (always 0) makes exactly that check fail, and the restored
build passes. The suite is `939 passed, 0 failed, 0 skipped` (905 before this
round), with the Meritous APK the one absent optional fixture.

**Remaining risk, written down rather than hidden:**

* `loadStateListAnimator` applies an item's final value at once; this runtime
  draws whole frames and runs no property animation, so there is no tween. Only
  `elevation`/`translationZ` items are applied — an animator that names another
  property is parsed and counted but does not drive that property.
* `Drawable.getState` answers the state the drawable was given, not one resolved
  from a view's own state, because no view drives it here.
* `TextView.setMinHeight` raises the suggested minimum but the measure pass does
  not clamp a measured size to it, so a text view can still measure smaller than
  the floor it was given.
* A `RatingBar`'s stars are stored; the widget's own drawing of them goes through
  the ProgressBar path, not a redraw of star icons.
* Not measured: a real device, a real GPU renderer, and any visual inspection of
  the frames (the frames are checked as colour counts, not by eye).

## Round twenty-five: three defects the compiler named, and the crash behind one of them (2026-12-11)

Mission: "improve JukaHub Android engine". This round started from the host
suite's own compiler output (`-Wall -Wextra`) instead of an app's log, and every
warning that turned out to be a real defect was closed with a check that fails
without the fix.

| What the compiler said | What it was | Where it is fixed |
|---|---|---|
| `jnibase.c:7995`: `dangling pointer 's' to 'buf' may be used` | `Resources.getString(int)` built the fallback name of an id nothing declares in a `char buf[64]` that ended with its `if` block, then gave that pointer to `apak_jniNewString` after the block had ended — a stack use after scope, so the id answered whatever the stack held by then | `src/jnibase.c` `res_getString`: the fallback buffer lives in the function's own frame |
| `jnibase.c:6653`: `format '%s' expects a matching 'char *' argument` | the permission answer — the line the README documents as naming the permission — passed no argument to its own `%s`, so it named whatever the register held: `checkSelfPermission(checkSelfPermission android.permission.CAMERA) -> DENIED …` | the permission's own name is the argument |
| `apak_jniClassName(c->self)` from an `ApakJObject *` (`jnibase.c:15538`, `15591`, `28958`) | `Class.getDeclaredMethod(String, Class[])` read **every** element of the parameter array as a class record, so an element that was not a class object was read through the wrong layout; and an array that is not an array of references had its integers read as object pointers | the element goes through `apak_jniAsClass`, which answers NULL for anything that is not a class object; an array of non-references is answered as no parameters; the two `c->self` sites cast the Class object the static method runs on |

Measured, not assumed: with the committed `jnibase.c` the same test ends with
**exit 139 (SIGSEGV)** at the Class[] element that is not a class, and its
permission line reads
`checkSelfPermission(checkSelfPermission android.permission.CAMERA) -> DENIED`;
an ASan build (`-fsanitize=address -fsanitize-address-use-after-scope`) reports
`stack-use-after-scope … in strlen` for the resource fallback. With this round's
code the same three runs pass, the permission line names
`android.permission.CAMERA`, and no report of that kind appears — the only ASan
exit left is the runtime's usual LeakSanitizer summary for the objects that live
for the whole run.

What the suite pins (`tests/smoke/jniservices_test.c` section 13b, asserted in
`tests/smoke/run-smoke.sh` section 0):

* `Resources.getString` of an id the runtime never saw answers
  `resource_700001`, and the next call answers the same name — the second call
  reads the entry the first one filled, which is where a name taken from a gone
  buffer differs.
* `Class.getDeclaredMethod("setVisibility", new Class[]{View.class})` answers a
  `Method` whose `getName()` is `setVisibility`, and a parameter array holding an
  object that is not a class is skipped instead of read through a class pointer.
* The permission log line names the permission it was asked about.

The suite is `945 passed, 0 failed, 0 skipped` (939 before this round), run in
WSL Ubuntu 24.04 on this host, with the Meritous APK the one absent optional
fixture.

**Remaining risk, written down rather than hidden:**

* The rest of what `-Wall -Wextra` prints is unchanged: unused static helpers, a
  `%s` that may truncate into its own message buffer, and `if (a) b; if (c) d;`
  pairs the compiler calls misleadingly indented. None of them was shown to
  change a launch's behaviour, and none is claimed fixed here.
* No handheld run: all three answers were measured on the host loader.
* The fallback name for an id nothing declares is still invented by the runtime
  (`resource_<id>`); the fix is that it is now a stable copy of that name, not
  that Android would answer the same text.

## Round twenty-six: the rest of the compiler's diagnostics, down to none (2026-12-11)

Mission: "improve JukaHub Android engine". Round twenty-five closed the three
defects a first look at `-Wall -Wextra` found and left the other 84 diagnostics
unread. This round read all of them, separated the real defects from the noise,
and ended with no diagnostic at all from the runtime sources the host suite
compiles.

The compiler, with the suite's own flags (`-Wall -Wextra
-Wno-unused-parameter -std=gnu11 -O1 -pthread`), said 87; it now says 0.

| What the compiler said | What it was | Where it is fixed |
|---|---|---|
| `jnibase.c`: `'len' may be used uninitialized` in `fis_read_bytes` and `isr_read_chars` | `read(byte[], off, len)` and `read(char[], off, len)` declared `len` but set it only on the one-argument shape, so the three-argument call asked `fread()` for whatever the stack held, or threw out of the bounds test | `src/jnibase.c`: the length comes from `c->args[2].i` when the call has three arguments |
| `runner.c`: five implicit declarations of `pthread_mutex_init`, `pthread_mutex_lock`, `pthread_mutex_unlock`, `pthread_create`, `pthread_join` | the loader called them without `<pthread.h>`, so each call was compiled against an invented `int` return and `int` arguments while the real ones take pointers | `src/runner.c`: `<pthread.h>` is included |
| `jnibase.c`: `'t' is used uninitialized`, in `DEEPSTR len=%d t=%c` | a leftover debug print in `arr_deepToString` named a `char` that was never set, so the log line held stack garbage | the print is gone (the function does the same work) |
| `jnibase.c`: `(int)ARG(0)` at seven dialog `*Res` setters | the int member of the argument union was read where the call passes a `String` object, so the resource id came from an object pointer's low half | `c->args[0].i`, which is the id the runtime passes |
| `jnibase.c`: `apak_jniClassName(c->self)`, and a non-const `DlgState *` | the class-name helper was given an object, not the class it belongs to; one dialog helper took a mutable state it never writes | the class of `c->self`, and a `const DlgState *` |
| `jnibase.c`: the message built by `dlg_show` and `dlg_builderShow` | both built a `char msg[512]` and then never read it | the text is built once, where it is stored |

Measured, not assumed: `tests/smoke/jniservices_test.c` section 13g now reads a
four-byte file through `read(byte[], 2, 3)` into a six-byte array and checks the
answer (3), the four bytes it wrote (`abc` at 2..4), the two it left alone, and
that the next single-byte read is `d`. Built against a copy of `jnibase.c` with
the length line put back to `int32_t len;`, the same test prints
`FAIL: FileInputStream.read(byte[], off, len) reads only that window and leaves the rest`
and exits 1; against this round's source it passes.

What was left as it was, and why:

* **Misleading indentation** (10 lines, `if (a) x; if (b) y;` on one line): each
  was already two independent statements; the lines are split, nothing else
  changes.
* **Pointer to int** (7 casts): the values are Java object ids kept in an
  `int32_t`, not host addresses; the cast is explicit now, so a build where a
  pointer does not fit is not silently truncated.
* **`-Waddress`** (2): the tests read the address of an array member of a
  non-null struct, so they were always true; the test is removed and the guarded
  code is the one path left.
* **`-Wcast-function-type`** (1): the old `signal()` handler is installed through
  a union, which is the layout it had. A cast would hide the same thing.
* **`-Wrestrict`** (2, webview history `GoBack`/`GoForward`): the two objects are
  distinct, but the compiler could not see it; a local copy breaks the alias it
  feared and keeps the same result.
* **`-Wformat-truncation`** (22): each site now states its bound (`%.*s` or a
  precision), or has a buffer that holds the whole message. The loader no longer
  writes a truncated directory path: it skips an entry that does not fit, the
  same rule the file entries already followed. `bionicld.c` falls back to
  `o->name[0]` when a soname is empty and bounds the host name it prints.

Dead code, removed only after a check: 21 `IMPL(...)` bodies, six unused class
tables and the two variables `g_bitmap` and `g_supportActionBar` were named by no
class table. A script confirmed that each name appeared exactly once, at its own
definition, before the lines were removed. The bodies were earlier copies of
members the tables answer from elsewhere — `Class.newInstance` comes from
`class_newInstanceLate`, for example — so no member and no JNI signature changes.
The public JNI surface is the same as before the round.

The suite is `946 passed, 0 failed, 0 skipped` (945 before this round; section
13g gained one check), run in WSL Ubuntu 24.04 on this host, with the Meritous
APK the one absent optional fixture.

**Remaining risk, written down rather than hidden:**

* No handheld run: every answer was measured on the host loader, not on a
  device.
* `-Wall -Wextra` was run with the host gcc on the sources the suite compiles,
  not with the NDK toolchain, and the final APK link was not built.
* The removed bodies were unreachable in the committed source, but several of
  them name capabilities the runtime still does not offer through any table
  (SQLite's `open`, for one). This round deletes the dead body; it does not add
  the member.

## Round twenty-seven: the native target through the NDK's own clang, and a clean full build (2026-12-11)

Mission: "improve JukaHub Android engine" — make the engine build, link and
package through its real Android toolchain, not only the host gcc.

**There is no Android packaging to build, and none was invented.** AndroidRT is
a glibc aarch64 program: `build-tsp.sh` links the runner and its probes with a
Linux cross compiler, and the release ships that folder in the TrimUI archive.
It loads *bionic-linked* games, it is not itself an Android library, and the
repository has no Gradle project, no CMake Android target and no manifest except
the smoke suite's test fixture. An APK would therefore be a new app the product
does not have, so this round did not fabricate one.

What *was* built instead is the closest equivalent the mission names — the real
Android toolchain, at both ends:

1. **The project's own build, from a clean output directory.**
   `CROSS=aarch64-linux-gnu- ./build-tsp.sh` builds `loader`, `surface-probe` and
   `vulkan-probe`, passes the TLS check (`apak_tls at offset 0`), exits 0 and
   prints **no diagnostic** (it was four before this round).
2. **The native target with the NDK's real clang and sysroot.** NDK r27c's
   clang 18, `--target=aarch64-linux-android28` (the Smart Pro's API level) and
   the NDK sysroot compile all 45 C sources and `bionicjmp.S` with
   `-O2 -Wall -Wextra`, and
   the whole target links with the NDK's lld against bionic's stub libraries:
   **0 warnings, 0 errors**, an ELF64 AArch64 executable of 2,321,408 bytes with
   `NEEDED libdl.so, libm.so, libc.so`. The same check for
   `x86_64-linux-android28` gives 0 diagnostics and a 2,322,984-byte x86-64
   executable. New `ndk-check.sh` reproduces both and fails on any diagnostic;
   it needs only `ANDROID_NDK_HOME`.

What the Android toolchain found, and what was fixed at the source:

| Diagnostic | What it was | Fix |
|---|---|---|
| `backtrace`, `backtrace_symbols_fd` undeclared | bionic's `<execinfo.h>` declares them only from API 33; the runtime targets API 28 | the `ANDROIDPAK_BACKTRACE` frame dump is compiled when the C library has it (glibc, or bionic API 33+) |
| `__h_errno_location` undeclared | glibc's accessor for `h_errno`; bionic has none | the bionic build answers a thread-local cell, and a comment says why the shim table is never installed there |
| `cookie_io_functions_t`, `fopencookie` undeclared | glibc's cookie streams; bionic has BSD `funopen` instead | the bionic build forwards to bionic's `funopen`; the four `fopencookie` callbacks are not compiled there |
| `program_invocation_short_name` undeclared | glibc's program name | bionic answers the same question with `getprogname()` |
| `__xpg_strerror_r` undefined at link | glibc's name for the XSI `strerror_r`; `_GNU_SOURCE` renames bionic's to `__gnu_strerror_r` (which returns `char *`) | the int-returning entry is bound by its own symbol name, `strerror_r` |
| `apak_setjmp`, `apak_longjmp`, … undefined at link | `bionicjmp.S` was not in the check's source list, though `bionicpthread.c` names its six entry points | the check compiles the assembly file |
| `jnibase.c:5232: writing 1 byte into a region of size 0` (cross build, `-O2`) | `javaParseDoubleText` tested `s` for NULL *after* two loops that read `s`; the guard could not do its job, and the compiler could not prove the length positive | the null and length tests come before the trims, and `len` is derived from the trimmed window |
| `jnibase.c:2213/2215`, `jregex.c:119` truncation (cross build, `-O2`) | fixed 512-byte attribute text copied into a 256-byte buffer, and a 200-byte message into a 120-byte one | `%.*s` with the destination's own bound |

The glibc build's behaviour is unchanged by the portability guards: the
aarch64-linux-gnu preprocessor output contains none of the bionic-only names
(`h_errno_cell`, `apak_xsi_strerror_r`) and still contains every glibc one
(`__h_errno_location`, `fopencookie`, `cookie_io_functions_t`,
`program_invocation_short_name`, `backtrace_symbols_fd`). The cross build is
still 0 diagnostics.

The smoke suite is unchanged and green: **946 passed, 0 failed, 0 skipped**
(exit 0, the Meritous APK the one absent optional fixture), run in WSL Ubuntu
24.04. Last round's 3-argument `FileInputStream.read(byte[], 2, 3)` check passes
in that run, and the standalone replay still fails on a copy of `jnibase.c` with
the length line put back to `int32_t len;` and passes on this source.

**Remaining risk, written down rather than hidden:**

* No APK and no Gradle: the repository has no Android application, so there is
  no package to produce and none was invented. The artifact the project builds
  is still the aarch64 glibc `loader`.
* The NDK-linked executables were not run: they need Android's linker, and this
  host has neither a device nor `qemu-aarch64`. Their compile and link are
  proven, their runtime behaviour is not.
* No handheld run of this build; every number above was measured on the host.

## Round twenty-eight: the runtime as an Android shared library, audited (2026-12-11)

Mission: "improve JukaHub Android engine" — finish the Android packaging proof.
An APK ships native code in `jniLibs` as a shared object, and shared-mode
linking is where PIC, visibility and unresolved symbols show up. Last round
proved the program as an executable; this round proves the same sources as
`libandroidrt.so` for both ABIs, with the NDK's own clang, sysroot and lld.

`ndk-check.sh` now builds **two** targets from one PIC object set per ABI:

* the executable `loader` (the target of last round's check), and
* `libandroidrt.so`, linked with `-shared -Wl,-soname,libandroidrt.so
  -Wl,--no-undefined`.

A clean run (`OUT` empty, the script removes it first) reports, per ABI:
`compile: 0 warning(s), 0 error(s); exe link: ok; so link: ok`, and exits 0.

| ABI | artifact | ELF | size | soname | NEEDED | undefined | exports |
|---|---|---|---|---|---|---|---|
| aarch64 | `libandroidrt.so` | ELF64 DYN AArch64 | 2,323,784 B | `libandroidrt.so` | `libdl.so libm.so libc.so` | 290: 289 strong (`LIBC`, `LIBC_N`, `LIBC_P`), 1 weak | 403 |
| x86_64 | `libandroidrt.so` | ELF64 DYN x86-64 | 2,325,472 B | `libandroidrt.so` | `libdl.so libm.so libc.so` | 288, all strong | 403 |

The undefined-symbol audit is part of the script, and it fails the run when it
is not satisfied:

* `NEEDED` may name only the libraries an Android app process has: `libc.so`,
  `libm.so`, `libdl.so`, `liblog.so`, `libandroid.so`, `libOpenSLES.so`,
  `libEGL.so`, `libGLESv1_CM.so`, `libGLESv2.so`, `libvulkan.so`, `libaaudio.so`.
* Every **strong** undefined symbol must be a versioned bionic symbol (`LIBC*`,
  `LIBM*`, `LIBDL*`). A strong reference with no version at all fails the run.
* Every **weak** undefined symbol must still be an export of bionic's libc, libm
  or libdl at *some* API level, so a missing function cannot hide in that class.

The one weak symbol is on aarch64: `memfd_create`. It is not called by the
runtime's own code. It comes from the NDK's compiler runtime,
`libclang_rt.builtins-aarch64-android.a(aarch64.c.o)`, which the link pulls for
`__eqtf2`, `__lttf2`, `__unordtf2` (aarch64 `long double` compares) and the
atomic helpers; that object carries a weak reference to libc's API-30
`memfd_create`, which bionic's headers make weak exactly so an API-28 build can
take it. A weak undefined symbol does not have to resolve at load, so it is 0
there, and an app process on Android 11 or later supplies it. Nothing was
stubbed, aliased or declared to remove it: the only ways to lose the reference
would be to drop the compiler runtime or fake a definition, and both would be
worse than the truth. The x86_64 link does not pull that object and has no weak
symbol at all.

Nothing else was added or changed for the shared link: same sources, same
signatures, same 403 default-visibility exports (the Android ABI the games bind
to, which the executable exports with `--export-dynamic`), and the glibc
`loader` from `build-tsp.sh` is byte-for-byte the same program. The first run of
the extended audit is what named the weak `memfd_create`; the script then grew
the strong/weak split described above instead of a blanket exemption.

The rest of the round's numbers:

* The project's own host cross build, from a clean output directory:
  `CROSS=aarch64-linux-gnu- ./build-tsp.sh` exits 0 with **0 diagnostics**,
  builds `loader` (2,384,256 B) and both probes, and prints
  `TLS: apak_tls at offset 0 of the TLS block`.
* The smoke suite is `946 passed, 0 failed, 0 skipped` (exit 0, the Meritous APK
  the one absent optional fixture). Last round's 3-argument
  `FileInputStream.read(byte[], 2, 3)` check passes in that run, and the
  standalone replay still fails on a copy of `jnibase.c` with the length line
  put back to `int32_t len;` and passes on this source.

**Remaining risk, written down rather than hidden:**

* No APK is produced: the repository still has no Gradle project, no CMake
  Android target and no application beyond the smoke suite's fixture, and none
  was invented. The `.so` is what such a project would put in `jniLibs`; the
  project itself is not there.
* The shared objects were not loaded or run: that needs Android's linker and a
  device or emulator, and this host has neither (no `qemu-aarch64`). Their
  compile, link, ELF type, soname, `NEEDED` set and undefined surface are
  verified; their runtime behaviour on Android is not.
* The weak `memfd_create` reference resolves to 0 on API 28 by bionic's rules;
  that resolution was read from the stubs, not exercised on a device.

## Round twenty-nine: Back reaches the app's own code (2026-12-11)

Mission: "improve Android engine". Round twenty-four closed the last member the
Sudoku start-up asked for, and this round read the members around a key the
runtime had never delivered: Android's Back.

Six framework answers were wrong:

| What the runtime did | What Android does |
|---|---|
| `KEYCODE_BACK` went to `onKeyDown` only | the window turns it into `Activity.onBackPressed()` |
| `Activity.onBackPressed()` was a no-op | fragments and the app's own handler first, then `finish()` |
| `Activity.isFinishing()` always answered false | it answers whether `finish()` has been asked for |
| `Activity.isDestroyed()` always answered false | false while alive, true from `onDestroy` on |
| a dialog on top ignored Back | Back dismisses a cancelable dialog |
| a pad's B stayed `BUTTON_B`, which Back ignored | the pad's B is the same Back key |

The docs already promised "Keyboard ... B to Back" (`docs/ANDROID.md`, the
AndroidPak controls), and the real Sudoku APK's own DEX carries `onBackPressed`
and `isFinishing`; with the old runtime both mapped to nothing, so a Java app
could only be left with JukaHub's own Select + L2 chord.

`player/androidrt/src/jnibase.c` now routes the key the way the window does.
A shown dialog is its own focused window and sees Back before anything behind
it: its `onBackPressed()` cancels a cancelable dialog — `cancel()` runs the
app's `OnCancelListener` first, then the dismissal runs its `OnDismissListener`
— and a dialog that called `setCancelable(false)` keeps the key and stays up.
Otherwise the app's own `dispatchKeyEvent` gets it first (androidx's
`ComponentActivity` routes Back from there), the content view and the app's
`onKeyDown` get their chance, and then `Activity.onBackPressed()` is called on
the running activity. An activity that overrides it runs its own code; one that
calls `super` — or does not override it at all — reaches the framework default,
which finishes the screen. The key is one press: the DOWN acts and the UP is
consumed with it, because the first version ran the whole chain on each half
and the real title finished twice. `Activity.isFinishing()` answers
`apak_jniFinished()`, so a double-Back guard or a save reads the truth.

**The pad's B.** A controller's B is the Back a player actually has. The
native gamepad map sends it as `KEYCODE_BUTTON_B` (the keyboard map and the
Penguin preset already send `KEYCODE_BACK`), and Android's Back chain is keyed
on `KEYCODE_BACK`, so the window turns a gamepad's B into that key before the
app sees it. From there nothing differs from a Back press: the app's own
`dispatchKeyEvent`/`onBackPressed`/androidx chain runs, a dialog on top takes
the key first, and one press is one action (the DOWN acts, the UP is consumed).

**A destroyed screen says so.** `Activity.isDestroyed()` answered false for the
whole run. Android's `performDestroy()` sets the flag before it calls
`onDestroy`, so the Java teardown now does the same and clears it when the next
screen starts: false while the screen is alive, true inside `onDestroy` and
after it.

Measured on `org.secuso.privacyfriendlysudoku_101.apk` with the app driven to
its game screen and `ANDROIDPAK_JAVA_SECONDS=0` (no bound), a Back press at
14 s ends the run by itself, and the log is the chain, not a shortcut:

```text
[androidrt] input: pressing Back (KEYCODE_BACK) at 14004 ms
[androidrt] input: Back reaches Activity.onBackPressed()
[androidrt][dexvm] call org/secuso/privacyfriendlysudoku/ui/GameActivity.onBackPressed()V (from androidx/core/app/ComponentActivity.superDispatchKeyEvent)
[androidrt][dexvm] call androidx/activity/ComponentActivity.onBackPressed()V (from org/secuso/privacyfriendlysudoku/ui/GameActivity.onBackPressed)
[androidrt][dexvm] call androidx/activity/OnBackPressedDispatcher.onBackPressed()V (from androidx/activity/ComponentActivity.onBackPressed)
[androidrt][jni] Activity.onBackPressed(): the framework default, so the screen finishes
[androidrt][jni] Activity.finish() called by the game
[androidrt] lifecycle: done, exit status 0
```

After it, the app's own teardown runs (`GameActivity.onPause`, `onStop`,
`onDestroy`, each from the class that declares it), and the `onDestroy` line is
one of the check's expectations. The dialog case was measured the same way:
with the app's hint confirmation up, the log reads
`input: Back dismissed the dialog window` / `lifecycle: the dialog window was
dismissed`, the game screen keeps running to its bound, and
`Back reaches Activity.onBackPressed()` is absent — the dialog took the key.
The pad's B was measured the same way, with no seconds bound and a
`KEYCODE_BUTTON_B` event from a gamepad source: `input: the pad's B is
Android's Back (KEYCODE_BUTTON_B -> KEYCODE_BACK)`, one `Back reaches`, the
same `GameActivity.onBackPressed` → androidx dispatcher → framework finish
chain, `GameActivity.onDestroy`, `lifecycle: done, exit status 0`. That event
is what the native map emits for a pad's B, which `fake_gamepadmap.c` pins.
Every Java run also logs the teardown's own answers:
`Activity.isDestroyed() answers false before onDestroy` / `answers true after
onDestroy`, each read back through the runtime's method.
The cancelable rule is also pinned without an app: `jniservices_test.c` builds
a real `AlertDialog` through the JNI table, and its checks show a
`setCancelable(false)` dialog staying up on Back (`input: Back: the dialog is
not cancelable, so it stays`) and a cancelable one dismissing.

New scripted input for the device-shaped path: `ANDROIDPAK_KEY_BACK_MS=<ms>`
injects Android's `KEYCODE_BACK` Down and Up through the same `AInputQueue` a
controller feeds, which is how the checks above press it;
`ANDROIDPAK_KEY_PAD_B_MS=<ms>` does the same with a gamepad's
`KEYCODE_BUTTON_B`.

`tests/smoke/run-smoke.sh` section 4i pins the measured chain: the game screen
is up, the press is injected, Back reaches `onBackPressed`, the app's own
`GameActivity.onBackPressed` and androidx's `OnBackPressedDispatcher` run, the
framework default finishes, the activity is destroyed, the run ends by itself
with exit 0, and the "Back reaches" line appears exactly once for one press.
The section then does the same from a pad's B, pins `isDestroyed()`'s
false→true transition at the teardown, and presses the pad's B while the app's
hint dialog is up: the dialog is dismissed, the activity's handler never runs,
and the run reaches its bound. All 29 checks of the section pass in the suite
run, and so do the services pack's dialog checks that pin the cancelable rule.

That run is `977 passed, 0 failed, 0 skipped` (946 before this round: section
4i's 29 checks and the services pack's 2 dialog checks are new). One earlier run
of the final tests failed section 4h because its scripted 新しいゲーム tap at 8 s
landed on the app's "generating a level in the background" toast; the taps now
start at 12 s, the timing the dialog run already used, and the next run was
green. An earlier run before the dialog work, under heavier host load, had
section 4g's pre-existing reference check fail on its 5× ratio: its 30 s Sudoku
turn drew 570 frames and released 2,280,684 references with a peak of 559,887
(4.07×), where the same launch alone on the idle host drew 959 frames, peaked
at 17,376 and released 1,646,232 (95×). The final run passed that check;
nothing in this round changes reference handling, and its threshold was left as
it was rather than lowered to make a run green.

**Remaining risk, written down rather than hidden:**

* No handheld run: the chain was measured on the host loader, with the same
  `KEYCODE_BUTTON_B` event the native gamepad map emits for a pad's B.
* B is Back for a Java app in every gamepad map, so an app that wants a pad's B
  as a face button does not get it. That is the documented "B to Back"
  contract for the Java tier; the native tier keeps its own map.
* Android 13's `OnBackInvokedDispatcher` is still a phantom class: an app that
  registers its back handler only through Android 13's predictive-back API and
  none through `OnBackPressedDispatcher` would not be reached. Every app
  measured so far registers through androidx, which is why the chain above
  works.
* The runner exits as soon as the teardown ends, so `isDestroyed()` is seen
true at `onDestroy` and just after it; Android keeps the same answer while a
  destroyed activity object stays alive, which this runtime does not do.

## Round thirty: a dialog's own listeners run (2026-12-12)

Mission: "improve Android engine". Round twenty-nine gave the dialog window its
Back key; this round gives the dialog its callbacks.

Two parts were missing or false:

| What the runtime did | What Android does |
|---|---|
| `Dialog.setOnShowListener` was a no-op | `onShow` runs once the window is up |
| `AlertDialog.Builder.setOnCancelListener` / `setOnDismissListener` did not exist | each returns the builder, and `create()` hands the listener to the dialog |
| `setPositiveButton("OK", listener)` kept the label and dropped the listener | the button runs the listener's `onClick` |

`player/androidrt/src/jnibase.c` now keeps the show listener with the cancel
and dismiss ones and fires it once the dialog window is up — from
`Dialog.show()` and from `AlertDialog.Builder.show()` as well. The builder's
cancel and dismiss setters store their listeners and `create()` copies them
into the dialog it builds, with a reference of their own that is released with
the dialog. Android's Builder has no OnShow setter, so OnShow remains the
dialog's own; the runtime does not invent one.

Measured on the compiled app the suite builds from
`tests/smoke/javac/app/MainActivity.java`, run by `javac_app_test.c`: it builds
an `AlertDialog.Builder`, sets OnCancel and OnDismiss on it, sets OnShow on the
dialog `create()` returned, shows it, and its OnShow calls `cancel()`. The log
reads `a dialog window was shown and is drawn over the activity (Engine
dialog)`, then `the dialog window was dismissed`, and the app's own counters
come back `dlgShow = 1`, `dlgCancel = 1`, `dlgDismiss = 1`, `dlgOrder = 123` —
show, then cancel, then dismiss, each callback exactly once. The same app then
opens a second dialog whose positive button is labelled with a string —
`setPositiveButton("OK", listener)`, the most common wiring there is — and a
real touch on the button the runtime laid out runs the app's `onClick`
(`dlgButton = 1`). That form used to drop the listener, and the resource-id
form stored it without a reference; both keep it now, in the same one-reference
rule the other listeners follow. `tests/smoke/run-smoke.sh` pins all five with
the compiled-app section's asserts. A second `show()` on a dialog that is
already up no longer runs `onShow` again, as Android returns early too. The real
Sudoku APK's hint dialog still opens, answers its confirm button and dismisses,
so the listener wiring did not disturb it.

The full suite is `982 passed, 0 failed, 0 skipped`.

**Remaining risk, written down rather than hidden:**

* An OnShow listener set while the dialog is already up does not run, as on
  Android; the callback belongs to the show that follows it.
* A dialog whose window could not be built (no decor, no framebuffer) does not
  run OnShow: there is no shown window to tell the app about.

## Round thirty-one: the app's database outlives the run (2026-12-12)

Mission: "improve android...make sure we can run any android app". The store of
round thirteen is real but lives in memory: `SqlDb` is a C structure keyed by
database name, and the run that wrote it throws it away. The file above it said
so in its own comment — "this runtime has no writable filesystem to put a
database on" — which stopped being true when SharedPreferences began writing
`<data>/shared_prefs/<name>.xml` and when the app's external folder became a
real directory. An app that saves a note or generates a level is the case this
hurts: it reopens its database, finds an empty schema, and either loses the
work or builds it again from nothing. That is not a framework member; it is the
reason a working app is not usable twice.

**The file.** `src/jnibase.c` now reads and writes the store at
`<data>/databases/<name>` — Android's own place for it — through
`sqlDbLoad`/`sqlDbSave`:

* **Read once per name per run**, on the first open of that database
  (`sqlDbFind`), before any query can see it. The format is the runtime's own
  (`androidrt-db 1`): a `V` line for the schema version, then per table a `T`
  line, its `C` column names, and per row an `R` line with one `S` (a string) or
  `N` (a NULL cell) line per column. A newline, a carriage return, a tab and a
  backslash are escaped, so text comes back byte for byte, and a NULL cell is
  written as one because the app's own `isNull()` reads it.
* **Written at most once a second for a run of changing statements** —
  `execSQL` (CREATE/DROP/ALTER TABLE, INSERT, DELETE, UPDATE), `insert`,
  `update` and `delete` mark the store dirty and write it out when a second has
  passed — and at once on `SQLiteDatabase.close()`, on `endTransaction()`, on
  `setVersion(int)`, on the helper's own `onCreate`/`onUpgrade`, and when the
  runtime exits (`apak_dbFlush`, beside the SharedPreferences flush). The write
  goes to a temp file in the same folder, is flushed and fsynced, and is renamed
  over the old one, so a card pulled mid-write leaves the previous rows, never
  half a database. The once-a-second rule is not an optimisation for its own
  sake: the Sudoku APK's own level generator inserts its puzzle rows in a loop,
  and a whole-file write with an fsync after every row made that loop outlast
  the smoke suite's scripted tap — the app was still behind its
  "generating a level" toast when the tap arrived.
* **`onCreate` does not run again for a database the card already holds**, which
  is Android's rule: the helper knows the database exists, so its schema is what
  the file says. A file written at an older version runs the app's own
  `onUpgrade(db, oldVersion, newVersion)` when the helper asks for a newer one —
  including a second helper in the same run that asks for a higher version, as
  each Android helper checks its own version on its own open — and
  `getVersion()`/`setVersion(int)` read and write the version the file keeps.
* **A database the runtime cannot put on the card stays what it was**: a name
  that is not a file name (a separator, a colon or a control character) or a run
  with no data folder logs one line and keeps the rows for that run, exactly as
  before, rather than failing the app.

**A second defect the new test found, fixed here.** The CREATE TABLE parser
stored each item's whole definition as the column's name, so the store's columns
were `"_id INTEGER PRIMARY KEY"`, `"title TEXT"`, …: `_id` was never a column,
so `insert()` could not fill it and answered **0** instead of the row id, and
`update(... "_id = ?" ...)`/`delete(... "_id = ?" ...)` matched nothing (0 rows).
`sqlAddColumnDef` now takes the item's own name and adds no column for a
table-level constraint (`PRIMARY KEY (a, b)`, `FOREIGN KEY …`, `UNIQUE (…)`,
`CHECK`, `CONSTRAINT`), the way SQLite reads the same statement. The app's own
`sqlSetCell` already added a clean column when it looked one up and did not find
it, which is why a query by `title` had worked while the row id had not.

**Measured on the host, in two processes.** `tests/smoke/jniservices_test.c`
section 8c writes through the runtime's own `SQLiteOpenHelper` and
`SQLiteDatabase` calls on the first run, and `--db-reload` opens the same
database name with a new helper in a second process and reads every row back:

```text
androidrt-db 1
V 3
T notes
C _id
C title
C body
R
S 1
S Zoë & <Co>
S line one\nline two\ttabbed \\ backslash | pipe
R
S 2
```

The first run inserts three rows (the second with no `body`, so the cell is
NULL; the third a 2,000-character body with a newline in it), updates the second
row's body and inserts then deletes a fourth row. The second run reads
`getCount() == 3`, `Zoë & <Co>` unchanged, `line one⏎line two⇥tabbed \\ backslash
| pipe` unchanged, the updated body, the 2,000-character body whole (its
newline at 1,000), `getDatabaseName() == "notes.db"` and `getVersion() == 3`; the
deleted row is absent. The writes are also read straight off the card in the
first process, so the file itself is checked, not only the round trip. A second
helper built for version 4 then runs the app's own `onUpgrade(notes.db, 3, 4)`
and the file reads back at version 4.
`run-smoke.sh` pins both runs: section 0's service test, the `--prefs-reload
--db-reload` second process, and every check above by name.

**Remaining risk, written down rather than hidden:**

* The file is not a SQLite file: it is this runtime's own shape. A desktop
  `sqlite3` cannot open it, and neither can an app that reads the database by
  path (`SQLiteDatabase.openDatabase`); the store answers through its own API.
* SQL was still the subset the parser knew this round (no JOIN, no GROUP BY,
  one ORDER BY column); a query it could not interpret answered its rows
  unfiltered, as before. Round thirty-two below adds them.
* The whole database is written on each flush, so a large table edited row by
  row pays for a full write once a second. Real apps measured so far keep tens
  of rows; a `beginTransaction`/`endTransaction` batch is written once, at its
  end.
* A change less than a second old is lost if the process is killed outright
  (`SIGKILL`, a crash) or the power goes before the next flush; `close()` and
  `endTransaction()` are the forms that write before they return.
* A file over 64 MiB is not read (the store starts empty for that name) rather
  than loaded into RAM the handheld does not have.
* No handheld run, and no real APK run this round: the two processes above are
  the host loader with the suite's own calls.

## Round thirty-two: the app's own queries — JOIN, grouping, DISTINCT, ORDER BY, LIMIT (2026-12-12)

The store answered a query by filtering one table and ignoring the rest of the
statement. `rawQuery("SELECT a.name, b.title FROM artists a JOIN albums b ON …")`
found the first table, returned its rows unfiltered, and reported `a.name` as a
column nobody could read; `GROUP BY`, `HAVING` and COUNT/SUM were dropped, so a
report screen showed every row where it asked for one per owner; `DISTINCT` was
ignored; only the first `ORDER BY` column was read, so a second key was silently
lost; and `LIMIT`/`OFFSET` did nothing, so a paged list asked for ten rows and
was handed all of them. Those are ordinary app queries, not exotic ones. This
round makes them answer correctly, over the same rows the persistence path now
keeps on the card.

**The engine** (`jnibase.c`, `sqlqRun` and the `sqlq*` helpers, ~1,300 lines)
reads the whole statement:

* **FROM**: `t`, `t [AS] a`, `INNER JOIN`, `LEFT [OUTER] JOIN`, `CROSS JOIN`, a
  comma join, each with its own `ON`. A table or alias resolves a qualified
  `alias.column`, and a bare column resolves in the first source that has it.
  A LEFT JOIN with no match keeps the left row and gives the right side NULLs.
* **SELECT**: `*`, `alias.*` (expanded to the source's columns in order), column
  references, literals, `AS name`, aggregate calls, arithmetic and the scalar
  helpers `LENGTH`, `UPPER`, `LOWER`, `ABS`, `ROUND`, `COALESCE`/`IFNULL` and
  `TRIM`. A cursor reports the alias, the column's own name, or the expression
  text the way SQLite does (`COUNT(*)`).
* **WHERE, ON, HAVING**: `=`, `==`, `<>`, `!=`, `<`, `<=`, `>`, `>=`,
  `IS [NOT] NULL`, `[NOT] LIKE`, `[NOT] IN (…)`, `[NOT] BETWEEN a AND b`,
  `AND`, `OR`, `NOT` and parentheses.
* **GROUP BY** on one or several columns, and with an aggregate but no GROUP BY
  the whole result is one group (as SQLite does), so `SELECT COUNT(*) FROM t`
  answers one row.
* **Aggregates**: `COUNT(*)`, `COUNT(expr)`, `COUNT(DISTINCT expr)`, `SUM`,
  `AVG`, `MIN`, `MAX`, `TOTAL`. `COUNT` and `SUM` answer 0/NULL over no rows the
  way SQLite does, `SUM` stays an integer when every value was one, and `AVG`
  answers a real (`4.625`, and `5.0` for a whole one) so `getDouble()` reads it.
* **DISTINCT** over the select list, compared cell by cell with NULLs equal.
* **ORDER BY** on several items, each `ASC`/`DESC`, each with an optional
  `NULLS FIRST`/`NULLS LAST`, a 1-based position, or a select alias. With no
  explicit rule NULL sorts as the smallest value, so ASC puts it first and DESC
  last — SQLite's own order. Two cells compare as numbers when both look
  numeric and as text otherwise.
* **LIMIT n [OFFSET m]** and `LIMIT m, n`. It is applied after the ordering and
  after DISTINCT, and no row is copied out of range.

A `?` is filled from the position it holds in the statement text: each clause
starts at the count of `?` before it. Without that, a bind inside a JOIN's
`WHERE` was read once by the first joined row and answered NULL for every later
one — the row loop ate the bind list. Now the same `?` answers the same value on
every row.

`sqlite_rawQuery` sends a statement with a JOIN, `GROUP BY`, `HAVING`,
`DISTINCT`, `LIMIT`, `ORDER BY` or an aggregate to this engine and keeps the old
single-table filter for a plain `SELECT … FROM t WHERE …`, which is what most
apps and the Sudoku APK's own reads use. A shape the engine does not read (a
subquery, `UNION`, `CASE`) is not routed, so nothing that worked before changes.

**Found and fixed while testing:** the engine's first version answered NULL for
every query, because the store pointer was never set on its query context after
`memset` — so every `sqlTableFind` looked in no store at all. The smoke test
caught it on the first run (`no cursor` for all ten checks).

**Test (section 8d of `jniservices_test.c`)**: a second helper builds
`music.db` — `artists(_id, name, country)` with four rows (one country NULL) and
`albums(_id, artist_id, title, year, rating)` with five (one rating NULL) — and
asks nine realistic queries, each compared row for row and in order:

| query | expected rows |
| --- | --- |
| `INNER JOIN` with aliases, qualified columns, `WHERE a.country = 'UK'`, `ORDER BY b.year` | `Pink Floyd\|Animals; Pink Floyd\|The Wall; Radiohead\|OK Computer; Radiohead\|Kid A` |
| `LEFT JOIN … WHERE b._id IS NULL` | `Sigur Rós` |
| `GROUP BY artist_id`, `COUNT(*)`, `SUM(year)`, `HAVING COUNT(*) >= 2` | `1\|2\|3956; 2\|2\|3997`, columns `artist_id\|n\|total` |
| `SELECT DISTINCT country … ORDER BY country ASC` | `<null>; IS; UK` |
| `ORDER BY rating DESC, title ASC` | `OK Computer\|4.9; The Wall\|4.8; Homogenic\|4.6; Animals\|4.2; Kid A\|<null>` |
| `LIMIT 2 OFFSET 1` over that ordering by year | `Homogenic; OK Computer` |
| `MIN(year), MAX(year), AVG(rating)` where a rating exists | `1977\|1997\|4.625` |
| a bound `?` inside a JOIN's WHERE | `Pink Floyd\|2; Radiohead\|2` |
| `DISTINCT` with a filter and a descending order | `UK; IS` |

The plain run closes the database, and the `--prefs-reload --db-reload` process
opens `music.db` with a new helper and asks all nine again, so the answers are
proved to come from the card, not from memory. `run-smoke.sh` pins nine of them
by name in both runs.

**Remaining risk, written down rather than hidden:**

* No subquery, `UNION`, `CASE`, window function, index or `WITH`: a statement
  with one falls back to the old single-table path, which answers what it always
  did — usually the wrong rows for such a query.
* A bare column in a grouped query answers the first row of the group (SQLite's
  own liberty); a JOIN builds at most 20,000 joined rows and then stops, rather
  than filling the handheld's memory.
* The rows are still read whole into memory, and the file is still this
  runtime's own shape, not a SQLite file; `ORDER BY` compares two numeric-looking
  cells as numbers, where SQLite compares by storage class (our store is text).
* `LIKE` folds case for ASCII only, as the store's text is stored as written.
* No handheld run and no real APK run this round: the second process above is
  the host loader with the suite's own calls.

## Round thirty-three: the app's own writes land (2026-12-12)

Mission: "improve android...make sure we can run any android app". Round
two made the app's reads exact; this round reads what the app writes, and the
same defect was on both sides of the store.

| What the runtime did | What Android does |
|---|---|
| a WHERE with `<`, `<=`, `>`, `>=` or `IS NULL` answered "matches" | the row that satisfies the comparison, and no other |
| `execSQL("INSERT … VALUES (?, ?)", {a, b})` stored `a` in **both** cells | each `?` takes its own argument |
| `VALUES (…, NULL)` stored the four letters `NULL` | a NULL cell |
| `VALUES ('a, b', …)` split the value at the comma | one value, comma and all |
| `INSERT OR REPLACE` was read as `INSERT` and added a duplicate | the row the PRIMARY KEY names is replaced |
| `INSERT OR IGNORE` was read as `INSERT` and added a duplicate | the row it has is kept, and nothing is added |
| `UPDATE … SET n = n + 1` stored the text `n + 1` | the row's own value plus one |
| `rawQuery("SELECT title FROM t WHERE …")` answered every column | one column, named `title` |

The first line is the one that loses work: `DELETE FROM notes WHERE _id < 2`
removed every row, because the store's matcher returned "matches" for any shape
it did not read. The same matcher answered a plain `SELECT … WHERE rating > 4`
with every row.

**One WHERE** (`jnibase.c`, `sqlWhereRow`). The engine's condition evaluator —
the one round thirty-two wrote — is now the store's only filter. It reads a
row's `=`/`==`/`<>`/`!=`/`<`/`<=`/`>`/`>=`, `IS [NOT] NULL`, `[NOT] LIKE`,
`[NOT] IN (…)`, `[NOT] BETWEEN … AND …`, `AND`/`OR`/`NOT` and parentheses, and
is used by `execSQL`'s DELETE and UPDATE, by `delete()`, by `update()` and by
the plain single-table read. Each `?` is taken from the position it holds in
the statement text, so a bind before the WHERE cannot move it. A condition the
engine cannot read now matches **none**: a write it does not understand does
nothing, which is the safe way to be wrong, where the old matcher did
everything.

**INSERT** (`sqlExec`). The branch reads `INSERT [OR REPLACE|OR IGNORE] INTO
t [(columns)] VALUES (tuple)[, (tuple)]` and every cell as a value through the
engine (`sqlEvalValue`): a literal keeps its text, a quoted value keeps its
comma and its quotes' content, `NULL` is a NULL cell, a function runs, and each
`?` takes the next bound argument. A table's one-column `PRIMARY KEY` is
remembered (`SqlTable.pk`, set from the column definition or from
`PRIMARY KEY (col)`), written into the database file as a `K` line, and read
back, so a second process still knows it. `INSERT OR REPLACE` overwrites the
row whose key value it repeats; `INSERT OR IGNORE` drops the new row and keeps
the old one. `OR ABORT`, `OR FAIL` and `OR ROLLBACK` keep plain INSERT's
behaviour, as this store has always had.

**UPDATE** (`sqlExec`). Each `SET` item is evaluated against the row as it was
— `n = n + 1`, `title = ?`, `note = NULL`, a function call — and all of them are
written after every value is read, so two items in one statement do not see
each other's work. A shape the engine cannot read keeps the text the app wrote,
which is what the store stored before the engine existed.

**The select list** (`sqlSelectList`). `rawQuery`'s plain path never read the
select list, so `SELECT title FROM notes` answered every column of the row; an
app that reads `getColumnIndex("title")` still worked, and one that reads by
position did not. A plain list of column names (`n`, `t.n`, `n AS total`) is now
projected; an expression or a `*` leaves every column in place, and the engine
answers the expression shapes.

**Measured, in two processes.** Section 8e of `tests/smoke/jniservices_test.c`
builds `journal.db` (`entries(_id INTEGER PRIMARY KEY, title TEXT, n INTEGER,
note TEXT)`) through the runtime's own calls and compares every answer row for
row:

| what the app does | what it reads back |
|---|---|
| `INSERT INTO entries (title, n) VALUES (?, ?)` with `alpha`, `1` | `1\|alpha\|1` (before: `1\|alpha\|alpha`) |
| `INSERT OR REPLACE INTO entries (_id, title, n) VALUES (2, 'beta 2', 20)` | two rows; id 2 is `beta 2\|20` (before: three rows) |
| `INSERT OR IGNORE INTO entries (_id, title, n) VALUES (2, 'ignored', 99)` | the same two rows |
| `UPDATE entries SET n = n + 1 WHERE _id = ?` with `2` | `21` |
| `INSERT INTO entries (title, n, note) VALUES ('a, b', 5, NULL)` | `a, b\|<null>` |
| `UPDATE entries SET title = ?, note = ? WHERE _id >= ?` with `zeta`, `kept`, `3` | each bind in its own column, and only the row the filter names |
| `DELETE FROM entries WHERE _id < 2` | the other rows stand (before: none) |
| `delete("entries", "n > ?", {"20"})` | one row removed, the row under the filter still there |

The plain run closes the database; the `--prefs-reload --db-reload` process
opens `journal.db` with a new helper, reads the rows back, replaces one by the
key the file kept and deletes one by a greater-than filter. `run-smoke.sh` pins
11 of those lines by name.

**Remaining risk, written down rather than hidden:**

* A database file written before this round has no `K` line, so its tables
  have no known key: `INSERT OR REPLACE` behaves as plain INSERT (a duplicate
  row) until the table is created again. The schema is read from the file, so
  that file is not rewritten with the key by itself.
* A plain `INSERT` that repeats a PRIMARY KEY still adds a row instead of
  raising the exception SQLite raises, and a two-column PRIMARY KEY is not kept.
* A WHERE that uses a function, a subquery, `CASE` or `UNION` matches no row on
  this path: a read answers nothing and a write changes nothing, where SQLite
  would answer the rows. The engine still does not read those shapes.
* `UPDATE … SET a = b || c` stores the text of a shape the engine does not read
  (`b || c`), not the joined value.
* The rows are still read whole into memory and the file is still this
  runtime's own shape, not a SQLite file.
* No handheld run and no real APK run this round: the second process above is
  the host loader with the suite's own calls.

## Round thirty-four: a list app's first screen (2026-12-14)

Mission: "work on developing and improving Android... make sure it can run many
android apps and works well". The rounds above made a Java app's activity, its
views and its dialog run. The screen most of those apps open on was still
missing: a **list**. In Android a `ListView` is Java — it asks the app's
`Adapter` for `getCount()` and, for each item, `getView()` — and this runtime
had no adapter at all, so `setAdapter` reached a phantom member and an app whose
first screen is a notes list, a channel list or a settings list drew an empty
rectangle.

**What now works** (`player/androidrt/src/jnibase.c`, the ListView and adapter
block):

| Piece | What it does here |
|---|---|
| `ListView.setAdapter` / `getAdapter` | Keeps the adapter and marks the rows to build. |
| `AdapterView` | `setOnItemClickListener`, `setOnItemLongClickListener`, `getCount`, `getItemAtPosition`, `getItemIdAtPosition`, `setSelection`, `getSelectedItemPosition`/`Id`/`Item`, `performItemClick`. |
| `AbsListView` | `getFirstVisiblePosition`, `getLastVisiblePosition`, `smoothScrollToPosition` (and its `FromTop` form), `setSelectionFromTop`, `setDividerHeight`/`getDividerHeight`. |
| `BaseAdapter` | `notifyDataSetChanged` (and `notifyDataSetInvalidated`), `getItemId` (the position, as `BaseAdapter` answers), `isEmpty`, the view-type and enabled answers, and the observer setters as no-ops. |
| `ArrayAdapter` | The four `(Context, layout[, textViewId][, List])` constructors and the two `Object[]` ones, `getCount`, `getItem`, `getPosition`, `getView`/`getDropDownView`, `add`, `addAll`, `insert`, `remove`, `clear`, `isEmpty`, `notifyDataSetChanged`, `setNotifyOnChange`, `getContext`. An app's own row layout is inflated from its `resources.arsc` and its `android.R.id.text1` (or the adapter's text id) gets the item's `toString()`; `android.R.layout.simple_list_item_1` and the other framework row ids become the framework's own 64 dp text row, because they have no file in the APK. |
| The rows | The list measures each row at its own width with an unspecified height (so a row that says `match_parent` fills the width and is as tall as its content), stacks them with the divider height, scrolls them by its offset, and asks `getView` again whenever `notifyDataSetChanged` says the data changed. |
| Input | A drag over the list scrolls it; a tap that does not move runs the app's `OnItemClickListener` with that row's position; the D-pad's up and down scroll the list when nothing else handled the key. |
| An app's own adapter | Its subclass is ordinary interpreted Java, so `getCount`/`getView` run through the DEX interpreter. A row it inflates or builds in code reaches the same tree and draw pass. |

**Measured on the host** (`tests/smoke/listview_test.c`, a new section of
`run-smoke.sh`, `28` checks): a real `ArrayAdapter` over a `java.util.List`
inside a `ListView` builds three rows carrying `item0`…`item2`; `getCount` and
`getItemAtPosition` answer from the adapter; `performItemClick` and a real touch
(DOWN and UP at 10,10 through `androidrt_activity_dispatchMotion`) both run the
app's listener with position 1 and 0; a row that holds its own `Button` keeps
the tap (the list leaves the DOWN and UP alone and runs no item click); `add` +
`notifyDataSetChanged` makes a fourth row; `insert(object, 0)` puts the object
at index 0; `setSelection(10)` called before the first layout still lands; a
DOWN/MOVE/UP drag scrolls the list without pressing a row; an adapter class
written in C — the shape an app's own subclass has, since the runtime calls it
the same way and an app's methods are interpreted Java — is asked for its two
rows and answers `custom 0`/`custom 1`; and a 20-item list scrolled with
`smoothScrollToPosition(10)` reports its first visible position above zero. The
runtime compiles with `-Wall -Wextra` at `-O0` and `-O2` with no diagnostic.
The existing packs still pass: `jniservices_test` `318 passed` and
`framedelta_test` `21 canvas frame checks, 0 failed`.

**Remaining risk, written down rather than hidden:**

* **No recycling.** Every item's view is built once and kept (at most 1,000
  rows), so a very long list costs the memory of all its rows. Android builds
  only the visible ones.
* **A partly visible row is not drawn.** The native fill path has no clip
  stack, so a row is drawn whole or not at all; the first and last visible row
  can be a few pixels shorter than Android's clipped one.
* **No header or footer rows** (`addHeaderView`/`addFooterView` are phantoms and
  are reported as unimplemented), no divider line (its height is still
  honoured), no long-press timer, and no `Filter`.
* **A `Spinner` and a `GridView` keep the adapter answers but are not laid
  out**: only `ListView`'s rows are drawn this round.
* **An activity that overrides `dispatchTouchEvent` sees the touch first**, as
  Android delivers it; the list's own drag/tap path runs only when the activity
  leaves the event to the window.
* **A clickable child in a row keeps the whole gesture.** Its tap works, but a
  drag that starts on that button does not scroll the list: Android's
  interception would take the gesture back after the touch slop, and this
  runtime does not send the child a CANCEL to do the same.
* **The D-pad scrolls a list only when it is on screen** (inside the window's
  content view); a list in a closed drawer is not scrolled by it.
* **A list and its rows live for the run.** The state retains its ListView and
  rows so a released screen cannot leave a stale pointer, which costs one
  ListView object per screen that ever showed a list.
* **Not measured on the handheld**: the rows, the scroll and the tap were
  checked with this host's own calls, and (round thirty-five) with a real APK
  the compiler built. The first device trial is still the one that matters.

## Round thirty-five: the list proof moved to a real app (2026-12-14)

Round thirty-four's adapter was exercised by a class written in C, so every
member the runtime called was spelled the runtime's way. That hid a defect a
real app cannot: an `AdapterView.OnItemClickListener` in Java declares
`onItemClick`, and the runtime called `onClick`, so **a Java list app's row tap
did nothing** while the C test passed. This round puts an ordinary Android app
in front of the path — `tests/smoke/javac/listapp/`, compiled by javac and dx
against a real `android.jar`, its resources compiled by aapt2 — and keeps it
in `run-smoke.sh` (`javac_list_test.c`, section 0b5).

**The fixture.** `MainActivity` inflates `res/layout/main.xml` (a title and a
`ListView` 160dp tall), makes a `RowAdapter` and sets the item listener.
`RowAdapter extends BaseAdapter`: `getCount` returns 12 items and `getView`
returns `res/layout/row.xml` inflated with the ListView as its parent, gives
its TextView the item's text and its Button a click listener. The manifest's
activity theme is `@style/AppTheme`, which inherits `android:Theme.Holo.Light`,
so the row's TextView, which sets no colour, takes the theme's black
`textColorPrimary` on the theme's page (`0xFFF3F3F3`, the runtime's
`Theme.Holo.Light` window background). Nothing in the path is a C stand-in.

**Measured on the host (`34` checks, all passing):**

* the launcher resolves out of the binary manifest, `RowAdapter.getCount` and
  `getView` are the app's methods in `classes.dex`, and the interpreter ran
  `getView` exactly 12 times for 12 rows;
* the first two rows read `alpha` and `bravo`, the first row's TextView has the
  theme's colour `0xFF000000`, the row's `match_parent` width is 320 and its
  200dp TextView puts the Button at x=200, and the ListView's `160dp` from the
  XML applied;
* on the 320x480 surface: the theme's light page colour covers more than a
  quarter of the pixels, the inflated rows' `#FFF0F0F0` background is present,
  and black glyph pixels are inside the list's rectangle — the rows are drawn,
  not only built;
* a real touch on row 1 runs the app's `onItemClick` with position 1; a real
  touch on the Button inside row 0 runs the adapter's own `OnClickListener`
  and does not also press the row;
* a real DOWN/MOVE/UP drag scrolls the list and does not press a row; a D-pad
  key (injected as `AINPUT_SOURCE_GAMEPAD`, the handheld's source) scrolls it
  when the activity does not handle the key;
* a second frame draws after the interactions.

**Fixed because of it** (`player/androidrt/src/jnibase.c`):

* `ListView` called `onClick` on its `OnItemClickListener`; every Java
  listener implements `onItemClick`. The call now names the interface's own
  method. `listview_test.c`'s C listener was renamed to the real spelling, so
  the C test proves the same path rather than a private one.
* `View.getLeft()/getTop()/getRight()/getBottom()` answered page coordinates,
  not Android's parent-relative ones (the layout pass stores page coordinates
  for the draw pass). The four getters now subtract the parent's origin, so an
  app that offsets one view from another's `getTop()` lands where Android puts
  it. The fixture uses Android's maths and asserts the row's internal
  placement (Button at x=200) directly.

**Still open, measured or seen on this host:**

* The D-pad reaches the list only when the content view's `dispatchKeyEvent`
  leaves the key unhandled; a root view that consumes D-pad keys keeps the
  list from scrolling. The fixture's plain `LinearLayout` does not exercise
  that case.
* No recycling, no header/footer rows, no divider line, no long-press, and
  `Spinner`/`GridView` are not laid out yet (round thirty-four).
* No handheld run: the proof is a real APK on the host, not the device.

## Round thirty-six: a modern Kotlin/Compose app reaches its first frame (2026-12-15)

Mission: "improve Android of JukaHub. Make sure any android can be launched".
Round thirty-five proved a real Java app draws its list. This round launched a
modern Android app — **Phony v2.7** (`com.upnp.fakeCall`, minSdk 23, targetSdk
36, 26,280 classes across 4 DEX files, Kotlin 2 with Jetpack Compose and
androidx activity/lifecycle) — and closed the three type-model gaps that
stopped it before any screen:

* **Array covariance.** Kotlin 2's enum `<clinit>` casts its own `State[]` to
  `Enum[]` before handing it to `EnumEntriesKt.enumEntries`. `jnienv.c`
  `isSubclassLocked` knew only that every reference array is an `Object[]`,
  `Cloneable` and `Serializable`, so the cast failed with
  `ClassCastException: [Ljava/lang/Enum;` during
  `androidx.lifecycle.Lifecycle$State.<clinit>` and the activity never started.
  Now `T[]` is assignable to `U[]` when `T` is a subtype of `U`, at any
  dimension depth; primitive arrays stay exact (`int[]` is still not an
  `Object[]`), and unrelated reference arrays stay refused.
* **The window's content frame.** `jnibase.c` `decorBuild` always instantiated
  `androidx.appcompat.widget.ContentFrameLayout`. In a Java-tier run an
  unknown class becomes a phantom under `java.lang.Object`, so for an app that
  does not bundle AppCompat the `(ViewGroup) findViewById(android.R.id.content)`
  in `androidx/activity/compose/ComponentActivityKt.setContent` failed with
  `ClassCastException: android/view/ViewGroup`. The frame is now checked with
  `apak_jniIsInstance(g_contentParent, "android/view/ViewGroup")` and falls
  back to the `FrameLayout` stand-in when it is a phantom, as the comment
  already intended.
* **`Parcelable.ClassLoaderCreator` extends `Parcelable.Creator`.** The compose
  runtime's `ParcelableSnapshotMutableState$Companion$CREATOR$1` implements the
  former and its `<clinit>` casts it to the latter; neither interface nor their
  relation was in the runtime's class table, so `ClassCastException:
  android/os/Parcelable$Creator` stopped `ParcelableSnapshotMutableState`.
  Both names and the relation are now registered in `jnibase.c` (`kBase` and
  `kBaseIfaces`).

**The five unimplemented members Phony logged.** After the three fixes above
Phony drew, but its launch log still listed 5 runtime members that answered
defaults. All five are now real members in `jnibase.c`:

* `android/view/WindowInsetsController.setSystemBarsAppearance(int, int)` (and
  `getSystemBarsAppearance()`): the class is registered with a method table;
  the mask/appearance bits are stored per run and read back. The runtime paints
  no system bars over the app, so the stored bits are the observable state.
* `android/view/WindowManager$LayoutParams.layoutInDisplayCutoutMode`: the
  class is registered with Android's LayoutParams fields (width, height, x, y,
  margins, flags, softInputMode, gravity, alpha, orientation, cutout mode, …);
  the cutout mode reads as Android's default 0 and stores what edge-to-edge
  writes (`LAYOUT_IN_DISPLAY_CUTOUT_MODE_ALWAYS` = 3). The handheld panel has no
  cutout, so the stored field is the whole effect.
* `ViewGroup.setClipChildren(boolean)` / `setClipToPadding(boolean)` with their
  getters: registered on `android/view/ViewGroup`, defaulting to true as on
  Android, and stored per view. The runtime's own draw pass already paints
  each view inside its own bounds without clipping children to the parent, so
  `clipChildren=false` / `clipToPadding=false` (what ComposeView sets) matches
  the engine; the flags do not yet switch clipping on for a parent that leaves
  the defaults.
* `View.isAttachedToWindow()`: registered on `android/view/View`; walks the
  recorded parent chain (`ViewExtra.parent`, set by `addView`/`addChildView`)
  and answers true when the view reaches the window decor or its content frame.
  A view built in code is false until added; the activity's content view is
  true after `setContentView`.

**Measured on the host:** with `tmp/loader` rebuilt from these sources, Phony
v2.7 ran `MainActivity.onCreate`, set its content view
(`androidx/compose/ui/platform/ComposeView`), drew **343 frames at 1280×720**,
exited 0 and reported **`0 unknown classes, 0 APK classes without
implementation, 0 unimplemented members (0 called)`** — before the fixes it
exited 1 with one of the three `ClassCastException`s above, and before this
round's five members it logged 5 unimplemented members. Regression: Privacy
Friendly Sudoku 3.2.6 drew 343 frames, Privacy Friendly Notes 2.2.2 drew 346,
Simple Mobile Tools Flashlight 5.10.1 drew 348, all exit 0 and with clean
reports for Sudoku and Notes. `typeassign_test` adds and passes 16 array checks
(`String[]` is a `CharSequence[]`, `Integer[]` is a `Number[]`, `int[]` is not
an `Object[]`, `String[][]` is a `CharSequence[][]`, and the negative cases);
`layoutinflate_test` adds and passes 13 checks for the five members (clip
defaults and setters, attachment before/after `setContentView`,
`WindowInsetsController` appearance store/clear, cutout-mode field default and
write); `run-smoke.sh` asserts them by name (12 new expectations). The full
host suite passes: **1054 passed, 0 failed, 0 skipped**, 1 optional fixture
absent (Meritous APK).

**Still open:**

* No handheld run: the proof is the host loader, not a Smart Pro.
* The frame count proves the window loop drew, not that every Compose pixel is
  right; Compose still renders through the same Java View tree and software
  framebuffer.
* `clipChildren`/`clipToPadding` are stored and answered but the draw pass does
  not yet clip children when they stay true; only the off state Compose uses
  matches current drawing.
* Flashlight's startup still logs 4 unimplemented members in Kotlin reflection
  error handling (`Class.isAssignableFrom`, `Class.getConstructors`,
  `Arrays.copyOfRange`, `NullPointerException.setStackTrace`) after an
  exception; the app still draws and exits 0. They are outside this round's
  five.
* Other unknown library classes still become phantom `Object`s; only the
  content frame is protected by an instance check so far. A cast of some other
  unknown AppCompat/Material class to `View` or `ViewGroup` can still fail.

## Round thirty-seven: Flashlight and ffupdater draw their windows cleanly (2026-12-15)

Round thirty-seven closes the launch gaps that Flashlight and ffupdater hit on
the host loader, so both now reach their UI and draw frames. The runtime grew
real members in `player/androidrt/src/jnibase.c`, `jnienv.c`, `jni.h` and
`dexvm.c`:

* **Reflection and boxing.** `Field.get` on a static primitive field boxes its
  value (an `int` field returns a real `Integer`), `Class.getConstructors` and
  `Class.getDeclaredConstructors` list real `Constructor` objects with
  parameter types, modifiers and declaring class, `Class.getDeclaredConstructor`
  finds a constructor by parameter classes, `Class.getAnnotation` returns null,
  and reflection `Method.invoke` on a static runtime method now resolves through
  the new `apak_jniCallStaticMethod`. `Class.isAssignableFrom` follows the real
  superclass chain.
* **Threads, coroutines and timers.** `Thread.getUncaughtExceptionHandler`
  answers the default handler object, `Thread.setUncaughtExceptionHandler` is a
  real member, `ThreadLocal.get` calls `initialValue` on first read,
  `LockSupport.parkNanos` sleeps (capped at 20 ms), `Throwable.initCause`
  returns the receiver, and `java/util/concurrent/CancellationException` exists.
  `ValueAnimator.ofFloat` builds a real animator with update listeners that
  `start()` calls; `ValueAnimator` getters answer its value and fraction.
* **Framework resources and services.** `ShapeDrawable` has a real `mPaint`
  field and `getPaint`, `Resources.getInteger(int)` reads the table,
  `ColorStateList` stores its colours (`valueOf`, `getDefaultColor`,
  `getColorForState`, `TypedArray.getColorStateList`), interpolators exist
  (`DecelerateInterpolator`, `AccelerateDecelerateInterpolator`,
  `LinearInterpolator`, `AnimationUtils.loadInterpolator`), `Charset.forName`,
  `defaultCharset`, `isSupported` and `String.getBytes(Charset)` work,
  `ServiceLoader.load` parses `META-INF/services/<name>` from the APK and
  instantiates provider classes, `PackageManager$PackageInfoFlags` exists,
  `getPackageInfo(String, PackageInfoFlags)` accepts it, `getSystemService("alarm")`
  answers a real `AlarmManager` whose schedule/cancel calls are no-ops, `getSystemService("notification")`
  answers a real `NotificationManager` whose channel/notify calls are no-ops, and
  `android/graphics/drawable/LayerDrawable` is registered as a `Drawable`.
  `View` gained `setKeyboardNavigationCluster`, `bringToFront`, `offsetTopAndBottom`,
  `offsetLeftAndRight` and `ViewGroup.setChildrenDrawingOrderEnabled`; `Unsafe`
  answers `arrayBaseOffset` and `arrayIndexScale`; `AtomicLongFieldUpdater` and
  `AtomicIntegerFieldUpdater` answer `incrementAndGet`/`decrementAndGet`/
  `getAndSet`/`add`; `StrictMode` and its `VmPolicy.Builder` exist.
* **Application start.** `apak_jniApplication` builds the manifest Application
  class, and `apak_jniApplicationStart` runs its `onCreate` before the first
  activity's `onCreate` (called from `apak_dexvmStartActivity`). This is what
  lets ffupdater's `FFUpdater` set up its preferences before `MainActivity`
  reads them.

Host loader runs after this round (no `setarch`): Flashlight exits 0, draws 322
frames at 1280x720, reports **0 unknown classes, 0 unimplemented members**; its
remaining non-fatal log line is a `ClassCastException` naming `LayerDrawable`
in one activity step, after which the view tree still draws. ffupdater exits 0,
draws 322 frames, reports **0 unknown classes**; it still logs 3 unimplemented
members (1 called: `Runtime.exec([Ljava/lang/String;)Ljava/lang/Process;` from
its crash log reader) and non-fatal exceptions (its `Application.onCreate`
`IndexOutOfBoundsException: Index -2 out of bounds for length 5` from okio
`Options$Companion.of`, and a `NullPointerException` in `LogReader.readLogs`),
but it reaches and draws `MainActivity`.

Tests: `player/androidrt/tests/smoke/layoutinflate_test.c` adds section 12 with
24 checks (reflection, boxing, constructors, `Long.getLong`, `ThreadLocal`,
`ValueAnimator`, `Charset`, `ServiceLoader`, `PackageInfoFlags`, `ShapeDrawable`,
`AlarmManager`, `LayerDrawable`, thread uncaught handler, `CancellationException`,
`LockSupport`, `Activity.getApplication`); `run-smoke.sh` asserts all of them by
name (24 new expectations).

**Still open:**

* No handheld run: the proof is the host loader, not a device.
* ffupdater's application-`onCreate` okio `Options` exception and its crash log
  reader's missing `Runtime.exec` are not fixed; they are non-fatal for launch.
* Flashlight still logs one non-fatal `LayerDrawable` cast exception; its UI
  draws and the process exits 0.
* Unknown library classes still become phantom objects; casts to a missing
  framework subclass can still fail as in Flashlight.

## Round thirty-eight: a wider real-APK corpus draws its first frames (2026-12-15)

This round widens the host-loader proof beyond Flashlight and ffupdater. Seven
more real APKs reach a drawn first frame and exit 0 through the loader:

| APK | Result | Notes |
|---|---|---|
| `com.github.muellerma.coffee` 47 | exit 0, 326 frames | 0 unknown classes; 23 unimplemented members (14 called), all non-fatal |
| `org.billthefarmer.editor` 198 | exit 0, 339 frames | 0 unknown classes; 2 unimplemented members |
| `com.termux` 1002 | exit 0, 334 frames | 0 unknown classes; 69 unimplemented members (18 called); one non-fatal `SoundPool.load` NPE |
| `com.stoutner.privacybrowser.standard` 81 | exit 0, 337 frames | 0 unknown classes; 2 unimplemented members (1 called) |
| `org.fdroid.fdroid` 2000053 | exit 0, 324 frames | 0 unknown classes; 39 unimplemented members (33 called); non-fatal Ktor plugin exception in `Application.onCreate` |
| `org.billthefarmer.notes` | exit 0, frame drawn (smoke) | existing corpus app |
| `sudoku` | exit 0, frame drawn (smoke) | existing corpus app |

Round thirty-eight fixes, each driven by a real APK failure:

* **Lifecycle and providers.** `APAK_DEX_LIFECYCLE_POST_CREATE` delivers
  `onPostCreate(Bundle)` between `onStart` and `onResume`. AppCompat apps
  (Privacy Browser) install their content view there; without it they drew
  nothing. Manifest `<provider>` classes with app code now run `onCreate()Z`
  before the first activity, via `startContentProviders`, so Material Files'
  `AppProvider` initialises `AppGlobals`; framework and androidx providers are
  skipped. `android/content/ContentProvider` now has `getContext()` and
  `getCallingPackage()`.
* **DEX interpreter correctness.** `move-object/from16` now writes its real
  4-bit destination (`R(u0 >> 8)`), not `R(A)`; `move` keeps all 64 bits;
  `lit8` destinations use 8 bits; 2-D array clone resolves the element class;
  `Properties` keeps its C hash-map payload consistent; `Method.invoke` boxes
  primitive returns; `Arrays.copyOf(Object[],int)` keeps the runtime component
  class. These fixed crashes in Files, Termux and reflection paths.
* **Java and framework members.** `Class.cast` returns its argument;
  `File.separator`, `File.pathSeparator`, `separatorChar` and
  `pathSeparatorChar` exist; `Locale.ROOT`/`ENGLISH`/`US` exist and
  `String.toLowerCase(Locale)`/`toUpperCase(Locale)` work; `TreeMap` reuses the
  map implementation; `ArrayList.ensureCapacity` and `Log.isLoggable` exist;
  `StandardCharsets.UTF_8`/`ISO_8859_1`/`US_ASCII` exist;
  `LockSupport.parkNanos(Object,long)` sleeps; `String.getChars` copies its
  range; `TimeUnit.convert(long,TimeUnit)` reads the target unit from
  argument 1 (it previously read the long as a pointer and crashed);
  `Context.getThemeResId`/`Activity.getThemeResId` answer the theme resource;
  `AccessibilityManager`, `PackageManager.query*` empty lists, `bindService`
  returning true, `AlarmManager` and `NotificationManager` stubs exist.

Known limitations at the end of round thirty-eight (the Tasks and Material
Files failures below are resolved in round thirty-nine):

* `org.tasks` and `me.zhanghai.android.files` then failed before the first
  frame; round thirty-nine below records their fixes and exit-0 results.
* Unimplemented members and unknown classes remain non-fatal on the launch
  path: the runtime logs them and returns a safe default, so an app fails only
  when its own code throws an exception.

Tests: `layoutinflate_test.c` adds 12 checks in the corpus-fix section
(`Class.cast`, `File` separators and `separatorChar`, `Locale.ROOT` and
`String.toLowerCase(Locale)`, `TreeMap`, `ArrayList.ensureCapacity`,
`Log.isLoggable`, `StandardCharsets.UTF_8`, `LockSupport.parkNanos(Object,long)`,
`String.getChars`, `TimeUnit.convert` argument order). The full smoke suite
passes with these checks included.

**Still open:**

* No handheld run: all results are from the host loader, not a device.
* Tasks and Material Files did not draw a frame in round thirty-eight; both
  draw frames and exit 0 in round thirty-nine below.
* Non-fatal exceptions in Coffee's Material button theme, Termux's
  `SoundPool.load`, F-Droid's Ktor plugin setup and Privacy Browser's
  `modCount` field are logged, but each app still reaches its UI and exits 0.

## Round thirty-nine: Tasks and Material Files draw their first frames (2026-12-15)

Round thirty-nine closes the two remaining corpus failures: both
`org.tasks_151414` and `me.zhanghai.android.files_40` now draw a first frame
through the host loader and exit 0.

### Final host-loader corpus

Every corpus app recorded below drew a first frame and exited 0 on the host
loader. No handheld run was made.

| APK | Host-loader result | Remaining non-fatal limitations |
|---|---|---|
| Phony v2.7 (`com.upnp.fakeCall`) | exit 0, 343 frames at 1280x720 | 0 unknown classes; 0 unimplemented members; Compose renders through the Java View tree and software framebuffer |
| Simple Mobile Tools Flashlight 5.10.1 | exit 0, 322 frames at 1280x720 | 0 unknown classes; 0 unimplemented members; one `ClassCastException` naming `LayerDrawable` in an activity step |
| ffupdater | exit 0, 322 frames at 1280x720 | 0 unknown classes; 3 unimplemented members (1 called: `Runtime.exec(String[])`); okio `Options` index -2 exception in `Application.onCreate`; `LogReader.readLogs` NPE |
| `com.github.muellerma.coffee` 47 | exit 0, 326 frames | 0 unknown classes; 23 unimplemented members (14 called); non-fatal Material button theme exception |
| `org.billthefarmer.editor` 198 | exit 0, 339 frames | 0 unknown classes; 2 unimplemented members |
| `com.termux` 1002 | exit 0, 334 frames | 0 unknown classes; 69 unimplemented members (18 called); non-fatal `SoundPool.load` NPE |
| `com.stoutner.privacybrowser.standard` 81 | exit 0, 337 frames | 0 unknown classes; 2 unimplemented members (1 called); non-fatal `modCount` field log |
| `org.fdroid.fdroid` 2000053 | exit 0, 324 frames | 0 unknown classes; 39 unimplemented members (33 called); non-fatal Ktor plugin exception in `Application.onCreate` |
| `org.billthefarmer.notes` | exit 0, frame drawn in smoke | existing corpus app; no remaining non-fatal limitation recorded |
| `sudoku` | exit 0, frame drawn in smoke | existing corpus app; no remaining non-fatal limitation recorded |
| `org.tasks_151414` | exit 0, 452 frames at 1280x720 | 0 unknown classes; 19 unimplemented members (15 called); draws its view tree after the DataStore/Preferences fixes |
| `me.zhanghai.android.files_40` | exit 0, 449 frames at 1280x720 | 0 unknown classes; 60 unimplemented members (52 called); non-fatal `ViewGroupOverlay.add` NPE in `rr0.<init>`; non-fatal BouncyCastle `EC$Mappings` setup error |
| `org.fdroid.basic_2000053` | exit 0, 187 frames at 1280x720 | 0 unknown classes; Compose renders through the Java View tree; non-fatal Ktor plugin exception in `Application.onCreate` |
| `de.baumann.browser_162` | exit 0, 182 frames at 1280x720 | 0 unknown classes; non-fatal WebView boundary NPE and `Drawable.draw` NPE inside `j7.onDraw` |

Round thirty-nine fixes, each driven by a real APK failure:

* **Resource table names and identifiers.** `apkres.c`/`apkres.h` gained
  `apak_resNameParts` (package, type, entry) and `Resources` now implements
  `getResourceName` (`package:type/entry`), `getResourceEntryName`,
  `getResourceTypeName` and `getResourcePackageName`. `Resources.getIdentifier`
  parses the full `package:type/entry` form when type/package arguments are
  null, so Material Files resolves its theme style id instead of inventing one.
  `Resources.getString`/`getText` early returns now actually return, so real
  resource strings reach the app instead of `resource_<id>`.
* **Theme colors and ColorStateList.** `apak_resValue` follows references to
  framework colors (such as `0x0106000b`) to a neutral fallback color instead
  of failing the whole style lookup; `TypedArray.getColor` and
  `getColorStateList` return the resolved color/ColorStateList. This removed
  the `MaterialColors` NullPointerException during `FileListActivity.onCreate`.
* **Unsafe arrays and reflection.** `sun.misc.Unsafe` recognizes array element
  offsets (`arrayBaseOffset` 16 plus `arrayIndexScale`) for object, int and
  long arrays, with volatile reads/writes and CAS; this fixed the infinite loop
  in `j$/util/concurrent/ConcurrentHashMap.putVal` during provider setup.
  `Class.getEnumConstants` returns the enum's synthetic constants array or
  gathers a framework enum's static constants (`TextUtils$TruncateAt`).
  `Class.getModifiers` answers PUBLIC|STATIC so androidx `FragmentFactory` can
  recreate `FileListFragment`. `java.lang.InternalError` is registered.
* **Java and framework runtime members.** Added `java.net.URI` (create,
  constructors, scheme/path/host/port/authority/query/fragment/scheme-specific
  part, resolve, normalize, equals/hashCode), `java.util.UUID` (randomUUID,
  fromString, constructors, toString, bits, equals/hashCode/compareTo),
  `System.loadLibrary("hiddenapi")` as a host-optional no-op instead of an
  `UnsatisfiedLinkError`, and `ViewGroup.addView(child,index)` /
  `addView(child,width,height)` so an int argument is never read as a
  LayoutParams pointer (that invalid pointer crashed Material Files after its
  content view was set).

Tests: `layoutinflate_test.c` adds section 13 (30 checks) covering optional
`hiddenapi`, `InternalError`, resource `getString` and names, full-form
`getIdentifier`, `Class.getModifiers`, `getEnumConstants` for `TimeUnit` and
`TruncateAt`, Unsafe array object/int/long operations, `URI`, `UUID`,
`TypedArray.getColor`/`getColorStateList` for a fixture style and a framework
color reference, theme `obtainStyledAttributes`, and `addView(child,index)`.
`fixture_apk.h` adds a `style/Theme` bag with a fixture color reference and a
framework color reference, and `run-smoke.sh` asserts every new check by name.
The full smoke suite passes: **1105 passed, 0 failed, 0 skipped, 1 optional
fixture absent**.

**Still open:**

* No handheld run: all results are from the host loader, not a device.
* Material Files no longer logs the `ViewGroupOverlay.add` NPE or the
  BouncyCastle `EC$Mappings` setup error. Its remaining non-fatal errors are an
  `InetAddress.getAddress` NPE in a ContentProvider and view-constructor NPEs.
* Unimplemented members remain non-fatal: Material Files logs 60
  unimplemented members (52 called) while still drawing and exiting 0.

## Round forty: verified 18-app AndroidRT corpus (2026-12-16)

The host loader ran the 20-APK corpus from `tmp/app-corpus` (6 s per app, WSL
Linux x86_64, no handheld run). One reproducible run of
`sh player/androidrt/tests/smoke/manual/run-app-corpus.sh` produced:

| App | Version / APK | Host-loader result |
|---|---|---|
| AntennaPod | 3.13.0 (3130095) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Termux | 0.118.3 (1002) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Gallery | 6.18.1 (F-Droid 207) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple File Manager Pro | 6.16.1 (136) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Calendar Pro | 6.23.1 (240) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Notes Pro | 6.17.0 (114) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Flashlight | 5.10.1 (66) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Calculator | 5.12.0 (61) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Clock | 5.11.2 (42) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Keyboard | 5.4.9 (24) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| K-9 Mail | 26.0 (39048) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| SmartTube | 32.97 stable arm64-v8a | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| VLC | 3.7.2 (13070208) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Aegis | 3.4.3 (82) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Contacts Pro | 6.22.7 (107) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Simple Music Player | 5.18.3 (119) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| AnkiDroid | 2.25.3 (225033004) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| NewPipe | 0.29.3 (1017) | exit 0, frame 2764816 bytes, draw yes, content view yes, uncaught 0 |
| Organic Maps | 2026.12.02 (26120205) | blocked: exit 1, no frame, `UnsatisfiedLinkError: organicmaps` |
| LibreTorrent | 4.1.1 (9000354) | blocked: exit 1, no frame, libtorrent4j native JNI missing |
| Simple Video Player | no APK found | not available from SimpleMobileTools, F-Droid or the project's GitHub releases |

A frame is 1280x720 at 2764816 bytes. "Uncaught" counts
`thread reported an uncaught exception` and static-initialiser failures in the
log; caught boundary exceptions (`[androidrt][jni] exception in ...`) are not
counted. All 18 expected apps printed `View tree is drawing` and
`set its content view`.

### Round forty fixes

Earlier Round forty fixes from the first corpus pass are kept:

* **Scheduled work and Handler posting.** Scheduled thread pools, scheduled
  executors and `ExecutorService` submit/execute post through the Handler loop;
  `FutureTask`, `Message.obtain(Handler, Runnable)`, `Message.setAsynchronous`,
  `AtomicReference`/`AtomicInteger`/`AtomicLong.lazySet`, `ViewTreeObserver`
  pre-draw listeners, `Collections.synchronizedCollection` and
  `Collections.list` are implemented.
* **Storage, strings and regex.** `String.matches`,
  `String.lastIndexOf(String,int)`, `BufferedReader.read(char[])`,
  `InputStreamReader(InputStream, Charset)`,
  `SimpleDateFormat.toLocalizedPattern`, `TextUtils.isEmpty`,
  `getExternalFilesDirs`, `Integer.toString(int,int)` and `String.getBytes`
  variants.
* **Framework APIs.** `ActivityManager` service/process queries,
  `Thread.getStackTrace`, `DisplayMetrics.setTo`, `Activity.getSplashScreen`
  + `SplashScreen`, socket/SSL factory and trust-manager stubs, `EnumMap`,
  `ArrayBlockingQueue`, `Arrays.sort(Object[], Comparator)`,
  `Uri.withAppendedPath`, `Intent.setClassName`/`setDataAndType`, `Os.setenv`,
  `System.lineSeparator`, `Log.getStackTraceString`, application lifecycle
  callbacks, `WindowInsetsController`, `WindowInsets$Type.systemBars`,
  `ValueAnimator.ofInt`, `PathInterpolator`, `Matcher` bounds, and menu XML
  inflation through `Menu.add()`.

New fixes made to finish K-9 Mail and keep the corpus green:

* **NIO file system provider.** `jnibase.c` implements the platform
  `java/nio/file/spi/FileSystemProvider` (`getFileSystem`, `getScheme`,
  `readAttributes`, `getFileAttributeView`, `move`, `copy`, `delete`,
  `deleteIfExists`, `createDirectory`, `newInputStream`, `newOutputStream`,
  `newByteChannel`, `readSymbolicLink`). `FileSystem.provider()` returns this
  provider and `FileSystems.getDefault()` / `Path.getFileSystem()` create a
  platform `FileSystem`. This removed the K-9 static-initialiser NPE in
  `j$/adapter/b` / `j$/nio/file/i`.
* **Threading and atomic state.** `ThreadLocal` slots are keyed by
  (pthread, ThreadLocal object) with 128 slots; `Thread.currentThread()` returns
  the worker's Java Thread object; `Unsafe` and field-updater atomic/CAS
  operations use the same recursive runtime lock as field access;
  `monitor-enter` and `monitor-exit` call the runtime's recursive monitor
  mutex instead of doing nothing. Uncaught exceptions are logged with their
  cause chain.
* **Lock interfaces (Simple Notes).** `java/util/concurrent/locks/Lock` and
  `Condition` are registered, and `ReentrantLock` extends `Lock` with
  lock/unlock/tryLock/newCondition methods. This fixed the
  `ClassCastException: java/util/concurrent/locks/Lock` in Simple Notes.
* **Drawable payload safety (AnkiDroid).** `ImageView.setImageDrawable` now
  checks the drawable class before casting its payload: a `Bitmap` payload is
  read as `BmpState`, a `VectorDrawable` payload as `VecState`, and a
  `BitmapDrawable` payload as a Bitmap object. It no longer reads `BmpState`
  fields as a bitmap pointer (the `0x100000001` signal 11 crash).
* **Cleanup.** Temporary debug logging (`ANDROIDPAK_MAP_DEBUG`,
  `ANDROIDPAK_FIELD_DEBUG`, `hmapAttrDebug`) was removed. The corpus runner is
  `player/androidrt/tests/smoke/manual/run-app-corpus.sh`.

### Blockers and missing apps

* **Organic Maps:** the APK bundles `lib/arm64-v8a/liborganicmaps.so`
  (16,581,144 bytes), `lib/armeabi-v7a/liborganicmaps.so` (11,666,416 bytes),
  `lib/x86/liborganicmaps.so` (18,066,348 bytes) and
  `lib/x86_64/liborganicmaps.so` (17,446,144 bytes). The host loader logs
  `System.loadLibrary("organicmaps"): library
  ".../stage/app.organicmaps_26120205/lib/liborganicmaps.so" not found` and
  `UnsatisfiedLinkError: organicmaps` in the `OrganicMaps` static initialiser.
  Organic Maps needs its native `liborganicmaps.so` loaded and bound; the host
  loader does not provide that native library load.
* **LibreTorrent:** the APK bundles `lib/x86_64/libtorrent4j.so`
  (17,183,928 bytes), but the host loader has no JNI binding for the
  `org/libtorrent4j/swig/libtorrent_jni` native methods. They return 0, so the
  `Alerts` / `AlertType` static initialisers fail with
  `ArrayIndexOutOfBoundsException: array write past the end` and
  `TorrentSessionImpl` then fails with `NoClassDefFoundError: AlertType`.
  LibreTorrent needs native libtorrent4j JNI support.
* **Simple Video Player:** no SimpleMobileTools app or APK exists. F-Droid's
  package API returned 404 for `com.simplemobiletools.video`,
  `com.simplemobiletools.video.pro`, `com.simplemobiletools.videoplayer` and
  `com.simplemobiletools.videoplayer.pro`; the F-Droid search for "simple video
  player" returned only the unrelated `com.brouken.player`; the F-Droid archive
  index has no SimpleMobileTools video package; and the SimpleMobileTools GitHub
  organisation lists 22 repositories with no video player. Same-name third-party
  items (`com.tech.simplevideoplayer` on Aptoide and the browser app at
  simplevideoplayer.com) are unrelated and were not tested.

### Reproduce

From the repository root in WSL:

```
sh player/androidrt/tests/smoke/manual/run-app-corpus.sh
```

The script uses `tmp/app-corpus/run.sh` and its APK set, runs each app for 6 s
(`SECS=6`), and writes logs to `tmp/app-corpus/logs/` and frames to
`tmp/app-corpus/frames/`. It exits 0 only when all 18 expected apps pass.

**Still open:**

* No handheld run: all results are from the WSL host loader.
* Organic Maps and LibreTorrent remain blocked on the native libraries above.
* Simple Video Player has no SimpleMobileTools APK to test.

## Round forty-one: wider game startup fixes (2026-12-19)

* **Split SDL2 APKs find their `SDL_main` library.** Some SDL2 games keep
  SDL's Java glue in `libSDL2.so` and the game entry in a smaller library such
  as `libmain.so`. AndroidPak can hand the runtime the largest library
  (`libSDL2.so`), which exports no `SDL_main`; `nativeRunMain` then failed with
  "Couldn't find function main". `runner.c` now checks whether the chosen SDL
  library exports `SDL_main` and, if not, loads the staged library that does
  and has its NEEDED list load the glue. Verified with Aerofoil 1.1.2
  (`Aerofoil-1.1.2-android.apk`) under the cross-built arm64 runtime and
  `qemu-aarch64` with mock EGL/GLES, passing `ANDROIDPAK_MAINLIB=lib/arm64-v8a/libSDL2.so`:
  it loaded `libmain.so`, drew 8,664 swaps, and exited 0. No handheld run.
* **Zlib can be pointed at an explicit host library.** `bionicld.c` reads
  `ANDROIDPAK_Z_LIB` for the virtual `libz.so`, useful when the host has an
  unversioned or separate zlib. Verified by building arm64 zlib for the WSL
  harness: Luanti 5.18 started with the override, presented 397 swaps in 10 s
  and exited cleanly on SIGTERM. No handheld run.
* **Java activity framework shims for game engines.** `jnibase.c` now returns
  real framework service objects for `storage` (`android.os.storage.StorageManager`
  with an empty volume list), `sensor`, `clipboard` and `input_method`;
  implements `Settings.Secure.getString`, `Window.peekDecorView`, and the
  `PackageInfo.requestedPermissions` / `ApplicationInfo.metaData` fields;
  `PackageManager.getPackageInfo` fills `applicationInfo`. This moved Godot 4
  (Pocket Broomball 6.1.3) and Godot 3 (Pirate Solitaire 1.3) past their storage
  and sensor exceptions into the Java activity frame loop. At that point Godot
  native GL rendering was not supported: Godot's `GLSurfaceView` renderer
  bridge was not driven. Later, Godot APKs whose library exports GodotLib's
  natives are driven by the native Godot runner (`src/godotrun.c`); the Java
  `GLSurfaceView` bridge for other Godot titles is still not driven.

Checks: arm64 runtime cross-build (`build-tsp.sh`) passed; host loader build
(`build-loader.sh` in WSL) passed. All game runs were on the WSL host with
`qemu-aarch64` and mock GPU libraries; no screen, controls or handheld were
tested.

## Round forty-two: VideoView and the player's video listeners (2026-12-22)

Mission: "Keep improving AndroidRT". Video played through `MediaPlayer` was
being decoded into the full window, but the framework view most apps put on
screen — `android.widget.VideoView` — had no methods at all (a `kObject`
row), and `MediaPlayer`'s `OnPreparedListener`/`OnCompletionListener`/
`OnErrorListener` setters were `obj_noop`, so an app that waited for
`onPrepared` before starting never started. This round closes both.

* **`android.widget.VideoView` is a real class** (`src/jnibase.c`, `kVideoView`).
  It owns one `MediaPlayer` made on first use (an inflated `VideoView` never
  runs a framework constructor), binds the view to the video draw path
  (`APAK_VIEW_VIDEO`, so the decoder's frames go in the view's own rectangle),
  and forwards `setVideoPath`, `setVideoURI` (both prepare the movie), `start`,
  `pause`, `stopPlayback`, `suspend`, `resume`, `seekTo`, `isPlaying`,
  `getDuration`, `getCurrentPosition`, `canPause`, `canSeekForward`,
  `canSeekBackward`, `getBufferPercentage` and the prepared/completion/error/
  info listener setters to that player. The XML inflater binds a
  `<VideoView>` to the video kind too.
* **`MediaPlayer`'s listeners are real.** The five setters keep the app's
  listener (one reference of the player's own, released when replaced or when
  the player dies). `prepare()`/`prepareAsync()` calls
  `onPrepared(this)` once a video is ready or a track is decoded; an
  unreadable source and a video the decoder cannot open call
  `onError(this, what, extra)`, with what = 1 (`MEDIA_ERROR_UNKNOWN`). The
  completion listener is stored but no end-of-stream signal fires it yet.
* **A stream page is a video.** `setDataSource(String)` and
  `setDataSource(Context, Uri)` recognise YouTube watch/shorts/embed/live
  addresses, `youtu.be`, Vimeo, Dailymotion, Twitch videos, Streamable and
  Bilibili (the URI overload used to skip the video check entirely, so a
  URI source always went down the sound path). The extension check now reads
  the last path segment only, so a dot in a host name (`youtube.com/watch?v=…`)
  is not an extension, a `?query` after `.mp4` is ignored, and `3g2` and
  `m3u8` are on the list.
* **Three fall-through bugs in the `MediaPlayer` getters.** `mp_isPlaying`,
  `mp_duration` and `mp_position` set their return value with `RETZ`/`RETI`
  but had no `return`, so the video branch's answer was overwritten by the
  audio branch's: a prepared video reported `getDuration()` = 0 instead of
  Android's "unknown" (-1) and `isPlaying()` = false even while decoding.
  `getCurrentPosition()` on a player with no payload yet dereferenced null.
  Each branch now returns its own answer.
* **Test.** `tests/smoke/videoview_test.c` drives `VideoView` and
  `MediaPlayer` with no runner and no device: 22 checks, including the
  `onPrepared` callback receiving the `VideoView`'s own `MediaPlayer`, a
  YouTube page URL prepared as a video through both `setVideoPath` and
  `setVideoURI`,
  duration -1, `canPause`, `pause`/`stopPlayback` and `release`. It is a
  section of `tests/smoke/run-smoke.sh`.

Checks: the new section passes on the WSL host (`SUCCESS: every VideoView
check passed`, 22 PASS); `run-smoke.sh` parses (`sh -n`). No handheld run and
no real video APK were played; the decoder itself (`tests/smoke/videoplay_test.c`)
is unchanged.

## Round forty-three: MP3 playback and a clean smoke suite (2026-12-23)

Mission: "continue to improve AndroidRT make sure it runs well". Two things:
the one common audio format the mixer did not read, and the two checks the full
smoke suite still failed.

* **MP3 is decoded.** The mixer's sample decoder took RIFF/WAVE and Ogg Vorbis,
  so a title's `.mp3` effect or track was refused ("not a WAV or an Ogg Vorbis
  stream this decoder reads") and played silence. `src/mp3dec.c` (with
  `src/mp3dec.h` over the vendored public-domain/MIT-0 `src/dr_mp3.h`, based on
  minimp3, no stdio) decodes an MP3 byte stream into the same 48 kHz stereo
  signed-16-bit PCM the mixer uses, with the linear resampler `oggvorbis.c`
  uses for 44.1 kHz or mono, capped at the music length. It is the third
  fallback in `apak_wavmixLoadMemory` (WAV → Ogg Vorbis → MP3), so SoundPool
  and MediaPlayer take `.mp3` files the same way they take the other two;
  the "MP3 is not decoded" log line and comments are gone. `mp3dec.c` is in
  every build list: `run-smoke.sh` (every test compile line and `RUNTIME_SRCS`),
  `build-tsp.sh`, `ndk-check.sh` and `tests/store-fixtures/build.sh`.
* **Test.** `tests/smoke/fixture_mp3.h` is a real MP3 stream built with ffmpeg
  (0.5 s of 440 Hz sine, 44,100 Hz, mono, 32 kbps, 19 MPEG-1 Layer III frames,
  no ID3 tag, no Xing header), so the test needs no file at run time.
  `tests/smoke/mp3_test.c` (23 checks) decodes it through `apak_mp3Decode`
  (source rate and channels 44100/1, 26,332 output frames resampled to 48 kHz,
  RMS 2625, mono centred), through `apak_wavmixLoadMemory` (a sample that mixes
  audibly), refuses bytes with no MP3 frame, and plays a `.mp3` file through
  `android.media.MediaPlayer` over JNI: `prepare()` decodes it, `getDuration()`
  answers 548 ms (the frame count includes the encoder's delay and padding
  because the fixture carries no Xing header), `getCurrentPosition()` is 500 ms
  after 0.5 s of mixing, and the mix is audible (RMS 2680). It is a section of
  `run-smoke.sh`.
* **The previous screen is not destroyed under its own `startActivity()`.** The
  suite's Sudoku check failed with `the game used a JNI reference after
  deleting it` and `NoSuchMethodError: TutorialActivity.finish()V` in a posted
  callback. Root cause: an activity was rooted with `F_PERMANENT` while it was
  the running screen, and `retainLocked()` did not count a reference on a rooted
  object. So the references the window takes on the activity — androidx's four
  view-tree owner tags on the decor view (`View.setTag(int, Object)`) and the
  layout inflater's context — were uncounted. When another screen started,
  `apak_jniSetActivityClass` cleared `F_PERMANENT` and added one reference, but
  MainActivity's own tags then released all four old ones (and the inflater
  switched context), dropping TutorialActivity to zero and destroying it while
  its `launchHomeScreen` callback called `finish()` on the dead object.
  `jnienv.c` now counts every retain on a permanent object; `releaseLocked`
  still moves the count while an object is rooted but never destroys a rooted
  object; clearing permanence keeps the creator's reference (`refs` ≥ 1) as the
  runtime's own.
* **Sudoku menu button golden updated.** The other failure of that run was a
  stale pinned coordinate: (960,217) → (960,225). The CoordinatorLayout (from
  the earlier layout work) now places the content child with
  `app:layout_behavior` below the AppBarLayout (8 px tall with the runtime's
  text metrics) as Android does, instead of overlapping it; the button
  rectangle itself is unchanged at 444x56.

Checks: the full `run-smoke.sh` suite passes on the WSL host after these edits:
`1119 passed, 0 failed, 0 skipped, 1 optional fixture(s) absent` (the Meritous
APK, which is not on this host). The run before them was 1113 passed, 2 failed
— the two Sudoku checks fixed above. The log now shows the MP3 section passing
(23 checks in `mp3_test`), the VideoView section passing, and the Sudoku checks
`the menu's own 444x56 button is pressed` and `no drawable was used after its
JNI reference was deleted` passing, with no dead-reference or
`NoSuchMethodError` line. `wavmix_test` and `jniservices_test` pass with the
new sources, and the changed files compile without warnings. No handheld run;
no real app's MP3 was played (the embedded sine is the fixture); AAC still has
no decoder.

## Round forty-four: a movie's sound track in MediaPlayer (2026-12-27)

Mission: "Keep working on AndroidRT: make a movie's sound track play
alongside its picture in MediaPlayer, since that is still a documented gap."

* **The movie's sound plays into the mixer.** `src/videoplay.c` opens a
  second ffmpeg child for the sound track (`-vn -ac 2 -ar 48000 -f s16le -`)
  and pushes its 48 kHz stereo PCM into a `wavmix` feed beside the picture
  child. The picture reader paces frame k on the sound's clock: due when the
  mixer has pulled `k * 48000 / fps` frames (30 fps is exactly 1600 sound
  frames per picture frame); a movie without sound, or after its sound ends
  and plays out, uses the same `k / fps` deadline on `CLOCK_MONOTONIC` in
  nanoseconds. Deadlines are computed from the frame index, never added up,
  so the picture does not drift against the sound.
* **MediaPlayer controls both.** `MediaPlayer.start()` opens the movie with
  the volume set before start applied to the feed, `pause()` pauses the
  picture and the feed, a second `start()` resumes the same decoders where
  they stopped, `stop()`/`release()` close them, `setVolume()` sets the
  feed's gain, and `getCurrentPosition()` reports the played sound (or the
  paced frames without sound). Video `getDuration()` still answers -1
  (unknown). `src/wavmix.c`'s `FeedSetPlaying`/`FeedSetVolume` now check the
  feed slot's `.live` flag (not `.used`, which is ring occupancy).
* **Test.** `tests/smoke/videoview_test.c` stands in for ffmpeg (the test
  binary writes one picture frame or 60,000 frames of stereo sound when run
  as a child) and mixes with `WAVMIX_NO_THREAD=1`: starting a movie makes its
  sound audible in the mixer (RMS 4000), the position advances, pause makes
  the next mix silent and freezes the position, start resumes the sound, and
  `setVolume(0, 0)` silences it again. The test grows from 24 to 39 checks.

Checks: `videoview_test` compiles and passes on the WSL host (39 PASS,
`SUCCESS: every VideoView check passed`), `videoplay_test` (18 PASS) and
`sh -n run-smoke.sh`; no handheld run and no real movie APK was played.

## Round forty-five: picture and sound measured in step (2026-12-27)

Mission: "Check the new movie sound path for audio-video sync. The earlier
diagnostic reported video late and audio ahead, so measure drift between
picture and sound and tighten the pacing or add a host test that proves they
stay in step."

* **Measured first.** The new test `tests/smoke/avsync_test.c` plays the fake
  movie with the real mixer writer thread (no `WAVMIX_NO_THREAD`: 46 frames at
  30 fps, 2 s of stereo sound) and, when each frame k arrives, reads the
  movie's sound position and the wall time. Against the old pacing (the frame
  waits for the mixer's pulled counter, which jumps 1024 frames every 21.3 ms)
  the sound position at each frame was ahead of the picture's timestamp by
  10.6 ms on average and 32.7 ms at worst: the picture snapped to mixer block
  boundaries, not to the sound being heard.
* **Heard clock.** `src/wavmix.c` adds `apak_wavmixFeedPlayed(feed)`. When the
  writer paces the mix, each block just pulled is scheduled to play over the
  next frames/48000 s (after anything already queued), and the position ramps
  continuously from the previous block's end to this block's end at 48 kHz.
  When the feed is dry or paused it stops at the pulled position; under
  `WAVMIX_NO_THREAD` it equals the pulled position, so tests that own the
  clock are unchanged. `src/videoplay.c` now paces frames on this heard
  position (frame k due when heard >= k * 48000 / fps), uses it for
  `apak_videoPositionMs()`, and switches to the wall-clock deadline only when
  every pushed frame has been heard.
* **Result.** The same measurement now shows the sound within 0.3 ms of the
  picture on average and 0.7 ms at worst over the whole 45-frame clip, with
  no start-to-end drift (0.1 ms difference between the first and last ten
  frames). The test asserts mean <= 4 ms, max <= 12 ms and start-to-end
  change <= 4 ms, and is a section of `run-smoke.sh`.

Checks: `avsync_test` (4 PASS), `videoplay_test` (18 PASS) and
`videoview_test` (39 PASS) on the WSL host, and `sh -n run-smoke.sh`; no
handheld run and no real sound device was used (WSL has no ALSA card, so the
writer paces silently in real time).

## Round forty-six: MediaPlayer video seeking and duration (2026-12-27)

Mission: "Implement video seeking for MediaPlayer: make seekTo restart the
picture and sound at the requested position, and probe the movie's duration
instead of always answering -1."

* **Duration.** `MediaPlayer.prepare()` on a video now calls
  `apak_videoProbeDurationMs()` (ffmpeg's `Duration:` line) and keeps the
  length; `getDuration()` returns it, or Android's "unknown" (-1) when the
  source has no readable Duration. A movie's duration is also used to clamp
  `seekTo()` past the end.
* **Seeking.** `MediaPlayer.seekTo(msec)` on a video with an open decoder
  opens a new movie at `msec` with `apak_videoOpenAt()` (both ffmpeg children
  get `-ss`), applies the player's volume and ends in the same playing or
  paused state as before; the new movie replaces the old only when the
  decoder starts. `stop()`/`setDataSource()`/`reset()` reset the seek
  position. `seekTo()` after `prepare()` but before `start()` records the
  start time that `start()` opens at, and `getCurrentPosition()` reports it
  until the decoder exists. `VideoView.seekTo()` already forwards to the
  player, so it gains the same behaviour.
* **Test.** The fake ffmpeg in `tests/smoke/videoview_test.c` now answers a
  Duration of 2.50 s for a readable local movie and none for a missing file
  or a YouTube page, and its seeked sound child (`-ss`) writes a lower level
  (2000 instead of 4000). New checks: a prepared movie's `getDuration()` is
  2500; `seekTo(1000)` while playing reports position 1000..1099, keeps
  `isPlaying`, restarts the sound at the lower level, and the position
  advances from the new start. The test grows from 39 to 45 checks.

Checks: `videoview_test` compiles and passes on the WSL host (45 PASS,
`SUCCESS: every VideoView check passed`); no handheld run, and the fake
decoder stands in for ffmpeg (no real movie file was opened).

## Round forty-seven: MediaPlayer video completion (2026-12-27)

Mission: continue improving AndroidRT where the docs still listed a gap -
MediaPlayer's completion listener never fired.

* **Finished state.** `src/videoplay.c` gains `apak_videoFinished()`: both
  readers ended, the sound pushed into the feed has been heard on the played
  clock, and the last frame's 1/fps turn has passed (a paused movie is never
  finished). `src/jni.h`/`src/jnienv.c` add `apak_jniAddPumpHook()`: main
  thread hooks that `apak_jniPump()` runs on every loop tick.
* **Completion.** `src/jnibase.c` registers a pump hook for MediaPlayer; when a
  movie has played out it leaves the playing state, keeps the final position,
  and posts `OnCompletionListener.onCompletion(this)` once on the main loop
  (with the player object, like Android's PlaybackCompleted). Calling `start()`
  after that opens the movie again from the beginning (or from a seek made
  after the end); `stop()`, `reset()` and a new data source reset it.
  `VideoView` gets this through its MediaPlayer.
* **Test.** The fake sound in `tests/smoke/videoview_test.c` takes its frame
  count from `VVTEST_AUDIO_FRAMES` (4800 for a 100 ms movie) and the test
  defines an OnCompletionListener in C. New checks: the listener is stored,
  fires once with the movie's MediaPlayer on `apak_jniPump()`, does not fire
  again, the finished movie reports not playing, `start()` plays it again from
  position 0 and its sound is audible again. The test grows from 45 to 56
  checks.

Checks: `videoview_test` (56 PASS), `videoplay_test` (18 PASS) and
`avsync_test` (4 PASS) on the WSL host; no handheld run, and the fake decoder
stands in for ffmpeg.

## Round forty-eight: MediaPlayer music completion and pause (2026-12-27)

Mission: "pick a task and work on AndroidRT" — close the rest of the
documented completion gap: decoded music tracks did not fire onCompletion,
and start() after pause restarted a track instead of resuming it.

* **Music completion.** `src/wavmix.c/.h` add `apak_wavmixStreamPaused()`: a
  paused voice is still in use, an ended one frees its slot. MediaPlayer's
  main-loop pump hook now finishes a music track whose voice is neither
  playing nor paused, sets it not playing, frees the stale stream id, and
  fires `onCompletion(this)` once; `getCurrentPosition()` on a finished track
  reports its length, and `start()` plays it again from the beginning (or
  from a seek made after the end, which now stores where the next start
  begins). `stop()`/`reset()` reset that state.
* **Pause/resume.** `MediaPlayer.start()` on a paused voice now calls
  `apak_wavmixPause(..., 0)` to continue from the same position instead of
  starting a new voice at the beginning (which also left the paused slot
  behind). A paused track is not treated as finished.
* **Test.** `tests/smoke/videoview_test.c` writes a 100 ms 48 kHz stereo WAV
  in the test folder and plays it through MediaPlayer: duration 100 ms,
  `onCompletion` fires once with the MediaPlayer at the end, the finished
  track reports not playing and position 100 ms, start() begins from 0,
  pause mid-track fires no completion, resume continues at 20..99 ms and
  completion then fires once more. The test grows from 56 to 75 checks.

Checks: `videoview_test` (75 PASS) and `wavmix_test` (every mixer check
passed) on the WSL host; no handheld run and no real device sound was used.

## Round forty-nine: seeking an unstarted or finished music track (2026-12-27)

Mission: fix `getCurrentPosition()` after `seekTo()` on a music track that has
not started or has finished.

* **Position.** `src/jnibase.c` `mp_position()` answered 0 for a track with no
  voice yet (prepared, or sought after the end) and answered the track length
  whenever the `completed` flag was set — even after `seekTo()` cleared it.
  With no voice it now returns `startMs` when prepared, and the `completed`
  branch stays only for a truly finished track (position = length).
* **Test.** `tests/smoke/videoview_test.c` seeks the prepared, unstarted WAV
  track to 40 ms and checks the position is 40 ms, then seeks back to 0; after
  the track finishes it seeks to 30 ms and checks the position is 30 ms. The
  test grows from 75 to 79 checks.

Checks: `videoview_test` (79 PASS) on the WSL host; no handheld run.

## Round fifty: looped and MP3 music completion checks (2026-12-27)

Mission: add host checks for looped music and for completion on a non-WAV
music track.

* **Loop check.** `tests/smoke/videoview_test.c` sets `setLooping(true)` on a
  100 ms WAV track, mixes 1.28 s (over twelve track lengths) with the pump
  after each block, and checks `onCompletion` never fired and the player is
  still playing.
* **MP3 check.** The test writes the real 0.5 s MP3 fixture (`fixture_mp3.h`)
  to a file, plays it through `MediaPlayer`, and checks it prepares, reports a
  positive duration, fires `onCompletion` once after the track ends, and then
  reports not playing.
* **Test size.** `videoview_test.c` grows from 79 to 86 checks.

Checks: `videoview_test` (86 PASS) on the WSL host; no handheld run.

## Round fifty-one: a paused seek shows its frame before resume (2026-12-27)

Mission: make `seekTo()` on a paused movie publish and show the picture frame
at the new position before playback resumes.

* **Paused open.** `src/videoplay.c/.h` add `apak_videoOpenAtPaused()`: the
  decoder starts paused, and the video reader publishes the first frame at the
  seek position without waiting for the sound or wall clock, then reads no
  more frames until `apak_videoPause(v, 0)`. The sound reader and mixer feed
  stay paused too.
* **MediaPlayer seek.** `src/jnibase.c` `mp_seekTo()` uses the paused open for
  a paused movie (instead of opening unpaused and pausing after), so the new
  decoder's frame is published and the View draw pass shows it before
  `start()` resumes playback.
* **Tests.** `tests/smoke/videoplay_test.c` adds five checks: the paused seek
  publishes its first frame, the frame is decoded from the sought position
  (blue in the fake decoder), the position is the seek time, no further frames
  are read while paused, and resuming continues to the next frame (18 to 23
  checks). `tests/smoke/videoview_test.c` adds four checks: `seekTo()` on a
  paused movie is answered, reports the sought position, keeps it paused, and
  the drawn View frame is the seeked picture (86 to 90 checks).

Checks: `videoplay_test` (23 PASS) and `videoview_test` (90 PASS) on the WSL
host; no handheld run and the fake decoder stands in for ffmpeg.

## Round fifty-two: Android 13 predictive-back callbacks (2026-12-27)

Mission: make an app that registers its Back handler through Android 13's
`OnBackInvokedDispatcher` reach that handler on Back.

* **Real dispatcher.** `src/jnibase.c` keeps one
  `android/window/OnBackInvokedDispatcher` for the screen; Activity, Window and
  Dialog return that same object. `registerOnBackInvokedCallback(priority,
  callback)` stores the callback (one entry per callback, the latest on a tie),
  `unregisterOnBackInvokedCallback` removes it, and the class
  `android/window/OnBackInvokedCallback` is no longer a phantom.
* **Manifest opt-in.** `src/apkmeta.h/.c` read
  `android:enableOnBackInvokedCallback` from the manifest's `<application>` and
  launcher `<activity>` (activity overrides application; binary booleans are
  parsed too), and `src/jni.h`/`src/runner.c` pass the result to the JNI layer.
  When it is true, `activityBackPressed()` invokes the highest-priority
  registered callback and logs `input: Back reaches
  OnBackInvokedCallback.onBackInvoked()`. Without the opt-in the callbacks stay
  registered but are ignored, as Android 13 does, and the existing
  `Activity.onBackPressed()` chain runs unchanged (so androidx apps that do not
  opt in keep the chain pinned by section 4i).
* **Test.** `tests/smoke/jniservices_test.c` defines two callback classes and an
  Activity subclass, gets the same dispatcher twice, checks Back reaches the
  callback instead of `Activity.onBackPressed()`, checks priority order, checks
  unregister falls to the next callback, and checks no callback falls back to
  the Activity's own `onBackPressed()`. It adds 9 checks; the whole services
  test passes (`SUCCESS: every service check passed`).
* **Manifest check.** A synthetic aapt2-built manifest with
  `android:enableOnBackInvokedCallback="true"` parses as `back=1` (the parser
  now reads `TYPE_INT_BOOLEAN` values, which it previously answered as 0).

Checks: `jniservices_test` (every service check passed, WSL host) and the
synthetic manifest parse; no handheld run. The dispatcher was one per process
rather than one per `Activity`/`Dialog` window; round fifty-seven below gives
each owner its own dispatcher. Callbacks registered by an app that did not opt
in are still ignored, matching Android 13.

## Round fifty-three: a wider framework surface from fresh corpus logs (2026-12-27)

Mission: reduce the unimplemented-member reports of real corpus apps using
fresh logs from the rebuilt debug loader.

* **Shared startup members.** `src/jnibase.c` now defines
  `ApplicationInfo.processName`, `AbstractList.modCount`, `LinearLayout`
  `gravity`, `RelativeLayout$LayoutParams.removeRule/getRule`, base
  `OutputStream.write(byte[])`/`write(byte[],int,int)`, `TypedValue.complexToFloat`,
  `Log` throwable overloads, `Os.getenv`, `WebView.setWebContentsDebuggingEnabled`,
  `WebSettings.getDefaultUserAgent`/non-null `getUserAgentString`,
  `ConnectivityManager.getNetworkInfo(Network)`, `TextUtils.join`/`split`,
  `TreeMap.descendingKeySet`, `TextView` auto-size getters/setters, `Field`
  primitive getters, `PackageManager$ResolveInfoFlags`, `Configuration.setLocale`,
  `BlendMode` (with static constants), `Notification.AUDIO_ATTRIBUTES_DEFAULT`,
  `Settings$System.DEFAULT_NOTIFICATION_URI` and the related URI constants,
  `Bitmap$CompressFormat.WEBP_LOSSY`, `JSONArray(Collection)`, static
  `File.createTempFile`, `Context.getFileStreamPath`, static
  `ActivityManager.isUserAMonkey`, and five missing `SQLite*Exception` classes.
* **Corpus check.** On the WSL host debug loader: NewPipe went to 2 misses (both
  are APK subclass methods), AntennaPod reported 0 unimplemented members, and
  AnkiDroid dropped from the earlier framework list to its own ACRA/collector
  methods plus `TextToSpeech.<init>`.
* **Regression check.** `jniservices_test` passes (`SUCCESS: every service check
  passed`, 0 unimplemented members) with a fresh test root.

Checks: host `jniservices_test` and the debug loader runs above; no handheld
run.

## Round fifty-four: Termux file and UI constants, TTS init, StyleSpan (2026-12-27)

Mission: close the remaining framework gaps from a fresh Termux run and small
Notes/AnkiDroid misses.

* **Added in `src/jnibase.c`.** `android.system.OsConstants` integer fields and
  values (open/stat/errno constants), `File.toPath()`, `GestureDetector`
  four-argument constructor and `setOnDoubleTapListener`,
  `ScaleGestureDetector.setQuickScaleEnabled`, `StringBuilder.setCharAt`,
  `Paint.measureText(CharSequence,int,int)`, `StyleSpan`,
  `Notification$BigTextStyle` methods, `PackageInfo.lastUpdateTime`, and a
  minimal `TextToSpeech` that calls `OnInitListener.onInit(SUCCESS)` and accepts
  the usual language/speak/stop/shutdown calls.
* **Corpus check.** On the WSL host debug loader Termux and Simple Notes both
  report 0 unimplemented members. AnkiDroid still reports only app-specific
  ACRA collector methods and its own `createConfigurationContext` override.
* **Regression check.** `jniservices_test` passes on a fresh test root
  (`SUCCESS: every service check passed`, 0 unimplemented members).

Checks: host `jniservices_test` and the debug loader runs above; no handheld
run.

## Round fifty-five: VLC/Aegis startup surfaces and spans (2026-12-27)

Mission: close the framework gaps from a fresh corpus run of Aegis, VLC,
Simple Calculator/File Manager/Keyboard, and check for regressions.

* **Added in `src/jnibase.c`.** `Resources.updateConfiguration`,
  `SpannableString.setSpan/removeSpan` and span getters with a stored string,
  `ConnectivityManager.registerDefaultNetworkCallback`/`unregisterNetworkCallback`,
  `FileDescriptor.descriptor` fields, `ContentResolver.query` stubs,
  `NetworkRequest$Builder` with `build()`, `NotificationManager.getNotificationChannel(s)`,
  `TelephonyManager` basic getters, `Paint.setColorFilter(ColorFilter)` returning
  its argument, and the `Class.get(String,String)` String overload.
* **Corpus check.** On the WSL host debug loader: Aegis 0, VLC 0, Simple
  Calculator 0, Simple File Manager 0, Simple Keyboard 0 unimplemented members.
  VLC still reports one APK class without implementation (not a framework
  member).
* **Regression check.** `jniservices_test` passes on a fresh test root
  (`SUCCESS: every service check passed`, 0 unimplemented members).

Checks: host `jniservices_test` and the debug loader runs above; no handheld
run.

## Round fifty-six: gallery/media requests, ShortBuffer, channels, URL decode (2026-12-27)

Mission: close gaps from fresh Simple Gallery, Simple Music Player and Wikipedia
runs.

* **Added in `src/jnibase.c`.** `ApplicationInfo.uid`, static `Bundle.EMPTY` and
  `Uri.EMPTY`, `MediaStore.canManageMedia` plus `MediaStore$Audio$Artists`,
  `Albums`, `Genres` and `Playlists` content URIs and sort fields,
  `ContentResolver` content-observer registration, `SparseBooleanArray.append`,
  a real `ByteBuffer.asShortBuffer()` view with basic short read/write methods,
  `ExecutionException`, `TextUtils$TruncateAt.MARQUEE`,
  `NotificationChannelGroup.getChannels/isBlocked`, `NotificationChannel`
  id/name/importance storage and getters, `NotificationManager.deleteNotificationChannel`,
  `Process.isIsolated`, `URLDecoder.decode`, `AccountManager.get`, `View.getHandler`,
  ShortcutInfo builder setters, and `File.isHidden`.
* **Corpus check.** On the WSL host debug loader: Simple Gallery, Simple Music
  Player and Wikipedia each report 0 unimplemented members. Simple Calendar,
  Clock and Contacts also report 0.
* **Regression check.** `jniservices_test` passes on a fresh test root
  (`SUCCESS: every service check passed`, 0 unimplemented members).

Checks: host `jniservices_test` and the debug loader runs above; no handheld
run.

## Round fifty-seven: corpus gaps, per-owner back dispatcher, value-correct members (2026-12-28)

Mission: close the framework gaps fresh corpus runs report, and finish the
in-progress fixes to the Back dispatcher, `StyleSpan` and `TextToSpeech`.

* **Dispatchers per owner.** `src/jnibase.c` keeps one
  `OnBackInvokedDispatcher` per `Activity` and per `Dialog` instead of one for
  the whole process. `Activity.getOnBackInvokedDispatcher()` and a dialog's
  own both answer their owner's dispatcher, and `dialogWindowBack()` runs a
  callback registered on the dialog's dispatcher before it cancels or dismisses
  the dialog, so a dialog's predictive-back handler is reached.
* **Value-correct members.** `StyleSpan(int)` stores its style (the getters
  returned 0); `Paint.getColor()` returns the colour `setColor` stored instead
  of a constant, and `Paint.setColor(long)` (API 26) stores the low 32 bits;
  `Arrays.sort(Object[])` orders non-String elements by their own
  `compareTo` instead of refusing them as non-Strings; `ArrayDeque.addAll` and
  `AbstractCollection.addAll` add the collection's elements (`AbstractCollection`
  had no `addAll` at all); `TextToSpeech$OnInitListener` is a declared class,
  so `TextToSpeech(Context, OnInitListener)` resolves.
* **Added in `src/jnibase.c`.** `Paint.setColor(long)`; `View.getAutofillId()`
  with a real `android/view/autofill/AutofillId`; `View.isFocusable()` (false
  on a plain view); `View.removeOnAttachStateChangeListener`;
  `Window.setEnterTransition`/`setExitTransition`/`setReturnTransition`/
  `setReenterTransition` and `setTransitionBackgroundFadeDuration`;
  `Handler.postAtFrontOfQueue`; `Bundle(Bundle)` and `Bundle.setClassLoader`;
  `TextUtils.join(CharSequence, Object[])`; `PendingIntent.getForegroundService`;
  `Service.stopSelf`/`stopSelfResult`; the range sorts
  `Arrays.sort(Object[], int, int)` and `Arrays.sort(Object[], int, int,
  Comparator)`; `StorageManager.getUuidForPath` (a stable UUID derived from the
  path) and `getCacheQuotaBytes` (64 MiB); a real `android/widget/PopupMenu`
  whose `getMenu()` answers one stable `android/view/Menu`; `ContentResolver.update`
  and `delete` (0 rows, no provider attached); `android/database/SQLException`;
  `android/content/pm/SigningInfo` and `Signature`, and
  `PackageInfo.signingInfo` is a live `SigningInfo` instead of null;
  `android/content/pm/ComponentInfo` with its shared fields;
  `java/lang/Module` and `Class.getModule()` (an unnamed module);
  `java/security/Key`/`PublicKey`/`PrivateKey` and real `KeyPair.getPublic`/
  `getPrivate` over placeholder key bytes (RSA is not implemented; logged once);
  `java/time/LocalDateTime` with real `MIN`/`MAX` boundary objects and the field
  getters, `compareTo`, `isBefore`/`isAfter`, `equals`.
* **Corpus check (rebuilt debug loader, 5 s per app).** Fossify Notes 1 → 0
  unimplemented members, Markor 2 → 0, Audiobook 3 → 0, LibreTube 4 → 0 (the
  activity now reaches the next app-level failure instead of stopping at
  `PopupMenu`); KDE Connect closed `Paint.setColor(long)`, `KeyPair.getPublic`,
  `Arrays.sort` range/Comparator, `View.getAutofillId` and
  `removeOnAttachStateChangeListener` and moved on to `android.util.Base64`,
  `CertificateFactory` and `StandardCharsets.UTF_16`; org.tasks closed
  `Bundle.setClassLoader`, `ContentResolver.update` and `SQLException` and ran
  402,324 interpreted calls (98,572 before) before its next gaps
  (`StandardCopyOption`, `LogManager.getLogManager`, `Instant.now`); Fossify
  Music Player got past its earlier stop into `MediaSession`/`MediaController`
  (32,726 → 43,380 calls); Fossify Messages finished with no uncaught exception.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 362 PASS lines, 0 FAIL and
  `0 unknown classes, 0 APK classes without implementation, 0 unimplemented
  members`. Section 13k adds 25 checks pinning the new members by value
  (`Paint.getColor`, `Bundle(Bundle)`, `TextUtils.join` on an array,
  `ArrayDeque.addAll`, `Handler.postAtFrontOfQueue`, the storage UUID and
  quota, `PopupMenu.getMenu` identity, `View.isFocusable`/`getAutofillId`,
  `ContentResolver.update` = 0, `SQLException`, a module's `isNamed`, the
  `LocalDateTime.MIN`/`MAX` values, `PackageInfo.signingInfo`/
  `SigningInfo.hasMultipleSigners`, and `Arrays.sort(Object[])` and its range
  form sorting a C-defined `compareTo` object to 1 2 3 4 and, on a range,
  4 2 3 1). The debug loader rebuilds from the changed sources.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round fifty-eight: media session, Base64, Instant and the next corpus gaps (2026-12-28)

Mission: close the gaps the round fifty-seven run uncovered, so each test app
reaches its next app-level stop with no framework member missing.

* **Added in `src/jnibase.c`.** `android.util.Base64` with real `encodeToString`,
  `encode` placeholders and `decode`, honouring `NO_WRAP`/`CRLF` on encode and
  ignoring non-alphabet characters on decode, plus the six flag constants;
  `android.media.AudioAttributes` and `$Builder` (every setter returns the
  builder, `build` answers an `AudioAttributes`); `android.media.audiofx.Equalizer`
  (enabled, `usePreset` int and void forms, band stubs);
  `android.media.metrics.LogSessionId` with static `LOG_SESSION_ID_NONE`;
  `android.media.session.MediaSession` (with `$Token` and `$Callback`),
  `PlaybackState` (with `$Builder`), `MediaController` (with
  `$TransportControls` and `$Callback`); `android.os.RemoteCallbackList` with a
  real callback list (`register`, `unregister`, `beginBroadcast`,
  `getRegisteredCallbackCount`, `kill`); `java.security.cert.CertificateFactory`;
  `java.nio.file.StandardCopyOption` with `REPLACE_EXISTING`, `COPY_ATTRIBUTES`,
  `ATOMIC_MOVE`; `java.util.logging.LogManager` (`getLogManager` answers one
  manager, `getLogger` answers a logged object); `java.time.Instant`
  (`now`, `ofEpochMilli`, `ofEpochSecond`, ISO UTC `toString`, `toEpochMilli`,
  `getEpochSecond`, `getNano`, `compareTo`, `isBefore`, `isAfter`, `equals`);
  `java.time.ZoneId` (`of`, `systemDefault`, `getId`); `java.time.ZoneOffset.UTC`;
  `LocalDateTime.ofInstant(Instant, ZoneId)` (UTC wall time; zone rules are not
  implemented); `StandardCharsets.UTF_16`, `UTF_16BE`, `UTF_16LE`; `Logger.getHandlers`
  (empty array) and `setFormatter`; `Locale(String, String, String)`;
  `Vector.addElement` and `Vector.elementAt`; `X509EncodedKeySpec`;
  `KeyFactory.generatePublic`/`generatePrivate`, which answer the same
  placeholder keys as `KeyPairGenerator` (RSA is not implemented; logged once).
  Two missing void/int overloads were added where a caller used the other
  signature: `Equalizer.usePreset(S)V` and `KeyPairGenerator`'s keys via
  `KeyFactory` (replaces the old null answer that crashed KDE Connect's
  `RsaHelper`).
* **Corpus check (rebuilt debug loader, 5 s per app).** KDE Connect: 0
  unimplemented members and draws (15.6k interpreted calls, up from 9.7k; it
  moved through `X509EncodedKeySpec`, `Locale` 3-arg, `Vector.addElement` and
  `elementAt`); Fossify Music Player: 21 → 0 unimplemented members and draws;
  org.tasks: framework gaps 0, the one entry left is the app's own
  `KermitJulHandler`, and it draws; all eight extra Fossify apps (Calendar,
  Clock, File Manager, Gallery, Messages, Music Player, Notes, Phone) draw with
  0 unimplemented members; Markor, Audiobook, LibreTube and Notes report 0
  unimplemented members. Other apps still stop on app-level failures (not
  counted gaps): Markor `RecyclerView` layout on a null
  parent, Audiobook `Application.onCreate` NPE, LibreTube okhttp static
  initialiser, Wikipedia `FrameworkSQLiteOpenHelper` callback exception and the
  coroutine `Handler.getLooper` null receiver, and fdroid still reports ACRA's
  own `getOrder` plus `AccessController.checkPermission` (12 entries, as before).
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 413 PASS lines, 0 FAIL. Section 13l
  adds 51 checks pinning the new members by value: Base64 round trip (`hello`
  → `aGVsbG8=` → `hello`), `NO_WRAP` = 2, `StandardCharsets.UTF_16.name()` =
  `UTF-16`, `StandardCopyOption.ATOMIC_MOVE.toString()`, `LogSessionId` empty
  id, `AudioAttributes.Builder` self-return and `build`, `Equalizer` enabled/
  preset answers, `MediaSession` token, `PlaybackState.Builder` and
  `MediaController` children, `RemoteCallbackList` register/broadcast/unregister
  count, one `LogManager` instance and its logger, `Instant.now()` ISO UTC text,
  epoch text, `ofEpochSecond(1, 500000000)` = 1500 ms, epoch compares before
  now, `ZoneId.of` keeps its id, `ZoneOffset.UTC` = 0 s,
  `LocalDateTime.ofInstant(epoch, UTC)` = `1970-01-01T00:00:00`, `Locale`
  3-arg language, `Vector.addElement`/`elementAt`, `X509EncodedKeySpec`,
  placeholder keys from `KeyFactory`, empty `Logger.getHandlers`, and
  `CertificateFactory.generateCertificate`. The debug loader rebuilds from the
  changed sources.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round fifty-nine: View.getHandler answers a handler (2026-12-28)

Mission: fix the coroutine and Compose crash that kept KDE Connect, Wikipedia and
org.tasks logging `getLooper on a null receiver`.

* **Root cause.** Kotlin coroutines' `HandlerContext` and Compose's Recomposer
  build their main dispatcher from `view.getHandler()` and then call
  `Handler.getLooper()` on the result. `View.getHandler()` answered null, so
  every coroutine context made from a view had a null handler and its
  `isDispatchNeeded` threw a `NullPointerException`.
* **Changed in `src/jnibase.c`.** `View.getHandler()` now answers a real
  `android.os.Handler` on the main looper: one shared, retained instance, which
  is what the window's handler is in this runtime. The same run showed
  `ViewConfiguration.getScrollFriction()` as missing; it now answers AOSP's
  `0.015f`.
* **Corpus check (rebuilt debug loader, 5 s per app).** KDE Connect: the
  coroutine `getLooper` uncaught exception is gone (0 uncaught) and the run grew
  from 15.6k to 35.2k interpreted calls; it still draws and now reports two
  androidx-side members (`AndroidComposeView.getDisplay`,
  `AndroidCompositionLocals_androidKt.getLocalSavedStateRegistryOwner`).
  Wikipedia: the `Handler.getLooper` uncaught exception is gone and it runs
  20.2k interpreted calls before it stops on Compose's `Modifier.then` null
  receiver and the SQLite helper callback exception. org.tasks still draws and
  runs 303k interpreted calls (156k before).
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 416 PASS lines, 0 FAIL. Section 13m
  adds 3 checks: `View.getHandler()` answers one real `Handler`, its
  `getLooper()` is non-null, and `ViewConfiguration.getScrollFriction()` is
  between 0 and 0.05. The debug loader rebuilds from the changed sources.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round sixty: default interface methods, BigDecimal, MediaBrowserService (2026-12-28)

Mission: make default interface methods resolve through the whole superclass
chain, and close the next members fdroid, NewPipe, Wikipedia and org.tasks
reported.

* **Fixed in `src/jnienv.c`.** Method lookup searched default interface methods
  only on the interfaces of the receiver class itself. A default method
  inherited through a superclass was missed: ACRA's collectors inherit
  `Collector.getOrder()` through `BaseReportFieldCollector`, and Compose's
  `Modifier.then` default method is reached through a subclass chain too. Lookup
  now walks every class in the superclass chain and asks each one's interfaces.
* **Added in `src/jnibase.c`.** `java.math.BigDecimal` (double-backed) with
  `valueOf(long)`, `valueOf(double)`, `valueOf(long, int)`, the constructors,
  `add`/`subtract`/`multiply`/`divide`, `negate`/`abs`,
  `movePointLeft`/`movePointRight`, `compareTo`/`equals`, `toString`,
  `stripTrailingZeros`, `scale`/`setScale`, the numeric getters and the
  `ZERO`/`ONE`/`TWO`/`TEN` constants; `java.math.RoundingMode` with its eight
  constants; `AccessController.checkPermission` passes silently (apps have no
  `SecurityManager`); `android.service.media.MediaBrowserService` registered as
  an `android.app.Service` subclass with `$Result` and `$BrowserRoot`, so
  `attachBaseContext`/`onCreate` resolve through `Service`; `Uri.getAuthority`,
  `getEncodedAuthority`, `getHost`, `Uri$Builder.encodedAuthority`;
  `PackageInfo.firstInstallTime` (the install time is the update time here).
* **Corpus check (rebuilt debug loader, 5 s per app).** fdroid: 12 → 0
  unimplemented members and draws (129k interpreted calls). NewPipe: draws with
  26.9k interpreted calls (the media browser service's `attachBaseContext` and
  `onCreate` now resolve; one entry remains, the platform-signature check in
  its own service). Wikipedia: 0 unimplemented members (was 2), no uncaught
  exception (was 1); one run reaches its activity and draws (38.3k interpreted
  calls), another stops on the SQLite helper's callback exception. KDE Connect
  still draws with 0 uncaught and 35.2k calls. All eight extra Fossify apps and
  org.tasks still draw with 0 unimplemented members.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 426 PASS lines, 0 FAIL. Section 13n
  adds 2 checks: a default interface method is found through a superclass chain
  (interface on `SubBase`, called on `SubClass`), and
  `AccessController.checkPermission(Permission)` returns without an exception.
  Section 13o adds 6 checks: `Uri.getAuthority` keeps the port and `getHost`
  drops it, `BigDecimal.valueOf(1500).subtract(valueOf(500))` is `1000`,
  `valueOf(15, 1)` is `1.5`, `stripTrailingZeros` answers an object,
  `RoundingMode.FLOOR.toString()` is `FLOOR`, and `MediaBrowserService.onCreate`
  is inherited from `Service`. The debug loader rebuilds from the changed
  sources.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round sixty-one: java.time LocalDate, LocalTime, LocalDateTime.of (2026-12-28)

Mission: make the `java.time` types real that kotlinx-datetime (used by
org.tasks and Wikipedia's date logging) aliases on the JVM.

* **Added in `src/jnibase.c`.** `java.time.LocalDate` with `of(year, month,
  day)`, `ofEpochDay`/`toEpochDay` (Howard Hinnant's civil/epoch algorithm),
  `parse`, `now()`, `toString`, `getYear`/`getMonthValue`/`getDayOfMonth`/
  `getDayOfYear`, `isLeapYear`, `lengthOfMonth`, `compareTo`, `isBefore`/
  `isAfter`, `equals`, `plusDays`/`minusDays`, `plusMonths`, `atStartOfDay` and
  the `MIN`/`MAX`/`EPOCH` constants. `java.time.LocalTime` with `of` (2, 3 and
  4 arguments), `parse`, `toString`, the getters, `compareTo`, `equals`,
  `toSecondOfDay`/`ofSecondOfDay`, `plusSeconds`/`minusSeconds` and
  `MIN`/`MAX`/`MIDNIGHT`/`NOON`. `java.time.LocalDateTime` gains `of` (3, 5, 6
  and 7 arguments, and `(LocalDate, LocalTime)`), `now()`, `toLocalDate`,
  `toLocalTime`, `plusSeconds`/`minusSeconds`, and its `toString` now prints
  the seconds (and nanoseconds when set).
* **Corpus check (rebuilt debug loader, 5 s per app).** org.tasks: the
  kotlinx-datetime `LocalDate` initialiser failure is gone, 0 uncaught
  exceptions (was 1) and it draws at 238k interpreted calls. Wikipedia: draws
  with 0 unimplemented members and 39.9k interpreted calls (the SQLite helper
  callback exception is still there). KDE Connect: draws, 0 uncaught, two
  androidx-side members left. fdroid and the extra Fossify apps still draw with
  0 unimplemented members.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 433 PASS lines, 0 FAIL. Section 13p
  adds 7 checks: `LocalDate.of(2026, 12, 28)` prints
  `2026-12-28`; `LocalDate.of(1970, 1, 1).toEpochDay()` is 0; `MIN` and `MAX`
  are real objects; `LocalTime.of(13, 45, 30)` prints `13:45:30`;
  `LocalDateTime.of(2026, 12, 28, 9, 5, 0)` prints `2026-12-28T09:05:00`, and
  its `toLocalDate`/`toLocalTime` print `2026-12-28` and `09:05`. The debug
  loader rebuilds from the changed sources.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round sixty-two: collection equality, Comparable sort, initialiser logs (2026-12-28)

Mission: close the framework problems that stopped Wikipedia at its Room database
schema check and stopped okhttp's static initialiser in Wikipedia and LibreTube.

* **Abstract collection equality in `src/jnibase.c`.** `java.util.AbstractCollection`,
  `AbstractSet`, `AbstractList` and `AbstractMap` now have Java's own `equals`
  and `hashCode` bodies over `iterator()`, `size()` and `entrySet()`. Kotlin's
  `SetBuilder`/`MapBuilder` inherit equality from these classes; before, the
  call fell to `Object.equals` (identity). `AbstractCollection.contains` also
  looped forever after the iterator ended because `RETZ(0)` only sets the
  return value; every exit now returns.
* **Fill rows do not shadow parent methods in `src/jnienv.c`.** `LinkedHashSet`
  had a `kObject` fill row after `java.util.HashSet`, which put `obj_equals` on
  the child and hid `HashSet`'s set-comparing `equals`. A fill row now skips a
  member that a non-Object ancestor already answers with real code. Room's
  schema check compares `LinkedHashSet`s of foreign keys and indexes; it
  reported "Pre-packaged database has an invalid schema" for two sets that
  printed identically.
* **Natural sort uses `Comparable.compareTo`.** `Collections.sort(List)` used
  `toString()` strings for its natural order. okio's `Options$Companion.of`
  sorted its BOM `ByteString`s, then `Collections.binarySearch` did not find
  them, so `ArrayList.set(-2, ...)` threw `IndexOutOfBoundsException` from
  `_UtilCommonKt`'s static initialiser in both Wikipedia and LibreTube.
* **Failed static initialisers log the reason.** `dexvm.c` now prints the
  pending exception class and message (`apak_jniExceptionLogKeep` in
  `jnienv.c`, declared in `jni.h`) and keeps it pending for the caller.
* **Corpus check (rebuilt debug loader, 6 s per app).** Wikipedia draws with
  0 uncaught exceptions and 51.3k interpreted calls; the Room "invalid schema"
  stop is gone and its one called member left is `java.text.Normalizer`
  (returns null). org.tasks draws at 297k interpreted calls with 0 uncaught.
  KDE Connect draws with 0 uncaught at 35.5k calls. fdroid draws at 129k calls
  with 0 unimplemented members. LibreTube's `_UtilCommonKt` initialiser now
  succeeds; the next stop is a null receiver in okhttp during
  `RetrofitInstance`'s initialiser.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 440 PASS lines (was 433), 0 FAIL.
  Section 13q adds 6 checks with C `AbstractSet`/`AbstractMap` subclasses
  (`TestSet`, `TestMap`): equal sets ignore order, a different member is
  unequal, equal sets hash alike, equal maps ignore insertion order, a missing
  key is unequal, equal maps hash alike. Section 13r adds 1 check that
  `Collections.sort` orders `Comparable` elements by `compareTo`.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round sixty-three: Normalizer, Month/DayOfWeek, SQL defaults, formatters (2026-12-28)

* **`java.text.Normalizer`.** `normalize(CharSequence, Form)` and
  `isNormalized` with the four `Normalizer$Form` constants. NFC and NFD are
  real for the Latin-1 Supplement precomposed letters (53 pairs: vowels with
  accents and diaeresis, c-cedilla, n-tilde, y-acute, y-diaeresis); other
  characters pass through. NFKC and NFKD use the same canonical mapping.
* **`java.time.Month` and `DayOfWeek`.** The 12 month and 7 day enum
  constants are real objects with `name`, `toString`, `ordinal`, `getValue`,
  `of`, `values`; `LocalDate.getMonth()` and `LocalDate.getDayOfWeek()` return
  them (1970-01-01 is a Thursday, Monday = 0 internally).
* **`java.time` conversions for kotlinx-datetime.**
  `LocalTime.ofNanoOfDay(J)` and `toNanoOfDay()J`; `LocalDateTime.atZone(ZoneId)`
  now returns a real `ZonedDateTime` with `toInstant()`, `toEpochSecond()`,
  `getNano()`, `toLocalDateTime/Date/Time`, `getZone()`, `toString`, `now` and
  `of`, and `LocalDate.atStartOfDay(ZoneId)` returns `ZonedDateTime`.
  `ZoneId.getRules()` returns a `java.time.zone.ZoneRules` whose
  `isFixedOffset()` is true and whose offset methods answer a `ZoneOffset`;
  `ZoneId.normalized()` returns that `ZoneOffset`, so kotlinx-datetime's
  `currentSystemDefault()` cast succeeds. Fixed-offset ids (`+02:00`, `-05:30`)
  are parsed; named zone ids convert as UTC because there is no zone database.
  `ZoneOffset.getTotalSeconds/getId/toString` read the offset, `ZoneId.equals`
  compares ids, and `Instant.EPOCH/MIN/MAX` statics exist.
* **`java.time.format`.** `DateTimeFormatter.ofPattern(String[, Locale])`,
  `ofLocalizedDate/Time/DateTime`, and `format(TemporalAccessor)` on
  `LocalDate`, `LocalTime`, `LocalDateTime`, `Instant` and `ZonedDateTime`
  with tokens `y M d h H m s S a E D G`, quoted literals and English names.
  `FormatStyle` has the four constants; `IsoChronology.INSTANCE` exists; and
  `DateTimeFormatterBuilder.getLocalizedDateTimePattern` answers US patterns
  (`M/d/yy`, `h:mm a`).
* **Framework small gaps.** `IntentFilter.getAction(int)` returns the actions
  in insertion order.
* **SQL `CREATE TABLE` defaults.** Column definitions now reach the column
  parser without `sqlTrimDup` stripping trailing quote characters, so
  `DEFAULT x''` stays `x''` in `PRAGMA table_info`. This removes the Room
  `WorkSpec` invalid-schema failure in tasks; the Application `onCreate` now
  runs, `org/tasks/caldav/iCalendar` initialises, and tasks' coroutine workers
  pass the kotlinx-datetime `TimeZone.currentSystemDefault()` and
  `TimeFormatterKt.timeFormat` paths.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 454 PASS lines (was 440), 0 FAIL.
  Section 13t adds 3 checks for Month/DayOfWeek; section 13u adds 7 checks:
  `LocalTime.ofNanoOfDay`/`toNanoOfDay` round-trip,
  `LocalDateTime.atZone(UTC).toEpochSecond()`, `ZonedDateTime.toInstant()`,
  `ZoneId.getRules().isFixedOffset()`, `IntentFilter.getAction(0)`, the
  `DEFAULT x''` PRAGMA value, and `DateTimeFormatter` formatting.
* **Corpus.** With the rebuilt debug loader, org.tasks draws with 0 uncaught
  exceptions at 260k interpreted calls (up from 135k, schema error gone; 2
  called members left: `KermitJulHandler.setFormatter` and
  `Intent.parseIntent`). Wikipedia draws at 41k calls with 0 unimplemented
  members and 0 uncaught; fdroid draws at 130k calls with 0 unimplemented and
  0 uncaught; Fossify Notes draws at 12k calls with 0 unimplemented and 0
  uncaught; KDE Connect draws at 35.4k calls with 0 uncaught.

Checks: host `jniservices_test`, the debug loader build and the corpus runs
above; no handheld run.

## Round sixty-four: SmartTube thumbnails (2026-12-28)

* **Glide image cache reads.** SmartTube's Browse screen drew its labels and
  cards but every thumbnail stayed black. Glide decodes a disk cache file by
  opening `RandomAccessFile(File, "r")`, calling `getChannel().map(...)` and
  reading the mapped `ByteBuffer`. `RandomAccessFile.<init>` only looked for a
  path when the argument was a String, so a `File` argument left the path null,
  the stream closed, and `FileChannel.map` returned a zero-filled buffer of the
  right size. The constructor now accepts either form (String or `File` through
  `getPath`/`toString`).
* **FilterInputStream.read(byte[]).** The one-argument read now calls
  `read(b, 0, b.length)` on the stream itself, as Java does, so a subclass
  override (Glide's `RecyclableBufferedInputStream`) runs instead of being
  bypassed by a direct call to the wrapped stream.
* **SmartTube result.** With the debug loader, a 42 s SmartTube run draws 1318
  frames at 1.7M interpreted calls with 0 unknown classes, 1 APK class without
  implementation and 0 unimplemented members. All 48 image decodes succeed (24
  PNG and 24 JPEG, 0 failures; before: 48 ok and 96 failed), and the last frame
  shows the real video thumbnails beside the sidebar. JsChallenge/PoToken and
  TV sign-in messages remain; no handheld run.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 456 PASS lines (was 454), 0 FAIL.
  Section 15 adds 2 checks: `RandomAccessFile(File, "r").length()` and
  `FileChannel.map` returning the cached file's first byte.

Checks: host `jniservices_test`, the debug loader build and the SmartTube run
above; no handheld run.

## Round sixty-five: RecyclerView layout parent and ExecutionException cause (2026-12-29)

Mission: close the two app-level stops in Markor and Audiobook.

* **RecyclerView layout manager back-reference in `src/jnibase.c`.** The C
  `RecyclerView.setLayoutManager` shim stored `mLayout`/`mLayoutManager` on the
  RecyclerView but did not set `mRecyclerView` on the LayoutManager, which
  AndroidX's Java `setLayoutManager` does through `setRecyclerView(this)`. Markor's
  ViewPager2 then called `LayoutManager.getLayoutDirection()`, whose Java body
  reads `mRecyclerView.getLayoutDirection()`, and threw on the null receiver.
  The shim now stores the parent and clears the old layout manager's reference.
* **ExecutionException cause in `src/jnibase.c`.** `java.util.concurrent.ExecutionException`
  replaced its constructors with no-ops and overrode `getCause()` with `null`,
  so Audiobook's `Application.onCreate` caught an `ExecutionException` whose
  `cause` was null and crashed on the Kotlin `cause!!` check. The constructors
  now use Throwable's cause/message handling and the class inherits
  `Throwable.getCause()`.
* **Corpus check (rebuilt debug loader, 8 s per app).** Markor no longer throws
  from `RecyclerView` layout: MainActivity starts `IntroActivity` and draws 432
  frames (9,381 interpreted calls). Audiobook's `Application.onCreate` no longer
  throws; MainActivity draws 307 frames (1.7M interpreted calls). Remaining
  app-level gaps seen in those logs: Markor's `AssetManager.openFd` null receiver
  in `DeviceProfileWriter`, and Audiobook's `CharsetDecoder.onMalformedInput`
  null receiver from the missing `Charset.newDecoder`.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 466 PASS lines, 0 FAIL. Section 17
  adds 4 checks: `RecyclerView.setLayoutManager` accepts a layout manager and
  stores the RecyclerView in `mRecyclerView`; `ExecutionException(Throwable)`
  constructs and `getCause()` returns the cause it was given.

Checks: host `jniservices_test`, the debug loader build and the Markor/Audiobook
runs above; no handheld run.

## Round sixty-six: Base64, copy options, logging, Instant, CertificateFactory and MediaSession (2026-12-29)

Mission: close the remaining framework gaps seen in the fresh corpus runs.

* **`android.util.Base64` in `src/jnibase.c`.** `encode` and `encodeToString`
  now produce real Base64 text and byte arrays for `DEFAULT`, `NO_PADDING`,
  `NO_WRAP`, `CRLF` and `URL_SAFE`. `decode` accepts the String and byte-array
  overloads, including flags and URL-safe input without padding.
* **`StandardCopyOption` and `LinkOption` names.** The three copy-option
  constants and the link-option constant answer their `name()` and `toString()`
  through the shared enum `toString` path.
* **`LogManager` and `Logger` sharing.** `Logger.getLogger`, `getAnonymousLogger`,
  `LogManager.getLogger`, `addLogger` and `getLoggerNames` now use one cached
  Logger per name, so repeated lookups return the same object instead of a new
  one each time.
* **`Instant.now` clock.** `now()` uses the millisecond real-time clock
  (`clock_gettime(CLOCK_REALTIME)`) instead of whole seconds multiplied by 1000,
  so `toEpochMilli()` reports a real wall-clock millisecond value while the ISO
  text form stays unchanged.
* **`CertificateFactory` and `Certificate` state.** The factory keeps its
  requested type, reads the certificate bytes from the stream into a
  `Certificate` whose `getType`/`getEncoded`/`toString` answer real data,
  returns an `ArrayList` for `generateCertificates`, supplies a `CertPath` for
  `generateCertPath`, and answers a named `AndroidRT` `Provider`. The Provider
  name/info/version getters now return their stored fields instead of falling
  through to null.
* **`MediaSession`, `MediaController` and `PlaybackState` stubs.** A session now
  keeps one stable token, its active flag, and a non-null controller that carries
  the same token and package name. `getTransportControls` and`getPlaybackState`
  are stable objects. `PlaybackState.Builder` stores state, position, playback
  speed, actions, buffered position and active queue, and its getters read those
  stored values back.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 491 PASS lines (was 466), 0 FAIL.
  New checks in section 17b cover Base64 flags and byte overloads,
  `StandardCopyOption` names, shared `LogManager`/`Logger` lookup and logger
  names enumeration, real `Instant.now().toEpochMilli()`, CertificateFactory
  type/bytes/provider, and stateful MediaSession/MediaController/PlaybackState
  behavior.

Checks: host `jniservices_test` and the debug loader build; corpus runs were
not repeated. No handheld run.

## Round sixty-seven: AssetFileDescriptor assets and CharsetDecoder streams (2026-12-29)

Mission: fix the null receivers that stopped Markor's profile installer and
Audiobook's text decoder.

* **Staged and APK asset loading in `src/jnibase.c`.** `AssetManager.open` and
  `openFd` now read `assets/<name>` from the staged app root first and from the
  APK zip otherwise. Names with `..` segments or backslashes are rejected.
* **`AssetFileDescriptor` stream.** `AssetManager.openFd(String)` returns an
  `android.content.res.AssetFileDescriptor` that reports the asset length and
  zero start offset, and whose `createInputStream()` returns a stream with the
  asset bytes. A missing asset throws `java.io.FileNotFoundException`. This
  removes Markor's null receiver in
  `androidx/profileinstaller/DeviceProfileWriter.openStreamFromAssets`.
* **`CharsetDecoder` and error actions.** `Charset.newDecoder()` creates a
  decoder with `REPORT` actions and the replacement text U+FFFD.
  `CodingErrorAction.REPORT/IGNORE/REPLACE` exist with `toString`, `equals`
  and `hashCode`. `CharsetDecoder.onMalformedInput` and
  `onUnmappableCharacter` return the same decoder. The decoder implements
  UTF-8, ISO-8859-1, US-ASCII and UTF-16 variants with `REPLACE`, `IGNORE` and
  `REPORT` malformed handling, partial UTF-8 underflow, output overflow and
  `CoderResult` predicates and `throwException`.
* **Shared byte and character buffers.** `ByteBuffer.wrap(byte[])` now shares
  the Java array, and `array()`/`arrayOffset()` report that backing array.
  `CharBuffer.wrap(char[],int,int)` shares the Java character array, with
  `slice`, `position`, `limit`, `remaining` and `toString` support. This removes
  Audiobook's null receiver on `CharsetDecoder.onMalformedInput`.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 502 PASS lines (was 491), 0 FAIL.
  New checks in section 17c cover staged `AssetManager.openFd` with
  `getLength` and `createInputStream`, `CodingErrorAction.REPLACE`,
  `Charset.newDecoder`, `onMalformedInput`, `onUnmappableCharacter`, UTF-8
  decoding into a caller `CharBuffer`, and replacement of malformed input.
* **Corpus reruns.** Markor now draws 454 frames, has no
  `DeviceProfileWriter`/`openFd` failure and reports 25 unimplemented members
  (4 called), including `BitSet.valueOf([B)` which leads to a later
  `BitSet.get` null receiver in `Encoding.readUncompressedBody`. Audiobook now
  draws 406 frames, has no `onMalformedInput`/`CharsetDecoder` failure and
  reports only `ConditionVariable.block`/`open` as unimplemented (2 called).
  No handheld run.

Checks: host `jniservices_test`, the debug loader build and host corpus runs.

## Round sixty-eight: fresh corpus gaps and Deflater streams (2026-12-29)

Mission: close the largest gaps seen in fresh corpus logs after Round sixty-
seven, including the follow-on gaps that appeared when those fixes worked.

* **`BitSet` byte and long forms in `src/jnibase.c`.** `BitSet.valueOf(byte[])`,
  `valueOf(long[])`, `toByteArray()` and `toLongArray()` now use the same
  little-endian bit layout as Java. This removes Markor's null receiver in
  `Encoding.readUncompressedBody`.
* **Accessibility actions and ViewPager2.**
  `AccessibilityNodeInfo$AccessibilityAction` has its constructor,
  `getId()`/`getLabel()` and all 21 framework action constants with their SDK
  ids. `ViewPager2.getAccessibilityDelegate()` returns a framework delegate.
  This closes Markor's 25 unimplemented members (4 called).
* **`WeekFields` and `Bundle` int arrays.** `WeekFields.of(Locale)` and
  `of(int,int)` answer their first day and minimal days, with `en_US` Sunday
  and 1 day; this removes Fossify Clock's null receiver.
  `Bundle.putIntArray`/`getIntArray` round-trip integer arrays for libretorrent.
* **Small framework gaps.** `AccelerateInterpolator(float)` uses the
  `t^(2*factor)` curve, `Dialog.requestWindowFeature(int)` accepts a feature,
  `EmojiConsistency.getEmojiConsistencySet()` returns a set, and
  `View.getDisplay()` returns the runtime display. These close the gallery,
  keyboard and Compose startup gaps.
* **Logging handlers and formatters.** `java.util.logging.Handler` stores its
  formatter, `Formatter` and `SimpleFormatter` implement `format` and
  `formatMessage`, and `LogRecord` stores its level, message, logger name,
  thrown value and parameters. This removes tasks'
  `KermitJulHandler.setFormatter` gap.
* **`Deflater` and `DeflaterOutputStream`.** The existing host zlib bridge
  now loads `deflateInit2_`, `deflate`, `deflateEnd` and `deflateReset`.
  `Deflater` implements its constructors, input, output, finish, reset and
  counters; `DeflaterOutputStream` writes compressed bytes to its stream and
  finishes on close. The `Deflater` constants are defined. This removes the
  three follow-on gaps in Markor's profile installer.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 521 PASS lines (was 502), 0 FAIL.
  Section 17d adds 19 checks for BitSet bytes, accessibility actions,
  ViewPager2, WeekFields, Bundle int arrays, the interpolator, dialog
  features, EmojiConsistency, View.getDisplay, logging formatters and a
  Deflater/DeflaterOutputStream/Inflater round-trip.
* **Corpus reruns.** Gallery draws 467 frames, keyboard draws 461 frames, and
  Fossify Clock draws 459 frames; all report 0 unimplemented members and 0
  exceptions. Markor draws 452 frames with 0 unimplemented members and 0
  exceptions (was 25 unimplemented, 4 called, with a BitSet null receiver).
  libretorrent draws 432 frames with 0 unimplemented members (was
  `Bundle.getIntArray`); its remaining exceptions are the existing
  `FragmentManager` and `getClass` failures. tasks draws 381 frames and reports
  only `Intent.parseIntent` (was 2 called, including `setFormatter`). KDE
  Connect draws 1 frame and reports only `getLocalSavedStateRegistryOwner`
  (was 2 called, including `View.getDisplay`); its startup exceptions remain.
  fr.neamar.kiss did not finish within 8 s, so its report is not available.
  No handheld run.

Checks: host `jniservices_test`, the debug loader build and host corpus runs.

## Round sixty-nine: panel mode, condition variables and media details (2026-12-29)

Mission: close the next null receivers and unimplemented members seen in fresh
logs from the music player, Audiobook and Fossify Notes, including the gaps
that appeared after the first fixes.

* **Display mode in `src/jnibase.c`.** `Display.getMode()` now returns the
  panel's `Display$Mode` instead of null, and `getSupportedModes()` answers a
  one-element array with that mode. `Display$Mode` implements its constructors,
  `getModeId`, `getPhysicalWidth`, `getPhysicalHeight`, `getRefreshRate`,
  `getAlternativeRefreshRates`, `getSupportedHdrTypes`, `equals`, `hashCode`
  and `toString`. This removes the music player's `getPhysicalWidth` null
  receiver.
* **ConditionVariable.** `android.os.ConditionVariable` uses a native mutex
  and condition variable for `block()`, `block(timeout)`, `open()` and
  `close()`, with both boolean and void timeout overloads. This closes
  Audiobook's two called members.
* **Media details.** `Spatializer.getImmersiveAudioLevel()` answers 0,
  `TelephonyManager.getNetworkCountryIso()` answers an empty string, and
  `PlaybackState$CustomAction` plus its `Builder` keep their action, label,
  icon and extras. `PlaybackState$Builder.addCustomAction` returns the builder.
  These close the music player's follow-on gaps.
* **SQLite scalar queries.** `rawQuery` and `rawQueryWithFactory` now answer
  `SELECT changes()`, `SELECT total_changes()` and
  `SELECT last_insert_rowid()` as a one-row cursor. Insert, update and delete
  paths track the row counts. This removes the `rawQueryWithFactory(...) must
  not be null` failure in Fossify Notes.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 539 PASS lines (was 521), 0 FAIL.
  Section 17e adds 18 checks for the display mode, ConditionVariable, media
  custom actions and the SQLite scalar query.
* **Corpus reruns.** The music player draws 447 frames with 0 unimplemented
  members and no `getPhysicalWidth` failure (was a null receiver, then 6
  unimplemented members, 4 called). Audiobook draws 328 frames with 0
  unimplemented members (was `ConditionVariable.block/open`); its preferences
  JSON thread exceptions remain. Fossify Notes draws 452 frames with 0
  unimplemented members and no `rawQueryWithFactory` failure. No handheld run.

Checks: host `jniservices_test`, the debug loader build and host corpus runs.

## Round seventy: parsed intents, bundle extras and character buffers (2026-12-29)

Mission: close the remaining gaps in the fresh Tasks and KISS logs, including
the follow-on calls KISS made after the first fixes.

* **Intent.parseIntent.** The static parser reads `action`, `data`,
  `mimeType`, `targetPackage` and `targetClass` from the `<intent>` element,
  builds the component when a target class is present, and reads nested
  `<extra>` elements from the compiled XML tree. `Intent` now keeps `data`,
  `dataString` and `type` values, with the matching late getters and setters.
* **Resources.parseBundleExtra.** The instance method reads `name` and `value`
  from the attribute set, resolves typed references, and stores the value in
  the bundle.
* **Launcher and process APIs.** `Process.myUserHandle()` answers a real
  `UserHandle`. `LauncherApps.getApplicationInfo(String, int, UserHandle)`
  answers an `ApplicationInfo` with the requested package name, and the class
  also answers `isPackageEnabled` and `getActivityList`.
* **Characters and buffers.** `Character.codePointCount(CharSequence, int,
  int)` and `Character.codePointAt(CharSequence, int)` count UTF-16 surrogate
  pairs as one code point. `CharBuffer.allocate(int)` creates a writable
  buffer, and `CharBuffer.put(char[])` plus `put(char[], int, int)` write
  characters into it.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 554 PASS lines (was 539), 0 FAIL.
  Section 17f adds 15 checks for these APIs.
* **Corpus reruns.** Tasks draws 374 frames and reports 0 unknown classes and 0
  unimplemented members (was `Intent.parseIntent`). KISS does not finish within
  10 s, so no report is available; its log passes the new parse, launcher and
  buffer calls and shows `Character.getType(int)` as the next gap. No handheld
  run.

Checks: host `jniservices_test`, the debug loader build and host corpus runs.

## Round seventy-one: missing input streams and Audiobook preferences (2026-12-29)

Mission: find the cause of Audiobook's uncaught `preferences.json` corruption
errors and close the next gap shown after the fix.

* **FileInputStream failure.** The `FileInputStream(String)` and
  `FileInputStream(File)` constructors opened a missing or unreadable file
  without an error, so reads returned EOF from an empty stream. Audiobook's
  preferences reader caught no `FileNotFoundException` and treated the empty
  input as corrupt JSON. Both constructors now throw
  `java.io.FileNotFoundException` with the path, as Java does.
* **Persisted URI permissions.** `ContentResolver.getPersistedUriPermissions()`
  now answers an empty list, and `takePersistableUriPermission` plus
  `releasePersistableUriPermission` are accepted as no-ops. This removes the
  follow-on null receiver in Audiobook after the preferences fix.
* **Regression check.** `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 556 PASS lines (was 554), 0 FAIL.
  Section 17g adds 2 checks for the missing-file exception and the empty
  persisted-URI list.
* **Corpus rerun.** Audiobook draws 340 frames, reports 0 unknown classes and 0
  unimplemented members, and logs no preferences corruption, JSON parse errors
  or uncaught exceptions. No handheld run.

Checks: host `jniservices_test`, the debug loader build and host corpus runs.

## Round seventy-two: overlapping wide moves in the DEX VM (2026-12-29)

Mission: fix the cause of Fossify Calendar's Joda
`Invalid format: "1381575861203" is malformed at "61203"` exception.

* **Overlapping `move-wide`.** Joda `DateTimeFormatter.printTo` uses
  `move-wide v2, v1` to shift a long instant pair up by one register. The DEX
  VM copied the low word first (`R(A) = R(B)`), then copied the high word from
  the already overwritten register, so both halves became the low 32 bits of
  the instant. The bad year then formatted as a 13-digit date string that
  `DateTimeFormatter.parseDateTime` rejected. `move-wide`,
  `move-wide/from16` and `move-wide/16` now read both halves before writing
  them.
* **Regression check.** The DEX fixture adds an overlapping `move-wide v2, v1`
  with different halves. `dexvm_test` passes with 315 PASS lines, including
  `PASS: overlapWide`. `jniservices_test` passes with 556 PASS lines, 0 FAIL.
* **Corpus rerun.** Calendar draws 401 frames, reports 0 unknown classes and 0
  unimplemented members, and logs no `Invalid format` or uncaught exception.
  No handheld run.

Checks: host `dexvm_test`, host `jniservices_test`, the debug loader build and a
host Calendar run.

## Round seventy-three: Audiobook preferences regression guard (2026-12-29)

Mission: lock Audiobook's `preferences.json` startup fix with a test that opens
the file the way Audiobook does and rerun the app.

* **Runtime fix confirmed.** The Round seventy-one `FileInputStream` change in
  `src/jnibase.c` makes both constructors throw `java.io.FileNotFoundException`
  for a missing file, so Audiobook's preferences storage catches it and keeps
  its defaults instead of parsing an empty stream as JSON.
* **Smoke test.** Section 17g of `jniservices_test.c` now opens a missing
  `audiobookshelf/preferences.json` through `FileInputStream(File)` and checks
  the exception, and checks that an existing empty preferences file still opens
  and reads EOF. `jniservices_test` passes on a fresh test root:
  `SUCCESS: every service check passed` with 559 PASS lines (was 556), 0 FAIL.
* **Corpus rerun.** On a fresh data root with the rebuilt loader and a 6 s
  bound, Audiobook draws 76 frames, runs 476,178 interpreted calls, reports
  0 unknown classes and 0 unimplemented members, and logs no uncaught
  preferences/JSON exception. A run with an existing valid `preferences.json`
  also starts and draws without an exception. No handheld run.

Checks: host `jniservices_test`, the debug loader build and host Audiobook runs.

## Round seventy-four: Intent.parseIntent parser advancement (2026-12-29)

Mission: close the remaining `Intent.parseIntent` gap in Tasks with a smoke test
and rerun the app.

* **Tasks already clean.** A fresh Tasks run from the current source reports 0
  unknown classes and 0 unimplemented members, and logs no
  `Intent.parseIntent` failure; Round seventy already implemented the method.
  The remaining gap was semantic: `intent_parse` left the XML parser on the
  `<intent>` start tag and read nested `<extra>` elements directly from the
  tree. Android's `Intent.parseIntent` advances the parser through the element
  and stops on its matching `</intent>` end tag, reading each nested `<extra>`
  through the parser as it goes.
* **Parser fix.** `jnibase.c` now factors the pull-parser step into
  `xmlPullNextEvent`, and `intent_parse` loops through parser events until the
  matching `</intent>` end tag, parsing each `<extra>` start tag on the way.
* **Smoke test.** The fixture APK now carries `res/xml/shortcut.xml` with an
  `<intent>` shaped like Tasks' shortcut: action, `targetPackage`,
  `targetClass` and a nested typed int `<extra name="open_task" value="0">`.
  Section 17f of `jniservices_test.c` loads it through `Resources.getXml`,
  calls `Intent.parseIntent`, checks the action, component package and class,
  the nested extra's int value 0, and that the parser stops on `</intent>` and
  advances next to the shortcut's end tag. `jniservices_test` passes on a fresh
  test root: `SUCCESS: every service check passed` with 570 PASS lines (was
  559), 0 FAIL. `apkres_test` and `layoutinflate_test` also pass with the
  extended fixture.
* **Corpus rerun.** On a fresh data root with the rebuilt loader and an 8 s
  bound, Tasks draws 401 frames, runs 468,345 interpreted calls, reports 0
  unknown classes and 0 unimplemented members, and logs no uncaught or parse
  error. The saved frame is 2,764,816 bytes. No handheld run.

Checks: host `jniservices_test`, `apkres_test`, `layoutinflate_test`, the debug
loader build and a host Tasks run.

## Round seventy-five: SmartTube Browse screen, queue emptiness and Future casts (2026-12-30)

Mission: remove the SmartTube Browse-screen stops after the thumbnail fix.

* **`ValueAnimator.ofObject` in `src/jnibase.c`.** Leanback's
  `SearchOrbView.updateColorAnimator` builds its colour animation through
  `ofObject(TypeEvaluator, Object[])`. The method was missing, so `ofObject`
  returned null and `setRepeatCount` threw an NPE during `BrowseActivity`
  startup. The animator now keeps its last object value, releases it with the
  animator, and `getAnimatedValue()` returns it.
* **Queue `isEmpty()` in `src/jnibase.c`.** `ArrayBlockingQueue` and
  `ConcurrentLinkedQueue` registered `isEmpty()` with `abq_size`, which returned
  the element count instead of the boolean. The inverted answer made RxJava's
  `IoScheduler.CachedWorkerPool.get()` poll an "empty" queue forever at 100 %
  CPU before the Browse screen could draw. `isEmpty()` now answers true only
  when the queue has no elements.
* **Scheduled future type in `src/jnibase.c`.** The scheduler's returned
  `java/util/concurrent/ScheduledFuture` object did not implement Android's
  `java/util/concurrent/Future` interface, so RxJava background work failed
  with an undeliverable `ClassCastException`. The base interface table now
  makes `ScheduledFuture` and `RunnableFuture` implement `Future` (and
  `RunnableFuture` implement `Runnable`).
* **Result (debug host loader, 45 s SmartTube 32.97 arm64-v8a run).** BrowseActivity
  draws 1452 frames at 1280x720 with 0 uncaught exceptions, 0 unknown classes,
  0 unimplemented members and 24 successful Glide image decodes; the frame
  shows the sidebar, card rows and real video thumbnails. JsChallenge/PoToken,
  WebView sign-in and MediaCodec video playback remain open; no handheld run.
* **Regression check.** `jniservices_test` in the host test tree passes the
  new section 17h checks for queue emptiness, ScheduledFuture as Future and
  `ValueAnimator.ofObject`; its existing three `Class.getDeclaredMethod` checks
  still fail in this tree.

Checks: host `jniservices_test`, debug loader build and the SmartTube run
above; no handheld run.

## Round seventy-six: Java SurfaceView native renderer path (2026-12-30)

Mission: let a Java activity hand its Surface to a native renderer (the shape
Roblox, Unity-style shells and native engines inside Java activities use).

* **No Roblox APK was available.** No `com.roblox.client` APK was found in the
  project or the app corpus, so no real Roblox run was made. The change is
  verified by the Java game fixture only.
* **Native window for `SurfaceHolder.getSurface()` in `src/jnibase.c`.** A Java
  SurfaceView game that passes its Surface to native code had no
  `ANativeWindow` in the Java tier: `android_currentWindow()` was NULL, so
  `ANativeWindow_fromSurface` returned NULL and `eglCreateWindowSurface` was
  refused. Getting the Surface now issues the panel-sized native window once,
  before the app's surface callback returns, and marks the activity as using a
  native renderer.
* **The software and native display paths do not fight in `src/runner.c`.**
  The Java loop now opens its software SDL window after the first frame and
  skips it when the app actually called `ANativeWindow_fromSurface` (tracked in
  `src/androidshim.c`). A Java app that only holds a Surface, or draws through
  `lockCanvas`, still gets the software window. `surfaceDestroyed` is delivered
  at Java lifecycle teardown.
* **Java SurfaceView / GLSurfaceView class coverage in `src/jnibase.c`.**
  `SurfaceView` and `GLSurfaceView` accept the common Context/AttributeSet
  constructors, and the common GLSurfaceView configuration methods
  (`setEGLConfigChooser` overloads, preserve-context, debug flags, EGL factories)
  and SurfaceHolder `setFormat`/`setType` are named no-ops instead of missing
  members. Java `GLSurfaceView.Renderer` callbacks are still not driven and
  Java `GLES20` drawing remains stubbed; native EGL rendering is the supported
  route.
* **Regression check.** `java_game_test` passes the new checks that
  `getSurface` creates the `Surface`, `ANativeWindow_fromSurface` returns the
  window and marks the native path active. SmartTube 32.97 still opens its
  software UI window at 1280x720 on the host loader (12 s startup-limited run).

Checks: host `java_game_test`, debug loader build and the SmartTube host run;
no Roblox APK and no handheld run.

## Round seventy-seven: Real Roblox 2.750 startup and splash rendering (2026-12-31)

Mission: make the real Roblox 2.750.2046 APK start and draw its own UI on the
host loader, and keep the unavailable parts honest.

* **Real Roblox test set.** The staged `com.roblox.client-25104.apk` (version
  2.750.2046, x86_64 host libraries) was run with a Java UI window. Round
  seventy-six had no Roblox APK, so its note about Roblox is superseded.
* **`String.format` date/time conversions in `src/jnibase.c`.** Roblox's
  `qg/k` builds its User-Agent timestamp with `"%tFT%<tT.%<tLZ"` and a
  `Calendar`. `String.format` now supports the `<` relative argument flag and
  `%t` forms (`F`, `T`, `L`, `Q`, `Y`, `m`, `d`, `H`, `M`, `S`, and common
  names/zone forms) for `Calendar`, `Date`, `Long` and `Integer` arguments.
* **Other Roblox startup APIs in `src/jnibase.c`.** Added
  `java.net.URLEncoder.encode`, `String.CASE_INSENSITIVE_ORDER` (with a real
  case-insensitive comparator), `Proxy$Type.ordinal`, `Character.digit(II)`,
  `Character.isISOControl`, `Process.getStartElapsedRealtime`,
  `Build.SKU`/`Build.SOC_MODEL`, `NotificationManager.areNotificationsEnabled`,
  `ViewTreeObserver.removeOnDrawListener`, `java.time.Duration` factories and
  conversions, and no-op animation setters/`View.startAnimation`.
* **Zstd extraction path in `src/runner.c`.** Roblox's zstd-jni extracts a
  temporary `/tmp/libzstd-jni-...so` and calls `System.load` on it. When that
  temporary file is absent, the loader now substitutes the staged
  `libzstd-jni-*.so` that is already beside the APK libraries. Without it the
  `hu/n` static initializer failed and `ActivitySplash` never appeared.
* **Diagnostic stack in `src/dexvm.c`.** Exception reports now also print the
  current interpreted thread's stack, so a failure inside a framework method
  names its caller instead of only the last background calls.
* **Verified host result.** A clean 80 s windowed run (`ANDROIDPAK_JAVA_WINDOW=windowed`,
  `ANDROIDPAK_EXEC_THREADS=1`, 1280x720) ran 11,756,653 interpreted calls,
  loaded `libroblox.so`, set `ActivitySplash`'s content view, drew 4,282
  frames at 1280x720, and exited with status 0. The saved frame shows the
  Roblox splash logo and loading indicator on the 1280x720 panel. The run
  reported 0 unknown classes and 0 APK classes without implementation. Its
  remaining unimplemented calls were `NativeGLInterface.getActiveShaders`
  (native app method) and the animation methods added after that run.
* **Still open.** The splash window renders, but the native SurfaceView/EGL
  renderer and the authenticated main app screen are not reached on the host.
  `libroblox.so` still reports 43 missing symbols from `libmediandk.so` and
  `libOpenMAXAL.so` (MediaCodec/ImageReader/HardwareBuffer). No handheld run.
* **Regression check.** `jniservices_test` adds section 17i checks for every
  API above (607 PASS, the same 3 pre-existing `Class.getDeclaredMethod`
  failures); the new String.format, URLEncoder, calendar, Proxy, Character,
  Build/Process and Duration checks pass.

Checks: host `jniservices_test` (607 PASS), debug loader build, and the clean
Roblox host run above; no handheld run.

## Round seventy-eight: Roblox manifest metadata and VibratorManager (2026-12-31)

Mission: let the real Roblox 2.750.2046 startup get past Google Play
services and haptics with honest runtime APIs.

* **`ApplicationInfo.metaData` in `src/jnibase.c`.** `appInfoObject()` used to
  hand out an empty `Bundle`. It now parses the APK's `AndroidManifest.xml`
  `<application>` children and fills `metaData` from each `<meta-data>` entry,
  resolving resource values (such as
  `com.google.android.gms.version` = `@integer/google_play_services_version`)
  through `resolveAttr`, with string, integer, boolean and float types.
  Traced Roblox runs no longer stop on
  `GooglePlayServicesMissingManifestValueException`; `ph/g.call` now reaches
  `ph/k.e`, loads the native crashpad path, and in a later run logged
  `update_setting_to_app_bridge_end` and `load_setting_end`.
* **`VibratorManager` in `src/jnibase.c`.** API 31's `vibrator_manager`
  service now returns an `android/os/VibratorManager` instead of null, and
  `Context.VIBRATOR_MANAGER_SERVICE` is defined. `getDefaultVibrator()` and
  `getVibrator(int)` answer the existing `Vibrator` object (which honestly
  reports `hasVibrator() == false` on this handheld), `getVibratorIds()` is
  empty, and the vibrator-state listener registration calls are no-ops.
  `getSystemService(Class)` checks `VibratorManager` before `Vibrator`.
* **Still open.** Fresh Roblox runs after these changes were not fully stable:
  some runs reached splash and settings loading, while others failed early in
  class initialisation with `NoClassDefFoundError` for unrelated classes
  (for example `ut/i0` or `wt/l`) and were followed by `LoggingProtocol`
  failures. The VibratorManager path was not exercised by a successful run
  after the change: those follow-up runs either failed in class initialisation
  before haptics or did not reach it. The native SurfaceView/EGL main app
  screen is still not reached.

Checks: debug loader build after the `jnibase.c` changes; `jniservices_test`
607 PASS with the same 3 pre-existing `Class.getDeclaredMethod` failures. No
handheld run.

## Round seventy-nine: stop a pending exception poisoning class initialisers (2026-12-31)

Mission: remove the intermittent `NoClassDefFoundError` failures that blocked
Roblox startup in Round seventy-eight.

* **Root cause.** When a thread already had a pending Java exception,
  `ensureInit()` could still start another class's `<clinit>`. `execMethod()`
  stopped at once because of that existing exception and `ensureInit()` marked
  the new class as permanently failed. Every later use of that class then
  failed with `NoClassDefFoundError`, for example `td/q`, `d9/j` or `ut/i0`,
  even though its own code was fine. An exception thrown on a worker thread
  using the main JNI environment made the race more likely.
* **`src/dexvm.c`.** `ensureInit()` now returns without starting `<clinit>`
  when the thread has a pending exception. The caller still sees that original
  exception, and the class stays uninitialised instead of being poisoned. A
  failed initialiser with no pending exception now prints the last calls for
  diagnosis.
* **`src/jnienv.c`.** `apak_jniThrow()` never drops a throw silently: if the
  requested exception class or `Throwable` cannot be created, it falls back to
  a plain `Throwable` object and still sets it pending.
* **`src/jnibase.c`.** Calls made from shims running on Java worker threads no
  longer pass the main JNI environment: `AccessController.doPrivileged`,
  `Thread.run`, `Executor.execute`, executor thread creation, `AsyncTask`
  progress publishing, `Properties.stringPropertyNames`, `MediaPlayer` and
  `VideoView` data sources, and toolbar menu inflation now use the caller's
  environment. `Executor.execute` also logs and clears a failed runnable's
  exception, as Android's executor does not throw it back to the caller.
* **Result.** Six fresh Roblox host runs (ui41 to ui46) all exited 0 with no
  `static initialiser` failures and no `NoClassDefFoundError`, each running
  950k to 1M interpreted calls in 8 seconds. Earlier full 20-second runs on
  this build completed with about 1.95M to 2.02M interpreted calls. This replaces
  the intermittent failures seen before the fix.
* **Still open.** The native SurfaceView/EGL main game screen is not reached;
  Roblox still stays on the splash flow. No handheld run.

Checks: debug loader build; `jniservices_test` 607 PASS with the same 3
pre-existing `Class.getDeclaredMethod` failures. No handheld run.

## Round eighty: WhatsApp startup (2026-12-31)

Mission: make WhatsApp 2.27.1.71 start on AndroidRT.

* WhatsApp is a large Java app with Firebase/Google Play Services and a native
  superpack loader. Host run reached Application.onCreate but failed with
  `AppContext.set has not been invoked`, after `attachBaseContext` hit a
  `StackOverflowError` in the app's own Context subclass: its `getFilesDir()`
  override calls a helper that calls back into the same override through the
  native method WhatsApp binds under that name. AndroidRT cannot break that
  native callback recursion without removing native binding for the whole app,
  so WhatsApp stays a known blocker for now.
* Added `ReentrantLock.<init>(boolean)` as a no-op (WhatsApp constructs one
  with a fairness flag during startup) and made `ContextWrapper.getBaseContext()`
  return the base context passed to `attachBaseContext` instead of `this`, which
  removes a self-delegation loop for apps that wrap a context.
* `Charset.newEncoder()` is now implemented (see Round eighty-one).
* Checks: debug loader build; `jniservices_test` Class.getDeclaredMethod
  checks pass after the fix. No handheld run.

## Round eighty-one: CharsetEncoder and Class.getDeclaredMethod (2026-12-31)

Mission: keep improving AndroidRT so real apps work better.

* Implemented `java.nio.charset.CharsetEncoder`: `Charset.newEncoder()` now
  returns an encoder with `encode`, `flush`, `reset`, `charset`,
  `onMalformedInput`, `onUnmappableCharacter`, `malformedInputAction`,
  `unmappableCharacterAction`, `replaceWith`, `replacement`,
  `averageBytesPerChar`, `maxBytesPerChar`. It encodes UTF-8, ISO-8859-1,
  US-ASCII, UTF-16, UTF-16BE and UTF-16LE, and reports malformed or unmappable
  input the same way `CharsetDecoder` does. WhatsApp called `newEncoder()`
  during startup; it used to return null.
* Fixed `Class.getDeclaredMethod` / `Class.getMethod` so a `Class[]` holding
  something that is not a class object is skipped, not read through a stale
  class pointer. The `jniservices_test` check that covers this now passes.
* Checks: host loader build; full `jniservices_test` passes every service
  check. No handheld run.

## Round eighty-two: English default locale, UI reflow and text input (2026-12-31)

Mission: make AndroidRT open in English by default and follow JukaHub's
interface language, make Java-app UI render correctly after view changes, and
make selectable text and keyboard input work for text fields.

* **Locale.** `src/device.c`/`device.h` now provide one locale source for
  every layer: `ANDROIDPAK_LANG` (set by JukaHub from `uiLanguageCode()` in
  `player/androidpak.go`), then `JUKAHUB_LANG`, then `LC_ALL`/`LANG`, then
  `en_US`. JukaHub's codes normalise to Android's `language_REGION` form
  (`en` → `en_US`, `pt-BR` → `pt_BR`, `zh-CN` → `zh_CN`), and `C`/`POSIX`
  resolves to English without falling through to a lower-priority variable.
  `apak_jniLocale`, `Locale.getDefault()`, `LocaleList`,
  `Configuration.getLocale()`/`getLocales()`, `AConfiguration`, system
  properties (`ro.product.locale/language/region`,
  `persist.sys.locale/language/country`), Godot's locale and
  `resources.arsc` all read it. `src/apkres.c` decodes locale-qualified
  type chunks (two-letter and packed three-letter language codes), ranks the
  matching language/country above the default configuration, falls back to the
  default when no chunk matches, and `apak_resSetLocale` switches a table.
  `player/apkstore_axml.go`'s label picker prefers the JukaHub language, then
  the default, then English, then any.
* **UI rendering.** Wrapped text breaks before an overflowing glyph and handles
  `\r`/`\r\n`; `android:textColorHint` and `setHintTextColor` drive the hint
  ink; an EditText with no background draws an underline in its text or hint
  colour. View mutations (`setText`, `setTextSize`, `setTextColor`,
  `setHint`, `setPadding`, `setVisibility`, backgrounds, orientation,
  `addView`, ...) request a window layout, so the next frame reflows instead of
  keeping stale geometry. A programmatic EditText defaults to single-line text
  input.
* **Selectable/editable text.** An EditText's `getText()` returns a real
  `SpannableStringBuilder`-backed `Editable` kept in sync with the view.
  `Editable.insert/delete/replace/append` notify `TextWatcher`s, selection and
  caret are tracked and painted (the selection highlight blends over the text
  and background), and a touch taps or drags to place the cursor and select a
  range. `View.requestFocus/hasFocus/isFocused/clearFocus` are real, and
  `InputMethodManager.showSoftInput/hideSoftInputFromWindow/toggleSoftInput/isActive`
  drive the keyboard.
* **Keyboard input.** Focusing an EditText opens an on-screen keyboard at the
  bottom of the framebuffer: d-pad moves, A/DPAD_CENTER presses, B/Back hides,
  X deletes, Y types a space, Start sends Enter, Select switches between letters
  and symbols, and Shift uppercases. Touching a key presses it. Physical keys
  type into the focused field, d-pad/Home/End move the cursor, Backspace/Delete
  edit, Enter fires `OnEditorActionListener` in single-line fields and inserts
  a newline in multiline fields, and Copy/Cut/Paste use a real clipboard
  (`ClipboardManager`, `ClipData`, `ClipData.Item`,
  `ClipDescription`).
* **Checks.** `apkres_test` adds a German-localized string chunk and checks
  locale selection/fallback through `apak_resSetLocale` and
  `ANDROIDPAK_LANG=de`. `layoutinflate_test`, `apkdraw_colour_test` and
  `jniservices_test` pass; sections 17l–17o of `jniservices_test.c` cover the
  English default/JukaHub locale, UI reflow, hint colour, selection/caret/
  keyboard rendering, controller and soft-keyboard typing, physical keys, IME
  show/hide, touch cursor/drag selection, TextWatchers/`Editable`, selectable
  TextView and the clipboard. No handheld run.

## Round eighty-three: Character categories and code points (2027-01-01)

Mission: close the next F-Droid app gap from the KISS logs, where
`Character.getType(int)` was the missing member that kept the launcher from
finishing its startup.

* **`src/jnibase.c`.** `java.lang.Character` now has `getType(int)` and
  `getType(char)` with Java's Unicode general-category constants: ASCII and
  Latin-1 are classified exactly (letters, digits, separators, punctuation,
  symbols, controls, surrogates), the usual category ranges cover CJK, Hangul,
  combining marks, format characters, private use and common punctuation, and
  the remaining BMP code points fall back to the runtime's own letter/digit
  test. Invalid code points answer `UNASSIGNED` (0), as Java does.
* **Constants and helpers.** All 30 category constants plus `MIN_RADIX`,
  `MAX_RADIX`, `MIN_CODE_POINT`, `MAX_CODE_POINT`, `MIN_VALUE`, `MAX_VALUE`,
  `SIZE` and `BYTES` are registered as static fields and initialized at startup
  (`defineCharacterConstants`). New methods: `isValidCodePoint`,
  `isBmpCodePoint`, `isSupplementaryCodePoint`, the `(I)` overloads of
  `isLetter`, `isDigit`, `isLetterOrDigit`, `isAlphabetic`, `isWhitespace`,
  `isSpaceChar`, `isUpperCase`, `isLowerCase`, `toUpperCase`, `toLowerCase`,
  `highSurrogate`, `lowSurrogate`, `toCodePoint`, `toChars(int, char[], int)`,
  `forDigit`, `reverseBytes`, `toString(int)`, `isJavaIdentifierStart` and
  `isJavaIdentifierPart`.
* **Checks.** `tests/smoke/jniservices_test.c` section 17p adds 24 checks for
  the category table, the static constants, the code-point range predicates,
  surrogate round-trip, `toString(int)`, case conversion, `forDigit`,
  `reverseBytes` and the identifier tests. All 24 pass. The Windows host build
  reports the same 9 unrelated pre-existing failures before and after the
  change (CertificateFactory, staged AssetFileDescriptor, DeflaterOutputStream
  and `Proxy$Type.ordinal`, which need the Linux host fixtures), with PASS lines
  rising from 671 to 695. No real KISS APK run and no handheld run: no APK is
  present in this tree and the Java-tier host loader is Linux-only.

## Round eighty-four: SmartTube controller focus and TV key navigation (2027-01-01)

Mission: make a TV app such as SmartTube usable with the handheld's controller.
Its Browse screen is a Leanback card grid and has no touch input.

* **D-pad focus traversal in `src/jnibase.c`.** The framework `ViewGroup` key
  dispatch did not route keys to a focused child, so the content root saw a
  key and Leanback's focused cards never did. `View.dispatchKeyEvent` now hands
  the key to the focused descendant first, as Android does. When no view
  handles a D-pad key, the window finds the nearest focusable view in that
  direction (cross-axis distance is weighted so a card row stays on its row)
  and focuses it. A focused clickable view is clicked by DPAD_CENTER, ENTER or
  a gamepad A press, with one press making one click.
* **Focus state and drawing.** `hasFocus()` now walks up the focused view's
  ancestors (a grid reports focus when a card is focused), `isFocusable()`
  answers the real state, `setSelected`/`isSelected` keep their value, and a
  newly created view state starts enabled as its comment already said. A
  focused non-text view draws a blue focus ring, so the controller's position
  is visible when the app draws no highlight of its own.
* **Checks.** `tests/smoke/jniservices_test.c` section 17q adds 13 checks: a
  card row plus a lower card, focus movement in all four D-pad directions,
  `hasFocus()` on the root and row, the ring pixels, clicking the focused card
  with gamepad A and Enter, focus following to the lower card, and
  `setSelected`/`isSelected` round-trips. All 13 pass; the Windows host
  `jniservices_test` reports 708 PASS lines (was 695) with the same 9 unrelated
  pre-existing failures. No SmartTube APK run and no handheld run: the Java-tier
  host loader is Linux-only and this tree has no SmartTube APK.
* **Still open for SmartTube.** Video playback still has no decoder
  (`MediaCodecList` answers an empty list and `MediaCodec` has no
  implementation), the WebView bridge cannot run SmartTube's sign-in
  JavaScript, and its J2V8 PoToken solver needs a `node` helper that the
  handheld does not provide. This round improves browsing the grid, not video
  playback.

## Round eighty-five: AndroidRT JIT lookahead memory limits (2027-01-01)

Mission: keep the JIT from filling a 1 GB handheld with executable pages.

* **Compiled code size cap.** `src/dexvm.c` now tracks the total bytes of
  executable code handed out by `dexJitCompile`. Lookahead stops compiling
  callees once that total reaches 4 MiB (`JIT_CODE_BUDGET`), in addition to the
  existing 1024-method and 24-per-method limits. Methods still compile on
  their first call; only lookahead is capped. `ANDROIDRT_JIT_CODE_BUDGET` sets
  a different byte ceiling.
* **Low-memory cutoff.** Lookahead is off when the host has less than 256 MiB
  of `MemAvailable` in `/proc/meminfo`, checked on each lookahead start.
  `ANDROIDRT_JIT_LOW_MEM=1` forces that state for tests. The JIT report line
  now includes the current KiB of compiled code.
* **Checks.** `gcc -fsyntax-only src/dexvm.c` is clean. A temporary 60-method
  direct-call APK on the Windows host gives 24 lookahead compiles normally,
  0 with `ANDROIDRT_JIT_LOW_MEM=1`, and 1/7/13 with
  `ANDROIDRT_JIT_CODE_BUDGET` set to 4096/6000/8192 bytes. The `/proc/meminfo`
  reader itself was not run on Linux, and no handheld run was made.

## Related

* [Windows apps](WINDOWS_APPS.md) — the same integration pattern for Wine.
* [Game profiles](GAME_PROFILES.md) — the display and power model both reuse.
* [PortMaster ports](PORTMASTER.md) — where WestonPack comes from.
