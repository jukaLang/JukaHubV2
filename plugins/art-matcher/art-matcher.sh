#!/bin/sh
# Boxart matcher: clean the region/revision tag groups from the local
# boxart file names (when matching local boxart files) and report the
# local games that have no boxart. The action id is $1; custom variables
# follow as --name=value.
# Line 1 of stdout is the toast; the rest are log lines.

CARD=""
for arg in "$@"; do
    case "$arg" in
        --card=*) CARD=${arg#--card=} ;;
    esac
done
ACTION=""
for arg in "$@"; do
    case "$arg" in
        --*) ;;
        *) if [ -z "$ACTION" ]; then ACTION=$arg; fi ;;
    esac
done
if [ -z "$ACTION" ]; then
    echo "usage: art-matcher.sh <check|clean>" >&2
    exit 1
fi
if [ -z "$CARD" ]; then
    CARD=${JUKAHUB_CARD:-/mnt/SDCARD}
fi

# clean_stem strips the region/revision tag groups ((USA), (Europe),
# (Japan), (World), (Disc 1), (Rev 1), [!], ...) from a file name stem
# and leaves the cleaned stem in CLEANED.
clean_stem() {
    s=$1
    s=$(printf '%s' "$s" | sed -e 's/ *(USA)//g' -e 's/ *(Europe)//g' -e 's/ *(Japan)//g' -e 's/ *(World)//g' -e 's/ *(USA, Europe)//g' -e 's/ *(Disc [0-9])//g' -e 's/ *(Rev [0-9])//g' -e 's/ *\[!\]//g')
    s=$(printf '%s' "$s" | tr -s ' ' | sed -e 's/^ //;s/ $//')
    CLEANED=$s
}

# is_image reports whether $1 is a picture file.
is_image() {
    base=${1##*/}
    ext=${base##*.}
    case "$(printf '%s' "$ext" | tr 'A-Z' 'a-z')" in
        png|jpg|jpeg|webp) return 0 ;;
    esac
    return 1
}

# The roots to look in: the card root and each console folder under Roms.
ROOTES="$CARD"
for d in "$CARD/Roms"/*/; do
    [ -d "$d" ] || continue
    d=${d%/}
    ROOTES="$ROOTES $d"
done

# Game keys: the cleaned, lowercased stems of the files in the roots.
GKEYS=""
# Boxart keys: the cleaned, lowercased stems of the boxart pictures.
BOXKEYS=""
# Tagged boxart files: those whose name still holds tag groups.
TAGFILES=""
# Games without a matching boxart, and boxart without a matching game.
MISSING=""
UNMATCHED=""
NBOX=0
NTAG=0

for d in $ROOTES; do
    for f in "$d"/*; do
        [ -f "$f" ] || continue
        if is_image "$f"; then
            continue
        fi
        base=${f##*/}
        stem=${base%.*}
        clean_stem "$stem"
        key=$(printf '%s' "$CLEANED" | tr 'A-Z' 'a-z')
        if [ -n "$key" ]; then
            GKEYS="$GKEYS$key
"
        fi
    done
done

for d in $ROOTES; do
    for sub in Imgs .res .media; do
        dir="$d/$sub"
        [ -d "$dir" ] || continue
        for f in "$dir"/*; do
            [ -f "$f" ] || continue
            if ! is_image "$f"; then
                continue
            fi
            base=${f##*/}
            stem=${base%.*}
            clean_stem "$stem"
            key=$(printf '%s' "$CLEANED" | tr 'A-Z' 'a-z')
            if [ -z "$key" ]; then
                continue
            fi
            NBOX=$((NBOX+1))
            BOXKEYS="$BOXKEYS$key
"
            if [ "$CLEANED" != "$stem" ]; then
                NTAG=$((NTAG+1))
                TAGFILES="$TAGFILES$f
"
            fi
        done
    done
done

# A game is missing a cover when no boxart names the same cleaned stem.
for d in $ROOTES; do
    for f in "$d"/*; do
        [ -f "$f" ] || continue
        if is_image "$f"; then
            continue
        fi
        base=${f##*/}
        stem=${base%.*}
        clean_stem "$stem"
        key=$(printf '%s' "$CLEANED" | tr 'A-Z' 'a-z')
        if [ -z "$key" ]; then
            continue
        fi
        if ! printf '%s' "$BOXKEYS" | grep -qxF "$key"; then
            MISSING="$MISSING$f
"
        fi
    done
done

# A boxart is unmatched when no game names the same cleaned stem.
for d in $ROOTES; do
    for sub in Imgs .res .media; do
        dir="$d/$sub"
        [ -d "$dir" ] || continue
        for f in "$dir"/*; do
            [ -f "$f" ] || continue
            if ! is_image "$f"; then
                continue
            fi
            base=${f##*/}
            stem=${base%.*}
            clean_stem "$stem"
            key=$(printf '%s' "$CLEANED" | tr 'A-Z' 'a-z')
            if [ -z "$key" ]; then
                continue
            fi
            if ! printf '%s' "$GKEYS" | grep -qxF "$key"; then
                UNMATCHED="$UNMATCHED$f
"
            fi
        done
    done
done

# tag_target prints the file name the tag groups of $1 are cleaned to.
tag_target() {
    f=$1
    base=${f##*/}
    stem=${base%.*}
    clean_stem "$stem"
    case "$base" in
        *.*) echo "$CLEANED.${base##*.}" ;;
        *) echo "$CLEANED" ;;
    esac
}

# plural <count> <one> <many>: print the count with the matching noun.
plural() {
    case "$1" in
        1) printf '1 %s' "$2" ;;
        *) printf '%s %s' "$1" "$3" ;;
    esac
}

# cmd_check prints the toast on line 1 and the details on the rest.
cmd_check() {
    nmiss=$(printf '%s' "$MISSING" | grep -c .)
    nunm=$(printf '%s' "$UNMATCHED" | grep -c .)
    toast="art-matcher: $(plural "$NBOX" "boxart file" "boxart files"), $(plural "$NTAG" "with tag" "with tags"), $(plural "$nmiss" "missing cover" "missing covers"), $nunm unmatched boxart"
    if [ "$nmiss" -gt 0 ]; then
        misslist=$(printf '%s' "$MISSING" | sed -e ':a' -e 'N' -e '$!ba' -e 's/\n/, /g')
        toast="$toast (missing: $misslist)"
    fi
    echo "$toast"
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        echo "tagged $f -> $(tag_target "$f")"
    done <<EOF
$TAGFILES
EOF
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        echo "missing cover $f"
    done <<EOF
$MISSING
EOF
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        echo "unmatched boxart $f"
    done <<EOF
$UNMATCHED
EOF
}

# cmd_clean renames the tagged files to their cleaned names.
cmd_clean() {
    renamed=0
    plan=""
    planned=""
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        target=$(tag_target "$f")
        dir=${f%/*}
        t="$dir/$target"
        if [ -f "$t" ]; then
            continue
        fi
        case " $planned " in
            *" $t "*) continue ;;
        esac
        plan="$plan$f
"
        planned="$planned$t "
        renamed=$((renamed+1))
    done <<EOF
$TAGFILES
EOF
    echo "art-matcher: $(plural "$renamed" "file" "files") renamed"
    while IFS= read -r f; do
        [ -n "$f" ] || continue
        target=$(tag_target "$f")
        dir=${f%/*}
        t="$dir/$target"
        if [ -f "$t" ]; then
            echo "skip $f -> $t (already exists)"
            continue
        fi
        mv "$f" "$t"
        echo "renamed $f -> $t"
    done <<EOF
$plan
EOF
}

case "$ACTION" in
    check) cmd_check ;;
    clean) cmd_clean ;;
    *) echo "Unknown action: $ACTION" >&2; exit 1 ;;
esac
