#!/usr/bin/env bash
# ---------------------------------------------------------------------------
# JukaHub SD-card installer
#
# Eliminates the manual folder creation that setup friction comes from: point
# this script at a built JukaHub package (a JukaHub-Trimui / JukaHub-SDCARD
# folder or its zip) and at the SD card's mount point, and it places every
# file where the stock launcher expects it (Apps/JukaHub/...). No folder has
# to be created by hand.
#
# Usage:
#   scripts/install-sdcard.sh <sd-card-mount> [package-dir-or-zip]
#
# Examples:
#   scripts/install-sdcard.sh /media/stepan/SDCARD
#   scripts/install-sdcard.sh /media/stepan/SDCARD ./player/dist/JukaHub-SDCARD
#   scripts/install-sdcard.sh /media/stepan/SDCARD ./JukaHub-Trimui.zip
# ---------------------------------------------------------------------------
set -euo pipefail

if [ "$#" -lt 1 ]; then
    echo "usage: $0 <sd-card-mount> [package-dir-or-zip]" >&2
    exit 2
fi

SD="$1"
PKG_INPUT="${2:-}"

if [ ! -d "$SD" ]; then
    echo "error: SD card mount point not found: $SD" >&2
    exit 1
fi

# Resolve the package directory (extract a zip if one was given).
WORK=""
cleanup() { [ -n "$WORK" ] && rm -rf "$WORK"; }
trap cleanup EXIT

if [ -z "$PKG_INPUT" ]; then
    # Look for a built package in the usual places.
    for cand in "player/dist/JukaHub-SDCARD" "JukaHub-SDCARD" "JukaHub-Trimui"; do
        if [ -d "$cand/Apps/JukaHub" ]; then PKG_INPUT="$cand"; break; fi
        if [ -d "$cand" ] && [ -f "$cand/JukaHub" ]; then PKG_INPUT="$cand"; break; fi
    done
fi

if [ -z "$PKG_INPUT" ]; then
    echo "error: no package given and none found in player/dist/JukaHub-SDCARD, JukaHub-SDCARD or JukaHub-Trimui" >&2
    exit 1
fi

if [ -f "$PKG_INPUT" ]; then
    case "$PKG_INPUT" in
        *.zip)
            WORK="$(mktemp -d)"
            unzip -q "$PKG_INPUT" -d "$WORK"
            # The archive may contain Apps/ at its root or a single top folder.
            if [ -d "$WORK/Apps/JukaHub" ]; then
                PKG_DIR="$WORK"
            else
                PKG_DIR="$(find "$WORK" -maxdepth 2 -type d -name JukaHub -path '*/Apps/*' | head -n1 | sed 's#/Apps/JukaHub##')"
                [ -n "$PKG_DIR" ] || { echo "error: could not find Apps/JukaHub in the archive" >&2; exit 1; }
            fi
            ;;
        *)
            echo "error: unsupported package file: $PKG_INPUT" >&2
            exit 1
            ;;
    esac
else
    PKG_DIR="$PKG_INPUT"
fi

# Find the JukaHub app folder inside the package.
if [ -d "$PKG_DIR/Apps/JukaHub" ]; then
    SRC="$PKG_DIR/Apps/JukaHub"
elif [ -f "$PKG_DIR/JukaHub" ] && [ -f "$PKG_DIR/launch.sh" ]; then
    SRC="$PKG_DIR"
else
    echo "error: package does not contain a JukaHub app folder (expected Apps/JukaHub or a folder with JukaHub + launch.sh)" >&2
    exit 1
fi

DEST="$SD/Apps/JukaHub"
mkdir -p "$SD/Apps" "$DEST"
# Copy everything, preserving executability, without clobbering user data files
# that may already exist on the card.
cp -a "$SRC"/. "$DEST"/

# Make sure the launcher and binary are executable (zip/SD cards often drop bits).
chmod +x "$DEST/launch.sh" "$DEST/launch-nx.sh" "$DEST/custom.sh" "$DEST/setterm" "$DEST/JukaHub" 2>/dev/null || true
[ -d "$DEST/required" ] && chmod +x "$DEST"/required/* 2>/dev/null || true
[ -d "$DEST/bin" ] && chmod +x "$DEST"/bin/* 2>/dev/null || true

echo "JukaHub installed into $DEST"
echo "Eject the card, insert it into the handheld, power on, then open Apps -> JukaHub."
echo "If it does not appear, reboot the device (the stock launcher scans Apps/ at boot)."