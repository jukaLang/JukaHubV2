#!/bin/sh
# Tests boot-trim.sh and boot-profile.sh against a fake root file system.
#   sh test_boot_trim.sh
D=${0%/*}
[ "$D" != "$0" ] || D=.
HERE=$(CDPATH= cd "$D" && pwd -P) || exit 1
[ -f "$HERE/boot-trim.sh" ] || { echo "cannot find boot-trim.sh"; exit 1; }
T=$(mktemp -d) || exit 1
trap 'rm -rf "$T"' 0
fails=0
ok() { echo "ok   $1"; }
bad() { echo "FAIL $1"; fails=$((fails + 1)); }
check() { if eval "$2"; then ok "$1"; else bad "$1"; fi; }

new_root() {
    R=$T/root$1; rm -rf "$R"
    mkdir -p "$R/etc/init.d" "$R/etc/rc.d" "$R/park"
    for s in sshd telnetd demo-daemon mountall udevd jukahub-quietboot; do
        printf '#!/bin/sh\n# %s\n' "$s" >"$R/etc/init.d/$s"
    done
    ln -s ../init.d/sshd "$R/etc/rc.d/S50sshd"
    ln -s ../init.d/telnetd "$R/etc/rc.d/S51telnetd"
    ln -s ../init.d/demo-daemon "$R/etc/rc.d/S52demo-daemon"
    ln -s ../init.d/mountall "$R/etc/rc.d/S10mountall"
    ln -s ../init.d/udevd "$R/etc/rc.d/S11udevd"
    ln -s ../init.d/jukahub-quietboot "$R/etc/rc.d/S01jukahub-quietboot"
    export JUKAHUB_TRIM_ROOT=$R JUKAHUB_TRIM_PARK=$R/park JUKAHUB_TRIM_LIST=$R/list
}
sha() { sha256sum "$1" | cut -d' ' -f1; }
trim() { sh "$HERE/boot-trim.sh" "$@"; }

# 1. the shipped list is empty: apply changes nothing
new_root 1; unset JUKAHUB_TRIM_LIST
check "shipped list is empty and apply is a no-op" \
  "trim apply >/dev/null && [ \$(find $R/etc/rc.d -type l | wc -l) = 6 ] && [ -z \"\$(ls $R/park)\" ]"
grep -qvE '^(#|$)' "$HERE/boot-trim.list" && bad "shipped list must hold no entries" || ok "shipped list holds no entries"

# 2. a pinned service is parked, others untouched; restore puts it back
new_root 2
printf 'S50sshd %s\nS52demo-daemon %s\n' "$(sha "$R/etc/init.d/sshd")" "$(sha "$R/etc/init.d/demo-daemon")" >"$R/list"
trim apply >/dev/null
check "pinned services are parked" "[ ! -e $R/etc/rc.d/S50sshd ] && [ -L $R/park/S50sshd ] && [ -L $R/park/S52demo-daemon ]"
check "unlisted service is untouched" "[ -L $R/etc/rc.d/S51telnetd ]"
check "status reports parked" "trim status | grep -q 'S50sshd: parked'"
trim apply >/dev/null
check "apply twice is harmless" "[ -L $R/park/S50sshd ] && [ ! -e $R/etc/rc.d/S50sshd ]"
trim restore >/dev/null
check "restore puts the links back" "[ -L $R/etc/rc.d/S50sshd ] && [ -L $R/etc/rc.d/S52demo-daemon ] && [ -z \"\$(ls $R/park)\" ]"
check "restored link still resolves to the script" "[ -f $R/etc/rc.d/S50sshd ]"

# 3. a script that differs from the pinned one is left alone
new_root 3
printf 'S50sshd %s\n' "$(printf 'x' | sha256sum | cut -d' ' -f1)" >"$R/list"
trim apply >/dev/null
check "hash mismatch (changed firmware) is skipped" "[ -L $R/etc/rc.d/S50sshd ] && trim status | grep -q 'S50sshd: skipped'"

# 4. protected names are refused even with a matching hash
new_root 4
printf 'S10mountall %s\nS11udevd %s\nS01jukahub-quietboot %s\n' "$(sha "$R/etc/init.d/mountall")" "$(sha "$R/etc/init.d/udevd")" "$(sha "$R/etc/init.d/jukahub-quietboot")" >"$R/list"
trim apply >/dev/null
check "storage, device and JukaHub hooks are never parked" \
  "[ -L $R/etc/rc.d/S10mountall ] && [ -L $R/etc/rc.d/S11udevd ] && [ -L $R/etc/rc.d/S01jukahub-quietboot ] && trim status | grep -q 'refused'"

# 5. missing service, comments and blank lines
new_root 5
printf '# note\n\nS99ghost %s\n' "$(printf x | sha256sum | cut -d' ' -f1)" >"$R/list"
check "a service that is not there is reported, not an error" "trim apply | grep -q 'S99ghost: not present'"

# 6. restore refuses to overwrite a link that came back by itself
new_root 6
printf 'S50sshd %s\n' "$(sha "$R/etc/init.d/sshd")" >"$R/list"
trim apply >/dev/null
ln -s ../init.d/sshd "$R/etc/rc.d/S50sshd"
check "restore does not clobber and exits non-zero" "! trim restore >/dev/null 2>&1 && [ -L $R/park/S50sshd ]"

# 7. without a test root the device checks apply (this machine is not a TG5040)
unset JUKAHUB_TRIM_ROOT JUKAHUB_TRIM_PARK JUKAHUB_TRIM_LIST
check "refuses on an unverified device" "! sh $HERE/boot-trim.sh apply >/dev/null 2>&1"
check "usage on a bad command" "! sh $HERE/boot-trim.sh nonsense >/dev/null 2>&1"

# 8. boot-profile.sh reads only and writes only its report
new_root 8
mkdir -p "$R/proc" "$R/tmp"; echo "TG5040" >"$R/etc/model"; echo "12.5 40.0" >"$R/proc/uptime"
JUKAHUB_PROFILE_ROOT=$R sh "$HERE/boot-profile.sh" "$T/profile.txt" >/dev/null
check "profile lists startup order with hashes" "grep -q 'S50sshd -> ../init.d/sshd sha256=' $T/profile.txt && grep -q 'model: TG5040' $T/profile.txt"
check "profile changed nothing in the root" "[ -L $R/etc/rc.d/S50sshd ] && [ \$(find $R/etc/rc.d -type l | wc -l) = 6 ]"

echo; [ "$fails" = 0 ] && echo "all passed" || { echo "$fails failed"; exit 1; }
