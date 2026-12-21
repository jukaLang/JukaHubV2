#!/bin/sh
APP=@APP_DIR@
[ -f /mnt/SDCARD/System/starts/jukahub-autostart.sh ] || exit 0
[ ! -e "$APP/.autostart-pending" ] || exit 0
[ ! -e "$APP/.autostart-keep-menu" ] || exit 0
grep -q '"enabled"[[:space:]]*:[[:space:]]*true' "$APP/os/os.json" 2>/dev/null &&
    grep -q '"fastBoot"[[:space:]]*:[[:space:]]*false' "$APP/os/os.json" 2>/dev/null && exit 0
(
    trap '' HUP
    P0=/sys/devices/system/cpu/cpufreq/policy0
    P4=/sys/devices/system/cpu/cpufreq/policy4
    [ -r "$P0/scaling_governor" ] || [ -r "$P4/scaling_governor" ] || exit 0
    n=0
    while [ "$n" -lt 150 ]; do
        [ -n "$(pidof JukaHub 2>/dev/null)" ] && break
        sleep 0.1
        n=$((n + 1))
    done
    [ "$n" -lt 150 ] || exit 0
    old0= old4=
    if [ -r "$P0/scaling_governor" ]; then
        read -r old0 <"$P0/scaling_governor"
        [ "$old0" = ondemand ] || old0=
    fi
    if [ -r "$P4/scaling_governor" ]; then
        read -r old4 <"$P4/scaling_governor"
        [ "$old4" = ondemand ] || old4=
    fi
    [ -n "$old0$old4" ] || exit 0
    [ -n "$old0" ] && echo performance >"$P0/scaling_governor" 2>/dev/null || old0=
    [ -n "$old4" ] && echo performance >"$P4/scaling_governor" 2>/dev/null || old4=
    [ -n "$old0$old4" ] || exit 0
    read -r begin _ </proc/uptime
    n=0
    while [ ! -s /tmp/jukahub-first-frame ] && [ "$n" -lt 60 ]; do
        sleep 0.1
        n=$((n + 1))
    done
    [ -n "$old0" ] && [ "$(cat "$P0/scaling_governor" 2>/dev/null)" = performance ] && echo "$old0" >"$P0/scaling_governor" 2>/dev/null
    [ -n "$old4" ] && [ "$(cat "$P4/scaling_governor" 2>/dev/null)" = performance ] && echo "$old4" >"$P4/scaling_governor" 2>/dev/null
    read -r end _ </proc/uptime
    printf '%s boosted-to %s restored frame=%s\n' "$begin" "$end" "$([ -s /tmp/jukahub-first-frame ] && echo yes || echo no)" >/tmp/jukahub-bootboost.log
) </dev/null >/dev/null 2>&1 &
exit 0
