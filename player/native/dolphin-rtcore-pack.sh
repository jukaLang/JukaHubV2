#!/usr/bin/env bash
# Stages JukaHub's TrimUI copy of the Dolphin Rt:Core KNULLI Scarab port package
# and repacks it as the release asset JukaHub installs (player/dolphinrt.go).
#
#   dolphin-rtcore-pack.sh <emulators.tar.gz> <build-out-dir> <dist-dir>
#
# <emulators.tar.gz>  the archive tools/make-port-release.sh k built upstream
#                     (Dolphin-RtCore-K_v<version>_emulators.tar.gz)
# <build-out-dir>     dolphin-build/build-dolphin.sh's --out directory
#                     (BUILDINFO.txt, source-<ref>.tar.xz)
# <dist-dir>          where the asset, checksums and GPL source are written
#
# The kit runs on the TrimUI handhelds, whose glibc and library set are older
# and smaller than the ARM64 build host's (Ubuntu 24.04). JukaHub starts the
# binary through its own glibc 2.39 runtime (player/glibc_runtime.go) and ships
# the rest of what the binary links in the kit's runtime/lib: every shared
# library ldd lists, minus the C and C++ runtime (the private runtime brings
# them), minus the GPU drivers (libEGL, libGLESv2, libGL: the firmware's own
# talk to the PowerVR/Mali GPU) and minus SDL2 (the firmware's own is built for
# its display and input). JukaHub then compiles native/dolphin-egl-shim.c into
# runtime/lib/libEGL.so.1: it hosts Dolphin's EGL on the firmware SDL2 where
# raw EGL draws black and forwards everything to the firmware libEGL otherwise.
# X11/desktop libraries the host build lists are harmless beside them: nothing
# loads them.
set -euo pipefail

usage() { echo "usage: $0 <emulators.tar.gz> <build-out-dir> <dist-dir>" >&2; exit 2; }
[ $# -eq 3 ] || usage
ARCHIVE="$1"; OUT="$2"; DIST="$3"
[ -s "$ARCHIVE" ] || { echo "missing archive: $ARCHIVE" >&2; exit 1; }
[ -f "$OUT/BUILDINFO.txt" ] || { echo "missing $OUT/BUILDINFO.txt" >&2; exit 1; }
SOURCE="$(find "$OUT" -maxdepth 1 -type f -name 'source-*.tar.xz' -print -quit)"
[ -s "$SOURCE" ] || { echo "missing the GPL source archive in $OUT" >&2; exit 1; }

WORK="$(mktemp -d)"; trap 'rm -rf "$WORK"' EXIT
tar -xzf "$ARCHIVE" -C "$WORK"
KIT="$WORK/dolphin-rtcore-k"
[ -f "$KIT/VERSION" ] || { echo "$ARCHIVE holds no dolphin-rtcore-k/VERSION" >&2; exit 1; }
[ -s "$KIT/bin/rtcore-k.sh" ] || { echo "$ARCHIVE holds no dolphin-rtcore-k/bin/rtcore-k.sh" >&2; exit 1; }
[ -f "$KIT/core/dolphin" ] || { echo "$ARCHIVE holds no dolphin-rtcore-k/core/dolphin" >&2; exit 1; }
VERSION="$(tr -d '[:space:]' < "$KIT/VERSION")"

# ldd prints every shared library the binary needs, transitively, one per line.
LIBS="$KIT/runtime/lib"; mkdir -p "$LIBS"
ldd "$KIT/core/dolphin" > "$WORK/ldd.txt"
copied=0; skipped=0
while read -r line; do
  case "$line" in
    *"=>"*) lib="$(printf '%s\n' "$line" | awk '{print $3}')" ;;
    /*)     lib="$(printf '%s\n' "$line" | awk '{print $1}')" ;;
    *) continue ;;
  esac
  case "$lib" in /*) ;; *) continue ;; esac
  [ -f "$lib" ] || continue
  real="$(readlink -f "$lib")"
  name="$(basename "$lib")"
  case "$name" in
    ld-linux*|libc.so.6|libm.so.6|libmvec.so.1|libpthread.so.0|libdl.so.2|librt.so.1|libresolv.so.2|libnss_*|\
    libstdc++.so.6|libgcc_s.so.1|\
    libSDL2*|libEGL*|libGLES*|libGL.so*|libGLX*|libGLdispatch*|libgbm*|libOpenGL*)
      skipped=$((skipped + 1)); continue ;;
  esac
  cp -L "$real" "$LIBS/$name"
  copied=$((copied + 1))
done < "$WORK/ldd.txt"
[ "$copied" -gt 0 ] || { echo "ldd listed no library to ship for $KIT/core/dolphin" >&2; exit 1; }
# Dolphin links libEGL.so.1; JukaHub's shim takes that soname and forward all
# calls to the firmware's real libEGL (dlopen'd at runtime). Compile it for the
# target ABI of this native ARM64 build.
SHIM_SRC="$(cd "$(dirname "$0")" && pwd)/dolphin-egl-shim.c"
[ -s "$SHIM_SRC" ] || { echo "missing $SHIM_SRC" >&2; exit 1; }
"${CC:-cc}" -shared -fPIC -O2 -Wall -Wextra -Wl,-z,defs -Wl,-soname,libEGL.so.1 \
  -o "$LIBS/libEGL.so.1" "$SHIM_SRC" -ldl -pthread
[ -s "$LIBS/libEGL.so.1" ] || { echo "failed to build runtime/lib/libEGL.so.1" >&2; exit 1; }
# The loader looks a library up by the soname the binary links against; each
# file copied carries that name already.
(cd "$LIBS" && ls -1 | LC_ALL=C sort > ../libs.txt)
printf 'runtime libraries: %d shipped, %d left to the firmware or the private runtime\n' "$copied" "$skipped"

# Only the kit folder: the upstream archive's dolphin-rtcore-k.sh wrapper is
# EmulationStation's and is not part of what JukaHub installs.
rm -rf "$WORK/pkg"; mkdir -p "$WORK/pkg"
mv "$KIT" "$WORK/pkg/dolphin-rtcore-k"

mkdir -p "$DIST"
ASSET="$DIST/Dolphin-RtCore-K_trimui-aarch64.tar.gz"
tar --sort=name --mtime='@0' --owner=0 --group=0 --numeric-owner -C "$WORK/pkg" -cf - dolphin-rtcore-k | gzip -9n > "$ASSET"
cp "$OUT/BUILDINFO.txt" "$DIST/BUILDINFO.txt"
cp "$SOURCE" "$DIST/dolphin-rtcore-source.tar.xz"
( cd "$DIST" && sha256sum "$(basename "$ASSET")" BUILDINFO.txt dolphin-rtcore-source.tar.xz > SHA256SUMS )
echo "built: $ASSET (version $VERSION, $(du -h "$ASSET" | cut -f1))"
