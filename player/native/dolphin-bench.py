#!/usr/bin/env python3
"""Headless Dolphin measurement harness.

Runs a real libretro Dolphin core on a legal GameCube homebrew DOL under
Xvfb/llvmpipe, constrained to four CPUs.  The 600/1200-frame pair removes the
constant process, shader-compile and boot cost from the reported frame rate:
    fps = (frames1200 - frames600) / (wall1200 - wall600)
"""
import json
import os
import shutil
import statistics
import subprocess
import sys
import time
from pathlib import Path

ROOT = Path(os.environ.get("DOLPHIN_BENCH_ROOT", "/tmp/dolphinbench"))
CORE = Path(os.environ.get("DOLPHIN_BENCH_CORE", str(ROOT / "core" / "dolphin_libretro.so")))
DOL = ROOT / "game" / "CubedCube.dol"
CONFIG = ROOT / "retroarch.cfg"
RA = shutil.which("retroarch") or "/usr/bin/retroarch"

# x86_64 Dolphin's option spelling.  The handheld's aarch64 core uses "4" for
# JITARM64; the test host has JIT64 as "1".
BASE = {
    "dolphin_cpu_core": "1",
    "dolphin_renderer": "Hardware",
    "dolphin_main_cpu_thread": "enabled",
    "dolphin_vi_skip": "disabled",
    "dolphin_cpu_clock_rate": "1.00",
    "dolphin_efb_scale": "1",
}

CURRENT = dict(BASE)
CURRENT.update({
    "dolphin_cpu_clock_rate": "0.80",
    "dolphin_shader_compilation_mode": "3",
    "dolphin_skip_dupe_frames": "enabled",
    "dolphin_defer_efb_copies": "enabled",
    "dolphin_efb_scaled_copy": "disabled",
    "dolphin_texture_cache_accuracy": "128",
    "dolphin_precision_frame_timing": "disabled",
    "dolphin_efb_access_enable": "disabled",
    "dolphin_gpu_texture_decoding": "enabled",
    "dolphin_immediate_xfb": "enabled",
    "dolphin_efb_to_vram": "enabled",
    "dolphin_fast_disc_speed": "enabled",
    "dolphin_rush_presentation": "enabled",
    "dolphin_force_texture_filtering_mode": "1",
    "dolphin_anti_aliasing": "0",
    "dolphin_max_anisotropy": "0",
    "dolphin_efb_access_defer_invalidation": "enabled",
    "dolphin_call_back_audio_method": "2",
    "dolphin_disable_fog": "enabled",
    "dolphin_efb_emulate_format_changes": "disabled",
    "dolphin_sync_gpu": "disabled",
    "dolphin_dsp_hle": "enabled",
    "dolphin_osd_enabled": "disabled",
})

CLEAN = dict(CURRENT)
CLEAN.update({
    # The JIT/MMU correctness switches a stale or hand-edited .opt can leave on.
    "dolphin_main_accurate_cpu_cache": "disabled",
    "dolphin_fastmem": "enabled",
    "dolphin_main_mmu": "disabled",
    "dolphin_dsp_jit": "enabled",
    "dolphin_wait_for_shaders": "disabled",
})

STALE = dict(CURRENT)
STALE.update({
    "dolphin_main_accurate_cpu_cache": "enabled",
    "dolphin_fastmem": "disabled",
    "dolphin_main_mmu": "enabled",
    "dolphin_dsp_jit": "disabled",
    "dolphin_wait_for_shaders": "enabled",
})

STOCK_INTERP = dict(BASE)
STOCK_INTERP.update({"dolphin_cpu_core": "5"})

PROFILES = {
    "stock": BASE,
    "stale_cpu": STALE,
    "extreme_clean": CLEAN,
    "stock_interp": STOCK_INTERP,
}


def write_options(values):
    home = ROOT / "home"
    cfgdir = home / ".config" / "retroarch" / "config" / "dolphin-emu"
    cfgdir.mkdir(parents=True, exist_ok=True)
    lines = [f'{k} = "{v}"' for k, v in values.items()]
    (cfgdir / "dolphin-emu.opt").write_text("\n".join(lines) + "\n")
    # RetroArch's global config, unchanged; it already has video_threaded and
    # audio_enable false for the comparison.
    (ROOT / "run.cfg").write_text(CONFIG.read_text())
    return home


def run(values, frames, shot):
    home = write_options(values)
    out = ROOT / f"run-{frames}.log"
    cmd = [
        "taskset", "-c", "0-3",
        "nice", "-n", "19",
        "xvfb-run", "-a", "-s", "-screen 0 1280x720x24",
        RA, "-c", str(ROOT / "run.cfg"), "-L", str(CORE),
        f"--max-frames={frames}",
    ]
    if shot:
        cmd += ["--max-frames-ss", f"--max-frames-ss-path={shot}"]
    cmd.append(str(DOL))
    env = dict(os.environ)
    env.update({
        "HOME": str(home),
        "XDG_CONFIG_HOME": str(home / ".config"),
        "LIBGL_ALWAYS_SOFTWARE": "1",
        "MESA_LOADER_DRIVER_OVERRIDE": "llvmpipe",
        "PULSE_SERVER": "",
    })
    env.pop("WAYLAND_DISPLAY", None)
    env.pop("XDG_SESSION_TYPE", None)
    t0 = time.monotonic()
    with out.open("wb") as f:
        p = subprocess.run(cmd, stdout=f, stderr=subprocess.STDOUT, env=env, timeout=240)
    elapsed = time.monotonic() - t0
    if p.returncode != 0:
        raise RuntimeError(f"{out} exited {p.returncode}")
    return elapsed


def main():
    wanted = sys.argv[1:] or list(PROFILES)
    for name in wanted:
        if name not in PROFILES:
            raise SystemExit(f"unknown profile {name}")
    results = {name: [] for name in wanted}
    # Warm every profile once, then measure them interleaved so a CPU/thermal
    # drift cannot land entirely on one side of the comparison.
    for name in wanted:
        print(f"warming {name} ...", flush=True)
        run(PROFILES[name], 120, None)
    for rep in range(int(os.environ.get("DOLPHIN_BENCH_REPS", "2"))):
        for name in wanted:
            print(f"measuring {name} rep {rep + 1} ...", flush=True)
            t600 = run(PROFILES[name], 600, None)
            shot = ROOT / f"{name}.png"
            t1200 = run(PROFILES[name], 1200, shot)
            fps = (1200 - 600) / (t1200 - t600)
            results[name].append({"fps": fps, "t600": t600, "t1200": t1200})
            print(json.dumps({"profile": name, "fps": round(fps, 3), **results[name][-1]}), flush=True)
    final = []
    for name in wanted:
        med = statistics.median(r["fps"] for r in results[name])
        final.append({
            "profile": name,
            "fps": round(med, 3),
            "frame_ms": round(1000.0 / med, 3),
            "reps": [{k: round(v, 3) for k, v in r.items()} for r in results[name]],
            "shot": str(ROOT / f"{name}.png"),
        })
    print(json.dumps(final, indent=2))


if __name__ == "__main__":
    main()
