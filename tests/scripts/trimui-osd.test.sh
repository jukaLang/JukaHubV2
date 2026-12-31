#!/bin/sh
# Exercise launch.sh's firmware OSD handling without a handheld. The fake
# service appears again after JukaHub starts; only the verified executable is
# stopped, and the original service is restored when the session ends.
set -eu

root=$(cd "$(dirname "$0")/../.." && pwd)
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT HUP INT TERM

fail() {
    echo "FAIL: trimui-osd: $*" >&2
    exit 1
}

# Load the actual launcher functions, leaving its normal startup untouched.
launcher_function() {
    awk -v name="$1" '
        $0 == name "() {" { found = 1 }
        found { print }
        found && $0 == "}" { exit }
    ' "$root/player/launch.sh"
}
for name in firmware_osd_executable quiet_firmware_osd osd_watch osd_watch_stop restore_firmware_osd; do
    definition=$(launcher_function "$name")
    [ -n "$definition" ] || fail "launch.sh has no $name function"
    eval "$definition"
done

# The OSD belongs to the firmware, even when os/os.json is missing and the
# launch goes through the ordinary app branch.
awk '
    $0 == "    quiet_firmware_osd" { quiet = NR }
    index($0, "if [ -f \"$APP_DIR/os/os.json\" ] && grep -q") { mode = NR }
    $0 == "        osd_watch \"$APP_PID\" </dev/null >/dev/null 2>&1 &" { watch = NR }
    END { exit !(quiet && mode && watch && quiet < mode && mode < watch) }
' "$root/player/launch.sh" || fail "the app branch leaves the firmware OSD running"

firmware_osd_executable /usr/trimui/osd/trimui_osdd || fail "stock OSD executable is not accepted"
if firmware_osd_executable /tmp/trimui_osdd_other; then
    fail "an unverified executable was accepted"
fi

FAKE_OSD="$work/trimui_osdd"
OSD_PIDS="$work/pids"
OSD_KILLS="$work/kills"
OSD_RESPAWNS="$work/respawns"
OSD_START_LOG="$work/started"
OSD_LOG="$work/log"
APP_ALIVE="$work/app-alive"
OSD_RESTART_EXE=""
OSD_RESTART_LIBS=""
OSD_STATE_DIR="$work/state"
OSD_RESTART_NOTE="$OSD_STATE_DIR/restore"
OSD_WATCH_STOP="$OSD_STATE_DIR/stop"
OSD_WATCH_PID=""
export OSD_START_LOG
mkdir "$OSD_STATE_DIR"
: >"$OSD_PIDS"
: >"$OSD_KILLS"
: >"$OSD_RESPAWNS"
: >"$OSD_START_LOG"
: >"$OSD_LOG"

cat >"$FAKE_OSD" <<'EOF'
#!/bin/sh
printf 'restored\n' >>"$OSD_START_LOG"
EOF
chmod +x "$FAKE_OSD"

# Replace only the external observations and signals. The OSD code above is
# unchanged; this fake path stands for its exact allowlisted firmware path.
firmware_osd_executable() { [ "$1" = "$FAKE_OSD" ]; }
pidof() {
    [ "$1" = trimui_osdd ] && [ -s "$OSD_PIDS" ] || return 1
    tr '\n' ' ' <"$OSD_PIDS"
}
pgrep() { return 1; }
readlink() {
    case "$1" in
        /proc/202/exe) printf '%s\n' /tmp/unverified/trimui_osdd ;;
        /proc/*/exe) printf '%s\n' "$FAKE_OSD" ;;
        *) command readlink "$@" ;;
    esac
}
kill() {
    case "$1" in
        -0) [ "$2" = 99999 ] && [ -f "$APP_ALIVE" ] ;;
        -KILL)
            grep -qx "$2" "$OSD_PIDS" || return 1
            printf '%s\n' "$2" >>"$OSD_KILLS"
            grep -vx "$2" "$OSD_PIDS" >"$OSD_PIDS.next" || :
            mv "$OSD_PIDS.next" "$OSD_PIDS"
            ;;
        *) command kill "$@" ;;
    esac
}
sleep() {
    if [ "$1" = 1 ]; then
        if [ -s "$OSD_RESPAWNS" ]; then
            first=$(head -n 1 "$OSD_RESPAWNS")
            tail -n +2 "$OSD_RESPAWNS" >"$OSD_RESPAWNS.next"
            mv "$OSD_RESPAWNS.next" "$OSD_RESPAWNS"
            printf '%s\n' "$first" >>"$OSD_PIDS"
        fi
        command sleep 0.02
    else
        command sleep "$@"
    fi
}
say() { printf '%s\n' "$*" >>"$OSD_LOG"; }

wait_for_kill() {
    n=0
    until grep -qx "$1" "$OSD_KILLS"; do
        n=$((n + 1))
        [ "$n" -lt 100 ] || fail "service pid $1 was not stopped"
        command sleep 0.02
    done
}
wait_for_restores() {
    n=0
    while [ "$(wc -l <"$OSD_START_LOG")" -lt "$1" ]; do
        n=$((n + 1))
        [ "$n" -lt 100 ] || fail "service was not restored"
        command sleep 0.02
    done
}

# An OSD present at launch is stopped. Its respawned instances are stopped too,
# but a process with the same name and another executable is untouched.
printf '100\n202\n' >"$OSD_PIDS"
quiet_firmware_osd
[ "$OSD_RESTART_EXE" = "$FAKE_OSD" ] || fail "original executable was not remembered"
grep -qx 100 "$OSD_KILLS" || fail "initial OSD was not stopped"
grep -qx 202 "$OSD_PIDS" || fail "unverified process was stopped"
: >"$APP_ALIVE"
printf '101\n102\n' >"$OSD_RESPAWNS"
osd_watch 99999 &
OSD_WATCH_PID=$!
wait_for_kill 102
osd_watch_stop
grep -qx 101 "$OSD_KILLS" || fail "first respawn was not stopped"
[ ! -e "$OSD_WATCH_STOP" ] || fail "watcher stop flag was left behind"
[ "$(grep -c 'reappeared during JukaHub' "$OSD_LOG")" -eq 1 ] || fail "respawns flooded the log"
: >"$OSD_PIDS"
restore_firmware_osd
wait_for_restores 1
[ -z "$OSD_RESTART_EXE" ] || fail "restore target was not cleared"
[ ! -d "$work/state" ] || fail "temporary state was not removed"

# The service may first appear after the app starts. The child watcher passes
# its verified executable back to the parent, which restores it on exit.
OSD_RESTART_EXE=""
OSD_STATE_DIR="$work/state"
mkdir "$OSD_STATE_DIR"
: >"$OSD_PIDS"
printf '301\n' >"$OSD_RESPAWNS"
osd_watch 99999 &
OSD_WATCH_PID=$!
wait_for_kill 301
osd_watch_stop
[ -z "$OSD_RESTART_EXE" ] || fail "test did not exercise child-to-parent record"
[ "$(cat "$OSD_RESTART_NOTE")" = "$FAKE_OSD" ] || fail "late OSD executable was not recorded"
restore_firmware_osd
wait_for_restores 2
[ ! -e "$OSD_RESTART_NOTE" ] || fail "restore note was left behind"

OSD_STATE_DIR="$work/state"
mkdir "$OSD_STATE_DIR"
printf '%s\n' /tmp/unverified/trimui_osdd >"$OSD_RESTART_NOTE"
restore_firmware_osd
[ "$(wc -l <"$OSD_START_LOG")" -eq 2 ] || fail "unverified restore note started a program"

# A menu JukaHub closed itself is restored from its record, which is spent.
OSD_APP_RECORD="$work/app-record"
printf '%s\n' "$FAKE_OSD" >"$OSD_APP_RECORD"
restore_firmware_osd
wait_for_restores 3
[ ! -e "$OSD_APP_RECORD" ] || fail "JukaHub's record was left behind"

echo "trimui-osd: passed"
