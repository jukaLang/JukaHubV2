# Core option declarations

`player/testdata/coreoptions.json` is the ground truth `player/coreoptions_test.go`
checks this app's emulator option writes against: every option key the ARMSX2,
Dolphin and Azahar libretro cores declare, with the values each one accepts.

It is not typed by hand. `extract.py` reads the cores' own sources:

| Core | Source | Table |
| --- | --- | --- |
| ARMSX2 | `ARMSX2/ARMSX2`: `pcsx2-libretro/Main.cpp` | `kCoreVariables` — the `retro_variable` list the core registers |
| Dolphin | `libretro/dolphin`: `Source/Core/DolphinLibretro/Common/Options.h` and `Options.cpp` | `option_defs` (`retro_core_option_v2_definition`), keys from the header's `constexpr const char ...[]` |
| Azahar | `azahar-emu/azahar`: `src/citra_libretro/core_settings.cpp` | `option_definitions` (`retro_core_option_v2_definition`); keys are `"citra_" + the HKeys name`, resolved through the file's own `config::` constants |

Azahar is the Citra fork (`azahar_handheld.go` is the seam that plays 3DS games
through it); a hand-installed Citra registers the same `citra_*` options, so the
one table checks both.

ARMSX2 is the repository the app downloads its releases from
(`ps2_setup.go`), so its `master` is the build the handheld runs.

## Regenerating after a core update

```sh
git clone --filter=blob:none https://github.com/ARMSX2/ARMSX2 /tmp/ARMSX2
git -C /tmp/ARMSX2 checkout <commit>
git clone --filter=blob:none https://github.com/libretro/dolphin /tmp/dolphin
git -C /tmp/dolphin checkout <commit>
git clone --filter=blob:none https://github.com/azahar-emu/azahar /tmp/azahar
git -C /tmp/azahar checkout <commit>

python3 tools/core-options/extract.py \
  /tmp/ARMSX2/pcsx2-libretro/Main.cpp \
  /tmp/dolphin/Source/Core/DolphinLibretro/Common/Options.h \
  /tmp/dolphin/Source/Core/DolphinLibretro/Common/Options.cpp \
  /tmp/azahar/src/citra_libretro/core_settings.cpp \
  <ARMSX2 commit> <dolphin commit> <azahar commit> \
  > player/testdata/coreoptions.json
```

Then run `go test -run TestCoreOption ./player`. A new failure means the app
writes something the core no longer declares (or accepts): fix the app, or, if
the value is a deliberate subset, update the check. `#if`/`#elif` branches (the
renderers a build compiles in) contribute the union of their value lists; the
exception is a whole definition guarded by `#ifdef __APPLE__`, which the
extractor drops because the handheld's Linux build does not compile it (the
core's Disable Mipmapping is macOS-only), so a write for it would be a line no
core reads.

Azahar's reader takes the whole `option_definitions` list: each definition's
first field (`config::cpu::use_cpu_jit`) resolves through the `config::`
namespace constants earlier in the same file to `citra_use_cpu_jit`, its value
pairs give the accepted values (a `config::enabled`/`config::disabled` pair is
the string it names), and the definition's last bare field is the default. The
`#ifndef IOS` / `#ifdef ENABLE_VULKAN` / `#ifdef ENABLE_OPENGL` lines are dropped
and their content kept, the same union the other two tables take: both renderer
branches are builds the core ships. This is how the app's
`citra_texture_sampling = "Nearest Neighbor"` was caught — the core declares
`GameControlled`, `NearestNeighbor` and `Linear`, and "Nearest Neighbor" is only
the label it shows, so the write left the core on its default.

One option takes its *values* from the architecture: Dolphin's Main.Core CPU
Core is `#if defined(_M_X86_64)` JIT64, `_M_ARM_32` none, `_M_ARM_64` JITARM64
(default), `#else` the cached interpreter. Every handheld this app installs a
core on is aarch64, so the extractor resolves that branch (`arch_macros`) and
the file declares `0`, `4`, `5` with `4` as the default — not the union with
JIT64's `1`, which an aarch64 core does not accept, and not the interpreter
list alone, which would make the app's own JIT write look undeclared.
`TestDolphinDeclarationsCarryTheAarch64JIT` fails if it regresses.

Only the declarations are stored, not the cores' sources: the JSON names the
repository, commit and file for each table, and the extractor is the recipe.
