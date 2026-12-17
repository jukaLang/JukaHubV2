# PPSSPP JuggyMcNutty fork integration (optional source)

JukaHub's own PPSSPP build (1.20.3, SDL2, tg5040) remains the default and is
unchanged. The JuggyMcNutty PPSSPP 2.0 fork is an optional second source.

## Fork release
- Repo: JuggyMcNutty/ppsspp-powervr-handhelds
- Tag: v2.0.1-trimui.1
- Asset: ppsspp-powervr-handhelds-v2.0.1-trimui.1.zip
- Binary: Emu/PSP/PPSSPPSDL_TrimUI (MinUI/NextUI pak layout)
- Version parsed by ppssppForkVersionFromTag (2.0.1)

## Required installer changes (not yet wired)
1. Download the fork zip into a separate staging folder (not the JukaHub build folder).
2. Extract and use ppssppDiscoverLayout to locate binary and assets.
3. Install into a separate build folder so the two builds never clobber each other.
4. Add a separate launcher path (PPSSPPSDL_TrimUI) and config/resume paths.
5. Expose a setting to choose between JukaHub's build and the fork.
6. Device testing on TrimUI firmware is required; not done here.

## Deferred
- Device/hardware verification.
- Resume-on-request SIGUSR1 support (JukaHub's own change) may not be in the fork.
