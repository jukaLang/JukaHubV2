#!/bin/sh
# fetch-toolchain.sh — put the Android build tools run-smoke.sh's compiled-app
# fixtures need into the place it already looks for them ($ROOT/tmp/toolchain,
# which is git-ignored):
#
#   android.jar       the platform's android.jar (javac compiles against it)
#   aapt2/aapt2       the resource compiler (binary XML + resources.arsc)
#   dalvik-dx.jar     dx, which turns the javac output into classes.dex
#
# Without these three the suite reports the fixtures as absent optional
# fixtures and skips them; with them, the javac + dx DEX proof and the
# compiled-app launch (its XML screen, its permission callback, its click) run.
#
#   sh player/androidrt/tests/smoke/fetch-toolchain.sh        # Linux/host
#   wsl.exe -d Ubuntu-24.04 -e sh .../fetch-toolchain.sh      # same, in WSL
#
# The packages come straight from Google's SDK repository; nothing is installed
# system-wide and nothing outside tmp/ is written. Each package is ~60 MB and is
# cached under $TMPDIR, so a second run only copies out of the cache.
set -eu

HERE=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
ROOT=$(CDPATH= cd -- "$HERE/../../../.." && pwd)
OUT="${ANDROIDRT_TOOLCHAIN:-$ROOT/tmp/toolchain}"
CACHE="${ANDROIDRT_TOOLCHAIN_CACHE:-${TMPDIR:-/tmp}/androidrt-toolchain}"

PLATFORM_ZIP="${PLATFORM_ZIP:-platform-35_r02.zip}"
BUILD_TOOLS_ZIP="${BUILD_TOOLS_ZIP:-build-tools_r34-linux.zip}"
DX_ZIP="${DX_ZIP:-build-tools_r30.0.3-linux.zip}"
BASE="${ANDROID_SDK_URL:-https://dl.google.com/android/repository}"

if [ -x "$OUT/aapt2/aapt2" ] && [ -f "$OUT/android.jar" ] && [ -f "$OUT/dalvik-dx.jar" ]; then
    echo "toolchain already in $OUT"
    exit 0
fi

mkdir -p "$CACHE" "$OUT/aapt2"
for z in "$PLATFORM_ZIP" "$BUILD_TOOLS_ZIP" "$DX_ZIP"; do
    if [ ! -s "$CACHE/$z" ]; then
        echo "fetching $BASE/$z"
        curl -fsSL -o "$CACHE/$z.part" "$BASE/$z"
        mv "$CACHE/$z.part" "$CACHE/$z"
    fi
done

# No unzip is guaranteed on a minimal host, and python3 already builds the
# suite's fixture APKs, so it does the extraction: one member out of each
# package, straight to where run-smoke.sh probes.
python3 - "$CACHE" "$OUT" "$PLATFORM_ZIP" "$BUILD_TOOLS_ZIP" "$DX_ZIP" <<'PY'
import os
import stat
import sys
import zipfile

cache, out, platform_zip, tools_zip, dx_zip = sys.argv[1:6]
wanted = [
    (platform_zip, lambda n: n.endswith("/android.jar"), os.path.join(out, "android.jar"), True),
    (tools_zip, lambda n: n.endswith("/aapt2"), os.path.join(out, "aapt2", "aapt2"), True),
    (dx_zip, lambda n: n.endswith("/dx.jar"), os.path.join(out, "dalvik-dx.jar"), False),
]
for name, match, dest, executable in wanted:
    with zipfile.ZipFile(os.path.join(cache, name)) as z:
        found = sorted((n for n in z.namelist() if match(n)), key=len)
        if not found:
            sys.exit("{} holds no {}".format(name, dest))
        data = z.read(found[0])
    with open(dest, "wb") as f:
        f.write(data)
    if executable:
        os.chmod(dest, os.stat(dest).st_mode | stat.S_IXUSR | stat.S_IXGRP | stat.S_IXOTH)
    print("wrote {} ({} bytes from {})".format(dest, len(data), found[0]))
PY

"$OUT/aapt2/aapt2" version >/dev/null 2>&1 || {
    echo "aapt2 does not start on this host: $OUT/aapt2/aapt2" >&2
    exit 1
}
echo "toolchain ready in $OUT"
