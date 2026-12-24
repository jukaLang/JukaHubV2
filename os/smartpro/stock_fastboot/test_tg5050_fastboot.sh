#!/bin/sh
# Tests tg5050-fastboot.sh against a fake root, without a Smart Pro S.
# The stock-file hashes are replaced with fixture hashes in the fake copy;
# the package hook hashes stay the real ones.
#   sh test_tg5050_fastboot.sh
D=${0%/*}
[ "$D" != "$0" ] || D=.
HERE=$(CDPATH= cd "$D" && pwd -P) || exit 1
for f in tg5050-fastboot.sh tg5050-runtrimui-patched tg5050-jukahub-quietboot \
    tg5050-jukahub-earlysd tg5050-jukahub-earlyprefetch tg5050-00-jukahub-bootboost.sh; do
    [ -f "$HERE/$f" ] || { echo "cannot find $f"; exit 1; }
done
T=$(mktemp -d) || exit 1
trap 'rm -rf "$T"' 0
fails=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fails=$((fails + 1)); }
check() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }
sha() { sha256sum "$1" | cut -d ' ' -f1; }

new_root() {
    R=$T/root$1
    rm -rf "$R"
    mkdir -p "$R"
    R=$(CDPATH= cd "$R" && pwd -P) || exit 1
    APP=$R/mnt/SDCARD/Apps/JukaHub
    SF=$APP/stock_fastboot
    mkdir -p "$SF" "$APP/data" "$R/usr/trimui/bin" "$R/etc/init.d" "$R/etc/mdev" \
        "$R/mnt/SDCARD/System/starts" "$R/proc/device-tree" "$R/sys/block/mmcblk1/device"
    cp "$HERE/tg5050-fastboot.sh" "$HERE/tg5050-runtrimui-patched" \
        "$HERE/tg5050-jukahub-quietboot" "$HERE/tg5050-jukahub-earlysd" \
        "$HERE/tg5050-jukahub-earlyprefetch" "$HERE/tg5050-00-jukahub-bootboost.sh" "$SF/"
    printf '#!/bin/sh\n# stock runtrimui\n' >"$R/usr/trimui/bin/runtrimui.sh"
    printf '#!/bin/sh\n# stock S88\n' >"$R/etc/init.d/S88runtrimui"
    printf '#!/bin/sh\n# stock S20\n' >"$R/etc/init.d/S20mdev"
    printf 'x\n' >"$R/etc/mdev.conf"
    printf 'x\n' >"$R/etc/mdev/sdcard_insert"
    printf '#!/bin/sh\n# stock rcS\n' >"$R/etc/init.d/rcS"
    printf 'TG5050\n' >"$R/etc/model"
    printf 'allwinner,sun55iw3\n' >"$R/proc/device-tree/compatible"
    printf 'SD\n' >"$R/sys/block/mmcblk1/device/type"
    printf '#!/bin/sh\n# autostart\n' >"$R/mnt/SDCARD/System/starts/jukahub-autostart.sh"
    printf '#!/bin/sh\n# launch\n' >"$APP/launch.sh"
    printf '#!/bin/sh\n# app\n' >"$APP/JukaHub"
    # The stock files are fixtures here, so teach the fake copy their hashes.
    sed -e "s/^RUN_ORIGINAL_SHA=.*/RUN_ORIGINAL_SHA=$(sha "$R/usr/trimui/bin/runtrimui.sh")/" \
        -e "s/^S88_SHA=.*/S88_SHA=$(sha "$R/etc/init.d/S88runtrimui")/" \
        -e "s/^S20_SHA=.*/S20_SHA=$(sha "$R/etc/init.d/S20mdev")/" \
        -e "s/^MDEV_CONF_SHA=.*/MDEV_CONF_SHA=$(sha "$R/etc/mdev.conf")/" \
        -e "s/^CARD_INSERT_SHA=.*/CARD_INSERT_SHA=$(sha "$R/etc/mdev/sdcard_insert")/" \
        -e "s/^RC_S_SHA=.*/RC_S_SHA=$(sha "$R/etc/init.d/rcS")/" \
        "$SF/tg5050-fastboot.sh" >"$SF/tg5050-fastboot.tmp" || exit 1
    cat "$SF/tg5050-fastboot.tmp" >"$SF/tg5050-fastboot.sh"
    rm -f "$SF/tg5050-fastboot.tmp"
    export JUKAHUB_TG5050_ROOT=$R
    SF_CMD=$SF/tg5050-fastboot.sh
    cp "$R/usr/trimui/bin/runtrimui.sh" "$T/original-run-$1"
}
tg() { sh "$SF_CMD" "$@"; }
stock_run() { cmp -s "$R/usr/trimui/bin/runtrimui.sh" "$T/original-run-$CASE"; }

# 1. refuses anything but the verified Smart Pro S model, SoC and SD card
new_root 1; CASE=1; printf 'TG5040\n' >"$R/etc/model"
check "wrong model is refused" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ] && [ ! -e $R/etc/init.d/S00jukahub-quietboot ]"
new_root 2; CASE=2; printf 'allwinner,sun50iw10p1\n' >"$R/proc/device-tree/compatible"
check "wrong SoC is refused" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ] && [ ! -e $R/etc/init.d/S41jukahub-earlysd ]"
new_root 3; CASE=3; printf 'MMC\n' >"$R/sys/block/mmcblk1/device/type"
check "an app card that is not the SD card is refused" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ]"

# 2. unfamiliar stock files or package files stop the install before any write
new_root 4; CASE=4; printf '# changed\n' >>"$R/etc/init.d/S88runtrimui"
check "unfamiliar stock startup service is left untouched" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ] && [ ! -e $R/etc/init.d/S00jukahub-quietboot ]"
new_root 5; CASE=5; printf '# firmware update\n' >>"$R/usr/trimui/bin/runtrimui.sh"; cp "$R/usr/trimui/bin/runtrimui.sh" "$T/changed-run-5"
check "unfamiliar stock launcher is left untouched" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ] && cmp -s $R/usr/trimui/bin/runtrimui.sh $T/changed-run-5"
new_root 6; CASE=6; printf '# foreign\n' >"$R/etc/init.d/S00jukahub-quietboot"
check "a foreign quiet boot hook is left untouched" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ]"
new_root 7; CASE=7; printf '\n# damage\n' >>"$SF/tg5050-jukahub-earlysd"
check "a damaged package hook stops the install" "! tg install >/dev/null 2>&1 && [ ! -e $APP/data/stock-tg5050-runtrimui.sh ] && [ ! -e $R/etc/init.d/S00jukahub-quietboot ]"

# 3. fresh install, idempotence, then exact restore
new_root 8; CASE=8
tg install >/dev/null 2>&1 || bad "fresh install failed"
check "install reports installed" "tg status | grep -q '^stock-fastboot: installed$'"
check "stock launcher is backed up unchanged" "cmp -s $APP/data/stock-tg5050-runtrimui.sh $T/original-run-8"
check "patched launcher, quiet and early SD hooks are installed" \
  "cmp -s $R/usr/trimui/bin/runtrimui.sh $SF/tg5050-runtrimui-patched && cmp -s $R/etc/init.d/S00jukahub-quietboot $SF/tg5050-jukahub-quietboot && cmp -s $R/etc/init.d/S41jukahub-earlysd $SF/tg5050-jukahub-earlysd && [ -f $R/etc/init.d/S86jukahub-earlyprefetch ] && [ -f $R/mnt/SDCARD/System/starts/00-jukahub-bootboost.sh ]"
check "installed boot hooks are executable" "[ -x $R/etc/init.d/S00jukahub-quietboot ] && [ -x $R/etc/init.d/S41jukahub-earlysd ] && [ -x $R/etc/init.d/S86jukahub-earlyprefetch ] && [ -x $R/mnt/SDCARD/System/starts/00-jukahub-bootboost.sh ]"
check "prefetch and boost carry the app path" "grep -q 'APP=$APP' $R/etc/init.d/S86jukahub-earlyprefetch && grep -q 'APP=$APP' $R/mnt/SDCARD/System/starts/00-jukahub-bootboost.sh"
before=$(sha "$R/usr/trimui/bin/runtrimui.sh")
tg install >/dev/null 2>&1 || bad "second install failed"
check "install twice is harmless and changes nothing" "[ \"\$(sha $R/usr/trimui/bin/runtrimui.sh)\" = \"$before\" ] && cmp -s $APP/data/stock-tg5050-runtrimui.sh $T/original-run-8"
tg restore >/dev/null 2>&1 || bad "restore failed"
check "restore puts the exact stock launcher back" "stock_run"
check "restore removes every installed hook" "[ ! -e $R/etc/init.d/S00jukahub-quietboot ] && [ ! -e $R/etc/init.d/S41jukahub-earlysd ] && [ ! -e $R/etc/init.d/S86jukahub-earlyprefetch ] && [ ! -e $R/mnt/SDCARD/System/starts/00-jukahub-bootboost.sh ]"
check "restore keeps the stock backup" "cmp -s $APP/data/stock-tg5050-runtrimui.sh $T/original-run-8"
check "status says stock or partial after restore" "tg status | grep -q '^stock-fastboot: stock or partial startup$'"

# 4. restore never clobbers files that changed, and keeps a changed hook
new_root 9; CASE=9
tg install >/dev/null 2>&1 || bad "install for changed-hook test failed"
printf '# mine\n' >>"$R/etc/init.d/S41jukahub-earlysd"
check "restore keeps a changed hook and reports failure" "! tg restore >/dev/null 2>&1 && grep -q '# mine' $R/etc/init.d/S41jukahub-earlysd && [ ! -e $R/etc/init.d/S00jukahub-quietboot ] && stock_run"
new_root 10; CASE=10
tg install >/dev/null 2>&1 || bad "install for changed-stock test failed"
printf '#!/bin/sh\n# new firmware launcher\n' >"$R/usr/trimui/bin/runtrimui.sh"
check "restore keeps a launcher changed by a firmware update" "! tg restore >/dev/null 2>&1 && grep -q 'new firmware launcher' $R/usr/trimui/bin/runtrimui.sh && [ ! -e $R/etc/init.d/S41jukahub-earlysd ] && cmp -s $APP/data/stock-tg5050-runtrimui.sh $T/original-run-10"

# 5. an older install without the early SD hook is recognized and upgraded
new_root 11; CASE=11
tg install >/dev/null 2>&1 || bad "install for upgrade test failed"
rm -f "$R/etc/init.d/S41jukahub-earlysd"
check "older install without early SD is not reported as current" "! tg status | grep -q 'installed$'"
tg install >/dev/null 2>&1 || bad "upgrade install failed"
check "upgrade adds the early SD hook and reports installed" "tg status | grep -q '^stock-fastboot: installed$' && cmp -s $R/etc/init.d/S41jukahub-earlysd $SF/tg5050-jukahub-earlysd && cmp -s $R/usr/trimui/bin/runtrimui.sh $SF/tg5050-runtrimui-patched"

echo
[ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
