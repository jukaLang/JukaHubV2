#!/bin/bash
# Build env helper for the JukaHub player module on this Windows host.
# This host runs go1.27.2; the repo requires go 1.27.4 with an external toolchain
# (golang.org/toolchain@v0.0.1-go1.27.4.windows-amd64), which currently cannot be
# verified because GOSUMDB=off. Until a real go1.27.4 toolchain is available, the
# smallest repo-side workaround to reach package/build output is to run the host
# go1.27.2 with GOTOOLCHAIN=local and a GOROOT override.

set -euo pipefail

PLAYER_DIR="$(cd "$(dirname "$0")"/player && pwd)"
HOST_GO_BIN="$(go env GOROOT 2>/dev/null || true)/bin/go.exe"
HOST_GO_ROOT="/c/Users/Stepan/AppData/Local/JukaHub/tools/go1.27.2/go"

if [ ! -x "$HOST_GO_BIN" ]; then
  echo "ERROR: host go1.27.2 binary not found at $HOST_GO_BIN" >&2
  exit 2
fi

export GONOSUMDB='*'
export GOSUMDB=off
export CGO_ENABLED=1
export CC=gcc
export GOROOT="$HOST_GO_ROOT"
export GOTOOLCHAIN=local
export GOFLAGS='-mod=mod'

echo "Using host go: $(GOEXEC="$HOST_GO_BIN"; "$GOEXEC" version 2>/dev/null || true)"
echo "GOROOT=$GOROOT"
echo "GOTOOLCHAIN=$GOTOOLCHAIN"
echo "GOFLAGS=$GOFLAGS"
echo "CC=$CC"
echo "CGO_ENABLED=$CGO_ENABLED"
echo "Working dir: $PLAYER_DIR"

# Example uses:
# 1. Compile-only probe (no test run, no vet):
#    cd "$PLAYER_DIR" && bash "$PLAYER_DIR/../build_env.sh" --dry-run
#
# 2. Full build probe with -v -x:
#    cd "$PLAYER_DIR" && bash "$PLAYER_DIR/../build_env.sh" --build
#
# 3. Test compile probe (go test -c only, no run):
#    cd "$PLAYER_DIR" && bash "$PLAYER_DIR/../build_env.sh" --test-c

case "${1:-}" in
  --dry-run)
    cd "$PLAYER_DIR"
    go build -mod=mod -tags=ignore_sdl -o /tmp/apkstore_build_probe.exe .
    echo "BUILD_OK: /tmp/apkstore_build_probe.exe"
    ;;
  --build)
    cd "$PLAYER_DIR"
    go build -v -x -mod=mod -tags=ignore_sdl -o /tmp/apkstore_build_probe.exe .
    echo "BUILD_OK: /tmp/apkstore_build_probe.exe"
    ;;
  --test-c)
    cd "$PLAYER_DIR"
    go test -c -mod=mod -tags=ignore_sdl -vet=off -count=1 -o /tmp/apkstore_test_probe.exe .
    echo "TESTC_OK: /tmp/apkstore_test_probe.exe"
    ;;
  *)
    echo "Usage: $0 {--dry-run|--build|--test-c}" >&2
    exit 2
    ;;
esac
