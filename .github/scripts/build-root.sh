#!/bin/sh
# The Ubuntu 20.04 (glibc 2.31) arm64 build root in which the release builds
# JukaHub's handheld-native parts, and the commands that build them there. These
# workflows run it, each on arm64 runners of its own, side by side:
#
#   remote-play-helpers.yml  the PS Remote Play helpers and AndroidRT, which
#                            every TrimUI archive carries
#   wine-runtime.yml         the Box64 pack of the Windows-app runtime, a
#                            release asset of its own
#   ppsspp-trimui.yml        JukaHub's own PPSSPP for the tg5040 handhelds,
#                            checked daily, the rolling release "ppsspp-tg5040"
#   retroarch-cores.yml      RetroArch cores the firmware's glibc can open, on
#                            four runners, the rolling release "cores-aarch64"
#
# Why an arm64 runner, why a 20.04 root and why debootstrap rather than a
# container image: see remote-play-helpers.yml.
#
#   build-root.sh create            debootstrap the root at ROOTFS and install
#                                   what the builds need
#   build-root.sh build helpers     player/native/build-helpers.sh, native mode
#   build-root.sh build androidrt   player/native/build-runtimes.sh androidrt
#   build-root.sh build box64       gcc 10, then player/native/build-runtimes.sh
#                                   wine
#   build-root.sh build ppsspp      player/native/build-ppsspp.sh for the tag in
#                                   PPSSPP_TAG (GL_DIR: the TrimUI SDK's GLES
#                                   libraries, inside the checkout)
#   build-root.sh build cores       player/native/build-cores.sh for the cores
#                                   named in CORES (default: all), into
#                                   player/native/bin/cores
#   build-root.sh check androidrt   advisory: AndroidRT's host smoke suite
#   build-root.sh check box64       advisory: the pinned Wine under the new Box64
#   build-root.sh key PART          the name of the artifact an earlier run kept
#                                   PART under (helpers, androidrt or box64): a
#                                   prefix and a hash of what PART is built from
#   build-root.sh commit androidrt  "<commit> <unix time>" of the newest commit
#                                   that changed what AndroidRT is built from
#   build-root.sh release           unmount what create mounted
#
# Everything that decides what a build produces is in this file or in the
# scripts it runs, never in the workflows, so each key hashes this file and the
# part's own sources and leaves the workflow files out. While the workflow was
# in the keys, every edit to it (a step's wording, a line of a report) threw
# away all three builds an earlier run had kept, and the next release rebuilt
# them all.
#
# create, build, check and release run on the runner as a user with
# passwordless sudo, and mount the checkout (GITHUB_WORKSPACE, else this
# repository) at /src inside the root. key needs only git and sha256sum.

set -eu

HERE="$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)"
REPO="$(CDPATH= cd -- "$HERE/../.." && pwd)"
WORKSPACE="${GITHUB_WORKSPACE:-$REPO}"
ROOTFS="${ROOTFS:-/srv/jukahub-focal}"
# TEST-15: the dated snapshot id stays in the build keys and the log, but it
# no longer names the mirror. snapshot.ubuntu.com snapshots the main archive
# only, not ubuntu-ports: an arm64 debootstrap against /ubuntu/<id> reads
# Release and then cannot find main/binary-arm64/Packages. The ports mirror
# is the only tree carrying those indexes, and Focal's public pockets froze
# in 2025-05, so it is effectively dated. MIRROR is an explicit override.
SNAPSHOT="${SNAPSHOT:-20240530T000000Z}"
case "$SNAPSHOT" in
    [0-9][0-9][0-9][0-9][0-9][0-9][0-9][0-9]T[0-9][0-9][0-9][0-9][0-9][0-9]Z) ;;
    *) echo "build-root: SNAPSHOT must be YYYYMMDDTHHMMSSZ" >&2; exit 2 ;;
esac
# arm64 packages are in ubuntu-ports; the main archive's snapshot has no
# binary-arm64/Packages at any date. Use HTTPS so a 301 cannot turn one index
# fetch into minutes of wget retries.
MIRROR="${MIRROR:-https://ports.ubuntu.com/ubuntu-ports}"
# One attempt must not stall a job forever on a dead connection. The cap is
# generous because a cold ports mirror answers slowly rather
# than refusing it: eight arm64 .deb files fetched one after another took 0.8 s
# to 51 s each (six of them around 20 s), which is ~10 minutes for minbase's
# ~30 packages. A cap low enough for a stalled try would abort a healthy one.
DEBOOTSTRAP_TIMEOUT="${DEBOOTSTRAP_TIMEOUT:-900}"
DEBOOTSTRAP_TRIES="${DEBOOTSTRAP_TRIES:-2}"
case "$DEBOOTSTRAP_TRIES" in
    [1-9]) ;;
    *) echo "build-root: DEBOOTSTRAP_TRIES must be 1-9" >&2; exit 2 ;;
esac
# The logs of create's steps, on the runner (the builds keep theirs inside
# the root, under /tmp).
LOG_DIR="${RUNNER_TEMP:-/tmp}/jukahub-build-root-logs"
if [ -z "${JOBS:-}" ]; then
    JOBS="$(nproc 2>/dev/null || echo 4)"
fi

usage() {
    echo "usage: $0 create | build helpers|androidrt|box64|ppsspp|cores|stt|llm | check androidrt|box64 | key helpers|androidrt|box64|stt|llm | commit androidrt | release" >&2
    exit 2
}

# What AndroidRT's package is made from: its sources, build-tsp.sh and
# launch.sh (copied into the package), its LICENSE (copied into the package as
# JukaHub-AndroidRT-LICENSE.txt), the script that checks and packages it, this
# file and .gitattributes; not its smoke tests or its README. Both its reuse
# key (part_sources) and the commit it is named after (part_commit) read this
# list.
ANDROIDRT_SOURCES="player/androidrt/src player/androidrt/build-tsp.sh player/androidrt/launch.sh player/androidrt/LICENSE player/native/build-runtimes.sh .github/scripts/build-root.sh .gitattributes"

# in_root [NAME=VALUE...] CMD...: CMD inside the root, as root, with nothing
# from the runner's environment but HOME, LANG, PATH and the pairs given.
in_root() {
    sudo chroot "$ROOTFS" /usr/bin/env -i HOME=/root LANG=C.UTF-8 \
        DEBIAN_FRONTEND=noninteractive \
        PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin "$@"
}

# in_root_as runs a build or check command as the unprivileged build user, so
# the build never owns the root's system files or the runner's checkout. Only
# the folders it needs (DEPS_PREFIX, the native build output, the logs) are
# handed to it by create().
in_root_as() {
    sudo chroot "$ROOTFS" /usr/bin/env -i HOME=/home/jukabuild LANG=C.UTF-8 \
        DEBIAN_FRONTEND=noninteractive \
        PATH=/usr/local/sbin:/usr/local/bin:/usr/sbin:/usr/bin:/sbin:/bin \
        runuser -u jukabuild -- /usr/bin/env "$@"
}

# quietly NAME CMD...: CMD's output goes to LOG_DIR/NAME.log and the job log
# shows one line for it; a failure shows the end of that log and stops.
quietly() {
    q_name="$1"
    shift
    q_log="$LOG_DIR/$q_name.log"
    q_start="$(date +%s)"
    if "$@" > "$q_log" 2>&1; then
        echo "    $q_name: done in $(( $(date +%s) - q_start )) s"
        return 0
    fi
    echo "---- the end of $q_log ----" >&2
    tail -n 40 "$q_log" >&2
    echo "build-root: $q_name failed" >&2
    exit 1
}

# try_quietly NAME CMD...: quietly's output handling without its exit, for a
# step that may be retried against the same mirror.
try_quietly() {
    q_name="$1"
    shift
    q_log="$LOG_DIR/$q_name.log"
    q_start="$(date +%s)"
    if "$@" > "$q_log" 2>&1; then
        echo "    $q_name: done in $(( $(date +%s) - q_start )) s"
        return 0
    fi
    echo "---- the end of $q_log ----" >&2
    tail -n 20 "$q_log" >&2
    return 1
}

# ── create ───────────────────────────────────────────────────────────────

# debootstrap fetches each package separately. A single failed fetch (in
# CI: "Couldn't download packages: libc-bin") leaves a partial root that
# cannot be resumed, so each try starts from an empty directory.
# DEBOOTSTRAP_TRIES tries against the ports mirror, each with a wall-clock
# cap, so one slow index cannot hold the job forever. The .debs go to a cache
# on the runner, outside the root each try deletes, so a retry repacks what
# the failed try already had.
debootstrap_root() {
    cr_cache="$LOG_DIR/debootstrap-cache"
    mkdir -p "$cr_cache"
    cr_wrap=""
    if command -v timeout > /dev/null 2>&1; then
        cr_wrap="timeout $DEBOOTSTRAP_TIMEOUT"
    fi
    cr_try=1
    while [ "$cr_try" -le "$DEBOOTSTRAP_TRIES" ]; do
        sudo rm -rf "$ROOTFS" 2> /dev/null || true
        # Each try is quiet until it ends, so name it before the silence: a
        # a slow mirror and a stalled one look the same in the job log.
        echo "    debootstrap-$cr_try: $MIRROR (capped at ${DEBOOTSTRAP_TIMEOUT} s)"
        # shellcheck disable=SC2086
        if try_quietly "debootstrap-$cr_try" sudo $cr_wrap debootstrap --variant=minbase --arch=arm64 \
            --include=ca-certificates --cache-dir="$cr_cache" \
            --keyring=/usr/share/keyrings/ubuntu-archive-keyring.gpg \
            focal "$ROOTFS" "$MIRROR"; then
            return 0
        fi
        if [ "$cr_try" -lt "$DEBOOTSTRAP_TRIES" ]; then
            echo "build-root: debootstrap try $cr_try failed ($MIRROR); retrying" >&2
        else
            echo "build-root: debootstrap try $cr_try failed ($MIRROR)" >&2
        fi
        cr_try=$((cr_try + 1))
    done
    echo "build-root: debootstrap could not fetch the arm64 focal archive from $MIRROR" >&2
    exit 1
}

create() {
    mkdir -p "$LOG_DIR"
    echo "==> Ubuntu 20.04 arm64 build root at $ROOTFS (logs in $LOG_DIR)"
    # Nothing here reads man pages: skip man-db's index rebuild.
    sudo rm -f /var/lib/man-db/auto-update 2> /dev/null || true
    if ! command -v debootstrap > /dev/null 2>&1; then
        quietly runner-apt-update sudo apt-get -o Acquire::Retries=3 update -q
        quietly runner-debootstrap sudo apt-get -o Acquire::Retries=3 install -y -q \
            --no-install-recommends debootstrap
    fi
    # Naming the keyring makes an unsigned or wrongly signed archive fatal;
    # without it debootstrap only warns and carries on.
    debootstrap_root
    # The root lives for one job. dpkg need not sync every file it unpacks to
    # disk (Ubuntu's own container images skip that too), apt needs no
    # translated package descriptions, and no build reads the manuals, the
    # documentation or the message translations, which are a good share of the
    # files to unpack.
    printf '%s\n' force-unsafe-io \
        'path-exclude=/usr/share/doc/*' 'path-include=/usr/share/doc/*/copyright' \
        'path-exclude=/usr/share/man/*' 'path-exclude=/usr/share/info/*' \
        'path-exclude=/usr/share/locale/*' \
        | sudo tee "$ROOTFS/etc/dpkg/dpkg.cfg.d/jukahub-build-root" > /dev/null
    # Snapshot fetches are slow but rarely dead; apt's own 120 s read timeout,
    # left alone, is minutes of stillness per stalled file inside a step that
    # then installs a few hundred packages.
    printf '%s\n' 'Acquire::Languages "none";' \
        'Acquire::Check-Valid-Until "false";' \
        'Acquire::http::Timeout "30";' 'Acquire::https::Timeout "30";' \
        | sudo tee "$ROOTFS/etc/apt/apt.conf.d/99jukahub-build-root" > /dev/null
    # The security and bug-fix updates too. The helpers build their own
    # checksum-pinned OpenSSL in native mode (TEST-16); libssl-dev is kept for
    # the tools and for any cross-build need. Focal's public update pockets
    # froze when its standard support ended (2025-05-31).
    printf '%s\n' \
        "deb $MIRROR focal main universe" \
        "deb $MIRROR focal-updates main universe" \
        "deb $MIRROR focal-security main universe" \
        | sudo tee "$ROOTFS/etc/apt/sources.list" > /dev/null
    sudo cp -L /etc/resolv.conf "$ROOTFS/etc/resolv.conf"
    sudo mkdir -p "$ROOTFS/src"
    sudo mount --bind "$WORKSPACE" "$ROOTFS/src"
    sudo mount -t proc proc "$ROOTFS/proc"
    sudo mount --bind /dev "$ROOTFS/dev"
    quietly apt-update in_root apt-get -o Acquire::Retries=3 update -q
    # An unprivileged build user owns only the folders it needs; create stays
    # root because it installs the system and mounts the checkout.
    quietly build-user in_root useradd -m -s /bin/sh jukabuild
    # Only the folders the build actually needs are handed to that user; the
    # system, the toolchain and the mounted checkout stay root-owned.
    quietly build-dirs in_root mkdir -p /opt/jukahub-deps /src/player/native/bin \
        /tmp/jukahub-runtime-logs /tmp/jukahub-ppsspp-logs /tmp/jukahub-cores-logs
    quietly build-ownership in_root chown -R jukabuild:jukabuild \
        /opt/jukahub-deps /src/player/native/bin \
        /tmp/jukahub-runtime-logs /tmp/jukahub-ppsspp-logs /tmp/jukahub-cores-logs
    # zip and unzip: build-runtimes.sh packages and checks the runtimes.
    quietly build-packages in_root apt-get -o Acquire::Retries=3 install -y -q \
        --no-install-recommends \
        build-essential ca-certificates curl file git libssl-dev make \
        ninja-build patchelf perl pkg-config python3 python3-pip \
        python3-setuptools python3-wheel unzip xz-utils zip
    # 20.04's pip predates the wheel tags current cmake and grpcio-tools
    # publish (manylinux_2_17), and would fall back to compiling them. Its
    # wheel is hashed from PyPI like the tools below (TEST-15). The pin goes
    # through a requirements file inside the root: --hash is a
    # per-requirement option only a requirements file may carry, and on the
    # command line pip reads 'pip==24.0 --hash=sha256:...' as one requirement
    # and rejects it ("Invalid requirement").
    cr_pip_pin=/tmp/jukahub-pip-upgrade.txt
    printf '%s\n' 'pip==24.0 --hash=sha256:ba0d021a166865d2265246961bec0152ff124de910c5cc39f1156ce3fa7c69dc' \
        | sudo tee "$ROOTFS$cr_pip_pin" > /dev/null
    quietly pip in_root python3 -m pip install -q --no-cache-dir --only-binary=:all: \
        --require-hashes -r "$cr_pip_pin"
    # CMake, and the grpcio-tools protoc that player/native/protoc-wrapper.py
    # runs for nanopb: exact versions, wheels only (no source builds, no
    # setup.py), each wheel hashed from PyPI against Python 3.8/aarch64 in
    # /src/player/native/helper-build-requirements.txt. Box64 builds with the
    # same CMake.
    quietly python-tools in_root python3 -m pip install -q --no-cache-dir --only-binary=:all: \
        --require-hashes -r /src/player/native/helper-build-requirements.txt
    if ! cr_cmake="$(in_root cmake --version)"; then
        echo "build-root: the pinned CMake does not run in the root" >&2
        exit 1
    fi
    echo "    $(printf '%s\n' "$cr_cmake" | sed -n 1p)"
    in_root python3 -c 'import grpc_tools.protoc, google.protobuf; print("    protoc wrapper ready")'
}

# ── build and check ──────────────────────────────────────────────────────

# What a runtime package's BUILDINFO.txt names as its source.
source_commit() {
    if [ -n "${GITHUB_SHA:-}" ]; then
        echo "$GITHUB_SHA"
    else
        git -C "$REPO" rev-parse HEAD 2> /dev/null || echo unknown
    fi
}

build() {
    case "$1" in
        helpers)
            in_root_as JOBS="$JOBS" JUKAHUB_HELPERS_NATIVE=1 DEPS_PREFIX=/opt/jukahub-deps \
                BUILD_ROOT_SNAPSHOT="$SNAPSHOT" \
                /bin/sh /src/player/native/build-helpers.sh
            ;;
        androidrt)
            # Named and dated after the newest commit that changed AndroidRT's
            # sources, not after the tip being built, so an unchanged AndroidRT
            # rebuilds to the same zip byte for byte. git runs here, on the
            # runner: inside the root it may refuse the mounted checkout.
            bd_src="$(part_commit androidrt 2> /dev/null || true)"
            in_root_as SOURCE_COMMIT="$(source_commit)" SOURCE_KEY="$(part_key androidrt 2> /dev/null || true)" \
                BUILD_ROOT_SNAPSHOT="$SNAPSHOT" \
                ANDROIDRT_COMMIT="${bd_src%% *}" SOURCE_DATE_EPOCH="${bd_src#* }" \
                OUT_DIR=/src/player/native/bin LOG_DIR=/tmp/jukahub-runtime-logs/androidrt \
                /bin/sh /src/player/native/build-runtimes.sh androidrt
            ;;
        box64)
            # gcc 10 from 20.04's universe, nearer than its default gcc 9 to
            # the compilers box64 is developed with; signed by the archive like
            # the rest of the root. Optional: without it Box64 builds with gcc
            # 9, and since the reuse key stands for the gcc 10 build, the step
            # output reusable=false then keeps that pack out of later runs.
            mkdir -p "$LOG_DIR"
            if in_root apt-get -o Acquire::Retries=3 install -y -q --no-install-recommends gcc-10 \
                > "$LOG_DIR/gcc-10.log" 2>&1; then
                bd_cc=gcc-10
                echo "    gcc-10: installed"
            else
                bd_cc=cc
                tail -n 20 "$LOG_DIR/gcc-10.log"
                echo "::warning title=Box64::gcc-10 could not be installed in the build root; building Box64 with gcc 9, and not keeping that pack for later runs"
                if [ -n "${GITHUB_OUTPUT:-}" ]; then
                    echo "reusable=false" >> "$GITHUB_OUTPUT"
                fi
            fi
            in_root_as JOBS="$JOBS" BOX64_CC="$bd_cc" SOURCE_COMMIT="$(source_commit)" \
                BUILD_ROOT_SNAPSHOT="$SNAPSHOT" \
                SOURCE_KEY="$(part_key box64 2> /dev/null || true)" \
                OUT_DIR=/src/player/native/bin LOG_DIR=/tmp/jukahub-runtime-logs/wine \
                /bin/sh /src/player/native/build-runtimes.sh wine
            ;;
        ppsspp)
            # GL_DIR is a path on the runner inside the checkout; the root sees
            # the checkout at /src.
            bd_gl=""
            if [ -n "${GL_DIR:-}" ] && [ -d "$GL_DIR" ]; then
                bd_gl="/src/${GL_DIR#"$WORKSPACE"/}"
            fi
            in_root_as JOBS="$JOBS" PPSSPP_TAG="${PPSSPP_TAG:?set PPSSPP_TAG}" GL_DIR="$bd_gl" \
                SOURCE_COMMIT="$(source_commit)" OUT_DIR=/src/player/native/bin \
                LOG_DIR=/tmp/jukahub-ppsspp-logs /bin/sh /src/player/native/build-ppsspp.sh
            ;;
        cores)
            # build-cores.sh runs as root, as its own header says: it installs
            # packages in the root (zlib1g-dev, the toolchain PPA's GCC 13, a
            # JDK 8 and Ant for FreeJ2ME-Plus's jar, libudev-dev), adds that
            # PPA to apt, and takes the root's libudev development link out of
            # the linker's reach. Started as the build user it stopped at the
            # first install -- "E: Could not open lock file
            # /var/lib/dpkg/lock-frontend - open (13: Permission denied)" -- in
            # every runner group, so no core was built at all.
            cr_status=0
            in_root JOBS="$JOBS" CORES="${CORES:-}" SOURCE_COMMIT="$(source_commit)" \
                OUT_DIR=/src/player/native/bin/cores LOG_DIR=/tmp/jukahub-cores-logs \
                /bin/sh /src/player/native/build-cores.sh || cr_status=$?
            # Root wrote the builds into the mounted checkout. They are handed
            # back to the workspace's owner, so a run leaves nothing of the
            # runner's checkout owned by uid 0 — and the builds that did
            # succeed are kept even when a later core of the group failed.
            if cr_owner="$(stat -c '%u:%g' "$WORKSPACE" 2> /dev/null || true)" && [ -n "$cr_owner" ]; then
                quietly cores-ownership in_root chown -R "$cr_owner" /src/player/native/bin/cores || true
            fi
            [ "$cr_status" -eq 0 ] || exit "$cr_status"
            ;;
        stt)
            in_root_as JOBS="$JOBS" /bin/sh /src/player/native/build-stt.sh
            ;;
        llm)
            in_root_as JOBS="$JOBS" /bin/sh /src/player/native/build-llm.sh
            ;;
        *) usage ;;
    esac
}

check() {
    case "$1" in
        androidrt)
            in_root_as LOG_DIR=/tmp/jukahub-runtime-logs/androidrt \
                /bin/sh /src/player/native/build-runtimes.sh smoke
            ;;
        box64)
            in_root_as LOG_DIR=/tmp/jukahub-runtime-logs/wine \
                /bin/sh /src/player/native/build-runtimes.sh wine-check
            ;;
        *) usage ;;
    esac
}

# ── key ──────────────────────────────────────────────────────────────────

# part_sources PART prints git's index entries ("<mode> <blob id> <stage>",
# a tab, the path) for every file PART is built from. A blob id hashes the
# committed content, so every checkout of a commit gives the same lines,
# whatever line endings it has on disk.
part_sources() {
    case "$1" in
        helpers)
            # player/native: the helper sources, CMakeLists.txt, build-helpers.sh
            # with its pinned versions and checksums, the Python tool pins, and
            # the Moonlight helper (moonlight-stream.c, its self-test clip
            # moonlight-selftest.h264 and its CMake project
            # player/native/moonlight/, all under player/native, so listed by
            # the same pathspec); not its host tests, its READMEs,
            # build-runtimes.sh (the runtime packages) or the PPSSPP and
            # RetroArch-core builds, which are releases of their own.
            git -C "$REPO" ls-files -s -- player/native ':(exclude)player/native/tests' \
                ':(exclude)player/native/*.md' ':(exclude)player/native/build-runtimes.sh' \
                ':(exclude)player/native/build-stt.sh' ':(exclude)player/native/build-llm.sh' \
                ':(exclude)player/native/package-llm.sh' \
                ':(exclude)player/native/build-ppsspp.sh' ':(exclude)player/native/build-cores.sh' \
                .github/scripts/build-root.sh .gitattributes
            ;;
        stt)
            git -C "$REPO" ls-files -s -- player/native/build-stt.sh player/native/vosk-cli.c \
                player/native/helper-build-requirements.txt \
                .github/scripts/build-root.sh .gitattributes
            ;;
        llm)
            git -C "$REPO" ls-files -s -- player/native/build-llm.sh \
                player/native/Falcon-LLM-License.txt \
                player/native/helper-build-requirements.txt \
                .github/scripts/build-root.sh .gitattributes
            ;;
        androidrt)
            # ANDROIDRT_SOURCES, a list of plain paths.
            # shellcheck disable=SC2086
            git -C "$REPO" ls-files -s -- $ANDROIDRT_SOURCES
            ;;
        box64)
            # build-runtimes.sh pins all of it (the Box64 commit, its build
            # options, the Wine build and its SHA-256); the CMake it builds
            # with comes from the Python tool pins.
            git -C "$REPO" ls-files -s -- player/native/build-runtimes.sh \
                player/native/helper-build-requirements.txt \
                .github/scripts/build-root.sh .gitattributes
            ;;
        *) usage ;;
    esac
}

part_key() {
    case "$1" in
        helpers) pk_prefix=remote-play-helpers pk_anchor=player/native/build-helpers.sh ;;
        androidrt) pk_prefix=androidrt-pack pk_anchor=player/androidrt/build-tsp.sh ;;
        box64) pk_prefix=wine-runtime-pack pk_anchor=player/native/build-runtimes.sh ;;
        stt) pk_prefix=offline-stt pk_anchor=player/native/build-stt.sh ;;
        llm) pk_prefix=offline-llm pk_anchor=player/native/build-llm.sh ;;
        *) usage ;;
    esac
    pk_sources="$(part_sources "$1")" || return 1
    # A listing without the part's own build script, or without this file,
    # is not what the key stands for (an incomplete checkout, a file not
    # committed yet).
    for pk_file in "$pk_anchor" .github/scripts/build-root.sh; do
        if ! printf '%s\n' "$pk_sources" | cut -f2 | grep -qxF "$pk_file"; then
            echo "build-root: git does not list $pk_file" >&2
            return 1
        fi
    done
    printf '%s-%s\n' "$pk_prefix" "$(printf '%s\n' "$pk_sources" | sha256sum | cut -c1-16)"
}

# part_commit PART prints "<commit id> <unix time>" of the newest commit that
# changed what PART is built from. It needs the history: the AndroidRT job
# checks out every commit (without old file contents). In a shallow checkout
# the tip seems to add every file, and the answer is the tip, true for that
# one build only.
part_commit() {
    case "$1" in
        androidrt)
            # shellcheck disable=SC2086
            pc_line="$(git -C "$REPO" log -1 --format='%H %ct' -- $ANDROIDRT_SOURCES)" || return 1
            ;;
        *) usage ;;
    esac
    case "$pc_line" in
        *' '*) ;;
        *) echo "build-root: git names no commit for $1's sources" >&2; return 1 ;;
    esac
    printf '%s\n' "$pc_line"
}

# ── release ──────────────────────────────────────────────────────────────

release() {
    for rl_mount in dev proc src; do
        sudo umount "$ROOTFS/$rl_mount" 2> /dev/null || true
    done
}

cmd="${1:-}"
[ $# -eq 0 ] || shift
case "$cmd:$#" in
    create:0) create ;;
    build:1) build "$1" ;;
    check:1) check "$1" ;;
    key:1) part_key "$1" ;;
    commit:1) part_commit "$1" ;;
    release:0) release ;;
    *) usage ;;
esac
