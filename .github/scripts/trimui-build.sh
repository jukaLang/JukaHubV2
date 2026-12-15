#!/bin/sh
# Compile JukaHub for the TrimUI handhelds inside the community toolchain image.
#
# A TrimUI binary has to be linked against what the handheld runs: the device
# SDK sysroot (its glibc), the Linaro aarch64 gcc and SDL2 2.26.1, which the
# image pinned in .github/workflows/docker-image.yml carries. Everything else
# comes from the machine running this script: the checkout, the Go toolchain
# go.mod selects, and Go's module and build caches, mounted into the container
# at the paths they have outside it. Go's cache keys include those paths, so
# the build cache the release job restores (go-build-cache.sh) is the one this
# build reads, and the container needs no network at all.
#
#   trimui-build.sh go <out-dir> <log>   build <out-dir>/JukaHub; the output of
#                                        go build -v also goes to <log>
#   trimui-build.sh spatial <out-dir>    build the game-audio plugin
#                                        (player/spatialfx) into <out-dir>/lib
#   trimui-build.sh check <binary>       check a built binary can start on the
#                                        handhelds (no container)
#
# go and spatial need TOOLCHAIN_IMAGE, the image by digest, and docker; go also
# needs go, check needs readelf. <out-dir> must be inside the checkout, which
# is all the container sees. The container runs as the image's own user (root,
# as the release job always did) and gives what it wrote into the mounted
# folders back to the calling user before it ends; under rootless Docker that
# user owns them already. Podman is untested.
#
# The release job (docker-image.yml, build-trimui) runs the three in turn. On a
# Linux machine with Docker and Go (WSL 2 works) the same commands build the
# same binary locally, and later builds reuse the local build cache:
#
#   export TOOLCHAIN_IMAGE=<the TOOLCHAIN_IMAGE value in docker-image.yml>
#   sh .github/scripts/trimui-build.sh go JukaHub-Trimui /tmp/trimui-go-build.log
#   sh .github/scripts/trimui-build.sh check JukaHub-Trimui/JukaHub
set -eu

here=$(cd "$(dirname "$0")" && pwd)
repo=$(cd "$here/../.." && pwd)
self="$repo/.github/scripts/trimui-build.sh"

# The newest glibc a TrimUI binary may ask for: the Smart Pro has had 2.33
# since firmware 1.0.4 (docs/BUILDING.md), and a binary that needs a newer one
# does not start at all.
GLIBC_MAX=${GLIBC_MAX:-2.33}

say() { printf 'trimui-build: %s\n' "$*"; }
die() {
	printf 'trimui-build: %s\n' "$*" >&2
	exit 1
}
usage() {
	echo "usage: $0 go <out-dir> <log> | spatial <out-dir> | check <binary>" >&2
	exit 2
}

# version_le A B: A <= B for dotted version numbers.
version_le() {
	[ "$(printf '%s\n%s\n' "$1" "$2" | sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)" = "$2" ]
}

toolchain_image() {
	if ! printf '%s\n' "${TOOLCHAIN_IMAGE:-}" | grep -Eq '^[^[:space:]]+@sha256:[0-9a-f]{64}$'; then
		die "set TOOLCHAIN_IMAGE to the toolchain image by digest (the TOOLCHAIN_IMAGE value in .github/workflows/docker-image.yml)"
	fi
	command -v docker > /dev/null 2>&1 || die "docker is not installed"
	# docker run --pull never: the release job pulls the image in its own step,
	# and a local build should say what is missing instead of fetching it.
	docker image inspect "$TOOLCHAIN_IMAGE" > /dev/null 2>&1 ||
		die "the toolchain image is not here yet: docker pull $TOOLCHAIN_IMAGE"
	printf '%s\n' "$TOOLCHAIN_IMAGE"
}

# Creates <out-dir> and prints its absolute path, which must lie in the checkout.
output_dir() {
	mkdir -p "$1" || die "cannot create $1"
	dir=$(cd "$1" && pwd) || die "cannot enter $1"
	case "$dir/" in
	"$repo"/*) printf '%s\n' "$dir" ;;
	*) die "the output folder must be inside the checkout ($repo): the container sees nothing else" ;;
	esac
}

# uid:gid the container hands what it wrote back to. Under rootless Docker the
# container's root already is the calling user, and a chown to that uid inside
# would map it to some other one, so then nobody.
owner() {
	if docker info --format '{{println .SecurityOptions}}' 2> /dev/null | grep -q rootless; then
		return 0
	fi
	printf '%s:%s\n' "$(id -u)" "$(id -g)"
}

host_go() {
	image=$(toolchain_image)
	out=$(output_dir "$1")
	log=$2
	command -v go > /dev/null 2>&1 || die "go is not installed"
	# Asked inside the module, so go names the toolchain go.mod selects
	# (fetching it first if it must), not merely the first go on PATH.
	goroot=$(cd "$repo/player" && go env GOROOT)
	gomodcache=$(cd "$repo/player" && go env GOMODCACHE)
	gocache=$(cd "$repo/player" && go env GOCACHE)
	if [ -z "$goroot" ] || [ -z "$gomodcache" ] || [ -z "$gocache" ]; then
		die "go env did not name GOROOT, GOMODCACHE and GOCACHE"
	fi
	mkdir -p "$gomodcache" "$gocache" "$(dirname "$log")"
	# Every module the linux/arm64 build reads is fetched out here, because the
	# container gets no network: go list resolves the packages go build will,
	# with the same settings and tags.
	if ! (cd "$repo/player" && go mod download &&
		GOOS=linux GOARCH=arm64 CGO_ENABLED=1 go list -tags dynamic -deps . > /dev/null); then
		die "could not fetch the Go modules"
	fi
	# The Help pages (player/helpdoc.go) embed copies of docs/CONTROLS.md and
	# docs/GETTING_STARTED.md from player/helpdocs/, because go:embed cannot reach
	# ../docs: refresh them (LF) from docs/ before the build. Without docs/ the
	# committed copies are built in.
	for f in GETTING_STARTED.md CONTROLS.md; do
		[ -f "$repo/docs/$f" ] && [ -d "$repo/player/helpdocs" ] || continue
		tr -d '\r' < "$repo/docs/$f" > "$repo/player/helpdocs/$f.tmp" &&
			mv -f "$repo/player/helpdocs/$f.tmp" "$repo/player/helpdocs/$f" ||
			die "could not copy docs/$f into player/helpdocs"
	done
	hand_back=$(owner)
	status_file=$(mktemp)
	{
		rc=0
		# --init: a stop request (a cancelled job, a step timeout, Ctrl-C)
		# reaches the script inside, which ends the build; with the shell as
		# the container's first process it would be ignored.
		docker run --rm --init --pull never --network none \
			--entrypoint /bin/sh \
			-e JUKAHUB_IN_TOOLCHAIN_IMAGE=1 \
			-e HOME=/tmp/jukahub-home \
			-e GOROOT="$goroot" -e GOMODCACHE="$gomodcache" -e GOCACHE="$gocache" \
			-e GOTOOLCHAIN=local -e GOPROXY=off \
			-e BUILD_DATE="${BUILD_DATE:-$(date -u +%Y-%m-%d)}" \
			-e JUKAHUB_GOOGLE_CLIENT_ID="${JUKAHUB_GOOGLE_CLIENT_ID:-}" \
			-e JUKAHUB_GOOGLE_CLIENT_SECRET="${JUKAHUB_GOOGLE_CLIENT_SECRET:-}" \
			-e JUKAHUB_MS_CLIENT_ID="${JUKAHUB_MS_CLIENT_ID:-}" \
			-e JUKAHUB_SS_DEVID="${JUKAHUB_SS_DEVID:-}" \
			-e JUKAHUB_SS_DEVPASSWORD="${JUKAHUB_SS_DEVPASSWORD:-}" \
			-e JUKAHUB_LASTFM_API_KEY="${JUKAHUB_LASTFM_API_KEY:-}" \
			-e JUKAHUB_LASTFM_SECRET="${JUKAHUB_LASTFM_SECRET:-}" \
			-e OWNER="$hand_back" \
			-v "$repo:$repo" \
			-v "$goroot:$goroot:ro" \
			-v "$gomodcache:$gomodcache:ro" \
			-v "$gocache:$gocache" \
			-w "$repo/player" \
			"$image" "$self" go "$out" || rc=$?
		echo "$rc" > "$status_file"
	} 2>&1 | tee "$log"
	rc=$(cat "$status_file")
	rm -f "$status_file"
	return "${rc:-1}"
}

host_spatial() {
	image=$(toolchain_image)
	out=$(output_dir "$1")
	hand_back=$(owner)
	docker run --rm --init --pull never --network none \
		--entrypoint /bin/sh \
		-e JUKAHUB_IN_TOOLCHAIN_IMAGE=1 \
		-e HOME=/tmp/jukahub-home \
		-e OWNER="$hand_back" \
		-v "$repo:$repo" \
		-w "$repo" \
		"$image" "$self" spatial "$out"
}

# What a TrimUI binary must be to start on the handheld: an AArch64 program for
# the standard glibc loader, linking SDL2 from the firmware, and asking for no
# glibc newer than the firmware's. A wrong compiler or sysroot fails here
# instead of on someone's handheld.
check() {
	bin=$1
	[ -f "$bin" ] || die "there is no binary at $bin"
	command -v readelf > /dev/null 2>&1 || die "readelf is not installed (binutils)"
	machine=$(readelf -h "$bin" 2> /dev/null | sed -n 's/^[[:space:]]*Machine:[[:space:]]*//p')
	case "$machine" in
	*AArch64*) ;;
	*) die "$bin is built for '${machine:-something that is not ELF}', not AArch64" ;;
	esac
	interp=$(readelf -l "$bin" | sed -n 's/.*Requesting program interpreter: \(.*\)\]$/\1/p')
	if [ "$interp" != /lib/ld-linux-aarch64.so.1 ]; then
		die "$bin asks for the loader '${interp:-none}', not /lib/ld-linux-aarch64.so.1"
	fi
	needed=$(readelf -d "$bin" | sed -n 's/.*(NEEDED).*\[\(.*\)\]$/\1/p' | tr '\n' ' ' | sed 's/ $//')
	case "$needed" in
	*libSDL2*) ;;
	*) die "$bin does not link SDL2 from the firmware (it needs: ${needed:-nothing})" ;;
	esac
	max=$(readelf -V "$bin" | grep -o 'GLIBC_[0-9][0-9.]*' | sed 's/^GLIBC_//' |
		sort -t. -k1,1n -k2,2n -k3,3n | tail -n 1)
	[ -n "$max" ] || die "$bin names no glibc symbol version; it is not linked against glibc"
	if ! version_le "$max" "$GLIBC_MAX"; then
		die "$bin needs GLIBC_$max, newer than the handhelds' GLIBC_$GLIBC_MAX: it would not start there"
	fi
	size=$(($(wc -c < "$bin") / 1048576))
	say "$bin: AArch64, $interp, glibc up to $max (limit $GLIBC_MAX), $size MiB"
	say "needs: $needed"
	# jukaboot beside it must be a static AArch64 program: build_image.py
	# would leave it out (and boot the card with the shell init) otherwise.
	boot="$(dirname "$bin")/jukaboot"
	if [ -f "$boot" ]; then
		case "$(readelf -h "$boot" 2> /dev/null | sed -n 's/^[[:space:]]*Machine:[[:space:]]*//p')" in
		*AArch64*) ;;
		*) die "$boot is not an AArch64 program" ;;
		esac
		if readelf -l "$boot" | grep -q 'Requesting program interpreter'; then
			die "$boot asks for a program interpreter: it must be built with CGO_ENABLED=0"
		fi
		if readelf -l "$boot" | grep -q '^[[:space:]]*DYNAMIC[[:space:]]'; then
			die "$boot has a dynamic section: it must be built with CGO_ENABLED=0 -buildmode=exe"
		fi
		say "$boot: static AArch64, $(($(wc -c < "$boot") / 1024)) KiB"
	fi
	if [ -n "${GITHUB_STEP_SUMMARY:-}" ]; then
		printf -- '- binary: %s MiB, glibc up to %s (limit %s), needs %s\n' \
			"$size" "$max" "$GLIBC_MAX" "$needed" >> "$GITHUB_STEP_SUMMARY"
	fi
}

# --- inside the image -------------------------------------------------------

toolchain_env() {
	# The image's own SYSROOT when it sets one, which is what the release build
	# has always used; the SDK's path otherwise, as package-sdcard.sh does.
	SYSROOT=${SYSROOT:-/usr/local/aarch64-linux-gnu-7.5.0-linaro/sysroot}
	export SYSROOT
	export CC="aarch64-linux-gnu-gcc --sysroot=$SYSROOT"
	export CXX="aarch64-linux-gnu-g++ --sysroot=$SYSROOT"
	say "SYSROOT: $SYSROOT"
	say "CC: $CC ($(command -v aarch64-linux-gnu-gcc || echo 'not on PATH'))"
	say "gcc: $(aarch64-linux-gnu-gcc --version 2> /dev/null | sed -n 1p)"
}

# Runs "$@" in the background and waits for it: a shell waiting on a command in
# the foreground runs its traps only once that command ends, so a stop request
# would wait for the whole build. This way the trap stops the work at once and
# the EXIT trap still hands the files back.
run_stoppable() {
	"$@" &
	child=$!
	trap 'kill "$child" 2> /dev/null; wait "$child" 2> /dev/null; exit 130' INT HUP
	trap 'kill "$child" 2> /dev/null; wait "$child" 2> /dev/null; exit 143' TERM
	wait "$child"
}

inside_go() {
	out=$1
	export PATH="$GOROOT/bin:$PATH"
	export CGO_ENABLED=1 GOOS=linux GOARCH=arm64
	# The Smart Pro's Allwinner A133 is four Cortex-A53 cores: pin the Go code
	# to the ARMv8.0 baseline (no LSE atomics, no newer extensions).
	export GOARM64=v8.0
	export CGO_CFLAGS="-I$SYSROOT/usr/include -I/usr/aarch64-linux-gnu/include -I/usr/aarch64-linux-gnu/include/SDL2 -I/usr/include/SDL2 -D_REENTRANT"
	export CGO_LDFLAGS="-L$SYSROOT/usr/lib -L/usr/lib/aarch64-linux-gnu -lSDL2_image -lSDL2_ttf -lSDL2 -ldl -lpthread -lm"
	# Kept from the job this replaces, which made both links before every
	# build: the sysroot's libpthread at the absolute paths its linker script
	# names. --sysroot already resolves those, so a failure here is harmless.
	ln -sf "$SYSROOT/lib/libpthread.so.0" /usr/lib/libpthread.so.0 2> /dev/null || true
	ln -sf "$SYSROOT/usr/lib/libpthread_nonshared.a" /usr/lib/libpthread_nonshared.a 2> /dev/null || true
	say "$(go version)"
	say "pkg-config sdl2: $(pkg-config --cflags --libs sdl2 2>&1 || true)"
	# -v names every package actually compiled (cached ones are not printed),
	# which is how go-build-cache.sh save tells a player-only build from one
	# that recompiled a dependency. -s -w drop the symbol table and DWARF: less
	# for the linker to write and a smaller download, while a panic still
	# prints function names and lines. -buildvcs=false: nothing reads the VCS
	# stamp, and git in the image would refuse a checkout owned by another
	# user. go-sdl2 links SDL dynamically unless built with -tags static;
	# "dynamic" names that default and selects nothing.
	# Google Drive sign-in (docs/CLOUD_SYNC.md): the OAuth client is stamped
	# in only when the job has one (repository secrets).
	google=
	if [ -n "${JUKAHUB_GOOGLE_CLIENT_ID:-}" ]; then
		google=" -X main.googleOAuthClientID=$JUKAHUB_GOOGLE_CLIENT_ID -X main.googleOAuthClientSecret=${JUKAHUB_GOOGLE_CLIENT_SECRET:-}"
	fi
	# Outlook sign-in for Mail (docs/EMAIL_CALENDAR.md), the same way.
	if [ -n "${JUKAHUB_MS_CLIENT_ID:-}" ]; then
		google="$google -X main.microsoftOAuthClientID=$JUKAHUB_MS_CLIENT_ID"
	fi
	# ScreenScraper box art (docs/BOX_ART.md), the same way.
	if [ -n "${JUKAHUB_SS_DEVID:-}" ]; then
		google="$google -X main.screenScraperDevID=$JUKAHUB_SS_DEVID -X main.screenScraperDevPassword=${JUKAHUB_SS_DEVPASSWORD:-}"
	fi
	# Last.fm scrobbling (docs/MUSIC_SERVERS.md), the same way.
	if [ -n "${JUKAHUB_LASTFM_API_KEY:-}" ]; then
		google="$google -X main.lastfmAPIKey=$JUKAHUB_LASTFM_API_KEY -X main.lastfmAPISecret=${JUKAHUB_LASTFM_SECRET:-}"
	fi
	# Link through the image's aarch64 gcc (GNU ld), not Go's internal linker:
	# the Cortex-A53 in the Smart Pro has ARM erratum 843419 (an ADRP near the
	# end of a 4K page can make a load or store use a wrong address). GNU ld
	# fixes every affected sequence with --fix-cortex-a53-843419, and fixes the
	# 835769 multiply-accumulate erratum as well; Go's internal linker (used by
	# default, also with cgo) has no such workaround (golang/go#78577).
	run_stoppable go build -v -buildvcs=false -tags dynamic \
		-ldflags "-s -w -linkmode=external -extldflags=-Wl,--fix-cortex-a53-843419,--fix-cortex-a53-835769 -X main.buildDate=$BUILD_DATE$google" \
		-o "$out/JukaHub" .
	# jukaboot (player/cmd/jukaboot): JukaHub OS's own process 1 on the Smart
	# Pro image, which os/smartpro/build_image.py takes from the package. Pure
	# Go and static (no cgo, no loader): the kernel starts it before anything
	# else is there. -v for go-build-cache.sh, as above.
	run_stoppable env CGO_ENABLED=0 go build -v -buildvcs=false -trimpath -buildmode=exe \
		-ldflags "-s -w" -o "$out/jukaboot" ./cmd/jukaboot
}

inside_spatial() {
	out=$1
	export CROSS=aarch64-linux-gnu- OUT="$out/lib"
	run_stoppable sh "$repo/player/spatialfx/build.sh"
}

inside() {
	mode=$1
	out=$2
	mkdir -p "$HOME"
	# OWNER is uid:gid of whoever started the container, or empty when nothing
	# needs handing back (see owner()).
	case "$mode" in
	go) trap '[ -z "${OWNER:-}" ] || chown -R "$OWNER" "$GOCACHE" "$out/JukaHub" "$out/jukaboot" 2> /dev/null || true' EXIT ;;
	spatial) trap '[ -z "${OWNER:-}" ] || chown -R "$OWNER" "$out/lib" 2> /dev/null || true' EXIT ;;
	esac
	toolchain_env
	"inside_$mode" "$out"
}

if [ "${JUKAHUB_IN_TOOLCHAIN_IMAGE:-}" = 1 ]; then
	case "${1:-}:$#" in
	go:2 | spatial:2) inside "$1" "$2" ;;
	*) usage ;;
	esac
	exit 0
fi

case "${1:-}:$#" in
go:3) host_go "$2" "$3" ;;
spatial:2) host_spatial "$2" ;;
check:2) check "$2" ;;
*) usage ;;
esac
