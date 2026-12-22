#!/bin/sh
# Reversible trim of stock startup services on the verified TG5040 (Smart Pro).
#   boot-trim.sh status | apply | restore
#
# A service is parked (its /etc/rc.d link moved to the card, so the firmware's
# own start loop never sees it) only when ALL of these hold:
#   - the list (boot-trim.list) names it with the SHA-256 of the script it
#     points at, and the script on this device matches that hash (a firmware
#     update changes the hash, so nothing is touched on a firmware nobody
#     inspected);
#   - its name is not on the protected list below (storage, device nodes,
#     input, display, audio, network, JukaHub's own hooks, the launcher);
#   - this is the verified model, and root.
# Nothing is deleted and no script is edited: "restore" moves every link back.
# The kernel and bootloader are never touched. The shipped list is empty.

BASE=${0%/*}
[ "$BASE" != "$0" ] || BASE=.
BASE=$(CDPATH= cd "$BASE" 2>/dev/null && pwd -P) || exit 1
APP=${BASE%/stock_fastboot}
# A fake root for tests. With it set the device checks are skipped, so only a
# caller that names a root (never the firmware's boot path) can bypass them.
ROOT=${JUKAHUB_TRIM_ROOT:-}
LIST=${JUKAHUB_TRIM_LIST:-$BASE/boot-trim.list}
RCD=$ROOT/etc/rc.d
PARK=${JUKAHUB_TRIM_PARK:-$APP/data/boot-trim}

fail() { echo "boot-trim: $*" >&2; exit 1; }

protected() {
    case "$1" in
    *mount* | *udev* | *fsck* | *sdcard* | *earlysd* | *runtrimui* | *jukahub* | *sysfs* | *devfs* | \
        *urandom* | *modules* | *dbus* | *network* | *wifi* | *wpa* | *udhcpc* | *input* | *display* | \
        *disp* | *audio* | *alsa* | *sound* | *gpio* | *power* | *battery* | *rcS* | *boot* | *log*) return 0 ;;
    esac
    return 1
}

target_file() {
    t=$(readlink "$1" 2>/dev/null) || return 1
    case "$t" in /*) echo "$ROOT$t" ;; *) echo "$RCD/$t" ;; esac
}

prepare() {
    if [ -z "$ROOT" ]; then
        [ "$(id -u)" = 0 ] || fail 'root is required'
        [ "$(cat /etc/model 2>/dev/null)" = TG5040 ] || fail 'only the verified Smart Pro (TG5040) is supported'
        grep -q 'sun50iw10p1' /proc/cmdline 2>/dev/null || fail 'this is not the verified Smart Pro SoC'
    fi
}

# entries prints "name hash" for each usable list line.
entries() {
    [ -f "$LIST" ] || return 0
    while read -r name hash rest; do
        case "$name" in '' | '#'*) continue ;; esac
        printf '%s %s\n' "$name" "$hash"
    done <"$LIST"
}

state_of() { # name hash -> prints state
    n=$1 h=$2
    if protected "$n"; then echo "refused (protected name)"; return; fi
    if [ -e "$PARK/$n" ] || [ -L "$PARK/$n" ]; then echo parked; return; fi
    if [ ! -L "$RCD/$n" ]; then echo "not present"; return; fi
    f=$(target_file "$RCD/$n") || { echo "unreadable link"; return; }
    [ "$(sha256sum "$f" 2>/dev/null | cut -d' ' -f1)" = "$h" ] || { echo "skipped (script differs from the inspected one)"; return; }
    echo active
}

status() {
    entries | while read -r n h; do
        printf '%s: %s\n' "$n" "$(state_of "$n" "$h")"
    done
    [ -d "$PARK" ] && for p in "$PARK"/*; do
        [ -L "$p" ] && echo "parked on the card: ${p##*/}"
    done
    return 0
}

apply() {
    prepare
    mkdir -p "$PARK" || fail 'cannot make the park folder'
    list=$PARK/.apply.$$
    entries >"$list"
    bad=0
    while read -r n h; do
        s=$(state_of "$n" "$h")
        if [ "$s" = active ]; then
            if mv "$RCD/$n" "$PARK/$n"; then echo "parked $n"; else echo "cannot park $n" >&2; bad=1; fi
        else
            echo "left $n: $s"
        fi
    done <"$list"
    rm -f "$list"
    sync 2>/dev/null
    [ "$bad" = 0 ] || exit 1
}

restore() {
    prepare
    [ -d "$PARK" ] || { echo 'nothing parked'; return 0; }
    bad=0
    for p in "$PARK"/*; do
        [ -L "$p" ] || continue
        n=${p##*/}
        if [ -e "$RCD/$n" ] || [ -L "$RCD/$n" ]; then
            echo "restore: $n already exists in rc.d; left parked" >&2
            bad=1
            continue
        fi
        mv "$p" "$RCD/$n" && echo "restored $n" || bad=1
    done
    sync 2>/dev/null
    [ "$bad" = 0 ] || exit 1
}

case "$1" in
status) status ;;
apply) apply ;;
restore) restore ;;
*) echo 'usage: boot-trim.sh status|apply|restore' >&2; exit 2 ;;
esac
