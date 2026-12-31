#!/usr/bin/env python3
"""Extract the libretro core option declarations of ARMSX2, Dolphin and Azahar.

Reads the cores' own sources (pcsx2-libretro/Main.cpp for ARMSX2,
DolphinLibretro/Common/Options.{h,cpp} for Dolphin, and
citra_libretro/core_settings.cpp for Azahar) and writes the option key ->
accepted values map the app's writers are checked against.

Usage: extract.py ARMSX2_Main.cpp dolphin_Options.h dolphin_Options.cpp azahar_core_settings.cpp ARMSX2_SHA DOLPHIN_SHA AZAHAR_SHA > coreoptions.json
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


ARCH_GUARDS = ("_M_X86_64", "_M_ARM_32", "_M_ARM_64")


def arch_macros(src, want="_M_ARM_64"):
    """The #defines inside Options.cpp's `#if defined(want)` branch.

    Some option definitions take their values and their default from the build's
    architecture (Main.Core's CPU Core is the one): `#if defined(_M_X86_64)`
    defines the JIT64 entry, `_M_ARM_32` none, `_M_ARM_64` the JITARM64 entry,
    and `#else` the cached interpreter. Every handheld this app installs a core
    on is aarch64, so the aarch64 branch is the build the writers are checked
    against. Expanding the other branches would declare a value the core does
    not accept there (JIT64's "1"), and expanding none — what this did before —
    lost the JITARM64 entry and read the option as 0/5 with the *label* "Cached
    Interpreter (slower)" as its default, which is the one mode a GameCube game
    on these chips cannot run at speed in.
    """
    macros = {}
    stack = []  # (is_arch_guard, branch_active)
    for line in src.splitlines():
        s = line.strip()
        m = re.match(r"#\s*(if|ifdef|ifndef|elif|else|endif)\b(.*)", s)
        if m:
            kind, rest = m.group(1), m.group(2)
            if kind in ("if", "ifdef", "ifndef"):
                names = re.findall(r"defined\s*\(\s*(\w+)\s*\)", rest)
                if kind in ("ifdef", "ifndef"):
                    names = re.findall(r"(\w+)", rest[: rest.find("//")]
                                       if "//" in rest else rest)
                if any(n in ARCH_GUARDS for n in names):
                    active = want in names
                    if kind == "ifndef":
                        active = want not in names
                    stack.append((True, active))
                else:
                    stack.append((False, True))
                continue
            if kind == "elif":
                if stack and stack[-1][0]:
                    names = re.findall(r"defined\s*\(\s*(\w+)\s*\)", rest)
                    stack[-1] = (True, want in names)
                continue
            if kind == "else":
                if stack and stack[-1][0]:
                    stack[-1] = (True, not stack[-1][1])
                continue
            if kind == "endif":
                if stack:
                    stack.pop()
                continue
        arch = [entry for entry in stack if entry[0]]
        if arch and not arch[-1][1]:
            continue
        d = re.match(r"#\s*define\s+(\w+)\s+(.*)", s)
        if d:
            macros[d.group(1)] = d.group(2).strip()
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
    # The architecture branches live in the .cpp (Options.cpp's CPU_CORE_*),
    # and the app's target is aarch64: see arch_macros.
    macros.update(arch_macros(src))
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


def azahar(src):
    """Azahar's retro_core_option_v2_definition list (citra_libretro).

    Every key is `"citra_" + the HKeys name` (core_settings.cpp's citra_setting),
    and the option's own fields resolve to that through the config:: namespace
    constants. The default is the definition's last bare field (enabled,
    disabled, another config::sptr, or a quoted value).

    The whole definition list is taken, including the ENABLE_VULKAN /
    ENABLE_OPENGL branches: the libretro core is built with both, and a value
    only one branch declares is still one the core accepts in a build that has
    the other — the over-approximation the other cores' extractors also make.
    """
    cfg = src[src.index("namespace config {") : src.index("} // namespace config")]
    flat, nested = {}, {}
    for m in re.finditer(r"static constexpr const char\s*\*\s*(\w+)\s*=\s*\"([^\"]*)\";", cfg):
        flat[m.group(1)] = m.group(2)
    for ns in re.finditer(
        r"namespace\s+(\w+)\s*\{(.*?)\n\}\s*//\s*namespace\s+\1", cfg, re.S
    ):
        compact = re.sub(r"\s+", " ", ns.group(2))
        for c in re.finditer(
            r"static constexpr const char\s*\*\s*(\w+)\s*=\s*citra_setting\(BaseKeys::(\w+)\);",
            compact,
        ):
            nested[(ns.group(1), c.group(1))] = "citra_" + c.group(2)
    start = src.index("static constexpr retro_core_option_v2_definition option_definitions[] = {")
    end = src.index("\n};", start)
    # Preprocessor guards only wrap whole definitions or single values here, and
    # every branch is a build the core ships: keep all of their content.
    body = "\n".join(
        line for line in src[start:end].splitlines() if not line.strip().startswith("#")
    )
    starts = list(re.finditer(r"\n\s*\{\s*\n\s*config::(\w+)::(\w+),", body))
    opts = {}
    for i, m in enumerate(starts):
        ns, name = m.group(1), m.group(2)
        key = nested.get((ns, name))
        if key is None:
            raise SystemExit("no key for config::%s::%s" % (ns, name))
        block = body[m.end() : starts[i + 1].start() if i + 1 < len(starts) else len(body)]
        values = []
        for v in re.finditer(r"\{\s*(?:\"([^\"]*)\"|config::(\w+))\s*,\s*\"[^\"]*\"\s*\}", block):
            value = v.group(1) if v.group(1) is not None else flat.get(v.group(2), v.group(2))
            if value not in values:
                values.append(value)
        default = ""
        for d in re.finditer(r"^        (?:\"([^\"]*)\"|config::(\w+)),?$", block, re.M):
            default = d.group(1) if d.group(1) is not None else flat.get(d.group(2), d.group(2))
        if not values or not default:
            raise SystemExit("incomplete definition for " + key)
        opts[key] = {"values": values, "default": default}
    return {k: opts[k] for k in sorted(opts)}


def main():
    armsx2_main, dolphin_h, dolphin_cpp, azahar_cpp = sys.argv[1:5]
    armsx2_sha, dolphin_sha, azahar_sha = sys.argv[5:8]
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
            "azahar": {
                "repo": "https://github.com/azahar-emu/azahar",
                "commit": azahar_sha,
                "file": "src/citra_libretro/core_settings.cpp",
                "table": "option_definitions (retro_core_option_v2_definition, keys are \"citra_\" + BaseKeys::name)",
            },
        },
        "cores": {
            "armsx2": armsx2(armsx2_main),
            "dolphin": dolphin(dolphin_cpp, dolphin_h),
            "azahar": azahar(open(azahar_cpp, encoding="utf-8").read()),
        },
    }
    json.dump(out, sys.stdout, indent=1, sort_keys=True)
    sys.stdout.write("\n")


main()
