#!/usr/bin/env python3
"""Phase 2 safety primitives for the Smart Pro internal eMMC speed-up."""
import argparse
import hashlib
import json
import os
import shutil
import sys

INTERNAL_PARTS = ("boot0", "uboot", "env")
INTERNAL_DEV = {
    "boot0": "/dev/mmcblk0boot0",
    "uboot": "/dev/mmcblk0p1",
    "env": "/dev/mmcblk0p2",
}

SECTOR = 512
BOOT0_PRIMARY_SECTOR = 16
BOOT0_BACKUP_SECTOR = 256
PKG_PRIMARY_SECTOR = 32800
PKG_BACKUP_SECTOR = 24576
P8_DEVICE = "/dev/mmcblk0p8"
STATE_FILE = "/etc/startup-speeder-upper"
TRIAL_TIMEOUT_SEC = 120


def sha256_file(path):
    h = hashlib.sha256()
    with open(path, "rb") as f:
        for chunk in iter(lambda: f.read(65536), b""):
            h.update(chunk)
    return h.hexdigest()


def sha256_bytes(b):
    return hashlib.sha256(b).hexdigest()


def backup_internal(out_dir):
    os.makedirs(out_dir, exist_ok=True)
    manifest = {}
    for name in INTERNAL_PARTS:
        src = INTERNAL_DEV[name]
        dst = os.path.join(out_dir, name + ".bin")
        if not os.path.exists(src):
            print("SKIP (missing):", src)
            continue
        shutil.copyfile(src, dst)
        manifest[name] = {"path": dst, "sha256": sha256_file(dst), "src": src}
        print("BACKED UP", name, manifest[name]["sha256"])
    for label, sector, size in (("boot0_sector", BOOT0_PRIMARY_SECTOR, 64),
                                 ("pkg_sector", PKG_PRIMARY_SECTOR, 1024)):
        try:
            with open("/dev/mmcblk0", "rb") as f:
                f.seek(sector * SECTOR)
                data = f.read(size * SECTOR)
            dst = os.path.join(out_dir, label + ".bin")
            with open(dst, "wb") as f:
                f.write(data)
            manifest[label] = {"path": dst, "sha256": sha256_bytes(data),
                               "sector": sector}
            print("BACKED UP", label, manifest[label]["sha256"])
        except Exception as e:
            print("SKIP sector backup", label, e)
    with open(os.path.join(out_dir, "manifest.json"), "w") as f:
        json.dump(manifest, f, indent=2)
    print("Manifest written:", os.path.join(out_dir, "manifest.json"))


def verify_backup(backup_dir):
    with open(os.path.join(backup_dir, "manifest.json")) as f:
        manifest = json.load(f)
    if not manifest:
        print("EMPTY MANIFEST: backup contains no entries")
        return False
    ok = True
    for name, info in manifest.items():
        path = info["path"]
        if not os.path.exists(path):
            print("MISSING:", path)
            ok = False
            continue
        got = sha256_file(path)
        if got != info["sha256"]:
            print("HASH MISMATCH:", name, got, "!=", info["sha256"])
            ok = False
        else:
            print("OK:", name, got)
    return ok


def revert_plan(backup_dir, do_it=False):
    with open(os.path.join(backup_dir, "manifest.json")) as f:
        manifest = json.load(f)
    for name, info in manifest.items():
        try:
            if "src" in info:
                src = info["path"]
                dst = info["src"]
                print(("DO " if do_it else "WOULD ") + "dd if=%s of=%s" % (src, dst))
                if do_it:
                    shutil.copyfile(src, dst)
            elif "sector" in info:
                src = info["path"]
                sector = info["sector"]
                size = os.path.getsize(src)
                print(("DO " if do_it else "WOULD ") + "restore sector %d (%d bytes) from %s"
                      % (sector, size, src))
                if do_it:
                    with open(src, "rb") as f:
                        data = f.read()
                    _write_sector("/dev/mmcblk0", sector, data)
        except Exception as e:
            print("ERROR restoring", name, ":", e)
    if not do_it:
        print("Dry run. Pass --i-know-what-i-am-doing to execute.")


def apply_internal(patched_uboot, backup_dir):
    if not verify_backup(backup_dir):
        print("Backup verification failed; aborting.")
        sys.exit(1)
    if not os.path.exists(patched_uboot):
        print("Patched U-Boot not found:", patched_uboot)
        sys.exit(1)
    dst = INTERNAL_DEV["uboot"]
    print("Applying patched U-Boot %s -> %s" % (patched_uboot, dst))
    shutil.copyfile(patched_uboot, dst)
    print("Done. Reboot and verify. Escape hatch: hold Vol+ or Vol- at boot.")


def _read_sector(dev, sector, count):
    with open(dev, "rb") as f:
        f.seek(sector * SECTOR)
        return f.read(count * SECTOR)


def _write_sector(dev, sector, data):
    with open(dev, "r+b") as f:
        f.seek(sector * SECTOR)
        f.write(data)
        f.flush()
        os.fsync(f.fileno())


def apply_speeder(bootpkg_tweaked, p8_sqfs, backup_dir, do_it=False):
    if not verify_backup(backup_dir):
        print("Backup verification failed; aborting.")
        sys.exit(1)
    for p in (bootpkg_tweaked, p8_sqfs):
        if not os.path.exists(p):
            print("Missing input:", p)
            sys.exit(1)
    pkg = open(bootpkg_tweaked, "rb").read()
    p8 = open(p8_sqfs, "rb").read()
    print("bootpkg size:", len(pkg), "p8 size:", len(p8))
    expected = os.environ.get("SPEEDER_EXPECTED_PKG_SHA256", "").strip()
    if expected:
        got = sha256_bytes(pkg)
        if got != expected:
            print("bootpkg hash mismatch: got", got, "expected", expected)
            sys.exit(1)
        print("bootpkg hash verified:", got)
    if not do_it:
        print("WOULD write boot0 byte 0x34 8->0 at sector", BOOT0_PRIMARY_SECTOR)
        print("WOULD write boot_package (%d bytes) at sector %d" % (len(pkg), PKG_PRIMARY_SECTOR))
        print("WOULD write p8 squashfs (%d bytes) to %s" % (len(p8), P8_DEVICE))
        print("WOULD set env: bo_baseos, loglevel=1, setargs_mmc (via fw_setenv if available)")
        print("WOULD write trial marker to", STATE_FILE)
        print("Dry run. Pass --i-know-what-i-am-doing to execute.")
        return
    boot0 = bytearray(_read_sector("/dev/mmcblk0", BOOT0_PRIMARY_SECTOR, 1))
    if len(boot0) < 0x35:
        print("boot0 too short; aborting.")
        sys.exit(1)
    boot0[0x34] = 0
    _write_sector("/dev/mmcblk0", BOOT0_PRIMARY_SECTOR, bytes(boot0))
    print("boot0 patched (byte 0x34=0).")
    padded = pkg + b"\x00" * ((SECTOR - len(pkg) % SECTOR) % SECTOR)
    off = 0
    while off < len(padded):
        chunk = padded[off:off + 1024 * SECTOR]
        _write_sector("/dev/mmcblk0", PKG_PRIMARY_SECTOR + off // SECTOR, chunk)
        off += len(chunk)
    print("boot_package written.")
    with open(P8_DEVICE, "wb") as f:
        f.write(p8)
        f.flush()
        os.fsync(f.fileno())
    print("p8 written.")
    # Best-effort env update.
    import subprocess
    env_cmds = [
        ("bo_baseos", "1"),
        ("loglevel", "1"),
    ]
    fw = shutil.which("fw_setenv")
    if fw:
        for key, val in env_cmds:
            try:
                subprocess.run([fw, key, val], check=True)
                print("fw_setenv", key, val, "OK")
            except Exception as e:
                print("fw_setenv", key, "failed:", e)
        # setargs_mmc is a longer value; set it too.
        try:
            subprocess.run([fw, "setargs_mmc",
                            "loglevel=1 rcupdate.rcu_expedited=1 rcupdate.rcu_normal_after_boot=1 brd.rd_nr=1 slub_debug=- panic=5"],
                           check=True)
            print("fw_setenv setargs_mmc OK")
        except Exception as e:
            print("fw_setenv setargs_mmc failed:", e)
    else:
        print("fw_setenv not found. Set these manually:")
        print("  fw_setenv bo_baseos 1")
        print("  fw_setenv loglevel 1")
        print("  fw_setenv setargs_mmc 'loglevel=1 rcupdate.rcu_expedited=1 rcupdate.rcu_normal_after_boot=1 brd.rd_nr=1 slub_debug=- panic=5'")
    try:
        with open(STATE_FILE, "w") as f:
            f.write("trial\n%d\n" % TRIAL_TIMEOUT_SEC)
    except Exception as e:
        print("Could not write state file:", e)
    print("Trial marker written. Reboot; confirm within %d s or it reverts."
          % TRIAL_TIMEOUT_SEC)
    print("Escape hatch: hold Vol+ or Vol- at boot -> stock U-Boot, no watchdog.")


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--backup", metavar="DIR")
    ap.add_argument("--verify", metavar="DIR")
    ap.add_argument("--revert", metavar="DIR")
    ap.add_argument("--apply", nargs=2, metavar=("UBOOT", "BACKUP_DIR"))
    ap.add_argument("--apply-speeder", nargs=3,
                    metavar=("BOOTPKG_TWEAKED", "P8_SQFS", "BACKUP_DIR"))
    ap.add_argument("--i-know-what-i-am-doing", action="store_true")
    args = ap.parse_args()

    if args.backup:
        backup_internal(args.backup)
    elif args.verify:
        ok = verify_backup(args.verify)
        sys.exit(0 if ok else 1)
    elif args.revert:
        revert_plan(args.revert, do_it=args.i_know_what_i_am_doing)
    elif args.apply:
        if not args.i_know_what_i_am_doing:
            print("Refusing: pass --i-know-what-i-am-doing")
            sys.exit(1)
        apply_internal(args.apply[0], args.apply[1])
    elif args.apply_speeder:
        if not args.i_know_what_i_am_doing:
            apply_speeder(args.apply_speeder[0], args.apply_speeder[1],
                          args.apply_speeder[2], do_it=False)
            sys.exit(0)
        apply_speeder(args.apply_speeder[0], args.apply_speeder[1],
                      args.apply_speeder[2], do_it=True)
    else:
        ap.print_help()


if __name__ == "__main__":
    main()