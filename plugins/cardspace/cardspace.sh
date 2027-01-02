#!/bin/sh
# Card space: show the card's free and total space, from df. POSIX sh
# (#!/bin/sh), no python3. The action id is the first non-option argument;
# custom variables follow as --name=value. Line 1 of stdout is the toast;
# the rest are log lines.

ACTION=""
DIR=""
for arg in "$@"; do
    case "$arg" in
        --dir=*) DIR=${arg#--dir=} ;;
        --*) ;;
        *) if [ -z "$ACTION" ]; then ACTION=$arg; fi ;;
    esac
done
if [ -z "$ACTION" ]; then
    echo "usage: cardspace.sh <free|usage> [--dir=<folder>]" >&2
    exit 1
fi
case "$ACTION" in
    free|usage) ;;
    *)
        echo "Unknown action: $ACTION" >&2
        exit 1
        ;;
esac
if [ -z "$DIR" ]; then
    if [ -d /mnt/SDCARD ]; then
        DIR=/mnt/SDCARD
    else
        DIR=/
    fi
fi

# df_row prints the df -h data row for the folder, or nothing.
df_row() {
    df -h "$1" 2>/dev/null | awk 'NR==2'
}

row=$(df_row "$DIR")
if [ -z "$row" ]; then
    echo "cardspace: no filesystem found for $DIR"
    exit 1
fi
set -- $row
if [ $# -lt 4 ]; then
    echo "cardspace: unexpected df output for $DIR" >&2
    exit 1
fi
fs=$1
total=$2
used=$3
avail=$4

if [ "$ACTION" = free ]; then
    echo "cardspace: $avail free of $total"
else
    echo "cardspace: $used of $total used"
fi
echo "cardspace: $fs - $total total, $used used, $avail available"
