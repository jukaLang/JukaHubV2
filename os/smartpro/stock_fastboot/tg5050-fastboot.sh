#!/bin/sh
# Reversible boot acceleration for the verified stock TG5050 (Smart Pro S)
# firmware 1.0.1 and 1.0.2. Installed by default when JukaHub starts at login;
# run "restore" from the SD card to undo it.

BASE=${0%/*}
[ "$BASE" != "$0" ] || BASE=.
BASE=$(CDPATH= cd "$BASE" 2>/dev/null && pwd -P) || exit 1
APP=${BASE%/stock_fastboot}
case "$APP" in
    /mnt/SDCARD/Apps/JukaHub | /mnt/SDCARD/Apps/JukaHub-Trimui) ;;
    *) echo 'stock-fastboot: unexpected app location' >&2; exit 1 ;;
esac

RUN=/usr/trimui/bin/runtrimui.sh
RUN_OLD=$APP/data/stock-tg5050-runtrimui.sh
S88=/etc/init.d/S88runtrimui
S20=/etc/init.d/S20mdev
MDEV_CONF=/etc/mdev.conf
CARD_INSERT=/etc/mdev/sdcard_insert
RC_S=/etc/init.d/rcS
QUIET=/etc/init.d/S00jukahub-quietboot
PREFETCH=/etc/init.d/S86jukahub-earlyprefetch
BOOST=/mnt/SDCARD/System/starts/00-jukahub-bootboost.sh
PREFETCH_WANT=/tmp/jukahub-tg5050-prefetch.$$
BOOST_WANT=/tmp/jukahub-tg5050-boost.$$
RUN_ORIGINAL_SHA=beaf8704baf489291b5a073665ad04eca0f06dc10ff40950f2257669b16df996
RUN_PATCHED_SHA=7d8efadd0b1adbac0cb898e266e4e1a3fa8834d0df20a468519968046e7df214
S88_SHA=056896c3e46b4d6fbfae9892003dc359e08d7d6da4c5bdf6407277e68c4f82fd
S20_SHA=06691547110b8a8591806a56be8305e9a9b7b413c3cf3c527a77e1e5c41dc1a8
MDEV_CONF_SHA=587c5fa47358e9c3817d7c64c801091fb6d39a9c526556c9d1048b69bb05f089
CARD_INSERT_SHA=c90f4854b99456f4eb8d95fe15ff75b29dc6366da41b7ca0ff1ea3580aee56d7
RC_S_SHA=dc1615df9f2012b20b81ffad8e07e16293039ba7fd897854ca3646d6cfea0c0f
QUIET_SHA=c45709b2fcf329b742aa0751a7a2fb7aed1db7c5f71dcb3875667f279fb56680
PREFETCH_SHA=1ff1b27ffd2c10d22c8938cadbdc011b4dc0d9ff5c4fd2b7817f910a514cf9a3
BOOST_SHA=ce5eddcf0c6766fd8a0ed5d4189e31ea5e7eb6dff57d9a64a5e1948ca13c9dd4

trap 'rm -f "$PREFETCH_WANT" "$BOOST_WANT"' 0
fail() { echo "stock-fastboot: $*" >&2; exit 1; }
digest() { sha256sum "$1" 2>/dev/null | cut -d ' ' -f1; }
original_run() { [ "$(digest "$1")" = "$RUN_ORIGINAL_SHA" ]; }
same() { [ -f "$1" ] && cmp -s "$1" "$2"; }
installed() {
    original_run "$RUN_OLD" &&
        same "$RUN" "$BASE/tg5050-runtrimui-patched" &&
        same "$QUIET" "$BASE/tg5050-jukahub-quietboot" &&
        same "$PREFETCH" "$PREFETCH_WANT" &&
        same "$BOOST" "$BOOST_WANT"
}

copy_boot_file() {
    dst=$2
    tmp=$dst.jukahub-new
    cp "$1" "$tmp" || fail "cannot write $tmp"
    chmod 755 "$tmp" || fail "cannot set permissions on $tmp"
    mv -f "$tmp" "$dst" || fail "cannot replace $dst"
}

prepare() {
    [ "$(id -u)" = 0 ] || fail 'root is required'
    [ "$(cat /etc/model 2>/dev/null)" = TG5050 ] || fail 'this is not the verified Smart Pro S model'
    tr '\0' '\n' </proc/device-tree/compatible 2>/dev/null | grep -q 'sun55iw3' ||
        fail 'this is not the verified Smart Pro S SoC'
    [ "$(cat /sys/block/mmcblk1/device/type 2>/dev/null)" = SD ] || fail 'the app card is not the removable SD card'
    sed "s|@APP_DIR@|$APP|g" "$BASE/tg5050-jukahub-earlyprefetch" >"$PREFETCH_WANT" || fail 'cannot prepare the early read-ahead'
    sed "s|@APP_DIR@|$APP|g" "$BASE/tg5050-00-jukahub-bootboost.sh" >"$BOOST_WANT" || fail 'cannot prepare the CPU boost'
    [ -f "$BASE/tg5050-runtrimui-patched" ] && [ -f "$BASE/tg5050-jukahub-quietboot" ] &&
        [ -f "$BASE/tg5050-jukahub-earlyprefetch" ] && [ -f "$BASE/tg5050-00-jukahub-bootboost.sh" ] ||
        fail 'package files are missing'
    [ "$(digest "$BASE/tg5050-runtrimui-patched")" = "$RUN_PATCHED_SHA" ] || fail 'launcher patch in package is damaged'
    [ "$(digest "$BASE/tg5050-jukahub-quietboot")" = "$QUIET_SHA" ] || fail 'quiet boot hook in package is damaged'
    [ "$(digest "$BASE/tg5050-jukahub-earlyprefetch")" = "$PREFETCH_SHA" ] || fail 'early read-ahead hook in package is damaged'
    [ "$(digest "$BASE/tg5050-00-jukahub-bootboost.sh")" = "$BOOST_SHA" ] || fail 'CPU boost hook in package is damaged'
}

install() {
    [ -f "$APP/launch.sh" ] && [ -f "$APP/JukaHub" ] || fail 'JukaHub is incomplete'
    [ -f /mnt/SDCARD/System/starts/jukahub-autostart.sh ] || fail 'JukaHub boot hook is missing'

    # Recognize only the inspected firmware and our own prior files. A
    # firmware update or another mod keeps control of its own boot scripts.
    [ "$(digest "$S88")" = "$S88_SHA" ] || fail 'stock runtrimui service is unfamiliar; left untouched'
    [ "$(digest "$S20")" = "$S20_SHA" ] || fail 'stock mdev service is unfamiliar; left untouched'
    [ "$(digest "$MDEV_CONF")" = "$MDEV_CONF_SHA" ] || fail 'stock mdev rules are unfamiliar; left untouched'
    [ "$(digest "$CARD_INSERT")" = "$CARD_INSERT_SHA" ] || fail 'stock SD mount hook is unfamiliar; left untouched'
    [ "$(digest "$RC_S")" = "$RC_S_SHA" ] || fail 'stock startup runner is unfamiliar; left untouched'
    { original_run "$RUN" || same "$RUN" "$BASE/tg5050-runtrimui-patched"; } || fail 'stock launcher script is unfamiliar; left untouched'
    [ ! -e "$RUN_OLD" ] || original_run "$RUN_OLD" || fail 'stock launcher backup is unfamiliar'
    { [ ! -e "$RUN_OLD" ] && original_run "$RUN"; } || [ -e "$RUN_OLD" ] || fail 'stock launcher backup is missing'
    { [ ! -e "$QUIET" ] || same "$QUIET" "$BASE/tg5050-jukahub-quietboot"; } || fail 'quiet boot hook is unfamiliar'
    { [ ! -e "$PREFETCH" ] || same "$PREFETCH" "$PREFETCH_WANT"; } || fail 'early read-ahead hook is unfamiliar'
    { [ ! -e "$BOOST" ] || same "$BOOST" "$BOOST_WANT"; } || fail 'CPU boost hook is unfamiliar'
    if installed; then
        echo 'stock-fastboot: installed'
        return 0
    fi

    mkdir -p "$APP/data" || fail 'cannot make the backup folder'
    if [ ! -e "$RUN_OLD" ]; then cp -p "$RUN" "$RUN_OLD" || fail 'cannot back up stock launcher'; fi
    same "$QUIET" "$BASE/tg5050-jukahub-quietboot" || copy_boot_file "$BASE/tg5050-jukahub-quietboot" "$QUIET"
    same "$PREFETCH" "$PREFETCH_WANT" || copy_boot_file "$PREFETCH_WANT" "$PREFETCH"
    same "$BOOST" "$BOOST_WANT" || copy_boot_file "$BOOST_WANT" "$BOOST"
    same "$RUN" "$BASE/tg5050-runtrimui-patched" || copy_boot_file "$BASE/tg5050-runtrimui-patched" "$RUN"
    sync
    echo 'stock-fastboot: installed; next power-on uses the faster path'
}

restore() {
    bad=0
    if same "$RUN" "$BASE/tg5050-runtrimui-patched"; then
        if original_run "$RUN_OLD"; then
            copy_boot_file "$RUN_OLD" "$RUN"
        else
            echo 'stock-fastboot: stock launcher backup is missing; kept its patch' >&2
            bad=1
        fi
    elif [ -e "$RUN_OLD" ] && ! original_run "$RUN"; then
        echo 'stock-fastboot: stock launcher script changed; kept it' >&2
        bad=1
    fi
    if same "$BOOST" "$BOOST_WANT"; then
        rm -f "$BOOST" || bad=1
    elif [ -e "$BOOST" ]; then
        echo 'stock-fastboot: CPU boost hook changed; kept it' >&2
        bad=1
    fi
    if same "$PREFETCH" "$PREFETCH_WANT"; then
        rm -f "$PREFETCH" || bad=1
    elif [ -e "$PREFETCH" ]; then
        echo 'stock-fastboot: early read-ahead hook changed; kept it' >&2
        bad=1
    fi
    if same "$QUIET" "$BASE/tg5050-jukahub-quietboot"; then
        rm -f "$QUIET" || bad=1
    elif [ -e "$QUIET" ]; then
        echo 'stock-fastboot: quiet boot hook changed; kept it' >&2
        bad=1
    fi
    sync
    [ "$bad" = 0 ] || exit 1
    echo 'stock-fastboot: restored stock startup; JukaHub stays installed'
}

prepare
case "${1:-}" in
    install) install ;;
    restore) restore ;;
    status)
        if installed; then
            echo 'stock-fastboot: installed'
        else
            echo 'stock-fastboot: stock or partial startup'
        fi
        ;;
    *) fail 'use: install | restore | status' ;;
esac
