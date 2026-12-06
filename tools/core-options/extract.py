#!/usr/bin/env python3
"""Extract the libretro core option declarations of ARMSX2 and Dolphin.

Reads the cores' own sources (pcsx2-libretro/Main.cpp for ARMSX2, and
DolphinLibretro/Common/Options.{h,cpp} for Dolphin) and writes the option key ->
accepted values map the app's writers are checked against.

Usage: extract_core_options.py ARMSX2_Main.cpp dolphin_Options.h dolphin_Options.cpp ARMSX2_SHA DOLPHIN_SHA > coreoptions.json
"""
import json
import re
import sys


def quoted(s):
    return re.findall(r'"([^"]*)"', s)


def armsx2(path):
    src = open(path, encoding="utf-8").read()
    start = src.index("static struct retro_variable kCoreVariables[] = {")
    end = src.index("\n};", start)
    body = src[start:end]
    opts = {}
    for m in re.finditer(r'\{"(armsx2_[a-z0-9_]+)",\s*"((?:[^"\\]|\\.)*)"\}', body):
        key, label = m.group(1), m.group(2)
        if ";" not in label:
            continue
        values = [v.strip() for v in label.rsplit(";", 1)[1].split("|") if v.strip()]
        prev = opts.get(key)
        if prev is None:
            opts[key] = values
        else:
            # Same key in an #if/#elif branch: accept the union of the build's
            # renderer lists; the default is the first of each branch.
            for v in values:
                if v not in prev:
                    prev.append(v)
    return {k: {"values": v, "default": v[0]} for k, v in sorted(opts.items())}


def expand_macros(header):
    macros = {}
    lines = header.splitlines()
    i = 0
    while i < len(lines):
        m = re.match(r"#define\s+(\w+)\s*(.*)", lines[i])
        if m and ("{" in m.group(2) or m.group(2).strip().endswith("\\")):
            name = m.group(1)
            body = m.group(2).rstrip("\\").strip()
            while lines[i].rstrip().endswith("\\") and i + 1 < len(lines):
                i += 1
                body += " " + lines[i].rstrip().rstrip("\\").strip()
            macros[name] = body
        i += 1
    return macros


def dolphin_keys(header):
    keys = {}
    ns = None
    for line in header.splitlines():
        m = re.match(r"\s*namespace\s+(\w+)\s*\{", line)
        if m:
            ns = m.group(1)
            continue
        if re.match(r"\s*\}\s*//\s*namespace", line):
            ns = None
            continue
        m = re.match(r'\s*constexpr const char (\w+)\[\] = "(dolphin_[a-z0-9_]+)";', line)
        if m:
            keys[(ns or "", m.group(1))] = m.group(2)
    return keys


def strip_apple_only(src):
    """Drop option definitions guarded by `#ifdef __APPLE__`.

    The handheld is Linux on ARM: an option a build compiles only for macOS
    (the libretro core's Graphics > Hacks > Disable Mipmapping, "workaround for
    macOS drivers") is not an option that build has, and a write for it is a
    line no core reads. It is the one whole-definition platform guard in
    Options.cpp; the nested `#if` inside a value list (the renderer's debug
    entries) is left as the documented over-approximation.
    """
    out, depth, skipping = [], 0, False
    for line in src.splitlines(keepends=True):
        s = line.strip()
        if not skipping and (
            re.match(r"#\s*ifdef\s+__APPLE__\b", s)
            or re.match(r"#\s*if\s+defined\s*\(\s*__APPLE__\s*\)", s)
        ):
            skipping, depth = True, 1
            continue
        if skipping:
            if re.match(r"#\s*if(n?def)?\b", s):
                depth += 1
            elif re.match(r"#\s*endif\b", s):
                depth -= 1
                if depth == 0:
                    skipping = False
            continue
        out.append(line)
    return "".join(out)


def dolphin(cpp_path, header_path):
    header = open(header_path, encoding="utf-8").read()
    src = strip_apple_only(open(cpp_path, encoding="utf-8").read())
    keys = dolphin_keys(header)
    macros = expand_macros(header)
    opts = {}
    for m in re.finditer(r"Libretro::Options::(?:(\w+)::)?(\w+),", src):
        ns, const = m.group(1) or "", m.group(2)
        key = keys.get((ns, const))
        if key is None:
            continue
        end = src.find("\n  },", m.end())
        if end < 0:
            raise SystemExit("no end for " + const)
        block = src[m.end():end]
        for name, body in macros.items():
            block = block.replace(name, body)
        values = []
        for vm in re.finditer(r'\{\s*"([^"]*)"', block):
            if vm.group(1) not in values:
                values.append(vm.group(1))
        # The default is the last quoted string of the definition: the label,
        # description, values and labels come before it.
        strings = quoted(block)
        default = strings[-1] if strings else ""
        if not values:
            continue
        opts[key] = {"values": values, "default": default}
    return {k: opts[k] for k in sorted(opts)}


def main():
    armsx2_main, dolphin_h, dolphin_cpp, armsx2_sha, dolphin_sha = sys.argv[1:6]
    out = {
        "generated_from": {
            "armsx2": {
                "repo": "https://github.com/ARMSX2/ARMSX2",
                "commit": armsx2_sha,
                "file": "pcsx2-libretro/Main.cpp",
                "table": "kCoreVariables (the legacy retro_variable list the core registers)",
            },
            "dolphin": {
                "repo": "https://github.com/libretro/dolphin",
                "commit": dolphin_sha,
                "files": [
                    "Source/Core/DolphinLibretro/Common/Options.h",
                    "Source/Core/DolphinLibretro/Common/Options.cpp",
                ],
                "table": "option_defs (retro_core_option_v2_definition, keys from Options.h)",
            },
        },
        "cores": {
            "armsx2": armsx2(armsx2_main),
            "dolphin": dolphin(dolphin_cpp, dolphin_h),
        },
    }
    json.dump(out, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


main()
