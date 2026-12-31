#!/usr/bin/env python3
"""smarttube-deps.py — read an APK and print its dependency graph.

This is the measurement behind docs/dependency_report.md (the AndroidRT
AndroidTV phase 0). It reads an APK with no external tools: the zip
directory, the binary AndroidManifest.xml, every classes*.dex reference
table, and the ELF dynamic symbols of the arm64 libraries.

What it reports is what is in the file, not what an app does when it runs:
a class named in a DEX method reference is a class the app's code touches,
and an undefined ELF symbol is a symbol its library asks the linker to
resolve. Neither says the app reaches that code on a given screen.

Usage:
  python tools/smarttube-deps.py path/to/app.apk [--json out.json]
  python tools/smarttube-deps.py path/to/app.apk --list android.media
"""

from __future__ import annotations

import argparse
import hashlib
import json
import struct
import sys
import zipfile
from collections import Counter, defaultdict

# ---------------------------------------------------------------- DEX


def uleb128(buf: bytes, off: int) -> tuple[int, int]:
    result = 0
    shift = 0
    while True:
        byte = buf[off]
        off += 1
        result |= (byte & 0x7F) << shift
        if not byte & 0x80:
            return result, off
        shift += 7


def dex_string(buf: bytes, off: int) -> str:
    # string_data_item: uleb128 utf16 length, then NUL-terminated MUTF-8.
    n, o = uleb128(buf, off)
    return bytes(buf[o : o + n]).decode("utf-8", "replace")


class DexRefs:
    """The classes and members a DEX file references."""

    def __init__(self) -> None:
        self.classes: set[str] = set()  # every referenced class descriptor
        self.methods: dict[str, set[str]] = defaultdict(set)  # class -> names
        self.fields: dict[str, set[str]] = defaultdict(set)
        self.strings: set[str] = set()
        self.defined: set[str] = set()

    def add(self, other: "DexRefs") -> None:
        self.classes |= other.classes
        for cls, names in other.methods.items():
            self.methods[cls] |= names
        for cls, names in other.fields.items():
            self.fields[cls] |= names
        self.strings |= other.strings
        self.defined |= other.defined


def read_dex(buf: bytes) -> DexRefs:
    refs = DexRefs()
    if buf[:4] != b"dex\n":
        raise ValueError("not a DEX file")
    string_ids_size, string_ids_off = struct.unpack_from("<II", buf, 0x38)
    type_ids_size, type_ids_off = struct.unpack_from("<II", buf, 0x40)
    proto_ids_size, proto_ids_off = struct.unpack_from("<II", buf, 0x48)
    field_ids_size, field_ids_off = struct.unpack_from("<II", buf, 0x50)
    method_ids_size, method_ids_off = struct.unpack_from("<II", buf, 0x58)
    class_defs_size, class_defs_off = struct.unpack_from("<II", buf, 0x60)

    strings: list[str] = []
    for i in range(string_ids_size):
        (data_off,) = struct.unpack_from("<I", buf, string_ids_off + 4 * i)
        strings.append(dex_string(buf, data_off))
    refs.strings.update(strings)

    def type_name(idx: int) -> str:
        if idx >= type_ids_size:
            return ""
        (desc,) = struct.unpack_from("<I", buf, type_ids_off + 4 * idx)
        return strings[desc] if desc < len(strings) else ""

    types = [type_name(i) for i in range(type_ids_size)]
    for desc in types:
        if desc.startswith("L"):
            refs.classes.add(desc)

    for i in range(method_ids_size):
        class_idx, proto_idx, name_idx = struct.unpack_from(
            "<HHI", buf, method_ids_off + 8 * i
        )
        cls = type_name(class_idx)
        name = strings[name_idx] if name_idx < len(strings) else ""
        if cls:
            refs.classes.add(cls)
            refs.methods[cls].add(name)
        if proto_idx < proto_ids_size:
            _, return_type, params_off = struct.unpack_from(
                "<III", buf, proto_ids_off + 12 * proto_idx
            )
            ret = type_name(return_type)
            if ret:
                refs.classes.add(ret)
            if params_off:
                o = params_off
                (count,) = struct.unpack_from("<I", buf, o)
                o += 4
                for k in range(count):
                    (t,) = struct.unpack_from("<H", buf, o + 2 * k)
                    td = type_name(t)
                    if td:
                        refs.classes.add(td)

    for i in range(field_ids_size):
        class_idx, type_idx, name_idx = struct.unpack_from(
            "<HHI", buf, field_ids_off + 8 * i
        )
        cls = type_name(class_idx)
        name = strings[name_idx] if name_idx < len(strings) else ""
        if cls:
            refs.classes.add(cls)
            refs.fields[cls].add(name)
        td = type_name(type_idx)
        if td:
            refs.classes.add(td)

    for i in range(class_defs_size):
        (class_idx,) = struct.unpack_from("<I", buf, class_defs_off + 32 * i)
        desc = type_name(class_idx)
        if desc:
            refs.classes.add(desc)
            refs.defined.add(desc)

    return refs


def java_class(desc: str) -> str:
    """Landroid/media/MediaCodec; -> android.media.MediaCodec"""
    desc = desc.lstrip("[")
    if desc.startswith("L") and desc.endswith(";"):
        return desc[1:-1].replace("/", ".")
    return desc


def package_of(cls: str) -> str:
    if "." not in cls:
        return cls
    return cls.rsplit(".", 1)[0]


# ---------------------------------------------------------------- AXML

AX_TYPE_STRING = 0x03
AX_TYPE_REFERENCE = 0x01
AX_TYPE_INT_DEC = 0x10
AX_TYPE_INT_HEX = 0x11
AX_TYPE_INT_BOOL = 0x12


class AxManifest:
    def __init__(self) -> None:
        self.package = ""
        self.version_code = ""
        self.version_name = ""
        self.min_sdk = ""
        self.target_sdk = ""
        self.compile_sdk = ""
        self.label = ""
        self.has_code = ""
        self.permissions: list[str] = []
        self.features: list[str] = []
        self.activities: list[str] = []
        self.aliases: list[str] = []
        self.launcher_activities: list[str] = []
        self.lib_name = ""
        self.application_attrs: dict[str, str] = {}


def ax_strings(buf: bytes, off: int) -> list[str]:
    chunk_type, _, chunk_size, count, _, flags, strings_start, _ = struct.unpack_from(
        "<HHIIIIII", buf, off
    )
    if chunk_type != 0x0001:
        raise ValueError("no string pool")
    utf8 = bool(flags & 0x100)
    offsets = struct.unpack_from("<%dI" % count, buf, off + 28)
    out = []
    for rel in offsets:
        p = off + strings_start + rel
        if utf8:
            first = buf[p]
            if first & 0x80:
                n = ((first & 0x7F) << 8) | buf[p + 1]
                p += 2
            else:
                n = first
                p += 1
            blen = buf[p]
            if blen & 0x80:
                blen = ((blen & 0x7F) << 8) | buf[p + 1]
                p += 2
            else:
                p += 1
            out.append(bytes(buf[p : p + blen]).decode("utf-8", "replace"))
        else:
            (n,) = struct.unpack_from("<H", buf, p)
            out.append(buf[p + 2 : p + 2 + 2 * n].decode("utf-16le", "replace"))
    return out


def ax_value(typ: int, data: int, strings: list[str]) -> str:
    if typ == AX_TYPE_STRING and data < len(strings):
        return strings[data]
    if typ in (AX_TYPE_INT_BOOL,):
        return "true" if data else "false"
    if typ in (AX_TYPE_INT_DEC, AX_TYPE_INT_HEX):
        return str(data)
    if typ == AX_TYPE_REFERENCE:
        return "ref@0x%08x" % data
    return str(data)


def read_manifest(buf: bytes) -> AxManifest:
    m = AxManifest()
    chunk_type, header_size, total = struct.unpack_from("<HHI", buf, 0)
    if chunk_type != 0x0003:
        raise ValueError("not binary XML")
    o = header_size
    strings: list[str] = []
    # First pass: find the string pool.
    p = o
    while p + 8 <= total:
        t, hs, size = struct.unpack_from("<HHI", buf, p)
        if t == 0x0001:
            strings = ax_strings(buf, p)
            break
        if size < 8:
            break
        p += size
    if not strings:
        raise ValueError("no string pool in manifest")

    stack: list[tuple[str, dict[str, str]]] = []
    launcher: set[str] = set()
    p = o
    while p + 8 <= total:
        t, hs, size = struct.unpack_from("<HHI", buf, p)
        if size < 8:
            break
        if t == 0x0102:  # START_ELEMENT
            q = p + 16
            _, name_idx = struct.unpack_from("<II", buf, q)
            attr_start, attr_size, attr_count = struct.unpack_from("<HHH", buf, q + 8)
            attrs: dict[str, str] = {}
            abase = p + 16 + attr_start
            for k in range(attr_count):
                a = abase + k * attr_size
                _, aname, _ = struct.unpack_from("<III", buf, a)
                _, _, vtype, vdata = struct.unpack_from("<HBBI", buf, a + 12)
                key = strings[aname] if aname < len(strings) else ""
                attrs[key] = ax_value(vtype, vdata, strings)
            element = strings[name_idx] if name_idx < len(strings) else ""
            parent = stack[-1][0] if stack else ""
            if element == "manifest":
                m.package = attrs.get("package", m.package)
                m.version_code = attrs.get("versionCode", m.version_code)
                m.version_name = attrs.get("versionName", m.version_name)
            elif element == "uses-sdk":
                m.min_sdk = attrs.get("minSdkVersion", m.min_sdk)
                m.target_sdk = attrs.get("targetSdkVersion", m.target_sdk)
                m.compile_sdk = attrs.get(
                    "compileSdkVersion",
                    attrs.get("platformBuildVersionCode", m.compile_sdk),
                )
            elif element == "uses-permission":
                m.permissions.append(attrs.get("name", ""))
            elif element == "uses-feature":
                m.features.append(attrs.get("name", ""))
            elif element in ("activity", "activity-alias"):
                name = attrs.get("name", "")
                if element == "activity":
                    m.activities.append(name)
                else:
                    m.aliases.append(name)
            elif element == "application":
                m.application_attrs = attrs
                m.label = attrs.get("label", "")
                m.has_code = attrs.get("hasCode", "")
                m.lib_name = attrs.get("lib_name", "")
            elif element == "meta-data" and attrs.get("name") == "android.app.lib_name":
                m.lib_name = attrs.get("value", m.lib_name)
            elif element == "category" and parent == "intent-filter":
                category_name = attrs.get("name", "")
                if category_name.endswith(("LEANBACK_LAUNCHER", "LAUNCHER")):
                    for host, host_attrs in reversed(stack):
                        if host in ("activity", "activity-alias"):
                            launcher.add(host_attrs.get("name", ""))
                            break
            stack.append((element, attrs))
        elif t == 0x0103:  # END_ELEMENT
            if stack:
                stack.pop()
        p += size
    m.launcher_activities = sorted(a for a in launcher if a)
    return m


# ---------------------------------------------------------------- ELF


class ElfImports:
    def __init__(self, name: str) -> None:
        self.name = name
        self.needed: list[str] = []
        self.undefined: list[str] = []
        self.defined: list[str] = []
        self.soname = ""


def read_elf(name: str, buf: bytes) -> ElfImports:
    out = ElfImports(name)
    if buf[:4] != b"\x7fELF":
        return out
    is64 = buf[4] == 2
    if not is64:
        return out
    (e_shoff,) = struct.unpack_from("<Q", buf, 0x28)
    e_shentsize, e_shnum, e_shstrndx = struct.unpack_from("<HHH", buf, 0x3A)
    if e_shoff == 0 or e_shnum == 0:
        return out

    shdrs = []
    for i in range(e_shnum):
        base = e_shoff + i * e_shentsize
        sh_name, sh_type, sh_flags, sh_addr, sh_offset, sh_size, sh_link, sh_info, _, _ = struct.unpack_from(
            "<IIQQQQIIQQ", buf, base
        )
        shdrs.append(
            {
                "name": sh_name,
                "type": sh_type,
                "offset": sh_offset,
                "size": sh_size,
                "link": sh_link,
            }
        )

    def cstr_at(off: int) -> str:
        end = buf.find(b"\x00", off)
        if end < 0:
            end = len(buf)
        return bytes(buf[off:end]).decode("utf-8", "replace")

    dynsym = next((s for s in shdrs if s["type"] == 11), None)
    dynamic = next((s for s in shdrs if s["type"] == 6), None)
    if dynsym is not None and dynsym["link"] < len(shdrs):
        strtab = shdrs[dynsym["link"]]
        count = dynsym["size"] // 24
        for i in range(count):
            base = dynsym["offset"] + i * 24
            st_name, st_info, _, st_shndx = struct.unpack_from("<IBBH", buf, base)
            if st_name == 0:
                continue
            sym = cstr_at(strtab["offset"] + st_name)
            if st_shndx == 0:
                out.undefined.append(sym)
            else:
                out.defined.append(sym)
                if sym == "SONAME" or sym == "":
                    pass
    if dynamic is not None and dynamic["link"] < len(shdrs):
        strtab = shdrs[dynamic["link"]]
        count = dynamic["size"] // 16
        for i in range(count):
            tag, val = struct.unpack_from("<QQ", buf, dynamic["offset"] + i * 16)
            if tag == 0:  # DT_NULL
                break
            if tag == 1:  # DT_NEEDED
                out.needed.append(cstr_at(strtab["offset"] + val))
            elif tag == 14:  # DT_SONAME
                out.soname = cstr_at(strtab["offset"] + val)
    return out


# ---------------------------------------------------------------- report


def category(cls: str) -> str:
    if cls.startswith("android."):
        return "android framework"
    if cls.startswith("androidx."):
        return "androidx"
    if cls.startswith("com.google.android.exoplayer"):
        return "exoplayer"
    if cls.startswith("com.google.android.gms"):
        return "play services"
    if cls.startswith("com.google.android.material"):
        return "material"
    if cls.startswith("com.google."):
        return "google other"
    if cls.startswith("com.liskovsoft"):
        return "smarttube"
    if cls.startswith("com.eclipsesource"):
        return "v8"
    if cls.startswith("org.chromium"):
        return "chromium/cronet"
    if cls.startswith("org.conscrypt"):
        return "conscrypt"
    if cls.startswith("okhttp3."):
        return "okhttp"
    if cls.startswith("org.jetbrains") or cls.startswith("kotlin."):
        return "kotlin stdlib"
    if cls.startswith("java.") or cls.startswith("javax."):
        return "jdk core"
    if cls.startswith("dalvik."):
        return "dalvik"
    if cls.startswith("com.bumptech"):
        return "glide"
    if cls.startswith("org.intellij"):
        return "kotlin stdlib"
    return "app/other"


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("apk")
    ap.add_argument("--json", default="")
    ap.add_argument("--list", default="", help="print every class under this prefix")
    ap.add_argument("--methods", default="", help="print every method of this exact class")
    args = ap.parse_args()

    with open(args.apk, "rb") as f:
        raw = f.read()
    apk_sha = hashlib.sha256(raw).hexdigest()

    z = zipfile.ZipFile(args.apk)
    infos = z.infolist()
    entries = {i.filename: i for i in infos}

    report: dict = {
        "apk": {
            "path": args.apk,
            "bytes": len(raw),
            "sha256": apk_sha,
            "entries": len(infos),
        },
        "zips": {},
    }

    def group_size(prefix: str) -> tuple[int, int]:
        n = total = 0
        for i in infos:
            if i.filename.startswith(prefix):
                n += 1
                total += i.file_size
        return n, total

    for prefix in ("res/", "assets/", "lib/", "META-INF/", "sabr/", "kotlin/", "google/"):
        n, total = group_size(prefix)
        report["zips"][prefix] = {"files": n, "uncompressed_bytes": total}

    dex_names = sorted(n for n in entries if n.endswith(".dex"))
    report["dex_files"] = [
        {"name": n, "uncompressed_bytes": entries[n].file_size} for n in dex_names
    ]
    libs = sorted(n for n in entries if n.startswith("lib/") and n.endswith(".so"))
    report["native_libraries"] = [
        {"name": n, "uncompressed_bytes": entries[n].file_size} for n in libs
    ]

    refs = DexRefs()
    per_dex = {}
    for n in dex_names:
        d = read_dex(z.read(n))
        per_dex[n] = {
            "classes": len(d.classes),
            "defined": len(d.defined),
            "class_method_names": sum(len(v) for v in d.methods.values()),
        }
        refs.add(d)
    report["dex_files"] = [
        {**x, **per_dex[x["name"]]} for x in report["dex_files"]
    ]

    classes = sorted(java_class(c) for c in refs.classes)
    report["classes"] = {"referenced": len(set(classes)), "defined": len(refs.defined)}
    by_cat: Counter = Counter()
    by_pkg: Counter = Counter()
    for c in set(classes):
        by_cat[category(c)] += 1
        by_pkg[package_of(c)] += 1
    report["classes_by_category"] = by_cat.most_common()
    report["packages"] = by_pkg.most_common()

    # The framework's own surface, at package granularity: a package with many
    # classes but few referenced methods is a type the app only mentions.
    fw_classes: Counter = Counter()
    fw_methods: Counter = Counter()
    for c, names in refs.methods.items():
        cls = java_class(c)
        if cls.startswith("android."):
            fw_classes[package_of(cls)] += 1
            fw_methods[package_of(cls)] += len(names)
    report["framework_packages"] = [
        {"package": p, "classes": n, "methods": fw_methods[p]}
        for p, n in fw_classes.most_common()
    ]

    # Distinct class+method names, not method_id entries: an overload is one
    # name, and a name in two DEX files is one name in the union.
    methods_total = sum(len(v) for v in refs.methods.values())
    report["class_method_names"] = methods_total
    report["class_field_names"] = sum(len(v) for v in refs.fields.values())

    # The classes the three workstreams depend on, with the methods referenced.
    probes = [
        "android.view.Surface",
        "android.view.SurfaceView",
        "android.view.SurfaceHolder",
        "android.view.SurfaceControl",
        "android.view.View",
        "android.view.Window",
        "android.view.WindowManager",
        "android.view.KeyEvent",
        "android.view.MotionEvent",
        "android.view.InputEvent",
        "android.view.TextureView",
        "android.graphics.Canvas",
        "android.graphics.Bitmap",
        "android.graphics.Rect",
        "android.graphics.Paint",
        "android.media.MediaCodec",
        "android.media.MediaCodecInfo",
        "android.media.MediaFormat",
        "android.media.MediaExtractor",
        "android.media.MediaPlayer",
        "android.media.AudioTrack",
        "android.media.AudioFormat",
        "android.media.AudioAttributes",
        "android.media.AudioManager",
        "android.media.MediaCrypto",
        "android.media.MediaDrm",
        "android.media.Image",
        "android.media.ImageReader",
        "android.hardware.display.DisplayManager",
        "android.webkit.WebView",
        "android.webkit.WebViewClient",
        "android.webkit.WebChromeClient",
        "android.webkit.WebSettings",
        "android.webkit.CookieManager",
        "android.webkit.JavascriptInterface",
        "android.webkit.ValueCallback",
        "android.webkit.WebResourceRequest",
        "androidx.leanback.app.BrowseSupportFragment",
        "androidx.leanback.app.BrowseFragment",
        "androidx.leanback.widget.Presenter",
        "androidx.leanback.widget.HorizontalGridView",
        "androidx.leanback.widget.ArrayObjectAdapter",
        "androidx.leanback.media.PlaybackTransportControlGlue",
        "androidx.media3.exoplayer.ExoPlayer",
        "com.google.android.exoplayer2.ExoPlayer",
        "com.google.android.exoplayer2.MediaItem",
        "com.google.android.exoplayer2.ui.PlayerView",
        "com.google.android.exoplayer2.video.MediaCodecVideoRenderer",
        "android.media.MediaCodecList",
        "android.media.MediaMetadata",
        "android.media.AudioRecord",
        "android.media.AudioFocusRequest",
        "android.media.MediaSession",
        "android.media.session.MediaSession",
        "android.media.audiofx.AudioEffect",
        "android.opengl.GLES20",
        "android.opengl.GLES30",
        "android.opengl.EGL14",
        "android.opengl.EGLDisplay",
        "android.opengl.EGLSurface",
        "android.opengl.GLSurfaceView",
        "android.app.Activity",
        "android.app.Application",
        "android.app.Service",
        "android.app.IntentService",
        "android.app.Notification",
        "android.app.NotificationManager",
        "android.app.NotificationChannel",
        "android.app.AlarmManager",
        "android.app.job.JobScheduler",
        "android.app.PendingIntent",
        "android.content.Context",
        "android.content.Intent",
        "android.content.SharedPreferences",
        "android.content.ContentResolver",
        "android.content.pm.PackageManager",
        "android.content.res.Resources",
        "android.content.res.AssetManager",
        "android.net.ConnectivityManager",
        "android.net.NetworkInfo",
        "android.net.Uri",
        "android.net.http.X509TrustManagerExtensions",
        "android.os.Build",
        "android.os.Bundle",
        "android.os.Handler",
        "android.os.Looper",
        "android.os.Environment",
        "android.os.IBinder",
        "android.os.Parcel",
        "android.os.Messenger",
        "android.os.Binder",
        "android.os.Process",
        "android.os.SystemClock",
        "android.os.PowerManager",
        "android.os.storage.StorageManager",
        "android.util.Log",
        "android.util.DisplayMetrics",
        "android.database.Cursor",
        "android.database.sqlite.SQLiteDatabase",
        "android.graphics.Typeface",
        "android.graphics.drawable.Drawable",
        "android.graphics.Matrix",
        "android.widget.ImageView",
        "android.widget.TextView",
        "android.widget.FrameLayout",
        "android.widget.LinearLayout",
        "android.widget.Toast",
        "android.widget.ProgressBar",
        "android.widget.SeekBar",
        "android.view.ViewGroup",
        "android.view.LayoutInflater",
        "android.view.Display",
        "android.view.Choreographer",
        "android.view.accessibility.AccessibilityManager",
        "android.view.inputmethod.InputMethodManager",
        "android.text.TextUtils",
        "android.animation.ObjectAnimator",
        "android.animation.ValueAnimator",
        "android.hardware.display.VirtualDisplay",
        "android.hardware.usb.UsbManager",
        "androidx.fragment.app.FragmentActivity",
        "androidx.fragment.app.Fragment",
        "androidx.fragment.app.FragmentManager",
        "androidx.lifecycle.ViewModel",
        "androidx.recyclerview.widget.RecyclerView",
        "androidx.room.RoomDatabase",
        "androidx.work.WorkManager",
        "androidx.core.app.NotificationCompat",
        "androidx.media3.common.Player",
    ]
    exact: dict[str, dict] = {}
    for probe in probes:
        names: set[str] = set()
        descriptor = "L" + probe.replace(".", "/") + ";"
        for c in refs.classes:
            if java_class(c) == probe:
                names |= refs.methods.get(c, set())
                exact[probe] = {"referenced": True, "methods": sorted(names)}
                break
        else:
            exact[probe] = {"referenced": False, "methods": []}
    report["api_probes"] = exact

    # Version markers the DEX strings carry.
    def markers(needle: str) -> list[str]:
        return sorted(s for s in refs.strings if needle in s)[:12]

    report["version_strings"] = {
        "exoplayer": markers("ExoPlayerLib/"),
        "chromium": markers("Chrome/")[:6],
        "v8": markers("V8 version"),
        "kotlin": [s for s in refs.strings if s.startswith("kotlin.")][:7],
    }

    manifest = None
    try:
        manifest = read_manifest(z.read("AndroidManifest.xml"))
    except Exception as exc:  # noqa: BLE001 - report what was readable
        report["manifest_error"] = f"{type(exc).__name__}: {exc}"
    if manifest is not None:
        report["manifest"] = {
            "package": manifest.package,
            "version_code": manifest.version_code,
            "version_name": manifest.version_name,
            "min_sdk": manifest.min_sdk,
            "target_sdk": manifest.target_sdk,
            "compile_sdk": manifest.compile_sdk,
            "label": manifest.label,
            "has_code": manifest.has_code,
            "lib_name": manifest.lib_name,
            "permissions": manifest.permissions,
            "features": manifest.features,
            "activities": manifest.activities,
            "aliases": manifest.aliases,
        }

    elfs = []
    for n in libs:
        try:
            e = read_elf(n, z.read(n))
        except Exception as exc:  # noqa: BLE001
            elfs.append({"name": n, "error": f"{type(exc).__name__}: {exc}"})
            continue
        imports = Counter()
        for sym in e.undefined:
            if sym.startswith("JNI_"):
                imports["JNI"] += 1
            elif sym.startswith("__android_log"):
                imports["log"] += 1
            elif sym.startswith("AAsset"):
                imports["asset"] += 1
            elif sym.startswith("ANativeWindow") or sym.startswith("ANativeActivity"):
                imports["window/activity"] += 1
            elif sym.startswith("AMediaCodec") or sym.startswith("AMediaFormat"):
                imports["media"] += 1
            elif sym.startswith("AAudio") or sym.startswith("SL"):
                imports["audio"] += 1
            elif sym.startswith("__cxa") or sym.startswith("_Z") or sym.startswith("__gxx"):
                imports["c++"] += 1
            elif sym.startswith("pthread") or sym.startswith("dl") or sym.startswith("sem_"):
                imports["libc/threads"] += 1
            else:
                imports["libc/other"] += 1
        elfs.append(
            {
                "name": n,
                "needed": e.needed,
                "undefined": len(e.undefined),
                "defined": len(e.defined),
                "java_natives": sum(1 for s in e.defined if s.startswith("Java_")),
                "jni_onload": "JNI_OnLoad" in e.defined,
                "import_groups": imports.most_common(),
                "jni_imports": sorted(s for s in e.undefined if s.startswith("JNI_")),
                "undefined_symbols": sorted(e.undefined),
            }
        )
    report["elf"] = elfs

    meta_versions = {}
    for n in entries:
        if n.startswith("META-INF/") and n.endswith(".version"):
            value = z.read(n).decode("utf-8", "replace").strip("\x00 \r\n\t")
            if value:
                meta_versions[n[len("META-INF/") : -len(".version")]] = value
    report["meta_versions"] = dict(sorted(meta_versions.items()))

    def marker_hits(needles: list[str]) -> list[str]:
        hits = []
        for s in refs.strings:
            low = s.lower()
            if any(x in low for x in needles):
                hits.append(s.strip("\x00"))
        return sorted(set(hits))[:20]

    report["drm_markers"] = marker_hits(
        ["widevine", "playready", "clearkey", "com.youtube.android"],
    )
    report["codec_markers"] = marker_hits(["video/avc", "video/hevc", "video/x-vnd.on2.vp9", "video/av01"])

    if args.list:
        for c in sorted(set(classes)):
            if c.startswith(args.list):
                print(c)
        return 0
    if args.methods:
        for c, names in sorted(refs.methods.items()):
            if java_class(c) == args.methods:
                for n in sorted(names):
                    print(n)
        return 0

    text = json.dumps(report, indent=2, sort_keys=False)
    print(text)
    if args.json:
        with open(args.json, "w", encoding="utf-8") as f:
            f.write(text + "\n")
    return 0


if __name__ == "__main__":
    sys.exit(main())
