#!/bin/sh
# run-smoke.sh — AndroidRT smoke tests on the host: no device, no cross
# toolchain, no GPU. Everything is built with the host compiler into
# $SMOKE_WORK (default tests/smoke/tmp, git-ignored) and driven headlessly.
#
# Linux (the full suite):
#   1. runner build + export hygiene (only the Android ABI is exported)
#   2. ELF reader vs binutils readelf on real host libraries
#   3. APS2 (Android packed relocation) decoder unit test
#   4. the glibc-linked lifecycle game (host-loader path)
#  4b. the JNI environment with the Minecraft class pack (fake_jnigame.c)
#  4c. the androidx GameActivity bridge (fake_gameact.c)
#  4d. the SDL2 driver: SDLActivity's Java side in C (fake_sdl2app.c)
#   5. NDK-shaped games linked against versioned stub libc.so/liblog.so/...:
#      --scan report, the full compat suite, trap/zero/strict policies
#   6. the android_native_app_glue contract game (looper, input, choreographer)
#   7. the EGL present layer against a mock libEGL/libgbm/libdrm (gbm, native,
#      and the stock-TrimUI defaults: firmware libEGL, the SDL-hosted backend
#      on the PowerVR models, native + fbdev window without SDL2 and on the
#      Mali Smart Pro S), and the SDL-hosted backend against a fake libSDL2
#      (explicit, context-first, probe contexts, eglReleaseThread, both
#      automatic fallbacks, SDL2 missing or failing, a default display that
#      never comes up), and the game's GLES imports bound to the libraries
#      beside its libEGL (mock_gles.c, a decoy on the library path)
#   8. surface probe (host as is, then against the mock GPU), its "SDL:"
#      verdict against the fake libSDL2, the stock firmware's libEGL first
#      (a staged firmware tree beats a decoy on the library path), and inside
#      the runner
#   9. ALooper + AInputQueue probe
#  10. OpenSL ES audio probe
# Windows (MinGW/MSYS): the legacy subset (dlopen lifecycle, surface and
# audio probes) — there is no ELF loader to test there.
#
# Exit 0 when every assertion passed.
set -eu

HERE="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
SRC="$HERE/../../src"
. "$HERE/workpath.sh"
WORK="${SMOKE_WORK:-$HERE/tmp}"
if ! smoke_work_check "$WORK"; then
    echo "SMOKE_WORK contains a control or invisible character: $WORK" >&2
    echo "Set SMOKE_WORK to a plain path, for example /tmp/androidrt-smoke." >&2
    exit 2
fi
STAGED="$WORK/staged"
LIBDIR="$STAGED/lib/arm64-v8a"
CC="${CC:-gcc}"
WARN="-Wall -Wextra -Wno-unused-parameter"
TO=""
command -v timeout >/dev/null 2>&1 && TO="timeout 120"

# ── where the suite can actually run ───────────────────────────────────
# Half of this file needs an ELF loader, epoll/uinput and a DRM/GBM stack to
# test against, so it needs Linux. A Windows host with WSL has that Linux right
# here: re-execute the suite inside the distribution and report its status, so
# `sh tests/smoke/run-smoke.sh` is the whole suite on this machine instead of a
# legacy subset with a skip line. ANDROIDRT_SMOKE_WSL names the distribution
# (default Ubuntu-24.04); ANDROIDRT_SMOKE_WSL=no keeps the MinGW subset.
case "$(uname -s)" in
    *MINGW* | *MSYS* | CYGWIN*)
        if [ "${ANDROIDRT_SMOKE_WSL:-auto}" != no ] && command -v wsl.exe >/dev/null 2>&1; then
            _distro="${ANDROIDRT_SMOKE_WSL:-Ubuntu-24.04}"
            if wsl.exe -d "$_distro" -e sh -c 'command -v cc >/dev/null && command -v readelf >/dev/null && command -v file >/dev/null' >/dev/null 2>&1; then
                _win=$(cygpath -m "$HERE" 2>/dev/null || printf '%s' "$HERE")
                _wsl=$(wsl.exe -d "$_distro" wslpath -u "$_win" 2>/dev/null | tr -d '\r')
                if [ -n "$_wsl" ]; then
                    echo "== this host has Linux ($_distro): the full suite runs there =="
                    wsl.exe -d "$_distro" -e sh -c "cd '$_wsl' && exec sh run-smoke.sh"
                    exit $?
                fi
            fi
            echo "NOTE: no Linux host with cc/readelf/file in WSL (tried $_distro) — running the Windows subset"
        fi
        ;;
esac

rm -rf "$WORK"
mkdir -p "$LIBDIR" "$STAGED/assets" "$WORK/stubs"
printf 'hello androidrt\n' > "$STAGED/assets/hello.txt"

PASSED=0
FAILED=0
SKIPPED=0
OPTIONAL=0
pass() { echo "PASS: $1"; PASSED=$((PASSED + 1)); }
fail() { echo "FAIL: $1"; FAILED=$((FAILED + 1)); }
# skip <what>: a case that could not run. Not a pass: the summary refuses to
# report green while any case was skipped, so a host that lacks a facility can
# never again look like a suite that checked it.
skip() { echo "SKIP: $1"; SKIPPED=$((SKIPPED + 1)); }
# An optional fixture is a third-party download the repository does not carry
# (the Meritous APK). Its absence is documented and does not make the suite
# incomplete: every assertion around it still runs whenever the file is there.
optional_skip() { echo "SKIP (optional fixture): $1"; OPTIONAL=$((OPTIONAL + 1)); }
# run_to <log> <command...>: run it, keep its output, put the status in RC
run_to() {
    _log="$1"
    shift
    set +e
    "$@" > "$_log" 2>&1
    RC=$?
    set -e
}
# expect <what> <log> <fixed string>
expect() {
    if grep -qF -- "$3" "$2"; then pass "$1"; else fail "$1 (no \"$3\" in $2)"; fi
}
expect_not() {
    if grep -qF -- "$3" "$2"; then fail "$1 (unexpected \"$3\" in $2)"; else pass "$1"; fi
}
expect_rc() { # expect_rc <what> <wanted> — against RC
    if [ "$RC" = "$2" ]; then pass "$1"; else fail "$1 (exit $RC, wanted $2)"; fi
}
count_of() { grep -cF -- "$2" "$1" || true; }
expect_count() { # expect_count <what> <log> <wanted count> <fixed string>
    _n=$(count_of "$2" "$4")
    if [ "$_n" = "$3" ]; then pass "$1"; else fail "$1 ($_n lines with \"$4\" in $2, wanted $3)"; fi
}

export ANDROIDPAK_APK="$STAGED/game.apk"
export ANDROIDPAK_STAGED="$STAGED"
export ANDROIDPAK_DATA="$WORK/data"
# A host with a real libSDL2 must not change the results: no case loads one
# unless it points ANDROIDPAK_SDL_LIB at the fake SDL2 itself.
export ANDROIDPAK_SDL_LIB="$WORK/no-libSDL2-2.0.so.0"

case "$(uname -s)" in
    *MINGW* | *MSYS* | CYGWIN*) PLATFORM=windows ;;
    *) PLATFORM=linux ;;
esac

JNILIBS=""
if [ "$PLATFORM" = linux ]; then JNILIBS="-ldl -lm"; fi

MAPBIN="$WORK/gamepadmap"
[ "$PLATFORM" = windows ] && MAPBIN="$MAPBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/fake_gamepadmap.c" "$SRC/gamepadmap.c" \
    -o "$MAPBIN" -lm
run_to "$WORK/gamepadmap.log" "$MAPBIN"
expect_rc "controller mapping and axis calibration" 0

# ── 0. virtual mouse: Menu's touch controls ─────────────────────────
# Android apps answer a touchscreen, not JukaHub's relative mouse, so the
# runtime turns the right stick and A into one on Menu. The probe records
# the injected MotionEvents and checks the toggle, the tap/drag, the dead
# zone and clamp, TrimUI's swapAB, and the Select + L2 JukaHub menu chord.
echo "== virtual mouse: Menu's touch controls =="
GMINBIN="$WORK/gamemaker-input"
[ "$PLATFORM" = windows ] && GMINBIN="$GMINBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/gamemaker_input_test.c" \
    "$SRC/gminput.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" \
    "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" \
    "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$GMINBIN" $JNILIBS -pthread -lm
run_to "$WORK/gamemaker-input.log" "$GMINBIN"
expect_rc "GameMaker's registered input natives" 0
expect "the input dispatch checks passed" "$WORK/gamemaker-input.log" \
    "PASS: every GameMaker input dispatch check passed"
if grep -q '^FAIL: ' "$WORK/gamemaker-input.log"; then grep '^FAIL: ' "$WORK/gamemaker-input.log"; fi

VPBIN="$WORK/virtualmouse"
[ "$PLATFORM" = windows ] && VPBIN="$VPBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/virtualmouse_test.c" "$SRC/virtualmouse.c" \
    -o "$VPBIN" -lm
run_to "$WORK/virtualmouse.log" "$VPBIN"
expect_rc "the virtual touch controls" 0
expect "every pointer check held" "$WORK/virtualmouse.log" \
    "[vpointer] all assertions held"
if grep -q '\[vpointer\] FAIL' "$WORK/virtualmouse.log"; then grep '\[vpointer\] FAIL' "$WORK/virtualmouse.log"; fi

# The overlay is drawn at the swap, into the game's own frame, with scissor
# clears. The probe gives it a fake GLES table and checks it is invisible
# while touch mode is off, follows the stick and A, and restores GL state.
echo "== virtual mouse: the visible overlay =="
OVBIN="$WORK/touchoverlay"
[ "$PLATFORM" = windows ] && OVBIN="$OVBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/touchoverlay_test.c" "$SRC/touchoverlay.c" "$SRC/virtualmouse.c" \
    -o "$OVBIN" -lm
run_to "$WORK/touchoverlay.log" "$OVBIN"
expect_rc "the visible touch overlay" 0
expect "every overlay check held" "$WORK/touchoverlay.log" "[toverlay] all assertions held"
if grep -q '\[toverlay\] FAIL' "$WORK/touchoverlay.log"; then grep '\[toverlay\] FAIL' "$WORK/touchoverlay.log"; fi

# The screenshot flash: while an app has the panel JukaHub draws nothing, so
# the picture it saves from the framebuffer has its confirmation drawn by the
# app itself. The probe hands the flash a fake GLES table, a file to announce
# in and the real clock, and checks it stays dark without the file or with one
# left over from before, covers the panel in eighths while it lasts, restarts
# on a second screenshot and puts the GL state back.
echo "== screenshot: the flash on the app's own screen =="
SFBIN="$WORK/shotflash"
[ "$PLATFORM" = windows ] && SFBIN="$SFBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/shotflash_test.c" "$SRC/shotflash.c" \
    -o "$SFBIN" -lm
run_to "$WORK/shotflash-none.log" env -u JUKAHUB_SCREENSHOT_FLASH "$SFBIN"
expect_rc "the screenshot flash with nothing to read" 0
expect "the flash stays dark without JUKAHUB_SCREENSHOT_FLASH" "$WORK/shotflash-none.log" \
    "PASS: without JUKAHUB_SCREENSHOT_FLASH nothing is drawn"
if grep -q '\[shotflash\] FAIL' "$WORK/shotflash-none.log"; then grep '\[shotflash\] FAIL' "$WORK/shotflash-none.log"; fi
run_to "$WORK/shotflash.log" env JUKAHUB_SCREENSHOT_FLASH="$WORK/screenshot.flash" "$SFBIN"
expect_rc "the screenshot flash over a live announce file" 0
expect "every flash check held" "$WORK/shotflash.log" "[shotflash] all assertions held"
if grep -q '\[shotflash\] FAIL' "$WORK/shotflash.log"; then grep '\[shotflash\] FAIL' "$WORK/shotflash.log"; fi
run_to "$WORK/shotflash-stale.log" env JUKAHUB_SCREENSHOT_FLASH="$WORK/screenshot.flash" "$SFBIN" --stale
expect_rc "the screenshot flash with a file left over from before" 0
expect "a stale announce file is remembered, not flashed" "$WORK/shotflash-stale.log" \
    "a file already there when the process starts is not a flash"
if grep -q '\[shotflash\] FAIL' "$WORK/shotflash-stale.log"; then grep '\[shotflash\] FAIL' "$WORK/shotflash-stale.log"; fi

# ── 0c. the WebView bridge ──────────────────────────────────────────
# A WebView here is a client of JukaHub's own page renderer: the page is
# requested in a file and the rendered frame comes back in another, so the
# test plays the host and checks the request's shape, the frame's adoption,
# Android's history contract, a failure's reason and the no-renderer case.
echo "== WebView: the page bridge to JukaHub's renderer =="
WVBIN="$WORK/webview"
[ "$PLATFORM" = windows ] && WVBIN="$WVBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/webview_test.c" "$SRC/webview.c" \
    -o "$WVBIN" -lm
run_to "$WORK/webview.log" "$WVBIN"
expect_rc "the WebView bridge" 0
expect "every WebView check passed" "$WORK/webview.log" "SUCCESS: every WebView check passed"
if grep -q '^FAIL: ' "$WORK/webview.log"; then grep '^FAIL: ' "$WORK/webview.log"; fi
run_to "$WORK/webview-nohost.log" "$WVBIN" --no-host
expect_rc "a WebView with no renderer attached" 0
expect "the missing renderer is named" "$WORK/webview-nohost.log" \
    "no host: the reason names the missing renderer"
if grep -q '^FAIL: ' "$WORK/webview-nohost.log"; then grep '^FAIL: ' "$WORK/webview-nohost.log"; fi

# ── 0d. MediaPlayer's video, decoded by ffmpeg ──────────────────────
# The test binary is the decoder: run with the argv apak_videoOpen() builds,
# it writes raw RGBA frames the way ffmpeg does, which checks the argv, the
# frame reader and the exit status without an ffmpeg on the host.
echo "== MediaPlayer video: the ffmpeg decode pipe =="
VPBIN2="$WORK/videoplay"
[ "$PLATFORM" = windows ] && VPBIN2="$VPBIN2.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/videoplay_test.c" "$SRC/videoplay.c" \
    "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
    -o "$VPBIN2" $JNILIBS -pthread -lm
run_to "$WORK/videoplay.log" "$VPBIN2"
expect_rc "the ffmpeg video decoder" 0
expect "every video check passed" "$WORK/videoplay.log" "SUCCESS: every video check passed"
if grep -q '^FAIL: ' "$WORK/videoplay.log"; then grep '^FAIL: ' "$WORK/videoplay.log"; fi

# ── 0d2. picture and sound stay in step while a movie plays ─────────
# The same fake decoder, driven by the real mixer writer thread (no
# WAVMIX_NO_THREAD): the test records the sound position and wall time as
# each frame arrives and checks the sound is within a few milliseconds of
# the picture's timestamp for the whole clip and does not drift away.
echo "== MediaPlayer video: picture and sound stay in step =="
AVBIN="$WORK/avsync"
[ "$PLATFORM" = windows ] && AVBIN="$AVBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/avsync_test.c" "$SRC/videoplay.c" \
    "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
    -o "$AVBIN" $JNILIBS -pthread -lm
run_to "$WORK/avsync.log" "$AVBIN"
expect_rc "the audio/video sync test" 0
expect "every audio/video sync check passed" "$WORK/avsync.log" \
    "SUCCESS: every audio/video sync check passed"
if grep -q '^FAIL: ' "$WORK/avsync.log"; then grep '^FAIL: ' "$WORK/avsync.log"; fi

# ── 0e. the APK's own resources: resources.arsc and compiled XML ────
# A Java app names its layout by id and its strings, colours and sizes by
# further ids; Android resolves all of it through resources.arsc, and aapt
# compiles res/layout/*.xml into binary XML. The test builds such a table and
# layout byte by byte, then checks the table's values (paths, strings, four
# colours, both dimensions), the parsed layout tree, and that bytes which are
# not a table are refused instead of misread.
echo "== the APK's resources: resources.arsc and compiled layouts =="
APKRESBIN="$WORK/apkres"
[ "$PLATFORM" = windows ] && APKRESBIN="$APKRESBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/apkres_test.c" \
    "$SRC/apkres.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/device.c" \
    -o "$APKRESBIN" -pthread -lm
run_to "$WORK/apkres.log" "$APKRESBIN"
expect_rc "the APK resource table" 0
expect "every resource check passed" "$WORK/apkres.log" "SUCCESS: 0 checks failed"
expect "a resource table with more than 128 type chunks keeps its types" "$WORK/apkres.log" \
    "PASS: a resource table with more than 128 type chunks keeps every type indexed"
if grep -q '^FAIL: ' "$WORK/apkres.log"; then grep '^FAIL: ' "$WORK/apkres.log"; fi

# ── 0e2. PNG images: the drawables an app's screen is made of ──────
# A drawable resource is a PNG as often as it is XML, and the runtime
# decodes it itself (src/apkpng.c on top of the built-in inflate.c). The test
# writes the PNG variants aapt ships — truecolour with alpha, an 8-bit and a
# 4-bit palette, rows with the Sub and Paeth filters — into memory and
# checks every pixel, then checks that a corrupt stream and a truncated file
# are refused with a reason instead of read as an image.
echo "== PNG images: the drawables a screen is made of =="
PNGBIN="$WORK/apkpng"
[ "$PLATFORM" = windows ] && PNGBIN="$PNGBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/apkpng_test.c" "$SRC/apkpng.c" "$SRC/inflate.c" \
    -o "$PNGBIN" -lm
run_to "$WORK/apkpng.log" "$PNGBIN"
expect_rc "the PNG decoder" 0
expect "every PNG check passed" "$WORK/apkpng.log" "SUCCESS"
if grep -q '^FAIL: ' "$WORK/apkpng.log"; then grep '^FAIL: ' "$WORK/apkpng.log"; fi

# ── 0e3. Drawables: a colour state list is a drawable ─────────────
# A file under res/color is a <selector> whose items name android:color, and
# AppCompat's windowBackground is usually one: a light theme's page colour.
# The loader refused the whole shape ("no default item to draw"), so those
# windows painted black behind the app's own tree. The test builds the
# compiled XML aapt2 writes, asks the loader for it and reads the pixels back:
# the default item's colour at the size the caller asked for, one pixel when
# it asked for none, Android's last-item fallback, and a reason — not a blank
# — when an item names neither a colour nor a drawable.
echo "== Drawables: a colour state list is a drawable =="
COLOURBIN="$WORK/apkdraw-colour"
[ "$PLATFORM" = windows ] && COLOURBIN="$COLOURBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -Wno-unused-function -I"$SRC" -I"$HERE" "$HERE/apkdraw_colour_test.c" \
    "$SRC/apkdraw.c" "$SRC/apkres.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/device.c" \
    -o "$COLOURBIN" -lm
run_to "$WORK/apkdraw-colour.log" "$COLOURBIN"
expect_rc "the colour state list drawable" 0
expect "a colour list draws the default item's colour" "$WORK/apkdraw-colour.log" \
    "PASS: every pixel is the default item's colour, not the state-only item's"
expect "a selector with nothing to draw is refused by name" "$WORK/apkdraw-colour.log" \
    "PASS: a selector with neither a colour nor a drawable is refused by name"
if grep -q '^FAIL: ' "$WORK/apkdraw-colour.log"; then grep '^FAIL: ' "$WORK/apkdraw-colour.log"; fi

# ── 0e4. The window's theme background, end to end ────────────────
# An activity's window is painted with its theme's android:windowBackground
# before the app's views draw, and for an AppCompat app that value is a colour
# state list reached through a style parent. The runtime used to resolve that
# far and then paint black behind the app's tree. The fixture is shaped the
# way AppCompat ships resources (manifest theme -> parent style ->
# @color/page -> a res/color file), and the test reads the drawn frame back:
# the whole bottom row and right-hand column are the page colour, it covers
# more than 80% of the window, the state list's pressed item is never painted,
# and the app's own views drew on top of it.
echo "== Window background: the theme's page colour, end to end =="
WBBIN="$WORK/windowbg-theme"
[ "$PLATFORM" = windows ] && WBBIN="$WBBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -Wno-unused-function -I"$SRC" -I"$HERE" "$HERE/windowbg_theme_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" \
    "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" \
    "$SRC/apkdraw.c" "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" \
    "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$WBBIN" $JNILIBS -pthread -lm
run_to "$WORK/windowbg-theme.log" "$WBBIN" "$WORK/windowbg-theme.apk"
expect_rc "the theme's window background" 0
expect "the theme's chain resolved @color to the file that holds it" "$WORK/windowbg-theme.log" \
    "the window background is res/color/page.xml"
expect "the window's page colour is what the app's resources name" "$WORK/windowbg-theme.log" \
    "PASS: the whole bottom row of the window is the theme's page colour"
expect "and it covers the window, not a corner of it" "$WORK/windowbg-theme.log" \
    "PASS: the page colour covers more than 80% of the window"
expect "the state list's pressed item is not what gets painted" "$WORK/windowbg-theme.log" \
    "PASS: the state list's pressed item is not what gets painted"
if grep -q '^FAIL: ' "$WORK/windowbg-theme.log"; then grep '^FAIL: ' "$WORK/windowbg-theme.log"; fi

# ── 0f0. DEFLATE: the streams a packer writes, and a corrupt entry ──
# Nearly every entry of a real APK is DEFLATE, and src/inflate.c is the only
# decoder this runtime has. The fixtures in apkzip_test.c cover the block
# shapes RFC 1951 defines; these cover the shapes zlib actually writes (every
# level, strategy and window size, plus multi-block streams from flush
# points), and require a corrupt or truncated entry to be refused with a
# reason instead of crashing or hanging the launch.
echo "== DEFLATE: zlib's own streams, and malformed input =="
if command -v python3 >/dev/null 2>&1; then
    if python3 "$HERE/mkinflatevectors.py" "$WORK/inflate.vectors" > "$WORK/mkinflatevectors.log" 2>&1; then
        INFBIN="$WORK/inflate-zlib"
        [ "$PLATFORM" = windows ] && INFBIN="$INFBIN.exe"
        $CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/inflate_zlib_test.c" "$SRC/inflate.c" -o "$INFBIN" -lm
        run_to "$WORK/inflate-zlib.log" "$INFBIN" "$WORK/inflate.vectors"
        expect_rc "the DEFLATE decoder against zlib" 0
        expect "every zlib stream decoded to its exact bytes" "$WORK/inflate-zlib.log" \
            "decoded to their exact bytes"
        if grep -q '^FAIL: ' "$WORK/inflate-zlib.log"; then grep '^FAIL: ' "$WORK/inflate-zlib.log"; fi
    else
        skip "the DEFLATE decoder against zlib (mkinflatevectors.py failed)"
    fi
else
    skip "the DEFLATE decoder against zlib (no python3 to write the vectors)"
fi
MALBIN="$WORK/inflate-malformed"
[ "$PLATFORM" = windows ] && MALBIN="$MALBIN.exe"
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/inflate_malformed_test.c" "$SRC/inflate.c" -o "$MALBIN" -lm
run_to "$WORK/inflate-malformed.log" "$MALBIN"
expect_rc "a corrupt APK entry is refused, never a crash" 0
expect "every malformed stream was refused with a reason" "$WORK/inflate-malformed.log" \
    "SUCCESS: every malformed stream was refused"

# ── 0f. XML layouts: setContentView(R.layout.main) inflates and draws ─
# An app whose screen comes from an XML layout used to get an empty window:
# only a tree built in code was drawn. The test builds an APK with a compiled
# res/layout/main.xml (a LinearLayout with a TextView, a Button and an element
# whose class this runtime does not have), calls setContentView with the
# layout's id, and reads the framebuffer back — the root's background, the
# title's band and text, the button's band, the placeholder for the unknown
# class, and the placeholder an unreadable layout still sets. -I"$HERE" is for
# the fixture builder the test includes.
echo "== XML layouts: a layout-driven APK inflates and draws =="
LAYOUTBIN="$WORK/layoutinflate"
[ "$PLATFORM" = windows ] && LAYOUTBIN="$LAYOUTBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -I"$HERE" "$HERE/layoutinflate_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$LAYOUTBIN" $JNILIBS -pthread -lm
run_to "$WORK/layoutinflate.log" "$LAYOUTBIN" "$WORK/layout-fixture.apk"
expect_rc "the XML-layout app" 0
expect "every layout check passed" "$WORK/layoutinflate.log" "SUCCESS: 0 checks failed"
expect "the window has a real decor tree and android.R.id.content names a content frame inside it" "$WORK/layoutinflate.log" \
    "PASS: Window.findViewById(android.R.id.content) answers the content frame"
expect "the content frame is a view inside the decor, not the decor itself" "$WORK/layoutinflate.log" \
    "PASS: and the content frame is a view inside the decor, not the decor itself"
expect "an activity's setContentView puts the app's root under that content frame" "$WORK/layoutinflate.log" \
    "PASS: the activity's content view sits under that content frame"
expect "the layout's text came from the APK" "$WORK/layoutinflate.log" \
    "PASS: its android:text resolved through resources.arsc"
expect "the unknown class became a placeholder" "$WORK/layoutinflate.log" \
    "PASS: the element this runtime has no class for became a placeholder View"
expect "the app's declared class and the interface it implements are in the class table" "$WORK/layoutinflate.log" \
    "PASS: the app declares androidx's AppCompatTextView and the interface it implements"
expect "an inflated view is the class the layout declares, not only its alias" "$WORK/layoutinflate.log" \
    "PASS: the inflated view is the class the layout declares"
expect "instanceof answers the declared superclass" "$WORK/layoutinflate.log" \
    "PASS: and it answers the superclass that class declares"
expect "instanceof answers the interface the declared class implements" "$WORK/layoutinflate.log" \
    "PASS: and the interface its declared class implements"
expect "a library widget's tag inflates as the framework widget it wraps" "$WORK/layoutinflate.log" \
    "PASS: an <androidx.appcompat.widget.AppCompatTextView> is a real TextView"
expect "and is found by its android:id" "$WORK/layoutinflate.log" \
    "PASS: findViewById finds the aliased widget by its android:id"
expect "android:alpha fades the view it is on" "$WORK/layoutinflate.log" \
    "PASS: android:alpha=\".5\" in the layout reads back from getAlpha()"
expect "and the faded view is really composited, not replaced" "$WORK/layoutinflate.log" \
    "PASS: a half-transparent view is composited with what is behind it"
expect "setAlpha clamps out-of-range values the Android way" "$WORK/layoutinflate.log" \
    "PASS: setAlpha(2) clamps to 1 and getAlpha() answers 1"
expect "android:scaleType from the layout is what getScaleType() answers" "$WORK/layoutinflate.log" \
    "PASS: android:scaleType=\"centerCrop\" from the layout reads back from getScaleType()"
expect "every standard ScaleType draws where it says" "$WORK/layoutinflate.log" \
    "PASS: CENTER_INSIDE centres a small picture and does not enlarge it"
expect "CENTER_CROP shows a crop, not the whole picture" "$WORK/layoutinflate.log" \
    "PASS: CENTER_CROP fills the box by cropping the picture's edges away"
expect "an unknown ScaleType is refused without crashing" "$WORK/layoutinflate.log" \
    "PASS: ScaleType.valueOf(\"SIDEWAYS\") throws IllegalArgumentException, as Android's does"
expect "ScaleType.values() answers the eight constants" "$WORK/layoutinflate.log" \
    "PASS: ScaleType.values() answers the eight standard constants"
expect "and lists them in order, agreeing with valueOf and the static fields" "$WORK/layoutinflate.log" \
    "PASS: each entry is that constant, in order: name, ordinal, static field and valueOf agree"
expect "a framework object's Class is real reflective metadata, not null" "$WORK/layoutinflate.log" \
    "PASS: Object.getClass on a framework object answers its Class, not null"
expect "and that Class knows its superclass" "$WORK/layoutinflate.log" \
    "PASS: Class.getSuperclass of a framework class is its real superclass"
expect "and its declared fields are readable off the instance" "$WORK/layoutinflate.log" \
    "PASS: Class.getDeclaredField finds a framework class's real field"
expect "the app's setContentView completes with its view tree under android.R.id.content" "$WORK/layoutinflate.log" \
    "PASS: the activity's setContentView completed and installed its root"
expect "and the tree really is under the content frame, with children" "$WORK/layoutinflate.log" \
    "PASS: the activity's view tree is under android.R.id.content, with its children"
expect "the frame counter counts frames actually drawn" "$WORK/layoutinflate.log" \
    "PASS: the frame counter counts one frame per draw of the window"
expect "and a drawn frame holds the tree's colours, not one cleared colour" "$WORK/layoutinflate.log" \
    "PASS: the drawn frame holds the view tree's own colours, not one cleared colour"
# The five members Phony v2.7 logged as unimplemented during launch: the two
# ViewGroup clip flags ComposeView sets, View.isAttachedToWindow, the window's
# WindowInsetsController appearance, and LayoutParams.layoutInDisplayCutoutMode.
expect "ViewGroup clips children by default" "$WORK/layoutinflate.log" \
    "PASS: ViewGroup clipping children is on by default, as Android's is"
expect "and setClipChildren(false) reads back" "$WORK/layoutinflate.log" \
    "PASS: setClipChildren(false), what ComposeView sets, reads back from getClipChildren()"
expect "ViewGroup clips to padding by default" "$WORK/layoutinflate.log" \
    "PASS: ViewGroup clipping to padding is on by default"
expect "and setClipToPadding(false) reads back" "$WORK/layoutinflate.log" \
    "PASS: and setClipToPadding(false) reads back from getClipToPadding()"
expect "a view built in code is not attached yet" "$WORK/layoutinflate.log" \
    "PASS: a view built in code is not attached to a window yet"
expect "and the activity's content view is attached" "$WORK/layoutinflate.log" \
    "PASS: and the activity's content view is attached to the window after setContentView"
expect "Window.getInsetsController answers a real controller" "$WORK/layoutinflate.log" \
    "PASS: Window.getInsetsController answers a real WindowInsetsController"
expect "setSystemBarsAppearance is a real member" "$WORK/layoutinflate.log" \
    "PASS: WindowInsetsController.setSystemBarsAppearance is a real member"
expect "and the appearance bits are stored" "$WORK/layoutinflate.log" \
    "PASS: and the appearance bits it was given are stored"
expect "and a masked clear removes them" "$WORK/layoutinflate.log" \
    "PASS: and a clear masked to those bits removes them"
expect "window attributes answer layoutInDisplayCutoutMode default 0" "$WORK/layoutinflate.log" \
    "PASS: Window attributes answer layoutInDisplayCutoutMode with Android's default 0"
expect "and the cutout mode write is stored" "$WORK/layoutinflate.log" \
    "PASS: and the mode edge-to-edge writes back is the value a later read gets"
# Round thirty-seven: reflection, boxing, thread-local, charset, animation and
# Android service members that Flashlight and ffupdater needed during launch.
expect "Field.get boxes a static int field" "$WORK/layoutinflate.log" \
    "PASS: Field.get of a static int field answers a boxed Integer with its value"
expect "Class.isAssignableFrom knows Button is a TextView" "$WORK/layoutinflate.log" \
    "PASS: Class.isAssignableFrom says a Button is a TextView"
expect "and rejects the reverse" "$WORK/layoutinflate.log" \
    "PASS: and says a TextView is not a Button"
expect "Class.getConstructors lists constructors with parameter types" "$WORK/layoutinflate.log" \
    "PASS: Class.getConstructors lists StringBuilder's constructors with parameter types"
expect "a constructor knows its declaring class and modifier" "$WORK/layoutinflate.log" \
    "PASS: a constructor knows its declaring class and public modifier"
expect "Class.getDeclaredConstructor finds the no-arg constructor" "$WORK/layoutinflate.log" \
    "PASS: Class.getDeclaredConstructor with no parameter types finds the no-arg constructor"
expect "Integer.numberOfLeadingZeros works" "$WORK/layoutinflate.log" \
    "PASS: Integer.numberOfLeadingZeros answers 31 for 1"
expect "Long.getLong returns its default" "$WORK/layoutinflate.log" \
    "PASS: Long.getLong with a missing name answers the default Long"
expect "ThreadLocal stores and reads a value" "$WORK/layoutinflate.log" \
    "PASS: ThreadLocal.get reads back the object set on the same thread"
expect "ValueAnimator.ofFloat holds its value" "$WORK/layoutinflate.log" \
    "PASS: ValueAnimator.ofFloat holds the last value it was built from"
expect "ValueAnimator.start marks it running" "$WORK/layoutinflate.log" \
    "PASS: ValueAnimator.start marks it running with fraction 1"
expect "Charset.forName names the charset" "$WORK/layoutinflate.log" \
    "PASS: Charset.forName(\"UTF-8\") names its charset UTF-8"
expect "Charset.isSupported knows UTF-8" "$WORK/layoutinflate.log" \
    "PASS: Charset.isSupported knows UTF-8"
expect "ServiceLoader.load answers an empty iterator" "$WORK/layoutinflate.log" \
    "PASS: ServiceLoader.load answers a loader whose iterator has no providers"
expect "PackageInfoFlags.of answers a flags object" "$WORK/layoutinflate.log" \
    "PASS: PackageManager.PackageInfoFlags.of answers a real flags object"
expect "ShapeDrawable.getPaint answers a Paint" "$WORK/layoutinflate.log" \
    "PASS: ShapeDrawable.getPaint answers a Paint, not null"
expect "getSystemService(\"alarm\") answers an AlarmManager" "$WORK/layoutinflate.log" \
    "PASS: Context.getSystemService(\"alarm\") answers a real AlarmManager"
expect "LayerDrawable is a Drawable" "$WORK/layoutinflate.log" \
    "PASS: LayerDrawable is a Drawable with zero layers"
expect "Thread.getUncaughtExceptionHandler answers the default handler" "$WORK/layoutinflate.log" \
    "PASS: Thread.getUncaughtExceptionHandler answers the default handler"
expect "CancellationException.initCause answers the exception" "$WORK/layoutinflate.log" \
    "PASS: CancellationException.initCause answers the exception it was given"
expect "LockSupport.parkNanos completes" "$WORK/layoutinflate.log" \
    "PASS: LockSupport.parkNanos completes"
expect "Activity.getApplication answers the Application" "$WORK/layoutinflate.log" \
    "PASS: Activity.getApplication answers the runtime's real Application"
# Round thirty-eight: the runtime members Material Files needed to launch.
expect "System.loadLibrary(\"hiddenapi\") does not throw on the host" "$WORK/layoutinflate.log" \
    "PASS: System.loadLibrary(\"hiddenapi\") is optional on the host and does not throw"
expect "InternalError is a throwable class" "$WORK/layoutinflate.log" \
    "PASS: java.lang.InternalError is a throwable class in the runtime table"
expect "Resources.getString reads the APK string" "$WORK/layoutinflate.log" \
    "PASS: Resources.getString reads the APK string instead of resource_<id>"
expect "Resources.getResourceName answers package:type/entry" "$WORK/layoutinflate.log" \
    "PASS: Resources.getResourceName answers package:type/entry"
expect "Resources.getResourceEntryName answers the entry name" "$WORK/layoutinflate.log" \
    "PASS: Resources.getResourceEntryName answers the entry name"
expect "Resources.getResourceTypeName answers the type name" "$WORK/layoutinflate.log" \
    "PASS: Resources.getResourceTypeName answers the type name"
expect "getIdentifier reads the full package:type/entry form" "$WORK/layoutinflate.log" \
    "PASS: Resources.getIdentifier reads the full package:type/entry form with null type and package"
expect "Class.getModifiers answers PUBLIC|STATIC" "$WORK/layoutinflate.log" \
    "PASS: Class.getModifiers answers PUBLIC|STATIC for an app class"
expect "Class.getEnumConstants answers the enum's constants array" "$WORK/layoutinflate.log" \
    "PASS: Class.getEnumConstants answers the enum's constants array"
expect "Class.getEnumConstants gathers TruncateAt's constants" "$WORK/layoutinflate.log" \
    "PASS: Class.getEnumConstants gathers a framework enum's static constants (TruncateAt)"
expect "Unsafe.theUnsafe is a real Unsafe" "$WORK/layoutinflate.log" \
    "PASS: sun.misc.Unsafe.theUnsafe is a real Unsafe"
expect "Unsafe array object volatile read/write works" "$WORK/layoutinflate.log" \
    "PASS: Unsafe array putObjectVolatile/getObjectVolatile stores an object element"
expect "Unsafe.compareAndSwapObject swaps an array element" "$WORK/layoutinflate.log" \
    "PASS: Unsafe.compareAndSwapObject swaps an array element"
expect "Unsafe compares and swaps an int array element" "$WORK/layoutinflate.log" \
    "PASS: Unsafe compares and swaps an int array element"
expect "Unsafe compares and swaps a long array element" "$WORK/layoutinflate.log" \
    "PASS: Unsafe compares and swaps a long array element"
expect "java.net.URI.create builds a URI" "$WORK/layoutinflate.log" \
    "PASS: java.net.URI.create builds a URI"
expect "URI.getScheme answers file" "$WORK/layoutinflate.log" \
    "PASS: URI.getScheme answers file"
expect "URI.getPath answers the path" "$WORK/layoutinflate.log" \
    "PASS: URI.getPath answers the path"
expect "URI.getHost answers an empty host for file:///" "$WORK/layoutinflate.log" \
    "PASS: URI.getHost answers an empty host for file:///"
expect "java.util.UUID.randomUUID answers a UUID" "$WORK/layoutinflate.log" \
    "PASS: java.util.UUID.randomUUID answers a UUID"
expect "UUID.toString answers the canonical string" "$WORK/layoutinflate.log" \
    "PASS: UUID.toString answers the canonical 36-character string"
expect "UUID.fromString round-trips the same UUID" "$WORK/layoutinflate.log" \
    "PASS: UUID.fromString round-trips the same UUID"
expect "obtainStyledAttributes answers a TypedArray for the fixture style" "$WORK/layoutinflate.log" \
    "PASS: obtainStyledAttributes(style, attrs) answers a TypedArray for the fixture style"
expect "TypedArray.getColor resolves a style's color reference" "$WORK/layoutinflate.log" \
    "PASS: TypedArray.getColor resolves a style's color reference"
expect "TypedArray.getColorStateList answers a non-null ColorStateList" "$WORK/layoutinflate.log" \
    "PASS: TypedArray.getColorStateList answers a non-null ColorStateList"
expect "a framework color reference resolves to the fallback color" "$WORK/layoutinflate.log" \
    "PASS: a framework color reference resolves to the fallback color"
expect "framework color getColorStateList is non-null" "$WORK/layoutinflate.log" \
    "PASS: and getColorStateList answers a non-null ColorStateList for it"
expect "Theme.obtainStyledAttributes resolves the theme's color" "$WORK/layoutinflate.log" \
    "PASS: Theme.obtainStyledAttributes resolves the theme's color to a ColorStateList"
expect "addView(child, index) adds without a bad LayoutParams" "$WORK/layoutinflate.log" \
    "PASS: ViewGroup.addView(child, index) adds without treating the index as LayoutParams"
if grep -q '^FAIL: ' "$WORK/layoutinflate.log"; then grep '^FAIL: ' "$WORK/layoutinflate.log"; fi

# ── 0a. the WAV decoder and mixer behind SoundPool ──────────────
# android.media.SoundPool plays a game's own WAV effects (src/wavmix.c). The
# test builds the WAV variants a title ships, decodes them, and mixes frames
# itself, so the level, panning, rate and looping are checked as numbers.
# Without a sound device the mixer paces silently, which is this host.
echo "== SoundPool: the WAV decoder and mixer =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/wavmix_test.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
    -o "$WORK/wavmix" $JNILIBS -pthread -lm
run_to "$WORK/wavmix.log" "$WORK/wavmix"
expect_rc "the WAV decoder and mixer" 0
expect "every mixer check passed" "$WORK/wavmix.log" "SUCCESS: every wavmix check passed"
if grep -q '^FAIL: ' "$WORK/wavmix.log"; then grep '^FAIL: ' "$WORK/wavmix.log"; fi

# ── 0. the regex engine java.util.regex.Pattern is built on ──────────
# AndroidRT used to hand Pattern.compile to the host's POSIX regcomp, which
# reads \\d as a literal 'd', has no lazy quantifiers or (?:...), cannot put a
# group into a replacement, and does not exist on Windows at all — where a real
# title's startup stopped at its first Pattern.compile. The engine is
# self-contained now, so this runs the syntax Java's own javadoc promises and
# the one pathological pattern that must answer instead of hanging.
echo "== java.util.regex: the engine Pattern sits on =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/jregex_test.c" "$SRC/jregex.c" \
    -o "$WORK/jregex" $JNILIBS
run_to "$WORK/jregex.log" "$WORK/jregex"
expect_rc "the regex engine's checks run" 0
expect "every regex engine check passed" "$WORK/jregex.log" "SUCCESS: 75 checks, 0 failed"
if grep -q '^FAIL: ' "$WORK/jregex.log"; then grep '^FAIL: ' "$WORK/jregex.log"; fi

# ── 0. the canvas fills and what the window is asked to present ──────
# A View tree draws into jnibase.c's software framebuffer, and the runner hands
# the window only the rectangle that changed (or nothing when the frame is
# identical). The row-at-a-time fill the untransformed drawRect uses is new, so
# this pins the exact pixels it paints and the exact rectangle the delta names.
echo "== canvas: the frame the window is asked to present =="
FDBIN="$WORK/framedelta"
[ "$PLATFORM" = windows ] && FDBIN="$FDBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/framedelta_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$FDBIN" $JNILIBS -pthread -lm
run_to "$WORK/framedelta.log" "$FDBIN"
expect_rc "the canvas frame checks run" 0
expect "every canvas frame check passed" "$WORK/framedelta.log" "SUCCESS: 21 canvas frame checks, 0 failed"
if grep -q '^FAIL: ' "$WORK/framedelta.log"; then grep '^FAIL: ' "$WORK/framedelta.log"; fi

# ── 0. what a partial present actually puts on the window ────────────
# The runner uploads only the rectangle that changed, through SDL's streaming
# lock over the firmware's SDL2. A wrong pointer, a wrong pitch or an exclusive
# edge off by one corrupts the screen while every framebuffer-only test still
# passes — so this drives the real window: for a sequence of small, corner,
# multi-rect, sub-row, clipped and translated changes it reads the window back
# and requires it pixel-identical to a full-frame present of the same frame.
# It runs on SDL's dummy video driver in a windowed window (a fullscreen one is
# the monitor's size and SDL would scale the small framebuffer up), so it needs
# no display; without SDL2 to open a window with it is an optional fixture.
echo "== canvas: the pixels a partial present puts on the window =="
PRBIN="$WORK/present-rect"
[ "$PLATFORM" = windows ] && PRBIN="$PRBIN.exe"
$CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/present_rect_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" "$SRC/surface.c" "$SRC/eglpath.c" "$SRC/canvaswindow.c" "$SRC/shotflash.c" \
    -o "$PRBIN" $JNILIBS -pthread -lm
run_to "$WORK/present-rect.log" "$PRBIN"
if grep -q '^SKIP: ' "$WORK/present-rect.log"; then
    optional_skip "no SDL2 window to present into here ($(grep -m1 '^SKIP: ' "$WORK/present-rect.log"))"
else
    expect_rc "the window present checks run" 0
    expect "a partial present puts the same pixels on the window as a full one" "$WORK/present-rect.log" \
        "SUCCESS: 20 window present checks, 0 failed"
    if grep -q '^FAIL: ' "$WORK/present-rect.log"; then grep '^FAIL: ' "$WORK/present-rect.log"; fi
fi

# ── 0. the services an app asks for at startup ────────────────────────
# jnibase.c answers getSystemService for connectivity, power (and its wake
# lock), the vibrator, the battery and the display, plus android.os.Environment
# — the classes a native app that is not a game reaches for before its first
# frame. The test drives them through the JNIEnv function table the way
# compiled JNI code does, with no runner, device or GPU involved.
echo "== JNI services: what getSystemService answers =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -I"$HERE" "$HERE/jniservices_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/jniservices" $JNILIBS -pthread -lm
rm -rf "$WORK/jnisvc"
run_to "$WORK/jniservices.log" env JNISERVICES_ROOT="$WORK/jnisvc" "$WORK/jniservices"
expect_rc "the services an app asks for answer" 0
expect "every service check passed" "$WORK/jniservices.log" "SUCCESS: every service check passed"

# ── a list's rows come from the app's adapter ─────────────────────────
# In Android a ListView is Java: it asks the adapter getCount()/getView() and
# places the views it returns. The runtime now does the same (ArrayAdapter, a
# custom adapter class, the item listener, notifyDataSetChanged and the
# scroll), and this check drives that path with no runner and no device.
echo "== ListView: rows from the app's adapter =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/listview_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/listview" $JNILIBS -pthread -lm
rm -rf "$WORK/listview-data"
run_to "$WORK/listview.log" env JNISERVICES_ROOT="$WORK/listview-data" "$WORK/listview"
expect_rc "the ListView path runs" 0
expect "every ListView check passed" "$WORK/listview.log" "SUCCESS: every ListView check passed"
if grep -q '^FAIL: ' "$WORK/listview.log"; then grep '^FAIL: ' "$WORK/listview.log"; fi
    expect "Locale.forLanguageTag builds a Locale from a tag" "$WORK/jniservices.log" \
        "PASS: Locale.forLanguageTag builds a Locale from a tag"
    expect "LocaleList(Locale[]) answers the locale it was built from" "$WORK/jniservices.log" \
        "PASS: LocaleList(Locale[]) takes the locales"
    expect "Collections.singleton answers a Set of one" "$WORK/jniservices.log" \
        "PASS: Collections.singleton answers a Set"
    expect "ArrayDeque.remove(Object) removes the element it holds" "$WORK/jniservices.log" \
        "PASS: ArrayDeque.remove(Object) removes the element it holds"
    expect "LinkedHashMap(int, float, boolean) is the access-order constructor" "$WORK/jniservices.log" \
        "PASS: LinkedHashMap(int, float, boolean) is the access-order constructor"
    expect "ComponentName(package, class) flattens to package/class" "$WORK/jniservices.log" \
        "PASS: and it flattens to package/class"
    expect "PackageManager.getActivityInfo names the activity" "$WORK/jniservices.log" \
        "PASS: and names the activity it was asked about"
    expect "keySet().removeAll(keys) clears the keys it names" "$WORK/jniservices.log" \
        "PASS: keySet().removeAll(keys) clears the keys it names"
    expect "an explicit Intent keeps its extras across startActivity" "$WORK/jniservices.log" \
        "PASS: an explicit Intent keeps its extras across startActivity"
    expect "and still names the screen it starts" "$WORK/jniservices.log" \
        "PASS: and still names the screen it starts"
    expect "PorterDuff.Mode.SRC_IN is a real mode" "$WORK/jniservices.log" \
        "PASS: PorterDuff.Mode.SRC_IN is a real mode"
# The permission answer is logged with the permission's own name. The format
# used to carry a %s with no argument, so the line named whatever the stack
# held; this fixes the text as well as proving the answer.
expect "the permission answer logs the permission it was asked about" "$WORK/jniservices.log" \
    "checkSelfPermission(android.permission.CAMERA) -> DENIED (the runtime has nothing for it)"
# An id nothing declares answers its own name, from a buffer that lives for
# the whole call, and a Class[] whose element is not a class is not read as one.
expect "Resources.getString names an id the runtime never saw" "$WORK/jniservices.log" \
    "PASS: Resources.getString for an id the runtime never saw names that id"
expect "and names it on the next call too" "$WORK/jniservices.log" \
    "PASS: and answers the same name on the next call"
expect "Class.getDeclaredMethod builds a Method from a Class[]" "$WORK/jniservices.log" \
    "PASS: Class.getDeclaredMethod builds a Method from a Class[]"
expect "and the Method it answers carries that name" "$WORK/jniservices.log" \
    "PASS: and the Method it answers carries that name"
expect "a Class[] element that is not a class is skipped, not read" "$WORK/jniservices.log" \
    "PASS: and a Class[] holding something that is not a class is skipped, not read"
# A dialog is its own window: Back closes it only when it is cancelable.
expect "Back leaves a non-cancelable dialog up" "$WORK/jniservices.log" \
    "PASS: Back leaves a non-cancelable dialog up"
expect "Back dismisses a cancelable dialog" "$WORK/jniservices.log" \
    "PASS: Back dismisses a cancelable dialog"
expect "getAll() answers every stored type, staged in process" "$WORK/jniservices.log" \
    "PASS: staged by apply(): getAll()[n] is a boxed Integer, not a String or a Long"
expect "getAll() answers the string set too" "$WORK/jniservices.log" \
    "PASS: staged by apply(): getAll()[tags] is the Set<String> that was put"
expect "a string set round-trips through SharedPreferences" "$WORK/jniservices.log" \
    "PASS: getStringSet() answers the two strings that were stored"
expect "and is written in Android's own <set> shape" "$WORK/jniservices.log" \
    "PASS: the set is on the card in Android's own <set> shape"
# The four members a modern AppCompat app's own start-up asks for. Each used
# to be a phantom answering null, and each null was an exception in the app's
# code (androidx's JobIntentService job, its back-press deque walk, BuildCompat's
# extension version, and a screen fading itself in).
expect "ArrayDeque.descendingIterator walks the deque from its tail" "$WORK/jniservices.log" \
    "PASS: and walks the deque from its tail, which is what Java's does"
expect "SdkExtensions.getExtensionVersion has a real answer" "$WORK/jniservices.log" \
    "PASS: SdkExtensions.getExtensionVersion answers 0 (a build without the extension pack), not a phantom"
expect "getSystemService(\"jobscheduler\") is a real service" "$WORK/jniservices.log" \
    "PASS: getSystemService(\"jobscheduler\") answers the handheld's JobScheduler, not null"
expect "and JobIntentService's enqueue(JobInfo, JobWorkItem) is accepted" "$WORK/jniservices.log" \
    "PASS: and enqueue(JobInfo, JobWorkItem) takes JobIntentService's job instead of faulting on null"
expect "View.animate() answers a ViewPropertyAnimator" "$WORK/jniservices.log" \
    "PASS: View.animate() answers a ViewPropertyAnimator, not null"
expect "and the alpha the animation asks for is the view's alpha" "$WORK/jniservices.log" \
    "PASS: and the view's alpha is the value the animation asked for"
# The View members a modern AppCompat screen's start-up sets, each of which the
# Privacy Friendly Sudoku APK asked for and got a phantom answer: the View flags
# DrawerLayout, Material's AppBarLayout and a scrolling view set, the outline
# provider constants, and the transition call a screen makes as it starts.
expect "MotionEvent splitting is on by default" "$WORK/jniservices.log" \
    "PASS: MotionEvent splitting is on, which is the framework's default from API 11"
expect "and setMotionEventSplittingEnabled(false) reads back" "$WORK/jniservices.log" \
    "PASS: setMotionEventSplittingEnabled(false) is what DrawerLayout does to its own children"
expect "setTouchscreenBlocksFocus(true) reads back" "$WORK/jniservices.log" \
    "PASS: AppBarLayout's setTouchscreenBlocksFocus(true) reads back"
expect "setScrollContainer(true) reads back" "$WORK/jniservices.log" \
    "PASS: setScrollContainer(true) reads back from isScrollContainer()"
expect "getOverScrollMode() is OVER_SCROLL_ALWAYS until it is set" "$WORK/jniservices.log" \
    'PASS: getOverScrollMode() is OVER_SCROLL_ALWAYS (0) until it is set'
expect "and setOverScrollMode(2) reads back" "$WORK/jniservices.log" \
    "PASS: and setOverScrollMode(OVER_SCROLL_NEVER) reads back"
expect "ViewOutlineProvider.BOUNDS is a real constant" "$WORK/jniservices.log" \
    "PASS: ViewOutlineProvider.BOUNDS is a real constant, not a phantom"
expect "a view's outline provider starts as BACKGROUND" "$WORK/jniservices.log" \
    "PASS: a view's outline provider is BACKGROUND until it is set, as Android's is"
expect "and setOutlineProvider is what getOutlineProvider answers" "$WORK/jniservices.log" \
    "PASS: and setOutlineProvider(BOUNDS) is what getOutlineProvider answers"
expect "TypedArray.getIndexCount counts the attributes" "$WORK/jniservices.log" \
    "PASS: and getIndexCount() counts the attributes it holds, not a phantom 0"
expect "overridePendingTransition is a member the runtime answers" "$WORK/jniservices.log" \
    "PASS: Activity.overridePendingTransition is a framework member the runtime answers"
# A DrawerLayout's closed drawer stays off screen, which is what keeps it out of
# a tap's way: the Sudoku menu's own 444x56 button is only reachable because the
# closed NavigationView is at -width. Reverting the rule puts it back over the
# content and takes the tap. The parameter list of this check also pins that a
# closed drawer is not merely transparent: its rectangle is -width..0.
expect "a closed drawer is laid out off screen" "$WORK/jniservices.log" \
    'PASS: a closed drawer is laid out off screen, at -width..0 (was 0..1280 over the content)'
expect "and the content view still fills the layout" "$WORK/jniservices.log" \
    "PASS: and the content view still fills the layout"
expect "isDrawerOpen(START) is false while it is closed" "$WORK/jniservices.log" \
    "PASS: isDrawerOpen(START) is false"
expect "openDrawer(START) moves the drawer to its own edge" "$WORK/jniservices.log" \
    "PASS: openDrawer(START) moves it to its own edge"
expect "and isDrawerOpen(START) answers true" "$WORK/jniservices.log" \
    "PASS: and isDrawerOpen(START) answers true"
expect "a drawer locked closed goes back off screen" "$WORK/jniservices.log" \
    "PASS: a drawer locked closed goes back off screen"
expect "and getDrawerLockMode answers the mode it was given" "$WORK/jniservices.log" \
    "PASS: and getDrawerLockMode answers the mode it was given"
# The container and View members a modern AppCompat screen's start-up sets:
# the default LayoutParams each container hands a child added without params (in
# the class the app casts it back to), the flags DrawerLayout and Material set,
# and the input members a RecyclerView's touch path calls.
expect "FrameLayout's default LayoutParams fills its parent" "$WORK/jniservices.log" \
    'PASS: FrameLayout.generateDefaultLayoutParams() is a LayoutParams of -1x-1'
expect "LinearLayout's fills the axis and wraps the other" "$WORK/jniservices.log" \
    'PASS: LinearLayout.generateDefaultLayoutParams() is a LayoutParams of -1x-2'
expect "RelativeLayout's wraps its content" "$WORK/jniservices.log" \
    'PASS: RelativeLayout.generateDefaultLayoutParams() is a LayoutParams of -2x-2'
expect "and a child added with no params carries that object" "$WORK/jniservices.log" \
    'PASS: and a child added with no params carries a LinearLayout$LayoutParams'
expect "MotionEvent.obtain(MotionEvent) answers a copy" "$WORK/jniservices.log" \
    "PASS: MotionEvent.obtain(MotionEvent) answers a copy, not null"
expect "and offsetLocation moves the copy's own coordinates" "$WORK/jniservices.log" \
    "PASS: and offsetLocation moves the copy's own coordinates"
expect "while the event it came from keeps its own" "$WORK/jniservices.log" \
    "PASS: while the event it was copied from keeps its own"
expect "VelocityTracker.obtain() answers a tracker" "$WORK/jniservices.log" \
    "PASS: VelocityTracker.obtain() answers a tracker, not null"
expect "and a 100 px drag over 100 ms is 1000 px/s" "$WORK/jniservices.log" \
    "PASS: and a 100 px drag over 100 ms is 1000 px/s"
expect "FileInputStream.read(byte[]) reads the whole array" "$WORK/jniservices.log" \
    "PASS: FileInputStream.read(byte[]) reads the whole array, not a window it was never given"
expect "FileInputStream.read(byte[], off, len) reads only that window" "$WORK/jniservices.log" \
    "PASS: FileInputStream.read(byte[], off, len) reads only that window and leaves the rest"
# The containers a start-up keeps its state in, and the constants it compares
# against: each is pinned by the value it answers, not by existing.
expect "SparseArray keeps three values" "$WORK/jniservices.log" \
    "PASS: SparseArray.put keeps three values"
expect "and walks its keys ascending" "$WORK/jniservices.log" \
    "PASS: and keyAt walks them ascending (1, 2, 3) whatever order they were put in"
expect "and answers a value by its key" "$WORK/jniservices.log" \
    "PASS: and get(2) answers the value put under 2"
expect "BitSet reports the length of its highest bit" "$WORK/jniservices.log" \
    "PASS: BitSet.set(3) and set(70) make its length 71"
expect "and counts the bits it holds" "$WORK/jniservices.log" \
    "PASS: and its cardinality 2"
expect "and answers the bit it was given" "$WORK/jniservices.log" \
    "PASS: and get(3) is the bit that was set"
expect "and finds the next set bit" "$WORK/jniservices.log" \
    "PASS: and nextSetBit(0) is 3, not 0"
expect 'Paint$Cap.BUTT names itself' "$WORK/jniservices.log" \
    'PASS: Paint$Cap.BUTT is the constant that names itself BUTT'
expect "a Notification's when starts at 0" "$WORK/jniservices.log" \
    "PASS: a fresh Notification's when is 0, Android's own default"
expect "and a stored when reads back" "$WORK/jniservices.log" \
    "PASS: and a when stored into it reads back"
expect "Timer.purge() answers 0" "$WORK/jniservices.log" \
    "PASS: Timer.purge() answers 0 with nothing to purge"
expect "and Timer.cancel() is answered" "$WORK/jniservices.log" \
    "PASS: and Timer.cancel() is a call the runtime answers"
# The widget members a settings screen sets and reads back, and the constants
# it compares against: each is pinned by the value it answers, so a member
# that answers 0 (or null) for a value the test set fails here.
expect "a view that was never told its direction is LTR" "$WORK/jniservices.log" \
    "PASS: a view that was never told its direction is LTR (0)"
expect "setLayoutDirection(1) is what it answers" "$WORK/jniservices.log" \
    "PASS: and setLayoutDirection(1) is what getLayoutDirection answers"
expect "and isLayoutRtl() is true for it" "$WORK/jniservices.log" \
    "PASS: and isLayoutRtl() is true for it"
expect "View.setMinimumHeight(48) is answered" "$WORK/jniservices.log" \
    "PASS: View.setMinimumHeight(48) is the height it answers"
expect "and the suggested size is at least that" "$WORK/jniservices.log" \
    "PASS: and the size it suggests is at least that"
expect "TextView.getMinHeight() is -1 until set" "$WORK/jniservices.log" \
    "PASS: TextView.getMinHeight() is -1 until a pixel minimum is set"
expect "and setMinHeight(64) is what it answers" "$WORK/jniservices.log" \
    "PASS: and setMinHeight(64) is what it answers"
expect "and the suggested height follows it" "$WORK/jniservices.log" \
    "PASS: and the suggested height follows it"
expect "LinearLayout.setWeightSum(3.5) is answered" "$WORK/jniservices.log" \
    "PASS: LinearLayout.setWeightSum(3.5) is the divisor it answers"
expect "ImageView.setAdjustViewBounds(true) is answered" "$WORK/jniservices.log" \
    "PASS: ImageView.setAdjustViewBounds(true) is what it answers"
expect "View.setElevation(4.5) is the z it answers" "$WORK/jniservices.log" \
    "PASS: View.setElevation(4.5) is the z it answers"
expect "a RatingBar's star count starts at 5" "$WORK/jniservices.log" \
    "PASS: a RatingBar's own star count starts at 5"
expect "RatingBar.setRating(2.5) is answered" "$WORK/jniservices.log" \
    "PASS: RatingBar.setRating(2.5) is the rating it answers"
expect "and setNumStars(7) is the count it answers" "$WORK/jniservices.log" \
    "PASS: and setNumStars(7) is the count it answers"
expect "CheckBox keeps the button drawable it was given" "$WORK/jniservices.log" \
    "PASS: CheckBox.setButtonDrawable keeps the drawable it was given"
expect "and setChecked(true) is the state it answers" "$WORK/jniservices.log" \
    "PASS: and setChecked(true) is the state it answers"
expect "a VectorDrawable's level starts at 0" "$WORK/jniservices.log" \
    "PASS: a VectorDrawable's level starts at 0"
expect "and setLevel(3) is the level it answers" "$WORK/jniservices.log" \
    "PASS: and setLevel(3) is the level it answers"
expect "a drawable with no state answers the empty array" "$WORK/jniservices.log" \
    "PASS: a drawable that was never given a state answers the empty array"
expect 'Bitmap$Config.ARGB_8888 names itself' "$WORK/jniservices.log" \
    'PASS: Bitmap$Config.ARGB_8888 is the constant that names itself ARGB_8888'
expect "StringBuilder.lastIndexOf finds the last X at 3" "$WORK/jniservices.log" \
    "PASS: StringBuilder.lastIndexOf finds the last X of aXbXc at 3"
expect "Paint.setTypeface answers null when it had none" "$WORK/jniservices.log" \
    "PASS: Paint.setTypeface answers null when it had no typeface"
expect "and answers the typeface it replaced" "$WORK/jniservices.log" \
    "PASS: and answers the typeface it replaced"
expect "while getTypeface answers the one it has" "$WORK/jniservices.log" \
    "PASS: while getTypeface answers the one it now has"
expect "LinkedList.addAll answers true for items" "$WORK/jniservices.log" \
    "PASS: LinkedList.addAll answers true for a collection with items"
expect "and appends both of them" "$WORK/jniservices.log" \
    "PASS: and appends both of them"
expect "in the source's own order" "$WORK/jniservices.log" \
    "PASS: in the source's own order"
expect "the horizontal scroll factor is 64 dp" "$WORK/jniservices.log" \
    "PASS: ViewConfiguration's horizontal scroll factor is 64 dp"
expect "and so is the vertical one" "$WORK/jniservices.log" \
    "PASS: and so is the vertical one"
expect "AsyncTask.THREAD_POOL_EXECUTOR is not null" "$WORK/jniservices.log" \
    "PASS: AsyncTask.THREAD_POOL_EXECUTOR is an executor object, not null"
expect "PendingIntent.getActivity answers a pending intent" "$WORK/jniservices.log" \
    "PASS: PendingIntent.getActivity answers a pending intent"
if grep -q '^FAIL: ' "$WORK/jniservices.log"; then grep '^FAIL: ' "$WORK/jniservices.log"; fi
# The same binary in a second process: SharedPreferences is only worth having
# if what one run committed is what the next run reads back from the card.
run_to "$WORK/jniservices-reload.log" env JNISERVICES_ROOT="$WORK/jnisvc" "$WORK/jniservices" --prefs-reload
expect_rc "the persisted settings load in a new process" 0
expect "and every check passed after the restart" "$WORK/jniservices-reload.log" "SUCCESS: every service check passed"
expect "getAll() answers the same types from the reloaded file" "$WORK/jniservices-reload.log" \
    "PASS: reloaded from the file: getAll()[big] is a boxed Long with all its bits"
expect "and the string set is a Set from the file too" "$WORK/jniservices-reload.log" \
    "PASS: reloaded from the file: getAll()[tags] is the Set<String> that was put"
expect "the string set survives a restart" "$WORK/jniservices-reload.log" \
    "PASS: a committed string set survives a restart"
if grep -q '^FAIL: ' "$WORK/jniservices-reload.log"; then grep '^FAIL: ' "$WORK/jniservices-reload.log"; fi

# The app's database is on the card too: the run above wrote notes.db through
# the runtime's own SQLiteOpenHelper and SQLiteDatabase, and this run opens the
# same database name with a new helper and reads its rows back.
expect "close() writes the app's database out" "$WORK/jniservices.log" \
    "PASS: close() writes the database out before it returns"
expect "the app's rows are written to a database file" "$WORK/jniservices.log" \
    "PASS: the database is a file in the app's own data folder"
expect "and the text the app stored is in it" "$WORK/jniservices.log" \
    "PASS: and it holds the text the app stored"
run_to "$WORK/jniservices-db.log" env JNISERVICES_ROOT="$WORK/jnisvc" "$WORK/jniservices" --prefs-reload --db-reload
expect_rc "the app's database opens in a new process" 0
expect "and every check passed after the restart" "$WORK/jniservices-db.log" \
    "SUCCESS: every service check passed"
expect "the rows an app wrote survive the run" "$WORK/jniservices-db.log" \
    "PASS: the three rows the earlier process left are there (the deleted one is not)"
expect "a UTF-8 title survives the file" "$WORK/jniservices-db.log" \
    "PASS: a UTF-8 title and its XML-looking characters come back byte for byte"
expect "and so does a newline, a tab, a backslash and a pipe in the text" "$WORK/jniservices-db.log" \
    "PASS: a newline, a tab, a backslash and a pipe inside the text survive the file"
expect "an updated row survives the run" "$WORK/jniservices-db.log" \
    "PASS: the row that was updated reads back updated"
expect "and a 2,000-character body is stored whole" "$WORK/jniservices-db.log" \
    "PASS: a 2,000-character body is stored whole, its newline included"
expect "a newer helper version runs the app's own onUpgrade" "$WORK/jniservices-db.log" \
    "notes.db: the card holds version 3, the app asks for 4; calling onUpgrade"
expect "and the file keeps the version it was taken to" "$WORK/jniservices-db.log" \
    "PASS: a newer helper takes the old file to its version (onUpgrade ran first)"

# 8d: the queries an app's own screen asks. Each answer is compared row for
# row, in order; the second process asks the same questions of the same file.
expect "the app's own JOIN answers its rows in the order it named" "$WORK/jniservices.log" \
    "PASS: one run: a JOIN keeps the seats its ON names, in the row's own order"
expect "a LEFT JOIN keeps the artist no album matches" "$WORK/jniservices.log" \
    "PASS: one run: a LEFT JOIN keeps the artist no album matches"
expect "a GROUP BY with COUNT/SUM and a HAVING filter answers the groups" "$WORK/jniservices.log" \
    "PASS: one run: GROUP BY with COUNT and SUM, filtered by HAVING"
expect "DISTINCT answers the NULL country first" "$WORK/jniservices.log" \
    "PASS: one run: DISTINCT answers one row per country, the NULL first"
expect "two ORDER BY columns with mixed directions and a NULL last" "$WORK/jniservices.log" \
    "PASS: one run: two ORDER BY columns, one down, and a NULL rating last"
expect "LIMIT and OFFSET skip the rows they name" "$WORK/jniservices.log" \
    "PASS: one run: LIMIT 2 OFFSET 1 skips the newest album"
expect "MIN, MAX and AVG answer over the rows that have a value" "$WORK/jniservices.log" \
    "PASS: one run: MIN, MAX and AVG over the rows that have a rating"
expect "a second process answers the same JOIN from the file" "$WORK/jniservices-db.log" \
    "PASS: after a restart: a JOIN keeps the seats its ON names, in the row's own order"
expect "and the same two-column ORDER BY with its NULL last" "$WORK/jniservices-db.log" \
    "PASS: after a restart: two ORDER BY columns, one down, and a NULL rating last"
expect "and the same GROUP BY, DISTINCT and LIMIT answers" "$WORK/jniservices-db.log" \
    "PASS: after a restart: LIMIT 2 OFFSET 1 skips the newest album"

# 8e: what the app writes. Each ? of an execSQL insert takes its own argument, a
# quoted comma stays in the text and a literal NULL is a NULL cell, INSERT OR
# REPLACE replaces the row its PRIMARY KEY names, UPDATE reads the column it
# sets, and a WHERE with < or > keeps its meaning in a write — that filter used
# to match every row, so `DELETE ... WHERE _id < 2` emptied the table.
expect "an execSQL insert gives each ? its own argument" "$WORK/jniservices.log" \
    "PASS: each ? of an execSQL insert keeps its own argument"
expect "INSERT OR REPLACE replaces the row its key names" "$WORK/jniservices.log" \
    "PASS: INSERT OR REPLACE replaces the row its key names, and adds none"
expect "INSERT OR IGNORE keeps the row it has" "$WORK/jniservices.log" \
    "PASS: INSERT OR IGNORE keeps the row it has"
expect "UPDATE can read the column it sets" "$WORK/jniservices.log" \
    "PASS: UPDATE ... SET n = n + 1 adds one to the row's own value"
expect "a quoted comma and a NULL cell go in" "$WORK/jniservices.log" \
    "PASS: the quoted comma stays in the text and NULL is a NULL cell"
expect "each bind of an UPDATE lands in its own column" "$WORK/jniservices.log" \
    "PASS: each bind of an UPDATE lands in its own column"
expect "a DELETE with a less-than filter removes one row, not the table" "$WORK/jniservices.log" \
    "PASS: DELETE ... WHERE _id < 2 removes one row, not the table"
expect "delete() with a greater-than filter keeps the row under it" "$WORK/jniservices.log" \
    "PASS: and the row under the filter is still there"
expect "a second process reads the rows a write left" "$WORK/jniservices-db.log" \
    "PASS: after a restart: the rows a previous run wrote come back"
expect "and replaces one by the key the file kept" "$WORK/jniservices-db.log" \
    "PASS: after a restart: the primary key it replaces came back from the file"
expect "and removes the row it replaced with a greater-than filter" "$WORK/jniservices-db.log" \
    "PASS: after a restart: and the replaced row is the one it removed"
if grep -q '^FAIL: ' "$WORK/jniservices-db.log"; then grep '^FAIL: ' "$WORK/jniservices-db.log"; fi

# The runner calls apak_prefsFlush() before _exit() (which skips atexit), so
# drive that function directly: it must write a queued apply(), and the
# fallback it leaves behind must still write with the writer stopped.
run_to "$WORK/jniservices-flush.log" env JNISERVICES_ROOT="$WORK/jnisvc" "$WORK/jniservices" --prefs-flush
expect_rc "apak_prefsFlush() and the fallback that follows" 0
expect "the flush checks passed" "$WORK/jniservices-flush.log" "SUCCESS: every service check passed"
expect "apak_prefsFlush() wrote a queued apply()" "$WORK/jniservices-flush.log" \
    "PASS: apak_prefsFlush() wrote the queued apply() to the card"
expect "the getAll() set is a Set, a Collection and an Iterable" "$WORK/jniservices.log" \
    "PASS: staged by apply(): and it is a java.util.Set, a Collection and an Iterable"
expect "and not a List, a Map or a String" "$WORK/jniservices.log" \
    "PASS: staged by apply(): but not a List, a Map or a String"
expect "apply() still writes when the writer is stopped" "$WORK/jniservices-flush.log" \
    "PASS: with the writer stopped, apply() still writes on its own thread"
if grep -q '^FAIL: ' "$WORK/jniservices-flush.log"; then grep '^FAIL: ' "$WORK/jniservices-flush.log"; fi

# ── a video's view and the player behind it ───────────────────────────
# An app plays a movie through android.widget.VideoView or a MediaPlayer of
# its own. VideoView owns one MediaPlayer and forwards to it; the prepared
# listener hears the prepared movie with the player itself as its argument,
# and a stream page (a YouTube watch address) is a video, not a sound file.
echo "== VideoView: the player behind the view =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/videoview_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/videoview" $JNILIBS -pthread -lm
rm -rf "$WORK/videoview-data"
run_to "$WORK/videoview.log" env JNISERVICES_ROOT="$WORK/videoview-data" "$WORK/videoview"
expect_rc "the VideoView path runs" 0
expect "every VideoView check passed" "$WORK/videoview.log" "SUCCESS: every VideoView check passed"
expect "the VideoView's OnPreparedListener hears the prepared video" "$WORK/videoview.log" \
    "PASS: VideoView prepared the path and called onPrepared"
expect "a YouTube page URL is prepared as a video" "$WORK/videoview.log" \
    "PASS: prepareAsync recognises the YouTube URL as video and calls onPrepared"
if grep -q '^FAIL: ' "$WORK/videoview.log"; then grep '^FAIL: ' "$WORK/videoview.log"; fi

# ── MP3: the one common music format the mixer did not read ───────────
# A title's .mp3 was refused ("not a WAV or an Ogg Vorbis stream this decoder
# reads") and played silence. src/mp3dec.c (the vendored public-domain dr_mp3)
# decodes it into the same 48 kHz stereo sample every voice plays from. This
# test decodes a real MP3 stream (0.5 s of 440 Hz sine, 44.1 kHz, mono,
# 32 kbps, 19 MPEG-1 Layer III frames, built into fixture_mp3.h with ffmpeg)
# through mp3dec.c directly, through the mixer's entry point, and through
# android.media.MediaPlayer over a .mp3 file, and requires audible PCM each
# way. It needs no APK and no device.
echo "== MP3: the mixer's third decoder, end to end =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/mp3_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/mp3test" $JNILIBS -pthread -lm
rm -rf "$WORK/mp3-data"
run_to "$WORK/mp3.log" env MP3TEST_ROOT="$WORK/mp3-data" "$WORK/mp3test"
expect_rc "the MP3 path runs" 0
expect "every MP3 check passed" "$WORK/mp3.log" "SUCCESS: every MP3 check passed"
expect "the decoder reads the stream's own rate and channels" "$WORK/mp3.log" \
    "PASS: the decoder reports the stream's own rate and channels"
expect "a .mp3 played through MediaPlayer reaches the sink" "$WORK/mp3.log" \
    "PASS: the player's MP3 reaches the sink as audible PCM"
if grep -q '^FAIL: ' "$WORK/mp3.log"; then grep '^FAIL: ' "$WORK/mp3.log"; fi

# ── 0h. instanceof: the interfaces the runtime's own classes implement ─
# Java puts an interface beside a class's superclass, not in it, so a
# HashSet's chain (AbstractSet → AbstractCollection → Collection → Object)
# never names java.util.Set and `value instanceof Set` answered false — an app
# that branches on Set/Map/Collection/List took the wrong path. The runtime's
# classes carry the interfaces they really implement (kBaseIfaces in
# src/jnibase.c), and this test is the proof that the answers are Java's: true
# for what a value is, false for what it is not. It drives the same function
# the DEX's instance-of and check-cast reach.
echo "== instanceof: the runtime's own classes and their interfaces =="
TYPEBIN="$WORK/typeassign"
[ "$PLATFORM" = windows ] && TYPEBIN="$TYPEBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/typeassign_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$TYPEBIN" $JNILIBS -pthread -lm
run_to "$WORK/typeassign.log" "$TYPEBIN"
expect_rc "the type model answers Java's way" 0
expect "every assignability check passed" "$WORK/typeassign.log" "SUCCESS: 0 checks failed"
expect "a HashSet is a Set, and reaches Collection and Iterable" "$WORK/typeassign.log" \
    "PASS: and reaches Iterable through Collection"
expect "a HashMap is a Map and is not a Set" "$WORK/typeassign.log" \
    "PASS: a HashMap is not a Set"
expect "a String is a CharSequence" "$WORK/typeassign.log" \
    "PASS: a String is a CharSequence"
expect "an ArrayList is a List and a Deque is not" "$WORK/typeassign.log" \
    "PASS: which is a Queue (through Deque)"
expect "a LinkedList keeps its AbstractList superclass chain" "$WORK/typeassign.log" \
    "PASS: and an AbstractList (through its superclass)"
expect "a Bundle is a Parcelable" "$WORK/typeassign.log" \
    "PASS: a Bundle is a Parcelable"
expect "and a Bundle is not a Map.Entry, a Set or a CharSequence" "$WORK/typeassign.log" \
    "PASS: a Bundle is not a Map.Entry"
expect "a Parcel is not a Parcelable, as in Android" "$WORK/typeassign.log" \
    "PASS: a Parcel is not a Parcelable, as in Android (it parcels, it is not parcelled)"
expect "an entry from entrySet().iterator() is a java.util.Map\$Entry" "$WORK/typeassign.log" \
    "PASS: an entry from entrySet().iterator() is a java.util.Map\$Entry"
expect "and an entry is not a Collection or a Set" "$WORK/typeassign.log" \
    "PASS: an entry is not a Collection"
expect "a String is still not a Map.Entry" "$WORK/typeassign.log" \
    "PASS: a String is not a Map.Entry"
expect "the streams an app closes are Closeable" "$WORK/typeassign.log" \
    "PASS: an output stream is Closeable"
expect "array covariance: a String[] is a CharSequence[]" "$WORK/typeassign.log" \
    "PASS: and a CharSequence[] (array covariance)"
expect "but an int[] is not an Object[]" "$WORK/typeassign.log" \
    "PASS: but not an Object[] (a primitive array is only Cloneable/Serializable)"
expect "and a String[][] is a CharSequence[][]" "$WORK/typeassign.log" \
    "PASS: and a CharSequence[][] (covariant in the component)"
expect "and an Object[] is not a String[]" "$WORK/typeassign.log" \
    "PASS: an Object[] is not a String[]"
if grep -q '^FAIL: ' "$WORK/typeassign.log"; then grep '^FAIL: ' "$WORK/typeassign.log"; fi

# ── 0a. org.json: the JSON a reply or a setting arrives in ────────────
# An app decodes a server's reply, a saved file or a settings blob with
# org.json. The class table declared JSONObject and JSONArray as phantoms,
# so every getString() answered null and a reply looked empty; this test
# parses, reads by type, answers opt* defaults, refuses a missing key with
# Android's JSONException, puts/removes, walks keys() and writes the value
# back out.
echo "== org.json: JSONObject / JSONArray =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/json_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/json" $JNILIBS -pthread -lm
rm -rf "$WORK/json-data"
run_to "$WORK/json.log" "$WORK/json"
expect_rc "the org.json checks run" 0
expect "every org.json check passed" "$WORK/json.log" "SUCCESS: every org.json check passed"
expect "a missing key throws Android's JSONException" "$WORK/json.log" \
    "exception in json: org/json/JSONException: No value for missing"
expect "a value of the wrong type names the type it has" "$WORK/json.log" \
    "of type java.lang.String cannot be converted to int"
if grep -q '^FAIL: ' "$WORK/json.log"; then grep '^FAIL: ' "$WORK/json.log"; fi

# ── 0b. the DEX class loader a title loads its own Java through ───────
# A title can carry Java inside its native library as a DEX and load it at
# run time (Slint does, so Cedinia does): InMemoryDexClassLoader /
# DexClassLoader, Class.forName(name, false, loader), loadClass(). Its Java
# never runs here, so the class is a phantom — but the Rect and String the app
# dereferences must be real, and the loader must not leave an exception.
echo "== JNI DEX loader: a title's own Java, loaded at startup =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/jnidexloader_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/jnidexloader" $JNILIBS -pthread -lm
rm -rf "$WORK/jnisvc-dl"
run_to "$WORK/jnidexloader.log" env JNISERVICES_ROOT="$WORK/jnisvc-dl" "$WORK/jnidexloader"
expect_rc "a DEX class loader answers the startup path" 0
expect "every DEX loader check passed" "$WORK/jnidexloader.log" "SUCCESS: every DEX loader check passed"
expect "a shell activity's path getters answer the runtime's directories" "$WORK/jnidexloader.log" \
    "PASS: getUserDataPath() answers the runtime's data directory"
expect "the shell's panel metrics answer the runtime's panel" "$WORK/jnidexloader.log" \
    "PASS: getDisplayWidth() is the panel's width"
if grep -q '^FAIL: ' "$WORK/jnidexloader.log"; then grep '^FAIL: ' "$WORK/jnidexloader.log"; fi

# ── 0b2. the DEX interpreter: a Java activity's own bytecode ──────────
# Java apps are not native entry points, so this runtime needs a bytecode
# interpreter to start them. mkdex.py writes a real classes.dex whose
# test.HelloActivity extends android.app.Activity: a loop, an int[] sum, an
# object and an overridden method, a throw caught by a catch-all handler, and
# finish(). The C test loads and binds it exactly as the runner does and reads
# the resulting fields back through the Java environment.
echo "== DEX interpreter: a Java activity's bytecode runs =="
if command -v python3 >/dev/null 2>&1; then
    python3 "$HERE/mkdex.py" "$WORK/dexvm-test.apk"
    python3 "$HERE/mkdex.py" "$WORK/dexvm-ctor.apk" test.CtorThrowActivity
    python3 "$HERE/mkdex.py" "$WORK/dexvm-onthrow.apk" test.OnCreateThrowActivity
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/dexvm_test.c" \
        "$SRC/dexvm.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" \
        "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$WORK/dexvmtest" $JNILIBS -pthread -lm
    run_to "$WORK/dexvm.log" env JNISERVICES_ROOT="$WORK/dexvm-roots" "$WORK/dexvmtest" "$WORK/dexvm-test.apk"
    expect_rc "a Java activity's bytecode runs" 0
    expect "every DEX interpreter check passed" "$WORK/dexvm.log" "SUCCESS: every DEX interpreter check passed"
    expect "a screen class absent from the JNI table resolves through the DEX index" "$WORK/dexvm.log" \
        "PASS: a screen class absent from the JNI table resolves through the DEX index"
    expect "and the screen it names starts" "$WORK/dexvm.log" "PASS: and the screen it names starts"
    expect "the counted loop and static write agree with Dalvik" "$WORK/dexvm.log" "PASS: counter"
    expect "a malformed 35c count is a catchable VerifyError" "$WORK/dexvm.log" "PASS: badCount"
    expect "a NULL allocation with no exception throws a catchable error" "$WORK/dexvm.log" "PASS: badArray"
    expect "an unsupported opcode is catchable by the method" "$WORK/dexvm.log" "PASS: badOpcode"
    expect "a failed <clinit> surfaces on first use" "$WORK/dexvm.log" "PASS: clinitFirst"
    expect "a failed <clinit> is NoClassDefFoundError afterwards" "$WORK/dexvm.log" "PASS: clinitSecond"
    expect "the int[] sum agrees with Dalvik" "$WORK/dexvm.log" "PASS: sum"
    expect "fill-array-data reads a payload at the end of the method" "$WORK/dexvm.log" \
        "PASS: fillHit"
    expect "the overridden virtual call dispatches to Helper2" "$WORK/dexvm.log" "PASS: helper2"
    expect "invoke-static/range reads the method index before the registers" "$WORK/dexvm.log" \n        "PASS: range"
    expect "a class_def interface list satisfies check-cast" "$WORK/dexvm.log" "PASS: iface"
    expect "a class that does not implement the interface is not one" "$WORK/dexvm.log" \n        "PASS: notIface"
    expect "ArrayList.size() and get() are real Java state" "$WORK/dexvm.log" \n        "PASS: listSize"
    expect "ArrayList.get() past the end is a catchable Java exception" "$WORK/dexvm.log" \n        "PASS: listMiss"
    expect "add-int/lit8 decodes its literal and register (22b in order)" "$WORK/dexvm.log" \n        "PASS: lit8Add"
    expect "add-int/lit8 adds a negative literal" "$WORK/dexvm.log" "PASS: lit8Sub"
    expect "the catch-all handler caught the throw" "$WORK/dexvm.log" "PASS: caught"
    expect "invoke-custom recipe builds the concatenated string" "$WORK/dexvm.log" \
        "PASS: invoke-custom recipe: an argument and a constant"
    expect "invoke-custom makeConcat builds the concatenated string" "$WORK/dexvm.log" \
        "PASS: invoke-custom makeConcat: every argument in order"
    expect "a lambda invoke-custom bootstrap is a catchable Java exception" "$WORK/dexvm.log" "PASS: lambdaBlocked"
    expect "the instruction after a refused invoke-custom never ran" "$WORK/dexvm.log" "PASS: lambdaOk"
    expect "a no-capture lambda runs its static target" "$WORK/dexvm.log" "PASS: lambdaTicked"
    expect "a captured-argument lambda runs its target with the captured value" "$WORK/dexvm.log" "PASS: lambdaApplied"
    expect "a stored lambda is invoked again through its interface" "$WORK/dexvm.log" "PASS: lambdaAgain"
    expect "a lambda passed to another method dispatches there" "$WORK/dexvm.log" "PASS: lambdaUsed"
    expect "a captured instance method reference runs its receiver" "$WORK/dexvm.log" "PASS: lambdaHits"
    expect "an unbound method reference boxes its primitive return" "$WORK/dexvm.log" "PASS: lambdaLen"
    expect "Integer.parseInt agrees with Java" "$WORK/dexvm.log" "PASS: jParse"
    expect "Integer.parseInt honours the radix" "$WORK/dexvm.log" "PASS: jRadix"
    expect "Integer.toHexString writes Java's digits" "$WORK/dexvm.log" "PASS: jHex"
    expect "Integer.toBinaryString writes Java's digits" "$WORK/dexvm.log" "PASS: jBin"
    expect "Integer.toOctalString writes Java's digits" "$WORK/dexvm.log" "PASS: jOct"
    expect "Long.parseLong reads a value past an int" "$WORK/dexvm.log" "PASS: jLong"
    expect "Double.parseDouble trims and Double.toString writes it back" "$WORK/dexvm.log" \
        "PASS: jDblText"
    expect "Float.toString writes Java's text for a float" "$WORK/dexvm.log" "PASS: jFltText"
    expect "String.trim/toUpperCase/compareToIgnoreCase agree with Java" "$WORK/dexvm.log" "PASS: jTrim"
    expect "String.repeat repeats the text" "$WORK/dexvm.log" "PASS: jRepeat"
    expect "String.indexOf(int) finds a code point" "$WORK/dexvm.log" "PASS: jIdx"
    expect "String.split splits on a literal separator" "$WORK/dexvm.log" "PASS: jSplitCount"
    expect "Arrays.sort orders an int[] in place" "$WORK/dexvm.log" "PASS: jSortFirst"
    expect "Arrays.fill stores the value in every element" "$WORK/dexvm.log" "PASS: jFill"
    expect "Arrays.toString/trim/toUpperCase/replace chain the text" "$WORK/dexvm.log" \
        "PASS: jJoin"
    expect "Arrays.copyOf keeps the copied elements" "$WORK/dexvm.log" "PASS: jCopyLen"
    expect "Arrays.copyOfRange keeps the requested range" "$WORK/dexvm.log" "PASS: jRangeText"
    expect "Arrays.equals compares elements, not identity" "$WORK/dexvm.log" "PASS: jEqArrays"
    expect "Arrays.toString of a char[] and a boolean[]" "$WORK/dexvm.log" "PASS: jCharArr"
    expect "Arrays.sort of a String[] orders by compareTo" "$WORK/dexvm.log" "PASS: jStrSort"
    expect "Character.isDigit/isLetter/isWhitespace answer for ASCII" "$WORK/dexvm.log" "PASS: jCharDigit"
    expect "Character.toUpperCase maps a character" "$WORK/dexvm.log" "PASS: jCharUpper"
    expect "Character.digit honours the radix" "$WORK/dexvm.log" "PASS: jCharDigitVal"
    expect "System.getProperty answers line.separator" "$WORK/dexvm.log" "PASS: jProp"
    expect "System.getProperty answers file.separator and os.name" "$WORK/dexvm.log" "PASS: jPropFile"
    expect "System.out is a PrintStream the app can print to" "$WORK/dexvm.log" "PASS: jSysOut"
    expect "System.out.println reaches the runtime's log" "$WORK/dexvm.log" \
        "PASS: System.out.println reached the log"
    expect "System.out.println(int) logs the value" "$WORK/dexvm.log" \
        "PASS: System.out.println(int) logged the value"
    expect "System.err.println reaches the runtime's log" "$WORK/dexvm.log" \
        "PASS: System.err.println reached the log"
    expect "Integer.parseInt(\"nope\") is a catchable NumberFormatException" "$WORK/dexvm.log" \
        "PASS: nfeCaught"
    expect "the instruction after the caught NumberFormatException never ran" "$WORK/dexvm.log" \
        "PASS: nfeOk"
    expect "a bad array index is a catchable ArrayIndexOutOfBoundsException" \
        "$WORK/dexvm.log" "PASS: aioCaught"
    expect "the instruction after the caught bad index never ran" "$WORK/dexvm.log" "PASS: aioOk"
    expect "a method call on null is a catchable NullPointerException" "$WORK/dexvm.log" \
        "PASS: nulCaught"
    expect "StringBuilder appends a string, a char and an int" "$WORK/dexvm.log" \
        "PASS: StringBuilder append: a string, a char and an int"
    expect "StringBuilder.length is the appended text's length" "$WORK/dexvm.log" "PASS: sbLen"
    expect "StringBuilder.reverse reverses the text" "$WORK/dexvm.log" "PASS: StringBuilder reverse"
    expect "ArrayList.add and size are real" "$WORK/dexvm.log" "PASS: listSize"
    expect "ArrayList.get returns the stored element" "$WORK/dexvm.log" \
        "PASS: ArrayList.get returns the stored element"
    expect "ArrayList.contains finds a String by content" "$WORK/dexvm.log" "PASS: listHas"
    expect "ArrayList.remove(Object) removes it" "$WORK/dexvm.log" "PASS: listRemoved"
    expect "the list shrinks after the removal" "$WORK/dexvm.log" "PASS: listAfterRemove"
    expect "the list's iterator sees the element" "$WORK/dexvm.log" "PASS: listIterHas"
    expect "the iterator yields the stored element" "$WORK/dexvm.log" \
        "PASS: ArrayList iterator yields the element"
    expect "the iterator is exhausted after it" "$WORK/dexvm.log" "PASS: listIterDone"
    expect "HashMap.put on a new key answers null" "$WORK/dexvm.log" \
        "PASS: HashMap.put on a new key answers null"
    expect "HashMap.put on a stored key answers the old value" "$WORK/dexvm.log" \
        "PASS: HashMap.put on a stored key answers the old value"
    expect "HashMap.put replaces the stored value" "$WORK/dexvm.log" \
        "PASS: HashMap.put replaces the stored value"
    expect "the map size stays one after the overwrite" "$WORK/dexvm.log" "PASS: mapOverSize"
    expect "HashMap.get(null) finds the null key" "$WORK/dexvm.log" \
        "PASS: HashMap.get(null) finds the null key"
    expect "containsValue finds the null key's value" "$WORK/dexvm.log" "PASS: mapHasValue"
    expect "HashMap.remove answers the removed value" "$WORK/dexvm.log" \
        "PASS: HashMap.remove answers the removed value"
    expect "a removed key's get answers null" "$WORK/dexvm.log" "PASS: a removed key's get answers null"
    expect "containsKey is false after the removal" "$WORK/dexvm.log" "PASS: mapGoneHas"
    expect "a boxed key is found by value" "$WORK/dexvm.log" "PASS: a boxed key is found by value"
    expect "containsKey finds an equal Integer" "$WORK/dexvm.log" "PASS: mapBoxHas"
    expect "an equal Long is a different key than the Integer" "$WORK/dexvm.log" \
        "PASS: an equal Long is a different key than the Integer"
    expect "containsKey rejects the Long" "$WORK/dexvm.log" "PASS: mapLongHas"
    expect "an equal String instance finds the entry" "$WORK/dexvm.log" \
        "PASS: an equal String instance finds the entry"
    expect "containsKey finds the equal String" "$WORK/dexvm.log" "PASS: mapSameHas"
    expect "a key past the 16-entry resize is reachable" "$WORK/dexvm.log" \
        "PASS: a key past the 16-entry resize is reachable"
    expect "the resized map holds every key" "$WORK/dexvm.log" "PASS: mapSize"
    expect "keySet iterates every key" "$WORK/dexvm.log" "PASS: mapKeys"
    expect "entrySet iterates every entry" "$WORK/dexvm.log" "PASS: mapEntries"
    expect "every entry's value is a real String" "$WORK/dexvm.log" "PASS: mapEntryLen"
    expect "clear empties the map" "$WORK/dexvm.log" "PASS: mapCleared"
    expect "isEmpty follows the clear" "$WORK/dexvm.log" "PASS: mapClearEmpty"
    expect "split drops the trailing empty pieces" "$WORK/dexvm.log" "PASS: splitCount"
    expect "split's first piece is the text before the separator" "$WORK/dexvm.log" \
        "PASS: split's first piece is the text before the separator"
    expect "split keeps a leading empty piece" "$WORK/dexvm.log" "PASS: splitLead"
    expect "a negative limit keeps the trailing empties" "$WORK/dexvm.log" "PASS: splitLimit"
    expect "a regex separator is no longer a refusal" "$WORK/dexvm.log" "PASS: splitBlocked"
    expect "the instruction after the split ran" "$WORK/dexvm.log" "PASS: splitOk"
    expect "a regex split on \\d yields two pieces" "$WORK/dexvm.log" "PASS: splitRegexCount"
    expect "a regex split keeps the text after the match" "$WORK/dexvm.log" "PASS: a regex split keeps the text after the match"
    expect "Pattern.compile and Matcher.find run in the interpreter" "$WORK/dexvm.log" "PASS: regexFound"
    expect "the match starts where Java says it does" "$WORK/dexvm.log" "PASS: regexStart"
    expect "Matcher.group returns the matched text" "$WORK/dexvm.log" "PASS: Pattern v[0-9]+ finds and groups v12"
    expect "replace(char, char) replaces every match" "$WORK/dexvm.log" \
        "PASS: String.replace(char, char) replaces every match"
    expect "replace(CharSequence, CharSequence) replaces every match" "$WORK/dexvm.log" \
        "PASS: String.replace(CharSequence, CharSequence) replaces every match"
    expect "concat appends the other text" "$WORK/dexvm.log" "PASS: String.concat appends the other text"
    expect "compareTo orders by UTF-16 units" "$WORK/dexvm.log" "PASS: cmpText"
    expect "lastIndexOf finds the last match" "$WORK/dexvm.log" "PASS: lastText"
    expect "indexOf starts at the given index" "$WORK/dexvm.log" "PASS: indexText"
    expect "toCharArray has the text's length" "$WORK/dexvm.log" "PASS: charsLen"
    expect "toCharArray holds the text's code units" "$WORK/dexvm.log" "PASS: charsMid"
    expect "String.valueOf(char) makes one character" "$WORK/dexvm.log" \
        "PASS: String.valueOf(char) makes a one-character String"
    expect "Integer.valueOf(String) parses the number" "$WORK/dexvm.log" "PASS: intFromText"
    expect "Long.valueOf(String) parses the number" "$WORK/dexvm.log" "PASS: longFromText"
    expect "Integer.toHexString is lowercase hex" "$WORK/dexvm.log" \
        "PASS: Integer.toHexString is lowercase hex"
    expect "Long.toString(long) is decimal text" "$WORK/dexvm.log" \
        "PASS: Long.toString(long) is decimal text"
    expect "Boolean.toString(boolean) is Java's text" "$WORK/dexvm.log" \
        "PASS: Boolean.toString(boolean) is Java's text"
    # java.lang.Math on Java's edge cases: the MIN_VALUE overflow, negative
    # zero, round's ties, and the trigonometry.
    expect "Math.abs(int) answers the value" "$WORK/dexvm.log" "PASS: mathAbs"
    expect "Math.abs(Integer.MIN_VALUE) stays MIN_VALUE" "$WORK/dexvm.log" "PASS: mathAbsMin"
    expect "Math.max/min(int) pick the larger and smaller" "$WORK/dexvm.log" "PASS: mathMax"
    expect "Math.min(int) picks the smaller" "$WORK/dexvm.log" "PASS: mathMin"
    expect "Math.floorDiv rounds toward negative infinity" "$WORK/dexvm.log" "PASS: mathFloorDiv"
    expect "Math.floorMod keeps the divisor's sign" "$WORK/dexvm.log" "PASS: mathFloorMod"
    expect "Math.abs(long) answers the value" "$WORK/dexvm.log" "PASS: mathAbsLong"
    expect "Math.max(long) picks the larger" "$WORK/dexvm.log" "PASS: mathMaxLong"
    expect "Math.abs(double) answers the value" "$WORK/dexvm.log" "PASS: mathAbsD"
    expect "Math.floor rounds down" "$WORK/dexvm.log" "PASS: mathFloor"
    expect "Math.ceil of -0.5 is Java's negative zero" "$WORK/dexvm.log" "PASS: mathCeil"
    expect "Math.max(-0.0, +0.0) is +0.0" "$WORK/dexvm.log" "PASS: mathMaxZero"
    expect "Math.min(-0.0, +0.0) is -0.0" "$WORK/dexvm.log" "PASS: mathMinZero"
    expect "Math.sqrt is the square root" "$WORK/dexvm.log" "PASS: mathSqrt"
    expect "Math.pow raises to the power" "$WORK/dexvm.log" "PASS: mathPow"
    expect "Math.sin(0) is 0" "$WORK/dexvm.log" "PASS: mathSin0"
    expect "Math.cos(0) is 1" "$WORK/dexvm.log" "PASS: mathCos0"
    expect "Math.toDegrees converts the angle" "$WORK/dexvm.log" "PASS: mathToDeg"
    expect "Math.toRadians converts the angle" "$WORK/dexvm.log" "PASS: mathToRad"
    expect "Math.round(float) rounds the float" "$WORK/dexvm.log" "PASS: mathRoundF"
    expect "Math.round's tie goes up" "$WORK/dexvm.log" "PASS: mathRoundTie"
    expect "Math.round(-2.5) is -2, as Java" "$WORK/dexvm.log" "PASS: mathRoundNeg"
    expect "Math.PI round-trips through round" "$WORK/dexvm.log" "PASS: mathPiRound"
    expect "Math.E round-trips through round" "$WORK/dexvm.log" "PASS: mathERound"
    # java.util.Random must be Java's own 48-bit LCG, so a seeded stream is
    # the device's exact sequence and a reseed agrees again.
    expect "a seeded Random's nextInt is Java's sequence" "$WORK/dexvm.log" "PASS: randInt"
    expect "nextInt(bound) stays inside the bound" "$WORK/dexvm.log" "PASS: randBound"
    expect "nextLong is Java's sequence" "$WORK/dexvm.log" "PASS: randLong"
    expect "nextDouble is Java's sequence" "$WORK/dexvm.log" "PASS: randDouble"
    expect "nextFloat is Java's sequence" "$WORK/dexvm.log" "PASS: randFloat"
    expect "nextBoolean follows the stream" "$WORK/dexvm.log" "PASS: randBool"
    expect "the same seed replays the same stream" "$WORK/dexvm.log" "PASS: randAgain"
    expect "setSeed restarts the sequence" "$WORK/dexvm.log" "PASS: randSeed"
    # java.util.Date: the instant, setTime, and Java's toString shape.
    expect "Date(0) is the epoch" "$WORK/dexvm.log" "PASS: dateZero"
    expect "setTime changes the instant" "$WORK/dexvm.log" "PASS: dateSet"
    expect "new Date() reads the clock" "$WORK/dexvm.log" "PASS: Date() reads the clock"
    expect "Date.toString has Java's shape" "$WORK/dexvm.log" "PASS: Date.toString has Java's shape"
    # android.os.Bundle and Intent extras: typed values in and back out, with
    # Java's defaults and a catchable refusal for an uncarried Serializable.
    expect "Bundle.getInt reads the stored int" "$WORK/dexvm.log" "PASS: bundleCount"
    expect "Bundle.getLong reads the stored long" "$WORK/dexvm.log" "PASS: bundleBig"
    expect "Bundle.getString reads the stored text" "$WORK/dexvm.log" \
        "PASS: Bundle.getString returns the stored text"
    expect "containsKey finds a stored key" "$WORK/dexvm.log" "PASS: bundleKey"
    expect "containsKey rejects a missing key" "$WORK/dexvm.log" "PASS: bundleNoKey"
    expect "getInt(name, default) answers the stored value" "$WORK/dexvm.log" "PASS: bundleDefault"
    expect "getString(name, default) answers the default" "$WORK/dexvm.log" \
        "PASS: Bundle.getString(name, default) answers the default"
    expect "getLong(name, default) answers the value" "$WORK/dexvm.log" "PASS: bundleLongDefault"
    expect "getBoolean reads the stored boolean" "$WORK/dexvm.log" "PASS: bundleBool"
    expect "getFloat reads the stored float" "$WORK/dexvm.log" "PASS: bundleFloat"
    expect "getDouble reads the stored double" "$WORK/dexvm.log" "PASS: bundleDouble"
    expect "getStringArray comes back with its length" "$WORK/dexvm.log" "PASS: bundleArrLen"
    expect "a String[] element comes back out" "$WORK/dexvm.log" \
        "PASS: a String[] element comes back out of the Bundle"
    expect "Bundle.size counts the stored keys" "$WORK/dexvm.log" "PASS: bundleSize"
    expect "a String put as Serializable comes back" "$WORK/dexvm.log" \
        "PASS: a String put as Serializable comes back"
    expect "an uncarried Serializable is a catchable refusal" "$WORK/dexvm.log" "PASS: serializeBlocked"
    expect "the instruction after the refused putSerializable never ran" "$WORK/dexvm.log" "PASS: serializeOk"
    expect "Intent.get*Extra reads the stored extra" "$WORK/dexvm.log" \
        "PASS: Intent.get*Extra reads the stored value"
    expect "hasExtra finds a stored extra" "$WORK/dexvm.log" "PASS: intentHas"
    expect "hasExtra rejects a missing extra" "$WORK/dexvm.log" "PASS: intentNoHas"
    expect "getIntExtra(name, default) answers the default" "$WORK/dexvm.log" "PASS: intentDefault"
    expect "getExtras counts the extras" "$WORK/dexvm.log" "PASS: extrasCount"
    expect "getExtras hands the values to a Bundle" "$WORK/dexvm.log" \
        "PASS: getExtras() hands the values to a Bundle"
    # java.lang.System, StringBuilder/StringBuffer, String.format, the
    # collections and the boxed types, all driven by the fixture's own DEX.
    expect "System.currentTimeMillis answers a positive instant" "$WORK/dexvm.log" "PASS: sysMillis"
    expect "System.nanoTime answers a positive instant" "$WORK/dexvm.log" "PASS: sysNanos"
    expect "arraycopy moves an int[] into the middle of another" "$WORK/dexvm.log" "PASS: sysCopy"
    expect "arraycopy moves a String[] element for element" "$WORK/dexvm.log" "PASS: sysCopyText"
    expect "System.getenv(name) reads the process environment" "$WORK/dexvm.log" "PASS: sysEnv"
    expect "System.getenv() answers a Map holding that name" "$WORK/dexvm.log" "PASS: sysEnvAll"
    expect "an arraycopy type mismatch is a catchable exception" "$WORK/dexvm.log" "PASS: sysBad"
    expect "the instruction after the caught arraycopy never ran" "$WORK/dexvm.log" "PASS: sysBadOk"
    expect "a chained append returns the receiver" "$WORK/dexvm.log" "PASS: sbFmt"
    expect "insert and deleteCharAt keep Java's text" "$WORK/dexvm.log" "PASS: sbIns"
    expect "indexOf(String) finds the inserted piece" "$WORK/dexvm.log" "PASS: sbInsIdx"
    expect "substring(begin, end) is half-open" "$WORK/dexvm.log" "PASS: sbSub"
    expect "StringBuffer's chain reverses its text" "$WORK/dexvm.log" "PASS: sbBuf"
    expect "String.format %s %d %b %c" "$WORK/dexvm.log" "PASS: fmt1"
    expect "String.format width, pad, hex, precision, grouping" "$WORK/dexvm.log" "PASS: fmt2"
    expect "String.format(Locale, ...) formats the same way" "$WORK/dexvm.log" "PASS: fmt3"
    expect "an unsupported conversion is a catchable refusal" "$WORK/dexvm.log" "PASS: fmtBlocked"
    expect "the instruction after the refused format never ran" "$WORK/dexvm.log" "PASS: fmtOk"
    expect "ArrayList.toString has Java's shape" "$WORK/dexvm.log" "PASS: listStr"
    expect "indexOf finds the inserted slot" "$WORK/dexvm.log" "PASS: listIdx"
    expect "iterator.remove drops that element only" "$WORK/dexvm.log" "PASS: listIterSize"
    expect "contains no longer finds the removed element" "$WORK/dexvm.log" "PASS: listIterGone"
    expect "the list's text follows the removal" "$WORK/dexvm.log" "PASS: listAfter"
    expect "HashMap.toString has Java's shape" "$WORK/dexvm.log" "PASS: mapStr"
    expect "keySet prints as a Java set" "$WORK/dexvm.log" "PASS: mapKeyList"
    expect "values prints as a Java collection" "$WORK/dexvm.log" "PASS: mapValues"
    expect "entrySet prints key=value entries" "$WORK/dexvm.log" "PASS: mapEntryList"
    expect "a map iterator's remove drops the entry" "$WORK/dexvm.log" "PASS: mapIterSize"
    expect "containsKey follows the iterator's removal" "$WORK/dexvm.log" "PASS: mapIterGone"
    expect "boxed Integers compare by value" "$WORK/dexvm.log" "PASS: boxEq"
    expect "Integer.hashCode is the value" "$WORK/dexvm.log" "PASS: boxHash"
    expect "an Integer never equals a Long" "$WORK/dexvm.log" "PASS: boxEqCross"
    expect "Double.toString(3.0) is Java's text" "$WORK/dexvm.log" "PASS: dblText"
    expect "Float.toString(1.5f) is Java's text" "$WORK/dexvm.log" "PASS: fltText"
    expect "Activity.finish() ended the Java lifecycle" "$WORK/dexvm.log" "PASS: finish() reached the runner"
    if grep -q '^FAIL: ' "$WORK/dexvm.log"; then grep '^FAIL: ' "$WORK/dexvm.log"; fi
    # A throwing constructor must not run onCreate; a throwing onCreate must
    # fail too. Both finish as soon as the exception is reported.
    run_to "$WORK/dexvm-ctor.log" env DEXVM_TEST_ACTIVITY=test.CtorThrowActivity DEXVM_EXPECT_ONCREATE=0 \
        "$WORK/dexvmtest" "$WORK/dexvm-ctor.apk"
    expect_rc "a throwing constructor fails the launch" 0
    expect "the constructor failure skipped onCreate" "$WORK/dexvm-ctor.log" "PASS: onCreate ran only when the constructor did"
    run_to "$WORK/dexvm-onthrow.log" env DEXVM_TEST_ACTIVITY=test.OnCreateThrowActivity DEXVM_EXPECT_ONCREATE=1 \
        "$WORK/dexvmtest" "$WORK/dexvm-onthrow.apk"
    expect_rc "a throwing onCreate fails the launch" 0
    expect "onCreate ran before it threw" "$WORK/dexvm-onthrow.log" "PASS: onCreate ran only when the constructor did"

    # ── 0b3. the Java game tier: loop, SurfaceView, thread and input ────────
    # A game does not just start: it draws in onDraw/doFrame, paints a
    # SurfaceView through lockCanvas/unlockCanvasAndPost, runs a Thread, and
    # reads touch/key events. mkdex_game.py writes a real classes.dex with
    # all four; java_game_test.c drives the runner's own frame and input
    # entry points and reads the counters back.
    echo "== Java game tier: Choreographer, SurfaceView, Thread and input =="
    python3 "$HERE/mkdex_game.py" "$WORK/dexvm-game.apk"
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/java_game_test.c" \
        "$SRC/dexvm.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/apkres.c" "$SRC/webview.c" \
        "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" \
        "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" \
        "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$WORK/javagametest" $JNILIBS -pthread -lm
    rm -rf "$WORK/java-game-roots"
    run_to "$WORK/java-game.log" env JNISERVICES_ROOT="$WORK/java-game-roots" \
        "$WORK/javagametest" "$WORK/dexvm-game.apk"
    expect_rc "the Java game loop, surface and input ran" 0
    expect "a Thread subclass ran its run() on a real thread" "$WORK/java-game.log" "PASS: workerRuns"
    expect "View.onDraw was dispatched for the custom View" "$WORK/java-game.log" "PASS: draws"
    expect "the holder callbacks fired" "$WORK/java-game.log" "PASS: surfaceCreatedCalls"
    expect "Choreographer.doFrame ran" "$WORK/java-game.log" "PASS: frames"
    expect "lockCanvas/unlockCanvasAndPost posted a frame" "$WORK/java-game.log" "PASS: doFrame posted a surface frame"
    expect "touch reached View.onTouchEvent" "$WORK/java-game.log" "PASS: touches"
    expect "key reached Activity.onKeyDown" "$WORK/java-game.log" "PASS: lastKey"
    expect "the game tier reports success" "$WORK/java-game.log" "SUCCESS: the Java game loop, surface and input all ran"
    if grep -q '^FAIL: ' "$WORK/java-game.log"; then grep '^FAIL: ' "$WORK/java-game.log"; fi
else
    skip "DEX interpreter fixture needs python3"
fi

# ── 0b3. a DEX the Java compiler produced, not the fixture ────────────
# The fixture above is assembled by mkdex.py; this is the other half of the
# proof: javac compiles javac/Probe.java and dx turns the class file into
# classes.dex, so the bytecode is the compiler's. The interpreter runs its
# counted loop, 64-bit long, long shift, sign extension and two caught
# exceptions, and the values come back out through the JNI layer. A JDK and the
# dx jar are not in the repository, so their absence is an optional fixture,
# never a fake pass. This is what caught 0x84: it was implemented as
# int-to-byte, but the spec says long-to-int, and only compiler output ran it.
echo "== a javac + dx DEX runs, not just the fixture =="
JAVAC=$(command -v javac 2>/dev/null || true)
DXJAR="${ANDROIDRT_DX_JAR:-}"
JROOT=$(CDPATH= cd -- "$HERE/../../../.." && pwd)
if [ -z "$DXJAR" ] && [ -f "$JROOT/tmp/toolchain/dalvik-dx.jar" ]; then
    DXJAR="$JROOT/tmp/toolchain/dalvik-dx.jar"
fi
if [ -z "$JAVAC" ] || [ -z "$DXJAR" ]; then
    optional_skip "no javac + dx jar for the compiled-Java DEX proof (set ANDROIDRT_DX_JAR)"
else
    rm -rf "$WORK/javac"
    mkdir -p "$WORK/javac/classes"
    "$JAVAC" --release 8 -d "$WORK/javac/classes" "$HERE/javac/Probe.java" \
        > "$WORK/javac-build.log" 2>&1
    java -cp "$DXJAR" com.android.dx.command.Main --dex \
        --output="$WORK/javac/classes.dex" "$WORK/javac/classes" >> "$WORK/javac-build.log" 2>&1
    PYTHONPATH="$HERE" python3 - "$WORK/javac/classes.dex" "$WORK/javac/test.Probe.apk" \
        >> "$WORK/javac-build.log" 2>&1 <<'PY'
import sys, zipfile, mkdex
with zipfile.ZipFile(sys.argv[2], "w", zipfile.ZIP_STORED) as z:
    z.writestr("AndroidManifest.xml", mkdex.axml_manifest("test.Probe"))
    z.writestr("classes.dex", open(sys.argv[1], "rb").read())
PY
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/javac_dex_test.c" \
        "$SRC/dexvm.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" \
        "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$WORK/javacdex" $JNILIBS -pthread -lm
    run_to "$WORK/javac.log" env JNISERVICES_ROOT="$WORK/javac-roots" \
        "$WORK/javacdex" "$WORK/javac/test.Probe.apk"
    expect_rc "a DEX from javac + dx runs to the end" 0
    expect "the compiled loop's sum came back through JNI" "$WORK/javac.log" "PASS: loopSum = 55"
    expect "the compiled 64-bit long came back through JNI" "$WORK/javac.log" \
        "PASS: wideBits = 1099511627783"
    expect "the compiled long shift came back through JNI" "$WORK/javac.log" "PASS: wideShift = 256"
    expect "compiler-emitted sign extension came back through JNI" "$WORK/javac.log" "PASS: signByte = -56"
    expect "the compiled caught exception came back through JNI" "$WORK/javac.log" "PASS: caught = 1"
    expect "the compiled caught NPE came back through JNI" "$WORK/javac.log" "PASS: caughtNpe = 1"
    expect "every compiled-Java DEX check passed" "$WORK/javac.log" \
        "SUCCESS: every compiled-Java DEX check passed"
fi

# ── 0b4. a compiled Android app: the launcher Activity hosts its XML ───
# The Probe above is a plain class called by name. This is an app: aapt2
# compiles javac/app/res (the layout and its strings) into binary XML and
# resources.arsc and generates R, javac compiles javac/app's Activity against
# a real android.jar, dx makes classes.dex, and the APK's binary manifest
# carries the launcher's MAIN/LAUNCHER intent filter. The Activity inflates
# its screen with setContentView(R.layout.main) and finds its views with
# findViewById(R.id.label)/(R.id.tap), so the TextView's text, the Button's
# id, the LinearLayout's orientation and every layout_width/layout_height
# come out of the APK's own resource table. The test parses that manifest
# with the runtime's own reader, launches the launcher it resolves, runs
# onCreate -> onStart -> onResume, lays the inflated tree out, draws frames
# (the XML's custom View counts them), injects a real touch into the real
# input queue at the inflated Button's centre and reads the app's state back
# through JNI. javac, dx, android.jar and aapt2 are not in the repository,
# so their absence is an optional fixture, never a fake pass;
# ANDROIDRT_ANDROID_JAR names an android.jar and ANDROIDRT_AAPT2 an aapt2.
echo "== a compiled app: launcher Activity, its XML screen, a frame and a click =="
JAVAC=${JAVAC:-$(command -v javac 2>/dev/null || true)}
AAPT2="${ANDROIDRT_AAPT2:-}"
if [ -z "$AAPT2" ]; then
    AAPT2=$(command -v aapt2 2>/dev/null || true)
fi
if [ -z "$AAPT2" ] && [ -x "$JROOT/tmp/toolchain/aapt2/aapt2" ]; then
    AAPT2="$JROOT/tmp/toolchain/aapt2/aapt2"
fi
ANDROIDJAR="${ANDROIDRT_ANDROID_JAR:-}"
if [ -z "$ANDROIDJAR" ] && [ -f "$JROOT/tmp/toolchain/android.jar" ]; then
    ANDROIDJAR="$JROOT/tmp/toolchain/android.jar"
fi
if [ -z "$JAVAC" ] || [ -z "$DXJAR" ] || [ -z "$ANDROIDJAR" ] || [ -z "$AAPT2" ]; then
    optional_skip "no javac + dx + android.jar + aapt2 for the compiled-app launch (set ANDROIDRT_ANDROID_JAR and ANDROIDRT_AAPT2)"
else
    rm -rf "$WORK/javac-app"
    mkdir -p "$WORK/javac-app/classes" "$WORK/javac-app/gen"
    "$AAPT2" compile --dir "$HERE/javac/app/res" -o "$WORK/javac-app/res.zip" \
        > "$WORK/javac-app-build.log" 2>&1
    "$AAPT2" link -o "$WORK/javac-app/base.apk" -I "$ANDROIDJAR" \
        --manifest "$HERE/javac/app/AndroidManifest.xml" --java "$WORK/javac-app/gen" \
        "$WORK/javac-app/res.zip" >> "$WORK/javac-app-build.log" 2>&1
    "$JAVAC" -classpath "$ANDROIDJAR" --release 8 -d "$WORK/javac-app/classes" \
        "$WORK/javac-app/gen/com/example/app/R.java" \
        "$HERE/javac/app/MainActivity.java" "$HERE/javac/app/CounterView.java" \
        >> "$WORK/javac-app-build.log" 2>&1
    java -cp "$DXJAR" com.android.dx.command.Main --dex \
        --output="$WORK/javac-app/classes.dex" "$WORK/javac-app/classes" >> "$WORK/javac-app-build.log" 2>&1
    PYTHONPATH="$HERE" python3 - "$WORK/javac-app/base.apk" "$WORK/javac-app/classes.dex" \
        "$WORK/javac-app/app.apk" >> "$WORK/javac-app-build.log" 2>&1 <<'PY'
import sys, zipfile
# aapt2's APK already holds the binary manifest and resources.arsc; the
# app's own classes.dex goes in beside them, as a packaging step does.
with zipfile.ZipFile(sys.argv[1]) as zin, zipfile.ZipFile(sys.argv[3], "w") as zout:
    for item in zin.infolist():
        zout.writestr(item.filename, zin.read(item.filename),
                      zipfile.ZIP_STORED if item.filename == "resources.arsc" else zipfile.ZIP_DEFLATED)
    zout.write(sys.argv[2], "classes.dex", zipfile.ZIP_STORED)
PY
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/javac_app_test.c" \
        "$SRC/dexvm.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" \
        "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$WORK/javacapp" $JNILIBS -pthread -lm
    run_to "$WORK/javac-app.log" env JNISERVICES_ROOT="$WORK/javac-app-roots" \
        "$WORK/javacapp" "$WORK/javac-app/app.apk"
    expect_rc "the compiled app runs to the end" 0
    expect "the manifest's MAIN/LAUNCHER resolves the app's Activity" "$WORK/javac-app.log" \
        "PASS: the launcher resolves to com.example.app.MainActivity"
    expect "the launcher's constructor and onCreate ran on the interpreter" "$WORK/javac-app.log" \
        "PASS: the Activity's constructor and onCreate ran"
    expect "the APK's XML layout became the Activity's screen" "$WORK/javac-app.log" \
        "PASS: setContentView(R.layout.main) installed the XML tree"
    expect "findViewById found the XML-declared ids" "$WORK/javac-app.log" \
        "PASS: findViewById(R.id.label) and (R.id.tap) both hit"
    expect "onCreate, onStart and onResume all ran" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.lifecycle = 7, want 7"
    expect "the framework's Intent carries MAIN" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.intentMain = 1, want 1"
    expect "the XML's custom View drew the first frame" "$WORK/javac-app.log" \
        "PASS: com.example.app.CounterView.draws = 1, want 1"
    expect "the XML label was measured and laid out" "$WORK/javac-app.log" \
        "PASS: the XML label was measured and laid out ("
    expect "the TextView's text came from the XML's @string" "$WORK/javac-app.log" \
        "PASS: the TextView's text came from the XML's @string"
    expect "findViewById found the style=\"@style/..\" views" "$WORK/javac-app.log" \
        "PASS: findViewById found 3 of the style views' 3 ids"
    expect "a style's width and its parent's height applied" "$WORK/javac-app.log" \
        "PASS: the style's layout_width and its parent Base's layout_height applied"
    expect "a style's text colour applied" "$WORK/javac-app.log" \
        "PASS: the style's android:textColor applied"
    expect "a style's text size applied" "$WORK/javac-app.log" \
        "PASS: the style's android:textSize applied"
    expect "a value on the element wins over its style" "$WORK/javac-app.log" \
        "PASS: a value on the element wins over the style's"
    expect "findViewById found the views the theme supplies" "$WORK/javac-app.log" \
        "PASS: findViewById found 15 of the theme views' 15 ids"
    expect "a layout_width only the theme's ?attr gives applied" "$WORK/javac-app.log" \
        "PASS: a layout_width that only the theme's ?attr/panelWidth gives"
    expect "a text colour only the theme supplies applied" "$WORK/javac-app.log" \
        "PASS: a text colour that only the theme supplies"
    expect "a view with no textColor takes the theme's" "$WORK/javac-app.log" \
        "PASS: a view with no textColor at all takes the theme's"
    expect "an element's own colour wins over the theme's" "$WORK/javac-app.log" \
        "PASS: an element's own colour wins over the theme's"
    expect "?attr/accentColor inside a style resolves" "$WORK/javac-app.log" \
        "PASS: ?attr/accentColor inside a style resolves through the theme"
    expect "findViewById found the framework-theme views" "$WORK/javac-app.log" \
        "PASS: findViewById found 127 of the framework-theme views' 127 ids"
    expect "a layout_height only the framework theme gives" "$WORK/javac-app.log" \
        "PASS: a layout_height only the framework theme's 64dp item gives"
    expect "a colour only the framework theme supplies" "$WORK/javac-app.log" \
        "PASS: a colour only the framework theme supplies"
    expect "an element's own colour wins over the framework theme" "$WORK/javac-app.log" \
        "PASS: an element's own colour wins over the framework theme's"
    expect "a style's framework parent gives its colour" "$WORK/javac-app.log" \
        "PASS: a style's framework-parent item beats the theme's colour"
    expect "a widget with no colour anywhere is black" "$WORK/javac-app.log" \
        "PASS: the widget default style's black, not the draw pass's white"
    expect "the theme still beats the widget default style" "$WORK/javac-app.log" \
        "PASS: the theme's colour still beats the widget default style"
    expect "the default style's textAppearance colour" "$WORK/javac-app.log" \
        "PASS: the widget default style's textAppearance colour"
    expect "the default style's textAppearance textSize" "$WORK/javac-app.log" \
        "PASS: the widget default style's textAppearance textSize"
    expect "a styled-by-nothing EditText is the platform default" "$WORK/javac-app.log" \
        "PASS: the platform default text colour"
    # The dialog the app builds from AlertDialog.Builder with its own
    # OnShow/OnCancel/OnDismiss listeners: every callback runs, with the
    # window up for OnShow and the order show -> cancel -> dismiss (123).
    expect "a dialog built from the Builder ran its OnShowListener" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.dlgShow = 1, want 1"
    expect "and its OnCancelListener" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.dlgCancel = 1, want 1"
    expect "and its OnDismissListener" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.dlgDismiss = 1, want 1"
    expect "show, then cancel, then dismiss" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.dlgOrder = 123, want 123"
    expect "a string-labelled positive button keeps its listener" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.dlgButton = 1, want 1"
    expect "a real touch ran the inflated Button's OnClickListener" "$WORK/javac-app.log" \
        "PASS: com.example.app.MainActivity.clicks = 1, want 1"
    expect "the click handler rewrote the XML TextView" "$WORK/javac-app.log" \
        "PASS: the click handler rewrote the XML TextView"
    expect "the second frame drew again" "$WORK/javac-app.log" \
        "PASS: com.example.app.CounterView.draws = 2, want 2"
    expect "every compiled-app check passed" "$WORK/javac-app.log" \
        "SUCCESS: the compiled app's XML screen launched, laid out, drew and took a click"
fi

# ── 0b5. a Java list app: its DEX adapter and XML rows, end to end ───
# The list proof with nothing built in C. tests/smoke/javac/listapp/ is an
# ordinary app: a ListView in its screen XML, a BaseAdapter subclass whose
# getCount/getView the interpreter runs from classes.dex, every row inflated
# from res/layout/row.xml with the ListView as its parent, a light theme from
# the manifest and a Button of its own inside each row. The harness launches
# it, lays it out, reads the surface's pixels (the page colour, the row
# background, the black glyphs), taps a row, taps the Button inside a row,
# drags and presses the D-pad. This is the section that caught the runtime
# calling onClick on a real OnItemClickListener instead of onItemClick: the
# C-only test could not, because its listener spoke the runtime's name.
echo "== a Java list app: DEX adapter, XML rows, tap, child tap, drag, D-pad =="
JAVAC=${JAVAC:-$(command -v javac 2>/dev/null || true)}
AAPT2="${ANDROIDRT_AAPT2:-${AAPT2:-}}"
ANDROIDJAR="${ANDROIDRT_ANDROID_JAR:-${ANDROIDJAR:-}}"
if [ -z "$JAVAC" ] || [ -z "$DXJAR" ] || [ -z "$ANDROIDJAR" ] || [ -z "$AAPT2" ]; then
    optional_skip "no javac + dx + android.jar + aapt2 for the Java list app (set ANDROIDRT_ANDROID_JAR and ANDROIDRT_AAPT2)"
else
    rm -rf "$WORK/javac-list"
    mkdir -p "$WORK/javac-list/classes" "$WORK/javac-list/gen"
    "$AAPT2" compile --dir "$HERE/javac/listapp/res" -o "$WORK/javac-list/res.zip" \
        > "$WORK/javac-list-build.log" 2>&1
    "$AAPT2" link -o "$WORK/javac-list/base.apk" -I "$ANDROIDJAR" \
        --manifest "$HERE/javac/listapp/AndroidManifest.xml" --java "$WORK/javac-list/gen" \
        "$WORK/javac-list/res.zip" >> "$WORK/javac-list-build.log" 2>&1
    "$JAVAC" -classpath "$ANDROIDJAR" --release 8 -d "$WORK/javac-list/classes" \
        "$WORK/javac-list/gen/com/example/listapp/R.java" \
        "$HERE/javac/listapp/MainActivity.java" "$HERE/javac/listapp/RowAdapter.java" \
        >> "$WORK/javac-list-build.log" 2>&1
    java -cp "$DXJAR" com.android.dx.command.Main --dex \
        --output="$WORK/javac-list/classes.dex" "$WORK/javac-list/classes" >> "$WORK/javac-list-build.log" 2>&1
    PYTHONPATH="$HERE" python3 - "$WORK/javac-list/base.apk" "$WORK/javac-list/classes.dex" \
        "$WORK/javac-list/app.apk" >> "$WORK/javac-list-build.log" 2>&1 <<'PY'
import sys, zipfile
with zipfile.ZipFile(sys.argv[1]) as zin, zipfile.ZipFile(sys.argv[3], "w") as zout:
    for item in zin.infolist():
        zout.writestr(item.filename, zin.read(item.filename),
                      zipfile.ZIP_STORED if item.filename == "resources.arsc" else zipfile.ZIP_DEFLATED)
    zout.write(sys.argv[2], "classes.dex", zipfile.ZIP_STORED)
PY
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/javac_list_test.c" \
        "$SRC/dexvm.c" "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" \
        "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$WORK/javaclist" $JNILIBS -pthread -lm
    run_to "$WORK/javac-list.log" env JNISERVICES_ROOT="$WORK/javac-list-roots" \
        "$WORK/javaclist" "$WORK/javac-list/app.apk"
    expect_rc "the Java list app runs to the end" 0
    expect "the manifest's launcher resolves the list app" "$WORK/javac-list.log" \
        "PASS: the launcher resolves to com.example.listapp.MainActivity"
    expect "the app's own getCount is in the DEX" "$WORK/javac-list.log" \
        "PASS: RowAdapter.getCount is the app's method in the DEX"
    expect "the interpreter ran the app's getView once per item" "$WORK/javac-list.log" \
        "PASS: the interpreter ran the app's getView once per item"
    expect "the row's match_parent width applied" "$WORK/javac-list.log" \
        "PASS: the row's match_parent width applied"
    expect "the 200dp TextView put the Button at x=200" "$WORK/javac-list.log" \
        "PASS: the 200dp TextView put the Button at x=200"
    expect "the first row's text is the adapter's item 0" "$WORK/javac-list.log" \
        "PASS: the first row's text is the adapter's item 0"
    expect "the second row's text is the adapter's item 1" "$WORK/javac-list.log" \
        "PASS: the second row's text is the adapter's item 1"
    expect "a row's text takes the light theme's colour" "$WORK/javac-list.log" \
        "PASS: a row's text takes the light theme's textColorPrimary"
    expect "the rows' 160dp ListView came from the XML" "$WORK/javac-list.log" \
        "PASS: the ListView's 160dp from main.xml applied under the title"
    expect "the theme's light page is on the surface" "$WORK/javac-list.log" \
        "PASS: the page is the light theme's colour, not black"
    expect "the inflated rows' background is on the surface" "$WORK/javac-list.log" \
        "PASS: the inflated rows' own background is on the surface"
    expect "the rows' black text is drawn inside the list" "$WORK/javac-list.log" \
        "PASS: the rows' black text is drawn inside the list"
    expect "a tap on a row ran the app's item listener" "$WORK/javac-list.log" \
        "PASS: a tap on a row ran the app's item listener"
    expect "the listener got the row's position" "$WORK/javac-list.log" \
        "PASS: the listener got the row's position"
    expect "a tap on the Button inside a row ran its listener" "$WORK/javac-list.log" \
        "PASS: a tap on the Button inside a row ran its listener"
    expect "the Button's tap did not also press the row" "$WORK/javac-list.log" \
        "PASS: the Button's tap did not also press the row"
    expect "a drag scrolls the list" "$WORK/javac-list.log" \
        "PASS: a drag scrolls the list"
    expect "the drag did not also press a row" "$WORK/javac-list.log" \
        "PASS: the drag did not also press a row"
    expect "the D-pad scrolls the list" "$WORK/javac-list.log" \
        "PASS: the D-pad scrolls the list"
    expect "every Java list app check passed" "$WORK/javac-list.log" \
        "SUCCESS: the Java list app's DEX adapter, XML rows, theme colours, tap, child tap, drag and D-pad all ran"
    if grep -q '^FAIL: ' "$WORK/javac-list.log"; then grep '^FAIL: ' "$WORK/javac-list.log"; fi
fi

# ── 0c. the null GLES a real title draws against ────────────
# A title's gl* imports are bound to whatever libGLESv2 beside the chosen EGL
# exports; a function missing from the mock is not a build error here, it is
# "undefined symbol" in a title's run and a zero at the call. This names the
# surface raylib (Glory of Rome) and wgpu (GameBase) need, so losing one fails
# at the link instead of de-fanging the next run.
echo "== null GLES: the surface a real renderer asks for =="
$CC -O0 -g -std=gnu11 $WARN "$HERE/mockgl_test.c" "$HERE/mock_gles.c" -o "$WORK/mockgl"
run_to "$WORK/mockgl.log" "$WORK/mockgl"
expect_rc "the null GLES answers its whole surface" 0
expect "every null-GLES check passed" "$WORK/mockgl.log" "SUCCESS: every null-GLES check passed"
if grep -q '^FAIL: ' "$WORK/mockgl.log"; then grep '^FAIL: ' "$WORK/mockgl.log"; fi

# ── 0a2. assets read out of a real APK, every deflate shape ───────────
# An app's assets live inside its APK and are nearly all DEFLATE, so the
# runtime decodes them itself (src/inflate.c) instead of depending on the
# firmware's zlib. The test writes a real zip whose entries are stored, a
# fixed-Huffman block, a dynamic-Huffman block, several blocks in one stream
# and an entry far from the start of the file, then reads them back through
# apkzip and requires the exact bytes; bad streams must be clean errors.
# With a real APK it then decodes every entry that archive declares.
APK="${ANDROIDRT_APK:-}"
for candidate in "$HERE/../../../../tmp/apkstore-trial/penguin.apk" "$HERE/fixtures/penguin-dash.apk"; do
    if [ -z "$APK" ] && [ -f "$candidate" ]; then APK="$candidate"; fi
done
echo "== APK assets: stored, fixed, dynamic, multi-block =="
APKZIP_TEST="$WORK/apkzip_test"
[ "$PLATFORM" = windows ] && APKZIP_TEST="$APKZIP_TEST.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/apkzip_test.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" \
    -o "$APKZIP_TEST" -pthread
APKZIP_ARGS="$WORK/apk-assets.zip"
if [ -n "${APK:-}" ] && [ -f "$APK" ]; then APKZIP_ARGS="$APKZIP_ARGS $APK"; fi
run_to "$WORK/apkzip.log" "$APKZIP_TEST" $APKZIP_ARGS
expect_rc "the APK entry reader" 0
expect "every entry shape decodes to exact bytes" "$WORK/apkzip.log" \
    "SUCCESS: every APK entry check passed"
expect "a fixed-Huffman entry decodes" "$WORK/apkzip.log" \
    "PASS: a fixed-Huffman entry decodes to exact bytes"
expect "a dynamic-Huffman entry decodes" "$WORK/apkzip.log" \
    "PASS: a dynamic-Huffman entry decodes to exact bytes"
expect "a multi-block entry decodes" "$WORK/apkzip.log" \
    "PASS: a multi-block entry decodes to exact bytes"
expect "an entry at a non-zero offset decodes" "$WORK/apkzip.log" \
    "PASS: an entry at a non-zero offset decodes to exact bytes"
expect "a truncated stream is a clean error" "$WORK/apkzip.log" \
    "PASS: a truncated stream is a clean error with a reason"
if [ -z "${APK:-}" ] || [ ! -f "$APK" ]; then
    echo "  (no APK on this host: the fixture archive is the whole check)"
else
    expect "every entry in the real APK decodes to its declared size" "$WORK/apkzip.log" \
        "PASS: every entry in the real APK decodes to its declared size"
fi
if grep -q '^FAIL: ' "$WORK/apkzip.log"; then grep '^FAIL: ' "$WORK/apkzip.log"; fi

# ── 0b. one real title's Java surface, measured from its APK ──────────
# Penguin Dash is the store's tested free game. Its classes.dex holds only
# BuildConfig/R, so it starts in native code, and its library names exactly
# three framework classes (java/lang/String, android/media/SoundPool,
# android/media/MediaPlayer). Those names are read back out of the APK here
# when one is available, and every call the app makes on them is then driven
# through the JNIEnv tables with GetMethodID — an instance lookup, so a
# member registered as static by mistake would not be found. The report the
# run prints must say zero unknown classes and zero unimplemented members.
echo "== Penguin Dash: the Java surface its APK asks for =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/jniapp_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
    "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" \
    "$SRC/logshim.c" \
    -o "$WORK/jniapp" $JNILIBS -pthread -lm
rm -rf "$WORK/jniapp-roots"
# No extracted .so and no extracted effect: the library, the surface and the
# effect all come out of the archive through apkzip + inflate.c.
run_to "$WORK/jniapp.log" env JNISERVICES_ROOT="$WORK/jniapp-roots" "$WORK/jniapp" "$APK"
expect_rc "Penguin Dash's startup JNI calls answer" 0
expect "every call the app makes is implemented" "$WORK/jniapp.log" "SUCCESS: Penguin Dash's startup path is answered"
expect "its compatibility report is clean" "$WORK/jniapp.log" \
    "report: 0 unknown classes, 0 APK classes without implementation, 0 unimplemented members (0 called)"
if [ -n "$APK" ]; then
    expect "the surface was read out of the APK" "$WORK/jniapp.log" "the library asks for android/media/SoundPool"
    expect "the game's effect is read from inside the APK" "$WORK/jniapp.log" \
        "PASS: AAsset_read returns exactly the archive's bytes"
    expect "SoundPool decodes the effect straight from the APK" "$WORK/jniapp.log" \
        "PASS: SoundPool.load decodes it straight out of the APK"
    expect "the decoded effect is the file's own length" "$WORK/jniapp.log" \
        "PASS: the decoded effect is the file's own length"
fi
if grep -q '^FAIL: ' "$WORK/jniapp.log"; then grep '^FAIL: ' "$WORK/jniapp.log"; fi

# ── 0c. a second real app, measured from its own library ─────────────
# GameBase ships no DEX at all: a manifest, assets, and one 94 MB
# lib/arm64-v8a/libgame_base.so (a Rust game on the jni crate). Its Java
# surface is read out of that library and driven through the JNIEnv tables —
# the Activity's window, decor view, assets and Application, the
# KeyCharacterMap and InputDevice an android-activity launch asks for,
# Build$VERSION.SDK_INT, and the audio devices an audio backend enumerates
# before it opens a stream. The compatibility report must stay clean.
GAMEAPK="${ANDROIDRT_GAME_APK:-}"
if [ -z "$GAMEAPK" ] && [ -f "$HERE/../../../../tmp/apkstore-trial/gamebase.apk" ]; then
    GAMEAPK="$HERE/../../../../tmp/apkstore-trial/gamebase.apk"
fi
if [ -n "$GAMEAPK" ] && [ -f "$GAMEAPK" ]; then
    echo "== GameBase: a second app's Java surface, measured from its library =="
    JNIGAME_BIN="$WORK/jnigame"
    [ "$PLATFORM" = windows ] && JNIGAME_BIN="$JNIGAME_BIN.exe"
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/jnigame_test.c" \
        "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
        "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$JNIGAME_BIN" $JNILIBS -pthread -lm
    rm -rf "$WORK/jnigame-root"
    run_to "$WORK/jnigame.log" env JNIGAME_ROOT="$WORK/jnigame-root" "$JNIGAME_BIN" "$GAMEAPK"
    expect_rc "the second app's measured calls answer" 0
    expect "its surface is answered" "$WORK/jnigame.log" \
        "SUCCESS: the second app's measured Java surface is answered"
    expect "its compatibility report is clean" "$WORK/jnigame.log" \
        "report: 0 unknown classes, 0 APK classes without implementation, 0 unimplemented members (0 called)"
    expect "its audio devices enumerate" "$WORK/jnigame.log" \
        "PASS: AudioManager.getDevices() lists the speaker and the microphone"
    if grep -q '^FAIL: ' "$WORK/jnigame.log"; then grep '^FAIL: ' "$WORK/jnigame.log"; fi
else
    echo "== GameBase: skipped (no gamebase.apk on this host) =="
fi

# ── 0d. a shipped title's music: Ogg Vorbis out of the APK, decoded ────
# Penguin Dash's effects are WAV; its ten music tracks are Ogg Vorbis, and it
# plays them through android.media.MediaPlayer (SFML's sf::Music hands the file
# to MediaPlayer on Android). The test reads two real tracks out of the APK —
# one 44.1 kHz, one already 48 kHz — decodes them through the mixer's PCM entry
# point, checks the decoded length against the stream's own granule position,
# mixes a second of it and requires audible RMS, then drives MediaPlayer's
# setDataSource/prepare/start/getDuration/getCurrentPosition/seekTo/pause/
# release through the JNIEnv tables and mixes the player's own audio.
MUSICAPK="${ANDROIDRT_MUSIC_APK:-}"
if [ -z "$MUSICAPK" ] && [ -f "$HERE/../../../../tmp/apkstore-trial/penguin.apk" ]; then
    MUSICAPK="$HERE/../../../../tmp/apkstore-trial/penguin.apk"
fi
if [ -n "$MUSICAPK" ] && [ -f "$MUSICAPK" ]; then
    echo "== Ogg Vorbis music: a real title's tracks, decoded and played =="
    OGGBIN="$WORK/oggmusic"
    [ "$PLATFORM" = windows ] && OGGBIN="$OGGBIN.exe"
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/oggmusic_test.c" \
        "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
        "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
        -o "$OGGBIN" $JNILIBS -pthread -lm
    rm -rf "$WORK/oggmusic-root"
    run_to "$WORK/oggmusic.log" env OGGMUSIC_ROOT="$WORK/oggmusic-root" "$OGGBIN" "$MUSICAPK"
    expect_rc "a real title's music decodes and plays" 0
    expect "the decoded track is audible" "$WORK/oggmusic.log" \
        "PASS: assets/music/race1-jt.ogg's decoded PCM is audible (nonzero RMS)"
    expect "its duration is the file's own" "$WORK/oggmusic.log" \
        "getDuration() is the decoded track's real length"
    expect "its music reaches the sink through MediaPlayer" "$WORK/oggmusic.log" \
        "the player's music reaches the sink as audible PCM"
    if grep -q '^FAIL: ' "$WORK/oggmusic.log"; then grep '^FAIL: ' "$WORK/oggmusic.log"; fi
else
    echo "== Ogg Vorbis music: skipped (no penguin.apk on this host) =="
fi

# ── 0e. a second title's own audio: GameBase's bounce.wav ────────────
# GameBase is Bevy → cpal → oboe → OpenSL ES: it decodes its own sound and
# pushes float32 through an Android simple buffer queue. The test reads
# assets/bounce.wav out of the APK, decodes it through the mixer's PCM entry
# point (length checked against the RIFF header, not the decoder), answers the
# AudioTrack.getMinBufferSize probe cpal makes before it picks a stream config
# (96 kHz refused, 48 kHz stereo float32 accepted, so the app lands on the
# mixer's own rate), then creates a player exactly as oboe does — PCM_EX
# float32, ANDROIDSIMPLEBUFFERQUEUE, ANDROIDCONFIGURATION — and requires the
# title's own samples to reach the mixer with the play interface reporting the
# track's position, state and buffer callbacks. MediaPlayer on the same asset
# closes the loop on duration and isPlaying.
if [ -n "$GAMEAPK" ] && [ -f "$GAMEAPK" ]; then
    echo "== GameBase audio: its bounce.wav, from the APK to the sink =="
    GBAUDIO_BIN="$WORK/gbaudio"
    [ "$PLATFORM" = windows ] && GBAUDIO_BIN="$GBAUDIO_BIN.exe"
    $CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/gbaudio_test.c" \
        "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" \
        "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" "$SRC/openslessim.c" \
        -o "$GBAUDIO_BIN" $JNILIBS -pthread -lm
    mkdir -p "$WORK/gbaudio-root"
    # The mixer's writer thread is off so the probe drives the mix itself and
    # nothing here depends on wall-clock pacing; the archive is the title's.
    run_to "$WORK/gbaudio.log" env WAVMIX_NO_THREAD=1 ANDROIDPAK_APK="$GAMEAPK" \
        GBAUDIO_ROOT="$WORK/gbaudio-root" "$GBAUDIO_BIN" "$GAMEAPK"
    expect_rc "GameBase's own audio decodes and reaches the sink" 0
    expect "its asset decodes through the mixer's PCM entry point" "$WORK/gbaudio.log" \
        "PASS: the mixer decodes bounce.wav through its PCM entry point"
    expect "the decoded length is the header's own 180 ms" "$WORK/gbaudio.log" \
        "PASS: the decoded length is the header's own 180 ms"
    expect "the decoded PCM is audible" "$WORK/gbaudio.log" \
        "PASS: the decoded PCM is audible (nonzero RMS)"
    expect "the app's PCM_EX float32 player is created" "$WORK/gbaudio.log" \
        "PASS: CreateAudioPlayer takes Android's buffer queue + PCM_EX float32"
    expect "the app's float32 PCM is audible through the mixer" "$WORK/gbaudio.log" \
        "PASS: the app's own audio reaches the mixer and is audible"
    expect "every enqueued buffer called back" "$WORK/gbaudio.log" \
        "PASS: every enqueued buffer completed and called back"
    expect "the player reports the track's own position" "$WORK/gbaudio.log" \
        "PASS: GetPosition reaches the track's own 180 ms"
    expect "96 kHz is refused so the app lands on 48 kHz" "$WORK/gbaudio.log" \
        "PASS: 96 kHz is refused (the board's codec cannot play it)"
    expect "MediaPlayer reports the asset's duration" "$WORK/gbaudio.log" \
        "PASS: getDuration() is the file's own length"
    if grep -q '^FAIL: ' "$WORK/gbaudio.log"; then grep '^FAIL: ' "$WORK/gbaudio.log"; fi
else
    echo "== GameBase audio: skipped (no gamebase.apk on this host) =="
fi

# ── 0f. AAudio: the library modern titles probe before OpenSL ES ───────
# SDL2 (2.0.22+), oboe, cpal and miniaudio all reach for libaaudio.so first,
# and a title that links it instead of probing does not load at all without
# one. The shim (src/aaudiosim.c) opens an output stream, calls the app's data
# callback for every burst and pushes what the app produced into the mixer's
# pushed-PCM feed; this drives the whole path with the mixer pulled by hand,
# so "audible" and the stream clock are numbers. close() from inside the data
# callback is part of the contract it checks.
echo "== AAudio: an app's own PCM, through libaaudio.so =="
AAUDIOBIN="$WORK/aaudio"
[ "$PLATFORM" = windows ] && AAUDIOBIN="$AAUDIOBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/aaudio_test.c" \
    "$SRC/aaudiosim.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
    -o "$AAUDIOBIN" $JNILIBS -pthread -lm
run_to "$WORK/aaudio.log" env WAVMIX_NO_THREAD=1 "$AAUDIOBIN"
expect_rc "the AAudio shim plays an app's own PCM" 0
expect "an oboe-shaped stream opens with the app's config" "$WORK/aaudio.log" \
    "PASS: the stream reports the app's rate, channels, format and direction"
expect "the app's data callback drives the sink" "$WORK/aaudio.log" \
    "PASS: the app's own PCM is audible through the mixer"
expect "the stream clock answers" "$WORK/aaudio.log" \
    "PASS: the timestamp advances monotonically"
expect "the write() path reaches the mixer" "$WORK/aaudio.log" \
    "PASS: the app's float32 PCM is audible through the mixer"
expect "rates the board cannot play are refused" "$WORK/aaudio.log" \
    "PASS: 96 kHz is refused (the board's codec cannot play it)"
expect "a capture read is the documented refusal" "$WORK/aaudio.log" \
    "PASS: a capture read is the documented refusal, not silence"
expect "read refuses a handle that is not a stream" "$WORK/aaudio.log" \
    "PASS: read refuses a handle that is not a stream"
expect "close() from the data callback is safe" "$WORK/aaudio.log" \
    "PASS: close() from the data callback ends the stream cleanly"
expect "every AAudio check passed" "$WORK/aaudio.log" "SUCCESS: every AAudio check passed"
if grep -q '^FAIL: ' "$WORK/aaudio.log"; then grep '^FAIL: ' "$WORK/aaudio.log"; fi

# ── 0e. what kind of entry the manifest activity has ──────────────────
# The rule behind the Java-only refusal, tested from a synthetic class table
# shaped like the answers the DEX index gives (a class the APK carries and its
# superclass; framework classes end the chain). This is the automated half of
# the Shattered Pixel Dungeon refusal, which used to idle instead of exiting.
echo "== launch kind: NativeActivity / GameActivity / Java-only =="
LKIN="$WORK/launchkind"
[ "$PLATFORM" = windows ] && LKIN="$LKIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/launchkind_test.c" "$SRC/launchkind.c" -o "$LKIN"
run_to "$WORK/launchkind.log" "$LKIN"
expect_rc "launch-kind classifier" 0
expect "a libGDX launcher is classified Java-only" "$WORK/launchkind.log" \
    "PASS: a libGDX launcher (bytecode, no native entry) is classified Java-only"
expect "NativeActivity and GameActivity are still driven" "$WORK/launchkind.log" \
    "PASS: a subclass of GameActivity is driven"
expect "a Java shell over SDL in its own library runs as SDL2" "$WORK/launchkind.log" \
    "PASS: a Java shell whose library exports SDL's natives runs as SDL2"
expect "without those symbols the Java activity is still refused" "$WORK/launchkind.log" \
    "PASS: the same Java activity without SDL in its library is still refused"
expect "every launch-kind check passed" "$WORK/launchkind.log" "SUCCESS: every launch-kind check passed"
if grep -q '^FAIL: ' "$WORK/launchkind.log"; then grep '^FAIL: ' "$WORK/launchkind.log"; fi

if [ "$PLATFORM" = windows ]; then
    echo "== Windows host: legacy subset (no ELF loader here) =="
    LOADER="$WORK/loader.exe"
    $CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" -shared "$HERE/fake_game.c" -o "$LIBDIR/fake_game.dll"
    $CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" \
        "$SRC/runner.c" "$SRC/activity.c" "$SRC/androidshim.c" "$SRC/inputshim.c" "$SRC/looper.c" \
        "$SRC/jnistub.c" "$SRC/logshim.c" "$SRC/openslessim.c" "$SRC/aaudiosim.c" "$SRC/surface.c" "$SRC/eglpath.c" "$SRC/dlport.c" \
        "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/device.c" "$SRC/launchkind.c" -o "$LOADER" -pthread -lm
    run_to "$WORK/legacy.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/fake_game.dll ANDROIDRT_SMOKE_FRAMES=5 "$LOADER"
    expect_rc "legacy lifecycle (LoadLibrary)" 0
    expect "the framework hands the game a real native window" "$WORK/legacy.log" \
        "PASS: the framework handed the game a real native window"
    $CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" -DSURFACE_PROBE_MAIN "$SRC/surface.c" "$SRC/eglpath.c" "$SRC/dlport.c" -o "$WORK/probe.exe"
    run_to "$WORK/probe.log" "$WORK/probe.exe"
    expect_rc "surface probe completes" 0
    $CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$SRC/vulkan_probe.c" "$SRC/eglpath.c" "$SRC/dlport.c" "$SRC/device.c" -o "$WORK/vulkan_probe.exe"
    run_to "$WORK/vulkan_probe.log" "$WORK/vulkan_probe.exe"
    expect_rc "vulkan probe" 0
    $CC -O0 -g0 -std=gnu11 $WARN -I"$SRC" "$HERE/fake_audio.c" "$SRC/openslessim.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
        -o "$WORK/audio_probe.exe" -pthread -lm
    run_to "$WORK/audio.log" "$WORK/audio_probe.exe"
    expect_rc "audio probe" 0
    skip "bionic loader, looper/input and present-layer suites need Linux"
    echo "== smoke: $PASSED passed, $FAILED failed, $SKIPPED skipped =="
    # A Windows host without a Linux host runs only this legacy subset. That is
    # not a green suite: say what did not run and exit non-zero, so a future
    # lack of Linux can never be mistaken for a pass again.
    echo "INCOMPLETE: the Linux half (bionic loader, looper/input, present layer) did not run here:"
    echo "  no Linux host with cc/readelf/file (WSL: ANDROIDRT_SMOKE_WSL=<distro>, or install one)."
    echo "  $PASSED passed, $FAILED failed, $SKIPPED skipped — a Windows-only subset is not a pass; exiting 2."
    [ "$FAILED" -eq 0 ] || exit 1
    exit 2
fi

# ── 0b. GameMaker input through the live gamerunner loop ────────────
# The isolated input probe above calls the registered natives itself. This
# one starts runGameMakerActivity with fake SDL/EGL libraries, so the queue
# is created and drained by the real loop and libyoyo's JNI_OnLoad registers
# the natives the loop calls. The fake Process polls GamepadAxesValues and
# records the accelerometer arguments Process receives.
echo "== GameMaker input: the live gamerunner loop =="
GMLIVEBIN="$WORK/gamemaker-live"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/gamemaker_live_test.c" \
    "$SRC/gamerunner.c" "$SRC/gminput.c" "$SRC/virtualmouse.c" "$SRC/inputshim.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/androidshim.c" "$SRC/looper.c" \
    "$SRC/dlport.c" "$SRC/logshim.c" "$SRC/device.c" \
    "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" \
    -o "$GMLIVEBIN" $JNILIBS -pthread -lm
run_to "$WORK/gamemaker-live.log" "$GMLIVEBIN"
expect_rc "GameMaker input through runGameMakerActivity" 0
expect "the live gamerunner path delivered input" "$WORK/gamemaker-live.log" \
    "PASS: the live gamerunner path delivered GameMaker input"
if grep -q '^FAIL: ' "$WORK/gamemaker-live.log"; then grep '^FAIL: ' "$WORK/gamemaker-live.log"; fi

# ── 1. the runner ─────────────────────────────────────────────────────
# The runtime's sources (build-tsp.sh compiles the same list for the device).
RUNTIME_SRCS="$SRC/runner.c $SRC/activity.c $SRC/androidshim.c $SRC/inputshim.c $SRC/looper.c \
$SRC/jnienv.c $SRC/jnibase.c $SRC/gmspack.c $SRC/proc_v8.c $SRC/jregex.c $SRC/apkres.c $SRC/webview.c $SRC/videoplay.c $SRC/canvaswindow.c $SRC/jnipack_minecraft.c $SRC/gameactivity.c $SRC/sdlrun.c $SRC/gamerunner.c $SRC/gminput.c $SRC/godotrun.c \
$SRC/dexvm.c $SRC/apkzip.c \
$SRC/inflate.c $SRC/apkpng.c $SRC/apkdraw.c $SRC/apkmeta.c $SRC/launchkind.c \
$SRC/wavmix.c $SRC/oggvorbis.c $SRC/mp3dec.c \
$SRC/device.c $SRC/logshim.c $SRC/openslessim.c $SRC/aaudiosim.c $SRC/surface.c $SRC/eglpath.c $SRC/eglpresent.c $SRC/dlport.c $SRC/virtualmouse.c $SRC/touchoverlay.c $SRC/shotflash.c \
$SRC/elfdyn.c $SRC/bionicld.c $SRC/bioniccompat.c $SRC/bionicpthread.c $SRC/bionicjmp.S $SRC/sysprops.c $SRC/vulkan.c $SRC/vulkanbridge.c"
LOADER="$WORK/loader"
echo "== building the runner =="
$CC -O1 -g -std=gnu11 $WARN -fvisibility=hidden -I"$SRC" \
    $RUNTIME_SRCS -o "$LOADER" -pthread -ldl -lm -Wl,--export-dynamic
nm -D --defined-only "$LOADER" | awk '{print $3}' > "$WORK/exports.txt"
for sym in ANativeActivity_finish __android_log_print slCreateEngine SL_IID_ENGINE ALooper_addFd \
           AConfiguration_new AAssetManager_openDir AChoreographer_postFrameCallback64; do
    if grep -qx "$sym" "$WORK/exports.txt"; then pass "runner exports $sym"; else fail "runner exports $sym"; fi
done
if grep -qE '^(apak_|bw_|android_inputInject|runner_requestExit)' "$WORK/exports.txt"; then
    fail "runner keeps its internals hidden ($(grep -E '^(apak_|bw_)' "$WORK/exports.txt" | head -3 | tr '\n' ' '))"
else
    pass "runner keeps its internals hidden"
fi
# JukaHub's install check runs `loader --version` on a downloaded runtime: it
# must answer without any AndroidPak environment and start nothing.
run_to "$WORK/version.log" env -u ANDROIDPAK_APK -u ANDROIDPAK_STAGED -u ANDROIDPAK_DATA "$LOADER" --version
expect_rc "--version exits 0 without a profile environment" 0
expect "--version prints the loader line" "$WORK/version.log" "AndroidRT loader "
expect_not "--version starts no present layer" "$WORK/version.log" "[androidrt]"

# ── 1b. a Java-only activity through the real runner ──────────────────
# The fixture's manifest names test.HelloActivity, which no native entry can
# start. Before the interpreter this was a refusal; now the runner loads the
# DEX, binds it before the activity object exists, and runs onCreate itself.
if [ -f "$WORK/dexvm-test.apk" ]; then
    echo "== runner: a Java-only activity, started by the DEX interpreter =="
    rm -rf "$WORK/java-stage" "$WORK/java-data"
    mkdir -p "$WORK/java-stage/natives" "$WORK/java-data"
    run_to "$WORK/java-app.log" env -u ANDROIDPAK_SCAN \
        ANDROIDPAK_APK="$WORK/dexvm-test.apk" ANDROIDPAK_STAGED="$WORK/java-stage" \
        ANDROIDPAK_MAINLIB= ANDROIDPAK_DATA="$WORK/java-data" \
        ANDROIDPAK_JAVA_SECONDS=2 "$LOADER"
    expect_rc "the runner exits 0 after the Java activity finishes" 0
    expect "the runner recognises the activity as bytecode" "$WORK/java-app.log" \
        "is Java bytecode — the DEX interpreter runs it"
    expect "the APK's classes and code are bound" "$WORK/java-app.log" "bound 19 classes (29 with bytecode)"

    expect "onCreate ran in the interpreter" "$WORK/java-app.log" "lifecycle: Java activity"
    expect "the interpreter's call count is reported" "$WORK/java-app.log" "interpreted call"
    expect "the runner finishes after Activity.finish()" "$WORK/java-app.log" "lifecycle: done, exit status 0"
    expect_not "the Java activity is no longer refused by name" "$WORK/java-app.log" "refusing by name"
    if grep -q '^FAIL: ' "$WORK/java-app.log"; then grep '^FAIL: ' "$WORK/java-app.log"; fi
    # The launch must end as soon as onCreate throws, even with a 30-second
    # timeout: before the fix it pumped and slept the whole timeout first.
    rm -rf "$WORK/java-throw-stage" "$WORK/java-throw-data"
    mkdir -p "$WORK/java-throw-stage" "$WORK/java-throw-data"
    run_to "$WORK/java-onthrow.log" timeout 8 env -u ANDROIDPAK_SCAN \
        ANDROIDPAK_APK="$WORK/dexvm-onthrow.apk" ANDROIDPAK_STAGED="$WORK/java-throw-stage" \
        ANDROIDPAK_MAINLIB= ANDROIDPAK_DATA="$WORK/java-throw-data" \
        ANDROIDPAK_JAVA_SECONDS=30 "$LOADER"
    expect_rc "a throwing Java onCreate exits 1 at once" 1
    expect "the runner names the throwing onCreate" "$WORK/java-onthrow.log" "threw during onCreate"
    expect_not "a throwing onCreate never reaches the timeout notice" "$WORK/java-onthrow.log" "did not call finish()"

    run_to "$WORK/java-ctor.log" timeout 8 env -u ANDROIDPAK_SCAN \
        ANDROIDPAK_APK="$WORK/dexvm-ctor.apk" ANDROIDPAK_STAGED="$WORK/java-throw-stage" \
        ANDROIDPAK_MAINLIB= ANDROIDPAK_DATA="$WORK/java-throw-data" \
        ANDROIDPAK_JAVA_SECONDS=30 "$LOADER"
    expect_rc "a throwing Java constructor exits 1 at once" 1
    expect "the constructor failure does not claim onCreate ran" "$WORK/java-ctor.log" "threw during onCreate"

    # The same game APK through the real runner: the frame loop must present
    # its View tree, not just start onCreate and go quiet.
    if [ -f "$WORK/dexvm-game.apk" ]; then
        run_to "$WORK/java-game-run.log" env -u ANDROIDPAK_SCAN \
            ANDROIDPAK_APK="$WORK/dexvm-game.apk" ANDROIDPAK_STAGED="$WORK/java-stage" \
            ANDROIDPAK_MAINLIB= ANDROIDPAK_DATA="$WORK/java-data" ANDROIDPAK_INPUT=off \
            ANDROIDPAK_JAVA_SECONDS=1 "$LOADER"
        expect_rc "the runner runs the Java game for its second" 0
        expect "the runner presents the game's View tree" "$WORK/java-game-run.log" \
            "the app's View tree is drawing"
        expect_not "the runner does not refuse the Java game" "$WORK/java-game-run.log" "refusing by name"
        # The fixture must be a real Java APK, not one whose class_def entries
        # the runtime cannot read: a bare "test/GameActivity" descriptor used to
        # leave the index with "the APK has no classes.dex" and the runner with
        # nothing to start, so this run is the check that its DEX is well formed.
        expect "the Java game APK's classes are indexed" "$WORK/java-game-run.log" \
            "dex: 3 classes in 1 file(s)"
        expect "the runner runs the Java game through the interpreter" "$WORK/java-game-run.log" \
            "is Java bytecode"
        expect "the Java game's run reports no unborn classes" "$WORK/java-game-run.log" \
            "0 unknown classes, 0 APK classes without implementation"
        # An app that has drawn its own window is a running app, not a startup:
        # with no explicit ANDROIDPAK_JAVA_SECONDS the old 10-second bound must
        # not stop it. The fixture never calls finish(), so `timeout` ending it
        # (124) is the proof it stayed up past the bound, and the log must say
        # why instead of printing the startup-only stop.
        run_to "$WORK/java-game-open.log" timeout 13 env -u ANDROIDPAK_SCAN -u ANDROIDPAK_JAVA_SECONDS \
            ANDROIDPAK_APK="$WORK/dexvm-game.apk" ANDROIDPAK_STAGED="$WORK/java-stage" \
            ANDROIDPAK_MAINLIB= ANDROIDPAK_DATA="$WORK/java-data" ANDROIDPAK_INPUT=off "$LOADER"
        expect_rc "a drawn Java app is not stopped by the startup bound" 124
        expect "the runner says a drawn app runs until finish()" "$WORK/java-game-open.log" \
            "keeps running until it calls finish()"
        expect_not "a drawn Java app never reaches the startup-only stop" "$WORK/java-game-open.log" \
            "never called setContentView"
    fi
else
    skip "the Java-only runner check needs the DEX fixture (python3)"
fi

# ── 2. the ELF reader against binutils ────────────────────────────────
echo "== ELF reader vs readelf =="
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/elf_list.c" "$SRC/elfdyn.c" -o "$WORK/elf_list"
canon() {
    readelf --dyn-syms -W "$1" | awk 'NR > 3 && $1 ~ /^[0-9]+:$/ && $1 != "0:" { print $4, $5, ($7 == "UND" ? "UND" : "DEF"), $8 }'
}
if command -v readelf >/dev/null 2>&1; then
    for lib in /lib/x86_64-linux-gnu/libc.so.6 /lib/x86_64-linux-gnu/libm.so.6 /lib/x86_64-linux-gnu/libz.so.1 \
               /lib64/libc.so.6 /usr/lib/libc.so.6; do
        [ -f "$lib" ] || continue
        canon "$lib" > "$WORK/elf_want.txt"
        "$WORK/elf_list" "$lib" > "$WORK/elf_got.txt"
        if cmp -s "$WORK/elf_want.txt" "$WORK/elf_got.txt"; then
            pass "dynsym/versions of $(basename "$lib") match readelf ($(wc -l < "$WORK/elf_got.txt") symbols)"
        else
            fail "dynsym/versions of $lib differ from readelf"
        fi
        # Count the relocations readelf actually lists, not the "contains N
        # entries" headers: a DT_RELR bitmap is one section of 8-byte words
        # that expands to many relocations (glibc's libc.so.6 is 32 RELR words
        # plus 147 RELA entries = 1,214 relocations), and the runtime decodes
        # the bitmap, so the rows are the like-for-like comparison.
        want=$(readelf -r -W "$lib" | grep -cE '^[0-9a-f]{8,}')
        got=$("$WORK/elf_list" -s "$lib" | awk '/^RELOCS/ { print $2 }')
        if [ "$want" = "$got" ]; then pass "relocation count of $(basename "$lib") ($got, readelf's expanded rows)"; else fail "relocations of $lib: $got vs readelf $want"; fi
        if "$WORK/elf_list" -s "$lib" | grep -q 'fail=0'; then pass "hash lookup finds every export of $(basename "$lib")"; else fail "hash lookup on $lib"; fi
    done
else
    skip "readelf not installed"
fi

# ── 3. APS2 decoder ───────────────────────────────────────────────────
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/aps2_test.c" "$SRC/elfdyn.c" -o "$WORK/aps2_test"
run_to "$WORK/aps2.log" "$WORK/aps2_test"
expect_rc "APS2 packed-relocation decoder" 0

# ── 4. glibc-linked lifecycle game (host loader path) ─────────────────
echo "== lifecycle: glibc-linked fake game =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC "$HERE/fake_game.c" -o "$LIBDIR/libgame.so"
run_to "$WORK/lifecycle.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libgame.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "lifecycle exits 0" 0
expect "onCreate served" "$WORK/lifecycle.log" "onCreate served"
expect "Java main looper exists before NativeActivity onCreate" "$WORK/lifecycle.log" "Java main looper present during onCreate"
expect "Android callback order" "$WORK/lifecycle.log" "lifecycle: onPause"
expect "the framework hands the game a real native window" "$WORK/lifecycle.log" \
    "PASS: the framework handed the game a real native window"
expect "the window's own size is readable through the platform API" "$WORK/lifecycle.log" \
    "(1280x720, activity->window agrees)"
if [ -d "$WORK/data/files" ] && [ -d "$WORK/data/obb" ]; then pass "persistent data dirs created"; else fail "persistent data dirs created"; fi

# ── 4b. the Java side: a JNI-heavy game with the Minecraft class pack ─
echo "== JNI environment: Minecraft class pack =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC "$HERE/fake_jnigame.c" -o "$LIBDIR/libjnigame.so"
run_to "$WORK/jni.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libjnigame.so ANDROIDPAK_PACKAGE=com.mojang.minecraftpe \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "JNI game exits 0" 0
expect "the package selects the Minecraft class pack" "$WORK/jni.log" 'class pack "minecraft" for com.mojang.minecraftpe'
expect "JNI_OnLoad runs and RegisterNatives works" "$WORK/jni.log" "[jnigame] ok: JNI_OnLoad registered natives on MainActivity"
expect "store listener natives registered" "$WORK/jni.log" "[jnigame] ok: JNI_OnLoad registered the store listener natives"
expect "MainActivity.onCreate's nativeRegisterThis reaches the game" "$WORK/jni.log" "[jnigame] native: nativeRegisterThis(activity)"
expect "activity object is the pack's MainActivity" "$WORK/jni.log" "[jnigame] ok: the activity object is a MainActivity"
expect "Java method answers with the panel width" "$WORK/jni.log" "[jnigame] getScreenWidth() = 1280"
expect "storage path is the persistent data folder" "$WORK/jni.log" "[jnigame] external storage $WORK/data/external"
expect "unimplemented member answers the default" "$WORK/jni.log" "[jnigame] ok: an unimplemented method answers 0, twice"
if [ "$(count_of "$WORK/jni.log" 'MainActivity.smokeNoSuchMethod()I -> not implemented')" = 1 ] &&
    [ "$(count_of "$WORK/jni.log" 'called com/mojang/minecraftpe/MainActivity.smokeNoSuchMethod()I')" = 1 ]; then
    pass "an unimplemented member is logged once (lookup and call), not per call"
else
    fail "an unimplemented member is logged once"
fi
expect "unknown class is null" "$WORK/jni.log" "[jnigame] ok: FindClass of a class nobody has returns null"
expect "strings: modified UTF-8 <-> UTF-16" "$WORK/jni.log" "[jnigame] string lengths utf16=7 utf8=10"
expect "primitive arrays round-trip" "$WORK/jni.log" "[jnigame] int array sum 10"
expect "global references" "$WORK/jni.log" "[jnigame] ok: a global reference is the same object"
expect "the store never claims a license" "$WORK/jni.log" "[jnigame] store license verified=0 received=0"
expect "the store reports itself unavailable to the game" "$WORK/jni.log" "[jnigame] native: store initialized=0 listener=0x5eed"
expect "a posted Java callback reaches a registered native" "$WORK/jni.log" "[jnigame] native: image pick canceled, token 77"
expect "the modern class pack classes are found" "$WORK/jni.log" "[jnigame] ok: modern class pack: 28 classes, 0 missing"
expect "the text backend and caret keep their state" "$WORK/jni.log" '[jnigame] ok: text backend "hello" caret=2'
expect "Xbox initialization reaches the game's own native" "$WORK/jni.log" "[jnigame] native: nativeInitializeXboxLive(17,34)"
expect "Play Integrity answers an empty token" "$WORK/jni.log" '[jnigame] native: nativeSetIntegrityToken("")'
expect "a posted UI-thread callback reaches the game" "$WORK/jni.log" "[jnigame] native: nativeRunNativeCallbackOnUiThread(119)"
expect "HTTPRequest returns an empty unavailable response" "$WORK/jni.log" "[jnigame] ok: HTTPRequest returns an empty unavailable response"
expect "an Xbox HTTP request reports failure through its native callback" "$WORK/jni.log" \
    "[jnigame] native: HTTP OnRequestFailed handle=153 error=Error"
expect "GameTextInput State keeps its text and selection" "$WORK/jni.log" \
    "[jnigame] ok: GameTextInput State keeps its text and selection"
expect "no JNI check failed" "$WORK/jni.log" "[jnigame] onCreate done, 0 failure(s)"
expect "android.os.Build describes the handheld" "$WORK/jni.log" "[jnigame] Build.MODEL=Smart Pro MANUFACTURER=TrimUI SDK_INT=33"
expect "exit prints the compatibility report" "$WORK/jni.log" "[androidrt][jni] report:"
if [ "$(count_of "$WORK/jni.log" 'FindClass ("com/example/SmokeNoSuchClass") -> null')" = 1 ]; then
    pass "a class asked for twice is logged once"
else
    fail "a class asked for twice is logged once"
fi
expect "a class asked for twice is reported once" "$WORK/jni.log" "[androidrt][jni] report: FindClass returned null for (1):"
if sed -n '/report: unimplemented members/{n;p;}' "$WORK/jni.log" |
    grep -qF 'report:   com/mojang/minecraftpe/MainActivity.smokeNoSuchMethod()I'; then
    pass "the report lists members in the order the game asked (lookup, then call)"
else
    fail "the report lists members in the order the game asked"
fi
run_to "$WORK/jni-off.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libjnigame.so ANDROIDPAK_JNI=off \
    ANDROIDRT_SMOKE_FRAMES=3 $TO "$LOADER"
expect_rc "ANDROIDPAK_JNI=off still runs (null env, like the old Tier 1)" 0
expect "ANDROIDPAK_JNI=off hands the game no env" "$WORK/jni-off.log" "[jnigame] FAIL: activity->env and ->clazz exist"

# ── 4c. an androidx GameActivity game (no ANativeActivity_onCreate) ──
echo "== GameActivity bridge =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC "$HERE/fake_gameact.c" -o "$LIBDIR/libgameact.so"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -DFAKE_GA_CONFIG "$HERE/fake_gameact.c" \
    -o "$LIBDIR/libgameactcfg.so"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -DFAKE_GA_CONFIG -DFAKE_GA_EXPORT_ONLY "$HERE/fake_gameact.c" \
    -o "$LIBDIR/libgameactexport.so"
run_to "$WORK/gameact.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libgameact.so ANDROIDRT_SMOKE_FRAMES=8 \
    ANDROIDRT_SMOKE_INPUT=1 ANDROIDRT_SMOKE_TOUCH=1 $TO "$LOADER"
expect_rc "GameActivity game exits 0" 0
expect "the glue's JNI_OnLoad registers its natives" "$WORK/gameact.log" "[gameact] JNI_OnLoad registered the GameActivity natives"
expect "initializeNativeCode gets the internal data path" "$WORK/gameact.log" "[gameact] initializeNativeCode internal $WORK/data/files"
expect "initializeNativeCode gets the external data path" "$WORK/gameact.log" "[gameact] initializeNativeCode external $WORK/data/external"
expect "initializeNativeCode gets an AssetManager and a Configuration" "$WORK/gameact.log" "[gameact] initializeNativeCode assets=yes config=yes"
expect "onStart with the native handle" "$WORK/gameact.log" "[gameact] onStartNative handle=ok"
expect "onResume" "$WORK/gameact.log" "[gameact] onResumeNative handle=ok"
expect "surface created" "$WORK/gameact.log" "[gameact] onSurfaceCreatedNative handle=ok surface=yes"
expect "surface sized to the panel" "$WORK/gameact.log" "[gameact] onSurfaceChangedNative 1280x720 format 1"
expect "surface redraw callback" "$WORK/gameact.log" "[gameact] onSurfaceRedrawNeededNative handle=ok surface=yes"
expect "window insets callback" "$WORK/gameact.log" "[gameact] onWindowInsetsChangedNative handle=ok"
expect "content rect callback" "$WORK/gameact.log" "[gameact] onContentRectChangedNative 0,0 1280x720"
expect "window focus" "$WORK/gameact.log" "[gameact] onWindowFocusChangedNative 1"
expect "a button press reaches onKeyDownNative as a KeyEvent" "$WORK/gameact.log" "[gameact] onKeyDownNative keyCode=96"
expect "and its release onKeyUpNative" "$WORK/gameact.log" "[gameact] onKeyUpNative keyCode=96"
expect "the long touch native receives the MotionEvent and its fields" "$WORK/gameact.log" \
    "[gameact] onTouchEventNative long handle=ok pointers=1 action=0 javaAction=0 source=4097 eventTime=ok"
expect "the touch release arrives as ACTION_UP" "$WORK/gameact.log" \
    "[gameact] onTouchEventNative long handle=ok pointers=1 action=1 javaAction=1"
expect "teardown ends in terminateNativeCode" "$WORK/gameact.log" "[gameact] terminateNativeCode handle=ok"
expect_not "every native got the handle initializeNativeCode returned" "$WORK/gameact.log" "handle=WRONG"
run_to "$WORK/gameact-config.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libgameactcfg.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "GameActivity game with the older Config class exits 0" 0
expect "initializeNativeCode selects the older Config class" "$WORK/gameact-config.log" \
    "GameActivity.onCreate (initializeNativeCode, config com/google/androidgamesdk/Config)"
expect "the older Config signature initializes the game" "$WORK/gameact-config.log" \
    "[gameact] initializeNativeCode assets=yes config=yes"
expect_not "no native failed with the older Config signature" "$WORK/gameact-config.log" "handle=WRONG"
run_to "$WORK/gameact-export.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libgameactexport.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "GameActivity game with an exported Config initializer exits 0" 0
expect "an exported initializer gets the Config class" "$WORK/gameact-export.log" \
    "GameActivity.onCreate (initializeNativeCode, config com/google/androidgamesdk/Config)"
expect "the exported initializer starts the game" "$WORK/gameact-export.log" \
    "[gameact] initializeNativeCode assets=yes config=yes"

# ── 4d. an SDL2 game (its SDL_main starts in Java's SDLActivity) ─────
# SDL2's Java class is the only caller of the game's SDL_main. The runtime
# plays that side itself (src/sdlrun.c): define org.libsdl.app.SDLActivity,
# nativeSetupJNI, the surface size and callbacks, then nativeRunMain on a
# thread. The fake glue records each call in SDLActivity's order; the driver
# must also answer the Java getNativeSurface SDL's window code asks for.
echo "== SDL2 game driver (SDLActivity's Java side, in C) =="
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -fvisibility=hidden "$HERE/fake_sdl2app.c" \
    -o "$LIBDIR/libfake_sdl2app.so"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/sdlapp_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/sdlrun.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" \
    "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" \
    "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$WORK/sdlapp" $JNILIBS -pthread -lm -ldl
run_to "$WORK/sdlapp.log" env ANDROIDPAK_SDL_TEST_ROOT="$WORK/sdlapp-data" ANDROIDRT_SMOKE_FRAMES=60 \
    "$WORK/sdlapp" "$LIBDIR/libfake_sdl2app.so"
expect_rc "the SDL2 driver runs a fake SDL2 game" 0
expect "every SDL2 driver check passed" "$WORK/sdlapp.log" "SUCCESS: every SDL2 driver check passed"
expect "nativeSetupJNI is called first" "$WORK/sdlapp.log" "[fakesdl2] nativeSetupJNI"
expect "the panel size reaches SDL's screen-resolution call" "$WORK/sdlapp.log" "[fakesdl2] nativeSetScreenResolution 1280x720"
expect "the surface exists before the game runs" "$WORK/sdlapp.log" "[fakesdl2] onNativeSurfaceCreated"
expect "SDL_main runs through nativeRunMain" "$WORK/sdlapp.log" "[fakesdl2] nativeRunMain library=$LIBDIR/libfake_sdl2app.so function=SDL_main"
expect "SDL's Java getNativeSurface answers the window" "$WORK/sdlapp.log" \
    "[androidrt][sdl] getNativeSurface answered a Surface with window 1280x720"
expect_not "SDL never gets a windowless Surface" "$WORK/sdlapp.log" "getNativeSurface answered nothing"
expect_not "the app's own main is not called by another route" "$WORK/sdlapp.log" "exports no ANativeActivity_onCreate"

# ── 4e. an SDL 1.2 game (nativeInit, not SDL2's nativeSetupJNI) ───────
# Meritous is the measured shape: a Java activity whose main library exports
# SDL_main, and a bundled libsdl_main.so that exports SDL 1.2's nativeInit and
# calls it. The runtime used to classify it as SDL2 and fail before SDL_main.
echo "== SDL 1.2 game driver (nativeInit, not SDL2) =="
# The real split: libapplication.so does not link libsdl_main.so; Java loads
# libsdl_main.so separately, and that library depends on the game library.
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -fvisibility=hidden \
    "$HERE/fake_sdl1app.c" -Wl,-soname,libapplication.so -o "$LIBDIR/libfake_sdl1app.so"
ln -sf libfake_sdl1app.so "$LIBDIR/libapplication.so"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -fvisibility=hidden \
    "$HERE/fake_sdl1_native.c" -L"$LIBDIR" -Wl,--no-as-needed -l:libapplication.so \
    -o "$LIBDIR/libsdl_main.so" -Wl,-soname,libsdl_main.so -pthread
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC -fvisibility=hidden \
    "$HERE/fake_sdl1broken.c" -o "$LIBDIR/libfake_sdl1broken.so"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/sdl1app_test.c" \
    "$SRC/jnienv.c" "$SRC/jnibase.c" "$SRC/gmspack.c" "$SRC/proc_v8.c" "$SRC/jregex.c" "$SRC/dexvm.c" "$SRC/apkres.c" "$SRC/webview.c" "$SRC/videoplay.c" "$SRC/sdlrun.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/apkzip.c" \
    "$SRC/inflate.c" "$SRC/apkpng.c" "$SRC/apkdraw.c" "$SRC/apkmeta.c" "$SRC/device.c" "$SRC/androidshim.c" "$SRC/inputshim.c" \
    "$SRC/looper.c" "$SRC/dlport.c" "$SRC/logshim.c" \
    -o "$WORK/sdl1app" $JNILIBS -pthread -lm -ldl
run_to "$WORK/sdl1app.log" env LD_LIBRARY_PATH="$LIBDIR" ANDROIDPAK_SDL_TEST_ROOT="$WORK/sdl1-data" \
    ANDROIDRT_SMOKE_FRAMES=20 "$WORK/sdl1app" "$LIBDIR/libfake_sdl1app.so"
expect_rc "the SDL 1.2 driver runs a fake SDL 1.2 game" 0
expect "every SDL 1.2 driver check passed" "$WORK/sdl1app.log" "SUCCESS: every SDL 1.2 driver check passed"
expect "nativeInit reaches the game library" "$WORK/sdl1app.log" "[fakesdl1] nativeInit reached the game library"
expect "nativeInit returns before SDL_main, as the real library does" "$WORK/sdl1app.log" \
    "[fakesdl1] nativeInit returns before SDL_main"
expect "SDL_main runs from nativeInit" "$WORK/sdl1app.log" "[fakesdl1] SDL_main"
expect "the driver keeps the Java side alive after nativeInit returns" "$WORK/sdl1app.log" \
    "nativeInit returned; SDL_main runs on SDL's own thread"
expect_not "the SDL2 entry is not used for an SDL 1.2 game" "$WORK/sdl1app.log" "[fakesdl2]"
if grep -q '^FAIL: ' "$WORK/sdl1app.log"; then grep '^FAIL: ' "$WORK/sdl1app.log"; fi

# The same shape through the real runner: the real Meritous manifest/DEX (a
# Java activity) and fake x86_64 libraries that export SDL_main and
# nativeInit. This exercises the classifier, the hasSdlMain probe and the
# SDL 1.2 branch together, without the game's arm64 GLES.
MERITOUS="${ANDROIDRT_SDL1_APK:-}"
if [ -z "$MERITOUS" ] && [ -n "${ANDROIDRT_APK:-}" ]; then
    MERITOUS="$(dirname "$ANDROIDRT_APK")/net.asceai.meritous_4.apk"
fi
[ -n "$MERITOUS" ] || MERITOUS="$HERE/../../../../tmp/apkstore-trial/net.asceai.meritous_4.apk"
if [ -f "$MERITOUS" ]; then
    SDL1STAGE="$WORK/sdl1-run"
    SDL1DATA="$WORK/sdl1-run-data"
    mkdir -p "$SDL1STAGE/lib/x86_64" "$SDL1DATA"
    cp "$MERITOUS" "$SDL1STAGE/game.apk"
    cp "$LIBDIR/libfake_sdl1app.so" "$SDL1STAGE/lib/x86_64/libapplication.so"
    cp "$LIBDIR/libsdl_main.so" "$SDL1STAGE/lib/x86_64/libsdl_main.so"
    run_to "$WORK/sdl1-run.log" env ANDROIDPAK_APK="$SDL1STAGE/game.apk" ANDROIDPAK_STAGED="$SDL1STAGE" \
        ANDROIDPAK_DATA="$SDL1DATA" ANDROIDPAK_MAINLIB=lib/x86_64/libapplication.so \
        ANDROIDPAK_ABIS=x86_64 ANDROIDRT_SMOKE_FRAMES=30 ANDROIDPAK_SDL_TEST_ROOT="$SDL1DATA" \
        $TO "$LOADER"
    expect_rc "the runner starts a Java shell over SDL 1.2" 0
    expect "the runner names the SDL 1.2 entry" "$WORK/sdl1-run.log" "is SDL 1.2"
    expect "the runner loads the separate libsdl_main.so" "$WORK/sdl1-run.log" "libsdl_main.so"
    expect "the runner's SDL 1.2 path calls nativeInit" "$WORK/sdl1-run.log" "[fakesdl1] nativeInit"
    expect "the runner's nativeInit reaches SDL_main" "$WORK/sdl1-run.log" "[fakesdl1] SDL_main"
    expect_not "the runner does not call SDL2's nativeSetupJNI" "$WORK/sdl1-run.log" \
        "lifecycle: SDLActivity.onCreate (nativeSetupJNI)"

    # A broken SDL_main library with neither entry must be refused by name,
    # not classified as SDL2 and left to a missing native.
    SDL1BROKEN="$WORK/sdl1-broken"
    mkdir -p "$SDL1BROKEN/lib/x86_64"
    cp "$MERITOUS" "$SDL1BROKEN/game.apk"
    cp "$LIBDIR/libfake_sdl1broken.so" "$SDL1BROKEN/lib/x86_64/libapplication_broken.so"
    run_to "$WORK/sdl1-broken.log" env ANDROIDPAK_APK="$SDL1BROKEN/game.apk" ANDROIDPAK_STAGED="$SDL1BROKEN" \
        ANDROIDPAK_DATA="$SDL1DATA" ANDROIDPAK_MAINLIB=lib/x86_64/libapplication_broken.so \
        ANDROIDPAK_ABIS=x86_64 ANDROIDRT_SMOKE_FRAMES=10 $TO "$LOADER"
    expect_rc "a library with SDL_main but no SDL entry is refused" 3
    expect "the refusal names the missing SDL2 entry" "$WORK/sdl1-broken.log" \
        "does not export nativeSetupJNI"
    expect_not "the broken library's SDL_main is not reached" "$WORK/sdl1-broken.log" \
        "SDL_main should not be reached"

    # The SDL2 path must still win when nativeSetupJNI is present.
    SDL2STAGE="$WORK/sdl2-run"
    mkdir -p "$SDL2STAGE/lib/x86_64"
    cp "$MERITOUS" "$SDL2STAGE/game.apk"
    cp "$LIBDIR/libfake_sdl2app.so" "$SDL2STAGE/lib/x86_64/libapplication.so"
    run_to "$WORK/sdl2-run.log" env ANDROIDPAK_APK="$SDL2STAGE/game.apk" ANDROIDPAK_STAGED="$SDL2STAGE" \
        ANDROIDPAK_DATA="$SDL1DATA" ANDROIDPAK_MAINLIB=lib/x86_64/libapplication.so \
        ANDROIDPAK_ABIS=x86_64 ANDROIDRT_SMOKE_FRAMES=10 ANDROIDPAK_SDL_TEST_ROOT="$SDL1DATA" \
        $TO "$LOADER"
    expect_rc "the runner still starts an SDL2 library" 0
    expect "the SDL2 entry is still nativeSetupJNI" "$WORK/sdl2-run.log" "[fakesdl2] nativeSetupJNI"
    expect "the SDL2 entry is still nativeRunMain" "$WORK/sdl2-run.log" "[fakesdl2] nativeRunMain"
else
    # Optional by design: the SDL 1.2 runner test needs a third-party APK the
    # repository does not carry, so a checkout without it still exits 0. Drop the
    # APK at tmp/apkstore-trial/net.asceai.meritous_4.apk (or point
    # ANDROIDRT_SDL1_APK at one) to run these assertions.
    optional_skip "the Meritous APK is not in tmp/apkstore-trial for the SDL 1.2 runner test"
fi

# ── 4f. a real Play-Store-shaped app: its own board, drawn ─────────
# Privacy Friendly Sudoku is a real AppCompat app, not a fixture written here:
# it inflates a DrawerLayout / CoordinatorLayout / AppBarLayout / NavigationView
# tree from compiled XML, labels its buttons with android:onClick, presses them
# through its own handler, and then plays the game. The tutorial's Skip starts
# MainActivity, MainActivity starts GameActivity, GameController.loadLevel
# builds its GameCell[][] through java.lang.reflect.Array, SudokuFieldLayout
# gives each of its 36 SudokuCellView children a size and a place in its own
# onLayout, and every cell paints itself in onDraw from the cell the app
# computed. The game screen's own ConstraintLayout then puts the board square
# in the middle of a row of three: the special-button column, the board (a
# "h,1:1" match-constraint child, so square), and the keypad the app builds in
# code — two columns of three keys, each a weight of its own. This check drives
# that whole path from the real APK and pins what the app drew at the end of
# it: a game screen whose frame carries the board's own colours over most of
# its grid, not one flat colour and not just chrome, the numbers the app draws
# in its cells with its own Canvas.drawText, and a cell and a key on its own
# keypad that a press reaches.
#
# The run starts from the settings a player leaves behind (lastChosenGameType
# and lastChosenDifficulty in the app's own SharedPreferences), so the app opens
# on the 6x6 easy game its generator fills first and the press on the menu's
# 新しいゲーム goes straight to the game screen. docs/ANDROID.md (round sixteen)
# has the root causes this check went red on while they were missing.
echo "== the real Sudoku APK: its own board, drawn =="
PPMBIN="$WORK/ppmcolours"
[ "$PLATFORM" = windows ] && PPMBIN="$PPMBIN.exe"
$CC -O0 -g -std=gnu11 $WARN -I"$SRC" "$HERE/ppmcolours.c" -o "$PPMBIN"
SUDOKU="${ANDROIDRT_SUDOKU_APK:-}"
if [ -z "$SUDOKU" ] && [ -n "${ANDROIDRT_APK:-}" ]; then
    SUDOKU="$(dirname "$ANDROIDRT_APK")/org.secuso.privacyfriendlysudoku_101.apk"
fi
[ -n "$SUDOKU" ] || SUDOKU="$HERE/../../../../tmp/apkstore-trial/org.secuso.privacyfriendlysudoku_101.apk"
if [ -f "$SUDOKU" ]; then
    SUDSTAGE="$WORK/sudoku-stage"
    mkdir -p "$SUDSTAGE"
    rm -rf "$WORK/sudoku-data"
    cp "$SUDOKU" "$SUDSTAGE/game.apk"
    # The preferences a player leaves behind, in Android's own XML shape: the
    # app reads the game type and difficulty it saved and its generator fills
    # those levels first.
    python3 "$HERE/manual/sudoku-prefs.py" "$WORK/sudoku-data" >"$WORK/sudoku-prefs.log" 2>&1 ||
        echo "note: could not write the app's preferences ($WORK/sudoku-prefs.log); the run uses its defaults"
    rm -f "$WORK/sudoku.ppm"
    # 30 s of the app's own time: the tutorial's Skip at 2.5 s, the menu's
    # 新しいゲーム at 15 s (the app generates a level in the background; the
    # first 6x6 Easy level took 10-13 s on a loaded host, and 8 s hit its
    # "generating" toast), and the board drawn until the bound.
    run_to "$WORK/sudoku.log" env ANDROIDPAK_APK="$SUDSTAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUDSTAGE" ANDROIDPAK_DATA="$WORK/sudoku-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=30 \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_TAP3_TEXT="1" ANDROIDPAK_TAP3_MS=21000 \
        ANDROIDPAK_TAP4_CLASS="SudokuCellView" ANDROIDPAK_TAP4_NTH=0 ANDROIDPAK_TAP4_MS=19000 \
        ANDROIDPAK_DUMP_LAST="$WORK/sudoku.ppm" $TO "$LOADER"
    expect_rc "the real Sudoku APK runs to the end of its launch" 0
    expect "the app starts its own tutorial screen" "$WORK/sudoku.log" \
        "the app started its screen org.secuso.privacyfriendlysudoku.ui.TutorialActivity"
    expect "the app's own window is drawing at 1280x720" "$WORK/sudoku.log" \
        "frames of the activity's window at 1280x720"
    expect "the tutorial's own Skip control is pressed" "$WORK/sudoku.log" \
        "input: pressing the view the app labels \"Skip\""
    expect "the Skip handler starts MainActivity" "$WORK/sudoku.log" \
        "the app started its screen org.secuso.privacyfriendlysudoku.ui.MainActivity"
    # The menu button the compiled layout labels "新しいゲーム", at the rectangle
    # the runtime gave it: 444 wide, 56 high. A layout pass that measures the
    # menu's ConstraintLayout children to nothing takes the press away first.
    # The rectangle sits 8 px lower than the first version of this check pinned:
    # the menu's content LinearLayout carries app:layout_behavior, so the
    # CoordinatorLayout places it below the AppBarLayout (8 px tall here) instead
    # of under it, as Android does — the button is 189+8..245+8, centre y 225.
    expect "the menu's own 444x56 button is pressed" "$WORK/sudoku.log" \
        "input: pressing the view the app labels \"新しいゲーム\" at (960,225), its 444x56 rectangle"
    expect "the menu's onClick starts the app's own game screen" "$WORK/sudoku.log" \
        "lifecycle: org/secuso/privacyfriendlysudoku/ui/GameActivity set its content view"
    expect "GameActivity is the activity the app resumed" "$WORK/sudoku.log" \
        "the app started its screen org.secuso.privacyfriendlysudoku.ui.GameActivity"
    expect_not "the app found a level to play" "$WORK/sudoku.log" \
        "There is no level"
    expect_not "no drawable was used after its JNI reference was deleted" "$WORK/sudoku.log" \
        "used a JNI reference after deleting it"
    expect_not "no vector drawable raised an incorrect configuration" "$WORK/sudoku.log" \
        "incorrect configuration"
    expect_not "no NullPointerException from loadLevel or QQWing" "$WORK/sudoku.log" \
        "NullPointerException"
    # The keypad the app builds in code: two columns of three keys, each with a
    # weight of its own, placed by the ConstraintLayout chain beside the board.
    # A 0-wide keypad has no key to press, so this is the press that proves the
    # game screen is one a player can play.
    # A cell is a custom view with no text of its own — its rectangle comes
    # from the board's own onLayout — so it is pressed by class and index, and
    # the press reaches the app's own selectCell through the field's listener.
    expect "the board's own cell is pressed" "$WORK/sudoku.log" \
        "input: pressing the view of class \"SudokuCellView\" #0 at (266,80), its 112x112 rectangle"
    expect "the game screen's own keypad key is pressed" "$WORK/sudoku.log" \
        "input: pressing the view the app labels \"1\" at (975,136), its 186x224 rectangle"
    # The app's own background generator runs. MainActivity enqueues
    # GeneratorService when it starts, and the runtime hands that job to its job
    # worker instead of running it inline on the frame loop, so the service's
    # onStartJob runs and the app writes levels through its own service. Taking
    # that hand-off out of the frame loop (src/runner.c) takes both lines away.
    expect "the app's own service is started through the job engine" "$WORK/sudoku.log" \
        "onStartJob(1000)"
    expect "the app's own generator writes levels while the board draws" "$WORK/sudoku.log" \
        "Generated: "
    if [ -f "$WORK/sudoku.ppm" ]; then
        # The frame the run ended on is the game screen: the board the app
        # computed, painted by its own cells. 6x6 regions of the frame, each
        # counted for how many distinct colours it holds.
        run_to "$WORK/sudoku-grid.log" "$PPMBIN" "$WORK/sudoku.ppm" --grid 6
        expect_rc "the captured game-screen frame is a readable PPM" 0
        SUDCOLOURS=$(sed -n 's/^colours: //p' "$WORK/sudoku-grid.log" | head -1)
        SUDBUSY=$(sed -n 's/^busy cells: \([0-9]*\) of .*/\1/p' "$WORK/sudoku-grid.log" | head -1)
        SUDCELLCOLOURS=$(sed -n 's/^colours across busy cells: //p' "$WORK/sudoku-grid.log" | head -1)
        if [ -n "$SUDBUSY" ] && [ "$SUDBUSY" -ge 30 ] &&
            [ -n "$SUDCELLCOLOURS" ] && [ "$SUDCELLCOLOURS" -ge 60 ]; then
            pass "the game screen's frame is the app's own board: $SUDBUSY of 36 regions hold 2+ colours, $SUDCELLCOLOURS distinct colours across them, $SUDCOLOURS in the frame"
        else
            fail "the game screen's frame is not the app's board: busy regions ${SUDBUSY:-none} of 36, ${SUDCELLCOLOURS:-no} distinct colours across them, ${SUDCOLOURS:-no} in the frame (see $WORK/sudoku-grid.log and $WORK/sudoku.log)"
        fi
        run_to "$WORK/sudoku-palette.log" "$PPMBIN" "$WORK/sudoku.ppm"
        # The board's own three colours and how much of the frame each covers:
        # its grey field, the white face of each of its cells, and the black of
        # its grid lines and of the digits the app draws in its cells' own
        # Canvas.drawText. The screen's chrome paints white pixels of its own,
        # so this counts area and not presence: a game screen whose board never
        # got a size keeps the field and the lines and loses the 370 000-odd
        # pixels of cell face. The board is the square its layout declares
        # (672x672 at 112 px a cell), so its grey is the gutters and the 3 px
        # inset of each cell — some 42 000 px — and not a strip down the whole
        # window, which is why the field's floor is 25 000.
        #
        # The last one is the puzzle itself. The app draws a cell's number with
        # p.setTextSize(84) and p.setTextAlign(CENTER) on the cell's canvas, so
        # the digits are ~2 000 black pixels each: 26 000-odd for the givens of
        # the 6x6 easy game this run loads, against the 4 060 the grid lines
        # alone cover. A canvas text path that ignores the paint (one fixed 8x8
        # white cell per character, as the runtime used to draw) leaves the
        # board blank — every number white on a white cell — and this is the
        # count that says so.
        SUDFIELD=$(sed -n 's/^colour cccccc //p' "$WORK/sudoku-palette.log" | head -1)
        SUDCELLS=$(sed -n 's/^colour ffffff //p' "$WORK/sudoku-palette.log" | head -1)
        SUDINK=$(sed -n 's/^colour 000000 //p' "$WORK/sudoku-palette.log" | head -1)
        if [ -n "$SUDFIELD" ] && [ "$SUDFIELD" -ge 25000 ] &&
            [ -n "$SUDCELLS" ] && [ "$SUDCELLS" -ge 100000 ] &&
            [ -n "$SUDINK" ] && [ "$SUDINK" -ge 18000 ]; then
            pass "the frame is the board and its own digits: $SUDFIELD px of grey field, $SUDCELLS px of cell face, $SUDINK px of the app's text colour (grid lines and the numbers its cells drew)"
        else
            fail "the frame is not the board with its numbers: field ${SUDFIELD:-0} px, cell face ${SUDCELLS:-0} px, text colour ${SUDINK:-0} px (the grid lines alone are about 4 060, so the board's own digits are not painted), see $WORK/sudoku-palette.log and $WORK/sudoku.log"
        fi
    else
        fail "the run captured no frame ($WORK/sudoku.ppm is missing)"
    fi
else
    fail "REFUSED: the Sudoku APK fixture is missing at $SUDOKU — download it with: curl -fsSL -o $SUDOKU https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk (or point ANDROIDRT_SUDOKU_APK at an APK) and run the suite again; this check never passes without it"
fi

# ── 4g. the Sudoku game screen: a press selects its cell ─────────────
# A cell of this board is a custom view whose field layout answers every touch
# event it is given: SudokuFieldLayout's OnTouchListener calls
# GameController.selectCell(normal) on the DOWN and on the UP alike. Android
# sends that listener one event per tap — the ACTION_DOWN — because the cell's
# listener answers false and the view's onTouchEvent answers false too, so the
# cell never becomes the gesture's touch target and the UP goes to the parents
# that did handle the DOWN. A dispatcher that hit-tests each event by position
# instead, as this runtime did, delivers the UP to the cell as well: selectCell
# runs twice, the second call finds the cell already selected and deselects it,
# and no cell of the board can stay selected. The whole game then reads "no
# cell selected": the hint button toasts that a valid field must be selected,
# the delete and undo buttons do nothing, and pressing a key only chooses a
# value instead of filling the cell the player tapped.
#
# This check plays that turn and pins what a player sees at the end of it: the
# cell the press selected is painted in the app's own selected colour and
# carries the number the key press wrote into it, and the hint button no longer
# answers that no field is selected. docs/ANDROID.md (round nineteen) has the
# root cause this check went red on. The hint button now reaches the app's own
# confirmation dialog (round twenty, section 4h), which dims the screen behind
# it, so this turn presses that dialog's cancel button at 25 s: the frame the
# run ends on is the board again, which is what the pixel checks below read.
echo "== the real Sudoku APK: a press selects its cell =="
if [ -f "$SUDOKU" ]; then
    SUD2STAGE="$WORK/sudoku-select-stage"
    mkdir -p "$SUD2STAGE"
    rm -rf "$WORK/sudoku-select-data"
    cp "$SUDOKU" "$SUD2STAGE/game.apk"
    python3 "$HERE/manual/sudoku-prefs.py" "$WORK/sudoku-select-data" >"$WORK/sudoku-select-prefs.log" 2>&1 ||
        echo "note: could not write the app's preferences ($WORK/sudoku-select-prefs.log); the run uses its defaults"
    rm -f "$WORK/sudoku-select.ppm"
    run_to "$WORK/sudoku-select.log" env ANDROIDPAK_APK="$SUD2STAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUD2STAGE" ANDROIDPAK_DATA="$WORK/sudoku-select-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=30 \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_TAP4_CLASS="SudokuCellView" ANDROIDPAK_TAP4_NTH=0 ANDROIDPAK_TAP4_MS=19000 \
        ANDROIDPAK_TAP3_TEXT="4" ANDROIDPAK_TAP3_MS=21000 \
        ANDROIDPAK_TAP5_CLASS="SudokuSpecialButton" ANDROIDPAK_TAP5_NTH=2 ANDROIDPAK_TAP5_MS=23000 \
        ANDROIDPAK_TAP6_CLASS="AlertDialogButton" ANDROIDPAK_TAP6_NTH=1 ANDROIDPAK_TAP6_MS=25000 \
        ANDROIDPAK_DUMP_LAST="$WORK/sudoku-select.ppm" $TO "$LOADER"
    expect_rc "the Sudoku APK plays a turn to the end" 0
    expect "the board's own empty cell is pressed" "$WORK/sudoku-select.log" \
        "input: pressing the view of class \"SudokuCellView\" #0 at (266,80), its 112x112 rectangle"
    expect "the keypad's own 4 key is pressed" "$WORK/sudoku-select.log" \
        "input: pressing the view the app labels \"4\" at (1161,136), its 186x224 rectangle"
    expect "the game screen's own hint button is pressed" "$WORK/sudoku-select.log" \
        "input: pressing the view of class \"SudokuSpecialButton\" #2 at (117,359), its 186x134 rectangle"
    # The hint button's own answer to a tap: with no cell selected the app
    # toasts "select a valid field and press the hint button to see the
    # solution" (hint_usage) instead of asking for its hint confirmation.
    expect_not "the hint button no longer answers that no field is selected" "$WORK/sudoku-select.log" \
        "有効なフィールドを選択して"
    if [ -f "$WORK/sudoku-select.ppm" ]; then
        # The cell the press selected, at the rectangle the field layout gave
        # it: board [210,24 672x672], 112 px a cell, so row 0 column 0 is
        # [210,24 112x112]. An unselected empty cell is white with its 3 px
        # inset; the app paints a selected one in its own selected colour and
        # draws the number the key press put there with Canvas.drawText.
        run_to "$WORK/sudoku-select-cell.log" "$PPMBIN" "$WORK/sudoku-select.ppm" --rect 210,24,112,112
        expect_rc "the captured game-screen frame is a readable PPM" 0
        SUDSELBG=$(sed -n 's/^colour 00ff00 //p' "$WORK/sudoku-select-cell.log" | head -1)
        SUDSELINK=$(sed -n 's/^colour 000000 //p' "$WORK/sudoku-select-cell.log" | head -1)
        if [ -n "$SUDSELBG" ] && [ "$SUDSELBG" -ge 5000 ] &&
            [ -n "$SUDSELINK" ] && [ "$SUDSELINK" -ge 800 ]; then
            pass "the cell the press selected is the app's own: $SUDSELBG px of its selected colour and $SUDSELINK px of the digit the key press wrote, inside the cell's own 112x112 rectangle"
        else
            fail "the board never selected the cell it was pressed on: ${SUDSELBG:-0} px of the app's selected colour and ${SUDSELINK:-0} px of text inside the cell's 112x112 rectangle (an unselected empty cell is white, so a press that selected it is what puts a colour there), see $WORK/sudoku-select-cell.log and $WORK/sudoku-select.log"
        fi
    else
        fail "the run captured no frame ($WORK/sudoku-select.ppm is missing)"
    fi
    # The reference lifetime (docs/ANDROID.md round twenty-one): every object
    # an interpreted call or field read receives is held once by the runtime and
    # released at the drawn frame's end, so a run holds a bounded number of
    # them. Before that, each call added a JNI local to a frame that never
    # ended: this same launch held 12,000,000+ locals and the growth was linear
    # in run time. The peak and the released total are printed at exit; the
    # peak is a frame's worth of references (under a million even on a busy
    # screen), and the released total is many times the peak, which is what
    # says the draining happens frame after frame rather than once at exit.
    expect "the run releases the interpreter's references at frame boundaries" "$WORK/sudoku-select.log" \
        "interpreter references peaked at "
    expect_not "no thread runs away with JNI local references" "$WORK/sudoku-select.log" \
        "a thread holds "
    # Round twenty-four's end state, and the reason it is asserted here: the
    # 30 s turn of the real app now asks for nothing the runtime does not have.
    # A member that regresses puts its name back in this list and fails this
    # pair of expectations — the count line and the list header both say zero.
    expect "the real app's own 30 s turn leaves no unimplemented member" "$WORK/sudoku-select.log" \
        "report: 0 unknown classes, 0 APK classes without implementation, 0 unimplemented members (0 called)"
    expect_not "and prints no unimplemented-member list at all" "$WORK/sudoku-select.log" \
        "report: unimplemented members"
    expect_not "and logs no exception" "$WORK/sudoku-select.log" \
        "exception in a Java activity"
    SUDPEAK=$(sed -n 's/.*interpreter references peaked at \([0-9][0-9]*\) .*/\1/p' "$WORK/sudoku-select.log" | tail -1)
    SUDRELEASED=$(sed -n 's/.*frame boundaries (\([0-9][0-9]*\) released in all).*/\1/p' "$WORK/sudoku-select.log" | tail -1)
    if [ -n "$SUDPEAK" ] && [ "$SUDPEAK" -lt 1000000 ] &&
        [ -n "$SUDRELEASED" ] && [ "$SUDRELEASED" -gt $((SUDPEAK * 5)) ]; then
        pass "the interpreter's references are bounded and drained: peak $SUDPEAK at once, $SUDRELEASED released over the run"
    else
        fail "the interpreter's references are not bounded and drained: peak ${SUDPEAK:-missing} at once, ${SUDRELEASED:-missing} released (before the fix this launch held 12,000,000+ JNI locals and grew linearly), see $WORK/sudoku-select.log"
    fi
else
    fail "REFUSED: the Sudoku APK fixture is missing at $SUDOKU — download it with: curl -fsSL -o $SUDOKU https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk (or point ANDROIDRT_SUDOKU_APK at an APK) and run the suite again; this check never passes without it"
fi

# ── 4h. the Sudoku hint dialog: a DialogFragment the app shows ───────
# A dialogue the app builds itself — `class HintConfirmationDialog extends
# DialogFragment` with its own `onAttach` and `onCreateDialog` — is the shape
# every Android 13-era app uses for a confirmation. Three pieces of the runtime
# had to answer for it (docs/ANDROID.md round twenty): `android/app/Fragment`
# had no constructor, so the app's field initialisers never ran; the runtime
# created a *second*, unconstructed fragment for `show()` instead of driving
# the one the app made; and a dialog button called
# `onClick(DialogInterface)` instead of Android's
# `onClick(DialogInterface, int)`, so confirming did nothing but close the
# window. This check plays the turn again, presses the hint button and then the
# dialog's own confirm button, and pins what a player sees and what the app
# runs.
echo "== the real Sudoku APK: the hint dialog is shown and answered =="
if [ -f "$SUDOKU" ]; then
    SUD3STAGE="$WORK/sudoku-dialog-stage"
    mkdir -p "$SUD3STAGE"
    rm -rf "$WORK/sudoku-dialog-data"
    cp "$SUDOKU" "$SUD3STAGE/game.apk"
    python3 "$HERE/manual/sudoku-prefs.py" "$WORK/sudoku-dialog-data" >"$WORK/sudoku-dialog-prefs.log" 2>&1 ||
        echo "note: could not write the app's preferences ($WORK/sudoku-dialog-prefs.log); the run uses its defaults"
    run_to "$WORK/sudoku-dialog.log" env ANDROIDPAK_APK="$SUD3STAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUD3STAGE" ANDROIDPAK_DATA="$WORK/sudoku-dialog-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=29 ANDROIDPAK_TRACE=onHintDialogPositiveClick \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_TAP4_CLASS="SudokuCellView" ANDROIDPAK_TAP4_NTH=0 ANDROIDPAK_TAP4_MS=19000 \
        ANDROIDPAK_TAP3_TEXT="4" ANDROIDPAK_TAP3_MS=21000 \
        ANDROIDPAK_TAP5_CLASS="SudokuSpecialButton" ANDROIDPAK_TAP5_NTH=2 ANDROIDPAK_TAP5_MS=23000 \
        ANDROIDPAK_TAP6_CLASS="AlertDialogButton" ANDROIDPAK_TAP6_NTH=0 ANDROIDPAK_TAP6_MS=25000 \
        $TO "$LOADER"
    expect_rc "the Sudoku APK shows its hint dialog" 0
    expect "the fragment's own onCreateDialog builds a window" "$WORK/sudoku-dialog.log" \
        "dialog window was shown and is drawn over the activity"
    # The message is the app's own resource: its Japanese hint_confirmation
    # string reaches the window, so the dialog is the app's and not a placeholder.
    expect "the dialog carries the app's own message" "$WORK/sudoku-dialog.log" \
        "このヒントを使用してもよろしいですか"
    expect "the dialog's own confirm button is pressed" "$WORK/sudoku-dialog.log" \
        "input: pressing the view of class \"AlertDialogButton\" #0 at (220,452), its 120x40 rectangle"
    expect "the confirm press runs the app's own handler" "$WORK/sudoku-dialog.log" \
        "GameActivity.onHintDialogPositiveClick()V"
    expect "the dialog window is dismissed" "$WORK/sudoku-dialog.log" \
        "lifecycle: the dialog window was dismissed"
    expect_not "the fragment's own onAttach no longer throws" "$WORK/sudoku-dialog.log" \
        "add on a null receiver"
    expect_not "the dialog is never refused as an unknown class" "$WORK/sudoku-dialog.log" \
        "android/app/DialogFragment is unknown"
else
    fail "REFUSED: the Sudoku APK fixture is missing at $SUDOKU — download it with: curl -fsSL -o $SUDOKU https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk (or point ANDROIDRT_SUDOKU_APK at an APK) and run the suite again; this check never passes without it"
fi

# ── 4i. the Sudoku game screen: Back finishes it ───────────────────────
# Android's window turns KEYCODE_BACK into Activity.onBackPressed(): the app's
# own override runs first (GameActivity is an androidx ComponentActivity, so
# its override reaches androidx's OnBackPressedDispatcher), and the framework's
# default finishes the screen. The runtime used to give BACK to onKeyDown only
# and answer onBackPressed() with a no-op, so the control the README documents
# as "B to Back" did nothing in a Java app and the screen stayed open. The run
# below has no seconds bound (ANDROIDPAK_JAVA_SECONDS=0): exit 0 is reachable
# only when the Back press finishes the screen by itself. The trace names the
# app's own method, so the check shows the app's code ran, not a runtime
# shortcut. The same chain is then driven from a pad's B (what a controller
# sends) and from Back while the hint dialog is up, and the teardown's
# Activity.isDestroyed() answers are pinned on the way out. docs/ANDROID.md
# round twenty-nine has the measured chain.
echo "== the real Sudoku APK: Back finishes the game screen =="
if [ -f "$SUDOKU" ]; then
    SUD5STAGE="$WORK/sudoku-back-stage"
    mkdir -p "$SUD5STAGE"
    rm -rf "$WORK/sudoku-back-data"
    cp "$SUDOKU" "$SUD5STAGE/game.apk"
    python3 "$HERE/manual/sudoku-prefs.py" "$WORK/sudoku-back-data" >"$WORK/sudoku-back-prefs.log" 2>&1 ||
        echo "note: could not write the app's preferences ($WORK/sudoku-back-prefs.log); the run uses its defaults"
    run_to "$WORK/sudoku-back.log" env ANDROIDPAK_APK="$SUD5STAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUD5STAGE" ANDROIDPAK_DATA="$WORK/sudoku-back-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=0 ANDROIDPAK_TRACE=onBackPressed \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_KEY_BACK_MS=18000 $TO "$LOADER"
    expect_rc "the Back press ends the game screen instead of running on" 0
    expect "the game screen is up before Back is pressed" "$WORK/sudoku-back.log" \
        "lifecycle: org/secuso/privacyfriendlysudoku/ui/GameActivity set its content view"
    expect "a Back press is injected through the input queue" "$WORK/sudoku-back.log" \
        "input: pressing Back (KEYCODE_BACK) at "
    expect "the Back key reaches the activity's own onBackPressed" "$WORK/sudoku-back.log" \
        "input: Back reaches Activity.onBackPressed()"
    expect "the app's own onBackPressed runs" "$WORK/sudoku-back.log" \
        "call org/secuso/privacyfriendlysudoku/ui/GameActivity.onBackPressed()V"
    expect "androidx's own dispatcher runs inside it" "$WORK/sudoku-back.log" \
        "call androidx/activity/OnBackPressedDispatcher.onBackPressed()V"
    expect "the framework default finishes the screen" "$WORK/sudoku-back.log" \
        "Activity.onBackPressed(): the framework default, so the screen finishes"
    expect "the activity is destroyed after its own finish" "$WORK/sudoku-back.log" \
        "org/secuso/privacyfriendlysudoku/ui/GameActivity.onDestroy()V is declared by androidx/appcompat/app/AppCompatActivity (with code)"
    expect "the run ends by itself" "$WORK/sudoku-back.log" \
        "lifecycle: done, exit status 0"
    # Android acts on the DOWN and consumes the UP as part of the same press.
    # The first version of this path ran the whole chain on each half, which
    # finished the screen twice; one reaching line is what says it is one press.
    expect_count "one Back press reaches onBackPressed once, not once per half" "$WORK/sudoku-back.log" 1 \
        "input: Back reaches Activity.onBackPressed()"

    # The pad a player holds presses B, and the native gamepad map sends that as
    # KEYCODE_BUTTON_B (the keyboard map and the Penguin preset send
    # KEYCODE_BACK). The window turns the gamepad's B into the same Back key, so
    # this run injects what a controller sends and expects the app's own back
    # chain to run and finish the screen by itself. No seconds bound: exit 0 is
    # only reachable when the press finishes the screen.
    run_to "$WORK/sudoku-pad-b.log" env ANDROIDPAK_APK="$SUD5STAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUD5STAGE" ANDROIDPAK_DATA="$WORK/sudoku-back-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=0 ANDROIDPAK_TRACE=onBackPressed \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_KEY_PAD_B_MS=18000 $TO "$LOADER"
    expect_rc "a pad B press ends the game screen instead of running on" 0
    expect "the game screen is up before the pad's B is pressed" "$WORK/sudoku-pad-b.log" \
        "lifecycle: org/secuso/privacyfriendlysudoku/ui/GameActivity set its content view"
    expect "the pad's B is injected through the input queue" "$WORK/sudoku-pad-b.log" \
        "input: pressing the pad's B (KEYCODE_BUTTON_B) at "
    expect "the gamepad's B becomes Android's Back" "$WORK/sudoku-pad-b.log" \
        "input: the pad's B is Android's Back (KEYCODE_BUTTON_B -> KEYCODE_BACK)"
    expect "the pad's B reaches the activity's own onBackPressed" "$WORK/sudoku-pad-b.log" \
        "input: Back reaches Activity.onBackPressed()"
    expect "the app's own onBackPressed runs for the pad's B" "$WORK/sudoku-pad-b.log" \
        "call org/secuso/privacyfriendlysudoku/ui/GameActivity.onBackPressed()V"
    expect "androidx's own dispatcher runs for the pad's B" "$WORK/sudoku-pad-b.log" \
        "call androidx/activity/OnBackPressedDispatcher.onBackPressed()V"
    expect "the framework default finishes the screen for the pad's B" "$WORK/sudoku-pad-b.log" \
        "Activity.onBackPressed(): the framework default, so the screen finishes"
    expect "the activity is destroyed after the pad's B" "$WORK/sudoku-pad-b.log" \
        "org/secuso/privacyfriendlysudoku/ui/GameActivity.onDestroy()V is declared by androidx/appcompat/app/AppCompatActivity (with code)"
    expect "the run ends by itself after the pad's B" "$WORK/sudoku-pad-b.log" \
        "lifecycle: done, exit status 0"
    expect_count "one pad B press finishes the screen once, not once per half" "$WORK/sudoku-pad-b.log" 1 \
        "input: Back reaches Activity.onBackPressed()"
    # Android's Activity.performDestroy() sets mDestroyed before onDestroy runs,
    # so isDestroyed() is false while the screen is alive and true from the
    # destroy on — the answer is read back through the runtime's own method, so
    # this is the value the app's code would get.
    expect "isDestroyed() answers false before onDestroy" "$WORK/sudoku-pad-b.log" \
        "lifecycle: Activity.isDestroyed() answers false before onDestroy"
    expect "isDestroyed() answers true after onDestroy" "$WORK/sudoku-pad-b.log" \
        "lifecycle: Activity.isDestroyed() answers true after onDestroy"

    # A dialog still owns Back: with the app's hint confirmation up, the pad's B
    # is the key that arrives, and the dialog dismisses it without the activity's
    # own handler ever seeing it. This is the request's exact intersection — a
    # controller's B and a dialog window — driven through the same gamepad event
    # a physical pad sends.
    rm -rf "$WORK/sudoku-dialog-back-data"
    python3 "$HERE/manual/sudoku-prefs.py" "$WORK/sudoku-dialog-back-data" >"$WORK/sudoku-dialog-back-prefs.log" 2>&1 ||
        echo "note: could not write the app's preferences ($WORK/sudoku-dialog-back-prefs.log); the run uses its defaults"
    run_to "$WORK/sudoku-dialog-back.log" env ANDROIDPAK_APK="$SUD5STAGE/game.apk" \
        ANDROIDPAK_STAGED="$SUD5STAGE" ANDROIDPAK_DATA="$WORK/sudoku-dialog-back-data" \
        ANDROIDPAK_RANDOM_SEED=2 \
        ANDROIDPAK_JAVA_SECONDS=29 \
        ANDROIDPAK_TAP_TEXT="Skip" ANDROIDPAK_TAP_MS=2500 \
        ANDROIDPAK_TAP2_TEXT="新しいゲーム" ANDROIDPAK_TAP2_MS=15000 \
        ANDROIDPAK_TAP4_CLASS="SudokuCellView" ANDROIDPAK_TAP4_NTH=0 ANDROIDPAK_TAP4_MS=20000 \
        ANDROIDPAK_TAP3_TEXT="4" ANDROIDPAK_TAP3_MS=21500 \
        ANDROIDPAK_TAP5_CLASS="SudokuSpecialButton" ANDROIDPAK_TAP5_NTH=2 ANDROIDPAK_TAP5_MS=23000 \
        ANDROIDPAK_KEY_PAD_B_MS=25000 $TO "$LOADER"
    expect_rc "the dialog pad-B run reaches its bound" 0
    expect "the hint dialog is up before the pad's B is pressed" "$WORK/sudoku-dialog-back.log" \
        "a dialog window was shown and is drawn over the activity"
    expect "the pad's B reaches the dialog as Android's Back" "$WORK/sudoku-dialog-back.log" \
        "input: the pad's B is Android's Back (KEYCODE_BUTTON_B -> KEYCODE_BACK)"
    expect "the dialog takes the pad's B, not the activity" "$WORK/sudoku-dialog-back.log" \
        "input: Back dismissed the dialog window"
    expect "the dialog window is dismissed" "$WORK/sudoku-dialog-back.log" \
        "lifecycle: the dialog window was dismissed"
    expect_not "the pad's B on the dialog never reaches the activity's handler" "$WORK/sudoku-dialog-back.log" \
        "input: Back reaches Activity.onBackPressed()"
else
    fail "REFUSED: the Sudoku APK fixture is missing at $SUDOKU — download it with: curl -fsSL -o $SUDOKU https://f-droid.org/repo/org.secuso.privacyfriendlysudoku_101.apk (or point ANDROIDRT_SUDOKU_APK at an APK) and run the suite again; this check never passes without it"
fi

# ── 5. NDK-shaped games ───────────────────────────────────────────────
echo "== NDK-shaped games (versioned stub libc.so etc.) =="
GFL="-O1 -g -fPIC -fno-builtin -U_FORTIFY_SOURCE -D_FORTIFY_SOURCE=0 $WARN"
for f in fake_bionic_dep fake_bionic fake_glue fake_egl fake_vulkangame; do
    $CC $GFL -I"$SRC" -c "$HERE/$f.c" -o "$WORK/$f.o"
done
# the same EGL game with a GLES import (glGetString), for the GLES binding
$CC $GFL -DEGLTEST_GLES -c "$HERE/fake_egl.c" -o "$WORK/fake_egl_gles.o"
sh "$HERE/mkstubs.sh" "$WORK/stubs" "$WORK/fake_bionic_dep.o" "$WORK/fake_bionic.o" "$WORK/fake_glue.o" "$WORK/fake_egl.o" \
    "$WORK/fake_egl_gles.o" "$WORK/fake_vulkangame.o"
NDKLINK="-shared -nostdlib -L$WORK/stubs -L$LIBDIR -Wl,--no-as-needed -Wl,--no-undefined"
RELR=""
if $CC $NDKLINK -Wl,-z,pack-relative-relocs "$WORK/fake_bionic_dep.o" -lc -o "$WORK/relr-probe.so" 2>/dev/null &&
    readelf -d "$WORK/relr-probe.so" 2>/dev/null | grep -q RELR; then
    RELR="-Wl,-z,pack-relative-relocs"
fi
$CC $NDKLINK $RELR "$WORK/fake_bionic_dep.o" -lc -Wl,-soname,libfake_dep.so -o "$LIBDIR/libfake_dep.so"
$CC $NDKLINK "$WORK/fake_bionic.o" -lfake_dep -lc -lm -ldl -llog -landroid -Wl,-soname,libfake_bionic.so \
    -o "$LIBDIR/libfake_bionic.so"
$CC $NDKLINK "$WORK/fake_glue.o" -lc -llog -landroid -Wl,-soname,libfake_glue.so -o "$LIBDIR/libfake_glue.so"
$CC $NDKLINK "$WORK/fake_egl.o" -lEGL -lc -llog -landroid -Wl,-soname,libfake_egl.so -o "$LIBDIR/libfake_egl.so"
$CC $NDKLINK "$WORK/fake_egl_gles.o" -lEGL -lGLESv2 -lc -llog -landroid -Wl,-soname,libfake_eglgles.so \
    -o "$LIBDIR/libfake_eglgles.so"
$CC $NDKLINK "$WORK/fake_vulkangame.o" -lvulkan -lc -llog -landroid -Wl,-soname,libfakevulkangame.so \
    -o "$LIBDIR/libfakevulkangame.so"
[ -n "$RELR" ] && pass "dependency linked with DT_RELR" || skip "linker without -z pack-relative-relocs"
if readelf -d "$LIBDIR/libfake_bionic.so" | grep -q 'Shared library: \[libc.so\]' &&
    readelf --dyn-syms -W "$LIBDIR/libfake_bionic.so" | grep -q 'pthread_mutex_lock@LIBC'; then
    pass "fake game is NDK-shaped (DT_NEEDED libc.so, imports versioned @LIBC)"
else
    fail "fake game is NDK-shaped"
fi

run_to "$WORK/scan.log" "$LOADER" --scan "$LIBDIR/libfake_bionic.so"
expect_rc "--scan exits 2 when symbols are missing" 2
expect "--scan lists the missing function" "$WORK/scan.log" "undefined symbol: apak_test_missing_function (func, needed by libfake_bionic.so, from libc.so@LIBC)"
expect "--scan lists the missing data" "$WORK/scan.log" "undefined symbol: apak_test_missing_data (data"
expect_not "--scan ignores weak undefined imports" "$WORK/scan.log" "apak_test_weak_missing"

run_to "$WORK/bionic.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_bionic.so ANDROIDRT_SMOKE_FRAMES=200 $TO "$LOADER"
expect_rc "NDK-shaped game runs to a clean exit" 0
expect "bionic compat suite" "$WORK/bionic.log" "[bionic-test] all checks passed"
expect "the JNI layer logs what the game asked Java for" "$WORK/bionic.log" "[androidrt][jni] FindClass (\"android/os/SmokeNoSuchClass\") -> null"
if grep -q '\[bionic-test\] FAIL' "$WORK/bionic.log"; then grep '\[bionic-test\] FAIL' "$WORK/bionic.log"; fi

# An explicit policy is the user's (the Vulkan block only defaults an unset
# one to zero), so ask for trap by name: a host that has libvulkan would
# otherwise switch this run to zero, which is the point of A2.
run_to "$WORK/trap.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_bionic.so FAKE_CALL_MISSING=1 \
    ANDROIDPAK_MISSING=trap $TO "$LOADER"
if [ "$RC" -ne 0 ]; then pass "a called missing function stops the game"; else fail "a called missing function stops the game"; fi
expect "the trap names the function" "$WORK/trap.log" "trap: libfake_bionic.so called unimplemented apak_test_missing_function"

run_to "$WORK/zero.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_bionic.so FAKE_CALL_MISSING=1 \
    ANDROIDPAK_MISSING=zero ANDROIDRT_SMOKE_FRAMES=200 $TO "$LOADER"
expect_rc "ANDROIDPAK_MISSING=zero keeps going" 0
expect "zero policy logs once" "$WORK/zero.log" "returning 0 (ANDROIDPAK_MISSING=zero)"

run_to "$WORK/strict.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_bionic.so ANDROIDPAK_MISSING=strict $TO "$LOADER"
expect_rc "ANDROIDPAK_MISSING=strict refuses to start" 2
expect "strict names the reason" "$WORK/strict.log" "refusing to start"

# ── 5b. Vulkan: host loader binding and the missing-symbol policy ─────
# The host half of PLAN_2026-12-30.md's Part A. fake_vulkan.c is a host
# libvulkan.so.1 with recognizable handles; fake_vulkangame.c is an
# NDK-shaped game that imports it through stub libvulkan.so, so the runner's
# own loader has to bind the imports to the handle apak_vulkanPrepare opened.
# The absent-import case is the one that caught a real ordering bug: the
# runner set ANDROIDPAK_MISSING=zero after apak_ldConfigure had already copied
# the policy, so the log said zero while every missing Vulkan import trapped.
# A failed ANDROIDPAK_VULKAN_LIB is final (it parks libvulkan.so as
# unavailable), so the game run below cannot silently pick up the test host's
# own loader, and the probe's failure states are exercised with the fake's
# FAKE_VK_* switches: a no-ICD loader, a NULL instance, failed enumeration, zero
# devices and a stub without vkCreateInstance each get an honest verdict.
echo "== Vulkan: host libvulkan binding and missing-symbol policy =="
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden "$HERE/fake_vulkan.c" \
    -o "$WORK/libfakevulkan.so" -Wl,-soname,libvulkan.so.1
FAKEVK="ANDROIDPAK_VULKAN_LIB=$WORK/libfakevulkan.so"
run_to "$WORK/vulkan.log" env "$FAKEVK" ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a Vulkan-importing game runs" 0
expect "the runner binds the host libvulkan" "$WORK/vulkan.log" \
    "[androidrt][vulkan] host libvulkan.so bound — $WORK/libfakevulkan.so (ANDROIDPAK_VULKAN_LIB)"
expect "Vulkan switches the missing-symbol policy to zero" "$WORK/vulkan.log" \
    "ANDROIDPAK_MISSING=zero (Vulkan: unknown symbols return 0/NULL)"
expect "the game's vkCreateInstance import reached the host" "$WORK/vulkan.log" "[fakevulkan] vkCreateInstance"
expect "the game's vkGetInstanceProcAddr(vkCreateDevice) reached the host" "$WORK/vulkan.log" \
    "[fakevulkan] vkGetInstanceProcAddr vkCreateDevice -> resolved"
expect "an unknown extension function is unavailable, not a trap" "$WORK/vulkan.log" \
    "[fakevulkan] vkGetInstanceProcAddr vkFakeExtensionFunction -> unavailable"
expect "the game checked the host's handles" "$WORK/vulkan.log" "[vulkan-game] all checks passed"
expect "the absent import is still named by the loader" "$WORK/vulkan.log" \
    "undefined symbol: vkAbsentVulkanFunction"
expect_not "no core Vulkan import stays undefined" "$WORK/vulkan.log" "undefined symbol: vkCreateInstance"
run_to "$WORK/vulkan-missing.log" env "$FAKEVK" FAKE_VK_CALL_MISSING=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a Vulkan game survives an absent Vulkan import" 0
expect "the absent import answers 0 under the zero policy" "$WORK/vulkan-missing.log" \
    "returning 0 (ANDROIDPAK_MISSING=zero)"
expect "the game continued past the absent import" "$WORK/vulkan-missing.log" \
    "an absent Vulkan import was called and returned (zero policy)"
# The scan path (used before a run) resolves the virtual libvulkan.so the same
# way: point libvulkan.so.1 at the fake loader so the result does not depend on
# whether the test host happens to have Vulkan installed.
mkdir -p "$WORK/vkscan"
ln -sf "$WORK/libfakevulkan.so" "$WORK/vkscan/libvulkan.so.1"
run_to "$WORK/vulkan-scan.log" env LD_LIBRARY_PATH="$WORK/vkscan" "$LOADER" --scan "$STAGED/lib/arm64-v8a/libfakevulkangame.so"
expect_rc "the scan of a Vulkan game's library finishes" 2
expect "the scan binds every core Vulkan import through the host loader" "$WORK/vulkan-scan.log" \
    "bound 13 imports: 1 compat, 0 bundled, 0 fallback, 11 host, 0 weak-null"
expect "the scan names only the deliberately absent import" "$WORK/vulkan-scan.log" \
    "undefined symbol: vkAbsentVulkanFunction"
expect_not "the scan leaves no core Vulkan import undefined" "$WORK/vulkan-scan.log" "undefined symbol: vkCreateInstance"
# A scan must ask the same loader a run would: ANDROIDPAK_VULKAN_LIB names the
# staged loader on device, and a failed override must not quietly resolve
# through the host's default libvulkan.so.1 (which this suite host has).
run_to "$WORK/vulkan-scan-override.log" env ANDROIDPAK_VULKAN_LIB="$WORK/libfakevulkan.so" \
    "$LOADER" --scan "$STAGED/lib/arm64-v8a/libfakevulkangame.so"
expect_rc "the scan with an ANDROIDPAK_VULKAN_LIB override finishes" 2
expect "the scan binds through the named loader" "$WORK/vulkan-scan-override.log" \
    "bound 13 imports: 1 compat, 0 bundled, 0 fallback, 11 host, 0 weak-null"
expect_not "the override scan misses no Vulkan library" "$WORK/vulkan-scan-override.log" \
    "missing library: libvulkan.so"
run_to "$WORK/vulkan-scan-badoverride.log" env ANDROIDPAK_VULKAN_LIB=/nonexistent/libvulkan.so.1 \
    "$LOADER" --scan "$STAGED/lib/arm64-v8a/libfakevulkangame.so"
expect_rc "the scan with a failed override finishes" 2
expect "the scan parks the failed override's virtual loader" "$WORK/vulkan-scan-badoverride.log" \
    "missing library: libvulkan.so"
expect "the failed-override scan names the unresolved imports" "$WORK/vulkan-scan-badoverride.log" \
    "undefined symbol: vkCreateInstance"
# The probe is the device measurement tool: it must ask the same loader the
# real question — create an instance, count physical devices — not just check
# that the file exists.
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$SRC/vulkan_probe.c" "$SRC/eglpath.c" "$SRC/dlport.c" "$SRC/device.c" \
    -o "$WORK/vulkan_probe" -ldl
run_to "$WORK/vulkan_probe_fake.log" env "$FAKEVK" "$WORK/vulkan_probe"
expect_rc "vulkan probe asks the fake loader" 0
expect "the probe names the ANDROIDPAK_VULKAN_LIB override" "$WORK/vulkan_probe_fake.log" \
    "libvulkan: $WORK/libfakevulkan.so (ANDROIDPAK_VULKAN_LIB)"
expect "the probe reads the loader's API version" "$WORK/vulkan_probe_fake.log" "loader API version: 1.3.280"
expect "the probe creates an instance" "$WORK/vulkan_probe_fake.log" "vkCreateInstance: VK_SUCCESS"
expect "the probe counts physical devices" "$WORK/vulkan_probe_fake.log" "physical devices: 1"
expect "the probe's verdict says an instance came up" "$WORK/vulkan_probe_fake.log" \
    "Vulkan instance created; physical devices: 1."
# EGL is two questions: the client extension string (whether eglCreateImageKHR
# exists) and the initialized display's string (which image targets it has).
# Match whole tokens: EGL_KHR_image_base is not EGL_KHR_image, and
# EGL_EXT_image_dma_buf_import_extra is not EGL_EXT_image_dma_buf_import. The
# verdict is two-sided: EGL importing a dma-buf only helps if the Vulkan device
# can export one (VK_EXT_external_memory_dma_buf + VK_KHR_external_memory_fd).
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" -fPIC -shared "$HERE/mock_gpu.c" -o "$WORK/libmockgpu.so"
run_to "$WORK/vulkan_probe_egl.log" env "$FAKEVK" FAKE_VK_EXTERNAL_MEMORY=1 \
    ANDROIDPAK_EGL_LIB="$WORK/libmockgpu.so" \
    MOCKGPU_EGL_CLIENT_EXTS="EGL_EXT_platform_base EGL_KHR_image" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_KHR_image_base EGL_EXT_image_dma_buf_import EGL_KHR_gl_colorspace" \
    "$WORK/vulkan_probe"
expect_rc "the probe measures the mock EGL" 0
expect "the probe names the EGL it measured" "$WORK/vulkan_probe_egl.log" "EGL: $WORK/libmockgpu.so"
expect "the probe prints the client extensions" "$WORK/vulkan_probe_egl.log" \
    "EGL client extensions (EGL_NO_DISPLAY):"
expect "the client list is the library's" "$WORK/vulkan_probe_egl.log" \
    "EGL_EXT_platform_base EGL_KHR_image"
expect "the probe prints the display extensions separately" "$WORK/vulkan_probe_egl.log" \
    "EGL display extensions (initialized display):"
expect "the display list is the display's" "$WORK/vulkan_probe_egl.log" \
    "EGL_KHR_image_base EGL_EXT_image_dma_buf_import EGL_KHR_gl_colorspace"
expect "client EGL_KHR_image is present" "$WORK/vulkan_probe_egl.log" "EGL_KHR_image (client): yes"
expect "the device advertises the dma-buf export extensions" "$WORK/vulkan_probe_egl.log" \
    "device external memory: VK_KHR_external_memory, VK_KHR_external_memory_fd, VK_EXT_external_memory_dma_buf"
expect "the dma-buf bridge is feasible on both sides" "$WORK/vulkan_probe_egl.log" \
    "EGLImage bridge feasible: dma-buf import path"
expect_count "the client list is read once" "$WORK/vulkan_probe_egl.log" 1 \
    "EGL client extensions (EGL_NO_DISPLAY):"
expect_count "the display list is read once" "$WORK/vulkan_probe_egl.log" 1 \
    "EGL display extensions (initialized display):"
# The same EGL without a Vulkan export path is not a bridge: an EGL-only answer
# must not be sold as feasible.
run_to "$WORK/vulkan_probe_egl_eglonly.log" env "$FAKEVK" ANDROIDPAK_EGL_LIB="$WORK/libmockgpu.so" \
    MOCKGPU_EGL_CLIENT_EXTS="EGL_EXT_platform_base EGL_KHR_image" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_KHR_image_base EGL_EXT_image_dma_buf_import" \
    "$WORK/vulkan_probe"
expect_rc "the probe measures an EGL with no Vulkan export path" 0
expect "the device reports no export extensions" "$WORK/vulkan_probe_egl_eglonly.log" \
    "device external memory: none of the export extensions"
expect "the EGL-only path is refused" "$WORK/vulkan_probe_egl_eglonly.log" \
    "EGL can import a dma-buf, but the Vulkan"
expect_not "the EGL-only path is not called feasible" "$WORK/vulkan_probe_egl_eglonly.log" \
    "EGLImage bridge feasible"
# An EGL 1.4 that cannot answer the client-extension query is still usable when
# the create function resolves and the display has the target: the client token
# is informative, not the test.
run_to "$WORK/vulkan_probe_egl_noquery.log" env "$FAKEVK" FAKE_VK_EXTERNAL_MEMORY=1 \
    ANDROIDPAK_EGL_LIB="$WORK/libmockgpu.so" MOCKGPU_EGL_CLIENT_EXTS="" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_KHR_image_base EGL_EXT_image_dma_buf_import" \
    "$WORK/vulkan_probe"
expect_rc "the probe measures an EGL without a client query" 0
expect "an unqueryable client list is said to be unknown" "$WORK/vulkan_probe_egl_noquery.log" \
    "(not queryable — EGL 1.4 without EGL_EXT_client_extensions)"
expect "the client token is unknown, not a false no" "$WORK/vulkan_probe_egl_noquery.log" \
    "EGL_KHR_image (client): unknown"
expect "the function and display still make the dma-buf path feasible" "$WORK/vulkan_probe_egl_noquery.log" \
    "EGLImage bridge feasible: dma-buf import path"
# A client string without EGL_KHR_image is not a barrier when eglCreateImageKHR
# resolves (Mesa's client string has no such token and still supports images).
run_to "$WORK/vulkan_probe_egl_notoken.log" env "$FAKEVK" FAKE_VK_EXTERNAL_MEMORY=1 \
    ANDROIDPAK_EGL_LIB="$WORK/libmockgpu.so" MOCKGPU_EGL_CLIENT_EXTS="EGL_EXT_platform_base" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_KHR_image_base EGL_EXT_image_dma_buf_import" \
    "$WORK/vulkan_probe"
expect_rc "the probe measures a client string without the token" 0
expect "the client token is reported absent" "$WORK/vulkan_probe_egl_notoken.log" \
    "EGL_KHR_image (client): no"
expect "the dma-buf path is feasible without the client token" "$WORK/vulkan_probe_egl_notoken.log" \
    "EGLImage bridge feasible: dma-buf import path"
run_to "$WORK/vulkan_probe_egl_prefix.log" env "$FAKEVK" ANDROIDPAK_EGL_LIB="$WORK/libmockgpu.so" \
    MOCKGPU_EGL_CLIENT_EXTS="EGL_KHR_image_base EGL_EXT_platform_base" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_EXT_image_dma_buf_import_extra EGL_KHR_gl_colorspace" \
    "$WORK/vulkan_probe"
expect_rc "the probe measures a prefix-only mock EGL" 0
expect "a display token is not the client extension" "$WORK/vulkan_probe_egl_prefix.log" \
    "EGL_KHR_image (client): no"
expect "a longer token is not the dma-buf extension" "$WORK/vulkan_probe_egl_prefix.log" \
    "EGL_EXT_image_dma_buf_import (display): no"
expect "with neither path the bridge is not feasible" "$WORK/vulkan_probe_egl_prefix.log" \
    "EGLImage bridge NOT feasible"
# Mesa's libEGL answers eglCreateImageKHR only through eglGetProcAddress; a
# dlsym-only probe called a supported path unsupported. Hide the export and the
# same extension set must still be feasible.
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" -fPIC -shared -DMOCKGPU_HIDE_CREATE_IMAGE \
    "$HERE/mock_gpu.c" -o "$WORK/libmockgpu-proc.so"
run_to "$WORK/vulkan_probe_egl_proc.log" env "$FAKEVK" FAKE_VK_EXTERNAL_MEMORY=1 \
    ANDROIDPAK_EGL_LIB="$WORK/libmockgpu-proc.so" MOCKGPU_EGL_CLIENT_EXTS="EGL_EXT_platform_base" \
    MOCKGPU_EGL_DISPLAY_EXTS="EGL_KHR_image_base EGL_EXT_image_dma_buf_import" "$WORK/vulkan_probe"
expect_rc "the probe measures an EGL without the image export" 0
expect "a function behind eglGetProcAddress is found" "$WORK/vulkan_probe_egl_proc.log" \
    "eglCreateImageKHR: via eglGetProcAddress"
expect "the dma-buf path is feasible through the proc address" "$WORK/vulkan_probe_egl_proc.log" \
    "EGLImage bridge feasible: dma-buf import path"
# Failure states: the verdict must match what the loader actually answered and
# must not send the reader on to a game that cannot start.
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden -DFAKE_VK_NO_CREATE \
    "$HERE/fake_vulkan.c" -o "$WORK/libfakevulkan-nocreate.so" -Wl,-soname,libvulkan.so.1
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden -DFAKE_VK_NO_ENUM \
    "$HERE/fake_vulkan.c" -o "$WORK/libfakevulkan-noenum.so" -Wl,-soname,libvulkan.so.1
# A loader that creates an instance but exports no device enumeration has no
# VkResult to report; the verdict must name the missing export, not a sentinel.
run_to "$WORK/vulkan_probe_noenum.log" env ANDROIDPAK_VULKAN_LIB="$WORK/libfakevulkan-noenum.so" \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe finishes on a loader without device enumeration" 0
expect "the probe notes a loader without device enumeration" "$WORK/vulkan_probe_noenum.log" \
    "physical devices: the loader does not export vkEnumeratePhysicalDevices"
expect "the no-enum verdict names the export" "$WORK/vulkan_probe_noenum.log" \
    "does not export vkEnumeratePhysicalDevices: no Vulkan device"
expect_not "no invented VkResult stands in for the missing export" "$WORK/vulkan_probe_noenum.log" \
    "VK_NOT_READY"
expect_not "no device enumeration gets no game advice" "$WORK/vulkan_probe_noenum.log" \
    "try a Vulkan game"
# The Smart Pro's firmware loader is Vulkan 1.0 (no vkEnumerateInstanceVersion);
# the probe must say 1.0 and ask the next question anyway.
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden -DFAKE_VK_NO_VERSION \
    "$HERE/fake_vulkan.c" -o "$WORK/libfakevulkan-noversion.so" -Wl,-soname,libvulkan.so.1
run_to "$WORK/vulkan_probe_noversion.log" env ANDROIDPAK_VULKAN_LIB="$WORK/libfakevulkan-noversion.so" \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe finishes on a Vulkan 1.0 loader" 0
expect "a 1.0 loader is named as such" "$WORK/vulkan_probe_noversion.log" \
    "loader API version: 1.0 (vkEnumerateInstanceVersion not exported)"
expect "a 1.0 loader still creates an instance" "$WORK/vulkan_probe_noversion.log" \
    "vkCreateInstance: VK_SUCCESS"
expect "a 1.0 loader still counts devices" "$WORK/vulkan_probe_noversion.log" \
    "Vulkan instance created; physical devices: 1."
run_to "$WORK/vulkan_probe_nocreate.log" env ANDROIDPAK_VULKAN_LIB="$WORK/libfakevulkan-nocreate.so" \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe finishes on a stub loader" 0
expect "the probe notes a loader without vkCreateInstance" "$WORK/vulkan_probe_nocreate.log" \
    "vkCreateInstance: the loader does not export it"
expect "the stub's verdict refuses it" "$WORK/vulkan_probe_nocreate.log" "it is a stub, not a Vulkan"
expect_not "a stub loader gets no game advice" "$WORK/vulkan_probe_nocreate.log" "try a Vulkan game"

run_to "$WORK/vulkan_probe_nodicd.log" env "$FAKEVK" FAKE_VK_FAIL_CREATE=1 \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe reports a loader with no ICD" 0
expect "the probe relays the driver error" "$WORK/vulkan_probe_nodicd.log" \
    "vkCreateInstance: VK_ERROR_INCOMPATIBLE_DRIVER (-9)"
expect "the no-ICD verdict blames the missing driver" "$WORK/vulkan_probe_nodicd.log" \
    "vkCreateInstance failed: VK_ERROR_INCOMPATIBLE_DRIVER (-9)"
expect_not "a loader with no ICD is not called an instance" "$WORK/vulkan_probe_nodicd.log" \
    "Vulkan instance created"
expect_not "a loader with no ICD gets no game advice" "$WORK/vulkan_probe_nodicd.log" "try a Vulkan game"

run_to "$WORK/vulkan_probe_nullinst.log" env "$FAKEVK" FAKE_VK_NULL_INSTANCE=1 \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe reports a success without an instance" 0
expect "VK_SUCCESS with a NULL handle is not an instance" "$WORK/vulkan_probe_nullinst.log" \
    "wrote no VkInstance handle"
expect_not "a NULL instance is not called created" "$WORK/vulkan_probe_nullinst.log" \
    "Vulkan instance created"
expect_not "a NULL instance gets no game advice" "$WORK/vulkan_probe_nullinst.log" "try a Vulkan game"

run_to "$WORK/vulkan_probe_enumfail.log" env "$FAKEVK" FAKE_VK_FAIL_ENUM=1 \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe reports failed enumeration" 0
expect "the probe relays the enumeration error" "$WORK/vulkan_probe_enumfail.log" \
    "physical devices: 0 (VK_ERROR_INITIALIZATION_FAILED)"
expect "the enumeration verdict names the failure" "$WORK/vulkan_probe_enumfail.log" \
    "vkEnumeratePhysicalDevices failed: VK_ERROR_INITIALIZATION_FAILED"
expect_not "failed enumeration gets no game advice" "$WORK/vulkan_probe_enumfail.log" \
    "try a Vulkan game"

run_to "$WORK/vulkan_probe_nodev.log" env "$FAKEVK" FAKE_VK_ZERO_DEVICES=1 \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe reports a loader with no devices" 0
expect "the probe counts zero devices" "$WORK/vulkan_probe_nodev.log" "physical devices: 0 (VK_SUCCESS)"
expect "the zero-device verdict is explicit" "$WORK/vulkan_probe_nodev.log" \
    "reports 0 physical devices"
expect_not "zero devices gets no game advice" "$WORK/vulkan_probe_nodev.log" "try a Vulkan game"

# A failed override is final: neither the probe nor the runner falls back to
# the host's default libvulkan.so.1. On this suite host the default loader is
# installed, so without the parked virtual the game would bind it and pass.
run_to "$WORK/vulkan_probe_badlib.log" env ANDROIDPAK_VULKAN_LIB=/nonexistent/libvulkan.so.1 \
    "$WORK/vulkan_probe" --vulkan-only
expect_rc "the probe finishes without a loader" 0
expect "the probe names the failed override on stderr" "$WORK/vulkan_probe_badlib.log" \
    "ANDROIDPAK_VULKAN_LIB=/nonexistent/libvulkan.so.1:"
expect "the probe has no loader to name" "$WORK/vulkan_probe_badlib.log" "libvulkan: none"
expect "the no-loader verdict says so" "$WORK/vulkan_probe_badlib.log" "No libvulkan.so found on this device"
# JukaHub's PS2 path stages a modern loader + ICD under data/ps2-vulkan-probe.
# The probe names that package, and --staged measures it after the firmware's,
# so one device run answers both loaders instead of two documented commands
# with paths the reader has to assemble.
mkdir -p "$WORK/staged-data/ps2-vulkan-probe"
cp "$WORK/libfakevulkan.so" "$WORK/staged-data/ps2-vulkan-probe/libvulkan.so.1"
printf '{"ICD":{"api_version":"1.0"}}\n' > "$WORK/staged-data/ps2-vulkan-probe/img_icd.json"
run_to "$WORK/vulkan_probe_staged_hint.log" env "$FAKEVK" ANDROIDPAK_DATA="$WORK/staged-data" \
    "$WORK/vulkan_probe"
expect_rc "the probe with a staged package finishes" 0
expect "the probe names the staged package" "$WORK/vulkan_probe_staged_hint.log" \
    "staged loader: $WORK/staged-data/ps2-vulkan-probe (pass --staged to measure it too)"
expect_not "a staged package is not measured unless asked" "$WORK/vulkan_probe_staged_hint.log" \
    "second pass"
run_to "$WORK/vulkan_probe_staged.log" env "$FAKEVK" ANDROIDPAK_DATA="$WORK/staged-data" \
    "$WORK/vulkan_probe" --staged
expect_rc "the probe measures both loaders" 0
expect "the first pass is the firmware's loader" "$WORK/vulkan_probe_staged.log" \
    "libvulkan: $WORK/libfakevulkan.so (ANDROIDPAK_VULKAN_LIB)"
expect "the second pass is named" "$WORK/vulkan_probe_staged.log" "second pass: staged loader"
expect "the second pass names its folder" "$WORK/vulkan_probe_staged.log" \
    "folder: $WORK/staged-data/ps2-vulkan-probe"
expect "the second pass names the ICD manifest" "$WORK/vulkan_probe_staged.log" \
    "ICD manifest: $WORK/staged-data/ps2-vulkan-probe/img_icd.json"
expect "the staged loader is the file opened" "$WORK/vulkan_probe_staged.log" \
    "libvulkan: $WORK/staged-data/ps2-vulkan-probe/libvulkan.so.1 (staged)"
expect_count "both loaders answer the device question" "$WORK/vulkan_probe_staged.log" 2 \
    "physical devices: 1 (VK_SUCCESS)"
# Asking for the staged pass where that package does not exist says so instead
# of quietly printing one measurement.
run_to "$WORK/vulkan_probe_nostaged.log" env "$FAKEVK" ANDROIDPAK_DATA="$WORK/no-such-data" \
    "$WORK/vulkan_probe" --staged
expect_rc "the probe finishes without a staged package" 0
expect "a missing staged package is named" "$WORK/vulkan_probe_nostaged.log" "staged loader: none found"
run_to "$WORK/vulkan-badoverride.log" env ANDROIDPAK_VULKAN_LIB=/nonexistent/libvulkan.so.1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
if [ "$RC" -ne 0 ]; then
    pass "a failed ANDROIDPAK_VULKAN_LIB does not fall back to the host loader"
else
    fail "a failed ANDROIDPAK_VULKAN_LIB does not fall back to the host loader"
fi
expect "the runner names the failed override" "$WORK/vulkan-badoverride.log" \
    "ANDROIDPAK_VULKAN_LIB /nonexistent/libvulkan.so.1 not loadable"
expect "the game's unresolved Vulkan import traps by name" "$WORK/vulkan-badoverride.log" \
    "trap: libfakevulkangame.so called unimplemented vkCreateInstance"
expect_not "a failed override binds no loader" "$WORK/vulkan-badoverride.log" "host libvulkan.so bound"
expect_not "a failed override leaves the missing-symbol policy alone" "$WORK/vulkan-badoverride.log" \
    "ANDROIDPAK_MISSING=zero (Vulkan"

# B2: the dispatch bridge. Without a present path an Android surface must be
# refused, not advertised, and the report must say so.
run_to "$WORK/vulkan-wsi-refuse.log" env "$FAKEVK" FAKE_VK_WSI=refuse FAKE_VK_EXT_SCAN=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "the Vulkan bridge refuses an Android surface without a present path" 0
expect "the refusal names the missing present path" "$WORK/vulkan-wsi-refuse.log" \
    "vkCreateAndroidSurfaceKHR refused (VK_ERROR_EXTENSION_NOT_PRESENT)"
expect "the refusal names the EGLImage screen bridge" "$WORK/vulkan-wsi-refuse.log" \
    "the EGLImage screen bridge is PLAN Part B3"
expect "the game saw the refusal" "$WORK/vulkan-wsi-refuse.log" \
    "an Android surface without a present path is refused"
expect "android_surface is not advertised without a present path" "$WORK/vulkan-wsi-refuse.log" \
    "instance extensions: 0, android=0"
expect "the report counts the refusal" "$WORK/vulkan-wsi-refuse.log" \
    "0 surface(s), 0 swapchain(s), 0 present(s), 1 refusal(s)"
expect "the report names the bridge function the game asked for" "$WORK/vulkan-wsi-refuse.log" \
    "vkCreateAndroidSurfaceKHR"

# Asking for headless when the loader has no VK_EXT_headless_surface must be a
# refusal with the reason, not a surface that cannot present.
run_to "$WORK/vulkan-wsi-noheadless.log" env "$FAKEVK" FAKE_VK_WSI=refuse \
    ANDROIDPAK_VULKAN_HEADLESS=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a headless request without host support finishes" 0
expect "a headless request without host support is refused" "$WORK/vulkan-wsi-noheadless.log" \
    "ANDROIDPAK_VULKAN_HEADLESS is set but the loader has no VK_EXT_headless_surface"
expect "the headless refusal creates no surface" "$WORK/vulkan-wsi-noheadless.log" \
    "0 surface(s)"

# A real Android loader can list VK_KHR_android_surface itself. The bridge must
# not pass that through when it cannot serve a surface.
run_to "$WORK/vulkan-wsi-strip.log" env "$FAKEVK" FAKE_VK_WSI=refuse FAKE_VK_EXT_SCAN=1 \
    FAKE_VK_LIST_ANDROID=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "the host-android refusal run finishes" 0
expect "the fake host really listed android_surface" "$WORK/vulkan-wsi-strip.log" \
    "props=array android=1"
expect "a host extension the bridge cannot serve is not advertised" "$WORK/vulkan-wsi-strip.log" \
    "instance extensions: 0, android=0"
expect "the host's android_surface is still refused" "$WORK/vulkan-wsi-strip.log" \
    "vkCreateAndroidSurfaceKHR refused (VK_ERROR_EXTENSION_NOT_PRESENT)"

# The real host WSI: Mesa lavapipe's headless surface + swapchain. This is the
# positive half on the host; the EGLImage screen path is Part B3 (device).
VKREAL=/lib/x86_64-linux-gnu/libvulkan.so.1
VKICD=/usr/share/vulkan/icd.d/lvp_icd.json
if [ -e "$VKREAL" ] && [ -e "$VKICD" ]; then
    run_to "$WORK/vulkan-wsi-headless.log" env ANDROIDPAK_VULKAN_LIB="$VKREAL" \
        VK_ICD_FILENAMES="$VKICD" ANDROIDPAK_VULKAN_HEADLESS=1 FAKE_VK_WSI=1 FAKE_VK_EXT_SCAN=1 \
        ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfakevulkangame.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
    expect_rc "the headless WSI run finishes cleanly" 0
    expect "the bridge advertises VK_KHR_android_surface when headless can serve it" \
        "$WORK/vulkan-wsi-headless.log" "android=1"
    expect "the bridge creates a real headless surface" "$WORK/vulkan-wsi-headless.log" \
        "headless surface created for the game's Android surface"
    expect "the game created a swapchain through the host WSI" "$WORK/vulkan-wsi-headless.log" \
        "the swapchain was created on the host WSI"
    expect "the game presented a frame" "$WORK/vulkan-wsi-headless.log" \
        "a frame was presented through the host WSI"
    expect "the report counts the surface, swapchain and present" "$WORK/vulkan-wsi-headless.log" \
        "1 surface(s), 1 swapchain(s), 1 present(s), 0 refusal(s)"
    expect "the report names the dispatch names the game asked for" "$WORK/vulkan-wsi-headless.log" \
        "vkCreateSwapchainKHR"
else
    fail "the host has a Vulkan loader + lavapipe ICD for the headless WSI test"
fi

# ── 6. android_native_app_glue contract ───────────────────────────────
echo "== android_native_app_glue contract =="
run_to "$WORK/glue.log" env ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_glue.so ANDROIDRT_SMOKE_INPUT=1 \
    ANDROIDRT_SMOKE_FRAMES=3000 $TO "$LOADER"
expect_rc "glue game exits cleanly" 0
expect "glue game checks" "$WORK/glue.log" "[glue-test] all checks passed"
expect "onDestroy waited for android_main" "$WORK/glue.log" "onDestroy: android_main has returned"

# ── 7. EGL present layer against the mock GPU ─────────────────────────
echo "== present layer (mock libEGL/libgbm/libdrm) =="
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden -I"$SRC" "$HERE/mock_gpu.c" -o "$WORK/libmockgpu.so"
MOCK="ANDROIDPAK_EGL_LIB=$WORK/libmockgpu.so"
run_to "$WORK/present.log" env "$MOCK" ANDROIDPAK_GBM_LIB="$WORK/libmockgpu.so" ANDROIDPAK_DRM_LIB="$WORK/libmockgpu.so" \
    ANDROIDPAK_DRM_NODE=/dev/null EGLTEST_EXPECT_SCANOUT_VISUAL=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=300 $TO "$LOADER"
expect_rc "EGL game on the gbm backend exits cleanly" 0
expect "auto picks gbm when KMS has a panel" "$WORK/present.log" "[androidrt][present] backend gbm"
expect "EGL display over EGL_PLATFORM_GBM_KHR (0x31d7)" "$WORK/present.log" "eglGetPlatformDisplayEXT platform=0x31d7"
expect "the game's attribute list arrives as int32 pairs" "$WORK/present.log" "eglChooseConfig attribs ok"
expect "gbm surface in the chosen config's visual" "$WORK/present.log" "gbm_surface_create 1280x720 format=AR24 flags=0x5"
expect "the ANativeWindow became the gbm surface" "$WORK/present.log" "eglCreateWindowSurface config=1 native=gbm-surface"
expect "first frame sets the CRTC" "$WORK/present.log" "drmModeSetCrtc crtc=41 fb=100 connector=31"
if [ "$(count_of "$WORK/present.log" 'drmModePageFlip crtc=41')" = 4 ]; then pass "later frames page-flip (4 of 5)"; else fail "later frames page-flip"; fi
if [ "$(count_of "$WORK/present.log" 'drmModeAddFB2')" = 3 ]; then pass "one framebuffer per buffer object, cached"; else fail "framebuffer caching"; fi
expect "buffers all returned" "$WORK/present.log" "gbm_surface_destroy (locked 5, released 5)"
if [ "$(count_of "$WORK/present.log" 'drmModeRmFB')" = 3 ]; then pass "framebuffers removed with their buffers"; else fail "framebuffers removed"; fi
expect "the hub's CRTC is restored at exit" "$WORK/present.log" "drmModeSetCrtc crtc=41 fb=7"
expect "EGL game checks (gbm)" "$WORK/present.log" "[egl-test] all checks passed"
expect "gbm leaves no SDL_* variables to the game or its children" "$WORK/present.log" "[egl-test] SDL environment unset"

run_to "$WORK/present-native.log" env "$MOCK" ANDROIDPAK_PRESENT=native ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=300 $TO "$LOADER"
expect_rc "EGL game on the native backend exits cleanly" 0
expect "native backend hands EGL the title's own window" "$WORK/present-native.log" "native=ANativeWindow(1280x720)"
expect_not "and never a null native window" "$WORK/present-native.log" "native=null"
expect_not "native backend never modesets" "$WORK/present-native.log" "drmModeSetCrtc"
expect "an explicit native backend sets no SDL_* variables" "$WORK/present-native.log" "[egl-test] SDL environment unset"
# The stock TrimUI firmware: no DRM card, the firmware's libEGL, SDL's mali
# fbdev window contract — chosen by auto without any ANDROIDPAK_PRESENT. With
# no SDL2 to start (this case), auto uses the native backend.
run_to "$WORK/present-trimui.log" env "$MOCK" ANDROIDPAK_DEVICE=trimui-smart-pro ANDROIDPAK_GBM_LIB=/nonexistent/libgbm.so \
    ANDROIDPAK_DRM_LIB=/nonexistent/libdrm.so MOCKGPU_FBDEV_SIZE=1280x720 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "EGL game on the stock-firmware default exits cleanly" 0
expect "stock firmware without SDL2 says so" "$WORK/present-trimui.log" \
    "stock firmware (Smart Pro): SDL2 is not usable ($WORK/no-libSDL2-2.0.so.0 not loadable"
expect "stock firmware without SDL2 picks the native backend with the fbdev window" "$WORK/present-trimui.log" \
    "backend native (EGL $WORK/libmockgpu.so, window: fbdev {width, height} struct)"
expect "the fbdev window carries the panel size" "$WORK/present-trimui.log" "native=OTHER(1280x720)"
if [ "$(count_of "$WORK/present-trimui.log" '[mockgpu] eglGetDisplay')" = 1 ]; then
    pass "auto touches no display at start (the game's eglGetDisplay is the only one)"
else
    fail "auto touches no display at start"
fi
expect "auto on native prepares SDL's environment for a fallback" "$WORK/present-trimui.log" "[egl-test] SDL environment set"
# An explicit ANDROIDPAK_EGL_LIB that does not load is final: the firmware's
# libEGL does not stand in for it, and the message names the override.
run_to "$WORK/present-badegl.log" env ANDROIDPAK_EGL_LIB=/nonexistent/libEGL.so ANDROIDPAK_DEVICE=trimui-smart-pro \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "a failed ANDROIDPAK_EGL_LIB is named on the stock firmware" "$WORK/present-badegl.log" \
    "stock firmware (Smart Pro): ANDROIDPAK_EGL_LIB /nonexistent/libEGL.so not loadable:"
expect_not "and nothing else stands in for it" "$WORK/present-badegl.log" "searching the library path"
run_to "$WORK/present-brick.log" env "$MOCK" ANDROIDPAK_DEVICE=trimui-brick ANDROIDPAK_GBM_LIB=/nonexistent/libgbm.so \
    ANDROIDPAK_DRM_LIB=/nonexistent/libdrm.so MOCKGPU_FBDEV_SIZE=1024x768 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "the Brick's window is its 1024x768 panel" "$WORK/present-brick.log" "native=OTHER(1024x768)"
# The SDL-hosted backend: the firmware's SDL2 (fake_sdl.c drives the same
# mock EGL the way SDL's mali driver does) owns the window, its EGL surface
# and the context; the game gets those objects and every frame goes through
# SDL_GL_SwapWindow.
$CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden -I"$SRC" "$HERE/fake_sdl.c" -o "$WORK/libfakesdl.so" \
    -ldl -pthread
FAKESDL="ANDROIDPAK_SDL_LIB=$WORK/libfakesdl.so"
STOCK_NO_KMS="ANDROIDPAK_DEVICE=trimui-smart-pro ANDROIDPAK_GBM_LIB=/nonexistent/libgbm.so ANDROIDPAK_DRM_LIB=/nonexistent/libdrm.so"
# The Smart Pro S (tg5050) has a real Mali GPU: there auto still starts native
# and keeps SDL as its fallback, so the fallback cases below run on it.
MALI_NO_KMS="ANDROIDPAK_DEVICE=trimui-smart-pro-s ANDROIDPAK_GBM_LIB=/nonexistent/libgbm.so ANDROIDPAK_DRM_LIB=/nonexistent/libdrm.so"
# auto on the stock firmware of the PowerVR models (Smart Pro, Brick): the
# SDL-hosted backend from the start, because raw EGL contexts stay black there.
run_to "$WORK/present-trimui-sdl.log" env "$MOCK" "$FAKESDL" $STOCK_NO_KMS \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "EGL game on the stock-firmware default (SDL2 there) exits cleanly" 0
expect "auto on the PowerVR stock firmware chooses the SDL-hosted backend" "$WORK/present-trimui-sdl.log" \
    "[androidrt][present] backend sdl (EGL $WORK/libmockgpu.so, SDL $WORK/libfakesdl.so, video driver mali)"
expect "the log says why auto chose SDL" "$WORK/present-trimui-sdl.log" \
    "stock firmware (Smart Pro): auto chose the SDL-hosted backend"
expect "stock default: the game's context is SDL's" "$WORK/present-trimui-sdl.log" \
    "[androidrt][present] the game's GLES 2.0 context is SDL's"
expect_count "stock default: every frame through SDL_GL_SwapWindow (5 of 5)" "$WORK/present-trimui-sdl.log" 5 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect "EGL game checks (stock default, sdl)" "$WORK/present-trimui-sdl.log" "[egl-test] all checks passed"
# GLSurfaceView's order on the same default: the context made before the
# window is SDL's as well, so no raw context can be left drawing black.
run_to "$WORK/present-trimui-sdl-ctxfirst.log" env "$MOCK" "$FAKESDL" $STOCK_NO_KMS EGLTEST_CONTEXT_FIRST=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a context-first game on the stock default exits cleanly" 0
expect_count "stock default, context first: every frame through SDL_GL_SwapWindow" \
    "$WORK/present-trimui-sdl-ctxfirst.log" 5 "[fakesdl] SDL_GL_SwapWindow frame"
expect "EGL game checks (stock default, context first)" "$WORK/present-trimui-sdl-ctxfirst.log" "[egl-test] all checks passed"
run_to "$WORK/present-tg5050.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "EGL game on the Smart Pro S default exits cleanly" 0
expect "the Smart Pro S (Mali) keeps the native backend under auto" "$WORK/present-tg5050.log" \
    "backend native (EGL $WORK/libmockgpu.so, window: fbdev {width, height} struct)"
expect_not "the Smart Pro S starts no SDL when native works" "$WORK/present-tg5050.log" "[fakesdl] SDL_InitSubSystem"
run_to "$WORK/present-sdl.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS \
    MOCKGPU_FBDEV_SIZE=1280x720 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "EGL game on the sdl backend exits cleanly" 0
expect "ANDROIDPAK_PRESENT=sdl selects the SDL-hosted backend" "$WORK/present-sdl.log" \
    "[androidrt][present] backend sdl (EGL $WORK/libmockgpu.so, SDL $WORK/libfakesdl.so, video driver mali)"
expect "SDL is pointed at the game's own libEGL" "$WORK/present-sdl.log" \
    "[fakesdl] SDL_InitSubSystem(VIDEO): driver mali, EGL from $WORK/libmockgpu.so"
expect "SDL leaves SIGTERM fatal and the console keyboard alone" "$WORK/present-sdl.log" \
    "[fakesdl] hints: SDL_NO_SIGNAL_HANDLERS=1 SDL_INPUT_LINUX_KEEP_KBD=1"
expect "no GLES library beside libEGL: SDL keeps its default" "$WORK/present-sdl.log" \
    "[fakesdl] SDL_GL_LoadLibrary: GLES library SDL's default libGLESv2.so.2"
expect "SDL's window: fullscreen GL with the game's config sizes" "$WORK/present-sdl.log" \
    '[fakesdl] SDL_CreateWindow "AndroidRT" 1280x720 flags=0x1007 -> fbdev 1280x720, config rgba 8880 depth 24 stencil 8, ES3 config'
expect "SDL's fbdev window reaches EGL" "$WORK/present-sdl.log" "eglCreateWindowSurface config=0 native=OTHER(1280x720)"
expect "the game's window surface is SDL's" "$WORK/present-sdl.log" "[androidrt][present] window surface 1280x720 from SDL"
expect "the game's context is SDL's" "$WORK/present-sdl.log" "[androidrt][present] the game's GLES 2.0 context is SDL's"
if [ "$(count_of "$WORK/present-sdl.log" '[mockgpu] eglCreateContext')" = 1 ]; then
    pass "one GLES context in all: SDL's"
else
    fail "one GLES context in all: SDL's"
fi
if [ "$(count_of "$WORK/present-sdl.log" '[fakesdl] SDL_GL_MakeCurrent window')" = 2 ]; then
    pass "the game's eglMakeCurrent goes through SDL_GL_MakeCurrent"
else
    fail "the game's eglMakeCurrent goes through SDL_GL_MakeCurrent"
fi
if [ "$(count_of "$WORK/present-sdl.log" '[fakesdl] SDL_GL_SwapWindow frame')" = 5 ]; then
    pass "every frame is presented through SDL_GL_SwapWindow (5 of 5)"
else
    fail "every frame is presented through SDL_GL_SwapWindow"
fi
expect_not "no frame meets a surface that is not current" "$WORK/present-sdl.log" "not current"
expect "eglTerminate leaves SDL's display alone" "$WORK/present-sdl.log" "eglTerminate ignored: SDL owns the display until exit"
expect "EGL game checks (sdl)" "$WORK/present-sdl.log" "[egl-test] all checks passed"
# GLSurfaceView's order, context before window: the context still builds
# SDL's window and is SDL's.
run_to "$WORK/present-sdl-ctxfirst.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS \
    EGLTEST_CONTEXT_FIRST=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a context-first game on the sdl backend exits cleanly" 0
expect "a context made before the window is SDL's" "$WORK/present-sdl-ctxfirst.log" \
    "[androidrt][present] the game's GLES 2.0 context is SDL's"
expect_count "context first: one GLES context in all, SDL's" "$WORK/present-sdl-ctxfirst.log" 1 "[mockgpu] eglCreateContext"
expect_count "context first: every frame through SDL_GL_SwapWindow" "$WORK/present-sdl-ctxfirst.log" 5 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect "EGL game checks (sdl, context first)" "$WORK/present-sdl-ctxfirst.log" "[egl-test] all checks passed"
# Context first, and SDL cannot create its window (its 640x360 framebuffer
# window is refused): the context is plain EGL and the game runs native.
run_to "$WORK/present-sdl-nowindow.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS \
    EGLTEST_CONTEXT_FIRST=1 FAKESDL_FB=640x360 MOCKGPU_FBDEV_SIZE=1280x720 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "SDL without a window: a context-first game still runs" 0
expect "SDL without a window: the context is plain EGL" "$WORK/present-sdl-nowindow.log" \
    "SDL could not create the window — the game's context is plain EGL (native)"
expect_not "SDL without a window: every frame is presented" "$WORK/present-sdl-nowindow.log" "EGL_BAD_SURFACE"
expect "EGL game checks (sdl without a window)" "$WORK/present-sdl-nowindow.log" "[egl-test] all checks passed"
# An engine's probe context on a pbuffer-only config (no depth/stencil)
# before the window: plain EGL, and SDL's window still gets the window config.
run_to "$WORK/present-sdl-probe.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS \
    EGLTEST_PROBE_CONTEXT=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a game with a probe context on the sdl backend exits cleanly" 0
expect "the probe context is plain EGL on its own config" "$WORK/present-sdl-probe.log" \
    "[mockgpu] eglCreateContext config=3 GLES 2.0 share=none"
expect "the probe does not build SDL's window" "$WORK/present-sdl-probe.log" \
    "is plain EGL; SDL's window waits for a window config"
expect "SDL's window still gets the game's window config" "$WORK/present-sdl-probe.log" \
    'fbdev 1280x720, config rgba 8880 depth 24 stencil 8, ES3 config'
expect_count "with a probe: every frame through SDL_GL_SwapWindow" "$WORK/present-sdl-probe.log" 5 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect "EGL game checks (sdl, probe context)" "$WORK/present-sdl-probe.log" "[egl-test] all checks passed"
# eglReleaseThread, then eglMakeCurrent again: SDL must forget its record, or
# its "already current" shortcut leaves the 6th frame with nothing current.
# ANDROIDPAK_GLES2_LIB names SDL's GLES library too.
run_to "$WORK/present-sdl-release.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS \
    EGLTEST_RELEASE_THREAD=1 ANDROIDPAK_GLES2_LIB=/opt/gles/libGLESv2.so.2 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "eglReleaseThread on the sdl backend: the game exits cleanly" 0
expect "eglReleaseThread: SDL lets go first, then EGL's own call" "$WORK/present-sdl-release.log" \
    "[mockgpu] eglReleaseThread (none was current)"
expect_count "eglReleaseThread: the frame after it is presented too (6 of 6)" "$WORK/present-sdl-release.log" 6 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect_not "eglReleaseThread: no swap with nothing current" "$WORK/present-sdl-release.log" "eglSwapBuffers failed"
expect "ANDROIDPAK_GLES2_LIB is SDL's GLES library" "$WORK/present-sdl-release.log" \
    "[fakesdl] SDL_GL_LoadLibrary: GLES library /opt/gles/libGLESv2.so.2"
expect "EGL game checks (sdl, eglReleaseThread)" "$WORK/present-sdl-release.log" "[egl-test] all checks passed"
# The firmware ships only an unversioned libGLESv2.so beside its libEGL: SDL
# is pointed at that file (its own default libGLESv2.so.2 would not load).
# mock_gles.c copies: the firmware's GLES beside the mock libEGL, and a decoy
# libGLESv2.so.2 on the library path; glGetString(GL_VERSION) names the copy.
mockgles() { # mockgles <id> <output>
    $CC -O1 -g -std=gnu11 $WARN -fPIC -shared -fvisibility=hidden "-DMOCKGLES_ID=\"$1\"" "$HERE/mock_gles.c" -o "$2"
}
mkdir -p "$WORK/gpu" "$WORK/decoy"
ln -sf ../libmockgpu.so "$WORK/gpu/libEGL.so"
mockgles beside-libEGL "$WORK/gpu/libGLESv2.so"
mockgles gles1-beside-libEGL "$WORK/gpu/libGLESv1_CM.so"
mockgles decoy-on-the-library-path "$WORK/decoy/libGLESv2.so.2"
run_to "$WORK/present-sdl-gles.log" env ANDROIDPAK_EGL_LIB="$WORK/gpu/libEGL.so" "$FAKESDL" ANDROIDPAK_PRESENT=sdl \
    $STOCK_NO_KMS ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "SDL loads the GLES library beside the chosen libEGL" "$WORK/present-sdl-gles.log" \
    "[fakesdl] SDL_GL_LoadLibrary: GLES library $WORK/gpu/libGLESv2.so"
expect "EGL game checks (sdl, firmware GLES name)" "$WORK/present-sdl-gles.log" "[egl-test] all checks passed"
# The game's own GLES imports: bound to the libraries beside its libEGL (the
# same file SDL got), not to the libGLESv2.so.2 the library path finds first;
# the game's glGetString says which one its import reached.
run_to "$WORK/present-gles.log" env ANDROIDPAK_EGL_LIB="$WORK/gpu/libEGL.so" LD_LIBRARY_PATH="$WORK/decoy" \
    ANDROIDPAK_PRESENT=native ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_eglgles.so ANDROIDRT_SMOKE_FRAMES=5 \
    $TO "$LOADER"
expect_rc "a GLES game on the native backend exits cleanly" 0
expect "the game's libGLESv2.so/libGLESv3.so are bound beside its libEGL" "$WORK/present-gles.log" \
    "[androidrt][present] the game's libGLESv2.so/libGLESv3.so: $WORK/gpu/libGLESv2.so (beside its libEGL)"
expect "the game's libGLESv1_CM.so is bound beside its libEGL" "$WORK/present-gles.log" \
    "[androidrt][present] the game's libGLESv1_CM.so: $WORK/gpu/libGLESv1_CM.so (beside its libEGL)"
expect "the game's GL call reaches the GLES beside its libEGL" "$WORK/present-gles.log" \
    "[egl-test] GL_VERSION OpenGL ES 3.2 mockgles beside-libEGL"
expect "EGL game checks (GLES beside libEGL)" "$WORK/present-gles.log" "[egl-test] all checks passed"
# ANDROIDPAK_GLES2_LIB still wins, and nothing is bound for it.
run_to "$WORK/present-gles-env.log" env ANDROIDPAK_EGL_LIB="$WORK/gpu/libEGL.so" \
    ANDROIDPAK_GLES2_LIB="$WORK/decoy/libGLESv2.so.2" ANDROIDPAK_PRESENT=native \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_eglgles.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "ANDROIDPAK_GLES2_LIB still wins over the GLES beside libEGL" "$WORK/present-gles-env.log" \
    "[egl-test] GL_VERSION OpenGL ES 3.2 mockgles decoy-on-the-library-path"
expect_not "nothing is bound for a library ANDROIDPAK_GLES2_LIB names" "$WORK/present-gles-env.log" \
    "the game's libGLESv2.so/libGLESv3.so:"
# Nothing beside libEGL: the library path decides, as before.
run_to "$WORK/present-gles-path.log" env "$MOCK" LD_LIBRARY_PATH="$WORK/decoy" ANDROIDPAK_PRESENT=native \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_eglgles.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "with no GLES beside libEGL the library path decides" "$WORK/present-gles-path.log" \
    "[egl-test] GL_VERSION OpenGL ES 3.2 mockgles decoy-on-the-library-path"
# An import scan draws nothing: ANDROIDPAK_PRESENT=sdl does not start SDL.
run_to "$WORK/present-sdl-scan.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_PRESENT=sdl $STOCK_NO_KMS ANDROIDPAK_SCAN=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so $TO "$LOADER"
expect "a scan run says SDL2 is not started" "$WORK/present-sdl-scan.log" \
    "SDL2 is not started for an ANDROIDPAK_SCAN run"
expect_not "a scan run does not start SDL" "$WORK/present-sdl-scan.log" "[fakesdl]"
expect_not "a scan run touches no EGL display" "$WORK/present-sdl-scan.log" "[mockgpu] eglGetDisplay"
# auto on the stock firmware, but the raw fbdev window is refused (the mock's
# framebuffer only takes its own 1280x720; the game asked for 640x360
# buffers): SDL takes over at the game's window surface.
run_to "$WORK/present-fallback.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS MOCKGPU_FBDEV_SIZE=1280x720 \
    EGLTEST_BUFFERS=640x360 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a refused native window falls back to SDL and the game runs" 0
expect "auto starts on the native backend" "$WORK/present-fallback.log" \
    "backend native (EGL $WORK/libmockgpu.so, window: fbdev {width, height} struct)"
expect "the raw 640x360 window is refused" "$WORK/present-fallback.log" "native=OTHER(640x360) refused"
expect "SDL takes over at the window surface" "$WORK/present-fallback.log" \
    "[androidrt][present] backend sdl (fallback: the native window surface was refused (0x300b);"
expect "the game renders at SDL's full size" "$WORK/present-fallback.log" "[egl-test] drawing to a 1280x720 surface"
if [ "$(count_of "$WORK/present-fallback.log" '[fakesdl] SDL_GL_SwapWindow frame')" = 5 ]; then
    pass "after the fallback every frame goes through SDL (5 of 5)"
else
    fail "after the fallback every frame goes through SDL"
fi
expect "EGL game checks (fallback at the window)" "$WORK/present-fallback.log" "[egl-test] all checks passed"
# The same, but the game made its context before the window (native, raw):
# it keeps that context, the log says so and names ANDROIDPAK_PRESENT=sdl,
# and its frames are counted as plain eglSwapBuffers, not SDL's.
run_to "$WORK/present-fallback-ctxfirst.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS MOCKGPU_FBDEV_SIZE=1280x720 \
    EGLTEST_BUFFERS=640x360 EGLTEST_CONTEXT_FIRST=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a context-first game survives the window fallback" 0
expect "the raw context is named, with the way out" "$WORK/present-fallback-ctxfirst.log" \
    "the game made its GLES context before its window — it stays raw EGL"
expect "the way out is ANDROIDPAK_PRESENT=sdl" "$WORK/present-fallback-ctxfirst.log" \
    "if the panel is black set ANDROIDPAK_PRESENT=sdl"
expect_count "the raw context's frames are not SDL's" "$WORK/present-fallback-ctxfirst.log" 0 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect "the exit line counts them as plain eglSwapBuffers" "$WORK/present-fallback-ctxfirst.log" \
    "SDL presented 0 frames (5 more went through plain eglSwapBuffers on its surface)"
expect "EGL game checks (fallback at the window, context first)" "$WORK/present-fallback-ctxfirst.log" \
    "[egl-test] all checks passed"
# The window is refused and SDL's video init fails too: both reasons are
# named, and the game reads EGL's own error for its window, not EGL_SUCCESS.
run_to "$WORK/present-fallback-sdlfail.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS MOCKGPU_FBDEV_SIZE=1280x720 \
    EGLTEST_BUFFERS=640x360 FAKESDL_FAIL_INIT=1 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so \
    ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "no window anywhere: the game fails its own check" 3
expect "a failing SDL video init is named after the refused window" "$WORK/present-fallback-sdlfail.log" \
    "the native window surface was refused (0x300b), and the SDL fallback is not usable (SDL_InitSubSystem(VIDEO) failed: mali-fbdev: Could not open framebuffer device)"
expect "the game reads EGL_BAD_NATIVE_WINDOW, not EGL_SUCCESS" "$WORK/present-fallback-sdlfail.log" \
    "[egl-test] eglCreateWindowSurface failed: 0x300b"
# The same without any SDL2 (auto, nothing at ANDROIDPAK_SDL_LIB).
run_to "$WORK/present-fallback-nosdl.log" env "$MOCK" $MALI_NO_KMS MOCKGPU_FBDEV_SIZE=1280x720 \
    EGLTEST_BUFFERS=640x360 ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "auto without SDL2 names it at the refused window" "$WORK/present-fallback-nosdl.log" \
    "the native window surface was refused (0x300b), and the SDL fallback is not usable ($WORK/no-libSDL2-2.0.so.0 not loadable"
expect "auto without SDL2: the game reads EGL_BAD_NATIVE_WINDOW" "$WORK/present-fallback-nosdl.log" \
    "[egl-test] eglCreateWindowSurface failed: 0x300b"
# auto, and the native display cannot even initialise before SDL's video
# driver has run (MOCKGPU_NEEDS_SDL): the game's own eglInitialize fails, SDL
# takes over there and the call is made once more.
run_to "$WORK/present-fallback-init.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS MOCKGPU_NEEDS_SDL=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a native display that does not initialise falls back to SDL" 0
expect "auto still starts native (nothing is decided before the game asks)" "$WORK/present-fallback-init.log" \
    "backend native (EGL $WORK/libmockgpu.so, window: fbdev {width, height} struct)"
expect "the fallback line names the failed eglInitialize" "$WORK/present-fallback-init.log" \
    "[androidrt][present] backend sdl (fallback: the native EGL display did not initialise (0x3001); EGL $WORK/libmockgpu.so, SDL $WORK/libfakesdl.so, video driver mali)"
expect "the game's eglInitialize is retried once SDL's driver ran" "$WORK/present-fallback-init.log" \
    "the game's eglInitialize succeeded once SDL's video driver ran"
expect_count "after the eglInitialize fallback every frame goes through SDL (5 of 5)" "$WORK/present-fallback-init.log" 5 \
    "[fakesdl] SDL_GL_SwapWindow frame"
expect "EGL game checks (fallback at eglInitialize)" "$WORK/present-fallback-init.log" "[egl-test] all checks passed"
# SDL's EGL display is another one (a KMSDRM SDL's own device) and the
# default display never comes up: said plainly; the game reads EGL's error.
run_to "$WORK/present-default-down.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS MOCKGPU_DEFAULT_DOWN=1 FAKESDL_DISPLAY=device \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "a default display that never comes up fails the game's check" 3
expect "SDL is tried at the failed eglInitialize" "$WORK/present-default-down.log" \
    "[androidrt][present] backend sdl (fallback: the native EGL display did not initialise (0x3001);"
expect "a display SDL cannot help with is said plainly" "$WORK/present-default-down.log" \
    "SDL2 is up, but eglInitialize of the default display still fails"
expect "the game reads EGL_NOT_INITIALIZED, not EGL_SUCCESS" "$WORK/present-default-down.log" \
    "[egl-test] eglInitialize failed: 0x3001"
# Asked for, but no SDL2: the reason is named and the backend is chosen like
# auto — native on the stock firmware, gbm where KMS has a panel.
run_to "$WORK/present-nosdl.log" env "$MOCK" ANDROIDPAK_PRESENT=sdl ANDROIDPAK_SDL_LIB=/nonexistent/libSDL2-2.0.so.0 \
    $STOCK_NO_KMS ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "ANDROIDPAK_PRESENT=sdl without SDL2 still runs the game" 0
expect "a missing SDL2 is named, the backend is chosen like auto" "$WORK/present-nosdl.log" \
    "ANDROIDPAK_PRESENT=sdl but SDL2 is not usable (/nonexistent/libSDL2-2.0.so.0 not loadable"
expect "EGL game checks (sdl asked, native used)" "$WORK/present-nosdl.log" "[egl-test] all checks passed"
run_to "$WORK/present-nosdl-gbm.log" env "$MOCK" ANDROIDPAK_PRESENT=sdl ANDROIDPAK_GBM_LIB="$WORK/libmockgpu.so" \
    ANDROIDPAK_DRM_LIB="$WORK/libmockgpu.so" ANDROIDPAK_DRM_NODE=/dev/null EGLTEST_EXPECT_SCANOUT_VISUAL=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect "a failed ANDROIDPAK_PRESENT=sdl still finds gbm" "$WORK/present-nosdl-gbm.log" "[androidrt][present] backend gbm"
expect "EGL game checks (sdl asked, gbm used)" "$WORK/present-nosdl-gbm.log" "[egl-test] all checks passed"

# ── 8. surface probe ──────────────────────────────────────────────────
echo "== surface probe =="
# APAK_FIRMWARE_ROOT (empty on the device) puts the stock firmware's libEGL
# paths under $WORK/fw, where the stock-firmware case below stages one.
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" -DSURFACE_PROBE_MAIN "-DAPAK_FIRMWARE_ROOT=\"$WORK/fw\"" "$SRC/surface.c" \
    "$SRC/eglpath.c" "$SRC/dlport.c" -o "$WORK/probe" -ldl
run_to "$WORK/probe-host.log" "$WORK/probe"
expect_rc "probe completes on a GPU-less host" 0
expect "probe gives an SDL verdict on a GPU-less host" "$WORK/probe-host.log" "[androidrt][surface] SDL: NO — "
run_to "$WORK/probe-mock.log" env "$MOCK" "$FAKESDL" ANDROIDPAK_GBM_LIB="$WORK/libmockgpu.so" \
    ANDROIDPAK_DRM_LIB="$WORK/libmockgpu.so" ANDROIDPAK_DRM_NODE=/dev/null "$WORK/probe"
expect_rc "probe completes against the mock GPU" 0
expect "probe reports the GBM/KMS path" "$WORK/probe-mock.log" "status: GBM/KMS path YES 1280x720"
expect "probe finds the panel mode" "$WORK/probe-mock.log" "KMS: connector 31 mode 1280x720 1280x720@60"
# The SDL path: the firmware's SDL2 started the way the sdl backend starts it,
# but with no window — library, version, video driver and SDL's EGL display.
expect "probe: the SDL verdict names library, version, driver and EGL" "$WORK/probe-mock.log" \
    "[androidrt][surface] SDL: YES — $WORK/libfakesdl.so 2.0.0, video driver mali, EGL display up"
expect "probe: SDL is pointed at the probe's libEGL" "$WORK/probe-mock.log" \
    "[fakesdl] SDL_InitSubSystem(VIDEO): driver mali, EGL from $WORK/libmockgpu.so"
expect "probe: SDL's EGL display is initialised" "$WORK/probe-mock.log" "[fakesdl] SDL_GL_LoadLibrary: EGL display initialised"
expect_not "probe: SDL creates no window" "$WORK/probe-mock.log" "[fakesdl] SDL_CreateWindow"
expect "probe: SDL's video is quit again" "$WORK/probe-mock.log" "[fakesdl] SDL_QuitSubSystem(VIDEO)"
NO_GBM="ANDROIDPAK_GBM_LIB=/nonexistent/libgbm.so ANDROIDPAK_DRM_LIB=/nonexistent/libdrm.so"
run_to "$WORK/probe-sdl-noinit.log" env "$MOCK" "$FAKESDL" $NO_GBM FAKESDL_FAIL_INIT=1 "$WORK/probe"
expect_rc "probe completes when SDL's video init fails" 0
expect "probe: a failing SDL video init is the verdict" "$WORK/probe-sdl-noinit.log" \
    "[androidrt][surface] SDL: NO — $WORK/libfakesdl.so 2.0.0: SDL_InitSubSystem(VIDEO) failed: mali-fbdev: Could not open framebuffer device"
run_to "$WORK/probe-sdl-noegl.log" env "$MOCK" "$FAKESDL" $NO_GBM MOCKGPU_DEFAULT_DOWN=1 "$WORK/probe"
expect "probe: an EGL display SDL cannot bring up is the verdict" "$WORK/probe-sdl-noegl.log" \
    "[androidrt][surface] SDL: NO — $WORK/libfakesdl.so 2.0.0, video driver mali: SDL_GL_LoadLibrary failed: Could not initialize EGL"
# The stock firmware (ANDROIDPAK_DEVICE=trimui-*): the probe loads EGL like the
# present layer — the firmware's own libEGL first, not the libEGL.so.1 the
# library path finds first — and points SDL at that same file.
mkdir -p "$WORK/fw/usr/lib" "$WORK/decoy-egl"
cp "$WORK/libmockgpu.so" "$WORK/fw/usr/lib/libEGL.so"
cp "$WORK/libmockgpu.so" "$WORK/decoy-egl/libEGL.so.1"
run_to "$WORK/probe-trimui.log" env "$FAKESDL" $NO_GBM ANDROIDPAK_DEVICE=trimui-smart-pro \
    LD_LIBRARY_PATH="$WORK/decoy-egl" "$WORK/probe"
expect_rc "probe completes on the stock firmware" 0
expect "probe on the stock firmware: libraries line names the firmware libEGL" "$WORK/probe-trimui.log" \
    "[androidrt][surface] libraries: EGL ok ($WORK/fw/usr/lib/libEGL.so),"
expect "probe on the stock firmware: SDL is pointed at the firmware libEGL" "$WORK/probe-trimui.log" \
    "[fakesdl] SDL_InitSubSystem(VIDEO): driver mali, EGL from $WORK/fw/usr/lib/libEGL.so"
run_to "$WORK/probe-other.log" env $NO_GBM ANDROIDPAK_DEVICE=generic LD_LIBRARY_PATH="$WORK/decoy-egl" "$WORK/probe"
expect "probe elsewhere: the library path's libEGL as before" "$WORK/probe-other.log" \
    "[androidrt][surface] libraries: EGL ok (libEGL.so.1),"
# Inside the runner (ANDROIDPAK_SURFACE=1) SDL2 is the present layer's: the
# verdict is what that layer measured, SDL's video is not started a second
# time, and the display the game and SDL share is not terminated under them.
run_to "$WORK/probe-runner-sdl.log" env "$MOCK" "$FAKESDL" $STOCK_NO_KMS ANDROIDPAK_SURFACE=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "the runner's probe on the SDL-hosted default: the game exits cleanly" 0
expect "the runner's probe reports the present layer's SDL" "$WORK/probe-runner-sdl.log" \
    "[androidrt][surface] SDL: YES — $WORK/libfakesdl.so 2.0.0, video driver mali, EGL display up"
expect_not "the runner's probe starts no second SDL video init" "$WORK/probe-runner-sdl.log" \
    "[fakesdl] SDL_InitSubSystem(VIDEO) again"
expect_not "the runner's probe leaves the shared EGL display initialised" "$WORK/probe-runner-sdl.log" \
    "[mockgpu] eglTerminate"
expect_count "with the probe every frame still goes through SDL (5 of 5)" "$WORK/probe-runner-sdl.log" 5 \
    "[fakesdl] SDL_GL_SwapWindow frame"
# auto on the Smart Pro S runs native and keeps SDL as its fallback: the probe
# names the library but starts no SDL video the run has not started.
run_to "$WORK/probe-runner-native.log" env "$MOCK" "$FAKESDL" $MALI_NO_KMS ANDROIDPAK_SURFACE=1 \
    ANDROIDPAK_MAINLIB=lib/arm64-v8a/libfake_egl.so ANDROIDRT_SMOKE_FRAMES=5 $TO "$LOADER"
expect_rc "the runner's probe on the native backend: the game exits cleanly" 0
expect "the runner's probe says why SDL's video was not measured" "$WORK/probe-runner-native.log" \
    "[androidrt][surface] SDL: $WORK/libfakesdl.so 2.0.0 loads; video driver and EGL not measured — this run starts SDL only as the native backend's fallback"
expect_not "the runner's probe starts no SDL video of its own" "$WORK/probe-runner-native.log" "[fakesdl] SDL_InitSubSystem"

# ── 9. ALooper + AInputQueue probe ────────────────────────────────────
echo "== looper/input probe =="
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/fake_input.c" "$SRC/androidshim.c" "$SRC/inputshim.c" \
    "$SRC/looper.c" "$SRC/surface.c" "$SRC/eglpath.c" "$SRC/dlport.c" "$SRC/apkzip.c" "$SRC/inflate.c" "$SRC/apkpng.c" \
    "$SRC/device.c" -o "$WORK/input_probe" \
    -pthread -ldl
run_to "$WORK/input.log" $TO "$WORK/input_probe"
expect_rc "looper + input queue contract" 0
# The probe prints its own verdict: the line proves it reached the end of its
# assertions instead of dying early and exiting non-zero for the wrong reason.
expect "the looper/input probe ran every assertion" "$WORK/input.log" "[input-probe] all assertions held"

# ── 10. OpenSL ES audio probe ─────────────────────────────────────────
echo "== audio probe =="
$CC -O1 -g -std=gnu11 $WARN -I"$SRC" "$HERE/fake_audio.c" "$SRC/openslessim.c" "$SRC/wavmix.c" "$SRC/oggvorbis.c" "$SRC/mp3dec.c" "$SRC/dlport.c" \
    -o "$WORK/audio_probe" -pthread -ldl -lm
run_to "$WORK/audio.log" $TO "$WORK/audio_probe"
expect_rc "OpenSL ES path (silent pacing without ALSA)" 0

echo "== smoke: $PASSED passed, $FAILED failed, $SKIPPED skipped, $OPTIONAL optional fixture(s) absent (logs in $WORK) =="
# A Windows host without a Linux host runs only the legacy subset; that is not
# a green suite and must never be reported as one.
if [ "$PLATFORM" != linux ]; then
    echo "INCOMPLETE: the Linux half (bionic loader, looper/input, present layer) did not run here:"
    echo "  no Linux host with cc/readelf/file (WSL: ANDROIDRT_SMOKE_WSL=<distro>, or install one)."
    echo "  $PASSED passed, $FAILED failed — a Windows-only subset is not a pass; exiting 2."
    exit 2
fi
[ "$FAILED" -eq 0 ] || exit 1
# An absent optional fixture is documented and stays green; a skipped case that
# this host could have run is not a pass: exit 2 says "incomplete", not "broken".
if [ "$SKIPPED" -ne 0 ]; then
    echo "INCOMPLETE: $SKIPPED case(s) could not run here — the suite is not green."
    exit 2
fi
exit 0
