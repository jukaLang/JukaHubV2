#!/bin/sh
# JukaHub launcher for NX Redux (custom firmware).
# Use this instead of launch.sh when running under NX Redux: it sets the
# host hints JukaHub checks for and keeps the SD card paths intact.

cd "$(dirname "$0")" || exit 1

export JUKAHUB_HOST="${JUKAHUB_HOST:-nxredux}"
export SHARED_USERDATA_PATH="${SHARED_USERDATA_PATH:-/mnt/SDCARD}"

# Do not let the stock firmware OSD or SD-card lend-out hooks run under NX.
export JUKAHUB_DISABLE_STOCK_OSD=1

exec ./launch.sh "$@"
