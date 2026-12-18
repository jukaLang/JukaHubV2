# PPSSPP JuggyMcNutty fork integration

JukaHub's own PPSSPP for the tg5040 (PowerVR) handhelds is JuggyMcNutty's
PPSSPP 2.0 build (`JuggyMcNutty/ppsspp-powervr-handhelds`). It is read from
the repository's newest release; the asset is named after the release tag
(`ppsspp-powervr-handhelds-<tag>.zip`). No version is pinned.

- Binary: `Emu/PSP/PPSSPPSDL_TrimUI` (MinUI/NextUI pak layout, device family
  binary mapped to `tg5040` by `ppssppFamilyBinary`)
- Assets: `Emu/PSP/assets`, working folder `Emu/PSP`
- Suggested configs: `Emu/PSP/default_configs/SYSTEM/ppsspp-<model>.ini`
  (taken on a first install for `ppsspp-SmartPro.ini`, `ppsspp-Brick.ini`
  and `ppsspp-BrickPro.ini`)
- Graphics: Vulkan through its own SDL3 `pvrfb` driver (`mali` alias), so
  `ppssppPrepareHome` leaves its back end alone; only the 1.20 builds on the
  firmware's SDL2 get the OpenGL repair
- Resume: the fork does not carry JukaHub's save-on-request change (its
  SIGUSR1 saves to PPSSPP's own slot). The card's "Resume PSP games after a
  power off" installs JukaHub's own 1.20.3 build from the `ppsspp-tg5040`
  release (`PPSSPP-tg5040.zip`, `save-on-request` in its notes) as a
  separate source (`jukahub-resume-<version>-<sha8>`), and auto-update does
  not switch away from a build that can save a game to one that cannot.

## Deferred

- Device/hardware verification of the 2.0 build inside JukaHub.
- Save-on-request support in the fork itself (then the separate 1.20.3 build
  is no longer needed).
