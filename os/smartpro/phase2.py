#!/usr/bin/env python3
"""Phase 2 safety primitives for the Smart Pro internal eMMC speed-up.

Backup, verify and revert only. There is deliberately no apply step: the
earlier ones wrote a boot package over a partition, patched boot0 without its
checksum and replaced U-Boot's bootargs builder with a bare argument list, any
of which can leave a handheld unable to boot. No patched boot loader exists for
the Smart Pro. Brick models use Settings -> General -> Fast boot instead
(player/fastboot.go).
"""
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


def main():
    ap = argparse.ArgumentParser()
    ap.add_argument("--backup", metavar="DIR")
    ap.add_argument("--verify", metavar="DIR")
    ap.add_argument("--revert", metavar="DIR")
    ap.add_argument("--i-know-what-i-am-doing", action="store_true")
    args = ap.parse_args()

    if args.backup:
        backup_internal(args.backup)
    elif args.verify:
        ok = verify_backup(args.verify)
        sys.exit(0 if ok else 1)
    elif args.revert:
        revert_plan(args.revert, do_it=args.i_know_what_i_am_doing)
    else:
        ap.print_help()


if __name__ == "__main__":
    main()