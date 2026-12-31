#!/bin/sh
# Read-only. Records what the stock firmware starts at boot and when, so a
# service is only ever trimmed (boot-trim.sh) from facts, never from a guess.
# Changes nothing. Run once on the handheld after a normal boot, from the SD
# card:   sh /mnt/SDCARD/Apps/JukaHub/stock_fastboot/boot-profile.sh
# and send back the file it writes (path printed at the end).

OUT=${1:-/mnt/SDCARD/jukahub-boot-profile.txt}
ROOT=${JUKAHUB_PROFILE_ROOT:-}
{
    echo "== device"
    echo "model: $(cat "$ROOT/etc/model" 2>/dev/null)"
    echo "kernel: $(uname -a 2>/dev/null)"
    echo "uptime: $(cut -d' ' -f1 "$ROOT/proc/uptime" 2>/dev/null) s"
    echo "cmdline: $(cat "$ROOT/proc/cmdline" 2>/dev/null)"
    echo
    echo "== startup order (/etc/rc.d, the order the firmware runs them)"
    for l in "$ROOT"/etc/rc.d/S*; do
        [ -e "$l" ] || [ -L "$l" ] || continue
        t=$(readlink "$l" 2>/dev/null)
        case "$t" in /*) f=$ROOT$t ;; *) f=$ROOT/etc/rc.d/$t ;; esac
        printf '%s -> %s sha256=%s bytes=%s\n' "${l##*/}" "$t" \
            "$(sha256sum "$f" 2>/dev/null | cut -d' ' -f1)" "$(wc -c <"$f" 2>/dev/null | tr -d ' ')"
    done
    echo
    echo "== processes and when they started (seconds after boot)"
    hz=$(getconf CLK_TCK 2>/dev/null || echo 100)
    for p in "$ROOT"/proc/[0-9]*; do
        pid=${p##*/}
        [ -r "$p/stat" ] || continue
        # field 22 is the start time in ticks; the name may hold spaces, so
        # drop everything up to the closing parenthesis first.
        rest=$(sed 's/^.*) //' "$p/stat" 2>/dev/null)
        start=$(echo "$rest" | cut -d' ' -f20)
        cmd=$(tr '\0' ' ' <"$p/cmdline" 2>/dev/null)
        [ -n "$cmd" ] || continue
        printf '%8s  pid %-6s %s\n' "$(awk -v s="$start" -v h="$hz" 'BEGIN{printf "%.2f", s/h}')" "$pid" "$cmd"
    done | sort -n
    echo
    echo "== memory"
    head -3 "$ROOT/proc/meminfo" 2>/dev/null
    echo
    echo "== JukaHub first frame (when Home was drawn, seconds after boot)"
    cat "$ROOT/tmp/jukahub-first-frame" 2>/dev/null || echo "(not found)"
    echo
    echo "== kernel messages with timestamps (last 60)"
    dmesg 2>/dev/null | tail -60
} >"$OUT" 2>&1
echo "boot-profile: wrote $OUT"
