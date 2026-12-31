#!/bin/sh
# Run the AndroidRT app corpus from tmp/app-corpus through the host loader.
#
# Expected-pass list: ten baseline apps plus K-9 Mail, SmartTube, VLC, Aegis,
# Simple Contacts, Simple Music Player, AnkiDroid and NewPipe.
# Organic Maps and LibreTorrent are also run and reported, but do not fail the
# script: they are documented native-library blockers.
#
#   sh player/androidrt/tests/smoke/manual/run-app-corpus.sh
#   SECS=6 sh .../run-app-corpus.sh
set -u
ROOT=$(cd "$(dirname "$0")/../../../../.." && pwd)
CORPUS="$ROOT/tmp/app-corpus"
SECS=${SECS:-6}

PASS_APPS="
de.danoeh.antennapod_3130095.apk
com.termux_1002.apk
com.simplemobiletools.gallery_207.apk
com.simplemobiletools.filemanager.pro_136.apk
com.simplemobiletools.calendar.pro_240.apk
com.simplemobiletools.notes.pro_114.apk
com.simplemobiletools.flashlight_66.apk
com.simplemobiletools.calculator_61.apk
com.simplemobiletools.clock_42.apk
com.simplemobiletools.keyboard_24.apk
com.fsck.k9_39048.apk
SmartTube_stable_32.97_arm64-v8a.apk
org.videolan.vlc_13070208.apk
com.beemdevelopment.aegis_82.apk
com.simplemobiletools.contacts.pro_107.apk
com.simplemobiletools.musicplayer_119.apk
com.ichi2.anki_225033004.apk
org.schabi.newpipe_1017.apk
"
BLOCKED_APPS="
app.organicmaps_26120205.apk
org.proninyaroslav.libretorrent_9000354.apk
"

fail=0
run_one() {
    apk=$1
    expect=$2
    name=$(basename "$apk" .apk)
    out=$(cd "$CORPUS" && timeout -s KILL $((SECS * 3 + 40)) sh run.sh "$apk" "$SECS" 2>&1)
    rc=$(printf '%s\n' "$out" | sed -n 's/.* rc=\([0-9][0-9]*\) .*/\1/p')
    frame=$(printf '%s\n' "$out" | sed -n 's/.* frame=\([0-9][0-9]*\) .*/\1/p')
    draw=$(printf '%s\n' "$out" | sed -n 's/.* draw=\([a-z]*\) .*/\1/p')
    cview=$(printf '%s\n' "$out" | sed -n 's/.* cview=\([a-z]*\) .*/\1/p')
    log="$CORPUS/logs/$name.log"
    uncaught=0
    [ -f "$log" ] && uncaught=$(grep -ac 'thread reported an uncaught exception\|static initialiser' "$log")
    ok=no
    if [ "${rc:-x}" = 0 ] && [ "${frame:-0}" = 2764816 ] && [ "$draw" = yes ] && [ "$cview" = yes ] && [ "$uncaught" = 0 ]; then
        ok=yes
    fi
    if [ "$expect" = pass ] && [ "$ok" != yes ]; then
        fail=1
        verdict=FAIL
    elif [ "$expect" = pass ]; then
        verdict=PASS
    else
        verdict=BLOCKED
    fi
    printf '%-48s %-7s rc=%-3s frame=%-8s draw=%-3s cview=%-3s uncaught=%-2s %s\n' \
        "$name" "$expect" "${rc:-?}" "${frame:-0}" "${draw:-?}" "${cview:-?}" "$uncaught" "$verdict"
}

printf '%-48s %-7s %-7s %-12s %-7s %-7s %-8s %s\n' "APP" "GROUP" "rc" "frame" "draw" "cview" "uncaught" "RESULT"
for apk in $PASS_APPS; do
    run_one "$apk" pass
done
for apk in $BLOCKED_APPS; do
    run_one "$apk" blocked
done
printf '%-48s %-7s %s\n' "Simple Video Player" "missing" "NO APK FOUND (see docs/ANDROID.md)"

if [ "$fail" -ne 0 ]; then
    echo "CORPUS RESULT: FAIL"
    exit 1
fi
echo "CORPUS RESULT: PASS (18/18 expected apps draw a frame, exit 0, no uncaught exception)"
