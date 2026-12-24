package main

// azahar_handheld.go — Nintendo 3DS games in Azahar's libretro core on a
// TrimUI handheld.
//
// Azahar is the Citra fork (github.com/azahar-emu/azahar) whose libretro core
// builds for aarch64 with -DENABLE_LIBRETRO=ON. JukaHub compiles it for these
// handhelds in player/native/build-cores.sh and the cores-aarch64 release
// carries azahar_libretro.so beside the other cores, but it is not installed
// by the app: a 3DS needs more than these chips have (the Smart Pro's A133P
// has four A53s and 1 GB of RAM; the core's own documentation asks for 2 GB and
// a Vulkan GPU), so only the lightest games reach playable speed, and the
// build is the player's to install and remove by hand. Pocket Native builds
// (pocketnative.go) remain the way a 3DS game runs well here.
//
// What this file does is make an installed core play the shelf's games, and
// nothing when it is not there:
//
//   - azaharPlaysHere is the gate emuDesktopSystemFor asks: with the core on
//     the card the "Nintendo 3DS" shelf is not a desktop-only console any
//     more, so its games are listed and started through RetroArch like any
//     other core's;
//   - systemLauncherAliases gets the core's own name for the 3DS shelf
//     (game_library.go), so findGameLaunchersFor answers "azahar" for a 3DS
//     game instead of finding nothing;
//   - emuSpeedTableFor has the core's trades (emuspeed.go): the recompiler
//     switches — CPU JIT, shader JIT and hardware shaders at "enabled",
//     written over whatever the options file holds at every level that
//     changes anything, because the interpreter is not a slow 3DS but a
//     stopped one — and, at Fastest, the CPU clock at 75%, the shader unit's
//     accurate multiply off and textures sampled nearest; written for one
//     launch and put back when RetroArch exits;
//   - pocketNativeLauncherHint says how to add the core when a 3DS game has no
//     launcher (pocketnative.go).
//
// The lookup is cached for azaharCoreTTL: a shelf of 3DS games asks the gate
// once per game, and coreActiveBinary reads the cores folder every call.

import (
	"strings"
	"sync"
	"time"
)

const (
	// azaharCoreName is the libretro core as its file is named
	// (azahar_libretro.so), the stem every lookup normalises to.
	azaharCoreName = "azahar"
	// azaharCoreFile is that file.
	azaharCoreFile = azaharCoreName + "_libretro.so"
	// azaharCoreTTL is how long a lookup's answer is reused: long enough that
	// one library scan reads the folder once, short enough that a core copied
	// onto the card appears without restarting JukaHub.
	azaharCoreTTL = 2 * time.Second
)

// azaharCoreCache is the last lookup: the core's path ("" when there is
// none), when it was taken, and whether it has been taken at all.
var azaharCoreCache struct {
	mu    sync.Mutex
	path  string
	at    time.Time
	valid bool
}

// azaharCorePath is the Azahar libretro core installed here, "" when there is
// none. Cheap after the first call: the answer is reused for azaharCoreTTL.
func azaharCorePath() string {
	azaharCoreCache.mu.Lock()
	defer azaharCoreCache.mu.Unlock()
	if azaharCoreCache.valid && time.Since(azaharCoreCache.at) < azaharCoreTTL {
		return azaharCoreCache.path
	}
	path := coreActiveBinary(azaharCoreName, retroArchCoreDirs())
	azaharCoreCache.path, azaharCoreCache.at, azaharCoreCache.valid = path, time.Now(), true
	return path
}

// azaharForgetCoreCache drops the cached lookup, so the next ask reads the
// cores folder again. Called after JukaHub writes or removes a core; tests use
// it to point the gate at their own install.
func azaharForgetCoreCache() {
	azaharCoreCache.mu.Lock()
	azaharCoreCache.valid = false
	azaharCoreCache.path = ""
	azaharCoreCache.mu.Unlock()
}

// azaharIsSystem reports whether system is the Nintendo 3DS shelf. The
// library names it "Nintendo 3DS" (emu3DSSystem); "3DS" is the shorthand the
// compatibility table uses for it.
func azaharIsSystem(system string) bool {
	system = strings.TrimSpace(system)
	canonical := canonicalCompatSystem(system)
	for _, name := range []string{emu3DSSystem, "Nintendo 3DS", "3DS"} {
		if strings.EqualFold(system, name) || strings.EqualFold(canonical, name) {
			return true
		}
	}
	return false
}

// azaharPlaysHere reports whether this machine can start a 3DS game in the
// Azahar core: it is, when the core is on the card. JukaHub does not install
// it (a 3DS needs more than these chips have), so the gate is the player's own
// build being there. On a Windows PC the library keeps its Azahar standalone
// route (emu_azahar.go); a RetroArch core there plays the games too, and the
// core's own entry is what starts them.
func azaharPlaysHere() bool {
	// On a TrimUI handheld the 3DS route is Pocket Native, not Azahar: the
	// core is not offered or installed there, so the shelf is never playable
	// through it (coretrimui.go refuses the core on TrimUI).
	if IsTrimuiDevice() {
		return false
	}
	return azaharCorePath() != ""
}

// azaharPlaysSystemHere reports whether system is the 3DS and this machine
// plays it in the Azahar core now.
func azaharPlaysSystemHere(system string) bool {
	return azaharIsSystem(system) && azaharPlaysHere()
}

// azaharInstallHint is how a player adds the core: the cores-aarch64 release
// carries it, and RetroArch reads the cores folder. The core asks for 2 GB of
// RAM and a Vulkan driver, so the sentence says what to expect.
func azaharInstallHint() string {
	return "Azahar's libretro core is the one 3DS emulator that can run on this chip: Emulators → Nintendo 3DS → Install " +
		"puts " + azaharCoreFile + " on the card (or copy it from " + coreFixReleaseBase + " cores-aarch64), " +
		"and light 3DS games start from this shelf — experimental: it expects 2 GB of RAM and a Vulkan driver, " +
		"and the Smart Pro has 1 GB"
}
