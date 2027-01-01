#!/bin/sh
# BIOS doctor: audit the card's BIOS folder and the Arcade system folder,
# and fix Linux filename case mismatches (SCPH5501.BIN -> scph5501.bin).
# The action id is $1; custom variables follow as --name=value.
# Line 1 of stdout is the toast; the rest are log lines.

CARD=""
for arg in "$@"; do
    case "$arg" in
        --card=*) CARD=${arg#--card=} ;;
    esac
done
ACTION=${1:-}
if [ -z "$ACTION" ]; then
    echo "usage: bios-doctor.sh <check|fixcase>" >&2
    exit 1
fi
if [ -z "$CARD" ]; then
    CARD=${JUKAHUB_CARD:-/mnt/SDCARD}
fi

# The folders to audit: the card's BIOS folder and the Arcade system folder
# under Roms. A missing folder is reported, not an error.
TARGETS="$CARD/BIOS $CARD/Roms/Arcade"

have_md5=0
if command -v md5sum >/dev/null 2>&1; then
    have_md5=1
fi

is_upper() {
    case "$1" in
        *[A-Z]*) return 0 ;;
    esac
    return 1
}

lower() {
    printf '%s' "$1" | tr 'A-Z' 'a-z'
}

# has_file reports whether dir holds a regular file named $2.
has_file() {
    for f in "$1"/*; do
        [ -f "$f" ] || continue
        if [ "${f##*/}" = "$2" ]; then
            return 0
        fi
    done
    return 1
}

# collect_check gathers the log lines and the counts for the check action.
collect_check() {
    DETAILS=""
    NFILES=0
    NWRONG=0
    NUNREADABLE=0
    NMISSDIRS=0
    for dir in $TARGETS; do
        if [ ! -d "$dir" ]; then
            NMISSDIRS=$((NMISSDIRS+1))
            DETAILS="${DETAILS}missing $dir
"
            continue
        fi
        for f in "$dir"/*; do
            [ -f "$f" ] || continue
            b=${f##*/}
            NFILES=$((NFILES+1))
            DETAILS="${DETAILS}file $b
"
            if is_upper "$b"; then
                NWRONG=$((NWRONG+1))
                DETAILS="${DETAILS}wrong-case $b
"
                nb=$(lower "$b")
                if has_file "$dir" "$nb"; then
                    DETAILS="${DETAILS}collision $nb (a lowercase file is already there)
"
                fi
            fi
            if [ "$have_md5" = 1 ] && ! md5sum "$f" >/dev/null 2>&1; then
                NUNREADABLE=$((NUNREADABLE+1))
                DETAILS="${DETAILS}unreadable $b
"
            fi
        done
    done
}

# plural <count> <one> <many>: print the count with the matching noun.
plural() {
    case "$1" in
        1) printf '1 %s' "$2" ;;
        *) printf '%s %s' "$1" "$3" ;;
    esac
}

cmd_check() {
    collect_check
    echo "BIOS doctor: $(plural "$NFILES" "file" "files"), $NWRONG wrong-case, $NUNREADABLE unreadable, $(plural "$NMISSDIRS" "missing folder" "missing folders")"
    printf '%s' "$DETAILS"
}

# collect_fix counts the files that would be renamed: an uppercase name
# whose lowercase form is already taken is a parent and is left alone.
collect_fix() {
    NRENAME=0
    for dir in $TARGETS; do
        [ -d "$dir" ] || continue
        for f in "$dir"/*; do
            [ -f "$f" ] || continue
            b=${f##*/}
            is_upper "$b" || continue
            nb=$(lower "$b")
            if has_file "$dir" "$nb"; then
                continue
            fi
            NRENAME=$((NRENAME+1))
        done
    done
}

cmd_fix() {
    collect_fix
    echo "BIOS doctor: $(plural "$NRENAME" "file" "files") to rename"
    for dir in $TARGETS; do
        [ -d "$dir" ] || continue
        for f in "$dir"/*; do
            [ -f "$f" ] || continue
            b=${f##*/}
            is_upper "$b" || continue
            nb=$(lower "$b")
            if has_file "$dir" "$nb"; then
                echo "parent $b -> $nb (already exists, left alone)"
                continue
            fi
            mv "$f" "$dir/$nb"
            echo "renamed $b -> $nb"
        done
    done
}

case "$ACTION" in
    check) cmd_check ;;
    fixcase) cmd_fix ;;
    *) echo "Unknown action: $ACTION" >&2; exit 1 ;;
esac
