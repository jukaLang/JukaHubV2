#!/bin/sh
# Performance tuner: apply a CPU governor profile to every cpufreq policy on
# the handheld (performance, balanced or battery) and put the original
# governor and frequency limits back later. POSIX sh (#!/bin/sh), no python3.
# The action id is the first non-option argument; custom variables follow as
# --name=value. Line 1 of stdout is the toast; the rest are log lines.

ACTION=""
SYSROOT=""
STATE_FILE=""
for arg in "$@"; do
    case "$arg" in
        --sysroot=*) SYSROOT=${arg#--sysroot=} ;;
        --root=*) SYSROOT=${arg#--root=} ;;
        --state=*) STATE_FILE=${arg#--state=} ;;
        --*) ;;
        *) if [ -z "$ACTION" ]; then ACTION=$arg; fi ;;
    esac
done
if [ -z "$ACTION" ]; then
    echo "usage: perf-tuner.sh <status|performance|balanced|battery|restore> [--sysroot=<dir>] [--state=<file>]" >&2
    exit 1
fi
if [ -z "$SYSROOT" ]; then
    SYSROOT=${JUKAHUB_SYS_ROOT:-}
fi
if [ -z "$STATE_FILE" ]; then
    if [ -n "${JUKAHUB_PERF_TUNER_STATE:-}" ]; then
        STATE_FILE=$JUKAHUB_PERF_TUNER_STATE
    else
        script_dir=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
        STATE_FILE="$script_dir/perf-tuner.state"
    fi
fi
SYSROOT=${SYSROOT%/}
CPU_ROOT="$SYSROOT/sys/devices/system/cpu"

# list_policies fills POLICIES with the cpufreq policy folders that expose a
# scaling_governor file. Modern kernels use cpufreq/policyN; older ones only
# have cpuN/cpufreq, so that is the fallback.
list_policies() {
    POLICIES=""
    for dir in "$CPU_ROOT"/cpufreq/policy*; do
        [ -f "$dir/scaling_governor" ] || continue
        POLICIES="$POLICIES $dir"
    done
    if [ -z "$POLICIES" ]; then
        for dir in "$CPU_ROOT"/cpu[0-9]*/cpufreq; do
            [ -f "$dir/scaling_governor" ] || continue
            POLICIES="$POLICIES $dir"
        done
    fi
}

# pick_governor prints the first offered governor among its arguments. When
# the kernel exposes no list at all, the first candidate is assumed.
pick_governor() {
    dir=$1
    shift
    if [ -f "$dir/scaling_available_governors" ]; then
        avail=$(cat "$dir/scaling_available_governors" 2>/dev/null)
        for g in "$@"; do
            for ag in $avail; do
                if [ "$ag" = "$g" ]; then
                    echo "$g"
                    return 0
                fi
            done
        done
        return 1
    fi
    [ $# -gt 0 ] || return 1
    echo "$1"
    return 0
}

# pick_freq prints the highest ("max") or lowest ("min") frequency the policy
# offers, in kHz; empty when the kernel does not list its table.
pick_freq() {
    dir=$1
    mode=$2
    list=$(cat "$dir/scaling_available_frequencies" 2>/dev/null)
    [ -n "$list" ] || return 0
    if [ "$mode" = max ]; then
        printf '%s\n' $list | sort -n | tail -n 1
    else
        printf '%s\n' $list | sort -n | head -n 1
    fi
}

# write_value writes $2 to the sysfs file $1. Only digits and simple governor
# characters are accepted, so a bad config value can never reach sysfs.
write_value() {
    file=$1
    val=$2
    [ -n "$val" ] || return 0
    [ -f "$file" ] || return 1
    case "$val" in
        *[!0-9a-zA-Z_-]*) return 1 ;;
    esac
    printf '%s\n' "$val" > "$file" 2>/dev/null
}

# state_line_for looks up one policy in the saved state file and leaves its
# original governor, min and max in ORIG_GOV, ORIG_MIN and ORIG_MAX.
state_line_for() {
    want=$1
    [ -f "$STATE_FILE" ] || return 1
    while IFS='|' read -r p g mi ma; do
        [ -n "$p" ] || continue
        if [ "$p" = "$want" ]; then
            ORIG_GOV=$g
            ORIG_MIN=$mi
            ORIG_MAX=$ma
            return 0
        fi
    done < "$STATE_FILE"
    return 1
}

# save_original records a policy's settings once, before the first change.
save_original() {
    dir=$1
    if state_line_for "$dir"; then
        return 0
    fi
    g=$(cat "$dir/scaling_governor" 2>/dev/null)
    mi=$(cat "$dir/scaling_min_freq" 2>/dev/null)
    ma=$(cat "$dir/scaling_max_freq" 2>/dev/null)
    if ! printf '%s|%s|%s|%s\n' "$dir" "$g" "$mi" "$ma" >> "$STATE_FILE"; then
        STATE_OK=0
    fi
}

# write_minmax writes a min/max pair in an order the kernel accepts: when the
# requested minimum is above the current maximum, raise the maximum first.
write_minmax() {
    dir=$1
    mi=$2
    ma=$3
    rc=0
    [ -n "$mi" ] || [ -n "$ma" ] || return 0
    cur_max=$(cat "$dir/scaling_max_freq" 2>/dev/null)
    if [ -n "$mi" ] && [ -n "$cur_max" ] && [ "$mi" -gt "$cur_max" ] 2>/dev/null; then
        if [ -n "$ma" ] && [ -f "$dir/scaling_max_freq" ]; then
            write_value "$dir/scaling_max_freq" "$ma" || rc=1
        fi
        if [ -n "$mi" ] && [ -f "$dir/scaling_min_freq" ]; then
            write_value "$dir/scaling_min_freq" "$mi" || rc=1
        fi
    else
        if [ -n "$mi" ] && [ -f "$dir/scaling_min_freq" ]; then
            write_value "$dir/scaling_min_freq" "$mi" || rc=1
        fi
        if [ -n "$ma" ] && [ -f "$dir/scaling_max_freq" ]; then
            write_value "$dir/scaling_max_freq" "$ma" || rc=1
        fi
    fi
    [ "$rc" = 0 ]
}

cmd_status() {
    list_policies
    if [ -z "$POLICIES" ]; then
        echo "perf-tuner: no CPU frequency controls found"
        return 0
    fi
    summary=""
    details=""
    writable=0
    for dir in $POLICIES; do
        label=${dir##*/}
        g=$(cat "$dir/scaling_governor" 2>/dev/null)
        mi=$(cat "$dir/scaling_min_freq" 2>/dev/null)
        ma=$(cat "$dir/scaling_max_freq" 2>/dev/null)
        if [ -z "$summary" ]; then
            if [ -n "$ma" ]; then
                summary="${label} ${g:-?} ${ma} kHz"
            else
                summary="${label} ${g:-?}"
            fi
        fi
        details="${details}${label}: governor=${g:-?} min=${mi:-?} max=${ma:-?}\n"
        if [ -w "$dir/scaling_governor" ]; then
            writable=1
        fi
    done
    if [ -f "$STATE_FILE" ]; then
        summary="$summary (original saved)"
    fi
    echo "perf-tuner: $summary"
    printf '%b' "$details"
    if [ "$writable" = 0 ]; then
        echo "note: scaling_governor is read-only here (needs root on most firmwares)"
    fi
    if [ -f "$STATE_FILE" ]; then
        echo "saved original:"
        while IFS= read -r line; do
            [ -n "$line" ] || continue
            echo "$line"
        done < "$STATE_FILE"
    fi
}

cmd_apply() {
    profile=$1
    list_policies
    if [ -z "$POLICIES" ]; then
        echo "perf-tuner: no CPU frequency controls found"
        return 0
    fi
    any_w=0
    for dir in $POLICIES; do
        if [ -w "$dir/scaling_governor" ]; then
            any_w=1
        fi
    done
    if [ "$any_w" = 0 ]; then
        echo "perf-tuner: CPU governor is read-only here (needs root on most firmwares)"
        return 0
    fi
    # Save every original before changing a single policy, so a failed save
    # leaves the device untouched.
    STATE_OK=1
    for dir in $POLICIES; do
        save_original "$dir"
    done
    if [ "$STATE_OK" = 0 ]; then
        echo "perf-tuner: cannot save the original settings; no change made"
        return 0
    fi
    applied=0
    failed=0
    log=""
    for dir in $POLICIES; do
        label=${dir##*/}
        changed=1
        target=""
        case "$profile" in
            performance)
                top=$(pick_freq "$dir" max)
                if [ -n "$top" ] && [ -f "$dir/scaling_max_freq" ]; then
                    write_value "$dir/scaling_max_freq" "$top" || changed=0
                fi
                target=$(pick_governor "$dir" performance)
                if [ -n "$target" ]; then
                    write_value "$dir/scaling_governor" "$target" || changed=0
                else
                    changed=0
                fi
                ;;
            balanced)
                if state_line_for "$dir"; then
                    write_minmax "$dir" "$ORIG_MIN" "$ORIG_MAX" || changed=0
                fi
                target=$(pick_governor "$dir" schedutil ondemand interactive conservative)
                if [ -n "$target" ]; then
                    write_value "$dir/scaling_governor" "$target" || changed=0
                else
                    changed=0
                fi
                ;;
            battery)
                low=$(pick_freq "$dir" min)
                if [ -n "$low" ]; then
                    write_minmax "$dir" "$low" "$low" || changed=0
                fi
                target=$(pick_governor "$dir" powersave ondemand schedutil conservative)
                if [ -n "$target" ]; then
                    write_value "$dir/scaling_governor" "$target" || changed=0
                else
                    changed=0
                fi
                ;;
        esac
        if [ "$changed" = 1 ]; then
            applied=$((applied+1))
            log="${log}${label}: $profile applied (${target:-as-is})\n"
        else
            failed=$((failed+1))
            log="${log}${label}: could not apply $profile\n"
        fi
    done
    if [ "$failed" -gt 0 ]; then
        echo "perf-tuner: $profile applied to $applied policy(ies), $failed failed"
    else
        echo "perf-tuner: $profile profile applied to $applied CPU policy(ies)"
    fi
    printf '%b' "$log"
}

cmd_restore() {
    if [ ! -f "$STATE_FILE" ]; then
        echo "perf-tuner: no saved original profile to restore"
        return 0
    fi
    restored=0
    missed=0
    failed=0
    log=""
    while IFS='|' read -r dir og mi ma; do
        [ -n "$dir" ] || continue
        label=${dir##*/}
        if [ ! -f "$dir/scaling_governor" ]; then
            missed=$((missed+1))
            log="${log}${label}: policy no longer exists\n"
            continue
        fi
        changed=1
        write_minmax "$dir" "$mi" "$ma" || changed=0
        if [ -n "$og" ]; then
            write_value "$dir/scaling_governor" "$og" || changed=0
        fi
        if [ "$changed" = 1 ]; then
            restored=$((restored+1))
            log="${log}${label}: restored governor=${og} min=${mi} max=${ma}\n"
        else
            failed=$((failed+1))
            log="${log}${label}: could not restore (read-only?)\n"
        fi
    done < "$STATE_FILE"
    if [ "$restored" -gt 0 ] && [ "$failed" = 0 ]; then
        rm -f "$STATE_FILE"
    fi
    if [ "$failed" -gt 0 ]; then
        echo "perf-tuner: restored $restored policy(ies), $failed failed (saved settings kept)"
    elif [ "$restored" -gt 0 ]; then
        echo "perf-tuner: original CPU profile restored ($restored policy(ies))"
    elif [ "$missed" -gt 0 ]; then
        rm -f "$STATE_FILE"
        echo "perf-tuner: saved policies no longer exist; nothing to restore"
    else
        echo "perf-tuner: no saved original profile to restore"
    fi
    printf '%b' "$log"
}

case "$ACTION" in
    status) cmd_status ;;
    performance|balanced|battery) cmd_apply "$ACTION" ;;
    restore) cmd_restore ;;
    *) echo "Unknown action: $ACTION" >&2; exit 1 ;;
esac
