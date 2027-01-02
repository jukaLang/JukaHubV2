#!/bin/sh
# build.sh — build the host runner and the native store fixture.
#
# Usage: build.sh <androidrt-root> <output-dir> [cc]
#
# The Go store test runs this locally on Linux, or through wsl.exe on Windows.
# The runner is the same source list as tests/smoke/run-smoke.sh; the fixture
# library exports ANativeActivity_onCreate so the native-profile case starts a
# real AndroidPak child. Neither artifact is checked in.
set -eu

RT=$1
OUT=$2
CC=${3:-${CC:-cc}}
SRC="$RT/src"
WARN="-Wall -Wextra -Wno-unused-parameter"

mkdir -p "$OUT"

RUNTIME_SRCS="$SRC/runner.c $SRC/activity.c $SRC/androidshim.c $SRC/inputshim.c $SRC/looper.c \
$SRC/jnienv.c $SRC/jnibase.c $SRC/gmspack.c $SRC/proc_v8.c $SRC/jregex.c $SRC/apkres.c $SRC/webview.c $SRC/videoplay.c $SRC/canvaswindow.c $SRC/jnipack_minecraft.c $SRC/gameactivity.c $SRC/sdlrun.c $SRC/gamerunner.c $SRC/gminput.c $SRC/godotrun.c \
$SRC/dexvm.c $SRC/apkzip.c \
$SRC/inflate.c $SRC/apkpng.c $SRC/apkdraw.c $SRC/apkmeta.c $SRC/launchkind.c \
$SRC/wavmix.c $SRC/oggvorbis.c $SRC/mp3dec.c \
$SRC/device.c $SRC/logshim.c $SRC/openslessim.c $SRC/aaudiosim.c $SRC/surface.c $SRC/eglpath.c $SRC/eglpresent.c $SRC/dlport.c $SRC/virtualmouse.c $SRC/touchoverlay.c $SRC/shotflash.c \
$SRC/elfdyn.c $SRC/bionicld.c $SRC/bioniccompat.c $SRC/bionicpthread.c $SRC/bionicjmp.S $SRC/sysprops.c $SRC/vulkan.c $SRC/vulkanbridge.c"

$CC -O1 -g -std=gnu11 $WARN -fvisibility=hidden -I"$SRC" \
    $RUNTIME_SRCS -o "$OUT/loader" -pthread -ldl -lm -Wl,--export-dynamic

$CC -O0 -g -std=gnu11 $WARN -I"$SRC" -shared -fPIC \
    "$RT/tests/store-fixtures/native_fixture.c" -o "$OUT/libfixture.so"

$CC -O0 -g -std=gnu11 $WARN -shared -fPIC \
    "$RT/tests/store-fixtures/helper_fixture.c" -o "$OUT/libhelper.so"