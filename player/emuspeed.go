package main

// emuspeed.go — Settings → Emulation → "Speed": how much accuracy the
// emulators trade for frames on the handheld, per console.
//
// Juka, 2026-11-21: "improve performance of all emulators...especially on
// Trimui Smart Pro and Trimui Brick". The machine was already the game's:
// every game runs at the top CPU clock (powerprofile.go), the heavy consoles'
// GPU at full speed (gpuboost.go), and the heaviest get the whole handheld
// (xboxboost.go). GameCube and Wii had their own trade (dolphin_speed.go) and
// N64 its lighter picture on the Brick (n64light.go). Every other emulator ran
// with its own defaults, which are made for a PC: no frame is ever skipped, so
// a scene the A133P cannot keep up with slows the whole game down and its
// sound crackles; the threaded renderers some cores have sit unused beside
// four cores; and a PSP or Dreamcast game pays for effects nobody sees on a
// small screen. Three levels, written for one launch at a time through
// raScopeApply (racfgscope.go: journalled, put back when RetroArch exits) into
// the options file RetroArch reads for the core (raTuneCoreOptionFile) and
// into its config:
//
//	Fast     nothing a game's picture depends on while the handheld keeps up:
//	         frames are skipped only when it falls behind (the cores' own
//	         audio-buffer frameskip, "auto" in PCSX-ReARMed, FBNeo, MAME 2003,
//	         PicoDrive, Genesis Plus GX, Snes9x, gpSP, mGBA, Handy and Beetle
//	         PCE Fast; PPSSPP's and Flycast's automatic skips; YabaSanshiro's),
//	         the threaded renderers (Mupen64Plus-Next's, melonDS's), the PS2's
//	         VU1 on a thread of its own (ARMSX2's MTVU), the 3DS's recompiler
//	         (Azahar's CPU, shader and hardware-shader JITs, written whatever
//	         the options file holds: interpreting an ARM11 and a PICA200 on four
//	         A53s is not a slow game but a stopped one) and the
//	         faster paths that cost nothing (DeSmuME's JIT, Virtual Jaguar's
//	         fast blitter, Opera's DSP thread, N64 frame duping); and, on every
//	         console above the 8/16-bit ones, RetroArch's run-ahead, preemptive
//	         frames and rewind off, each of which runs the core twice in a
//	         frame or saves its whole state every frame.
//	Fastest  Fast, and trades that can change what a game looks like or how
//	         it times: PSP textures cached lazily, curves at low detail and
//	         GPU read-backs skipped; Dreamcast's sound DSP off, alpha sorted
//	         per strip, no mipmaps or anisotropic filtering and more frames
//	         skippable; the PlayStation's GPU on a thread of its own that the
//	         CPU does not wait for; one DS frame in two skipped; the PS2's
//	         GS on its cheapest path — no mipmaps, nearest textures, no
//	         trilinear blends, minimum blending, GS readbacks ignored, deinterlacing off and
//	         supported games patched progressive (ARMSX2, which can break
//	         effects), VU1 run to completion instead of interleaved with the EE,
//	         the software renderer on four worker threads, the emulated EE
//	         at 50%, the core's maximum cycle skip and RetroArch vsync/audio
//	         sync off (ps2CPUTradesPrepare, emuSpeedConfigValues); the 3DS's
//	         CPU clock at 75%, its accurate shader multiply
//	         off and textures sampled nearest; and
//	         N64's light picture (n64light.go).
//	Emulators' own  nothing.
//
// Automatic (the default) goes by console and chip: the 8/16-bit consoles and
// the handhelds keep their emulators' own settings (they play at full speed,
// and their latency settings, ratuning.go, matter more there); PlayStation,
// N64, DS, the arcade boards and the CD consoles get Fast; PSP, Dreamcast,
// Saturn, Jaguar and PS2 get Fastest on the A133P (Smart Pro, Brick, Brick
// Pro, Hammer) and Fast on the Smart Pro S. GameCube and Wii are GameCube
// speed's (dolphin_speed.go): their row on this page shows and changes that
// setting.
//
// A choice someone made wins, as with N64 graphics: an option is written only
// where the options file holds one of the core's own defaults for it, a key
// the file does not have (a core build without it) is not added, and a game's
// or a content folder's own options file (RetroArch's "Save Game Options") is
// not touched at all, except the GameCube's safety settings
// (dolphin_speed.go). A core that has never run has no options file yet;
// RetroArch writes one when it exits, so its second start gets the level. The
// PS2 and the GameCube are the exception: ARMSX2's and Dolphin's own options
// files are made for that first launch when the card has none
// (emuSpeedPrepare, dolphinSpeedNewOptionsFile), so the first game gets its
// level and, for the PS2, the player's CPU rows too.
// Standalone emulators keep their own settings, except JukaHub's own PPSSPP,
// whose ppsspp.ini gets the PSP's level the same way (emuspeed_ppsspp.go).
//
// The heavy consoles' cores also log warnings only, once a core has played a
// game in this run of JukaHub (gameDiagQuietCoreLog): RetroArch writes every
// line a core logs to the card at once, and a core logging at info level while
// it plays costs a write per line. The first start of each core keeps the full
// log, so a game that will not start is still diagnosed (gamediag.go).

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// emuSpeedKey stores the all-consoles choice; a console's own is
	// raTuning.<console>.speed (raTuneConsoleKey).
	emuSpeedKey     = "raTuningSpeed"
	emuSpeedAuto    = "auto"
	emuSpeedFastest = "fastest"
	emuSpeedFast    = "fast"
	emuSpeedOwn     = "own"

	// emuSpeedQuietLogLevel is RetroArch's libretro_log_level for a proven
	// heavy core: 2 = warnings and errors.
	emuSpeedQuietLogLevel = "2"

	// emuSpeedAudioFloorMs is the least audio buffer (ms) a Fast or Fastest
	// launch of a bigger console keeps: the cores' automatic frameskip
	// watches that buffer, and one of a few milliseconds reads as "falling
	// behind" at every hiccup, skipping frames a full-speed game never needed
	// to skip.
	emuSpeedAudioFloorMs = 64
)

// emuSpeedOpt is one core option a level sets.
type emuSpeedOpt struct {
	Key   string
	Value string
	// Numeric is the value for a build whose file holds a number for the
	// option ("" when the spelling is the same).
	Numeric string
	// Defaults are the core's own values (in every spelling its builds used);
	// any other value in the file is someone's choice and stays.
	Defaults []string
	// Fastest marks an option only Fastest writes. A Fastest option for a key
	// Fast writes too replaces Fast's value.
	Fastest bool
	// Always writes the value whatever the file holds: a setting that is not
	// a matter of taste on this device — the 3DS's recompiler, the PS2's two
	// VU threads — the way Dolphin's JIT and dual core are written whatever
	// an options file says (dolphinSpeedOpt.Always). A value in a game's own
	// options file (RetroArch's "Save Game Options") still stands: a level
	// never writes one.
	Always bool
}

// emuSpeedCoreTables are the options per core, by core file stem. Every key
// is the core's own (its libretro_core_options.h); a key a build lacks is
// skipped, and a value a build does not offer is dropped by RetroArch, which
// then uses the core's default.
var emuSpeedCoreTables = map[string][]emuSpeedOpt{
	// PlayStation.
	"pcsx_rearmed": {
		{Key: "pcsx_rearmed_frameskip_type", Value: "auto", Defaults: []string{"disabled"}},
		// "enabled", not "async": this core's own option table
		// (frontend/libretro_core_options.h) offers exactly
		// { "auto", "disabled", "enabled" } and its frontend/libretro.c
		// compares against "enabled" and "disabled" only — anything else,
		// including the "async" written here until 2026-12-01, fell to
		// pl_rearmed_cbs.thread_rendering = -1 (Auto), so the GPU thread the
		// level meant to turn on never was. "enabled" runs the GPU's commands
		// on a second core (the option's own words) and is the value the
		// table documents.
		{Key: "pcsx_rearmed_gpu_thread_rendering", Value: "enabled", Defaults: []string{"auto"}, Fastest: true},
	},
	// PSP. Automatic frameskip acts only with a frameskip of one or more. GPU
	// read-backs are not skipped (2026-11-23): a game that shows a picture it
	// reads back from the GPU goes black without them (emuspeed_ppsspp.go).
	//
	// Texture filtering nearest is taken from this core's own option table
	// (libretro/ppsspp 'libretro.cpp': ppsspp_texture_filtering, "Texture
	// Filtering", auto|nearest|linear|linear(FMV), auto first and so the
	// default). auto samples bilinear wherever a game asks for filtering, and
	// nearest drops that per-texel blend on the GE8300; the picture gets its
	// sharp, aliased PS1-era look and no effect is lost.
	//
	// lazy texture caching and spline quality are NOT in that table any more:
	// current PPSSPP libretro cores register neither 'ppsspp_lazy_texture_caching'
	// nor 'ppsspp_spline_quality', so RetroArch writes both into the options
	// file and no core ever reads them. They stay here because the older core
	// builds that do register them (and only those) get the trade, and the
	// handheld's own PPSSPP gets it through ppsspp.ini instead
	// (emuspeed_ppsspp.go, TextureBackoffCache and SplineBezierQuality).
	"ppsspp": {
		{Key: "ppsspp_frameskip", Value: "1", Defaults: []string{"disabled", "0", "Off"}},
		{Key: "ppsspp_auto_frameskip", Value: "enabled", Defaults: []string{"disabled"}},
		{Key: "ppsspp_texture_filtering", Value: "nearest", Defaults: []string{"auto"}, Fastest: true},
		{Key: "ppsspp_lazy_texture_caching", Value: "enabled", Defaults: []string{"disabled"}, Fastest: true},
		{Key: "ppsspp_spline_quality", Value: "Low", Defaults: []string{"High"}, Fastest: true},
	},
	// Dreamcast, NAOMI and Atomiswave (init adds the reicast_ names of the
	// builds before Flycast's 2021 rename).
	"flycast": {
		{Key: "flycast_auto_skip_frame", Value: "some", Defaults: []string{"disabled"}},
		{Key: "flycast_auto_skip_frame", Value: "more", Defaults: []string{"disabled"}, Fastest: true},
		{Key: "flycast_enable_dsp", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
		{Key: "flycast_alpha_sorting", Value: "per-strip (fast, least accurate)", Defaults: []string{"per-triangle (normal)"}, Fastest: true},
		{Key: "flycast_mipmapping", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
		// "disabled", not "off": Flycast's table
		// (core/libretro/libretro_core_options.h) lists
		// { "disabled", "2", "4", "8", "16" }, default "4", so "off" was a
		// value the core does not know and the filtering stayed at 4x.
		{Key: "flycast_anisotropic_filtering", Value: "disabled", Defaults: []string{"4"}, Fastest: true},
	},
	// Nintendo 64: GLideN64 on a thread of its own, and the last frame shown
	// again instead of a late one. Fastest's lighter picture is n64light.go's.
	"mupen64plus_next": {
		{Key: "mupen64plus-ThreadedRenderer", Value: "True", Defaults: []string{"False"}},
		{Key: "mupen64plus-FrameDuping", Value: "True", Defaults: []string{"False"}},
		// Depth buffer to RDRAM off: GLideN64's own words (libretro_core_options.h)
		// are "Depth buffer copy to RDRAM (Off will trade compatibility for
		// Performance)", and "Software" — the default — copies the depth buffer
		// to emulated RDRAM on every frame a game reads it. Off draws the same
		// scene without the copy; a game that reads depth back (a shadow, a
		// paper effect) loses that effect. "FromMem" is a middle step a player
		// can pick in RetroArch and it stays.
		{Key: "mupen64plus-EnableCopyDepthToRDRAM", Value: "Off", Defaults: []string{"Software"}, Fastest: true},
	},
	// Saturn.
	//
	// YabaSanshiro's own registration (libretro/yabause, branch yabasanshiro,
	// yabause/src/libretro/libretro.c) is
	//	{ "yabasanshiro_frameskip", "Auto-frameskip; enabled|disabled" },
	// and the first value of a variable is the frontend's default, so
	// Auto-frameskip is already ON out of the box and check_variables() maps
	// "enabled" to g_frame_skip = 1. Its default is therefore "enabled", not
	// "disabled": the old Defaults list made a player who turned auto-frameskip
	// off look like someone at the core's default, and the level wrote
	// "enabled" straight over that choice. With "enabled" as the only default,
	// a player's "disabled" is kept and logged as theirs, and the level's own
	// write is the no-op the core has already done.
	"yabasanshiro": {
		{Key: "yabasanshiro_frameskip", Value: "enabled", Defaults: []string{"enabled"}},
	},
	"yabause": {
		{Key: "yabause_frameskip", Value: "enabled", Defaults: []string{"disabled"}},
	},
	// Beetle Saturn (libretro/beetle-saturn-libretro, libretro_core_options.h)
	// documents its own per-frame saving:
	//	"beetle_saturn_sh2_interleave", "SH-2 CPU Sync Mode (Restart)",
	//	  "How closely the two SH-2 CPUs are kept in step. 'Exact' alternates
	//	   them every instruction ... The 'Fast' modes let the master run a few
	//	   cycles ahead of the slave before the slave catches up, which avoids
	//	   alternating the two CPUs' working sets every instruction, and
	//	   schedule idle DMA controllers by event instead of polling. Each CPU
	//	   still executes its full instruction count (within 1-2%), so games run
	//	   at true speed; measured gain about 15% on Daytona USA and Virtua
	//	   Fighter 2. ... Use Exact if a game hangs, desyncs, has audio problems
	//	   or renders incorrectly in a Fast mode.",
	//	  { "exact", "Exact (Accurate)" }, { "4", ... }, { "8", "Fast (8
	//	   cycles, recommended)" }, { "16", ... }, default "exact"
	// "8" is the core's own recommended Fast mode and the 15% one it measured;
	// a game that hangs, desyncs or glitches in a Fast mode wants "exact" back,
	// and a player's own choice of 4 or 16 stays.
	"mednafen_saturn": {
		{Key: "beetle_saturn_sh2_interleave", Value: "8", Defaults: []string{"exact"}, Fastest: true},
	},
	// Kronos (libretro/yabause, branch kronos,
	// yabause/src/libretro/libretro_core_options.h). Its defaults are already
	// the cheapest of everything but frameskip: resolution "original"
	// (1x, no upscale), video filter "0", mesh and banding "disabled", HLE
	// BIOS off. The one default that costs a frame is
	//	{ "kronos_skipframe", "Frame Skip", ..., { "0" ... "5" }, "0" }
	// — 0 draws every frame. "1" is the core's own next value: every other
	// frame is not drawn, which is the frameskip trade the other toaster cores
	// take too. (The 2X/4X/8X resolution modes are *more* work, not less, so no
	// level writes them.)
	"kronos": {
		{Key: "kronos_skipframe", Value: "1", Defaults: []string{"0"}, Fastest: true},
	},
	// Nintendo DS.
	"melonds": {
		{Key: "melonds_threaded_renderer", Value: "enabled", Defaults: []string{"disabled"}},
	},
	"desmume": {
		{Key: "desmume_cpu_mode", Value: "jit", Defaults: []string{"interpreter"}},
		{Key: "desmume_frameskip", Value: "1", Defaults: []string{"0"}, Fastest: true},
	},
	"desmume2015": {
		{Key: "desmume_cpu_mode", Value: "jit", Defaults: []string{"interpreter"}},
		{Key: "desmume_frameskip", Value: "1", Defaults: []string{"0"}, Fastest: true},
	},
	// Arcade and Neo Geo.
	"fbneo": {
		{Key: "fbneo-frameskip-type", Value: "Auto", Defaults: []string{"disabled"}},
	},
	"mame2003_plus": {
		{Key: "mame2003-plus_frameskip", Value: "auto", Defaults: []string{"disabled", "0"}},
	},
	"mame2003": {
		{Key: "mame2003_frameskip", Value: "auto", Defaults: []string{"disabled", "0"}},
	},
	// MAME 2000 (libretro/mame2000-libretro, src/libretro/libretro_core_options.h)
	// registers the frameskip the 2003-family cores take, in its own words:
	//	"mame2000-frameskip", "Frameskip",
	//	  "Skip rendering frames to keep the audio output in sync when the host
	//	   cannot run the game at full speed. 'auto' uses the frontend's
	//	   audio-buffer hint; 'threshold' skips when the audio buffer drops below
	//	   the percentage configured below.",
	//	  { "disabled" }, { "auto" }, { "threshold" }, default "disabled"
	// "auto" is the value that skips only when the frontend reports it is
	// falling behind — the same trade MAME 2003 and 2003-Plus take — and it is
	// Fast's (no game's picture changes while the handheld keeps up).
	"mame2000": {
		{Key: "mame2000-frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	// MAME 2010 (libretro/mame2010-libretro, src/osd/retro/retromain.c,
	// retro_set_environment's vars[]):
	//	{ "mame_current_frame_skip", "Set frameskip;
	//	  0|1|2|3|4|5|6|7|8|9|10" }
	// A variable's first value is the frontend's default, so this core draws
	// every frame; check_variables() atoi()s the value into set_frame_skip and
	// calls video_set_frameskip(). "1" is the core's own next value: one frame
	// in two is not drawn. (Its neighbouring "Enable multithreading (Restart)"
	// is not written: the core claims nothing about it being faster, unlike
	// PCSX-ReARMed's GPU thread.) MAME 2015 (libretro/mame2015-libretro,
	// src/osd/retro/libretro.c) and MAME 2016 (src/osd/retro/libretro.cpp) have
	// no frameskip in their vars[] at all — read_config, auto_save, throttle,
	// cheats, nag, renderer, osd, cli, and 2016's "Main CPU Overclock" whose
	// default is "default" — so no level writes for them.
	"mame2010": {
		{Key: "mame_current_frame_skip", Value: "1", Defaults: []string{"0"}, Fastest: true},
	},
	// Mega Drive, Sega CD and 32X.
	"picodrive": {
		{Key: "picodrive_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	"genesis_plus_gx": {
		{Key: "genesis_plus_gx_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	// PC Engine and its CD.
	"mednafen_pce_fast": {
		{Key: "pce_fast_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	// SNES (Super FX and SA-1 games are the ones that fall behind).
	//
	// Mainline Snes9x registers no frameskip option at all: its option list
	// (docs.libretro.com/library/snes9x, the one built from
	// snes9xgit/snes9x's libretro/libretro_core_options.h) is region, aspect,
	// overscan, gfx_hires, hires_blend, audio_interpolation, blargg, the five
	// layers, gfx_clip, gfx_transp, sndchan_1..8, the lightgun crosshairs,
	// block_invalid_vram_access and echo_buffer_hack — there is no
	// snes9x_frameskip among them, so the level used to write a line this core
	// never reads and the frameskip it promised never came on. What it does
	// read is Enable transparency effects [snes9x_gfx_transp], enabled by
	// default: off, the colour-math blend of every frame is skipped and the
	// picture loses its transparency (a waterfall, a shadow, a faded sprite).
	"snes9x": {
		{Key: "snes9x_gfx_transp", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
	},
	// The forks spell the key with underscores — snes9x_2010_frameskip and
	// snes9x_2005_frameskip in libretro's own libretro_core_options.h — so
	// snes9x2010_frameskip and snes9x2005_frameskip were keys those two cores
	// do not have, and their frameskip never came on either. Snes9x 2002 keeps
	// the bare spelling (snes9x2002_frameskip).
	"snes9x2010": {
		{Key: "snes9x_2010_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	"snes9x2005": {
		{Key: "snes9x_2005_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	"snes9x2002": {
		{Key: "snes9x2002_frameskip", Value: "auto", Defaults: []string{"disabled"}},
		// The core's own words for Transparency Effects: "Disable to improve
		// frame rate at the expense of rendering accuracy."
		{Key: "snes9x2002_transparency", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
	},
	// The Faust PPU's SNES core (libretro/supafaust, libretro.cpp, options[]):
	//	{ "supafaust_h_filter", "Horizontal blend/double filter;
	//	  phr256blend_auto512|phr256blend_512|512_blend|512|phr256blend" }
	// The first value is the default, and pipe_option() passes the string
	// straight to Mednafen's snes_faust.h_filter: the default blends a 256-wide
	// picture up to 512 every frame ("auto512" also switches to 512 for hires).
	// "512" is the core's own unfiltered output — no blend over any frame, a
	// sharper and more aliased picture.
	"supafaust": {
		{Key: "supafaust_h_filter", Value: "512", Defaults: []string{"phr256blend_auto512"}, Fastest: true},
	},
	// NES. Nestopia's own table (libretro/nestopia,
	// libretro/libretro_core_options.h) ships Blargg's NTSC filter ON —
	//	{ "nestopia_blargg_ntsc_filter", "Blargg NTSC Filter", ...,
	//	  { "disabled", ... }, { "composite", "Composite Video" }, ... },
	//	  "composite"
	// — and that filter runs a full composite-signal modulation and upscale over
	// every frame. "disabled" is the core's own other value and the cheapest
	// path; the picture becomes the raw 256x240 output instead of a CRT
	// composite's bleed, dot crawl and softness. FCEUmm (libretro-fceumm,
	// src/drivers/libretro/libretro_core_options.h) needs nothing here: its
	// "Sound Quality" (`fceumm_sndquality`, Low | High | Very High) already
	// defaults to "Low" — the cheap one — and its NTSC filter defaults to
	// "disabled".
	"nestopia": {
		{Key: "nestopia_blargg_ntsc_filter", Value: "disabled", Defaults: []string{"composite"}, Fastest: true},
	},
	// Game Boy and Game Boy Color.
	//
	// Gambatte (libretro/gambatte-libretro,
	// libgambatte/libretro/libretro_core_options.h) registers two defaults
	// that cost work on every sample or every pixel, and names the cheap
	// value for both in its own words:
	//	"gambatte_audio_resampler", "Audio Resampler",
	//	  "'Sinc' produces the highest quality. 'Cosine' improves performance
	//	   on low-end hardware.", { "sinc", "Sinc" }, { "cc", "Cosine" },
	//	  default "sinc" ("cc" only on PS2/PSP/Vita/3DS/DINGUX builds)
	//	"gambatte_gbc_color_correction_mode", "Color Correction Mode",
	//	  "'Accurate' produces output almost indistinguishable from a real Game
	//	   Boy Color LCD panel. 'Fast' merely darkens colors and reduces
	//	   saturation, and may be used on low-end hardware if the 'Accurate'
	//	   method is too slow.", { "accurate", "Accurate" }, { "fast", "Fast" },
	//	  default "accurate"
	// Sinc resampling runs a windowed-sinc convolution per output sample, and
	// Accurate colour correction converts every one of the 144x160 pixels
	// through the LCD's response curves. Cosine and Fast are the core's own
	// cheaper enumerations; GBC colours come out darker and less saturated.
	"gambatte": {
		{Key: "gambatte_audio_resampler", Value: "cc", Defaults: []string{"sinc", "cc"}, Fastest: true},
		{Key: "gambatte_gbc_color_correction_mode", Value: "fast", Defaults: []string{"accurate"}, Fastest: true},
	},
	// SameBoy (libretro/SameBoy, libretro/libretro.c, vars_single[]) is a
	// plain SET_VARIABLES table where the first value is the default:
	//	{ "sameboy_color_correction_mode", "Color correction; emulate
	//	  hardware|preserve brightness|reduce contrast|off|correct curves" },
	//	{ "sameboy_high_pass_filter_mode", "High-pass filter; accurate|remove
	//	  dc offset|off" },
	// "emulate hardware" is the full GBC-LCD response applied to every pixel,
	// and "accurate" keeps a high-pass filter on the audio chain; "off" is the
	// core's own cheapest value for each. Colours lose the hardware's tint and
	// the audio loses its DC-offset removal.
	"sameboy": {
		{Key: "sameboy_color_correction_mode", Value: "off", Defaults: []string{"emulate hardware"}, Fastest: true},
		{Key: "sameboy_high_pass_filter_mode", Value: "off", Defaults: []string{"accurate"}, Fastest: true},
	},
	// Game Boy Advance.
	"gpsp": {
		{Key: "gpsp_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	"mgba": {
		{Key: "mgba_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	// Atari Lynx.
	"handy": {
		{Key: "handy_frameskip", Value: "auto", Defaults: []string{"disabled"}},
	},
	// Game Boy Advance, the libretro VBA Next port (libretro/vba-next,
	// libretro/libretro_core_options.h). It registers a frameskip only in a
	// USE_FRAME_SKIP build —
	//	{ "vbanext_frameskip", "Frameskip", "", { "0", "1/3", "1/2", "1",
	//	  "2", "3", "4" }, "0" }
	// — and 0 is off, so no frame is skipped by default. "1" is the core's own
	// next value: every other frame is not drawn. A build without
	// USE_FRAME_SKIP has no such key, and a key the file does not hold is
	// never written (emuSpeedValues skips it), so those builds are unaffected.
	"vba_next": {
		{Key: "vbanext_frameskip", Value: "1", Defaults: []string{"0"}, Fastest: true},
	},
	// Amiga (libretro/libretro-uae, libretro/libretro-core.c, option_defs_us):
	//	"puae_gfx_framerate", "Video > Frameskip",
	//	  "Not compatible with 'Cycle-exact'.",
	//	  { "disabled" }, { "1" }, { "2" }, default "disabled"
	// Disabled draws every frame; "1" is the core's own next value, one frame
	// in two not drawn. The core warns it does not work with cycle-exact
	// emulation, so it is Fastest's trade only.
	"puae": {
		{Key: "puae_gfx_framerate", Value: "1", Defaults: []string{"disabled"}, Fastest: true},
	},
	// Atari Jaguar.
	"virtualjaguar": {
		{Key: "virtualjaguar_usefastblitter", Value: "enabled", Defaults: []string{"disabled"}},
	},
	// 3DO.
	//
	// The DSP on a thread of its own: libretro/opera-libretro registers it in
	// libretro_core_options.c under #if defined(THREADED_DSP) &&
	// defined(HAVE_THREADS) as
	//	{ "opera_dsp_threaded", "Threaded DSP",
	//	  "Run the DSP (audio processor) on a separate CPU thread."
	//	  " Improves performance on multi-core systems."
	//	  " !EXPERIMENTAL!" }
	// with values disabled|enabled, default disabled, and opera_lr_opts.c polls
	// it on every load (getval("dsp_threaded") prefixes "opera_") into
	// opera_lr_dsp_init(). So the key is real for the builds that compile the
	// thread in, and the ones that do not ignore it.
	//
	// The CEL Engine Speed in the same file is the per-frame trade, in the
	// core's own words (line break upstream's):
	//	{ "opera_cel_speed", "CEL Engine Speed",
	//	  "Speed up the CEL (sprite) engine beyond the system clock. Above 1x is
	//	   not accurate but can raise frame rates in drawing-bound games."
	//	  "\n'Unlimited' draws each CEL list instantly, as cores before October
	//	   2026 did." },
	// values 1x|1.5x|2x|3x|4x|unlimited (labels "1x (stock)" … "Unlimited"),
	// default "1x". Unlimited is the documented cheapest: a game's sprite list
	// is drawn in one go instead of being paced against the emulated clock every
	// frame, and a game that uses CEL pacing for timing loses that pacing.
	"opera": {
		{Key: "opera_dsp_threaded", Value: "enabled", Defaults: []string{"disabled"}},
		{Key: "opera_cel_speed", Value: "unlimited", Defaults: []string{"1x"}, Fastest: true},
	},
	// Nintendo 3DS (Azahar's libretro core: the Citra fork, libretro docs
	// "Azahar"). It is a hand-installed, experimental core here (the Smart
	// Pro's 1 GB of RAM is below the 2 GB the core expects, and its Vulkan
	// renderer is the only hardware one aarch64 builds have).
	//
	// The three switches that put a 3DS game on its recompiler are written at
	// every level that changes anything, whatever the options file holds
	// (Always): running one of them off is not a picture trade but the
	// interpreter path, and an ARM11 plus a PICA200 interpreted on four A53
	// cores is not a slow game, it is a stopped one. The core's own words
	// (libretro docs, "Azahar"):
	//	"citra_use_cpu_jit", "CPU JIT" — "Enable Just-In-Time compilation for
	//	 ARM CPU emulation. Significantly improves performance but may reduce
	//	 accuracy. Restart required.", Enabled|Disabled, default Enabled
	//	"citra_use_shader_jit", "Shader JIT" — "Use Just-In-Time compilation
	//	 for shaders. Improves performance but may cause graphical issues in
	//	 some games.", Enabled|Disabled, default Enabled
	//	"citra_use_hw_shader", "Hardware Shaders" — "Use GPU hardware to
	//	 accelerate shader processing. Significantly improves performance but
	//	 may reduce accuracy.", Enabled|Disabled, default Enabled
	// A file holding one of them off is a stale build's or an experiment's
	// (a game with its own "Save Game Options" file keeps its own values,
	// because a level never writes one), and the next launch turns it back
	// on: that is what "3DS games recompile" means here.
	//
	// Fastest adds the picture and clock trades the core has, in its own
	// words:
	//	"citra_cpu_clock_percentage", "CPU Clock Percentage", values "25"…
	//	  "400", default "100" — "Higher values may improve performance in
	//	  demanding games, but might break games that expect a specific clock
	//	  speed."
	//	"citra_shaders_accurate_mul", "Accurate Multiplication",
	//	  enabled|disabled, default enabled — "Use accurate multiplication in
	//	  shaders ... More accurate but can reduce performance. Only works with
	//	  hardware shaders."
	//	"citra_texture_sampling", "Texture Sampling", values GameControlled |
	//	  NearestNeighbor | Linear, default GameControlled — the nearest fetch
	//	  is the one a PowerVR GE8300 samples for free; a game's smoothed texels
	//	  lose their blend. The values are the core's own spellings: the labels
	//	  it shows are "Game Controlled" and "Nearest Neighbor", and RetroArch
	//	  matches the value, so the label spelled as a value is the core's
	//	  default again.
	// A 3DS title's own timing is tied to its clock, so the rate is Fastest's
	// trade only, the level that already spends the picture; it stays inside
	// the core's range and a file holding a rate of the player's own keeps it
	// (emuSpeedValues: only a core default is written over). The picture is
	// the core's own Native resolution already (citra_resolution_factor
	// default "1"), so there is nothing cheaper to ask for there, and the
	// core registers no frame-skip option at all: a 3DS game that falls
	// behind cannot drop a frame.
	azaharCoreName: {
		// The recompiler, at every level that changes anything.
		{Key: "citra_use_cpu_jit", Value: "enabled", Defaults: []string{"enabled"}, Always: true},
		// The interpreter the core falls back to when its JIT cannot run here:
		// "When the CPU JIT is disabled or unavailable, use the fast interpreter
		// instead of the legacy interpreter" (the core's own words). A device
		// whose executable-memory policy dynarmic cannot use would otherwise
		// interpret the ARM11 in the slowest form there is. The core's own
		// default, so a fresh options file gets it and a player who turned it
		// off keeps that choice.
		{Key: "citra_use_fastinterp", Value: "enabled", Defaults: []string{"enabled"}},
		{Key: "citra_use_shader_jit", Value: "enabled", Defaults: []string{"enabled"}, Always: true},
		{Key: "citra_use_hw_shader", Value: "enabled", Defaults: []string{"enabled"}, Always: true},
		{Key: "citra_cpu_clock_percentage", Value: "75", Defaults: []string{"100"}, Fastest: true},
		{Key: "citra_shaders_accurate_mul", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
		{Key: "citra_texture_sampling", Value: "NearestNeighbor", Defaults: []string{"GameControlled"}, Fastest: true},
	},
	// PlayStation 2 (ARMSX2): the GS on its cheapest path. The PowerVR GE8300
	// draws every GS frame here, so the picture's own work is what costs the
	// frames: hardware mipmaps off, textures sampled nearest, trilinear blends
	// off, dithering off, deinterlacing off (the frontend shows the field as
	// it came, one blend pass per frame fewer on every 480i game), then the
	// cheapest blending and the GS-to-EE readbacks ignored outright (the
	// trades ARMSX2's documentation warns can break effects).
	//
	// A value the file already holds that is not the core's default is
	// someone's choice and stays: Unsynchronized readbacks — ARMSX2's own
	// middle step, the one that still copies the frame buffer but does not
	// make the EE wait — are what a player picks when Disabled breaks a game's
	// effects, and Automatic deinterlacing is what a player picks when a
	// field-wide picture looks wrong. The emulated CPU's clock is the
	// underclock row's (ps2EEClockSettingsRow): Fastest's if the row is on
	// Automatic, and PCSX2's own timing otherwise. Multi-threaded VU1, Instant
	// VU1 and native resolution are the core's defaults already.
	ps2CoreName: {
		{Key: "armsx2_mipmapping", Value: "disabled", Defaults: []string{"enabled"}, Fastest: true},
		{Key: "armsx2_texture_filtering", Value: "Nearest", Defaults: []string{"Bilinear (PS2)"}, Fastest: true},
		{Key: "armsx2_trilinear_filtering", Value: "Off", Defaults: []string{"Automatic"}, Fastest: true},
		// Dithering off: the Unscaled default mixes the PS2's dither pattern
		// into every fragment on the GS, which on a TV hid the banding of a
		// 16-bit colour output and on this panel is per-pixel work the GE8300
		// has no room for. Off is ARMSX2's own fastest value; a sky or a
		// gradient can show its bands.
		{Key: "armsx2_dithering", Value: "Off", Defaults: []string{"Unscaled"}, Fastest: true},
		{Key: "armsx2_blending_accuracy", Value: "Minimum", Defaults: []string{"Basic"}, Fastest: true},
		// Hardware download mode Disabled: ARMSX2's own description — "ignores
		// the transfer entirely". Every other mode still copies the GPU's
		// frame buffer into memory the EE can read (Unsynchronized does the
		// copy without making the EE wait), and on a mobile GPU that copy is a
		// full readback plus a pipeline flush a frame. Disabled drops it, so a
		// game that reads the frame buffer back for an effect, a menu blur or
		// a screen-space trick draws without it. "Unsynchronized" in the file
		// is a player's own middle step and stays.
		{Key: "armsx2_hw_download_mode", Value: "Disabled", Defaults: []string{"Accurate"}, Fastest: true},
		// Deinterlacing off: ARMSX2 blends the two fields of a 480i frame into
		// one picture every frame (Automatic picks per game, and every mode
		// but Off costs at least a pass over the frame on the GE8300). Off
		// shows the field the game last drew, so an interlaced game loses half
		// its lines and can flicker; a progressive game is unaffected.
		{Key: "armsx2_deinterlacing", Value: "Off", Defaults: []string{"Automatic"}, Fastest: true},
		// The two VUs on threads of their own: ARMSX2's own defaults (MTVU and
		// Instant VU1 are both "enabled" out of the box), written whatever
		// the file holds so a card where an experiment or a hand edit turned
		// one off does not keep VU1 waiting on the EE: with four slow cores
		// that thread is the largest single piece of work the core can hand
		// away. MTVU changes no picture, so it is Fast's as well; Instant VU1
		// runs a VU1 program to completion instead of interleaving it with the
		// EE ("Fast and safe for most games"), which a VU-timed game can
		// disagree with, so it is Fastest's. A game that hangs with either
		// keeps its own setting in its "Save Game Options" file, which no
		// level writes.
		{Key: "armsx2_mtvu", Value: "enabled", Defaults: []string{"enabled"}, Always: true},
		{Key: "armsx2_instant_vu1", Value: "enabled", Defaults: []string{"enabled"}, Always: true, Fastest: true},
		// No-Interlacing Patches: a supported game is patched to draw
		// progressive instead of interlaced, so the deinterlacer's work is
		// gone rather than blended over — ARMSX2's own words are that it is
		// "sharper than any deinterlacer". A patch that changes what a game
		// draws gets its own options file.
		{Key: "armsx2_no_interlacing_patches", Value: "enabled", Defaults: []string{"disabled"}, Fastest: true},
		// Worker threads for the software renderer, at the core's maximum
		// (its default is 2): no effect while the GS runs on Vulkan, and the
		// Settings → PS2 renderer "Software" path — the card's last resort on
		// a firmware whose Vulkan driver will not create a device — gets the
		// other cores instead of one.
		{Key: "armsx2_sw_threads", Value: "4", Defaults: []string{"2"}, Fastest: true},
	},
}

// emuSpeedCoreFamilies are core stems that share another's table: builds
// named apart by renderer.
var emuSpeedCoreFamilies = map[string]string{
	"mupen64plus_next_gles2": "mupen64plus_next",
	"mupen64plus_next_gles3": "mupen64plus_next",
	"flycast_gles2":          "flycast",
	// libretro's build of the Faust SNES core is installed as
	// supafaust_libretro on most frontends and as beetle_supafaust_libretro by
	// some (emuCoreSystems names both); its library_name is "Beetle Supafaust".
	"beetle_supafaust": "supafaust",
	// Citra and Azahar register the same citra_* options; Azahar is the fork
	// this app builds (build-cores.sh), and a hand-installed older Citra gets
	// the same table.
	"citra": "azahar",
	// The names the same cores were installed under before their 2021 renames.
	"reicast":       "flycast",
	"beetle_saturn": "mednafen_saturn",
}

// emuSpeedCoreConfigFolders are the option folders (library names) of the
// cores above that no other file lists in raTuneCoreFolders.
var emuSpeedCoreConfigFolders = map[string]string{
	"ppsspp":            "PPSSPP",
	"azahar":            "Azahar",
	"citra":             "Citra",
	"flycast":           "Flycast",
	"flycast_gles2":     "Flycast",
	"yabasanshiro":      "YabaSanshiro",
	"yabause":           "Yabause",
	"mame2003":          "MAME 2003 (0.78)",
	"mednafen_pce_fast": "Beetle PCE Fast",
	"snes9x2010":        "Snes9x 2010",
	"snes9x2005":        "Snes9x 2005",
	"snes9x2002":        "Snes9x 2002",
	"gpsp":              "gpSP",
	"mgba":              "mGBA",
	"handy":             "Handy",
	"virtualjaguar":     "Virtual Jaguar",
	"opera":             "Opera",
	"gambatte":          "Gambatte",
	"sameboy":           "SameBoy",
	"vba_next":          "VBA Next",
	"mednafen_saturn":   "Beetle Saturn",
	"kronos":            "Kronos",
	"mame2000":          "MAME 2000",
	"mame2010":          "MAME 2010",
	"puae":              "PUAE",
	"supafaust":         "Beetle Supafaust",
}

func init() {
	// The Flycast builds before 2021 named every option reicast_….
	var reicast []emuSpeedOpt
	for _, o := range emuSpeedCoreTables["flycast"] {
		o.Key = "reicast_" + strings.TrimPrefix(o.Key, "flycast_")
		reicast = append(reicast, o)
	}
	emuSpeedCoreTables["flycast"] = append(emuSpeedCoreTables["flycast"], reicast...)
	for core, folder := range emuSpeedCoreConfigFolders {
		if len(raTuneCoreFolders[core]) == 0 {
			raTuneCoreFolders[core] = []string{folder}
		}
	}
	gameLaunchRegisterPrepare(emuSpeedPrepare)
	gameLaunchRegisterPrepare(ps2CPUTradesPrepare)
	gameLaunchRegisterExited(emuSpeedGameExited)
}

// ── Which level ──────────────────────────────────────────────────────────

// emuSpeedTestSoC overrides the handheld's chip for tests: "" asks the
// device. A PC cannot present a TrimUI, and the settings rows and the launch
// hooks are the same code on both, so this is how a test reaches them
// (emuspeed_clock_test.go). Production never sets it.
var emuSpeedTestSoC string

// emuSpeedChip is the chip the device reports, or the test seam's.
func emuSpeedChip() string {
	if emuSpeedTestSoC != "" {
		return emuSpeedTestSoC
	}
	return deviceHardware(DetectDevice()).SoC
}

// emuSpeedSupported: the TrimUI handhelds. A PC's emulators have the power.
func emuSpeedSupported() bool {
	if emuSpeedTestSoC != "" {
		return true
	}
	return runtime.GOOS == "linux" && !IsWindows() && IsTrimuiDevice()
}

// emuSpeedSoC is the handheld's chip, "" off the handheld.
func emuSpeedSoC() string {
	if !emuSpeedSupported() {
		return ""
	}
	return emuSpeedChip()
}

func normaliseEmuSpeed(v string) string {
	switch v = strings.ToLower(strings.TrimSpace(v)); v {
	case emuSpeedAuto, emuSpeedFastest, emuSpeedFast, emuSpeedOwn:
		return v
	}
	return ""
}

// emuSpeedSetting is the all-consoles choice; unset is Automatic.
func emuSpeedSetting(c *Config) string {
	if v := normaliseEmuSpeed(raTuneRaw(c, emuSpeedKey)); v != "" {
		return v
	}
	return emuSpeedAuto
}

// emuSpeedConsole is one console's own choice, "" when it follows All
// consoles (Automatic is not a console's own choice: it already is one).
// GameCube and Wii have none here: theirs is GameCube speed.
func emuSpeedConsole(c *Config, system string) string {
	if dolphinIsSystem(system) {
		return ""
	}
	if v := normaliseEmuSpeed(raTuneRaw(c, raTuneConsoleKey(system, "speed"))); v != emuSpeedAuto {
		return v
	}
	return ""
}

// emuSpeedAutoLevel is Automatic's answer for a console tier on a chip.
func emuSpeedAutoLevel(tier raTuneTier, soc string) string {
	switch tier {
	case raTuneHeavy:
		if soc == socA133P {
			return emuSpeedFastest
		}
		return emuSpeedFast
	case raTuneMedium:
		return emuSpeedFast
	}
	return emuSpeedOwn
}

// emuSpeedLevelFor is the level a launch of system's game uses: fastest, fast
// or own. Off the handheld it is always own.
func emuSpeedLevelFor(c *Config, system string) string {
	soc := emuSpeedSoC()
	if soc == "" {
		return emuSpeedOwn
	}
	sys, _ := raTuneSystemFor(system)
	if dolphinIsSystem(sys.Name) {
		return dolphinSpeedLevel(c)
	}
	mode := emuSpeedConsole(c, sys.Name)
	if mode == "" {
		mode = emuSpeedSetting(c)
	}
	if mode == emuSpeedAuto {
		mode = emuSpeedAutoLevel(sys.Tier, soc)
	}
	return mode
}

func emuSpeedLabel(level string) string {
	switch level {
	case emuSpeedFastest:
		return "Fastest"
	case emuSpeedFast:
		return "Fast"
	case emuSpeedOwn:
		return "Emulators' own"
	}
	return "Auto"
}

// ── What a level writes ──────────────────────────────────────────────────

// emuSpeedTableFor is a core's options at a level. Pure.
func emuSpeedTableFor(core, level string) []emuSpeedOpt {
	if level != emuSpeedFast && level != emuSpeedFastest {
		return nil
	}
	core = normalizeCoreName(core)
	if family, ok := emuSpeedCoreFamilies[core]; ok {
		core = family
	}
	var out []emuSpeedOpt
	at := map[string]int{}
	for _, o := range emuSpeedCoreTables[core] {
		if o.Fastest && level != emuSpeedFastest {
			continue
		}
		if i, ok := at[o.Key]; ok {
			out[i] = o
			continue
		}
		at[o.Key] = len(out)
		out = append(out, o)
	}
	return out
}

// emuSpeedValues are the values an options file takes from table: options it
// has a line for that hold one of the core's defaults, or hold the value
// already, and every Always option (whose value is written over whatever the
// file holds). kept names the options left at someone's own value, for the
// log. Pure.
func emuSpeedValues(opt string, table []emuSpeedOpt) (values []raScopeValue, kept []string) {
	for _, o := range table {
		cur, had := raConfigGet(opt, o.Key)
		if !had {
			continue
		}
		cur = strings.TrimSpace(cur)
		value := o.Value
		if o.Numeric != "" && dolphinSpeedNumeric(cur) {
			value = o.Numeric
		}
		if raValueEqual(cur, value) {
			continue
		}
		if !o.Always && !emuSpeedIsDefault(cur, o.Defaults) {
			kept = append(kept, o.Key+" = "+cur)
			continue
		}
		values = append(values, raScopeValue{Key: o.Key, Value: value})
	}
	return values, kept
}

// emuSpeedValuesFresh are the values a launch writes into the options file it
// just made for a core that had none: every option of the level's table, since
// a fresh file has no lines for any of them. Only a file JukaHub made for that
// launch is written this way; an existing file keeps emuSpeedValues' rule (no
// line, no write), so a core build without an option is never handed one.
// Pure.
func emuSpeedValuesFresh(table []emuSpeedOpt) []raScopeValue {
	out := make([]raScopeValue, 0, len(table))
	for _, o := range table {
		out = append(out, raScopeValue{Key: o.Key, Value: o.Value})
	}
	return out
}

// emuSpeedIsDefault reports a value that is empty or one of defaults.
func emuSpeedIsDefault(v string, defaults []string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return true
	}
	for _, d := range defaults {
		if strings.EqualFold(v, d) {
			return true
		}
	}
	return false
}

// emuSpeedConfigValues are a level's RetroArch settings for system's games:
// nothing for the 8/16-bit consoles and handhelds, whose run-ahead (Latency:
// Lowest) and rewind (the in-game menu's, retro_transport.go) are JukaHub's
// own features; run-ahead, preemptive frames and rewind off for the rest.
//
// On the A133P, with Threaded video on Auto, they also get RetroArch's video
// on a thread of its own: a core that draws in software (PCSX-ReARMed, FBNeo,
// MAME, PicoDrive, DeSmuME) hands the PowerVR driver's work to another of the
// four cores instead of waiting for it, which is where those cores lose
// frames on this chip; a core with its own GPU renderer is not affected
// (RetroArch threads only software-drawn video).
func emuSpeedConfigValues(c *Config, system, level string) []raScopeValue {
	if level != emuSpeedFast && level != emuSpeedFastest {
		return nil
	}
	sys, _ := raTuneSystemFor(system)
	if sys.Tier == raTuneLight {
		return nil
	}
	values := []raScopeValue{
		{Key: "run_ahead_enabled", Value: "false"},
		{Key: "preemptive_frames_enable", Value: "false"},
	}
	if !retroTransportLightSystem(system) {
		values = append(values, raScopeValue{Key: "rewind_enable", Value: "false"})
	}
	if emuSpeedSoC() == socA133P && raThreadedSetting(c) == raThreadedAuto {
		values = append(values, raScopeValue{Key: "video_threaded", Value: "true"})
	}
	if sys.Name == ps2SystemName && level == emuSpeedFastest {
		// Fastest does not wait for the display or the audio clock: ARMSX2's
		// own timing still paces the game, and a slow scene is not held to a
		// refresh or audio-buffer slot it already missed.
		values = append(values,
			raScopeValue{Key: "video_vsync", Value: "false"},
			raScopeValue{Key: "audio_sync", Value: "false"},
		)
	}
	return values
}

// emuSpeedAudioFloor is the audio_latency a config takes so the automatic
// frameskip has a buffer to watch: emuSpeedAudioFloorMs where the file holds
// a smaller number, nothing where it holds more or none (RetroArch's own 64)
// or where the console's Latency is Low or Lowest (their ceilings are a
// choice for latency). Pure but for the settings read.
func emuSpeedAudioFloor(c *Config, system, cfg string) []raScopeValue {
	switch raTuneLatencyFor(c, system) {
	case raTuneLow, raTuneLowest:
		return nil
	}
	cur, had := raConfigGet(cfg, "audio_latency")
	if !had {
		return nil
	}
	n, err := strconv.Atoi(strings.TrimSpace(cur))
	if err != nil || n <= 0 || n >= emuSpeedAudioFloorMs {
		return nil
	}
	return []raScopeValue{{Key: "audio_latency", Value: strconv.Itoa(emuSpeedAudioFloorMs)}}
}

// emuSpeedGameFile reports an options file of one game or one content folder
// (config/<core>/<name>.opt other than the core's own): someone's choice for
// those games, which a level leaves alone.
func emuSpeedGameFile(opt, core string) bool {
	dir, base := filepath.Base(filepath.Dir(opt)), filepath.Base(opt)
	for _, folder := range raTuneCoreFolders[normalizeCoreName(core)] {
		if strings.EqualFold(dir, folder) {
			return !strings.EqualFold(base, folder+".opt")
		}
	}
	return false
}

// ── Launch ───────────────────────────────────────────────────────────────

// emuSpeedFreshOptionsCore reports a core whose level JukaHub writes into a
// fresh options file it makes itself: the ones the app builds and launches
// with the level's own trades (ARMSX2 and Azahar), whose first launch on a new
// card would otherwise run them off because RetroArch writes a core's options
// file on its first exit.
func emuSpeedFreshOptionsCore(core string) bool {
	switch normalizeCoreName(core) {
	case ps2CoreName, azaharCoreName:
		return true
	}
	return false
}

// emuSpeedPrepare is the launch hook (gamelaunch_hooks.go): a RetroArch start
// on the handheld gets its console's level for this launch, and a start in
// JukaHub's own PPSSPP its ppsspp.ini values (emuspeed_ppsspp.go). It never
// blocks or fails a launch: what cannot be set is logged and the game starts
// with the emulator's own settings. Main thread.
func emuSpeedPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulation", "emulator speed: preparing the launch failed: %v", r)
		}
	}()
	if appConfig == nil || !emuSpeedSupported() {
		return
	}
	// The script the firmware will really run. A CrossMix or stock launch
	// script is a stub that names no emulator; the emulator, the core and
	// RetroArch's config are the ones its loader script names, resolved here as
	// dolphinSpeedPrepare does. Without this a launch handed the stub kept
	// RetroArch's own settings, because nothing looked like a RetroArch start.
	script := scriptForLaunch(launcher, game.Path)
	if ppssppIsManagedLauncher(script) {
		emuSpeedPPSSPPPrepare(game)
		return
	}
	if !retroArchLauncher(script) || nextuiIsPakLauncher(script) || dolphinLauncherPlays(script, game.System) {
		return // GameCube and Wii: dolphin_speed.go
	}
	level := emuSpeedLevelFor(appConfig, game.System)
	if level == emuSpeedOwn {
		return
	}
	targets := raLaunchTargets(script)
	if len(targets) == 0 {
		return
	}
	core := gameCoreFromLauncher(script, game.System)
	var set []string
	if values := emuSpeedConfigValues(appConfig, game.System, level); len(values) > 0 {
		applied := false
		floored := false
		for _, path := range targets {
			these := values
			if raw, err := os.ReadFile(path); err == nil {
				if floor := emuSpeedAudioFloor(appConfig, game.System, string(raw)); len(floor) > 0 {
					these = append(append([]raScopeValue(nil), values...), floor...)
					floored = true
				}
			}
			if _, err := raScopeApply(path, these); err != nil {
				logWarn("emulation", "emulator speed: cannot set RetroArch's settings in %s: %v", path, err)
				continue
			}
			applied = true
		}
		if applied {
			for _, v := range values {
				set = append(set, v.Key+" = "+v.Value)
			}
			if floored {
				set = append(set, "audio_latency ≥ "+strconv.Itoa(emuSpeedAudioFloorMs))
			}
			// RetroArch reads a core's override config after retroarch.cfg, so
			// a run-ahead, rewind or threaded-video switch it holds is the one
			// that counts; the level's value in retroarch.cfg would never be
			// read. The keys it already has are written there too, through the
			// same journal, as the GameCube and PS2 hooks do with their own.
			if len(targets) > 0 {
				if override := raCoreOverridePath(targets[0], core); override != "" {
					if raw, err := os.ReadFile(override); err == nil {
						var held []raScopeValue
						for _, v := range values {
							if _, has := raConfigGet(string(raw), v.Key); has {
								held = append(held, v)
							}
						}
						if len(held) > 0 {
							if _, err := raScopeApply(override, held); err != nil {
								logWarn("emulation", "emulator speed: cannot set RetroArch's settings in %s: %v", override, err)
							}
						}
					}
				}
			}
		}
	}
	if table := emuSpeedTableFor(core, level); len(table) > 0 {
		opt := raTuneCoreOptionFile(targets[0], core, game.Path)
		// The first launch of a fresh card has no options file for this core
		// yet (RetroArch writes one on the core's first exit). On the PS2 the
		// level's table then had nowhere to go: ps2LaunchPrepare's renderer
		// write, which makes the file, runs after this hook, so that first
		// game ran Fastest's trades off. Make ARMSX2's own file here so this
		// launch gets its level, and write every value into the fresh file (an
		// existing file is still only written where it has a line — a core
		// build without an option is not given one).
		fresh := false
		if opt == "" && emuSpeedFreshOptionsCore(core) {
			path, made, err := raTuneEnsureCoreOptionFile(targets[0], core, game.Path)
			switch {
			case err != nil:
				logWarn("emulation", "emulator speed: cannot make %s's options file: %v", core, err)
			case path != "":
				opt, fresh = path, made
				if made {
					logInfo("emulation", "emulator speed: made %s for this launch (RetroArch had not written one yet)", path)
				}
			}
		}
		switch {
		case opt == "":
			logInfo("emulation", "emulator speed: %s has no options file yet (RetroArch writes one when it exits); its own options this launch", core)
		case emuSpeedGameFile(opt, core):
			logInfo("emulation", "emulator speed: %s has options of its own (%s); they stay", game.Title, filepath.Base(opt))
		case normalizeCoreName(core) == ps2CoreName && ps2AccurateChosen(game.Path):
			// The last start crashed with the EE hacks on: this one runs with
			// ARMSX2's own timing (ps2_video.go).
			logInfo("emulation", "emulator speed: ARMSX2's own timing this start (the last one crashed with JukaHub's speed hacks)")
		default:
			raw, err := os.ReadFile(opt)
			if err != nil {
				logWarn("emulation", "emulator speed: cannot read %s: %v", opt, err)
				break
			}
			var values []raScopeValue
			var kept []string
			if fresh {
				values = emuSpeedValuesFresh(table)
			} else {
				values, kept = emuSpeedValues(string(raw), table)
			}
			if len(kept) > 0 {
				logInfo("emulation", "emulator speed: kept your own %s", strings.Join(kept, ", "))
			}
			if len(values) == 0 {
				break
			}
			if _, err := raScopeApply(opt, values); err != nil {
				logWarn("emulation", "emulator speed: cannot set %s's options in %s: %v", core, opt, err)
				break
			}
			for _, v := range values {
				set = append(set, v.Key+" = "+v.Value)
			}
		}
	}
	if len(set) > 0 {
		Log().Info("emulator speed for this launch", "game", game.Title, "core", core, "level", emuSpeedLabel(level), "settings", strings.Join(set, ", "))
	}
}

// ── The heavy consoles' core log ─────────────────────────────────────────

// emuSpeedProven holds the cores that played a game past the quick-exit
// window in this run of JukaHub (normalised stems).
var emuSpeedProven struct {
	mu    sync.Mutex
	cores map[string]bool
}

// emuSpeedGameExited is the Exited hook (the reaper goroutine): a RetroArch
// game that ran past gameDiagQuickExit proves its core starts here.
func emuSpeedGameExited(game libraryGame, launcher string, ranFor time.Duration, _ error) {
	if ranFor < gameDiagQuickExit || !retroArchLauncher(launcher) {
		return
	}
	core := normalizeCoreName(gameCoreFromLauncher(launcher, game.System))
	if core == "" {
		return
	}
	emuSpeedProven.mu.Lock()
	if emuSpeedProven.cores == nil {
		emuSpeedProven.cores = map[string]bool{}
	}
	emuSpeedProven.cores[core] = true
	emuSpeedProven.mu.Unlock()
}

// emuSpeedQuietCoreLog reports whether a launch's core may log warnings only:
// a heavy console's game at Fast or Fastest whose core already played here
// this run (its log is no longer needed to say why a game would not start).
// Main thread.
func emuSpeedQuietCoreLog(game libraryGame, launcher string) bool {
	if appConfig == nil || !emuSpeedSupported() || !retroArchLauncher(launcher) {
		return false
	}
	if sys, _ := raTuneSystemFor(game.System); sys.Tier != raTuneHeavy {
		return false
	}
	if emuSpeedLevelFor(appConfig, game.System) == emuSpeedOwn {
		return false
	}
	core := normalizeCoreName(gameCoreFromLauncher(launcher, game.System))
	emuSpeedProven.mu.Lock()
	defer emuSpeedProven.mu.Unlock()
	return core != "" && emuSpeedProven.cores[core]
}

// gameDiagQuietCoreLog is values with the cores' log level at warnings. Pure.
func gameDiagQuietCoreLog(values []raScopeValue) []raScopeValue {
	out := append([]raScopeValue(nil), values...)
	for i := range out {
		if out[i].Key == "libretro_log_level" {
			out[i].Value = emuSpeedQuietLogLevel
		}
	}
	return out
}

// ── Settings → Emulation ─────────────────────────────────────────────────

// emuSpeedScopeIsDolphin reports the page scoped to GameCube or Wii, whose
// Speed row is GameCube speed's.
func emuSpeedScopeIsDolphin() bool {
	return raTuneScope != "" && dolphinIsSystem(raTuneScope)
}

// emuSpeedAutoNote says what Automatic does on this chip.
func emuSpeedAutoNote() string {
	if emuSpeedSoC() == socA133P {
		return "Fastest on PSP, Dreamcast, Saturn and PS2; Fast on PlayStation, N64, DS, arcade and CD consoles; 8/16-bit consoles as they are"
	}
	return "Fast on PlayStation, N64, DS, PSP, Dreamcast, Saturn, PS2, arcade and CD consoles; 8/16-bit consoles as they are"
}

// emuSpeedLevelOptions are the three levels' stops.
func emuSpeedLevelOptions() []setOption {
	return []setOption{
		{Value: emuSpeedFastest, Label: "Fastest", Note: "Fast, plus lighter effects and detail: PSP, Dreamcast, PlayStation, DS, N64, PS2 and 3DS trade some looks or accuracy for frames"},
		{Value: emuSpeedFast, Label: "Fast", Note: "Frames skipped only when the handheld falls behind, threaded renderers on, no run-ahead or rewind on the bigger consoles"},
		{Value: emuSpeedOwn, Label: "Emulators' own", Note: "Only what you set in RetroArch's Core Options"},
	}
}

// emuSpeedConsoleOptions are one console's stops: Default (what All consoles
// gives it on this chip), then the levels.
func emuSpeedConsoleOptions(c *Config, system string) []setOption {
	sys, _ := raTuneSystemFor(system)
	eff := emuSpeedSetting(c)
	if eff == emuSpeedAuto {
		eff = emuSpeedAutoLevel(sys.Tier, emuSpeedSoC())
	}
	return append([]setOption{{Value: "", Label: "Default · " + emuSpeedLabel(eff), Note: raTuneDefaultNote}}, emuSpeedLevelOptions()...)
}

func emuSpeedOptions(c *Config) []setOption {
	switch {
	case emuSpeedScopeIsDolphin():
		return dolphinSpeedSettingsRow().Options(c)
	case raTuneScope != "":
		return emuSpeedConsoleOptions(c, raTuneScope)
	}
	return append([]setOption{{Value: emuSpeedAuto, Label: "Auto", Note: emuSpeedAutoNote()}}, emuSpeedLevelOptions()...)
}

// emuSpeedStored is the scope's stored choice ("" for a console that follows
// All consoles).
func emuSpeedStored(c *Config) string {
	switch {
	case emuSpeedScopeIsDolphin():
		return dolphinSpeedFrom(c)
	case raTuneScope == "":
		return emuSpeedSetting(c)
	}
	return emuSpeedConsole(c, raTuneScope)
}

// emuSpeedDetail is the row's second line. Cheap: drawn every frame.
func emuSpeedDetail(c *Config) string {
	switch {
	case emuSpeedScopeIsDolphin():
		return dolphinSpeedDetail(c) + " · the same setting as GameCube speed"
	case raTuneScope == "":
		return "What the emulators trade for frames · Auto goes by console and chip"
	}
	switch emuSpeedLevelFor(c, raTuneScope) {
	case emuSpeedFastest:
		return raTuneScope + " games only · Fastest: speed before looks"
	case emuSpeedFast:
		return raTuneScope + " games only · Fast: frames skipped only when it falls behind"
	}
	return raTuneScope + " games only · the emulators' own settings"
}

// emuSpeedSettingsRow is the Emulation page's Speed row (ratuning_settings.go),
// scoped like Audio quality.
func emuSpeedSettingsRow() setRow {
	return setRow{
		ID: "raTuneSpeed", Label: "Speed", Kind: setKindChoice,
		Visible: func(*Config) bool {
			return emuSpeedSupported() && (!emuSpeedScopeIsDolphin() || dolphinSoC() != "")
		},
		Detail:  emuSpeedDetail,
		Options: emuSpeedOptions,
		Current: func(c *Config) int { return raTuneOptionIndex(emuSpeedOptions(c), emuSpeedStored(c)) },
		Choose: func(c *Config, value string) {
			if emuSpeedScopeIsDolphin() {
				dolphinSpeedSettingsRow().Choose(c, value)
				return
			}
			value = normaliseEmuSpeed(value)
			if raTuneScope != "" && value == emuSpeedAuto {
				value = ""
			}
			if raTuneScope == "" && value == "" {
				value = emuSpeedAuto
			}
			setStoreString(c, raTuneScopedKey(emuSpeedKey, "speed"), value)
			label := emuSpeedLabel(value)
			if value == "" {
				label = "Default"
			}
			raTuneScopedToast("Speed", label+" · from the next game")
		},
	}
}

const ps2AllCoresKey = "ps2AllCores"

// ps2AllCores reports whether a PS2 launch may use every core. It is on by
// default: the A523 has eight, and an emulator that can use them should not
// be held to the four fast ones by the heavy-game boost. A player who finds a
// game faster when the scheduler keeps the main thread on the fast cluster
// can turn it off.
func ps2AllCores(c *Config) bool {
	if c == nil {
		return true
	}
	return customBool(c.Variables.Custom, ps2AllCoresKey, true)
}

// ps2AllCoresSettingsRow is the Smart Pro S's "PS2 all cores" switch, next to
// the PS2 speed row.
func ps2AllCoresSettingsRow() setRow {
	return setRow{
		ID: "ps2AllCores", Label: "PS2 uses all cores", Kind: setKindToggle,
		Visible: func(c *Config) bool { return DetectDevice() == DeviceTrimuiSmartProS && ps2Enabled(c) },
		Detail: func(*Config) string {
			if ps2AllCores(appConfig) {
				return "On · ARMSX2 may run on all eight A523 cores"
			}
			return "Off · the heavy-game boost holds ARMSX2 to the four fast cores"
		},
		Get: ps2AllCores,
		Set: func(c *Config, on bool) {
			setStoreBool(c, ps2AllCoresKey, on)
			setToast("PS2 uses all cores: " + setOnOff(on) + " · from the next game")
		},
	}
}

// ps2SpeedSettingsRow is Settings → Games & emulators → "PS2 speed", under
// "PS2 emulator": the PlayStation 2's own Speed (the Emulation page's row with
// PlayStation 2 picked, the same key), beside the switches it belongs with,
// as GameCube speed sits under GameCube & Wii.
func ps2SpeedSettingsRow() setRow {
	options := func(c *Config) []setOption { return emuSpeedConsoleOptions(c, ps2SystemName) }
	return setRow{
		ID: "ps2Speed", Label: "PS2 speed", Kind: setKindChoice,
		Visible: func(c *Config) bool { return ps2SoC() != "" && ps2Enabled(c) },
		Detail: func(c *Config) string {
			// The CPU clock is the row below's, and it says what it is doing: a
			// pinned rate is never described as the level's 50%.
			pinned := ps2EEClockFrom(c) != ps2EEClockAuto
			switch emuSpeedLevelFor(c, ps2SystemName) {
			case emuSpeedFastest:
				if pinned {
					return "Fastest · the GS at its cheapest (no mipmaps, nearest textures, minimum blending, progressive patches), both VUs threaded and maximum cycle skip; the emulated EE at the clock you pinned"
				}
				return "Fastest · the GS at its cheapest (no mipmaps, nearest textures, minimum blending, progressive patches), both VUs threaded, maximum cycle skip and the emulated EE at 50%"
			case emuSpeedFast:
				if pinned {
					return "Fast · no run-ahead or rewind; the PS2's own timing, with the CPU clock you pinned"
				}
				return "Fast · no run-ahead or rewind; the PS2's own timing"
			}
			if pinned {
				return "ARMSX2's own settings, with the CPU clock you pinned · nothing else changes"
			}
			return "ARMSX2's own settings · JukaHub changes none"
		},
		Options: options,
		Current: func(c *Config) int { return raTuneOptionIndex(options(c), emuSpeedConsole(c, ps2SystemName)) },
		Choose: func(c *Config, value string) {
			value = normaliseEmuSpeed(value)
			if value == emuSpeedAuto {
				value = ""
			}
			setStoreString(c, raTuneConsoleKey(ps2SystemName, "speed"), value)
			setToast("PS2 speed: " + emuSpeedLabel(emuSpeedLevelFor(c, ps2SystemName)) + " · from the next game")
		},
	}
}

// ── The PS2's CPU underclock ─────────────────────────────────────────────
//
// ARMSX2's own EE Cycle Rate (armsx2_ee_cycle_rate in Main.cpp: 50%|60%|75%|
// 100%|130%|180%|300%, 100% the default) is the one speed lever its option
// table has that the levels do not take. Its own words:
//
//	"Underclocks or overclocks the emulated Emotion Engine. Below 100% speeds
//	 up emulation but can cause stutter or breakage."
//
// A level of its own writes it only where the player has not said otherwise:
// since 2026-12-07 (Juka, "focus on raw performance even if graphics dont look
// good") PS2 speed's Fastest level underclocks the emulated EE to 50% by
// itself, and the row below pins a rate for every level, "Automatic" leaves
// the level to choose, and "100%" pins the PS2's own clock even at Fastest.
// Fast and Emulators' own keep PCSX2's stock timing: the emulated CPU's clock
// is what a PS2 game's speed, physics and audio sync are built on, and PCSX2
// prints "Cycle rate/skip is not at default, this may crash or make games run
// too slow" over it, so only the level that already trades the whole picture
// for frames spends it by default.
//
// The launch writes the rate for that launch only (raScopeApply puts the file
// back when RetroArch exits), so turning the level down again restores the
// core's own timing. A value the player sets in RetroArch's Core Options is
// written over only while they have chosen a rate here.
const (
	ps2EEClockKey = "ps2EEClockRate"
	// ps2EEClockAuto lets PS2 speed choose: 50% at Fastest, the PS2's own
	// clock at Fast and Emulators' own.
	ps2EEClockAuto = "auto"
	// ps2EEClockStock is the emulated EE at the PS2's own clock.
	ps2EEClockStock = "100%"
	// ps2EEClockFastest is the rate the Fastest level underclocks to: half
	// the EE's cycles, ARMSX2's lowest underclock below 100%.
	ps2EEClockFastest = "50%"
)

// ps2EEClockRates is the row's order: the level's own choice, the core's own
// clock, then two underclocks its table offers (60% is left out).
var ps2EEClockRates = []string{ps2EEClockAuto, ps2EEClockStock, "75%", ps2EEClockFastest}

// ps2EEClockFrom reads the setting: the level's own choice when unset or
// unknown.
func ps2EEClockFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, ps2EEClockKey); ok {
			v = strings.TrimSpace(v)
			if slices.Contains(ps2EEClockRates, v) {
				return v
			}
		}
	}
	return ps2EEClockAuto
}

// ps2EEClockValue is the rate a pinned row writes, nothing when the level
// chooses. A pinned "100%" is a real write: it is how a player keeps the
// PS2's own clock at Fastest. Pure but for the settings read.
func ps2EEClockValue(c *Config) []raScopeValue {
	if rate := ps2EEClockFrom(c); rate != ps2EEClockAuto {
		return []raScopeValue{{Key: "armsx2_ee_cycle_rate", Value: rate}}
	}
	return nil
}

// ps2EEClockLaunchRate is the EE clock this launch runs at: the rate the
// player pinned, or the level's own — Fastest underclocks, Fast and
// Emulators' own keep the PS2's clock.
func ps2EEClockLaunchRate(c *Config, level string) string {
	if rate := ps2EEClockFrom(c); rate != ps2EEClockAuto {
		return rate
	}
	if level == emuSpeedFastest {
		return ps2EEClockFastest
	}
	return ps2EEClockStock
}

// ── The PS2's cycle skip ────────────────────────────────────────────────
//
// ARMSX2 has no video frameskip: its option table (Main.cpp) has no frame-skip
// entry, and RetroArch skips frames only while fast-forwarding, so a PS2 game
// that falls behind cannot drop frames the way Dolphin can. What the core does
// offer is EE Cycle Skip (armsx2_ee_cycle_skip: disabled|mild|moderate|maximum,
// disabled the default), PCSX2's "do less on the emulated CPU when it falls
// behind" lever. Its own words:
//
//	"Makes the emulated EE skip cycles. Helps games with obvious VU-driven
//	 slowdown; can cause false FPS readings and breakage."
//
// It is the closest thing this core has to a frameskip — the game keeps its
// speed and the emulated work is dropped — a speed hack, not a picture trade,
// so it is a row of its own beside the underclock, written for one launch
// only. Automatic has Fastest run the core's maximum; below Fastest the
// frameskip governor chooses by measured shortfall; Off pins it off. The
// accurate-timing retry
// (ps2_video.go) puts it back to disabled with the stock clock: a retry exists
// because the fast options broke the picture.
const (
	ps2CycleSkipKey  = "ps2CycleSkip"
	ps2CycleSkipAuto = "auto"
	ps2CycleSkipOff  = "disabled"
)

// ps2CycleSkipRates are the core's own values, in the governor's order.
var ps2CycleSkipRates = []string{ps2CycleSkipOff, "mild", "moderate", "maximum"}

// ps2CycleSkipModes is the row's order: Automatic first, then a pinned core
// value. Off pins the core's own value even when PS2 speed is Fastest.
var ps2CycleSkipModes = []string{ps2CycleSkipAuto, ps2CycleSkipOff, "mild", "moderate", "maximum"}

// ps2CycleSkipForLevel names the table's value for a frameskip level: 0 is
// disabled, 1 mild, 2 moderate, 3 maximum (the governor's scale). A level
// past the table gets the core's maximum.
func ps2CycleSkipForLevel(level int) string {
	if level <= 0 {
		return ps2CycleSkipOff
	}
	if level >= len(ps2CycleSkipRates) {
		return ps2CycleSkipRates[len(ps2CycleSkipRates)-1]
	}
	return ps2CycleSkipRates[level]
}

// ps2CycleSkipFrom reads the setting: Automatic when unset or unknown.
func ps2CycleSkipFrom(c *Config) string {
	if c != nil {
		if v, ok := customString(c.Variables.Custom, ps2CycleSkipKey); ok {
			v = strings.ToLower(strings.TrimSpace(v))
			if slices.Contains(ps2CycleSkipModes, v) {
				return v
			}
		}
	}
	return ps2CycleSkipAuto
}

// ps2CycleSkipValue is the option a pinned row writes; nothing for Automatic
// (the launch hook chooses) or Off (the hook pins the core's disabled value).
// Pure but for the settings read.
func ps2CycleSkipValue(c *Config) []raScopeValue {
	v := ps2CycleSkipFrom(c)
	if v == ps2CycleSkipAuto || v == ps2CycleSkipOff {
		return nil
	}
	return []raScopeValue{{Key: "armsx2_ee_cycle_skip", Value: v}}
}

// ps2CPUTradesPrepare is the launch hook that writes the PS2 CPU trades the
// player chose — the underclock and the cycle skip — into the options file
// RetroArch reads for the core, for this launch only. It never blocks or fails
// a launch. Main thread.
func ps2CPUTradesPrepare(launcher string, game libraryGame) {
	defer func() {
		if r := recover(); r != nil {
			logWarn("emulation", "PS2 CPU underclock: preparing the launch failed: %v", r)
		}
	}()
	// The script the firmware runs, not the stub it was handed (see
	// emuSpeedPrepare): only the script names ARMSX2 and its options file.
	script := scriptForLaunch(launcher, game.Path)
	if appConfig == nil || ps2SoC() == "" || !retroArchLauncher(script) || nextuiIsPakLauncher(script) {
		return
	}
	if !ps2LauncherPlays(script, game.System) {
		return
	}
	level := emuSpeedLevelFor(appConfig, ps2SystemName)
	// The level's own underclock: with the row on Automatic, Fastest runs the
	// emulated EE at 50% and every other level (and a crash retry, whose
	// accurate start ps2AccuratePrepare writes after this hook) keeps the
	// PS2's clock. A rate the player pinned is ps2EEClockValue's and is never
	// replaced here.
	clock := ps2EEClockValue(appConfig)
	if len(clock) == 0 && !ps2AccurateChosen(game.Path) {
		if rate := ps2EEClockLaunchRate(appConfig, level); rate != ps2EEClockStock {
			clock = []raScopeValue{{Key: "armsx2_ee_cycle_rate", Value: rate}}
			logInfo("emulation", "PS2 CPU trades: PS2 speed's Fastest level runs the emulated EE at %s for this launch", rate)
		}
	}
	optPath := ps2OptionsPath(script, game.Path)
	var cycleSkip []raScopeValue
	skip := ps2CycleSkipFrom(appConfig)
	switch {
	case skip == ps2CycleSkipOff:
		// A pinned Off must beat a Fastest launch's automatic maximum.
		cycleSkip = []raScopeValue{{Key: "armsx2_ee_cycle_skip", Value: ps2CycleSkipOff}}
	case skip != ps2CycleSkipAuto:
		cycleSkip = []raScopeValue{{Key: "armsx2_ee_cycle_skip", Value: skip}}
	case level == emuSpeedFastest && !ps2AccurateChosen(game.Path):
		// Fastest takes the core's maximum cycle skip when the options file
		// still holds ARMSX2's own default. A value the player set in Core
		// Options is theirs and stays.
		if optPath != "" {
			if raw, err := os.ReadFile(optPath); err == nil {
				cur, had := raConfigGet(string(raw), "armsx2_ee_cycle_skip")
				if !had || strings.TrimSpace(cur) == "" || emuSpeedIsDefault(cur, []string{ps2CycleSkipOff}) {
					cycleSkip = []raScopeValue{{Key: "armsx2_ee_cycle_skip", Value: "maximum"}}
					logInfo("emulation", "PS2 CPU trades: Fastest runs ARMSX2's maximum cycle skip for this launch")
				}
			}
		}
	case level != emuSpeedOwn && !ps2AccurateChosen(game.Path):
		// Below Fastest, a game whose own measured runs were late gets the cycle
		// skip its shortfall asks for — mild for a dip, up to maximum for a game
		// far below its rate — for this launch. An explicit value above is the
		// player's and is never replaced, "Emulators' own" is left alone, and a
		// crash retry keeps the core's own timing.
		if lvl := frameskipAutoLevel(game.Path); lvl > 0 {
			value := ps2CycleSkipForLevel(lvl)
			cycleSkip = []raScopeValue{{Key: "armsx2_ee_cycle_skip", Value: value}}
			logInfo("emulation", "PS2 CPU trades: %s measured below full speed; %s cycle skip for this launch", game.Title, value)
		}
	}
	values := append(clock, cycleSkip...)
	if len(values) == 0 {
		return
	}
	if optPath == "" {
		logInfo("emulation", "PS2 CPU trades: no options file to set them in; ARMSX2's own settings this launch")
		return
	}
	if _, err := raScopeApply(optPath, values); err != nil {
		logWarn("emulation", "PS2 CPU trades: cannot set them in %s: %v", optPath, err)
		return
	}
	set := make([]string, 0, len(values))
	for _, v := range values {
		set = append(set, v.Key+" = "+v.Value)
	}
	Log().Info("PS2 CPU trades for this launch", "game", game.Title, "settings", strings.Join(set, ", "))
}

// ps2CycleSkipSettingsRow is "PS2 cycle skip", under "PS2 CPU underclock":
// the core's own answer to a game that falls behind, off by default.
func ps2CycleSkipSettingsRow() setRow {
	return setRow{
		ID: ps2CycleSkipKey, Label: "PS2 cycle skip", Kind: setKindChoice,
		Visible: func(c *Config) bool { return ps2SoC() != "" && ps2Enabled(c) },
		Detail: func(c *Config) string {
			switch rate := ps2CycleSkipFrom(c); rate {
			case ps2CycleSkipAuto:
				return "Automatic · Maximum while PS2 speed is Fastest; below Fastest, a measured frameskip shortfall adds it; pick a value to pin it"
			case ps2CycleSkipOff:
				return "Off · pinned off at every level: even Fastest writes no cycle skip"
			default:
				return rate + " · the emulated EE skips cycles when it falls behind: faster, and a VU-timed game can break"
			}
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: ps2CycleSkipAuto, Label: "Automatic", Note: "PS2 speed chooses: Fastest runs ARMSX2's maximum cycle skip, lower levels leave it to the measured frameskip shortfall; a value you set in Core Options stays"},
				{Value: ps2CycleSkipOff, Label: "Off", Note: "Pinned off at every level, even Fastest: the emulated EE keeps its full cycle budget"},
				{Value: "mild", Label: "Mild", Note: "A few emulated EE cycles skipped: the smallest gain, for a game that only dips in busy scenes"},
				{Value: "moderate", Label: "Moderate", Note: "More cycles skipped: a bigger gain in VU-bound games, and more chance of a timing glitch"},
				{Value: "maximum", Label: "Maximum", Note: "The most the core skips: the biggest gain, and ARMSX2 warns it can break games and misreport the FPS"},
			}
		},
		Current: func(c *Config) int { return slices.Index(ps2CycleSkipModes, ps2CycleSkipFrom(c)) },
		Choose: func(c *Config, value string) {
			value = strings.ToLower(strings.TrimSpace(value))
			if !slices.Contains(ps2CycleSkipModes, value) {
				value = ps2CycleSkipAuto
			}
			setStoreString(c, ps2CycleSkipKey, value)
			label := value
			if value == ps2CycleSkipAuto {
				label = "Automatic"
			} else if value == ps2CycleSkipOff {
				label = "Off"
			}
			setToast("PS2 cycle skip: " + label + " · from the next game")
		},
	}
}

// ps2EEClockSettingsRow is "PS2 CPU underclock", under "PS2 speed": the
// emulated EE's clock, Automatic by default so the Fastest level can spend it.
func ps2EEClockSettingsRow() setRow {
	return setRow{
		ID: ps2EEClockKey, Label: "PS2 CPU underclock", Kind: setKindChoice,
		Visible: func(c *Config) bool { return ps2SoC() != "" && ps2Enabled(c) },
		Detail: func(c *Config) string {
			rate := ps2EEClockFrom(c)
			if rate == ps2EEClockAuto {
				return "Automatic · 50% while PS2 speed is Fastest, the PS2's own clock at Fast and Emulators' own; pick a rate to hold it"
			}
			if rate == ps2EEClockStock {
				return "100% · the PS2's own clock, pinned: PS2 speed's Fastest level does not underclock it"
			}
			return rate + " · ARMSX2's EE below its own clock at every speed level: faster, and a timing-sensitive game can stutter or break"
		},
		Options: func(*Config) []setOption {
			return []setOption{
				{Value: ps2EEClockAuto, Label: "Automatic", Note: "PS2 speed chooses: Fastest runs the emulated EE at 50%, Fast and Emulators' own keep the PS2's clock. The rate is written for one launch and put back when RetroArch exits"},
				{Value: ps2EEClockStock, Label: "100%", Note: "The PS2's own clock at every level, pinned: Fastest's picture trades and cycle skip without the CPU underclock, so no game's timing is affected"},
				{Value: "75%", Label: "75%", Note: "Three quarters of the emulated EE's cycles at every level: a real gain in CPU-bound scenes; a game that times itself can stutter"},
				{Value: ps2EEClockFastest, Label: "50%", Note: "Half the emulated EE's cycles: Fastest's own clock trade, and the most likely to break a game's timing or audio sync"},
			}
		},
		Current: func(c *Config) int { return slices.Index(ps2EEClockRates, ps2EEClockFrom(c)) },
		Choose: func(c *Config, value string) {
			if !slices.Contains(ps2EEClockRates, value) {
				value = ps2EEClockAuto
			}
			setStoreString(c, ps2EEClockKey, value)
			label := value
			if value == ps2EEClockAuto {
				label = "Automatic · 50% at Fastest"
			}
			setToast("PS2 CPU underclock: " + label + " · from the next game")
		},
	}
}
