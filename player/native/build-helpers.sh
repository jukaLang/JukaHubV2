#!/bin/sh
# Build JukaHub's Remote Play helpers from chiaki-ng's libchiaki.
#
# These two binaries are the only native pieces of the PS Remote Play client:
#   chiaki-stream  SDL2 + FFmpeg streamer, driven by a session file
#   chiaki-regist  PS5 pairing handshake (PS4 pairing is Go, in ../psremote_ps4.go)
#
# Native mode also builds a third, optional one, after those two have passed
# their checks:
#   moonlight-stream  the Moonlight (GameStream) streamer for Vibepollo, Apollo,
#                     Sunshine and GeForce Experience PCs, from moonlight-common-c
#                     (a CMake project of its own, moonlight/). Expat, which
#                     moonlight-common-c needs, is built static beside it. A
#                     failure there is reported and leaves the PS helpers as they
#                     are (logs: LOG_DIR/moonlight-*.log); MOONLIGHT_REQUIRED=1
#                     makes it fatal. It is held to the same checks and gets its
#                     own block in BUILDINFO.txt. MOONLIGHT_COMMON_COMMIT pins the
#                     library (a full 40-hex id, fetched by that id and checked);
#                     empty builds the tip of its default branch (master) and says
#                     so, "NOT PINNED", in BUILDINFO.txt and as a warning.
#
# They are built from the upstream chiaki-ng library sources, pinned to a commit,
# and installed into ./bin next to this script (player/native/bin). That is
# where release.sh, package-sdcard.sh and the release workflows pick them up, so
# every TrimUI package carries them as Apps/JukaHub/bin/. Nothing here depends
# on the trimui-chiaki-ng port.
#
# Two ways to build them:
#
#   Native aarch64 — what the release does (JUKAHUB_HELPERS_NATIVE=1)
#       Runs ON an aarch64 Linux machine whose glibc is no newer than the
#       handheld's: the Smart Pro has glibc 2.33 since firmware 1.0.4, and a
#       binary linked against a newer glibc does not even start there. The
#       release builds inside an Ubuntu 20.04 (glibc 2.31) arm64 root, see
#       .github/workflows/remote-play-helpers.yml. OpenSSL, FFmpeg (the H.264
#       and HEVC decoders only), opus, json-c, libevent and miniupnpc are built
#       from pinned, checksum-verified sources into DEPS_PREFIX and linked
#       statically, so the binaries need nothing from the handheld but its C
#       library and its SDL2 — the
#       firmware's SDL2 is the one that knows the display, and it must stay
#       dynamic. They link against
#       SDL2 2.26.1, the version the TrimUI firmware ships, built here only for
#       its headers and soname. The result is verified: no other shared library
#       may be NEEDED, no symbol may need a glibc newer than GLIBC_MAX, and both
#       binaries must start (no arguments -> exit 2, missing input -> exit 3).
#       The binaries are staged in BUILD_DIR and reach ./bin only once every
#       check has passed.
#
#   TG5050 SDK cross build (the default)
#       SDK_ROOT=/opt/sdk-tg5050 ./build-helpers.sh
#       Links the SDK sysroot's FFmpeg/OpenSSL dynamically, so the result needs
#       the matching firmware libraries (Smart Pro S) or libs/brick-stock.
#       chiaki-ng's configure also needs json-c and libevent (with its CMake
#       package files) in that sysroot.
#
# Requirements (both): cmake (>= 3.24 recommended), ninja, git, python3 with
# grpcio-tools and protobuf (nanopb's protoc wrapper) — the exact versions the
# release uses are in helper-build-requirements.txt next to this script. Native
# mode also needs a C compiler, make, perl, pkg-config, curl or wget, xz,
# sha256sum and readelf/objdump; patchelf is used when present.
#
# Every dependency build, chiaki-ng's configure and the compile write their
# output to LOG_DIR (one log per step) instead of the console, which shows one
# line per step. Configuring curl and the libraries runs hundreds of compiler
# probes ("Performing Test HAVE_...", "Looking for fseeko"): the build systems
# asking the compiler what the platform has. They are not tests of this build
# and say nothing until something fails; a failed step prints the end of its
# log (the compiler's own error for a compile) and stops the build.
#
# In native mode the dependency builds run side by side, while chiaki-ng and
# miniupnpc download: each configure runs mostly on one core, so one after the
# other they left most of the machine idle. Each part's lines appear once it
# has finished, in a fixed order. DEPS_PARALLEL=0 builds them one after the
# other, the way to read a dependency's lines as they happen.
#
# Usage: ./build-helpers.sh
#        JOBS=4 ./build-helpers.sh
#        JUKAHUB_HELPERS_NATIVE=1 DEPS_PREFIX=/opt/jukahub-deps ./build-helpers.sh

set -eu

NATIVE_DIR="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
NATIVE_MODE="${JUKAHUB_HELPERS_NATIVE:-0}"
# chiaki-ng moved from streetpea/ to its own organisation; the old URL only
# redirects. The commit below is fetched and checked by its full id either way.
CHIAKI_REPO="${CHIAKI_REPO:-https://github.com/chiaki-ng/chiaki-ng.git}"
CHIAKI_SOURCE="${CHIAKI_SOURCE:-/tmp/chiaki-ng-upstream}"
CHIAKI_COMMIT="${CHIAKI_COMMIT:-a9a2805884cfa83865fdfcc09ca3ddfcd628aa42}"
BUILD_DIR="${BUILD_DIR:-/tmp/jukahub-chiaki-build}"
MINIUPNPC_TAG="${MINIUPNPC_TAG:-miniupnpc_2_2_8}"
# The release tarball is checksum-pinned like every other dependency: the tag
# is not fetched as a mutable git ref. Its SHA-256 is the digest of the GitHub
# archive for the commit the tag names; bump the version and digest together.
MINIUPNPC_TARBALL="miniupnp-$MINIUPNPC_TAG.tar.gz"
MINIUPNPC_SHA256=3d0d49f761f09c1321ceb663d1b008825361d7bd242640c60ae467e82642502a
MINIUPNPC_URL="https://github.com/miniupnp/miniupnp/archive/refs/tags/$MINIUPNPC_TAG.tar.gz"
# moonlight-common-c (GPLv3), for moonlight-stream, pinned to the master tip
# that the helper builds against. The build fetches exactly this commit and
# checks it, with every submodule it records (enet and nanors: the library's
# CMakeLists compiles nanors/rs.c and its obl sources, so a checkout without
# that submodule fails to configure).
MOONLIGHT_COMMON_REPO="${MOONLIGHT_COMMON_REPO:-https://github.com/moonlight-stream/moonlight-common-c.git}"
MOONLIGHT_COMMON_COMMIT="${MOONLIGHT_COMMON_COMMIT:-44e770af3c04c440bca21856785bde3e936bf163}"
MOONLIGHT_COMMON_SOURCE="${MOONLIGHT_COMMON_SOURCE:-/tmp/moonlight-common-c}"
MOONLIGHT_BUILD_DIR="${MOONLIGHT_BUILD_DIR:-/tmp/jukahub-moonlight-build}"
MOONLIGHT_REQUIRED="${MOONLIGHT_REQUIRED:-0}"
# Expat (MIT) is needed only by moonlight-common-c. It is built inside
# build_moonlight so a failure skips only moonlight-stream; logs go to
# LOG_DIR/moonlight-expat-*.log.
EXPAT_VERSION=2.11.0
EXPAT_SHA256=b3e3fcbb629e4d357a9cc0af5b146b85959bcf1cefe87e529d2c0a9234be737f
EXPAT_TARBALL="expat-$EXPAT_VERSION.tar.gz"
EXPAT_URL="https://github.com/libexpat/libexpat/releases/download/R_2_11_0/expat-$EXPAT_VERSION.tar.gz"
OUTPUT_BIN="${OUTPUT_BIN:-$NATIVE_DIR/bin}"
LOG_DIR="${LOG_DIR:-/tmp/jukahub-helper-logs}"
# Why the build stopped, for the CI summary. A part that runs beside others
# (start_part) keeps its own until wait_parts gathers them here.
FAILURE_FILE="$LOG_DIR/failure.txt"
# What fetch_moonlight got ("<commit> pinned" or "<commit> NOT PINNED (...)"),
# a file because the fetch may run in a part of its own (a subshell).
MOONLIGHT_STATE="$LOG_DIR/moonlight-source.txt"
PYTHON="${PYTHON:-$(command -v python3 || echo /usr/bin/python3)}"
if [ -z "${JOBS:-}" ]; then
    JOBS="$(nproc 2>/dev/null || echo 4)"
fi

# Native mode: where the static dependencies are built and installed, and
# whether they build side by side (1) or one after the other (0).
DEPS_PREFIX="${DEPS_PREFIX:-/opt/jukahub-deps}"
DEPS_SRC="${DEPS_SRC:-/tmp/jukahub-deps-src}"
# The tarball unpacks to this folder. It is named here, not where fetch_sources
# runs: that may be a part of its own (a subshell), and build_miniupnpc in the
# parent needs the same path. Set MINIUPNPC_SOURCE to an unpacked checkout to
# build a local copy instead.
MINIUPNPC_SOURCE="${MINIUPNPC_SOURCE:-$DEPS_SRC/miniupnp-$MINIUPNPC_TAG}"
DEPS_PARALLEL="${DEPS_PARALLEL:-1}"
GLIBC_MAX="${GLIBC_MAX:-2.31}"
# Set once fetch_sources has run as one of those side-by-side parts.
SOURCES_FETCHED=0

# Pinned dependency sources. Each digest was published by, or cross-checked
# against, the project or a distribution that verified the release signature;
# fetch() refuses anything else. Bump a version and its digest together.
SDL2_VERSION=2.26.1
SDL2_SHA256=02537cc7ebd74071631038b237ec4bfbb3f4830ba019e569434da33f42373e04
FFMPEG_VERSION=6.1.6
FFMPEG_SHA256=d4fcb164028dd3beee5d92c0ac72e46aac6973c75ea12dc14de07bf8f407370a
OPUS_VERSION=1.5.2
OPUS_SHA256=65c1d2f78b9f2fb20082c38cbe47c951ad5839345876e46941612ee87f9a7ce1
JSONC_VERSION=0.19
JSONC_SHA256=37ad0249902e301bd9052bf712e511fcc6acff4ecaad4b5900aad9ce564e26de
LIBEVENT_VERSION=2.1.13-stable
LIBEVENT_SHA256=f7e9383b8c0baa81b687e5b5eecc01beefaf1b19b64151d95ed61647fe7a315c
# TEST-16/17: OpenSSL 3.5 is an LTS release supported beyond focal's 1.1.1f.
# The digest is the one openssl.org publishes beside the tarball; fetch()
# refuses the source if it does not match.
OPENSSL_VERSION=3.5.9
OPENSSL_SHA256=603f5602e2eef00d77fbd429d34dcd5822bb301757a1bc9cdb24c670f1eb859a
OPENSSL_URL="https://www.openssl.org/source/openssl-$OPENSSL_VERSION.tar.gz"

STAGE="setup"
say() {
    STAGE="$*"
    printf '\n==> %s\n' "$*"
}
# A stop also goes into FAILURE_FILE (LOG_DIR/failure.txt), which the CI job
# shows in its summary; the EXIT trap below covers a command that stops the
# script through set -e without saying why.
die() {
    printf 'build-helpers: %s\n' "$*" >&2
    printf 'build-helpers: %s\n' "$*" >> "$FAILURE_FILE" 2>/dev/null || true
    exit 1
}
on_exit() {
    rc=$?
    # Parts still running when the script stops (it failed while waiting for
    # them) must not build on behind it.
    stop_running_parts
    if [ "$rc" -ne 0 ] && [ ! -s "$FAILURE_FILE" ]; then
        printf 'build-helpers: stopped (exit %s) during "%s"; the job log above says why\n' "$rc" "$STAGE" \
            >> "$FAILURE_FILE" 2>/dev/null || true
    fi
}
trap on_exit EXIT

# The compiler probes a configure prints, left out of what a failure shows.
PROBES='^-- (Performing Test|Looking for|Check size of|Check if|Checking whether|Check whether|Detecting C|Check for working)'

# show_failure LOG prints what matters in a failed step's log: ninja's first
# FAILED: block onwards when there is one (the compiler's own error), else
# the last 60 lines without the compiler probes.
show_failure() {
    echo "---- the end of $1 ----" >&2
    if grep -q '^FAILED: ' "$1"; then
        sed -n '/^FAILED: /,$p' "$1" | head -n 150 >&2
    else
        grep -Ev "$PROBES" "$1" | tail -n 60 >&2
    fi
}

# quietly NAME CMD... runs CMD with its output in LOG_DIR/NAME.log and prints
# one line for it. On failure it shows the end of that log, keeps the same
# text in FAILURE_FILE (the CI job puts it in its summary) and stops.
# CMD runs as an if condition, where set -e is off: it must be one program,
# or a function whose status is its last command's (in_dir), never a
# function of several steps.
quietly() {
    q_name="$1"
    shift
    q_log="$LOG_DIR/$q_name.log"
    q_start="$(date +%s)"
    if "$@" > "$q_log" 2>&1; then
        echo "    $q_name: done in $(( $(date +%s) - q_start )) s"
        return 0
    fi
    show_failure "$q_log" 2>&1 | tee "$FAILURE_FILE" >&2
    die "$q_name failed (whole log: $q_log)"
}

# start_part NAME FUNCTION runs FUNCTION in the background, beside the other
# parts started: its console lines go to LOG_DIR/part-NAME.out (its steps'
# logs stay where quietly puts them) and its reason for stopping to
# LOG_DIR/failure-NAME.txt. Each part must leave nothing behind for the
# others but files: it runs in a subshell. PARTS lists the parts not waited
# for yet, as NAME:PID.
PARTS=""
start_part() {
    sp_name="$1"
    sp_func="$2"
    rm -f "$LOG_DIR/part-$sp_name.out" "$LOG_DIR/failure-$sp_name.txt"
    (
        FAILURE_FILE="$LOG_DIR/failure-$sp_name.txt"
        "$sp_func"
    ) > "$LOG_DIR/part-$sp_name.out" 2>&1 &
    PARTS="$PARTS $sp_name:$!"
}

# wait_parts waits for every part started, in the order they were started,
# prints each one's lines, and stops the build when any of them failed, with
# the reason of every failed part in FAILURE_FILE.
wait_parts() {
    wp_failed=""
    for wp_part in $PARTS; do
        wp_name="${wp_part%%:*}"
        wp_rc=0
        wait "${wp_part##*:}" || wp_rc=$?
        # Waited for, so no longer one for stop_running_parts to stop.
        PARTS="${PARTS# $wp_part}"
        cat "$LOG_DIR/part-$wp_name.out" 2>/dev/null || true
        if [ "$wp_rc" -ne 0 ]; then
            wp_failed="$wp_failed $wp_name"
            {
                if [ -s "$LOG_DIR/failure-$wp_name.txt" ]; then
                    cat "$LOG_DIR/failure-$wp_name.txt"
                else
                    # Stopped by set -e (a git fetch, say), which says
                    # nothing of its own: the end of what the part printed
                    # does.
                    echo "---- the end of what the $wp_name part printed ----"
                    tail -n 15 "$LOG_DIR/part-$wp_name.out"
                    printf 'build-helpers: %s stopped (exit %s)\n' "$wp_name" "$wp_rc"
                fi
            } >> "$FAILURE_FILE" 2>/dev/null || true
        fi
    done
    if [ -n "$wp_failed" ]; then
        die "stopped by:$wp_failed"
    fi
}

# stop_tree PID... sends TERM to each PID and to every process it started,
# found in /proc in one pass. The configures, makes and compilers a part runs
# would not stop on their own when the script does: a script's background jobs
# start with Ctrl-C (SIGINT) ignored, and they keep it ignored.
stop_tree() {
    st_pids="$(for st_stat in /proc/[0-9]*/stat; do
            cat "$st_stat" 2>/dev/null
            echo
        done | awk -v roots="$*" '
            # "PID (COMMAND) STATE PPID ...": COMMAND may hold spaces and
            # parentheses, so PPID is counted from its last ") ".
            NF { rest = $0; sub(/.*\) /, "", rest); split(rest, f, " "); parent[$1] = f[2] }
            END {
                n = split(roots, r, " ")
                for (i = 1; i <= n; i++) want[r[i]] = 1
                do {
                    added = 0
                    for (p in parent)
                        if (!(p in want) && (parent[p] in want)) { want[p] = 1; added = 1 }
                } while (added)
                for (p in want) print p
            }')"
    # shellcheck disable=SC2086 # one PID per word
    kill -TERM $st_pids 2>/dev/null || true
}

# stop_running_parts stops the parts not waited for yet, with everything they
# started, and reaps them, so nothing is left writing into LOG_DIR, DEPS_SRC
# or the prefix behind a script that has stopped.
stop_running_parts() {
    [ -n "$PARTS" ] || return 0
    sr_pids=""
    for sr_part in $PARTS; do
        sr_pids="$sr_pids ${sr_part##*:}"
    done
    PARTS=""
    stop_tree $sr_pids
    for sr_pid in $sr_pids; do
        wait "$sr_pid" 2>/dev/null || true
    done
}

# stop_parts is what Ctrl-C, TERM or HUP do while parts run.
stop_parts() {
    trap '' INT TERM HUP
    stop_running_parts
    exit 130
}

# locked CMD... runs CMD holding DEPS_SRC/.install.lock while parts run side
# by side, so the installs into DEPS_PREFIX take turns: libtool's finish
# step in opus's install runs `ldconfig -n` over the prefix's lib/, which makes
# the same symbolic link SDL2's install makes. Without flock (util-linux), CMD
# simply runs.
locked() {
    if [ "$DEPS_PARALLEL" = "1" ] && command -v flock >/dev/null 2>&1; then
        flock "$DEPS_SRC/.install.lock" "$@"
    else
        "$@"
    fi
}

# in_dir DIR CMD... runs CMD in DIR, in a subshell.
in_dir() {
    ( cd "$1" && shift && exec "$@" )
}

# sha256_ok FILE SHA256
sha256_ok() {
    printf '%s  %s\n' "$2" "$1" | sha256sum -c - >/dev/null 2>&1
}

# fetch FILE SHA256 URL... downloads FILE into DEPS_SRC from the first URL whose
# content has exactly that digest. A cached copy is reused only if it matches.
fetch() {
    file="$1"
    sum="$2"
    shift 2
    dest="$DEPS_SRC/$file"
    if [ -f "$dest" ] && sha256_ok "$dest" "$sum"; then
        return 0
    fi
    for url in "$@"; do
        rm -f "$dest.part"
        echo "fetching $url"
        # Bounded: a stalled mirror must cost a retry or the next URL, not the
        # job's whole timeout.
        if command -v curl >/dev/null 2>&1; then
            curl -fsSL --retry 3 --retry-delay 5 --connect-timeout 30 --max-time 900 \
                -o "$dest.part" "$url" || continue
        else
            wget -q --tries=3 --timeout=30 -O "$dest.part" "$url" || continue
        fi
        if sha256_ok "$dest.part" "$sum"; then
            mv "$dest.part" "$dest"
            return 0
        fi
        echo "checksum mismatch for $url" >&2
    done
    rm -f "$dest.part"
    die "could not fetch $file with sha256 $sum"
}

# ── Native mode: static dependencies ─────────────────────────────────────

build_sdl2() {
    # Only the headers and libSDL2-2.0.so.0's soname are used: the handheld
    # loads its own SDL2 at run time. So no video or audio backend matters, and
    # no rpath may point into DEPS_PREFIX.
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/sdl2.pc" ]; then
        return 0
    fi
    say "SDL2 $SDL2_VERSION (link target only)"
    fetch "SDL2-$SDL2_VERSION.tar.gz" "$SDL2_SHA256" \
        "https://www.libsdl.org/release/SDL2-$SDL2_VERSION.tar.gz" \
        "https://github.com/libsdl-org/SDL/releases/download/release-$SDL2_VERSION/SDL2-$SDL2_VERSION.tar.gz"
    rm -rf "$DEPS_SRC/SDL2-$SDL2_VERSION" "$DEPS_SRC/sdl2-build"
    tar -xzf "$DEPS_SRC/SDL2-$SDL2_VERSION.tar.gz" -C "$DEPS_SRC"
    quietly sdl2-configure cmake -S "$DEPS_SRC/SDL2-$SDL2_VERSION" -B "$DEPS_SRC/sdl2-build" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$DEPS_PREFIX" \
        -DCMAKE_INSTALL_LIBDIR=lib \
        -DSDL_SHARED=ON -DSDL_STATIC=OFF -DSDL_TEST=OFF -DSDL_RPATH=OFF
    quietly sdl2-build cmake --build "$DEPS_SRC/sdl2-build" -j "$JOBS"
    quietly sdl2-install locked cmake --install "$DEPS_SRC/sdl2-build"
}

# build_openssl builds a supported LTS into DEPS_PREFIX, no-shared, so none
# of the helpers needs libcrypto.so on the handheld. The root's libssl-dev is
# only there for the configure tools; CMAKE_PREFIX_PATH and OPENSSL_ROOT_DIR
# below make every helper find this one instead.
build_openssl() {
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/openssl.pc" ]; then
        return 0
    fi
    say "OpenSSL $OPENSSL_VERSION (static)"
    fetch "openssl-$OPENSSL_VERSION.tar.gz" "$OPENSSL_SHA256" "$OPENSSL_URL"
    rm -rf "$DEPS_SRC/openssl-$OPENSSL_VERSION" "$DEPS_SRC/openssl-build"
    tar -xzf "$DEPS_SRC/openssl-$OPENSSL_VERSION.tar.gz" -C "$DEPS_SRC"
    (
        cd "$DEPS_SRC/openssl-$OPENSSL_VERSION"
        CFLAGS=-fPIC ./Configure no-shared no-tests \
            --prefix="$DEPS_PREFIX" --libdir="$DEPS_PREFIX/lib" \
            --openssldir="$DEPS_PREFIX/ssl"
        quietly openssl-build make -j "$JOBS"
        quietly openssl-install locked make install_sw
    )
    if [ ! -f "$DEPS_PREFIX/lib/libcrypto.a" ]; then
        die "OpenSSL $OPENSSL_VERSION installed no lib/libcrypto.a under $DEPS_PREFIX"
    fi
}

build_opus() {
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/opus.pc" ]; then
        return 0
    fi
    say "opus $OPUS_VERSION (static)"
    fetch "opus-$OPUS_VERSION.tar.gz" "$OPUS_SHA256" \
        "https://downloads.xiph.org/releases/opus/opus-$OPUS_VERSION.tar.gz" \
        "https://ftp.osuosl.org/pub/xiph/releases/opus/opus-$OPUS_VERSION.tar.gz"
    rm -rf "$DEPS_SRC/opus-$OPUS_VERSION"
    tar -xzf "$DEPS_SRC/opus-$OPUS_VERSION.tar.gz" -C "$DEPS_SRC"
    src="$DEPS_SRC/opus-$OPUS_VERSION"
    quietly opus-configure in_dir "$src" ./configure --prefix="$DEPS_PREFIX" --libdir="$DEPS_PREFIX/lib" \
        --enable-static --disable-shared --with-pic \
        --disable-doc --disable-extra-programs
    quietly opus-build make -C "$src" -j "$JOBS"
    quietly opus-install locked make -C "$src" install
}

build_ffmpeg() {
    # Decoders and swscale only: the helper decodes the console's H.264 or HEVC
    # stream and converts odd pixel formats, nothing else. --disable-autodetect
    # keeps every optional system library (zlib, VA-API, X11...) out, so the
    # static archives pull in nothing the handheld might lack.
    #
    # libavformat is built too, with no demuxer, muxer or protocol in it:
    # chiaki-ng's configure asks for it (find_package(FFMPEG ...) names
    # avformat, and CHIAKI_ENABLE_FFMPEG_DECODER=ON stops the configure with
    # "Could NOT find FFMPEG (missing: avformat)" without it), although the
    # decoder never opens a container. Static and empty, it adds next to
    # nothing to the binaries and no NEEDED library.
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/libavcodec.pc" ] && [ -f "$DEPS_PREFIX/lib/pkgconfig/libavformat.pc" ]; then
        return 0
    fi
    say "FFmpeg $FFMPEG_VERSION (static, H.264 + HEVC decoders, swscale, an empty avformat)"
    fetch "ffmpeg-$FFMPEG_VERSION.tar.xz" "$FFMPEG_SHA256" \
        "https://ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz" \
        "https://www.ffmpeg.org/releases/ffmpeg-$FFMPEG_VERSION.tar.xz"
    rm -rf "$DEPS_SRC/ffmpeg-$FFMPEG_VERSION"
    tar -xJf "$DEPS_SRC/ffmpeg-$FFMPEG_VERSION.tar.xz" -C "$DEPS_SRC"
    src="$DEPS_SRC/ffmpeg-$FFMPEG_VERSION"
    quietly ffmpeg-configure in_dir "$src" ./configure --prefix="$DEPS_PREFIX" --libdir="$DEPS_PREFIX/lib" \
        --enable-static --disable-shared --enable-pic \
        --disable-programs --disable-doc --disable-debug \
        --disable-autodetect --disable-network --disable-everything \
        --disable-avdevice --disable-avfilter \
        --disable-swresample --disable-postproc \
        --enable-decoder=h264 --enable-decoder=hevc \
        --enable-parser=h264 --enable-parser=hevc \
        --enable-pthreads
    quietly ffmpeg-build make -C "$src" -j "$JOBS"
    quietly ffmpeg-install locked make -C "$src" install
}

build_jsonc() {
    # chiaki-lib's PSN code needs json-c. Built with CMake so both a
    # find_package(json-c CONFIG) and a pkg-config lookup find the static one.
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/json-c.pc" ]; then
        return 0
    fi
    say "json-c $JSONC_VERSION (static)"
    fetch "json-c-$JSONC_VERSION.tar.gz" "$JSONC_SHA256" \
        "https://s3.amazonaws.com/json-c_releases/releases/json-c-$JSONC_VERSION.tar.gz"
    rm -rf "$DEPS_SRC/json-c-$JSONC_VERSION" "$DEPS_SRC/json-c-build"
    tar -xzf "$DEPS_SRC/json-c-$JSONC_VERSION.tar.gz" -C "$DEPS_SRC"
    quietly json-c-configure cmake -S "$DEPS_SRC/json-c-$JSONC_VERSION" -B "$DEPS_SRC/json-c-build" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$DEPS_PREFIX" \
        -DCMAKE_INSTALL_LIBDIR=lib -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
        -DBUILD_SHARED_LIBS=OFF -DBUILD_STATIC_LIBS=ON \
        -DBUILD_TESTING=OFF -DBUILD_APPS=OFF -DDISABLE_WERROR=ON
    quietly json-c-build cmake --build "$DEPS_SRC/json-c-build" -j "$JOBS"
    quietly json-c-install locked cmake --install "$DEPS_SRC/json-c-build"
}

# libevent_cmake_dir prints the folder holding a libevent CMake package file
# that find_package(libevent) can see (the lowercase names), or nothing.
libevent_cmake_dir() {
    for le_name in libevent-config.cmake libeventConfig.cmake; do
        le_found="$(find "$DEPS_PREFIX" -name "$le_name" -print 2>/dev/null | head -n 1)"
        if [ -n "$le_found" ]; then
            dirname "$le_found"
            return 0
        fi
    done
}

# build_miniupnpc installs the checksum-pinned tarball's source into
# DEPS_PREFIX as a static library, the same way the other dependencies are
# installed. chiaki-ng then finds it through pkg-config
# (pkg_search_module(MINIUPNPC REQUIRED miniupnpc) in its lib/CMakeLists.txt)
# and its FetchContent never runs (TEST-17). Called only after fetch_sources has
# unpacked the tarball.
build_miniupnpc() {
    if [ -f "$DEPS_PREFIX/lib/pkgconfig/miniupnpc.pc" ]; then
        return 0
    fi
    # The pinned GitHub archive holds several projects side by side
    # (miniupnpc, miniupnpc-async, miniupnpc-libevent, miniupnpd, ...):
    # miniupnpc's CMake project is in its miniupnpc/ directory, with no
    # CMakeLists.txt at the archive root. A standalone release tarball would
    # have one at its root, so both layouts are accepted.
    mu_source="$MINIUPNPC_SOURCE"
    if [ ! -f "$mu_source/CMakeLists.txt" ]; then
        mu_source="$MINIUPNPC_SOURCE/miniupnpc"
    fi
    if [ ! -f "$mu_source/CMakeLists.txt" ]; then
        die "miniupnpc source is missing at $MINIUPNPC_SOURCE (no CMakeLists.txt there or in its miniupnpc/ directory)"
    fi
    say "miniupnpc $MINIUPNPC_TAG (static)"
    rm -rf "$DEPS_SRC/miniupnpc-build"
    quietly miniupnpc-configure cmake -S "$mu_source" -B "$DEPS_SRC/miniupnpc-build" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$DEPS_PREFIX" \
        -DCMAKE_INSTALL_LIBDIR=lib -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
        -DUPNPC_BUILD_STATIC=ON -DUPNPC_BUILD_SHARED=OFF \
        -DUPNPC_BUILD_TESTS=OFF -DUPNPC_BUILD_SAMPLE=OFF -DUPNPC_NO_INSTALL=OFF
    quietly miniupnpc-build cmake --build "$DEPS_SRC/miniupnpc-build" -j "$JOBS"
    quietly miniupnpc-install locked cmake --install "$DEPS_SRC/miniupnpc-build"
    if [ ! -f "$DEPS_PREFIX/lib/pkgconfig/miniupnpc.pc" ]; then
        die "miniupnpc installed no lib/pkgconfig/miniupnpc.pc under $DEPS_PREFIX"
    fi
}

build_libevent() {
    # chiaki-lib asks CMake for libevent (find_package(libevent) in the pinned
    # commit's lib/CMakeLists.txt; its PSN hole punching runs on libevent), and
    # its configure stops without it. Built with CMake, static and
    # position-independent like the others; its OpenSSL part links the static
    # OpenSSL built into DEPS_PREFIX, so the helpers NEED nothing new whichever
    # part chiaki-lib links. 2.1.13-stable's tarball digest is checked against
    # the release asset (TEST-17).
    #
    # libevent installs its CMake package as LibeventConfig.cmake, while
    # find_package(libevent) looks for libeventConfig.cmake or
    # libevent-config.cmake, and a case-sensitive file system has neither. The
    # two small files written below under the lowercase names load libevent's
    # own. They also set LIBEVENT_STATIC_LINK (and chiaki-ng's configure gets
    # it too): 2.1.12's package already defaults to the static libraries when
    # no shared ones were built, but an older or a both-kinds libevent would
    # look for shared ones, find none and stop the configure with "does not
    # contain a core component".
    if [ -n "$(libevent_cmake_dir)" ] && [ -f "$DEPS_PREFIX/lib/libevent_core.a" ]; then
        return 0
    fi
    say "libevent $LIBEVENT_VERSION (static)"
    fetch "libevent-$LIBEVENT_VERSION.tar.gz" "$LIBEVENT_SHA256" \
        "https://github.com/libevent/libevent/releases/download/release-$LIBEVENT_VERSION/libevent-$LIBEVENT_VERSION.tar.gz" \
        "http://deb.debian.org/debian/pool/main/libe/libevent/libevent_$LIBEVENT_VERSION.orig.tar.gz"
    rm -rf "$DEPS_SRC/libevent-$LIBEVENT_VERSION" "$DEPS_SRC/libevent-build"
    tar -xzf "$DEPS_SRC/libevent-$LIBEVENT_VERSION.tar.gz" -C "$DEPS_SRC"
    # CMAKE_POLICY_VERSION_MINIMUM: 2.1.12 asks for CMake 3.1, which CMake 4
    # refuses without it (3.31, the pinned one, only warns).
    quietly libevent-configure cmake -S "$DEPS_SRC/libevent-$LIBEVENT_VERSION" -B "$DEPS_SRC/libevent-build" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$DEPS_PREFIX" \
        -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
        -DEVENT__LIBRARY_TYPE=STATIC \
        -DEVENT__DISABLE_TESTS=ON -DEVENT__DISABLE_REGRESS=ON \
        -DEVENT__DISABLE_SAMPLES=ON -DEVENT__DISABLE_BENCHMARK=ON \
        -DOPENSSL_ROOT_DIR="$DEPS_PREFIX" -DOPENSSL_USE_STATIC_LIBS=TRUE
    quietly libevent-build cmake --build "$DEPS_SRC/libevent-build" -j "$JOBS"
    quietly libevent-install locked cmake --install "$DEPS_SRC/libevent-build"
    if [ ! -f "$DEPS_PREFIX/lib/libevent_core.a" ]; then
        die "libevent $LIBEVENT_VERSION installed no lib/libevent_core.a under $DEPS_PREFIX"
    fi
    if [ -n "$(libevent_cmake_dir)" ]; then
        echo "    libevent's CMake package: $(libevent_cmake_dir)"
        return 0
    fi
    upper="$(find "$DEPS_PREFIX" -name LibeventConfig.cmake -print | head -n 1)"
    if [ -z "$upper" ]; then
        die "libevent $LIBEVENT_VERSION installed no CMake package file under $DEPS_PREFIX"
    fi
    dir="$(dirname "$upper")"
    cat > "$dir/libevent-config.cmake" <<'EOF'
# Written by JukaHub's player/native/build-helpers.sh: libevent installs its
# package as LibeventConfig.cmake, which find_package(libevent) does not find
# on a case-sensitive file system. Only libevent's static libraries were built.
if(NOT DEFINED LIBEVENT_STATIC_LINK)
  set(LIBEVENT_STATIC_LINK TRUE)
endif()
include("${CMAKE_CURRENT_LIST_DIR}/LibeventConfig.cmake")
# The same results under the package name the caller used.
set(libevent_LIBRARIES ${LIBEVENT_LIBRARIES})
set(libevent_INCLUDE_DIRS ${LIBEVENT_INCLUDE_DIRS})
EOF
    if [ -f "$dir/LibeventConfigVersion.cmake" ]; then
        printf '%s\n' '# Written by build-helpers.sh beside libevent-config.cmake.' \
            'include("${CMAKE_CURRENT_LIST_DIR}/LibeventConfigVersion.cmake")' \
            > "$dir/libevent-config-version.cmake"
    fi
    echo "    libevent's CMake package: $dir (lowercase names added)"
}

# ── Native mode: verification ────────────────────────────────────────────

# version_le A B: true when version A <= B.
version_le() {
    [ "$(printf '%s\n%s\n' "$1" "$2" | sort -V | head -n 1)" = "$1" ]
}

# glibc_max FILE prints the newest GLIBC_x.y symbol version FILE needs.
glibc_max() {
    objdump -T "$1" | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/GLIBC_//' | sort -uV | tail -n 1
}

needed_libs() {
    readelf -d "$1" | sed -n 's/.*(NEEDED).*\[\(.*\)\].*/\1/p'
}

# expect_exit CODE BINARY ARGS... runs BINARY with every symbol bound up front,
# so a missing one fails here instead of on the handheld.
expect_exit() {
    want="$1"
    shift
    rc=0
    LD_BIND_NOW=1 LD_LIBRARY_PATH="$DEPS_PREFIX/lib" "$@" >/dev/null 2>&1 || rc=$?
    if [ "$rc" != "$want" ]; then
        die "smoke test: '$*' exited with $rc, expected $want"
    fi
    echo "smoke test: '$*' -> $rc"
}

# verify_native checks the staged binaries in STAGE_DIR and writes
# STAGE_DIR/BUILDINFO.txt; only a build that passes is copied into OUTPUT_BIN.
verify_native() {
    say "Verifying the helpers"
    report="$STAGE_DIR/BUILDINFO.txt"
    {
        echo "JukaHub Remote Play helpers"
        echo "built:      $(date -u +%Y-%m-%dT%H:%M:%SZ)"
        echo "build root: Ubuntu focal snapshot ${BUILD_ROOT_SNAPSHOT:-not named}"
        echo "chiaki-ng:  $CHIAKI_REPO @ $CHIAKI_COMMIT"
        echo "miniupnpc:  $MINIUPNPC_TAG from $MINIUPNPC_URL sha256 $MINIUPNPC_SHA256 (static, DEPS_PREFIX)"
        echo "FFmpeg:     $FFMPEG_VERSION (static: h264, hevc, swscale; avformat without formats)"
        echo "opus:       $OPUS_VERSION (static)"
        echo "json-c:     $JSONC_VERSION (static)"
        echo "libevent:   $LIBEVENT_VERSION (static)"
        echo "OpenSSL:    $OPENSSL_VERSION from $OPENSSL_URL sha256 $OPENSSL_SHA256 (static)"
        echo "curl:       chiaki-ng's third-party/curl submodule, static"
        echo "SDL2:       $SDL2_VERSION headers; the handheld's own libSDL2-2.0.so.0 at run time"
        echo "compiler:   $(cc --version 2>/dev/null | head -n 1)"
        echo "build libc: $(ldd --version 2>/dev/null | head -n 1)"
        # Every FetchContent source is already local and the configure is
        # fully disconnected, so there is nothing to list here. The line is
        # kept as a promise in BUILDINFO, not a directory scan that would
        # report the local source symlinks as if they had been downloaded.
        echo "fetched by the configure: none (FETCHCONTENT_FULLY_DISCONNECTED=ON)"
    } > "$report"
    for name in chiaki-stream chiaki-regist; do
        bin="$STAGE_DIR/$name"
        if readelf -d "$bin" | grep -Eq '\((RPATH|RUNPATH)\)'; then
            if command -v patchelf >/dev/null 2>&1; then
                patchelf --remove-rpath "$bin"
            else
                die "$name carries an rpath and patchelf is not installed to remove it"
            fi
        fi
        needed="$(needed_libs "$bin" | tr '\n' ' ')"
        for lib in $needed; do
            case "$lib" in
                libSDL2-2.0.so.0|libc.so.6|libm.so.6|libpthread.so.0|libdl.so.2|librt.so.1|libgcc_s.so.1|ld-linux-aarch64.so.1) ;;
                *) die "$name needs $lib, which the handheld may not have: a dependency was linked dynamically" ;;
            esac
        done
        max="$(glibc_max "$bin")"
        if [ -z "$max" ] || ! version_le "$max" "$GLIBC_MAX"; then
            die "$name needs GLIBC_${max:-?}, newer than GLIBC_$GLIBC_MAX"
        fi
        {
            echo ""
            echo "$name"
            echo "  sha256:     $(sha256sum "$bin" | cut -d' ' -f1)"
            echo "  size:       $(wc -c < "$bin" | tr -d ' ') bytes"
            echo "  needs:      $needed"
            echo "  glibc max:  GLIBC_$max (limit GLIBC_$GLIBC_MAX)"
        } >> "$report"
    done
    expect_exit 2 "$STAGE_DIR/chiaki-stream"
    expect_exit 3 "$STAGE_DIR/chiaki-stream" "$DEPS_SRC/no-such-session.conf"
    expect_exit 2 "$STAGE_DIR/chiaki-regist"
    expect_exit 3 "$STAGE_DIR/chiaki-regist" "$DEPS_SRC/no-such-input.conf" "$DEPS_SRC/no-such-result.conf"
    cat "$report"
}

# ── chiaki-ng's configure: what a failure shows ──────────────────────────

# explain_configure_failure LOG prints the end of the configure log, then the
# lines of chiaki-ng's CMake files each error points at, then every package
# and option those files name: one failed run then shows all the pinned commit
# asks for, not only the first thing missing.
explain_configure_failure() {
    show_failure "$1"
    grep -o 'CMake Error at [^ ]*:[0-9][0-9]*' "$1" | sed 's/^CMake Error at //' | sort -u |
        while IFS= read -r e_at; do
            e_file="${e_at%:*}"
            e_line="${e_at##*:}"
            case "$e_file" in
                /*) ;;
                *) e_file="$CHIAKI_SOURCE/$e_file" ;;
            esac
            [ -f "$e_file" ] || continue
            echo "---- around $e_at ----" >&2
            awk -v at="$e_line" 'NR >= at - 15 && NR <= at + 5 { printf "%5d%s %s\n", NR, (NR == at ? ">" : " "), $0 }' \
                "$e_file" >&2
        done
    echo "---- what chiaki-ng's CMake files ask for ----" >&2
    ( cd "$CHIAKI_SOURCE" &&
        grep -nE '^[[:space:]]*(find_package|find_library|find_path|pkg_check_modules|pkg_search_module|option|cmake_dependent_option)[[:space:]]*\(' \
            CMakeLists.txt lib/CMakeLists.txt ) >&2 || true
}

# ── Sources: chiaki-ng and miniupnpc ─────────────────────────────────────

# fetch_sources puts chiaki-ng (with the submodules the helpers build) and
# miniupnpc at their pinned commits, each fetched by its full id and checked
# against all of it. A transfer that stalls (under 1 KB/s for a minute) fails
# instead of holding the build until its time runs out.
fetch_sources() {
    GIT_HTTP_LOW_SPEED_LIMIT=1000
    GIT_HTTP_LOW_SPEED_TIME=60
    export GIT_HTTP_LOW_SPEED_LIMIT GIT_HTTP_LOW_SPEED_TIME
    if [ ! -d "$CHIAKI_SOURCE/.git" ]; then
        mkdir -p "$CHIAKI_SOURCE"
        git -C "$CHIAKI_SOURCE" init -q
        git -C "$CHIAKI_SOURCE" remote add origin "$CHIAKI_REPO"
    fi
    # The build edits two of chiaki-ng's files (the hook in the top-level
    # CMakeLists.txt, the curl target in lib/CMakeLists.txt); put both back
    # first so a reused checkout can move to another commit and never stacks
    # edits.
    for tracked in CMakeLists.txt lib/CMakeLists.txt; do
        git -C "$CHIAKI_SOURCE" checkout -q -- "$tracked" 2>/dev/null || true
    done
    if [ "$(git -C "$CHIAKI_SOURCE" rev-parse HEAD 2>/dev/null || true)" != "$CHIAKI_COMMIT" ]; then
        git -C "$CHIAKI_SOURCE" fetch -q --depth 1 origin "$CHIAKI_COMMIT"
        git -C "$CHIAKI_SOURCE" checkout -q --detach "$CHIAKI_COMMIT"
    fi
    if [ "$(git -C "$CHIAKI_SOURCE" rev-parse HEAD)" != "$CHIAKI_COMMIT" ]; then
        die "chiaki-ng checkout is not at $CHIAKI_COMMIT"
    fi
    git -C "$CHIAKI_SOURCE" submodule update --init --depth 1 \
        third-party/curl third-party/nanopb third-party/gf-complete third-party/jerasure

    # miniupnpc, from the release tarball whose digest is pinned above
    # (TEST-17). The cross build uses the SDK's copy, so this is native only.
    # The default source is re-unpacked on every build, so a stale or modified
    # tree cannot bypass the digest check; a caller-supplied MINIUPNPC_SOURCE
    # is a local checkout and is used as it is.
    if [ "$NATIVE_MODE" = "1" ]; then
        if [ "$MINIUPNPC_SOURCE" = "$DEPS_SRC/miniupnp-$MINIUPNPC_TAG" ]; then
            mkdir -p "$DEPS_SRC"
            fetch "$MINIUPNPC_TARBALL" "$MINIUPNPC_SHA256" "$MINIUPNPC_URL"
            rm -rf "$MINIUPNPC_SOURCE"
            tar -xzf "$DEPS_SRC/$MINIUPNPC_TARBALL" -C "$DEPS_SRC"
        elif [ ! -f "$MINIUPNPC_SOURCE/miniupnpc/CMakeLists.txt" ]; then
            die "miniupnpc source is missing at $MINIUPNPC_SOURCE (the local checkout has no miniupnpc/CMakeLists.txt)"
        fi
        if [ ! -f "$MINIUPNPC_SOURCE/miniupnpc/CMakeLists.txt" ]; then
            die "miniupnpc source is missing at $MINIUPNPC_SOURCE (the verified tarball did not unpack it)"
        fi
    fi
}

# fetch_moonlight puts moonlight-common-c, with all its submodules (enet and
# nanors), at
# MOONLIGHT_COMMON_COMMIT (or the default branch's tip when that is empty) and
# writes what it got to MOONLIGHT_STATE. It never stops the build: on any
# trouble it returns 1 with the reason in LOG_DIR/moonlight-fetch.log, and
# moonlight-stream is then skipped. (Called as a condition, so set -e is off in
# here: every step checks its own result.)
fetch_moonlight() {
    rm -f "$MOONLIGHT_STATE"
    fm_log="$LOG_DIR/moonlight-fetch.log"
    : > "$fm_log"
    fm_want="$MOONLIGHT_COMMON_COMMIT"
    if [ -n "$fm_want" ] && ! printf '%s\n' "$fm_want" | grep -Eqx '[0-9a-f]{40}'; then
        echo "MOONLIGHT_COMMON_COMMIT must be a full 40-hex commit id, or empty; it is '$fm_want'" >> "$fm_log"
        return 1
    fi
    if [ ! -d "$MOONLIGHT_COMMON_SOURCE/.git" ]; then
        { mkdir -p "$MOONLIGHT_COMMON_SOURCE" &&
            git -C "$MOONLIGHT_COMMON_SOURCE" init -q &&
            git -C "$MOONLIGHT_COMMON_SOURCE" remote add origin "$MOONLIGHT_COMMON_REPO"; } >> "$fm_log" 2>&1 || return 1
    fi
    git -C "$MOONLIGHT_COMMON_SOURCE" remote set-url origin "$MOONLIGHT_COMMON_REPO" >> "$fm_log" 2>&1 || return 1
    if [ -z "$fm_want" ]; then
        { git -C "$MOONLIGHT_COMMON_SOURCE" fetch -q --depth 1 origin HEAD &&
            git -C "$MOONLIGHT_COMMON_SOURCE" checkout -q --detach FETCH_HEAD; } >> "$fm_log" 2>&1 || return 1
    elif [ "$(git -C "$MOONLIGHT_COMMON_SOURCE" rev-parse HEAD 2>/dev/null || true)" != "$fm_want" ]; then
        { git -C "$MOONLIGHT_COMMON_SOURCE" fetch -q --depth 1 origin "$fm_want" &&
            git -C "$MOONLIGHT_COMMON_SOURCE" checkout -q --detach "$fm_want"; } >> "$fm_log" 2>&1 || return 1
    fi
    fm_have="$(git -C "$MOONLIGHT_COMMON_SOURCE" rev-parse HEAD 2>> "$fm_log" || true)"
    if ! printf '%s\n' "$fm_have" | grep -Eqx '[0-9a-f]{40}' || { [ -n "$fm_want" ] && [ "$fm_have" != "$fm_want" ]; }; then
        echo "moonlight-common-c checkout is at '$fm_have', not ${fm_want:-a commit}" >> "$fm_log"
        return 1
    fi
    # Every submodule at the commit the superproject records: enet, and
    # nanors (rs.c and its deps/obl sources), which moonlight-common-c's
    # CMakeLists compiles into the library.
    git -C "$MOONLIGHT_COMMON_SOURCE" submodule update --init --recursive --depth 1 >> "$fm_log" 2>&1 || return 1
    if [ ! -f "$MOONLIGHT_COMMON_SOURCE/CMakeLists.txt" ] || [ ! -f "$MOONLIGHT_COMMON_SOURCE/enet/CMakeLists.txt" ] ||
        [ ! -f "$MOONLIGHT_COMMON_SOURCE/nanors/rs.c" ] || [ ! -f "$MOONLIGHT_COMMON_SOURCE/nanors/deps/obl/oblas_common.c" ] ||
        [ ! -f "$MOONLIGHT_COMMON_SOURCE/nanors/deps/obl/oblas_lite.c" ]; then
        echo "moonlight-common-c at $fm_have is missing CMakeLists.txt, enet or nanors sources" >> "$fm_log"
        return 1
    fi
    if [ -n "$fm_want" ]; then
        printf '%s pinned\n' "$fm_have" > "$MOONLIGHT_STATE"
    else
        printf '%s NOT PINNED (master tip on %s)\n' "$fm_have" "$(date -u +%Y-%m-%d)" > "$MOONLIGHT_STATE"
    fi
}

# fetch_moonlight_note: fetch_moonlight in native mode, with one line for the
# console. Never fails.
fetch_moonlight_note() {
    [ "$NATIVE_MODE" = "1" ] || return 0
    if fetch_moonlight; then
        echo "    moonlight-common-c: $(cat "$MOONLIGHT_STATE")"
    else
        echo "    moonlight-common-c: not fetched, moonlight-stream will be skipped (log: $LOG_DIR/moonlight-fetch.log)"
        tail -n 5 "$LOG_DIR/moonlight-fetch.log" 2>/dev/null | sed 's/^/        /' || true
    fi
}

# fetch_sources_part: fetch_sources as a part beside the dependency builds,
# with a heading of its own for its lines; moonlight-common-c comes along.
fetch_sources_part() {
    say "Fetching chiaki-ng $CHIAKI_COMMIT, miniupnpc $MINIUPNPC_TAG and moonlight-common-c ${MOONLIGHT_COMMON_COMMIT:-(master tip)}"
    fetch_sources
    fetch_moonlight_note
}

# ── moonlight-stream (native mode, optional) ─────────────────────────────

# ml_fail STEP [LOG] notes the step that failed (ML_FAILED) and shows the end
# of its log; returns 1.
ml_fail() {
    ML_FAILED="$1"
    if [ -n "${2:-}" ] && [ -f "$2" ]; then
        show_failure "$2"
    fi
    return 1
}

# ml_expect_exit CODE BINARY ARGS...: expect_exit for moonlight-stream, which
# reports instead of stopping the build.
ml_expect_exit() {
    me_want="$1"
    shift
    me_rc=0
    LD_BIND_NOW=1 LD_LIBRARY_PATH="$DEPS_PREFIX/lib" "$@" >/dev/null 2>&1 || me_rc=$?
    if [ "$me_rc" != "$me_want" ]; then
        echo "smoke test: '$*' exited with $me_rc, expected $me_want" >&2
        return 1
    fi
    echo "smoke test: '$*' -> $me_rc"
}

# build_moonlight_expat builds Expat as a static library into DEPS_PREFIX for
# moonlight-common-c. It returns 1 (with ML_FAILED set by ml_fail) on any
# trouble and never stops the build itself, so only moonlight-stream is skipped.
ml_fetch_expat() {
    ml_expat_file="$DEPS_SRC/$EXPAT_TARBALL"
    ml_expat_fetch_log="$LOG_DIR/moonlight-expat-fetch.log"
    : > "$ml_expat_fetch_log"
    if [ -f "$ml_expat_file" ] && sha256_ok "$ml_expat_file" "$EXPAT_SHA256"; then
        return 0
    fi
    rm -f "$ml_expat_file.part"
    echo "fetching $EXPAT_URL" >> "$ml_expat_fetch_log"
    if command -v curl >/dev/null 2>&1; then
        curl -fsSL --retry 3 --retry-delay 5 --connect-timeout 30 --max-time 900 \
            -o "$ml_expat_file.part" "$EXPAT_URL" >> "$ml_expat_fetch_log" 2>&1 || return 1
    else
        wget -q --tries=3 --timeout=30 -O "$ml_expat_file.part" "$EXPAT_URL" \
            >> "$ml_expat_fetch_log" 2>&1 || return 1
    fi
    if ! sha256_ok "$ml_expat_file.part" "$EXPAT_SHA256"; then
        echo "checksum mismatch for $EXPAT_URL" >> "$ml_expat_fetch_log"
        rm -f "$ml_expat_file.part"
        return 1
    fi
    mv "$ml_expat_file.part" "$ml_expat_file" >> "$ml_expat_fetch_log" 2>&1 || return 1
}

build_moonlight_expat() {
    if [ -f "$DEPS_PREFIX/lib/libexpat.a" ] && [ -f "$DEPS_PREFIX/include/expat.h" ]; then
        return 0
    fi
    rm -f "$LOG_DIR/moonlight-expat-fetch.log" "$LOG_DIR/moonlight-expat-configure.log" \
        "$LOG_DIR/moonlight-expat-build.log" "$LOG_DIR/moonlight-expat-install.log"
    if ! ml_fetch_expat; then
        ml_fail "fetching Expat $EXPAT_VERSION" "$LOG_DIR/moonlight-expat-fetch.log"
        return 1
    fi
    rm -rf "$DEPS_SRC/expat-$EXPAT_VERSION" "$DEPS_SRC/expat-build"
    if ! tar -xzf "$DEPS_SRC/$EXPAT_TARBALL" -C "$DEPS_SRC" \
        > "$LOG_DIR/moonlight-expat-configure.log" 2>&1; then
        ml_fail "unpacking Expat $EXPAT_VERSION" "$LOG_DIR/moonlight-expat-configure.log"
        return 1
    fi
    if ! cmake -S "$DEPS_SRC/expat-$EXPAT_VERSION" -B "$DEPS_SRC/expat-build" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DCMAKE_INSTALL_PREFIX="$DEPS_PREFIX" \
        -DCMAKE_INSTALL_LIBDIR=lib -DCMAKE_POSITION_INDEPENDENT_CODE=ON \
        -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
        -DEXPAT_SHARED_LIBS=OFF -DEXPAT_BUILD_TOOLS=OFF -DEXPAT_BUILD_EXAMPLES=OFF \
        -DEXPAT_BUILD_TESTS=OFF -DEXPAT_BUILD_FUZZERS=OFF -DEXPAT_BUILD_DOCS=OFF \
        -DEXPAT_BUILD_PKGCONFIG=ON -DEXPAT_ENABLE_INSTALL=ON \
        >> "$LOG_DIR/moonlight-expat-configure.log" 2>&1; then
        ml_fail "configuring Expat $EXPAT_VERSION" "$LOG_DIR/moonlight-expat-configure.log"
        return 1
    fi
    if ! cmake --build "$DEPS_SRC/expat-build" -j "$JOBS" \
        > "$LOG_DIR/moonlight-expat-build.log" 2>&1; then
        ml_fail "compiling Expat $EXPAT_VERSION" "$LOG_DIR/moonlight-expat-build.log"
        return 1
    fi
    if ! cmake --install "$DEPS_SRC/expat-build" \
        > "$LOG_DIR/moonlight-expat-install.log" 2>&1; then
        ml_fail "installing Expat $EXPAT_VERSION" "$LOG_DIR/moonlight-expat-install.log"
        return 1
    fi
    if [ ! -f "$DEPS_PREFIX/lib/libexpat.a" ] || [ ! -f "$DEPS_PREFIX/include/expat.h" ]; then
        echo "Expat $EXPAT_VERSION installed no lib/libexpat.a or include/expat.h under $DEPS_PREFIX" \
            >> "$LOG_DIR/moonlight-expat-install.log"
        ml_fail "checking the Expat $EXPAT_VERSION install" "$LOG_DIR/moonlight-expat-install.log"
        return 1
    fi
    echo "    Expat $EXPAT_VERSION: static, in $DEPS_PREFIX"
}

# build_moonlight configures moonlight/ against the fetched moonlight-common-c
# and the static dependencies, builds moonlight-stream, holds it to the PS
# helpers' checks (strip, no rpath, the NEEDED allowlist, GLIBC_MAX, exit 2
# without arguments and 3 without a session file), then installs it into
# OUTPUT_BIN and appends its block to OUTPUT_BIN/BUILDINFO.txt. Returns 1, with
# the failed step in ML_FAILED, on any trouble; it never stops the build itself.
build_moonlight() {
    ML_FAILED=""
    if [ ! -s "$MOONLIGHT_STATE" ]; then
        ml_fail "fetching moonlight-common-c" "$LOG_DIR/moonlight-fetch.log"
        return 1
    fi
    ml_commit="$(cut -d' ' -f1 "$MOONLIGHT_STATE")"
    ml_pin="$(cut -d' ' -f2- "$MOONLIGHT_STATE")"
    case "$ml_pin" in
        pinned) ;;
        *) echo "::warning title=Moonlight helper::moonlight-common-c is not pinned: this build used its master tip $ml_commit. Set MOONLIGHT_COMMON_COMMIT in player/native/build-helpers.sh to that id to pin it." ;;
    esac
    if ! build_moonlight_expat; then
        return 1
    fi
    rm -rf "$MOONLIGHT_BUILD_DIR"
    if ! cmake -S "$NATIVE_DIR/moonlight" -B "$MOONLIGHT_BUILD_DIR" -G Ninja \
        -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF \
        -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DCMAKE_SKIP_RPATH=ON \
        -DCMAKE_POLICY_VERSION_MINIMUM=3.5 \
        -DOPENSSL_ROOT_DIR="$DEPS_PREFIX" -DOPENSSL_USE_STATIC_LIBS=TRUE \
        -DCMAKE_PREFIX_PATH="$DEPS_PREFIX" \
        -DMOONLIGHT_COMMON_SOURCE="$MOONLIGHT_COMMON_SOURCE" \
        > "$LOG_DIR/moonlight-configure.log" 2>&1; then
        ml_fail "configure" "$LOG_DIR/moonlight-configure.log"
        return 1
    fi
    echo "    moonlight-configure: done (whole log: $LOG_DIR/moonlight-configure.log)"
    if ! cmake --build "$MOONLIGHT_BUILD_DIR" --target moonlight-stream -j "$JOBS" \
        > "$LOG_DIR/moonlight-build.log" 2>&1; then
        ml_fail "compile" "$LOG_DIR/moonlight-build.log"
        return 1
    fi
    echo "    moonlight-build: done"
    ml_stage="$MOONLIGHT_BUILD_DIR/jukahub-stage"
    ml_bin="$ml_stage/moonlight-stream"
    rm -rf "$ml_stage"
    if ! { mkdir -p "$ml_stage" && cp "$MOONLIGHT_BUILD_DIR/moonlight-stream" "$ml_bin" &&
        "$STRIP" --strip-unneeded "$ml_bin" && chmod 755 "$ml_bin"; }; then
        ml_fail "staging (copy and strip)"
        return 1
    fi
    if readelf -d "$ml_bin" | grep -Eq '\((RPATH|RUNPATH)\)'; then
        if ! command -v patchelf >/dev/null 2>&1 || ! patchelf --remove-rpath "$ml_bin"; then
            ml_fail "the rpath check (it carries an rpath and patchelf could not remove it)"
            return 1
        fi
    fi
    ml_needed="$(needed_libs "$ml_bin" | tr '\n' ' ')"
    for ml_lib in $ml_needed; do
        case "$ml_lib" in
            libSDL2-2.0.so.0|libc.so.6|libm.so.6|libpthread.so.0|libdl.so.2|librt.so.1|libgcc_s.so.1|ld-linux-aarch64.so.1) ;;
            *)
                ml_fail "the NEEDED check ($ml_lib, which the handheld may not have)"
                return 1
                ;;
        esac
    done
    ml_max="$(glibc_max "$ml_bin")"
    if [ -z "$ml_max" ] || ! version_le "$ml_max" "$GLIBC_MAX"; then
        ml_fail "the glibc check (GLIBC_${ml_max:-?}, newer than GLIBC_$GLIBC_MAX)"
        return 1
    fi
    if ! ml_expect_exit 2 "$ml_bin" || ! ml_expect_exit 3 "$ml_bin" "$DEPS_SRC/no-such-session.conf"; then
        ml_fail "the smoke test"
        return 1
    fi
    if ! { cp "$ml_bin" "$OUTPUT_BIN/moonlight-stream.part" && chmod 755 "$OUTPUT_BIN/moonlight-stream.part" &&
        mv -f "$OUTPUT_BIN/moonlight-stream.part" "$OUTPUT_BIN/moonlight-stream"; }; then
        rm -f "$OUTPUT_BIN/moonlight-stream.part" "$OUTPUT_BIN/moonlight-stream"
        ml_fail "installing into $OUTPUT_BIN"
        return 1
    fi
    {
        echo ""
        echo "moonlight-common-c: $MOONLIGHT_COMMON_REPO @ $ml_commit ($ml_pin), static, with its enet and nanors submodules"
        echo "Expat:      $EXPAT_VERSION from $EXPAT_URL sha256 $EXPAT_SHA256 (static, for moonlight-common-c)"
        echo ""
        echo "moonlight-stream"
        echo "  sha256:     $(sha256sum "$OUTPUT_BIN/moonlight-stream" | cut -d' ' -f1)"
        echo "  size:       $(wc -c < "$OUTPUT_BIN/moonlight-stream" | tr -d ' ') bytes"
        echo "  needs:      $ml_needed"
        echo "  glibc max:  GLIBC_$ml_max (limit GLIBC_$GLIBC_MAX)"
    } >> "$OUTPUT_BIN/BUILDINFO.txt"
}

# ── libjukaosd.so, the In-game indicators hook (native mode, optional) ────

# build_osd compiles ingame_osd.c into the LD_PRELOAD library JukaHub hands
# RetroArch and PPSSPP (../ingamehud.go): one C file, libc and libdl only.
# Held to the helpers' checks (strip, no rpath, the NEEDED allowlist without
# SDL, GLIBC_MAX, the four hooked symbols exported), then installed into
# OUTPUT_BIN with its block in BUILDINFO.txt. Returns 1, with the failed step
# in OSD_FAILED, on any trouble; it never stops the build.
build_osd() {
    OSD_FAILED=""
    osd_stage="$BUILD_DIR/jukahub-osd"
    osd_lib="$osd_stage/libjukaosd.so"
    rm -rf "$osd_stage"
    mkdir -p "$osd_stage"
    if ! cc -std=gnu11 -shared -fPIC -O2 -fvisibility=hidden -Wall -Wextra -Werror \
        -o "$osd_lib" "$NATIVE_DIR/ingame_osd.c" -ldl > "$LOG_DIR/osd-build.log" 2>&1; then
        OSD_FAILED="compile"
        show_failure "$LOG_DIR/osd-build.log"
        return 1
    fi
    if ! "$STRIP" --strip-unneeded "$osd_lib"; then
        OSD_FAILED="strip"
        return 1
    fi
    if readelf -d "$osd_lib" | grep -Eq '\((RPATH|RUNPATH)\)'; then
        OSD_FAILED="the rpath check"
        return 1
    fi
    osd_needed="$(needed_libs "$osd_lib" | tr '\n' ' ')"
    for osd_dep in $osd_needed; do
        case "$osd_dep" in
            libc.so.6|libdl.so.2|ld-linux-aarch64.so.1) ;;
            *)
                OSD_FAILED="the NEEDED check ($osd_dep)"
                return 1
                ;;
        esac
    done
    osd_max="$(glibc_max "$osd_lib")"
    if [ -z "$osd_max" ] || ! version_le "$osd_max" "$GLIBC_MAX"; then
        OSD_FAILED="the glibc check (GLIBC_${osd_max:-?}, newer than GLIBC_$GLIBC_MAX)"
        return 1
    fi
    for osd_sym in eglSwapBuffers SDL_GL_SwapWindow SDL_RenderPresent SDL_DestroyRenderer; do
        if ! readelf --dyn-syms -W "$osd_lib" | grep -Eq " FUNC +GLOBAL +DEFAULT +[0-9]+ $osd_sym\$"; then
            OSD_FAILED="the export check ($osd_sym)"
            return 1
        fi
    done
    if ! { cp "$osd_lib" "$OUTPUT_BIN/libjukaosd.so.part" && chmod 644 "$OUTPUT_BIN/libjukaosd.so.part" &&
        mv -f "$OUTPUT_BIN/libjukaosd.so.part" "$OUTPUT_BIN/libjukaosd.so"; }; then
        rm -f "$OUTPUT_BIN/libjukaosd.so.part" "$OUTPUT_BIN/libjukaosd.so"
        OSD_FAILED="installing into $OUTPUT_BIN"
        return 1
    fi
    # The name alone on its line: remote-play-helpers.yml finds the block by
    # it to check a reused library against its sha256.
    {
        echo ""
        echo "libjukaosd.so"
        echo "  what:       the In-game indicators hook (ingame_osd.c)"
        echo "  sha256:     $(sha256sum "$OUTPUT_BIN/libjukaosd.so" | cut -d' ' -f1)"
        echo "  size:       $(wc -c < "$OUTPUT_BIN/libjukaosd.so" | tr -d ' ') bytes"
        echo "  needs:      $osd_needed"
        echo "  glibc max:  GLIBC_$osd_max (limit GLIBC_$GLIBC_MAX)"
    } >> "$OUTPUT_BIN/BUILDINFO.txt"
}

# ── Mode setup ───────────────────────────────────────────────────────────

mkdir -p "$LOG_DIR"
rm -f "$LOG_DIR"/*.log "$LOG_DIR"/*.out "$LOG_DIR"/failure*.txt

if [ "$NATIVE_MODE" = "1" ]; then
    case "$(uname -m)" in
        aarch64|arm64) ;;
        *) die "native mode builds on an aarch64 Linux host; use SDK_ROOT=... for a cross build" ;;
    esac
    mkdir -p "$DEPS_PREFIX" "$DEPS_SRC"
    PKG_CONFIG_PATH="$DEPS_PREFIX/lib/pkgconfig${PKG_CONFIG_PATH:+:$PKG_CONFIG_PATH}"
    export PKG_CONFIG_PATH
    say "Dependencies (logs in $LOG_DIR)"
    if [ "$DEPS_PARALLEL" = "1" ]; then
        # Six independent builds, each from its own download into its own
        # folder, installing (one at a time: locked) files no other installs,
        # and the source downloads beside them. Nothing a part sets is needed
        # afterwards but files: libevent's CMake package is looked up below.
        # The downloads come last in the list, so a slow one does not hold
        # back the lines of the builds.
        echo "    SDL2, OpenSSL, opus, FFmpeg, json-c and libevent build side by side while chiaki-ng and the miniupnpc tarball download;"
        echo "    each part's lines follow once it has finished"
        trap stop_parts INT TERM HUP
        start_part sdl2 build_sdl2
        start_part openssl build_openssl
        start_part opus build_opus
        start_part ffmpeg build_ffmpeg
        start_part json-c build_jsonc
        start_part libevent build_libevent
        start_part sources fetch_sources_part
        wait_parts
        trap - INT TERM HUP
        SOURCES_FETCHED=1
    else
        build_sdl2
        build_openssl
        build_opus
        build_ffmpeg
        build_jsonc
        build_libevent
    fi
    # Where libevent's CMake package is: handed to chiaki-ng's configure as
    # libevent_DIR, so its find_package(libevent) looks there first.
    LIBEVENT_CMAKE_DIR="$(libevent_cmake_dir)"
    STRIP="${STRIP:-strip}"
else
    SDK_ROOT="${SDK_ROOT:-/opt/sdk-tg5050}"
    TOOLCHAIN_FILE="${TOOLCHAIN_FILE:-$NATIVE_DIR/tg5050-toolchain.cmake}"
    if [ ! -x "$SDK_ROOT/host/bin/aarch64-none-linux-gnu-gcc" ]; then
        die "TG5050 toolchain not found at $SDK_ROOT (set SDK_ROOT, or JUKAHUB_HELPERS_NATIVE=1 on an aarch64 host)"
    fi
    # The toolchain file names these fixed paths.
    ln -sfn "$SDK_ROOT" /tmp/tg5050-sdk
    PATH="/tmp/tg5050-sdk/host/bin:$PATH"
    export PATH
    STRIP="${STRIP:-/tmp/tg5050-sdk/host/bin/aarch64-none-linux-gnu-strip}"
fi

# ── chiaki-ng ────────────────────────────────────────────────────────────

say "chiaki-ng $CHIAKI_COMMIT"
if [ "$SOURCES_FETCHED" != "1" ]; then
    fetch_sources
    fetch_moonlight_note
fi
# miniupnpc needs the checked-out source, so it cannot be one of the parts
# above. It is installed into DEPS_PREFIX before chiaki-ng is configured.
if [ "$NATIVE_MODE" = "1" ]; then
    build_miniupnpc
fi

# chiaki-lib links the bundled curl as CURL::libcurl_shared, the target curl's
# CMake defines only when it builds a shared library. This build is static
# (BUILD_SHARED_LIBS=OFF, BUILD_STATIC_LIBS=ON), where curl defines
# libcurl_static instead, so the link names that one — the same one-word
# change distributions make to link chiaki-ng against their own curl.
lib_cmake="$CHIAKI_SOURCE/lib/CMakeLists.txt"
if [ -f "$lib_cmake" ] && grep -q 'libcurl_shared' "$lib_cmake"; then
    sed -i 's/libcurl_shared/libcurl_static/g' "$lib_cmake"
    if grep -q 'libcurl_shared' "$lib_cmake" || ! grep -q 'libcurl_static' "$lib_cmake"; then
        die "could not point chiaki-lib at the static curl target in lib/CMakeLists.txt"
    fi
    echo "chiaki-lib links the bundled curl statically (libcurl_shared -> libcurl_static)"
else
    echo "note: lib/CMakeLists.txt names no libcurl_shared at $CHIAKI_COMMIT; the curl link is left as it is"
fi
# Any other place that still asks for the shared target fails the configure;
# name it here so the log says where to look.
other_shared="$(grep -rln 'libcurl_shared' "$CHIAKI_SOURCE/CMakeLists.txt" "$CHIAKI_SOURCE/lib" \
    "$CHIAKI_SOURCE/cmake" 2>/dev/null || true)"
if [ -n "$other_shared" ]; then
    echo "warning: libcurl_shared is still named in: $other_shared" >&2
fi

# Register the helper targets with chiaki-ng's top-level build.
cat >> "$CHIAKI_SOURCE/CMakeLists.txt" <<'EOF'

if(DEFINED JUKAHUB_NATIVE_SOURCE)
  add_subdirectory("${JUKAHUB_NATIVE_SOURCE}" "${CMAKE_BINARY_DIR}/jukahub-native")
endif()
EOF

# nanopb's protoc wrapper, with LF endings and the exec bit whatever the
# checkout did to it (a Windows checkout gives CRLF, which breaks the shebang).
mkdir -p "$BUILD_DIR"
PROTOC="${PROTOC:-$BUILD_DIR/protoc-wrapper.py}"
if [ "$PROTOC" = "$BUILD_DIR/protoc-wrapper.py" ]; then
    tr -d '\r' < "$NATIVE_DIR/protoc-wrapper.py" > "$PROTOC"
    chmod +x "$PROTOC"
fi
# Generated code from an older nanopb still loads with protobuf 5 in its
# pure-Python implementation.
PROTOCOL_BUFFERS_PYTHON_IMPLEMENTATION="${PROTOCOL_BUFFERS_PYTHON_IMPLEMENTATION:-python}"
export PROTOCOL_BUFFERS_PYTHON_IMPLEMENTATION

# Binaries from an earlier run must not outlive a build that fails, or a
# packaging script would ship them as this build's.
rm -f "$OUTPUT_BIN/chiaki-stream" "$OUTPUT_BIN/chiaki-regist" "$OUTPUT_BIN/BUILDINFO.txt" \
    "$OUTPUT_BIN/moonlight-stream" "$OUTPUT_BIN/moonlight-stream.part" \
    "$OUTPUT_BIN/libjukaosd.so" "$OUTPUT_BIN/libjukaosd.so.part"

say "Configuring chiaki-ng"
set -- \
    -DCMAKE_BUILD_TYPE=Release -DBUILD_SHARED_LIBS=OFF -DBUILD_STATIC_LIBS=ON \
    -DCMAKE_POSITION_INDEPENDENT_CODE=ON -DCMAKE_SKIP_RPATH=ON \
    -DPROTOC="$PROTOC" -DPYTHON_EXECUTABLE="$PYTHON" -DPython_EXECUTABLE="$PYTHON" \
    -DPython3_EXECUTABLE="$PYTHON" \
    -DJUKAHUB_NATIVE_SOURCE="$NATIVE_DIR" \
    -DCHIAKI_ENABLE_GUI=OFF -DCHIAKI_ENABLE_CLI=OFF -DCHIAKI_ENABLE_TESTS=OFF \
    -DCHIAKI_ENABLE_ANDROID=OFF -DCHIAKI_ENABLE_BOREALIS=OFF \
    -DCHIAKI_ENABLE_SETSU=OFF -DCHIAKI_ENABLE_STEAMDECK_NATIVE=OFF \
    -DCHIAKI_ENABLE_STEAM_SHORTCUT=OFF -DCHIAKI_ENABLE_SPEEX=OFF \
    -DCHIAKI_ENABLE_RUDP=OFF -DCHIAKI_ENABLE_FFMPEG_DECODER=ON \
    -DCHIAKI_ENABLE_PI_DECODER=OFF -DCHIAKI_LIB_ENABLE_OPUS=ON \
    -DCHIAKI_USE_SYSTEM_JERASURE=OFF -DCHIAKI_USE_SYSTEM_NANOPB=OFF \
    -DCHIAKI_USE_SYSTEM_CURL=OFF -DCHIAKI_LIB_MINIUPNPC_EXTERNAL_PROJECT=OFF \
    -DCURL_USE_LIBPSL=OFF -DCURL_ZLIB=OFF -DCURL_BROTLI=OFF -DCURL_ZSTD=OFF \
    -DUSE_NGHTTP2=OFF -DUSE_LIBIDN2=OFF -DCURL_USE_LIBSSH2=OFF
if [ "$NATIVE_MODE" = "1" ]; then
    set -- "$@" \
        -DCMAKE_PREFIX_PATH="$DEPS_PREFIX" \
        -DFETCHCONTENT_FULLY_DISCONNECTED=ON \
        -DOPENSSL_ROOT_DIR="$DEPS_PREFIX" -DOPENSSL_USE_STATIC_LIBS=TRUE \
        -Dlibevent_DIR="$LIBEVENT_CMAKE_DIR" -DLIBEVENT_STATIC_LINK=TRUE \
        -DJUKAHUB_STATIC_DEPS=ON
else
    set -- "$@" -DCMAKE_TOOLCHAIN_FILE="$TOOLCHAIN_FILE"
fi
CONFIGURE_LOG="$LOG_DIR/chiaki-configure.log"
if ! cmake -S "$CHIAKI_SOURCE" -B "$BUILD_DIR" -G Ninja "$@" > "$CONFIGURE_LOG" 2>&1; then
    explain_configure_failure "$CONFIGURE_LOG" 2>&1 | tee "$FAILURE_FILE" >&2
    die "chiaki-ng's configure failed (whole log: $CONFIGURE_LOG)"
fi
echo "    configured, after $(grep -cE "$PROBES" "$CONFIGURE_LOG") compiler probes (whole log: $CONFIGURE_LOG)"
# Options given above that the pinned commit does not have, one per line: a
# hint when a new commit renames one.
awk '/Manually-specified variables were not used/ { f = 1; next }
     f && NF { print "    not used at this commit: " $1; seen = 1; next }
     f && seen { exit }' "$CONFIGURE_LOG"
# Static is the point of this build: a configure that switched shared libraries
# back on would make the helpers need chiaki-ng's own .so files on the handheld.
if grep -Eiq '^BUILD_SHARED_LIBS:BOOL=(ON|1|TRUE|YES|Y)$' "$BUILD_DIR/CMakeCache.txt"; then
    die "chiaki-ng's configure turned BUILD_SHARED_LIBS on; the helpers must be linked statically"
fi
# What the configure settled on, for the log of a first run at a new commit.
grep -E '^(BUILD_SHARED_LIBS|BUILD_STATIC_LIBS|CHIAKI_[A-Z0-9_]+|FETCHCONTENT_[A-Z0-9_]+):' \
    "$BUILD_DIR/CMakeCache.txt" || true

say "Building chiaki-stream and chiaki-regist"
quietly chiaki-build cmake --build "$BUILD_DIR" --target chiaki-stream chiaki-regist -j "$JOBS"

# Staged in the build directory and checked there: only binaries that passed
# reach OUTPUT_BIN, where the packaging scripts ship whatever they find.
STAGE_DIR="$BUILD_DIR/jukahub-stage"
rm -rf "$STAGE_DIR"
mkdir -p "$STAGE_DIR"
for name in chiaki-stream chiaki-regist; do
    cp "$BUILD_DIR/jukahub-native/$name" "$STAGE_DIR/$name"
    "$STRIP" --strip-unneeded "$STAGE_DIR/$name"
    chmod 755 "$STAGE_DIR/$name"
done

if [ "$NATIVE_MODE" = "1" ]; then
    verify_native
fi

mkdir -p "$OUTPUT_BIN"
for name in chiaki-stream chiaki-regist BUILDINFO.txt; do
    if [ -f "$STAGE_DIR/$name" ]; then
        cp "$STAGE_DIR/$name" "$OUTPUT_BIN/$name"
    fi
done
chmod 755 "$OUTPUT_BIN/chiaki-stream" "$OUTPUT_BIN/chiaki-regist"

# moonlight-stream comes last, once the PS helpers are installed: whatever
# happens to it cannot cost them anything.
if [ "$NATIVE_MODE" = "1" ]; then
    say "Building moonlight-stream (optional)"
    if build_moonlight; then
        echo "moonlight-stream: built and verified"
        sed -n '/^moonlight-common-c:/,$p' "$OUTPUT_BIN/BUILDINFO.txt"
    else
        rm -f "$OUTPUT_BIN/moonlight-stream" "$OUTPUT_BIN/moonlight-stream.part"
        printf '\nmoonlight-stream: not built (%s failed; logs: %s/moonlight-*.log)\n' "$ML_FAILED" "$LOG_DIR" \
            >> "$OUTPUT_BIN/BUILDINFO.txt"
        if [ "$MOONLIGHT_REQUIRED" = "1" ]; then
            die "moonlight-stream: $ML_FAILED failed (logs: $LOG_DIR/moonlight-*.log; MOONLIGHT_REQUIRED=1)"
        fi
        echo "::warning title=Moonlight helper::moonlight-stream was not built: $ML_FAILED failed (logs: $LOG_DIR/moonlight-*.log). The PS Remote Play helpers are not affected; this build ships without Moonlight streaming."
    fi
else
    echo "moonlight-stream: skipped (a TG5050 SDK build makes the PS helpers only; native mode builds it)"
fi

# The In-game indicators hook, last and optional like moonlight-stream: a
# failure leaves every helper above as it is (../ingamehud.go says "comes with
# the next JukaHub package" while it is missing).
if [ "$NATIVE_MODE" = "1" ]; then
    say "Building libjukaosd.so (optional)"
    if build_osd; then
        echo "libjukaosd.so: built and verified"
    else
        rm -f "$OUTPUT_BIN/libjukaosd.so" "$OUTPUT_BIN/libjukaosd.so.part"
        printf '\nlibjukaosd.so: not built (%s failed; log: %s/osd-build.log)\n' "$OSD_FAILED" "$LOG_DIR" \
            >> "$OUTPUT_BIN/BUILDINFO.txt"
        echo "::warning title=In-game indicators::libjukaosd.so was not built: $OSD_FAILED failed. The other helpers are not affected."
    fi
fi

echo "Installed helpers into $OUTPUT_BIN"
ls -l "$OUTPUT_BIN"
