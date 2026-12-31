# SmartTube dependency report

Phase 0 of the AndroidRT AndroidTV work: what a published SmartTube APK
actually depends on, measured from the file rather than assumed from its
description. Every number below is read from
`SmartTube_stable_32.80_arm64-v8a.apk` on 2026-12-03 with
[`tools/smarttube-deps.py`](../tools/smarttube-deps.py) unless it says
otherwise: the API-level column uses Android's published levels, and the
25-title baseline is the record in [ANDROID.md](ANDROID.md). No handheld
was attached and the app was not started, so this is a report about what
the APK contains, not about what it does when it runs.

This report is the technical specification the three workstreams are built
against: the media pipeline, the WebView bridge and the Leanback layer.
Where it says a class is referenced, a DEX method reference or a class
definition names it; where it says a symbol is imported, the ELF dynamic
symbol table asks the linker for it.

## What was measured

| | |
|---|---|
| Source | `https://github.com/yuliskov/SmartTube/releases/download/32.80s/SmartTube_stable_32.80_arm64-v8a.apk` |
| Bytes | 26,782,777 (byte for byte the GitHub asset) |
| SHA-256 | `c1e1dfdf51aeadf7dc90a27ee2e28bd885dad6a4991d4b8084045a4e3a8f7ad4` |
| ABI | `arm64-v8a` split only; the `armeabi-v7a`, `x86` and `universal` assets were not read |
| Command | `python tools/smarttube-deps.py <apk> --json deps.json` |

The tool needs only the Python standard library: it reads the zip
directory, the binary `AndroidManifest.xml`, every `classes*.dex` reference
table and the ELF dynamic symbols of the `arm64-v8a` libraries. No
`apktool`, `jadx` or Java runtime was involved, so a class name in this
report is a string in the DEX tables, not decompiled source. Two builds of
one version can differ; these numbers belong to this hash.

## The file at a glance

| Part | Files | Uncompressed bytes |
|---|---:|---:|
| Whole APK | 1,687 | 63,281,010 |
| `classes*.dex` (3) | 3 | 27,410,032 |
| `lib/arm64-v8a` (4 `.so`) | 4 | 28,183,288 |
| `res/` | 1,533 | 2,315,068 |
| `assets/` | 18 | 858,439 |
| `META-INF/` | 65 | 238,453 |
| `sabr/` (protobuf schemas) | 28 | 33,092 |
| `kotlin/` (`*.kotlin_builtins`) | 7 | 28,925 |
| `google/protobuf` (`*.proto`) | 10 | 51,905 |

The APK is 26,782,777 bytes and 26,584,462 bytes of it are the zip's
compressed entries: 45 % of the uncompressed file is native libraries and
43 % is DEX. Nearly nine tenths of what has to be loaded or interpreted is code, not
resources, and the largest single entry is the 20.5 MB V8 JavaScript
engine.

## Manifest

| | |
|---|---|
| Package | `org.smarttube.stable` |
| Version | 32.80, versionCode 2470 |
| minSdk / targetSdk | 17 / 34 |
| Activities | 24, plus the `SplashActivityAlt` alias |
| Launcher | `com.liskovsoft.smartyoutubetv2.tv.ui.main.SplashActivity`, `LEANBACK_LAUNCHER` + `LAUNCHER` |
| `uses-feature` | `android.software.leanback`, `android.hardware.microphone`, `android.hardware.touchscreen`, `android.hardware.usb.host` |
| `hasCode` | absent (true), no `android.app.lib_name` |

There is no NativeActivity and no GameActivity activity, and no
`android.app.lib_name` meta-data: the one launch a native game uses is
simply not there. That matches what [`player/apkstore_verdict.go`](../player/apkstore_verdict.go)
already answers for this package family — a Java-tier APK, no native entry,
no screen — but the measurement makes the reason exact: the app is 24
activities written in Kotlin/Java on Leanback, and the APK's own native
libraries
are helpers behind JNI, not game entry points.

Twenty-one permissions are declared, including `INTERNET`,
`RECORD_AUDIO`, `FOREGROUND_SERVICE`, `FOREGROUND_SERVICE_MEDIA_PLAYBACK`,
`POST_NOTIFICATIONS`, `WAKE_LOCK`, `SYSTEM_ALERT_WINDOW`,
`REQUEST_INSTALL_PACKAGES`, `REQUEST_DELETE_PACKAGES`,
`READ_EXTERNAL_STORAGE`, `WRITE_EXTERNAL_STORAGE`, `BLUETOOTH`,
`CHANGE_WIFI_MULTICAST_STATE`, `RECEIVE_BOOT_COMPLETED`,
`ACCESS_NETWORK_STATE`, and the TV provider's `READ_EPG_DATA` /
`WRITE_EPG_DATA`. RECORD_AUDIO is the voice search, the EPG permissions
are the TV provider, and the foreground-service pair is playback while the
screen is off or the app is in the background.

Two permissions are runtime-granted on modern Android: `RECORD_AUDIO` and
`POST_NOTIFICATIONS` (API 33). The runtime has to answer the permission
model, not just the call: a `checkSelfPermission` that always says granted
would let voice search open a microphone the handheld does not have. The
store's own privacy rule stays as it is for every APK: an app is not given
a framework permission by a shim unless the user granted it.

### The API-level gap

The app targets SDK 34, while AndroidRT answers `Build.SDK_INT` 28
([docs/ANDROID.md](ANDROID.md)). The APK calls framework methods that were
added after 28; measured examples include

| Method | API |
|---|---:|
| `Window.getInsetsController` | 30 |
| `Window.setDecorFitsSystemWindows` | 30 |
| `WindowManager.getCurrentWindowMetrics` | 30 |
| `WindowManager.getMaximumWindowMetrics` | 30 |

The method names are read from the APK; the API levels in the right column
are Android's published levels, not values in the APK. That gap is a
decision, not a shim detail: if SmartTube is run with
`SDK_INT` 28 it calls these and dies with `NoSuchMethodError` unless every
one is answered; if the runtime reports 34 instead, every other APK's
compatibility path and the whole `android.os.Build` surface move with it.
Phase 0 recommends a per-APK compatibility level (a profile field for the
claim) rather than changing the global 28, and the profile for SmartTube
must answer the 34-level calls it makes. The exact post-28 list cannot be
derived from a DEX alone (there is no API-level metadata in the tables), so
it is a work item for Workstream A's first test APK.

## The three DEX files

| File | Bytes | Referenced classes | Defined classes | Class+method names |
|---|---:|---:|---:|---:|
| `classes.dex` | 9,322,624 | 10,838 | 7,367 | 56,965 |
| `classes2.dex` | 8,325,296 | 8,768 | 6,906 | 56,571 |
| `classes3.dex` | 9,760,112 | 11,309 | 9,131 | 58,203 |
| **Total (union)** | **27,410,032** | **25,053** | **23,404** | **160,698** |

The counts are distinct names, not table entries: a class is counted
once, and a method once per class, so an overload and a method named in
two DEX files are one name. The per-file columns are per file (30,915
class names and 171,739 class+method names between the three); the totals
are the union over all three. Field names add up to 168,898.

The DEX interpreter already starts a Java activity's lifecycle and runs
real bytecode ([docs/ANDROID.md](ANDROID.md)); 23,404 defined classes
and 160,698 class+method names is the size of the surface a *run* of this
app would exercise, and it suggests the first failure will be a missing
framework class or a missing native symbol, not a missing opcode.

### Who owns the classes

| Category | Classes | What it is |
|---|---:|---|
| app/other | 5,607 | KotlinX, RxJava internals, JSON/DNS/Brotli/regex and the app's own helpers not matched below |
| `androidx.*` | 4,855 | AppCompat, Core, Leanback, Fragment, Room, WorkManager, RecyclerView, Media |
| `com.liskovsoft.*` | 3,461 | SmartTube itself |
| `com.google.*` other | 3,402 | Guava, protobuf, Firebase, GMS, Flo... |
| `com.google.android.exoplayer2.*` | 1,901 | the Amazon ExoPlayer fork |
| `android.*` | 1,082 | the framework |
| `kotlin.*` | 1,002 | the Kotlin runtime |
| `com.google.android.material.*` | 825 | Material components |
| `java.*`, `javax.*` | 686 | the JDK core |
| `org.chromium.*` | 656 | Cronet |
| `com.bumptech.glide.*` | 644 | Glide |
| `org.conscrypt.*` | 309 | Conscrypt (TLS) |
| `com.google.android.gms.*` | 296 | Play services |
| `okhttp3.*` | 224 | OkHttp |
| `com.eclipsesource.v8.*` | 88 | the J2V8 wrapper |
| `dalvik.*` | 15 | `DexClassLoader` and friends |

Only 1,082 of the 25,053 classes are the framework. The rest are already
in the APK and are the DEX interpreter's problem in the sense that they
must be loaded and executed, not implemented.

### The vendored libraries, with the version the APK carries

Versions come from the APK's own `META-INF/*.version` files where it has
one; a blank cell means the build did not ship that marker, not that the
version is unknown to the app. The specification names this vendored set as
`exoplayer-amzn-2.10.6`, `fragment-1.1.0`, `leanback-1.0.0` and
`leanbackassistant`: the APK confirms the ExoPlayer build string and the
Leanback preference marker, but carries no marker for the Leanback core or
Fragment, so those two versions are the specification's, not re-measured
here.

| Library | Classes | Version marker |
|---|---:|---|
| Guava (`com.google.common.*`) | 1,997 | — |
| RxJava 2 (`io.reactivex.*`) | 1,669 | — |
| RxJava 1 (`rx.*`) | 913 | — |
| AppCompat | 389 | 1.2.0 |
| Core | 997 | 1.9.0 (`core-ktx` 1.12.0) |
| Leanback | 829 | `leanback-preference` 1.0.0 only |
| Material components | 825 | 1.5.0 |
| Glide | 644 | — |
| Cronet | 656 | 105.0.5195.68 |
| Firebase (`com.google.firebase.*`) | 545 | — |
| WorkManager | 435 | 2.9.1 |
| Conscrypt | 309 | — |
| Play services | 296 | — |
| Room | 237 | 2.5.0 |
| OkHttp | 224 | — |
| DNS (`org.xbill.DNS`) | 185 | — |
| ExoPlayer | 1,901 | `AmznExoPlayerLib/2.10.6` |
| RecyclerView | 186 | 1.1.0 |
| Florianingerl regex | 152 | — |
| Media (androidx) | 89 | 1.2.0 |
| WebKit (androidx) | 132 | 1.11.0 |
| Fragment | 92 | — |
| LeanbackAssistant | 51 | — |
| ConstraintLayout | 247 | — |
| minidev JSON | 105 | — |
| KotlinX (`kotlinx.*`) | 877 | 1.7.3 |
| Preference | 110 | 1.1.0 |
| TvProvider | 41 | 1.0.0 |
| Brotli | 19 | — |
| Phoenix (`com.jakewharton.processphoenix`) | 14 | — |

Three things in that table matter for the plan:

* **ExoPlayer is the Amazon fork, not media3.** The DEX strings carry
  `AmznExoPlayerLib/2.10.6`, and the two `androidx.media3` classes that
  were probed are absent. The fork's `MediaCodecVideoRenderer` (70 method names)
  calls `MediaCodec` directly, including `setOutputSurface`,
  `configureCodec`, `renderOutputBufferV21` and a
  `codecNeedsSetOutputSurfaceWorkaround`;   its DRM classes name Widevine,
  PlayReady and ClearKey (`WIDEVINE_UUID`, `PLAYREADY_UUID`,
  `CLEARKEY_UUID`).
* **Two RxJava generations and a regex library.** RxJava 1 and RxJava 2
  are both present, and `com.florianingerl.util.regex` is a third-party
  regex engine used by the JavaScript signature solver. They are all DEX,
  so they are not workstream work; they are evidence that the app's Java
  is deep, not thin.
* **Telemetry is wired in.** Firebase Crashlytics (545 classes) and Play
  services (296) are present. A device without GMS does not make Crashlytics
  a requirement: the app can lose telemetry. It does, however, have to fail
  gracefully; a `DynamiteModule` exception at startup is a crash, not an
  absence.

## The framework surface

The APK references 1,082 `android.*` classes: 851 of them with at least
one method name, and 7,151 class+method names in total. The ten largest
packages carry 70.1 % of those names, so a first
subset can be small and still be honest about what it covers.

| Package | Classes with methods | Method names |
|---|---:|---:|
| `android.view` | 81 | 998 |
| `android.widget` | 65 | 976 |
| `android.support.v4.media.session` | 56 | 952 |
| `android.app` | 56 | 536 |
| `android.os` | 42 | 346 |
| `android.graphics` | 39 | 308 |
| `android.media` | 37 | 221 |
| `android.content` | 29 | 249 |
| `android.support.v4.media` | 53 | 280 |
| `android.util` | 27 | 149 |
| `android.webkit` | 23 | 95 |
| `android.text` | 18 | 153 |
| `android.view.accessibility` | 13 | 263 |
| `android.media.session` | 12 | 100 |
| `android.database` | 10 | 67 |

The class column counts the `android.*` classes with at least one method
reference; the appendix at the end of this report counts every referenced
class, which is why `android.view` is 111 there and 81 here.
`android.support.v4.*` classes are app classes inside the DEX (the legacy
support library), not framework classes; they are counted here because
their names start with `android.` in the descriptor, and their own calls
land in `android.view`, `android.media` and `android.os`.

### The classes the three workstreams turn on

Every row below is a real reference count, not a guess: `methods` is the
number of distinct method names the DEX asks that class for.

**Media pipeline (Workstream A)**

| Class | Methods | Why it is the gate |
|---|---:|---|
| `android.media.MediaCodec` | 20 | `configure`, `createByCodecName`, `dequeueInputBuffer`, `dequeueOutputBuffer`, `flush`, `getInputBuffer`, `getInputBuffers`, `getOutputBuffer`, `getOutputBuffers`, `getOutputFormat`, `queueInputBuffer`, `queueSecureInputBuffer`, `release`, `releaseOutputBuffer`, `setOnFrameRenderedListener`, `setOutputSurface`, `setParameters`, `setVideoScalingMode`, `start`, `stop` |
| `android.media.MediaCodecInfo` | 4 | codec discovery |
| `android.media.MediaCodecList` | 4 | `getCodecCount`, `getCodecInfoAt`, `getCodecInfos`, constructor |
| `android.media.MediaFormat` | 9 | `setInteger`, `getInteger`, `setByteBuffer`, `setFeatureEnabled`, `setFloat`, `setString`, `getString`, `containsKey`, constructor |
| `android.view.Surface` | 5 | `isValid`, `release`, and **`lockCanvas` / `unlockCanvasAndPost`** |
| `android.view.SurfaceView` | 4 | the View that owns one |
| `android.view.SurfaceHolder` | 4 | `addCallback`, `getSurface`, `getSurfaceFrame`, `removeCallback` |
| `android.view.TextureView` | 8 | `getSurfaceTexture`, `setSurfaceTextureListener` |
| `android.media.MediaCrypto` | 4 | `requiresSecureDecoderComponent`, `setMediaDrmSession` |
| `android.media.MediaDrm` | 16 | Widevine/PlayReady/ClearKey sessions |
| `android.media.AudioTrack` | 18 | `write`, `play`, `pause`, `getPlaybackHeadPosition`, `getTimestamp`, … |
| `android.media.MediaPlayer` | 22 | the app's secondary audio path |
| `android.media.AudioManager` | 15 | focus and stream volume |
| `android.media.AudioAttributes` | 6 | usage/content type |
| `android.media.AudioFormat` | 0 | constants only |

Two negative results matter as much as the positive ones:

* **`MediaExtractor` is absent, `MediaCodecList` is not.** The decoder
  list is referenced (4 methods), the extractor is not. SmartTube's
  ExoPlayer parses
  the containers itself (ProgressiveMediaPeriod, the SABR protos, the
  extractors inside the APK), so Workstream A does not need a platform
  demuxer. That removes a large, Android-specific component from the
  critical path.
* **No `android.media.Image` / `ImageReader`, no `MediaCodec.getInputImage`,
  no `SurfaceControl`, no `android.opengl.GLES30`, and the two probed
  `androidx.media3` classes absent.** The
  Surface path is the old buffer-queue path with `lockCanvas` support, not
  the newer `ImageReader`-plus-`HardwareBuffer` path. That is good news
  for the shim: the required `Surface` API is five methods, not a
  `GraphicBuffer` ABI.

**WebView (Workstream B)**

| Class | Methods | Note |
|---|---:|---|
| `android.webkit.WebView` | 29 | `loadUrl`, `loadDataWithBaseURL`, `evaluateJavascript`, `addJavascriptInterface`, `postWebMessage`, `createWebMessageChannel`, `getSettings`, `getWebViewClient`, `getWebChromeClient`, `destroy`, `setDataDirectorySuffix`, Safe Browsing calls |
| `android.webkit.WebSettings` | 12 | `setJavaScriptEnabled`, `setUserAgentString`, `setCacheMode`, `setBlockNetworkLoads`, `setForceDark`, … |
| `android.webkit.CookieManager` | 1 | `getInstance` |
| `android.webkit.WebViewClient` | 3 | `shouldOverrideUrlLoading`, `onPageCommitVisible`, constructor |
| `android.webkit.WebChromeClient` | 2 | `onConsoleMessage`, constructor |
| `android.webkit.WebResourceRequest` | 3 | `getUrl`, `isForMainFrame`, `isRedirect` |
| `android.webkit.JavascriptInterface` | 0 | annotation |
| `android.webkit.ValueCallback` | 0 | interface |

The assets say WebView is not only the sign-in window: the APK ships
`assets/potokennp2/po_token.html` and `po_token2.html` (6.2 KB and 6.0 KB)
with `v8/bootstrap.js`, `polyfill.js`, `po_token.js`, and
`assets/nsigsolver/` with a JavaScript parser (Meriyah 6.1.4), an AST
walker (astring 1.9.0), `tcl.solver.js` and `yt.solver.core.js` (about
203 KB). The signature solver is JavaScript that the app runs; the PO
token pages are HTML that a browser engine runs. Both a JavaScript engine
and WebView are implicated in playback, not just in login. Which of the
two runs the PO token page is not measured from the APK alone — it is a
work item for the WebView spike, and it changes the risk assessment: if
the PO token path cannot run, ordinary playback may still work with a
sign-in only done elsewhere, but the report does not claim that.

**Leanback and the View layer (Workstream C)**

| Class | Methods |
|---|---:|
| `android.view.View` | 325 |
| `android.view.Window` | 42 |
| `android.view.WindowManager` | 5 |
| `android.view.KeyEvent` | 28 |
| `android.view.MotionEvent` | 25 |
| `android.view.InputEvent` | 0 |
| `android.graphics.Canvas` | 35 |
| `android.graphics.Paint` | 37 |
| `android.graphics.Bitmap` | 32 |
| `android.graphics.Rect` | 19 |
| `android.hardware.display.DisplayManager` | 4 |
| `androidx.leanback.app.BrowseSupportFragment` | 86 |
| `androidx.leanback.app.BrowseFragment` | 81 |
| `androidx.leanback.widget.HorizontalGridView` | 61 |
| `androidx.leanback.widget.PlaybackTransportControlGlue` | 29 |
| `androidx.leanback.widget.ArrayObjectAdapter` | 22 |
| `androidx.leanback.widget.Presenter` | 10 |
| `androidx.recyclerview.widget.RecyclerView` | 297 |
| `androidx.fragment.app.FragmentActivity` | 74 |
| `androidx.fragment.app.Fragment` | 165 |

`View`'s 325 method names are the measure of the View layer: not a
canvas-only drawing shim, but measure/layout/draw, focus, accessibility,
animations, and the `Window`/`WindowManager` contract above it. The
Leanback 829 classes are the app's own widgets on top of it, so
Workstream C's job is the framework underneath them, not a
reimplementation of Leanback.

## Native libraries

| Library | Bytes | `DT_NEEDED` | Undefined imports | What it needs from the runtime |
|---|---:|---|---:|---|
| `libj2v8.so` | 20,511,728 | `libm`, `libdl`, `libc` | 206 | no JNI imports; 103 `Java_*` natives and `JNI_OnLoad` (V8 registered from the host's `JNIEnv`) |
| `libcronet.105.0.5195.68.so` | 5,246,088 | `libdl`, `libm`, **`libandroid`**, `liblog`, `libc` | 234 | `ALooper_acquire` / `addFd` / `prepare` / `release` / `removeFd`, `_ctype_`, `android_fdsan_exchange_owner_tag`, and `OPENSSL_memory_*` (likely from Conscrypt) |
| `libconscrypt_jni.so` | 2,103,592 | `liblog`, `libm`, `libdl`, `libc` | 121 | `android_set_abort_message`; everything else is libc/log |
| `libglide-webp.so` | 321,880 | `liblog`, **`libjnigraphics`**, `libdl`, `libc`, `libm`, **`libstdc++`** | 46 | `AndroidBitmap_getInfo` / `lockPixels` / `unlockPixels` and the GNU `__google_potentially_blocking_region_*` helpers from `libstdc++.so` |

Four libraries, and not one of them is a video or audio codec. There is no
`libavcodec`, `libavformat`, `libvpx`, `libdav1d`, `libOpenSLES` or
`libmediandk` in the APK. Whatever plays the video, the APK does not carry
it. Only `libj2v8.so` exports `Java_*` names (103); the other three also
define `JNI_OnLoad` and register their natives from it, so their
Java-callable methods live in registration tables, not the exported symbol
table, and the loader has to run each library's `JNI_OnLoad` and answer
`RegisterNatives` for all four.

That is the single most important sentence in this report:

> **Workstream A cannot be a shim that forwards decoding to a library the
> APK ships. The decoder is the runtime's job, and on this SoC that means
> the Cedar VPU or the CPU.**

The libraries also pin three compatibility jobs that are easy to miss:

* `libcronet.so` needs `libandroid.so`'s `ALooper`, and it imports
  `_ctype_` — the FLTK/SuperTux shape
  ([docs/ANDROID.md](ANDROID.md), SuperTux 0.6.3.23) that the runtime now
  answers with pointer variables (`_ctype_`, `_tolower_tab_`,
  `_toupper_tab_`). That fix is a prerequisite for Cronet, not a nice
  extra.
* `libglide-webp.so` needs `libjnigraphics.so` (`AndroidBitmap_*`) and
  the old GNU `libstdc++.so`. Android devices still have that library;
  the runtime can ship a small compatible one or provide the symbols, but
  it cannot just leave the library's imports unresolved.
* `libj2v8.so` is the opposite case: it imports almost nothing and
  exports 35,641 symbols, 103 of them `Java_*`. The JNI environment has to
  work hard for it — `RegisterNatives`, class/field resolution, arrays —
  but the loader does not have to resolve exotic libc symbols for it.

## Resources and assets

`res/` is 1,533 files (2.3 MB): 185 colour state lists (163 in `color`,
10 `color-v31`, 9 `color-v23`, 3 `color-night-v8`) and the rest XML,
PNG and nine-patch files whose names resource shrinking has
shortened to two or three letters, so a file name no longer says what the
file is; the layouts, the Leanback theme and the banner resolve through
`resources.arsc`. `assets/` is 18 files
(858 KB): five Roboto fonts (635 KB total, Regular/Bold/Medium/Light/Thin),
the JavaScript signature solver and PO-token pages above, and the
`dexopt` baseline profiles.

The fonts matter for Workstream C: Leanback draws text in Roboto, and the
APK ships the faces. A text layer that only knows the firmware's fonts
would get the metrics wrong; the APK's own `assets/fonts` are the faces to
load, so a font rasterizer (FreeType or equivalent) is part of the work,
not an afterthought.

## What this means for each workstream

| Workstream | What the APK needs | What it does not need | The measured cliff |
|---|---|---|---|
| A, media | `MediaCodec` 20, `Surface` 5, `MediaFormat` 9, `MediaCrypto` 4, `AudioTrack` 18, `MediaDrm` 16 | `MediaExtractor`, `ImageReader`, `SurfaceControl`, GLES3, Media3 | the decoder itself: no codec library in the APK |
| B, WebView | `WebView` 29, `WebSettings` 12, `CookieManager`, `WebResourceRequest`, JS interfaces | a network stack (Cronet is already there), a demuxer | a real browser engine, plus the memory it takes on a 1 GB device |
| C, Leanback | `View` 325, `Window` 42, `Canvas` 35, `Paint` 37, `Bitmap` 32, Leanback 829 | nothing optional: the UI is the app | measure/layout/draw and text, not another game surface |

Two absences shape the plan:

* **No `MediaExtractor`** means Workstream A's contract is narrower than
  the Android documentation suggests: compressed samples arrive from
  ExoPlayer's own parsers, and the shim sees `MediaCodec` only. That is
  exactly the boundary the Cedar bridge in
  [VIDEO_VPU_OFFLOAD.md](VIDEO_VPU_OFFLOAD.md) already has (one input
  stream, `yuv420p` frames out).
* **The Media3 classes probed are absent** means the ExoPlayer fork's
  `MediaCodecVideoRenderer` is
  the only renderer to satisfy; there is no second, newer API to support
  as well. It does mean the fork's own workarounds
  (`codecNeedsSetOutputSurfaceWorkaround`, `configureTunnelingV21`) are
  part of the surface being implemented: the renderer will ask about them.

## Baseline that must not regress

The existing AndroidRT baseline is the 25 native titles recorded in
[ANDROID.md](ANDROID.md#the-apk-corpus-measured-title-by-title), plus the
host smoke suite in `player/androidrt/tests/smoke/run-smoke.sh`. This pass
did not attach a handheld, so the device baseline was **not re-run**; it is
recorded here as the invariant the new work is measured against, not as a
result of this report. The frame counts are floors (the counter logs #1–#3,
then every 60th `eglSwapBuffers`), and every log reports
`undefined symbols: 0` and no panic, except Aerofoil's 23 unresolved
GLES1 entry points, which the loader's missing-symbol policy answers 0.

| Title | Frames / seconds | Window |
|---|---|---|
| FlappyBird | 596,340 / 25 | 1 |
| Alex vs Bus | 66,060 / 40 | 1 |
| SuperTuxKart 1.4 | 25,080 / 240 | 1 |
| Raylib Flying Blocks | 13,320 / 40 | 1 |
| Penguin Dash | 8,100 / 120 | 1 |
| Raylib Bowling Alley | 4,920 / 45 | 1 |
| Raylib Arctic Outpost | 3,840 / 45 | 1 |
| Freeminer 5.17.0 | 3,120 / 120 | 1 |
| SuperTux 0.6.3.23 | 2,940 / 150 | 1 |
| Raylib Battle Kart Arena | 2,580 / 45 | 1 |
| Raylib Breakout Lab | 2,520 / 45 | 1 |
| Runner | 2,340 / 40 | 1 |
| OpenTrail | 2,280 / 40 | 1 |
| OpenSweeper | 2,220 / 40 | 1 |
| Raylib Asteroid Salvage | 2,040 / 45 | 1 |
| Raylib Battle City | 1,920 / 40 | 1 |
| Raylib Bomberman 1983 | 1,800 / 45 | 1 |
| Raylib Arcade Factory | 1,740 / 45 | 1 |
| Sonic Robo Blast 2 2.2.13 | 1,500 / 90 | 1 |
| Glory of Rome | 1,440 / 30 | 1 |
| Cataclysm: DDA 0.I-1 | 1,140 / 90 | 1 |
| GameBase | 1,140 / 40 | 1 |
| Aerofoil 1.1.2 | 1,140 / 40 | 1 |
| Cedinia | 960 / 20 | 1 |
| Luanti 5.18 | 1,920 / 40 | 1 |

The host suite was re-run in this pass: `sh player/androidrt/tests/smoke/run-smoke.sh`
under WSL's Ubuntu 24.04 with gcc 13.3 printed **452 passed, 0 failed, 0
skipped** and exited 0. That is the loader, bionic layer, JNI environment,
GameActivity/SDL bridges, EGL present layer and ALooper/input/OpenSL ES
probes; it is not a device run. The 25-title device baseline was not
re-run: no handheld was attached, and nothing in this pass changes runtime
code.

Sound and controllers are still untested for most of the table: the only
recorded physical-input test is Penguin Dash (A entered menus, the left
stick steered, X jumped, B exited, exit status 0), and sound is not
recorded for any title. A change that passes the frames but breaks input
or audio is a regression by this table just as much as one that stops
frames.

## Phase 0 conclusions

1. **The APK is a Java/Leanback TV app, not an NDK game.** No native
   entry point, 24 activities, 1,082 framework classes and 25,053 total
   referenced classes. AndroidRT's native launch path cannot start it at
   all; only a View/Leanback host can.
2. **There is no decoder in the APK.** Four native libraries, none a
   codec. The media pipeline is a runtime feature (Cedar VPU or CPU), and
   the Cedar datasheet's VP9 ceiling (720p@30 on the A133P) bounds what
   can be claimed.
3. **The Surface API is small, the View API is not.** `Surface` is 5
   methods and no `ImageReader`/`SurfaceControl`; Workstream A's boundary
   is tractable. `View` is 325 methods plus `Window`, `Canvas`, text and
   Leanback's 829 classes; Workstream C is the largest surface, not an
   increment on the game path.
4. **WebView is playback-critical, not login-only.** The APK ships a JS
   signature solver and PO-token HTML itself. A Chromium-class engine is
   implicated; Cronet (656 classes, native) is a network stack and is not
   a WebView.
5. **The SDK level is a gate.** The app targets 34 and calls API-30
   methods while the runtime reports 28. A per-APK compatibility level is
   required before Workstream B or C can run this app.
6. **Telemetry and GMS are not the blocker.** Firebase/GMS are present
   and must degrade, not crash; they are not prerequisites.

The phase order this report supports is unchanged from the specification:
media first, then WebView, then Leanback, each with its own test APK and
its own stop gate. The new, measured stop conditions are: if the Cedar
probe cannot decode H.264 at a usable rate, Workstream A's shim can only
fall back to CPU decode and the 1 GB device cannot play at 720p; if a
browser engine cannot be embedded within the memory budget, Workstream B
stops before Workstream C starts, because Leanback alone still leaves the
app unable to play.

## Appendix: every referenced `android.*` package

The 81 packages below are all of the `android.*` packages the APK's DEX
tables reference, with the number of classes in each; together they are
1,082 classes and 7,151 class+method names. `android.support.*` entries
are the APK's own legacy support classes, not framework classes; their
names start with `android.` in the descriptor, which is why they are in
this list. The 181 `androidx.*` packages (4,855 classes) are listed by
the same tool with `--list androidx.`; the vendored table above names
the artifacts, not every subpackage.

| Package | Classes |
|---|---:|
| `android.view` | 111 |
| `android.widget` | 76 |
| `android.app` | 69 |
| `android.graphics` | 63 |
| `android.support.v4.media.session` | 61 |
| `android.media` | 59 |
| `android.os` | 57 |
| `android.support.v4.media` | 55 |
| `android.content` | 35 |
| `android.util` | 30 |
| `android.webkit` | 28 |
| `android.text` | 24 |
| `android.graphics.drawable` | 23 |
| `android.animation` | 21 |
| `android.content.pm` | 18 |
| `android.text.style` | 18 |
| `android.transition` | 18 |
| `android.view.animation` | 18 |
| `android.database.sqlite` | 17 |
| `android.net` | 17 |
| `android.view.accessibility` | 16 |
| `android.database` | 14 |
| `android.media.session` | 14 |
| `android.provider` | 14 |
| `android.print` | 13 |
| `android.location` | 12 |
| `android.support.customtabs` | 12 |
| `android.content.res` | 10 |
| `android.opengl` | 10 |
| `android.support.v4.os` | 9 |
| `android.app.job` | 8 |
| `android.support.customtabs.trusted` | 8 |
| `android.view.inputmethod` | 8 |
| `android.view.textclassifier` | 7 |
| `android.accounts` | 6 |
| `android.graphics.fonts` | 6 |
| `android.hardware` | 6 |
| `android.support.v4.app` | 6 |
| `android.text.method` | 6 |
| `android.media.browse` | 5 |
| `android.hardware.fingerprint` | 4 |
| `android.system` | 4 |
| `android.telephony` | 4 |
| `android.graphics.drawable.shapes` | 3 |
| `android.media.tv` | 3 |
| `android.net.wifi` | 3 |
| `android.service.media` | 3 |
| `android.speech.tts` | 3 |
| `android.text.format` | 3 |
| `android.text.util` | 3 |
| `android.view.autofill` | 3 |
| `android.bluetooth` | 2 |
| `android.graphics.pdf` | 2 |
| `android.hardware.display` | 2 |
| `android.hardware.usb` | 2 |
| `android.icu.text` | 2 |
| `android.icu.util` | 2 |
| `android.os.storage` | 2 |
| `android.speech` | 2 |
| `android.accessibilityservice` | 1 |
| `android.app.admin` | 1 |
| `android.app.usage` | 1 |
| `android.appwidget` | 1 |
| `android.hardware.biometrics` | 1 |
| `android.hardware.camera2` | 1 |
| `android.hardware.input` | 1 |
| `android.media.audiofx` | 1 |
| `android.media.projection` | 1 |
| `android.net.http` | 1 |
| `android.net.nsd` | 1 |
| `android.net.ssl` | 1 |
| `android.net.wifi.p2p` | 1 |
| `android.nfc` | 1 |
| `android.preference` | 1 |
| `android.print.pdf` | 1 |
| `android.security` | 1 |
| `android.service.notification` | 1 |
| `android.support.v4.graphics.drawable` | 1 |
| `android.telecom` | 1 |
| `android.telephony.mbms` | 1 |
| `android.view.textservice` | 1 |

## Appendix B: every referenced `androidx.*` package

The 181 `androidx.*` packages below are the app's own vendored libraries,
not framework APIs: 4,855 classes in all, read from the same DEX tables.
The vendored table above groups them by artifact and gives the versions
the APK carries; this is the package-level list, four packages per row.

| Package | Classes | Package | Classes | Package | Classes | Package | Classes |
|---|---|---|---:|---|---:|---|---:|
| `androidx.leanback.widget` | 378 | `androidx.leanback.app` | 275 | `androidx.room` | 209 | `androidx.appcompat.widget` | 199 |
| `androidx.core.view` | 198 | `androidx.recyclerview.widget` | 175 | `androidx.core.app` | 150 | `androidx.transition` | 145 |
| `androidx.preference` | 110 | `androidx.constraintlayout.motion.widget` | 95 | `androidx.media` | 89 | `androidx.work` | 88 |
| `androidx.work.impl.model` | 88 | `androidx.appcompat.app` | 86 | `androidx.fragment.app` | 80 | `androidx.core.content` | 74 |
| `androidx.webkit.internal` | 69 | `androidx.work.impl` | 69 | `androidx.webkit` | 63 | `androidx.annotation` | 62 |
| `androidx.core.widget` | 62 | `androidx.lifecycle` | 62 | `androidx.core.graphics` | 58 | `androidx.core.util` | 56 |
| `androidx.core.os` | 55 | `androidx.core.location` | 53 | `androidx.work.impl.utils` | 51 | `androidx.leanback.media` | 48 |
| `androidx.appcompat.view.menu` | 45 | `androidx.constraintlayout.widget` | 44 | `androidx.tvprovider.media.tv` | 41 | `androidx.core.view.accessibility` | 39 |
| `androidx.core.provider` | 37 | `androidx.browser.trusted` | 36 | `androidx.dynamicanimation.animation` | 36 | `androidx.browser.customtabs` | 34 |
| `androidx.leanback.transition` | 34 | `androidx.core.content.res` | 32 | `androidx.viewpager2.widget` | 32 | `androidx.core.text` | 30 |
| `androidx.leanback.preference` | 30 | `androidx.vectordrawable.graphics.drawable` | 25 | `androidx.core.graphics.drawable` | 24 | `androidx.viewpager.widget` | 24 |
| `androidx.activity` | 23 | `androidx.sqlite.db` | 23 | `androidx.work.impl.background.systemalarm` | 23 | `androidx.browser.browseractions` | 22 |
| `androidx.constraintlayout.solver.widgets.analyzer` | 21 | `androidx.constraintlayout.solver.widgets` | 20 | `androidx.leanback.graphics` | 20 | `androidx.room.util` | 20 |
| `androidx.sqlite.db.framework` | 20 | `androidx.concurrent.futures` | 19 | `androidx.constraintlayout.solver` | 19 | `androidx.leanback` | 19 |
| `androidx.core.content.pm` | 18 | `androidx.swiperefreshlayout.widget` | 18 | `androidx.work.impl.constraints.trackers` | 18 | `androidx.appcompat.graphics.drawable` | 17 |
| `androidx.collection` | 17 | `androidx.loader.content` | 16 | `androidx.multidex` | 16 | `androidx.versionedparcelable` | 16 |
| `androidx.work.impl.constraints` | 15 | `androidx.appcompat` | 14 | `androidx.appcompat.view` | 14 | `androidx.constraintlayout.solver.state` | 14 |
| `androidx.coordinatorlayout.widget` | 14 | `androidx.core.animation` | 14 | `androidx.work.impl.constraints.controllers` | 14 | `androidx.work.impl.utils.futures` | 14 |
| `androidx.work.multiprocess` | 14 | `androidx.constraintlayout.motion.utils` | 13 | `androidx.customview.widget` | 13 | `androidx.legacy.preference` | 13 |
| `androidx.viewpager2.adapter` | 13 | `androidx.browser` | 12 | `androidx.cardview.widget` | 12 | `androidx.core.net` | 12 |
| `androidx.core.transition` | 12 | `androidx.core.view.inputmethod` | 12 | `androidx.drawerlayout.widget` | 12 | `androidx.fragment` | 12 |
| `androidx.leanback.widget.picker` | 12 | `androidx.appcompat.resources` | 11 | `androidx.asynclayoutinflater` | 11 | `androidx.coordinatorlayout` | 11 |
| `androidx.core` | 11 | `androidx.customview` | 11 | `androidx.drawerlayout` | 11 | `androidx.dynamicanimation` | 11 |
| `androidx.legacy.coreui` | 11 | `androidx.legacy.coreutils` | 11 | `androidx.legacy.v4` | 11 | `androidx.loader` | 11 |
| `androidx.recyclerview` | 11 | `androidx.slidingpanelayout` | 11 | `androidx.swiperefreshlayout` | 11 | `androidx.tvprovider` | 11 |
| `androidx.vectordrawable` | 11 | `androidx.vectordrawable.animated` | 11 | `androidx.viewpager` | 11 | `androidx.viewpager2` | 11 |
| `androidx.constraintlayout.solver.state.helpers` | 10 | `androidx.work.impl.foreground` | 10 | `androidx.constraintlayout.utils.widget` | 9 | `androidx.cursoradapter.widget` | 9 |
| `androidx.recommendation.app` | 9 | `androidx.savedstate` | 9 | `androidx.slidingpanelayout.widget` | 9 | `androidx.arch.core.internal` | 8 |
| `androidx.core.app.unusedapprestrictions` | 8 | `androidx.print` | 8 | `androidx.work.impl.background.systemjob` | 8 | `androidx.work.impl.workers` | 8 |
| `androidx.core.text.util` | 7 | `androidx.exifinterface.media` | 7 | `androidx.loader.app` | 7 | `androidx.startup` | 7 |
| `androidx.work.impl.background.greedy` | 7 | `androidx.arch.core.executor` | 6 | `androidx.asynclayoutinflater.view` | 6 | `androidx.browser.trusted.sharing` | 6 |
| `androidx.cardview` | 6 | `androidx.core.hardware.fingerprint` | 6 | `androidx.core.telephony` | 6 | `androidx.leanback.util` | 6 |
| `androidx.work.impl.utils.taskexecutor` | 6 | `androidx.core.database` | 5 | `androidx.documentfile.provider` | 5 | `androidx.legacy.app` | 5 |
| `androidx.paging` | 5 | `androidx.room.migration` | 5 | `androidx.annotation.experimental` | 4 | `androidx.core.internal.view` | 4 |
| `androidx.interpolator.view.animation` | 4 | `androidx.localbroadcastmanager.content` | 4 | `androidx.tracing` | 4 | `androidx.core.database.sqlite` | 3 |
| `androidx.core.view.animation` | 3 | `androidx.customview.view` | 3 | `androidx.media.app` | 3 | `androidx.appcompat.content.res` | 2 |
| `androidx.browser.trusted.splashscreens` | 2 | `androidx.constraintlayout.helper.widget` | 2 | `androidx.core.hardware.display` | 2 | `androidx.core.telephony.mbms` | 2 |
| `androidx.leanback.animation` | 2 | `androidx.leanback.preference.internal` | 2 | `androidx.leanback.system` | 2 | `androidx.lifecycle.runtime` | 2 |
| `androidx.media.session` | 2 | `androidx.preference.internal` | 2 | `androidx.room.paging` | 2 | `androidx.sqlite.util` | 2 |
| `androidx.appcompat.text` | 1 | `androidx.arch.core` | 1 | `androidx.arch.core.util` | 1 | `androidx.core.accessibilityservice` | 1 |
| `androidx.core.internal` | 1 | `androidx.core.ktx` | 1 | `androidx.core.math` | 1 | `androidx.cursoradapter` | 1 |
| `androidx.documentfile` | 1 | `androidx.exifinterface` | 1 | `androidx.inspection.work.runtime` | 1 | `androidx.interpolator` | 1 |
| `androidx.leanback.database` | 1 | `androidx.legacy.content` | 1 | `androidx.legacy.widget` | 1 | `androidx.lifecycle.livedata` | 1 |
| `androidx.lifecycle.livedata.core` | 1 | `androidx.lifecycle.service` | 1 | `androidx.lifecycle.viewmodel` | 1 | `androidx.localbroadcastmanager` | 1 |
| `androidx.media.utils` | 1 | `androidx.recommendation` | 1 | `androidx.room.ktx` | 1 | `androidx.work.impl.background` | 1 |
| `androidx.work.impl.diagnostics` | 1 |  |  |  |  |  |  |

## What this report does not prove

* It does not run SmartTube. No handheld was attached, no activity was
  started, and no frame was presented.
* It does not measure decode, render or memory on the A133P. The numbers
  are file sizes and reference counts.
* It does not classify an API as post-28 from DEX metadata; the examples
  in "The API-level gap" are methods whose Android API level is known,
  not an exhaustive list.
* It does not prove which engine runs the PO-token HTML or the signature
  solver. The assets are measured; the runtime choice is a work item.
* It does not read the `armeabi-v7a`, `x86` or `universal` assets. The
  runtime ships `arm64-v8a` only, which is the split measured here.
* It does not re-run the device baseline. The 25-title table is the
  recorded baseline; the host suite was run separately and its result is
  under "Reproduce it" below.

## Reproduce it

```sh
curl -fL -o smarttube.apk \
  https://github.com/yuliskov/SmartTube/releases/download/32.80s/SmartTube_stable_32.80_arm64-v8a.apk
sha256sum smarttube.apk   # c1e1dfdf51aeadf7dc90a27ee2e28bd885dad6a4991d4b8084045a4e3a8f7ad4
python tools/smarttube-deps.py smarttube.apk --json smarttube-deps.json
python tools/smarttube-deps.py smarttube.apk --list android.media
python tools/smarttube-deps.py smarttube.apk --methods android.media.MediaCodec
```

The host runtime suite:

```sh
wsl.exe -d Ubuntu-24.04 -- bash -lc 'cd /mnt/c/Users/Stepan/Desktop/JukaHubV2 && sh player/androidrt/tests/smoke/run-smoke.sh'
# == smoke: 452 passed, 0 failed, 0 skipped ==
```
