# AndroidTV architecture: the AndroidRT side of a SmartTube-class app

This is the design for the three workstreams in the AndroidTV specification:
the media pipeline, the WebView bridge and the Leanback layer. It is written
against the measured dependency graph in
[dependency_report.md](dependency_report.md): a SmartTube 32.80 `arm64-v8a`
APK, 26.8 MB, three DEX files, four native libraries, and no video decoder
of its own.

The order is not a preference. It is the only order in which each stage can
be validated before the next one depends on it: **A, media → B, WebView →
C, Leanback**, each with a dedicated test APK and a stop gate. Nothing in
this document is a claim that the app runs. What the existing runtime has
been shown to do is in [ANDROID.md](ANDROID.md); what this document adds is
the shape of what does not exist yet and the measurements that decide
whether it can.

## What AndroidRT is today, and what is missing

AndroidRT is a translation runtime, not an Android system. It loads a
bionic-linked native library, answers the JNI environment, drives
NativeActivity/GameActivity/SDL2/SDL 1.2 entry points, decodes audio into
ALSA, feeds `AInputQueue` from evdev, and presents through the firmware's
SDL2/EGL stack or the native/GMB backends
([player/androidrt/README.md](../player/androidrt/README.md)). It also runs
a Java activity's startup with its own DEX interpreter and a JNI object
model. Three things it does **not** have decide this design:

* **No Resources layer, no Leanback.** The interpreter runs a Java activity and
  the runner draws the views it builds (30 fps), but `resources.arsc`,
  `Theme`/`Tint`, Leanback and a full ART are not there. The APK references
  1,082 `android.*` classes and 7,151 framework class+method names, 325 of them
  on `View` alone.
* **No hardware video decoder.** The APK ships no codec library; its
  `MediaCodec` calls (20 methods) have nothing behind them today.
* **No browser engine.** `android.webkit.WebView` (29 methods) is an
  interface with no implementation, and the APK ships JavaScript and
  HTML (the signature solver and the PO-token pages) that a browser engine
  would run.

Everything else the APK needs is already in the APK or already in the
runtime: ExoPlayer (1,901 classes), Leanback (829), Guava, RxJava 1 and 2,
Kotlin, protobuf, Glide, Conscrypt, Cronet (with its native library), V8
(`libj2v8.so`, 20.5 MB, 103 `Java_*` natives) and the DEX interpreter.

## Constraints

| Constraint | Value | Consequence |
|---|---|---|
| SoC | Allwinner A133P, 4× Cortex-A53, PowerVR GE8300 | no big cores; UI raster and decode copies share four small cores |
| RAM | 1 GB, SD-card swap | every engine is a memory decision, not a feature list |
| Display | 1280×720 panel over the firmware's fbdev/PowerVR stack, no SurfaceFlinger | composition is ours; there is no hardware composer to lean on |
| Video engine | Cedar (H.264/HEVC; VP9 720p@30 per the A133 datasheet) | 1080p VP9 is not a silicon capability; AV1 is not decodable |
| OS | Tina Linux, no systemd, no X11, Wayland only where Weston runs | no Android system image, no Binder, no GMS |
| Runtime today | DEX interpreter, JNI, NativeActivity/GameActivity/SDL, EGL present, ALSA/OpenSL ES, evdev input | the base to extend, not replace |
| App | SmartTube 32.80: targetSdk 34, 24 activities, Leanback TV UI | API 34 semantics and a View layer are on the critical path |

Two constraints deserve their own sentence because they change the plan,
not just the budget:

* **`targetSdk 34` against a runtime that reports 28.** SmartTube calls
  `Window.getInsetsController`, `Window.setDecorFitsSystemWindows`,
  `WindowManager.getCurrentWindowMetrics` and
  `getMaximumWindowMetrics` (API 30). Running it with `SDK_INT` 28 either
  needs every one of those answered or it dies at the first call. This
  design adds a per-program compatibility level (a profile field) so
  SmartTube can be told the runtime answers 34 while every other program
  keeps 28; it does not move the global level.
* **No decoder in the APK.** The media pipeline cannot forward to a library
  that does not exist. Cedar is the only path to 720p playback; CPU decode
  is the fallback for the formats Cedar cannot take, and it is not a
  shipping path for 720p H.264 on four A53s.

## Target architecture

```text
JukaHub hub (SDL2/EGL, its own UI, screen hand-over)
└── androidrt loader process
    ├── DEX interpreter + JNI object model + framework shims (C)
    │   ├── compositor thread: window Surface, View raster, video composite
    │   ├── input/looper thread: evdev → AInputQueue/KeyEvent
    │   └── audio thread: AudioTrack/MediaPlayer → ALSA
    ├── cedar helper process (own process, no Android dependencies)
    │   └── /dev/cedar_dev + vendor libs → yuv420p frames over a pipe
    ├── libj2v8 (in-process): the JavaScript signature solver
    ├── Cronet + Conscrypt (in-process): network and TLS
    └── webview engine process: WPE WebKit (or Chromium), no Binder
```

The separation is deliberate. The Cedar helper is a separate process because
vendor libraries can crash and the video must not take the UI with it, and
because the helper's contract is the same one
[VIDEO_VPU_OFFLOAD.md](VIDEO_VPU_OFFLOAD.md) already defines for ffmpeg:
compressed input in, `yuv420p` out. The WebView engine is a separate
process because a browser engine is the largest and least trusted code on
the device, and because its crash must be a "WebView unavailable" message,
not a dead app.

## Workstream A: Surface and MediaCodec

### A1. The Surface

The APK asks for very little of `Surface`: `isValid`, `release`,
`lockCanvas`, `unlockCanvasAndPost` and a constructor. `MediaCodec.configure`
receives it as the output target. There is no `SurfaceControl`, no `ImageReader` and no
`android.media.Image` reference, so the design does not need a
`GraphicBuffer` ABI; it needs a buffer queue with the old `ANativeWindow`
contract.

**The queue.** `Surface` owns a `BufferQueue`: fixed-size buffers
(1280×720, `RGBA_8888` for the window, the decoder's format for the video
surface), three slots (front, queued, free), and states `FREE`,
`DEQUEUED`, `QUEUED`, `ACQUIRED`. `dequeueBuffer` blocks with a timeout
when no slot is free; `queueBuffer` marks a slot ready and records the
frame's presentation time; `cancelBuffer` returns a dequeued slot. A frame
has at most one owner at a time, and a buffer is never freed while a
consumer still holds it — the same ownership rule the Android
`BufferQueue` has, because ExoPlayer's renderer depends on buffers staying
valid until `releaseOutputBuffer` returns.

**Fences.** The stock kernel's `sync_file`/`sw_sync` support is unproven,
so the first version uses EGL's implicit synchronization (`eglSwapBuffers`
for GL producers) and a CPU wait for the Cedar helper's buffers; explicit
fences are a later optimization behind the same interface. A missing fence must
never be "no synchronization": the compositor waits on the producing thread's
completion, or the frame is dropped, rather than scanned out half-written.

**Formats.** The window's format is `RGBA_8888`; the decoder's buffer
format is whatever the codec's `MediaFormat` says (`COLOR_FormatYUV420Flexible`
advertised, planar/semi-planar accepted). `ANativeWindow_setBuffersGeometry`
(and the data space where the API level has it) resizes the queue; a resize while
a frame is queued waits for it, then reallocates all slots, as Android
does.

**Presentation and composition.** There is no hardware composer, so the
compositor is ours:

* the window's Surface is the EGL window surface the runtime already owns
  through [eglpresent.c](../player/androidrt/src/eglpresent.c);
* the video surface is an offscreen GL texture (or an RGBA buffer) that the
  MediaCodec shim renders into;
* each frame, the compositor draws the View tree into the window Surface,
  then draws the video surface's texture at the `SurfaceView`'s bounds, then
  swaps. Z-order follows the View tree: a `SurfaceView` below a View is
  drawn before it, and a View above it covers it.

`SurfaceView` is therefore a punched rectangle and an offscreen buffer, not
a second scan-out plane: the stock display stack has no overlay to put it
on, and a second DRM plane does not exist on the TrimUI path. That is a
performance decision to measure, not a free one: compositing 720p video into
a 720p window is a full-screen read and write per frame, and the frame
budget in A2 assumes it.

`lockCanvas` gives a CPU-mapped buffer for the View renderer; drawing into
it is the software rasterizer's job (C), and `unlockCanvasAndPost` queues
it exactly as `queueBuffer` does. The dirty rectangle is carried with the
buffer so the compositor can copy only what changed.

### A2. MediaCodec

The APK's 20 methods are synchronous mode only: `configure`, `start`,
`dequeueInputBuffer`, `getInputBuffer`, `queueInputBuffer`,
`dequeueOutputBuffer`, `getOutputBuffer`, `getOutputBuffers`,
`getInputBuffers`, `getOutputFormat`, `releaseOutputBuffer`, `flush`,
`stop`, `release`, `setParameters`, `setVideoScalingMode`,
`setOutputSurface`, `setOnFrameRenderedListener`, `createByCodecName`,
`queueSecureInputBuffer`. There is no `setCallback`/`setOnFrameAvailableListener`,
so the async mode is not on the critical path (it can be added later behind
the same buffers).

**The loop.** `dequeueInputBuffer(timeoutUs)` hands the app an empty input
slot; `queueInputBuffer` carries `offset`, `size`, `presentationTimeUs` and
`flags` (`BUFFER_FLAG_CODEC_CONFIG` for SPS/PPS, `BUFFER_FLAG_END_OF_STREAM`
for EOS); the shim feeds the helper; decoded frames come back as output
slots with `BufferInfo` (`offset`, `size`, `presentationTimeUs`, `flags`:
`BUFFER_FLAG_KEY_FRAME`, `BUFFER_FLAG_END_OF_STREAM`).
`releaseOutputBuffer(index, render=true)` is the frame-present call: when
`render` is true the frame is handed to the Surface's queue and becomes the
next video frame; when false it is recycled without display, as ExoPlayer's
dropped-frame path expects.

**Codec discovery steers the stream.** ExoPlayer asks
`MediaCodecList` for decoders and `MediaCodecInfo.getCapabilitiesForType`
for profiles, levels and colour formats. What the shim advertises decides
what YouTube serves: only advertise what can actually be decoded — H.264
and HEVC (Cedar), VP9 at no more than 720p, and **no AV1** — and report
the colour formats the pipeline accepts (`COLOR_FormatYUV420Flexible` and
the planar/semi-planar formats). Advertising VP9 1080p or AV1 to make the
app "feel supported" would make ExoPlayer choose a stream the device
cannot decode; the honest list is also the faster one.

**The decoder behind it.** The Cedar helper is the same shape as the
ffmpeg bridge in [VIDEO_VPU_OFFLOAD.md](VIDEO_VPU_OFFLOAD.md): a small C
program that `dlopen`s the firmware's CedarX libraries, opens
`/dev/cedar_dev` with ION/CMA buffers, decodes one stream, and writes
frames at a fixed contract (width, height, stride, pixel format, PTS,
key-frame flag). The shim copies each frame into an output buffer (or, where
the driver allows, wraps the dma-buf and skips the copy). The helper runs
in its own process so a vendor-library crash is a decoder restart, not an
app crash.

The CPU is the fallback, not the plan: the existing ffmpeg pipe can decode
a sample at low resolution, but it is not expected to play 720p H.264 at
30 fps on four
A53s while the UI and the compositor run. The first gate (A2) measures
this rather than asserting it.

**Audio.** ExoPlayer's audio renderer uses `AudioTrack` (18 methods:
`write`, `play`, `pause`, `flush`, `stop`, `release`,
`getPlaybackHeadPosition`, `getTimestamp`, `getMinBufferSize`,
`getSampleRate`, `setVolume`, `setStereoVolume`, …). `AudioTrack` writes
PCM into ALSA, and `getPlaybackHeadPosition`/`getTimestamp` come from
ALSA's delay, not from a guessed clock; that is what ExoPlayer uses for
A/V sync. `AudioManager` (15 methods) carries focus and stream volume;
`AudioAttributes` (6) the usage. The existing OpenSL ES/ALSA path is the
same device underneath, and `MediaPlayer` (22 methods) stays as the app's
secondary path.

**DRM and secure buffers.** `MediaDrm` (16 methods) and `MediaCrypto` (4)
are referenced, and the ExoPlayer fork names Widevine, PlayReady and
ClearKey. There is no Widevine CDM on the device, so the shim can support
ClearKey only and must answer Widevine's absence as Android does: no
`MediaDrm` for that UUID, so the app fails DRM-protected titles with its
own error path. Non-DRM videos are not affected. Claiming a Widevine
device would be worse than failing: it would make the app try a secure
path that cannot decode.

### A3. Gates and test APKs

| Gate | Test APK | Pass criterion |
|---|---|---|
| A1 | surface test: a JNI call fills the Surface with a colour and a moving pattern, then `releaseOutputBuffer`-style presentation | the panel shows it, no tear, no half-written frame, 60 swaps/s measured |
| A2 | H.264 720p30 decode through `MediaCodec` to a `Surface` | ≥24 fps presented, ≥95 % of frames on time, no more than 2 % dropped, A/V drift < 50 ms over 60 s |
| A3 | `AudioTrack` sine/PCM plus video, seek and pause | audible, in sync, no underrun over 60 s, pause/resume resumes where it stopped |
| A4 | tiny ExoPlayer app (DASH/HLS manifest) | ExoPlayer selects H.264, plays through the shim, switches surface on resize, exits without a leak |
| A5 | capability steering | `MediaCodecList` never offers AV1 or 1080p VP9, and ExoPlayer picks an AVC stream as a result |

If A2 fails, Workstream A stops there. CPU decode at 720p is not a fallback
that plays video; it is a fallback that plays a slideshow, and it must be
reported as such rather than shipped as "SmartTube works".

## Workstream B: the WebView bridge

### B1. What the app asks for

`WebView`'s 29 methods are the API: `loadUrl`, `loadDataWithBaseURL`,
`evaluateJavascript(String, ValueCallback)`, `addJavascriptInterface`,
`postWebMessage`, `createWebMessageChannel`, `getSettings`, `getWebViewClient`,
`getWebChromeClient`, `getWebViewLooper`, `destroy`,
`setDataDirectorySuffix`, the Safe Browsing calls, and the renderer-process
calls. `WebSettings` (12) sets JavaScript, the user agent, cache mode,
network loads and force-dark. `CookieManager.getInstance` is the cookie
store. `WebViewClient.shouldOverrideUrlLoading` and
`onPageCommitVisible`, and `WebChromeClient.onConsoleMessage`, are the
callbacks the app overrides, and `WebResourceRequest` (`getUrl`,
`isForMainFrame`, `isRedirect`) is what the override sees.

The assets make the stakes clear: `po_token.html`/`po_token2.html` and the
`nsigsolver` JavaScript are part of playback, not decoration (see
[dependency_report.md](dependency_report.md)). The signature solver runs
in V8 (`libj2v8.so`, already in the APK); whether the PO-token pages run
in the WebView is the first thing the B0 spike must measure. Until it
does, this design does not claim that playback survives without WebView.

### B2. Engine choice

Two candidates, decided by measurement, not by preference:

| Engine | Fit | Cost |
|---|---|---|
| **WPE WebKit** | embeddable WebKit port, GL/EGL, no X11 needed, smaller than Chromium | still a browser engine; needs a WPE backend (fdo/dmabuf or SHM) and a JavaScript interface mapping; Android-WebView API is a translation |
| Chromium (CEF) | closest to Android's WebView (same engine family); Android-WebView semantics are nearly native | hundreds of MB on disk and a large RSS; on a 1 GB device it is likely out of budget before it is out of features |

The design proceeds with **WPE WebKit** and keeps Chromium as the
documented fallback only if WPE's page compatibility fails. The decision
gate is a spike (B0), not this paragraph: a page with JavaScript, an
`evaluateJavascript` round trip, a Java interface call and a cookie must
run, and RSS must stay under the budget in the table below.

### B3. Process and IPC

The engine runs in its own process. The host side is the WebView shim in
the AndroidRT process; the engine side is a small C program around WPE.

```text
androidrt (UI thread)                     webview engine process
WebView shim  ── unix socket, length-prefixed frames ──  WPE page
   settings       Create(pageId, w, h)                   WebKitWebView
   loadUrl        LoadUrl(pageId, url)
   evaluateJs     EvalJs(requestId, script)   ──►  result
   js interface   JsCall(pageId, ifaceId, method, args)  ◄── injected proxy
   cookies        CookieGet/Set(host, name, value)
   callbacks      ShouldOverride(requestId, url)  ──►  bool
                  Console(level, message)
                  PageCommitted(url)
   destroy        Destroy(pageId)
```

Every message is a length-prefixed frame with an operation byte and a
JSON body; requests carry an id and replies echo it. The socket is
created by the engine and passed to the host, so a crashed engine is a
closed socket, and the shim can report "WebView unavailable" instead of
hanging. Callbacks are delivered on the UI thread, as Android delivers
them; `evaluateJavascript`'s `ValueCallback` runs there too.

**The JavaScript interface** is the mapping that has no direct WPE
equivalent. On `addJavascriptInterface(object, name)`, the host registers
the object's class and method names, injects a proxy under `window.<name>`
whose functions post `{interface, method, args}` to a WPE script message
handler, and the engine forwards that message to the host as a `JsCall`.
The host resolves the object by id, invokes the method through the JNI
object model, and posts the result back (or a `null` result if the method
is void). Only methods are exposed, never fields, and only where the app
annotated them, as Android's `JavascriptInterface` does.

**Cookies** map `CookieManager` to WPE's `WebsiteDataManager` cookie
store, persisted under the app's data directory, so the sign-in session
survives a restart. **The user agent** comes from `WebSettings`; the
default is an Android-like UA, because the app may sniff it. **Safe
Browsing** is answered as disabled (`setSafeBrowsingEnabled(false)` is
honoured, `startSafeBrowsing` does nothing, `getSafeBrowsingPrivacyPolicyUrl`
returns null), with one log line saying so; pretending it is on would be a
lie the app can act on. **Force-dark** is a no-op the settings accept,
since the engine's rendering is ours to theme.

### B4. Memory and failure policy

The budget table below is a target to be proven, not a measurement. If the
engine cannot stay inside it, the answer is not a smaller engine with
missing pages: it is "no WebView on this device", with the reason, the
same honest verdict the APK Store already gives for a Java-tier app. A
WebView that silently fails to render a page is worse than one that says
it cannot open.

Google's sign-in inside an embedded WebView is a known risk (providers may
reject embedded user agents). It is a B1 test, not an assumption: if
Google refuses the page, sign-in through the app is blocked and must be
reported as such; a local-only or code-based sign-in is a product
question, not a runtime one.

## Workstream C: View, Canvas and Leanback

### C1. What has to exist

`View` (325 method names), `Window` (42), `Canvas` (35), `Paint`
(37), `Bitmap` (32), `Rect` (19), `KeyEvent` (28), `MotionEvent` (25),
`DisplayManager` (4), plus Leanback's `BrowseSupportFragment` (86),
`HorizontalGridView` (61), `Presenter` (10), `ArrayObjectAdapter` (22) and
`PlaybackTransportControlGlue` (29), on top of AppCompat's 389 and
RecyclerView's 186 app classes. This is the largest surface in the whole
plan, and it is not optional: the app has no other UI.

The framework classes are provided the way AndroidRT already provides its
JNI surface: real classes in the JNI object model, with fields and
methods implemented in C, so the DEX interpreter dispatches to them
normally. `View`'s 325 method names do not all need behaviour on day
one; the gate is the subset Leanback actually calls, which the first
Leanback page measures. A method that is called and not implemented is a
`NoSuchMethodError` the app shows, not a silent no-op — which is why the
order is measure, then implement, then repeat.

### C2. Measure, layout, draw

* **Measure/layout.** `View.measure`/`layout` with `MeasureSpec` and
  `ViewGroup.LayoutParams`; `FrameLayout`, `LinearLayout`, `RelativeLayout`
  and RecyclerView/Leanback's `BaseGridView` are the layouts Leanback and
  AppCompat build on.
  Layout runs only when a request is dirty (`requestLayout`), not every
  frame.
* **Draw.** A software rasterizer implements `Canvas`'s 35 methods
  (rectangles, lines, paths, text, bitmaps, clipping, save/restore,
  transforms, layers). It targets 1280×720 into the window Surface's
  buffer. Where a view's subtree is static it is cached as a layer and
  re-blitted (the equivalent of `setLayerType`), and only dirty rectangles
  are redrawn; a full 720p redraw per frame on four A53s is affordable
  only if the tree is small, so the cache is part of the design, not a
  later optimization.
* **Text.** `Paint`'s text methods need a real font stack: the APK ships
  Roboto (five faces, 635 KB) and Leanback's metrics depend on them. The
  design uses FreeType (or an equivalent) with the APK's own
  `assets/fonts`, not the firmware's fonts, and measures text layout
  against `Paint.getTextBounds`/`measureText`.
* **Bitmaps.** `Bitmap` (32 methods) and Glide's image loading need PNG,
  JPEG and WebP. Glide's `libglide-webp.so` covers WebP through
  `libjnigraphics` (`AndroidBitmap_*`), which the runtime must provide;
  PNG/JPEG decode is the runtime's own. Bitmaps are the UI's largest heap
  consumer after the browser engine: a row of 16:9 thumbnails at 320×180
  is 230 KB each in RGBA, and the cache has a hard cap in the budget.

### C3. Resources and themes

`Resources`/`AssetManager`/`Resources.Theme` are how the app gets its
strings, dimens, colours, styles and drawables: 1,533 files, 185 colour
state lists (163 in `color` plus the `-v31`, `-v23` and `-night-v8`
variants), nine-patch files, and Leanback's theme. `resources.arsc` must be parsed for configurations, styles and
themed attributes, and `Resources.getIdentifier`/`getString`/`getDimension`
must answer. The runtime already has an AXML decoder
([player/apkstore_axml.go](../player/apkstore_axml.go)) for the manifest;
this is the fuller `arsc` reader on top of the same chunk model.

The Leanback theme is what makes the TV UI look like itself; without it
the app still runs, but rows, cards and the title bar lose their
backgrounds and text colours. The gate is a Browse screen with three rows
of cards and a title, read from the APK's own resources, at no less than
24 fps with D-pad focus moving between rows and cards.

### C4. Input and focus

The Smart Pro's D-pad and buttons become `KeyEvent`s
(`DPAD_UP`/`DOWN`/`LEFT`/`RIGHT`/`CENTER`, `BACK`, media keys); focus
search follows the View tree's focusable nodes; `HorizontalGridView` moves
focus horizontally and the row above/below vertically, as Leanback
expects. The existing evdev reader and `AInputQueue` are the source; the
new part is the Java-side `KeyEvent`/`MotionEvent` objects and the focus
graph. Touch can stay a `MotionEvent` path if the panel has it; the TV UI
is usable without it.

Accessibility is referenced (13 classes, 263 method names) but is not
a gate: `AccessibilityManager.isEnabled()` must answer false and the
accessibility events must be no-ops, not crashes.

## Budgets and phase gates

These are targets to prove on the device, not measurements. They are
listed so that "it works" has a number attached to it, and so that a stage
that cannot meet its number stops before the next stage spends memory on
top of it.

| Stage | Resident target | Plus | What it buys |
|---|---:|---|---|
| Hub alone | ~110–140 MB (recorded in [CHANGELOG.md](../CHANGELOG.md)) | — | the handheld's own UI |
| A (media) | +80–120 MB | 3 × 720p buffers (~11 MB), Cedar ION buffers, audio | 720p video with UI |
| B (WebView) | +60–120 MB (WPE) | engine process, its JS heap, cookies | PO token and sign-in |
| C (Leanback) | +40–90 MB | View tree, bitmap cache, resources, fonts | the app's own UI |

The 1 GB device with a swap file should have room for A and C at those
targets;
B is the stage that decides whether all three fit at once. That is why B
is measured before C is built: a browser engine that takes 200 MB leaves
no room for the UI, and a UI that takes 90 MB leaves none for the engine.

| Gate | Built | Stop if |
|---|---|---|
| A1 | Surface buffer queue + compositor | a frame tears, or 60 swaps/s cannot hold |
| A2 | MediaCodec + Cedar helper, H.264 720p | < 24 fps, or A/V drift > 50 ms |
| A3 | AudioTrack + A/V sync, seek | underruns or drift over 60 s |
| A4 | tiny ExoPlayer app | the renderer cannot complete a play/stop/resize cycle |
| A5 | capability steering | the app selects AV1 or 1080p VP9 anyway |
| B0 | WPE page: JS eval, interface call, cookie | the page cannot render or RSS exceeds +120 MB |
| B1 | PO-token/signature page | the page needs an API the engine lacks, or playback breaks |
| B2 | SmartTube WebView flow (sign-in) | the provider rejects the embedded engine |
| C1 | View/Canvas test: 100 views, text, images | < 24 fps at 720p, or text metrics wrong |
| C2 | Leanback Browse page, D-pad | focus does not move, or the page cannot be built from resources |
| C3 | SmartTube itself: browse, play, overlay | any earlier gate's number regresses |

The order is the specification's: a minimal video player first, then
WebView, then the full Leanback UI. A single stage that integrates all
three is not a milestone; it is a way to have three unknown failures at
once.

## Risks

| Risk | Why it is real | Mitigation / stop |
|---|---|---|
| Cedar VP9 is 720p@30 | the A133 datasheet says so; YouTube offers VP9 and AV1 | advertise AVC/HEVC only; verify ExoPlayer's selection (A5) |
| No Widevine CDM | `MediaDrm` and `MediaCrypto` are referenced; Widevine is not on the device | ClearKey only; DRM titles fail through the app's own error path |
| WebView memory | 1 GB total, browser engine is the largest consumer | B0 budget gate; no engine → explicit "no WebView" |
| Embedded sign-in | providers may reject an embedded user agent | B2 test; report sign-in as blocked if refused |
| API level 34 on a 28 runtime | measured API-30 calls | per-program compatibility level; answer the calls |
| View layer size | 325 `View` methods, 829 Leanback classes | implement the measured Leanback subset first; no-op only what is never called |
| Composition cost | no composer/overlay; video is copied into the window | measure A2 at 720p; if the copy is the bottleneck, revisit dma-buf/plane composition |
| Interpreter gaps | `invoke-polymorphic` and `altMetafactory`'s marker form unsupported (D8's `StringConcatFactory` concat and `LambdaMetafactory` lambdas/method references run); 23,404 classes | measure the first Java failure; implement the opcode/class the app actually needs |
| J2V8 JNI depth | 103 `Java_*` natives, V8 threads, callbacks | host JNI test with the real library before B0 |
| Firebase/GMS absence | 545 + 296 classes; Dynamite modules | make absence a caught exception, not a startup crash |
| `libstdc++` / `_ctype_` / ALooper | measured ELF imports | provide them in the bionic shim before A4 |

## What this document does not prove

* No stage has run on a handheld. Every frame rate, every megabyte and
  every gate number is a target, not a measurement; the device baseline in
  [dependency_report.md](dependency_report.md) is the recorded 25-title
  table, and the host suite (452 passed) is a host result, not a device
  one.
* No browser engine has been built or embedded here; WPE is the chosen
  candidate, not a verified one.
* No Cedar decoder has been written here; the VPU path is a desk
  investigation ([VIDEO_VPU_OFFLOAD.md](VIDEO_VPU_OFFLOAD.md)) with an
  on-device probe still to run.
* No View/Canvas code exists; the 325-method surface is what the DEX
  references, not what has been implemented.
* The memory budgets are engineering targets derived from the APK's parts
  and the device's 1 GB, not measurements of the final processes.

The first commit that follows this document should be the A1 Surface test
APK, because it is the only stage whose failure does not depend on a
vendor library: if a buffer cannot be presented, nothing above it matters.
