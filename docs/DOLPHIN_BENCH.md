# Dolphin host benchmark

`player/native/dolphin-bench.py` runs a real libretro Dolphin core headless
under Xvfb and Mesa's llvmpipe, pinned to four CPUs, with a fixed number of
emulated frames. It is a **host** benchmark: it cannot measure an A133P, a
PowerVR GE8300 or the Smart Pro's frame pacing. It is here so a change can be
compared before it reaches a card, not to turn an x86 number into a handheld
claim.

## What it needs

On a Linux/WSL Ubuntu host:

```sh
sudo apt install retroarch xvfb mesa-utils \
  libgl1-mesa-dri libglx-mesa0 libegl-mesa0
```

Set `DOLPHIN_BENCH_ROOT` (default `/tmp/dolphinbench`) to a folder with:

- `core/dolphin_libretro.so` — or pass `DOLPHIN_BENCH_CORE`.
- `game/CubedCube.dol` — the GPL CubedCube homebrew release
  (`https://github.com/valdessa/CubedCube/releases/download/GameOver2025/CubedCube.dol`).
- `system/` — Dolphin's `Sys` folder, from a Dolphin release's `Dolphin.zip`.
- `retroarch.cfg` — a RetroArch config; the harness only changes
  `video_threaded` and `audio_enable` in it for the flag profiles.

The harness writes each run's `dolphin-emu.opt`, starts RetroArch with
`--max-frames=600` and then `--max-frames=1200`, and reports
`fps = 600 / (t1200 - t600)`, which removes the constant process, shader and
boot cost from both runs. It takes a screenshot at the end of the 1200-frame
run.

```sh
python3 player/native/dolphin-bench.py stock stale_cpu extreme_clean
```

`DOLPHIN_BENCH_REPS` changes the interleaved repetition count (default 2).
`stale_cpu` is the current Extreme options plus the five slow correctness values
the safety cleanup now clears (exact CPU cache, MMU, no fastmem, DSP
interpreter, wait for shaders), i.e. an old or hand-edited `.opt`;
`extreme_clean` is the app's current table. `stock_interp` uses the cached
interpreter instead of the JIT; it is a comparison of CPU modes, not a playable
profile.

## Measured 2026-12-07

Host: x86_64, WSL Ubuntu 24.04, 8 logical CPUs, RetroArch 1.18.0, Mesa
llvmpipe, a libretro/dolphin built in Release, four CPUs
(`taskset -c 0-3`) and `nice -n 19`. CubedCube rendered to gameplay in every
captured screenshot; the core loaded and answered.

| Profile | FPS | Frame time |
| --- | ---: | ---: |
| stock | 27.011 | 37.02 ms |
| Extreme (current app table) | 26.639 | 37.54 ms |
| stock cached interpreter | 24.724 | 40.45 ms |

The host is GPU-bound: the CPU/JIT modes and the frame-skipping options move it
by only a few percent, and the two app profiles are within run-to-run noise.
**This table is not the reported 1.87 FPS baseline and does not show a target
speedup.** The 1.87 FPS published by the app's own command-port probe and the
game's intro can only be measured on the Smart Pro with that game.

### The JIT-safety comparison

The same harness, one clean interleaved rep, with the current Extreme options:

| Profile | FPS | Frame time |
| --- | ---: | ---: |
| `stale_cpu` (old correctness values) | 25.251 | 39.60 ms |
| `extreme_clean` (app safety cleanup) | 26.691 | 37.47 ms |

The cleanup is **+1.44 FPS / +5.7%** on this host. It is a CPU-side check, not a
handheld result: the A133P's JITARM64, its memory path and its GPU are not this
x86_64/llvmpipe machine, and no intro-bearing GameCube title was available.

A first run of the same harness overlapped a Dolphin build and produced
inflated/contaminated medians (one 1200-frame run took 60 s); those results are
discarded, and the table above is a clean one-rep run with no other build or
test running.
