#!/bin/sh
# ndk-check.sh — build AndroidRT with the Android NDK's own clang, sysroot and
# lld for the API level the Smart Pro claims (Android 9, API 28), as both the
# executable target and the shared library an APK would ship in jniLibs, and
# fail on any diagnostic or on an undefined symbol an app process would not
# provide.
#
# The shipped target is the glibc aarch64 `loader` (build-tsp.sh): AndroidRT is
# a glibc program that loads bionic-linked games, so the repository has no
# Gradle or CMake Android project and no APK. This is the Android-toolchain
# proof for that code: every source is compiled with the NDK clang against
# bionic's own headers; the whole program is linked twice — as a position
# independent executable, and as a shared object with -soname and
# --no-undefined, the way an APK's native library is built. A warning here is a
# defect until it is fixed at the source.
#
# The undefined-symbol audit of each .so allows the libraries an Android app
# process always has: libc, libm, libdl, liblog, libandroid, libOpenSLES, libEGL,
# libGLESv1_CM, libGLESv2, libvulkan and libaaudio. Nothing is stubbed, weak
# aliased or faked to satisfy the link.
#
#   ./ndk-check.sh [<ndk-dir>] [abi ...]
#   ANDROID_NDK_HOME=~/ndk/android-ndk-r27c ./ndk-check.sh
#   ./ndk-check.sh ~/ndk/android-ndk-r27c aarch64 x86_64
#   OUT=/tmp/fresh ./ndk-check.sh            # empty output directory
#
# Defaults: $ANDROID_NDK_HOME and the two ABIs the code has assembly for
# (aarch64 and x86_64). No Gradle, SDK or device is needed.
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
SRC="$HERE/src"
NDK=${ANDROID_NDK_HOME:-}
if [ $# -gt 0 ] && [ -d "$1/toolchains/llvm" ]; then
    NDK=$1
    shift
fi
if [ -z "$NDK" ] || [ ! -d "$NDK/toolchains/llvm" ]; then
    echo "ndk-check.sh: set ANDROID_NDK_HOME or pass the NDK directory" >&2
    exit 2
fi
BIN="$NDK/toolchains/llvm/prebuilt/linux-x86_64/bin"
PATH="$BIN:$PATH"
export PATH
READELF="$BIN/llvm-readelf"
NM="$BIN/llvm-nm"

if [ $# -gt 0 ]; then ABIS=$*; else ABIS="aarch64 x86_64"; fi
OUT=${OUT:-${TMPDIR:-/tmp}/androidrt-ndk}
WARN="-Wall -Wextra -Wno-unused-parameter"
# -O2, -fvisibility=hidden and PIC are what an NDK build uses: the check
# compiles the same code the same way, only the target and the C library differ.
FLAGS="-O2 -g0 -std=gnu11 $WARN -fvisibility=hidden -DJUKAHUB_EVDEV -fPIC"
# One object set serves both targets: an Android executable is PIE anyway.
EXE_LINK="-pthread -ldl -lm -Wl,--export-dynamic"
SO_LINK="-shared -pthread -ldl -lm -Wl,-soname,libandroidrt.so -Wl,--no-undefined"

# The libraries every Android app process has: the only NEEDED entries and the
# only symbol versions an undefined symbol may come from.
APP_LIBS="libc.so libm.so libdl.so liblog.so libandroid.so libOpenSLES.so libEGL.so libGLESv1_CM.so libGLESv2.so libvulkan.so libaaudio.so"

# The sources build-tsp.sh links into `loader`.
SRCS="runner.c activity.c androidshim.c inputshim.c looper.c
jnienv.c jnibase.c gmspack.c proc_v8.c jregex.c apkres.c webview.c videoplay.c canvaswindow.c
jnipack_minecraft.c gameactivity.c sdlrun.c gamerunner.c gminput.c godotrun.c
dexvm.c apkzip.c inflate.c apkpng.c apkdraw.c apkmeta.c launchkind.c
wavmix.c oggvorbis.c mp3dec.c device.c evdev.c gamepadmap.c logshim.c openslessim.c
aaudiosim.c surface.c eglpath.c eglpresent.c dlport.c virtualmouse.c
touchoverlay.c shotflash.c elfdyn.c bionicld.c bioniccompat.c bionicpthread.c
sysprops.c vulkan.c vulkanbridge.c bionicjmp.S"

# symbols_of <directory>: the bionic symbols a set of stub libraries exports.
symbols_of() {
    for lib in "$1"/libc.so "$1"/libm.so "$1"/libdl.so; do
        if [ -f "$lib" ]; then
            "$NM" -D --defined-only "$lib" | awk '{print $3}' | sed 's/@.*//'
        fi
    done
}

# audit_so <file> <expected machine> <api-28 symbol file> <newest symbol file>
# prints the shared object's identity and its undefined-symbol audit, and
# returns 1 when the object is not a DYN of the right machine or reaches
# outside the app-process libraries.
#
# A strong undefined symbol must come from a versioned bionic symbol (LIBC*,
# LIBM*, LIBDL*). A weak undefined one does not have to resolve at load; the
# NDK's own compiler runtime (libclang_rt.builtins) uses such a reference to
# libc's API-30 memfd_create, and bionic's headers make API-gated calls weak for
# exactly that reason. A weak symbol must still be a bionic libc/m/dl export at
# some API level, so a real missing function cannot hide in that class.
audit_so() {
    so=$1
    want=$2
    api28=$3
    newest=$4
    hdr=$("$READELF" -h "$so")
    dyn=$("$READELF" -d "$so")
    cls=$(printf '%s\n' "$hdr" | sed -n 's/^ *Class: *//p')
    typ=$(printf '%s\n' "$hdr" | sed -n 's/^ *Type: *//p')
    mach=$(printf '%s\n' "$hdr" | sed -n 's/^ *Machine: *//p')
    soname=$(printf '%s\n' "$dyn" | sed -n 's/.*Library soname: \[\(.*\)\]/\1/p')
    needed=$(printf '%s\n' "$dyn" | sed -n 's/.*Shared library: \[\(.*\)\]/\1/p' | tr '\n' ' ')
    size=$(wc -c < "$so" | tr -d ' ')
    undef=$("$READELF" --dyn-syms "$so" | awk '$7 == "UND" { print $5, $8 }')
    nundef=$(printf '%s' "$undef" | grep -c . || true)
    strong=$(printf '%s\n' "$undef" | awk '$1 != "WEAK"')
    weak=$(printf '%s\n' "$undef" | awk '$1 == "WEAK" { print $2 }')
    vers=$(printf '%s\n' "$strong" | sed -n 's/.*@\([A-Za-z_0-9]*\)$/\1/p' | sort -u)
    weaknames=$(printf '%s\n' "$weak" | sed 's/@.*//' | grep -v '^$' | sort -u | tr '\n' ' ')
    bad=0
    case "$typ" in DYN*) ;; *) echo "  FAIL: $so is not a shared object (Type: $typ)"; bad=1 ;; esac
    [ "$cls" = "ELF64" ] || { echo "  FAIL: $so is $cls, not ELF64"; bad=1; }
    [ "$mach" = "$want" ] || { echo "  FAIL: $so is $mach, not $want"; bad=1; }
    [ "$soname" = "libandroidrt.so" ] || { echo "  FAIL: $so has no libandroidrt.so soname (got '$soname')"; bad=1; }
    for lib in $needed; do
        case " $APP_LIBS " in
            *" $lib "*) ;;
            *) echo "  FAIL: $so needs $lib, which the app-process list does not carry"; bad=1 ;;
        esac
    done
    for v in $vers; do
        case "$v" in
            LIBC*|LIBM*|LIBDL*) ;;
            *) echo "  FAIL: $so leaves a strong undefined symbol in $v"; bad=1 ;;
        esac
    done
    # A strong reference with no version at all is a real hole: it would be
    # resolved by SONAME alone. A weak one is checked for being bionic's.
    for name in $(printf '%s\n' "$strong" | awk '{ print $2 }'); do
        case "$name" in
            *@LIBC*|*@LIBM*|*@LIBDL*) ;;
            *) echo "  FAIL: $so leaves a strong undefined symbol without a bionic version: $name"; bad=1 ;;
        esac
    done
    gated=""
    for name in $weaknames; do
        if ! grep -qx "$name" "$newest"; then
            echo "  FAIL: $so leaves a weak undefined symbol that no bionic libc, libm or libdl exports: $name"
            bad=1
        elif ! grep -qx "$name" "$api28"; then
            gated="$gated $name"
        fi
    done
    echo "  so: $soname, $size bytes, $cls $(printf '%s' "$typ" | sed 's/ .*//') $mach"
    echo "      NEEDED: $(printf '%s' "$needed" | sed 's/ $//')"
    echo "      undefined: $nundef symbol(s); strong in $(printf '%s' "$vers" | tr '\n' ' ')"
    if [ -n "$weaknames" ]; then
        echo "      weak:$(printf ' %s' $weaknames) (bionic-gated:${gated:- none})"
    fi
    return $bad
}

status=0
for abi in $ABIS; do
    case "$abi" in
        aarch64) TARGET=aarch64-linux-android28; MACHINE=AArch64; TRIPLE=aarch64-linux-android ;;
        x86_64)  TARGET=x86_64-linux-android28;  MACHINE="Advanced Micro Devices X86-64"; TRIPLE=x86_64-linux-android ;;
        *) echo "ndk-check.sh: $abi has no assembly in bionicjmp.S" >&2; status=1; continue ;;
    esac
    dir="$OUT/$abi"
    log="$OUT/$abi.log"
    rm -rf "$dir"; mkdir -p "$dir"
    : > "$log"
    echo "== $abi: clang --target=$TARGET ($(clang --version | sed -n '1s/.*clang version \([0-9.]*\).*/\1/p')) =="
    ok=1
    for f in $SRCS; do
        if ! clang --target="$TARGET" $FLAGS -I"$SRC" -c "$SRC/$f" -o "$dir/${f%.*}.o" 2>> "$log"; then
            ok=0
        fi
    done
    if [ "$ok" = 1 ] && clang --target="$TARGET" -fuse-ld=lld -o "$dir/loader" "$dir"/*.o \
            $EXE_LINK 2>> "$log"; then
        exe_ok=ok
    else
        exe_ok=FAILED
        ok=0
    fi
    if [ "$ok" = 1 ] && clang --target="$TARGET" -fuse-ld=lld -o "$dir/libandroidrt.so" "$dir"/*.o \
            $SO_LINK 2>> "$log"; then
        so_ok=ok
    else
        so_ok=FAILED
        ok=0
    fi
    warns=$(grep -c 'warning:' "$log" || true)
    errs=$(grep -c 'error:' "$log" || true)
    echo "  compile: $warns warning(s), $errs error(s); exe link: $exe_ok; so link: $so_ok"
    if [ "$so_ok" = ok ]; then
        stub=$NDK/toolchains/llvm/prebuilt/linux-x86_64/sysroot/usr/lib/$TRIPLE
        newest_api=$(ls "$stub" | grep -E '^[0-9]+$' | sort -n | tail -1)
        symbols_of "$stub/28" > "$dir/syms-api28"
        symbols_of "$stub/$newest_api" > "$dir/syms-newest"
        if ! audit_so "$dir/libandroidrt.so" "$MACHINE" "$dir/syms-api28" "$dir/syms-newest"; then
            ok=0
        fi
    fi
    if [ "$warns" != 0 ] || [ "$errs" != 0 ] || [ "$ok" != 1 ]; then
        sed 's/^/  /' "$log"
        status=1
    fi
done
exit $status
