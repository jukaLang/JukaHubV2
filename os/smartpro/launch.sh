#!/bin/sh
# JukaHub OS's own Smart Pro launcher. /jukahub/init starts it once the card
# is mounted and powers the device off (or restarts it) when it returns.
# jukaboot, the compiled process 1 (player/cmd/jukaboot/launch_linux.go), runs
# the same loop in Go instead: a change here belongs there too.
# jukahub-restart-protocol: 1
# jukahub-restart-now: 1
# jukahub-screen-handoff: 1
CARD=/mnt/SDCARD
APP=$CARD/Apps/JukaHub
# The folder JukaHub and this launcher share (USERDATA_PATH below): boot.env,
# boot.log and the boot frame. player/jukaos_native.go uses the same path.
DATA=$CARD/.userdata/jukahub
LOG=$DATA/boot.log
PENDING=$APP/.restart-pending
RESTART_NOW=$APP/.restart-now
HANDOFF=$APP/.screen-handoff
PROBATION=$APP/.update-probation
PROBATION_TRIES=$APP/.update-probation-tries
START_CHECK=$APP/.start-check
RESCUED=$APP/.update-rescued
RESTORING=$APP/.update-restoring
PROBATION_KILL="/tmp/jukahub-probation-kill.$$"
PROBATION_LIMIT=120
PROBATION_RETRY_LIMIT=45
case "${JUKAHUB_PROBATION_LIMIT:-}" in
	"" | *[!0-9]*) ;;
	*)
		if [ "$JUKAHUB_PROBATION_LIMIT" -ge 3 ] && [ "$JUKAHUB_PROBATION_LIMIT" -le 3600 ]; then
			PROBATION_LIMIT="$JUKAHUB_PROBATION_LIMIT"
			PROBATION_RETRY_LIMIT="$JUKAHUB_PROBATION_LIMIT"
		fi
		;;
esac

read -r LAUNCH_UP REST < /proc/uptime
# A fork only where it is needed: the folders exist after the first boot.
[ -d "$DATA/logs" ] || mkdir -p "$DATA" "$DATA/logs" || exit 1
[ -f "$LOG" ] && mv -f "$LOG" "$LOG.1"
: > "$LOG"

# The size of a file in bytes (busybox wc may pad the number).
file_size() {
	SIZE=$(wc -c < "$1" 2> /dev/null)
	SIZE=${SIZE##* }
}

# The size of one file, as a number, for the update check (file_size keeps
# its answer in SIZE for show_bootframe).
prob_file_size() {
	[ -f "$1" ] || return 1
	PFS=$(wc -c < "$1" 2> /dev/null)
	PFS=${PFS##* }
	echo "${PFS:-0}"
}

# A process's start time from /proc/<pid>/stat, for the watchdog's reused-pid
# guard. Fields after the command name: 1 state, 20 start time.
stat_of() {
	ST_LINE=""
	read -r ST_LINE 2>/dev/null <"/proc/$1/stat" || return 1
	# shellcheck disable=SC2086
	set -- ${ST_LINE##*) }
	ST_STATE="$1"
	ST_START="${20}"
	[ -n "$ST_STATE" ]
}

prob_say() {
	echo "[$(date '+%Y-%m-%d %H:%M:%S')] $*" >> "$LOG"
}

# sysfs_word FILE: its first line, or nothing.
sysfs_word() {
	WORD=""
	[ -r "$1" ] && read -r WORD < "$1"
}

# show_bootframe: the Home JukaHub kept at its last power-off (bootframe.go),
# on the panel at once, over the boot logo. Only when the saved picture has
# exactly the panel's geometry; anything else leaves the logo alone. (The
# same function as os/plastron/launch.sh, where it also stops the splash.)
show_bootframe() {
	FB=/sys/class/graphics/fb0
	BF=$DATA/bootframe.fb
	[ -f "$DATA/bootframe.info" ] && [ -f "$BF" ] && [ -c /dev/fb0 ] || return 1
	read -r BF_W BF_H BF_BPP BF_STRIDE BF_REST < "$DATA/bootframe.info" || return 1
	# Plain numbers only: a leading 0 (octal) or a huge one would stop the
	# shell's arithmetic below, and with it this launcher, before JukaHub.
	case ":$BF_W:$BF_H:$BF_BPP:$BF_STRIDE:" in
		*[!0-9:]* | *::* | *:0* | *[0-9][0-9][0-9][0-9][0-9][0-9][0-9]*) return 1 ;;
	esac
	sysfs_word "$FB/virtual_size"
	VW=${WORD%%,*}
	VH=${WORD##*,}
	case ":$VW:$VH:" in
		*[!0-9:]* | *::* | *:0* | *[0-9][0-9][0-9][0-9][0-9][0-9][0-9]*) return 1 ;;
	esac
	sysfs_word "$FB/bits_per_pixel"
	[ "$WORD" = "$BF_BPP" ] || return 1
	sysfs_word "$FB/stride"
	[ "$WORD" = "$BF_STRIDE" ] || return 1
	[ "$VW" = "$BF_W" ] && [ "$BF_H" -gt 0 ] && [ "$VH" -ge "$BF_H" ] && [ $((VH % BF_H)) -eq 0 ] || return 1
	# A mode line, where the driver gives one, names the visible size.
	sysfs_word "$FB/modes"
	case "$WORD" in
		"" | *"${BF_W}x${BF_H}"*) ;;
		*) return 1 ;;
	esac
	file_size "$BF"
	[ "$SIZE" = $((BF_STRIDE * BF_H)) ] || return 1
	[ -w /sys/class/graphics/fbcon/cursor_blink ] && echo 0 > /sys/class/graphics/fbcon/cursor_blink 2> /dev/null
	# Every page of the buffer, so whichever one is panned to shows it.
	PAGES=$((VH / BF_H))
	i=0
	{
		while [ "$i" -lt "$PAGES" ]; do
			cat "$BF"
			i=$((i + 1))
		done
	} > /dev/fb0 2> /dev/null
	return 0
}

# ------------------------------------------------------------ update check
# The update probation (player/updrescue.go): a new JukaHub must report a
# working screen ("ready <pid>" in .start-check) within the limit. One that
# hangs, crashes or has no input is stopped with SIGABRT, its backups are put
# back, and .update-rescued tells the restored build what happened. The same
# protocol and plan as player/launch.sh and player/cmd/jukaboot.

probation_drop() {
	rm -f "$PROBATION" "$PROBATION_TRIES" "$START_CHECK" "$PROBATION_KILL"
}

probation_read() {
	TAB="$(printf '\t')"
	PB_VERSION="" PB_FROM="" PB_TO="" PB_JOURNAL="" PB_SAVED="" PB_EXE="" PB_FILES=0
	while IFS= read -r PR_L; do
		case "$PR_L" in
			"version "*) PB_VERSION="${PR_L#version }" ;;
			"from "*) PB_FROM="${PR_L#from }" ;;
			"to "*) PB_TO="${PR_L#to }" ;;
			"journal "*) PB_JOURNAL="${PR_L#journal }" ;;
			"saved "*) PB_SAVED="${PR_L#saved }" ;;
			"exe "*) PB_EXE="${PR_L#exe }" ;;
			"file "*) PB_FILES=$((PB_FILES + 1)) ;;
		esac
	done <"$PROBATION"
	[ "$PB_VERSION" = 1 ] || return 1
	case "$PB_EXE" in "" | *[!0-9]*) return 1 ;; esac
	[ "$PB_FILES" -gt 0 ]
}

probation_begin() {
	PROBATION_ON=0
	rm -f "$START_CHECK" "$PROBATION_KILL"
	if ! probation_read; then
		prob_say "update check: .update-probation is not a plan this launcher can follow; this start is not watched"
		probation_drop
		return 0
	fi
	probation_clean_tmp
	PB_SIZE="$(prob_file_size "$APP/JukaHub")"
	if [ "$PB_SIZE" != "$PB_EXE" ]; then
		prob_say "update check: JukaHub is not the build the update installed (${PB_SIZE:-no} bytes, the update's has $PB_EXE); not watching it"
		probation_drop
		return 0
	fi
	PB_TRY=""
	read -r PB_TRY _ 2>/dev/null <"$PROBATION_TRIES"
	case "$PB_TRY" in "" | *[!0-9]* | ????*) PB_TRY=0 ;; esac
	PB_TRY=$((PB_TRY + 1))
	if [ "$PB_TRY" -gt 5 ]; then
		prob_say "update check: $PB_TO had five starts that ended without a verdict; no longer watching it"
		probation_drop
		return 0
	fi
	echo "$PB_TRY" >"$PROBATION_TRIES" 2>/dev/null
	PB_LIMIT="$PROBATION_LIMIT"
	[ "$PB_TRY" -gt 1 ] && PB_LIMIT="$PROBATION_RETRY_LIMIT"
	PB_LOG_AT="$(prob_file_size "$LOG")"
	case "$PB_LOG_AT" in "" | *[!0-9]*) PB_LOG_AT=-1 ;; esac
	PROBATION_ON=1
	prob_say "update check: start $PB_TRY of $PB_TO; ${PB_FROM:-the previous version} comes back if it shows no working screen within ${PB_LIMIT}s"
	sync
}

probation_watch() {
	stat_of "$1" || exit 0
	PW_START="$ST_START"
	PW_N=0
	PW_WHY=hang
	while [ "$PW_N" -lt "$2" ]; do
		sleep 1
		PW_N=$((PW_N + 1))
		stat_of "$1" && [ "$ST_START" = "$PW_START" ] && [ "$ST_STATE" != Z ] || exit 0
		case "$ST_STATE" in
			T | t)
				PW_N=$((PW_N - 1))
				continue
				;;
		esac
		[ -f "$PROBATION" ] || exit 0
		PW_STAGE="" PW_PID=""
		read -r PW_STAGE PW_PID _ 2>/dev/null <"$START_CHECK"
		[ "$PW_PID" = "$1" ] || continue
		case "$PW_STAGE" in
			ready) exit 0 ;;
			noinput)
				PW_WHY=noinput
				break
				;;
		esac
	done
	stat_of "$1" && [ "$ST_START" = "$PW_START" ] && [ "$ST_STATE" != Z ] || exit 0
	echo "$PW_WHY $PW_N" >"$PROBATION_KILL" 2>/dev/null
	if [ "$PW_WHY" = noinput ]; then
		prob_say "update check: JukaHub has no working input ${PW_N}s into its start; stopping it"
	else
		prob_say "update check: JukaHub showed no working screen within ${PW_N}s; stopping it (its goroutine stacks follow)"
	fi
	kill -ABRT "$1" 2>/dev/null
	PW_N=0
	while [ "$PW_N" -lt 5 ]; do
		sleep 1
		PW_N=$((PW_N + 1))
		stat_of "$1" && [ "$ST_START" = "$PW_START" ] && [ "$ST_STATE" != Z ] || exit 0
	done
	kill -KILL "$1" 2>/dev/null && prob_say "update check: JukaHub did not stop; killed it"
	exit 0
}

probation_file_fields() {
	PF_L="${1#file }"
	case "$PF_L" in *"$TAB"*) ;; *) return 1 ;; esac
	PF_NAME="${PF_L%%"$TAB"*}"
	PF_L="${PF_L#*"$TAB"}"
	PF_STORED="${PF_L%%"$TAB"*}"
	PF_SIZE="" PF_MODE=""
	case "$PF_L" in
		*"$TAB"*)
			PF_L="${PF_L#*"$TAB"}"
			PF_SIZE="${PF_L%%"$TAB"*}"
			case "$PF_L" in *"$TAB"*) PF_MODE="${PF_L#*"$TAB"}" ;; esac
			;;
	esac
	case "$PF_NAME" in "" | /* | */ | . | .. | ./* | ../* | */. | */.. | */./* | */../* | *//*) return 1 ;; esac
	case "$PF_STORED" in "" | .* | */*) return 1 ;; esac
	case "$PF_SIZE" in *[!0-9]*) return 1 ;; esac
	case "$PF_MODE" in "" | [0-7][0-7][0-7] | [0-7][0-7][0-7][0-7]) ;; *) return 1 ;; esac
	return 0
}

probation_find() {
	PF_SRC=""
	while IFS= read -r PD_L; do
		case "$PD_L" in "dir "*) ;; *) continue ;; esac
		PD_D="${PD_L#dir }"
		case "$PD_D" in "" | .. | ../* | */../* | */..) continue ;; esac
		case "$PD_D" in /*) ;; *) PD_D="$APP/$PD_D" ;; esac
		if [ -f "$PD_D/$1" ]; then
			PF_SRC="$PD_D/$1"
			return 0
		fi
	done <"$PROBATION"
	return 1
}

probation_clean_tmp() {
	while IFS= read -r PC_L; do
		case "$PC_L" in "file "*) ;; *) continue ;; esac
		probation_file_fields "$PC_L" && rm -f "$APP/$PF_NAME.rescue-tmp"
	done <"$PROBATION"
}

probation_restore() {
	PR_ERR=""
	while IFS= read -r PR_L; do
		case "$PR_L" in "file "*) ;; *) continue ;; esac
		if ! probation_file_fields "$PR_L"; then
			PR_ERR="the plan has an unusable line"
			break
		fi
		if ! probation_find "$PF_STORED"; then
			PR_ERR="the saved copy of $PF_NAME is missing"
			break
		fi
		if [ -n "$PF_SIZE" ] && [ "$(prob_file_size "$PF_SRC")" != "$PF_SIZE" ]; then
			PR_ERR="the saved copy of $PF_NAME is damaged"
			break
		fi
	done <"$PROBATION"
	if [ -z "$PR_ERR" ]; then
		while IFS= read -r PR_L; do
			case "$PR_L" in "file "*) ;; *) continue ;; esac
			if ! probation_file_fields "$PR_L" || ! probation_find "$PF_STORED"; then
				PR_ERR="the plan changed"
				break
			fi
			if ! cp -f "$PF_SRC" "$APP/$PF_NAME.rescue-tmp" 2>/dev/null; then
				PR_ERR="copying $PF_NAME failed (is the card full?)"
				break
			fi
			[ -z "$PF_MODE" ] || chmod "$PF_MODE" "$APP/$PF_NAME.rescue-tmp" 2>/dev/null
		done <"$PROBATION"
	fi
	if [ -n "$PR_ERR" ]; then
		probation_clean_tmp
		prob_say "update check: cannot put the previous version back: $PR_ERR"
		return 1
	fi
	sync
	if ! probation_note "$1" "$2" "$RESTORING"; then
		probation_clean_tmp
		prob_say "update check: cannot put the previous version back: writing $RESTORING failed (is the card full?)"
		return 1
	fi
	sync
	probation_finish
}

probation_finish() {
	PR_FAIL=""
	while IFS= read -r PR_L; do
		case "$PR_L" in
			"file "*)
				probation_file_fields "$PR_L" || continue
				[ -f "$APP/$PF_NAME.rescue-tmp" ] || continue
				mv -f "$APP/$PF_NAME.rescue-tmp" "$APP/$PF_NAME" 2>/dev/null || PR_FAIL="$PR_FAIL $PF_NAME"
				;;
			"drop "*)
				PR_D="${PR_L#drop }"
				case "$PR_D" in "" | /* | .. | ../* | */../* | */..) continue ;; esac
				rm -f "$APP/$PR_D"
				;;
		esac
	done <"$PROBATION"
	chmod 755 "$APP/JukaHub" 2>/dev/null
	sync
	if [ -n "$PR_FAIL" ]; then
		probation_clean_tmp
		rm -f "$RESTORING"
		prob_say "update check: putting the previous version back stopped halfway; not replaced:$PR_FAIL"
		return 1
	fi
	if ! mv -f "$RESTORING" "$RESCUED" 2>/dev/null; then
		prob_say "update check: the restore note could not be renamed; the next start clears it"
		return 1
	fi
	return 0
}

probation_resume() {
	TAB="$(printf '\t')"
	if [ ! -f "$PROBATION" ] || ! probation_read; then
		rm -f "$RESTORING"
		prob_say "update check: removed a restore marker whose plan is gone or unusable"
		return 0
	fi
	prob_say "update check: a restore of the previous version was interrupted; finishing it"
	(
		trap '' TERM INT HUP
		probation_finish && prob_say "update check: the previous version is back; starting it"
		probation_drop
		rm -f "$RESTART_NOW" "$HANDOFF"
		sync
	)
}

probation_verdict() {
	PV_STAGE="" PV_PID=""
	read -r PV_STAGE PV_PID _ 2>/dev/null <"$START_CHECK"
	[ "$PV_PID" = "$LAST_PID" ] || PV_STAGE=""
	PV_WHY=""
	read -r PV_WHY _ 2>/dev/null <"$PROBATION_KILL"
	rm -f "$PROBATION_KILL"
	if [ "$PV_STAGE" = ready ]; then
		prob_say "update check: $PB_TO started fine; no longer watching it"
		probation_drop
		return 1
	fi
	if [ -f "$PENDING" ]; then
		prob_say "update check: JukaHub is installing something else; that install takes over"
		return 1
	fi
	if [ ! -f "$PROBATION" ]; then
		rm -f "$PROBATION_TRIES" "$START_CHECK"
		return 1
	fi
	case "$PV_STAGE" in frame | noinput) PV_SEEN=frame ;; *) PV_SEEN=none ;; esac
	if [ -z "$PV_WHY" ]; then
		if [ "$PV_STAGE" = noinput ]; then
			PV_WHY=noinput
		elif [ "$RC" -ne 0 ]; then
			PV_WHY=crash
		else
			prob_say "update check: JukaHub quit before it was ready (exit code 0); its next start is watched again"
			return 1
		fi
	fi
	return 0
}

probation_note() {
	PN_TO="${3:-$RESCUED}"
	{
		echo "# launch.sh undid an update that did not start; JukaHub reads and removes this (player/updrescue.go)"
		echo "from $PB_FROM"
		echo "to $PB_TO"
		echo "journal $PB_JOURNAL"
		echo "saved $PB_SAVED"
		echo "reason $1"
		echo "rc $RC"
		echo "stage $2"
		echo "pid $LAST_PID"
		echo "log $PB_LOG_AT"
	} >"$PN_TO.tmp" 2>/dev/null && mv -f "$PN_TO.tmp" "$PN_TO"
}

BOOTFRAME=0
show_bootframe && BOOTFRAME=1
read -r FRAME_UP REST < /proc/uptime
echo "launcher at ${LAUNCH_UP}s since boot" >> "$LOG"
[ "$BOOTFRAME" = 1 ] && echo "boot frame on screen at ${FRAME_UP}s" >> "$LOG"
# The init starts this launcher while the drivers still load (it names the
# marker it writes when they are in): a display driver that is a module is not
# up yet, and the boot frame waits for no one.
if [ "$BOOTFRAME" = 0 ] && [ -f "$DATA/bootframe.info" ] && [ ! -c /dev/fb0 ]; then
	echo "boot frame skipped: no /dev/fb0 yet (the display driver is still loading)" >> "$LOG"
fi

# Games and RetroArch get the stock system's environment; JukaHub's bundled
# libraries and helpers apply only to JukaHub itself.
JUKAHUB_ORIG_ENV="HOME PATH LD_LIBRARY_PATH"
[ "${HOME+x}" ] && JUKAHUB_ORIG_HOME=$HOME && export JUKAHUB_ORIG_HOME
[ "${PATH+x}" ] && JUKAHUB_ORIG_PATH=$PATH && export JUKAHUB_ORIG_PATH
[ "${LD_LIBRARY_PATH+x}" ] && JUKAHUB_ORIG_LD_LIBRARY_PATH=$LD_LIBRARY_PATH && export JUKAHUB_ORIG_LD_LIBRARY_PATH
export JUKAHUB_ORIG_ENV
# The stock SDL2 in /usr/lib draws through the PowerVR's fbdev EGL ("mali"
# backend), exactly as when JukaHub runs from the stock menu.
LD_LIBRARY_PATH="$APP:$APP/libs:/usr/trimui/lib:/usr/lib:/lib${LD_LIBRARY_PATH:+:$LD_LIBRARY_PATH}"
PATH="$APP:$APP/required:$PATH"
export LD_LIBRARY_PATH PATH
export HOME=$DATA
export JUKAHUB_LAUNCHED_BY=launch.sh
export JUKAHUB_SCREEN_HANDOFF=1
export JUKAHUB_UPDATE_PROBATION=1
export JUKAHUB_DEVICE_MODEL=trimui-smart-pro
# 1: the panel already shows Home (the boot frame); JukaHub's first frame
# replaces the same picture.
export JUKAHUB_BOOTFRAME=$BOOTFRAME
export CLR_OPENSSL_VERSION_OVERRIDE=1.1
export BIOS_PATH=$CARD/Bios
export ROMS_PATH=$CARD/Roms
export SAVES_PATH=$CARD/Saves
export USERDATA_PATH=$DATA

# The zone chosen in Settings -> Date & time (same rule as player/launch.sh:
# a plain IANA name only, at most 64 characters).
if [ -f "$APP/jukatimezone" ]; then
	JUKA_TZ=$(dd if="$APP/jukatimezone" bs=128 count=1 2> /dev/null | head -n 1 | tr -d '\r\n')
	case "$JUKA_TZ" in
		"" | /* | */ | *..* | *[!A-Za-z0-9_+/-]*) ;;
		*) [ "${#JUKA_TZ}" -le 64 ] && TZ=$JUKA_TZ && export TZ ;;
	esac
fi

uptime_s() {
	read -r UP REST < /proc/uptime
	NOW=${UP%%.*}
}

FAILS=0
EARLY_RETRIES=0
while :; do
	if [ ! -x "$APP/JukaHub" ]; then
		echo "JukaHub is missing from $APP" >> "$LOG"
		break
	fi
	read -r UP REST < /proc/uptime
	START=${UP%%.*}
	echo "JukaHub starting at ${UP}s since boot" >> "$LOG"
	# Started before the drivers were in (JUKAHUB_WAIT_DISPLAY's marker not
	# there yet)?
	EARLY=0
	[ -n "${JUKAHUB_WAIT_DISPLAY:-}" ] && [ ! -e "$JUKAHUB_WAIT_DISPLAY" ] && EARLY=1
	cd "$APP" || break
	# Finish a restore a power cut stopped before starting another watched
	# build, then watch this start if a plan is in force.
	PROBATION_ON=0
	[ -f "$RESTORING" ] && probation_resume
	[ -f "$PROBATION" ] && probation_begin
	./JukaHub >> "$LOG" 2>&1 &
	CHILD=$!
	WATCH_PID=""
	if [ "$PROBATION_ON" = 1 ]; then
		probation_watch "$CHILD" "$PB_LIMIT" </dev/null >/dev/null 2>&1 &
		WATCH_PID=$!
		WATCH_START=""
		stat_of "$WATCH_PID" && WATCH_START="$ST_START"
	fi
	# Only the first start of a boot finds the boot frame on the panel.
	JUKAHUB_BOOTFRAME=0
	wait "$CHILD"
	STATUS=$?
	if [ -n "$WATCH_PID" ] && stat_of "$WATCH_PID" && [ "$ST_START" = "$WATCH_START" ]; then
		kill "$WATCH_PID" 2>/dev/null
	fi
	if [ -n "$WATCH_PID" ]; then
		wait "$WATCH_PID" 2>/dev/null
		WATCH_PID=""
	fi
	printf '%s %s\n' "$STATUS" "$CHILD" > "$APP/.last-exit"
	LAST_PID="$CHILD"
	RC="$STATUS"
	# A JukaHub from before the display wait opens the display at once and
	# fails while the drivers still load (a newer one waits; one whose wait
	# timed out fails the same way). That start does not count as a failure:
	# the next one waits for the drivers' marker, 10 s at most (twice a boot
	# at most, so a marker that never comes ends in the usual failure rule).
	if [ "$STATUS" -ne 0 ] && [ "$EARLY" = 1 ] && [ "$EARLY_RETRIES" -lt 2 ]; then
		EARLY_RETRIES=$((EARLY_RETRIES + 1))
		echo "JukaHub exited with status $STATUS while the drivers were loading; starting it again once they are in" >> "$LOG"
		i=0
		while [ "$i" -lt 100 ] && [ ! -e "$JUKAHUB_WAIT_DISPLAY" ]; do
			# Tenths of a second; a sleep without fractions counts ten.
				if sleep 0.1 2> /dev/null; then i=$((i + 1)); else sleep 1; i=$((i + 10)); fi
			done
			continue
		fi
	# The update check's verdict: a start that failed it is undone, and the
	# restored build starts in this same loop.
	if [ "$PROBATION_ON" = 1 ]; then
		PROBATION_ON=0
		if probation_verdict; then
			prob_say "update check: $PB_TO did not start ($PV_WHY, exit code $RC); putting ${PB_FROM:-the previous version} back"
			if (
				trap '' TERM INT HUP
				probation_restore "$PV_WHY" "$PV_SEEN" || exit 1
				probation_drop
				rm -f "$RESTART_NOW" "$HANDOFF"
				sync
				exit 0
			); then
				prob_say "update check: ${PB_FROM:-the previous version} is back; starting it"
				continue
			fi
			probation_drop
		fi
	fi
	if [ -f "$APP/.screen-handoff" ]; then
		read -r HANDOFF_PID < "$APP/.screen-handoff"
		rm -f "$APP/.screen-handoff"
		case "$HANDOFF_PID" in
			''|*[!0-9]*) ;;
			*) while [ -d "/proc/$HANDOFF_PID" ]; do sleep 1; done ;;
		esac
		FAILS=0
		continue
	fi
	if [ -f "$APP/.restart-pending" ] || [ -f "$APP/.restart-now" ]; then
		rm -f "$APP/.restart-pending" "$APP/.restart-now"
		FAILS=0
		continue
	fi
	[ "$STATUS" -eq 0 ] && break
	uptime_s; END=$NOW
	if [ $((END - START)) -lt 5 ]; then
		FAILS=$((FAILS + 1))
	else
		FAILS=0
	fi
	echo "JukaHub exited with status $STATUS ($FAILS quick failures)" >> "$LOG"
	[ "$FAILS" -ge 3 ] && break
	sleep 1
done
sync
