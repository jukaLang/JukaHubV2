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
  and what AndroidRT can and cannot run. An install shows its progress on the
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
and draw); a font style and `clickable` are each logged once and left at their
default; a layout id that is not a layout in the table, or a layout file that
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
  the default), `<layer-list>` and `<ripple>` (their items, composited),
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
panel. The Notes app's window was black until this: its theme inherits
`Theme.Material`, and the app draws its own page in code on top of it.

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
(`gameprofiles.go`), the runtime starts it with `-i <file> -an -vf scale=w:h
-pix_fmt rgba -f rawvideo -r 30 -`, and a reader thread swaps complete frames
into a double buffer the frame pass draws. `setDataSource` recognises the
usual containers (mp4, mkv, webm, avi, mov, m4v, 3gp, ts, mpg, flv, wmv), and
`setDisplay`/`setSurface` are recorded so the app's own calls keep working.
Sound is still the mixer's job (`SoundPool`, `MediaPlayer` audio, OpenSL ES),
so a movie's audio track is not played alongside its picture yet, and
`getDuration()` answers Android's "unknown" (-1) rather than inventing one.

## Android Translation Layer: launching an app, not just its startup

JukaHub's AndroidRT runs native code and a Java activity's startup; it has no
View layer or hardware video decoder. The other project that runs APKs on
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
  still short after that is refused, with the numbers. A launch that is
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
  for native games with keyboard-only controls. A profile may also set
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
  `vulkan-probe`, `props.txt.example`, `BUILDINFO.txt`, `SHA256SUMS`). It is replaced with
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

* AndroidRT runs native (NDK) apps and games, and it runs a Java activity on the
  DEX interpreter, drawing the views it builds at 60 fps; a plain Java/Kotlin app
  is therefore a native game's equal in the store. What it still cannot do is
  draw an engine's own surface or supply Android's heavy parts (Resources,
  Leanback, MediaCodec, a full ART), so the engines that draw through their own
  OpenGL surface (Unity, Unreal, Godot, GameMaker, LÖVE, Cocos2d-x) and TV/media
  apps still cannot run, and the store says so — with the route that works
  instead where there is one (a PortMaster build, PortMaster's GMLoader for
  GameMaker games).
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

**Still open, stated plainly:** the app's later screens were not driven — the
tutorial's *Skip* is not pressed, so the game screen itself is not run; nothing
was tried on a handheld; the window's `windowBackground` comes from an AppCompat
resource this runtime does not resolve, so the window paints black behind the
app's tree (the tree itself paints in its own colours); and the frame count is
this host's software canvas, not a presented surface.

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

## Related

* [Windows apps](WINDOWS_APPS.md) — the same integration pattern for Wine.
* [Game profiles](GAME_PROFILES.md) — the display and power model both reuse.
* [PortMaster ports](PORTMASTER.md) — where WestonPack comes from.
