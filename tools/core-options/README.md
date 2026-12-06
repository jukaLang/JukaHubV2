# Core option declarations

`player/testdata/coreoptions.json` is the ground truth `player/coreoptions_test.go`
checks this app's emulator option writes against: every option key the ARMSX2
and Dolphin libretro cores declare, with the values each one accepts.

It is not typed by hand. `extract.py` reads the cores' own sources:

| Core | Source | Table |
| --- | --- | --- |
| ARMSX2 | `ARMSX2/ARMSX2`: `pcsx2-libretro/Main.cpp` | `kCoreVariables` — the `retro_variable` list the core registers |
| Dolphin | `libretro/dolphin`: `Source/Core/DolphinLibretro/Common/Options.h` and `Options.cpp` | `option_defs` (`retro_core_option_v2_definition`), keys from the header's `constexpr const char ...[]` |

ARMSX2 is the repository the app downloads its releases from
(`ps2_setup.go`), so its `master` is the build the handheld runs.

## Regenerating after a core update

```sh
git clone --filter=blob:none https://github.com/ARMSX2/ARMSX2 /tmp/ARMSX2
git -C /tmp/ARMSX2 checkout <commit>
git clone --filter=blob:none https://github.com/libretro/dolphin /tmp/dolphin
git -C /tmp/dolphin checkout <commit>

python3 tools/core-options/extract.py \
  /tmp/ARMSX2/pcsx2-libretro/Main.cpp \
  /tmp/dolphin/Source/Core/DolphinLibretro/Common/Options.h \
  /tmp/dolphin/Source/Core/DolphinLibretro/Common/Options.cpp \
  <ARMSX2 commit> <dolphin commit> \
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

Only the declarations are stored, not the cores' sources: the JSON names the
repository, commit and file for each table, and the extractor is the recipe.
