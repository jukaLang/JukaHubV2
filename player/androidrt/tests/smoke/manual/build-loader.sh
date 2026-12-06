#!/bin/sh
# sh manual/build-loader.sh — rebuilds tmp/loader from run-smoke.sh's source list.
set -e
HERE=$(cd "$(dirname "$0")/.." && pwd)
SRC="$HERE/../../src"
eval "$(sed -n '/^RUNTIME_SRCS=/,/^LOADER=/p' "$HERE/run-smoke.sh" | sed '$d')"
mkdir -p "$HERE/tmp"
cc -O1 -g -std=gnu11 -w -fvisibility=hidden -I"$SRC" $RUNTIME_SRCS -o "$HERE/tmp/loader" \
    -pthread -ldl -lm -Wl,--export-dynamic
echo "built tmp/loader"
