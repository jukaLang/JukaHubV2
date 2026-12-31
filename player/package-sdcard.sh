#!/usr/bin/env bash
# ---------------------------------------------------------------------------
#  JukaHub → TrimUI Smart Pro SD-card package
#
#  Produces a copy-and-go folder:
#      dist/JukaHub-SDCARD/Apps/JukaHub/...
#  and one zip file:
#      dist/JukaHub-SDCARD.zip
#
#  Usage (inside the TrimUI toolchain container / WSL / Linux):
#      ./package-sdcard.sh
#
#  Environment:
#      SYSROOT        TrimUI SDK sysroot (default: the linaro toolchain)
#      WITH_YTDLP     1 = download the static ARM64 yt-dlp   (default 1)
#      WITH_FFMPEG    1 = download ffmpeg/ffprobe            (default 1)
#      FFMPEG_BUILD   BtbN asset name                       (default rolling master)
#      WITH_OS        1 = also write dist/JukaHub-OS-SDCARD.zip  (default 1)

# ---------------------------------------------------------------------------
set -euo pipefail

cd "$(dirname "$0")"

APP_NAME="JukaHub"
APP_DIR_NAME="JukaHub"
SYSROOT="${SYSROOT:-/usr/local/aarch64-linux-gnu-7.5.0-linaro/sysroot}"
WITH_YTDLP="${WITH_YTDLP:-1}"
WITH_FFMPEG="${WITH_FFMPEG:-1}"
FFMPEG_BUILD="${FFMPEG_BUILD:-ffmpeg-master-latest-linuxarm64-gpl}"
YTDLP_URL="${YTDLP_URL:-https://github.com/yt-dlp/yt-dlp/releases/latest/download/yt-dlp_linux_aarch64}"
FFMPEG_URL="${FFMPEG_URL:-https://github.com/BtbN/FFmpeg-Builds/releases/download/latest/${FFMPEG_BUILD}.tar.xz}"

OUT="dist"
STAGE="$OUT/${APP_NAME}-SDCARD"
PKG="$STAGE/Apps/$APP_DIR_NAME"
REQ="$PKG/required"

say() { printf '\n\033[1;36m==> %s\033[0m\n' "$*"; }

# The toolchain image ships wget but not always curl.
fetch() {
    url="$1"; dest="$2"
    if command -v curl >/dev/null 2>&1; then
        curl -fL --retry 3 -o "$dest" "$url"
    else
        wget -q -O "$dest" "$url"
    fi
}

rm -rf "$STAGE"
mkdir -p "$PKG" "$REQ"

# ------------------------------------------------------------------ 1. build
say "Building $APP_NAME for linux/arm64 (CGO + SDL2)"
export SYSROOT
export CC="aarch64-linux-gnu-gcc --sysroot=$SYSROOT"
export CXX="aarch64-linux-gnu-g++ --sysroot=$SYSROOT"
export CGO_CFLAGS="-I$SYSROOT/usr/include -I/usr/aarch64-linux-gnu/include -I/usr/aarch64-linux-gnu/include/SDL2 -I/usr/include/SDL2 -D_REENTRANT"
export CGO_LDFLAGS="-L$SYSROOT/usr/lib -L/usr/lib/aarch64-linux-gnu -lSDL2_image -lSDL2_ttf -lSDL2 -ldl -lpthread -lm"
export GOOS=linux
export GOARCH=arm64
export CGO_ENABLED=1
export GOTOOLCHAIN="${GOTOOLCHAIN:-auto}"

echo "    CC          = $CC"
echo "    SYSROOT     = $SYSROOT"
go version
# go:embed reads player/helpdocs, not ../docs. Refresh both pages before the
# device binary is built so this package contains the current Help text.
mkdir -p helpdocs
for f in GETTING_STARTED.md CONTROLS.md; do
    tr -d '\r' < "../docs/$f" > "helpdocs/$f.tmp"
    mv -f "helpdocs/$f.tmp" "helpdocs/$f"
done
go build -trimpath -ldflags "-s -w" -o "$PKG/$APP_NAME" .
# jukaboot: JukaHub OS's own process 1 on the Smart Pro SD image
# (os/smartpro/build_image.py takes it from the package). Pure Go and static.
CGO_ENABLED=0 go build -trimpath -buildmode=exe -ldflags "-s -w" -o "$PKG/jukaboot" ./cmd/jukaboot

# Remote Play helpers, when native/build-helpers.sh (in CI the
# remote-play-helpers workflow) has produced them; this script does not build
# them itself. native/bin is where both put them, bin/ where older checkouts of
# build-helpers.sh did. A CI artifact loses the exec bit, so presence is enough.
HELPERS_DIR=""
for dir in native/bin bin; do
    if [ -f "$dir/chiaki-stream" ] && [ -f "$dir/chiaki-regist" ]; then
        HELPERS_DIR="$dir"
        break
    fi
done
if [ -n "$HELPERS_DIR" ]; then
    mkdir -p "$PKG/bin"
    cp "$HELPERS_DIR/chiaki-stream" "$HELPERS_DIR/chiaki-regist" "$PKG/bin/"
    chmod 755 "$PKG/bin/chiaki-stream" "$PKG/bin/chiaki-regist"
    echo "    Remote Play helpers: $HELPERS_DIR"
    # The Moonlight helper, optional (its build may fail on its own).
    if [ -f "$HELPERS_DIR/moonlight-stream" ]; then
        cp "$HELPERS_DIR/moonlight-stream" "$PKG/bin/"
        chmod 755 "$PKG/bin/moonlight-stream"
        echo "    Moonlight helper: $HELPERS_DIR/moonlight-stream"
    else
        echo "    (no moonlight-stream in $HELPERS_DIR: the package ships without Moonlight streaming)"
    fi
    # The In-game indicators hook (ingamehud.go), optional as well.
    if [ -f "$HELPERS_DIR/libjukaosd.so" ]; then
        cp "$HELPERS_DIR/libjukaosd.so" "$PKG/bin/"
        chmod 644 "$PKG/bin/libjukaosd.so"
    fi
else
    echo "    (no Remote Play helpers in native/bin: the package ships without Remote Play streaming)"
fi
# Offline speech for Smart Pro: quick English recognition plus Whisper for
# other languages and a fallback. CI verifies every download before packaging.
STT_DIR=native/bin/juka-whisper
STT_BIN_SHA=$(awk '$1 == "binary" && $2 == "sha256" { print $3 }' "$STT_DIR/BUILDINFO.txt" 2>/dev/null || true)
STT_VOSK_BIN_SHA=$(awk '$1 == "vosk" && $2 == "binary" && $3 == "sha256" { print $4 }' "$STT_DIR/BUILDINFO.txt" 2>/dev/null || true)
# Whisper tiny with 8-bit weights, which build-stt.sh made from the pinned
# model (BUILDINFO.txt names both digests).
STT_MODEL_SHA=$(awk '$1 == "model" && $2 == "sha256" { print $3 }' "$STT_DIR/BUILDINFO.txt" 2>/dev/null || true)
if [ -f "$STT_DIR/whisper-cli" ] && [ -f "$STT_DIR/ggml-tiny-q8_0.bin" ] && [ -f "$STT_DIR/LICENSE.txt" ] && \
    [ -f "$STT_DIR/vosk-cli" ] && [ -f "$STT_DIR/libvosk.so" ] && [ -f "$STT_DIR/vosk-model-small-en-us-0.15.zip" ] && [ -f "$STT_DIR/VOSK_LICENSE.txt" ] && \
    [ -n "$STT_BIN_SHA" ] && [ -n "$STT_VOSK_BIN_SHA" ] && [ -n "$STT_MODEL_SHA" ] && \
    grep -q '^source model sha256 be07e048e1e599ad46341c8d2a135645097a538221678b7acdd1b1919c6e1b21$' "$STT_DIR/BUILDINFO.txt" && \
    [ "$(sha256sum "$STT_DIR/whisper-cli" | cut -d' ' -f1)" = "$STT_BIN_SHA" ] && \
    [ "$(sha256sum "$STT_DIR/vosk-cli" | cut -d' ' -f1)" = "$STT_VOSK_BIN_SHA" ] && \
    printf '%s  %s\n' 0e9df29f060a93cf3df3263a4d3635e1b75688a5fd84e86ade1599372e3c9597 "$STT_DIR/libvosk.so" | sha256sum -c - > /dev/null && \
    printf '%s  %s\n' 30f26242c4eb449f948e42cb302dd7a686cb29a3423a8367f99ff41780942498 "$STT_DIR/vosk-model-small-en-us-0.15.zip" | sha256sum -c - > /dev/null && \
    printf '%s  %s\n' "$STT_MODEL_SHA" "$STT_DIR/ggml-tiny-q8_0.bin" | sha256sum -c - > /dev/null; then
    mkdir -p "$PKG/juka-whisper"
    cp "$STT_DIR/whisper-cli" "$STT_DIR/ggml-tiny-q8_0.bin" "$STT_DIR/BUILDINFO.txt" "$STT_DIR/LICENSE.txt" \
        "$STT_DIR/vosk-cli" "$STT_DIR/libvosk.so" "$STT_DIR/VOSK_LICENSE.txt" "$PKG/juka-whisper/"
    unzip -q "$STT_DIR/vosk-model-small-en-us-0.15.zip" -d "$PKG/juka-whisper"
    test -s "$PKG/juka-whisper/vosk-model-small-en-us-0.15/am/final.mdl"
    chmod 755 "$PKG/juka-whisper/whisper-cli" "$PKG/juka-whisper/vosk-cli"
    echo "    Offline speech: $PKG/juka-whisper"
else
    echo "ERROR: verified offline speech is required for the Smart Pro SD-card package" >&2
    exit 1
fi
if [ -d native/libs/brick-stock ]; then
    mkdir -p "$PKG/libs/brick-stock"
    cp -a native/libs/brick-stock/. "$PKG/libs/brick-stock/"
fi
# AndroidRT, the Android-app runtime, when native/build-runtimes.sh (in CI the
# remote-play-helpers workflow) has produced its package: checked (one folder,
# every file in its SHA256SUMS and matching) and unpacked into androidrt/
# beside the binary. Without it the card simply has no Android-app runtime.
if [ -f native/bin/JukaHub-AndroidRT-linux-arm64.zip ]; then
    if sh native/build-runtimes.sh unpack native/bin/JukaHub-AndroidRT-linux-arm64.zip "$PKG/androidrt"; then
        # AndroidRT's strict license beside the runtime and at the app root,
        # named so it cannot be mistaken for the repository's AGPL-3.0.
        cp -f "$PKG/androidrt/JukaHub-AndroidRT-LICENSE.txt" "$PKG/JukaHub-AndroidRT-LICENSE.txt"
        echo "    AndroidRT: $PKG/androidrt"
    else
        rm -rf "$PKG/androidrt"
        echo "    WARNING: the AndroidRT package in native/bin does not verify; the package ships without it" >&2
    fi
else
    echo "    (no AndroidRT package in native/bin: the package ships without androidrt/)"
fi

# JukaHub Spatial, the game-audio plugin (spatialfx/README.md), with the same
# cross compiler ($CC above) into lib/, where spatial_games.go looks for it. A
# failed build only warns: the package then ships without it and Tools -> Audio
# says the game plugin is not installed.
if CROSS=aarch64-linux-gnu- OUT="$PKG/lib" sh spatialfx/build.sh; then
    echo "    game audio plugin: $PKG/lib/jukahub-spatial.so"
else
    echo "    WARNING: the game audio plugin did not build; the package ships without it" >&2
    rmdir "$PKG/lib" 2>/dev/null || true
fi

# `file` is not installed in every toolchain image; it is only for the log.
if command -v file >/dev/null 2>&1; then
    file "$PKG/$APP_NAME"
else
    echo "    (the 'file' utility is not installed here; skipping the type report)"
fi

# The device rootfs already ships these; make sure we link against the SONAME
# it actually provides (libSDL2-2.0.so.0 ...), not a bare libSDL2.so.
say "Dynamic libraries the binary expects from the device"
readelf -d "$PKG/$APP_NAME" | grep NEEDED || true

# --------------------------------------------------------------- 2. app files
say "Staging app files"
cp -f trimui/Apps/$APP_DIR_NAME/config.json "$PKG/config.json"
cp -f launch.sh                            "$PKG/launch.sh"
cp -f launch-nx.sh                         "$PKG/launch-nx.sh"
cp -f custom.sh                            "$PKG/custom.sh"
cp -f trimui/setterm                       "$PKG/setterm"
cp -f trimui/Apps/$APP_DIR_NAME/icon.png     "$PKG/icon.png"
cp -f trimui/jukaconfig.device.json          "$PKG/jukaconfig.json"
cp -f Inter-Regular.ttf                      "$PKG/Inter-Regular.ttf"
cp -f background.jpg                         "$PKG/background.jpg"
# Tools -> Security & trust opens SECURITY.md in its reader; without the file it
# shows a short built-in summary instead, so a missing copy is not fatal.
if [ -f ../SECURITY.md ]; then
    cp -f ../SECURITY.md "$PKG/SECURITY.md"
fi
# The repository license notice: JukaHub is AGPL-3.0, AndroidRT is not.
cp -f ../NOTICE "$PKG/JukaHub-NOTICE.txt"
chmod +x "$PKG/launch.sh" "$PKG/launch-nx.sh" "$PKG/custom.sh" "$PKG/setterm" "$PKG/$APP_NAME"

# ------------------------------------------------------------------ 3. tools
if [ "$WITH_YTDLP" = "1" ]; then
    say "Downloading yt-dlp (ARM64 static, no Python needed)"
    fetch "$YTDLP_URL" "$REQ/yt-dlp"
    chmod +x "$REQ/yt-dlp"
    # Never probe --version here: this script runs on an x86 build host, so the
    # ARM64 binary cannot execute and a failed probe says nothing about it.
    ls -l "$REQ/yt-dlp"
fi

if [ "$WITH_FFMPEG" = "1" ]; then
    say "Downloading $FFMPEG_BUILD"
    TMP="$(mktemp -d)"
    fetch "$FFMPEG_URL" "$TMP/ffmpeg.tar.xz"
    tar -xJf "$TMP/ffmpeg.tar.xz" -C "$TMP"
    BINDIR="$(find "$TMP" -type d -name bin | head -n1)"
    # The static builds ship with symbols (~130 MB each). Stripping drops that
    # to a fraction; the handhelds only have 1 GB of RAM and a FAT32 card, so
    # the size matters more than being able to debug ffmpeg.
    # ffplay stays out of the package: nothing in JukaHub runs it (the embedded
    # player decodes with ffmpeg), and BtbN links it against X11, which the
    # handheld does not have, so it could not even start there.
    STRIP="$(command -v aarch64-linux-gnu-strip || true)"
    for tool in ffmpeg ffprobe; do
        if [ -f "$BINDIR/$tool" ]; then
            cp -f "$BINDIR/$tool" "$REQ/$tool"
            if [ -n "$STRIP" ]; then
                "$STRIP" --strip-unneeded "$REQ/$tool" 2>/dev/null || \
                    echo "    warn: could not strip $tool (shipping unstripped)"
            fi
            chmod +x "$REQ/$tool"
        fi
    done
    rm -rf "$TMP"
    ls -la "$REQ"
fi

[ -f "$REQ/yt-dlp" ] || echo "    (no yt-dlp in package)"
chmod +x "$REQ"/* 2>/dev/null || true

# --------------------------------------------------------------- 4. manifest
VERSION="$(grep -o '"Version"[^,]*' jukaconfig.json | head -n1 | sed 's/.*: *"//; s/"$//')"
cat > "$PKG/VERSION.txt" <<EOF
$APP_NAME $VERSION
built:     $(date -u +%Y-%m-%dT%H:%M:%SZ)
target:    TrimUI Smart Pro (linux/arm64, stock OS)
install:   extract this Apps/JukaHub folder into the root of the SD card
EOF

# ------------------------------------------------------------------ 5. zip
say "Creating archive"
# $OUT is relative to the script directory, so resolve it before cd'ing into
# $STAGE - otherwise zip looks for dist/.../dist/... and fails with I/O error.
OUT_ABS="$(cd "$OUT" && pwd)"
( cd "$STAGE" && zip -qr "$OUT_ABS/${APP_NAME}-SDCARD.zip" Apps )

# The same card as JukaHub OS: an SD-card root that boots straight into it
# (trimui/make-os-package.sh). WITH_OS=0 skips it; a failure only warns.
if [ "${WITH_OS:-1}" = "1" ]; then
    say "Creating the JukaHub OS archive"
    bash trimui/make-os-package.sh "$PKG" "$OUT_ABS/${APP_NAME}-OS-SDCARD.zip" ||
        echo "warning: the JukaHub OS archive could not be made" >&2
fi

SIZE="$(du -h "$OUT/${APP_NAME}-SDCARD.zip" | cut -f1)"

{
    echo "$APP_NAME $VERSION  —  TrimUI Smart Pro (linux/arm64)"
    echo "archive: $OUT/${APP_NAME}-SDCARD.zip ($SIZE)"
    echo
    echo "linked libraries:"
    readelf -d "$PKG/$APP_NAME" | grep NEEDED || true
    echo
    echo "contents:"
    find "$STAGE" -maxdepth 4 -type f -printf '%10s  %P\n' | sort -k2
} > "$OUT/build-summary.txt"

say "Done"
echo
echo "  archive : $OUT/${APP_NAME}-SDCARD.zip ($SIZE)"
echo "  folder  : $STAGE/Apps/$APP_DIR_NAME"
echo
find "$STAGE" -maxdepth 4 -type f -printf '  %10s  %P\n' | sort -k2
echo
echo "Copy the Apps folder from the archive to the root of your SD card,"
echo "then reboot the device and open the Apps menu."
