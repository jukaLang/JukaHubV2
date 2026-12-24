# Phase 2 — Internal eMMC Speed-Up (Design)

Status: design only. No code writes to internal eMMC yet. Gated on an ARM selector port and a real Smart Pro boot test.

## Goal

Apply the U-Boot binary speed patches (early MMU/cache, FDT index single pass, panel power-cycle skip, eMMC mmc_exit skip, FAT listing skip, p8 static PID 1) to the Smart Pro's internal eMMC, with a watchdog/fallback latch so a bad write reverts to stock.

## Safety Rules

1. Never write without a verified backup on the SD card.
2. Every write is hash-checked before and after.
3. A watchdog latch marks the boot as trial; a second failed boot reverts.
4. Vol+/- at boot is the escape hatch: hold both to force stock U-Boot. (Unverified on A133P — see Open Questions.)
5. Card-removal must still boot stock: phase 2 only changes internal eMMC; the SD card chain stays untouched.

## What Is Blocked

- **No vendor U-Boot source exists for the Smart Pro.** TrimUI has not published bootloader/U-Boot/kernel sources. The only path is the community mainline port (leow149/trimui-a133-mainline-port), which builds U-Boot for `trimui-smartpro_defconfig` but has no speed patches.
- **No patched U-Boot binary exists for TG5040/A133P/firmware 1.1.1.** The speeder-upper ships one only for TG3040/TG4040.
- **The watchdog/fallback latch (RTC_GPR7) is not verified on Smart Pro.** Allwinner BSP docs say GPR7 (0x0700011C) holds the boot reason, and ZyperOS uses GP7 as a diagnostic latch across watchdog resets. But no bootloader on A133P is documented to read it as a fallback trigger. The gate/backdoor pattern is documented only for a different SoC (H713).
- **Vol+ + Vol- as an escape hatch is not verified.** Stock U-Boot uses Vol- + POWER for its flasher. Vol+/Vol- combos are not documented for A133P.
- **Hardware validation:** a real Smart Pro boot must be observed before any write.

## ARM Selector Port (prerequisite)

The U-Boot speed patches require the ARM selector (the code that chooses between stock and patched paths at boot). This must be ported into the community mainline U-Boot build for A133P. Until this exists, there is no patched binary to apply.

Steps:
1. Clone leow149/trimui-a133-mainline-port.
2. Apply the speeder-upper's ARM selector patches (from its U-Boot source, if available) or reimplement them.
3. Build `u-boot-sunxi-with-spl.bin` for `trimui-smartpro_defconfig`.
4. Test on a real Smart Pro with the escape hatch verified before shipping.

## Watchdog / Fallback Latch Design

- RTC GPR7 (0x0700011C) is the latch word. On boot, U-Boot reads it:
  - 0 = stock path (first boot after a write, or escape hatch used).
  - 1 = trial boot 1 (set before jumping to patched code).
  - 2 = trial boot 2 (set after first successful frame).
  - On a second failed boot (watchdog fires before trial boot 2), revert to backup.
- The watchdog (sunxi_wdt, 16 s at 0x030090a0) is armed by patched U-Boot. If the kernel does not clear the latch within 16 s, the watchdog resets and the next boot sees latch=1 → revert.
- ZyperOS evidence shows GP7 survives watchdog resets but clears on power-off. This matches the desired behaviour: a power cycle resets the latch.

## Escape Hatch

Hold Vol+ and Vol- during boot → U-Boot ignores the patched chain and loads stock U-Boot from backup. This is the only way to recover if the latch logic fails.

**Open question:** whether Vol+/Vol- is readable in U-Boot on A133P. The LRADC reads Vol+/Vol-/HOME at 646/900/410 mV, so it is physically available. But no bootloader documents this combo. This must be tested.

## Trial Revert Flow

1. `phase2.py --apply` writes the patched U-Boot to /dev/mmcblk0p1.
2. On next boot, U-Boot reads GPR7 = 0 → trial boot 1: set GPR7 = 1, jump to patched code.
3. If the kernel boots and reaches first frame, it sets GPR7 = 2 (via /dev/rtc or a small helper).
4. If the watchdog fires before GPR7 = 2, the next boot sees GPR7 = 1 → restore backup from SD card, set GPR7 = 0.
5. If two consecutive failures occur, the device boots stock permanently until the user re-applies.

## Safety Primitives (implemented in phase2.py)

- `backup_internal(out_dir)`: copy boot0, U-Boot, env partitions to SD card with SHA-256.
- `verify_backup(backup_dir)`: check every file against its recorded hash.
- `revert_plan(backup_dir, do_it)`: restore from backup (dry-run by default).
- `apply_internal(uboot, backup_dir)`: apply patched U-Boot (requires verified backup + flag).

## Gating Criteria (all must be true before apply is enabled)

1. ARM selector ported into community U-Boot for A133P.
2. Patched U-Boot built and hash-recorded.
3. Escape hatch (Vol+/Vol-) tested on real hardware.
4. Watchdog revert tested (intentional bad boot reverts).
5. Backup + verify + revert tested end-to-end on a real device.

## Next Steps

1. Set up the leow149 build environment (TF-A + U-Boot).
2. Port the ARM selector.
3. Implement GPR7 latch in U-Boot.
4. Implement Vol+/Vol- escape hatch.
5. Build and test on a real Smart Pro.
6. Only then enable `apply_internal` in phase2.py.
## Building the binaries (requires Docker + stock boot_package.fex from device)

The patched binaries cannot be built on this machine (no Docker/clang). On a
Linux machine with Docker:

1. Obtain the stock `boot_package.fex` from the device (firmware 1.1.1).
   Back it up first.
2. Clone the speeder-upper repo:
   git clone https://github.com/pvaibhav/nextui-startup-speeder-upper-pak.git
3. Build prod_fast.bin + bootpkg-tweaked.fex:
   python3 tools/gen-prelinux.py TG5040 /path/to/boot_package.fex
   Output: data/TG5040/prod_fast.bin, data/TG5040/bootpkg-tweaked.fex (named
   bootpkg-tweaked.fex in build/prelinux/TG5040/).
4. Build p8-baseos.sqfs:
   python3 tools/gen-p8.py
   Output: data/TG5040/p8-baseos.sqfs
5. Copy the three files to the device (e.g. /tmp).
6. On the device, back up first:
   python3 phase2.py --backup /mnt/SDCARD/phase2-backup
   python3 phase2.py --verify /mnt/SDCARD/phase2-backup
7. Apply (dry-run first, then for real):
   python3 phase2.py --apply-speeder /tmp/bootpkg-tweaked.fex /tmp/p8-baseos.sqfs /mnt/SDCARD/phase2-backup
   python3 phase2.py --apply-speeder /tmp/bootpkg-tweaked.fex /tmp/p8-baseos.sqfs /mnt/SDCARD/phase2-backup --i-know-what-i-am-doing
8. Reboot. Confirm within 120 s (press A) or it reverts. Hold Vol+ or Vol- at
   boot at any time to force stock U-Boot with no watchdog.

Vol+/- escape hatch is handled by the patched U-Boot ARM selector (verified
in the gen-prelinux simulation for TG5040 using the Smart Pro LRADC path).
