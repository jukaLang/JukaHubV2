#!/bin/sh
# APK=/path/to.apk SECS=6 sh manual/apk-run.sh
# Stages the APK, runs its launcher for at most SECS seconds drawing into
# tmp/apk-frame.ppm, and exits with the runner's status (124 when the time
# bound stopped an app that never called finish()).
APK=${APK:?set APK to the .apk file}
SECS=${SECS:-6}
HERE=$(cd "$(dirname "$0")/.." && pwd)
. "$HERE/workpath.sh"
if ! smoke_work_check "$HERE/tmp"; then
    echo "the smoke work path has a control or invisible character: $HERE/tmp" >&2
    exit 2
fi
NAME=$(basename "$APK" .apk)
STAGED="$HERE/tmp/stage-$NAME"
rm -rf "$STAGED"
mkdir -p "$STAGED" "$HERE/tmp/apkdata"
python3 -m zipfile -e "$APK" "$STAGED" || exit 2
timeout "$SECS" env \
    ANDROIDPAK_APK="$APK" \
    ANDROIDPAK_STAGED="$STAGED" \
    ANDROIDPAK_DATA="$HERE/tmp/apkdata" \
    ANDROIDPAK_MAINLIB= \
    ANDROIDPAK_INPUT=off \
    ANDROIDPAK_JAVA_WINDOW=windowed \
    ANDROIDPAK_DUMP="$HERE/tmp/apk-frame.ppm" \
    "$HERE/tmp/loader"
