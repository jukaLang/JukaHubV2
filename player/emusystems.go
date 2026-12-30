package main

// emusystems.go — what each emulator, core and Roms/ folder is for.
//
// Three small tables the Emulators page and the Core builds page share:
//
//   - emuCoreSystems maps a libretro core to the system it runs and the family
//     the Core builds page filters by ("mupen64plus_next" is Nintendo 64, a
//     Nintendo core), so a list of file names reads as a list of consoles.
//   - emuDesktopSystems are the consoles a handheld of this class cannot
//     emulate: the Windows emulator that plays each one (Roms/XBOX360 → Xenia
//     Canary), and the honest reason the handheld cannot, so a Roms/PS3 folder
//     on the Smart Pro says "Not supported" instead of offering an install that
//     could never work. The original Xbox is the exception on the Smart Pro,
//     which plays it through the experimental hakuX port (hakux.go); its tile
//     is built there.
//   - emuGlyphFor turns a catalog entry into one of the shared emu-* icons by
//     asking ICONS' iconEmuGlyphFor, with the core's system as a second guess.

import "strings"

// emuCoreSystem is one row of the core table.
type emuCoreSystem struct {
	prefix string
	system string
	family string
}

// The families the Core builds page can filter by, in chip order.
const (
	emuFamilyNintendo    = "Nintendo"
	emuFamilyPlayStation = "PlayStation"
	emuFamilySega        = "Sega"
	emuFamilyArcade      = "Arcade"
	emuFamilyOther       = "Other"
)

// emuFamilies is the chip order of the families.
var emuFamilies = []string{emuFamilyNintendo, emuFamilyPlayStation, emuFamilySega, emuFamilyArcade, emuFamilyOther}

// emuCoreSystems maps core name prefixes to systems. Longer prefixes that share
// a start with a shorter one come first ("mesen-s" before "mesen").
var emuCoreSystems = []emuCoreSystem{
	{"pcsx_rearmed", "PlayStation", emuFamilyPlayStation},
	{"swanstation", "PlayStation", emuFamilyPlayStation},
	{"duckstation", "PlayStation", emuFamilyPlayStation},
	{"beetle_psx", "PlayStation", emuFamilyPlayStation},
	{"mednafen_psx", "PlayStation", emuFamilyPlayStation},
	{"ppsspp", "PlayStation Portable", emuFamilyPlayStation},
	{"pcsx2", "PlayStation 2", emuFamilyPlayStation},
	{"lrps2", "PlayStation 2", emuFamilyPlayStation},
	{"armsx2", "PlayStation 2", emuFamilyPlayStation},
	{"play", "PlayStation 2", emuFamilyPlayStation},
	{"mupen64plus", "Nintendo 64", emuFamilyNintendo},
	{"parallel_n64", "Nintendo 64", emuFamilyNintendo},
	{"mesen-s", "SNES", emuFamilyNintendo},
	{"snes9x", "SNES", emuFamilyNintendo},
	{"bsnes", "SNES", emuFamilyNintendo},
	{"beetle_supafaust", "SNES", emuFamilyNintendo},
	{"fceumm", "NES", emuFamilyNintendo},
	{"nestopia", "NES", emuFamilyNintendo},
	{"quicknes", "NES", emuFamilyNintendo},
	{"mesen", "NES", emuFamilyNintendo},
	{"gambatte", "Game Boy", emuFamilyNintendo},
	{"sameboy", "Game Boy", emuFamilyNintendo},
	{"gearboy", "Game Boy", emuFamilyNintendo},
	{"tgbdual", "Game Boy", emuFamilyNintendo},
	{"mgba", "Game Boy Advance", emuFamilyNintendo},
	{"gpsp", "Game Boy Advance", emuFamilyNintendo},
	{"vba_next", "Game Boy Advance", emuFamilyNintendo},
	{"vbam", "Game Boy Advance", emuFamilyNintendo},
	{"meteor", "Game Boy Advance", emuFamilyNintendo},
	{"melonds", "Nintendo DS", emuFamilyNintendo},
	{"desmume", "Nintendo DS", emuFamilyNintendo},
	{"azahar", "Nintendo 3DS", emuFamilyNintendo},
	{"citra", "Nintendo 3DS", emuFamilyNintendo},
	{"dolphin", "GameCube", emuFamilyNintendo},
	{"pokemini", "Pokémon Mini", emuFamilyNintendo},
	{"beetle_vb", "Virtual Boy", emuFamilyNintendo},
	{"mednafen_vb", "Virtual Boy", emuFamilyNintendo},
	{"genesis_plus_gx", "Genesis", emuFamilySega},
	{"picodrive", "Genesis", emuFamilySega},
	{"blastem", "Genesis", emuFamilySega},
	{"smsplus", "Master System", emuFamilySega},
	{"gearsystem", "Master System", emuFamilySega},
	{"flycast", "Dreamcast", emuFamilySega},
	{"reicast", "Dreamcast", emuFamilySega},
	{"beetle_saturn", "Saturn", emuFamilySega},
	{"mednafen_saturn", "Saturn", emuFamilySega},
	{"yabasanshiro", "Saturn", emuFamilySega},
	{"yabause", "Saturn", emuFamilySega},
	{"kronos", "Saturn", emuFamilySega},
	{"mame", "Arcade", emuFamilyArcade},
	{"fbneo", "Arcade", emuFamilyArcade},
	{"fbalpha", "Arcade", emuFamilyArcade},
	{"fb_alpha", "Arcade", emuFamilyArcade},
	{"neocd", "Neo Geo CD", emuFamilyArcade},
	{"beetle_pce", "PC Engine", emuFamilyOther},
	{"mednafen_pce", "PC Engine", emuFamilyOther},
	{"beetle_ngp", "Neo Geo Pocket", emuFamilyOther},
	{"mednafen_ngp", "Neo Geo Pocket", emuFamilyOther},
	{"race", "Neo Geo Pocket", emuFamilyOther},
	{"beetle_wswan", "WonderSwan", emuFamilyOther},
	{"mednafen_wswan", "WonderSwan", emuFamilyOther},
	{"stella", "Atari 2600", emuFamilyOther},
	{"a5200", "Atari 5200", emuFamilyOther},
	{"atari800", "Atari 8-bit", emuFamilyOther},
	{"prosystem", "Atari 7800", emuFamilyOther},
	{"handy", "Atari Lynx", emuFamilyOther},
	{"beetle_lynx", "Atari Lynx", emuFamilyOther},
	{"mednafen_lynx", "Atari Lynx", emuFamilyOther},
	{"virtualjaguar", "Atari Jaguar", emuFamilyOther},
	{"dosbox", "DOS", emuFamilyOther},
	{"scummvm", "ScummVM", emuFamilyOther},
	{"tic80", "TIC-80", emuFamilyOther},
	{"easyrpg", "EasyRPG", emuFamilyOther},
	{"vecx", "Vectrex", emuFamilyOther},
	{"fuse", "ZX Spectrum", emuFamilyOther},
	{"vice", "Commodore 64", emuFamilyOther},
	{"puae", "Amiga", emuFamilyOther},
	{"bluemsx", "MSX", emuFamilyOther},
	{"fmsx", "MSX", emuFamilyOther},
	{"freej2me_plus", "J2ME", emuFamilyOther},
	{"freej2me", "J2ME", emuFamilyOther},
	{"wasm4", "WASM-4", emuFamilyOther},
}

// emuCoreInfo returns the system and family a core runs, or "" for a core the
// table does not know.
func emuCoreInfo(core string) (system, family string) {
	core = normalizeCoreName(core)
	if core == "" {
		return "", ""
	}
	for _, row := range emuCoreSystems {
		// "play" is the Play! PlayStation 2 core, not every core whose name
		// happens to start with those four letters.
		if row.prefix == "play" {
			if core == "play" {
				return row.system, row.family
			}
			continue
		}
		if strings.HasPrefix(core, row.prefix) {
			return row.system, row.family
		}
	}
	return "", ""
}

// emuCoreFamily is the filter family of a core, Other when unknown.
func emuCoreFamily(core string) string {
	if _, family := emuCoreInfo(core); family != "" {
		return family
	}
	return emuFamilyOther
}

// emuDesktopSystem is a console only a desktop-class machine runs.
type emuDesktopSystem struct {
	System string
	// Folders are the Roms/ folder names it is found under, lower-case.
	Folders []string
	// Emulator is the winEmuCatalog name that plays it on Windows ("" when the
	// catalog has none).
	Emulator string
	// Reason is why the handheld cannot run it, said plainly.
	Reason string
}

// emuDesktopSystems are the consoles the Smart Pro's A133P (four Cortex-A53
// cores and a PowerVR GE8300) cannot emulate at any speed worth calling
// playable. Each reason names what it does need instead of pretending.
//
// The Xbox row stays for its folders and its Windows emulator (Roms/XBOX →
// xemu), but the handheld never shows its reason: the Xbox tile there comes
// from hakuxXboxEntry, which offers the hakuX port on the Smart Pro and says
// per model why another handheld has none.
//
// GameCube and Wii rows count only while the handheld does not play them
// (emuDesktopSystemFor): the Smart Pro S does by default, in RetroArch's
// Dolphin core, and an A133P model does when its player asks to try
// (dolphin.go). The PlayStation 2 row likewise counts only where PS2 is off:
// every TrimUI model plays it in RetroArch's ARMSX2 core by default (ps2.go).
var emuDesktopSystems = []emuDesktopSystem{
	{
		System:   "Xbox",
		Folders:  []string{"xbox", "xbox1", "ogxbox", "microsoft xbox", "microsoft - xbox"},
		Emulator: "xemu",
		Reason:   "Original Xbox games run through xemu on a PC, or the experimental hakuX port on the TrimUI Smart Pro.",
	},
	{
		System:   "PlayStation 2",
		Folders:  []string{"ps2", "playstation 2", "playstation2", "sony - playstation 2"},
		Emulator: "PCSX2",
		Reason:   "On a TrimUI handheld PS2 games play in RetroArch's ARMSX2 core while Settings → Emulation → PlayStation 2 is on (light games at full speed); elsewhere PCSX2 on a PC plays them.",
	},
	{
		System:   "PlayStation 3",
		Folders:  []string{"ps3", "playstation 3", "playstation3", "sony - playstation 3"},
		Emulator: "RPCS3",
		Reason:   "RPCS3 needs a desktop-class x86-64 CPU and GPU; nothing in a handheld of this class can run it.",
	},
	{
		System:   "Wii U",
		Folders:  []string{"wiiu", "wii u", "nintendo - wii u"},
		Emulator: "Cemu",
		Reason:   "Cemu needs a desktop-class CPU and GPU; the TrimUI chips (A133P, A523) are far too slow for Wii U games.",
	},
	{
		System:   "PS Vita",
		Folders:  []string{"psvita", "vita", "psv", "playstation vita", "sony - playstation vita"},
		Emulator: "Vita3K",
		Reason:   "Vita3K needs a desktop-class CPU and a Vulkan GPU; the TrimUI GPUs can't run it.",
	},
	{
		System:   "GameCube",
		Folders:  []string{"gc", "gamecube", "ngc", "nintendo - gamecube"},
		Emulator: "Dolphin",
		Reason:   "On the A133P (Smart Pro, Brick, Brick Pro) most GameCube games run at half speed or less; the Smart Pro S plays the lighter ones. Settings → Emulation → GameCube & Wii turns them on.",
	},
	{
		System:   "Wii",
		Folders:  []string{"wii", "nintendo - wii"},
		Emulator: "Dolphin",
		Reason:   "Wii games are heavier than GameCube ones: on the A133P (Smart Pro, Brick, Brick Pro) they do not reach playable speed, and on the Smart Pro S only a few do. Settings → Emulation → GameCube & Wii turns them on.",
	},
	{
		System:  "Switch",
		Folders: []string{"switch", "nsw", "nintendo switch", "nintendo - switch"},
		Reason:  "Switch emulation needs a desktop-class CPU and GPU, far beyond the A133P.",
	},
	{
		System:   "Xbox 360",
		Folders:  []string{"xbox360", "x360", "xbox 360", "microsoft - xbox 360"},
		Emulator: emuXeniaName,
		Reason:   "Xbox 360 games run in Xenia Canary on a Windows PC: it needs a 64-bit x86 CPU with AVX and a Direct3D 12 or Vulkan GPU, far beyond the A133P.",
	},
	{
		System:   "Nintendo 3DS",
		Folders:  []string{"3ds", "n3ds", "nintendo 3ds", "nintendo - nintendo 3ds"},
		Emulator: "Azahar",
		// The handheld half is the core, not a setup JukaHub installs
		// (azahar_handheld.go): with azahar_libretro.so on the card this entry
		// is not reached at all (azaharPlaysSystemHere), and without it this
		// says how to add the core beside the Pocket Native route.
		Reason: azaharInstallHint() + ". Without it the console's games play on the handheld as Pocket Native builds " +
			"(pocketnative.go): its kit on a PC rebuilds your own game dump into a program for this chip, and the games start from Ports.",
	},
}

// emuDesktopSystemFor finds the desktop-only console a Roms/ folder or system
// name belongs to. GameCube, Wii and PlayStation 2 are not desktop-only on a
// handheld that plays them now (dolphinPlaysSystemHere, ps2PlaysSystemHere),
// and neither is the 3DS with Azahar's libretro core on the card
// (azaharPlaysSystemHere, azahar_handheld.go).
func emuDesktopSystemFor(name string) (emuDesktopSystem, bool) {
	key := strings.ToLower(strings.TrimSpace(name))
	if key == "" {
		return emuDesktopSystem{}, false
	}
	for _, sys := range emuDesktopSystems {
		match := strings.EqualFold(sys.System, key)
		for _, folder := range sys.Folders {
			if folder == key {
				match = true
			}
		}
		if !match {
			continue
		}
		if dolphinPlaysSystemHere(sys.System) || ps2PlaysSystemHere(sys.System) || azaharPlaysSystemHere(sys.System) {
			return emuDesktopSystem{}, false
		}
		// On a TrimUI handheld the 3DS route is Pocket Native, not Azahar, so
		// the desktop 3DS entry (and its "install Azahar" tile) does not apply.
		if IsTrimuiDevice() && azaharIsSystem(sys.System) {
			return emuDesktopSystem{}, false
		}
		return sys, true
	}
	return emuDesktopSystem{}, false
}

// emuXboxEntryName is the Xbox tile the handheld always lists (hakuxpage.go),
// and the Games Library's name for the console.
const emuXboxEntryName = "Xbox"

// emuXeniaName is the Windows emulator for the Xbox 360: Xenia Canary, the
// maintained build of Xenia. It names its catalog entry, its install rules
// (emuwininstall.go) and the folder it is installed into.
const emuXeniaName = "Xenia Canary"

// emuLibraryLauncherHint is the Games Library's answer for a game whose
// console has no launcher yet, instead of a bare "no launcher": for the Xbox,
// how this device plays it (hakuX on the Smart Pro, xemu on Windows); for a
// console only a desktop runs, the Windows emulator JukaHub installs for it,
// or on a handheld the reason it cannot run there. "" for any other console.
// (For the Xbox on a handheld, hakuxInstallForGame answers most starts through
// chooseGameLauncher: it installs hakuX and starts the game, says why this
// model has none, or — at a start nobody pressed for, the resume at power-on —
// shows this hint. It leaves the caller's own message when an Xbox launcher
// folder is on the card but the catalog offered nothing for the game. This is
// also the answer of the other ways in.)
func emuLibraryLauncherHint(system string) string {
	if strings.EqualFold(strings.TrimSpace(system), emuXboxEntryName) {
		return xboxLibraryLauncherHintFor(hakuxDevice())
	}
	if strings.EqualFold(strings.TrimSpace(system), godotSystemName) {
		return godotLauncherHint() // the Godot port's install (godot.go)
	}
	if hint := extraSystemLauncherHint(system); hint != "" {
		return hint // NAOMI, DSi, OpenBOR, CoCo (extra_systems.go)
	}
	if hint := ps2LauncherHint(system); hint != "" {
		return hint // ARMSX2's setup on the first start (ps2.go)
	}
	if hint := pocketNativeLauncherHint(system); hint != "" {
		return hint // a 3DS game on the card: Pocket Native builds (pocketnative.go)
	}
	sys, ok := emuDesktopSystemFor(system)
	if !ok {
		return ""
	}
	if !IsWindows() {
		return sys.System + " is not supported here — " + sys.Reason
	}
	if sys.Emulator == "" {
		return sys.System + " has no emulator JukaHub can set up yet"
	}
	if spec, ok := emuWinSpecFor(sys.Emulator); ok && !spec.installable() {
		return "Get " + sys.Emulator + " from " + spec.Site + ", then rescan the library"
	}
	return "Install " + sys.Emulator + ": Emulators → " + sys.Emulator + " → X"
}

// emuGlyphFor picks the shared vector icon for a catalog entry: ICONS'
// iconEmuGlyphFor on the entry's name, then on the system its core runs, and
// the generic emulator icon when neither is known.
func emuGlyphFor(name, core string) string {
	known := func(glyph string) bool {
		glyph = strings.TrimSpace(glyph)
		return glyph != "" && glyph != "emu-generic"
	}
	if glyph := iconEmuGlyphFor(name); known(glyph) {
		return glyph
	}
	if core = normalizeCoreName(core); core != "" {
		if system, _ := emuCoreInfo(core); system != "" {
			if glyph := iconEmuGlyphFor(system); known(glyph) {
				return glyph
			}
		}
		if glyph := iconEmuGlyphFor(core); known(glyph) {
			return glyph
		}
	}
	if sys, ok := emuDesktopSystemFor(name); ok {
		if glyph := iconEmuGlyphFor(sys.System); known(glyph) {
			return glyph
		}
	}
	return "emu-generic"
}
