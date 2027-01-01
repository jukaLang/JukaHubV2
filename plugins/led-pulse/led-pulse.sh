#!/bin/sh
# LED pulse: show the stick and bar LEDs under /sys/class/leds, set one LED's
# colour or brightness, and turn the colour LEDs red when the battery is
# below 15%. POSIX sh (#!/bin/sh), no python3.
# The action id is the first non-option argument; custom variables follow as
# --name=value. Line 1 of stdout is the toast; the rest are log lines.

ACTION=""
SYSROOT=""
LED=""
RGB=""
VALUE=""
for arg in "$@"; do
    case "$arg" in
        --sysroot=*) SYSROOT=${arg#--sysroot=} ;;
        --root=*) SYSROOT=${arg#--root=} ;;
        --led=*) LED=${arg#--led=} ;;
        --rgb=*) RGB=${arg#--rgb=} ;;
        --value=*) VALUE=${arg#--value=} ;;
        --*) ;;
        *) if [ -z "$ACTION" ]; then ACTION=$arg; fi ;;
    esac
done
if [ -z "$ACTION" ]; then
    echo "usage: led-pulse.sh <status|setcolor|setbrightness|lowbat> [--led=<name>] [--rgb=#rrggbb] [--value=<n>] [--sysroot=<dir>]" >&2
    exit 1
fi
if [ -z "$SYSROOT" ]; then
    SYSROOT=${JUKAHUB_SYS_ROOT:-/}
fi
SYSROOT=${SYSROOT%/}
LED_ROOT="$SYSROOT/sys/class/leds"
BATTERY_ROOT="$SYSROOT/sys/class/power_supply"

# is_uint <value>: true when the value is a non-negative integer.
is_uint() {
    case "$1" in
        ''|*[!0-9]*) return 1 ;;
    esac
    return 0
}

# is_hex6 <value>: true when the value is 6 hex digits, with or without '#'.
is_hex6() {
    h=$1
    case "$h" in
        '#'*) h=${h#'#'} ;;
    esac
    [ ${#h} -eq 6 ] || return 1
    case "$h" in
        *[!0-9a-fA-F]*) return 1 ;;
    esac
    return 0
}

# led_dir <name>: prints the sysfs dir of LED <name>, or nothing.
led_dir() {
    if [ -d "$LED_ROOT/$1" ]; then
        echo "$LED_ROOT/$1"
    fi
}

# list_leds fills LED_DIRS with the LED dirs under LED_ROOT.
list_leds() {
    LED_DIRS=""
    for dir in "$LED_ROOT"/*/; do
        [ -d "$dir" ] || continue
        dir=${dir%/}
        LED_DIRS="$LED_DIRS $dir"
    done
}

# battery_info sets BATTERY_PCT (empty when there is no battery) and
# BATTERY_STATE from the first power_supply entry with a capacity file.
battery_info() {
    BATTERY_PCT=""
    BATTERY_STATE="none"
    for dir in "$BATTERY_ROOT"/*/; do
        [ -d "$dir" ] || continue
        [ -f "$dir/capacity" ] || continue
        pct=$(cat "$dir/capacity" 2>/dev/null)
        is_uint "$pct" || continue
        BATTERY_PCT=$pct
        state=$(sed -n 's/^POWER_SUPPLY_STATUS=//p' "$dir/uevent" 2>/dev/null | head -n 1)
        if [ -n "$state" ]; then
            BATTERY_STATE=$state
        else
            BATTERY_STATE="unknown"
        fi
        return 0
    done
}

# led_summary prints one log line for the LED dir $1: brightness, the max
# brightness, and the colour when the LED has a colour file.
led_summary() {
    dir=$1
    name=${dir##*/}
    b="-"
    m="-"
    c="-"
    if [ -f "$dir/brightness" ]; then
        b=$(cat "$dir/brightness" 2>/dev/null)
    fi
    if [ -f "$dir/max_brightness" ]; then
        m=$(cat "$dir/max_brightness" 2>/dev/null)
    fi
    if [ -f "$dir/color" ]; then
        c=$(cat "$dir/color" 2>/dev/null)
    fi
    echo "$name: brightness ${b}/${m}, color $c"
}

# write_color writes $2 as a "#rrggbb" colour to the color file $1.
write_color() {
    file=$1
    val=$2
    printf '#%s\n' "$val" > "$file" || return 1
    return 0
}

# plural <count> <one> <many>: print the count with the matching noun.
plural() {
    case "$1" in
        1) printf '1 %s' "$2" ;;
        *) printf '%s %s' "$1" "$3" ;;
    esac
}

cmd_status() {
    list_leds
    battery_info
    count=0
    for dir in $LED_DIRS; do
        count=$((count + 1))
    done
    if [ -n "$BATTERY_PCT" ]; then
        echo "led-pulse: $(plural "$count" "LED" "LEDs"), battery ${BATTERY_PCT}% ($BATTERY_STATE)"
    else
        echo "led-pulse: $(plural "$count" "LED" "LEDs"), no battery"
    fi
    for dir in $LED_DIRS; do
        led_summary "$dir"
    done
}

cmd_setcolor() {
    if [ -z "$LED" ] || [ -z "$RGB" ]; then
        echo "usage: led-pulse.sh setcolor --led=<name> --rgb=#rrggbb" >&2
        exit 1
    fi
    if ! is_hex6 "$RGB"; then
        echo "led-pulse: --rgb must be #rrggbb" >&2
        exit 1
    fi
    rgb=$RGB
    case "$rgb" in
        '#'*) rgb=${rgb#'#'} ;;
    esac
    dir=$(led_dir "$LED")
    if [ -z "$dir" ]; then
        echo "led-pulse: no LED named $LED" >&2
        exit 1
    fi
    if [ ! -f "$dir/color" ]; then
        echo "led-pulse: LED $LED has no color file" >&2
        exit 1
    fi
    if [ ! -w "$dir/color" ]; then
        echo "led-pulse: color file of LED $LED is read-only" >&2
        exit 1
    fi
    if ! write_color "$dir/color" "$rgb"; then
        echo "led-pulse: cannot write the color of LED $LED" >&2
        exit 1
    fi
    # A colour LED with a brightness file shows the peak channel, like the
    # app's own LED sync does when it applies a colour.
    if [ -f "$dir/brightness" ] && [ -f "$dir/max_brightness" ]; then
        max=$(cat "$dir/max_brightness" 2>/dev/null)
        is_uint "$max" || max=""
        if [ -n "$max" ] && [ -w "$dir/brightness" ]; then
            printf '%s\n' "$max" > "$dir/brightness" || true
        fi
    fi
    echo "led-pulse: $LED set to #$rgb"
    echo "led $LED: color set to #$rgb"
}

cmd_setbrightness() {
    if [ -z "$LED" ] || [ -z "$VALUE" ]; then
        echo "usage: led-pulse.sh setbrightness --led=<name> --value=<n>" >&2
        exit 1
    fi
    if ! is_uint "$VALUE"; then
        echo "led-pulse: --value must be a number" >&2
        exit 1
    fi
    dir=$(led_dir "$LED")
    if [ -z "$dir" ]; then
        echo "led-pulse: no LED named $LED" >&2
        exit 1
    fi
    if [ ! -f "$dir/brightness" ]; then
        echo "led-pulse: LED $LED has no brightness file" >&2
        exit 1
    fi
    if [ ! -w "$dir/brightness" ]; then
        echo "led-pulse: brightness file of LED $LED is read-only" >&2
        exit 1
    fi
    if [ -f "$dir/max_brightness" ]; then
        max=$(cat "$dir/max_brightness" 2>/dev/null)
        if is_uint "$max" && [ "$VALUE" -gt "$max" ]; then
            echo "led-pulse: value $VALUE exceeds max brightness $max of LED $LED" >&2
            exit 1
        fi
    fi
    if ! printf '%s\n' "$VALUE" > "$dir/brightness"; then
        echo "led-pulse: cannot write the brightness of LED $LED" >&2
        exit 1
    fi
    echo "led-pulse: $LED brightness set to $VALUE"
    echo "led $LED: brightness set to $VALUE"
}

cmd_lowbat() {
    battery_info
    if [ -z "$BATTERY_PCT" ]; then
        echo "led-pulse: no battery found; nothing to warn about"
        return 0
    fi
    if [ "$BATTERY_PCT" -lt 15 ]; then
        list_leds
        changed=0
        for dir in $LED_DIRS; do
            if [ -f "$dir/color" ] && [ -w "$dir/color" ]; then
                if printf '#ff0000\n' > "$dir/color" 2>/dev/null; then
                    changed=$((changed + 1))
                    echo "led ${dir##*/}: low-battery warning on (red)"
                fi
            fi
        done
        echo "led-pulse: battery ${BATTERY_PCT}% (<15%) - low-battery warning: $(plural "$changed" "LED" "LEDs") set to red"
    else
        echo "led-pulse: battery ${BATTERY_PCT}% - no low-battery warning"
    fi
}

case "$ACTION" in
    status) cmd_status ;;
    setcolor) cmd_setcolor ;;
    setbrightness) cmd_setbrightness ;;
    lowbat) cmd_lowbat ;;
    *) echo "Unknown action: $ACTION" >&2; exit 1 ;;
esac
